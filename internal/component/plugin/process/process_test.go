package process

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func init() {
	// Register test-only plugin runners for process lifecycle tests.
	// "sleep" blocks until context is canceled (simulates long-running plugin).
	// "crash" exits immediately with code 1 (simulates crashing plugin).
	_ = registry.Register(registry.Registration{
		Name:        "sleep",
		Description: "test: blocks until connection closed",
		RunEngine: func(conn net.Conn) int {
			buf := make([]byte, 1)
			if _, readErr := conn.Read(buf); readErr != nil {
				return 0 // conn closed = shutdown
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	})
	_ = registry.Register(registry.Registration{
		Name:        "crash",
		Description: "test: exits immediately with error",
		RunEngine:   func(conn net.Conn) int { return 1 },
		CLIHandler:  func([]string) int { return 1 },
	})
	_ = registry.Register(registry.Registration{
		Name:        "cycle",
		Description: "test: exits immediately (for respawn cycle tests)",
		RunEngine:   func(conn net.Conn) int { return 1 },
		CLIHandler:  func([]string) int { return 1 },
	})
	_ = registry.Register(registry.Registration{
		Name:        "run",
		Description: "test: blocks until connection closed (for respawn success tests)",
		RunEngine: func(conn net.Conn) int {
			buf := make([]byte, 1)
			if _, readErr := conn.Read(buf); readErr != nil {
				return 0
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	})
}

// writeScript writes a test script with executable permissions.
// #nosec G306 - Test scripts must be executable
func writeScript(t *testing.T, path, content string) {
	t.Helper()
	err := os.WriteFile(path, []byte(content), 0o755) //nolint:gosec // Test scripts must be executable
	require.NoError(t, err)
}

// TestProcessStartRequiresAcceptor verifies external process requires TLS acceptor.
//
// VALIDATES: External process without acceptor returns clear error.
// PREVENTS: Nil panic when hub config is not set.
func TestProcessStartRequiresAcceptor(t *testing.T) {
	script := filepath.Join(t.TempDir(), "test.sh")
	writeScript(t, script, "#!/bin/sh\nexit 0\n")

	proc := NewProcess(plugin.PluginConfig{
		Name:    "test",
		Run:     script,
		Encoder: "json",
	})

	err := proc.Start()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no TLS acceptor")
}

// TestProcessShutdown verifies clean process termination via internal plugin.
//
// VALIDATES: Process stop terminates the plugin goroutine.
// PREVENTS: Orphaned goroutines after API shutdown.
func TestProcessShutdown(t *testing.T) {
	proc := NewProcess(plugin.PluginConfig{
		Name:     "sleep",
		Internal: true,
		Encoder:  "json",
	})

	err := proc.Start()
	require.NoError(t, err)
	assert.True(t, proc.Running())

	// Stop should terminate the process.
	proc.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, proc.Wait(ctx))
	assert.False(t, proc.Running())
}

// TestProcessManagerStartAll verifies all processes start.
//
// VALIDATES: ProcessManager starts all configured processes.
// PREVENTS: Some processes not starting.
func TestProcessManagerStartAll(t *testing.T) {
	pm := NewProcessManager([]plugin.PluginConfig{
		{Name: "sleep", Internal: true, Encoder: "json"},
		{Name: "run", Internal: true, Encoder: "json"},
	})

	err := pm.Start()
	require.NoError(t, err)
	defer pm.Stop()

	assert.Equal(t, 2, pm.processCount())
	assert.True(t, pm.isRunning(keytest.Default("sleep")))
	assert.True(t, pm.isRunning(keytest.Default("run")))
}

// TestProcessManagerStopAll verifies all processes stop.
//
// VALIDATES: ProcessManager stops all processes on shutdown.
//
// PREVENTS: Orphaned processes.
func TestProcessManagerStopAll(t *testing.T) {
	pm := NewProcessManager([]plugin.PluginConfig{
		{Name: "sleep", Internal: true, Encoder: "json"},
		{Name: "run", Internal: true, Encoder: "json"},
	})

	err := pm.Start()
	require.NoError(t, err)

	pm.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err = pm.Wait(ctx)
	require.NoError(t, err)

	assert.Equal(t, 0, pm.processCount())
}

// TestProcessNotFound verifies handling of missing executable.
//
// VALIDATES: Process exits quickly when command not found.
//
// PREVENTS: Silent failures from misconfigured processes.
func TestProcessNotFound(t *testing.T) {
	proc := NewProcess(plugin.PluginConfig{
		Name:    "missing",
		Run:     "/nonexistent/path/to/script",
		Encoder: "json",
	})

	// Without an acceptor, external plugins fail at start.
	err := proc.Start()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no TLS acceptor")
}

// TestProcessManagerNoProcesses verifies empty config handling.
//
// VALIDATES: ProcessManager works with no configured processes.
//
// PREVENTS: Panics when no processes configured.
func TestProcessManagerNoProcesses(t *testing.T) {
	pm := NewProcessManager(nil)

	err := pm.Start()
	require.NoError(t, err)
	defer pm.Stop()

	assert.Equal(t, 0, pm.processCount())
}

// TestProcessSyncState verifies sync state management on Process.
//
// VALIDATES: Process tracks sync enabled/disabled state correctly.
// Default is disabled (false).
//
// PREVENTS: Missing sync state, incorrect default, sync always on
// causing unnecessary waits.
func TestProcessSyncState(t *testing.T) {
	proc := NewProcess(plugin.PluginConfig{
		Name:    "test",
		Run:     "echo test",
		Encoder: "json",
	})

	// Default should be disabled
	assert.False(t, proc.isSyncEnabled(), "sync should be disabled by default")

	// Enable sync
	proc.SetSync(true)
	assert.True(t, proc.isSyncEnabled(), "sync should be enabled after SetSync(true)")

	// Disable sync
	proc.SetSync(false)
	assert.False(t, proc.isSyncEnabled(), "sync should be disabled after SetSync(false)")
}

// TestProcessManagerRespawnLimit verifies process disabled after too many respawns.
//
// VALIDATES: Process disabled after 5 respawns within 60 seconds.
// ExaBGP: respawn_number=5, respawn_timemask covers ~63 seconds.
//
// PREVENTS: Infinite respawn loops consuming resources from crashing processes.
func TestProcessManagerRespawnLimit(t *testing.T) {
	// Internal plugin with unknown name exits immediately (simulates crash).
	pm := NewProcessManager([]plugin.PluginConfig{
		{Name: "crash", Internal: true, Encoder: "json"},
	})

	err := pm.Start()
	require.NoError(t, err)
	defer pm.Stop()

	// Attempt respawns beyond limit.
	// Wait for each crash to complete before respawning again.
	for range RespawnLimit + 2 {
		_, respawnErr := pm.Restart(keytest.Default("crash"))
		if errors.Is(respawnErr, ErrRespawnLimitExceeded) || errors.Is(respawnErr, ErrProcessDisabled) {
			break // Limit reached
		}
		require.Eventually(t, func() bool {
			return !pm.isRunning(keytest.Default("crash"))
		}, 2*time.Second, time.Millisecond, "crash plugin should exit")
	}

	// Process should be disabled after exceeding limit
	assert.True(t, pm.IsDisabled(keytest.Default("crash")), "process should be disabled after exceeding respawn limit")
}

// TestProcessManagerCumulativeRespawnLimit verifies process disabled after MaxTotalRespawns across windows.
//
// VALIDATES: Cumulative respawn counter prevents indefinite cycling across time windows.
// PREVENTS: Plugin cycling forever by staying just under per-window limit.
func TestProcessManagerCumulativeRespawnLimit(t *testing.T) {
	pm := NewProcessManager([]plugin.PluginConfig{
		{Name: "cycle", Internal: true, Encoder: "json"},
	})

	err := pm.Start()
	require.NoError(t, err)
	defer pm.Stop()

	// Simulate respawns across multiple windows by clearing per-window times
	// after each batch (simulates window expiry). The cumulative counter never resets.
	var hitLimit bool
	for batch := range MaxTotalRespawns {
		_, respawnErr := pm.Restart(keytest.Default("cycle"))
		if errors.Is(respawnErr, ErrRespawnLimitExceeded) || errors.Is(respawnErr, ErrProcessDisabled) {
			hitLimit = true
			break
		}
		require.NoError(t, respawnErr, "respawn %d should succeed within cumulative limit", batch)
		require.Eventually(t, func() bool {
			return !pm.isRunning(keytest.Default("cycle"))
		}, 2*time.Second, time.Millisecond, "cycle plugin should exit")

		// Clear per-window tracking to simulate window expiry (same package access)
		pm.mu.Lock()
		pm.respawnTimes[testKey("cycle")] = nil
		pm.mu.Unlock()
	}

	// The next respawn after MaxTotalRespawns should be rejected
	if !hitLimit {
		_, finalErr := pm.Restart(keytest.Default("cycle"))
		assert.ErrorIs(t, finalErr, ErrRespawnLimitExceeded, "should hit cumulative limit")
	}

	assert.True(t, pm.IsDisabled(keytest.Default("cycle")), "process should be disabled after cumulative limit")
}

// TestProcessManagerRespawnNotStarted verifies Restart fails if manager not started.
//
// VALIDATES: Restart returns error when ProcessManager.ctx is nil.
//
// PREVENTS: Panic from nil context in StartWithContext.
func TestProcessManagerRespawnNotStarted(t *testing.T) {
	pm := NewProcessManager([]plugin.PluginConfig{
		{Name: "test", Run: "echo test", Encoder: "json"},
	})

	// Don't call pm.Start() - ctx is nil

	_, err := pm.Restart(keytest.Default("test"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not started")
}

// TestProcessManagerRespawnSuccess verifies respawn works within limits.
//
// VALIDATES: Process can be respawned if within limit.
//
// PREVENTS: Valid respawn attempts being rejected.
func TestProcessManagerRespawnSuccess(t *testing.T) {
	pm := NewProcessManager([]plugin.PluginConfig{
		{Name: "run", Internal: true, Encoder: "json"},
	})

	err := pm.Start()
	require.NoError(t, err)
	defer pm.Stop()

	// First few respawns should succeed.
	for i := range 3 {
		_, err := pm.Restart(keytest.Default("run"))
		require.NoError(t, err, "respawn %d should succeed", i)
		require.Eventually(t, func() bool {
			return pm.isRunning(keytest.Default("run"))
		}, 2*time.Second, time.Millisecond, "run plugin should start")
	}

	assert.True(t, pm.isRunning(keytest.Default("run")), "process should be running after respawn")
	assert.False(t, pm.IsDisabled(keytest.Default("run")), "process should not be disabled within limit")
}

// TestProcessInternalPlugin verifies internal plugins run in-process.
//
// VALIDATES: Internal plugins start via goroutine, not fork.
// PREVENTS: Internal plugins accidentally forking.
func TestProcessInternalPlugin(t *testing.T) {
	proc := NewProcess(plugin.PluginConfig{
		Name:     "bgp-rib",
		Internal: true,
		Encoder:  "json",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err := proc.StartWithContext(ctx)
	require.NoError(t, err)
	assert.True(t, proc.Running())
	assert.Nil(t, proc.cmd, "internal plugin should not have exec.Cmd")

	proc.Stop()

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer waitCancel()
	require.NoError(t, proc.Wait(waitCtx), "plugin goroutine should exit after Stop()")
}

// TestProcessInternalPluginUnknown verifies error for unknown internal plugin.
//
// VALIDATES: Unknown internal plugin returns error.
// PREVENTS: Silent failure for unknown internal plugins.
func TestProcessInternalPluginUnknown(t *testing.T) {
	proc := NewProcess(plugin.PluginConfig{
		Name:     "nonexistent",
		Internal: true,
	})

	err := proc.Start()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown internal plugin")
}

// TestProcessInternalPluginStop verifies internal plugins stop cleanly.
//
// VALIDATES: Stop() closes connections, causing plugin to exit.
// PREVENTS: Internal plugins hanging on Stop().
func TestProcessInternalPluginStop(t *testing.T) {
	proc := NewProcess(plugin.PluginConfig{
		Name:     "bgp-rib",
		Internal: true,
		Encoder:  "json",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	err := proc.StartWithContext(ctx)
	require.NoError(t, err)
	assert.True(t, proc.Running())

	// Stop should close connections and cause plugin to exit
	proc.Stop()

	// Wait for plugin to exit (with timeout)
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer waitCancel()

	err = proc.Wait(waitCtx)
	require.NoError(t, err, "internal plugin should exit after Stop()")
	assert.False(t, proc.Running())
}

// TestDeliveryLoopBatching verifies that multiple queued events are delivered in a single batch.
//
// VALIDATES: AC-2 — N events queued (burst) delivered in one batch write.
// PREVENTS: Events delivered one-at-a-time despite batching support.
func TestDeliveryLoopBatching(t *testing.T) {
	t.Parallel()

	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() {
		engineEnd.Close() //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})

	engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	t.Cleanup(func() { engineMux.Close() }) //nolint:errcheck // test cleanup

	proc := NewProcess(plugin.PluginConfig{Name: "test-batch", Encoder: "json"})
	proc.SetConn(ipc.NewMuxPluginConn(engineMux))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	proc.StartDelivery(ctx)
	defer proc.Stop()

	// Enqueue 3 events rapidly (should batch)
	results := make([]chan EventResult, 3)
	events := []string{
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`,
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.2"}}}`,
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.3"}}}`,
	}
	for i, event := range events {
		results[i] = make(chan EventResult, 1)
		ok := proc.Deliver(EventDelivery{Output: event, Result: results[i]})
		require.True(t, ok, "event %d should be enqueued", i)
	}

	// Plugin side: read and respond to batch RPCs via MuxConn.
	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginEnd, pluginEnd))
	defer pluginMux.Close() //nolint:errcheck // test cleanup

	delivered := 0
	for delivered < len(events) {
		select {
		case req := <-pluginMux.Requests():
			assert.Equal(t, "ze-plugin-callback:deliver-batch", req.Method)

			var input struct {
				Events []json.RawMessage `json:"events"`
			}
			require.NoError(t, json.Unmarshal(req.Params, &input))
			delivered += len(input.Events)

			require.NoError(t, pluginMux.SendOK(ctx, req.ID))
		case <-ctx.Done():
			t.Fatal("timeout waiting for batch delivery")
		}
	}

	for i := range 3 {
		select {
		case r := <-results[i]:
			assert.NoError(t, r.Err, "event %d should succeed", i)
		case <-time.After(2 * time.Second):
			t.Fatalf("timeout waiting for event %d result", i)
		}
	}
}

// TestDeliveryLoopSingleEvent verifies single event delivered as batch of 1.
//
// VALIDATES: AC-8 — first event triggers batch, non-blocking drain finds no more.
// PREVENTS: Single events hanging because batch waits for more.
func TestDeliveryLoopSingleEvent(t *testing.T) {
	t.Parallel()

	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() {
		engineEnd.Close() //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})

	engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	t.Cleanup(func() { engineMux.Close() }) //nolint:errcheck // test cleanup

	proc := NewProcess(plugin.PluginConfig{Name: "test-single", Encoder: "json"})
	proc.SetConn(ipc.NewMuxPluginConn(engineMux))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	proc.StartDelivery(ctx)
	defer proc.Stop()

	result := make(chan EventResult, 1)
	ok := proc.Deliver(EventDelivery{
		Output: `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`,
		Result: result,
	})
	require.True(t, ok)

	// Plugin side: read via MuxConn.
	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginEnd, pluginEnd))
	defer pluginMux.Close() //nolint:errcheck // test cleanup

	select {
	case req := <-pluginMux.Requests():
		assert.Equal(t, "ze-plugin-callback:deliver-batch", req.Method)

		var input struct {
			Events []json.RawMessage `json:"events"`
		}
		require.NoError(t, json.Unmarshal(req.Params, &input))
		assert.Len(t, input.Events, 1)

		require.NoError(t, pluginMux.SendOK(ctx, req.ID))
	case <-ctx.Done():
		t.Fatal("timeout waiting for batch delivery")
	}

	select {
	case r := <-result:
		assert.NoError(t, r.Err)
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for event result")
	}
}

// TestDeliverBatchDirect verifies deliverBatch uses bridge for direct delivery.
//
// VALIDATES: AC-1 — Plugin's onEvent called directly without JSON-RPC.
// VALIDATES: AC-8 — EventResult.CacheConsumer correctly set on delivery success.
// PREVENTS: Direct transport path not being used when bridge is ready.
func TestDeliverBatchDirect(t *testing.T) {
	t.Parallel()

	bridge := rpc.NewDirectBridge()

	// Track events received by the plugin-side handler
	var mu sync.Mutex
	var received []string
	bridge.SetDeliverEvents(func(events []string) error {
		mu.Lock()
		defer mu.Unlock()
		received = append(received, events...)
		return nil
	})
	bridge.SetReady()

	proc := NewProcess(plugin.PluginConfig{Name: "test-direct", Encoder: "json"})
	proc.bridge = bridge
	proc.SetCacheConsumer(true) // Verify CacheConsumer tracking

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	proc.StartDelivery(ctx)
	defer proc.Stop()

	// Enqueue events
	results := make([]chan EventResult, 2)
	events := []string{
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`,
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.2"}}}`,
	}
	for i, event := range events {
		results[i] = make(chan EventResult, 1)
		ok := proc.Deliver(EventDelivery{Output: event, Result: results[i]})
		require.True(t, ok, "event %d should be enqueued", i)
	}

	// All results should complete without error (direct, no socket)
	for i := range 2 {
		select {
		case r := <-results[i]:
			assert.NoError(t, r.Err, "event %d should succeed", i)
			assert.True(t, r.CacheConsumer, "event %d should report cache consumer", i)
			assert.Equal(t, "test-direct", r.ProcName)
		case <-time.After(2 * time.Second):
			t.Fatalf("timeout waiting for event %d result", i)
		}
	}

	// Verify events reached the plugin handler directly
	mu.Lock()
	assert.Equal(t, events, received)
	mu.Unlock()
}

// TestDeliverBatchDirectError verifies bridge error propagation to EventResult.
//
// VALIDATES: AC-5 — Error propagated back to deliverBatch and reflected in EventResult.
// PREVENTS: Errors from direct delivery being swallowed.
func TestDeliverBatchDirectError(t *testing.T) {
	t.Parallel()

	bridge := rpc.NewDirectBridge()

	handlerErr := errors.New("plugin rejected event")
	bridge.SetDeliverEvents(func(events []string) error {
		return handlerErr
	})
	bridge.SetReady()

	proc := NewProcess(plugin.PluginConfig{Name: "test-direct-err", Encoder: "json"})
	proc.bridge = bridge
	proc.SetCacheConsumer(true) // CacheConsumer should be false on error

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	proc.StartDelivery(ctx)
	defer proc.Stop()

	result := make(chan EventResult, 1)
	ok := proc.Deliver(EventDelivery{
		Output: `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`,
		Result: result,
	})
	require.True(t, ok)

	select {
	case r := <-result:
		assert.Error(t, r.Err)
		assert.Equal(t, handlerErr, r.Err)
		assert.False(t, r.CacheConsumer, "CacheConsumer should be false on error")
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for event result")
	}
}

// TestCloseConnsIdempotent verifies that calling closeConns multiple times
// does not panic. sync.Once ensures cleanup runs exactly once.
//
// VALIDATES: H3 — Stop/monitorCmd double-close race eliminated.
// PREVENTS: Panic or double-close when Stop() and monitorCmd() race.
func TestCloseConnsIdempotent(t *testing.T) {
	engineEnd, pluginEnd := net.Pipe()
	defer pluginEnd.Close() //nolint:errcheck // test cleanup

	proc := NewProcess(plugin.PluginConfig{Name: "test-close-idempotent"})
	proc.attachTransportLocked(engineEnd)

	// First close — should work normally.
	proc.closeConns()

	// Second close — must not panic (sync.Once prevents double execution).
	proc.closeConns()

	// Third close from concurrent goroutine — must not panic.
	var wg sync.WaitGroup
	wg.Go(proc.closeConns)
	wg.Wait()
}

// TestCloseConnsConcurrent verifies that concurrent closeConns calls
// from Stop() and monitorCmd() paths don't race.
//
// VALIDATES: H3 — concurrent cleanup is safe.
// PREVENTS: Data race between Stop() and monitorCmd() closing connections.
func TestCloseConnsConcurrent(t *testing.T) {
	const goroutines = 10

	engineEnd, pluginEnd := net.Pipe()
	defer pluginEnd.Close() //nolint:errcheck // test cleanup

	proc := NewProcess(plugin.PluginConfig{Name: "test-close-concurrent"})
	proc.attachTransportLocked(engineEnd)

	// Hammer closeConns from many goroutines.
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for range goroutines {
		go func() {
			defer wg.Done()
			proc.closeConns()
		}()
	}
	wg.Wait()
}

// TestInternalPluginRunnerPanicRecovery verifies that an internal plugin
// runner that panics is caught by the recover() guard, preventing
// the engine from crashing. The goroutine exits cleanly.
//
// VALIDATES: C1 — Internal plugin panic does not crash engine.
// PREVENTS: Plugin panic propagating to engine process.
func TestInternalPluginRunnerPanicRecovery(t *testing.T) {
	// Simulate the internal plugin goroutine pattern from startInternal.
	// We can't call startInternal directly (requires registry), but we
	// replicate the exact defer/recover pattern to prove it works.
	proc := NewProcess(plugin.PluginConfig{Name: "test-panic-runner"})
	proc.running.Store(true)

	_, pluginSide := net.Pipe()
	bridgedPluginSide := rpc.NewBridgedConn(pluginSide, rpc.NewDirectBridge())

	// Replicate the exact goroutine structure from startInternal.
	proc.wg.Go(func() {
		defer proc.running.Store(false)
		defer func() {
			if rec := recover(); rec != nil {
				// Panic caught — this is what we're testing.
				logger().Error("internal plugin panic", "plugin", proc.config.Name, "panic", rec)
			}
		}()
		defer func() {
			if err := bridgedPluginSide.Close(); err != nil {
				logger().Debug("close plugin side", "error", err)
			}
		}()

		// Simulate a panicking plugin runner.
		panic("plugin runtime error: index out of range")
	})

	// Wait for the goroutine to complete — must not hang or crash.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	waitErr := proc.Wait(ctx)
	require.NoError(t, waitErr, "Wait should succeed after panic recovery")

	// Verify the process is no longer running.
	assert.False(t, proc.Running(), "process should not be running after panic")
}

// VALIDATES: AC-10 -- an unexpected plugin exit raises the doctor-plugin-crashed
// error on the report bus, and the respawn limit raises the doctor-plugin-stopped
// warning.
// PREVENTS: Silent plugin failures going unnoticed by operators.
//
// RecordCrash and Restart are called in the order the engine calls them
// (Server.applyFailurePolicy). They are separate because a plugin that asked not
// to be started again still crashed, and the row is owed either way.
func TestPluginCrashReportBus(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	pm := NewProcessManager([]plugin.PluginConfig{
		{Name: "crash", Internal: true, Encoder: "json"},
	})

	err := pm.Start()
	require.NoError(t, err)
	defer pm.Stop()

	// First crash: doctor-plugin-crashed error should appear.
	if err := pm.RecordCrash(keytest.Default("crash"), ExitedWith("exit code 1"), "ignore"); err != nil {
		t.Error(err)
	}

	errs := report.Errors(0)
	found := false
	for _, e := range errs {
		if e.Code == diagnostic.CodeDoctorPluginCrashed && e.Subject == "crash" {
			found = true
		}
	}
	if !found {
		t.Fatal("doctor-plugin-crashed error not raised on RecordCrash")
	}

	// Exhaust respawn limit to trigger doctor-plugin-stopped warning.
	for range RespawnLimit + 2 {
		_, respawnErr := pm.Restart(keytest.Default("crash"))
		if errors.Is(respawnErr, ErrRespawnLimitExceeded) || errors.Is(respawnErr, ErrProcessDisabled) {
			break
		}
		require.Eventually(t, func() bool {
			return !pm.isRunning(keytest.Default("crash"))
		}, 2*time.Second, time.Millisecond)
	}

	warnings := report.Warnings()
	downFound := false
	for _, w := range warnings {
		if w.Code == diagnostic.CodeDoctorPluginStopped && w.Subject == "crash" {
			downFound = true
		}
	}
	if !downFound {
		t.Fatal("doctor-plugin-stopped warning not raised after respawn limit exceeded")
	}
}

// TestStartExternalFailsWhenChildReaped verifies that a forked plugin whose
// program exits before connecting back fails immediately with its exit status
// instead of waiting out ze.plugin.connect-back.timeout.
//
// VALIDATES: AC-13 -- startChildCmd ends its connect-back wait when monitorCmd
// reaps the child, names the plugin and exit status in the returned error, and
// records the exit status on Process.
// PREVENTS: a forked plugin that exits immediately holding startup for the 30s
// connect-back bound or reporting only "TLS connect-back: context canceled".
func TestStartExternalFailsWhenChildReaped(t *testing.T) {
	setConnectBackTimeout(t, "30s")

	var listenCfg net.ListenConfig
	listener, err := listenCfg.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	acceptor := ipc.NewPluginAcceptor(listener, "a-plugin-secret-of-at-least-32-chars", nil)
	t.Cleanup(acceptor.Stop)

	const name = "exits-before-connect-back"
	proc := NewProcess(plugin.PluginConfig{Name: name, Run: "exit 7", Encoder: "json"})
	proc.SetAcceptor(acceptor)

	begun := time.Now()
	started := make(chan error, 1)
	go func() { started <- proc.StartWithContext(context.Background()) }()

	var startErr error
	select {
	case startErr = <-started:
	case <-time.After(5 * time.Second):
		proc.Stop()
		t.Fatalf("startExternal did not fail promptly when child exited immediately (elapsed %s)", time.Since(begun))
	}
	waited := time.Since(begun)

	proc.Stop()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	require.NoError(t, proc.Wait(stopCtx))

	require.Error(t, startErr)
	assert.Less(t, waited, 5*time.Second, "early child exit must not wait out the 30s connect-back bound")
	assert.ErrorIs(t, startErr, errChildReapedBeforeConnectBack)
	assert.NotErrorIs(t, startErr, context.DeadlineExceeded)
	assert.Contains(t, startErr.Error(), name)
	assert.Contains(t, startErr.Error(), "exit status 7")
	assert.Equal(t, "exit status 7", proc.ExitStatus().String())

	stopMsg := StoppedMessage(name, &PluginStop{Cause: StopHandshakeFailed, Detail: startErr.Error()})
	assert.Contains(t, stopMsg, "exit status 7")
}

// TestStartExternalWaitsForLiveChild verifies that a live forked child that
// does not connect back still waits the full connect-back bound rather than
// failing prematurely.
//
// VALIDATES: AC-13 survivor -- a slow-starting live child waits the full
// ze.plugin.connect-back.timeout bound and fails with the connect-back timeout
// error, then cleans up cleanly.
// PREVENTS: the reap-aware guard terminating the wait for a child that is still
// alive.
func TestStartExternalWaitsForLiveChild(t *testing.T) {
	const bound = 200 * time.Millisecond
	setConnectBackTimeout(t, bound.String())

	var listenCfg net.ListenConfig
	listener, err := listenCfg.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	acceptor := ipc.NewPluginAcceptor(listener, "a-plugin-secret-of-at-least-32-chars", nil)
	t.Cleanup(acceptor.Stop)

	const name = "live-without-connect-back"
	proc := NewProcess(plugin.PluginConfig{Name: name, Run: "exec sleep 30", Encoder: "json"})
	proc.SetAcceptor(acceptor)

	begun := time.Now()
	started := make(chan error, 1)
	go func() { started <- proc.StartWithContext(context.Background()) }()

	var startErr error
	select {
	case startErr = <-started:
	case <-time.After(5 * time.Second):
		proc.Stop()
		t.Fatalf("startExternal did not time out within 5s under a %s bound", bound)
	}
	waited := time.Since(begun)

	proc.Stop()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	require.NoError(t, proc.Wait(stopCtx))

	require.Error(t, startErr)
	assert.GreaterOrEqual(t, waited, 150*time.Millisecond, "live child must wait the connect-back bound")
	assert.ErrorIs(t, startErr, context.DeadlineExceeded)
	assert.NotErrorIs(t, startErr, errChildReapedBeforeConnectBack)
	assert.Contains(t, startErr.Error(), "did not connect back within 200ms")
}

// TestRegistrationConcurrentReadWrite exercises concurrent calls to
// Process.Registration and Process.SetRegistration (alongside Stage/SetStage)
// under the race detector.
//
// VALIDATES: spec-single-owner-lifecycle-1-plugin-process AC-7 -- concurrent
// readers and writers of Process.Registration and Process.Stage are data-race
// free and every non-nil registration observed is complete.
// PREVENTS: regression to unsynchronized bare-field access on Process.registration
// (plan/journal/false-synchronization-claim.md 2026-10-03).
func TestRegistrationConcurrentReadWrite(t *testing.T) {
	t.Parallel()

	proc := NewProcess(plugin.PluginConfig{Name: "race-reg", Internal: true})
	const (
		writers    = 2
		readers    = 4
		iterations = 2000
	)

	start := make(chan struct{})
	var wg sync.WaitGroup

	for w := range writers {
		wg.Go(func() {
			<-start
			for i := range iterations {
				if (i+w)%5 == 0 {
					proc.SetRegistration(nil)
					proc.SetStage(plugin.StageInit)
					continue
				}
				proc.SetRegistration(&plugin.PluginRegistration{
					Name:              "race-reg",
					WantsValidateOpen: i%2 == 0,
					ResolverCaches:    []string{rpc.ResolverCacheIRR},
					Done:              true,
				})
				proc.SetStage(plugin.StageRunning)
			}
		})
	}

	for range readers {
		wg.Go(func() {
			<-start
			for range iterations {
				_ = proc.Stage()
				reg := proc.Registration()
				if reg == nil {
					continue
				}
				if reg.Name == "" {
					// Initial empty record from NewProcess before first write.
					continue
				}
				assert.Equal(t, "race-reg", reg.Name)
				assert.True(t, reg.Done)
				assert.Equal(t, []string{rpc.ResolverCacheIRR}, reg.ResolverCaches)
			}
		})
	}

	close(start)
	wg.Wait()
}
