// Design: docs/architecture/fib/README.md -- one stale sweep for each network instance
// Related: ../../../component/sysrib/stalesweep/schedule.go -- Schedule
// Related: fibkernel.go -- waitAndSweepStale, sweepInstance, sweepShared
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package fibkernel

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
)

const (
	// sweepTestInstance is a configured instance and sweepTestTable its table.
	sweepTestInstance = "blue"
	sweepTestTable    = uint32(1001)
	// sweepTestOldTable belongs to no configured instance.
	sweepTestOldTable = uint32(77)
	sweepTestPrefix   = "203.0.113.0/24"
	// sweepTestWait bounds, in real time, the wait for the sweep goroutine.
	sweepTestWait = 5 * time.Second
)

// sweepStale runs the whole sweep of a router with no named instance, for the
// tests of what one sweep does to the kernel.
func (f *fibKernel) sweepStale(stale map[routeKey]string) {
	f.sweepInstance(networkinstance.DefaultName, stale)
	f.sweepShared()
}

// sweepRun is one running waitAndSweepStale on a clock the test moves. The
// kernel holds sweepTestPrefix in each table the run was started with.
type sweepRun struct {
	t       *testing.T
	bus     *rfc4724FIBTestBus
	clock   *sim.FakeClock
	start   time.Time
	backend *deleteLogBackend
	fib     *fibKernel
	done    chan struct{}
	// opening is the system RIB that begin answers the first replay request for,
	// nil when it answers by itself or when the test does.
	opening *slowSystemRIB
}

// prepareSweep publishes the instance blue and answers a run that has not
// started, so a test can note a deferral first. The system RIB of the run answers
// each replay request at once.
func prepareSweep(t *testing.T, tables ...uint32) *sweepRun {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	clearNotes := func() {
		ribevents.ClearSelectionDeferred()
		ribevents.ClearSelectionDeferredInInstance(sweepTestInstance)
	}
	clearNotes()
	t.Cleanup(clearNotes)

	instances, err := networkinstance.NewRegistry([]networkinstance.Instance{
		{Name: sweepTestInstance, TableID: sweepTestTable},
	})
	if err != nil {
		t.Fatal(err)
	}
	previous := networkinstance.GetRegistry()
	networkinstance.SetRegistry(instances)
	t.Cleanup(func() { networkinstance.SetRegistry(previous) })

	bus := newRFC4724FIBTestBus()
	if prevBus := getEventBus(); prevBus != nil {
		t.Cleanup(func() { setEventBus(prevBus) })
	}
	setEventBus(bus)
	answerReplays(t, bus)

	backend := &deleteLogBackend{mockBackend: newMockBackend()}
	for _, table := range tables {
		backend.zeRoutes = append(backend.zeRoutes,
			installedRoute{prefix: sweepTestPrefix, nextHop: "192.0.2.1", table: table})
	}
	start := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	run := &sweepRun{
		t: t, bus: bus, clock: sim.NewFakeClock(start), start: start,
		backend: backend, fib: newFIBKernel(backend), done: make(chan struct{}),
	}
	run.fib.clock = run.clock
	return run
}

// begin starts the wait and returns once it listens and has read the notes.
func (r *sweepRun) begin(sweepDelay time.Duration) {
	r.t.Helper()
	stale := r.fib.startupSweep()
	ready := make(chan struct{})
	ctx := r.t.Context()
	go func() {
		defer close(r.done)
		r.fib.waitAndSweepStale(ctx, stale, sweepDelay, ready)
	}()
	<-ready
	if r.opening != nil {
		r.opening.answer(r.opening.awaitRequest())
	}
}

func (r *sweepRun) deferSelection(instance string, bound time.Duration) {
	r.t.Helper()
	if _, err := ribevents.SelectionDeferred.Emit(r.bus,
		&ribevents.SelectionDeferredEvent{NetworkInstance: instance, MaxDelay: bound}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *sweepRun) completeSelection(instance string) {
	r.t.Helper()
	ribevents.ClearSelectionDeferredInInstance(instance)
	if _, err := ribevents.SelectionComplete.Emit(r.bus,
		&ribevents.SelectionCompleteEvent{NetworkInstance: instance}); err != nil {
		r.t.Fatal(err)
	}
}

// sweptTables answers the tables the sweep removed the route from, sorted.
func (r *sweepRun) sweptTables() []uint32 {
	r.fib.mu.RLock()
	defer r.fib.mu.RUnlock()
	tables := make([]uint32, 0, len(r.backend.deletes))
	for i := range r.backend.deletes {
		tables = append(tables, r.backend.deletes[i].table)
	}
	slices.Sort(tables)
	return tables
}

// awaitSwept waits until the sweep removed the route from exactly these tables.
func (r *sweepRun) awaitSwept(tables ...uint32) {
	r.t.Helper()
	slices.Sort(tables)
	r.await("the tables swept", func() bool { return slices.Equal(r.sweptTables(), tables) })
}

// requireSwept fails unless the route is gone from exactly these tables now.
func (r *sweepRun) requireSwept(when string, tables ...uint32) {
	r.t.Helper()
	slices.Sort(tables)
	if got := r.sweptTables(); !slices.Equal(got, tables) {
		r.t.Fatalf("%s: swept tables %v, want %v", when, got, tables)
	}
}

// awaitDeadline waits until the next sweep is planned at this time after the
// start. It proves the goroutine has acted on what the test did before it, so
// a check that nothing was removed looks at a settled state.
func (r *sweepRun) awaitDeadline(after time.Duration) {
	r.t.Helper()
	r.await("a sweep planned "+after.String()+" after the start", func() bool {
		next, armed := r.clock.NextTimer()
		if !armed {
			return false
		}
		return next.Equal(r.start.Add(after))
	})
}

func (r *sweepRun) awaitDone() {
	r.t.Helper()
	select {
	case <-r.done:
	case <-time.After(sweepTestWait):
		r.t.Fatal("waitAndSweepStale did not return after the last instance was swept")
	}
}

func (r *sweepRun) await(what string, reached func() bool) {
	r.t.Helper()
	limit := time.Now().Add(sweepTestWait)
	for !reached() {
		if time.Now().After(limit) {
			next, armed := r.clock.NextTimer()
			r.t.Fatalf("no %s: swept tables %v, next sweep %v after the start (planned %v)",
				what, r.sweptTables(), next.Sub(r.start), armed)
		}
		time.Sleep(time.Millisecond)
	}
}

// Goal: the end of BGP's wait in one network instance removes the stale routes
// of that instance alone.
// Method: hold a stale route in the default table, in the table of blue and in
// a table of no instance, defer both instances, and complete them in turn and
// at the same moment.
//
// VALIDATES: AC-18 (a), (c), (d).
// PREVENTS: the first instance that converges removing the routes another
// instance still forwards on.
// RFC requirement: RFC4724-4.1-6 positive -- when route selection completes in a network instance, the stale routes of that instance are removed, and the routes of a table no instance is configured for are removed with those of the default instance.
// RFC requirement: RFC4724-4.1-6 negative -- the stale routes of a network instance whose route selection has not completed stay in the kernel when another instance completes.
func TestSweepLeavesTheInstanceStillDeferred(t *testing.T) {
	const sweepDelay, bound = 30 * time.Second, 120 * time.Second

	t.Run("one after the other", func(t *testing.T) {
		run := prepareSweep(t, mainTableID, sweepTestTable, sweepTestOldTable)
		run.begin(sweepDelay)
		run.deferSelection("", bound)
		run.deferSelection(sweepTestInstance, bound)
		run.awaitDeadline(bound + sweepDelay)
		run.requireSwept("both instances wait")

		run.completeSelection("")
		run.awaitSwept(mainTableID, sweepTestOldTable)
		run.awaitDeadline(bound + sweepDelay)
		run.requireSwept("the default instance completed", mainTableID, sweepTestOldTable)

		run.completeSelection(sweepTestInstance)
		run.awaitDone()
		run.requireSwept("both completed", mainTableID, sweepTestTable, sweepTestOldTable)
	})

	t.Run("at the same moment", func(t *testing.T) {
		run := prepareSweep(t, mainTableID, sweepTestTable)
		run.begin(sweepDelay)
		run.deferSelection("", bound)
		run.deferSelection(sweepTestInstance, bound)
		run.completeSelection(sweepTestInstance)
		run.completeSelection("")
		run.awaitDone()
		run.requireSwept("both completed", mainTableID, sweepTestTable)
	})
}

// Goal: a deferral BGP noted for one named instance before this plugin started
// holds that instance and no other.
// Method: note a deferral for blue, start with sweep-delay 0, and complete blue.
//
// VALIDATES: AC-18 (b).
// PREVENTS: the start reading the note of the default instance alone, which
// swept the table of a deferred instance at once.
// RFC requirement: RFC4724-4.1-6 negative -- the stale routes of a named instance BGP noted as deferred before fib-kernel started stay until that instance completes, while the default instance, which waits for nothing, is swept.
func TestSweepWaitsForANamedInstanceAlone(t *testing.T) {
	const bound = 120 * time.Second
	run := prepareSweep(t, mainTableID, sweepTestTable)
	ribevents.NoteSelectionDeferredInInstance(sweepTestInstance, bound)
	run.begin(0)

	run.awaitSwept(mainTableID)
	run.awaitDeadline(bound)
	run.requireSwept("blue is noted as deferred", mainTableID)

	run.completeSelection(sweepTestInstance)
	run.awaitDone()
	run.requireSwept("blue completed", mainTableID, sweepTestTable)
}

// Goal: an instance is held for as long as the event says, which can be longer
// than the wait that instance's own neighbors asked for.
// Method: note 60 seconds for blue, send selection-deferred with the 150
// seconds of the instance that feeds it, and look at 60, 90 and 120 seconds.
//
// VALIDATES: AC-22.
// PREVENTS: a sweep at the instance's own shorter bound, which removes the
// routes it imports from an instance that has not converged.
// RFC requirement: RFC4724-4.1-6 positive -- the stale routes of an instance held for the bound of the instance that feeds it stay past its own bound and are removed when its route selection completes.
func TestShortBoundFedInstanceOutlastsItsFeeder(t *testing.T) {
	const own, feeder = 60 * time.Second, 150 * time.Second
	for _, sweepDelay := range []time.Duration{0, 30 * time.Second} {
		t.Run("sweep-delay "+sweepDelay.String(), func(t *testing.T) {
			run := prepareSweep(t, mainTableID, sweepTestTable)
			ribevents.NoteSelectionDeferredInInstance(sweepTestInstance, own)
			run.begin(sweepDelay)
			run.deferSelection(sweepTestInstance, feeder)

			if sweepDelay > 0 {
				run.awaitDeadline(sweepDelay)
				run.clock.Add(sweepDelay)
			}
			run.awaitSwept(mainTableID)
			run.awaitDeadline(feeder + sweepDelay)
			for _, after := range []time.Duration{own, 90 * time.Second, 120 * time.Second} {
				run.clock.Add(run.start.Add(after).Sub(run.clock.Now()))
				run.awaitDeadline(feeder + sweepDelay)
				run.requireSwept(after.String()+" after the start", mainTableID)
			}

			run.completeSelection(sweepTestInstance)
			run.awaitDone()
			run.requireSwept("blue completed", mainTableID, sweepTestTable)
		})
	}

	t.Run("no completion ever arrives", func(t *testing.T) {
		run := prepareSweep(t, sweepTestTable)
		ribevents.NoteSelectionDeferredInInstance(sweepTestInstance, own)
		run.begin(0)
		run.deferSelection(sweepTestInstance, feeder)
		run.awaitDeadline(feeder)
		run.clock.Add(feeder)
		run.awaitDone()
		run.requireSwept("the bound of the event passed", sweepTestTable)
	})
}

// Goal: an instance BGP says it waited for nothing in is swept as on a router
// with no BGP, at sweep-delay and not before.
// Method: complete the default instance with no selection-deferred before it,
// early, late, and after one.
//
// VALIDATES: AC-24 (a).
// PREVENTS: a completion that ends the noted wait of an instance with no
// restarting neighbor removing the routes of its other protocols at once,
// before those had sweep-delay to announce them again.
// RFC requirement: RFC4724-4.1-6 negative -- a completion no selection-deferred came before does not remove stale routes earlier than sweep-delay after fib-kernel started.
func TestInstanceThatWaitedForNothingIsSweptAtSweepDelay(t *testing.T) {
	const sweepDelay, noted, bound = 30 * time.Second, 60 * time.Second, 120 * time.Second

	// begin notes both instances and holds blue, which is swept in no case.
	begin := func(t *testing.T) *sweepRun {
		t.Helper()
		run := prepareSweep(t, mainTableID, sweepTestTable)
		ribevents.NoteSelectionDeferred(noted)
		run.begin(sweepDelay)
		run.deferSelection(sweepTestInstance, bound)
		run.awaitDeadline(noted + sweepDelay)
		return run
	}

	t.Run("completed before sweep-delay", func(t *testing.T) {
		run := begin(t)
		run.completeSelection("")
		run.awaitDeadline(sweepDelay)
		run.requireSwept("completed at the start")
		run.clock.Add(sweepDelay - time.Second)
		run.awaitDeadline(sweepDelay)
		run.requireSwept("one second before sweep-delay")
		run.clock.Add(time.Second)
		run.awaitSwept(mainTableID)
		run.awaitDeadline(bound + sweepDelay)
		run.requireSwept("sweep-delay passed", mainTableID)
	})

	t.Run("completed after sweep-delay", func(t *testing.T) {
		run := begin(t)
		run.clock.Add(sweepDelay + 10*time.Second)
		run.awaitDeadline(noted + sweepDelay)
		run.requireSwept("the wait is still noted")
		run.completeSelection("")
		run.awaitSwept(mainTableID)
		run.awaitDeadline(bound + sweepDelay)
		run.requireSwept("completed", mainTableID)
	})

	t.Run("deferred and completed at once", func(t *testing.T) {
		run := begin(t)
		run.deferSelection("", bound)
		run.completeSelection("")
		run.awaitSwept(mainTableID)
		run.awaitDeadline(bound + sweepDelay)
		run.requireSwept("deferred and completed", mainTableID)
	})
}

// Goal: a named instance with no `bgp` block keeps the routes of its other protocols
// for the whole of sweep-delay, although BGP completes it at once.
// Method: complete blue with no selection-deferred and no note, and hold the default
// instance.
//
// VALIDATES: AC-24 (c).
// PREVENTS: the OSPF routes of a VRF without BGP going at the start, before OSPF had
// sweep-delay to announce them again.
func TestNamedInstanceWithoutBGPIsSweptAtSweepDelay(t *testing.T) {
	const sweepDelay, bound = 30 * time.Second, 120 * time.Second
	run := prepareSweep(t, mainTableID, sweepTestTable)
	run.begin(sweepDelay)
	run.deferSelection("", bound)
	run.completeSelection(sweepTestInstance)
	run.awaitDeadline(sweepDelay)
	run.clock.Add(sweepDelay - time.Second)
	run.awaitDeadline(sweepDelay)
	run.requireSwept("one second before sweep-delay")
	run.clock.Add(time.Second)
	run.awaitSwept(sweepTestTable)
	run.awaitDeadline(bound + sweepDelay)
	run.requireSwept("sweep-delay passed", sweepTestTable)
}

// Goal: the warning about the orphans of one instance outlives the sweep of the
// next one.
// Method: sweep an orphan of the default table, then an instance with none.
//
// VALIDATES: D29 -- the result of a sweep is kept for each instance.
// PREVENTS: a clean sweep of a second instance clearing the first's warning.
func TestSweepKeepsTheOrphanWarningOfEachInstance(t *testing.T) {
	orphanSubjects := func() []string {
		var subjects []string
		warnings := report.Warnings()
		for i := range warnings {
			if warnings[i].Code == reportCodeFIBOrphan {
				subjects = append(subjects, warnings[i].Subject)
			}
		}
		slices.Sort(subjects)
		return subjects
	}
	for _, tc := range []struct {
		name   string
		tables []uint32
		want   []string
	}{
		{"an orphan in the default instance", []uint32{mainTableID}, []string{"sweep"}},
		{"an orphan in the named instance", []uint32{sweepTestTable}, []string{"sweep network-instance blue"}},
		{"an orphan in each", []uint32{mainTableID, sweepTestTable}, []string{"sweep", "sweep network-instance blue"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := prepareSweep(t, tc.tables...)
			run.begin(30 * time.Second)
			run.deferSelection("", time.Minute)
			run.deferSelection(sweepTestInstance, time.Minute)
			run.completeSelection("")
			run.completeSelection(sweepTestInstance)
			run.awaitDone()
			if got := orphanSubjects(); !slices.Equal(got, tc.want) {
				t.Errorf("fib-orphan subjects = %q, want %q", got, tc.want)
			}
			warnings := report.Warnings()
			for i := range warnings {
				if !strings.HasPrefix(warnings[i].Message, "1 orphan routes removed") {
					t.Errorf("warning %q does not count one orphan", warnings[i].Message)
				}
			}
		})
	}
}

// sharedSweepBackend counts the sweeps of what no single table owns: the label
// entries and the nexthop objects.
type sharedSweepBackend struct {
	*fakeMPLSListBackend
	nexthopSweeps atomic.Int32
}

func (b *sharedSweepBackend) startupNexthopSweep() error { return nil }

func (b *sharedSweepBackend) sweepStaleNexthops() error { //nolint:unparam // nexthopSweepBackend names the error
	b.nexthopSweeps.Add(1)
	return nil
}

func (b *sharedSweepBackend) flushNexthops() error { return nil }

// Goal: the label entries and nexthop objects of the router are swept once, and
// not while an instance still waits.
// Method: hold one leftover label, complete the default instance, then blue.
//
// VALIDATES: D29 -- labels and nexthop objects are swept with the last instance.
// PREVENTS: the sweep of the first instance removing a label that still carries
// traffic into an instance BGP has not finished with.
func TestLabelsAreSweptWithTheLastInstance(t *testing.T) {
	const sweepDelay, bound = 30 * time.Second, 120 * time.Second
	run := prepareSweep(t)
	backend := &sharedSweepBackend{fakeMPLSListBackend: newFakeMPLSListBackend()}
	backend.listed = []uint32{100}
	store := newFakeLabelOwnerStore()
	store.seedBucket(t, 0, map[uint32]uint16{100: 2})
	run.fib = newFIBKernel(backend)
	run.fib.clock = run.clock
	run.fib.setLabelOwnerStore(store)
	labels := func() []uint32 {
		backend.mu.Lock()
		defer backend.mu.Unlock()
		return slices.Clone(backend.delCalls)
	}

	run.begin(sweepDelay)
	run.deferSelection(sweepTestInstance, bound)
	run.awaitDeadline(sweepDelay)
	run.clock.Add(sweepDelay)
	run.awaitDeadline(bound + sweepDelay)
	if got := labels(); len(got) != 0 {
		t.Fatalf("labels %v swept while an instance still waits", got)
	}
	if got := backend.nexthopSweeps.Load(); got != 0 {
		t.Fatalf("nexthop objects swept %d times while an instance still waits", got)
	}

	run.completeSelection(sweepTestInstance)
	run.awaitDone()
	if got := labels(); !slices.Equal(got, []uint32{100}) {
		t.Errorf("labels swept = %v, want 100 once", got)
	}
	if got := backend.nexthopSweeps.Load(); got != 1 {
		t.Errorf("nexthop objects swept %d times, want once", got)
	}
}
