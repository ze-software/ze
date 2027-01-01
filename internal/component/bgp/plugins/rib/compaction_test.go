// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value waits, and one worker of the process shortens the queues
// Related: compaction.go -- the worker, and its report of a long read
// Related: attribute_tables_fixture_test.go -- values that wait

package rib

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// mustIntern stores a value in a table. The caller MUST give the reference back.
func mustIntern[K any](t *testing.T, table *attrtable.Values[K], data []byte) attrtable.ValueRef[K] {
	t.Helper()
	ref, err := table.Store(data)
	require.NoError(t, err)
	return ref
}

// TestCompactionSchedulerStartsOnPluginStartup starts the workers of a RIB while
// released values wait, and expects its table worker to free them.
//
// VALIDATES: AC-3 — the worker starts with the workers of the RIB, and looks at
// every queue once before it sleeps.
//
// PREVENTS: The worker never running, leaving released values unfreed.
func TestCompactionSchedulerStartsOnPluginStartup(t *testing.T) {
	leaveLabelStacksWaiting(t, 4096)
	initial := tableFigures(t, "labels").Waiting
	require.Greater(t, initial, waitingAtRest, "values must wait before the worker starts")

	r := newTestRIBManager(t)
	require.NoError(t, r.startRIBWorkers(t.Context()))
	t.Cleanup(r.shutdownReceivedSources)
	r.peerMu.RLock()
	worker := r.tableWorker
	r.peerMu.RUnlock()
	require.NotNil(t, worker, "another RIB of this test process still has the worker")

	assert.Eventually(t, func() bool {
		return tableFigures(t, "labels").Waiting <= waitingAtRest
	}, 5*time.Second, 5*time.Millisecond, "the worker must free released values")
}

// TestCompactionSchedulerStopsOnShutdown verifies that Stop ends the worker.
//
// VALIDATES: AC-4 — Stop returns once the worker ended (no goroutine leak), and
// the process can have another one after it.
//
// PREVENTS: Goroutine leak when plugin shuts down.
func TestCompactionSchedulerStopsOnShutdown(t *testing.T) {
	worker, err := startTableWorker(nil, clock.RealClock{})
	require.NoError(t, err)
	require.ErrorIs(t, startSecondWorker(), attrtable.ErrWorkerRunning)

	var wg sync.WaitGroup
	wg.Go(worker.Stop)

	// Wait for the worker to end, with a timeout.
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// Success — the worker ended
	case <-time.After(2 * time.Second):
		t.Fatal("the table worker did not end after Stop")
	}
	require.NoError(t, startSecondWorker(), "a stopped worker must leave its place")
}

// TestSchedulerCompactsAfterChurn verifies that after route churn the worker
// frees what was released, and nothing else.
//
// VALIDATES: AC-5 — Waiting values are freed after churn, and a held value reads
// as it was stored.
//
// PREVENTS: Memory leak under sustained route churn.
func TestSchedulerCompactsAfterChurn(t *testing.T) {
	// Store all first, then release most under a marked read, so that all of them
	// wait. The held ones are in the same chunks as the released ones.
	const values = 8192
	stored := func(i int) []byte { return []byte{0xCC, 0xDD, byte(i >> 8), byte(i), 0xAA, 0xBB} }
	refs := make([]pool.LabelsRef, 0, values)
	for i := range values {
		refs = append(refs, mustIntern(t, pool.Labels, stored(i)))
	}
	held := map[int]pool.LabelsRef{}
	mark := pool.Mark(attrtable.ReadReplay)
	defer mark.End()
	for i, ref := range refs {
		if i%4 == 0 {
			held[i] = ref
		} else {
			require.NoError(t, pool.Labels.Release(ref))
		}
	}
	mark.End()

	f := tableFigures(t, "labels")
	require.Greater(t, f.Waiting, waitingAtRest, "values must wait after the churn")
	require.Greater(t, f.WaitingOctets, int64(0), "and take memory")
	initialOctets := f.WaitingOctets

	worker, err := startTableWorker(nil, clock.RealClock{})
	require.NoError(t, err)
	defer worker.Stop()

	assert.Eventually(t, func() bool {
		f := tableFigures(t, "labels")
		return f.Waiting <= waitingAtRest && f.WaitingOctets < initialOctets
	}, 5*time.Second, 5*time.Millisecond, "waiting octets must go down")

	// Other values take the freed positions. What is held must still be there.
	refs = refs[:0]
	for i := range values {
		refs = append(refs, mustIntern(t, pool.Labels, []byte{0xEE, 0xDD, byte(i >> 8), byte(i), 0xAA, 0xBB}))
	}
	for i, ref := range held {
		data, err := pool.Labels.Value(ref)
		assert.NoError(t, err, "a held value must be readable after the worker ran")
		assert.Equal(t, stored(i), data, "a held value must read as it was stored")
		require.NoError(t, pool.Labels.Release(ref))
	}
	for _, ref := range refs {
		require.NoError(t, pool.Labels.Release(ref))
	}
}

// TestTableWorkerStopsWithThePlugin runs the plugin with two VRFs, removes one
// of them, and stops. A route of each RIB looks for the worker when its store
// releases it.
//
// VALIDATES: the process has one worker for all RIBs. Queues that were too long
// before it started go down, and so they do after a VRF left. At shutdown the
// stores release their routes after the other workers were told to stop and
// while the table worker still runs, and none is left at the end.
// PREVENTS: one worker for each VRF; a shutdown that stops the worker first and
// leaves the last releases to nobody; a worker that outlives the plugin.
func TestTableWorkerStopsWithThePlugin(t *testing.T) {
	prevPlugin, prevManager := activePlugin.Load(), activeManager.Load()
	t.Cleanup(func() {
		activePlugin.Store(prevPlugin)
		activeManager.Store(prevManager)
	})
	leaveLabelStacksWaiting(t, 4096)

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	stop := sync.OnceFunc(rp.shutdown)
	t.Cleanup(stop)
	cfg, _, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(),
		vrfTestConfigSections(map[string]uint32{"red": 1021, "blue": 1022}))
	require.NoError(t, err)
	require.NoError(t, rp.installConfig(cfg))
	require.NoError(t, rp.startWorkers(t.Context()))
	require.True(t, hasTheTableWorker(t, rp), "the plugin must run the one worker")
	requireLabelQueuesShort(t, "queues that were too long before the start must go down")

	cfg, _, err = parseRIBPluginConfigSections(cfg, vrfTestConfigSections(map[string]uint32{"blue": 1022}))
	require.NoError(t, err)
	require.NoError(t, rp.installConfig(cfg))
	require.True(t, hasTheTableWorker(t, rp), "the worker must outlive one VRF")
	leaveLabelStacksWaiting(t, 4096)
	requireLabelQueuesShort(t, "queues must go down after one VRF left")

	rp.mu.Lock()
	otherWorkers := rp.workerCtx
	rp.mu.Unlock()
	type release struct{ second, others error }
	var releases []release // written by shutdown alone, on this goroutine
	for _, name := range []string{"", "blue"} {
		mgr, ok := rp.ribForInstance(name)
		require.True(t, ok)
		source := storage.NewSourceReference(9, 9, func() {
			releases = append(releases, release{second: startSecondWorker(), others: otherWorkers.Err()})
		})
		entry, fingerprint, length, err := storage.ParseRouteEntry(mrtDumpAttrsFrom(1))
		require.NoError(t, err)
		entry.SetSourceReference(source)
		routes := storage.NewPeerRIB("192.0.2.9")
		require.NoError(t, routes.InsertEntry(family.IPv4Unicast, entry, fingerprint, length, []byte{24, 203, 0, 113}))
		entry.Release()
		source.Release()
		mgr.peerMu.Lock()
		mgr.bgpPeers[9] = routes
		mgr.peerMu.Unlock()
	}
	require.Empty(t, releases)

	stop()

	require.Len(t, releases, 2, "each store must release its route")
	for _, seen := range releases {
		require.ErrorIs(t, seen.second, attrtable.ErrWorkerRunning, "the table worker must run until the last store released its routes")
		require.ErrorIs(t, seen.others, context.Canceled, "the other workers must be stopped before a store releases its routes")
	}
	require.NoError(t, startSecondWorker(), "no worker may be left after shutdown")
}

// longReadClock is a clock that the test moves. It hands the function of each
// timer to the test, which calls it in place of the time.
type longReadClock struct {
	clock.RealClock
	timers chan func()

	mu  sync.Mutex
	now time.Time
}

// Now is the time the test moved the clock to.
func (c *longReadClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// AfterFunc hands f to the test.
func (c *longReadClock) AfterFunc(_ time.Duration, f func()) clock.Timer {
	c.timers <- f
	return longReadTimer{}
}

func (c *longReadClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// longReadTimer is a timer that the test fires.
type longReadTimer struct{}

func (longReadTimer) Stop() bool               { return true }
func (longReadTimer) Reset(time.Duration) bool { return true }
func (longReadTimer) C() <-chan time.Time      { return nil }

// longReadFindings are the findings of `ze doctor` about a long read.
func longReadFindings(r *RIBManager) []rpc.DoctorCheckDiagnostic {
	var found []rpc.DoctorCheckDiagnostic
	for _, finding := range r.runtimeHealthDoctorCheck() {
		if finding.Code == codeDoctorBGPRIBLongRead {
			found = append(found, finding)
		}
	}
	return found
}

// TestLongReadRaisesADoctorReport holds one marked read, first over short queues
// and then over long ones.
//
// VALIDATES: AC-12: with a queue that is too long, the report and the finding
// appear after 30 seconds, name what reads, and go when the read ends. With
// short queues the worker does not even set a timer.
// PREVENTS: memory that grows for hours with nothing that says why, and a report
// that stays after its cause.
func TestLongReadRaisesADoctorReport(t *testing.T) {
	require.Zero(t, pool.DrainForTest())
	r := newTestRIBManager(t)
	issues := attachTestIssues(t, r)
	clk := &longReadClock{timers: make(chan func(), 8), now: time.Unix(1_800_000_000, 0)}
	worker, err := startTableWorker(r.issues, clk)
	require.NoError(t, err)
	t.Cleanup(worker.Stop)

	mark := pool.Mark(attrtable.ReadReplay)
	defer mark.End()
	releaseLabelStacks(t, 1)
	require.Empty(t, clk.timers, "a read over short queues is no problem")
	require.Empty(t, longReadFindings(r))

	releaseLabelStacks(t, 4096)
	var expire func()
	select {
	case expire = <-clk.timers:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not find the read")
	}
	require.Empty(t, longReadFindings(r), "the read has not lasted yet")
	clk.advance(30 * time.Second)
	expire()

	require.Eventually(t, func() bool { return len(longReadFindings(r)) == 1 }, 5*time.Second, 5*time.Millisecond,
		"a read of 30 seconds over long queues must be a finding")
	require.Contains(t, longReadFindings(r)[0].Message, attrtable.ReadReplay.String(), "the finding must name what reads")
	require.NotEmpty(t, longReadFindings(r)[0].Fix)
	require.Eventually(t, func() bool { return len(issues.issues()) == 1 }, 5*time.Second, 5*time.Millisecond)
	require.Equal(t, codeDoctorBGPRIBLongRead, issues.issues()[0].Code)
	require.Contains(t, issues.issues()[0].Message, attrtable.ReadReplay.String())

	mark.End()
	require.Eventually(t, func() bool { return len(longReadFindings(r)) == 0 }, 5*time.Second, 5*time.Millisecond,
		"the finding must go when the read ends")
	require.Eventually(t, func() bool {
		issues.mu.Lock()
		defer issues.mu.Unlock()
		for _, cleared := range issues.cleared {
			if cleared.code == codeDoctorBGPRIBLongRead {
				return true
			}
		}
		return false
	}, 5*time.Second, 5*time.Millisecond, "the report must go too")
	requireLabelQueuesShort(t, "the end of the read must wake the worker")
}
