// Design: docs/architecture/api/process-protocol.md -- post-startup callback
// Related: docs/architecture/exabgp-bridge.md -- scope of a selectorless command

package server

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const filterPeerPath = "/" + graphNS + "/entry/granted"

// Use the ordinary SDK handshake and the server's configure RPC. The test
// controls when the configured peer's address becomes available.
type participantFilterStartupSink struct {
	recordingSink
	server *Server
	proc   *process.Process
	bridge *rpc.DirectBridge
}

func (sink *participantFilterStartupSink) publishTransport(conn *ipc.PluginConn, _ *rpc.ReadyInput) {
	if sink.bridge != nil {
		sink.bridge.SetDispatchRPC(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
			return sink.server.dispatchPluginRPCDirect(ctx, sink.proc, method, params)
		})
		conn.SetBridge(sink.bridge)
	}
}

func (sink *participantFilterStartupSink) deliverConfig(ctx context.Context) error {
	return sink.server.deliverConfigRPC(ctx, sink.proc)
}

type participantFilterStartup struct {
	server   *Server
	proc     *process.Process
	api      *sdk.Plugin
	atStart  chan *rpc.BusParticipantFilter
	oldGraph *busgraph.DeliveryGraph
	receipts int
}

func newParticipantFilterStartup(t *testing.T, deny, direct bool) *participantFilterStartup {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{config: &ServerConfig{}, registry: plugin.NewPluginRegistry(), ctx: ctx}
	engineEnd, pluginEnd := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	conn := ipc.NewMuxPluginConn(mux)
	var bridge *rpc.DirectBridge
	if direct {
		bridge = rpc.NewDirectBridge()
		pluginEnd = rpc.NewBridgedConn(pluginEnd, bridge)
	}
	api := sdk.NewWithConn("widget", pluginEnd)
	proc := process.NewProcess(plugin.PluginConfig{Name: "widget"})
	proc.SetConn(conn)
	proc.SetRunning(true)
	proc.SetStage(plugin.StageConfig)
	sends := []rpc.MessageSendDecl{{Message: "cli:send bgp"}}
	proc.SetRegistration(&plugin.PluginRegistration{Done: true, Sends: sends})
	pm := process.NewProcessManager(nil)
	require.NoError(t, pm.Add(proc.Name(), proc))
	s.procManager.Store(pm)
	t.Cleanup(func() {
		cancel()
		s.stopParticipantFilterPushWorker()
		_ = api.Close()
		_ = mux.Close()
		withdrawPluginProfileServer(s)
	})

	to := plugin.BusDirectionBlock{TargetsPresent: true, Targets: []string{filterPeerPath}}
	if deny {
		to = plugin.BusDirectionBlock{TargetsPresent: true, TargetsNone: true}
	}
	s.SetBusConfig(plugin.BusConfig{Endpoints: map[string]plugin.BusBlock{
		proc.Name(): {Send: to, Receive: plugin.BusDirectionBlock{AllowPresent: true, AllowNone: true}},
	}})
	peers := []busgraph.DeliveryPeer{
		{Path: filterPeerPath, Name: "granted"},
		{Path: "/" + graphNS + "/entry/other", Name: "other", Addr: "192.0.2.2"},
	}
	require.NoError(t, s.SetDeliveryGraph(graphNS, peers))
	result := &participantFilterStartup{
		server: s, proc: proc, api: api, atStart: make(chan *rpc.BusParticipantFilter, 1), oldGraph: s.DeliveryGraph(),
	}
	api.OnParticipantFilter(func(*rpc.BusParticipantFilter) { result.receipts++ })
	// Stage 2 installs the configuration paths. Publish the peer's IP before
	// the handshake can advance, while the worker still skips this process.
	api.OnConfigure(func([]sdk.ConfigSection) error {
		peers[0].Addr = "192.0.2.1"
		return s.SetDeliveryGraph(graphNS, peers)
	})
	api.OnAllPluginsReady(func() error {
		result.atStart <- api.ParticipantFilter()
		return nil
	})
	go func() { _ = api.Run(ctx, &sdk.Registration{Sends: sends}) }()
	sink := &participantFilterStartupSink{pc: conn, server: s, proc: proc, bridge: bridge}
	require.NoError(t, runStartupHandshake(ctx, sink))
	proc.SetStage(plugin.StageRunning)
	if !direct {
		go s.serveRuntimeRequests(proc, conn)
	}
	return result
}

func requireConfiguredSendScope(t *testing.T, filter *rpc.BusParticipantFilter, deny bool) {
	t.Helper()
	require.NotNil(t, filter, "the endpoint must receive its filter")
	require.True(t, filter.ReceiveNone, "the receive policy is independent of the send grant")
	require.False(t, filter.SendToAll, "the other configured peer is outside the grant")
	require.Equal(t, deny, filter.SendToNone)
	require.Len(t, filter.SendRules, 1)
	rule := filter.SendRules[0]
	require.Equal(t, "cli:send bgp", rule.Message)
	require.True(t, rule.Allowed)
	require.False(t, rule.TargetAll)
	require.Equal(t, deny, rule.TargetNone)
	if deny {
		require.Empty(t, rule.Targets)
		return
	}
	require.Len(t, rule.Targets, 1)
	require.Equal(t, filterPeerPath, rule.Targets[0].Path)
	require.Equal(t, "192.0.2.1", rule.Targets[0].Address, "the declared send scope must contain the resolved peer")
}

// VALIDATES: the first SDK post-startup handler can address exactly its
// configured peer, even when the peer was resolved after Stage 2.
// PREVENTS: the first selectorless command losing both VPN NLRIs on startup.
func TestParticipantFilterAtPostStartup(t *testing.T) {
	for _, tc := range []struct {
		name   string
		deny   bool
		direct bool
	}{{"granted-peer", false, false}, {"explicit-none", true, false}, {"bridge-granted-peer", false, true}, {"bridge-explicit-none", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newParticipantFilterStartup(t, tc.deny, tc.direct)
				requireConfiguredSendScope(t, f.server.DeliveryGraph().Stage2FilterFor(f.proc.Name()), tc.deny)
				f.server.sendPostStartupToAll()
				synctest.Wait()
				select {
				case filter := <-f.atStart:
					requireConfiguredSendScope(t, filter, tc.deny)
					if tc.deny {
						require.Equal(t, 1, f.receipts, "the unchanged deny at configure already counted as this connection's receipt")
					}
				default:
					t.Fatal("post-startup did not reach the plugin")
				}
			})
		})
	}
}

// VALIDATES: a delayed post-swap publication cannot undo a newer delivery
// to the SDK. The central graph and the participant's actual view must agree.
// PREVENTS: an old unresolved address being restored after startup or reload.
func TestParticipantFilterIgnoresObsoletePublication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newParticipantFilterStartup(t, false, false)
		f.server.RefreshDeliveryGraph()
		synctest.Wait()
		requireConfiguredSendScope(t, f.api.ParticipantFilter(), false)

		// Resume the first publisher after the second has installed and
		// delivered its graph. This is the continuation outside the swap lock.
		f.server.publishDeliveryGraphPostSwap(graphNS, f.oldGraph)
		synctest.Wait()
		requireConfiguredSendScope(t, f.server.DeliveryGraph().Stage2FilterFor(f.proc.Name()), false)
		requireConfiguredSendScope(t, f.api.ParticipantFilter(), false)
	})
}

// The ordinary SDK handler may make an engine call while the engine awaits
// post-startup. The refusal identifies the engine operation that answered.
func TestParticipantFilterPostStartupNestedEngineCall(t *testing.T) {
	for _, transport := range []string{"socket", "bridge"} {
		t.Run(transport, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newParticipantFilterStartup(t, false, transport == "bridge")
				nested := make(chan error, 1)
				f.api.OnAllPluginsReady(func() error {
					_, _, err := f.api.StateGet(f.server.ctx, zefs.KeyOSPFAuthBootCount.Key())
					nested <- err
					return nil
				})
				f.server.sendPostStartupToAll()
				synctest.Wait()
				select {
				case err := <-nested:
					require.ErrorContains(t, err, "holds no grant")
				default:
					t.Fatal("nested SDK request did not receive the engine's ownership decision")
				}
			})
		})
	}
}
