package peer

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: every native per-peer command dispatches to a row carrying the
// distinct FSM and lifecycle states and the same structured reason.
func TestPeerAnswersCarryStateKeys(t *testing.T) {
	const address = "192.0.2.1"
	const detail = "connection refused"
	retry := time.Date(2026, 12, 3, 13, 0, 11, 125000000, time.FixedZone("UTC+1", 3600))
	ctx := newDispatchContext(&mockReactor{
		peers: []plugin.PeerInfo{{
			Address:            netip.MustParseAddr(address),
			ConfiguredFamilies: []family.Family{family.IPv4Unicast},
			State:              plugin.PeerStateConnecting,
			FSMState:           fsmstate.Idle,
			StateReason:        plugin.PeerStateReasonConnectRefused,
			ReasonDetail:       detail,
			NextRetry:          retry,
		}},
	})
	for _, tc := range []struct {
		path      string
		unwrapped bool
		keyed     bool
	}{
		{path: "show bgp peer", keyed: true},
		{path: "show bgp peer | limit peer " + address + " | extensive", keyed: true},
		{path: "show bgp health"},
		{path: "show bgp peer | limit peer " + address + " | capabilities"},
		{path: "show bgp peer | limit peer " + address + " | statistics"},
		{path: "show bgp | capabilities"},
		{path: "show bgp | statistics"},
		{path: "show bgp"},
		{path: "show bgp family ipv4 unicast"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.path+" | json")
			require.NoError(t, err)
			raw, ok := resp.Data.(plugin.RawJSON)
			require.True(t, ok)
			// The JSON renderer unwraps a sole array, while aggregate and
			// address-indexed answers retain their containing record.
			rows := []byte(raw)
			if !tc.unwrapped {
				var payload struct {
					Peers json.RawMessage `json:"peers"`
				}
				require.NoError(t, json.Unmarshal(rows, &payload))
				rows = payload.Peers
			}
			var row map[string]any
			if tc.keyed {
				var peers map[string]map[string]any
				require.NoError(t, json.Unmarshal(rows, &peers))
				require.Len(t, peers, 1)
				row = peers[address]
			} else {
				var peers []map[string]any
				require.NoError(t, json.Unmarshal(rows, &peers))
				require.Len(t, peers, 1)
				row = peers[0]
			}
			assert.Equal(t, "idle", row["state"])
			assert.Equal(t, "connecting", row["peer-state"])
			assert.Equal(t, "connect-refused", row["state-reason"])
			assert.Equal(t, detail, row["reason-detail"])
			assert.Equal(t, "2026-12-03T12:00:11.125Z", row["next-retry"])
			assert.NotContains(t, row, "fsm-state")
		})
	}
}

// TestBgpHandlerRPCs verifies BGP handler RPCs are registered via init().
//
// VALIDATES: All BGP handler RPCs are self-registered via pluginserver.RegisterRPCs.
// PREVENTS: Lost handlers during migration to init()-based registration.
func TestBgpHandlerRPCs(t *testing.T) {
	rpcs := pluginserver.AllBuiltinRPCs()

	// Count BGP handler RPCs (ze-bgp:* + ze-bgp:plugin-session-peer-ready)
	// RIB meta-commands (ze-rib:*) are now in the server package.
	var bgpCount int
	wireMethodsSeen := make(map[string]bool)
	for _, reg := range rpcs {
		if !strings.HasPrefix(reg.WireMethod, "ze-bgp:") && reg.WireMethod != "ze-bgp:plugin-session-peer-ready" {
			continue
		}

		bgpCount++
		assert.NotNil(t, reg.Handler, "missing handler for %s", reg.WireMethod)

		assert.False(t, wireMethodsSeen[reg.WireMethod], "duplicate wire method: %s", reg.WireMethod)
		wireMethodsSeen[reg.WireMethod] = true
	}

	// 5 peer ops (teardown/pause/resume/flush/list) + 2 overview (show bgp / show bgp family) + 2 peer history/health + 1 session-peer-ready
	// Moved: add/save out of this package; delete is ze-bgp:peer-delete, prefix-update is ze-bgp:update-peer-prefix
	// Removed: ze-bgp:warnings (replaced by report bus + ze-cmd:show-warnings, see plan/spec-report-bus.md)
	// Retired: ze-bgp:peer-detail (folded into ze-bgp:peer-list via | extensive)
	// Moved to pipe operations: capabilities, statistics, extensive, session-facts (on show bgp peer)
	assert.GreaterOrEqual(t, bgpCount, 10, "expected at least 10 BGP handler RPCs from peer package")
}

// TestHandlerPeerList verifies handleBgpPeerList returns peer info.
//
// VALIDATES: Peer list handler returns all peers from reactor.
// PREVENTS: Handler unable to access reactor via CommandContext.
func TestHandlerPeerList(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished, Uptime: time.Minute},
			{Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002), State: plugin.PeerStateStopped},
		},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpPeerList(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected map response data")
	peers, ok := data["peers"].(map[string]any)
	require.True(t, ok, "expected peers map indexed by IP")
	assert.Len(t, peers, 2)
	assert.Contains(t, peers, "192.0.2.1")
	assert.Contains(t, peers, "192.0.2.2")
}

// TestHandlerPeerListNilReactor verifies handleBgpPeerList errors without reactor.
//
// VALIDATES: Handler returns error when reactor is nil.
// PREVENTS: Nil pointer dereference when server has no reactor.
func TestHandlerPeerListNilReactor(t *testing.T) {
	ctx := newTestContext(nil)

	_, err := handleBgpPeerList(ctx, commandtest.Args())
	require.Error(t, err)
}

// peerLimitArgs returns ValidatedArgs carrying one `| limit peer <selector>` pipe operation.
func peerLimitArgs(selector string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{{
		Name: pipeOpLimit,
		Args: []string{limitKeyPeer, selector},
	}})
}

// peerLimitAndViewArgs returns ValidatedArgs carrying `| limit peer <selector>` and a peer view pipe.
func peerLimitAndViewArgs(selector, view string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyPeer, selector}},
		{Name: view},
	})
}

// TestBarePeerAnswersEveryPeerLightweight verifies that bare `show bgp peer`
// returns every peer with lightweight summary fields and omits detail-only blocks.
//
// VALIDATES: bare `show bgp peer` answers every peer without `messages`, `timer`,
// `connect-retry-counter`, `capabilities`, `local-as`, or `router-id`.
// PREVENTS: lightweight peer listing accidentally expanding to full detail payload.
func TestBarePeerAnswersEveryPeerLightweight(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:             netip.MustParseAddr("192.0.2.1"),
				Name:                "edge-1",
				GroupName:           "edges",
				PeerAS:              rpc.RemoteASOf(65001),
				LocalAS:             65000,
				RouterID:            0xC0000201,
				State:               plugin.PeerStateEstablished,
				FSMState:            fsmstate.Established,
				Uptime:              2 * time.Minute,
				NegotiationComplete: true,
				NegotiatedFamilies:  []family.Family{family.IPv4Unicast},
				UpdatesReceived:     12,
				UpdatesSent:         7,
				ConnectRetryCounter: 2,
			},
			{
				Address:   netip.MustParseAddr("192.0.2.2"),
				Name:      "edge-2",
				GroupName: "edges",
				PeerAS:    rpc.RemoteASOf(65002),
				LocalAS:   65000,
				State:     plugin.PeerStateConnecting,
				FSMState:  fsmstate.Active,
			},
		},
	}

	ctx := newDispatchContext(reactor)
	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	peers, ok := data["peers"].(map[string]any)
	require.True(t, ok)
	require.Len(t, peers, 2)

	row, ok := peers["192.0.2.1"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "established", row["state"])
	assert.Equal(t, "established", row["peer-state"])
	assert.Equal(t, "none", row["state-reason"])
	assert.Equal(t, "edge-1", row["name"])
	assert.Equal(t, "edges", row["group"])
	assert.Contains(t, row, "remote-as")
	assert.Contains(t, row, "uptime")

	for _, detailOnly := range []string{"messages", "timer", "connect-retry-counter", "capabilities", "local-as", "router-id"} {
		assert.NotContains(t, row, detailOnly, "bare show bgp peer must omit detail-only field %q", detailOnly)
	}
}

// TestPeerExtensiveReturnsDetailFields verifies that `show bgp peer | extensive`
// (bare and narrowed with `| limit peer`) returns full per-peer detail blocks.
//
// VALIDATES: `| extensive` carries `messages`, `timer`, `connect-retry-counter`,
// `capabilities`, `local-as`, and `router-id`.
// PREVENTS: `| extensive` silently degrading to the lightweight peer row.
func TestPeerExtensiveReturnsDetailFields(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:             netip.MustParseAddr("192.0.2.1"),
				Name:                "edge-1",
				PeerAS:              rpc.RemoteASOf(65001),
				LocalAS:             65000,
				RouterID:            0x0A000001,
				State:               plugin.PeerStateEstablished,
				FSMState:            fsmstate.Established,
				NegotiationComplete: true,
				NegotiatedFamilies:  []family.Family{family.IPv4Unicast},
				UpdatesReceived:     9,
				ConnectRetryCounter: 1,
				ReceiveHoldTime:     90 * time.Second,
				SendHoldTime:        90 * time.Second,
				KeepaliveTime:       30 * time.Second,
			},
			{
				Address:  netip.MustParseAddr("192.0.2.2"),
				Name:     "edge-2",
				PeerAS:   rpc.RemoteASOf(65002),
				LocalAS:  65000,
				State:    plugin.PeerStateConnecting,
				FSMState: fsmstate.Active,
			},
		},
	}

	ctx := newDispatchContext(reactor)

	bareResp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | extensive")
	require.NoError(t, err)
	barePeers := dispatchedDataMap(t, bareResp)["peers"].(map[string]any)
	require.Len(t, barePeers, 2)

	narrowResp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit peer 192.0.2.1 | extensive")
	require.NoError(t, err)
	narrowPeers := dispatchedDataMap(t, narrowResp)["peers"].(map[string]any)
	require.Len(t, narrowPeers, 1)

	row := narrowPeers["192.0.2.1"].(map[string]any)
	for _, want := range []string{"messages", "timer", "connect-retry-counter", "capabilities", "local-as", "router-id", "connect", "accept"} {
		assert.Contains(t, row, want, "show bgp peer | extensive must include detail field %q", want)
	}
}

// TestLimitPartitionsAndNarrowsPeerHandler exercises `| limit peer <sel>` across
// every peer selector form (IP, name, ASN, glob, comma list, exclusion, wildcard,
// chained limit) and every view (`bare`, `extensive`, `capabilities`, `statistics`,
// `session-facts`, and `show bgp peer history`), plus refusals of retired forms.
//
// VALIDATES: pipe-based peer narrowing replaces path selectors across Class S peer views.
// PREVENTS: silent full-set fallback, broken selector syntax, or stray retired spellings.
func TestLimitPartitionsAndNarrowsPeerHandler(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:             netip.MustParseAddr("192.0.2.1"),
				Name:                "edge-1",
				PeerAS:              rpc.RemoteASOf(65001),
				LocalAS:             65000,
				State:               plugin.PeerStateEstablished,
				FSMState:            fsmstate.Established,
				NegotiationComplete: true,
				NegotiatedFamilies:  []family.Family{family.IPv4Unicast},
			},
			{
				Address:             netip.MustParseAddr("192.0.2.2"),
				Name:                "edge-2",
				PeerAS:              rpc.RemoteASOf(65001),
				LocalAS:             65000,
				State:               plugin.PeerStateEstablished,
				FSMState:            fsmstate.Established,
				NegotiationComplete: true,
				NegotiatedFamilies:  []family.Family{family.IPv4Unicast},
			},
			{
				Address:             netip.MustParseAddr("198.51.100.3"),
				Name:                "core-3",
				PeerAS:              rpc.RemoteASOf(65002),
				LocalAS:             65000,
				State:               plugin.PeerStateEstablished,
				FSMState:            fsmstate.Established,
				NegotiationComplete: true,
				NegotiatedFamilies:  []family.Family{family.IPv4Unicast},
			},
		},
		peerCaps: &plugin.PeerCapabilitiesInfo{Families: []string{"ipv4/unicast"}},
		history: map[string][]plugin.FSMTransitionRecord{
			"192.0.2.1": {
				{From: "Active", To: "Established", Reason: "established"},
			},
		},
	}
	ctx := newDispatchContext(reactor)

	narrowCases := []struct {
		name      string
		cmd       string
		wantAddrs []string
	}{
		{"ip", "show bgp peer | limit peer 192.0.2.1", []string{"192.0.2.1"}},
		{"name", "show bgp peer | limit peer core-3", []string{"198.51.100.3"}},
		{"asn", "show bgp peer | limit peer as65001", []string{"192.0.2.1", "192.0.2.2"}},
		{"glob", "show bgp peer | limit peer 192.0.2.*", []string{"192.0.2.1", "192.0.2.2"}},
		{"comma", "show bgp peer | limit peer 192.0.2.1,198.51.100.3", []string{"192.0.2.1", "198.51.100.3"}},
		{"exclusion", "show bgp peer | limit peer !edge-1", []string{"192.0.2.2", "198.51.100.3"}},
		{"wildcard", "show bgp peer | limit peer *", []string{"192.0.2.1", "192.0.2.2", "198.51.100.3"}},
		{"chained_intersection", "show bgp peer | limit peer as65001 | limit peer !edge-1", []string{"192.0.2.2"}},
	}

	for _, tc := range narrowCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.cmd)
			require.NoError(t, err)
			peers := dispatchedDataMap(t, resp)["peers"].(map[string]any)
			require.Len(t, peers, len(tc.wantAddrs))
			for _, addr := range tc.wantAddrs {
				assert.Contains(t, peers, addr)
			}
		})
	}

	// Verify views honor `| limit peer` as well.
	for _, view := range []string{"extensive", "capabilities", "statistics", "session-facts"} {
		t.Run("view_"+view, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit peer edge-2 | "+view)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)

			raw, err := json.Marshal(resp.Data)
			require.NoError(t, err)
			assert.Contains(t, string(raw), "192.0.2.2")
			assert.NotContains(t, string(raw), "192.0.2.1")
			assert.NotContains(t, string(raw), "198.51.100.3")
		})
	}

	// `show bgp peer history` accepts one peer via `| limit peer <sel>` and refuses bare or multi-peer.
	t.Run("history_single_peer", func(t *testing.T) {
		resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer history | limit peer edge-1")
		require.NoError(t, err)
		data := dispatchedDataMap(t, resp)
		assert.Equal(t, "192.0.2.1", data["peer"])
	})
	t.Run("history_missing_limit", func(t *testing.T) {
		_, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer history")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "show bgp peer history | limit peer <peer>")
	})
	t.Run("history_multiple_peers", func(t *testing.T) {
		_, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer history | limit peer as65001")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "show bgp peer history | limit peer <peer>")
	})

	// Retired path forms fail with ErrUnknownCommand rather than succeeding as bare `show bgp peer`.
	for _, retired := range []string{
		"show bgp peer list",
		"show bgp peer 192.0.2.1 detail",
		"show bgp peer 192.0.2.1 history",
	} {
		t.Run("retired_"+retired, func(t *testing.T) {
			_, err := ctx.Server.Dispatcher().Dispatch(ctx, retired)
			require.Error(t, err)
			assert.True(t, errors.Is(err, pluginserver.ErrUnknownCommand), "want ErrUnknownCommand for %q, got %v", retired, err)
		})
	}
}

// The peer-save tests live in save_test.go, beside the handler. Six comment
// blocks stood here describing tests that no bodies followed: they were left
// when `set bgp peer <sel> save` was removed in 6c19edc321, and the command
// they describe is now `update bgp config`, which saves the whole running peer
// set rather than the peers a selector names.
