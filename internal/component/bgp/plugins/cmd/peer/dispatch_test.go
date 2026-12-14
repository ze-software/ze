package peer

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// newDispatchContext creates a CommandContext with all init()-registered RPCs,
// simulating the production dispatch chain.
func newDispatchContext(reactor plugin.ReactorLifecycle) *pluginserver.CommandContext {
	server, _ := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	return &pluginserver.CommandContext{Server: server, Sender: plugin.OperatorSender()}
}

// TestDispatchPeerListRequiresShowVerb verifies "peer list" requires the show verb.
//
// VALIDATES: Read commands use verb-first grammar (show bgp).
// PREVENTS: Noun-first read commands bypassing the verb-first grammar.
func TestDispatchPeerListRequiresShowVerb(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished, Uptime: time.Minute},
		},
	}
	ctx := newDispatchContext(reactor)

	_, err := ctx.Server.Dispatcher().Dispatch(ctx, "peer list")
	require.Error(t, err, "read commands require show verb")
}

// TestDispatchBGPPeerDetail verifies peer extensive detail dispatches through init() registration.
func TestDispatchBGPPeerDetail(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp | limit peer 192.0.2.1 | extensive")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
}

// TestDispatchShowSummary verifies the show-convention summary command.
//
// VALIDATES: `show bgp` reaches the BGP summary handler.
// PREVENTS: summary remaining only as a noun-first command.
func TestDispatchShowSummary(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	_, ok = data["peers-configured"]
	assert.True(t, ok, "the summary record is flat, so its aggregates are top-level keys")
}

// TestDispatchShowBGPPeerList verifies unified `show bgp` peer rows AND the
// actionable ordinary refusal of the former `show bgp peer`.
func TestDispatchShowBGPPeerList(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), Name: "edge1", PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	peers, ok := data["peers"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, peers, 1)
	assert.Equal(t, "192.0.2.1", peers[0][fieldAddress])
	assert.Equal(t, "edge1", peers[0][fieldPeer])

	// The former `show bgp peer` is the default peer key's value `peer`, which
	// no peer holds, so it gets the actionable refusal of `| limit peer peer`.
	formerResp, formerErr := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer")
	require.Error(t, formerErr)
	assertUnmatchedPeer(t, formerErr, "peer", "show bgp | limit peer edge1")
	require.NotNil(t, formerResp)
	assert.Equal(t, plugin.StatusError, formerResp.Status)
	assert.Contains(t, formerResp.Error, "fix: show bgp | limit peer edge1")
}

// TestDispatchShowBGPPeerDetail verifies narrowing peer detail through `| limit peer` and `| extensive`.
func TestDispatchShowBGPPeerDetail(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
			{Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002), State: plugin.PeerStateStopped},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp | limit peer 192.0.2.2 | extensive")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data := dispatchedDataMap(t, resp)
	peers, ok := data["peers"].([]any)
	require.True(t, ok)
	require.Len(t, peers, 1)
	row, ok := peers[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.2", row[fieldAddress])
}

// dispatchedDataMap decodes a dispatched response's Data into a map whether the
// dispatcher returned a raw plugin.Map (no pipe) or pipe-decorated plugin.RawJSON.
func dispatchedDataMap(t *testing.T, resp *plugin.Response) map[string]any {
	t.Helper()
	if data, ok := resp.Data.(plugin.Map); ok {
		return map[string]any(data)
	}
	raw, ok := resp.Data.(plugin.RawJSON)
	require.True(t, ok, "expected plugin.Map or plugin.RawJSON, got %T", resp.Data)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &decoded))
	return decoded
}

// dispatchedPeerRows decodes the peer rows from a dispatched response whose
// payload may be either a raw plugin.Map or a pipe-decorated plugin.RawJSON.
func dispatchedPeerRows(t *testing.T, resp *plugin.Response) []map[string]any {
	t.Helper()
	raw, isRaw := resp.Data.(plugin.RawJSON)
	if !isRaw {
		return []map[string]any{map[string]any(firstPeerRow(t, resp))}
	}
	var envelope struct {
		Peers []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &envelope))
	return envelope.Peers
}

// TestDispatchShowBGPPeerCapabilities verifies `| capabilities` on unified
// `show bgp` (bare, `| limit family`, and `| limit peer`), and that the former
// subcommand spelling gets the ordinary leftover-word refusal.
func TestDispatchShowBGPPeerCapabilities(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				PeerAS:             rpc.RemoteASOf(65001),
				State:              plugin.PeerStateEstablished,
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
			},
			{
				Address:            netip.MustParseAddr("2001:db8::2"),
				PeerAS:             rpc.RemoteASOf(65002),
				State:              plugin.PeerStateEstablished,
				ConfiguredFamilies: []family.Family{family.IPv6Unicast},
			},
		},
		peerCaps: &plugin.PeerCapabilitiesInfo{Families: []string{"ipv4/unicast"}, ASN4: true},
	}
	ctx := newDispatchContext(reactor)

	cases := []struct {
		cmd       string
		wantCount int
	}{
		{"show bgp | capabilities", 2},
		{"show bgp | limit family ipv4/unicast | capabilities", 1},
		{"show bgp | limit peer 192.0.2.1 | capabilities", 1},
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.cmd)
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusDone, resp.Status)
			rows := dispatchedPeerRows(t, resp)
			require.Len(t, rows, tc.wantCount)
			assert.Equal(t, "192.0.2.1", rows[0][fieldAddress])
		})
	}

	const former = "show bgp peer 192.0.2.1 capabilities"
	_, err := ctx.Server.Dispatcher().Dispatch(ctx, former)
	require.Error(t, err, "a former subcommand spelling must be refused")
	assertLeftoverWords(t, err, former)
}

// TestDispatchShowBGPPeerStatistics verifies `| statistics` on unified
// `show bgp` (bare, `| limit family`, and `| limit peer`), and that the former
// subcommand spelling gets the ordinary leftover-word refusal and conflicting
// view pipes are refused.
func TestDispatchShowBGPPeerStatistics(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				PeerAS:             rpc.RemoteASOf(65001),
				State:              plugin.PeerStateEstablished,
				Uptime:             time.Minute,
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
			},
			{
				Address:            netip.MustParseAddr("2001:db8::2"),
				PeerAS:             rpc.RemoteASOf(65002),
				State:              plugin.PeerStateEstablished,
				Uptime:             time.Minute,
				ConfiguredFamilies: []family.Family{family.IPv6Unicast},
			},
		},
	}
	ctx := newDispatchContext(reactor)

	cases := []struct {
		cmd       string
		wantCount int
	}{
		{"show bgp | statistics", 2},
		{"show bgp | limit family ipv4/unicast | statistics", 1},
		{"show bgp | limit peer 192.0.2.1 | statistics", 1},
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.cmd)
			require.NoError(t, err)
			assert.Equal(t, plugin.StatusDone, resp.Status)
			rows := dispatchedPeerRows(t, resp)
			require.Len(t, rows, tc.wantCount)
			assert.Equal(t, "192.0.2.1", rows[0]["address"])
		})
	}

	const former = "show bgp peer 192.0.2.1 statistics"
	_, err := ctx.Server.Dispatcher().Dispatch(ctx, former)
	require.Error(t, err, "a former subcommand spelling must be refused")
	assertLeftoverWords(t, err, former)

	conflicts := []struct {
		cmd     string
		wantFix string
	}{
		// The partition refuses a second view of the command's own name,
		// its fix the line holding only the later view, since the command
		// answers one view; a `| limit` after a view moves before it.
		{"show bgp | capabilities | statistics", "show bgp | statistics"},
		{"show bgp | limit family ipv4/unicast | capabilities | statistics", "show bgp | limit family ipv4/unicast | statistics"},
		{"show bgp | limit peer 192.0.2.1 | capabilities | statistics", "show bgp | limit peer 192.0.2.1 | statistics"},
		{"show bgp | limit peer 192.0.2.1 | session-facts | capabilities", "show bgp | limit peer 192.0.2.1 | capabilities"},
		{"show bgp | limit peer 192.0.2.1 | extensive | capabilities", "show bgp | limit peer 192.0.2.1 | capabilities"},
		{"show bgp | summary | capabilities", "show bgp | capabilities"},
		{"show bgp | statistics | limit peer 192.0.2.1", "show bgp | limit peer 192.0.2.1 | statistics"},
	}
	for _, tc := range conflicts {
		t.Run("conflict/"+tc.cmd, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.cmd)
			require.Error(t, err)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, err.Error(), tc.wantFix)
		})
	}
}

// TestDispatchShowBGPPeerHistory verifies peer history narrowed via `| limit peer` and `| history`.
func TestDispatchShowBGPPeerHistory(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		},
		history: map[string][]plugin.FSMTransitionRecord{
			"192.0.2.1": {
				{From: "OPENCONFIRM", To: "ESTABLISHED", Reason: "established"},
				{From: "ESTABLISHED", To: "IDLE", Reason: "remote closed"},
			},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp | limit peer 192.0.2.1 | history")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data := dispatchedDataMap(t, resp)
	assert.Equal(t, float64(2), data["count"])
	assert.Equal(t, []any{
		map[string]any{"address": "192.0.2.1", "from": "OPENCONFIRM", "to": "ESTABLISHED", "reason": "established"},
		map[string]any{"address": "192.0.2.1", "from": "ESTABLISHED", "to": "IDLE", "reason": "remote closed"},
	}, data["transitions"])
}

// TestDispatchBGPPeerTeardown verifies "request peer <addr> teardown" dispatches correctly.
//
// VALIDATES: Dispatch chain reaches handleBgpPeerTeardown with peer selector.
// PREVENTS: Peer selector not propagated through dispatch.
func TestDispatchBGPPeerTeardown(t *testing.T) {
	reactor := &mockReactor{}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "request peer 192.0.2.1 teardown 2")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	require.Len(t, reactor.teardownCalls, 1)
	assert.Equal(t, netip.MustParseAddr("192.0.2.1"), reactor.teardownCalls[0].addr)
	assert.Equal(t, uint8(2), reactor.teardownCalls[0].subcode)
}

// TestDispatchBGPNilReactor verifies dispatch returns error when reactor is nil.
//
// VALIDATES: Handlers return clean error when reactor unavailable.
// PREVENTS: Nil pointer dereference through dispatch chain.
func TestDispatchBGPNilReactor(t *testing.T) {
	ctx := newDispatchContext(nil)

	// show bgp calls authorizeLiveOverviewPeers (nil reactor guard).
	_, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp")
	require.Error(t, err)
}

// TestDispatchBGPUnknownCommand verifies unknown commands return error.
//
// VALIDATES: Dispatcher returns ErrUnknownCommand for unregistered commands.
// PREVENTS: Unknown commands silently succeeding.
func TestDispatchBGPUnknownCommand(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{})

	_, err := ctx.Server.Dispatcher().Dispatch(ctx, "nonexistent command")
	require.Error(t, err)
}
