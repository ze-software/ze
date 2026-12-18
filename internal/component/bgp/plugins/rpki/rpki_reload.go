// Design: docs/guide/rpki.md -- retained-route revalidation across config transactions
package rpki

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

func sameRPKIPolicy(a, b *rpkiConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ValidationTimeout == b.ValidationTimeout && a.ASPAValidation == b.ASPAValidation &&
		a.ASPAInvalidAction == b.ASPAInvalidAction && a.ASPAUnknownAction == b.ASPAUnknownAction &&
		a.OriginInvalidAction == b.OriginInvalidAction && a.OriginNotFoundAction == b.OriginNotFoundAction &&
		maps.EqualFunc(a.PeerActions, b.PeerActions, func(a, b peerActionSet) bool {
			return a.OriginInvalid == b.OriginInvalid && a.OriginNotFound == b.OriginNotFound &&
				a.ASPAInvalid == b.ASPAInvalid && a.ASPAUnknown == b.ASPAUnknown &&
				a.ASPAMode == b.ASPAMode && a.LocalRSClient == b.LocalRSClient &&
				a.BlackholeExempt == b.BlackholeExempt &&
				slices.Equal(a.BlackholeCommunities, b.BlackholeCommunities)
		})
}

// replaceConfig stops the old transport before installing another generation.
// Policy changes fence old queued decisions and re-evaluate retained received
// attributes while Adj-RIB-In holds those routes pending. Changing only the
// transport or its PKI identity does not withdraw and reannounce the whole RIB.
func (rp *rPKIPlugin) replaceConfig(previous, next *rpkiConfig) error {
	return rp.changeConfig(previous, next, false)
}

// restoreConfig puts previous back after replaceConfig refused failed. It skips
// the wait for a busy store: the refused change has just made that wait, and
// the peers it held wait again for this one.
func (rp *rPKIPlugin) restoreConfig(failed, previous *rpkiConfig) error {
	return rp.changeConfig(failed, previous, true)
}

func (rp *rPKIPlugin) changeConfig(previous, next *rpkiConfig, restore bool) error {
	if rp.dataLease != nil {
		rp.dataLease.expire(time.Now())
	}
	wasActive := previous != nil && len(previous.CacheServers) != 0
	active := next != nil && len(next.CacheServers) != 0
	if wasActive && active && sameRPKIPolicy(previous, next) {
		rp.startSessions(next)
		return nil
	}
	if !wasActive && !active {
		rp.startSessions(next)
		return nil
	}
	budget := replaceConfigMax
	storeAnswers := true
	if active && !restore {
		asked := time.Now()
		storeAnswers = rp.awaitStoreAnswer()
		budget -= time.Since(asked)
	}
	rp.stopSessions()
	// Producers hold validationMu while taking verdicts and enqueueing them.
	// Acquiring it first lets the worker drain backpressure before dispatchMu
	// fences its last RPC. No stale policy decision crosses this transition.
	rp.validationMu.Lock()
	defer rp.validationMu.Unlock()
	rp.dispatchMu.Lock()
	defer rp.dispatchMu.Unlock()
	rp.validationGeneration.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	if !active {
		if _, _, err := rp.plugin.DispatchCommandArgs(ctx, "request bgp adj-rib-in disable-validation", nil, ""); err != nil {
			return fmt.Errorf("rpki: disable validation: %w", err)
		}
		rp.startSessions(next)
		rp.aspaTracker.clear()
		rp.originTracker.clear()
		return nil
	}
	timeout := uint16(30)
	if next.ValidationTimeout != 0 {
		timeout = next.ValidationTimeout
	}
	if storeAnswers {
		rp.awaitDeliveredStored(ctx)
	}
	args := []string{"refresh", "timeout", strconv.FormatUint(uint64(timeout), 10)}
	_, data, err := rp.plugin.DispatchCommandArgs(ctx, "request bgp adj-rib-in enable-validation", args, "")
	if err != nil {
		return fmt.Errorf("rpki: enable validation: %w", err)
	}
	rp.startSessions(next)
	rp.aspaTracker.clear()
	rp.originTracker.clear()
	return rp.revalidateConfigSnapshot(ctx, data)
}

const (
	// replaceConfigMax bounds the RPCs of one config transition: the wait for a
	// busy store (awaitStoreAnswer), then what is left of it for the transition
	// itself under validationMu.
	replaceConfigMax = 30 * time.Second
	// storeAnswerMax bounds the wait for a busy store, so that at least the
	// other half of replaceConfigMax is left to turn validation on.
	storeAnswerMax = replaceConfigMax / 2
	// storeCatchUpMax bounds the wait for Adj-RIB-In to store the UPDATEs this
	// plugin was already given, the progress queries included. The engine reads
	// no further UPDATE from a peer before both plugins answered its last one,
	// so the store is at most the deliveries in flight behind.
	storeCatchUpMax = 2 * time.Second
	// storeCatchUpPoll is how often a store that is behind is asked again. The
	// engine logs and accounts each question, so it is the pause bgp-rr and
	// bgp-rs leave between theirs (replayConvergenceDelay).
	storeCatchUpPoll = 20 * time.Millisecond
)

// deliveredUpdate is the newest UPDATE one live source handed this plugin.
type deliveredUpdate struct {
	address string
	msgID   uint64
}

// noteDelivered records the newest UPDATE a source handed this plugin. An
// observation that names no owner or no physical connection is skipped: the
// store reports progress for a complete original source alone, and one
// incomplete source makes it refuse the whole query. Caller MUST hold
// validationMu. Safe beside forgetDelivered.
func (rp *rPKIPlugin) noteDelivered(address string, source rpkiSource, msgID uint64) {
	if source.owner == 0 {
		return
	}
	if source.connection == 0 {
		return
	}
	rp.deliveredMu.Lock()
	defer rp.deliveredMu.Unlock()
	if rp.delivered == nil {
		rp.delivered = make(map[rpkiSource]deliveredUpdate)
	}
	if msgID > rp.delivered[source].msgID {
		rp.delivered[source] = deliveredUpdate{address: address, msgID: msgID}
	}
}

// forgetDelivered drops an ended connection, or every connection of a removed
// peer. It takes deliveredMu alone, so a config transition that holds
// validationMu while it waits for that source sees a DOWN that reaches this
// plugin (handlePeerDown says which one does not). Safe for concurrent use.
func (rp *rPKIPlugin) forgetDelivered(source rpkiSource, ownerRemoved bool) {
	rp.deliveredMu.Lock()
	defer rp.deliveredMu.Unlock()
	if !ownerRemoved {
		delete(rp.delivered, source)
		return
	}
	for known := range rp.delivered {
		if known.owner == source.owner {
			delete(rp.delivered, known)
		}
	}
}

// admitUpdate records a delivered UPDATE and reports whether validation is
// active to judge it. Both happen under validationMu, for the reason
// handleStructuredUpdate gives. Safe for concurrent use.
func (rp *rPKIPlugin) admitUpdate(address string, source rpkiSource, msgID uint64) bool {
	rp.validationMu.Lock()
	defer rp.validationMu.Unlock()
	rp.noteDelivered(address, source, msgID)
	return rp.active.Load()
}

// deliveredSources lists what the store must hold before its snapshot is
// complete, in the form its source-progress projection reads.
func (rp *rPKIPlugin) deliveredSources() ([]ribevents.ReplaySource, error) {
	rp.deliveredMu.Lock()
	defer rp.deliveredMu.Unlock()
	sources := make([]ribevents.ReplaySource, 0, len(rp.delivered))
	for source, update := range rp.delivered {
		address, err := netip.ParseAddr(update.address)
		if err != nil {
			return nil, fmt.Errorf("rpki: delivered UPDATE names no peer address: %w", err)
		}
		sources = append(sources, ribevents.ReplaySource{
			Address: address, PeerOwner: source.owner, ConnectionID: source.connection, MessageID: update.msgID,
		})
	}
	return sources, nil
}

// awaitStoreAnswer waits until Adj-RIB-In answers one command, and MUST run
// with no lock held. The store runs its commands one at a time, so a slow one
// ahead of the activation would otherwise hold validationMu, and with it every
// peer whose UPDATE waits for this plugin, for as long as it runs. UPDATEs flow
// during this wait when bgp-rpki runs in the daemon. A forked bgp-rpki takes its
// UPDATEs in the loop that runs the config change, so they wait for both.
//
// It reports whether the store can be asked what it holds. False means the
// store refused a question that names no source, as it does when it is not
// running: asking it about the delivered UPDATEs would be refused each time.
// Either way the activation's own command decides whether validation starts.
func (rp *rPKIPlugin) awaitStoreAnswer() bool {
	ctx, cancel := context.WithTimeout(context.Background(), storeAnswerMax)
	defer cancel()
	_, _, err := rp.dispatchCommand(ctx, ribevents.ReplayRoutesCommand,
		netip.IPv4Unspecified().String(), "0", ribevents.ReplaySourceProgressArgument, "[]")
	if err == nil {
		return true
	}
	if ctx.Err() != nil {
		rp.reportStoreUnready("rpki: the received-route store gave no answer within "+storeAnswerMax.String()+"; "+
			"UPDATEs from every peer wait for it while validation starts", err)
		return true
	}
	rp.reportStoreUnready("rpki: the received-route store cannot say which UPDATEs it holds; "+
		"a route it stores late stays pending until the validation timeout admits it unvalidated", err)
	return false
}

// reportStoreUnready logs and raises what awaitStoreAnswer met.
func (rp *rPKIPlugin) reportStoreUnready(detail string, cause error) {
	reportErr := rp.raiseVerdictUndelivered("enable-validation", detail+" ("+cause.Error()+")")
	logger().Warn(detail,
		"code", codeDoctorRPKIVerdictUndelivered,
		"fix", fixShowDoctor,
		"error", cause,
		issuequeue.Outcome(reportErr))
}

// awaitDeliveredStored waits until Adj-RIB-In holds every UPDATE already
// delivered to this plugin, and MUST run before the validation gate opens. It
// returns within storeCatchUpMax whatever the store does: the bound ends a
// query in flight too, in process and forked alike, because both transports
// return to the caller when its context ends. A query that fails says nothing
// about the other sources, so it is asked again until the bound. A store that
// is not running ends the wait at once: enable-validation meets the same
// absence and reports it.
//
// The engine delivers one UPDATE to the two plugins through separate queues.
// This plugin can therefore have dropped an UPDATE, or judged it under the
// policy being replaced, that Adj-RIB-In stores only after the gate opened. Its
// routes are then in no snapshot and no later UPDATE repeats them, so they stay
// pending until the validation timeout admits them unvalidated.
//
// Caller MUST hold validationMu: a later UPDATE waits on it and is judged under
// the new policy, so the set waited for does not grow.
func (rp *rPKIPlugin) awaitDeliveredStored(ctx context.Context) {
	bounded, cancel := context.WithTimeout(ctx, storeCatchUpMax)
	defer cancel()
	poll := time.NewTicker(storeCatchUpPoll)
	defer poll.Stop()
	var failure error
	for {
		sources, err := rp.deliveredSources()
		if err == nil {
			if len(sources) == 0 {
				return
			}
			var covered bool
			covered, err = ribevents.ReadReplaySourceProgress(bounded, rp.dispatchCommand, sources[0].Address.String(), sources)
			if covered {
				return
			}
			if errors.Is(err, ribevents.ErrReplayStoreAbsent) {
				return
			}
		}
		// A query the bound ended is the lateness itself, not a cause of it.
		if bounded.Err() == nil {
			failure = err
		}
		select {
		case <-poll.C:
		case <-bounded.Done():
			rp.reportStoreBehind(len(sources), failure)
			return
		}
	}
}

// reportStoreBehind says that validation starts with routes the store has not
// confirmed. Validation still starts: refusing it would leave every route
// unvalidated instead of the few that are late. failure is the last refusal the
// store gave to a progress query, or nil when it answered or was cut off. A
// source can also have ended with its DOWN still queued (handlePeerDown), which
// this plugin cannot tell from a late store.
func (rp *rPKIPlugin) reportStoreBehind(sources int, failure error) {
	detail := "rpki: the received-route store has not confirmed every UPDATE already delivered; " +
		"a late route stays pending until the validation timeout admits it unvalidated, " +
		"and a peer whose session has just ended has none"
	if failure != nil {
		detail += " (" + failure.Error() + ")"
	}
	reportErr := rp.raiseVerdictUndelivered("enable-validation", detail)
	logger().Warn(detail,
		"code", codeDoctorRPKIVerdictUndelivered,
		"fix", fixShowDoctor,
		"sources", sources,
		issuequeue.Outcome(reportErr))
}

// dispatchCommand is the sdk.Plugin dispatch in the shape ribevents reads.
func (rp *rPKIPlugin) dispatchCommand(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
	return rp.plugin.DispatchCommandArgs(ctx, command, args, "")
}

type configRouteSnapshot struct {
	Retained     bool   `json:"gr-retained"`
	PeerOwner    uint64 `json:"peer-owner,string"`
	ConnectionID uint64 `json:"connection-id,string"`
	Peer         string `json:"peer"`
	PeerName     string `json:"peer-name"`
	PeerGroup    string `json:"peer-group"`
	PeerAS       uint32 `json:"peer-as"`
	LocalAS      uint32 `json:"local-as"`
	Family       string `json:"family"`
	Prefix       string `json:"prefix"`
	Attributes   string `json:"attr-hex"`
	PathID       uint32 `json:"path-id"`
	MsgID        uint64 `json:"msg-id"`
}

// revalidateConfigSnapshot is a config-time replay of authoritative received
// data, not of prior acceptance decisions or outbound modified attributes.
// MsgID remains the received UPDATE generation; Adj-RIB-In rejects a snapshot
// overtaken by a newer UPDATE or its already buffered decision.
func (rp *rPKIPlugin) revalidateConfigSnapshot(ctx context.Context, data json.RawMessage) error {
	var snapshot struct {
		Routes []configRouteSnapshot `json:"routes"`
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("rpki: decode retained route snapshot: %w", err)
	}
	batch := make([]validationRequest, 0, maxBatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		_, err := rp.plugin.BatchValidate(ctx, rp.buildDecisions(batch))
		batch = batch[:0]
		return err
	}
	v4, v6 := rp.cache.Count()
	updates := make(map[rpkiUpdateKey]*rpkiUpdateResults)
	for _, route := range snapshot.Routes {
		fam, ok := family.LookupFamily(route.Family)
		if !ok {
			return fmt.Errorf("rpki: retained route has unknown family %q", route.Family)
		}
		raw, err := hex.DecodeString(route.Attributes)
		if err != nil || len(raw) == 0 {
			return errors.New("rpki: retained route has invalid raw attributes")
		}
		attrs := attribute.NewAttributesWire(raw, bgpctx.APIContextID)
		path := rpkiASPathFromWire(attrs)
		originAS := rpkiOriginASFromASPath(path, route.LocalAS)
		origin := rp.cache.Validate(route.Prefix, originAS)
		aspa := aspaStateNone
		var normalized []uint32
		mode := rp.aspaModeForPeer(route.Peer, route.PeerName, route.PeerGroup)
		neighbor := rp.aspaNeighborForPeer(route.Peer, route.PeerName, route.PeerGroup, route.PeerAS)
		if rp.aspaEnabled.Load() && aspaAppliesTo(fam) && route.PeerAS != route.LocalAS {
			aspa = ASPAInvalid
			if path != nil {
				aspa, normalized = aspaStateForPath(rp.aspaCache, path.Segments, mode)
				// draft-ietf-sidrops-aspa-verification Sections 5.5 and 5.6 step 2.
				aspa = rp.verifyASPANeighbor(neighbor, aspa, normalized, route.Peer)
			}
		}
		blackhole := rp.carriesAgreedBlackhole(route.Peer, route.PeerName, route.PeerGroup, attrs)
		noLLGR := rpkiCarriesBlackhole(attrs, []attribute.Community{attribute.CommunityNoLLGR})
		key := routeKey{peerAddr: route.Peer, source: rpkiSource{owner: route.PeerOwner, connection: route.ConnectionID}, family: route.Family, prefix: route.Prefix, pathID: route.PathID}
		tracked := originRoute{
			peerGroup: route.PeerGroup, peerName: route.PeerName, peerASN: route.PeerAS,
			originAS: originAS, state: origin, aspaState: aspa, blackhole: blackhole, noLLGR: noLLGR, retained: route.Retained,
			msgID: route.MsgID, unavailable: v4+v6 == 0,
		}
		rp.originTracker.Track(key, tracked)
		collectRPKIUpdate(updates, key, tracked)
		if aspa != aspaStateNone {
			rp.aspaTracker.Track(trackedRoute{
				key: key, noLLGR: noLLGR, retained: route.Retained, peerName: route.PeerName, peerGroup: route.PeerGroup, peerASN: route.PeerAS,
				msgID: route.MsgID, path: normalized, aspaState: aspa, mode: mode,
				neighbor: neighbor,
			})
		}
		batch = append(batch, validationRequest{
			peerAddr: route.Peer, peerGroup: route.PeerGroup, family: route.Family, prefix: route.Prefix,
			peerName: route.PeerName, source: key.source,
			pathID: route.PathID, msgID: route.MsgID, state: origin, aspaState: aspa,
			originAS: originAS, blackhole: blackhole, generation: rp.validationGeneration.Load(),
		})
		if len(batch) == maxBatchSize {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	// Startup can miss the first live UPDATE. Publish its retained verdicts
	// together: the decorator consumes only one secondary per peer and MsgID.
	rp.emitRPKIUpdates(updates)
	return nil
}
