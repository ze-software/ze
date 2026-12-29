// Design: docs/architecture/gtsm.md -- what a stop of bgp leaves in the kernel
// Overview: register.go -- runBGPEngine and withdrawStoppedKernelState, the code under test

package plugin

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errProfileRefused is why kernelStateHandle refuses its configuration.
var errProfileRefused = errors.New("the bfd profile does not exist")

// kernelStateHandle records what the engine asks of a stopped reactor, in order.
// It refuses every configuration, so an engine that gets it stops at Stage 2.
type kernelStateHandle struct {
	registry.BGPReactorHandle
	calls []string
}

func (h *kernelStateHandle) Stop() { h.calls = append(h.calls, "stop") }
func (h *kernelStateHandle) Wait(context.Context) error {
	h.calls = append(h.calls, "wait")
	return nil
}
func (h *kernelStateHandle) WithdrawGTSMKernelState() { h.calls = append(h.calls, "withdraw") }
func (h *kernelStateHandle) CloseGTSMPublications()   { h.calls = append(h.calls, "close") }
func (*kernelStateHandle) VerifyPeerBFDProfiles(map[string]any, string) error {
	return errProfileRefused
}

// daemonPluginServer is the plugin server of a daemon that runs, or stops.
type daemonPluginServer struct {
	registry.PluginServerAccessor
	running bool
}

func (d *daemonPluginServer) Running() bool                     { return d.running }
func (*daemonPluginServer) SetMetricsRegistry(metrics.Registry) {}
func (*daemonPluginServer) ReactorAny() any                     { return emptyCoordinator{} }
func (*daemonPluginServer) ConfigurationFor(net.Conn) (map[string]any, error) {
	return map[string]any{}, nil
}
func (*daemonPluginServer) ConfiguresCandidate(net.Conn) bool { return false }

// emptyCoordinator is a coordinator the engine does not reach before the refusal.
type emptyCoordinator struct{ registry.CoordinatorAccessor }

// TestOnlyADaemonStopKeepsTheKernelState ends the engine while the daemon stops
// and while it runs. No bye reaches the engine in either case, as when a reload
// fails before `bgp` runs, or when the plugin restarts.
//
// VALIDATES: a stop in a daemon that runs on withdraws. A daemon stop does not,
// and closes the publications.
// PREVENTS: GTSM routes that outlive the `bgp` block because the engine was
// stopped without a word, a daemon stop that takes away what the next start
// keeps, and a late command that writes the rules again after the firewall plugin
// removed them.
func TestOnlyADaemonStopKeepsTheKernelState(t *testing.T) {
	previous := registry.GetPluginServer()
	t.Cleanup(func() { registry.SetPluginServer(previous) })

	stopping := &kernelStateHandle{}
	registry.SetPluginServer(&daemonPluginServer{running: false})
	withdrawStoppedKernelState(stopping)
	require.Equal(t, []string{"close"}, stopping.calls, "a daemon stop")

	running := &kernelStateHandle{}
	registry.SetPluginServer(&daemonPluginServer{running: true})
	withdrawStoppedKernelState(running)
	require.Equal(t, []string{"withdraw"}, running.calls, "a stop while the daemon runs")
}

// TestEngineWithdrawsTheKernelStateOfItsReactor runs the engine as the plugin
// server does, and refuses its configuration at Stage 2 while the daemon runs.
//
// VALIDATES: the engine withdraws once, after the reactor stopped and its
// goroutines ended.
// PREVENTS: a cleanup of the engine that no longer reaches the withdrawal, which
// leaves the routes and the rules of a removed `bgp` in the kernel, and a
// withdrawal before the last publication of a peer.
func TestEngineWithdrawsTheKernelStateOfItsReactor(t *testing.T) {
	handle := &kernelStateHandle{}
	server := &daemonPluginServer{running: true}
	stored, factory := registry.GetPluginServer(), registry.GetReactorFactory()
	registry.SetPluginServer(server)
	registry.RegisterReactorFactory(func(registry.CoordinatorAccessor, map[string]any) (registry.BGPReactorHandle, error) {
		return handle, nil
	})
	bgpMu.Lock()
	engineServer := bgpServer
	bgpServer = server
	bgpMu.Unlock()
	t.Cleanup(func() {
		registry.SetPluginServer(stored)
		registry.RegisterReactorFactory(factory)
		bgpMu.Lock()
		bgpServer = engineServer
		bgpMu.Unlock()
	})

	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	exited := make(chan int, 1)
	go func() { exited <- runBGPEngine(pluginEnd) }()

	ctx, cancel := context.WithTimeout(t.Context(), filterDefWaitBound)
	defer cancel()
	conn := pluginipc.NewPluginConn(engineEnd, engineEnd)
	declared, err := conn.ReadRequest(ctx)
	require.NoError(t, err)
	require.Equal(t, rpc.MethodDeclareRegistration, declared.Method)
	require.NoError(t, conn.SendResult(ctx, declared.ID, rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      pluginNameBGP,
	}))
	sections := []rpc.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{}}`}}
	require.ErrorContains(t, conn.SendConfigure(ctx, sections, nil, nil, nil), errProfileRefused.Error())
	// The plugin server ends a plugin that refused its configuration by closing
	// the connection, and the engine then leaves its startup.
	require.NoError(t, engineEnd.Close())

	select {
	case <-exited:
	case <-time.After(filterDefWaitBound):
		t.Fatal("the engine did not end after its configuration was refused")
	}
	require.Equal(t, []string{"stop", "wait", "withdraw"}, handle.calls)
}
