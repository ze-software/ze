// Design: docs/guide/route-reflection.md -- removing a client's last import policy
// Related: rr.go -- both event paths pass every received UPDATE through the gate
// Related: departure_wait.go -- sendDeparture waits for the entries of its source
// Related: source_policy.go -- settleSource waits for the entries of its source
// Related: source_cleanup.go -- settleEvents waits for all of it before it removes a sealed row

package rr

import (
	"context"
	"errors"
	"sync"
)

// forwardGate counts the output being handed to the engine: a received UPDATE
// from its withdrawal-map update to the engine's answer to the forward, and a
// page or relay of stored routes from its enrollment to the engine's answer. A
// settlement waits for everything that entered before it. A departure and a
// source-policy phase wait for the entries of their own source alone, because the
// forwards of another source can wait for the replay fence of a client. The
// replays of several clients can overlap without a gap, so a wait MUST NOT ask
// for an empty gate. The zero value is ready. Safe for concurrent use.
type forwardGate struct {
	mu sync.Mutex
	// generation is the one that enter counts into. A wait ends it, so what
	// enters later is counted apart.
	generation uint64
	// running counts what is inside, by source and generation. It holds one count for
	// each source with output in the current generation, and one for each earlier
	// generation of a source that has not left.
	running map[forwardEntry]int
	// emptied is made by a waiter and closed when a count has reached zero, so
	// output that nobody waits for costs no channel.
	emptied chan struct{}
}

// forwardEntry is one place in the gate. enter and enterAll return it and leave takes it
// back. Its zero value is no place.
type forwardEntry struct {
	// owner is the source of the output. It is not valid when all is true.
	owner uint64
	// all says that the output can carry the routes of any source.
	all bool
	// generation names the waits that the entry came before.
	generation uint64
}

// enter counts one output of the source of owner. MUST be paired with leave of the
// returned entry.
func (g *forwardGate) enter(owner uint64) forwardEntry {
	return g.count(forwardEntry{owner: owner})
}

// enterAll counts one output that can carry the routes of any source, so the wait for each
// source includes it. MUST be paired with leave of the returned entry.
func (g *forwardGate) enterAll() forwardEntry {
	return g.count(forwardEntry{all: true})
}

func (g *forwardGate) count(entry forwardEntry) forwardEntry {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running == nil {
		g.running = make(map[forwardEntry]int)
	}
	entry.generation = g.generation
	g.running[entry]++
	return entry
}

// leave counts one output done, and wakes every waiter when no other one with the same
// source and generation is left. MUST be called once for each entry.
func (g *forwardGate) leave(entered forwardEntry) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.running[entered]--
	if g.running[entered] > 0 {
		return
	}
	delete(g.running, entered)
	if g.emptied == nil {
		return
	}
	close(g.emptied)
	g.emptied = nil
}

// wait returns once everything that entered before the call has left, and refuses
// when ctx ends first. It does not wait for what enters after the call.
func (g *forwardGate) wait(ctx context.Context) error {
	return g.await(ctx, func(forwardEntry) bool { return true })
}

// waitSource is wait for the output that can carry a route of the source of owner. Every
// session of that source counts.
func (g *forwardGate) waitSource(ctx context.Context, owner uint64) error {
	return g.await(ctx, func(entered forwardEntry) bool {
		if entered.all {
			return true
		}
		return entered.owner == owner
	})
}

// await returns once every entry that concerns selects, and that entered before the call,
// has left.
func (g *forwardGate) await(ctx context.Context, concerns func(forwardEntry) bool) error {
	g.mu.Lock()
	last := g.generation
	if g.leftLocked(last, concerns) {
		g.mu.Unlock()
		return nil
	}
	g.generation++
	for {
		if g.emptied == nil {
			g.emptied = make(chan struct{})
		}
		emptied := g.emptied
		g.mu.Unlock()
		select {
		case <-emptied:
		case <-ctx.Done():
			return errors.New("the forward is still with the engine: " + ctx.Err().Error())
		}
		g.mu.Lock()
		if g.leftLocked(last, concerns) {
			g.mu.Unlock()
			return nil
		}
	}
}

// leftLocked reports whether no entry that concerns selects is inside from last or an
// earlier generation. The caller MUST hold mu.
func (g *forwardGate) leftLocked(last uint64, concerns func(forwardEntry) bool) bool {
	for entered := range g.running {
		if entered.generation > last {
			continue
		}
		if concerns(entered) {
			return false
		}
	}
	return true
}
