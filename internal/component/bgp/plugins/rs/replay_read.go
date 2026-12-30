// Design: docs/architecture/plugin/rib-storage-design.md -- failed receive-store reads of a replay.
// Related: replay_sources.go -- the wait for the sources, the first read of a replay.
// Related: server_handlers.go -- replayForPeer, whose reads run inside one replayRun.
package rs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	departedSourceReplayRetries = 10
	inFlightSourceWaitBudget    = time.Second
	inFlightSourcePollInitial   = time.Millisecond
)

// replayRun is what one run of replayForPeer knows about its time and its store.
// It belongs to that run's goroutine and is NOT safe for concurrent use.
type replayRun struct {
	// timer is the one budget of the run (ribevents.ReplayTimeBudget).
	timer *ribevents.ReplayTimer
	// answered is true once the receive store answered a call of this run. A store
	// that is gone later is a failure: the client has a part of a table that existed.
	answered bool
	walk     replayWalk
}

// replayWalk is how far the replay toward one session came. A failed run leaves it
// on the client's actor and its repeat goes on from there. The engine counts each
// written route as progress of the replay, so a repeat that fails again and sends
// the same routes each time would keep the client's replay fence up for ever.
type replayWalk struct {
	// cursor is the store sequence up to which every page was written.
	cursor uint64
	// paged is true once the engine took a stored route for this session. The cursor
	// does not say that: it also passes a page whose every route was left out.
	paged bool
	// rules holds what was sent of each FlowSpec rule. Its size is bounded by the
	// rules of the selecting RIB, and it goes when a run completes.
	rules map[ribevents.ValidationRoute]replayedRule
}

// replayedRule is the version of a rule that the client was sent. finishing says
// that a run whose reads had all succeeded sent it.
type replayedRule struct {
	msgID       uint64
	policyEpoch uint64
	finishing   bool
}

// ruleSent reports whether this run leaves out a rule of that version. After a
// failed read, a rule that was sent before is left out. The run whose reads
// succeed sends the whole set once more, and a repeat of that run leaves it out.
// A rule with no message ID has no version to compare and is always sent.
func (w *replayWalk) ruleSent(key ribevents.ValidationRoute, path ribevents.FlowSpecPath, finishing bool) bool {
	if path.MsgID == 0 {
		return false
	}
	sent, known := w.rules[key]
	if !known {
		return false
	}
	if sent.msgID != path.MsgID {
		return false
	}
	if sent.policyEpoch != path.SourcePolicyEpoch {
		return false
	}
	if finishing {
		return sent.finishing
	}
	return true
}

func (w *replayWalk) noteRule(key ribevents.ValidationRoute, path ribevents.FlowSpecPath, finishing bool) {
	if w.rules == nil {
		w.rules = make(map[ribevents.ValidationRoute]replayedRule)
	}
	w.rules[key] = replayedRule{msgID: path.MsgID, policyEpoch: path.SourcePolicyEpoch, finishing: finishing}
}

// startReplayRun starts the run of generation toward key, from where a failed run
// of the same session left off. The caller MUST pair it with keepReplayWalk.
func (rs *routeServer) startReplayRun(key workerKey, generation uint64) *replayRun {
	run := newReplayRun()
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	if actor := rs.peers[key]; actor != nil {
		if actor.ReplayGen == generation {
			run.walk = actor.replayWalk
		}
	}
	return run
}

// keepReplayWalk leaves the walk of run on the client's actor when the replay is
// still owed, and drops it when the replay is complete.
func (rs *routeServer) keepReplayWalk(run *replayRun, key workerKey, generation uint64) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	actor := rs.peers[key]
	if actor == nil {
		return
	}
	if actor.ReplayGen != generation {
		return
	}
	if actor.replayFailure == nil {
		actor.replayWalk = replayWalk{}
		return
	}
	actor.replayWalk = run.walk
}

type replayRunKey struct{}

func newReplayRun() *replayRun { return &replayRun{timer: ribevents.StartReplayTimer()} }

// replayRunOf returns the run that replayForPeer put in ctx, or a new one for a
// caller that reads a page on its own.
func replayRunOf(ctx context.Context) *replayRun {
	if run, ok := ctx.Value(replayRunKey{}).(*replayRun); ok {
		return run
	}
	return newReplayRun()
}

// storeDispatch is dispatchCommand inside the budget of run. It notes that the
// store answered.
func (rs *routeServer) storeDispatch(run *replayRun) ribevents.ReplayDispatch {
	ask := run.timer.Dispatch(rs.dispatchCommand)
	return func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
		status, data, err := ask(ctx, command, args...)
		if err == nil {
			run.answered = true
		}
		return status, data, err
	}
}

// errReplayCutNotCovered ends a replay whose store did not reach the client's cut
// within replayCatchUpBudget.
var errReplayCutNotCovered = errors.New("original peer-up replay did not cover its captured cut")

// optionalReceiveReadError marks a failed pre-output read of the receive store
// (such as checkColdRoutes before RelayStoredRoute is dispatched). Distinct from
// replayOutputError, so endFailedReplay still sends the FlowSpec rules, which need
// no store. The zero value is invalid.
type optionalReceiveReadError struct{ cause error }

func (e *optionalReceiveReadError) Error() string { return e.cause.Error() }
func (e *optionalReceiveReadError) Unwrap() error { return e.cause }

// replayOutputError marks a failed required relay, distinct from its caller's
// page read. The zero value is invalid; relayReplayRead produces it only for a
// non-nil output result. It carries no persistent history.
type replayOutputError struct{ cause error }

func (e *replayOutputError) Error() string { return e.cause.Error() }
func (e *replayOutputError) Unwrap() error { return e.cause }

// isDepartedSourceRelayError reports whether a joined relay failure came from
// an original source session going down mid-page rather than from the
// destination peer or transport. Only joined errors (every admitted write
// settled) are eligible for a bounded retry while the source's DOWN reaches
// this plugin.
func isDepartedSourceRelayError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "original cold relay source ended without retained membership") ||
		strings.Contains(msg, "source peer is not an established peer") ||
		strings.Contains(msg, "source peer is not established") ||
		strings.Contains(msg, "stored relay original source is missing or inconsistent")
}

// relayReplayRead relays one page inside the budget of the replay in ctx. A page
// of which the engine took a route starts that budget again. One that this route
// server left out as a whole does not: the engine hears nothing of it, and the
// replay fence would fall first.
func (rs *routeServer) relayReplayRead(ctx context.Context, destination string, routes []rpc.StoredRoute) error {
	run := replayRunOf(ctx)
	ctx, cancel := run.timer.Bound(ctx)
	defer cancel()
	var err error
	for attempt := range departedSourceReplayRetries + 1 {
		var written bool
		written, err = rs.relayReplayRoutes(ctx, destination, routes)
		if written {
			run.timer.Written()
			run.walk.paged = true
		}
		if err == nil {
			return nil
		}
		if _, optional := errors.AsType[*optionalReceiveReadError](err); optional {
			return err
		}
		if attempt == departedSourceReplayRetries {
			break
		}
		if !definiteOutputError(err) {
			break
		}
		if !isDepartedSourceRelayError(err) {
			break
		}
		target, ok := ctx.Value(replayTargetKey{}).(rpc.ForwardTarget)
		if !ok {
			break
		}
		if !rs.targetLive(target) {
			break
		}
		timer := time.NewTimer(replayConvergenceDelay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return &replayOutputError{cause: errors.Join(err, ctx.Err())}
		}
	}
	return &replayOutputError{cause: err}
}

// isReplayStoreAbsent reports whether err says that no running plugin serves the
// receive store's commands. ErrReplayStoreAbsent is that answer to a question
// about source progress and to a page read. The engine's bare marker is read too.
func isReplayStoreAbsent(err error) bool {
	if errors.Is(err, ribevents.ErrReplayStoreAbsent) {
		return true
	}
	return isDispatchUnknownCommand(err)
}

// endFailedReplay ends a peer-up replay that a read or a write ended with cause.
//
//   - A write that failed ends it as it is: the client keeps what was written.
//   - A run that was canceled belongs to a plugin that is stopping.
//   - A store that was absent at the first call of the run is no failure. Its table
//     ended with its process, so there is nothing stored to send: the client gets
//     its FlowSpec rules, its End-of-RIB request and its readiness. When a run
//     before this one sent the session a stored route, the client has a part of
//     that table, and the replay is dropped with no report (dropReplay).
//   - Any other failed read is reported as an error and stays owed, and
//     retryCurrentReplays starts it again. The client still gets the FlowSpec rules,
//     which come from bgp-rib and need no store. The replay is not reported as
//     ready and asks for no End-of-RIB, because the client misses stored routes:
//     RFC 4724 Section 4 puts the marker after the whole initial update. Its
//     marker leaves when the engine's replay fence falls.
func (rs *routeServer) endFailedReplay(ctx context.Context, run *replayRun, key workerKey, generation, cut, initial uint64, cause error) {
	if _, ok := errors.AsType[*replayOutputError](cause); ok {
		rs.failReplay(key, generation, cause)
		return
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		logger().Debug("peer-up replay stopped while it read the receive store", "peer", key.address, "error", cause)
		return
	}
	if !run.answered {
		if isReplayStoreAbsent(cause) {
			rs.noteReplayStore(true)
			if run.walk.paged {
				rs.dropReplay(ctx, run, key, generation, cut)
				return
			}
			rs.adjRibInMissingOnce.Do(func() {
				rs.warnLifecycle("bgp-adj-rib-in not loaded; peer-up replay limited to authorized FlowSpec routes", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix)
			})
			rs.finishReplay(ctx, run, key, generation, cut, initial)
			return
		}
	}
	cause = rs.reportFailedRead(key, generation, cut, cause)
	if err := rs.replayFlowSpecs(ctx, run, false, key, generation, cut); err != nil {
		rs.failReplay(key, generation, errors.Join(cause, err))
	}
}

// dropReplay ends a repeat whose store is gone after an earlier run sent the
// session a part of its table. The rest of that table went with the store, so no
// repeat can send it and none is owed. The replay is not reported and asks for no
// End-of-RIB: RFC 4724 Section 4 puts the marker after the whole initial update,
// and this one was never whole. A FlowSpec rule that is not written yet still goes
// out, and one that fails keeps the replay owed.
func (rs *routeServer) dropReplay(ctx context.Context, run *replayRun, key workerKey, generation, cut uint64) {
	if err := rs.replayFlowSpecs(ctx, run, false, key, generation, cut); err != nil {
		rs.failReplay(key, generation, err)
		return
	}
	if !rs.clearReplayFailure(key, generation) {
		return
	}
	peerAddr := key.address.String()
	var tb textbuf.Buffer
	msg := tb.Str("bgp-rs: the receive store stopped after peer ").Str(peerAddr).
		Str(" was sent a part of its stored routes. The rest went with the store, so nothing is sent again; ").
		Str(replayFenceEffect).String()
	reportErr := raiseTransientIssue(rs.issues, rpc.ReportError, lifecycleDoctorCode, peerAddr, msg, lifecycleDoctorFix)
	logger().Warn(msg, "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "peer", key.address,
		"source-owner", key.owner, "connection-id", key.connectionID, issuequeue.Outcome(reportErr))
}

// finishReplay sends the FlowSpec rules, asks for the End-of-RIB and reports, all
// inside the budget of run.
func (rs *routeServer) finishReplay(ctx context.Context, run *replayRun, key workerKey, generation, cut, initial uint64) {
	if err := rs.replayFlowSpecs(ctx, run, true, key, generation, cut); err != nil {
		rs.failReplay(key, generation, err)
		return
	}
	bounded, cancel := run.timer.Bound(ctx)
	defer cancel()
	rs.finishReplayOutput(bounded, key, generation, initial)
}

// reportFailedRead raises the error of a failed read, keeps the replay of client
// key owed, and returns the cause it recorded.
func (rs *routeServer) reportFailedRead(key workerKey, generation, cut uint64, cause error) error {
	if _, behind := errors.AsType[*ribevents.ReplaySourcesBehindError](cause); behind {
		cause = fmt.Errorf("the stored routes were not up to date with what the other peers had sent before this peer came up: %w", cause)
		logger().Warn("peer-up replay gave up waiting for its sources; this peer was sent no stored route",
			"code", lifecycleDoctorCode,
			"peer", key.address, "cut", cut, "error", cause,
			"fix", replayFailureFix(rs.networkInstance, key.address, cause))
		rs.failReplay(key, generation, cause)
		return cause
	}
	if errors.Is(cause, errReplayCutNotCovered) {
		rs.failReplay(key, generation, cause) // replayForPeer logged the positions
		return cause
	}
	cause = fmt.Errorf("bgp-rs could not read the stored routes for this peer, so the peer misses stored routes: %w", cause)
	logger().Warn("peer-up replay could not read the receive store; "+replayFenceEffect,
		"code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "peer", key.address, "source-owner", key.owner, "connection-id", key.connectionID, "error", cause)
	owed, recorded := rs.recordReplayFailure(key, generation, cause)
	if !recorded {
		return cause
	}
	// A repeat that fails again is the same problem. The doctor row has its cause.
	if !owed {
		rs.raiseReplayFailure(key, cause)
	}
	return cause
}

// replayFailureFix is the command line that can end the cause of client's failed
// replay. A replay that gave up on its sources needs a new session of one of them,
// which starts the count of both plugins again, and then one of the client, which
// starts a whole replay at once. Both are peers of network instance instance.
func replayFailureFix(instance string, client netip.Addr, cause error) string {
	if behind, ok := errors.AsType[*ribevents.ReplaySourcesBehindError](cause); ok {
		return resetPeerFix(instance, behind.First().String()) + " && " + resetPeerFix(instance, client.String())
	}
	return lifecycleDoctorFix
}

// replayFenceEffect says what a replay that did not report holds back. A repeat can
// end after the fence fell, when nothing is held any more, and this plugin cannot
// see the fence. So the sentence speaks only of what is still held.
const replayFenceEffect = "an End-of-RIB and later changes that are still held for it leave when the replay fence falls"

// replayFailureEffect says what a failed replay left the client without.
func replayFailureEffect(cause error) string {
	if _, ok := errors.AsType[*ribevents.ReplaySourcesBehindError](cause); ok {
		return "the peer was sent no stored route; " + replayFenceEffect
	}
	return "the peer may be missing routes learned before it came up; " + replayFenceEffect
}
