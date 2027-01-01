// Design: docs/architecture/mpls/mpls-kernel.md -- the fib-kernel drift check beside a commit
// Related: drift.go -- checkDriftWhile, the code under test
// Related: register.go -- OnConcurrentDriftCheck and the config callbacks

package fibkernel

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const callbackDriftCheckFK = "ze-plugin-callback:drift-check"

// checkDrift runs one check that nothing stops.
func (f *fibKernel) checkDrift() rpc.DriftCheckOutput {
	return f.checkDriftWhile(context.Background())
}

// handleDriftCheck runs one check as a caller that names the subsystem.
func (f *fibKernel) handleDriftCheck(string) (rpc.DriftCheckOutput, error) { //nolint:unparam // it has the signature of a drift-check handler.
	return f.checkDrift(), nil
}

// TestFIBKernelCommitDoesNotWaitForTheDriftCheck commits fib/kernel while the kernel
// still lists its routes for a drift check.
//
// VALIDATES: config-verify, config-apply, config-committed and a section-retire are
// answered while the check is held inside the listing, the commit takes effect, and
// the check then answers clean.
// PREVENTS: a commit that is refused or rolled back every time it meets a check of a
// full table, because the plugin has one second for it.
// Red when: register.go registers the check with OnDriftCheck, or checkDriftWhile
// holds f.mu over a listing.
func TestFIBKernelCommitDoesNotWaitForTheDriftCheck(t *testing.T) {
	harness := newConformanceHarness()
	t.Cleanup(func() { require.NoError(t, harness.Close()) })
	backend := newLabelDriftBackend()
	entered, release := make(chan struct{}), make(chan struct{})
	letGo := sync.OnceFunc(func() { close(release) })
	t.Cleanup(letGo) // runs before the harness closes, which waits for the check
	backend.beforeRoutes = func(dump int) {
		// The first listing is the startup sweep.
		if dump == 2 {
			close(entered)
			<-release
		}
	}
	newFIBBackend = func() routeBackend { return backend }
	ctx, cancel := context.WithTimeout(t.Context(), conformanceFKTimeout)
	defer cancel()
	before, after := conformanceTrees()
	require.NoError(t, harness.Apply(ctx, before))

	answer := make(chan json.RawMessage, 1)
	failed := make(chan error, 1)
	go func() {
		raw, err := harness.bridge.SendCallback(ctx, callbackDriftCheckFK, json.RawMessage(`{"subsystem":"fib-kernel"}`))
		if err != nil {
			failed <- err
			return
		}
		answer <- raw
	}()
	select {
	case <-entered:
	case err := <-failed:
		t.Fatalf("the check ended before it listed the kernel: %v", err)
	case <-ctx.Done():
		t.Fatal("the check did not list the kernel")
	}

	require.NoError(t, harness.Apply(ctx, after), "the commit waited for the check")
	observed, err := harness.Observe(ctx)
	require.NoError(t, err)
	assert.Equal(t, conformanceObservedState{FlushOnStop: true, SweepDelay: time.Minute}, observed)

	retire, err := json.Marshal(&rpc.ConfigOperationApplyInput{
		TransactionID: "retire-beside-check",
		Operation: rpc.ConfigOperation{
			Type:   rpc.OperationSectionRetire,
			Params: rpc.ConfigOperationParams{Config: json.RawMessage(`[{"root":"fib/kernel","table":1001,"network-instance":"red"}]`)},
		},
	})
	require.NoError(t, err)
	_, err = harness.bridge.SendCallback(ctx, "ze-plugin-callback:config-operation-apply", retire)
	require.NoError(t, err, "the section-retire waited for the check")

	select {
	case raw := <-answer:
		t.Fatalf("the held check answered: %s", raw)
	default:
	}
	letGo()
	select {
	case raw := <-answer:
		var out rpc.DriftCheckOutput
		require.NoError(t, json.Unmarshal(raw, &out))
		assert.Equal(t, string(drift.StatusClean), out.Status, out.Error)
	case err := <-failed:
		t.Fatalf("the check failed: %v", err)
	case <-ctx.Done():
		t.Fatal("the check did not answer")
	}
}

// TestFIBKernelDriftCheckBesideARetire retires a table while the kernel is read, and
// puts its route back as a rollback does.
//
// VALIDATES: neither a route that the commit takes out, nor one that the rollback
// installs again, nor one that only existed in between is drift.
// PREVENTS: a warning of the background monitor for each commit that removes a
// network instance while a check runs.
// Red when: retireTables leaves the routes in f.installed, or an install does not
// raise the epoch.
func TestFIBKernelDriftCheckBesideARetire(t *testing.T) {
	const instanceTable = uint32(1001)
	key := routeKey{prefix: driftPrefix, table: instanceTable}
	install := func(f *fibKernel) {
		f.mu.Lock()
		defer f.mu.Unlock()
		change := &incomingChange{Action: routeaction.Add, TableID: instanceTable}
		f.recordInstalledLocked(key, change, false, false)
	}
	for _, tc := range []struct {
		name      string
		atStart   bool // the route is there before the check
		before    func(f *fibKernel)
		after     func(f *fibKernel)
		listsOnce bool // the first listing shows the route, the next one does not
	}{
		{name: "retired before the listing", atStart: true, before: func(f *fibKernel) { f.retireTables([]uint32{instanceTable}) }},
		{name: "retired, then rolled back", atStart: true, before: func(f *fibKernel) {
			f.retireTables([]uint32{instanceTable})
			install(f)
		}},
		{name: "installed, listed, then retired", before: install, listsOnce: true,
			after: func(f *fibKernel) { f.retireTables([]uint32{instanceTable}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newLabelDriftBackend()
			f := newFIBKernel(backend)
			if tc.atStart {
				install(f)
			}
			if tc.listsOnce {
				backend.setKernel([]installedRoute{{prefix: driftPrefix, table: instanceTable}}, nil)
			}
			backend.beforeRoutes = func(dump int) {
				if dump == 1 {
					tc.before(f)
				}
			}
			backend.afterRoutes = func(dump int) {
				if dump == 1 && tc.after != nil {
					tc.after(f)
					backend.setKernel(nil, nil)
				}
			}
			out := f.checkDrift()
			assert.Equal(t, string(drift.StatusClean), out.Status, out.Error)
			assert.Empty(t, out.Findings)
		})
	}
}

// TestFIBKernelDriftCheckStops ends the context of a check inside its first listing.
//
// VALIDATES: the check starts no further listing and never answers clean.
// PREVENTS: a removal of the plugin that waits for every listing of a check.
// Red when: checkLabelDrift lists without a look at the context.
func TestFIBKernelDriftCheckStops(t *testing.T) {
	backend := newLabelDriftBackend()
	f := newFIBKernel(backend)
	ctx, stop := context.WithCancel(t.Context())
	backend.beforeRoutes = func(int) { stop() }
	out := f.checkDriftWhile(ctx)
	assert.Equal(t, string(drift.StatusError), out.Status)
	assert.Equal(t, 1, backend.routeDumps)
	assert.Zero(t, backend.labelDumps)
}
