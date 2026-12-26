// Design: docs/architecture/api/commands.md -- per-command declarations: protocol providers (the bmp provider of show rib)
// Related: show_rib_provider.go -- bmpRIBProvider, registerBMPProviderAnswer, forwardBMPRIBProviderQuery
// Related: cmd_show.go -- engine-side RPC registration of request bmp rib provider-query
// Related: cmd_show_view.go -- show bmp | rib branch dispatching request bgp rib query-routes

package bmp

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: AC-10, AC-2, AC-3, AC-5 of spec-show-rib-6-bmp: bgp-bmp registers
// the bmp protocol provider on show rib from init() with protocol bmp, hidden
// RPC request bmp rib provider-query registered engine-side without a
// PluginCommand, the five BMP limit keys with their value kinds, BMP's views
// (status, summary, count, graph), empty Families (all registered BGP families
// accepted), and show rib row answer declarations (shape, columns, address
// fields).
// PREVENTS: show rib bmp reaching no provider, missing BMP keys/views,
// shadowing show rib shared views, or leaking BGP-only keys/views onto bmp.
func TestBMPProviderDeclared(t *testing.T) {
	provider, found := command.ProtocolProviderFor(ribProviderCommand, protocolBMP)
	require.True(t, found, "bgp-bmp must register the bmp provider of show rib")
	assert.Equal(t, ribProviderCommand, provider.Command)
	assert.Equal(t, protocolBMP, provider.Protocol)
	assert.Equal(t, cmdBMPRIBProviderQuery, provider.HiddenCommand)
	assert.Equal(t, "request bmp rib provider-query", provider.HiddenCommand)
	assert.Empty(t, provider.Families, "BMP carries BGP UPDATEs of any registered family, so its provider narrows none")

	kinds := make(map[string]string, len(provider.Keys))
	for _, key := range provider.Keys {
		kinds[key.Key] = key.Kind
	}
	assert.Equal(t, map[string]string{
		"peer":      "peer-selection",
		"asn":       "as-number",
		"path":      "rib-path-pattern",
		"regexp":    "as-path-regexp",
		"community": "community",
	}, kinds)
	assert.NotContains(t, kinds, "community-list", "community-list belongs to bgp, not bmp")
	assert.NotContains(t, kinds, "as-path-list", "as-path-list belongs to bgp, not bmp")

	views := make(map[string]command.PipeFilter, len(provider.Views))
	for _, view := range provider.Views {
		views[view.Name] = view
	}
	assert.ElementsMatch(t, []string{
		pipeOpStatus, pipeOpSummary, pipeOpCount, pipeOpGraph,
	}, slices.Collect(maps.Keys(views)), "the bmp provider declares exactly status, summary, count and graph")
	assert.True(t, views[pipeOpGraph].ReplacesAnswer, "| graph replaces the route rows")
	for _, shared := range []string{ribrows.ViewBest, ribrows.ViewHidden, ribrows.ViewECMP, ribrows.ViewTotals, ribrows.ViewHistogram} {
		assert.NotContains(t, views, shared, "%s is a shared view of show rib, not BMP's", shared)
	}
	for _, bgpOnly := range []string{"received", "advertised", "sent-received", "candidates", "reason", "adj-rib-in", "pre-policy", "cidr-only"} {
		assert.NotContains(t, views, bgpOnly, "%s belongs to bgp, not bmp", bgpOnly)
	}

	require.GreaterOrEqual(t, len(provider.Redirect), 4)
	assert.Equal(t, ribrows.KeyLongestMatch, provider.Redirect[0].Key)
	assert.Equal(t, ribrows.KeyExact, provider.Redirect[1].Key)
	assert.Equal(t, ribrows.KeyPrefix, provider.Redirect[2].Key)
	assert.Equal(t, valueKindIPPrefixFragment, provider.Redirect[2].Kind)
	assert.Equal(t, limitKeyASN, provider.Redirect[3].Key)
	assert.Equal(t, limitKeyPeer, provider.Redirect[len(provider.Redirect)-1].Key)

	var registrations []plugindispatch.RPCRegistration
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if reg.WireMethod == wireBMPRIBProviderQuery {
			registrations = append(registrations, reg)
		}
	}
	require.Len(t, registrations, 1, "request bmp rib provider-query must be registered once engine-side")
	assert.Empty(t, registrations[0].PluginCommand, "engine-side provider handler names no PluginCommand so it answers without bgp-bmp running")
	assert.NotNil(t, registrations[0].Handler)

	shape, declared := command.ShapeForCommand(cmdBMPRIBProviderQuery)
	require.True(t, declared, "bmp provider hidden command must declare its answer shape")
	assert.Equal(t, command.ShapeTab, shape)
	orders := command.ColumnsForCommand(cmdBMPRIBProviderQuery)
	require.Len(t, orders, 2, "one column order for route rows and one for | status")
	assert.Equal(t, command.ColumnOrder(ribrows.CoreColumns()), orders[0])
	assert.Equal(t, []string{fieldAddress, fieldPeer, ribrows.KeyNextHop}, command.AddressFieldsForCommand(cmdBMPRIBProviderQuery))
}

// VALIDATES: AC-12 and AC-4 of spec-show-rib-6-bmp: the engine-side handler of
// request bmp rib provider-query forwards request bgp rib query-routes with
// | limit protocol bmp followed by every received operation (| best, | hidden,
// | ecmp, | totals, shared keys, BMP keys, views) unchanged via
// ForwardToPluginWithPipe to bgp-rib with no bgp-bmp process registered, and
// never calls Dispatch or targets request bmp rib provider-query.
// PREVENTS: forwarding to the deleted show bgp rib, dropping shared views/keys,
// requiring a running bgp-bmp process, or recursing onto itself.
func TestBMPProviderQueryForwardsToRIB(t *testing.T) {
	cases := map[string][]command.PipeOperation{
		"bare":          nil,
		"best":          {{Name: ribrows.ViewBest}},
		"hidden":        {{Name: ribrows.ViewHidden}},
		"ecmp":          {{Name: ribrows.ViewECMP}},
		"totals":        {{Name: ribrows.ViewTotals}},
		"count":         {{Name: pipeOpCount}},
		"status":        {{Name: pipeOpStatus}},
		"summary":       {{Name: pipeOpSummary}},
		"histogram":     {{Name: ribrows.ViewHistogram}},
		"graph":         {{Name: pipeOpGraph}},
		"shared-keys":   {{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyFamily, "ipv4/unicast"}}, {Name: ribrows.OperationLimit, Args: []string{ribrows.KeyPrefix, "203.0.113."}}},
		"bmp-key-views": {{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.1"}}, {Name: pipeOpCount}},
	}
	names := slices.Sorted(maps.Keys(cases))

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	d := srv.Dispatcher()
	// The package's init() already registered the hidden RPC on the server's
	// dispatcher; verify it is present, no plugin can shadow it, and the handler
	// forwards to bgp-rib rather than calling Dispatch.
	require.NotNil(t, d.Lookup(cmdBMPRIBProviderQuery), "init() must register %s as a builtin RPC", cmdBMPRIBProviderQuery)

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() { _ = engineSide.Close(); _ = pluginSide.Close() })
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { _ = engineMux.Close() })
	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginSide, pluginSide))
	t.Cleanup(func() { _ = pluginMux.Close() })

	// Only bgp-rib is registered; no bgp-bmp process exists on the server (AC-12).
	ribProc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	ribProc.SetConn(ipc.NewMuxPluginConn(engineMux))
	ribProc.SetRunning(true)
	results := d.Registry().Register(ribProc, []plugindispatch.CommandDef{{Name: cmdBGPRIBQueryRoutes}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	// Confirm no plugin may hold request bmp rib provider-query.
	conflict := d.Registry().Register(ribProc, []plugindispatch.CommandDef{{Name: cmdBMPRIBProviderQuery}})
	require.Len(t, conflict, 1)
	assert.False(t, conflict[0].OK, "no plugin may hold %s", cmdBMPRIBProviderQuery)
	assert.Contains(t, conflict[0].Error, "conflicts with builtin")

	captured := make([]rpc.ExecuteCommandInput, len(names))
	done := make(chan error, 1)
	go func() {
		for i := range names {
			readCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			req, readErr := readBMPTestMuxRequest(readCtx, pluginMux)
			cancel()
			if readErr != nil {
				done <- readErr
				return
			}
			var input rpc.ExecuteCommandInput
			if unmarshalErr := json.Unmarshal(req.Params, &input); unmarshalErr != nil {
				done <- unmarshalErr
				return
			}
			captured[i] = input
			writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			writeErr := rpc.WriteDocumentAnswer(pluginMux.AnswerWriter(writeCtx), req.ID, rpc.AnswerTail{}, json.RawMessage(`{"routes":[]}`))
			cancel()
			if writeErr != nil {
				done <- writeErr
				return
			}
		}
		done <- nil
	}()

	for i, name := range names {
		ops := cases[name]
		ctx := &plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}
		validated, valErr := command.ValidateArgs(nil, nil, nil)
		require.NoError(t, valErr)
		resp, callErr := forwardBMPRIBProviderQuery(ctx, validated.WithPipeOperations(ops))
		require.NoError(t, callErr, name)
		require.NotNil(t, resp, name)
		assert.Equal(t, plugin.StatusDone, resp.Status, name)

		wantPipe := make([]rpc.PipeOperation, 0, len(ops)+1)
		wantPipe = append(wantPipe, rpc.PipeOperation{
			Name: ribrows.OperationLimit,
			Args: []string{ribrows.KeyProtocol, protocolBMP},
		})
		for _, op := range ops {
			wantPipe = append(wantPipe, rpc.PipeOperation{Name: op.Name, Args: op.Args})
		}
		assert.Equal(t, cmdBGPRIBQueryRoutes, captured[i].Command, "%s must target %s", name, cmdBGPRIBQueryRoutes)
		assert.Empty(t, captured[i].Args, "%s must forward no positional args", name)
		assert.Equal(t, wantPipe, captured[i].Pipe, "%s must forward | limit protocol bmp followed by every received op unchanged", name)
	}
	require.NoError(t, <-done)

	// Without bgp-rib registered, the handler refuses naming query-routes and
	// never names request bmp rib provider-query.
	emptySrv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	validated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	_, err = forwardBMPRIBProviderQuery(&plugindispatch.CommandContext{Server: emptySrv, Sender: plugin.OperatorSender()}, validated)
	require.ErrorIs(t, err, plugindispatch.ErrUnknownCommand)
	assert.Contains(t, err.Error(), cmdBGPRIBQueryRoutes)
	assert.NotContains(t, err.Error(), cmdBMPRIBProviderQuery)
}

func readBMPTestMuxRequest(ctx context.Context, mux *rpc.MuxConn) (*rpc.Request, error) {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-mux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// VALIDATES: AC-11 of spec-show-rib-6-bmp: bmpBusSends declares
// cli:request bgp rib query-routes and no cli:show bgp rib, and the compiled
// plugin registry holds the same sends list.
// PREVENTS: a stale cli:show bgp rib grant surviving or bgp-bmp lacking the
// send grant required for show bmp | rib.
func TestBMPBusSendsQueryRoutes(t *testing.T) {
	wantSend := events.NamespaceCLI + ":" + cmdBGPRIBQueryRoutes
	deletedSend := events.NamespaceCLI + ":show bgp rib"

	sends := bmpBusSends()
	var messages []string
	for _, decl := range sends {
		messages = append(messages, decl.Message)
	}
	assert.Contains(t, messages, wantSend, "bmpBusSends must declare %s", wantSend)
	assert.NotContains(t, messages, deletedSend, "bmpBusSends must not retain deleted %s", deletedSend)
	for _, msg := range messages {
		assert.False(t, strings.Contains(msg, "show bgp rib"), "bmpBusSends must not mention show bgp rib: %s", msg)
	}

	reg := registry.Lookup(bmpPluginName)
	require.NotNil(t, reg, "bgp-bmp must be registered")
	assert.Equal(t, sends, reg.Sends, "registry Sends must match bmpBusSends()")
}

// VALIDATES: AC-6 of spec-show-rib-6-bmp: the | rib branch of show bmp
// dispatches request bgp rib query-routes for protocol bmp via
// DispatchCommandArgs, and never dispatches a show bgp rib line, a show rib
// line, or request bmp rib provider-query.
// PREVENTS: show bmp | rib dispatching a deleted command or recursing back
// onto bgp-bmp's own provider.
func TestBMPRIBBranchQueriesRIB(t *testing.T) {
	type call struct {
		cmd  string
		args []string
		peer string
	}
	var dispatched []call
	const sampleAnswer = `{"routes":[{"prefix":"203.0.113.0/24","family":"ipv4/unicast","protocol":"bmp","selected":false}]}`

	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchCommandArgs(func(_ context.Context, cmd string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
		dispatched = append(dispatched, call{cmd: cmd, args: slices.Clone(args), peer: peer})
		return &rpc.DispatchCommandOutput{
			Status: statusDone,
			Data:   json.RawMessage(sampleAnswer),
		}, nil
	})
	bridge.SetReady()

	pluginSide, engineSide := net.Pipe()
	t.Cleanup(func() { _ = pluginSide.Close(); _ = engineSide.Close() })

	bp := &bmpPlugin{
		plugin: sdk.NewWithConn(bmpPluginName, rpc.NewBridgedConn(pluginSide, bridge)),
		state:  newBMPState(),
		stopCh: make(chan struct{}),
	}

	status, data, err := bp.handleCommand(cmdShowBMP, nil, bmpBranchPipe(branchRIB))
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	assert.JSONEq(t, sampleAnswer, string(marshalAny(data)))

	require.Len(t, dispatched, 1, "show bmp | rib must dispatch once")
	got := dispatched[0]
	assert.Equal(t, cmdBGPRIBQueryRoutes, got.cmd)
	assert.Equal(t, []string{ribrows.KeyProtocol, protocolBMP}, got.args)
	assert.Empty(t, got.peer)
	assert.NotContains(t, got.cmd, "show bgp rib", "must not dispatch deleted show bgp rib")
	assert.NotContains(t, got.cmd, "show rib", "must not dispatch show rib")
	assert.NotContains(t, got.cmd, cmdBMPRIBProviderQuery, "must not dispatch provider hidden RPC")

	// Propagates dispatch errors cleanly.
	errBridge := rpc.NewDirectBridge()
	errBridge.SetDispatchCommandArgs(func(_ context.Context, _ string, _ []string, _ string) (*rpc.DispatchCommandOutput, error) {
		return nil, errors.New("bgp-rib unavailable")
	})
	errBridge.SetReady()
	errPluginSide, errEngineSide := net.Pipe()
	t.Cleanup(func() { _ = errPluginSide.Close(); _ = errEngineSide.Close() })
	bpErr := &bmpPlugin{
		plugin: sdk.NewWithConn(bmpPluginName, rpc.NewBridgedConn(errPluginSide, errBridge)),
		state:  newBMPState(),
		stopCh: make(chan struct{}),
	}
	errStatus, _, dispatchErr := bpErr.handleCommand(cmdShowBMP, nil, bmpBranchPipe(branchRIB))
	assert.Equal(t, statusError, errStatus)
	require.Error(t, dispatchErr)
	assert.Contains(t, dispatchErr.Error(), "bgp-rib unavailable")
}

// VALIDATES: code-1 — forwardBMPRIBProviderQuery resolves `| limit asn <ASN>`
// against bgp-bmp's `show bmp | get peers` (including pre-policy and
// post-policy feeds, multiple peers sharing an AS, `!` negation, RFC 5396
// asdot notation, `| limit peer` + `| limit asn` intersection, and empty
// sentinel when zero peers match or when bgp-bmp is not running) while making
// zero calls to bgp-bmp when `| limit asn` is absent.
// PREVENTS: `show rib bmp | limit asn <ASN>` returning 0 routes because
// bgp-rib lacks BMP monitored-peer AS metadata.
func TestBMPProviderLimitASNResolvesPeersAndFeeds(t *testing.T) {
	peersPayload := map[string]any{
		branchPeers: []monitoredPeer{
			{
				Router:  "192.0.2.1:11019",
				RIBPeer: "192.0.2.1:11019:10.0.0.1",
				RIBFeeds: []ribFeedKey{
					{Feed: ribFeedAdjRIBInPrePolicy, RIBPeer: "192.0.2.1:11019:10.0.0.1"},
					{Feed: ribFeedAdjRIBInPostPolicy, RIBPeer: "192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy"},
				},
				PeerAS: 65001,
				IsUp:   true,
			},
			{
				Router:  "192.0.2.1:11019",
				RIBPeer: "192.0.2.1:11019:10.0.0.2",
				PeerAS:  65001,
				IsUp:    true,
			},
			{
				Router:  "192.0.2.1:11019",
				RIBPeer: "192.0.2.1:11019:10.0.0.3",
				PeerAS:  65002,
				IsUp:    true,
			},
			{
				Router:  "192.0.2.1:11019",
				RIBPeer: "192.0.2.1:11019:10.0.0.4",
				PeerAS:  65546, // 1.10 in asdot
				IsUp:    true,
			},
		},
	}
	peersJSON, err := json.Marshal(peersPayload)
	require.NoError(t, err)

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	d := srv.Dispatcher()

	// Register mock bgp-rib.
	ribEngineSide, ribPluginSide := net.Pipe()
	t.Cleanup(func() { _ = ribEngineSide.Close(); _ = ribPluginSide.Close() })
	ribEngineMux := rpc.NewMuxConn(rpc.NewConn(ribEngineSide, ribEngineSide))
	t.Cleanup(func() { _ = ribEngineMux.Close() })
	ribPluginMux := rpc.NewMuxConn(rpc.NewConn(ribPluginSide, ribPluginSide))
	t.Cleanup(func() { _ = ribPluginMux.Close() })
	ribProc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	ribProc.SetConn(ipc.NewMuxPluginConn(ribEngineMux))
	ribProc.SetRunning(true)
	require.True(t, d.Registry().Register(ribProc, []plugindispatch.CommandDef{{Name: cmdBGPRIBQueryRoutes}})[0].OK)

	// Register mock bgp-bmp serving `show bmp`.
	bmpEngineSide, bmpPluginSide := net.Pipe()
	t.Cleanup(func() { _ = bmpEngineSide.Close(); _ = bmpPluginSide.Close() })
	bmpEngineMux := rpc.NewMuxConn(rpc.NewConn(bmpEngineSide, bmpEngineSide))
	t.Cleanup(func() { _ = bmpEngineMux.Close() })
	bmpPluginMux := rpc.NewMuxConn(rpc.NewConn(bmpPluginSide, bmpPluginSide))
	t.Cleanup(func() { _ = bmpPluginMux.Close() })
	bmpProc := process.NewProcess(plugin.PluginConfig{Name: bmpPluginName})
	bmpProc.SetConn(ipc.NewMuxPluginConn(bmpEngineMux))
	bmpProc.SetRunning(true)
	require.True(t, d.Registry().Register(bmpProc, []plugindispatch.CommandDef{{Name: cmdShowBMP}})[0].OK)

	type tc struct {
		name     string
		ops      []command.PipeOperation
		wantPipe []rpc.PipeOperation
	}
	cases := []tc{
		{
			name: "matching ASN includes all peers and pre+post policy feeds",
			ops: []command.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "65001"}},
			},
			wantPipe: []rpc.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, protocolBMP}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.1"}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy"}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.2"}},
			},
		},
		{
			name: "limit asn intersected with limit peer keeps only matching key",
			ops: []command.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy"}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "65001"}},
				{Name: pipeOpCount},
			},
			wantPipe: []rpc.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, protocolBMP}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy"}},
				{Name: pipeOpCount},
			},
		},
		{
			name: "disjoint limit peer and limit asn sends unmatchable sentinel",
			ops: []command.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.3"}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "65001"}},
				{Name: ribrows.ViewTotals},
			},
			wantPipe: []rpc.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, protocolBMP}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, bmpNoMatchingPeerSentinel}},
				{Name: ribrows.ViewTotals},
			},
		},
		{
			name: "unmatched ASN sends unmatchable sentinel",
			ops: []command.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "65999"}},
				{Name: pipeOpStatus},
			},
			wantPipe: []rpc.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, protocolBMP}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, bmpNoMatchingPeerSentinel}},
				{Name: pipeOpStatus},
			},
		},
		{
			name: "negated ASN selects peers outside that AS",
			ops: []command.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "!65001"}},
			},
			wantPipe: []rpc.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, protocolBMP}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.3"}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.4"}},
			},
		},
		{
			name: "asdot notation resolves 4-byte AS peer",
			ops: []command.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "1.10"}},
			},
			wantPipe: []rpc.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, protocolBMP}},
				{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1:11019:10.0.0.4"}},
			},
		},
	}

	bmpDone := make(chan error, 1)
	go func() {
		for range cases {
			readCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			req, readErr := readBMPTestMuxRequest(readCtx, bmpPluginMux)
			cancel()
			if readErr != nil {
				bmpDone <- readErr
				return
			}
			var input rpc.ExecuteCommandInput
			if unmarshalErr := json.Unmarshal(req.Params, &input); unmarshalErr != nil {
				bmpDone <- unmarshalErr
				return
			}
			if input.Command != cmdShowBMP || len(input.Pipe) != 1 || input.Pipe[0].Name != pipeOpGet || !slices.Equal(input.Pipe[0].Args, []string{branchPeers}) {
				bmpDone <- errors.New("unexpected show bmp peers query")
				return
			}
			writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			writeErr := rpc.WriteDocumentAnswer(bmpPluginMux.AnswerWriter(writeCtx), req.ID, rpc.AnswerTail{}, peersJSON)
			cancel()
			if writeErr != nil {
				bmpDone <- writeErr
				return
			}
		}
		bmpDone <- nil
	}()

	captured := make([]rpc.ExecuteCommandInput, len(cases))
	ribDone := make(chan error, 1)
	go func() {
		for i := range cases {
			readCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			req, readErr := readBMPTestMuxRequest(readCtx, ribPluginMux)
			cancel()
			if readErr != nil {
				ribDone <- readErr
				return
			}
			var input rpc.ExecuteCommandInput
			if unmarshalErr := json.Unmarshal(req.Params, &input); unmarshalErr != nil {
				ribDone <- unmarshalErr
				return
			}
			captured[i] = input
			writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			writeErr := rpc.WriteDocumentAnswer(ribPluginMux.AnswerWriter(writeCtx), req.ID, rpc.AnswerTail{}, json.RawMessage(`{"routes":[]}`))
			cancel()
			if writeErr != nil {
				ribDone <- writeErr
				return
			}
		}
		ribDone <- nil
	}()

	for i, c := range cases {
		ctx := &plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}
		validated, valErr := command.ValidateArgs(nil, nil, nil)
		require.NoError(t, valErr)
		resp, callErr := forwardBMPRIBProviderQuery(ctx, validated.WithPipeOperations(c.ops))
		require.NoError(t, callErr, c.name)
		require.NotNil(t, resp, c.name)
		assert.Equal(t, plugin.StatusDone, resp.Status, c.name)
		assert.Equal(t, cmdBGPRIBQueryRoutes, captured[i].Command, c.name)
		assert.Equal(t, c.wantPipe, captured[i].Pipe, c.name)
	}
	require.NoError(t, <-bmpDone)
	require.NoError(t, <-ribDone)

	// Without bgp-bmp registered, `| limit asn` still succeeds with sentinel.
	noBMPSrv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	noBMPD := noBMPSrv.Dispatcher()
	rib2Eng, rib2Plug := net.Pipe()
	t.Cleanup(func() { _ = rib2Eng.Close(); _ = rib2Plug.Close() })
	rib2EngMux := rpc.NewMuxConn(rpc.NewConn(rib2Eng, rib2Eng))
	t.Cleanup(func() { _ = rib2EngMux.Close() })
	rib2PlugMux := rpc.NewMuxConn(rpc.NewConn(rib2Plug, rib2Plug))
	t.Cleanup(func() { _ = rib2PlugMux.Close() })
	rib2Proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
	rib2Proc.SetConn(ipc.NewMuxPluginConn(rib2EngMux))
	rib2Proc.SetRunning(true)
	require.True(t, noBMPD.Registry().Register(rib2Proc, []plugindispatch.CommandDef{{Name: cmdBGPRIBQueryRoutes}})[0].OK)

	var noBMPInput rpc.ExecuteCommandInput
	noBMPDone := make(chan error, 1)
	go func() {
		readCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req, readErr := readBMPTestMuxRequest(readCtx, rib2PlugMux)
		cancel()
		if readErr != nil {
			noBMPDone <- readErr
			return
		}
		if unmarshalErr := json.Unmarshal(req.Params, &noBMPInput); unmarshalErr != nil {
			noBMPDone <- unmarshalErr
			return
		}
		writeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		noBMPDone <- rpc.WriteDocumentAnswer(rib2PlugMux.AnswerWriter(writeCtx), req.ID, rpc.AnswerTail{}, json.RawMessage(`{"routes":[]}`))
		cancel()
	}()
	validated, err := command.ValidateArgs(nil, nil, nil)
	require.NoError(t, err)
	resp, err := forwardBMPRIBProviderQuery(
		&plugindispatch.CommandContext{Server: noBMPSrv, Sender: plugin.OperatorSender()},
		validated.WithPipeOperations([]command.PipeOperation{
			{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "65001"}},
		}),
	)
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	require.NoError(t, <-noBMPDone)
	assert.Equal(t, []rpc.PipeOperation{
		{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, protocolBMP}},
		{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, bmpNoMatchingPeerSentinel}},
	}, noBMPInput.Pipe)
}

// VALIDATES: code-1 — `show bmp | rib` resolves `| limit asn` from bp.state
// using the shared matchBMPPeerKeys helper and passes matched peer/feed keys
// (or bmpNoMatchingPeerSentinel when none match) to request bgp rib query-routes.
func TestBMPRIBBranchLimitASN(t *testing.T) {
	var dispatchedArgs [][]string
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchCommandArgs(func(_ context.Context, cmd string, args []string, _ string) (*rpc.DispatchCommandOutput, error) {
		assert.Equal(t, cmdBGPRIBQueryRoutes, cmd)
		dispatchedArgs = append(dispatchedArgs, slices.Clone(args))
		return &rpc.DispatchCommandOutput{Status: statusDone, Data: json.RawMessage(`{"routes":[]}`)}, nil
	})
	bridge.SetReady()

	pluginSide, engineSide := net.Pipe()
	t.Cleanup(func() { _ = pluginSide.Close(); _ = engineSide.Close() })

	st := newBMPState()
	st.addRouter("192.0.2.1:11019")
	var ph1, ph2 PeerHeader
	ph1.PeerAS, ph1.PeerBGPID = 65001, 0x0a000001
	ph1.Address[12], ph1.Address[13], ph1.Address[14], ph1.Address[15] = 10, 0, 0, 1
	ph2.PeerAS, ph2.PeerBGPID = 65002, 0x0a000002
	ph2.Address[12], ph2.Address[13], ph2.Address[14], ph2.Address[15] = 10, 0, 0, 2
	st.peerUp("192.0.2.1:11019", ph1, nil, nil)
	ph1Post := ph1
	ph1Post.Flags = PeerFlagL
	st.recordFeed("192.0.2.1:11019", ph1Post)
	st.peerUp("192.0.2.1:11019", ph2, nil, nil)

	bp := &bmpPlugin{
		plugin: sdk.NewWithConn(bmpPluginName, rpc.NewBridgedConn(pluginSide, bridge)),
		state:  st,
		stopCh: make(chan struct{}),
	}

	pipes := append(bmpBranchPipe(branchRIB), sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "65001"}})
	status, _, err := bp.handleCommand(cmdShowBMP, nil, pipes)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	emptyPipes := append(bmpBranchPipe(branchRIB), sdk.PipeOperation{Name: ribrows.OperationLimit, Args: []string{limitKeyASN, "65999"}})
	status, _, err = bp.handleCommand(cmdShowBMP, nil, emptyPipes)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	require.Len(t, dispatchedArgs, 2)
	assert.Equal(t, []string{
		ribrows.KeyProtocol, protocolBMP,
		limitKeyPeer, "192.0.2.1:11019:10.0.0.1",
		limitKeyPeer, "192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy",
	}, dispatchedArgs[0])
	assert.Equal(t, []string{
		ribrows.KeyProtocol, protocolBMP,
		limitKeyPeer, bmpNoMatchingPeerSentinel,
	}, dispatchedArgs[1])
}
