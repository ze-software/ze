// Design: docs/architecture/plugin/rib-storage-design.md -- the stored part of a peer-up replay, its cut and its failed reads
// Overview: rr.go -- replayForPeer, which starts a run and ends it
// Related: replay_retry.go -- the repeat of a failed replay, which goes on from the walk of the run before it
// Related: replay_sources.go -- the wait for the sources, the first read of a run
package rr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// replayCatchUpBudget bounds how long a replay reads on for the receive store to
// reach its cut, inside the budget of the replay. The store normally reaches it in
// one or two reads. bgp-rs has the same bound.
const replayCatchUpBudget = 5 * time.Second

// replayWalk is how far the replay toward one session came. A failed run leaves it
// on the client's actor and its repeat goes on from there, so a route that the
// client was already sent in this session is not sent again. The engine would
// count it as progress, and its replay fence would never fall.
type replayWalk struct {
	// cursor is the store sequence up to which every page was judged and written.
	cursor uint64
	// cut is taken at the first page and bounds every later one, a repeat included.
	cut ribevents.ReplayCut
	// confirmed is the highest UPDATE of a source that the store said it took in, in
	// its answer to the question about the sources. 0 stands for no such answer.
	confirmed uint64
	// stored is true once a stored route of this session may have reached the client.
	// A store that is gone later leaves the client with a part of a table.
	stored bool
	// replayed counts the routes and rules of every run. A client that was sent
	// none is asked no End-of-RIB for.
	replayed int
	// rules holds the version of each FlowSpec rule that was written. Its size is
	// bounded by the rules of the selecting RIB, and it goes with the debt.
	rules map[ribevents.ValidationRoute]replayedRule
}

// replayedRule names the version of a rule that the client was sent.
type replayedRule struct {
	msgID       uint64
	policyEpoch uint64
}

// replayRun is one run of replayForPeer. It belongs to that run's goroutine and is
// NOT safe for concurrent use.
type replayRun struct {
	rr      *routeReflector
	target  peerTarget
	sources []ribevents.ReplaySource
	// floor is the last UPDATE this plugin had processed when the client came up.
	floor uint64
	// timer is the one budget of the run (ribevents.ReplayTimeBudget).
	timer *ribevents.ReplayTimer
	// answered is true once the receive store answered a call of this run. A store
	// that is gone later is a failure: the client has a part of a table that existed.
	answered bool
	// repeated is true when an earlier run of this session failed and was reported.
	repeated bool
	walk     replayWalk
	// last is the store sequence the next read starts from.
	last uint64
	// unjudged is the first route that was left out because this plugin was not told
	// of the eligibility command. The pages after it still go out.
	unjudged error
	// relayFailure is what ended a page that was read.
	relayFailure error
}

type replayRunKey struct{}

// replayReadError is a failed read of the receive store: the question about the
// sources, a page, the eligibility of a route, or a store that did not reach the
// cut. No route was lost by a write, so the FlowSpec rules still go out. owed says
// that the replay is repeated. absent says that no running plugin serves the
// question or the page (isReplayStoreAbsent). The zero value is invalid.
type replayReadError struct {
	cause  error
	owed   bool
	absent bool
}

func (e *replayReadError) Error() string { return e.cause.Error() }
func (e *replayReadError) Unwrap() error { return e.cause }

func (rr *routeReflector) newReplayRun(target peerTarget, state *peerState) *replayRun {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	return &replayRun{rr: rr, target: target, sources: state.replaySources, floor: state.replayFloor,
		timer: ribevents.StartReplayTimer(), walk: state.replayWalk, repeated: state.replayDebt != nil}
}

// keepWalk leaves the walk on the client's actor for a repeat. It MUST be called
// before the debt that starts the repeat is recorded.
func (run *replayRun) keepWalk() {
	run.rr.mu.Lock()
	defer run.rr.mu.Unlock()
	if state := run.rr.peers[run.target.identity]; state != nil {
		state.replayWalk = run.walk
	}
}

// dispatch asks the store inside the budget of the run.
func (run *replayRun) dispatch(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
	status, data, err := run.timer.Dispatch(run.rr.dispatchCommand)(ctx, command, args...)
	if err == nil {
		run.answered = true
	}
	return status, data, err
}

// relay relays one page inside the budget of the run. A page of which the engine
// took a route starts the budget again. One that this plugin left out as a whole
// does not: the engine hears nothing of it, and the replay fence would fall first.
func (run *replayRun) relay(ctx context.Context, destination string, routes []rpc.StoredRoute) error {
	bounded, cancel := run.timer.Bound(ctx)
	defer cancel()
	written, err := run.rr.relayToPeer(bounded, run.target, destination, routes)
	if written {
		run.timer.Written()
		run.walk.stored = true
	}
	if err == nil {
		return nil
	}
	if _, untold := errors.AsType[*optionalReceiveReadError](err); untold {
		if run.unjudged == nil {
			run.unjudged = err
		}
		return nil
	}
	// The engine can have written a part of a page that it then failed.
	if _, unsent := errors.AsType[*storedAdmissionError](err); !unsent {
		run.walk.stored = true
	}
	run.relayFailure = err
	return err
}

// stored sends the stored routes the client is owed. A nil answer means that every
// one was sent or decided against, or that the session ended meanwhile. A
// *replayReadError is a read that failed. Any other error is a write that failed.
func (run *replayRun) stored(parent context.Context) error {
	ctx := context.WithValue(parent, replayRunKey{}, run)
	bounded, cancel := run.timer.Bound(ctx)
	err := run.rr.waitReplaySources(bounded, run.target, run.sources)
	cancel()
	if err != nil {
		return &replayReadError{cause: err, owed: true, absent: isReplayStoreAbsent(err)}
	}
	run.rr.mu.Lock()
	if state := run.rr.peers[run.target.identity]; state != nil {
		state.replaySources = nil
	}
	run.rr.mu.Unlock()
	for attempt := 0; ; attempt++ {
		if !run.rr.targetCurrent(run.target) {
			return nil
		}
		err := run.pages(ctx)
		if err == nil {
			return nil
		}
		// A source that ended in the middle of a page is read again from the last
		// page that was written, once this plugin has seen its DOWN.
		if !isJoinedDepartedSourceRelayError(run.relayFailure) {
			return err
		}
		if attempt == replayConvergenceMax {
			return err
		}
		if run.pause(ctx) != nil {
			return err
		}
	}
}

// pages reads the store from the end of the walk to the cut.
func (run *replayRun) pages(ctx context.Context) error {
	run.last = run.walk.cursor
	run.unjudged = nil
	run.relayFailure = nil
	progress, err := run.read(ctx)
	if err != nil {
		return run.failed(err)
	}
	// Later changes reach the client on the live path, so the replay ends at its
	// cut. An empty answer means "nothing left" only once the store has reached it.
	deadline := time.Now().Add(replayCatchUpBudget)
	for !run.reachedCut(progress.IngestedMsgID) {
		if time.Now().After(deadline) {
			return &replayReadError{cause: fmt.Errorf("the receive store did not reach UPDATE %d, the last one before this peer came up, in %s", run.walk.cut.MsgID, replayCatchUpBudget)}
		}
		if !run.rr.targetCurrent(run.target) {
			return nil
		}
		if err := run.pause(ctx); err != nil {
			return &replayReadError{cause: err}
		}
		progress, err = run.read(ctx)
		if err != nil {
			return run.failed(err)
		}
	}
	for range replayConvergenceMax {
		if run.last == 0 {
			break
		}
		if !run.rr.targetCurrent(run.target) {
			return nil
		}
		progress, err = run.read(ctx)
		if err != nil {
			return run.failed(err)
		}
		if progress.Replayed == 0 {
			break
		}
	}
	if run.unjudged != nil {
		return &replayReadError{cause: run.unjudged}
	}
	return nil
}

// reachedCut reports whether the store holds everything up to the cut. Its position
// says that it took in an UPDATE at or above the cut. Its answer about a source says
// the same of that source's last UPDATE, so either is enough. A store that takes its
// events as text confirms its sources and never moves its position.
func (run *replayRun) reachedCut(position *uint64) bool {
	if run.walk.cut.CoveredBy(position) {
		return true
	}
	return run.walk.confirmed >= run.walk.cut.MsgID
}

// read relays the pages past run.last. The first page of the replay is read with
// no cut and gives it.
func (run *replayRun) read(ctx context.Context) (ribevents.ReplayProgress, error) {
	destination := run.target.identity.address.String()
	var progress ribevents.ReplayProgress
	var err error
	if run.walk.cut.Known {
		progress, err = ribevents.RelayReplay(ctx, run.dispatch, run.relay, destination, run.last, run.walk.cut.Argument())
	} else {
		progress, run.walk.cut, err = ribevents.RelayReplayFloor(ctx, run.dispatch, run.relay, destination, run.last, run.floor)
	}
	run.walk.replayed += progress.Replayed
	if progress.LastIndex == 0 {
		return progress, err
	}
	run.last = progress.LastIndex
	if run.unjudged == nil {
		run.walk.cursor = progress.LastIndex
	}
	return progress, err
}

// failed says what the error of a read or relay means for the replay. A repeat is
// owed after a failed eligibility read. None is owed after a page that could not be
// read: the owner raises an error that asks for a new session of the client, which
// starts a whole replay (unrepeatedReplayError). A repeat would hold nobody else up,
// so that is a choice and not a need.
//
// One page read is owed all the same: the import policy of a source was being changed
// for the whole budget of the run. That change ends on its own, and the failure with it.
func (run *replayRun) failed(err error) error {
	if _, undecided := errors.AsType[*ribevents.ReplayUndecidedError](err); undecided {
		return &replayReadError{cause: err, owed: true, absent: isReplayStoreAbsent(err)}
	}
	if run.relayFailure == nil {
		return &replayReadError{cause: err, absent: isReplayStoreAbsent(err)}
	}
	if _, unread := errors.AsType[*eligibilityReadError](run.relayFailure); unread {
		return &replayReadError{cause: run.relayFailure, owed: true}
	}
	return run.relayFailure
}

func (run *replayRun) pause(ctx context.Context) error {
	bounded, cancel := run.timer.Bound(ctx)
	defer cancel()
	return waitStoredEligibility(bounded)
}

// nothingStored reports whether failure means that there is no stored route to send:
// no store runs, and it was gone before this run got an answer and before the client
// was sent a stored route. Its table ended with its process, so the replay is complete.
func (run *replayRun) nothingStored(failure *replayReadError) bool {
	if !failure.absent {
		return false
	}
	if run.answered {
		return false
	}
	return !run.walk.stored
}

// endFailedRead ends a replay after a read that failed. The owner raises the error,
// unless a repeat failed that is owed again, and sends the FlowSpec rules, which come from bgp-rib and need no store. They
// have the limit of their own step, because the budget may be spent. The replay is
// not reported as ready and asks for no End-of-RIB, because the client misses
// stored routes: RFC 4724 Section 4 puts the marker after the whole initial
// update. Its marker leaves when the engine's replay fence falls.
//
// A store that is gone after the client was sent stored routes of it is not asked
// again, whatever failure.owed says: a repeat would find no store, take the replay
// for complete and report a part of a table as the whole.
func (run *replayRun) endFailedRead(parent context.Context, initialReplay uint64, failure *replayReadError) {
	rr := run.rr
	owed := failure.owed
	if failure.absent {
		if run.walk.stored {
			owed = false
		}
	}
	switch {
	case !owed:
		rr.reportStoredReplay(parent, run.target, &unrepeatedReplayError{cause: failure.cause})
	case run.repeated:
		logFailedRepeat(run.target, failure.cause)
	default:
		rr.reportReplayFailure(run.target, failure.cause)
	}
	err := run.sendRules(parent, nil)
	run.keepWalk()
	if err != nil {
		rr.rememberReplay(run.target, initialReplay, errors.Join(failure.cause, err))
		return
	}
	if owed {
		rr.oweReplay(run.target, initialReplay, failure.cause)
		return
	}
	rr.oweReplay(run.target, initialReplay, nil)
}

// sendRules sends the FlowSpec rules that the client was not sent yet. timer is
// the budget of the replay, or nil after a failed read.
func (run *replayRun) sendRules(ctx context.Context, timer *ribevents.ReplayTimer) error {
	if run.walk.rules == nil {
		run.walk.rules = make(map[ribevents.ValidationRoute]replayedRule)
	}
	sent, err := run.rr.replayFlowSpecs(ctx, timer, run.target, run.walk.rules)
	run.walk.replayed += sent
	return err
}
