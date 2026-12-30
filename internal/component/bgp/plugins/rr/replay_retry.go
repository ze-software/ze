// Design: docs/architecture/plugin/rib-storage-design.md -- finite replay reconciliation.
// Related: rr.go -- failed reads and failed output have distinct outcomes.
// Related: replay_run.go -- the run that a repeat goes on from.
package rr

import (
	"errors"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// storedAdmissionError proves this complete page failed before its one output
// request was dispatched. Its current eligibility may safely be read again;
// it never proves an attempted writer joined. The zero value is invalid.
type storedAdmissionError struct{ cause error }

func (e *storedAdmissionError) Error() string { return e.cause.Error() }
func (e *storedAdmissionError) Unwrap() error { return e.cause }

// optionalReceiveReadError proves a receive-store eligibility read could not run
// because no receive-store eligibility gate was announced. The other routes of the
// page and the later pages still go out, but the replay has missed a route, so it
// is not reported as ready (replayRun.relay).
type optionalReceiveReadError struct{ cause error }

func (e *optionalReceiveReadError) Error() string { return e.cause.Error() }
func (e *optionalReceiveReadError) Unwrap() error { return e.cause }

// eligibilityReadError is an eligibility read that was refused, could not be read
// or was not answered in time, before any output of its page. The zero value is
// invalid.
type eligibilityReadError struct{ cause error }

func (e *eligibilityReadError) Error() string { return e.cause.Error() }
func (e *eligibilityReadError) Unwrap() error { return e.cause }

// peerReplayDebt belongs to one current actor, not process error history.
// Successful pages have joined; the repeat reads on from the last of them
// (replayWalk, startOwedReplays). A route relay whose outcome is unknown is kept apart
// (unsettledWork) and MUST be settled before the repeat can run. A failed End-of-RIB
// request or report is owed here alone, because neither carries a route.
type peerReplayDebt struct {
	target        peerTarget
	initialReplay uint64
	cause         error
}

// rememberReplay records how the replay toward target ended. A cause is owed a
// repeat, and is reported when none was owed before. A nil cause clears what was owed.
func (rr *routeReflector) rememberReplay(target peerTarget, initialReplay uint64, cause error) {
	owed, recorded := rr.oweReplay(target, initialReplay, cause)
	if !recorded {
		return
	}
	if cause == nil {
		return
	}
	if owed {
		logFailedRepeat(target, cause)
		return
	}
	rr.reportReplayFailure(target, cause)
}

// oweReplay is rememberReplay without the report. owed says that a repeat was owed
// already. recorded is false when the session of target is over.
//
// The live changes need no lane after the first run (awaitingSessionReady). A replay
// can miss its report for good, or owe it for as long as a store refuses, and the
// engine's fence falls long before that. While it is up, the engine queues a live
// change for that client and answers at once.
func (rr *routeReflector) oweReplay(target peerTarget, initialReplay uint64, cause error) (owed, recorded bool) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	state := rr.peers[target.identity]
	if state == nil {
		return false, false
	}
	if !state.Up {
		return false, false
	}
	if state.DestinationSession != target.session {
		return false, false
	}
	if state.ReplayGen != target.generation {
		return false, false
	}
	owed = state.replayDebt != nil
	state.awaitingSessionReady = false
	if cause == nil {
		state.replayDebt = nil
		state.replayWalk = replayWalk{}
		return owed, true
	}
	state.replayDebt = &peerReplayDebt{target: target, initialReplay: initialReplay, cause: cause}
	if rr.downCtx != nil {
		rr.replayRepeat.Owe(rr.downCtx, rr.repeatOwed)
	}
	return owed, true
}

// repeatOwed starts the owed repeats and reports whether a client still owes one,
// which it does until its repeat has ended well. It runs after a pause while a repeat
// is owed (ribevents.ReplayRepeat), because a quiet network brings neither of the
// events that call startOwedReplays.
func (rr *routeReflector) repeatOwed() bool {
	rr.startOwedReplays()
	return rr.replayOwed()
}

// logFailedRepeat notes that a repeat failed again. Every received UPDATE can start one,
// so a store that refuses at once would fill the log and the recent errors. The problem
// was reported at its first failure, and the doctor row has the cause of the last one.
func logFailedRepeat(target peerTarget, cause error) {
	logger().Debug("bgp-rr: the repeat of a peer-up replay failed again", "peer", target.identity.address, "error", cause)
}

// reportReplayFailure raises and logs the error of a replay that failed.
func (rr *routeReflector) reportReplayFailure(target peerTarget, cause error) {
	peerAddr := target.identity.address.String()
	var tb textbuf.Buffer
	tb.Str("bgp-rr: peer-up replay for peer ").Str(peerAddr).
		Str(" failed (").Err(cause).
		Str("); ").Str(replayFailureEffect(cause))
	msg := tb.String()
	fix := replayFailureFix(rr.networkInstance, target.identity, cause)
	reportErr := rr.raiseTransientError(replayDoctorCode, peerAddr, msg, fix)
	logger().Warn(msg,
		"code", replayDoctorCode,
		"peer", peerAddr,
		"error", cause,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// startOwedReplays starts one repeat for each client whose replay is owed again and
// that has none due or running. A settlement calls it at its end, and so does the
// reflection of a received UPDATE. It waits for no repeat: each one is a lifecycle of
// its own client, like the replay at the peer-up, under the lifetime of the plugin
// (downCtx), and replays.stop joins it. A repeat that fails again is owed again, and
// raises no second error. Its caller is not told. Safe for concurrent use.
//
// It starts nothing while the outcome of a write is unknown.
func (rr *routeReflector) startOwedReplays() {
	if !rr.replayOwed() {
		return
	}
	if rr.unsettledWork() != nil {
		return
	}
	rr.mu.Lock()
	var owed []*peerReplayDebt // one for each client at most
	for _, state := range rr.peers {
		if !state.Up {
			continue
		}
		if state.replayDebt == nil {
			continue
		}
		if state.replayStarting {
			continue
		}
		if state.replayCalls > 0 {
			continue
		}
		state.replayStarting = true
		owed = append(owed, state.replayDebt)
	}
	rr.mu.Unlock()
	for _, debt := range owed {
		rr.launchReplay(debt.target, debt.initialReplay)
	}
}

// replayOwed reports whether a client owes a repeat. It keeps the reflection of an
// UPDATE, which asks each time, off the write lock.
func (rr *routeReflector) replayOwed() bool {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	for _, state := range rr.peers {
		if state.replayDebt != nil {
			return true
		}
	}
	return false
}

// pinPeerReplay MUST precede replay I/O and MUST pair with finishPeerReplay.
// The current tuple check and actor pin are atomic with normal DOWN retirement.
func (rr *routeReflector) pinPeerReplay(target peerTarget) (*peerState, bool) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	state := rr.peers[target.identity]
	if state == nil {
		return nil, false
	}
	if !state.Up {
		return nil, false
	}
	if state.DestinationSession != target.session {
		return nil, false
	}
	if state.ReplayGen != target.generation {
		return nil, false
	}
	state.replayCalls++
	state.replayStarting = false
	return state, true
}

// finishPeerReplay MUST follow each successful pin exactly once, after final
// marker/readiness completion has been recorded. Its empty existing-worker
// prune keeps no completed actor history; source retention remains separate.
func (rr *routeReflector) finishPeerReplay(source peerIdentity, state *peerState) {
	rr.mu.Lock()
	state.replayCalls--
	retire := false
	if rr.peers[source] == state {
		if !state.Up {
			if !state.Leased {
				retire = state.replayCalls == 0
			}
		}
	}
	rr.mu.Unlock()
	rr.retryClientValidation(source)
	if retire {
		rr.oweCleanup(source)
		if !rr.enqueueDeparture(source, make(map[withdrawalKey]withdrawalInfo)) {
			rr.noteWorkFailure("finished original replay cleanup", errors.New("departure worker stopped before actor retirement"))
		}
	}
}
