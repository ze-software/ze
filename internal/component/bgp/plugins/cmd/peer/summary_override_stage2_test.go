// Design: docs/architecture/api/commands.md — Stage 2 `summary` override on `show bgp`; `show bgp peer` declares no `peers` alias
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
// not an alias), `show bgp peer` declares neither a `summary` override nor a
// `peers` alias, and a path below `show bgp peer` carries neither
// (docs/architecture/api/commands.md, Design decisions, the third 2026-12-14
// row).
// PREVENTS: `summary` colliding with the catalog operator in checkAlias, or a
// `| peers` view naming the peer subject a second time.
func TestBgpSummaryRegisteredAsOverrideAndPeersAsSelectAlias(t *testing.T) {
	foundSummary := false
	for _, f := range command.PipeFiltersForCommand(cmdBgp) {
		if f.Name == pipeOpSummary {
			foundSummary = true
			assert.Equal(t, command.ArgNone, f.Argument)
			assert.Empty(t, f.Keys)
		}
	}
	assert.True(t, foundSummary, "%s must declare a summary override", cmdBgp)
	for _, f := range command.PipeFiltersForCommand(cmdBgpPeer) {
		assert.NotEqual(t, pipeOpSummary, f.Name, "%s must leave `| summary` to the generic operator", cmdBgpPeer)
	}

	// The subject is the peer list, so it declares no `peers` alias
	// (docs/architecture/api/commands.md, Design decisions, 2026-12-14).
	aliases := command.AliasesForCommand(cmdBgpPeer)
	foundPeers := false
	for _, a := range aliases {
		assert.NotEqual(t, pipeOpSummary, a.Name, "summary must not remain an alias on %s", cmdBgpPeer)
		if a.Name == fieldPeers {
			foundPeers = true
		}
	}
	assert.False(t, foundPeers, "%s is the peer list and must declare no peers alias", cmdBgpPeer)
	for _, a := range command.AliasesForCommand(cmdBgp) {
		assert.NotEqual(t, pipeOpSummary, a.Name, "summary must not remain an alias on %s", cmdBgp)
	}

	assert.Empty(t, command.PipeFiltersForCommand("show bgp family"), "a word below show bgp must not inherit its summary and status overrides")
	assert.Empty(t, command.AliasesForCommand("show bgp family"), "a word below show bgp must not inherit its aliases")
}

// VALIDATES: `show bgp | summary` and `show bgp | select peers` work end-to-end
// through Dispatcher.Dispatch
// and the pipe engine, emitting router/table aggregates plus compact 19-column
// peer rows for `summary` and full peer rows alone for `| select peers`.
// PREVENTS: migrating `summary` from alias to override from dropping aggregates,
// leaking non-summary counters, breaking text column labels, or losing the
// full peer rows once `| peers` went.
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

	// `show bgp` takes no `| limit`, so the summary is never scoped to a
	// family (docs/architecture/api/commands.md, Design decisions, the third
	// 2026-12-14 row).
	for _, tc := range []struct {
		path string
	}{
		{path: "show bgp"},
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

			peersRaw, ok := doc[fieldPeers].([]any)
			require.True(t, ok)
			require.Len(t, peersRaw, 2)

			up, ok := peersRaw[0].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "192.0.2.1", up[fieldAddress])
			assert.Equal(t, "edge1", up[fieldName])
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
				"192.0.2.254", "65000", "peers:", fieldAddress, "192.0.2.1",
				summaryFieldMessagesReceived, fieldIncomingQueueUpdates, fieldOutgoingQueueWorkItems, fieldOutgoingBufferBytes,
			} {
				assert.Contains(t, textOut, needle)
			}
			assert.NotContains(t, textOut, "session-messages")
			assert.NotContains(t, textOut, fieldConnectionsDropped)

			// `| select peers` is what the retired `| peers` alias expanded to.
			peersResp, err := ctx.Server.Dispatcher().Dispatch(ctx, tc.path+" | select peers | json")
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

// VALIDATES: a second view of `show bgp peer`'s own name (`| session-facts`
// after `| history`) is refused when the line is built, its fix the line
// holding only the later view; `| status` typed after the `| summary` override
// on `show bgp` is not handed to the command, since `status` is a generic
// name and the command's data ends at its first view, so the command is
// handed `| summary` alone and the engine runs the generic `| status` over
// that answer; `| summary` typed after `| capabilities` on `show bgp peer` is
// not handed to the command, since `| capabilities` is an alias of a
// `| select` and `show bgp peer` declares no `| summary`, so the engine runs
// the generic `| summary` over its rows.
// PREVENTS: a multi-view pipe chain reaching the handler, which refuses two
// views as an internal fault (TestShowBGPTwoViewsAreAnInternalFault).
func TestBgpSummaryOverrideConflictsWithCapabilitiesView(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{})
	_, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | history | session-facts")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "fix: show bgp peer | session-facts")

	summaryLine, err := command.ReadDispatchLine("show bgp | summary | status")
	require.NoError(t, err)
	require.NoError(t, summaryLine.ResidualRefusal())
	summaryDeclared := summaryLine.DeclaredOperations()
	require.Len(t, summaryDeclared, 1, "the command is handed one view: %+v", summaryDeclared)
	assert.Equal(t, pipeOpSummary, summaryDeclared[0].Name)

	line, err := command.ReadDispatchLine("show bgp peer | capabilities | summary")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	declared := line.DeclaredOperations()
	assert.Empty(t, declared, "the command is handed no view: %+v", declared)
}
