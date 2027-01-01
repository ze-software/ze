// Design: docs/architecture/plugin/rib-storage-design.md -- RS original source lifetimes.
// Related: retained_settlement.go -- cleanup joins before lease release.
package rs

import (
	"context"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func (rs *routeServer) callSourceLease(ctx context.Context, key workerKey, receipt uint64, action rpc.SourceLeaseAction) error {
	input := rpc.SourceLeaseInput{SourceReceipt: receipt, PeerOwner: key.owner, Action: action}
	if rs.sourceLeaseHook != nil {
		return rs.sourceLeaseHook(ctx, input)
	}
	if rs.plugin == nil {
		return errors.New("route-server source lease has no engine connection")
	}
	_, err := rs.plugin.SourceLease(ctx, input)
	return err
}

// acquireSource runs on the ordered UPDATE admission rail, before dispatch.
// A failed acquisition grants neither live nor retained replay authority.
func (rs *routeServer) acquireSource(key workerKey, receipt uint64) error {
	if receipt == 0 {
		return errors.New("route-server UPDATE has no original source receipt")
	}
	rs.mu.RLock()
	leaseActor := rs.peers[key]
	rs.mu.RUnlock()
	if leaseActor == nil {
		return errors.New("original source actor is absent")
	}
	leaseActor.leaseMu.Lock()
	defer leaseActor.leaseMu.Unlock()
	return rs.acquireSourceLocked(key, receipt)
}

func (rs *routeServer) acquireSourceLocked(key workerKey, receipt uint64) error {
	rs.mu.RLock()
	actor := rs.peers[key]
	if actor == nil {
		rs.mu.RUnlock()
		return errors.New("route-server UPDATE has no original UP actor")
	}
	if actor.StateSeen && !actor.Up {
		rs.mu.RUnlock()
		return errors.New("route-server source admission is sealed by DOWN")
	}
	owed, prior := actor.sourceReleaseOwed, actor.sourceReceipt
	if actor.sourceLease {
		same := prior == receipt
		rs.mu.RUnlock()
		if !same {
			return errors.New("route-server physical actor changed its original source receipt")
		}
		return nil
	}
	rs.mu.RUnlock()
	ctx, cancel := context.WithTimeout(rs.replayParent(), forwardCachedTimeout)
	defer cancel()
	if owed {
		if err := rs.unknownOutputFailure(); err != nil {
			return fmt.Errorf("owner %d connection %d cannot reacquire before its unresolved original enrollment joins: %w", key.owner, key.connectionID, err)
		}
		if err := rs.callSourceLease(ctx, key, prior, rpc.SourceLeaseRelease); err != nil {
			return err
		}
		rs.mu.Lock()
		actor.sourceReleaseOwed = false
		actor.sourceReceipt = 0
		actor.sourceRetained = false
		current := rs.peers[key] == actor && (!actor.StateSeen || actor.Up)
		rs.mu.Unlock()
		if !current {
			return errors.New("route-server original source ended while its prior release joined")
		}
	}
	if err := rs.callSourceLease(ctx, key, receipt, rpc.SourceLeaseAcquire); err != nil {
		return err
	}
	rs.mu.Lock()
	actor.sourceReceipt = receipt
	actor.sourceLease = true
	current := rs.peers[key] == actor && (!actor.StateSeen || actor.Up)
	rs.mu.Unlock()
	if !current {
		return errors.New("route-server original source ended during lease acquisition")
	}
	return nil
}

func (rs *routeServer) retainSource(key workerKey) error {
	rs.mu.RLock()
	leaseActor := rs.peers[key]
	rs.mu.RUnlock()
	if leaseActor == nil {
		return nil
	}
	leaseActor.leaseMu.Lock()
	defer leaseActor.leaseMu.Unlock()
	rs.mu.RLock()
	actor := rs.peers[key]
	if actor == nil {
		rs.mu.RUnlock()
		return nil
	}
	receipt, leased, needed, already := actor.sourceReceipt, actor.sourceLease, len(actor.retainedFamilies) != 0, actor.sourceRetained
	rs.mu.RUnlock()
	if !leased || !needed || already {
		return nil
	}
	ctx, cancel := context.WithTimeout(rs.replayParent(), forwardCachedTimeout)
	defer cancel()
	if err := rs.callSourceLease(ctx, key, receipt, rpc.SourceLeaseRetain); err != nil {
		return err
	}
	rs.mu.Lock()
	actor.sourceRetained = true
	rs.mu.Unlock()
	return nil
}

// dispatchSourceUpdate owns one pending UPDATE only after worker admission.
// After success, the worker MUST call finishSourceUpdate exactly once after
// processing the admitted item. A refusal rolls back its own pending count.
func (rs *routeServer) dispatchSourceUpdate(key workerKey, item workItem, receipt uint64) error {
	rs.mu.RLock()
	leaseActor := rs.peers[key]
	rs.mu.RUnlock()
	if leaseActor == nil {
		return errors.New("original source actor is absent")
	}
	leaseActor.leaseMu.Lock()
	defer leaseActor.leaseMu.Unlock()
	rs.mu.RLock()
	sealed := len(leaseActor.cleanup) != 0
	rs.mu.RUnlock()
	if sealed {
		if err := rs.unknownOutputFailure(); err != nil {
			return fmt.Errorf("owner %d connection %d has sealed cleanup with unresolved original enrollment: %w", key.owner, key.connectionID, err)
		}
	}
	if err := rs.acquireSourceLocked(key, receipt); err != nil {
		return err
	}
	rs.mu.Lock()
	actor := rs.peers[key]
	actor.pendingUpdates++
	rs.mu.Unlock()
	if rs.workers.Dispatch(key, item) {
		return nil
	}
	rs.mu.Lock()
	actor.pendingUpdates--
	rs.mu.Unlock()
	return errors.New("original source worker admission is closed")
}

// finishSourceUpdate MUST follow each successful dispatchSourceUpdate exactly
// once, after its admitted UPDATE processing and deferred validation complete.
// It MUST NOT discharge a refused dispatch or another physical actor's item.
func (rs *routeServer) finishSourceUpdate(key workerKey) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if actor := rs.peers[key]; actor != nil && actor.pendingUpdates != 0 {
		actor.pendingUpdates--
	}
}

func (rs *routeServer) hasPendingDown(key workerKey) bool {
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	actor := rs.peers[key]
	return actor != nil && actor.downPending
}

// finishSourceDown is called only after the captured physical worker's final
// flush and close callback joined. Only the actual pre-DOWN verdict can keep
// current routes. Lease failure never falls back to a current address peer.
func (rs *routeServer) finishSourceDown(ctx context.Context, key workerKey) (*peerWithdrawals, error) {
	rs.mu.RLock()
	leaseActor := rs.peers[key]
	rs.mu.RUnlock()
	// refuse-by-default: guards settlePendingDown -- an actor already gone owes no departure, so the empty withdrawal set is the answer
	if leaseActor == nil {
		return nil, nil //nolint:nilnil // a nil peerWithdrawals is the empty withdrawal set
	}
	leaseActor.leaseMu.Lock()
	defer leaseActor.leaseMu.Unlock()
	rs.mu.RLock()
	actor := rs.peers[key]
	// refuse-by-default: guards settlePendingDown -- an actor removed while waiting for the lease owes no departure
	if actor == nil {
		rs.mu.RUnlock()
		return nil, nil //nolint:nilnil // a nil peerWithdrawals is the empty withdrawal set
	}
	if !actor.downPending {
		rs.mu.RUnlock()
		return nil, nil //nolint:nilnil // a nil peerWithdrawals is the empty withdrawal set
	}
	receipt, leased, keep, generation, alreadyRetained := actor.sourceReceipt, actor.sourceLease, actor.retainedFamilies, actor.downGeneration, actor.sourceRetained
	rs.mu.RUnlock()
	if leased && len(keep) != 0 && !alreadyRetained {
		if err := rs.callSourceLease(ctx, key, receipt, rpc.SourceLeaseRetain); err != nil {
			return nil, fmt.Errorf("retain owner %d connection %d: %w", key.owner, key.connectionID, err)
		}
	}
	rs.withdrawalMu.Lock()
	if txn := rs.sourcePolicy[key.owner]; txn != nil && txn.source == key {
		delete(rs.sourcePolicy, key.owner)
	}
	selected := rs.detachSourceWithdrawalsLocked(key.address.String(), key, leased, keep, generation)
	rs.withdrawalMu.Unlock()
	rs.mu.Lock()
	actor.downPending = false
	actor.retainedFamilies = nil
	rs.mu.Unlock()
	return selected, nil
}

// releaseEmptySource releases the exact existing lease only when no current
// membership of that original receipt remains. A failed release stays owed on
// the same actor; no completion history or synthetic lease is created.
func (rs *routeServer) releaseEmptySource(ctx context.Context, key workerKey) error {
	rs.mu.RLock()
	leaseActor := rs.peers[key]
	rs.mu.RUnlock()
	if leaseActor == nil {
		return nil
	}
	leaseActor.leaseMu.Lock()
	defer leaseActor.leaseMu.Unlock()
	rs.withdrawalMu.Lock()
	if txn := rs.sourcePolicy[key.owner]; txn != nil && txn.source == key && len(txn.pins) != 0 {
		rs.withdrawalMu.Unlock()
		return nil
	}
	if rs.hasWithdrawalForSourceLocked(key) {
		rs.withdrawalMu.Unlock()
		return nil
	}
	rs.mu.Lock()
	actor := rs.peers[key]
	if actor == nil {
		rs.mu.Unlock()
		rs.withdrawalMu.Unlock()
		return nil
	}
	receipt, ended := actor.sourceReceipt, actor.StateSeen && !actor.Up
	if actor.downPending || actor.pendingUpdates+actor.pendingAdoptions != 0 {
		rs.mu.Unlock()
		rs.withdrawalMu.Unlock()
		return nil
	}
	// Release invalidates at its producer before waiting for old writers. The
	// local actor MUST stop authorizing new work before the RPC can escape.
	if actor.sourceLease {
		actor.sourceLease = false
		actor.sourceReleaseOwed = true
	}
	owed := actor.sourceReleaseOwed
	mayEnroll := !ended
	rs.mu.Unlock()
	rs.withdrawalMu.Unlock()
	if mayEnroll {
		if err := rs.unknownOutputFailure(); err != nil {
			return fmt.Errorf("release owner %d connection %d cannot discharge unresolved live enrollment: %w", key.owner, key.connectionID, err)
		}
	}
	if owed {
		if err := rs.callSourceLease(ctx, key, receipt, rpc.SourceLeaseRelease); err != nil {
			return fmt.Errorf("release owner %d connection %d: %w", key.owner, key.connectionID, err)
		}
	}
	rs.mu.Lock()
	actor.sourceReleaseOwed = false
	actor.sourceReceipt = 0
	actor.sourceRetained = false
	if ended && rs.peers[key] == actor && len(actor.cleanup) == 0 {
		delete(rs.peers, key)
	}
	rs.mu.Unlock()
	rs.withdrawalMu.Lock()
	if ended {
		if txn := rs.sourcePolicy[key.owner]; txn != nil && txn.source == key && len(txn.pins) == 0 {
			delete(rs.sourcePolicy, key.owner)
		}
	}
	rs.withdrawalMu.Unlock()
	rs.batches.Delete(key)
	return nil
}

// recordDeparture takes ownership of entries when starting a new departure or
// merges entries into an existing unsettled departure. The caller MUST NOT
// mutate entries after calling recordDeparture.
func (rs *routeServer) recordDeparture(key workerKey, entries *peerWithdrawals) {
	rs.mu.Lock()
	actor := rs.peers[key]
	if actor == nil {
		rs.mu.Unlock()
		return
	}
	if !entries.Empty() {
		if actor.departure == nil {
			actor.departure = &sourceDeparture{routes: entries, targets: make(map[rpc.ForwardTarget]error)}
		} else {
			actor.departure.routes = mergePeerWithdrawals(actor.departure.routes, entries)
		}
		for targetKey, peer := range rs.peers {
			if targetKey.owner == key.owner || !peer.updateTarget() {
				continue
			}
			target, err := targetOf(targetKey, peer)
			if err == nil {
				actor.departure.targets[target] = nil
			}
		}
	}
	rs.mu.Unlock()
}

type sourceDeparture struct {
	routes  *peerWithdrawals
	targets map[rpc.ForwardTarget]error
}

func (rs *routeServer) recoverBound(ctx context.Context, target rpc.ForwardTarget, command, source string, owner, generation uint64) error {
	work, finish, err := rs.beginTargetOutput(ctx, []rpc.ForwardTarget{target})
	if err != nil {
		return err
	}
	defer finish()
	ctx = work
	if rs.updateRouteHook != nil {
		rs.updateRouteHook(target.Destination, command)
		return nil
	}
	meta := map[string]any{"recovery-source": source, "recovery-source-owner": fmt.Sprint(owner), "recovery-generation": fmt.Sprint(generation)}
	_, _, err = rs.plugin.UpdateRouteRequest(ctx, rpc.UpdateRouteInput{NetworkInstance: rs.networkInstance, PeerSelector: target.Destination, Command: command, Meta: meta, DestinationOwner: target.DestinationOwner, DestinationSession: target.DestinationSession})
	rs.rememberUnknownOutput([]rpc.ForwardTarget{target}, err)
	return err
}

// settleDeparture reuses the existing current native inventory and immutable
// original target set. Failed targets stay owed; a same-address successor never
// receives the old cleanup. Ended target Sessions, and those the engine refuses
// as retired before their DOWN reaches this plugin, have no remaining output.
func (rs *routeServer) settlePendingDown(ctx context.Context, key workerKey) error {
	rs.mu.RLock()
	actor := rs.peers[key]
	rs.mu.RUnlock()
	if actor == nil {
		return nil
	}
	actor.nativeMu.Lock()
	defer actor.nativeMu.Unlock()
	entries, err := rs.finishSourceDown(ctx, key)
	if err != nil {
		return err
	}
	rs.recordDeparture(key, entries)
	return rs.settleDepartureLocked(ctx, key)
}

func (rs *routeServer) settleDeparture(ctx context.Context, key workerKey) error {
	rs.mu.RLock()
	nativeActor := rs.peers[key]
	rs.mu.RUnlock()
	if nativeActor == nil {
		return nil
	}
	nativeActor.nativeMu.Lock()
	defer nativeActor.nativeMu.Unlock()
	return rs.settleDepartureLocked(ctx, key)
}

// settleDepartureLocked sends what the source of key still owes to each target. A
// target that fails stays owed and keeps the departure from no other one. The source
// is released only when no target failed. The caller MUST hold the source actor's
// nativeMu.
func (rs *routeServer) settleDepartureLocked(ctx context.Context, key workerKey) error {
	rs.mu.RLock()
	actor := rs.peers[key]
	if actor == nil {
		rs.mu.RUnlock()
		return nil
	}
	owed := actor.departure
	rs.mu.RUnlock()
	if owed != nil {
		rs.mu.RLock()
		targets := make([]rpc.ForwardTarget, 0, len(owed.targets))
		for target := range owed.targets {
			targets = append(targets, target)
		}
		rs.mu.RUnlock()
		peerAddr := key.address.String()
		var commands []departureCommand
		commandsBuilt := false
		var failed error
		for _, target := range targets {
			// A request that starts after the end of ctx would leave an unknown
			// outcome at a client that was never asked. It stays owed instead.
			if err := ctx.Err(); err != nil {
				failed = errors.Join(failed, err)
				break
			}
			rs.mu.RLock()
			current := false
			for targetKey, peer := range rs.peers {
				if targetKey.owner == target.DestinationOwner && peer.DestinationSession == target.DestinationSession && peer.Up {
					current = true
					break
				}
			}
			rs.mu.RUnlock()
			if current {
				if !commandsBuilt {
					commands = buildDepartureCommandsFromPeer(owed.routes)
					commandsBuilt = true
				}
				if err := rs.sendDepartureTo(ctx, peerAddr, owed, target, commands); err != nil {
					failed = errors.Join(failed, err)
					continue
				}
			}
			rs.mu.Lock()
			delete(owed.targets, target)
			rs.mu.Unlock()
		}
		if failed != nil {
			return failed
		}
		rs.mu.Lock()
		if actor.departure == owed {
			actor.departure = nil
		}
		rs.mu.Unlock()
	}
	return rs.releaseEmptySource(ctx, key)
}

// sendDepartureTo sends one source's departure to one target this plugin still
// sees live. A failure stays owed on the target and is returned. The engine can
// retire the target session before this plugin sees its DOWN: its refusal is
// then a definite non-delivery, because nothing reached the session and its
// Adj-RIB-Out ended with it, so nothing stays owed and nil is returned.
// The caller MUST hold the source actor's nativeMu.
func (rs *routeServer) sendDepartureTo(ctx context.Context, peerAddr string, owed *sourceDeparture, target rpc.ForwardTarget, commands []departureCommand) error {
	err := rs.sendDepartureCommands(ctx, peerAddr, commands, []rpc.ForwardTarget{target})
	if err == nil {
		return nil
	}
	if errors.Is(err, rpc.ErrTargetSessionRetired) {
		return nil
	}
	rs.mu.Lock()
	owed.targets[target] = err
	rs.mu.Unlock()
	return fmt.Errorf("native target %s owner %d session %d: %w", target.Destination, target.DestinationOwner, target.DestinationSession, err)
}

// dropEndedUnknownOutputs forgets each unknown outcome whose target session is
// no longer live. The engine refuses every write to a retired session, so no
// writer can still deliver to it, and a later session of the same peer has
// another DestinationSession and so another target. Safe for concurrent use;
// it takes outputMu and mu in turn, never one inside the other.
func (rs *routeServer) dropEndedUnknownOutputs() {
	rs.outputMu.Lock()
	if len(rs.unknownOutputs) == 0 {
		rs.outputMu.Unlock()
		return
	}
	targets := make([]rpc.ForwardTarget, 0, len(rs.unknownOutputs))
	for target := range rs.unknownOutputs {
		targets = append(targets, target)
	}
	rs.outputMu.Unlock()
	for _, target := range targets {
		if rs.targetLive(target) {
			continue
		}
		rs.outputMu.Lock()
		delete(rs.unknownOutputs, target)
		rs.outputMu.Unlock()
	}
}

// beginTargetOutput enrolls an actual bound engine call before it can escape.
// Route-bearing relay callers separately hold current membership through this
// enrollment. After success, the caller MUST invoke the returned finish exactly
// once after the final engine call and result classification, including unknown
// debt. A refusal returns no completion obligation.
func (rs *routeServer) beginTargetOutput(ctx context.Context, targets []rpc.ForwardTarget) (context.Context, func(), error) {
	done := make(chan struct{})
	work, admitted := rs.outputs.begin(ctx, done)
	if !admitted {
		return nil, nil, errors.New("original bound output was not admitted before process stop")
	}
	rs.outputMu.Lock()
	if rs.outputTargets == nil {
		rs.outputTargets = make(map[chan struct{}][]rpc.ForwardTarget)
	}
	rs.outputTargets[done] = append([]rpc.ForwardTarget(nil), targets...)
	rs.outputMu.Unlock()
	// finish MUST follow this successful beginTargetOutput exactly once, after
	// the final engine call and its result classification have completed.
	finish := func() {
		rs.outputMu.Lock()
		delete(rs.outputTargets, done)
		rs.outputMu.Unlock()
		rs.outputs.finish(done)
	}
	return work, finish, nil
}

type relayFailureKey struct {
	target rpc.ForwardTarget
	native withdrawalKey
}

// definiteOutputError is a typed receipt classification, never an inference
// from a generic error, its text, or the absence of CancellationUnsettledError.
// A joined writer, a refusal before dispatch, and the engine's refusal of a
// retired target session each leave no output whose outcome is unknown.
func definiteOutputError(err error) bool {
	if err == nil {
		return true
	}
	if _, joined := errors.AsType[*rpc.CachedWriteJoinedError](err); joined {
		return true
	}
	if _, notDispatched := errors.AsType[*rpc.CachedWriteNotDispatchedError](err); notDispatched {
		return true
	}
	return errors.Is(err, rpc.ErrTargetSessionRetired)
}

func (rs *routeServer) rememberUnknownOutput(targets []rpc.ForwardTarget, cause error) {
	if definiteOutputError(cause) {
		return
	}
	rs.outputMu.Lock()
	defer rs.outputMu.Unlock()
	if rs.unknownOutputs == nil {
		rs.unknownOutputs = make(map[rpc.ForwardTarget]error)
	}
	for _, target := range targets {
		rs.unknownOutputs[target] = cause
	}
}

// unknownOutputFailure answers the first unknown outcome toward a live target
// session. An entry whose target session ended is dropped first: nothing can
// still reach that session, and its Adj-RIB-Out ended with it.
func (rs *routeServer) unknownOutputFailure() error {
	rs.dropEndedUnknownOutputs()
	rs.outputMu.Lock()
	defer rs.outputMu.Unlock()
	for target, cause := range rs.unknownOutputs {
		return fmt.Errorf("output completion unknown at %s owner %d session %d; join the original connection before retrying cleanup: %w", target.Destination, target.DestinationOwner, target.DestinationSession, cause)
	}
	return nil
}

func (rs *routeServer) rememberRelayResult(target rpc.ForwardTarget, routes []rpc.StoredRoute, cause error) {
	rs.rememberUnknownOutput([]rpc.ForwardTarget{target}, cause)
	superseded := ribevents.SupersededPolicy(cause)
	rs.withdrawalMu.Lock()
	defer rs.withdrawalMu.Unlock()
	for i := range routes {
		route := &routes[i]
		txn := rs.sourcePolicy[route.SourceOwner]
		if txn == nil {
			continue
		}
		if txn.source.connectionID != route.SourceConnectionID {
			continue
		}
		key, err := storedKey(*route, false)
		if err != nil {
			continue
		}
		named := relayFailureKey{target: target, native: key}
		if cause == nil {
			delete(txn.relayFailures, named)
			continue
		}
		if superseded && settledOutsidePolicyChange(route) {
			delete(txn.relayFailures, named)
			continue
		}
		if txn.relayFailures == nil {
			txn.relayFailures = make(map[relayFailureKey]error)
		}
		txn.relayFailures[named] = cause
	}
}

// settledOutsidePolicyChange reports whether route, which the engine refused because
// its import policy was replaced, is settled without the transaction of that change.
// The change MUST NOT fail over it. Nothing is owed for a withdrawal: the change takes
// the route from the client. The same holds for the announcement of a validation change
// when the policy change is accepted. When it is aborted, the owners publish the paths
// that they restore, and each is relayed under the new epoch. A route of a peer-up
// replay stays owed with its replay (failReplay), whose repeat reads what the change
// left. The announcement of any other offer is still owed.
func settledOutsidePolicyChange(route *rpc.StoredRoute) bool {
	if route.Withdraw {
		return true
	}
	if route.ValidationChange {
		return true
	}
	return route.InitialUpdate
}

func (rs *routeServer) targetLive(target rpc.ForwardTarget) bool {
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	for key, actor := range rs.peers {
		if key.owner == target.DestinationOwner && actor.DestinationSession == target.DestinationSession && actor.Up {
			return true
		}
	}
	return false
}

func (rs *routeServer) sourceRelayFailure(owner uint64) error {
	rs.withdrawalMu.Lock()
	defer rs.withdrawalMu.Unlock()
	txn := rs.sourcePolicy[owner]
	if txn == nil {
		return nil
	}
	for key, cause := range txn.relayFailures {
		if !rs.targetLive(key.target) {
			delete(txn.relayFailures, key)
			continue
		}
		return fmt.Errorf("source-policy owner %d connection %d output remains owed to %s owner %d session %d: %w", owner, txn.source.connectionID, key.target.Destination, key.target.DestinationOwner, key.target.DestinationSession, cause)
	}
	return nil
}

// failReplay keeps the replay of generation toward client key owed with cause, and
// raises the error event that names the client. A repeat that fails again is the same
// problem and raises none: the doctor row has its cause.
func (rs *routeServer) failReplay(key workerKey, generation uint64, cause error) {
	owed, recorded := rs.recordReplayFailure(key, generation, cause)
	if !recorded {
		return
	}
	if cause == nil {
		return
	}
	if owed {
		logger().Debug("bgp-rs: a peer-up replay that is owed failed again", "peer", key.address, "error", cause)
		return
	}
	rs.raiseReplayFailure(key, cause)
}

// repeatOwed starts the owed replays and reports whether a client still owes one,
// which it does until its repeat has ended well.
func (rs *routeServer) repeatOwed() bool {
	rs.retryCurrentReplays()
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	for _, actor := range rs.peers {
		if actor.Up && actor.replayFailure != nil {
			return true
		}
	}
	return false
}

// recordReplayFailure keeps the replay of generation toward client key owed with
// cause. owed says that it was owed already. recorded is false when the client's
// session is another one by now, and nothing is kept. An owed replay is started again
// after a pause (ribevents.ReplayRepeat).
func (rs *routeServer) recordReplayFailure(key workerKey, generation uint64, cause error) (owed, recorded bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	actor := rs.peers[key]
	if actor == nil {
		return false, false
	}
	if actor.ReplayGen != generation {
		return false, false
	}
	owed = actor.replayFailure != nil
	actor.replayFailure = cause
	if cause == nil {
		return owed, true
	}
	if rs.downCtx != nil {
		rs.replayRepeat.Owe(rs.downCtx, rs.repeatOwed)
	}
	return owed, true
}

// clearReplayFailure ends what the replay of generation toward client key owes. It
// reports false when the client's session is another one by now.
func (rs *routeServer) clearReplayFailure(key workerKey, generation uint64) bool {
	_, current := rs.recordReplayFailure(key, generation, nil)
	return current
}

// raiseReplayFailure raises the error event of a failed replay toward client key.
func (rs *routeServer) raiseReplayFailure(key workerKey, cause error) {
	peerAddr := key.address.String()
	var tb textbuf.Buffer
	tb.Str("bgp-rs: peer-up replay for peer ").Str(bgp.PeerInInstance(rs.networkInstance, peerAddr)).
		Str(" failed (").Err(cause).
		Str("); ").Str(replayFailureEffect(cause))
	_ = raiseTransientIssue(rs.issues, rpc.ReportError, lifecycleDoctorCode, peerAddr, tb.String(), replayFailureFix(rs.networkInstance, key.address, cause))
}

func (rs *routeServer) finishReplayOutput(ctx context.Context, key workerKey, generation, initial uint64) {
	if err := rs.sendEOR(ctx, key, generation, initial); err != nil {
		rs.failReplay(key, generation, err)
		return
	}
	rs.clearReplayFailure(key, generation)
}

// retryCurrentReplays starts the owed replay of each client that is up. It waits
// for none of them: a repeat is a lifecycle of its client, like the first run, so
// a slow client or a store that keeps refusing holds up no other work. A repeat
// that fails, or does not start, leaves its replay owed for the next call.
func (rs *routeServer) retryCurrentReplays() {
	rs.mu.RLock()
	var keys []workerKey
	for key, actor := range rs.peers {
		if actor.Up && actor.replayFailure != nil {
			keys = append(keys, key)
		}
	}
	rs.mu.RUnlock()
	for _, key := range keys {
		rs.retryCurrentReplay(key)
	}
}

// retryCurrentReplay starts the owed replay of client key in a goroutine of its
// own, which ends with the replay and which replays.stop cancels and joins. It
// serves the session whose replay failed, never a later one of the same address.
//
// A client has one run at a time. A failed read is recorded before its run sends
// the FlowSpec rules, which can take a minute, and before it leaves its walk on the
// actor. A repeat that started meanwhile would send the table from its start beside
// that run. So a client whose replay gate is still shut is passed over.
func (rs *routeServer) retryCurrentReplay(key workerKey) {
	rs.mu.Lock()
	actor := rs.peers[key]
	if actor == nil {
		rs.mu.Unlock()
		return
	}
	if !actor.Up {
		rs.mu.Unlock()
		return
	}
	if actor.replayFailure == nil {
		rs.mu.Unlock()
		return
	}
	if actor.replayDone != nil {
		rs.mu.Unlock()
		return
	}
	target, err := targetOf(key, actor)
	if err != nil {
		rs.mu.Unlock()
		rs.warnLifecycle("repeat of a failed peer-up replay refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "peer", key.address, "error", err)
		return
	}
	generation, cut, initial := actor.ReplayGen, actor.ForwardFrom, actor.InitialReplay
	done := make(chan struct{})
	actor.replayDone = done
	rs.mu.Unlock()
	// A run that ended since the settlement looked can have left a write whose
	// outcome is unknown. Nothing is written again before that is settled.
	if rs.offerDestinationHasUnknownOutput(target) {
		rs.endReplay(key, done)
		return
	}
	work, admitted := rs.replays.begin(rs.downCtx, done)
	if !admitted { // the plugin is stopping
		rs.endReplay(key, done)
		return
	}
	go rs.replayForPeer(context.WithValue(work, replayTargetKey{}, target), key, generation, cut, initial, done)
}

type departureWork struct {
	entries  *peerWithdrawals
	revision uint64
}

func (rs *routeServer) sendDepartureWork(key workerKey, work departureWork) {
	defer func() {
		rs.departureMu.Lock()
		if rs.departureRevisions[key] == work.revision {
			delete(rs.departureRevisions, key)
		}
		rs.departureMu.Unlock()
	}()
	rs.sendBatchedWithdrawals(key, work.entries)
}
