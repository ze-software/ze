// Design: docs/architecture/pool-architecture.md -- Design decisions: the oldest released value is freed only when every reader that ran while it was queued has finished
// Design: docs/architecture/memory/lifetime-contracts.md -- a borrow, and the boundary that ends it
// Overview: group.go -- the tables that share these marks

package attrtable

import (
	"math/rand/v2"
	"sync/atomic"
)

// ReaderKind says what a marked read is for. The report about a read that lasts
// too long names it.
type ReaderKind uint8

const (
	ReadUnspecified ReaderKind = iota
	ReadElection               // one candidate of a best-path election
	ReadShow                   // one row of a show command
	ReadReplay                 // one batch of routes to send again
	ReadFilter                 // one route judged by a filter
	readerKinds
)

// String names the kind for the operator who reads the report.
func (k ReaderKind) String() string {
	switch k {
	case ReadElection:
		return "best-path election"
	case ReadShow:
		return "show command"
	case ReadReplay:
		return "route replay"
	case ReadFilter:
		return "route filter"
	case ReadUnspecified, readerKinds:
		return "unnamed reader"
	}
	return "unnamed reader"
}

const (
	// markLines is how many counters each kind has in one epoch, so that readers
	// on several processors seldom share a cache line.
	markLines = 8
	// cacheLineOctets is the longest line of a processor Ze runs on.
	cacheLineOctets = 128
	// epochsToWait is how far the epoch has to be past the one of a release
	// before no reader can still see the released item.
	epochsToWait = 2
	// epochFirst leaves room for the epoch before it.
	epochFirst = 2
)

type markCounter struct {
	readers atomic.Int64
	_       [cacheLineOctets - 8]byte
}

// marks counts the readers of two epochs, the current one and the one before,
// on counters that take turns. Safe for concurrent use.
type marks struct {
	epoch atomic.Uint64
	// counts is by the parity of the epoch, the kind, and the line.
	counts [2][readerKinds][markLines]markCounter
}

// Mark is one marked read. From Group.Mark until End, its holder can look at
// what it finds in the tables with no lock: nothing it can reach is freed.
//
// A mark covers the reading of one candidate, one row or one batch. It MUST end
// before anything that can wait: a write, a channel, an RPC, or the distance to
// a next hop. A reference taken under one mark says nothing under the next.
//
// The zero value is a mark that has ended. NOT safe for concurrent use.
type Mark struct {
	group   *Group
	counter *atomic.Int64
}

// Mark begins a marked read. It MUST come before the reference that is followed
// is taken out of a route. The caller MUST defer End on the result, so that a
// read that panics ends its mark too.
func (g *Group) Mark(kind ReaderKind) Mark {
	if kind >= readerKinds {
		kind = ReadUnspecified
	}
	line := rand.Uint32() % markLines //nolint:gosec // it spreads readers, and hides nothing
	epoch := g.marks.epoch.Load()
	// It ends when the epoch stands still for one turn. A count in an epoch that
	// has passed protects nothing, because nobody looks for it there.
	for {
		g.stops.at(stepReadCounts)
		counter := &g.marks.counts[epoch&1][kind][line].readers
		counter.Add(1)
		g.stops.at(stepReadCounted)
		now := g.marks.epoch.Load()
		if now == epoch {
			return Mark{group: g, counter: counter}
		}
		g.leave(counter)
		epoch = now
	}
}

// End ends the read, on the counter it began on. Ending the same mark again
// does nothing.
func (m *Mark) End() {
	if m.counter == nil {
		return
	}
	m.group.leave(m.counter)
	m.counter = nil
}

// leave takes a reader out of its counter, and wakes the worker when a queue
// that is too long waited for it. It looks at the queues after the count: the
// worker said that one is too long before it looked at the counters, so one of
// the two sees the other. A start that counted itself in an epoch that has
// passed leaves the same way, because the worker can have seen it too.
func (g *Group) leave(counter *atomic.Int64) {
	g.stops.at(stepReadLeaves)
	if counter.Add(-1) != 0 {
		return // the last reader on this counter does it
	}
	if g.long.Load() {
		g.poke()
	}
}

// epochMove is what came of trying to move the epoch.
type epochMove uint8

const (
	epochUnspecified epochMove = iota
	epochMoved                 // by this caller, or by another at the same time
	epochHeld                  // a reader of the epoch before is still there
)

// move makes the epoch one higher when no reader of the one before it is left,
// and answers with the epoch it found. Two callers at once move it by one
// together. The caller MUST NOT hold the lock of a section.
func (g *Group) move() (epochMove, uint64) {
	epoch := g.marks.epoch.Load()
	before := &g.marks.counts[(epoch-1)&1]
	for kind := range before {
		for line := range before[kind] {
			if before[kind][line].readers.Load() != 0 {
				return epochHeld, epoch
			}
		}
	}
	g.stops.at(stepEpochMoves)
	g.marks.epoch.CompareAndSwap(epoch, epoch+1)
	return epochMoved, epoch
}

// holders names the kinds of reader that keep the epoch from moving.
func (g *Group) holders() []ReaderKind {
	before := &g.marks.counts[(g.marks.epoch.Load()-1)&1]
	var kinds []ReaderKind
	for kind := range before {
		for line := range before[kind] {
			if before[kind][line].readers.Load() != 0 {
				kinds = append(kinds, ReaderKind(kind)) //nolint:gosec // below readerKinds
				break
			}
		}
	}
	return kinds
}
