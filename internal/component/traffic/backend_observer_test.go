// Design: docs/architecture/core-design.md -- Traffic control backend abstraction
// Related: backend.go -- RegisterBackendObserver and notifyBackendObservers
// Related: register.go -- runEngine, which runs the observers
// Related: reapply_test.go -- the holding backends and the commit helpers

package traffic

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	observerRefusingBackend = "test-observer-refusing"
	// observedNoBackend is what loadObserver records when no backend is loaded.
	observedNoBackend = "no backend"
)

// loadObserver records, for each call of its observer, the interfaces that the
// active backend holds at that time.
type loadObserver struct {
	mu   sync.Mutex
	seen []string
}

func (o *loadObserver) observe() {
	held := observedNoBackend
	if b, ok := GetBackend().(*holdingBackend); ok {
		held = b.holds()
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seen = append(o.seen, held)
}

func (o *loadObserver) mustSee(t *testing.T, when string, want ...string) {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if !slices.Equal(o.seen, want) {
		t.Fatalf("%s the observer saw %q, want %q", when, o.seen, want)
	}
}

// observeBackends makes observe the only registered observer until the test ends.
func observeBackends(t *testing.T, observe func()) {
	t.Helper()
	backendsMu.Lock()
	saved := backendObservers
	backendObservers = nil
	backendsMu.Unlock()
	t.Cleanup(func() {
		backendsMu.Lock()
		defer backendsMu.Unlock()
		backendObservers = saved
	})
	RegisterBackendObserver(observe)
}

// VALIDATES: the observers run once for each backend the engine loads, at a start, a
// commit and a rollback, when that backend holds its config. A commit on the loaded
// backend, its rollback and a refused commit run none.
// PREVENTS: subscriber limits that a closed backend removed and nothing applies again.
func TestTrafficObserversRunOncePerLoadedBackend(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	registerHolding(t, reapplyBackendA, nil)
	registerHolding(t, reapplyBackendB, nil)
	registerHolding(t, observerRefusingBackend, errReapplyDataplane)
	observer := &loadObserver{}
	observeBackends(t, observer.observe)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(ctx context.Context, bridge *rpc.DirectBridge) {
			observer.mustSee(t, "after the start", "eth0")

			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth1")); failed != "" {
				t.Fatalf("apply on the loaded backend: %s", failed)
			}
			rollbackTraffic(ctx, t, bridge)
			observer.mustSee(t, "after a commit on the loaded backend and its rollback", "eth0")

			if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendB, "eth2")); failed != "" {
				t.Fatalf("apply on another backend: %s", failed)
			}
			observer.mustSee(t, "after a commit that loads another backend", "eth0", "eth2")
			rollbackTraffic(ctx, t, bridge)
			observer.mustSee(t, "after the rollback of that commit", "eth0", "eth2", "eth0")

			if failed := commitTraffic(ctx, t, bridge, reapplySections(observerRefusingBackend, "eth3")); failed == "" {
				t.Fatal("the refusing backend accepted the commit")
			}
			observer.mustSee(t, "after a refused commit", "eth0", "eth2", "eth0")
			rollbackTraffic(ctx, t, bridge)
			observer.mustSee(t, "after the rollback of the refused commit", "eth0", "eth2", "eth0", "eth0")
		})
}

// VALIDATES: a stop of the engine runs the observers with no backend. A start with no
// traffic control, which closed nothing, runs none.
// PREVENTS: a stop of the plugin that removes the limits of every subscriber and tells
// nobody.
func TestTrafficObserversRunWhenTheEngineStops(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	registerHolding(t, reapplyBackendA, nil)
	observer := &loadObserver{}
	observeBackends(t, observer.observe)

	driveTrafficLifecycle(t, &rpc.ConfigureInput{}, func(ctx context.Context, bridge *rpc.DirectBridge) {
		observer.mustSee(t, "after the start")
		if failed := commitTraffic(ctx, t, bridge, reapplySections(reapplyBackendA, "eth0")); failed != "" {
			t.Fatalf("apply: %s", failed)
		}
		observer.mustSee(t, "after the first commit", "eth0")
	})
	observer.mustSee(t, "after the stop", "eth0", observedNoBackend)
}

// stoppedServer is the plugin server of a daemon whose stop has begun.
type stoppedServer struct{ registry.PluginServerAccessor }

func (stoppedServer) Running() bool                       { return false }
func (stoppedServer) SetMetricsRegistry(metrics.Registry) {}

// VALIDATES: a stop of the daemon closes the backend and runs no observer.
// PREVENTS: one warning for each subscriber session at every stop of Ze.
func TestTrafficObserversDoNotRunAtDaemonStop(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)
	observer := &loadObserver{}
	observeBackends(t, observer.observe)
	previous := registry.GetPluginServer()
	t.Cleanup(func() { registry.SetPluginServer(previous) })

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(context.Context, *rpc.DirectBridge) { registry.SetPluginServer(stoppedServer{}) })

	if !made.latest(t).isClosed() {
		t.Error("the backend is still open after the stop")
	}
	observer.mustSee(t, "after the daemon stop", "eth0")
}

// VALIDATES: an observer runs with the engine lock released, so it can call into the
// engine.
// PREVENTS: an observer that waits for the lock its own caller holds, which stops
// every later commit.
func TestTrafficObserverCanCallTheEngine(t *testing.T) {
	t.Cleanup(ResetBackendsForTest())
	made := registerHolding(t, reapplyBackendA, nil)
	observeBackends(t, func() {
		engine := runningEngine.Load()
		if engine == nil {
			return // the stop, which leaves no engine to call
		}
		// Tried first, so that a held lock fails the test and does not hang it.
		if !engine.mu.TryLock() {
			t.Error("the observer runs under the engine lock")
			return
		}
		engine.mu.Unlock()
		if err := ReapplyBackend(reapplyBackendA); err != nil {
			t.Errorf("ReapplyBackend: %v", err)
		}
	})

	driveTrafficLifecycle(t, &rpc.ConfigureInput{Sections: reapplySections(reapplyBackendA, "eth0")},
		func(context.Context, *rpc.DirectBridge) {
			if got := made.latest(t).applies(); got != 2 {
				t.Errorf("Apply ran %d time(s), want 2: the start and the observer", got)
			}
		})
}
