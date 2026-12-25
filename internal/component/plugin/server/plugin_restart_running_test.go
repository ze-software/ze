package server

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// startRestartTarget starts one internal plugin through the real startup
// phase and answers the server. The test's cleanups restore the registry and
// wait for every goroutine the server started, after its teardown.
func startRestartTarget(t *testing.T, name string, policy rpc.FailurePolicy, onEvent sdk.EventHandler) *Server {
	t.Helper()
	return startRestartTargetWith(t, name, func(p *sdk.Plugin) *sdk.Registration {
		if onEvent != nil {
			p.OnEvent(onEvent)
		}
		return &sdk.Registration{FailurePolicy: policy}
	})
}

// startRestartTargetWith is startRestartTarget for a plugin whose callbacks
// and registration setup gives it: setup runs once per process the plugin
// starts, the restart's replacement included.
func startRestartTargetWith(t *testing.T, name string, setup func(p *sdk.Plugin) *sdk.Registration) *Server {
	t.Helper()
	return startRestartTargetConfig(t, plugin.PluginConfig{Name: name, Internal: true, Encoder: plugin.EncodingJSON}, setup)
}

// startRestartTargetConfig is startRestartTargetWith for the plugin config
// cfg, which names the plugin and keeps it internal; a restart's respawn
// starts the replacement from the same config.
func startRestartTargetConfig(t *testing.T, cfg plugin.PluginConfig, setup func(p *sdk.Plugin) *sdk.Registration) *Server {
	t.Helper()
	name := cfg.Name
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })

	err := registry.Register(registry.Registration{
		Name:        name,
		Description: "restart of a running plugin",
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(name, conn)
			if err := p.Run(context.Background(), setup(p)); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// Registered before the server's own cleanup, so it runs after it.
	var s *Server
	t.Cleanup(func() {
		if s != nil {
			s.stopParticipantFilterPushWorker()
			s.wg.Wait()
		}
	})
	s, _ = newLifecycleStartupServer(t)
	if err := s.runPluginPhase([]plugin.PluginConfig{cfg}); err != nil {
		t.Fatalf("startup: %v", err)
	}
	s.signalStartupComplete()
	if proc := s.procManager.Load().Get(keytest.Default(name)); proc == nil || !proc.Running() {
		t.Fatalf("plugin %s is not running after startup", name)
	}
	return s
}

// restartByCommand runs `request plugin restart <name>` through its handler.
func restartByCommand(t *testing.T, ctx *CommandContext, args command.ValidatedArgs) *plugin.Response {
	t.Helper()
	resp, err := handlePluginRestart(ctx, args)
	if err != nil {
		t.Fatalf("handlePluginRestart: %v", err)
	}
	return resp
}

// TestRestartCommandReplacesARunningPlugin restarts a running plugin by the
// operator command.
//
// VALIDATES: the command accepts a running plugin, replaces its process and
// says it stopped a running one.
// PREVENTS: every doctor row naming `ze request plugin restart` for a running
// plugin naming a command the daemon refused.
func TestRestartCommandReplacesARunningPlugin(t *testing.T) {
	const name = "restart-running"
	s := startRestartTarget(t, name, rpc.FailureUnspecified, nil)
	before := s.procManager.Load().Get(keytest.Default(name))

	resp := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args("name", name))
	if resp.Status != plugin.StatusDone {
		t.Fatalf("the restart of a running plugin was refused: %+v", resp)
	}
	if after := s.procManager.Load().Get(keytest.Default(name)); after == nil || after == before {
		t.Fatalf("the process was not replaced: %p, was %p", after, before)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok || data[fieldRestartWasRunning] != true {
		t.Fatalf("the answer does not say a running plugin was stopped: %+v", resp.Data)
	}
}

// TestRestartCommandClearsDoctorRecords sets one doctor record on a running
// plugin per subtest and runs the command each row names as its fix.
//
// VALIDATES: after the command the plugin's doctor state holds none of the
// AC-22, AC-17, AC-14, AC-21 (registration) and AC-18 (projection) records.
// PREVENTS: a doctor row whose fix leaves the row in place.
func TestRestartCommandClearsDoctorRecords(t *testing.T) {
	failingEvents := func(string) error { return errors.New("projection broke") }
	cases := []struct {
		name    string
		onEvent sdk.EventHandler
		set     func(t *testing.T, name string, proc *process.Process)
		cleared func(state *PluginDoctorState) bool
	}{
		{
			name: "AC-22 config unapplied",
			set: func(_ *testing.T, _ string, proc *process.Process) {
				proc.RecordConfigCommit("tx-missed", errors.New("config-committed timed out"))
			},
			cleared: func(state *PluginDoctorState) bool { return state.Records.ConfigCommit.Error == "" },
		},
		{
			name: "AC-17 post-startup undelivered",
			set: func(_ *testing.T, _ string, proc *process.Process) {
				proc.SetPostStartupForTest(process.PostStartupUndelivered, errors.New("connection closed"))
			},
			cleared: func(state *PluginDoctorState) bool {
				return state.Records.PostStartup != process.PostStartupUndelivered
			},
		},
		{
			name: "AC-14 subscription dropped",
			set: func(_ *testing.T, _ string, proc *process.Process) {
				proc.RecordSubscriptionDrop(process.SubscriptionDrop{
					Cause: process.SubscriptionDropUnknownNamespace, Namespace: "no-such-namespace",
				})
			},
			cleared: func(state *PluginDoctorState) bool { return len(state.Records.SubscriptionDrops) == 0 },
		},
		{
			name: "AC-21 enricher registration",
			set: func(_ *testing.T, name string, _ *process.Process) {
				recordEnricherFailure(name, EnricherFailure{
					Command: "show restart-enricher", Key: "extra", Registration: true, Error: "duplicate key",
				})
			},
			cleared: func(state *PluginDoctorState) bool { return len(state.Enrichers) == 0 },
		},
		{
			name:    "AC-18 projection error",
			onEvent: failingEvents,
			set: func(t *testing.T, _ string, proc *process.Process) {
				t.Helper()
				result := make(chan process.EventResult, 1)
				if !proc.Deliver(process.EventDelivery{Output: `{"type":"restart-probe"}`, Result: result}) {
					t.Fatal("the running process refused the delivery")
				}
				select {
				case res := <-result:
					if res.Err == nil {
						t.Fatal("the plugin applied the event, so no projection error exists to clear")
					}
				case <-time.After(10 * time.Second):
					t.Fatal("the delivery was never answered")
				}
			},
			cleared: func(state *PluginDoctorState) bool { return state.Records.ProjectionError == "" },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const name = "restart-records"
			t.Cleanup(func() { forgetEnricherFailures(name) })
			s := startRestartTarget(t, name, rpc.FailureUnspecified, tc.onEvent)
			tc.set(t, name, s.procManager.Load().Get(keytest.Default(name)))
			if state := s.pluginStateOf(keytest.Default(name), true); tc.cleared(&state) {
				t.Fatalf("the record is not in the doctor state before the restart: %+v", state)
			}

			resp := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args("name", name))
			if resp.Status != plugin.StatusDone {
				t.Fatalf("restart refused: %+v", resp)
			}
			if state := s.pluginStateOf(keytest.Default(name), true); !tc.cleared(&state) {
				t.Fatalf("the restart left the record in the doctor state: %+v", state)
			}
		})
	}
}

// TestRestartCommandOfRunningFatalPluginKeepsDaemonUp restarts a running
// plugin whose failure policy stops ze.
//
// VALIDATES: the replaced process's failure policy, as its supervisor applies
// it once the old engine ends, neither stops the daemon nor records the
// plugin down: the name already holds the replacement.
// PREVENTS: an operator restart of a `fatal` plugin shutting ze down.
func TestRestartCommandOfRunningFatalPluginKeepsDaemonUp(t *testing.T) {
	const name = "restart-fatal"
	s := startRestartTarget(t, name, rpc.FailureFatal, nil)
	var stopped atomic.Bool
	s.shutdownFunc = func() { stopped.Store(true) }
	before := s.procManager.Load().Get(keytest.Default(name))

	resp := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args("name", name))
	if resp.Status != plugin.StatusDone {
		t.Fatalf("restart refused: %+v", resp)
	}
	// The call the old supervisor makes, made here so its outcome is known
	// before the assertions rather than raced by them.
	s.applyFailurePolicy(before)

	if stopped.Load() {
		t.Fatal("restarting a running fatal plugin stopped the daemon")
	}
	select {
	case <-s.shutdownRequested:
		t.Fatal("restarting a running fatal plugin requested shutdown")
	default:
	}
	if _, down := s.procManager.Load().StopOf(keytest.Default(name)); down {
		t.Fatal("restarting a running plugin recorded it down")
	}
}

// TestRestartCommandRefusals runs the command where it cannot restart.
//
// VALIDATES: an unknown name, no server, no process manager and a config
// transaction in flight are refused, and the refusal during a transaction
// leaves the running process in place. A missing name and several names are
// refused by the dispatcher before the handler runs
// (TestRestartCommandLineRefusalsAndCompletion, "bare" and "two names"); the
// handler reached with either count anyway answers an operator refusal that
// names the defect and the command that restarts one plugin, and restarts
// nothing.
// PREVENTS: a restart that replaces the process a reload is talking to.
func TestRestartCommandRefusals(t *testing.T) {
	configured := &Server{startupDone: make(chan struct{})}
	close(configured.startupDone)
	configured.procManager.Store(process.NewProcessManager([]plugin.PluginConfig{{Name: "alpha"}}))
	refused := []struct {
		name string
		ctx  *CommandContext
		args command.ValidatedArgs
	}{
		{"unknown name", &CommandContext{Server: configured}, commandtest.Args("name", "nope")},
		{"no server", &CommandContext{}, commandtest.Args("name", "alpha")},
		{"no process manager", &CommandContext{Server: &Server{}}, commandtest.Args("name", "alpha")},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			if resp := restartByCommand(t, tc.ctx, tc.args); resp.Status == plugin.StatusDone {
				t.Fatalf("accepted: %+v", resp)
			}
		})
	}

	// The dispatcher never hands the handler these counts; a handler reached
	// with one anyway is a dispatch defect, which it refuses as such.
	wrongCounts := []struct {
		name string
		args command.ValidatedArgs
	}{
		{"missing name reaches the handler", commandtest.Args()},
		{"several names reach the handler", commandtest.Args("alpha", "beta")},
	}
	for _, tc := range wrongCounts {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := handlePluginRestart(&CommandContext{Server: configured}, tc.args)
			if err != nil {
				t.Fatalf("the refusal must be the operator's answer, not a Go error: %v", err)
			}
			if resp == nil {
				t.Fatal("a wrong count answered nothing")
			}
			if resp.Status != plugin.StatusError {
				t.Fatalf("accepted: %+v", resp)
			}
			if !strings.Contains(resp.Error, "request plugin restart reached its handler without exactly one plugin name") {
				t.Fatalf("refusal %q does not name the dispatch defect", resp.Error)
			}
			if !strings.Contains(resp.Error, "\nfix: ze request plugin restart <name>") {
				t.Fatalf("refusal %q does not name the command that restarts one plugin", resp.Error)
			}
		})
	}

	t.Run("transaction in flight", func(t *testing.T) {
		const name = "restart-in-tx"
		s := startRestartTarget(t, name, rpc.FailureUnspecified, nil)
		before := s.procManager.Load().Get(keytest.Default(name))
		if !s.txLock.tryAcquire() {
			t.Fatal("the transaction lock is already held")
		}
		resp := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args("name", name))
		s.txLock.release()
		if resp.Status == plugin.StatusDone {
			t.Fatalf("a restart during a config transaction was accepted: %+v", resp)
		}
		if after := s.procManager.Load().Get(keytest.Default(name)); after != before {
			t.Fatal("the refused restart replaced the process")
		}
	})
}

// TestRestartCompletionOffersRunningPlugin asks the completer of a server
// whose one plugin runs.
//
// VALIDATES: the running plugin is offered, marked running.
// PREVENTS: Tab hiding the name the doctor row tells the operator to type.
func TestRestartCompletionOffersRunningPlugin(t *testing.T) {
	const name = "restart-complete"
	s := startRestartTarget(t, name, rpc.FailureUnspecified, nil)
	for _, candidate := range completePluginRestart(s, nil) {
		if candidate.Value == name {
			if candidate.ShortHelp != completionRunning {
				t.Fatalf("the running plugin is offered as %q", candidate.ShortHelp)
			}
			return
		}
	}
	t.Fatalf("the running plugin %s is not offered", name)
}
