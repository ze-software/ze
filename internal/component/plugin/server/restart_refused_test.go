package server

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// registerCountedRestartPlugin registers a plugin that completes the startup
// handshake on each run up to okRuns, and exits at once on every later run,
// which fails the handshake of that run. okRuns of zero means every run
// completes it.
func registerCountedRestartPlugin(t *testing.T, name string, okRuns int64) {
	t.Helper()
	runs := &atomic.Int64{}
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "restart test plugin that counts its runs",
		RunEngine: func(conn net.Conn) int {
			run := runs.Add(1)
			if okRuns > 0 && run > okRuns {
				return 1
			}
			p := sdk.NewWithConn(name, conn)
			if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
}

// TestRestartPluginSaysWhenTheRespawnWasRefused verifies that every respawn
// refusal ProcessManager.Respawn returns before it stops the old process
// reaches the orchestrator as transaction.ErrRestartRefused, and that the old
// process is then still the one running.
//
// VALIDATES: review round 4 ISSUE-1. The Rollback line distinguishes a refused
// restart from a restart that stopped the old process and failed after that.
// This test starts a running process and checks the refusal leaves it running.
// PREVENTS: a reload answer that tells the operator a plugin is down when the
// respawn limit refused its restart and the old process keeps serving.
func TestRestartPluginSaysWhenTheRespawnWasRefused(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "restart-refused"
	registerCountedRestartPlugin(t, name, 0)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)

	// refusedLeavesItRunning restarts name, expects the refusal want, and
	// checks the process that ran before the call still runs.
	refusedLeavesItRunning := func(want error) {
		t.Helper()
		before := pm.Get(keytest.Default(name))
		require.NotNil(t, before)
		err := s.restartPlugin(keytest.Default(name))
		require.ErrorIs(t, err, want)
		require.ErrorIs(t, err, transaction.ErrRestartRefused)
		assert.Same(t, before, pm.Get(keytest.Default(name)), "a refused restart must leave the old process in place")
		assert.True(t, before.Running(), "a refused restart must leave the old process running")
	}

	err := s.restartPlugin(keytest.Default("restart-no-such-plugin"))
	require.ErrorIs(t, err, process.ErrProcessNotFound)
	require.ErrorIs(t, err, transaction.ErrRestartRefused)

	for range process.RespawnLimit {
		require.NoError(t, s.restartPlugin(keytest.Default(name)))
	}
	refusedLeavesItRunning(process.ErrRespawnLimitExceeded)
	refusedLeavesItRunning(process.ErrProcessDisabled)

	pm.RefuseRespawns()
	refusedLeavesItRunning(process.ErrDaemonStopping)
}

// TestRestartPluginFailedHandshakeIsNotARefusal verifies that a restart whose
// respawn stopped the old process and whose replacement then failed the
// handshake is not reported as a refusal: nothing of the plugin runs.
//
// VALIDATES: review round 4 ISSUE-1, the other class. The Rollback line keeps
// "so it is not running" for this failure.
// PREVENTS: ErrRestartRefused wrapped around every restart error, which would
// hide the failed replacement behind the pre-stop refusal classification.
func TestRestartPluginFailedHandshakeIsNotARefusal(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "restart-handshake-fails"
	registerCountedRestartPlugin(t, name, 1)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))

	err := s.restartPlugin(keytest.Default(name))
	require.Error(t, err)
	assert.NotErrorIs(t, err, transaction.ErrRestartRefused)
}

// TestBrokenRestartRefusedKeepsRegistrations verifies the AC-1 survivor: when
// the config transaction orchestrator requests a restart of a running plugin
// that reported CodeBroken (via restartPluginFn -> restartPlugin) and Respawn
// refuses before stopping anything (respawn limit exceeded or disabled), the
// running generation keeps its slot, loaded mark, registry row, command, pipe
// aliases, pipe filters, answer shapes, runtime families, and capabilities.
//
// VALIDATES: AC-1 survivor -- a CodeBroken restart refused before stopping the
// running process never retires its registrations or slot.
// PREVENTS: retiring a still-running generation whose restart was refused,
// which would strip a live plugin's commands, families, and capabilities.
func TestBrokenRestartRefusedKeepsRegistrations(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	spec := retireTestPluginSpec{
		name:        "broken-restart-refused",
		commandName: "show broken restart refused",
		aliasName:   "broken-alias",
		filterName:  "broken-filter",
		familyName:  "ipv4/broken-refused-216",
		familySAFI:  216,
		peerAddr:    "10.10.6.1",
		policy:      rpc.FailureRestart,
	}
	registerRetireTestPlugin(t, spec, nil)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: spec.name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)

	// Exhaust RespawnLimit restarts so the next CodeBroken restart hits the
	// respawn limit while generation 6 is still running.
	restartFn := s.restartPluginFn()
	require.NotNil(t, restartFn)
	for range process.RespawnLimit {
		require.NoError(t, restartFn(spec.name))
	}

	checkRefusalKeepsAll := func(want error) {
		t.Helper()
		before := pm.Get(keytest.Default(spec.name))
		require.NotNil(t, before)
		require.True(t, before.Running())

		err := restartFn(spec.name)
		require.ErrorIs(t, err, want)
		require.ErrorIs(t, err, transaction.ErrRestartRefused)

		assert.Same(t, before, pm.Get(keytest.Default(spec.name)), "refused CodeBroken restart must keep the running process in its slot")
		assert.True(t, before.Running(), "refused CodeBroken restart must keep the process running")
		assert.NotNil(t, s.registry.LookupRegistration(spec.name), "registry row must stay")
		assert.NotNil(t, s.dispatcher.Registry().Lookup(spec.commandName), "command must stay resolvable")
		assert.NotEmpty(t, command.AliasesForCommand(spec.commandName), "pipe aliases must stay")
		assert.NotEmpty(t, command.PipeFiltersForCommand(spec.commandName), "pipe filters must stay")
		_, shapeDeclared := command.ShapeForCommand(spec.commandName)
		assert.True(t, shapeDeclared, "answer shapes must stay")
		_, familyPresent := family.LookupFamily(spec.familyName)
		assert.True(t, familyPresent, "runtime families must stay")
		assert.NotEmpty(t, s.GetPluginCapabilitiesForSelectors(spec.peerAddr), "capabilities must stay")
		assert.True(t, s.isPluginLoaded(keytest.Default(spec.name)), "loaded state must stay")
		assert.True(t, pluginLoadedMark(s, spec.name), "loadedPlugins map entry must stay")
	}

	checkRefusalKeepsAll(process.ErrRespawnLimitExceeded)
	checkRefusalKeepsAll(process.ErrProcessDisabled)
}

// TestRestartRefusedOnceStopBegan verifies AC-8 in the config-fence window:
//  1. A restart whose Respawn had already returned before
//     SignalShutdownRequested completes its handshake cleanly (AC-8 survivor).
//  2. Once SignalShutdownRequested has run (with NO BeginDrain and a live
//     s.ctx), restartPluginReplacement, restartPluginReplacementReenabled, and
//     failure-policy restart after an unexpected exit are each refused with
//     transaction.ErrRestartRefused wrapping process.ErrDaemonStopping
//     ("respawn refused: ze is stopping"), write NO stop record, and start no
//     replacement.
//
// VALIDATES: AC-8 and its survivor -- stopUnderWay refuses new respawns from
// the stop signal onward without aborting a replacement already spawned.
// PREVENTS: respawning a plugin during the config fence before BeginDrain runs,
// or writing a spurious doctor-plugin-stopped record on shutdown refusal.
func TestRestartRefusedOnceStopBegan(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	const name = "restart-stop-began"
	starts := &atomic.Int64{}
	gen2InConfigure := make(chan struct{})
	gen2Proceed := make(chan struct{})
	crashGen2 := make(chan struct{})

	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "AC-8 stop-signal restart refusal test plugin",
		RunEngine: func(conn net.Conn) int {
			gen := starts.Add(1)
			p := sdk.NewWithConn(name, conn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			if gen == 2 {
				go crashOnSignal(crashGen2, cancel)
				p.OnConfigure(func([]sdk.ConfigSection) error {
					close(gen2InConfigure)
					select {
					case <-gen2Proceed:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				})
			}
			if err := p.Run(ctx, &sdk.Registration{FailurePolicy: sdk.FailureRestart}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)
	require.Equal(t, int64(1), starts.Load())

	// AC-8 survivor: start a restart before SignalShutdownRequested; once
	// Respawn has returned and generation 2 is inside Stage 2 Configure,
	// signal shutdown (without calling BeginDrain) and let generation 2 finish.
	restartErrCh := make(chan error, 1)
	go func() {
		restartErrCh <- s.restartPlugin(keytest.Default(name))
	}()

	select {
	case <-gen2InConfigure:
	case <-time.After(failureWait):
		t.Fatal("generation 2 never reached Stage 2 Configure before stop signal")
	}

	s.SignalShutdownRequested()
	require.True(t, s.stopUnderWay(), "stopUnderWay must be true after SignalShutdownRequested")
	require.False(t, s.drainBegan.Load(), "BeginDrain must not have run in the config-fence window")
	require.NoError(t, s.ctx.Err(), "server context must still be live in the config-fence window")
	require.False(t, s.stopping.Load(), "full teardown must not have begun")

	close(gen2Proceed)
	select {
	case err := <-restartErrCh:
		require.NoError(t, err, "AC-8 survivor: a restart whose Respawn returned before the stop signal must complete its handshake")
	case <-time.After(failureWait):
		t.Fatal("in-flight restart did not complete after releasing Stage 2 Configure")
	}

	gen2 := pm.Get(keytest.Default(name))
	require.NotNil(t, gen2)
	assert.Equal(t, plugin.StageRunning, gen2.Stage())
	assert.Equal(t, int64(2), starts.Load())
	_, down := pm.StopOf(keytest.Default(name))
	assert.False(t, down, "completed survivor restart must leave no stop record")

	// AC-8 refusal: both normal and reenabled restarts are refused at
	// restartPluginProcess with ErrRestartRefused + ErrDaemonStopping, start no
	// replacement, and write no stop record.
	for _, tc := range []struct {
		label string
		call  func() (*process.Process, error)
	}{
		{
			label: "restartPluginReplacement",
			call:  func() (*process.Process, error) { return s.restartPluginReplacement(keytest.Default(name)) },
		},
		{
			label: "restartPluginReplacementReenabled",
			call:  func() (*process.Process, error) { return s.restartPluginReplacementReenabled(keytest.Default(name)) },
		},
	} {
		t.Run(tc.label, func(t *testing.T) {
			proc, err := tc.call()
			require.Error(t, err)
			assert.Nil(t, proc, "pre-spawn stop refusal must return no replacement process")
			assert.ErrorIs(t, err, transaction.ErrRestartRefused)
			assert.ErrorIs(t, err, process.ErrDaemonStopping)
			assert.Contains(t, err.Error(), process.ErrDaemonStopping.Error())
			assert.Same(t, gen2, pm.Get(keytest.Default(name)), "refused restart must leave current process in slot")
			assert.Equal(t, int64(2), starts.Load(), "refused restart must spawn no replacement")
			_, stopped := pm.StopOf(keytest.Default(name))
			assert.False(t, stopped, "refused restart during stop must write no stop record")
		})
	}

	// AC-8 crash-triggered exit during the config fence: generation 2 exits
	// while stopUnderWay is true (no BeginDrain, live s.ctx). Crash report is
	// raised, respawn is refused without writing a stop record, and no
	// generation 3 starts.
	close(crashGen2)
	require.Eventually(t, func() bool { return crashReported(name) }, failureWait, 10*time.Millisecond,
		"crash report must still be raised when a restart plugin exits after stop began")
	assert.Never(t, func() bool {
		return starts.Load() != 2 || pm.Get(keytest.Default(name)) != gen2
	}, failureSettle, 50*time.Millisecond, "AC-8: no replacement may spawn and slot must stay intact after stop began")

	_, stopped := pm.StopOf(keytest.Default(name))
	assert.False(t, stopped, "AC-8: crash-triggered respawn refusal during stop must write no stop record")
	assert.Nil(t, s.StopFailure(), "AC-8: clean stop must retain no stop failure")
}
