// Design: docs/architecture/rib/unified-locrib.md -- redistribute orchestrator
//
// Package redistribute implements the redistribute-orchestrator plugin:
// the single EventBus subscriber that turns non-consumer protocol route-change
// events into dispatches to registered RedistConsumer implementations.
//
// Architecture:
//
//	protocol producer --(redistevents.RouteChangeBatch)--> EventBus --> redistribute-orchestrator
//	   |                                                                      |
//	   +---- L2TP, connected, future static/OSPF/ISIS ----+                   |
//	                                                       |                   v
//	                                                       |          for each consumer of the route's table:
//	                                                       |            configredist.Accept(route, consumer.Name())
//	                                                       |                   |
//	                                                       |                   v
//	                                                       |            consumer.InjectRoute / WithdrawRoute
//	                                                       |                   |
//	                                                       |                   v
//	                                                       |            protocol-specific dispatch
//
// The plugin enumerates non-consumer producers via `redistevents.Producers()` at
// startup, builds its OWN local typed handles via
// `events.Register[*RouteChangeBatch](name, redistevents.EventType)`, and
// subscribes. No handle pointer crosses a plugin boundary.

package redistribute

import (
	"context"
	"log/slog"
	"sync/atomic"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/ze"
)

// Name is the canonical plugin name registered with the plugin registry.
const Name = "redistribute-orchestrator"

// mainTable is the routing table of the default network instance. Every consumer,
// rule and peer of today belongs to it. It is never a fallback: a route that
// states no table is dropped (reportNoTable).
const mainTable = networkinstance.DefaultTableID

// Subsystem is the dotted log subsystem key used by slogutil.
const Subsystem = "redistribute.orchestrator"

var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	loggerPtr.Store(slogutil.DiscardLogger())
}

func logger() *slog.Logger { return loggerPtr.Load() }

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

var eventBusPtr atomic.Pointer[ze.EventBus]

func setEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

type pluginMetrics struct {
	eventsReceived        metrics.Counter
	announcements         metrics.Counter
	withdrawals           metrics.Counter
	filteredProtocolTotal metrics.Counter
	chainRejectedTotal    metrics.CounterVec
	replayTotal           metrics.CounterVec
}

var metricsPtr atomic.Pointer[pluginMetrics]

func setMetricsRegistry(reg metrics.Registry) {
	m := &pluginMetrics{
		eventsReceived:        reg.Counter("ze_bgp_redistribute_events_received", "Route-change batches received from the EventBus."),
		announcements:         reg.Counter("ze_bgp_redistribute_announcements", "Accepted add entries dispatched to consumers as announcements."),
		withdrawals:           reg.Counter("ze_bgp_redistribute_withdrawals", "Withdrawals dispatched to consumers: accepted remove entries, and held routes a rejected entry or a reload retires."),
		filteredProtocolTotal: reg.Counter("ze_bgp_redistribute_filtered_protocol_total", "Batches filtered by the consumer-protocol skip."),
		chainRejectedTotal:    reg.CounterVec("ze_redistribute_chain_rejected_total", "Routes an import rule covers and its policy chain rejected, by destination and source protocol.", []string{destinationLeaf, "source"}),
		replayTotal:           reg.CounterVec("ze_bgp_redistribute_replay_total", "Redistribute routes replayed to a BGP peer whose session just established, to a destination consumer that just registered, or to every consumer after a reload changed the import rules, by source and network instance.", []string{"source", "network_instance"}),
	}
	metricsPtr.Store(m)
}

func getMetrics() *pluginMetrics { return metricsPtr.Load() }

func consumerProtocolIDs() map[redistevents.ProtocolID]bool {
	keys := configredist.ConsumerKeys()
	ids := make(map[redistevents.ProtocolID]bool, len(keys))
	for _, key := range keys {
		if id, ok := redistevents.ProtocolIDOf(key.Name); ok {
			ids[id] = true
		}
	}
	return ids
}

func run(ctx context.Context) {
	bus := getEventBus()
	if bus == nil {
		var tb textbuf.Buffer
		logger().Warn(tb.Str(Name).Str(": no event bus configured").Slice())
		return
	}

	// Snapshot consumer protocol IDs so a producer batch is not dispatched back to
	// the same protocol's consumer. Other consumers still receive that producer,
	// e.g. BGP best-path changes redistributed into OSPF.
	skipIDs := consumerProtocolIDs()
	unsubs := subscribe(ctx, bus, skipIDs)
	defer func() {
		for _, u := range unsubs {
			u()
		}
	}()

	// Installed AFTER subscribe. A replay request this dispatcher is not yet
	// subscribed to answers nobody. The producers re-emit into a bus with no
	// orchestrator on it, which is the same loss in a different place.
	stopWatching := watchConsumers(bus, getReplayCoordinator())
	defer stopWatching()

	logger().Debug(Name+": running", "producers", len(unsubs))
	<-ctx.Done()
	instanceLeaks.withdrawLocalPaths()
	var tb2 textbuf.Buffer
	logger().Debug(tb2.Str(Name).Str(": stopped").Slice())
}

// watchConsumers makes a consumer that registers late hold the producers'
// current set rather than nothing, and returns the function that stops
// watching. The caller MUST have subscribed to the producers first.
//
// Two arrivals are late, and both are owed. A consumer that registers after
// this dispatcher started is answered by the observer. A consumer that
// registered BEFORE it started is answered by the sweep. Its registration
// happened where no observer can see it, and the batch it missed reached no
// dispatcher either. Nothing orders the plugin startup tiers, so which of the
// two a deployment takes is not decided anywhere.
//
// A consumer that registers during the sweep is replayed twice. That costs one
// duplicate InjectRoute of a prefix the consumer already holds. Every consumer
// treats it as the add it already applied.
func watchConsumers(bus ze.EventBus, coord *replayCoordinator) func() {
	configredist.SetConsumerObserver(func(table uint32, name string) {
		// A consumer registering here, first time or again, holds nothing yet:
		// the replay below is what it will hold. An instance it replaced keeps
		// what it accepted, so a later withdrawal still reaches that instance.
		// The consumer of the same name in another table is not touched.
		if current, ok := configredist.LookupConsumer(table, name); ok {
			consumerHeld.retireEpisode(table, name, current)
		}
		coord.onConsumerRegistered(bus, table, name)
	})
	replayConsumers(bus, coord)
	return func() { configredist.SetConsumerObserver(nil) }
}

// replayConsumers fires one consumer replay for every registered consumer an
// import feeds (replayCoordinator.onConsumerRegistered): each producer re-sends
// its current set, judged under the installed rules. The startup sweep and a
// reload of the import rules both take it. Without a running coordinator or
// bus, as in a unit test of the dispatch alone, it fires nothing.
func replayConsumers(bus ze.EventBus, coord *replayCoordinator) {
	for _, key := range configredist.ConsumerKeys() {
		coord.onConsumerRegistered(bus, key.Table, key.Name)
	}
	coord.onInstanceImportReplay(bus)
}

func subscribe(ctx context.Context, bus ze.EventBus, skipIDs map[redistevents.ProtocolID]bool) []func() {
	prods := redistevents.Producers()
	out := make([]func(), 0, len(prods))
	for _, id := range prods {
		name := redistevents.ProtocolName(id)
		if name == "" {
			logger().Warn(Name+": producer with no name", "id", id)
			continue
		}
		handle := events.Register[*redistevents.RouteChangeBatch](name, redistevents.EventType)
		out = append(out, handle.Subscribe(bus, func(b *redistevents.RouteChangeBatch) {
			handleBatch(ctx, skipIDs, b)
		}))
	}
	return out
}

func handleBatch(ctx context.Context, skipIDs map[redistevents.ProtocolID]bool, b *redistevents.RouteChangeBatch) {
	if m := getMetrics(); m != nil {
		m.eventsReceived.Inc()
	}
	var tb textbuf.Buffer
	if b == nil {
		logger().Warn(tb.Str(Name).Str(": nil batch").Slice())
		return
	}
	if b.Protocol == redistevents.ProtocolUnspecified {
		logger().Warn(tb.Reset().Str(Name).Str(": batch with unspecified protocol").Slice())
		return
	}

	// Replay batches (nonzero ReplayID, echoed from a ReplayRequest) are
	// correlated to the one peer whose establishment triggered the request and
	// injected via the BGP consumer only. The incremental path below is
	// unchanged for the default ReplayID==0.
	if b.IsReplay() {
		handleReplayBatch(ctx, b)
		return
	}

	name := redistevents.ProtocolName(b.Protocol)
	if name == "" {
		logger().Warn(Name+": batch from unregistered ProtocolID", "id", b.Protocol)
		return
	}
	if skipIDs[b.Protocol] {
		logger().Debug(Name+": source protocol has a consumer; skipping only that consumer", "source", name)
	}

	famVal := family.Family{AFI: family.AFI(b.AFI), SAFI: family.SAFI(b.SAFI)}

	// No consumer belongs to table 0, so the loop below offers such an entry to
	// nobody. The report is what says that the route is lost.
	reportNoTable(ctx, name, famVal, b.Entries)

	// The generation travels with the evaluator, so an Add this batch judges
	// under rules a reload has since replaced is judged again when it settles.
	ev, gen := consumerHeld.evaluator()
	if ev == nil {
		logger().Warn(Name+": no evaluator configured, dropping batch", "source", name)
		return
	}
	logger().Debug(Name+": processing batch", "source", name, "entries", len(b.Entries))

	// Recorded before any dispatch, so a replay batch handled after this one
	// knows a route this batch removed (replayCoordinator.noteIncremental).
	getReplayCoordinator().noteIncremental(name, famVal, b.Entries)

	// Cross-instance EventBus leaking runs even when no intra-instance
	// RedistConsumer is registered.
	instanceLeaks.applyBatch(ev, b, false, nil)

	consumers := configredist.ConsumerKeys()
	if len(consumers) == 0 {
		logger().Warn(Name+": no consumers registered, dropping batch", "source", name)
		return
	}
	for _, target := range consumers {
		cname := target.Name
		consumer, ok := configredist.LookupConsumer(target.Table, cname)
		if !ok {
			logger().Warn(Name+": consumer not found", "consumer", cname, "table", target.Table)
			continue
		}
		// Loop prevention (per-consumer skip): don't fan a source protocol's
		// batch back into that same protocol's consumer; others still receive it.
		if redistevents.WouldLoop(name, cname) {
			if m := getMetrics(); m != nil {
				m.filteredProtocolTotal.Inc()
			}
			continue
		}
		logger().Debug(Name+": offering batch to consumer", "consumer", cname, "table", target.Table, "entries", len(b.Entries))
		for i := range b.Entries {
			entry := &b.Entries[i]
			// A route stays in its routing table, and so does its withdrawal.
			if entry.Table != target.Table {
				continue
			}
			// Acceptance is decided for each ROUTE, not for the batch: an import
			// rule's chain reads the entry's prefix, tag, origin AS and BGP class.
			route := redistRoute(name, b.Protocol, famVal, entry)
			applyBatchOriginAS(&route, b.OriginASN)
			key := heldKey{consumer: cname, source: name, family: famVal, prefix: entry.Prefix, instance: entry.SourceInstance, table: entry.Table}
			sets, accepted := ev.Accept(&route, cname)
			if !accepted {
				logger().Debug(Name+": evaluator rejected", "source", name, "consumer", cname, "origin", route.Origin, "family", famVal.String(), "prefix", entry.Prefix, "tag", entry.Tag)
				countChainRejected(ev, &route, cname, name)
			}
			// The action comes from a producer plugin, so the set is open: an
			// action this orchestrator does not know is dispatched to nobody.
			switch entry.Action {
			case redistevents.ActionAdd:
				// Empty peer selector: the incremental path fans out to all peers.
				sent := newSentRoute(sets, entry, b.OriginASN, b.Community)
				sent.generation = gen
				sent.episode = consumer
				dispatched := false
				if accepted {
					dispatched = beginDispatchedAdd(key, &route, &sent, false)
				}
				if dispatched {
					injectEntryToConsumer(ctx, consumer, famVal, name, "", b.OriginASN, b.Community, entry, &route, sets, gen)
				}
				settleDispatchedAdd(ctx, consumer, key, gen, dispatched, accepted, &route, &sent, entry, "", b.OriginASN, b.Community)
			case redistevents.ActionRemove:
				if !accepted {
					removeReplacedRoute(ctx, key)
					continue
				}
				withdrawAccepted(ctx, consumer, key, entry)
			case redistevents.ActionUnspecified:
				logger().Warn(Name+": skipping entry with no action", "source", name, "prefix", entry.Prefix)
			default:
				logger().Warn(Name+": skipping entry with invalid action", "source", name, "action", entry.Action, "prefix", entry.Prefix)
			}
		}
	}
}

// beginDispatchedAdd marks an accepted Add of key in flight and answers whether
// it is to be dispatched (heldRoutes.beginAdd). An entry with an invalid prefix
// reaches no consumer (dispatchEntryToConsumer), so it is never in flight.
func beginDispatchedAdd(key heldKey, view *configredist.RedistRoute, sent *sentRoute, onlyChanged bool) bool {
	if !key.prefix.IsValid() {
		return true
	}
	return consumerHeld.beginAdd(key, view, sent, onlyChanged)
}

// settleDispatchedAdd records an Add the batch judged, accepted or not, under
// the evaluator of generation gen, and sends the consumer what a reload that
// landed in between makes owed: the route again with the installed rules'
// sets, or its withdraw (heldRoutes.settleAdd). dispatched says the batch sent
// the Add to sent.episode. The withdraw goes to the episode settleAdd names,
// which keeps the route until it confirms. An entry with an invalid prefix
// reached no consumer (injectEntryToConsumer), so it changes nothing.
func settleDispatchedAdd(ctx context.Context, consumer configredist.RedistConsumer, key heldKey, gen uint64, dispatched, accepted bool, view *configredist.RedistRoute, sent *sentRoute, produced *redistevents.RouteChangeEntry, peer string, originASN uint32, community []uint32) {
	if !key.prefix.IsValid() {
		return
	}
	outcome, sets := consumerHeld.settleAdd(key, view, sent, dispatched, accepted, gen)
	switch outcome {
	case settlementSettled:
	case settlementResend:
		logger().Debug(Name+": reloaded rules resend the route", "source", key.source, "consumer", key.consumer, "family", key.family.String(), "prefix", key.prefix)
		injectEntryToConsumer(ctx, consumer, key.family, key.source, peer, originASN, community, produced, view, sets, sent.generation)
	case settlementWithdraw:
		logger().Debug(Name+": rejected entry withdraws the route", "source", key.source, "consumer", key.consumer, "family", key.family.String(), "prefix", key.prefix)
		withdrawClaim(ctx, heldClaim{key: key, episode: sent.episode, receipt: sent.receipt})
	case settlementUnspecified:
		panic("BUG: redistribute: settleAdd answered no settlement")
	default:
		panic("BUG: redistribute: settleAdd answered an unknown settlement")
	}
	if !sent.refused {
		return
	}
	// A refused replacement also replaces what earlier episodes hold of it.
	for _, claim := range consumerHeld.claimRetired(key) {
		withdrawClaim(ctx, claim)
	}
}

// countChainRejected counts a route the evaluator refused under the policy
// chain of a rule that imports it. A route no rule imports into destination is
// not a chain's verdict, so it is left out (configredist.Evaluator.Imports).
func countChainRejected(ev *configredist.Evaluator, route *configredist.RedistRoute, destination, source string) {
	m := getMetrics()
	if m == nil {
		return
	}
	if !ev.Imports(route, destination) {
		return
	}
	m.chainRejectedTotal.With(destination, source).Inc()
}

// redistRoute builds the route an import rule judges for one entry: the
// protocol it came from, the source a rule names it by, and the view the
// rule's chain reads, with the producer's original values.
func redistRoute(protocol string, id redistevents.ProtocolID, fam family.Family, entry *redistevents.RouteChangeEntry) configredist.RedistRoute {
	return configredist.RedistRoute{
		Origin: protocol,
		Source: entrySource(protocol, entry),
		Table:  entry.Table,
		Route: ribpolicy.Route{
			Family:  fam,
			Prefix:  entry.Prefix,
			Source:  id,
			NextHop: entry.NextHop,
			Metric:  entry.Metric,
			Tag:     entry.Tag,
			// Every redistributed route carries a tag: a producer writes zero
			// for a route with no tag (RouteChangeEntry.Tag), and zero is a tag
			// like any other, so `match tag [ 0 ]` selects the untagged routes.
			// That agrees with FRR's route_match_tag, which compares an
			// untagged route's tag 0.
			HasTag:      true,
			IsBGP:       entry.BGPClass != redistevents.BGPClassUnspecified,
			IsEBGP:      entry.BGPClass == redistevents.BGPClassExternal,
			OriginAS:    entry.OriginAS,
			HasOriginAS: entry.OriginAS != 0,
		},
	}
}

// applyBatchOriginAS fills Route.OriginAS from the batch's OriginASN when the
// per-entry OriginAS was zero (e.g., locally originated producers like as112),
// or from the local AS the BGP speaker of the route's table published, for locally
// originated non-BGP routes (static, connected, OSPF, IS-IS). A table in
// which no BGP has run has no local AS, so its route keeps no origin AS and is not
// validated.
// RFC 8893 Section 3: redistribution policy evaluates validation state against
// the route's origin AS.
func applyBatchOriginAS(r *configredist.RedistRoute, batchOriginASN uint32) {
	if r.Route.HasOriginAS {
		return
	}
	if batchOriginASN != 0 {
		r.Route.OriginAS = batchOriginASN
		r.Route.HasOriginAS = true
		return
	}
	if localAS, ok := ribpolicy.LocalOriginAS(r.Table); ok {
		r.Route.OriginAS = localAS
		r.Route.HasOriginAS = true
	}
}

// applySets answers the entry a consumer receives: the producer's entry with
// the tag and the metric the accepting chain set, when it set them.
func applySets(entry *redistevents.RouteChangeEntry, sets ribpolicy.Sets) redistevents.RouteChangeEntry {
	adjusted := *entry
	if sets.HasTag {
		adjusted.Tag = sets.Tag
	}
	if sets.HasMetric {
		adjusted.Metric = sets.Metric
	}
	return adjusted
}

// entrySource answers the source a rule matches an entry under: the BGP class
// of a BGP best path (`ebgp`, `ibgp`), which the producer stamps on the entry,
// and otherwise the batch protocol. A rule naming the protocol itself (`bgp`)
// still matches through the route's Origin.
func entrySource(protocol string, entry *redistevents.RouteChangeEntry) string {
	if class, ok := entry.BGPClass.SourceName(); ok {
		return class
	}
	return protocol
}

// withdrawAccepted withdraws a Remove the import rules accept. Each episode
// holding the route is sent the withdraw at itself, earlier episodes first, and
// keeps the route until it confirms (heldRoutes.claimRemove, withdrawClaim). A
// route no episode holds still reaches consumer, the one registered now, as an
// accepted Remove always has: nothing is held for it, so nothing is kept, and
// an unconfirmed answer is reported.
func withdrawAccepted(ctx context.Context, consumer configredist.RedistConsumer, key heldKey, produced *redistevents.RouteChangeEntry) {
	claims, held := consumerHeld.claimRemove(key)
	if held {
		for _, claim := range claims {
			withdrawClaim(ctx, claim)
		}
		return
	}
	err := dispatchEntryToConsumer(ctx, consumer, key.family, key.source, "", 0, nil, produced, nil, ribpolicy.Sets{}, 0)
	if err != nil {
		reportUnconfirmedWithdrawal(ctx, key, err)
	}
}

// dispatchEntryToConsumer hands one entry to consumer. peer is the single-peer
// selector for the replay path (empty means the normal all-peers fan-out).
// view is the route the import chain judged and sets what its accepting chain
// set; a withdraw carries neither and passes nil and the zero Sets. It answers
// the error a withdraw could not be confirmed with; an Add answers nil, because
// InjectRoute reports its own failures.
func dispatchEntryToConsumer(ctx context.Context, consumer configredist.RedistConsumer, fam family.Family, source, peer string, originASN uint32, community []uint32, produced *redistevents.RouteChangeEntry, view *configredist.RedistRoute, sets ribpolicy.Sets, generation uint64) error {
	adjusted := applySets(produced, sets)
	entry := &adjusted
	if !entry.Prefix.IsValid() {
		logger().Warn(Name+": skipping entry with invalid prefix", "action", entry.Action)
		return nil
	}
	if entry.Action == redistevents.ActionAdd {
		if m := getMetrics(); m != nil {
			m.announcements.Inc()
		}
		nhop := ""
		if entry.NextHop.IsValid() {
			nhop = entry.NextHop.String()
		}
		// Prefer the per-entry origin AS when the producer set one (BGP best-paths
		// each carry their own origin AS); fall back to the batch OriginASN for
		// producers that model themselves as a single-ASN virtual router (as112).
		effectiveOriginASN := originASN
		if entry.OriginAS != 0 {
			effectiveOriginASN = entry.OriginAS
		}
		var route ribpolicy.Route
		if view != nil {
			// The import chain's sets are on entry; the view carries them too.
			route = view.Route
			route.Tag = entry.Tag
			route.Metric = entry.Metric
		}
		consumer.InjectRoute(ctx, fam, configredist.RouteEntry{
			Prefix:              entry.Prefix.String(),
			NextHop:             nhop,
			Source:              source,
			Protocol:            route.Source,
			SourceInstance:      entry.SourceInstance,
			SourceMetric:        produced.Metric,
			AdmissionGeneration: generation,
			Table:               entry.Table,
			DistanceOverride:    entry.DistanceOverride,
			HasDistanceOverride: entry.HasDistanceOverride,
			Peer:                peer,
			OriginASN:           effectiveOriginASN,
			Community:           community,
			Tag:                 entry.Tag,
			Metric:              entry.Metric,
			HasMetric:           sets.HasMetric,
			Route:               route,
		})
		return nil
	}
	if entry.Action == redistevents.ActionRemove {
		if m := getMetrics(); m != nil {
			m.withdrawals.Inc()
		}
		protocol, known := redistevents.ProtocolIDOf(source)
		if !known {
			// Nothing confirmed it, so the caller keeps what it held.
			reportUnknownWithdrawal(ctx, source, fam, entry.Prefix)
			return errWithdrawalSourceUnregistered
		}
		return consumer.WithdrawRoute(ctx, fam, configredist.RouteRemoval{Prefix: entry.Prefix.String(), Source: source, Protocol: protocol, SourceInstance: produced.SourceInstance, Table: produced.Table})
	}
	logger().Warn(Name+": skipping entry with invalid action", "action", entry.Action, "prefix", entry.Prefix)
	return nil
}

// injectEntryToConsumer dispatches one Add entry (dispatchEntryToConsumer). An
// Add answers no error: InjectRoute reports its own failures. A caller MUST
// pass an Add.
func injectEntryToConsumer(ctx context.Context, consumer configredist.RedistConsumer, fam family.Family, source, peer string, originASN uint32, community []uint32, produced *redistevents.RouteChangeEntry, view *configredist.RedistRoute, sets ribpolicy.Sets, generation uint64) {
	if produced.Action != redistevents.ActionAdd {
		panic("BUG: redistribute: injectEntryToConsumer called with an entry that is not an Add")
	}
	dispatchEntryToConsumer(ctx, consumer, fam, source, peer, originASN, community, produced, view, sets, generation) //nolint:errcheck // an Add always answers nil
}
