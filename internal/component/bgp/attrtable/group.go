// Design: docs/architecture/pool-architecture.md -- Design decisions: one table for each path attribute
// Detail: mark.go -- the epoch, and the marks of the readers
// Detail: worker.go -- the worker that shortens long queues
// Detail: section.go -- what every table has, and the delayed free

// Package attrtable stores BGP attribute values once each, with the number of
// references to them. A plugin process has one Group, which holds its tables:
//
//   - Values holds octets, one table for each attribute that is no integer.
//   - Paths holds AS paths, as a tree in which paths share their beginning.
//   - Lists holds the attribute lists, each a struct of numbers and references.
//
// Each table has a reference type of its own. A reference is a number: it keeps
// nothing alive by itself, and its holder gives it back exactly once.
//
// A stored value is looked at in place with no lock, under a Mark, a reference,
// or the lock that keeps the route in its store. A value that lost its last
// reference waits in a queue until no reader can still see it. Only then does
// its position take another value (docs/architecture/memory/lifetime-contracts.md).
package attrtable

import (
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/slogutil"
)

var tableLog = slogutil.LazyLoggerWithDesc("bgp.attributes", "BGP storage of received and sent route attributes")

// Table is what a list of tables shows of each.
type Table interface {
	Name() string
	Figures() Figures
}

// Group is the tables of one plugin process, with the epoch and the worker they
// share. Safe for concurrent use.
type Group struct {
	stops  stops
	marks  marks
	logger func() *slog.Logger

	mu     sync.Mutex // guards tables and cores, which only grow
	tables []Table
	cores  []*core

	// long says that a queue may be longer than queueRest. Whoever makes one so
	// sets it. Only the worker clears it, before it looks at the queues.
	long atomic.Bool
	// resting says that the worker waits for a read to end. A release then
	// wakes nobody: the end of that read does.
	resting atomic.Bool
	// wake holds one wake while the group has no worker.
	wake    chan struct{}
	worker  atomic.Pointer[Worker] // nil while there is none
	working atomic.Bool            // the group has a worker, or one is starting or stopping
}

// NewGroup makes a group with no table.
func NewGroup() *Group {
	g := &Group{logger: tableLog, wake: make(chan struct{}, 1)}
	g.marks.epoch.Store(epochFirst)
	return g
}

// Tables lists every table of the group, in the order they were made.
func (g *Group) Tables() []Table {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.tables)
}

func (g *Group) addTable(t Table) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tables = append(g.tables, t)
}

func (g *Group) addCore(c *core) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cores = append(g.cores, c)
}

// poke wakes the worker. A wake that arrives while it works is kept.
func (g *Group) poke() {
	select {
	case g.waker() <- struct{}{}:
	default:
	}
}

// waker is where a wake goes now. One that misses a worker that is starting is not
// needed: the worker looks at every queue before it sleeps.
func (g *Group) waker() chan struct{} {
	if w := g.worker.Load(); w != nil {
		return w.wake
	}
	return g.wake
}

// tooLong tells the worker that a queue is longer than queueRest. It says so
// first, and decides about the wake after.
func (g *Group) tooLong() {
	if !g.long.Load() { // a load leaves the cache line of the other releases alone
		g.long.Store(true)
	}
	if g.resting.Load() {
		return
	}
	g.poke()
}

// advance moves the epoch far enough for what is queued now, as far as the
// readers let it. It answers whether it moved.
func (g *Group) advance() bool {
	moved := false
	for range epochsToWait {
		if came, _ := g.move(); came == epochHeld {
			return moved
		}
		moved = true
	}
	return moved
}

// round shortens every queue once, down to rest entries. It answers how many
// turns it took, how many entries are left, and whether a queue is still longer
// than rest.
func (g *Group) round(rest int) (taken, left int, long bool) {
	g.mu.Lock()
	cores := g.cores
	g.mu.Unlock()
	for _, c := range cores {
		for i := range uint32(sectionCount) {
			took, entries := c.shorten(i, rest)
			taken += took
			left += entries
			if entries > rest {
				long = true
			}
		}
	}
	return taken, left, long
}

// DrainForTest frees everything that waits, down to empty queues, and answers
// how many entries are left because a reader can still see them. A round that
// took a turn is never the last one: a list that it freed can have queued a
// value in a table that it had passed.
func (g *Group) DrainForTest() int {
	for {
		taken, left, _ := g.round(0)
		if left == 0 && taken == 0 {
			return 0
		}
		if g.advance() {
			continue
		}
		if taken == 0 {
			return left
		}
	}
}
