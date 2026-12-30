// Design: docs/architecture/plugin/rib-storage-design.md -- the repeat of a failed peer-up replay
// Related: replay_budget.go -- the time budget of one run
package ribevents

import (
	"context"
	"sync"
	"time"
)

const (
	// The pause before an owed replay is started again. It doubles up to the maximum
	// while a replay stays owed.
	replayRepeatMin = time.Second
	replayRepeatMax = 30 * time.Second
)

// ReplayRepeat wakes the owner of peer-up replays (bgp-rs, bgp-rr) while it owes one.
// Without it an owed replay waits for an UPDATE or a settlement, and a quiet network
// brings neither, so a healthy client would miss its routes for ever.
//
// One value serves every client of an owner, with one timer at most. The zero value is
// ready. Safe for concurrent use.
type ReplayRepeat struct {
	mu    sync.Mutex
	armed bool
	pause time.Duration // The next pause, 0 while nothing is owed.
}

// Owe notes that a replay is owed. After a pause it calls start, and again after a
// longer one, until start answers that nothing is owed or ctx ends. start MUST NOT
// wait for a replay. It runs on the goroutine of the timer with no lock of
// ReplayRepeat, so the caller of Owe may hold a lock that start takes.
func (r *ReplayRepeat) Owe(ctx context.Context, start func() (owed bool)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.armed {
		return
	}
	r.armed = true
	r.pause = max(r.pause, replayRepeatMin)
	time.AfterFunc(r.pause, func() { r.wake(ctx, start) })
}

func (r *ReplayRepeat) wake(ctx context.Context, start func() (owed bool)) {
	// A failure that is noted while start runs arms the next call itself.
	r.mu.Lock()
	r.armed = false
	r.pause = min(2*r.pause, replayRepeatMax)
	r.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if start() {
		r.Owe(ctx, start)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.armed {
		r.pause = 0
	}
}
