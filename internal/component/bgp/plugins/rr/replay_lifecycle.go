// Design: docs/guide/route-reflection.md -- joining admitted peer-up replay lifecycles.
// Related: replay_settlement.go -- launchReplay, which starts a lifecycle for a peer-up
// Related: replay_retry.go -- startOwedReplays, which starts one for an owed repeat
package rr

import (
	"context"
	"sync"
)

// replayLifetimes holds only active peer-up lifecycles, repeats and offers included,
// and also those that a reconnect superseded. The number of entries is bounded by the
// lifecycles still executing; completion removes its entry. begin MUST precede
// launching the lifecycle goroutine. Its owner MUST call finish after the last engine
// call exactly once, including on cancellation. stop MUST precede SDK connection
// closure. Safe for concurrent use; the zero value admits work.
type replayLifetimes struct {
	mu      sync.Mutex
	active  map[chan struct{}]context.CancelFunc
	stopped bool
}

func (r *replayLifetimes) begin(parent context.Context, done chan struct{}) (context.Context, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return nil, false
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	if r.active == nil {
		r.active = make(map[chan struct{}]context.CancelFunc)
	}
	r.active[done] = cancel
	return ctx, true
}

// finish removes one completed lifecycle and closes its actual completion gate.
// It MUST run once, after the last engine call. Direct synchronous replay callers
// own no admission, but still close their completion through the same function.
func (r *replayLifetimes) finish(done chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cancel := r.active[done]; cancel != nil {
		cancel()
		delete(r.active, done)
	}
	close(done)
}

// stop seals admission before cancellation, then joins the captured lifecycles.
// It does not launch a waiter goroutine, retain history or create worker lanes.
func (r *replayLifetimes) stop() {
	r.mu.Lock()
	r.stopped = true
	pending := make([]chan struct{}, 0, len(r.active))
	for done, cancel := range r.active {
		cancel()
		pending = append(pending, done)
	}
	r.mu.Unlock()
	for _, done := range pending {
		<-done
	}
}
