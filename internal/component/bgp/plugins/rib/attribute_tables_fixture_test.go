// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value waits, and one worker of the process shortens the queues
// Related: compaction.go -- the worker
// Related: compaction_test.go -- the tests of the worker

package rib

import (
	"encoding/binary"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/clock"
)

// requireStillHeld frees everything that was released, and expects that holder
// still holds the route. To read the route would prove nothing: a released value
// stays readable until it is freed, and often after that. A table refuses a
// reference to a freed value. The attributes of the route MUST be its own, or a
// route that shares them can be what holds them. The caller MUST store nothing
// between the release and this call.
func requireStillHeld(t testing.TB, entry *storage.RouteEntry, holder string) {
	t.Helper()
	require.Zero(t, pool.DrainForTest(), "a marked read did not end")
	again := *entry // Release empties the entry that it is called on
	require.NoError(t, again.AddRef(), "%s must hold a reference to the route", holder)
	again.Release()
}

// sentBlockHeld frees everything that was released, and reports whether anything
// still holds the block. It asks the table, as requireStillHeld does.
func sentBlockHeld(t testing.TB, ref pool.SentRef) bool {
	t.Helper()
	require.Zero(t, pool.DrainForTest(), "a marked read did not end")
	if err := pool.RetainSent(ref); err != nil {
		require.ErrorIs(t, err, attrtable.ErrNotHeld)
		return false
	}
	pool.ReleaseSent(ref)
	return true
}

// waitingAtRest is how many released values one table keeps once its worker
// sleeps: 16 in each of its 16 sections.
const waitingAtRest = 16 * 16

// tableFigures counts what one attribute table holds.
func tableFigures(t testing.TB, name string) attrtable.Figures {
	t.Helper()
	for _, table := range pool.AllNamedPools() {
		if table.Name() == name {
			return table.Figures()
		}
	}
	t.Fatalf("bgp-rib has no table %s", name)
	return attrtable.Figures{}
}

// startSecondWorker tries to start one more worker of the attribute tables, and
// stops it when it did. It fails for as long as the process has a worker.
func startSecondWorker() error {
	worker, err := pool.StartWorker(attrtable.WorkerConfig{
		Clock:         clock.RealClock{},
		LongRead:      func(attrtable.LongRead) {},
		LongReadEnded: func() {},
	})
	if err != nil {
		return err
	}
	worker.Stop()
	return nil
}

// hasTheTableWorker reports whether rp runs the one worker of the process.
func hasTheTableWorker(t testing.TB, rp *ribPlugin) bool {
	t.Helper()
	rp.mu.Lock()
	running := rp.tableWorker != nil
	rp.mu.Unlock()
	if !running {
		return false
	}
	require.ErrorIs(t, startSecondWorker(), attrtable.ErrWorkerRunning)
	return true
}

// releasedLabels gives each value of releaseLabelStacks a number of its own.
var releasedLabels atomic.Uint64

// releaseLabelStacks stores label stacks that no route has, and releases them.
func releaseLabelStacks(t testing.TB, stacks int) {
	t.Helper()
	refs := make([]pool.LabelsRef, 0, stacks)
	for range stacks {
		stack := binary.BigEndian.AppendUint64([]byte{0xFF, 0xFF, 0xFF, 0xFF}, releasedLabels.Add(1))
		ref, err := pool.Labels.Store(stack)
		require.NoError(t, err)
		refs = append(refs, ref)
	}
	for _, ref := range refs {
		require.NoError(t, pool.Labels.Release(ref))
	}
}

// leaveLabelStacksWaiting releases label stacks under a marked read, so that
// each of them waits when the read ends. No release follows.
func leaveLabelStacksWaiting(t testing.TB, stacks int) {
	t.Helper()
	mark := pool.Mark(attrtable.ReadReplay)
	defer mark.End()
	releaseLabelStacks(t, stacks)
	require.GreaterOrEqual(t, tableFigures(t, "labels").Waiting, stacks, "a marked read must keep every released value")
}

// requireLabelQueuesShort waits until the worker shortened the queues of the
// table of label stacks.
func requireLabelQueuesShort(t testing.TB, what string) {
	t.Helper()
	require.Eventually(t, func() bool {
		return tableFigures(t, "labels").Waiting <= waitingAtRest
	}, 5*time.Second, 5*time.Millisecond, what)
}
