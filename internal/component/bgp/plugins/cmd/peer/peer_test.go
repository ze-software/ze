package peer

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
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
	assertStateKeys := func(t *testing.T, row map[string]any) {
		t.Helper()
		assert.Equal(t, "idle", row["state"])
		assert.Equal(t, "connecting", row["peer-state"])
		assert.Equal(t, "connect-refused", row["state-reason"])
		assert.Equal(t, detail, row["reason-detail"])
		assert.Equal(t, "2026-12-03T12:00:11.125Z", row["next-retry"])
		assert.NotContains(t, row, "fsm-state")
	}
	// `show bgp` and its `| status` view answer a record holding the rows
	// under "peers".
	for _, path := range []string{"show bgp", "show bgp | status"} {
		t.Run(path, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, path+" | json")
			require.NoError(t, err)
			raw, ok := resp.Data.(plugin.RawJSON)
			require.True(t, ok)
			var payload struct {
				Peers []map[string]any `json:"peers"`
			}
			require.NoError(t, json.Unmarshal([]byte(raw), &payload))
			require.Len(t, payload.Peers, 1)
			assertStateKeys(t, payload.Peers[0])
		})
	}
	// `show bgp peer` answers the rows themselves. Its `| capabilities` and
	// `| statistics` aliases select named columns, not the state keys.
	for _, path := range []string{
		"show bgp peer",
		"show bgp peer | limit ip " + address,
		"show bgp peer | limit family ipv4/unicast",
	} {
		t.Run(path, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, path+" | json")
			require.NoError(t, err)
			rows := dispatchedPeerRows(t, resp)
			require.Len(t, rows, 1)
			assertStateKeys(t, rows[0])
		})
	}
}

// TestBgpHandlerRPCs verifies BGP handler RPCs are registered via init().
//
// VALIDATES: All BGP handler RPCs are self-registered via pluginserver.RegisterRPCs.
// PREVENTS: Lost handlers during migration to init()-based registration.
func TestBgpHandlerRPCs(t *testing.T) {
	rpcs := plugindispatch.AllBuiltinRPCs()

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

	// Peer ops (teardown/notify/disable/enable/pause/resume/flush/clear-advertised/create/delete/prefix-update/save/update-delay) + overview + session-peer-ready.
	// The former list, history, health and family commands now use the
	// views of ze-bgp:overview (show bgp) and ze-bgp:peers (show bgp peer).
	assert.GreaterOrEqual(t, bgpCount, 10, "expected at least 10 BGP handler RPCs from peer package")
}

// TestHandlerPeerList verifies handleBgpOverview returns peer info in peers[].
//
// VALIDATES: Unified show bgp handler returns all peers from reactor.
// PREVENTS: Handler unable to access reactor via CommandContext.
func TestHandlerPeerList(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished, Uptime: time.Minute},
			{Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002), State: plugin.PeerStateStopped},
		},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected map response data")
	peers, ok := data["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok, "expected peers array")
	require.Len(t, peers, 2)
	assert.Equal(t, "192.0.2.1", peers[0][fieldAddress])
	assert.Equal(t, "192.0.2.2", peers[1][fieldAddress])
}

// TestHandlerPeerListNilReactor verifies handleBgpOverview errors without reactor.
//
// VALIDATES: Handler returns error when reactor is nil.
// PREVENTS: Nil pointer dereference when server has no reactor.
func TestHandlerPeerListNilReactor(t *testing.T) {
	ctx := newTestContext(nil)

	_, err := handleBgpOverview(ctx, commandtest.Args())
	require.Error(t, err)
}

// peerLimitArgs returns ValidatedArgs carrying one `| limit ip <address>` pipe operation.
func peerLimitArgs(selector string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{{
		Name: pipeOpLimit,
		Args: []string{limitKeyIP, selector},
	}})
}

// TestBarePeerAnswersEveryPeerLightweight verifies that `show bgp peer`
// answers every peer's row without eagerly serializing lazy branches,
// `show bgp | summary` keeps the compact peer row without detail-only blocks,
// and `show bgp peer peer` looks for a peer named `peer`.
//
// VALIDATES: `show bgp peer` rows, compact `show bgp | summary` omission of
// detail-only blocks, and the ordinary refusal of an unknown peer name.
// PREVENTS: lazy branches leaking on bare `show bgp peer`, `| summary` expanding to
// detail blocks, or a missing peer succeeding silently.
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

	// Unified bare `show bgp peer` emits every peer in peers[] and omits lazy branches.
	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	peers := peerRowList(t, resp)
	require.Len(t, peers, 2)

	row := peers[0]
	assert.Equal(t, "192.0.2.1", row[fieldAddress])
	assert.Equal(t, "edge-1", row[fieldName])
	assert.Equal(t, "edges", row[fieldGroup])
	assert.Equal(t, "established", row["state"])
	assert.Equal(t, "established", row["peer-state"])
	assert.Equal(t, "none", row["state-reason"])
	assert.Contains(t, row, "remote-as")
	assert.Contains(t, row, "uptime")
	assert.NotContains(t, row, fieldHistory, "bare show bgp must omit lazy history branch")
	assert.NotContains(t, row, fieldSessionFacts, "bare show bgp must omit lazy session-facts branch")

	// Compact `show bgp | summary` omits detail-only blocks.
	sumResp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp | summary")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, sumResp.Status)
	sumPeers, ok := dispatchedDataMap(t, sumResp)["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, sumPeers, 2)
	sumRow := sumPeers[0]
	for _, detailOnly := range []string{"messages", "timers", "connect-retry-counter", "capabilities", "local-as", "router-id"} {
		assert.NotContains(t, sumRow, detailOnly, "show bgp | summary must omit detail-only field %q", detailOnly)
	}

	// In `show bgp peer peer`, the second `peer` is a name, which
	// no peer holds, so it gets the actionable refusal of `| limit name peer`.
	formerResp, formerErr := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer peer")
	require.Error(t, formerErr)
	assertUnmatchedPeer(t, formerErr, "peer", "show bgp peer | limit name edge-1")
	require.NotNil(t, formerResp)
	assert.Equal(t, plugin.StatusError, formerResp.Status)
	assert.Contains(t, formerResp.Error, "fix: show bgp peer | limit name edge-1")
}

// TestPeerExtensiveReturnsDetailFields verifies that every `show bgp peer` row
// (bare and narrowed with `| limit name`) carries the full per-peer detail
// blocks the deleted `| extensive` view used to add.
//
// VALIDATES: the row carries `messages`, `timers`, `connect-retry-counter`,
// `capabilities`, `local-as`, and `router-id`.
// PREVENTS: the peer row silently degrading to a compact row.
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

	bareResp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer")
	require.NoError(t, err)
	barePeers := dispatchedPeerRows(t, bareResp)
	require.Len(t, barePeers, 2)

	narrowResp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit ip 192.0.2.1")
	require.NoError(t, err)
	narrowPeers := dispatchedPeerRows(t, narrowResp)
	require.Len(t, narrowPeers, 1)

	row := narrowPeers[0]
	assert.Equal(t, "192.0.2.1", row[fieldAddress])
	for _, want := range []string{"messages", "timers", "connect-retry-counter", "capabilities", "local-as", "router-id", "connect", "accept"} {
		assert.Contains(t, row, want, "show bgp peer row must include detail field %q", want)
	}
}

// TestLimitPartitionsAndNarrowsPeerHandler exercises `| limit` across
// every peer selector form (IP, name, ASN, glob, comma list, exclusion, wildcard,
// chained limit) and every view (`bare`, `capabilities`, `statistics`,
// `session-facts`, and `| history` as a flat transition array under Choice C-2(a)),
// plus the ordinary refusals of the former `show bgp peer*` forms.
//
// VALIDATES: pipe-based peer narrowing on unified `show bgp peer` across all views.
// PREVENTS: silent full-set fallback, broken selector syntax, or a former
// spelling answered rather than refused.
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
		history: map[string][]plugin.FSMTransitionRecord{
			"192.0.2.1": {
				{From: "Active", To: "Established", Reason: "established"},
			},
			"192.0.2.2": {
				{From: "OpenConfirm", To: "Established", Reason: "keepalive"},
			},
		},
	}
	ctx := newDispatchContext(reactor)

	narrowCases := []struct {
		name      string
		cmd       string
		wantAddrs []string
	}{
		{"ip", "show bgp peer | limit ip 192.0.2.1", []string{"192.0.2.1"}},
		{"name", "show bgp peer | limit name core-3", []string{"198.51.100.3"}},
		{"asn", "show bgp peer | limit asn 65001", []string{"192.0.2.1", "192.0.2.2"}},
		{"glob", "show bgp peer | limit ip 192.0.2.*", []string{"192.0.2.1", "192.0.2.2"}},
		{"comma", "show bgp peer | limit ip 192.0.2.1,198.51.100.3", []string{"192.0.2.1", "198.51.100.3"}},
		{"exclusion", "show bgp peer | limit name !edge-1", []string{"192.0.2.2", "198.51.100.3"}},
		{"wildcard", "show bgp peer | limit ip *", []string{"192.0.2.1", "192.0.2.2", "198.51.100.3"}},
		{"chained_intersection", "show bgp peer | limit asn 65001 | limit name !edge-1", []string{"192.0.2.2"}},
	}

	for _, tc := range narrowCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.cmd)
			require.NoError(t, err)
			peers := dispatchedPeerRows(t, resp)
			require.Len(t, peers, len(tc.wantAddrs))
			gotAddrs := make([]string, 0, len(peers))
			for _, peerMap := range peers {
				addr, ok := peerMap[fieldAddress].(string)
				require.True(t, ok)
				gotAddrs = append(gotAddrs, addr)
			}
			assert.Equal(t, tc.wantAddrs, gotAddrs)
		})
	}

	// Verify views honor `| limit name` as well.
	for _, view := range []string{"capabilities", "statistics", "session-facts"} {
		t.Run("view_"+view, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit name edge-2 | "+view)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)

			raw, err := json.Marshal(resp.Data)
			require.NoError(t, err)
			assert.Contains(t, string(raw), "192.0.2.2")
			assert.NotContains(t, string(raw), "192.0.2.1")
			assert.NotContains(t, string(raw), "198.51.100.3")
		})
	}

	// Under Choice C-2(a), `show bgp peer | history` returns a flat transition array
	// across single, multi-peer, and bare queries.
	t.Run("history_single_peer", func(t *testing.T) {
		resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit name edge-1 | history")
		require.NoError(t, err)
		data := dispatchedDataMap(t, resp)
		assert.Equal(t, float64(1), data[fieldCount])
		rows, ok := data[fieldTransitions].([]any)
		require.True(t, ok)
		require.Len(t, rows, 1)
		row, ok := rows[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge-1", row[fieldName])
	})
	t.Run("history_bare_flat_array", func(t *testing.T) {
		resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | history")
		require.NoError(t, err)
		data := dispatchedDataMap(t, resp)
		assert.Equal(t, float64(2), data[fieldCount])
		rows, ok := data[fieldTransitions].([]any)
		require.True(t, ok)
		require.Len(t, rows, 2)
		row0, ok := rows[0].(map[string]any)
		require.True(t, ok)
		row1, ok := rows[1].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row0[fieldAddress])
		assert.Equal(t, "192.0.2.2", row1[fieldAddress])
	})
	t.Run("history_multiple_peers", func(t *testing.T) {
		resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit asn 65001 | history")
		require.NoError(t, err)
		data := dispatchedDataMap(t, resp)
		assert.Equal(t, float64(2), data[fieldCount])
		rows, ok := data[fieldTransitions].([]any)
		require.True(t, ok)
		require.Len(t, rows, 2)
		row0, ok := rows[0].(map[string]any)
		require.True(t, ok)
		row1, ok := rows[1].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row0[fieldAddress])
		assert.Equal(t, "192.0.2.2", row1[fieldAddress])
	})

	// The former `show bgp peer*` path forms get the ordinary answer of the
	// words they hold: one word is the default name key's value, which no peer
	// holds, and two or more words are never that value.
	t.Run("former_show bgp peer", func(t *testing.T) {
		_, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer peer")
		require.Error(t, err)
		assertUnmatchedPeer(t, err, "peer", "show bgp peer | limit name core-3")
	})
	for _, former := range []string{
		"show bgp peer peer list",
		"show bgp peer peer 192.0.2.1 detail",
		"show bgp peer peer history",
		"show bgp peer peer 192.0.2.1 history",
	} {
		t.Run("former_"+former, func(t *testing.T) {
			_, err := ctx.Server.Dispatcher().Dispatch(ctx, former)
			require.Error(t, err)
			assertLeftoverWords(t, err, former)
		})
	}
}

// TestPeerLimitSelectorsFailClosed verifies peerLimitSelectors skips family
// limits and non-limit pipe operations while failing closed on malformed
// argument counts, unknown limit keys, and invalid values.
//
// VALIDATES: peerLimitSelectors accepts name/ip/asn, skips family, and refuses
// len(Args) != 2 or unknown keys with a defect opererr.Error.
// PREVENTS: an unexpected limit key or malformed limit argument silently
// widening a query to all peers.
func TestPeerLimitSelectorsFailClosed(t *testing.T) {
	t.Run("skips_family_and_non_limit_ops", func(t *testing.T) {
		limits, fault := peerLimitSelectors([]command.PipeOperation{
			{Name: pipeOpHistory},
			{Name: pipeOpLimit, Args: []string{limitKeyFamily, "ipv4/unicast"}},
			{Name: pipeOpLimit, Args: []string{limitKeyName, "edge-1"}},
		})
		require.Nil(t, fault)
		require.Len(t, limits, 1)
		assert.Equal(t, "edge-1", limits[0].value)
	})

	refusalCases := []struct {
		name string
		op   command.PipeOperation
	}{
		{"no_args", command.PipeOperation{Name: pipeOpLimit}},
		{"one_arg", command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyName}}},
		{"three_args", command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyName, "edge-1", "extra"}}},
		{"unknown_key_peer", command.PipeOperation{Name: pipeOpLimit, Args: []string{"peer", "edge-1"}}},
		{"unknown_key_bogus", command.PipeOperation{Name: pipeOpLimit, Args: []string{"bogus", "value"}}},
		{"empty_key", command.PipeOperation{Name: pipeOpLimit, Args: []string{"", "edge-1"}}},
		{"invalid_name_value", command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyName, "192.0.2.1"}}},
		{"invalid_ip_value", command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyIP, "edge-1"}}},
		{"invalid_asn_value", command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyASN, "as65001"}}},
	}
	for _, tc := range refusalCases {
		t.Run(tc.name, func(t *testing.T) {
			limits, fault := peerLimitSelectors([]command.PipeOperation{tc.op})
			require.NotNil(t, fault, "expected defect refusal for %+v", tc.op)
			assert.Nil(t, limits)
			assert.Contains(t, fault.Problem(), "invalid limit")
			assert.Equal(t, cmdBgpPeer, fault.Fix())
		})
	}
}

// The peer-save tests live in save_test.go, beside the handler. Six comment
// blocks stood here describing tests that no bodies followed: they were left
// when `set bgp peer <sel> save` was removed in 6c19edc321, and the command
// they describe is now `update bgp config`, which saves the whole running peer
// set rather than the peers a selector names.
