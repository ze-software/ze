// Design: docs/architecture/api/process-protocol.md -- independent post-startup delivery
// Related: participant_filter_startup_test.go -- SDK observation at startup

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const filterPostStartup = "ze-plugin-callback:post-startup"

// This protocol peer deliberately holds individual responses. It tests the
// engine's guarantees independently of the SDK's serial callback loop.
type controlledFilterPeer struct {
	proc   *process.Process
	mux    *rpc.MuxConn
	bridge *rpc.DirectBridge
}

type controlledFilterRequest struct {
	method string
	params json.RawMessage
	answer func(error)
}

func newFilterAdmissionServer(t *testing.T) *Server {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{ctx: ctx, config: &ServerConfig{}, registry: plugin.NewPluginRegistry()}
	s.procManager.Store(process.NewProcessManager(nil))
	t.Cleanup(func() {
		cancel()
		s.stopParticipantFilterPushWorker()
		withdrawPluginProfileServer(s)
	})
	return s
}

func newControlledFilterPeer(t *testing.T, s *Server, name string) *controlledFilterPeer {
	t.Helper()
	conn, mux := newDriverPipe(t)
	proc := process.NewProcess(plugin.PluginConfig{Name: name})
	proc.SetStage(plugin.StageConfig)
	proc.SetRunning(true)
	proc.SetConn(conn)
	proc.SetRegistration(&plugin.PluginRegistration{Done: true, Sends: []rpc.MessageSendDecl{{Message: "cli:send bgp"}}})
	require.NoError(t, s.procManager.Load().Add(keytest.Default(name), proc))
	return &controlledFilterPeer{proc: proc, mux: mux}
}

func (p *controlledFilterPeer) take(t *testing.T, method string) controlledFilterRequest {
	t.Helper()
	synctest.Wait()
	var request controlledFilterRequest
	if p.bridge != nil {
		select {
		case cb := <-p.bridge.CallbackCh():
			request = controlledFilterRequest{cb.Method, cb.Params, func(err error) {
				cb.Result <- rpc.BridgeCallbackResult{Err: err}
			}}
		default:
			t.Fatalf("bridge endpoint %s did not receive %s", p.proc.Name(), method)
		}
	} else {
		select {
		case req := <-p.mux.Requests():
			request = controlledFilterRequest{req.Method, req.Params, func(err error) {
				if err != nil {
					require.NoError(t, p.mux.SendError(t.Context(), req.ID, err.Error()))
					return
				}
				require.NoError(t, p.mux.SendOK(t.Context(), req.ID))
			}}
		default:
			t.Fatalf("socket endpoint %s did not receive %s", p.proc.Name(), method)
		}
	}
	require.Equal(t, method, request.method, "callback order for %s", p.proc.Name())
	return request
}

func (p *controlledFilterPeer) requireQuiet(t *testing.T) {
	t.Helper()
	synctest.Wait()
	if p.bridge != nil {
		select {
		case cb := <-p.bridge.CallbackCh():
			t.Fatalf("unexpected callback %s reached %s", cb.Method, p.proc.Name())
		default:
		}
		return
	}
	select {
	case req := <-p.mux.Requests():
		t.Fatalf("unexpected callback %s reached %s", req.Method, p.proc.Name())
	default:
	}
}

func (p *controlledFilterPeer) configure(t *testing.T, s *Server, direct bool) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- s.deliverConfigRPC(s.ctx, p.proc) }()
	p.take(t, "ze-plugin-callback:configure").answer(nil)
	require.NoError(t, <-done)
	if direct {
		p.bridge = rpc.NewDirectBridge()
		p.proc.Conn().SetBridge(p.bridge)
		p.bridge.SetReady()
		t.Cleanup(p.bridge.CloseCallbacks)
	}
}

func publishFilterPeer(t *testing.T, s *Server, name, addr string, revoke bool) {
	t.Helper()
	to := plugin.BusDirectionBlock{TargetsPresent: true, Targets: []string{filterPeerPath}}
	if revoke {
		to = plugin.BusDirectionBlock{TargetsPresent: true, TargetsNone: true}
	}
	s.SetBusConfig(plugin.BusConfig{Endpoints: map[string]plugin.BusBlock{
		name: {Send: to, Receive: plugin.BusDirectionBlock{AllowPresent: true, AllowNone: true}},
	}})
	require.NoError(t, s.SetDeliveryGraph(graphNS, []DeliveryPeer{
		{Path: filterPeerPath, Name: "granted", Addr: addr},
		{Path: "/" + graphNS + "/entry/other", Name: "other", Addr: "192.0.2.2"},
	}))
}

func (r controlledFilterRequest) requireScope(t *testing.T, deny bool) {
	t.Helper()
	var input rpc.ParticipantFilterInput
	require.NoError(t, json.Unmarshal(r.params, &input))
	requireConfiguredSendScope(t, input.Filter, deny)
}

// A supported endpoint that cannot apply an owed correction cannot start on
// Stage 2's stale scope. Legacy endpoints may decline the optional callback.
func TestParticipantFilterCorrectiveOutcome(t *testing.T) {
	for _, mode := range []string{"refused", "timeout", "cancel", "unknown method", "not-understood"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newFilterAdmissionServer(t)
				ctx, cancel := context.WithCancel(s.ctx)
				defer cancel()
				s.ctx = ctx
				p := newControlledFilterPeer(t, s, "corrective")
				publishFilterPeer(t, s, p.proc.Name(), "", false)
				p.configure(t, s, false)
				publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", false)
				p.proc.SetStage(plugin.StageRunning)
				s.sendPostStartupTo(p.proc)
				filter := p.take(t, rpc.MethodParticipantFilter)
				filter.requireScope(t, false)
				switch mode {
				case "timeout":
					// All goroutines block on the unanswered RPC. The bubble's
					// virtual clock therefore reaches the production deadline.
					s.wg.Wait()
				case "cancel":
					cancel()
					s.wg.Wait()
				default:
					filter.answer(errors.New(mode))
				}
				if mode == "unknown method" || mode == "not-understood" {
					p.take(t, filterPostStartup).answer(nil)
					s.wg.Wait()
					require.Equal(t, process.PostStartupDelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
					return
				}
				s.wg.Wait()
				p.requireQuiet(t)
				record := p.proc.DoctorRecord(time.Now())
				require.NotEqual(t, process.PostStartupDelivered, record.PostStartup)
				if mode != "cancel" {
					require.Equal(t, process.PostStartupUndelivered, record.PostStartup)
					require.NotEmpty(t, record.PostStartupError)
				}
			})
		})
	}
}

// A scoped client that already received a concrete grant must never interpret
// a missing projection as an unrestricted filter or start on the old grant.
func TestParticipantFilterMissingScopedProjection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newFilterAdmissionServer(t)
		p := newControlledFilterPeer(t, s, "lost-projection")
		publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", false)
		requireConfiguredSendScope(t, s.DeliveryGraph().Stage2FilterFor(p.proc.Name()), false)
		p.configure(t, s, false)
		s.SetBusConfig(plugin.BusConfig{})
		require.NoError(t, s.UpdateDeliveryGraphWithEndpoints(graphNS, nil, nil))
		require.Nil(t, s.DeliveryGraph().Stage2FilterFor(p.proc.Name()))
		p.proc.SetStage(plugin.StageRunning)
		s.sendPostStartupTo(p.proc)
		s.wg.Wait()
		p.requireQuiet(t)
		require.Equal(t, process.PostStartupUndelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
	})
}

// VALIDATES: a plugin whose registration declares several participant nodes
// hosts them and holds no bus projection of its own, both in the graph compiled
// before its namespace is published and in the graph it then publishes.
// PREVENTS: Stage 2 recording a scope from the namespace-less graph, which the
// host's own first publication lacks, so that its post-startup callback is
// refused as a lost projection on every boot.
func TestParticipantFilterParticipantHostHasNoProjection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		snap := registry.Snapshot()
		registry.Reset()
		t.Cleanup(func() { registry.Restore(snap) })
		sends := []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}}
		require.NoError(t, registry.Register(registry.Registration{
			Name:        graphNS,
			Description: "participant host test plugin",
			ParticipantNodes: []rpc.ParticipantNodeDecl{
				{SchemaPath: "/" + graphNS + "/group"},
				{SchemaPath: "/" + graphNS + "/entry"},
			},
			Sends:      sends,
			RunEngine:  func(net.Conn) int { return 0 },
			CLIHandler: func([]string) int { return 0 },
		}))

		s := newFilterAdmissionServer(t)
		conn, mux := newDriverPipe(t)
		proc := process.NewProcess(plugin.PluginConfig{Name: graphNS, CompiledPlugin: graphNS})
		require.Equal(t, graphNS, proc.RegistrationName(), "the process must run the registered host")
		proc.SetStage(plugin.StageConfig)
		proc.SetRunning(true)
		proc.SetConn(conn)
		proc.SetRegistration(&plugin.PluginRegistration{Done: true, Sends: sends})
		require.NoError(t, s.procManager.Load().Add(keytest.Default(graphNS), proc))
		p := &controlledFilterPeer{proc: proc, mux: mux}

		// Stage 2 runs before the host publishes, so the graph has no namespace.
		require.Empty(t, s.DeliveryGraph().namespace)
		configured := make(chan error, 1)
		go func() { configured <- s.deliverConfigRPC(s.ctx, p.proc) }()
		configure := p.take(t, "ze-plugin-callback:configure")
		var input rpc.ConfigureInput
		require.NoError(t, json.Unmarshal(configure.params, &input))
		require.Nil(t, input.ParticipantFilter, "a participant host is no endpoint, so Stage 2 hands it no scope")
		configure.answer(nil)
		require.NoError(t, <-configured)

		// The host's own configure publishes the first graph of its namespace.
		require.NoError(t, s.SetDeliveryGraph(graphNS, []DeliveryPeer{
			{Path: filterPeerPath, Name: "granted", Addr: "192.0.2.1"},
		}))
		require.Nil(t, s.DeliveryGraph().Stage2FilterFor(graphNS))

		p.proc.SetStage(plugin.StageRunning)
		s.sendPostStartupTo(p.proc)
		p.take(t, filterPostStartup).answer(nil)
		s.wg.Wait()
		require.Equal(t, process.PostStartupDelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
	})
}

// VALIDATES: an external plugin whose Stage 1 registration declares several
// participant nodes hosts them as a compiled-in one does: no projection of its
// own in the graph compiled before its namespace is published, and none in the
// graph it then publishes.
// PREVENTS: an external participant host compiled as /bus/endpoint/<name>
// before its first publication, so that Stage 2 records a scope the published
// graph lacks and its post-startup callback is refused as a lost projection.
//
// MUTATION: drop the live-registration arm of the host check in
// busEndpointInputs. Stage 2 then hands the host a participant filter.
func TestParticipantFilterExternalParticipantHostHasNoProjection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newFilterAdmissionServer(t)
		conn, mux := newDriverPipe(t)
		proc := process.NewProcess(plugin.PluginConfig{Name: graphNS})
		require.Empty(t, proc.RegistrationName(), "the process must run an external program")
		proc.SetStage(plugin.StageConfig)
		proc.SetRunning(true)
		proc.SetConn(conn)
		proc.SetRegistration(&plugin.PluginRegistration{
			Done:  true,
			Sends: []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}},
			ParticipantNodes: []rpc.ParticipantNodeDecl{
				{SchemaPath: "/" + graphNS + "/group"},
				{SchemaPath: "/" + graphNS + "/entry"},
			},
		})
		require.NoError(t, s.procManager.Load().Add(keytest.Default(graphNS), proc))
		p := &controlledFilterPeer{proc: proc, mux: mux}

		// Stage 2 runs before the host publishes, so the graph has no namespace.
		require.Empty(t, s.DeliveryGraph().namespace)
		configured := make(chan error, 1)
		go func() { configured <- s.deliverConfigRPC(s.ctx, p.proc) }()
		configure := p.take(t, "ze-plugin-callback:configure")
		var input rpc.ConfigureInput
		require.NoError(t, json.Unmarshal(configure.params, &input))
		require.Nil(t, input.ParticipantFilter, "a participant host is no endpoint, so Stage 2 hands it no scope")
		configure.answer(nil)
		require.NoError(t, <-configured)

		// The host's own configure publishes the first graph of its namespace.
		require.NoError(t, s.SetDeliveryGraph(graphNS, []DeliveryPeer{
			{Path: filterPeerPath, Name: "granted", Addr: "192.0.2.1"},
		}))
		require.Nil(t, s.DeliveryGraph().Stage2FilterFor(graphNS))

		p.proc.SetStage(plugin.StageRunning)
		s.sendPostStartupTo(p.proc)
		p.take(t, filterPostStartup).answer(nil)
		s.wg.Wait()
		require.Equal(t, process.PostStartupDelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
	})
}

// VALIDATES: before a participant host's first publication, a reception of a
// message only the host's participants send compiles dormant, naming "no
// sender registered for message", as it does while the host has no
// participant configured; the host's first publication supplies the sender,
// and an edge from its participant then serves the reception.
// PREVENTS: a phantom /bus/endpoint/<host> sender that the published graph no
// longer holds, and a reception left dormant after the host publishes.
//
// MUTATION: drop the compiled-host arm of the host check in busEndpointInputs.
// The host is then the endpoint /bus/endpoint/<host>, a sender before its
// first publication, and the reception is not dormant.
func TestParticipantHostReceptionWaitsForItsFirstPublication(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	msg := graphMsg(graphUpdate)
	sends := []rpc.MessageSendDecl{{Message: msg}}
	require.NoError(t, registry.Register(registry.Registration{
		Name:        graphNS,
		Description: "participant host test plugin",
		ParticipantNodes: []rpc.ParticipantNodeDecl{
			{SchemaPath: "/" + graphNS + "/group"},
			{SchemaPath: "/" + graphNS + "/entry"},
		},
		Sends:      sends,
		RunEngine:  func(net.Conn) int { return 0 },
		CLIHandler: func([]string) int { return 0 },
	}))

	s := newFilterAdmissionServer(t)
	host := process.NewProcess(plugin.PluginConfig{Name: graphNS, CompiledPlugin: graphNS})
	host.SetRegistration(&plugin.PluginRegistration{Done: true, Sends: sends})
	require.NoError(t, s.procManager.Load().Add(keytest.Default(graphNS), host))
	const receiver = "host-receiver"
	recv := process.NewProcess(plugin.PluginConfig{Name: receiver})
	recv.SetRegistration(&plugin.PluginRegistration{Done: true, Receives: []rpc.MessageReceiveDecl{{Message: msg}}})
	require.NoError(t, s.procManager.Load().Add(keytest.Default(receiver), recv))
	receiverPath := plugin.EndpointPath(receiver)

	s.RefreshDeliveryGraph()
	require.Empty(t, s.DeliveryGraph().namespace)
	before := s.DeliveryGraph().Compiled().Filter(receiverPath)
	require.NotNil(t, before, "the receiver must be compiled as an endpoint")
	require.True(t, slices.ContainsFunc(before.DormantReceptions, func(r BusDormantReception) bool {
		return r.Message == msg && r.Reason == "no sender registered for message"
	}), "before the host publishes, its participants are absent: %+v", before.DormantReceptions)

	require.NoError(t, s.SetDeliveryGraph(graphNS, []DeliveryPeer{
		{Path: filterPeerPath, Name: "granted", Addr: "192.0.2.1"},
	}))
	after := s.DeliveryGraph().Compiled()
	require.NotNil(t, after.Filter(receiverPath), "the receiver must stay compiled as an endpoint")
	require.Empty(t, after.Filter(receiverPath).DormantReceptions)
	require.True(t, slices.ContainsFunc(after.Edges(), func(e BusCompiledEdge) bool {
		return e.SenderPath == filterPeerPath && e.ReceiverPath == receiverPath && e.Message == msg
	}), "the published participant must serve the reception: %+v", after.Edges())
}

// Hold first configure's connection admission after its initial graph check.
// A later publisher can remove the endpoint from that graph without removing
// the configuration or Stage 1 declarations which still constrain the peer.
func TestParticipantFilterFirstConfigureMissingProjection(t *testing.T) {
	for _, mode := range []string{"scoped", "no-bus"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newFilterAdmissionServer(t)
				p := newControlledFilterPeer(t, s, "first-config")
				if mode == "scoped" {
					publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", false)
				} else {
					p.proc.SetRegistration(&plugin.PluginRegistration{Done: true})
					require.NoError(t, s.SetDeliveryGraph(graphNS, nil))
				}
				require.NotNil(t, s.DeliveryGraph().Stage2FilterFor(p.proc.Name()))
				entered, release := make(chan struct{}), make(chan struct{})
				go func() {
					_ = p.proc.WithParticipantFilter(s.ctx, p.proc.Conn(), func(*process.ParticipantFilterReceipt) error {
						close(entered)
						<-release
						return nil
					})
				}()
				<-entered
				configured := make(chan error, 1)
				go func() { configured <- s.deliverConfigRPC(s.ctx, p.proc) }()
				synctest.Wait()
				peers := s.DeliveryGraph().disseminationPeers
				require.NoError(t, s.UpdateDeliveryGraphWithEndpoints(graphNS, peers, nil))
				require.Nil(t, s.DeliveryGraph().Stage2FilterFor(p.proc.Name()))
				close(release)
				synctest.Wait()

				select {
				case err := <-configured:
					require.Equal(t, "scoped", mode, "the no-bus participant must still configure")
					require.Error(t, err, "a scoped configure without a projection needs a refusal")
					require.NotEqual(t, process.PostStartupDelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
					return
				default:
				}
				configure := p.take(t, "ze-plugin-callback:configure")
				var input rpc.ConfigureInput
				require.NoError(t, json.Unmarshal(configure.params, &input))
				if mode == "scoped" {
					// A repair may rebuild the actual configured peer, provided
					// its complete effective grant is delivered to the client.
					requireConfiguredSendScope(t, input.ParticipantFilter, false)
				}
				configure.answer(nil)
				require.NoError(t, <-configured)
				p.proc.SetStage(plugin.StageRunning)
				s.sendPostStartupTo(p.proc)
				p.take(t, filterPostStartup).answer(nil)
				s.wg.Wait()
				require.Equal(t, process.PostStartupDelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
			})
		})
	}
}

// Once the endpoint has started, a delayed but successful live receipt must
// release the current scope on that same connection, including revocation.
func TestParticipantFilterLateLiveReceiptDeliversCurrentGrant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newFilterAdmissionServer(t)
		p := newControlledFilterPeer(t, s, "late-live")
		publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", true)
		p.configure(t, s, false)
		p.proc.SetStage(plugin.StageRunning)
		s.sendPostStartupTo(p.proc)
		p.take(t, filterPostStartup).answer(nil)
		s.wg.Wait()
		publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", false)
		grant := p.take(t, rpc.MethodParticipantFilter)
		grant.requireScope(t, false)
		// The bubble advances past the live waiter's real deadline while
		// keeping the socket and its as-yet-unanswered grant alive.
		<-time.After(participantFilterPushTimeout + time.Nanosecond)
		publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", true)
		p.requireQuiet(t)
		grant.answer(nil)
		revoke := p.take(t, rpc.MethodParticipantFilter)
		revoke.requireScope(t, true)
		revoke.answer(nil)
		p.requireQuiet(t)
		require.Equal(t, process.PostStartupDelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
	})
}

// A grant is already on the wire to this process when the operator revokes
// it. Its late receipt cannot admit startup until the process applies deny.
func TestParticipantFilterRevokedDuringCorrection(t *testing.T) {
	for _, transport := range []string{"socket", "bridge"} {
		t.Run(transport, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newFilterAdmissionServer(t)
				p := newControlledFilterPeer(t, s, "revoked")
				publishFilterPeer(t, s, p.proc.Name(), "", false)
				p.configure(t, s, transport == "bridge")
				publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", false)
				p.proc.SetStage(plugin.StageRunning)
				s.sendPostStartupTo(p.proc)
				grant := p.take(t, rpc.MethodParticipantFilter)
				grant.requireScope(t, false)
				publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", true)
				p.requireQuiet(t)
				grant.answer(nil)
				revoke := p.take(t, rpc.MethodParticipantFilter)
				revoke.requireScope(t, true)
				p.requireQuiet(t)
				revoke.answer(nil)
				p.take(t, filterPostStartup).answer(nil)
				s.wg.Wait()
				p.requireQuiet(t)
			})
		})
	}
}

// The old connection owes a response when its process is replaced. Even a
// byte-identical successful response cannot count as the successor's receipt.
func TestParticipantFilterReplacementOwnsItsReceipt(t *testing.T) {
	for _, replacement := range []string{"connection", "process"} {
		t.Run(replacement, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newFilterAdmissionServer(t)
				old := newControlledFilterPeer(t, s, "replaced")
				name := old.proc.Name()
				publishFilterPeer(t, s, name, "", false)
				old.configure(t, s, false)
				publishFilterPeer(t, s, name, "192.0.2.1", false)
				old.proc.SetStage(plugin.StageRunning)
				s.sendPostStartupTo(old.proc)
				obsolete := old.take(t, rpc.MethodParticipantFilter)
				obsolete.requireScope(t, false)
				if replacement == "connection" {
					next, _ := newDriverPipe(t)
					old.proc.SetConn(next)
					obsolete.answer(nil)
					s.wg.Wait()
					old.requireQuiet(t)
					require.NotEqual(t, process.PostStartupDelivered, old.proc.DoctorRecord(time.Now()).PostStartup)
					return
				}

				if err := s.procManager.Load().Remove(keytest.Default(name)); err != nil {
					t.Error(err)
				}
				next := newControlledFilterPeer(t, s, name)
				publishFilterPeer(t, s, name, "", false)
				next.configure(t, s, false)
				publishFilterPeer(t, s, name, "192.0.2.1", false)
				next.proc.SetStage(plugin.StageRunning)
				obsolete.answer(nil)
				s.wg.Wait()
				old.requireQuiet(t)
				require.NotEqual(t, process.PostStartupDelivered, next.proc.DoctorRecord(time.Now()).PostStartup)
				s.sendPostStartupTo(next.proc)
				correction := next.take(t, rpc.MethodParticipantFilter)
				correction.requireScope(t, false)
				correction.answer(nil)
				next.take(t, filterPostStartup).answer(nil)
				s.wg.Wait()
				require.Equal(t, process.PostStartupDelivered, next.proc.DoctorRecord(time.Now()).PostStartup)
			})
		})
	}
	for _, held := range []string{rpc.MethodParticipantFilter, filterPostStartup} {
		for _, reply := range []string{"success", "failure"} {
			t.Run("connection-late/"+held+"/"+reply, func(t *testing.T) {
				testLateParticipantFilterReply(t, held, reply)
			})
		}
	}
}

// Cover a reconnect on the same Process with an outstanding old receipt.
// The successor must own its startup outcome before either old reply arrives.
func testLateParticipantFilterReply(t *testing.T, held, reply string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := newFilterAdmissionServer(t)
		old := newControlledFilterPeer(t, s, "reconnected")
		proc := old.proc
		publishFilterPeer(t, s, proc.Name(), "", false)
		old.configure(t, s, false)
		publishFilterPeer(t, s, proc.Name(), "192.0.2.1", false)
		proc.SetStage(plugin.StageRunning)
		s.sendPostStartupTo(proc)
		request := old.take(t, rpc.MethodParticipantFilter)
		request.requireScope(t, false)
		if held == filterPostStartup {
			request.answer(nil)
			request = old.take(t, filterPostStartup)
		}

		conn, mux := newDriverPipe(t)
		proc.SetConn(conn)
		proc.SetStage(plugin.StageConfig)
		next := &controlledFilterPeer{proc: proc, mux: mux}
		next.configure(t, s, false)
		proc.SetStage(plugin.StageRunning)
		s.sendPostStartupTo(proc)
		next.take(t, filterPostStartup).answer(nil)
		synctest.Wait()
		require.Equal(t, process.PostStartupDelivered, proc.DoctorRecord(time.Now()).PostStartup)

		var lateErr error
		if reply == "failure" {
			lateErr = errors.New("old connection refused its callback")
		}
		request.answer(lateErr)
		s.wg.Wait()
		old.requireQuiet(t)
		next.requireQuiet(t)
		record := proc.DoctorRecord(time.Now())
		require.Equal(t, process.PostStartupDelivered, record.PostStartup)
		require.Empty(t, record.PostStartupError)
	})
}

// Both callback transports can receive a new filter before returning from
// post-startup. The second peer has no bus declaration and can start while
// the first waits for its correction. Neither peer controls the other's RPC.
func TestParticipantFilterProgressDuringPostStartup(t *testing.T) {
	for _, transport := range []string{"socket", "bridge"} {
		t.Run(transport, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newFilterAdmissionServer(t)
				p := newControlledFilterPeer(t, s, "waiting")
				unscoped := newControlledFilterPeer(t, s, "independent")
				unscoped.proc.SetRegistration(&plugin.PluginRegistration{Done: true})
				publishFilterPeer(t, s, p.proc.Name(), "", false)
				noBus := s.DeliveryGraph().Stage2FilterFor(unscoped.proc.Name())
				require.NotNil(t, noBus)
				require.Empty(t, noBus.SendRules)
				require.Empty(t, noBus.ReceiveRules)
				unscoped.configure(t, s, false)
				p.configure(t, s, transport == "bridge")
				publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", false)
				p.proc.SetStage(plugin.StageRunning)
				unscoped.proc.SetStage(plugin.StageRunning)
				s.sendPostStartupToAll()
				grant := p.take(t, rpc.MethodParticipantFilter)
				grant.requireScope(t, false)
				unscoped.take(t, filterPostStartup).answer(nil)
				synctest.Wait()
				require.Equal(t, process.PostStartupDelivered, unscoped.proc.DoctorRecord(time.Now()).PostStartup)
				grant.answer(nil)
				started := p.take(t, filterPostStartup)
				publishFilterPeer(t, s, p.proc.Name(), "192.0.2.1", true)
				revoke := p.take(t, rpc.MethodParticipantFilter)
				revoke.requireScope(t, true)
				revoke.answer(nil)
				started.answer(nil)
				s.wg.Wait()
				require.Equal(t, process.PostStartupDelivered, p.proc.DoctorRecord(time.Now()).PostStartup)
			})
		})
	}
}
