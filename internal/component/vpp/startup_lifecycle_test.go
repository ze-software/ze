// Design: docs/research/vpp-deployment-reference.md -- startup configuration transactions

package vpp

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The real configuration adapter waits for startup, joins the old process
// before replacement, and keeps the original config available to rollback.
func TestVPPStartupTransactionReplacesAndRollsBack(t *testing.T) {
	runtime, runs := startupLifecycleTestRuntime(t)
	tx := newVPPConfigTx(runtime)
	if err := tx.Configure(startupLifecycleSections("first")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runs:
		t.Fatal("configure started VPP before the startup phase")
	default:
	}
	started := startupLifecycleCall(runtime.Start)
	first := <-runs
	first.ready <- nil
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if err := tx.Verify(startupLifecycleSections("second")); err != nil {
		t.Fatal(err)
	}
	applied := startupLifecycleCall(tx.Apply)
	second := <-runs
	select {
	case <-first.stopped:
	default:
		t.Fatal("replacement started before the old owner joined")
	}
	select {
	case err := <-applied:
		t.Fatalf("apply answered before readiness: %v", err)
	default:
	}
	if second.socket != "/run/second/api.sock" {
		t.Fatalf("replacement=%s", second.socket)
	}
	second.ready <- nil
	if err := <-applied; err != nil {
		t.Fatal(err)
	}
	rolledBack := startupLifecycleCall(tx.Rollback)
	restored := <-runs
	if restored.socket != "/run/first/api.sock" {
		t.Fatalf("rollback=%s", restored.socket)
	}
	restored.ready <- nil
	if err := <-rolledBack; err != nil {
		t.Fatal(err)
	}
}

// An apply failure must reinstall the running process itself, because the
// SDK's rollback gate does not invoke the undo of an ordinary failed apply.
func TestVPPStartupFailureRestoresRunningConfiguration(t *testing.T) {
	runtime, runs := startupLifecycleTestRuntime(t)
	tx := newVPPConfigTx(runtime)
	if err := tx.Configure(startupLifecycleSections("first")); err != nil {
		t.Fatal(err)
	}
	started := startupLifecycleCall(runtime.Start)
	(<-runs).ready <- nil
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if err := tx.Verify(startupLifecycleSections("second")); err != nil {
		t.Fatal(err)
	}
	applied := startupLifecycleCall(tx.Apply)
	failed := <-runs
	want := errors.New("candidate plugin API is incompatible")
	failed.ready <- want
	restored := <-runs
	if restored.socket != "/run/first/api.sock" {
		t.Fatalf("restoration=%s", restored.socket)
	}
	select {
	case <-failed.stopped:
	default:
		t.Fatal("failed candidate was not joined before restoration")
	}
	select {
	case err := <-applied:
		t.Fatalf("apply answered before restoration: %v", err)
	default:
	}
	restored.ready <- nil
	if err := <-applied; !errors.Is(err, want) {
		t.Fatalf("apply failure=%v", err)
	}
}

// Losing both candidate and restoration opens the SDK's broken-state gate,
// which retries the original config rather than accepting an equal no-op.
func TestVPPStartupFailedRestorationRetainsBrokenTransaction(t *testing.T) {
	runtime, runs := startupLifecycleTestRuntime(t)
	tx := newVPPConfigTx(runtime)
	if err := tx.Configure(startupLifecycleSections("first")); err != nil {
		t.Fatal(err)
	}
	started := startupLifecycleCall(runtime.Start)
	(<-runs).ready <- nil
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if err := tx.Verify(startupLifecycleSections("second")); err != nil {
		t.Fatal(err)
	}
	applied := startupLifecycleCall(tx.Apply)
	(<-runs).ready <- errors.New("candidate failed")
	(<-runs).ready <- errors.New("restoration failed")
	if err := <-applied; !errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Fatalf("broken apply=%v", err)
	}
	rolledBack := startupLifecycleCall(tx.Rollback)
	restored := <-runs
	if restored.socket != "/run/first/api.sock" {
		t.Fatalf("repair=%s", restored.socket)
	}
	restored.ready <- nil
	if err := <-rolledBack; err != nil {
		t.Fatal(err)
	}
}

// The first use of a feature on a running VPP replaces that VPP: a plugin loads
// at startup only, so the apply stops the old process, starts one whose
// startup.conf enables the plugin, and answers once that one is ready. A later
// change of the same root that selects the same features restarts nothing.
//
// VALIDATES: AC-11 (the plugin is loaded before the owner of the feature applies).
// PREVENTS: an apply that answers success while the running VPP lacks the
// plugin, and a restart on every edit of a root the VPP plugin only reads.
func TestVPPFirstFeatureUseReplacesRunningVPP(t *testing.T) {
	const name, root = "lifecycle-probe", "lifecycle-probe"
	saved := registry.Snapshot()
	t.Cleanup(func() {
		registry.Restore(saved)
		startupFeatures.withdraw(name)
	})
	if err := RegisterStartupFeature(name, StartupFeature{Plugin: "probe_plugin.so", ConfigReads: []string{root},
		Enabled: func(tree *config.Tree) (bool, error) { return tree.GetContainer(root) != nil, nil }}); err != nil {
		t.Fatal(err)
	}
	sections := func(feature string) []sdk.ConfigSection {
		return append(startupLifecycleSections("first"), sdk.ConfigSection{Root: root, Data: feature})
	}

	runtime, runs := startupLifecycleTestRuntime(t)
	tx := newVPPConfigTx(runtime)
	if err := tx.Configure(startupLifecycleSections("first")); err != nil {
		t.Fatal(err)
	}
	started := startupLifecycleCall(runtime.Start)
	first := <-runs
	first.ready <- nil
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if len(first.plugins) != 0 {
		t.Fatalf("plugins before the feature=%v", first.plugins)
	}

	if err := tx.Verify(sections(`{"lifecycle-probe":{}}`)); err != nil {
		t.Fatal(err)
	}
	applied := startupLifecycleCall(tx.Apply)
	second := <-runs
	select {
	case <-first.stopped:
	default:
		t.Fatal("the replacement started before the old VPP stopped")
	}
	if !slices.Equal(second.plugins, []string{"probe_plugin.so"}) {
		t.Fatalf("replacement plugins=%v", second.plugins)
	}
	second.ready <- nil
	if err := <-applied; err != nil {
		t.Fatal(err)
	}

	if err := tx.Verify(sections(`{"lifecycle-probe":{"edited":"true"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runs:
		t.Fatal("an edit that selects the same features restarted VPP")
	default:
	}
}

type startupLifecycleProbe struct {
	socket  string
	plugins []string
	// requirements is what the manager of this run checks each VPP against.
	requirements *startupRequirements
	ready        chan error
	stopped      chan struct{}
}

func startupLifecycleTestRuntime(t *testing.T) (*vppLifecycle, <-chan *startupLifecycleProbe) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	runs := make(chan *startupLifecycleProbe, 8)
	var active atomic.Int32
	runtime := newVPPLifecycle(ctx, func(ctx context.Context, settings *VPPSettings, requirements *startupRequirements, _ bool, receipt chan<- startupSignal) error {
		if active.Add(1) != 1 {
			t.Error("two VPP process owners overlap")
		}
		probe := &startupLifecycleProbe{socket: settings.APISocket, requirements: requirements,
			ready: make(chan error, 1), stopped: make(chan struct{})}
		for _, feature := range settings.startup {
			probe.plugins = append(probe.plugins, feature.plugin)
		}
		defer close(probe.stopped)
		defer active.Add(-1)
		runs <- probe
		select {
		case err := <-probe.ready:
			if err == nil {
				receipt <- startupReady{}
			} else {
				receipt <- startupRetrying{err: err}
			}
		case <-ctx.Done():
			return nil
		}
		<-ctx.Done()
		return nil
	})
	t.Cleanup(func() {
		cancel()
		if err := runtime.Stop(); err != nil {
			t.Error(err)
		}
	})
	return runtime, runs
}

func startupLifecycleCall(call func() error) <-chan error {
	result := make(chan error, 1)
	go func() { result <- call() }()
	return result
}

func startupLifecycleSections(name string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true","api-socket":"/run/` + name + `/api.sock"}}`}}
}

// VALIDATES: replace(..., retryStart: true) returns the fatal error when the
// manager exits without entering its retry loop, even when a failure is sent on
// ready just before done closes, while a live retry-loop signal returns nil.
// PREVENTS: Start() returning nil with active.refused=true for an already-dead manager.
func TestVPPReplaceRetryStartDistinguishesFatalExitFromRetryLoop(t *testing.T) {
	settings := &VPPSettings{Enabled: true, APISocket: "/run/fatal/api.sock"}
	want := errors.New("fatal pre-loop failure")

	t.Run("exits without ready signal", func(t *testing.T) {
		lc := newVPPLifecycle(t.Context(), func(context.Context, *VPPSettings, *startupRequirements, bool, chan<- startupSignal) error {
			return want
		})
		t.Cleanup(func() { _ = lc.Stop() })
		err := lc.replace(settings, nil, true)
		if !errors.Is(err, want) {
			t.Fatalf("replace(retryStart=true) = %v, want %v", err, want)
		}
		if lc.active != nil {
			t.Fatalf("dead manager retained as active: %+v", lc.active)
		}
	})

	t.Run("signals failure on ready before exit", func(t *testing.T) {
		for range 100 {
			exited := make(chan struct{})
			lc := newVPPLifecycle(t.Context(), func(_ context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
				defer close(exited)
				ready <- startupFailed{err: want}
				return want
			})
			err := lc.replace(settings, nil, true)
			if !errors.Is(err, want) {
				t.Fatalf("replace(retryStart=true) = %v, want %v", err, want)
			}
			<-exited
			if lc.active != nil {
				t.Fatalf("dead manager retained as active: %+v", lc.active)
			}
			if stopErr := lc.Stop(); stopErr != nil {
				t.Fatalf("Stop: %v", stopErr)
			}
		}
	})

	t.Run("pre-loop VPPManager failure", func(t *testing.T) {
		runtimeStatsTestState(t)
		lc := newVPPLifecycle(t.Context(), func(ctx context.Context, s *VPPSettings, req *startupRequirements, reconnected bool, ready chan<- startupSignal) error {
			mgr := NewVPPManagerCommand(&VPPSettings{Enabled: true}, t.TempDir(), nil)
			mgr.requirements = req
			mgr.hasRunOnce = reconnected
			mgr.startup = ready
			return mgr.runWithOps(ctx, managerRunOps{bindAll: mgr.dpdk.BindAll, unbindAll: mgr.dpdk.UnbindAll})
		})
		t.Cleanup(func() { _ = lc.Stop() })
		err := lc.replace(settings, nil, true)
		if err == nil {
			t.Fatal("replace(retryStart=true) = nil for fatal pre-loop VPPManager failure")
		}
		if lc.active != nil {
			t.Fatalf("dead manager retained as active: %+v", lc.active)
		}
	})

	t.Run("retry loop stays alive and returns nil", func(t *testing.T) {
		exited := make(chan struct{})
		lc := newVPPLifecycle(t.Context(), func(ctx context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
			defer close(exited)
			ready <- startupRetrying{err: want}
			<-ctx.Done()
			return nil
		})
		t.Cleanup(func() { _ = lc.Stop() })
		if err := lc.replace(settings, nil, true); err != nil {
			t.Fatalf("replace(retryStart=true) = %v, want nil for live retry loop", err)
		}
		if lc.active == nil || !lc.active.refused {
			t.Fatalf("active=%+v, want non-nil with refused=true", lc.active)
		}
		select {
		case <-exited:
			t.Fatal("retrying manager exited prematurely")
		default:
		}
		if err := lc.Stop(); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		<-exited
	})
}

// VALIDATES: 6b: vppLifecycle.Stop() calls endLeftVPP when shutdown arrives
// mid-commit while settings.Enabled is still false (or rolling back) and
// startedFor.Enabled is true, while keeping disabled lifecycles silent.
// PREVENTS: leaving an orphan VPP or systemd unit running when ze stops mid-commit.
func TestStopDuringMidCommitEnableOrRollbackCallsEndLeftVPP(t *testing.T) {
	t.Run("mid-commit enable while settings.Enabled is false", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		runStarted := make(chan struct{})
		lc := newVPPLifecycle(ctx, func(runCtx context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, _ chan<- startupSignal) error {
			close(runStarted)
			<-runCtx.Done()
			return runCtx.Err()
		})
		var endCalls atomic.Int32
		lc.endLeftVPP = func(context.Context) error {
			endCalls.Add(1)
			return nil
		}
		if err := lc.Install(&VPPSettings{Enabled: false}); err != nil {
			t.Fatal(err)
		}
		if err := lc.Start(); err != nil {
			t.Fatal(err)
		}

		installDone := startupLifecycleCall(func() error {
			return lc.Install(&VPPSettings{Enabled: true, APISocket: "/run/mid-commit/api.sock"})
		})
		<-runStarted
		cancel()
		if err := <-installDone; !errors.Is(err, context.Canceled) {
			t.Fatalf("Install during cancel: %v, want context.Canceled", err)
		}

		if err := lc.Stop(); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if got := endCalls.Load(); got != 1 {
			t.Fatalf("endLeftVPP calls = %d, want 1", got)
		}
	})

	t.Run("disabled VPP does not call endLeftVPP", func(t *testing.T) {
		lc := newVPPLifecycle(t.Context(), func(context.Context, *VPPSettings, *startupRequirements, bool, chan<- startupSignal) error {
			return nil
		})
		var endCalls atomic.Int32
		lc.endLeftVPP = func(context.Context) error {
			endCalls.Add(1)
			return nil
		}
		if err := lc.Install(&VPPSettings{Enabled: false}); err != nil {
			t.Fatal(err)
		}
		if err := lc.Start(); err != nil {
			t.Fatal(err)
		}
		if err := lc.Stop(); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if got := endCalls.Load(); got != 0 {
			t.Fatalf("endLeftVPP calls = %d, want 0", got)
		}
	})
}
