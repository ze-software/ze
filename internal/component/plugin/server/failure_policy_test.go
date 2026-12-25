// Design: docs/architecture/core-design.md -- Plugin failure decisions

package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// failureWait bounds the waits in these tests. A restart is a process stop, a
// spawn and a five-stage handshake over an in-memory pipe, so it lands in
// milliseconds; the bound covers a loaded build machine.
const failureWait = 10 * time.Second

// failureSettle is how long a negative test watches for something that must NOT
// happen. It is a wait for an absence, so it can only be a duration: the event
// it is watching for would land inside it many times over.
const failureSettle = 2 * time.Second

// crashOnSignal ends a plugin engine's context when the test says the plugin
// crashed. One goroutine for one plugin generation, ended by the close it waits
// for (ai/rules/goroutine-lifecycle.md).
func crashOnSignal(crash <-chan struct{}, cancel context.CancelFunc) {
	<-crash
	cancel()
}

// registerCrashingPlugin registers a plugin that declares policy and whose FIRST
// generation ends its own engine when crash closes. Later generations keep
// running, so a restart settles instead of looping. It returns the counter of
// engine starts, which is how many times the plugin has been spawned.
func registerCrashingPlugin(t *testing.T, name, commandName string, policy rpc.FailurePolicy, crash <-chan struct{}) *atomic.Int64 {
	t.Helper()
	starts := &atomic.Int64{}

	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "failure-policy test plugin that ends its engine on demand",
		RunEngine: func(conn net.Conn) int {
			generation := starts.Add(1)
			p := sdk.NewWithConn(name, conn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if generation == 1 {
				go crashOnSignal(crash, cancel)
			}
			if err := p.Run(ctx, &sdk.Registration{
				FailurePolicy: policy,
				Commands:      []sdk.CommandDecl{{Name: commandName}},
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	return starts
}

// watchDaemonStop records whether the daemon was asked to stop. It watches both
// halves of the route stopDaemonForPlugin takes: the shutdown function a daemon
// wires, and the shutdown-requested channel Server.Wait reads.
// It MUST be called before runPluginPhase: that phase starts one supervisor
// goroutine per running plugin, and each of them reads the shutdown function.
func watchDaemonStop(s *Server) (signaled, stopped func() bool) {
	var called atomic.Bool
	s.SetShutdownFunc(func() { called.Store(true) })
	return called.Load, func() bool {
		select {
		case <-s.shutdownRequested:
			return true
		default:
			return false
		}
	}
}

// TestPluginThatExitsIsStartedAgainWhenItDeclaredRestart verifies that a plugin
// whose process ends on its own is started again, with no operator action and no
// config reload, and that the replacement completes the startup handshake.
//
// VALIDATES: AC-1 -- a plugin that declares restart and exits is running again,
// and its command resolves to the replacement, so an operator reaches it exactly
// as before.
// PREVENTS: the state this spec found. ProcessManager.Restart had one caller, a
// config-reload rollback, so nothing in the daemon watched a plugin process
// exit. A crashed plugin stayed dead for the life of the daemon whatever anybody
// wrote, and the leaf that promised otherwise reached no code at all.
func TestPluginThatExitsIsStartedAgainWhenItDeclaredRestart(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "failure-restart"
	const commandName = "show failure restart"

	crash := make(chan struct{})
	starts := registerCrashingPlugin(t, name, commandName, rpc.FailureRestart, crash)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	require.Equal(t, int64(1), starts.Load(), "startup must spawn the plugin once")

	// Startup is over: the command registry is frozen, exactly as
	// signalStartupComplete leaves it before any crash can happen.
	s.dispatcher.Registry().Freeze()

	pm := s.procManager.Load()
	require.NotNil(t, pm)
	first := pm.Get(keytest.Default(name))
	require.NotNil(t, first)

	close(crash)

	require.Eventually(t, func() bool { return starts.Load() == 2 }, failureWait, 10*time.Millisecond,
		"the plugin exited and was never started again")
	require.Eventually(t, func() bool {
		p := pm.Get(keytest.Default(name))
		return p != nil && p != first && p.Stage() == plugin.StageRunning
	}, failureWait, 10*time.Millisecond,
		"the replacement process did not reach StageRunning")

	cmd := s.dispatcher.Registry().Lookup(commandName)
	require.NotNil(t, cmd, "the replacement's command must be resolvable again")
	assert.Same(t, pm.Get(keytest.Default(name)), cmd.Process,
		"the command must resolve to the replacement process")
}

// TestPluginThatExitsStaysDownWhenItDeclaredNothing verifies the other polarity:
// a plugin that said nothing about its own failure is left stopped.
//
// VALIDATES: AC-2 -- an undeclared policy reads as ignore, so the plugin stays
// down and the daemon keeps running.
// PREVENTS: a watcher that restarts every plugin it sees exit, which would turn
// a one-shot plugin into a loop and read silence as consent. It is also what
// makes the positive test above discriminate: without it, a restart-everything
// watcher would pass that one.
func TestPluginThatExitsStaysDownWhenItDeclaredNothing(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "failure-silent"
	const commandName = "show failure silent"

	crash := make(chan struct{})
	starts := registerCrashingPlugin(t, name, commandName, rpc.FailureUnspecified, crash)

	s, _ := newLifecycleStartupServer(t)
	_, stopped := watchDaemonStop(s)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	require.Equal(t, int64(1), starts.Load(), "startup must spawn the plugin once")

	s.dispatcher.Registry().Freeze()

	pm := s.procManager.Load()
	require.NotNil(t, pm)
	require.NotNil(t, pm.Get(keytest.Default(name)))

	close(crash)

	require.Eventually(t, func() bool { return pm.Get(keytest.Default(name)) == nil }, failureWait, 10*time.Millisecond,
		"an undeclared-policy exit must retire the ended generation's slot")
	assert.Never(t, func() bool { return starts.Load() != 1 }, failureSettle, 50*time.Millisecond,
		"the plugin was started again although it declared nothing")
	assert.Contains(t, pm.ConfiguredKeys(), keytest.Default(name), "the plugin must remain configured after retirement")
	stop, down := pm.StopOf(keytest.Default(name))
	require.True(t, down, "the retired plugin must carry a stop record")
	assert.Equal(t, process.StopPolicyExit, stop.Cause)
	assert.False(t, stopped(), "an ignored failure must not stop the daemon")
	assert.Nil(t, s.StopFailure(), "an ignored failure must not make the daemon exit 1")
}

// TestPluginThatExitsStopsTheDaemonWhenItDeclaredFatal verifies the third
// outcome: a plugin whose author said its failure ends ze does end ze.
//
// VALIDATES: AC-3 -- a fatal plugin's exit signals the shutdown Server.Wait
// reads and calls the daemon's own shutdown function, and StopFailure then
// answers the operator error naming the plugin, which makes the daemon exit 1.
// PREVENTS: fatal being implemented as a log line. The daemon keeps running
// until something ends the wait in waitLoop (cmd/ze/hub/main.go), so a policy
// that only logs leaves the router up with the plugin its operator said it could
// not run without. Also a fatal stop exiting 0, which a service manager
// (systemd Restart=on-failure) and an operator's script read as a clean stop.
func TestPluginThatExitsStopsTheDaemonWhenItDeclaredFatal(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "failure-fatal"
	const commandName = "show failure fatal"

	crash := make(chan struct{})
	starts := registerCrashingPlugin(t, name, commandName, rpc.FailureFatal, crash)

	s, _ := newLifecycleStartupServer(t)
	signaled, stopped := watchDaemonStop(s)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	require.Equal(t, int64(1), starts.Load(), "startup must spawn the plugin once")

	s.dispatcher.Registry().Freeze()
	require.Nil(t, s.StopFailure(), "a running daemon reported a failed stop before the plugin exited")

	close(crash)

	require.Eventually(t, stopped, failureWait, 10*time.Millisecond,
		"a fatal plugin's exit did not signal the daemon shutdown Server.Wait reads")
	assert.True(t, signaled(), "a fatal plugin's exit must reach the daemon's own shutdown function")
	// The daemon's exit status reads this (runYANGConfig, cmd/ze/hub/main.go):
	// false here is a fatal stop exiting 0, read as a clean shutdown.
	failure := s.StopFailure()
	require.NotNil(t, failure, "a fatal plugin's stop must make the daemon exit 1")
	assert.Contains(t, failure.Problem(), name, "the stop failure must name the plugin")
	assert.Contains(t, failure.Error(), "the plugin declares that its failure stops ze", "the stop failure must carry the reason")
	assert.Equal(t, int64(1), starts.Load(), "a fatal plugin must not be started again")
}

// TestFatalPluginExitDuringAStopIsNotItsCause verifies that a fatal plugin
// exiting once the daemon's stop is under way does not turn that stop into a
// failure. Method: the stop is begun by each route that marks it (an accepted
// stop request, and the drain), then the plugin exits; the daemon's shutdown
// function must never be called again, StopFailure must stay nil and no
// last-stop record may be written.
//
// VALIDATES: an operator's clean stop exits 0 and `ze doctor` names no fatal
// stop for it, even when a fatal plugin exits during the drain or teardown.
// PREVENTS: a plugin that exits on its own after `request shutdown` or during
// the drain being recorded as the cause of the stop, so the clean stop exits 1
// and the next `ze doctor` names a fatal stop that never happened.
func TestFatalPluginExitDuringAStopIsNotItsCause(t *testing.T) {
	tests := []struct {
		name  string
		begin func(*Server)
	}{
		{"after an accepted stop request", func(s *Server) { s.SignalShutdownRequested() }},
		{"after the drain began", func(s *Server) { s.BeginDrain() }},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(snap) })
			useLastStopStore(t)

			name := fmt.Sprintf("failure-fatal-stopping-%d", i)
			commandName := fmt.Sprintf("show failure fatal stopping %d", i)

			crash := make(chan struct{})
			starts := registerCrashingPlugin(t, name, commandName, rpc.FailureFatal, crash)

			s, _ := newLifecycleStartupServer(t)
			signaled, _ := watchDaemonStop(s)
			require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
				{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
			}))
			require.Equal(t, int64(1), starts.Load(), "startup must spawn the plugin once")
			s.dispatcher.Registry().Freeze()

			tt.begin(s)
			close(crash)

			// The crash must have been handled: applyFailurePolicy raises the
			// crash report just before it acts on the policy. Without this the
			// absences below would also pass for a crash nobody processed.
			require.Eventually(t, func() bool { return crashReported(name) }, failureWait, 10*time.Millisecond,
				"the plugin's exit was never handled by its failure policy")
			assert.Never(t, signaled, failureSettle, 50*time.Millisecond,
				"a fatal plugin that exited during the stop was read as its cause")
			assert.Nil(t, s.StopFailure(), "a clean stop must not exit 1 because a plugin exited during it")
			_, found, err := ReadLastStop()
			require.NoError(t, err)
			assert.False(t, found, "a clean stop must leave no fatal-stop record for ze doctor")
		})
	}
}

// crashReported reports whether the report bus holds the crash report
// applyFailurePolicy raises for plugin name (ProcessManager.RecordCrash).
func crashReported(name string) bool {
	issues := report.Errors(0)
	for i := range issues {
		if issues[i].Code == diagnostic.CodeDoctorPluginCrashed && issues[i].Subject == name {
			return true
		}
	}
	return false
}

// TestPluginStopFailureNamesTheFixOfItsCause verifies the error ze prints at
// exit after a plugin stopped it: each cause has its own why and fix, and a
// refused record does not send the operator to a doctor that cannot answer.
//
// VALIDATES: the fatal policy points at ze doctor, or at the log when the
// record was refused; the respawn disagreement names the config change the
// startup refusal names; every form names the plugin and keeps the reason.
// PREVENTS: one wording for every stop, which told the operator of a respawn
// disagreement that the plugin forbade something, and sent them to ze doctor
// when no record existed.
func TestPluginStopFailureNamesTheFixOfItsCause(t *testing.T) {
	const name = "p1"
	tests := []struct {
		name     string
		cause    pluginStopCause
		recorded bool
		why      string
		fix      string
	}{
		{"fatal, recorded", pluginStopFatalPolicy, true, "failure policy says ze must not keep running without it", "ze doctor"},
		{"fatal, record refused", pluginStopFatalPolicy, false, "ze doctor cannot name it", "read the ze log lines that name p1"},
		{"respawn disagreement", pluginStopRespawnDisagreement, true, "asks to restart a plugin that declares it cannot be restarted", respawnDisagreementFix()},
		{"respawn disagreement, record refused", pluginStopRespawnDisagreement, false, "asks to restart a plugin that declares it cannot be restarted", respawnDisagreementFix()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			failure := pluginStopFailure(name, tt.cause, "the evidence", tt.recorded)
			assert.Contains(t, failure.Problem(), name, "the error must name the plugin")
			assert.Contains(t, failure.Why(), tt.why)
			assert.Equal(t, tt.fix, failure.Fix())
			assert.Contains(t, failure.Error(), "the evidence", "the error must keep the reason as its evidence")
		})
	}
}

// TestRespawnFalseKeepsAPluginThatCanRestartDown verifies that a block declining
// the respawn of a plugin willing to be restarted is honored.
//
// VALIDATES: AC-8 -- `respawn false` asks for less than the declaration permits,
// which is inside the constraint, so the plugin is left stopped.
// PREVENTS: the leaf being inert in one of its two values. A `respawn false`
// that changed nothing would be exactly the defect this spec exists to end,
// moved from `true` to `false`.
func TestRespawnFalseKeepsAPluginThatCanRestartDown(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "failure-declined"
	const commandName = "show failure declined"

	crash := make(chan struct{})
	starts := registerCrashingPlugin(t, name, commandName, rpc.FailureRestart, crash)

	s, _ := newLifecycleStartupServer(t)
	_, stopped := watchDaemonStop(s)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON, Respawn: plugin.RespawnDeclined},
	}))
	require.Equal(t, int64(1), starts.Load(), "startup must spawn the plugin once")

	s.dispatcher.Registry().Freeze()

	close(crash)

	assert.Never(t, func() bool { return starts.Load() != 1 }, failureSettle, 50*time.Millisecond,
		"the plugin was started again although the block declined the respawn")
	assert.False(t, stopped(), "declining a respawn must not stop the daemon")
}

// TestRespawnRequestAgainstAPluginThatCannotRestartStopsTheDaemon verifies the
// owner's rule: "if a plugin declare that it can not restart then we can not
// start" (2026-09-06).
//
// VALIDATES: AC-7 -- the daemon stops, and the refusal names the plugin, the
// policy it declared and the leaf the configuration wrote.
// PREVENTS: ze picking a side in silence. Honoring the leaf would restart a
// plugin whose author forbade it; honoring the declaration would leave the
// operator's written instruction with no effect. Both are the silent wrong
// answer, and an operator who is told neither loses the afternoon to it.
func TestRespawnRequestAgainstAPluginThatCannotRestartStopsTheDaemon(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "failure-disagree"
	const commandName = "show failure disagree"

	crash := make(chan struct{})
	starts := registerCrashingPlugin(t, name, commandName, rpc.FailureIgnore, crash)
	t.Cleanup(func() { close(crash) })

	s, _ := newLifecycleStartupServer(t)
	signaled, stopped := watchDaemonStop(s)

	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON, Respawn: plugin.RespawnAsked},
	})

	require.Error(t, err, "a plugin that cannot meet the configured respawn must not start")
	assert.ErrorIs(t, err, errRespawnDisagreement)
	assert.Contains(t, err.Error(), name, "the refusal must name the plugin")
	assert.Contains(t, err.Error(), "ignore", "the refusal must name the policy the plugin declared")
	assert.Contains(t, err.Error(), "respawn", "the refusal must name the leaf the configuration wrote")

	assert.True(t, stopped(), "the disagreement must stop the daemon")
	assert.True(t, signaled(), "the disagreement must reach the daemon's own shutdown function")
	failure := s.StopFailure()
	require.NotNil(t, failure, "a daemon that refused to start must exit 1")
	assert.Equal(t, respawnDisagreementFix(), failure.Fix(), "the stop must name the config change, as the startup refusal does")
	assert.Equal(t, int64(1), starts.Load(), "the refused plugin must not be spawned twice")
}

// TestStartupFailureOfAFatalPluginStopsTheDaemon verifies that fatal binds at
// startup too, from the moment the plugin has declared it.
//
// VALIDATES: AC-4 -- a plugin that declares fatal in Stage 1 and then fails
// Stage 2 stops ze rather than leaving it running degraded.
// PREVENTS: fatal meaning less than it says at the moment it matters most. A
// failed plugin phase logs and returns (runPluginStartup), so without this the
// daemon came up without the plugin its operator was told it could not run
// without.
func TestStartupFailureOfAFatalPluginStopsTheDaemon(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "failure-fatal-startup"
	configureFailed := errors.New("this plugin refuses its configuration")

	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "declares fatal in stage 1 and then fails stage 2",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnConfigure(func([]sdk.ConfigSection) error { return configureFailed })
			if err := p.Run(context.Background(), &sdk.Registration{
				FailurePolicy: rpc.FailureFatal,
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	s, _ := newLifecycleStartupServer(t)
	signaled, stopped := watchDaemonStop(s)

	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	})

	require.Error(t, err, "the plugin refused its configuration, so the phase must fail")
	assert.True(t, stopped(), "a fatal plugin that fails startup must stop the daemon")
	assert.True(t, signaled(), "the stop must reach the daemon's own shutdown function")
	assert.NotNil(t, s.StopFailure(), "a fatal plugin that fails startup must make the daemon exit 1")
}

// TestStartupFailureOfASilentPluginLeavesTheDaemonRunning is the polarity that
// makes the test above discriminate: a plugin that declared nothing and failed
// startup leaves ze running, which is what ze did before this spec.
//
// VALIDATES: AC-2 -- silence is read as ignore at startup as well as at runtime.
// PREVENTS: a startup path that stops the daemon for every failed plugin, which
// would pass the fatal test above while breaking every deployment whose optional
// plugin cannot start.
func TestStartupFailureOfASilentPluginLeavesTheDaemonRunning(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "failure-silent-startup"
	configureFailed := errors.New("this plugin refuses its configuration")

	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "declares nothing and then fails stage 2",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			p.OnConfigure(func([]sdk.ConfigSection) error { return configureFailed })
			if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	s, _ := newLifecycleStartupServer(t)
	_, stopped := watchDaemonStop(s)

	err := s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	})

	require.Error(t, err, "the plugin refused its configuration, so the phase must fail")
	assert.False(t, stopped(), "a plugin that declared nothing must not stop the daemon")
	assert.Nil(t, s.StopFailure(), "a plugin that declared nothing must not make the daemon exit 1")
}

// newFailurePolicyProcess builds a process carrying one declaration and one
// config request, which is the pair pluginFailurePolicy reads. It runs nothing:
// the resolution is a pure read of the two.
func newFailurePolicyProcess(t *testing.T, declared rpc.FailurePolicy, asked plugin.RespawnRequest) *process.Process {
	t.Helper()
	proc := process.NewProcess(plugin.PluginConfig{
		Name:     "failure-policy-resolution",
		Internal: true,
		Encoder:  plugin.EncodingJSON,
		Respawn:  asked,
	})
	proc.SetRegistration(&plugin.PluginRegistration{FailurePolicy: declared})
	return proc
}

// TestPluginFailurePolicyReadsAPluginThatNeverDeclaredAsIgnore covers the
// process that failed before Stage 1. NewProcess gives every process an EMPTY
// registration, and SetRegistration fills it at Stage 1, so such a plugin is not
// distinguishable by a nil: the unspecified sentinel is what carries the case.
//
// VALIDATES: AC-2 -- a plugin ze was never told about is not restarted.
// PREVENTS: the opposite reading, in which an unknown plugin is restarted
// because nothing said not to.
func TestPluginFailurePolicyReadsAPluginThatNeverDeclaredAsIgnore(t *testing.T) {
	proc := process.NewProcess(plugin.PluginConfig{Name: "never-declared", Internal: true})
	require.Equal(t, rpc.FailureUnspecified, proc.Registration().FailurePolicy,
		"a process that never reached stage 1 must carry no declared policy")
	assert.Equal(t, rpc.FailureIgnore, pluginFailurePolicy(proc))
}

// TestPluginFailurePolicyReadsAnUndeclaredPolicyAsIgnore covers the one function
// that turns a declaration into an outcome, over the four inputs it has to tell
// apart. The tests above prove the outcomes reach the daemon; this one proves
// the resolution itself, including the pairing no daemon-level test can reach
// because it is refused at startup.
//
// VALIDATES: AC-2, AC-8 -- silence resolves to ignore, and a declined respawn
// takes a restart away from a plugin that would have had one.
func TestPluginFailurePolicyReadsAnUndeclaredPolicyAsIgnore(t *testing.T) {
	cases := []struct {
		name     string
		declared rpc.FailurePolicy
		asked    plugin.RespawnRequest
		want     rpc.FailurePolicy
	}{
		{"silence is ignore", rpc.FailureUnspecified, plugin.RespawnUnstated, rpc.FailureIgnore},
		{"silence stays ignore even when a respawn is declined", rpc.FailureUnspecified, plugin.RespawnDeclined, rpc.FailureIgnore},
		{"restart stands when the block says nothing", rpc.FailureRestart, plugin.RespawnUnstated, rpc.FailureRestart},
		{"restart stands when the block asks for one", rpc.FailureRestart, plugin.RespawnAsked, rpc.FailureRestart},
		{"a declined respawn leaves a restarting plugin down", rpc.FailureRestart, plugin.RespawnDeclined, rpc.FailureIgnore},
		{"ignore stands", rpc.FailureIgnore, plugin.RespawnUnstated, rpc.FailureIgnore},
		{"fatal stands", rpc.FailureFatal, plugin.RespawnUnstated, rpc.FailureFatal},
		{"a declined respawn does not soften fatal", rpc.FailureFatal, plugin.RespawnDeclined, rpc.FailureFatal},
		{"unknown typed policy stays unrecognized", rpc.FailurePolicy(255), plugin.RespawnUnstated, rpc.FailurePolicy(255)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proc := newFailurePolicyProcess(t, tc.declared, tc.asked)
			assert.Equal(t, tc.want, pluginFailurePolicy(proc))
		})
	}
}

// TestRefuseRespawnDisagreementRefusesOnlyTheAskedPairings covers the guard's
// whole input space, including the pairings it must let through.
//
// VALIDATES: AC-7 -- only `respawn true` against a plugin that must not be
// restarted is refused.
// PREVENTS: a guard that refuses `respawn false`, which would stop the daemon
// for an ExaBGP configuration that turned respawning off.
func TestRefuseRespawnDisagreementRefusesOnlyTheAskedPairings(t *testing.T) {
	cases := []struct {
		name     string
		asked    plugin.RespawnRequest
		declared rpc.FailurePolicy
		refused  bool
	}{
		{"asked and the plugin restarts", plugin.RespawnAsked, rpc.FailureRestart, false},
		{"asked and the plugin ignores", plugin.RespawnAsked, rpc.FailureIgnore, true},
		{"asked and the plugin is fatal", plugin.RespawnAsked, rpc.FailureFatal, true},
		{"asked and the plugin declared nothing", plugin.RespawnAsked, rpc.FailureUnspecified, true},
		{"unstated against a fatal plugin", plugin.RespawnUnstated, rpc.FailureFatal, false},
		{"declined against a fatal plugin", plugin.RespawnDeclined, rpc.FailureFatal, false},
		{"declined against a restarting plugin", plugin.RespawnDeclined, rpc.FailureRestart, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := refuseRespawnDisagreement("p", tc.asked, tc.declared)
			if !tc.refused {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.ErrorIs(t, err, errRespawnDisagreement)
		})
	}
}

// TestFailurePolicyRestartSerializesWithReloadAndBoundsHandshake verifies that
// restartPluginAfterExit acquires txLock before restartControllers, skips when
// a removal is pending, bounds the replacement handshake via
// boundedRestartHandshake, and releases its restart controller before
// txLock.release so deferred peer-declaration admission/refusal never deadlocks.
//
// VALIDATES: spec-plugin-restart-bounded-and-configuration-true AC-4 (D1, R-1).
// PREVENTS: failure-policy restarts racing config reloads, respawning a plugin
// under pending removal, hanging forever on a wedged replacement, or inverting
// restartControllers -> txLock when peer declarations change on restart.
func TestFailurePolicyRestartSerializesWithReloadAndBoundsHandshake(t *testing.T) {
	t.Run("waits behind txLock", func(t *testing.T) {
		const name = "fp-txlock-wait"
		s := startRestartTarget(t, name, rpc.FailureRestart, nil)
		pm := s.procManager.Load()
		first := pm.Get(keytest.Default(name))
		require.NotNil(t, first)

		require.True(t, s.txLock.tryAcquire(), "txLock must be free before test")
		var wg sync.WaitGroup
		t.Cleanup(wg.Wait)
		errCh := make(chan error, 1)
		wg.Go(func() {
			errCh <- s.restartPluginAfterExit(first)
		})

		assert.Never(t, func() bool { return pm.Get(keytest.Default(name)) != first }, 150*time.Millisecond, 10*time.Millisecond,
			"failure-policy restart replaced the process while txLock was held")

		s.txLock.release()
		err := receiveWithin(t, errCh, restartAnswerBound, "failure-policy restart did not complete after txLock release")
		require.NoError(t, err)
		after := pm.Get(keytest.Default(name))
		require.NotNil(t, after)
		assert.NotSame(t, first, after)
		assert.True(t, after.Running())
		requireTxLockFree(t, s)
	})

	t.Run("skips when removal is pending", func(t *testing.T) {
		const name = "fp-removal-pending"
		s := startRestartTarget(t, name, rpc.FailureRestart, nil)
		pm := s.procManager.Load()
		first := pm.Get(keytest.Default(name))
		require.NotNil(t, first)

		require.True(t, s.txLock.tryAcquire(), "txLock must be free before test")
		s.removalMu.Lock()
		if s.removals == nil {
			s.removals = make(map[*process.Process]*pluginRemoval)
		}
		s.removals[first] = &pluginRemoval{done: make(chan struct{}), recovering: true}
		s.removalMu.Unlock()
		t.Cleanup(func() {
			s.removalMu.Lock()
			delete(s.removals, first)
			s.removalMu.Unlock()
		})

		var wg sync.WaitGroup
		t.Cleanup(wg.Wait)
		errCh := make(chan error, 1)
		wg.Go(func() {
			errCh <- s.restartPluginAfterExit(first)
		})

		s.txLock.release()
		err := receiveWithin(t, errCh, restartAnswerBound, "failure-policy restart did not return for pending removal")
		require.NoError(t, err)
		assert.Same(t, first, pm.Get(keytest.Default(name)), "failure-policy restart replaced a process with a pending removal")
		requireTxLockFree(t, s)
	})

	t.Run("bounds replacement handshake", func(t *testing.T) {
		const name = "fp-bounded-handshake"
		const stage = 100 * time.Millisecond
		var wg sync.WaitGroup
		t.Cleanup(wg.Wait)

		hold := make(chan struct{})
		var holdOnce sync.Once
		releaseReplacement := func() { holdOnce.Do(func() { close(hold) }) }
		var starts atomic.Int32
		s := startRestartTargetConfig(t,
			plugin.PluginConfig{Name: name, Internal: true, Encoder: plugin.EncodingJSON, StageTimeout: stage},
			func(*sdk.Plugin) *sdk.Registration {
				if starts.Add(1) > 1 {
					<-hold
				}
				return &sdk.Registration{FailurePolicy: rpc.FailureRestart}
			})
		t.Cleanup(releaseReplacement)
		pm := s.procManager.Load()
		first := pm.Get(keytest.Default(name))
		require.NotNil(t, first)

		errCh := make(chan error, 1)
		wg.Go(func() {
			errCh <- s.restartPluginAfterExit(first)
		})

		err := receiveWithin(t, errCh, restartAnswerBound, "failure-policy restart hung on silent replacement")
		require.ErrorIs(t, err, errRestartHandshakeLate)
		requireTxLockFree(t, s)
		stop, down := pm.StopOf(keytest.Default(name))
		require.True(t, down, "failed bounded failure-policy restart must record stopped")
		assert.Equal(t, process.StopRestartFailed, stop.Cause)
		assert.Nil(t, pm.Get(keytest.Default(name)), "rolled-back replacement must not remain in process manager")
	})

	t.Run("deferred peer declaration admission and refusal do not deadlock", func(t *testing.T) {
		cases := []struct {
			name        string
			listenerErr error
		}{
			{"admitted", nil},
			{"refused", errors.New("peer declaration rebuild refused")},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				pluginName := "fp-peer-decl-" + tc.name
				s := startRestartTarget(t, pluginName, rpc.FailureRestart, nil)
				pm := s.procManager.Load()
				first := pm.Get(keytest.Default(pluginName))
				require.NotNil(t, first)
				first.Registration().FilterInsertions = []rpc.FilterInsertion{thirdPartyInsertion}

				var calls atomic.Int64
				registry.SetPeerDeclarationsChanged(func() error {
					calls.Add(1)
					return tc.listenerErr
				})
				t.Cleanup(func() { registry.SetPeerDeclarationsChanged(nil) })

				var wg sync.WaitGroup
				t.Cleanup(wg.Wait)
				errCh := make(chan error, 1)
				wg.Go(func() {
					errCh <- s.restartPluginAfterExit(first)
				})

				err := receiveWithin(t, errCh, restartAnswerBound, "failure-policy restart deadlocked during deferred peer declaration release")
				require.NoError(t, err)
				assert.Equal(t, int64(1), calls.Load(), "deferred peer declaration listener must run once at txLock release")
				requireTxLockFree(t, s)

				if tc.listenerErr == nil {
					after := pm.Get(keytest.Default(pluginName))
					require.NotNil(t, after)
					assert.NotSame(t, first, after)
					assert.True(t, after.Running())
					require.NoError(t, after.RequirePeerDeclarations())
					require.NoError(t, after.RequireRuntimeRestoration())
					return
				}
				assert.Nil(t, pm.Get(keytest.Default(pluginName)), "refused peer declaration replacement must be rolled back")
				stop, down := pm.StopOf(keytest.Default(pluginName))
				require.True(t, down, "refused peer declaration replacement must be recorded stopped")
				assert.Equal(t, process.StopRestartFailed, stop.Cause)
				assert.Contains(t, stop.Detail, tc.listenerErr.Error())
			})
		}
	})
}

// TestSuperviseStaleProcessDoesNotClearStopped verifies that superviseProcess
// does not clear a newer stop record when invoked for a process that no longer
// holds the manager's live slot for its name.
//
// VALIDATES: spec-plugin-restart-bounded-and-configuration-true AC-9 defense in
// depth -- superviseProcess clears the stop record only when pm.Get(key) == proc.
// PREVENTS: a delayed Step (d) supervisor for a superseded generation wiping out
// a replacement's or failure's doctor-plugin-stopped record.
func TestSuperviseStaleProcessDoesNotClearStopped(t *testing.T) {
	const name = "stale-supervise-stop"
	const failureDetail = "newer restart failure must survive stale supervisor"

	s := startRestartTarget(t, name, rpc.FailureUnspecified, nil)
	pm := s.procManager.Load()
	old := pm.Get(keytest.Default(name))
	require.NotNil(t, old)

	// Remove old from the live slot BEFORE stopping it so its original
	// supervisor's applyFailurePolicy observes pm.Get(key) != old and
	// cannot race RecordStop below.
	if err := pm.Remove(keytest.Default(name)); err != nil {
		t.Error(err)
	}
	old.Stop()
	cleanupCtx, cancel := context.WithTimeout(t.Context(), failureWait)
	defer cancel()
	require.NoError(t, old.WaitRuntimeCleanupContext(cleanupCtx))
	if err := pm.RecordStop(keytest.Default(name), process.PluginStop{Cause: process.StopRestartFailed, Detail: failureDetail}); err != nil {
		t.Error(err)
	}

	// Running superviseProcess for old after it lost the slot must leave the
	// newer stop record untouched.
	s.superviseProcess(old)

	stop, down := pm.StopOf(keytest.Default(name))
	require.True(t, down, "stale superviseProcess erased the stop record")
	assert.Equal(t, process.StopRestartFailed, stop.Cause)
	assert.Equal(t, failureDetail, stop.Detail)
}

type retireTestPluginSpec struct {
	name        string
	commandName string
	aliasName   string
	filterName  string
	familyName  string
	familySAFI  uint8
	peerAddr    string
	policy      rpc.FailurePolicy
	crashGen    int64 // 0 means crash generation 1 when crash closes; >0 crashes that specific generation
}

// registerRetireTestPlugin registers an internal plugin declaring a command
// with an answer shape, a pipe alias, a pipe filter operation, a runtime
// family, and a non-OPEN-policy per-peer capability so retire tests verify
// every name-keyed release flows through releasePluginRegistrations.
func registerRetireTestPlugin(t *testing.T, spec retireTestPluginSpec, crash <-chan struct{}) *atomic.Int64 {
	t.Helper()
	t.Cleanup(func() {
		command.UnregisterPluginAliases(spec.name)
		command.UnregisterPluginPipeFilters(spec.name)
		command.UnregisterPluginShapes(spec.name)
		if spec.familyName != "" {
			family.UnregisterFamilyBatch([]family.FamilyRegistration{{
				AFI:      family.AFIIPv4,
				SAFI:     family.SAFI(spec.familySAFI),
				AFIName:  "ipv4",
				SAFIName: spec.familyName[len("ipv4/"):],
			}})
		}
	})

	starts := &atomic.Int64{}
	crashTarget := spec.crashGen
	if crashTarget == 0 {
		crashTarget = 1
	}

	require.NoError(t, registry.Register(registry.Registration{
		Name:        spec.name,
		Description: "retire-lifecycle test plugin",
		RunEngine: func(conn net.Conn) int {
			gen := starts.Add(1)
			p := sdk.NewWithConn(spec.name, conn)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if crash != nil && gen == crashTarget {
				go crashOnSignal(crash, cancel)
			}
			if spec.peerAddr != "" {
				p.DeclareCapabilitiesFrom(func([]sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
					return sdk.CapabilityDeclaration{Capabilities: []sdk.CapabilityDecl{{
						Code:     openPolicyGRCode,
						Encoding: sdk.CapEncodingHex,
						Payload:  "0078",
						Peers:    []string{spec.peerAddr},
					}}}, nil
				})
			}
			reg := &sdk.Registration{
				FailurePolicy: spec.policy,
				Commands: []sdk.CommandDecl{{
					Name:          spec.commandName,
					Shape:         "tab",
					Columns:       []string{"item"},
					AddressFields: []string{"item"},
				}},
			}
			if spec.aliasName != "" {
				reg.Pipes = append(reg.Pipes, sdk.PipeDecl{
					Command:     spec.commandName,
					Name:        spec.aliasName,
					Description: "retire test alias",
					Expansion:   "select item",
				})
			}
			if spec.filterName != "" {
				reg.Pipes = append(reg.Pipes, sdk.PipeDecl{
					Command:     spec.commandName,
					Name:        spec.filterName,
					Description: "retire test filter",
					Argument:    "none",
				})
			}
			if spec.familyName != "" {
				reg.Families = []sdk.FamilyDecl{{
					Name: spec.familyName,
					Mode: "both",
					AFI:  uint16(family.AFIIPv4),
					SAFI: spec.familySAFI,
				}}
			}
			if err := p.Run(ctx, reg); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	return starts
}

func pluginLoadedMark(s *Server, name string) bool {
	s.loadedPluginsMu.Lock()
	defer s.loadedPluginsMu.Unlock()
	return s.loadedPlugins[keytest.Default(name)]
}

func stoppedWarningActive(name string) bool {
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == diagnostic.CodeDoctorPluginStopped && warnings[i].Subject == name {
			return true
		}
	}
	return false
}

// TestIgnoredExitRetiresGeneration verifies that when a plugin declaring
// failure-policy ignore exits outside shutdown, its runtime cleanup finishes
// before release, its slot and loaded mark clear, every name-keyed registration
// (registry row, command, families, pipe aliases, pipe filters, answer shapes,
// non-OPEN capabilities) is released, the crash event stays listed in the
// report ring, and a later restart succeeds cleanly with no dead slot to stop.
//
// VALIDATES: AC-1, AC-4, A-1, A-9 -- full retire on an ignore exit in the
// shared release order, preserving historical crash reports.
// PREVENTS: a dead ignore-policy plugin keeping its slot, commands, families,
// aliases, shapes, and loaded mark after exit, or erasing its crash report.
func TestIgnoredExitRetiresGeneration(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	keepCleanupHooks(t)

	spec := retireTestPluginSpec{
		name:        "retire-ignore-gen",
		commandName: "show retire ignore gen",
		aliasName:   "retire-alias",
		filterName:  "retire-filter",
		familyName:  "ipv4/retire-ignore-211",
		familySAFI:  211,
		peerAddr:    "10.10.1.1",
		policy:      rpc.FailureIgnore,
	}
	crash := make(chan struct{})
	starts := registerRetireTestPlugin(t, spec, crash)

	s, _ := newLifecycleStartupServer(t)

	// Record A-1 order: cleanup hook runs inside cleanupProcess before
	// applyFailurePolicy releases name-keyed registrations.
	var cleanupRan atomic.Bool
	var registryPresentDuringCleanup atomic.Bool
	RegisterPluginCleanup(func(key instancekey.Key) {
		if key != keytest.Default(spec.name) {
			return
		}
		if cleanupRan.CompareAndSwap(false, true) {
			registryPresentDuringCleanup.Store(s.registry.LookupRegistration(spec.name) != nil)
		}
	})

	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: spec.name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)
	require.NotNil(t, pm.Get(keytest.Default(spec.name)))
	require.NotNil(t, s.registry.LookupRegistration(spec.name))
	require.NotNil(t, s.dispatcher.Registry().Lookup(spec.commandName))
	require.NotEmpty(t, command.AliasesForCommand(spec.commandName))
	require.NotEmpty(t, command.PipeFiltersForCommand(spec.commandName))
	_, shapeDeclared := command.ShapeForCommand(spec.commandName)
	require.True(t, shapeDeclared)
	_, familyPresent := family.LookupFamily(spec.familyName)
	require.True(t, familyPresent)
	require.NotEmpty(t, s.GetPluginCapabilitiesForSelectors(spec.peerAddr))
	require.True(t, s.isPluginLoaded(keytest.Default(spec.name)))
	require.True(t, pluginLoadedMark(s, spec.name))

	close(crash)

	require.Eventually(t, func() bool {
		_, down := pm.StopOf(keytest.Default(spec.name))
		return pm.Get(keytest.Default(spec.name)) == nil && down
	}, failureWait, 10*time.Millisecond, "ignore exit did not retire generation and record stopped")

	assert.True(t, cleanupRan.Load(), "A-1: runtime cleanup hook must run on generation end")
	assert.True(t, registryPresentDuringCleanup.Load(), "A-1: cleanup hook must complete before release removes registry row")

	assert.Nil(t, pm.Get(keytest.Default(spec.name)), "AC-4: manager slot must be empty after retire")
	assert.Contains(t, pm.ConfiguredKeys(), keytest.Default(spec.name), "AC-4: plugin must remain configured")
	assert.False(t, s.isPluginLoaded(keytest.Default(spec.name)), "AC-4: loaded state must be clear after retire")
	assert.False(t, pluginLoadedMark(s, spec.name), "AC-4: loadedPlugins map entry must be clear after retire")

	assert.Nil(t, s.registry.LookupRegistration(spec.name), "AC-1: registry row must be released")
	assert.Empty(t, s.registry.LookupCommand(spec.commandName), "AC-1: registry command index must be cleared")
	assert.Nil(t, s.dispatcher.Registry().Lookup(spec.commandName), "AC-1: command must answer as unknown")
	assert.Empty(t, command.AliasesForCommand(spec.commandName), "AC-1: pipe aliases must be released")
	assert.Empty(t, command.PipeFiltersForCommand(spec.commandName), "AC-1: pipe filters must be released")
	_, shapeDeclared = command.ShapeForCommand(spec.commandName)
	assert.False(t, shapeDeclared, "AC-1: answer shapes must be released")
	_, familyPresent = family.LookupFamily(spec.familyName)
	assert.False(t, familyPresent, "AC-1: runtime families must be released")
	assert.Empty(t, s.GetPluginCapabilitiesForSelectors(spec.peerAddr), "AC-1: non-OPEN capabilities must be released")
	assert.True(t, crashReported(spec.name), "A-9: doctor-plugin-crashed event must survive retirement in report ring")
	assert.Equal(t, int64(1), starts.Load())

	// AC-4: restarting the retired plugin starts a fresh generation with no
	// dead process left to stop first.
	require.NoError(t, s.txLock.acquire(t.Context()))
	replacement, err := s.restartPluginReplacement(keytest.Default(spec.name))
	s.txLock.release()
	require.NoError(t, err)
	require.NotNil(t, replacement)
	assert.Equal(t, int64(2), starts.Load())
	assert.Same(t, replacement, pm.Get(keytest.Default(spec.name)))
	assert.NotNil(t, s.dispatcher.Registry().Lookup(spec.commandName))
}

// TestRetireRecordsStopAfterSlotRemoval verifies that retiring an ended
// generation writes its stop record AFTER removing the slot, so Remove
// does not wipe the stop record or its doctor-plugin-stopped report-bus warning.
//
// VALIDATES: AC-4 -- stop record (cause, policy, exit status) and report-bus
// warning stand after slot removal.
// PREVENTS: calling RecordStop before Remove, which silently clears
// pm.stopped[name] and the doctor-plugin-stopped bus warning.
func TestRetireRecordsStopAfterSlotRemoval(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "retire-record-after-remove"
	const cmdName = "show retire record after remove"
	crash := make(chan struct{})
	registerCrashingPlugin(t, name, cmdName, rpc.FailureIgnore, crash)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)
	require.NotNil(t, pm.Get(keytest.Default(name)))

	close(crash)

	require.Eventually(t, func() bool {
		_, down := pm.StopOf(keytest.Default(name))
		return pm.Get(keytest.Default(name)) == nil && down
	}, failureWait, 10*time.Millisecond, "retired plugin must have empty slot and standing stop record")

	stop, down := pm.StopOf(keytest.Default(name))
	require.True(t, down, "stop record must stand after slot removal")
	assert.Equal(t, process.StopPolicyExit, stop.Cause)
	assert.Equal(t, rpc.FailureIgnore.String(), stop.Policy)
	assert.NotEqual(t, process.ProcessExit{}, stop.ExitStatus, "exit status must be recorded")
	assert.True(t, stoppedWarningActive(name), "doctor-plugin-stopped report-bus warning must stand after slot removal")
}

// TestRefusedRestartAfterExitRetiresGeneration verifies that when a plugin
// declaring failure-policy restart exits and its post-exit restart is refused
// before Restart stops anything (respawn limit exceeded or already disabled),
// the ended generation is retired via the shared path and its StopRespawnLimit
// record and bus warning survive slot removal.
//
// VALIDATES: AC-1, AC-4 -- pre-spawn refused post-exit restart retires the
// ended generation and preserves StopRespawnLimit after Remove.
// PREVENTS: a crash-looping plugin that hits the respawn limit leaving its
// dead process, commands, families, aliases, shapes, and loaded mark published,
// or Remove wiping out StopRespawnLimit.
func TestRefusedRestartAfterExitRetiresGeneration(t *testing.T) {
	t.Run("respawn limit exceeded", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })

		spec := retireTestPluginSpec{
			name:        "retire-respawn-limit",
			commandName: "show retire respawn limit",
			aliasName:   "limit-alias",
			filterName:  "limit-filter",
			familyName:  "ipv4/retire-limit-212",
			familySAFI:  212,
			peerAddr:    "10.10.2.1",
			policy:      rpc.FailureRestart,
			crashGen:    int64(process.RespawnLimit + 1),
		}
		crash := make(chan struct{})
		starts := registerRetireTestPlugin(t, spec, crash)

		s, _ := newLifecycleStartupServer(t)
		require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
			{Name: spec.name, Internal: true, Encoder: plugin.EncodingJSON},
		}))
		pm := s.procManager.Load()
		require.NotNil(t, pm)

		// Exhaust RespawnLimit restarts so the next exit hits ErrRespawnLimitExceeded.
		for range process.RespawnLimit {
			require.NoError(t, s.txLock.acquire(t.Context()))
			err := s.restartPlugin(keytest.Default(spec.name))
			s.txLock.release()
			require.NoError(t, err)
		}
		require.Equal(t, int64(process.RespawnLimit+1), starts.Load())
		require.False(t, pm.IsDisabled(keytest.Default(spec.name)))

		// Generation 6 exits -> Restart refuses with ErrRespawnLimitExceeded
		// -> retireRefusedExit retires generation 6 and keeps StopRespawnLimit.
		close(crash)

		require.Eventually(t, func() bool {
			stop, down := pm.StopOf(keytest.Default(spec.name))
			return pm.Get(keytest.Default(spec.name)) == nil && down && stop.Cause == process.StopRespawnLimit
		}, failureWait, 10*time.Millisecond, "refused post-exit restart must retire slot and preserve StopRespawnLimit")

		assert.True(t, pm.IsDisabled(keytest.Default(spec.name)), "respawn-limit disable must stay set")
		assert.Contains(t, pm.ConfiguredKeys(), keytest.Default(spec.name), "plugin must remain configured")
		assert.False(t, s.isPluginLoaded(keytest.Default(spec.name)), "loaded state must be clear after retire")
		assert.False(t, pluginLoadedMark(s, spec.name), "loadedPlugins map entry must be clear after retire")
		assert.Nil(t, s.registry.LookupRegistration(spec.name))
		assert.Nil(t, s.dispatcher.Registry().Lookup(spec.commandName))
		assert.Empty(t, command.AliasesForCommand(spec.commandName))
		assert.Empty(t, command.PipeFiltersForCommand(spec.commandName))
		_, shapeDeclared := command.ShapeForCommand(spec.commandName)
		assert.False(t, shapeDeclared)
		_, familyPresent := family.LookupFamily(spec.familyName)
		assert.False(t, familyPresent)
		assert.Empty(t, s.GetPluginCapabilitiesForSelectors(spec.peerAddr))

		stop, down := pm.StopOf(keytest.Default(spec.name))
		require.True(t, down)
		assert.Equal(t, process.StopRespawnLimit, stop.Cause)
		assert.Contains(t, stop.Detail, "per-window limit")
		assert.NotEqual(t, process.ProcessExit{}, stop.ExitStatus)
		assert.True(t, stoppedWarningActive(spec.name), "doctor-plugin-stopped warning must stand")
		assert.True(t, crashReported(spec.name), "crash event must stay in report ring")
	})

	t.Run("already disabled", func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })

		spec := retireTestPluginSpec{
			name:        "retire-already-disabled",
			commandName: "show retire already disabled",
			aliasName:   "disabled-alias",
			familyName:  "ipv4/retire-disabled-213",
			familySAFI:  213,
			policy:      rpc.FailureRestart,
			crashGen:    int64(process.RespawnLimit + 1),
		}
		crash := make(chan struct{})
		registerRetireTestPlugin(t, spec, crash)

		s, _ := newLifecycleStartupServer(t)
		require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
			{Name: spec.name, Internal: true, Encoder: plugin.EncodingJSON},
		}))
		pm := s.procManager.Load()
		require.NotNil(t, pm)

		for range process.RespawnLimit {
			require.NoError(t, s.txLock.acquire(t.Context()))
			err := s.restartPlugin(keytest.Default(spec.name))
			s.txLock.release()
			require.NoError(t, err)
		}
		// Trigger one refused restart while generation 6 still runs, disabling
		// the plugin while keeping generation 6 live in the slot.
		require.NoError(t, s.txLock.acquire(t.Context()))
		refuseErr := s.restartPlugin(keytest.Default(spec.name))
		s.txLock.release()
		require.ErrorIs(t, refuseErr, process.ErrRespawnLimitExceeded)
		require.True(t, pm.IsDisabled(keytest.Default(spec.name)))
		require.NotNil(t, pm.Get(keytest.Default(spec.name)))

		// Now generation 6 exits -> Restart returns ErrProcessDisabled ->
		// retireRefusedExit retires generation 6 and keeps StopRespawnLimit.
		close(crash)

		require.Eventually(t, func() bool {
			stop, down := pm.StopOf(keytest.Default(spec.name))
			return pm.Get(keytest.Default(spec.name)) == nil && down && stop.Cause == process.StopRespawnLimit
		}, failureWait, 10*time.Millisecond, "exit of an already-disabled plugin must retire its slot and keep StopRespawnLimit")

		assert.False(t, s.isPluginLoaded(keytest.Default(spec.name)))
		assert.Nil(t, s.registry.LookupRegistration(spec.name))
		assert.Nil(t, s.dispatcher.Registry().Lookup(spec.commandName))
		assert.Empty(t, command.AliasesForCommand(spec.commandName))
		_, familyPresent := family.LookupFamily(spec.familyName)
		assert.False(t, familyPresent)
		assert.True(t, stoppedWarningActive(spec.name))
	})
}

// TestRetireLeavesReplacementSlot verifies that pointer comparison in
// retireEndedGeneration and applyFailurePolicy never removes a successor
// already holding the manager slot, never strips its registrations or loaded
// mark, and never records it stopped.
//
// VALIDATES: AC-4 survivor -- pointer comparison protects a replacement
// generation already occupying the plugin's slot.
// PREVENTS: a delayed retire of an older generation removing the live
// successor from pm.processes or releasing its name-keyed registrations.
func TestRetireLeavesReplacementSlot(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	spec := retireTestPluginSpec{
		name:        "retire-keeps-successor",
		commandName: "show retire keeps successor",
		aliasName:   "successor-alias",
		familyName:  "ipv4/retire-successor-214",
		familySAFI:  214,
		policy:      rpc.FailureIgnore,
	}
	registerRetireTestPlugin(t, spec, nil)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: spec.name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)
	first := pm.Get(keytest.Default(spec.name))
	require.NotNil(t, first)

	// Restart into generation 2 so first is superseded in pm.
	require.NoError(t, s.txLock.acquire(t.Context()))
	second, err := s.restartPluginReplacement(keytest.Default(spec.name))
	s.txLock.release()
	require.NoError(t, err)
	require.NotNil(t, second)
	require.NotSame(t, first, second)
	require.Same(t, second, pm.Get(keytest.Default(spec.name)))

	// Both retireEndedGeneration and applyFailurePolicy for the stale generation
	// must leave generation 2 completely untouched.
	s.retireEndedGeneration(first, process.PluginStop{Cause: process.StopPolicyExit, Policy: rpc.FailureIgnore.String()})
	s.applyFailurePolicy(first)

	assert.Same(t, second, pm.Get(keytest.Default(spec.name)), "retire of stale generation must leave replacement in slot")
	assert.True(t, second.Running(), "replacement must stay running")
	assert.NotNil(t, s.registry.LookupRegistration(spec.name), "replacement registry row must stay")
	assert.NotNil(t, s.dispatcher.Registry().Lookup(spec.commandName), "replacement command must stay")
	assert.NotEmpty(t, command.AliasesForCommand(spec.commandName), "replacement pipe alias must stay")
	_, shapeDeclared := command.ShapeForCommand(spec.commandName)
	assert.True(t, shapeDeclared, "replacement answer shape must stay")
	_, familyPresent := family.LookupFamily(spec.familyName)
	assert.True(t, familyPresent, "replacement family must stay")
	assert.True(t, s.isPluginLoaded(keytest.Default(spec.name)), "replacement must remain marked loaded")
	assert.True(t, pluginLoadedMark(s, spec.name), "replacement loadedPlugins entry must stay")
	_, down := pm.StopOf(keytest.Default(spec.name))
	assert.False(t, down, "retire of stale generation must not record the live replacement stopped")
}

// TestRestartOfRetiredPluginMarksItLoaded verifies A-6: retiring an ended
// generation clears its loaded mark, and restarting that plugin restores both
// isPluginLoaded and the server's loadedPlugins map entry once the replacement
// reaches StageRunning.
//
// VALIDATES: A-6 -- restartHandshake restores markPluginConfigLoaded when a
// retired plugin comes back to StageRunning.
// PREVENTS: a restarted plugin appearing unloaded to dependency checks,
// auto-load selection, claim resolution, or cycle detection.
func TestRestartOfRetiredPluginMarksItLoaded(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	const name = "retire-loaded-mark"
	const cmdName = "show retire loaded mark"
	crash := make(chan struct{})
	registerCrashingPlugin(t, name, cmdName, rpc.FailureIgnore, crash)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)
	require.True(t, s.isPluginLoaded(keytest.Default(name)))
	require.True(t, pluginLoadedMark(s, name))

	close(crash)
	require.Eventually(t, func() bool {
		return pm.Get(keytest.Default(name)) == nil && !s.isPluginLoaded(keytest.Default(name))
	}, failureWait, 10*time.Millisecond, "retire must clear the plugin's loaded mark")
	assert.False(t, pluginLoadedMark(s, name), "loadedPlugins map entry must be cleared by retire")

	require.NoError(t, s.txLock.acquire(t.Context()))
	replacement, err := s.restartPluginReplacement(keytest.Default(name))
	s.txLock.release()
	require.NoError(t, err)
	require.NotNil(t, replacement)
	require.Equal(t, plugin.StageRunning, replacement.Stage())

	assert.True(t, s.isPluginLoaded(keytest.Default(name)), "restarted plugin must report loaded")
	assert.True(t, pluginLoadedMark(s, name), "A-6: restartHandshake must restore loadedPlugins map entry")
}

// TestExitAfterStopBeganRetiresNothing verifies AC-2: once SignalShutdownRequested
// has been called (while the server context is still live during the config
// fence and drain), an exiting ignore-policy plugin still raises its crash
// report, and skips all retirement so its slot, name-keyed registrations,
// capabilities, and loaded mark stay intact until teardown.
//
// VALIDATES: AC-2 -- stopUnderWay suppresses retire while s.ctx is still live,
// preserving the crash report and leaving closing-session state untouched.
// PREVENTS: retiring families or capabilities during the config fence or stop
// drain, which could alter what closing BGP sessions send.
func TestExitAfterStopBeganRetiresNothing(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	spec := retireTestPluginSpec{
		name:        "retire-after-stop-signal",
		commandName: "show retire after stop signal",
		aliasName:   "stop-alias",
		filterName:  "stop-filter",
		familyName:  "ipv4/retire-stop-215",
		familySAFI:  215,
		peerAddr:    "10.10.5.1",
		policy:      rpc.FailureIgnore,
	}
	crash := make(chan struct{})
	registerRetireTestPlugin(t, spec, crash)

	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{
		{Name: spec.name, Internal: true, Encoder: plugin.EncodingJSON},
	}))
	pm := s.procManager.Load()
	require.NotNil(t, pm)
	first := pm.Get(keytest.Default(spec.name))
	require.NotNil(t, first)

	// Signal stop without canceling s.ctx or setting s.stopping: this is the
	// exact config-fence / stop-drain window AC-2 guards.
	s.SignalShutdownRequested()
	require.True(t, s.stopUnderWay())
	require.NoError(t, s.ctx.Err(), "server context must still be live in the fence/drain window")
	require.False(t, s.stopping.Load(), "full teardown must not have started yet")

	close(crash)

	// Wait for applyFailurePolicy to handle the exit and raise the crash report.
	require.Eventually(t, func() bool { return crashReported(spec.name) }, failureWait, 10*time.Millisecond,
		"AC-2: crash report must still be raised when a plugin exits after stop began")

	assert.Never(t, func() bool {
		return pm.Get(keytest.Default(spec.name)) != first
	}, failureSettle, 50*time.Millisecond, "AC-2: slot must stay intact after stop began")

	assert.Same(t, first, pm.Get(keytest.Default(spec.name)), "AC-2: slot must keep the exited process until teardown")
	assert.NotNil(t, s.registry.LookupRegistration(spec.name), "AC-2: registry row must stay until teardown")
	assert.NotEmpty(t, command.AliasesForCommand(spec.commandName), "AC-2: pipe aliases must stay until teardown")
	assert.NotEmpty(t, command.PipeFiltersForCommand(spec.commandName), "AC-2: pipe filters must stay until teardown")
	_, shapeDeclared := command.ShapeForCommand(spec.commandName)
	assert.True(t, shapeDeclared, "AC-2: answer shapes must stay until teardown")
	_, familyPresent := family.LookupFamily(spec.familyName)
	assert.True(t, familyPresent, "AC-2: families must stay until teardown")
	assert.NotEmpty(t, s.GetPluginCapabilitiesForSelectors(spec.peerAddr), "AC-2: capabilities must stay until teardown")
	assert.True(t, s.isPluginLoaded(keytest.Default(spec.name)), "AC-2: loaded state must stay until teardown")
	assert.True(t, pluginLoadedMark(s, spec.name), "AC-2: loadedPlugins map entry must stay until teardown")
	_, down := pm.StopOf(keytest.Default(spec.name))
	assert.False(t, down, "AC-2: stop record must not be written after stop began")
	assert.Nil(t, s.StopFailure(), "AC-2: daemon exit must stay clean (0)")
}
