// Design: docs/architecture/api/commands.md -- BGP summary projection on both command paths.
package peer

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
)

func TestBgpSummaryPipeKeepsSessionRows(t *testing.T) {
	established := time.Date(2026, 12, 1, 15, 30, 0, 123, time.UTC)
	const heldReason = "operator-shutdown"
	const heldDetail = "scheduled maintenance"
	reactor := &mockReactor{stats: plugin.ReactorStats{PeerRecordSizeBytes: 256}, peers: []plugin.PeerInfo{
		{
			Address:                 netip.MustParseAddr("192.0.2.1"),
			State:                   plugin.PeerStateEstablished,
			FSMState:                fsmstate.Established,
			EstablishedAt:           established,
			Uptime:                  time.Minute,
			NegotiatedFamilies:      []family.Family{family.IPv4Unicast},
			WireMessagesMeasured:    true,
			WireMessagesReceived:    12,
			WireMessagesSent:        8,
			SessionMessagesMeasured: true,
			SessionMessagesReceived: 6,
			SessionMessagesSent:     5,
			IncomingQueueMeasured:   true,
			OutgoingQueueMeasured:   true,
			OutgoingQueueWorkItems:  4,
			OutgoingBufferMeasured:  true,
			OutgoingBufferBytes:     8192,
		},
		{
			Address:                netip.MustParseAddr("192.0.2.2"),
			State:                  plugin.PeerStateIdleHold,
			FSMState:               fsmstate.Idle,
			StateReason:            plugin.PeerStateReasonOperatorShutdown,
			ReasonDetail:           heldDetail,
			AdministrativeDown:     true,
			ConfiguredFamilies:     []family.Family{family.IPv4Unicast},
			OutgoingBufferMeasured: true,
		},
	}}
	ctx := newDispatchContext(reactor)
	// `show bgp` takes no `| limit`, so its summary is never scoped to a family.
	for _, path := range []string{"show bgp"} {
		t.Run(path, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, path+" | summary | json")
			require.NoError(t, err)
			rendered, ok := resp.Data.(plugin.RawJSON)
			require.True(t, ok)
			var payload struct {
				Peers                   []map[string]any `json:"peers"`
				PeerOutgoingBufferBytes uint64           `json:"peer-outgoing-buffer-bytes"`
				PeerRecordBytes         uint64           `json:"peer-record-bytes"`
			}
			require.NoError(t, json.Unmarshal([]byte(rendered), &payload))
			require.Len(t, payload.Peers, 2)
			up, down := payload.Peers[0], payload.Peers[1]
			assert.Equal(t, "established", up["state"])
			assert.Equal(t, "established", up["peer-state"])
			assert.Equal(t, "none", up["state-reason"])
			assert.NotContains(t, up, "fsm-state")
			assert.Equal(t, established.Format(time.RFC3339Nano), up["established-at"])
			assert.Equal(t, "1m0s", up["up-down"])
			assert.Equal(t, float64(12), up["messages-received"])
			assert.Equal(t, float64(8), up["messages-sent"])
			assert.Equal(t, float64(0), up[fieldIncomingQueueUpdates])
			assert.Equal(t, float64(4), up[fieldOutgoingQueueWorkItems])
			assert.Equal(t, float64(8192), up[fieldOutgoingBufferBytes])
			assert.Equal(t, "idle", down["state"])
			assert.Equal(t, "idle-hold", down["peer-state"])
			assert.Equal(t, heldReason, down["state-reason"])
			assert.NotContains(t, down, "fsm-state")
			assert.NotContains(t, down, "reason-detail")
			assert.Equal(t, "never", down["up-down"])
			assert.Equal(t, true, down["administrative-down"])
			assert.NotContains(t, down, "established-at")
			assert.NotContains(t, down, fieldIncomingQueueUpdates)
			assert.NotContains(t, down, fieldOutgoingQueueWorkItems)
			assert.Equal(t, float64(0), down[fieldOutgoingBufferBytes])
			assert.Equal(t, uint64(8192), payload.PeerOutgoingBufferBytes)
			assert.Equal(t, uint64(512), payload.PeerRecordBytes)

			full, err := ctx.Server.Dispatcher().Dispatch(ctx, path+" | json")
			require.NoError(t, err)
			raw, ok := full.Data.(plugin.RawJSON)
			require.True(t, ok)
			require.NoError(t, json.Unmarshal([]byte(raw), &payload))
			require.Len(t, payload.Peers, 2)
			assert.Equal(t, float64(6), payload.Peers[0]["session-messages-received"])
			assert.Equal(t, float64(5), payload.Peers[0]["session-messages-sent"])
			assert.Equal(t, heldDetail, payload.Peers[1]["reason-detail"])
			assert.NotContains(t, payload.Peers[0], "reason-detail")
			assert.NotContains(t, payload.Peers[1], "next-retry")

			// `| select peers` is what the retired `| peers` alias expanded to
			// (docs/architecture/api/commands.md, Design decisions, 2026-12-14).
			selected, err := ctx.Server.Dispatcher().Dispatch(ctx, path+" | select peers | json")
			require.NoError(t, err)
			raw, ok = selected.Data.(plugin.RawJSON)
			require.True(t, ok)
			var fullRows []map[string]any
			if err := json.Unmarshal([]byte(raw), &fullRows); err != nil {
				var wrapped struct {
					Peers []map[string]any `json:"peers"`
				}
				require.NoError(t, json.Unmarshal([]byte(raw), &wrapped))
				fullRows = wrapped.Peers
			}
			assert.Equal(t, payload.Peers, fullRows)
		})
	}
}

// VALIDATES: `show bgp` sums buffered bytes across its peers when every live
// peer measured them, an unmeasured peer suppresses the total that would
// include it, and a family-selected `show bgp peer` row keeps its own figure.
func TestBgpSummarySumsMeasuredBuffersForSelectedPeers(t *testing.T) {
	reactor := &mockReactor{stats: plugin.ReactorStats{PeerRecordSizeBytes: 256}, peers: []plugin.PeerInfo{
		{
			Address:                netip.MustParseAddr("192.0.2.1"),
			ConfiguredFamilies:     []family.Family{family.IPv4Unicast},
			NegotiatedFamilies:     []family.Family{family.IPv4Unicast},
			OutgoingBufferMeasured: true,
			OutgoingBufferBytes:    8192,
		},
		{
			Address:            netip.MustParseAddr("192.0.2.2"),
			ConfiguredFamilies: []family.Family{family.IPv6Unicast},
		},
	}}
	ctx := newTestContext(reactor)
	global, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)
	globalData, ok := global.Data.(plugin.Map)
	require.True(t, ok)
	require.NotContains(t, globalData, fieldPeerOutgoingBufferBytes)
	require.Len(t, globalData["peers"], 2)

	// `show bgp peer | limit family` answers the selected rows alone, with no
	// aggregate: the measured peer's row carries its own buffer.
	ipv4, err := handleBgpPeers(ctx, familyLimitArgs(family.IPv4Unicast))
	require.NoError(t, err)
	rows := peerRowList(t, ipv4)
	require.Len(t, rows, 1)
	assert.Equal(t, "192.0.2.1", rows[0]["address"])
	assert.Equal(t, true, rows[0]["family-negotiated"])
	assert.Equal(t, uint64(8192), rows[0][fieldOutgoingBufferBytes])

	// With every live peer measured, `show bgp` sums their buffers.
	reactor.peers[1].OutgoingBufferMeasured = true
	reactor.peers[1].OutgoingBufferBytes = 1024
	measured, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)
	measuredData, ok := measured.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, uint64(9216), measuredData[fieldPeerOutgoingBufferBytes])
	assert.Equal(t, uint64(512), measuredData[fieldPeerRecordBytes])
}

func TestBgpSummaryTextShowsPeerColumns(t *testing.T) {
	established := time.Date(2026, 12, 1, 15, 25, 0, 0, time.UTC)
	reactor := &mockReactor{
		stats: plugin.ReactorStats{
			RouterID: 0xc00002fe,
			LocalAS:  65000,
		},
		peers: []plugin.PeerInfo{
			{
				Address:                 netip.MustParseAddr("192.0.2.1"),
				State:                   plugin.PeerStateConnecting,
				FSMState:                fsmstate.OpenSent,
				StateReason:             plugin.PeerStateReasonNone,
				EstablishedAt:           established,
				Uptime:                  5 * time.Minute,
				ConfiguredFamilies:      []family.Family{family.IPv4Unicast},
				NegotiatedFamilies:      []family.Family{family.IPv4Unicast},
				WireMessagesMeasured:    true,
				WireMessagesReceived:    10,
				SessionMessagesMeasured: true,
				SessionMessagesReceived: 5,
				IncomingQueueMeasured:   true,
				OutgoingQueueMeasured:   true,
				OutgoingQueueWorkItems:  4,
				OutgoingBufferMeasured:  true,
				OutgoingBufferBytes:     8192,
			},
		},
	}
	ctx := newDispatchContext(reactor)
	// `show bgp` takes no `| limit`, so its summary is never scoped to a family.
	for _, path := range []string{"show bgp"} {
		t.Run(path, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, path+" | summary | text")
			require.NoError(t, err)
			encoded, err := json.Marshal(resp.Data)
			require.NoError(t, err)
			var out string
			require.NoError(t, json.Unmarshal(encoded, &out))
			// The state cell (AC-7 Q-2) replaces the peer-state, state-reason
			// and administrative-down columns, so the text shows the FSM state
			// alone ("opensent": its reason is none). A reason other than none
			// reaching the text, `idle (notification-received)`, is proved by
			// TestShowBGPSummaryStateCellTextAndTable (state_cell_test.go).
			for _, value := range []string{"192.0.2.254", "65000", fieldAddress, "192.0.2.1", "opensent", "5m0s", "2026-12-01T15:25:00Z", summaryFieldMessagesReceived, fieldIncomingQueueUpdates, fieldOutgoingQueueWorkItems, fieldOutgoingBufferBytes} {
				assert.Contains(t, out, value)
			}
			assert.NotContains(t, out, "session-messages")
			assert.NotContains(t, out, "connecting", "the peer state is not shown in the text cell")
			for _, heading := range []string{fieldPeerState, fieldStateReason, summaryFieldAdministrativeDown} {
				assert.NotContains(t, out, heading, "the cell replaced this column")
			}
		})
		t.Run(path+" json", func(t *testing.T) {
			// The structured format keeps the four state fields apart.
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, path+" | summary | json")
			require.NoError(t, err)
			rendered, ok := resp.Data.(plugin.RawJSON)
			require.True(t, ok)
			var payload struct {
				Peers []map[string]any `json:"peers"`
			}
			require.NoError(t, json.Unmarshal([]byte(rendered), &payload))
			require.NotEmpty(t, payload.Peers)
			row := payload.Peers[0]
			assert.Equal(t, "opensent", row[fieldState])
			assert.Equal(t, "connecting", row[fieldPeerState])
			assert.Equal(t, "none", row[fieldStateReason])
			assert.Equal(t, false, row[summaryFieldAdministrativeDown])
		})
	}
}

func TestBgpFamilyRejectsKeywordsAndExtraValues(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{})
	for _, invocation := range []string{
		"show bgp peer family afi ipv4 safi unicast",
		"show bgp peer family ipv4 unicast unicast",
		"show bgp peer family unicast ipv4",
		"show bgp peer family ipv4",
		"show bgp peer | limit family bogus/safi",
		"show bgp peer | limit family ipv4",
		"show bgp peer | limit family ipv4;rm",
		"show bgp peer | limit family",
	} {
		t.Run(invocation, func(t *testing.T) {
			_, err := ctx.Server.Dispatcher().Dispatch(ctx, invocation)
			require.Error(t, err)
		})
	}
}
