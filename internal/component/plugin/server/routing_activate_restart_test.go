// Design: docs/architecture/api/process-protocol.md -- a replacement activates its routing after admission
// Related: restart.go -- admitPeerDeclarationReplacement, activateReplacementRouting
// Related: routing_activate.go -- activateRoutingProcesses, the boot pass, and judgeEndedAtBoot

package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	routingProbeName    = "routing-restart-probe"
	routingProbeCommand = "routing-activation-probe"
)

// startRoutingProbe runs one routing plugin whose OnRoutingActivate runs
// activate. The returned channel carries "activate-<n>" and "post-<n>" in the
// order process generation n ran each callback to success.
func startRoutingProbe(t *testing.T, typed bool, activate func(context.Context, *sdk.Plugin, uint64) error) (*Server, chan string) {
	t.Helper()
	publishTestRIBDistanceSchema(t, false)
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.Dispatcher().Register(routingProbeCommand, func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "routing activation output probe"))
	events := make(chan string, 16)
	var generations atomic.Uint64
	sends := []rpc.MessageSendDecl{{Message: "cli:" + routingProbeCommand}}
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            routingProbeName,
		Description:     "routing plugin that calls the engine while it activates",
		Sends:           sends,
		RoutingDistance: registry.RoutingDistanceDecl{Key: "static"},
		RunEngine: func(conn net.Conn) int {
			generation := generations.Add(1)
			if !typed {
				conn = struct{ net.Conn }{conn}
			}
			p := sdk.NewWithConn(routingProbeName, conn)
			p.OnRoutingActivate(func(ctx context.Context) error {
				if err := activate(ctx, p, generation); err != nil {
					return err
				}
				events <- "activate-" + strconv.FormatUint(generation, 10)
				return nil
			})
			p.OnAllPluginsReady(func() error {
				events <- "post-" + strconv.FormatUint(generation, 10)
				return nil
			})
			if err := p.Run(s.Context(), &sdk.Registration{Sends: sends, RoutingDistanceKey: "static"}); err != nil {
				return 1
			}
			return 0
		},
	}))
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{{Name: routingProbeName, Run: routingProbeName, Internal: true}}))
	return s, events
}

// dispatchWhileActivating makes the engine call a static or RSVP-TE activation
// makes: one the output admission refuses while it is held.
func dispatchWhileActivating(ctx context.Context, p *sdk.Plugin, _ uint64) error {
	_, _, err := p.DispatchCommand(ctx, routingProbeCommand)
	return err
}

func requireRoutingEvent(t *testing.T, events <-chan string, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), failureWait)
	defer cancel()
	select {
	case got := <-events:
		require.Equal(t, want, got)
	case <-ctx.Done():
		t.Fatalf("the plugin never ran %s", want)
	}
}

// TestRestartedRoutingPluginActivatesAfterAdmission restarts a routing plugin
// whose activation calls the engine, on both transports, with its peer
// declarations unchanged (admitted at once) and changed inside a held
// transaction (admitted when the transaction ends).
//
// VALIDATES: a replacement's OnRoutingActivate runs after its output admission
// and before its post-startup callback, once.
// PREVENTS: a restarted static or RSVP-TE plugin failing its activation with
// "runtime peer declarations are awaiting reconciliation" and staying down.
func TestRestartedRoutingPluginActivatesAfterAdmission(t *testing.T) {
	for _, typed := range []bool{false, true} {
		for _, deferred := range []bool{false, true} {
			name := map[bool]string{false: "framed", true: "typed"}[typed] + "/" +
				map[bool]string{false: "immediate", true: "deferred"}[deferred]
			t.Run(name, func(t *testing.T) {
				s, events := startRoutingProbe(t, typed, dispatchWhileActivating)
				s.signalStartupComplete()
				requireRoutingEvent(t, events, "activate-1")
				requireRoutingEvent(t, events, "post-1")
				pm := s.ProcessManager()
				original := pm.Get(keytest.Default(routingProbeName))
				require.NotNil(t, original)

				if deferred {
					original.Registration().FilterInsertions = []rpc.FilterInsertion{thirdPartyInsertion}
					registry.SetPeerDeclarationsChanged(func() error { return nil })
					t.Cleanup(func() { registry.SetPeerDeclarationsChanged(nil) })
					require.True(t, s.txLock.tryAcquire())
				}
				require.NoError(t, s.restartPlugin(keytest.Default(routingProbeName)))
				if deferred {
					require.Error(t, pm.Get(keytest.Default(routingProbeName)).RequirePeerDeclarations())
					require.Empty(t, events, "a held replacement cannot activate")
					s.txLock.release()
				}
				requireRoutingEvent(t, events, "activate-2")
				requireRoutingEvent(t, events, "post-2")
				replacement := pm.Get(keytest.Default(routingProbeName))
				require.NotNil(t, replacement)
				require.NotSame(t, original, replacement)
				require.True(t, replacement.Running())
				_, down := pm.StopOf(keytest.Default(routingProbeName))
				require.False(t, down)
				require.Empty(t, events, "each callback runs once")
			})
		}
	}
}

// TestRestartedRoutingPluginActivationRefusalRollsBack refuses the second
// generation's activation after its admission.
//
// VALIDATES: a refused activation stops and releases the replacement, records
// the cause for doctor, and delivers no post-startup callback, whether the
// restart or the transaction's release admitted it.
// PREVENTS: a routing plugin left running, reported started, with no routing.
func TestRestartedRoutingPluginActivationRefusalRollsBack(t *testing.T) {
	const refusal = "no route slot for this generation"
	for _, deferred := range []bool{false, true} {
		t.Run(map[bool]string{false: "immediate", true: "deferred"}[deferred], func(t *testing.T) {
			s, events := startRoutingProbe(t, true, func(_ context.Context, _ *sdk.Plugin, generation uint64) error {
				if generation > 1 {
					return errors.New(refusal)
				}
				return nil
			})
			s.signalStartupComplete()
			requireRoutingEvent(t, events, "activate-1")
			requireRoutingEvent(t, events, "post-1")
			pm := s.ProcessManager()
			if deferred {
				pm.Get(keytest.Default(routingProbeName)).Registration().FilterInsertions = []rpc.FilterInsertion{thirdPartyInsertion}
				registry.SetPeerDeclarationsChanged(func() error { return nil })
				t.Cleanup(func() { registry.SetPeerDeclarationsChanged(nil) })
				require.True(t, s.txLock.tryAcquire())
			}
			err := s.restartPlugin(keytest.Default(routingProbeName))
			if deferred {
				s.txLock.release()
				require.NoError(t, err, "the transaction's release owns the deferred activation")
			} else {
				require.ErrorContains(t, err, refusal)
			}
			require.Nil(t, pm.Get(keytest.Default(routingProbeName)))
			stop, down := pm.StopOf(keytest.Default(routingProbeName))
			require.True(t, down)
			require.Equal(t, process.StopRestartFailed, stop.Cause)
			require.Contains(t, stop.Detail, refusal)
			require.Empty(t, events, "a refused replacement receives no post-startup")
		})
	}
}

// TestBootActivationLeavesHeldReplacementToItsAdmission runs the boot pass over
// a replacement that a restart during boot still holds.
//
// VALIDATES: the boot pass skips a held replacement, its admission activates
// it, and a later boot pass does not activate it a second time.
// PREVENTS: the boot pass sending routing-activate to a process whose every
// route install is refused, and two activations of one process.
func TestBootActivationLeavesHeldReplacementToItsAdmission(t *testing.T) {
	s, events := startRoutingProbe(t, true, func(context.Context, *sdk.Plugin, uint64) error { return nil })
	proc := s.ProcessManager().Get(keytest.Default(routingProbeName))
	require.NotNil(t, proc)
	proc.HoldPeerDeclarations()
	proc.HoldRuntimeRestoration()
	s.routingActivationStarted.Store(true)
	pass := func() error {
		return s.activateRoutingProcesses(t.Context(), []*process.Process{proc}, map[string]any{}, 0, true)
	}

	require.NoError(t, pass())
	require.Empty(t, events, "the boot pass activated a held replacement")
	require.NoError(t, s.admitPeerDeclarationReplacement(t.Context(), proc))
	requireRoutingEvent(t, events, "activate-1")
	require.NoError(t, pass())
	require.Empty(t, events, "the process was activated twice")
}

// TestBootActivationJudgesAProcessThatLostItsSlot runs the boot pass over the
// process list it captured before one routing plugin ended in the stagger.
//
// VALIDATES: the pass sends nothing to the ended process. It goes on when the
// plugin was restarted, because the replacement's admission activates it, and
// refuses the boot when a required plugin was left down.
// PREVENTS: boot refused because a routing plugin was restarted while boot
// activated the others, and boot going on without a required one.
func TestBootActivationJudgesAProcessThatLostItsSlot(t *testing.T) {
	for _, restarted := range []bool{true, false} {
		t.Run(map[bool]string{true: "restarted", false: "left-down"}[restarted], func(t *testing.T) {
			s, events := startRoutingProbe(t, true, func(context.Context, *sdk.Plugin, uint64) error { return nil })
			pm := s.ProcessManager()
			original := pm.Get(keytest.Default(routingProbeName))
			require.NotNil(t, original)
			s.routingActivationStarted.Store(true)
			if restarted {
				require.NoError(t, s.restartPlugin(keytest.Default(routingProbeName)))
				requireRoutingEvent(t, events, "activate-2")
				require.NotSame(t, original, pm.Get(keytest.Default(routingProbeName)))
			} else {
				s.rollbackReplacement(original)
				require.Nil(t, pm.Get(keytest.Default(routingProbeName)))
			}

			err := s.activateRoutingProcesses(t.Context(), []*process.Process{original}, map[string]any{}, 0, true)
			if restarted {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "ended before ze could activate its routing")
			}
			require.Empty(t, events, "the boot pass activated a process that lost its slot")
		})
	}
}

// startEndingRoutingProbe runs one routing plugin that declares policy and whose
// first generation ends when the returned end is called. end returns once that
// engine has returned. optional records the plugin as one that only another
// plugin's dependency loaded, before its boot phase reads that record. The
// returned channel carries "activate-<n>" for each activation of generation n.
func startEndingRoutingProbe(t *testing.T, typed bool, policy rpc.FailurePolicy, optional bool) (s *Server, events chan string, end func()) {
	t.Helper()
	publishTestRIBDistanceSchema(t, false)
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	s, _ = newLifecycleStartupServer(t)
	firstCtx, endFirst := context.WithCancel(s.Context())
	t.Cleanup(endFirst)
	events = make(chan string, 16)
	var generations atomic.Uint64
	require.NoError(t, registerRoutingTestPlugin(&registry.Registration{
		Name:            routingProbeName,
		Description:     "routing plugin that ends before its activation",
		RoutingDistance: registry.RoutingDistanceDecl{Key: "static"},
		RunEngine: func(conn net.Conn) int {
			generation := generations.Add(1)
			ctx := s.Context()
			if generation == 1 {
				ctx = firstCtx
			}
			if !typed {
				conn = struct{ net.Conn }{conn}
			}
			p := sdk.NewWithConn(routingProbeName, conn)
			p.OnRoutingActivate(func(context.Context) error {
				events <- "activate-" + strconv.FormatUint(generation, 10)
				return nil
			})
			if err := p.Run(ctx, &sdk.Registration{RoutingDistanceKey: "static", FailurePolicy: policy}); err != nil {
				return 1
			}
			return 0
		},
	}))
	cfg := plugin.PluginConfig{Name: routingProbeName, Run: routingProbeName, Internal: true}
	if optional {
		s.recordAutoLoadReasons([]AutoLoadedEndpoint{{
			Config: cfg, Reason: AutoLoadReason{Kind: AutoLoadReasonDependency, Source: "routing-probe-user"},
		}})
	}
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{cfg}))
	original := s.ProcessManager().Get(keytest.Default(routingProbeName))
	require.NotNil(t, original)
	return s, events, func() {
		t.Helper()
		endFirst()
		select {
		case <-original.EngineDone():
		case <-time.After(failureWait):
			t.Fatal("the routing plugin never ended")
		}
	}
}

// waitEndedProbeSettled waits until the supervisor has done all that policy asks
// of it for the ended process original.
func waitEndedProbeSettled(t *testing.T, s *Server, policy rpc.FailurePolicy, original *process.Process) {
	t.Helper()
	if !policy.AllowsRestart() {
		if policy == rpc.FailureFatal {
			require.Eventually(t, func() bool { return s.StopFailure() != nil }, failureWait, time.Millisecond,
				"the fatal plugin never stopped the daemon")
			return
		}
		waitPluginRetired(t, s.ProcessManager(), routingProbeName, process.StopPolicyExit)
		return
	}
	require.Eventually(t, func() bool {
		current := s.ProcessManager().Get(keytest.Default(routingProbeName))
		if current == nil {
			return false
		}
		if current == original {
			return false
		}
		if current.Stage() < plugin.StageRunning {
			return false
		}
		return !current.RoutingActivationHeld()
	}, failureWait, time.Millisecond, "the plugin was never started again")
}

// TestBootActivationJudgesAnEndedPluginByItsFate ends a routing plugin between
// its handshake and its activation, then runs the boot pass either before its
// supervisor can act (the transaction lock is held, so the ended process keeps
// its manager slot) or after its supervisor has settled it.
//
// VALIDATES: the boot goes on for a plugin that runs again, whose replacement is
// activated once, and for one only an optional dependency loaded. It is refused,
// naming the plugin and the fix, for a required one that stays down. The answer
// is the same on both sides of the supervisor.
// PREVENTS: ze in service without a routing protocol its configuration holds,
// and a boot refused or not by which of the two ran first.
func TestBootActivationJudgesAnEndedPluginByItsFate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		policy   rpc.FailurePolicy
		optional bool
		refused  bool
	}{
		{name: "required", refused: true},
		{name: "required-fatal", policy: rpc.FailureFatal, refused: true},
		{name: "optional", optional: true},
		{name: "restarts", policy: rpc.FailureRestart},
	} {
		for _, typed := range []bool{false, true} {
			for _, settled := range []bool{false, true} {
				name := tc.name + "/" + map[bool]string{false: "framed", true: "typed"}[typed] + "/" +
					map[bool]string{false: "pass-first", true: "supervisor-first"}[settled]
				t.Run(name, func(t *testing.T) {
					s, events, end := startEndingRoutingProbe(t, typed, tc.policy, tc.optional)
					original := s.ProcessManager().Get(keytest.Default(routingProbeName))
					if !settled {
						require.True(t, s.txLock.tryAcquire())
					}
					end()
					if settled {
						waitEndedProbeSettled(t, s, tc.policy, original)
					} else {
						require.Same(t, original, s.ProcessManager().Get(keytest.Default(routingProbeName)),
							"the ended plugin must still hold its slot")
					}

					s.routingActivationStarted.Store(true)
					err := s.activateBootRoutingPlugins(t.Context())
					if !settled {
						require.Empty(t, events, "an ended plugin ran its activation")
						s.txLock.release()
						waitEndedProbeSettled(t, s, tc.policy, original)
					}
					if tc.refused {
						require.ErrorContains(t, err, `routing plugin "`+routingProbeName+`" ended before ze could activate its routing`)
						require.ErrorContains(t, err, "ze doctor")
					} else {
						require.NoError(t, err)
					}
					if tc.policy.AllowsRestart() {
						requireRoutingEvent(t, events, "activate-2")
					}
					require.Empty(t, events, "a plugin was activated that should not have been")
				})
			}
		}
	}
}

// TestReloadActivationRefusesAnEndedPlugin ends a routing plugin that its policy
// restarts while a reload holds the transaction lock.
//
// VALIDATES: the reload's pass is refused, because no supervisor can start the
// plugin again before that reload ends.
// PREVENTS: a reload accepted without the routing protocol it started.
func TestReloadActivationRefusesAnEndedPlugin(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(map[bool]string{false: "framed", true: "typed"}[typed], func(t *testing.T) {
			s, events, end := startEndingRoutingProbe(t, typed, rpc.FailureRestart, false)
			original := s.ProcessManager().Get(keytest.Default(routingProbeName))
			require.True(t, s.txLock.tryAcquire())
			end()
			require.ErrorContains(t, s.activateRoutingNames(t.Context(), []string{routingProbeName}, nil, 0),
				"routing activate "+routingProbeName)
			require.Empty(t, events, "an ended plugin ran its activation")
			s.txLock.release()
			waitEndedProbeSettled(t, s, rpc.FailureRestart, original)
		})
	}
}

// TestEndedPluginsRefusalIsStillARefusal judges an answer whose plugin has ended
// since it wrote it.
//
// VALIDATES: an answered refusal is never read as the end of the plugin.
// PREVENTS: boot going on without a routing protocol that refused its
// configuration, because its process ended right after the refusal.
func TestEndedPluginsRefusalIsStillARefusal(t *testing.T) {
	proc := process.NewProcess(plugin.PluginConfig{Name: routingProbeName, Internal: true})
	require.True(t, proc.PluginEnded(), "a process with no connection has no plugin behind it")

	closed := fmt.Errorf("routing activate %s: %w", routingProbeName, rpc.ErrBridgeClosed)
	require.True(t, endedWithoutAnswer(proc, closed))
	refused := fmt.Errorf("routing activate %s: %w", routingProbeName, &rpc.RPCCallError{Message: "peer peer1 refused"})
	require.False(t, endedWithoutAnswer(proc, refused))
}

// TestReloadActivationHookReservesTheActivation runs the hook a config
// transaction activates a started routing protocol with.
//
// VALIDATES: the hook takes the process's one activation, so a later pass and a
// second hook run send nothing, and it refuses a process that is still held.
// PREVENTS: OnRoutingActivate running twice in one process, and a transaction
// that runs a protocol's consumers before the protocol activated.
func TestReloadActivationHookReservesTheActivation(t *testing.T) {
	s, events := startRoutingProbe(t, true, func(context.Context, *sdk.Plugin, uint64) error { return nil })
	proc := s.ProcessManager().Get(keytest.Default(routingProbeName))
	require.NotNil(t, proc)
	hook := routingActivateHook(proc)

	proc.HoldRuntimeRestoration()
	require.ErrorContains(t, hook(t.Context()), "has not finished its runtime restoration")
	require.Empty(t, events, "the hook activated a held process")
	proc.AdmitRoutingActivation()

	require.NoError(t, hook(t.Context()))
	requireRoutingEvent(t, events, "activate-1")
	require.NoError(t, s.activateRoutingProcesses(t.Context(), []*process.Process{proc}, map[string]any{}, 0, true))
	require.NoError(t, hook(t.Context()))
	require.Empty(t, events, "the process was activated twice")
}

// TestBootActivationLeavesRestoringReplacementToItsAdmission runs the boot pass
// from inside a replacement's runtime restoration, after admission has released
// its peer declarations and before the restoration has answered.
//
// VALIDATES: the boot pass sends nothing to a replacement that is restoring,
// its admission activates it once the restoration succeeds, and a replacement
// whose restoration fails is stopped without an activation.
// PREVENTS: routing-activate reaching a replacement its failed restoration is
// about to stop, and the boot that this failed activation would refuse.
func TestBootActivationLeavesRestoringReplacementToItsAdmission(t *testing.T) {
	for _, refused := range []bool{false, true} {
		t.Run(map[bool]string{false: "restored", true: "refused"}[refused], func(t *testing.T) {
			s, events := startRoutingProbe(t, true, func(context.Context, *sdk.Plugin, uint64) error { return nil })
			proc := s.ProcessManager().Get(keytest.Default(routingProbeName))
			require.NotNil(t, proc)
			proc.HoldPeerDeclarations()
			proc.HoldRuntimeRestoration()
			s.routingActivationStarted.Store(true)

			passes := 0
			engineOperationMu.Lock()
			previous := processGenerationReady
			processGenerationReady = []ProcessGenerationReady{func(ctx context.Context, _ *Server, got *process.Process) error {
				passes++
				require.Same(t, proc, got)
				require.NoError(t, proc.RequirePeerDeclarations(), "admission released the declarations first")
				require.NoError(t, s.activateRoutingProcesses(ctx, []*process.Process{proc}, map[string]any{}, 0, true))
				require.Empty(t, events, "the boot pass activated a restoring replacement")
				if refused {
					return errors.New("no retained routes to restore")
				}
				return nil
			}}
			engineOperationMu.Unlock()
			t.Cleanup(func() {
				engineOperationMu.Lock()
				processGenerationReady = previous
				engineOperationMu.Unlock()
			})

			err := s.admitPeerDeclarationReplacement(t.Context(), proc)
			require.Equal(t, 1, passes)
			if refused {
				require.ErrorContains(t, err, "no retained routes to restore")
				require.Empty(t, events, "a replacement that failed its restoration was activated")
				return
			}
			require.NoError(t, err)
			requireRoutingEvent(t, events, "activate-1")
			require.Empty(t, events)
		})
	}
}
