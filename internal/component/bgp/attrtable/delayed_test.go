// Related: table_test.go -- the tables and helpers these use
// Related: step_test.go -- the same rules, stopped at their steps

package attrtable

import (
	"bytes"
	"encoding/binary"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/test/sim"
)

// workerWait bounds what a test waits for from the worker. Nothing waits for it
// when the code is right.
const workerWait = 20 * time.Second

// startWorker starts a worker that fails the test when it reports a read.
func startWorker(t *testing.T, g *Group) *Worker {
	t.Helper()
	w, err := g.StartWorker(WorkerConfig{
		Clock:         clock.RealClock{},
		LongRead:      func(read LongRead) { t.Errorf("a read was reported: %v", read.Kinds) },
		LongReadEnded: func() {},
	})
	require.NoError(t, err)
	t.Cleanup(w.Stop)
	return w
}

// awaitQueuesAtRest waits for the worker. It changes nothing itself.
func awaitQueuesAtRest(t *testing.T, g *Group) {
	t.Helper()
	require.Eventually(t, func() bool {
		for _, c := range g.cores {
			for i := range c.sections {
				s := &c.sections[i]
				s.mu.Lock()
				length := s.queue.length
				s.mu.Unlock()
				if length > queueRest {
					return false
				}
			}
		}
		return true
	}, workerWait, time.Millisecond, "a queue stays too long")
}

// storeAll stores each value once.
func storeAll[K any](t *testing.T, table *Values[K], values [][]byte) []ValueRef[K] {
	t.Helper()
	refs := make([]ValueRef[K], len(values))
	for n, value := range values {
		ref, err := table.Store(value)
		require.NoError(t, err)
		refs[n] = ref
	}
	return refs
}

func releaseAll[K any](t *testing.T, table *Values[K], refs []ValueRef[K]) {
	t.Helper()
	for _, ref := range refs {
		require.NoError(t, table.Release(ref))
	}
}

func requireValues[K any](t *testing.T, table *Values[K], refs []ValueRef[K], values [][]byte) {
	t.Helper()
	for n, ref := range refs {
		got, err := table.Value(ref)
		require.NoError(t, err)
		if !bytes.Equal(values[n], got) {
			require.Equal(t, values[n], got, "value %d", n)
		}
	}
}

// drainWhatPassed takes every turn that the readers allow.
func drainWhatPassed(g *Group) {
	for {
		taken, _, _ := g.round(0)
		if !g.advance() && taken == 0 {
			return
		}
	}
}

// TestReleasedValueWaitsForEveryReader withdraws a full table under one read.
//
// VALIDATES: AC-12: nothing that a paused read can have seen is freed or
// rewritten, a route that comes back gets the same reference, and the queues go
// down once the read ends, with no release after it.
// PREVENTS: a mass withdrawal that gives the positions under a reader to other
// values.
func TestReleasedValueWaitsForEveryReader(t *testing.T) {
	const count = 10000
	tt := newTestTables()
	values := make([][]byte, count)
	for n := range values {
		values[n] = binary.BigEndian.AppendUint32([]byte("withdrawn"), uint32(n))
	}
	refs := storeAll(t, tt.nextHops, values)
	w := startWorker(t, tt.group)

	mark := tt.group.Mark(ReadShow)
	defer mark.End()
	releaseAll(t, tt.nextHops, refs)
	others := make([][]byte, count)
	for n := range others {
		others[n] = binary.BigEndian.AppendUint32([]byte("announced"), uint32(n))
	}
	held := storeAll(t, tt.nextHops, others)
	drainWhatPassed(tt.group)
	require.Equal(t, count, tt.nextHops.Figures().Waiting)
	requireValues(t, tt.nextHops, refs, values)

	back := storeAll(t, tt.nextHops, values[:100])
	require.Equal(t, refs[:100], back)
	releaseAll(t, tt.nextHops, back)

	mark.End()
	awaitQueuesAtRest(t, tt.group)
	requireValues(t, tt.nextHops, held, others)
	releaseAll(t, tt.nextHops, held)
	w.Stop()
	requireNothingLeft(t, tt.group)
}

// TestReleasedValueIsTakenBack stores a value again while it waits.
//
// VALIDATES: AC-12, AC-13: it keeps its reference and survives its turn. A store
// after its turn gets a new item.
// PREVENTS: a value freed by the entry of an earlier release, and a store that
// finds an item that was freed.
func TestReleasedValueIsTakenBack(t *testing.T) {
	tt := newTestTables()
	value := [][]byte{[]byte("192.0.2.1")}
	first := storeAll(t, tt.nextHops, value)
	releaseAll(t, tt.nextHops, first)
	require.Equal(t, 1, tt.nextHops.Figures().Waiting)

	back := storeAll(t, tt.nextHops, value)
	require.Equal(t, first, back)
	require.Equal(t, uint64(1), tt.nextHops.Figures().Hits)
	require.Zero(t, tt.nextHops.Figures().Waiting)
	require.Equal(t, 1, tt.group.entries())
	require.Zero(t, tt.group.DrainForTest())
	requireValues(t, tt.nextHops, back, value)
	require.Equal(t, 1, tt.nextHops.Figures().Live)

	require.NoError(t, tt.nextHops.Retain(back[0]))
	releaseAll(t, tt.nextHops, back)
	releaseAll(t, tt.nextHops, back)
	requireNothingLeft(t, tt.group)
	again := storeAll(t, tt.nextHops, value)
	require.Equal(t, uint64(1), tt.nextHops.Figures().Hits, "a store found a freed value")
	require.Equal(t, positionsReused, again[0] == first[0])
	requireValues(t, tt.nextHops, again, value)
	releaseAll(t, tt.nextHops, again)
	requireNothingLeft(t, tt.group)
}

// TestQueuedListKeepsItsValues takes a list back after other values were
// stored, and then lets it be freed.
//
// VALIDATES: AC-13: a waiting list keeps its values, and the values of a freed
// list wait in their own sections.
// PREVENTS: a list that gives its values back when its last route goes, so that
// the route that finds it shows the next hop of another.
func TestQueuedListKeepsItsValues(t *testing.T) {
	tt := newTestTables()
	ref := tt.list(t, 7, "192.0.2.1", "65000:1")
	require.NoError(t, tt.lists.Release(ref))
	require.Equal(t, 1, tt.nextHops.Figures().Live, "a waiting list gave its next hop back")
	for i := range tt.nextHops.cells.sections {
		_, left := tt.nextHops.cells.shorten(uint32(i), 0)
		require.Zero(t, left)
	}
	storeAll(t, tt.nextHops, [][]byte{[]byte("192.0.2.2"), []byte("192.0.2.3")})
	back := tt.list(t, 7, "192.0.2.1", "65000:1")
	require.Equal(t, ref, back)
	tt.requireList(t, back, 7, "192.0.2.1", "65000:1")
	require.Equal(t, 3, tt.nextHops.Figures().Live)

	hop, err := tt.nextHops.Store([]byte("192.0.2.1"))
	require.NoError(t, err)
	require.NoError(t, tt.nextHops.Release(hop)) // the list has it
	require.NoError(t, tt.lists.Release(back))
	require.True(t, tt.group.advance())
	for range 2 { // the entry made before the list was taken back goes first
		for i := range tt.lists.sections {
			tt.lists.shorten(uint32(i), 0)
		}
		require.True(t, tt.group.advance())
	}
	require.Zero(t, tt.lists.Figures().Waiting)
	require.Equal(t, 1, tt.nextHops.Figures().Waiting, "the next hop of the freed list does not wait")
	require.Equal(t, 1, tt.communities.Figures().Waiting)
	got, err := tt.nextHops.Value(hop)
	require.NoError(t, err)
	require.Equal(t, "192.0.2.1", string(got))
}

// TestValueReleasedAgainHasOneEntry releases a value twice before its turn.
//
// VALIDATES: AC-13: one entry, and after the second release a whole new wait.
// PREVENTS: an item freed on the epoch of its first release, under a reader that
// saw it after that, and a queue that a flapping value makes grow.
func TestValueReleasedAgainHasOneEntry(t *testing.T) {
	tt := newTestTables()
	value := [][]byte{[]byte("192.0.2.1")}
	refs := storeAll(t, tt.nextHops, value)
	releaseAll(t, tt.nextHops, refs)
	require.Equal(t, refs, storeAll(t, tt.nextHops, value))
	came, _ := tt.group.move()
	require.Equal(t, epochMoved, came)

	mark := tt.group.Mark(ReadElection)
	defer mark.End()
	requireValues(t, tt.nextHops, refs, value)
	releaseAll(t, tt.nextHops, refs)
	require.Equal(t, 1, tt.group.entries())
	require.True(t, tt.group.advance(), "the epoch of the first release has to pass")
	taken, left, _ := tt.group.round(0)
	require.Equal(t, 1, taken, "the first entry had its turn")
	require.Equal(t, 1, left, "the value was freed under a reader")
	requireValues(t, tt.nextHops, refs, value)

	for range 10000 {
		require.Equal(t, refs, storeAll(t, tt.nextHops, value))
		releaseAll(t, tt.nextHops, refs)
	}
	require.Equal(t, 1, tt.group.entries())
	drainWhatPassed(tt.group)
	requireValues(t, tt.nextHops, refs, value)
	require.Equal(t, 1, tt.nextHops.Figures().Waiting)
	mark.End()
	requireNothingLeft(t, tt.group)
}

// TestParentWaitsAfterItsLastChild frees the last child of a node that a reader
// took from a route of its own, which then goes too.
//
// VALIDATES: AC-13: the parent waits from the moment nothing references it, in
// both orders of the two releases.
// PREVENTS: a parent freed with its child, when nothing recorded its release.
func TestParentWaitsAfterItsLastChild(t *testing.T) {
	parent, child := sequence(65001, 3356), sequence(65001, 3356, 15169)
	for name, routeFirst := range map[string]bool{"the route goes first": true, "the child goes first": false} {
		t.Run(name, func(t *testing.T) {
			tt := newTestTables()
			onParent, onChild := tt.storePath(t, parent), tt.storePath(t, child)
			require.NoError(t, tt.paths.Release(onChild))
			came, _ := tt.group.move()
			require.Equal(t, epochMoved, came)

			mark := tt.group.Mark(ReadShow)
			defer mark.End()
			tt.requirePath(t, onParent, parent)
			came, _ = tt.group.move()
			require.Equal(t, epochMoved, came)
			if routeFirst {
				require.NoError(t, tt.paths.Release(onParent))
			}
			taken, _, _ := tt.group.round(0)
			require.Equal(t, 1, taken, "the child is not freed")
			if !routeFirst {
				require.NoError(t, tt.paths.Release(onParent))
			}
			drainWhatPassed(tt.group)
			require.Equal(t, 1, tt.paths.Figures().Waiting, "the parent was freed under a reader")
			tt.requirePath(t, onParent, parent)
			mark.End()
			requireNothingLeft(t, tt.group)
		})
	}
}

// blocks counts the blocks of a queue, the spare one included.
func (q *waitQueue) blocks() int {
	count := 0
	for block := q.head; block != nil; block = block.next {
		count++
	}
	if q.spare != nil {
		count++
	}
	return count
}

// TestQueueGrowsByBlocks fills one queue during a read.
//
// VALIDATES: AC-12: a release never copies what waits, and the blocks of a queue
// that went down are given back.
// PREVENTS: one release that pays for a queue of a million entries.
func TestQueueGrowsByBlocks(t *testing.T) {
	const count = 20 * waitBlockEntries
	tt := newTestTables()
	refs := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 3, count))
	queue := &tt.nextHops.cells.sections[3].queue
	mark := tt.group.Mark(ReadReplay)
	defer mark.End()
	require.NoError(t, tt.nextHops.Release(refs[0]))
	first, held := queue.head, queue.head.entries[0]
	releaseAll(t, tt.nextHops, refs[1:])
	require.Same(t, first, queue.head, "the queue was copied")
	require.Equal(t, held, queue.head.entries[0])
	require.Equal(t, count, queue.length)
	require.Equal(t, count/waitBlockEntries, queue.blocks())
	mark.End()
	settleQueues(tt.group)
	require.Equal(t, queueRest, queue.length)
	require.LessOrEqual(t, queue.blocks(), queueRest/waitBlockEntries+3)
	requireNothingLeft(t, tt.group)
	require.Zero(t, queue.blocks())
}

// captureLog sends what the tables log to the returned buffer.
func captureLog(g *Group) *bytes.Buffer {
	var out bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&out, nil))
	g.logger = func() *slog.Logger { return logger }
	return &out
}

// TestWrongReleaseChangesNothing gives each table each wrong reference.
//
// VALIDATES: AC-14: it is refused to the caller, changes nothing, and the first
// one of each table is in the log as a defect in Ze.
// PREVENTS: a count below 0, an item freed twice, a crash on a chunk that is
// gone, and a log that a defect in a loop fills.
func TestWrongReleaseChangesNothing(t *testing.T) {
	tt := newTestTables()
	out := captureLog(tt.group)
	// These stay, so that a wrong reference has something to damage.
	kept := tt.list(t, 1, strings.Repeat("h", 60), strings.Repeat("c", 60))
	keptPath := tt.storePath(t, countingPath(1000, 2))

	refused := func(t *testing.T, wrong map[string]func() error) {
		t.Helper()
		for name, call := range wrong {
			before, entries := figuresOf(tt.group), tt.group.entries()
			require.ErrorIs(t, call(), ErrNotHeld, name)
			require.Equal(t, before, figuresOf(tt.group), name)
			require.Equal(t, entries, tt.group.entries(), name)
			tt.requireList(t, kept, 1, strings.Repeat("h", 60), strings.Repeat("c", 60))
			tt.requirePath(t, keptPath, countingPath(1000, 2))
		}
	}
	value := storeAll(t, tt.nextHops, [][]byte{[]byte("hop")})[0]
	releaseAll(t, tt.nextHops, []ValueRef[nextHopTable]{value})
	list := tt.list(t, 2, strings.Repeat("h", 60), strings.Repeat("c", 60))
	require.NoError(t, tt.lists.Release(list))
	path := tt.storePath(t, countingPath(5, 2))
	require.NoError(t, tt.paths.Release(path))
	wholeSet := tt.storePath(t, segment(1, 9))
	require.NoError(t, tt.paths.Release(wholeSet))
	t.Run("released and waiting", func(t *testing.T) {
		refused(t, map[string]func() error{
			"value": func() error { return tt.nextHops.Release(value) },
			"list":  func() error { return tt.lists.Release(list) },
			"node":  func() error { return tt.paths.Release(path) },
			"set":   func() error { return tt.paths.Release(wholeSet) },
		})
	})
	require.Zero(t, tt.group.DrainForTest())
	t.Run("freed", func(t *testing.T) {
		refused(t, map[string]func() error{
			"value":        func() error { return tt.nextHops.Release(value) },
			"list":         func() error { return tt.lists.Release(list) },
			"node":         func() error { return tt.paths.Release(path) },
			"set":          func() error { return tt.paths.Release(wholeSet) },
			"retain value": func() error { return tt.nextHops.Retain(value) },
			"retain list":  func() error { return tt.lists.Retain(list) },
			"retain node":  func() error { return tt.paths.Retain(path) },
			"retain set":   func() error { return tt.paths.Retain(wholeSet) },
		})
	})
	t.Run("never given out", func(t *testing.T) {
		i, cell := storeAll(t, tt.nextHops, [][]byte{[]byte("one")})[0].split()
		refused(t, map[string]func() error{
			"value in the chunk": func() error { return tt.nextHops.Release(newValueRef[nextHopTable](i, cell+1)) },
			"value past it":      func() error { return tt.nextHops.Release(newValueRef[nextHopTable](i, cell+100000)) },
			"value of no class":  func() error { return tt.nextHops.Release(newValueRef[nextHopTable](i, 15<<valuePositionBits)) },
			"no value":           func() error { return tt.nextHops.Release(ValueRef[nextHopTable]{}) },
			"no value retained":  func() error { return tt.nextHops.Retain(ValueRef[nextHopTable]{}) },
			"node in the chunk":  func() error { return tt.paths.Release(PathRef{bits: keptPath.bits + 1}) },
			"node past it":       func() error { return tt.paths.Release(PathRef{bits: keptPath.bits + 100000}) },
			"no path":            func() error { return tt.paths.Release(PathRef{}) },
			"no path retained":   func() error { return tt.paths.Retain(PathRef{}) },
			"list in the chunk":  func() error { return tt.lists.Release(ListRef[testList]{bits: kept.bits + 1}) },
			"no list":            func() error { return tt.lists.Release(ListRef[testList]{}) },
		})
	})
	if !positionsReused {
		t.Run("freed before others were stored", func(t *testing.T) {
			storeAll(t, tt.nextHops, [][]byte{[]byte("a"), []byte("b"), []byte("hop")})
			refused(t, map[string]func() error{"value": func() error { return tt.nextHops.Release(value) }})
		})
	}
	for _, name := range []string{"next-hop", "attribute-list", "as-path"} {
		require.Equal(t, 1, strings.Count(out.String(), "table="+name), "%s: %s", name, out.String())
	}
	require.NotContains(t, out.String(), "table=communities")
	require.Contains(t, out.String(), "defect in Ze")
}

func figuresOf(g *Group) map[string]Figures {
	figures := make(map[string]Figures)
	for _, table := range g.Tables() {
		figures[table.Name()] = table.Figures()
	}
	return figures
}

// TestReferenceCountRefusesItsOverflow brings items to their last reference.
//
// VALIDATES: AC-14: the reference after number 1,073,741,823 is refused as a
// full table refuses a value, and the bits beside the count stay as they were.
// PREVENTS: a count that runs into the bits of the queue, which would free an
// item that a billion routes use.
func TestReferenceCountRefusesItsOverflow(t *testing.T) {
	require.Equal(t, uint32(1_073_741_823), itemReferences)
	for _, beside := range []uint32{0, itemQueued, itemQueued | itemAgain} {
		tt := newTestTables()
		ref := storeAll(t, tt.nextHops, [][]byte{[]byte("hop")})[0]
		i, cell := ref.split()
		count := tt.nextHops.cells.item(i, cell).count
		*count = beside | (itemReferences - 1)
		require.NoError(t, tt.nextHops.Retain(ref))
		require.Equal(t, beside|itemReferences, *count)
		require.ErrorIs(t, tt.nextHops.Retain(ref), ErrReferences)
		_, err := tt.nextHops.Store([]byte("hop"))
		require.ErrorIs(t, err, ErrFull)
		require.Equal(t, beside|itemReferences, *count)
		require.NoError(t, tt.nextHops.Release(ref))
		require.Equal(t, beside|(itemReferences-1), *count)
	}

	tt := newTestTables()
	parent := tt.storePath(t, sequence(1, 2))
	i, last := parent.node()
	count := tt.paths.nodes.item(i, last-1).count
	*count = itemReferences
	_, err := tt.paths.Store(sequence(1, 2, 3))
	require.ErrorIs(t, err, ErrReferences)
	require.Equal(t, itemReferences, *count)
	require.Equal(t, 1, tt.paths.Figures().Live)
	*count = 1
	require.NoError(t, tt.paths.Release(parent))
	requireNothingLeft(t, tt.group)
}

// TestPanicEndsItsMark panics in a marked read, and ends another mark twice.
//
// VALIDATES: AC-12: a read that panicked is not counted afterwards, and a mark
// that is ended again takes no other reader out.
// PREVENTS: one panic in a show command that keeps memory for ever.
func TestPanicEndsItsMark(t *testing.T) {
	tt := newTestTables()
	refs := storeAll(t, tt.nextHops, [][]byte{[]byte("hop")})
	require.Panics(t, func() {
		mark := tt.group.Mark(ReadShow)
		defer mark.End()
		panic("a defect in a reader")
	})
	twice, other := tt.group.Mark(ReadShow), tt.group.Mark(ReadShow)
	twice.End()
	twice.End()
	releaseAll(t, tt.nextHops, refs)
	require.Equal(t, 1, tt.group.DrainForTest(), "the other reader is not counted any more")
	other.End()
	requireNothingLeft(t, tt.group)
}

// TestChunkListGrowsUnderReaders reads beside stores and releases that add
// chunks and give them back, and then uses the number of a chunk again within
// one mark.
//
// VALIDATES: AC-14: a reader finds the chunk of every reference it takes, also
// when a chunk of the same number went back during its mark.
// PREVENTS: a reader that looks into the chunk that had the number before, and a
// data race on the list of chunks.
func TestChunkListGrowsUnderReaders(t *testing.T) {
	t.Run("one mark", func(t *testing.T) {
		if !positionsReused {
			t.Skip("a debug build gives no chunk back")
		}
		tt := newTestTables()
		const chunk = slabSlotsMax // cells of 8 octets
		values := valuesInSection(&tt.nextHops.cells, 0, 3*chunk)
		old := storeAll(t, tt.nextHops, values[:2*chunk])
		releaseAll(t, tt.nextHops, old[:chunk])
		require.True(t, tt.group.advance())
		mark := tt.group.Mark(ReadShow)
		defer mark.End()
		requireValues(t, tt.nextHops, old[chunk:], values[chunk:2*chunk])
		_, left, _ := tt.group.round(0)
		require.Zero(t, left)
		require.Nil(t, tt.nextHops.cells.classes[0][0].chunk(0), "the first chunk is not given back")
		fresh := storeAll(t, tt.nextHops, values[2*chunk:])
		require.NotNil(t, tt.nextHops.cells.classes[0][0].chunk(0), "its number is not used again")
		requireValues(t, tt.nextHops, fresh, values[2*chunk:])
	})
	t.Run("beside writers", func(t *testing.T) { readBesideWriters(t) })
}

// readBesideWriters keeps a small store of routes whose values change all the
// time, and reads it from several goroutines under marks alone.
func readBesideWriters(t *testing.T) {
	t.Helper()
	tt := newTestTables()
	w := startWorker(t, tt.group)
	type route struct {
		ref  ListRef[testList]
		path PathRef
		n    uint32
	}
	var (
		mu     sync.RWMutex // the lock of the store the routes are in
		routes [512]route
	)
	hop := func(n uint32) string { return "hop" + string(rune('a'+n%26)) + string(rune('a'+n/26%26)) }
	announce := func(n uint32) route {
		return route{ref: tt.list(t, n, hop(n), "communities"), path: tt.storePath(t, countingPath(1+n%700, 9)), n: n}
	}
	for at := range routes {
		routes[at] = announce(uint32(at))
	}
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			path := make([]byte, 0, PathOctets)
			for at := 0; ; at = (at + 7) % len(routes) {
				select {
				case <-stop:
					return
				default:
				}
				func() {
					mark := tt.group.Mark(ReadShow)
					defer mark.End()
					mu.RLock()
					r := routes[at]
					mu.RUnlock()
					list, err := tt.lists.List(r.ref)
					if err != nil || list.MED != r.n {
						t.Errorf("route %d reads the list of %d: %v", r.n, list.MED, err)
						return
					}
					got, err := tt.nextHops.Value(list.NextHop)
					if err != nil || string(got) != hop(r.n) {
						t.Errorf("route %d reads next hop %q: %v", r.n, got, err)
					}
					read, err := tt.paths.Append(path, r.path)
					if err != nil || !bytes.Equal(read, countingPath(1+r.n%700, 9)) {
						t.Errorf("route %d reads path %x: %v", r.n, read, err)
					}
				}()
			}
		})
	}
	rounds := uint32(60)
	if testing.Short() {
		rounds = 10
	}
	for round := range rounds {
		for at := range routes {
			fresh := announce((round+1)*uint32(len(routes)) + uint32(at))
			mu.Lock()
			gone := routes[at]
			routes[at] = fresh
			mu.Unlock()
			require.NoError(t, tt.lists.Release(gone.ref))
			require.NoError(t, tt.paths.Release(gone.path))
		}
	}
	close(stop)
	readers.Wait()
	for _, r := range &routes {
		require.NoError(t, tt.lists.Release(r.ref))
		require.NoError(t, tt.paths.Release(r.path))
	}
	w.Stop()
	requireNothingLeft(t, tt.group)
}

// TestEpochNumberWraps releases a value just before the 32 bits of an entry
// wrap.
//
// VALIDATES: the boundary row of the epoch: two steps free the value, and one
// does not, also across the wrap.
// PREVENTS: an entry that is never freed, or freed at once, after 2^32 epochs.
func TestEpochNumberWraps(t *testing.T) {
	tt := newTestTables()
	tt.group.marks.epoch.Store(1<<32 - 1)
	refs := storeAll(t, tt.nextHops, [][]byte{[]byte("hop")})
	releaseAll(t, tt.nextHops, refs)
	for _, want := range []int{1, 1, 0} {
		_, left, _ := tt.group.round(0)
		require.Equal(t, want, left)
		came, _ := tt.group.move()
		require.Equal(t, epochMoved, came)
	}
	requireNothingLeft(t, tt.group)
}

// TestLongReadIsReportedOnce holds a read for 30 seconds of a test clock.
//
// VALIDATES: AC-12: the worker reports a read that kept the epoch from moving
// for 30 seconds while a queue is too long, with its kind, and takes that back
// when the read ends. With short queues it reports none.
// PREVENTS: memory that grows for hours with nothing that names the reader.
func TestLongReadIsReportedOnce(t *testing.T) {
	tt := newTestTables()
	fake := sim.NewFakeClock(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	reports, ends := make(chan LongRead, 8), make(chan struct{}, 8)
	w, err := tt.group.StartWorker(WorkerConfig{
		Clock:         fake,
		LongRead:      func(read LongRead) { reports <- read },
		LongReadEnded: func() { ends <- struct{}{} },
	})
	require.NoError(t, err)
	defer w.Stop()
	_, err = tt.group.StartWorker(WorkerConfig{})
	require.ErrorIs(t, err, ErrWorkerRunning)

	refs := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 0, 2*queueRest))
	mark := tt.group.Mark(ReadReplay)
	defer mark.End()
	releaseAll(t, tt.nextHops, refs[:queueRest])
	require.False(t, fake.AwaitTimers(1, 50*time.Millisecond), "the worker watches a read that holds nothing back")
	releaseAll(t, tt.nextHops, refs[queueRest:])
	require.True(t, fake.AwaitTimers(1, workerWait))
	fake.Add(longReadAfter - time.Nanosecond)
	require.Empty(t, reports)
	fake.Add(time.Nanosecond)
	require.Equal(t, LongRead{Kinds: []ReaderKind{ReadReplay}, Waiting: 2 * queueRest}, receive(t, reports))
	require.Equal(t, "route replay", ReadReplay.String())
	require.Empty(t, ends)
	mark.End()
	receive(t, ends)
	awaitQueuesAtRest(t, tt.group)
	w.Stop()
	require.Empty(t, reports)
	require.Empty(t, ends)
}

// TestShortReadsAreNotReportedAsOne runs two reads one after the other, the
// first for 20 seconds, and moves the epoch between them as a release does. It
// calls the worker itself, so that the worker cannot make that move.
//
// VALIDATES: AC-12: the 30 seconds begin again when the epoch has moved, and the
// second read is reported after 30 seconds of its own.
// PREVENTS: a report about a long read on a router that has short ones only.
func TestShortReadsAreNotReportedAsOne(t *testing.T) {
	tt := newTestTables()
	fake := sim.NewFakeClock(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	var reports []LongRead
	ends := 0
	w := &Worker{group: tt.group, stop: make(chan struct{}), conf: WorkerConfig{
		Clock:         fake,
		LongRead:      func(read LongRead) { reports = append(reports, read) },
		LongReadEnded: func() { ends++ },
	}}
	defer w.restOver()
	refs := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 0, 2*queueRest))
	first := tt.group.Mark(ReadShow)
	defer first.End()
	releaseAll(t, tt.nextHops, refs)
	w.work()
	require.True(t, w.watching, "the worker does not watch the first read")

	fake.Add(20 * time.Second)
	second := tt.group.Mark(ReadReplay)
	defer second.End()
	first.End()
	came, _ := tt.group.move()
	require.Equal(t, epochMoved, came)
	w.work()
	fake.Add(longReadAfter - time.Nanosecond)
	w.work()
	require.Empty(t, reports, "two short reads were reported as one")
	fake.Add(time.Nanosecond)
	w.work()
	require.Equal(t, []LongRead{{Kinds: []ReaderKind{ReadReplay}, Waiting: 2 * queueRest}}, reports)
	require.Zero(t, ends)
	second.End()
	w.work()
	require.Equal(t, 1, ends)
	requireQueuesAtRest(t, tt.group)
	requireNothingLeft(t, tt.group)
}

// TestValuesOfFreedListsWakeTheWorker lets the worker free many lists in one
// round, whose next hops are in a table that this round has passed.
//
// VALIDATES: AC-12: a release inside a turn that leaves a queue too long wakes
// the worker, so that queue goes down with no later release.
// PREVENTS: the values of a mass withdrawal that stay until the next route
// change, because nobody is awake to free them.
func TestValuesOfFreedListsWakeTheWorker(t *testing.T) {
	const count = 1000
	tt := newTestTables()
	lists := make([]ListRef[testList], count)
	for n, hop := range valuesInSection(&tt.nextHops.cells, 5, count) {
		lists[n] = tt.list(t, uint32(n), string(hop), "65000:1")
	}
	mark := tt.group.Mark(ReadShow)
	defer mark.End()
	for _, ref := range lists {
		require.NoError(t, tt.lists.Release(ref))
	}
	mark.End()
	require.True(t, tt.group.advance())
	<-tt.group.wake // what the releases left: the worker looks once as it starts

	w := startWorker(t, tt.group)
	// The lists are awaited first. When all their sections are at rest, the next
	// hops of the sections before the last one wait, and their queue is too long.
	require.Eventually(t, func() bool {
		return tt.lists.Figures().Waiting <= sectionCount*queueRest
	}, workerWait, time.Millisecond)
	awaitQueuesAtRest(t, tt.group)
	w.Stop()
	requireNothingLeft(t, tt.group)
}

// receive waits for the worker to send.
func receive[V any](t *testing.T, from <-chan V) V {
	t.Helper()
	select {
	case got := <-from:
		return got
	case <-time.After(workerWait):
		require.FailNow(t, "the worker said nothing")
	}
	var none V
	return none
}
