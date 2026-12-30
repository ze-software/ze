// Design: docs/architecture/core-design.md -- final-only export policy reconciliation.
// Related: reactor_api_advertised.go -- serialized withdrawal of advertised keys.
// Related: reactor_api_relay.go -- retained routes use the ordinary export writer.
// Related: policy_reload_relay.go -- relays one page, ended sources included.
package reactor

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// reconcileExportFinal runs after the new forwarding facts are visible, with no
// peer or reactor lock held. Before snapshotting a rejecting destination it
// joins the writes that are running: every old accepting decision has then
// reached adjOut or meets the rejecting final when it is written, and every later
// managed write reads that final.
func (p *Peer) reconcileExportFinal() error {
	return p.reconcileExportFinalKinds(exportFinalKinds{local: true, learned: true})
}

func (p *Peer) reconcileExportFinalKinds(changed exportFinalKinds) error {
	if p.State() != PeerStateEstablished {
		return nil
	}
	r := p.reactor
	if r == nil {
		return nil
	}
	session := p.currentSession()
	if session == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	adapter := &reactorAPIAdapter{r: r}
	p.mu.RLock()
	// RFC 8212 Section 3.
	accepts := p.settings.ExportPolicy.CanAcceptExport(p.settings.IsEBGP(), filterapi.ExportExplicit)
	p.mu.RUnlock()
	ordinarySelected := p.ordinarySelectedExport()
	if ordinarySelected && changed.learned && !changed.local {
		p.mu.RLock()
		learnedAccepts := p.settings.ExportPolicy.CanAcceptExport(p.settings.IsEBGP(), filterapi.ExportOrdinaryLearned)
		p.mu.RUnlock()
		if !learnedAccepts {
			if err := p.retireOrdinaryLearned(ctx, session); err != nil {
				return err
			}
		}
	}
	if changed.local && !accepts {
		p.settleExportFrom(p.forwardedExportGeneration())
		// It waits for what the worker can write now, not for what a hold keeps: a
		// client behind its replay fence can hold live changes for minutes. They need
		// no join. While this final holds, the final writer strips the announcements
		// from every item and keeps the withdrawals and the End-of-RIB
		// (writeUpdateBodyWithOptions). A final that accepts again does not bring back
		// what an earlier policy admitted (fwdItem.exportOvertaken).
		if r.fwdPool != nil {
			if err := r.fwdPool.settlePeerForKey(ctx, p.fwdKey()); err != nil {
				return fmt.Errorf("export final withdrawal: %w", err)
			}
		}
		// The pool barrier does not cover direct API writers. They hold writeMu
		// from their final decision through ownership admission, so joining it
		// after publication closes that window without taking p.mu under it.
		// Nothing runs under the lock: acquiring it is the whole barrier.
		session.writeMu.Lock()
		session.writeMu.Unlock() //nolint:gocritic,staticcheck // badLock, SA2001: the empty critical section is the barrier
		// Before the withdrawals, so that a reload that accepts again finds each mark. The
		// participants' routes are in no RIB, so only their record offers them again.
		r.directOrigins.markPeer(p)
		withdrawing := withPolicyWithdrawal(ctx)
		if ordinarySelected {
			_, err := adapter.withdrawPeerAdvertised(withdrawing, p, family.Family{}, plugin.OperatorSender(), session)
			return errors.Join(err, p.reconcileSelectedExport(ctx, session, true))
		}
		_, err := adapter.withdrawPeerAdvertised(withdrawing, p, family.Family{}, plugin.OperatorSender(), nil)
		return err
	}

	// Only a denied-to-accepted transition reaches restoration. An initially
	// denied static set may still have been recorded as delivered by its sender.
	if changed.local {
		p.staticMu.Lock()
		if p.staticWire.session == session {
			p.staticWire.routes = nil
			p.staticWire.nextHops = nil
		}
		p.staticMu.Unlock()
		p.deliverStaticRouteDelta(p.staticRoutes())
		if negotiated := p.negotiated.Load(); negotiated != nil {
			p.sendDefaultOriginateRoutes(session, negotiated)
			p.sendPluginRoutesVia(session, func(update *message.Update) error {
				owner := fwdItem{peer: p, session: session, originated: true, configStatic: true, slotOrigin: originSlotPlugin}
				return session.sendUpdateCounted(ctx, update, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
			})
		}
	}
	if ordinarySelected {
		if changed.learned || changed.local {
			return p.reconcileSelectedExport(ctx, session, changed.local)
		}
		return nil
	}
	return p.replayNonSelectedRoutes(ctx, session, true)
}

// replayNonSelectedRoutes replays received ordinary routes from bgp-adj-rib-in
// and authoritative FlowSpec routes through this peer's current export policy
// on session. When requireReceiveStore is true (final-only restoration), a
// missing receive store for negotiated ordinary families returns an error.
// When requireReceiveStore is false (post-commit export reconciliation), a
// missing receive store logs a structured warning if adjOut holds source-owned
// ordinary routes and continues to reconcile FlowSpec routes.
//
// The restoration runs inside the configuration transaction, so it does not wait for the
// decision about a source whose import policy the same transaction changes. It restores
// the routes of the other sources and owes the peer a pass at the end of the transaction
// (oweExportReconcile). The post-commit pass waits for the decision.
//
// The whole pass runs in this peer's network instance. A route whose source
// session has ended is judged too while the replaying process retains its
// source, and is left out otherwise (policyReloadWalk).
//
// A complete pass answers for every received route, so what an earlier policy judged and
// a hold still keeps in the peer's queue is over (fwdItem.exportOvertaken). A pass that
// failed, or that had no receive store to read, leaves those forwards as they are:
// nothing else would send their routes.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
func (p *Peer) replayNonSelectedRoutes(ctx context.Context, session *Session, requireReceiveStore bool) error {
	r := p.reactor
	// refuse-by-default: guards Peer.reconcileExportFinalKinds -- a standalone peer without a reactor has no receive store or API server to replay from
	if r == nil {
		return nil
	}
	if r.api == nil {
		return nil
	}
	negotiated := p.negotiated.Load()
	ordinary, flowSpec := negotiated == nil, false
	if negotiated != nil {
		for fam, supported := range negotiated.families {
			ordinary = ordinary || supported && !ribevents.IsFlowSpec(fam)
			flowSpec = flowSpec || supported && ribevents.IsFlowSpec(fam)
		}
	}
	receiveStore := r.api.Dispatcher().Registry().Lookup(ribevents.ReplayRoutesCommand)
	complete := !ordinary || receiveStore != nil
	// Before awaitReceivedPublished and the drains. A forward that read older facts than
	// these is for an UPDATE that Ze had accepted by now, so the pass reads its route from
	// the store, and judges it under these facts or later ones.
	generation := p.forwardedExportGeneration()
	if ordinary && receiveStore == nil && !requireReceiveStore && p.adjOut.hasSourceOwnedOrdinary(session) {
		reactorLogger().Warn("export policy reload: received routes cannot be re-evaluated without bgp-adj-rib-in",
			"code", codeDoctorBGPConfigNotInEffect,
			"peer", p.addrString,
			"why", "the peer's Adj-RIB-Out holds received routes that require bgp-adj-rib-in to replay through the updated export policy",
			"fix", "bus { endpoint adj-rib-in { internal bgp-adj-rib-in; } }")
		ordinary = false
	}
	instance := p.networkInstance()
	owners := p.policyReplayOwnersInInstance(instance)
	if len(owners) == 0 {
		return nil
	}
	if ordinary && receiveStore == nil {
		if requireReceiveStore {
			return errors.New("export final restoration of negotiated ordinary families needs the receive store: load bgp-adj-rib-in and attach it to route sources")
		}
		ordinary = false
	}
	if !requireReceiveStore {
		// Routes that the earlier policy admitted can wait in the queue of this peer, and
		// their UPDATEs can still be on the way to the plugins that the pass reads. The
		// restoration of an accepting final finds no such route: the reject settled them.
		if err := r.awaitReceivedPublished(ctx, instance); err != nil {
			return err
		}
		if rib := r.api.Dispatcher().Registry().Lookup(ribevents.ReconcileExportLocalCommand); flowSpec && rib != nil {
			if err := drainReceiveStore(ctx, rib); err != nil {
				return err
			}
		}
	}
	if ordinary {
		if err := drainReceiveStore(ctx, receiveStore); err != nil {
			return err
		}
	}
	adapter := &reactorAPIAdapter{r: r}
	// This is a live session, unlike peer-up replay. Join every admitted writer
	// while raising the existing live-order hold. Writers recheck it under the
	// same lock, so even work queued before this transition rejoins overflow.
	p.beginPolicyReplay(session)
	defer p.endPolicyReplay()
	type replayedRouteKey struct {
		sourcePeer string
		family     string
		nlriHex    string
		pathID     uint32
	}
	seenOrdinary := make(map[replayedRouteKey]struct{})
	seenFlowSpec := make(map[replayedRouteKey]struct{})
	readStore := ribevents.RelayReplay
	if requireReceiveStore {
		readStore = ribevents.RelayReplayInTransaction
	}
	undecided := false
	var err error
	for _, owner := range owners {
		dispatch := func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
			request := &plugindispatch.CommandContext{Server: r.api, RequestContext: ctx, Sender: owner, Instance: instance}
			response, err := r.api.Dispatcher().ForwardToPlugin(request, command, args, "*")
			if err != nil {
				return "", nil, err
			}
			if response == nil {
				return "", nil, errors.New("export final replay returned no answer")
			}
			if response.Error != "" {
				return "", nil, errors.New(response.Error)
			}
			data, err := json.Marshal(response.Data)
			return response.Status, data, err
		}
		walk := policyReloadWalk{peer: p, session: session, adapter: adapter, instance: instance,
			destination: p.Settings().Address, sender: owner, replay: relayReplay{policyReload: true}}
		relay := func(ctx context.Context, _ string, routes []rpc.StoredRoute) error {
			for i := range routes {
				routes[i].InitialUpdate = true
			}
			if len(owners) == 1 {
				return walk.relay(ctx, routes, nil)
			}
			ordinaryKey := func(route *rpc.StoredRoute) replayedRouteKey {
				return replayedRouteKey{sourcePeer: route.SourcePeer, family: route.Family,
					nlriHex: route.NLRIHex, pathID: route.PathID}
			}
			unique := make([]rpc.StoredRoute, 0, len(routes))
			for i := range routes {
				if _, dup := seenOrdinary[ordinaryKey(&routes[i])]; dup {
					continue
				}
				unique = append(unique, routes[i])
			}
			// Only a relayed route is seen: one this owner leaves out is still
			// offered to the next, which may retain its source.
			return walk.relay(ctx, unique, func(relayed []rpc.StoredRoute) {
				for i := range relayed {
					seenOrdinary[ordinaryKey(&relayed[i])] = struct{}{}
				}
			})
		}
		if ordinary {
			var progress ribevents.ReplayProgress
			progress, err = readStore(ctx, dispatch, relay, p.addrString, 0, "")
			undecided = undecided || progress.Undecided != ""
		}
		if err == nil {
			// FlowSpec is deliberately absent from receive-store replay. Its
			// selecting RIB is authoritative, including when Adj-RIB-In is absent.
			// Relay through each actual owner's grant and the ordinary live gate,
			// deduplicating overlapping keys across multiple forwarders (Q-9).
			for _, key := range ribevents.FlowSpecRoutes() {
				// The selecting RIB lists the rules of every network instance.
				if canonicalInstance(key.NetworkInstance) != instance {
					continue
				}
				if key.Peer == p.Settings().Address {
					continue
				}
				if negotiated == nil {
					continue
				}
				if !negotiated.families[key.Family] {
					continue
				}
				fsKey := replayedRouteKey{
					sourcePeer: key.Peer.String(),
					family:     key.Family.String(),
					nlriHex:    key.NLRI,
					pathID:     key.PathID,
				}
				if _, dup := seenFlowSpec[fsKey]; dup {
					continue
				}
				path, present := ribevents.LookupFlowSpecPath(key)
				if !present {
					continue
				}
				route := rpc.StoredRoute{SourcePeer: key.Peer.String(), SourceOwner: key.PeerOwner,
					SourceReceipt: path.SourceReceipt, SourceConnectionID: key.ConnectionID, Family: key.Family.String(),
					PathID: key.PathID, MsgID: path.MsgID, NLRIFraming: rpc.NLRIFramingPrefixOnly,
					SourcePolicyEpoch: path.SourcePolicyEpoch,
					NLRIHex:           hex.EncodeToString([]byte(key.NLRI)), AttrHex: hex.EncodeToString(path.Attributes),
					InitialUpdate: true}
				err = walk.relay(ctx, []rpc.StoredRoute{route}, func([]rpc.StoredRoute) {
					seenFlowSpec[fsKey] = struct{}{}
				})
				if err != nil {
					break
				}
			}
		}
		if err != nil {
			break
		}
	}
	err = errors.Join(err, p.flushPolicyReplay(ctx, session))
	if err != nil {
		return err
	}
	if undecided {
		r.oweExportReconcile(p)
	}
	if complete {
		if ordinary && !requireReceiveStore {
			p.warnSourcesOutsideStore(session, instance, receiveStore)
		}
		// Before the hold ends, so that the worker finds it when it looks at the queue. It
		// holds for an undecided source too: the pass that is owed answers for its routes.
		p.settleExportFrom(generation)
	}
	return nil
}

// forwardedExportGeneration answers the export generation that forwards to p carry from
// now on, which is the one of the published forwarding facts. A notice of a changed
// filter definition raises exportGeneration and leaves the facts as they are, because it
// can be undone and its subscriber takes no reactor lock (matchFilterDefinitionsChanged),
// so older facts are rebuilt here first. The answer MUST NOT come from exportGeneration:
// a settlement above the facts drops every later announcement to p
// (fwdItem.exportOvertaken). Zero means that no session is up, and settles nothing. The
// caller MUST NOT hold p.mu.
func (p *Peer) forwardedExportGeneration() uint64 {
	facts := p.forwardFacts()
	if facts != nil && facts.exportGeneration != p.exportGeneration.Load() {
		p.refreshForwardFactsIfLive()
		facts = p.forwardFacts()
	}
	// refuse-by-default: guards Peer.settleExportFrom -- with no live facts nothing is forwarded, and generation zero settles nothing
	if facts == nil {
		return 0
	}
	return facts.exportGeneration
}

// warnSourcesOutsideStore names each live source whose UPDATEs store does not receive,
// when p holds a route of it or one waits in p's queue. The pass read no route of such a
// source. What waits was judged by an earlier policy and is dropped, and nothing offers it
// again before the source sends it. It is not written, because the policy in force can deny
// it. The caller MUST NOT hold r.mu, p.mu or the lock of p's Adj-RIB-Out.
func (p *Peer) warnSourcesOutsideStore(session *Session, instance string, store *plugindispatch.RegisteredCommand) {
	// refuse-by-default: guards Peer.replayNonSelectedRoutes -- a store without a process answered no page, so the pass has failed before this
	if store.Process == nil {
		return
	}
	name := store.Process.Name()
	graph := p.reactor.DeliveryGraph()
	namespace := events.LookupNamespaceID(bgpevents.Namespace)
	update := events.LookupEventTypeID(bgpevents.EventUpdate)
	for source := range p.receivedSources(session) {
		if source.State() != PeerStateEstablished {
			continue
		}
		receivers := graph.ReceiversForPeerInInstance(instance, source.addrString, namespace, update, events.DirReceived)
		if slices.Contains(receivers, name) {
			continue
		}
		settings := source.settingsSnapshot()
		reactorLogger().Warn("export policy reload: the routes of a neighbor cannot be judged again",
			"code", codeDoctorBGPConfigNotInEffect,
			"peer", p.addrString,
			"source", source.addrString,
			"store", name,
			"why", "the store does not receive the UPDATEs of the source, so Ze has no copy to judge again: a route "+
				"of the source that waited for this peer was dropped, and one that the peer has stays as the earlier policy judged it",
			"fix", rsRelayGrantFix(settings, "send", "to", settings.Bus.Send, settings.OwnBus.Send, name))
	}
}

// receivedSources answers the sources of the ordinary routes that p holds on session, and
// of the forwards that wait in the overflow of p's worker.
func (p *Peer) receivedSources(session *Session) map[*Peer]struct{} {
	sources := make(map[*Peer]struct{})
	p.adjOut.mu.Lock()
	if p.adjOut.session == session {
		for key, entry := range p.adjOut.routes {
			if entry != nil && entry.owner.source != nil && !ribevents.IsFlowSpec(key.path.family) {
				sources[entry.owner.source] = struct{}{}
			}
		}
	}
	p.adjOut.mu.Unlock()
	pool := p.reactor.fwdPool
	if pool == nil {
		return sources
	}
	pool.mu.RLock()
	worker := pool.workers[p.fwdKey()]
	pool.mu.RUnlock()
	if worker == nil {
		return sources
	}
	worker.overflowMu.Lock()
	defer worker.overflowMu.Unlock()
	for i := range worker.overflow {
		if item := &worker.overflow[i]; item.authority == adjOutForwarded && item.receivedPeer != nil {
			sources[item.receivedPeer] = struct{}{}
		}
	}
	return sources
}

// awaitReceivedPublished waits until every UPDATE that Ze accepted in instance before the
// call is in the queues of the plugins. A source whose session ends meanwhile is not
// waited for: its waiting announcements are refused. The caller MUST NOT hold r.mu.
func (r *Reactor) awaitReceivedPublished(ctx context.Context, instance string) error {
	r.mu.RLock()
	peers := r.peerMapLocked(instance)
	cuts := make([]receivePublicationCut, 0, len(peers))
	for _, peer := range peers {
		cuts = append(cuts, peer.receiveCut())
	}
	r.mu.RUnlock()
	for _, cut := range cuts {
		if err := cut.wait(ctx); err != nil && ctx.Err() != nil {
			return fmt.Errorf("export policy reload: received UPDATEs did not reach the plugins: %w", err)
		}
	}
	return nil
}

// drainReceiveStore waits until the receive store has applied every event
// queued for it before the call, so the replay that follows reads each UPDATE
// the reactor already delivered to it.
//
// The store answers a replay from what it has applied, and its event queue can
// still hold UPDATEs the reactor forwarded long before. A replay that runs
// ahead of them misses those routes for good: nothing sends them again once
// the store takes them in, so the destination stays without a route its
// export policy accepts. Under load the store's queue lagged by seconds and
// TestPolicyFinalReloadRetainedRoutes and TestPolicyFinalReloadStoreSelfReplay
// timed out in CI waiting for the restored route. The recovery owner is
// drained the same way before its lookup (recoveryWorker.decide). The FlowSpec rules
// come from the RIB that selects them, which is drained here too.
//
// It runs before beginPolicyReplay, so a slow store never holds the session's
// live writes: an UPDATE that arrives after the drain is forwarded live under
// the accepting policy, which is already visible. ctx bounds the wait, and no
// lock is held across it.
func drainReceiveStore(ctx context.Context, store *plugindispatch.RegisteredCommand) error {
	// refuse-by-default: guards RelayReplay -- the replay dispatch refuses a store with no process as ErrPluginProcessNotRunning, the precise reason
	if store.Process == nil {
		return nil
	}
	// refuse-by-default: guards RelayReplay -- a stopped store has no queue to drain, and the replay dispatch refuses it as ErrPluginProcessNotRunning
	if !store.Process.Running() {
		return nil
	}
	if err := store.Process.DrainEventsApplied(ctx); err != nil {
		return fmt.Errorf("export policy replay: %s did not apply the UPDATEs queued before the replay: %w", store.Process.Name(), err)
	}
	return nil
}

// beginPolicyReplay MUST precede accepting-facts publication and every retained
// page read. Nested holds cover settings publication and direct reconcile
// callers; each hold MUST be paired with endPolicyReplay.
func (p *Peer) beginPolicyReplay(session *Session) {
	session.writeMu.Lock()
	p.policyReplayHolds.Add(1)
	session.writeMu.Unlock()
}

// endPolicyReplay MUST pair with beginPolicyReplay. Retained-replay callers
// MUST resolve flushPolicyReplay before releasing their hold.
func (p *Peer) endPolicyReplay() {
	p.policyReplayHolds.Add(-1)
	p.wakeForwardOverflow()
}

// flushPolicyReplay MUST finish before reconciliation lowers policyReplayHolds.
// Its marker is replay work, so it passes held live changes and follows every
// replayed page. A normal barrier would wait behind those held live changes.
func (p *Peer) flushPolicyReplay(ctx context.Context, session *Session) error {
	pool := p.reactor.fwdPool
	// refuse-by-default: guards Peer.reconcileExportFinalKinds -- a reactor with no forward pool has no queued replay writes to drain.
	if pool == nil {
		return nil
	}
	done := make(chan struct{})
	marker := fwdItem{peer: p, session: session, initialUpdate: true,
		done: func() { close(done) }}
	if !pool.dispatchOverflow(fwdKeyForSettings(p.Settings()), &marker) {
		return errRecoveryDestinationClosed
	}
	select {
	case <-ctx.Done():
		return fmt.Errorf("export final replay drain: %w", ctx.Err())
	case <-done:
	}
	if p.currentSession() != session {
		return errRecoveryDestinationClosed
	}
	session.writeMu.Lock()
	err := session.writeFailed
	session.writeMu.Unlock()
	return err
}

// policyReplayOwner returns the first eligible configured claimant from
// policyReplayOwners, or the zero Sender when none applies.
func (p *Peer) policyReplayOwner() plugin.Sender {
	owners := p.policyReplayOwners()
	if len(owners) == 0 {
		return plugin.Sender{}
	}
	return owners[0]
}

// policyReplayOwners reads every eligible configured claimant from the compiled
// delivery graph (Q-9 Option 2), not an implementation name. External and
// aliased plugins use the same runtime declaration, compiled bus grant, and
// ClaimSessionScope. When more than one forwarder targets the same peer, all
// eligible forwarders replay (with route deduplication) and a doctor warning is
// raised so the operator sees the overlapping forwarders.
//
// It reads the graph of the default network instance. The policy reload asks
// policyReplayOwnersInInstance for the peer's own.
func (p *Peer) policyReplayOwners() []plugin.Sender {
	return p.policyReplayOwnersInInstance("")
}

// policyReplayOwnersInInstance is policyReplayOwners over the bus grants this
// peer holds in instance. A grant of another instance is never read.
func (p *Peer) policyReplayOwnersInInstance(instance string) []plugin.Sender {
	manager := p.reactor.api.ProcessManager()
	if manager == nil {
		return nil
	}
	g := p.reactor.DeliveryGraph()
	if g == nil {
		return nil
	}
	p.mu.RLock()
	settings := p.settings
	peerAS := p.settings.PeerAS
	p.mu.RUnlock()

	replayCommand := p.reactor.api.Dispatcher().Registry().Lookup(ribevents.ReplayRoutesCommand)
	var selfReplay plugin.Sender
	var claimants []string
	for _, procName := range g.SendersForPeerInInstance(instance, p.addrString, bgpevents.SendUpdate) {
		if !g.ProcessReceivesStateInInstance(instance, p.addrString, procName) {
			continue
		}
		process := manager.Get(procName)
		if process == nil {
			continue
		}
		// The store self-replays when no claimant receives this peer's state.
		// Its command registration identifies the real process, including aliases.
		if replayCommand != nil && replayCommand.Process == process {
			selfReplay = plugin.SenderOf(process.Name())
		}
		regName := resolveRegistrationName(p.reactor, procName)
		claimScope := registry.ClaimSessionScopeFor(regName)
		hasClaim := false
		registration := process.Registration()
		if registration != nil && len(registration.Claims) > 0 {
			hasClaim = slices.Contains(registration.Claims, "bgp-peer-up-replay")
		} else {
			// Built-in plugins can declare the role only in their compiled
			// registration. Resolve aliases exactly as server.claimsForPlugin does.
			for _, name := range plugin.RegistryNames(process.Config()) {
				if slices.Contains(registry.ClaimsFor(name), "bgp-peer-up-replay") {
					hasClaim = true
					if len(claimScope) == 0 {
						claimScope = registry.ClaimSessionScopeFor(name)
					}
					break
				}
			}
		}
		if !hasClaim {
			continue
		}
		if !peerSettingsMatchesClaimScope(settings, peerAS, claimScope) {
			continue
		}
		claimants = append(claimants, procName)
	}
	if len(claimants) > 1 {
		var msg, fix textbuf.Buffer
		msg.Str("multiple eligible bgp-peer-up-replay forwarders target peer ").Str(p.addrString).
			Str(" (").Join(claimants, ", ").Str("); replaying all with route deduplication")
		fix.Str("narrow bus send > to or peer receive > from on ").Str(p.addrString).
			Str(" if only one forwarder should serve this peer")
		peerLogger().Warn(msg.String(),
			"peer", p.addrString,
			"candidates", claimants,
			"code", pluginserver.CodeDoctorPluginDeliveryDisagreement)
		report.RaiseWarningFix("bgp", pluginserver.CodeDoctorPluginDeliveryDisagreement, p.addrString, msg.String(), fix.String())
	}
	if len(claimants) > 0 {
		out := make([]plugin.Sender, len(claimants))
		for i, name := range claimants {
			out[i] = plugin.SenderOf(name)
		}
		return out
	}
	if selfReplay.IsSet() {
		return []plugin.Sender{selfReplay}
	}
	return nil
}
