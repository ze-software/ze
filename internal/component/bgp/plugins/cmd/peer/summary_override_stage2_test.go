// Design: docs/architecture/api/commands.md — Stage 2 `summary` override and `peers` alias on `show bgp` and `show bgp family`
package peer

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: `show bgp` declares `summary` as a PipeFilter override (ArgNone,
// not an alias) and keeps `peers` as an alias expanding to `select peers`, while
// retired `show bgp family` carries neither.
// PREVENTS: `summary` colliding with the catalog operator in checkAlias, or
// `peers` retaining the retired `display` operator.
func TestBgpSummaryRegisteredAsOverrideAndPeersAsSelectAlias(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdBgp)
	foundSummary := false
	for _, f := range filters {
		if f.Name == pipeOpSummary {
			foundSummary = true
			assert.Equal(t, command.ArgNone, f.Argument)
			assert.Empty(t, f.Keys)
		}
	}
	assert.True(t, foundSummary, "%s must declare a summary override", cmdBgp)

	aliases := command.AliasesForCommand(cmdBgp)
	foundPeers := false
	for _, a := range aliases {
		assert.NotEqual(t, pipeOpSummary, a.Name, "summary must not remain an alias on %s", cmdBgp)
		if a.Name == "peers" {
			foundPeers = true
			assert.Equal(t, "select peers", a.Expansion)
		}
	}
	assert.True(t, foundPeers, "%s must declare the peers alias", cmdBgp)

	assert.Empty(t, command.PipeFiltersForCommand("show bgp family"), "retired show bgp family must not inherit show bgp pipe filters")
	assert.Empty(t, command.AliasesForCommand("show bgp family"), "retired show bgp family must not inherit show bgp aliases")
}

// VALIDATES: `show bgp | summary`, `show bgp | limit family ipv4/unicast | summary`,
// and `show bgp | peers` work end-to-end through Dispatcher.Dispatch and the
// pipe engine, emitting router/table aggregates plus compact 19-column peer
// rows for `summary` and full peer rows alone for `peers`.
// PREVENTS: migrating `summary` from alias to override from dropping aggregates,
// leaking non-summary counters, breaking text column labels, or breaking
// `| peers`.
func TestBgpSummaryOverrideAndPeersAliasEndToEnd(t *testing.T) {
	established := time.Date(2026, 12, 1, 15, 30, 0, 123, time.UTC)
	reactor := &mockReactor{
		stats: plugin.ReactorStats{
			RouterID:            0xc00002fe,
			LocalAS:             65000,
			Uptime:              2 * time.Hour,
			PeerRecordSizeBytes: 256,
		},
		peers: []plugin.PeerInfo{
			{
				Address:                 netip.MustParseAddr("192.0.2.1"),
				Name:                    "edge1",
				Description:             "transit",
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
				KeepalivesReceived:      15,
				ConnectionsDropped:      2,
			},
			{
				Address:                netip.MustParseAddr("192.0.2.2"),
				Name:                   "edge2",
				State:                  plugin.PeerStateIdleHold,
				FSMState:               fsmstate.Idle,
				StateReason:            plugin.PeerStateReasonOperatorShutdown,
				ReasonDetail:           "scheduled maintenance",
				AdministrativeDown:     true,
				ConfiguredFamilies:     []family.Family{family.IPv4Unicast},
				OutgoingBufferMeasured: true,
			},
		},
	}
	ctx := newDispatchContext(reactor)

	for _, tc := range []struct {
		path   string
		scoped bool
	}{
		{path: "show bgp", scoped: false},
		{path: "show bgp | limit family ipv4/unicast", scoped: true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			resp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.path+" | summary | json")
			require.NoError(t, err)
			rendered, ok := resp.Data.(plugin.RawJSON)
			require.True(t, ok)

			var doc map[string]any
			require.NoError(t, json.Unmarshal([]byte(rendered), &doc))
			assert.Equal(t, "192.0.2.254", doc[fieldRouterID])
			assert.EqualValues(t, 65000, doc[fieldLocalAS])
			assert.Equal(t, "2h0m0s", doc[fieldUptime])
			assert.EqualValues(t, 2, doc["peers-configured"])
			assert.EqualValues(t, 1, doc["peers-established"])
			assert.EqualValues(t, 8192, doc[fieldPeerOutgoingBufferBytes])
			assert.EqualValues(t, 512, doc[fieldPeerRecordBytes])
			if tc.scoped {
				assert.Equal(t, "ipv4/unicast", doc["family"])
				assert.EqualValues(t, 2, doc["peers-in-family"])
			}

			peersRaw, ok := doc[fieldPeers].([]any)
			require.True(t, ok)
			require.Len(t, peersRaw, 2)

			up, ok := peersRaw[0].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "192.0.2.1", up[fieldAddress])
			assert.Equal(t, "edge1", up[fieldPeer])
			assert.Equal(t, "established", up[fieldState])
			assert.Equal(t, "established", up[fieldPeerState])
			assert.Equal(t, "none", up[fieldStateReason])
			assert.Equal(t, "1m0s", up["up-down"])
			assert.Equal(t, established.Format(time.RFC3339Nano), up["established-at"])
			assert.EqualValues(t, 12, up["messages-received"])
			assert.EqualValues(t, 8, up["messages-sent"])
			assert.EqualValues(t, 0, up[fieldIncomingQueueUpdates])
			assert.EqualValues(t, 4, up[fieldOutgoingQueueWorkItems])
			assert.EqualValues(t, 8192, up[fieldOutgoingBufferBytes])
			assert.Equal(t, "transit", up[fieldDescription])
			assert.NotContains(t, up, "session-messages-received")
			assert.NotContains(t, up, "session-messages-sent")
			assert.NotContains(t, up, fieldKeepalivesReceived)
			assert.NotContains(t, up, fieldConnectionsDropped)

			down, ok := peersRaw[1].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "idle", down[fieldState])
			assert.Equal(t, "idle-hold", down[fieldPeerState])
			assert.Equal(t, true, down["administrative-down"])
			assert.NotContains(t, down, fieldReasonDetail)
			assert.NotContains(t, down, "established-at")

			textResp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.path+" | summary | text")
			require.NoError(t, err)
			encodedText, err := json.Marshal(textResp.Data)
			require.NoError(t, err)
			var textOut string
			require.NoError(t, json.Unmarshal(encodedText, &textOut))
			for _, needle := range []string{
				"192.0.2.254", "65000", "peers:", "Neighbor", "192.0.2.1",
				"MsgRcvd", "InQ (UPDATEs)", "OutQ (work items)", "Out buffer (bytes)",
			} {
				assert.Contains(t, textOut, needle)
			}
			assert.NotContains(t, textOut, "session-messages")
			assert.NotContains(t, textOut, fieldConnectionsDropped)

			peersResp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.path+" | peers | json")
			require.NoError(t, err)
			peersJSON, ok := peersResp.Data.(plugin.RawJSON)
			require.True(t, ok)
			var fullRows []map[string]any
			if err := json.Unmarshal([]byte(peersJSON), &fullRows); err != nil {
				var wrapped struct {
					Peers []map[string]any `json:"peers"`
				}
				require.NoError(t, json.Unmarshal([]byte(peersJSON), &wrapped))
				fullRows = wrapped.Peers
			}
			require.Len(t, fullRows, 2)
			assert.EqualValues(t, 6, fullRows[0]["session-messages-received"])
			assert.EqualValues(t, 2, fullRows[0][fieldConnectionsDropped])
		})
	}
}

// VALIDATES: `| capabilities` typed after the `| summary` override on
// `show bgp` is refused when the line is built, its fix the line holding
// only the later view; `| summary` typed after `| capabilities` is not handed
// to the command, which is handed the capabilities view alone and the engine
// runs the generic `| summary` over its answer.
// PREVENTS: a multi-view pipe chain reaching the handler, which refuses two
// views as an internal fault (TestShowBGPTwoViewsAreAnInternalFault).
func TestBgpSummaryOverrideConflictsWithCapabilitiesView(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{})
	_, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp | summary | capabilities")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "fix: show bgp | capabilities")

	line, err := command.ReadDispatchLine("show bgp | capabilities | summary")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	declared := line.DeclaredOperations()
	require.Len(t, declared, 1, "the command is handed one view: %+v", declared)
	assert.Equal(t, pipeOpCapabilities, declared[0].Name)
}
