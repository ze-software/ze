//go:build race || debug

// Related: step_stop.go -- how a test reaches a step, in a race or a debug build
// Related: delayed_test.go -- the same rules with no stop

package attrtable

import (
	"encoding/binary"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// gate holds whoever arrives at one step.
type gate struct {
	arrived chan struct{}
	open    chan struct{}
}

// await waits until somebody stands at the gate.
func (g gate) await(t *testing.T) {
	t.Helper()
	receive(t, g.arrived)
}

// steps counts the arrivals at each step of a group, and runs what a test put
// at one of them. What it runs can stop there, or do what another goroutine
// would do at that moment.
type steps struct {
	mu     sync.Mutex
	counts map[step]int
	acts   map[step]map[int]func()
}

func watchSteps(g *Group) *steps {
	s := &steps{counts: map[step]int{}, acts: map[step]map[int]func(){}}
	call := func(where step) {
		s.mu.Lock()
		s.counts[where]++
		act := s.acts[where][s.counts[where]]
		s.mu.Unlock()
		if act != nil {
			act()
		}
	}
	g.stops.call.Store(&call)
	return s
}

// on runs act at the nth arrival at where from now on.
func (s *steps) on(where step, nth int, act func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.acts[where] == nil {
		s.acts[where] = map[int]func(){}
	}
	s.acts[where][s.counts[where]+nth] = act
}

// stop holds the nth arrival at where from now on, until open is closed.
func (s *steps) stop(where step, nth int) gate {
	g := gate{arrived: make(chan struct{}), open: make(chan struct{})}
	s.on(where, nth, func() {
		close(g.arrived)
		select {
		case <-g.open:
		case <-time.After(2 * workerWait): // the test has failed, and its cleanup waits
		}
	})
	return g
}

func (s *steps) count(where step) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[where]
}

// TestReadStartRepeatsUntilTheEpochHolds stops a reader before its second count,
// and a drain between its look at the counters and its move of the epoch.
//
// VALIDATES: AC-12: a read begins only when the epoch it reads after counting is
// the one it is counted in, so nothing is freed until that read ends.
// PREVENTS: a reader counted where a drain has looked already, whose value is
// freed under it two moves later.
func TestReadStartRepeatsUntilTheEpochHolds(t *testing.T) {
	tt := newTestTables()
	value := [][]byte{[]byte("192.0.2.1")}
	refs := storeAll(t, tt.nextHops, value)
	watched := watchSteps(tt.group)
	move := func() {
		came, _ := tt.group.move()
		require.Equal(t, epochMoved, came)
	}
	watched.on(stepReadCounts, 1, move) // the first count is in an epoch that has passed
	second := watched.stop(stepReadCounts, 2)

	var mark Mark
	begun := make(chan struct{})
	var others sync.WaitGroup
	others.Go(func() {
		mark = tt.group.Mark(ReadShow)
		close(begun)
	})
	second.await(t)
	move()
	drain := watched.stop(stepEpochMoves, 1) // it finds no reader of the epoch the reader read last
	others.Go(func() { tt.group.move() })
	drain.await(t)
	close(second.open)
	receive(t, begun)
	requireValues(t, tt.nextHops, refs, value)
	releaseAll(t, tt.nextHops, refs)
	close(drain.open)
	others.Wait()

	drainWhatPassed(tt.group)
	require.Equal(t, 1, tt.nextHops.Figures().Waiting, "the value was freed under a reader")
	requireValues(t, tt.nextHops, refs, value)
	mark.End()
	requireNothingLeft(t, tt.group)
}

// TestReleaseEpochIsReadAfterTheCount moves the epoch and begins a read while a
// release holds the lock, before and after the count reaches 0.
//
// VALIDATES: AC-14: the item carries an epoch that is not older than any reader
// that can have found it.
// PREVENTS: an item that is queued with the epoch from before the last reader,
// and freed under it.
func TestReleaseEpochIsReadAfterTheCount(t *testing.T) {
	for name, where := range map[string]step{"before the count is 0": stepReleaseCounts, "after the count is 0": stepReleaseAtZero} {
		t.Run(name, func(t *testing.T) {
			tt := newTestTables()
			value := [][]byte{[]byte("192.0.2.1")}
			refs := storeAll(t, tt.nextHops, value)
			var mark Mark
			watchSteps(tt.group).on(where, 1, func() {
				came, _ := tt.group.move()
				require.Equal(t, epochMoved, came)
				mark = tt.group.Mark(ReadElection)
				requireValues(t, tt.nextHops, refs, value)
			})
			releaseAll(t, tt.nextHops, refs)
			drainWhatPassed(tt.group)
			require.Equal(t, 1, tt.nextHops.Figures().Waiting, "the value was freed under a reader")
			requireValues(t, tt.nextHops, refs, value)
			mark.End()
			requireNothingLeft(t, tt.group)
		})
	}
}

// TestEpochMovesOneStepAtATime lets one drain move the epoch while another
// stands between its look at the counters and its move.
//
// VALIDATES: AC-14: both together move it once, and a reader of the epoch in
// between still protects what it sees.
// PREVENTS: an epoch that passes readers nobody looked for.
func TestEpochMovesOneStepAtATime(t *testing.T) {
	tt := newTestTables()
	value := [][]byte{[]byte("192.0.2.1")}
	refs := storeAll(t, tt.nextHops, value)
	before := tt.group.marks.epoch.Load()
	var mark Mark
	watchSteps(tt.group).on(stepEpochMoves, 1, func() {
		came, _ := tt.group.move()
		require.Equal(t, epochMoved, came)
		mark = tt.group.Mark(ReadFilter)
	})
	tt.group.move()
	require.Equal(t, before+1, tt.group.marks.epoch.Load())
	requireValues(t, tt.nextHops, refs, value)
	releaseAll(t, tt.nextHops, refs)
	drainWhatPassed(tt.group)
	require.Equal(t, 1, tt.nextHops.Figures().Waiting, "the value was freed under a reader")
	mark.End()
	requireNothingLeft(t, tt.group)
}

// TestFreedListGivesBackItsOwnValues stops a drain between the free of a list
// and the release of its values, and puts another list in the position.
//
// VALIDATES: AC-14: the values of the freed list lose one reference each, and
// those of the other list lose none.
// PREVENTS: values read from a position that belongs to another list by then.
func TestFreedListGivesBackItsOwnValues(t *testing.T) {
	tt := newTestTables()
	freed := tt.list(t, 1, "192.0.2.1", "65000:1")
	section, _ := freed.split()
	require.NoError(t, tt.lists.Release(freed))
	require.True(t, tt.group.advance())

	drain := watchSteps(tt.group).stop(stepListFreed, 1)
	var others sync.WaitGroup
	others.Go(func() { tt.lists.shorten(section, 0) })
	drain.await(t)
	// Find a list for the same section. Those for other sections stay stored: to
	// release them could free a list, which is not what this test counts.
	var other ListRef[testList]
	med := uint32(1)
	for {
		med++
		other = tt.list(t, med, "192.0.2.2", "65000:2")
		if i, _ := other.split(); i == section {
			break
		}
	}
	require.Equal(t, positionsReused, other == freed, "the position is not the one of the freed list")
	lists := tt.lists.Figures().Live
	close(drain.open)
	others.Wait()

	require.Equal(t, lists, tt.lists.Figures().Live)
	require.Equal(t, 1, tt.nextHops.Figures().Waiting, "the next hop of the freed list was not given back")
	require.Equal(t, 1, tt.communities.Figures().Waiting)
	tt.requireList(t, other, med, "192.0.2.2", "65000:2")
	i, cell := mustList(t, tt, other).NextHop.split()
	require.Equal(t, uint32(lists), *tt.nextHops.cells.item(i, cell).count, "a stored list lost a reference to its next hop")
}

func mustList(t *testing.T, tt *testTables, ref ListRef[testList]) testList {
	t.Helper()
	list, err := tt.lists.List(ref)
	require.NoError(t, err)
	return list
}

// TestReleaseTakesAFixedNumberOfTurns counts the turns of single releases, and
// of single steps of the worker, in queues that are far too long.
//
// VALIDATES: AC-12: at most two turns for a release, also when they only drop
// entries and when the values of a freed list lose their last reference with it,
// and at most 1024 for the worker under one hold of a lock.
// PREVENTS: one withdrawal that walks a full queue, or sets off a chain.
func TestReleaseTakesAFixedNumberOfTurns(t *testing.T) {
	const section, many = 5, 3 * workerTurns
	// turnsOf counts what one call takes, with every entry free to go.
	turnsOf := func(t *testing.T, tt *testTables, watched *steps, call func()) int {
		t.Helper()
		require.True(t, tt.group.advance())
		before := watched.count(stepTurn)
		call()
		return watched.count(stepTurn) - before
	}
	t.Run("long paths", func(t *testing.T) {
		tt := newTestTables()
		watched := watchSteps(tt.group)
		paths := pathsInSection(&tt.paths.nodes, section, queueRest+20, segmentASMax)
		refs := make([]PathRef, len(paths))
		for n, path := range paths {
			refs[n] = tt.storePath(t, path)
		}
		last := len(refs) - 1
		mark := tt.group.Mark(ReadShow)
		defer mark.End()
		for _, ref := range refs[:last] {
			require.NoError(t, tt.paths.Release(ref))
		}
		mark.End()
		require.Equal(t, releaseTurns, turnsOf(t, tt, watched, func() { require.NoError(t, tt.paths.Release(refs[last])) }))
		requireNothingLeft(t, tt.group)
	})
	t.Run("values in use again", func(t *testing.T) {
		tt := newTestTables()
		watched := watchSteps(tt.group)
		values := valuesInSection(&tt.nextHops.cells, section, many+2)
		refs := storeAll(t, tt.nextHops, values)
		mark := tt.group.Mark(ReadShow)
		defer mark.End()
		releaseAll(t, tt.nextHops, refs[:many])
		storeAll(t, tt.nextHops, values[:many])
		mark.End()
		require.Equal(t, releaseTurns, turnsOf(t, tt, watched, func() { releaseAll(t, tt.nextHops, refs[many:many+1]) }))
		require.Equal(t, many+1-releaseTurns, tt.group.entries())
		require.Equal(t, workerTurns, turnsOf(t, tt, watched, func() { tt.nextHops.cells.shorten(section, queueRest) }))
		require.Equal(t, many+1, tt.nextHops.Figures().Live)
		releaseAll(t, tt.nextHops, refs[:many])
		releaseAll(t, tt.nextHops, refs[many+1:])
		requireNothingLeft(t, tt.group)
	})
	t.Run("lists with their values", func(t *testing.T) {
		tt := newTestTables()
		watched := watchSteps(tt.group)
		hops := valuesInSection(&tt.nextHops.cells, section, 20000)
		filler, hops := hops[:queueRest+10], hops[queueRest+10:]
		fillers := storeAll(t, tt.nextHops, filler)
		// Lists of one section, each with a next hop of its own.
		var lists []ListRef[testList]
		var spare []ListRef[testList]
		for n := 0; len(lists) < queueRest+10; n++ {
			ref := tt.list(t, uint32(n), string(hops[n]), "65000:1")
			if i, _ := ref.split(); i == section {
				lists = append(lists, ref)
			} else {
				spare = append(spare, ref)
			}
		}
		mark := tt.group.Mark(ReadShow)
		defer mark.End()
		releaseAll(t, tt.nextHops, fillers)
		last := len(lists) - 1
		for _, ref := range lists[:last] {
			require.NoError(t, tt.lists.Release(ref))
		}
		mark.End()
		before := tt.lists.Figures().Waiting
		require.Equal(t, releaseTurns, turnsOf(t, tt, watched, func() { require.NoError(t, tt.lists.Release(lists[last])) }))
		require.Equal(t, before+1-releaseTurns, tt.lists.Figures().Waiting)
		require.Equal(t, len(filler)+releaseTurns, tt.nextHops.Figures().Waiting, "the next hops of the freed lists do not wait")
		for _, ref := range spare {
			require.NoError(t, tt.lists.Release(ref))
		}
		requireNothingLeft(t, tt.group)
	})
}

// idleWorker starts a worker and waits until it began to look at the queues.
func idleWorker(t *testing.T, g *Group, watched *steps) *Worker {
	t.Helper()
	began := make(chan struct{})
	watched.on(stepWorkerRound, 1, func() { close(began) })
	w := startWorker(t, g)
	receive(t, began)
	return w
}

// TestReleaseOverTheBoundWakesTheWorker withdraws long paths that share nothing,
// with no reader, and then releases nothing more.
//
// VALIDATES: AC-12: every queue goes down to queueRest, round after round.
// PREVENTS: thousands of nodes that stay for ever, because each one that is
// freed queues its parent.
func TestReleaseOverTheBoundWakesTheWorker(t *testing.T) {
	tt := newTestTables()
	watched := watchSteps(tt.group)
	w := idleWorker(t, tt.group, watched)
	paths := pathsInSection(&tt.paths.nodes, 9, queueRest+50, segmentASMax)
	refs := make([]PathRef, len(paths))
	for n, path := range paths {
		refs[n] = tt.storePath(t, path)
	}
	for _, ref := range refs {
		require.NoError(t, tt.paths.Release(ref))
	}
	awaitQueuesAtRest(t, tt.group)
	w.Stop()
	require.LessOrEqual(t, tt.paths.Figures().Waiting, queueRest)
	requireNothingLeft(t, tt.group)
}

// TestReadThatEndsAsTheWorkerLooksWakesIt ends a read after the worker found it
// and before the worker sleeps, at both steps between the two.
//
// VALIDATES: AC-12: every queue goes down, with no later release.
// PREVENTS: a wake that is lost between the look of the worker and its sleep.
func TestReadThatEndsAsTheWorkerLooksWakesIt(t *testing.T) {
	for name, where := range map[string]step{"before it rests": stepWorkerFoundRead, "as it rests": stepWorkerRests} {
		t.Run(name, func(t *testing.T) {
			tt := newTestTables()
			watched := watchSteps(tt.group)
			worker := watched.stop(where, 1)
			refs := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 2, 4*queueRest))
			mark := tt.group.Mark(ReadShow)
			defer mark.End()
			releaseAll(t, tt.nextHops, refs)
			w := startWorker(t, tt.group)
			worker.await(t)
			// What the releases and the start left in the channel is gone, so
			// only the end of the read can wake the worker.
			select {
			case <-tt.group.waker():
			default:
			}
			mark.End()
			close(worker.open)
			awaitQueuesAtRest(t, tt.group)
			w.Stop()
			requireNothingLeft(t, tt.group)
		})
	}
}

// TestReadThatStartsAgainWakesTheWorker moves the epoch before a read counts
// itself, and lets the worker find that count and sleep before the read starts
// again.
//
// VALIDATES: AC-12: a start that leaves its counter wakes the worker, as the end
// of a read does, so the queue goes down while that read still runs.
// PREVENTS: a worker that rests on a start that is then repeated, and sleeps over
// a queue that is too long.
func TestReadThatStartsAgainWakesTheWorker(t *testing.T) {
	tt := newTestTables()
	refs := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 2, 4*queueRest))
	before := tt.group.Mark(ReadShow)
	defer before.End()
	releaseAll(t, tt.nextHops, refs)
	before.End()
	<-tt.group.wake // from here on, only the start of the read can wake the worker

	watched := watchSteps(tt.group)
	rests := make(chan struct{})
	watched.on(stepWorkerRests, 1, func() { close(rests) })
	watched.on(stepReadCounts, 1, func() {
		came, _ := tt.group.move()
		require.Equal(t, epochMoved, came)
	})
	var w *Worker
	watched.on(stepReadCounted, 1, func() {
		w = startWorker(t, tt.group)
		receive(t, rests)
	})
	mark := tt.group.Mark(ReadShow)
	defer mark.End()
	require.Greater(t, watched.count(stepReadCounts), 1, "the read did not start again")
	awaitQueuesAtRest(t, tt.group)
	w.Stop()
	mark.End()
	requireNothingLeft(t, tt.group)
}

// TestReadThatEndsLooksAfterItsCount lets a queue grow, and the worker find the
// read and sleep, while that read is about to leave its counter.
//
// VALIDATES: AC-12: the end of a read looks for a queue that is too long after
// it has taken itself out of its counter.
// PREVENTS: a read that saw no long queue, and then leaves the worker asleep
// over one that grew before its count.
func TestReadThatEndsLooksAfterItsCount(t *testing.T) {
	tt := newTestTables()
	watched := watchSteps(tt.group)
	refs := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 2, 4*queueRest))
	mark := tt.group.Mark(ReadShow)
	rests := make(chan struct{})
	watched.on(stepWorkerRests, 1, func() { close(rests) })
	var w *Worker
	watched.on(stepReadLeaves, 1, func() {
		releaseAll(t, tt.nextHops, refs)
		w = startWorker(t, tt.group)
		receive(t, rests)
		// The worker takes what the releases left, and still finds the read.
		require.Eventually(t, func() bool { return len(tt.group.waker()) == 0 }, workerWait, time.Millisecond)
	})
	mark.End()
	awaitQueuesAtRest(t, tt.group)
	w.Stop()
	requireNothingLeft(t, tt.group)
}

// TestWorkerRestsWhileAReadHoldsTheEpoch releases 100,000 values during one
// read.
//
// VALIDATES: AC-12: they cost the worker no round, and the end of the read makes
// the queues go down.
// PREVENTS: a mass withdrawal during a long show that starts the worker once for
// each release.
func TestWorkerRestsWhileAReadHoldsTheEpoch(t *testing.T) {
	count := 100000
	if testing.Short() {
		count = 10000
	}
	tt := newTestTables()
	watched := watchSteps(tt.group)
	w := idleWorker(t, tt.group, watched)
	rests := make(chan struct{})
	watched.on(stepWorkerRests, 1, func() { close(rests) })

	first := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 0, 2*queueRest))
	mark := tt.group.Mark(ReadShow)
	defer mark.End()
	releaseAll(t, tt.nextHops, first)
	receive(t, rests)
	rounds := watched.count(stepWorkerRound)
	for n := range count {
		value := binary.BigEndian.AppendUint32([]byte("during"), uint32(n))
		ref, err := tt.nextHops.Store(value)
		require.NoError(t, err)
		require.NoError(t, tt.nextHops.Release(ref))
	}
	// One wake from before the worker rested can still be on its way, and that
	// one starts no round either.
	require.Equal(t, rounds, watched.count(stepWorkerRound))
	require.Equal(t, count+len(first), tt.nextHops.Figures().Waiting)
	mark.End()
	awaitQueuesAtRest(t, tt.group)
	require.Greater(t, watched.count(stepWorkerRound), rounds)
	w.Stop()
	requireNothingLeft(t, tt.group)
}

// TestStoppedWorkerLeavesTheQueues stops a worker and starts another.
//
// VALIDATES: Stop waits for the worker, and a new one shortens a queue that was
// too long before it started, with no release to wake it.
// PREVENTS: a worker that outlives the plugin, and a queue that grew before the
// start and that nobody looks at.
func TestStoppedWorkerLeavesTheQueues(t *testing.T) {
	tt := newTestTables()
	watched := watchSteps(tt.group)
	w := idleWorker(t, tt.group, watched)
	w.Stop()
	w.Stop()
	rounds := watched.count(stepWorkerRound)
	refs := storeAll(t, tt.nextHops, valuesInSection(&tt.nextHops.cells, 1, 2*queueRest))
	mark := tt.group.Mark(ReadShow)
	releaseAll(t, tt.nextHops, refs)
	mark.End()
	require.Equal(t, rounds, watched.count(stepWorkerRound))
	require.Equal(t, 2*queueRest, tt.group.entries())
	<-tt.group.wake // the start has to look by itself
	w = startWorker(t, tt.group)
	awaitQueuesAtRest(t, tt.group)
	w.Stop()
	requireNothingLeft(t, tt.group)
}

// pathsInSection makes count paths of ases AS numbers each that share no node
// and are in one section.
func pathsInSection(n *nodes, section uint32, count, ases int) [][]byte {
	paths := make([][]byte, 0, count)
	for first := uint32(1); len(paths) < count; first += segmentASMax {
		if sectionOf(n.hash(0, first, first+1)) == section {
			paths = append(paths, countingPath(first, ases))
		}
	}
	return paths
}
