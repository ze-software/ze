// Design: docs/architecture/api/commands.md -- clear bgp rib out sums bgp-rib and reactor resends for rib from disable peers (C-14, AC-20).
// Related: rib.go -- forwardRibClearOut, ribFromDisabledResender, combineClearOutResults.
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type mockClearOutResender struct {
	plugin.ReactorLifecycle

	resent  int
	refused int
	peers   int
	err     error
	gotSel  string
	gotFam  family.Family
	usedFam bool
	callCnt int

	gotInstance string
	// configured holds the peers of each network instance, "" for the default one.
	configured map[string][]plugin.PeerInfo
}

func (m *mockClearOutResender) PeersInInstance(instance string) []plugin.PeerInfo {
	return m.configured[instance]
}

func (m *mockClearOutResender) ResendRIBFromDisabledPeers(_ context.Context, instance, rawSel string) (resent, refused, peers int, err error) {
	m.callCnt++
	m.gotInstance = instance
	m.gotSel = rawSel
	m.usedFam = false
	return m.resent, m.refused, m.peers, m.err
}

func (m *mockClearOutResender) ResendRIBFromDisabledPeersFamily(_ context.Context, instance, rawSel string, filterFam family.Family) (resent, refused, peers int, err error) {
	m.callCnt++
	m.gotInstance = instance
	m.gotSel = rawSel
	m.gotFam = filterFam
	m.usedFam = true
	return m.resent, m.refused, m.peers, m.err
}

// attachMockRIBClearOut registers a running bgp-rib process on srv whose
// DirectBridge answers clear bgp rib out with payloadJSON.
func attachMockRIBClearOut(t *testing.T, srv *pluginserver.Server, payloadJSON string) {
	t.Helper()
	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})
	pc := plugipc.NewPluginConn(engineSide, engineSide)
	bridge := rpc.NewDirectBridge()
	bridge.SetExecuteCommand(func(_, _ string, _ []string, _ string, _ []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		return &rpc.ExecuteCommandOutput{
			Status: rpc.StatusDone,
			Data:   json.RawMessage(payloadJSON),
		}, nil
	})
	bridge.SetReady()
	pc.SetBridge(bridge)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for req := range bridge.ExecuteCommandRequests() {
			out, err := bridge.RunExecuteCommand(req)
			req.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
		}
	}()
	// A command that names a network instance takes the generic callback path, because
	// the typed slot has no place for the instance (ipc bridgeAnswer).
	callbacks := make(chan struct{})
	go func() {
		defer close(callbacks)
		for callback := range bridge.CallbackCh() {
			out, err := json.Marshal(&rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(payloadJSON)})
			callback.Result <- rpc.BridgeCallbackResult{Data: out, Err: err}
		}
	}()
	t.Cleanup(func() {
		bridge.CloseCallbacks()
		<-done
		<-callbacks
	})

	proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	proc.SetConn(pc)
	proc.SetRunning(true)
	proc.SetStage(plugin.StageRunning)
	proc.StartDelivery(t.Context())
	t.Cleanup(func() {
		proc.Stop()
	})

	for _, res := range srv.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdRibClearOut}}) {
		require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
	}
}

// TestForwardRibClearOutSumsRIBAndReactorCounts verifies C-14 / AC-20:
// `clear bgp rib out` forwards to bgp-rib and also invokes the reactor's
// ResendRIBFromDisabledPeers / ResendRIBFromDisabledPeersFamily, summing
// resent, refused, and peers into one response. When bgp-rib is not running
// and the reactor resends for matching `rib from disable` peers, the command
// still succeeds with the reactor's counts.
//
// VALIDATES: AC-20 / C-14 -- combined counts across bgp-rib and reactor,
// family-filtered dispatch, reactor-only fallback when bgp-rib is absent, and
// error propagation when the reactor fails.
// PREVENTS: `clear bgp rib out` dropping `rib from disable` peers or losing
// counts from either bgp-rib or the reactor.
func TestForwardRibClearOutSumsRIBAndReactorCounts(t *testing.T) {
	t.Run("sums counts from bgp-rib and reactor across all families", func(t *testing.T) {
		mock := &mockClearOutResender{resent: 4, refused: 2, peers: 1}
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, mock)
		require.NoError(t, err)
		attachMockRIBClearOut(t, srv, `{"resent":3,"refused":1,"peers":2}`)

		resp, err := srv.Dispatcher().Dispatch(
			&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()},
			cmdRibClearOut+" *",
		)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		assert.Equal(t, 1, mock.callCnt)
		assert.Equal(t, "*", mock.gotSel)
		assert.False(t, mock.usedFam)

		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "merged response must carry structured counts")
		assert.Equal(t, 7, data[fieldClearOutResent])
		assert.Equal(t, 3, data[fieldClearOutRefused])
		assert.Equal(t, 3, data[fieldClearOutPeers])
	})

	t.Run("forwards family filter to reactor and sums counts", func(t *testing.T) {
		mock := &mockClearOutResender{resent: 2, refused: 0, peers: 1}
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, mock)
		require.NoError(t, err)
		attachMockRIBClearOut(t, srv, `{"resent":5,"refused":0,"peers":1}`)

		resp, err := srv.Dispatcher().Dispatch(
			&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()},
			cmdRibClearOut+" 10.0.0.2 family ipv4/unicast",
		)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		assert.True(t, mock.usedFam)
		assert.Equal(t, "10.0.0.2", mock.gotSel)
		assert.Equal(t, family.IPv4Unicast, mock.gotFam)

		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, 7, data[fieldClearOutResent])
		assert.Equal(t, 0, data[fieldClearOutRefused])
		assert.Equal(t, 2, data[fieldClearOutPeers])
	})

	t.Run("returns reactor counts cleanly when bgp-rib is not running", func(t *testing.T) {
		mock := &mockClearOutResender{resent: 2, refused: 1, peers: 1}
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, mock)
		require.NoError(t, err)
		proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
		for _, res := range srv.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdRibClearOut}}) {
			require.True(t, res.OK)
		}

		resp, err := srv.Dispatcher().Dispatch(
			&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()},
			cmdRibClearOut+" *",
		)
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, 2, data[fieldClearOutResent])
		assert.Equal(t, 1, data[fieldClearOutRefused])
		assert.Equal(t, 1, data[fieldClearOutPeers])
	})

	t.Run("propagates reactor resend failure", func(t *testing.T) {
		wantErr := errors.New("reactor resend failed")
		mock := &mockClearOutResender{err: wantErr}
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, mock)
		require.NoError(t, err)
		attachMockRIBClearOut(t, srv, `{"resent":1,"refused":0,"peers":1}`)

		resp, err := srv.Dispatcher().Dispatch(
			&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()},
			cmdRibClearOut+" *",
		)
		require.ErrorIs(t, err, wantErr)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status)
	})
}
