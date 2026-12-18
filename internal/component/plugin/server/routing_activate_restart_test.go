// Design: docs/architecture/api/process-protocol.md -- a replacement activates its routing after admission
// Related: restart.go -- admitPeerDeclarationReplacement, activateReplacementRouting
// Related: routing_activate.go -- activateRoutingProcesses, the boot pass

package server

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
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
				original := pm.GetProcess(routingProbeName)
				require.NotNil(t, original)

				if deferred {
					original.Registration().FilterInsertions = []rpc.FilterInsertion{thirdPartyInsertion}
					registry.SetPeerDeclarationsChanged(func() error { return nil })
					t.Cleanup(func() { registry.SetPeerDeclarationsChanged(nil) })
					require.True(t, s.txLock.tryAcquire())
				}
				require.NoError(t, s.restartPlugin(routingProbeName))
				if deferred {
					require.Error(t, pm.GetProcess(routingProbeName).RequirePeerDeclarations())
					require.Empty(t, events, "a held replacement cannot activate")
					s.txLock.release()
				}
				requireRoutingEvent(t, events, "activate-2")
				requireRoutingEvent(t, events, "post-2")
				replacement := pm.GetProcess(routingProbeName)
				require.NotNil(t, replacement)
				require.NotSame(t, original, replacement)
				require.True(t, replacement.Running())
				_, down := pm.Stopped(routingProbeName)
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
				pm.GetProcess(routingProbeName).Registration().FilterInsertions = []rpc.FilterInsertion{thirdPartyInsertion}
				registry.SetPeerDeclarationsChanged(func() error { return nil })
				t.Cleanup(func() { registry.SetPeerDeclarationsChanged(nil) })
				require.True(t, s.txLock.tryAcquire())
			}
			err := s.restartPlugin(routingProbeName)
			if deferred {
				s.txLock.release()
				require.NoError(t, err, "the transaction's release owns the deferred activation")
			} else {
				require.ErrorContains(t, err, refusal)
			}
			require.Nil(t, pm.GetProcess(routingProbeName))
			stop, down := pm.Stopped(routingProbeName)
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
	proc := s.ProcessManager().GetProcess(routingProbeName)
	require.NotNil(t, proc)
	proc.HoldPeerDeclarations()
	proc.HoldRuntimeRestoration()
	s.routingActivationStarted.Store(true)
	pass := func() error {
		return s.activateRoutingProcesses(t.Context(), []*process.Process{proc}, map[string]any{}, 0)
	}

	require.NoError(t, pass())
	require.Empty(t, events, "the boot pass activated a held replacement")
	require.NoError(t, s.admitPeerDeclarationReplacement(t.Context(), proc))
	requireRoutingEvent(t, events, "activate-1")
	require.NoError(t, pass())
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
			proc := s.ProcessManager().GetProcess(routingProbeName)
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
				require.NoError(t, s.activateRoutingProcesses(ctx, []*process.Process{proc}, map[string]any{}, 0))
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
