// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value is not freed at once
// RFC naming: untagged -- tests the worker that frees what the stores release
// Related: host.go -- startSharedWorkerLocked and releaseStores, under test

package adj_rib_in

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestTableWorkerStopsWithThePlugin runs the workers of a plugin with two network
// instances from its start to its end, through the calls that runAdjRIBInPlugin
// makes. It holds the lock of the last store while the stores are released, so that
// it can look between the first release and the last.
//
// VALIDATES: what the stores released before the start is freed with no further
// release; one worker serves every instance, and stays when one of them is removed;
// at the end it is joined after the last store is empty, and none is left.
// PREVENTS: memory that waits for ever, a worker that the removal of a VRF stops,
// and one that stops while stores still release.
//
// MUTATION: for the start, leave out startSharedWorkerLocked in start; for the
// removal, call releaseStores in dropRemovedInstances; for the end, stop the worker
// before the loop of releaseStores.
func TestTableWorkerStopsWithThePlugin(t *testing.T) {
	host := newWiredHost(t)
	// A worker of the test is refused for as long as the plugin has its own.
	hasWorker := func() bool {
		t.Helper()
		worker, err := host.shared.group.StartWorker(attrtable.WorkerConfig{
			Clock: clock.RealClock{}, LongRead: func(attrtable.LongRead) {}, LongReadEnded: func() {},
		})
		if err != nil {
			require.ErrorIs(t, err, attrtable.ErrWorkerRunning)
			return true
		}
		worker.Stop()
		return false
	}
	waiting := func() int {
		entries := 0
		for _, table := range host.shared.group.Tables() {
			entries += table.Figures().Waiting
		}
		return entries
	}
	routesOf := func(r *AdjRIBInManager) int {
		r.mu.RLock()
		defer r.mu.RUnlock()
		return installedCount(r)
	}
	feed := func(instance string, owner uint64, count uint16) *wiredSource {
		t.Helper()
		source := newWiredSource(t, host, "10.0.0.1", owner)
		source.instance = instance
		source.state(rpc.SessionStateUp)
		for number := range count {
			source.receive(wiredBody(reuseAttributes(1, number), reuseNLRI(1, number)))
		}
		return source
	}

	// Far more than the queues of all sections keep at rest. A read that is marked
	// meanwhile keeps each release from freeing an older one itself.
	const released = uint16(4096)
	leaving := feed("", 1, released)
	read := host.shared.group.Mark(attrtable.ReadReplay)
	leaving.state(rpc.SessionStateDown)
	read.End()
	before := waiting()
	require.GreaterOrEqual(t, before, int(released), "nothing frees what was released before the start")

	host.start(nil)
	require.True(t, hasWorker())
	require.Eventually(t, func() bool { return waiting() < before/4 }, 10*time.Second, time.Millisecond,
		"the worker looks at the queues when it starts")

	feed("", 2, 8)
	feed("red", 1, 8)
	feed("blue", 1, 8)
	host.setConfigured(map[string]bool{"red": true})
	require.NoError(t, host.dropRemovedInstances())
	require.Nil(t, host.forInstanceIfExists("blue"))
	require.True(t, hasWorker(), "the instances that stay need the worker")
	first, last := host.forInstance(""), host.forInstance("red")
	require.Equal(t, 8, routesOf(first))
	require.Equal(t, 8, routesOf(last))

	// The order in which the plugin ends, as runAdjRIBInPlugin has it.
	host.stopScanners()
	host.releaseValidationOwner()
	last.mu.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		host.releaseStores()
	}()
	assert.Eventually(t, func() bool { return routesOf(first) == 0 }, 10*time.Second, time.Millisecond,
		"the first store was not released")
	stillThere := hasWorker()
	held := installedCount(last)
	last.mu.Unlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("releaseStores did not return")
	}
	require.True(t, stillThere, "the worker stopped before the last store was released")
	require.Equal(t, 8, held)
	require.Zero(t, routesOf(last))
	require.False(t, hasWorker(), "the plugin left its worker running")
}
