// Design: docs/architecture/bgp/structural-forwarding.md -- the one time budget of a peer-up replay
// Related: replay.go -- the page walk that runs inside the budget
// Related: replay_wait.go -- the wait for the sources, which shares it with the first page
package ribevents

import (
	"context"
	"encoding/json"
	"time"
)

// ReplayTimeBudget is how long a peer-up replay of bgp-rs or bgp-rr may go on
// without a written page. It is one span over every step: from the peer-up to
// the first written page, the wait for the sources included, then from each
// written page to the next, and from the last page to the session-ready report.
//
// Three places read this value, so that they cannot drift apart. The owners
// give up when it runs out. bgp-adj-rib-in declares it as the timeout of the
// commands the owners read with, so the engine ends no read before the owner
// does. The limit of the reactor's replay fence MUST be longer than it.
const ReplayTimeBudget = 2 * time.Minute

// ReplayTimer is the running ReplayTimeBudget of one replay. StartReplayTimer
// starts it. A nil timer sets no bound: the FlowSpec rules that follow a failed
// read run without one. It is NOT safe for concurrent use.
type ReplayTimer struct{ deadline time.Time }

// StartReplayTimer starts the budget of one replay now.
func StartReplayTimer() *ReplayTimer {
	return &ReplayTimer{deadline: time.Now().Add(ReplayTimeBudget)}
}

// Written starts the budget again. The owner MUST call it only when the engine
// answered that it took at least one route: the engine hears nothing of a page
// whose every route the owner left out, and its fence does not move for one.
func (t *ReplayTimer) Written() {
	if t == nil {
		return
	}
	t.deadline = time.Now().Add(ReplayTimeBudget)
}

// Bound returns ctx, ended when the budget runs out. The caller MUST call the
// returned function when the step is over, and MUST ask again after Written.
func (t *ReplayTimer) Bound(ctx context.Context) (context.Context, context.CancelFunc) {
	if t == nil {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, t.deadline)
}

// Dispatch returns dispatch with each call inside the budget. An answer that
// arrives after the budget ran out is refused like one that never came.
func (t *ReplayTimer) Dispatch(dispatch ReplayDispatch) ReplayDispatch {
	return func(ctx context.Context, command string, args ...string) (string, json.RawMessage, error) {
		bounded, cancel := t.Bound(ctx)
		defer cancel()
		status, data, err := dispatch(bounded, command, args...)
		if err != nil {
			return status, data, err
		}
		if late := bounded.Err(); late != nil {
			return "", nil, late
		}
		return status, data, nil
	}
}
