// Design: docs/architecture/bgp/structural-forwarding.md -- validation-triggered reflection
// RFC: standards/rfc/short/rfc8955.md -- Section 6, unicast-triggered revalidation
// Detail: validation_lane.go -- the queue of changes and the worker of each client
// Related: source_policy.go -- each source-policy phase waits for the lanes (settleValidation)
package rr

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// validationRelayTimeout is how long the relay of one change to one client may take,
// the question to the store included. The engine queues a change for a client behind its
// replay fence and answers at once. Only an announcement of a source whose session has
// ended stays with the relay, for the whole of it while the fence is up.
const validationRelayTimeout = 10 * time.Second

// validationJoinMax is how long the settlement before a purge waits for the changes
// that are queued. With the one relay of each lane that is already with the engine
// (validationRelayTimeout) it stays below the 29 seconds of a settlement.
const validationJoinMax = 5 * time.Second

// startValidation MUST be paired with the returned stop function before closing
// the SDK connection, and MUST be called before events or source-policy phases
// run (in Stage 2 OnConfigure after Stage 1 succeeds): it publishes the queue
// settleValidation and validationChanged read. The lanes of the clients start with
// the first change (startLanesLocked).
func (rr *routeReflector) startValidation(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	q := &validationQueue{
		ctx:    ctx,
		latest: make(map[ribevents.ValidationRoute]uint64),
		lanes:  make(map[peerIdentity]*validationLane),
	}
	rr.validation = q
	return func() {
		q.mu.Lock()
		q.stopped = true
		q.mu.Unlock()
		cancel()
		q.workers.Wait()
	}
}

// validationChanged queues a bgp-rib/validation-change batch for the lane of each
// client and returns. It MUST NOT wait for a lane: the RPC of a lane may need the
// receive-store command handler that published the notification.
func (rr *routeReflector) validationChanged(routes []ribevents.ValidationRoute) {
	q := rr.validation
	if q == nil {
		var tb textbuf.Buffer
		tb.Str("bgp-rr: validation-change for ").Int(int64(len(routes))).
			Str(" routes arrived before the revalidation worker started and was dropped; target peers may keep stale route eligibility")
		msg := tb.String()
		reportErr := rr.raiseTransientError(codeDoctorBGPValidationRelayFailed, rrPluginName, msg, replayDoctorFix)
		logger().Warn("bgp-rr: validation-change before the revalidation worker started, dropped",
			"code", codeDoctorBGPValidationRelayFailed,
			"routes", len(routes),
			"fix", replayDoctorFix,
			issuequeue.Outcome(reportErr))
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	rr.startLanesLocked(q)
	q.addLocked(routes)
	for _, lane := range q.lanes {
		lane.retry = true
		lane.signal()
	}
}

// joinValidation waits until each lane has gone once through what it held at the call.
// A lane whose last pass failed is passed over, or asked again when retry is set. That
// leaves out a client whose relay ran out of time: it would only wait again. The answer
// is false when ctx ended first.
func (rr *routeReflector) joinValidation(ctx context.Context, retry bool) bool {
	q := rr.validation
	// refuse-by-default: guards startValidation -- before it runs no lane exists, so no revalidation can be queued
	if q == nil {
		return true
	}
	type barrier struct{ passed, ended <-chan struct{} }
	q.mu.Lock()
	barriers := make([]barrier, 0, len(q.lanes))
	for _, lane := range q.lanes {
		if retry {
			if !isValidationTimeout(lane.failed) {
				lane.retry = true
			}
		}
		passed := make(chan struct{})
		lane.settles = append(lane.settles, passed)
		lane.signal()
		barriers = append(barriers, barrier{passed: passed, ended: lane.ended})
	}
	q.mu.Unlock()
	for _, lane := range barriers {
		select {
		case <-lane.passed:
		case <-lane.ended:
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// settleValidation returns once every revalidation that was queued when it was called
// has been relayed, for a source-policy phase: a ValidationChange the receive store
// published is queued for the lanes, so an event drain does not settle it. It asks
// again for each change that failed, and refuses when one fails still, when the lanes
// stopped or when ctx ended first.
//
// It passes over a client whose relay ran out of time. The changes of that client stay
// owed. They need no place before the phase: the engine reads the verdict and the
// policy epoch again when it takes them.
func (rr *routeReflector) settleValidation(ctx context.Context) error {
	q := rr.validation
	// refuse-by-default: guards startValidation -- before it runs no lane exists, so no revalidation can be queued
	if q == nil {
		return nil
	}
	if !rr.joinValidation(ctx, true) {
		return errors.New("its revalidation relays did not reach the engine before the source-policy deadline: " +
			ctx.Err().Error())
	}
	if q.ctx.Err() != nil {
		return errors.New("the revalidation workers stopped before they relayed their queued paths")
	}
	for _, failed := range q.failures() {
		if !isValidationTimeout(failed) {
			return failed
		}
	}
	return rr.unsettledWork()
}

// retryValidation starts another pass of each lane that still owes a change, and does
// not wait for it. The settlement of events calls it at its end.
func (rr *routeReflector) retryValidation() {
	q := rr.validation
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, lane := range q.lanes {
		lane.retry = true
		lane.signal()
	}
}

// retryClientValidation is retryValidation for one client. The end of its replay calls
// it: the report of that replay lowers the fence that the announcement of an ended
// source ran out of time behind.
func (rr *routeReflector) retryClientValidation(client peerIdentity) {
	q := rr.validation
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if lane := q.lanes[client]; lane != nil {
		lane.retry = true
		lane.signal()
	}
}

// validationTimeoutError is a relay that had no answer within validationRelayTimeout:
// the client or the store is slow, or the relay announces a route of an ended source to
// a client behind its replay fence. The zero value is invalid.
type validationTimeoutError struct{ cause error }

func (e *validationTimeoutError) Error() string { return e.cause.Error() }
func (e *validationTimeoutError) Unwrap() error { return e.cause }

func isValidationTimeout(err error) bool {
	_, timedOut := errors.AsType[*validationTimeoutError](err)
	return timedOut
}

// relayValidationChange relays the current state of the route of key to target, when
// target is a client that is sent the routes of that source and family.
func (rr *routeReflector) relayValidationChange(parent context.Context, target peerTarget, key ribevents.ValidationRoute) error {
	if !key.Prefix.IsValid() {
		if !ribevents.IsFlowSpec(key.Family) {
			return nil
		}
	}
	source, err := newPeerIdentity(key.Peer.String(), key.PeerOwner, key.ConnectionID)
	if err != nil {
		return err
	}
	if !rr.targetTakes(target, source, key.Family) {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, validationRelayTimeout)
	defer cancel()
	removed, err := rr.relayValidationState(ctx, target, key)
	if err != nil && removed && ctx.Err() == nil {
		// The session of the source can end while the engine takes the withdrawal,
		// which it then refuses. It takes the second one for an ended source.
		removed, err = rr.relayValidationState(ctx, target, key)
	}
	if err == nil {
		return nil
	}
	if removed && ribevents.SupersededPolicy(err) {
		// The engine took the routes of the earlier import policy from the client when
		// it replaced that policy. Trying again would be refused until the source sends
		// its next UPDATE, and would hold up each later policy change until then.
		logger().Warn("bgp-rr: removed path not withdrawn again: the import policy of its source changed",
			"code", codeDoctorBGPValidationRelayFailed, "source", key.Peer, "target", target.identity.address,
			"family", key.Family, "fix", replayDoctorFix, "error", err)
		return nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &validationTimeoutError{cause: err}
	}
	return err
}

// relayValidationState relays the state of the route of key. removed says that it was a
// withdrawal, because the store or the RIB holds the route no more.
func (rr *routeReflector) relayValidationState(ctx context.Context, target peerTarget, key ribevents.ValidationRoute) (removed bool, err error) {
	if key.Prefix.IsValid() {
		return rr.relayValidationPath(ctx, target, key)
	}
	return rr.relayValidationRule(ctx, target, key)
}

// relayValidationPath relays a unicast or multicast route. The store answers the path
// and this reflector relays it, under the `send [ update ]` grant the operator gave
// this reflector and not the store (ribevents.ReplayPathCommand).
func (rr *routeReflector) relayValidationPath(ctx context.Context, target peerTarget, key ribevents.ValidationRoute) (removed bool, err error) {
	_, err = ribevents.RelayReplayPath(ctx, rr.dispatchCommand, func(ctx context.Context, destination string, routes []rpc.StoredRoute) error {
		for i := range routes {
			if routes[i].Withdraw {
				removed = true
				rr.nameRemovedPath(&routes[i])
			}
		}
		_, relayErr := rr.relayToPeer(ctx, target, destination, routes)
		return relayErr
	},
		target.identity.address.String(), key.Peer.String(), key.Family.String(), key.Prefix.String(),
		textbuf.StringUint(uint64(key.PathID)), key.PeerOwner, key.ConnectionID)
	return removed, err
}

// relayValidationRule relays a FlowSpec rule as the selecting RIB holds it, or its
// withdrawal when the RIB holds none.
func (rr *routeReflector) relayValidationRule(ctx context.Context, target peerTarget, key ribevents.ValidationRoute) (removed bool, err error) {
	stored := rpc.StoredRoute{SourcePeer: key.Peer.String(), Family: key.Family.String(), PathID: key.PathID,
		SourceOwner: key.PeerOwner, SourceConnectionID: key.ConnectionID,
		NLRIHex: hex.EncodeToString([]byte(key.NLRI)), NLRIFraming: rpc.NLRIFramingPrefixOnly, Withdraw: true,
		ValidationChange: true}
	if path, present := ribevents.LookupFlowSpecPath(key); present {
		stored.AttrHex = hex.EncodeToString(path.Attributes)
		stored.MsgID = path.MsgID
		stored.SourcePolicyEpoch = path.SourcePolicyEpoch
		stored.SourceReceipt = path.SourceReceipt
		stored.Withdraw = false
	}
	if stored.Withdraw {
		rr.nameRemovedPath(&stored)
	} else {
		rr.fillValidationReceipt(&stored)
	}
	_, err = rr.relayToPeer(ctx, target, target.identity.address.String(), []rpc.StoredRoute{stored})
	return stored.Withdraw, err
}

// nameRemovedPath names the session whose path the store or the RIB holds no more. It
// answers no receipt for a path it dropped, and the engine withdraws nothing without
// one. This reflector knows the receipt from the last UPDATE of that session that it
// applied, also when that UPDATE took the path out of the inventory.
//
// MsgID bounds the withdrawal: it covers the versions of the path up to that message.
// Without a row in the inventory that is the last UPDATE applied, because the source
// offers no version up to it. A row can be newer than the answer, so the withdrawal
// covers only what came before it.
//
// It leaves the route without a receipt, and the reflector then sends nothing, in two
// cases. The departure of an ended source, or its retention, owns a row that is still in
// the inventory. And the engine itself takes back the routes of an import policy that
// was replaced.
func (rr *routeReflector) nameRemovedPath(route *rpc.StoredRoute) {
	if route.MsgID != 0 {
		return // The store named the version itself.
	}
	source, err := newPeerIdentity(route.SourcePeer, route.SourceOwner, route.SourceConnectionID)
	if err != nil {
		return // relayToPeer refuses the same identity, with this error.
	}
	rr.withdrawalMu.Lock()
	defer rr.withdrawalMu.Unlock()
	rr.mu.RLock()
	state := rr.peers[source]
	live := state != nil && state.Up
	rr.mu.RUnlock()
	if state == nil {
		return
	}
	if state.processedReceipt == 0 {
		return
	}
	if excluded, _ := rr.rrSourcePolicyStateLocked(source, state.processedPolicyEpoch); excluded {
		return
	}
	last := state.processedMsgID
	if info, held := rr.lookupNativeLocked(route.SourcePeer, route.SourceOwner, route.SourceConnectionID, route.Family, route.PathID, route.NLRIHex, false); held {
		if !live {
			return
		}
		last = max(info.MsgID, 1) - 1
	}
	route.SourceReceipt = state.processedReceipt
	route.SourcePolicyEpoch = state.processedPolicyEpoch
	route.MsgID = last
}

// removesPath reports whether route is the withdrawal of a removed path that names its
// session (nameRemovedPath). It needs no row of the inventory, where the UPDATE that
// withdrew the path removed it. The engine judges it again: a path that the source
// offers once more is not withdrawn.
func removesPath(route *rpc.StoredRoute) bool {
	if !route.Withdraw {
		return false
	}
	if !route.ValidationChange {
		return false
	}
	if route.SourceReceipt == 0 {
		return false
	}
	return route.MsgID != 0
}

// fillValidationReceipt reads only the exact original inventory row, without
// borrowing a current source at the same address.
func (rr *routeReflector) fillValidationReceipt(route *rpc.StoredRoute) {
	if route.SourceReceipt != 0 {
		return
	}
	rr.withdrawalMu.Lock()
	defer rr.withdrawalMu.Unlock()
	info, found := rr.lookupNativeLocked(route.SourcePeer, route.SourceOwner, route.SourceConnectionID, route.Family, route.PathID, route.NLRIHex, true)
	if !found {
		return
	}
	route.SourceReceipt = info.SourceReceipt
	route.MsgID = info.MsgID
	route.SourcePolicyEpoch = info.SourcePolicyEpoch
}

// replayFlowSpecs owns the peer-up snapshot for these families. RelayStoredRoute
// preserves source authority and rechecks generation, reflection and export policy.
//
// timer is the budget of the replay, or nil after a failed read. A written rule
// starts it again and is noted in sent, so a repeat leaves out the version that the
// client already has. The engine would count it as progress again, and the replay
// fence of the client would never fall. A rule with no message ID has no version to
// compare and is always sent.
func (rr *routeReflector) replayFlowSpecs(parent context.Context, timer *ribevents.ReplayTimer, captured peerTarget, sent map[ribevents.ValidationRoute]replayedRule) (int, error) {
	destination := captured.identity.address.String()
	ctx, cancel := context.WithTimeout(parent, updateRouteTimeout)
	defer cancel()
	replayed := 0
	for _, key := range ribevents.FlowSpecRoutes() {
		if normalizeRRInstance(key.NetworkInstance) != rr.networkInstance {
			continue
		}
		if key.PeerOwner == captured.identity.owner {
			continue
		}
		rr.mu.RLock()
		target := rr.peers[captured.identity]
		current := target != nil && target.Up && target.ReplayGen == captured.generation && target.DestinationSession == captured.session
		supported := current && target.Families[key.Family]
		rr.mu.RUnlock()
		if !current {
			break
		}
		if !supported {
			continue
		}
		path, present := ribevents.LookupFlowSpecPath(key)
		if !present {
			continue
		}
		version := replayedRule{msgID: path.MsgID, policyEpoch: path.SourcePolicyEpoch}
		if version.msgID != 0 {
			if sent[key] == version {
				continue
			}
		}
		stored := rpc.StoredRoute{SourcePeer: key.Peer.String(), SourceNetworkInstance: rr.networkInstance, Family: key.Family.String(),
			PathID: key.PathID, MsgID: path.MsgID, NLRIFraming: rpc.NLRIFramingPrefixOnly,
			SourcePolicyEpoch: path.SourcePolicyEpoch, SourceOwner: key.PeerOwner, SourceConnectionID: key.ConnectionID, SourceReceipt: path.SourceReceipt,
			NLRIHex: hex.EncodeToString([]byte(key.NLRI)), AttrHex: hex.EncodeToString(path.Attributes),
			InitialUpdate: true} // peer-up replay: passes the destination's replay fence
		bounded, cancelRelay := timer.Bound(ctx)
		written, err := rr.relayToPeer(bounded, captured, destination, []rpc.StoredRoute{stored})
		cancelRelay()
		if written {
			timer.Written()
			sent[key] = version
		}
		if err != nil {
			return replayed, err
		}
		replayed++
	}
	return replayed, nil
}

// askFlowSpecGate emits a gate-query, so the selecting RIB announces its
// flowspec-gate again for this plugin, whose subscription may have gone live
// after the RIB's first announcement (ribevents.EventGateQuery).
func (rr *routeReflector) askFlowSpecGate() error {
	// refuse-by-default: guards ribevents.EventGateQuery -- a nil plugin is a test instance with no engine, and no RIB to ask
	if rr.plugin == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), flowSpecGateQueryTimeout)
	defer cancel()
	_, err := rr.plugin.EmitEventInInstance(ctx, rr.networkInstance, ribevents.Namespace, ribevents.EventGateQuery, "", "", "{}")
	return err
}

// flowSpecGateQueryTimeout bounds the gate-query askFlowSpecGate emits.
const flowSpecGateQueryTimeout = 5 * time.Second
