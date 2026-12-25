package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	compiledWaiter = "compiled-peers-wait"
	forkedWaiter   = "forked-peers-wait"
	waitingFilter  = "lists"
	plainFilter    = "plain"
)

// waitingFilters declares one filter that holds its peers back and one that
// does not.
func waitingFilters() []rpc.FilterDecl {
	return []rpc.FilterDecl{
		{Name: waitingFilter, Direction: rpc.FilterImport, PeersWait: true},
		{Name: plainFilter, Direction: rpc.FilterImport},
	}
}

// startPeersWaitServer runs a real plugin server with one compiled-in plugin
// that went through Stage 1 on the SDK and answers peer-ready with answer.
func startPeersWaitServer(t *testing.T, answer func(*sdk.PeerReadyInput) *sdk.PeerReadyOutput) *pluginserver.Server {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	previous := registry.SetFilterDeclarationCheck(func(string, []registry.DeclaredFilter) error { return nil })
	t.Cleanup(func() { registry.SetFilterDeclarationCheck(previous) })

	require.NoError(t, registry.Register(registry.Registration{
		Name:        compiledWaiter,
		Description: "test filter plugin that holds its peers back",
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(compiledWaiter, conn)
			defer p.Close() //nolint:errcheck // Test connection teardown.
			p.OnPeerReady(answer)
			if err := p.Run(context.Background(), &sdk.Registration{Filters: waitingFilters()}); err != nil {
				return 1
			}
			return 0
		},
	}))

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins: []plugin.PluginConfig{{
			Name: compiledWaiter, Internal: true, Run: "ze." + compiledWaiter, Encoder: plugin.EncodingJSON,
		}},
		ConfigNeedHolds: config.ConfigNeedHolds(map[string]any{}),
	}, nil)
	require.NoError(t, err)
	srv.SetProcessSpawner(&openObserverSpawner{ctx: ctx})
	require.NoError(t, srv.StartWithContext(ctx))
	t.Cleanup(srv.Stop)
	require.NoError(t, srv.WaitForStartupComplete(ctx))
	return srv
}

// addForkedWaiter adds a running foreign plugin on the socket transport.
// serve answers each request it is sent; a nil serve reads and never answers.
// connected false leaves the process with no connection.
func addForkedWaiter(t *testing.T, srv *pluginserver.Server, connected bool, serve func(*rpc.MuxConn, *rpc.Request) error) {
	t.Helper()
	proc := process.NewProcess(plugin.PluginConfig{Name: forkedWaiter})
	proc.SetRegistration(&plugin.PluginRegistration{Name: forkedWaiter, Done: true, Filters: []plugin.FilterRegistration{
		{Name: waitingFilter, Direction: rpc.FilterImport, PeersWait: true},
	}})
	proc.SetStage(plugin.StageRunning)
	if connected {
		engineSide, pluginSide := net.Pipe()
		engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
		pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginSide, pluginSide))
		served := make(chan struct{})
		go func() {
			defer close(served)
			for req := range pluginMux.Requests() {
				if serve == nil {
					continue
				}
				if err := serve(pluginMux, req); err != nil {
					return
				}
			}
		}()
		t.Cleanup(func() {
			_ = pluginMux.Close()
			_ = engineMux.Close()
			<-served
		})
		proc.SetConn(plugipc.NewMuxPluginConn(engineMux))
	}
	require.NoError(t, srv.ProcessManager().Add(keytest.Default(forkedWaiter), proc))
}

func peerReadyQuestion(remoteAS uint32, filters ...PeerFilter) *PeerReadyQuestion {
	return &PeerReadyQuestion{
		Peer: "p1", Group: "ix", Address: netip.MustParseAddr("192.0.2.1"), RemoteAS: remoteAS, Filters: filters,
	}
}

// TestPeerReadyReachesCompiledInAndForkedPlugins proves the one question
// reaches a plugin on either transport and the answers join.
//
// VALIDATES: a compiled-in plugin and a forked one are each sent the peer's
// facts and their own waiting filters only; the peer starts when both say
// ready, needs its AS number when one does, and waits, with that plugin's own
// reason and fix, when one says so, whatever the order of the chain.
// PREVENTS: a transport on which the wait is never asked for, and a needs-as
// hiding a wait.
func TestPeerReadyReachesCompiledInAndForkedPlugins(t *testing.T) {
	type answers struct{ compiled, forked sdk.PeerReadyOutput }
	current := make(chan answers, 1)
	asked := make(chan sdk.PeerReadyInput, 2)
	peek := func() answers {
		a := <-current
		current <- a
		return a
	}

	srv := startPeersWaitServer(t, func(input *sdk.PeerReadyInput) *sdk.PeerReadyOutput {
		asked <- *input
		out := peek().compiled
		return &out
	})
	addForkedWaiter(t, srv, true, func(mux *rpc.MuxConn, req *rpc.Request) error {
		if req.Method != rpc.MethodPeerReady {
			return errors.New("unexpected request " + req.Method)
		}
		var input sdk.PeerReadyInput
		if err := json.Unmarshal(req.Params, &input); err != nil {
			return err
		}
		asked <- input
		return mux.SendResult(t.Context(), req.ID, peek().forked)
	})
	d := NewEventDispatcher(srv)

	ready := sdk.PeerReadyOutput{Answer: sdk.PeerReadyStart}
	needsAS := sdk.PeerReadyOutput{Answer: sdk.PeerReadyNeedsAS}
	wait := sdk.PeerReadyOutput{Answer: sdk.PeerReadyWait, Reason: "no list stored", Fix: "fetch the list"}
	for _, tc := range []struct {
		name string
		give answers
		want PeerReadiness
	}{
		{"both ready", answers{ready, ready}, PeerReadiness{Answer: rpc.PeerReadyStart}},
		{"compiled-in waits", answers{wait, ready}, PeerReadiness{rpc.PeerReadyWait, compiledWaiter, wait.Reason, wait.Fix}},
		{"forked waits", answers{ready, wait}, PeerReadiness{rpc.PeerReadyWait, forkedWaiter, wait.Reason, wait.Fix}},
		{"needs-as then ready", answers{needsAS, ready}, PeerReadiness{Answer: rpc.PeerReadyNeedsAS}},
		{"needs-as then wait", answers{needsAS, wait}, PeerReadiness{rpc.PeerReadyWait, forkedWaiter, wait.Reason, wait.Fix}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current <- tc.give
			got := d.PeerReady(t.Context(), peerReadyQuestion(0,
				PeerFilter{compiledWaiter, plainFilter},
				PeerFilter{compiledWaiter, waitingFilter},
				PeerFilter{forkedWaiter, waitingFilter}))
			<-current
			assert.Equal(t, tc.want, got)
			want := sdk.PeerReadyInput{Peer: "p1", Group: "ix", Address: "192.0.2.1", Filters: []string{waitingFilter}}
			assert.Equal(t, want, <-asked, "the compiled-in plugin's question")
			assert.Equal(t, want, <-asked, "the forked plugin's question")
		})
	}

	t.Run("no waiting filter asks nobody", func(t *testing.T) {
		got := d.PeerReady(t.Context(), peerReadyQuestion(65001, PeerFilter{compiledWaiter, plainFilter}))
		assert.Equal(t, PeerReadiness{Answer: rpc.PeerReadyStart}, got)
		assert.Empty(t, asked)
	})
}

// TestPluginPeersWait asks whether a plugin is known to hold peers back before
// the chain can name its filter.
//
// VALIDATES: a plugin that declared one waiting filter among others answers
// that its peers wait, a compiled-in plugin that never reached Stage 1 answers
// from its registration, and one with no waiting filter answers that they do
// not. A plugin that declared no filter, or that Ze does not know, answers
// declared=false.
// PREVENTS: a listen-range peer started before the question can be asked, or
// because Ze knows nothing about its plugin.
func TestPluginPeersWait(t *testing.T) {
	srv := startPeersWaitServer(t, func(*sdk.PeerReadyInput) *sdk.PeerReadyOutput {
		return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyStart}
	})
	register := func(name string, filters ...rpc.FilterDecl) {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        name,
			Description: "test filter plugin that never starts",
			CLIHandler:  func([]string) int { return 0 },
			RunEngine:   func(net.Conn) int { return 0 },
			Filters:     filters,
		}))
	}
	register("registered-peers-wait", rpc.FilterDecl{Name: "f", Direction: rpc.FilterImport, PeersWait: true})
	register("registered-peers-start", rpc.FilterDecl{Name: "f", Direction: rpc.FilterImport})
	register("registered-no-filter")

	type answer struct{ peersWait, declared bool }
	d := NewEventDispatcher(srv)
	for name, want := range map[string]answer{
		compiledWaiter:           {peersWait: true, declared: true},
		"registered-peers-wait":  {peersWait: true, declared: true},
		"registered-peers-start": {declared: true},
		"registered-no-filter":   {},
		"unknown-plugin":         {},
	} {
		var got answer
		got.peersWait, got.declared = d.PluginPeersWait(name)
		assert.Equal(t, want, got, name)
	}
}

// TestHoldForUndeclaredPluginNamesTheRepair reads the answer for a chain whose
// plugin declared nothing.
//
// VALIDATES: the peer waits, and the reason and the fix name the plugin.
// PREVENTS: a held peer that does not say which plugin to restart.
func TestHoldForUndeclaredPluginNamesTheRepair(t *testing.T) {
	assert.Equal(t, PeerReadiness{
		Answer: rpc.PeerReadyWait,
		Plugin: "lists",
		Reason: "filter plugin lists has declared no filter, so Ze cannot tell whether this peer may start",
		Fix:    "ze request plugin restart lists",
	}, HoldForUndeclaredPlugin("lists"))
}

// TestPeerReadyNoAnswerWaits proves everything but an answer makes the peer
// wait, with a reason naming the plugin and the command to run.
//
// VALIDATES: silence for rpc.PeerReadyTimeout, no connection, no running
// plugin, an error, a malformed answer, needs-as to a question that gave the AS
// number, and a filter nobody declared, all wait.
// PREVENTS: a peer starting unfiltered because its filter plugin broke. This is
// where peer-ready differs from validate-open.
func TestPeerReadyNoAnswerWaits(t *testing.T) {
	srv := startPeersWaitServer(t, func(*sdk.PeerReadyInput) *sdk.PeerReadyOutput {
		return &sdk.PeerReadyOutput{Answer: sdk.PeerReadyStart}
	})
	d := NewEventDispatcher(srv)
	raw := func(answer string) func(*rpc.MuxConn, *rpc.Request) error {
		return func(mux *rpc.MuxConn, req *rpc.Request) error {
			return mux.SendResult(t.Context(), req.ID, json.RawMessage(answer))
		}
	}

	for _, tc := range []struct {
		name      string
		connected bool
		serve     func(*rpc.MuxConn, *rpc.Request) error
		reason    string
	}{
		{"silence", true, nil, "did not answer in time"},
		{"no connection", false, nil, "has no connection to Ze"},
		{"an error", true, func(mux *rpc.MuxConn, req *rpc.Request) error {
			return mux.SendError(t.Context(), req.ID, "list store\nunreadable")
		}, `list store\nunreadable`},
		{"not JSON of an answer", true, raw(`"ready"`), "could not say"},
		{"an unknown word", true, raw(`{"answer":"yes"}`), "unknown peer-ready answer"},
		{"an empty answer", true, raw(`{}`), "the answer is missing"},
		{"a wait with no reason", true, raw(`{"answer":"wait"}`), "its reason is missing"},
		{"needs-as when the AS was given", true, raw(`{"answer":"needs-as"}`), "the question gave AS 65001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addForkedWaiter(t, srv, tc.connected, tc.serve)
			got := d.PeerReady(t.Context(), peerReadyQuestion(65001,
				PeerFilter{compiledWaiter, waitingFilter}, PeerFilter{forkedWaiter, waitingFilter}))
			assert.Equal(t, rpc.PeerReadyWait, got.Answer)
			assert.Equal(t, forkedWaiter, got.Plugin)
			assert.Contains(t, got.Reason, forkedWaiter)
			assert.Contains(t, got.Reason, tc.reason)
			assert.NotContains(t, got.Reason, "\n", "the reason is one line")
			assert.Equal(t, "ze request plugin restart "+forkedWaiter, got.Fix)
		})
	}

	t.Run("a filter nobody declared", func(t *testing.T) {
		got := d.PeerReady(t.Context(), peerReadyQuestion(65001, PeerFilter{"absent-plugin", "x"}))
		assert.Equal(t, rpc.PeerReadyWait, got.Answer)
		assert.Contains(t, got.Reason, "absent-plugin has not declared the filter x")
		assert.Equal(t, "ze request plugin restart absent-plugin", got.Fix)
	})

	t.Run("a plugin that stopped", func(t *testing.T) {
		pm := srv.ProcessManager()
		proc := pm.Get(keytest.Default(compiledWaiter))
		require.NotNil(t, proc)
		proc.SetStage(plugin.StageInit)
		t.Cleanup(func() { proc.SetStage(plugin.StageRunning) })
		got := d.PeerReady(t.Context(), peerReadyQuestion(65001, PeerFilter{compiledWaiter, waitingFilter}))
		assert.Equal(t, rpc.PeerReadyWait, got.Answer)
		assert.Contains(t, got.Reason, "is not running")
	})
}
