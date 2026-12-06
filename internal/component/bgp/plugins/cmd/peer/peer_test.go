package peer

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
		{path: "show bgp peer list", keyed: true},
		{path: "show bgp peer " + address + " detail", keyed: true},
		{path: "show bgp health"},
		{path: "show bgp peer " + address + " detail | capabilities"},
		{path: "show bgp peer " + address + " detail | statistics"},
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

	// 6 peer ops (teardown/pause/resume/flush/list/detail) + 2 overview (show bgp / show bgp family) + 2 peer history/health + 1 session-peer-ready
	// Moved: add/save out of this package; delete is ze-bgp:peer-delete, prefix-update is ze-bgp:update-peer-prefix
	// Removed: ze-bgp:warnings (replaced by report bus + ze-cmd:show-warnings, see plan/spec-report-bus.md)
	// Moved to pipe operations: capabilities and statistics (on show bgp, show bgp family, and show bgp peer detail)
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

// The peer-save tests live in save_test.go, beside the handler. Six comment
// blocks stood here describing tests that no bodies followed: they were left
// when `set bgp peer <sel> save` was removed in 6c19edc321, and the command
// they describe is now `update bgp config`, which saves the whole running peer
// set rather than the peers a selector names.
