package peer

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// newDispatchContext creates a CommandContext with all init()-registered RPCs,
// simulating the production dispatch chain.
func newDispatchContext(reactor plugin.ReactorLifecycle) *plugindispatch.CommandContext {
	server, _ := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	return &plugindispatch.CommandContext{Server: server, Sender: plugin.OperatorSender()}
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

// TestDispatchBGPPeerDetail verifies the peer row detail dispatches through init() registration.
func TestDispatchBGPPeerDetail(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit ip 192.0.2.1")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
}

// TestDispatchShowSummary verifies the show-convention summary command.
//
// VALIDATES: `show bgp` reaches the BGP data handler.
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

// TestDispatchShowBGPPeerList verifies unified `show bgp peer` peer rows AND the
// refusal of `show bgp peer peer` when no peer is named `peer`.
func TestDispatchShowBGPPeerList(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), Name: "edge1", PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	peers := peerRowList(t, resp)
	require.Len(t, peers, 1)
	assert.Equal(t, "192.0.2.1", peers[0][fieldAddress])
	assert.Equal(t, "edge1", peers[0][fieldName])

	// In `show bgp peer peer`, the second `peer` is a name, which
	// no peer holds, so it gets the actionable refusal of `| limit name peer`.
	formerResp, formerErr := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer peer")
	require.Error(t, formerErr)
	assertUnmatchedPeer(t, formerErr, "peer", "show bgp peer | limit name edge1")
	require.NotNil(t, formerResp)
	assert.Equal(t, plugin.StatusError, formerResp.Status)
	assert.Contains(t, formerResp.Error, "fix: show bgp peer | limit name edge1")
}

// VALIDATES: show bgp peer separates the name and ip keys,
// including the shorthand (docs/architecture/api/commands.md).
// PREVENTS: accepting peer as a second key or returning unselected rows.
func TestDispatchShowBGPPeerNameKey(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{peers: []plugin.PeerInfo{
		{Address: netip.MustParseAddr("127.0.0.2"), Name: "Check", PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		{Address: netip.MustParseAddr("127.0.0.3"), Name: "edge2", PeerAS: rpc.RemoteASOf(65002), State: plugin.PeerStateEstablished},
	}})
	d := ctx.Server.Dispatcher()
	for _, line := range []string{
		"show bgp peer | limit name Check",
		"show bgp peer | limit ip 127.0.0.2",
		"show bgp peer | limit name Check | limit ip 127.0.0.2",
		"show bgp peer Check",
		"show bgp peer 127.0.0.2",
	} {
		t.Run(line, func(t *testing.T) {
			resp, err := d.Dispatch(ctx, line)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)
			rows := dispatchedPeerRows(t, resp)
			require.Len(t, rows, 1)
			assert.Equal(t, "Check", rows[0][fieldName])
			assert.Equal(t, "127.0.0.2", rows[0][fieldAddress])
		})
	}

	resp, err := d.Dispatch(ctx, "show bgp peer | limit peer 127.0.0.2")
	require.ErrorContains(t, err, `does not accept key "peer"`)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "valid keys: name, ip, asn, family")
	assert.Nil(t, resp.Data)
}

// VALIDATES: only ip reads address selections. The name key suggests
// the same selection with the correct key, without returning peer data.
// PREVENTS: an address or wildcard in the name slot selecting sessions.
func TestDispatchPeerNameRejectsAddressSelections(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{peers: []plugin.PeerInfo{
		{Address: netip.MustParseAddr("127.0.0.2"), Name: "Ze2", State: plugin.PeerStateEstablished},
		{Address: netip.MustParseAddr("2001:db8::1"), Name: "v6", State: plugin.PeerStateEstablished},
	}})
	d := ctx.Server.Dispatcher()
	for _, value := range []string{"127.0.0.2", "2001:db8::1", "127.0.0.*", "127.0.0.2,2001:db8::1", "*", "!127.0.0.2"} {
		t.Run(value, func(t *testing.T) {
			refusal := dispatchRefused(t, d, ctx, "show bgp peer | limit name "+value)
			want := "show bgp peer | limit ip " + value
			assert.Equal(t, want, refusal.Fix())
			resp, err := d.Dispatch(ctx, want)
			require.NoError(t, err)
			assert.NotEmpty(t, dispatchedPeerRows(t, resp))
		})
	}
	for _, line := range []string{"show bgp peer | limit name Ze2", "show bgp peer Ze2"} {
		resp, err := d.Dispatch(ctx, line)
		require.NoError(t, err)
		rows := dispatchedPeerRows(t, resp)
		require.Len(t, rows, 1)
		assert.Equal(t, "Ze2", rows[0][fieldName])
	}

	t.Run("spaced_exclude_ip_redirects_to_ip", func(t *testing.T) {
		refusal := dispatchRefused(t, d, ctx, `show bgp peer | limit name "! 192.0.2.1"`)
		want := "show bgp peer | limit ip !192.0.2.1"
		assert.Equal(t, want, refusal.Fix())
		resp, err := d.Dispatch(ctx, want)
		require.NoError(t, err)
		assert.Len(t, dispatchedPeerRows(t, resp), 2)
	})
	t.Run("excluded_cidr_refused", func(t *testing.T) {
		refusal := dispatchRefused(t, d, ctx, "show bgp peer | limit name !192.0.2.0/24")
		assert.NotContains(t, refusal.Fix(), "| limit ip")
		assert.Equal(t, "show bgp peer | limit name edge1", refusal.Fix())
	})
}

// VALIDATES: ip selects a remote IPv6 address, intersects with name and
// refuses values that are valid only as peer selectors.
// PREVENTS: mistaking a local address or a peer name for a destination IP.
func TestDispatchShowBGPPeerIPKey(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{peers: []plugin.PeerInfo{
		{Address: netip.MustParseAddr("2001:db8::1"), Name: "edge1", State: plugin.PeerStateEstablished},
		{Address: netip.MustParseAddr("2001:db8::2"), Name: "edge2", State: plugin.PeerStateEstablished},
	}})
	d := ctx.Server.Dispatcher()
	resp, err := d.Dispatch(ctx, "show bgp peer | limit ip 2001:DB8::2")
	require.NoError(t, err)
	rows := dispatchedPeerRows(t, resp)
	require.Len(t, rows, 1)
	assert.Equal(t, "edge2", rows[0][fieldName])

	resp, err = d.Dispatch(ctx, "show bgp peer | limit ip 2001:db8::2 | limit name edge1")
	require.NoError(t, err)
	assert.Empty(t, dispatchedPeerRows(t, resp))

	for _, value := range []string{"edge1", "as65001", "192.0.2.0/24", "192.0.2.1:179", "192.0.2.*,foo", "192.0.*.300", "bad*"} {
		resp, err = d.Dispatch(ctx, "show bgp peer | limit ip "+value)
		require.ErrorContains(t, err, "IP address")
		require.NotNil(t, resp)
		assert.Nil(t, resp.Data)
	}
}

// VALIDATES: names that look like AS numbers stay literal, even in the
// short form or an exclusion. Only asn matches the remote AS.
// PREVENTS: selecting a different session because its AS resembles a name.
func TestDispatchShowBGPPeerASNKey(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{peers: []plugin.PeerInfo{
		{Address: netip.MustParseAddr("192.0.2.1"), Name: "as65001", LocalAS: 65001, PeerAS: rpc.RemoteASOf(65546)},
		{Address: netip.MustParseAddr("192.0.2.2"), Name: "AS1.10", PeerAS: rpc.RemoteASOf(65001)},
		{Address: netip.MustParseAddr("192.0.2.3"), Name: "unknown"},
	}})
	d := ctx.Server.Dispatcher()
	for _, tc := range []struct {
		line string
		want string
	}{
		{"show bgp peer | limit name as65001", "as65001"},
		{"show bgp peer as65001", "as65001"},
		{"show bgp peer | limit name AS1.10", "AS1.10"},
		{"show bgp peer | limit asn 65001", "AS1.10"},
		{"show bgp peer | limit asn 1.10", "as65001"},
		{"show bgp peer | limit ip 192.0.2.2 | limit asn 65001 | limit name !as65001", "AS1.10"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			resp, err := d.Dispatch(ctx, tc.line)
			require.NoError(t, err)
			rows := dispatchedPeerRows(t, resp)
			require.Len(t, rows, 1)
			assert.Equal(t, tc.want, rows[0][fieldName])
		})
	}
	for _, value := range []string{"as65001", "edge1", "4294967296"} {
		refusal := dispatchRefused(t, d, ctx, "show bgp peer | limit asn "+value)
		assert.Contains(t, refusal.Problem(), "invalid AS number")
	}
}

// VALIDATES: configured peers without a running session use the same
// name and remote AS limits as live peers, in the order supplied.
// PREVENTS: dropping a configured peer or matching an unknown remote AS.
func TestDispatchShowBGPPeerConfiguredASN(t *testing.T) {
	ctx := newDispatchContext(&inspectionMockReactor{
		appliedStatic: []plugin.AppliedPeerInfo{
			{Name: "as65001", Address: netip.MustParseAddr("192.0.2.1"), PeerAS: 65002, CanonicalPath: "/bgp/peer/as65001"},
			{Name: "cold", Address: netip.MustParseAddr("192.0.2.2"), PeerAS: 65001, CanonicalPath: "/bgp/peer/cold"},
			{Name: "unknown", Address: netip.MustParseAddr("192.0.2.3"), CanonicalPath: "/bgp/peer/unknown"},
		},
	})
	d := ctx.Server.Dispatcher()
	resp, err := d.Dispatch(ctx, "show bgp peer | limit asn 65001")
	require.NoError(t, err)
	rows := dispatchedPeerRows(t, resp)
	require.Len(t, rows, 1)
	assert.Equal(t, "cold", rows[0][fieldName])

	resp, err = d.Dispatch(ctx, "show bgp peer | limit name as65001 | limit asn 65001")
	require.NoError(t, err)
	assert.Empty(t, dispatchedPeerRows(t, resp))

	missing := dispatchRefused(t, d, ctx, "show bgp peer | limit asn 65003 | limit name missing")
	assert.Equal(t, `no BGP peer matches "65003"`, missing.Problem())
}

// TestDispatchShowBGPPeerDetail verifies narrowing the peer rows through `| limit ip`.
func TestDispatchShowBGPPeerDetail(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
			{Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002), State: plugin.PeerStateStopped},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit ip 192.0.2.2")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	peers := dispatchedPeerRows(t, resp)
	require.Len(t, peers, 1)
	assert.Equal(t, "192.0.2.2", peers[0][fieldAddress])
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

// dispatchedPeerRows decodes the peer rows of a dispatched `show bgp peer`
// answer, the list of rows itself, whose payload may be either the handler's
// row list or a pipe-decorated plugin.RawJSON.
func dispatchedPeerRows(t *testing.T, resp *plugin.Response) []map[string]any {
	t.Helper()
	raw, isRaw := resp.Data.(plugin.RawJSON)
	if !isRaw {
		list := peerRowList(t, resp)
		rows := make([]map[string]any, 0, len(list))
		for _, row := range list {
			rows = append(rows, map[string]any(row))
		}
		return rows
	}
	return pipeAnswerRows(t, []byte(raw))
}

// pipeAnswerRows decodes the peer rows of a `show bgp peer` JSON document. A
// chain holding no operation that records pipe metadata answers the list of
// rows itself. A chain holding one (`| limit`, `| where`, `| match`, `| first`
// and the other row-selection operations) answers the rows under "data", the
// metadata naming those operations under "pipe", and nothing else, because a
// list has no member to carry the metadata (command.injectPipeMeta). Any other
// shape is refused, and so is a wrapper whose metadata names no operation.
func pipeAnswerRows(t *testing.T, document []byte) []map[string]any {
	t.Helper()
	var rows []map[string]any
	if json.Unmarshal(document, &rows) == nil {
		return rows
	}
	var wrapped map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(document, &wrapped), "show bgp peer answers a list of rows: %s", document)
	require.Len(t, wrapped, 2, "a wrapped list holds its rows under data and its pipe metadata alone: %s", document)
	var steps []map[string]any
	require.NoError(t, json.Unmarshal(wrapped["pipe"], &steps), "the pipe metadata is a list of steps: %s", document)
	require.NotEmpty(t, steps, "a wrapped list names the operations that shaped it: %s", document)
	for _, step := range steps {
		assert.NotEmpty(t, step["op"], "each pipe metadata step names its operation: %s", document)
	}
	require.NoError(t, json.Unmarshal(wrapped["data"], &rows), "show bgp peer answers its rows under data: %s", document)
	return rows
}

// TestDispatchShowBGPPeerCapabilities verifies `| capabilities` on unified
// `show bgp peer` (bare, `| limit family`, and `| limit ip`), and that the former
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
	}
	ctx := newDispatchContext(reactor)

	cases := []struct {
		cmd       string
		wantCount int
	}{
		{"show bgp peer | capabilities", 2},
		{"show bgp peer | limit family ipv4/unicast | capabilities", 1},
		{"show bgp peer | limit ip 192.0.2.1 | capabilities", 1},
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

	const former = "show bgp peer peer 192.0.2.1 capabilities"
	_, err := ctx.Server.Dispatcher().Dispatch(ctx, former)
	require.Error(t, err, "a former subcommand spelling must be refused")
	assertLeftoverWords(t, err, former)
}

// TestDispatchShowBGPPeerStatistics verifies `| statistics` on unified
// `show bgp peer` (bare, `| limit family`, and `| limit ip`), and that the former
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
		{"show bgp peer | statistics", 2},
		{"show bgp peer | limit family ipv4/unicast | statistics", 1},
		{"show bgp peer | limit ip 192.0.2.1 | statistics", 1},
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

	const former = "show bgp peer peer 192.0.2.1 statistics"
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
		// `| capabilities` and `| statistics` are aliases of a `| select`,
		// not views, so the views `show bgp peer` declares are `| history`
		// and `| session-facts` (docs/architecture/api/commands.md, Design
		// decisions, the third 2026-12-14 row).
		{"show bgp peer | history | session-facts", "show bgp peer | session-facts"},
		{"show bgp peer | limit family ipv4/unicast | history | session-facts", "show bgp peer | limit family ipv4/unicast | session-facts"},
		{"show bgp peer | limit ip 192.0.2.1 | history | session-facts", "show bgp peer | limit ip 192.0.2.1 | session-facts"},
		{"show bgp peer | limit ip 192.0.2.1 | session-facts | history", "show bgp peer | limit ip 192.0.2.1 | history"},
		{"show bgp peer | history | limit ip 192.0.2.1", "show bgp peer | limit ip 192.0.2.1 | history"},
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

// TestDispatchShowBGPPeerHistory verifies peer history narrowed via `| limit ip` and `| history`.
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

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit ip 192.0.2.1 | history")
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

	// Both answers select their peers through selectPeerEntries, whose nil
	// reactor guard must refuse rather than dereference.
	_, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp")
	require.Error(t, err)
	_, err = ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer")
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
