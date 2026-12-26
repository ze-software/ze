// Design: docs/architecture/api/commands.md — Stage 3 unified `show bgp peer` structured tree, views, bus authorization, and retired-path refusals.
// Related: peer.go, summary.go, health.go, session_facts.go.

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
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func newStage3OverviewReactor() *mockReactor {
	ts := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	return &mockReactor{
		stats: plugin.ReactorStats{
			RouterID:            0xc00002fe,
			LocalAS:             65000,
			Uptime:              2 * time.Hour,
			PeerRecordSizeBytes: 256,
		},
		peers: []plugin.PeerInfo{
			{
				Address:                netip.MustParseAddr("192.0.2.1"),
				Name:                   "edge1",
				Description:            "upstream-transit",
				GroupName:              "transit",
				PeerAS:                 rpc.RemoteASOf(65001),
				LocalAS:                65000,
				RouterID:               0xc0000201,
				PeerType:               "external",
				State:                  plugin.PeerStateEstablished,
				FSMState:               fsmstate.Established,
				StateReason:            plugin.PeerStateReasonNone,
				EstablishedAt:          ts,
				Uptime:                 5 * time.Minute,
				ReceiveHoldTime:        90 * time.Second,
				SendHoldTime:           90 * time.Second,
				KeepaliveTime:          30 * time.Second,
				ConnectRetry:           5 * time.Second,
				Connect:                true,
				Accept:                 true,
				LocalAddress:           netip.MustParseAddr("192.0.2.2"),
				LocalPort:              179,
				RemotePort:             54321,
				ConfiguredFamilies:     []family.Family{family.IPv4Unicast},
				NegotiatedFamilies:     []family.Family{family.IPv4Unicast},
				NegotiationComplete:    true,
				NegotiatedASN4:         true,
				NegotiatedRouteRefresh: true,
				WireMessagesMeasured:   true,
				WireMessagesReceived:   12,
				WireMessagesSent:       8,
				UpdatesReceived:        10,
				UpdatesSent:            6,
				KeepalivesReceived:     4,
				KeepalivesSent:         4,
				EORReceived:            1,
				EORSent:                1,
				OpensReceived:          1,
				OpensSent:              1,
				ConnectionsEstablished: 2,
				ConnectionsDropped:     1,
				LastNotifCode:          6,
				LastNotifSubcode:       2,
				LastNotifDirection:     plugin.NotifSent,
				LastNotifTime:          ts.Add(-time.Hour),
				OutgoingBufferMeasured: true,
				OutgoingBufferBytes:    4096,
			},
			{
				Address:                netip.MustParseAddr("2001:db8::1"),
				Description:            "",
				GroupName:              "peering",
				PeerAS:                 rpc.RemoteASOf(65002),
				LocalAS:                65000,
				RouterID:               0xc0000202,
				PeerType:               "external",
				State:                  plugin.PeerStateConnecting,
				FSMState:               fsmstate.Active,
				StateReason:            plugin.PeerStateReasonConnectRefused,
				ReasonDetail:           "connection refused",
				ReceiveHoldTime:        90 * time.Second,
				SendHoldTime:           90 * time.Second,
				KeepaliveTime:          30 * time.Second,
				ConnectRetry:           5 * time.Second,
				Connect:                true,
				Accept:                 false,
				ConfiguredFamilies:     []family.Family{family.IPv6Unicast},
				OutgoingBufferMeasured: true,
			},
		},
		history: map[string][]plugin.FSMTransitionRecord{
			"192.0.2.1": {
				{
					From:      "OpenConfirm",
					To:        "Established",
					Timestamp: ts,
					Reason:    "keepalive received",
				},
			},
			"2001:db8::1": {
				{
					From:      "Idle",
					To:        "Active",
					Timestamp: ts.Add(time.Minute),
					Reason:    "connect retry",
				},
			},
		},
	}
}

// newStage3OverviewDispatcher registers the two answers this package serves,
// bare `show bgp` and `show bgp peer`, beside `show bgp update-delay`.
func newStage3OverviewDispatcher(t *testing.T, reactor plugin.ReactorLifecycle) (*plugindispatch.Dispatcher, *plugindispatch.CommandContext) {
	t.Helper()
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.Register(cmdBgp, handleBgpOverview, "The whole BGP data"))
	require.NoError(t, d.Register(cmdBgpPeer, handleBgpPeers, "The BGP peer rows"))
	require.NoError(t, d.Register(cmdBgpUpdateDelay, handleBgpUpdateDelay, "BGP startup update-delay hold"))
	return d, newTestContext(reactor)
}

func dispatchStage3JSON(t *testing.T, d *plugindispatch.Dispatcher, ctx *plugindispatch.CommandContext, line string) []byte {
	t.Helper()
	resp, err := d.Dispatch(ctx, line)
	require.NoError(t, err, "dispatch %q failed", line)
	require.NotNil(t, resp)
	require.Equal(t, plugin.StatusDone, resp.Status, "dispatch %q returned error: %s", line, resp.Error)
	if raw, ok := resp.Data.(plugin.RawJSON); ok {
		return []byte(raw)
	}
	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	return encoded
}

// dispatchStage3Rows dispatches line and decodes its answer as the list of
// peer rows `show bgp peer` answers, refusing any other shape.
func dispatchStage3Rows(t *testing.T, d *plugindispatch.Dispatcher, ctx *plugindispatch.CommandContext, line string) []map[string]any {
	t.Helper()
	return pipeAnswerRows(t, dispatchStage3JSON(t, d, ctx, line))
}

// VALIDATES: spec-show-bgp-structured-tree AC-1, AC-K1 — `show bgp | json`
// emits speaker totals (including `peers-not-established`) beside `peers` as a
// JSON array where each row holds its peer IP under `address`, its configured
// name under `name` (omitted when unnamed), nested `timers`/`messages`/
// `capabilities`/`statistics`/`last-notification`, omits lazy `history` and
// `session-facts` on bare calls; `show bgp peer | json` answers the same rows
// as a bare list; both satisfy `CheckCommandPayloadContract`, and
// `show bgp update-delay` stays intact as `ShapeDoc`.
// PREVENTS: identity-keyed `peers` maps, missing `peers-not-established`,
// eager serialization of lazy branches, a `show bgp peer` answer wrapped in a
// record, or broken payload contracts.
func TestShowBGPOverviewStructuredTreeWiring(t *testing.T) {
	reactor := newStage3OverviewReactor()
	d, ctx := newStage3OverviewDispatcher(t, reactor)

	raw := dispatchStage3JSON(t, d, ctx, "show bgp | json")

	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))

	assert.Equal(t, "192.0.2.254", doc[fieldRouterID])
	assert.EqualValues(t, 65000, doc[fieldLocalAS])
	assert.Equal(t, "2h0m0s", doc[fieldUptime])
	assert.EqualValues(t, 2, doc["peers-configured"])
	assert.EqualValues(t, 1, doc["peers-established"])
	assert.EqualValues(t, 1, doc[fieldPeersNotEstablished])

	peersRaw, isArray := doc[fieldPeers].([]any)
	require.True(t, isArray, "peers must be a JSON array, not an identity-keyed map: %s", string(raw))
	require.Len(t, peersRaw, 2)

	named, ok := peersRaw[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.1", named[fieldAddress])
	assert.Equal(t, "edge1", named[fieldName])
	assert.NotContains(t, named, fieldPeer)
	assert.Contains(t, named, fieldTimers)
	assert.Contains(t, named, fieldMessages)
	assert.Contains(t, named, fieldCapabilities)
	assert.Contains(t, named, fieldStatistics)
	assert.Contains(t, named, fieldLastNotification)
	assert.NotContains(t, named, fieldHistory, "bare show bgp must not eagerly materialize history")
	assert.NotContains(t, named, fieldSessionFacts, "bare show bgp must not eagerly materialize session-facts")

	unnamed, ok := peersRaw[1].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "2001:db8::1", unnamed[fieldAddress])
	assert.NotContains(t, unnamed, fieldName, "unnamed peer row must omit the name key")
	assert.NotContains(t, unnamed, fieldPeer)

	// `show bgp peer` answers the same rows, as the list itself.
	peerRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | json")
	var rows []any
	require.NoError(t, json.Unmarshal(peerRaw, &rows), "show bgp peer must answer a JSON array: %s", string(peerRaw))
	assert.Equal(t, peersRaw, rows, "show bgp peer answers the rows bare show bgp carries under peers")

	// Gate 4 runtime contract on bare `show bgp` and `show bgp peer`: shape,
	// lower-kebab keys, address fields, pipe aliases, and all 5 renderers must
	// pass with zero violations. Declared column-orders span bare + conditional
	// views (`| limit family`, `| summary`, `| status`, RIB merge), whose
	// bidirectional parity is verified by TestBgpSummaryColumnsMatchPayload.
	for command, payload := range map[string][]byte{cmdBgp: raw, cmdBgpPeer: peerRaw} {
		for _, diag := range commandtest.CheckCommandPayloadContract(command, payload) {
			if !strings.HasPrefix(diag, "declared column-orders key ") {
				t.Errorf("%s payload contract violation: %s", command, diag)
			}
		}
	}

	// `show bgp update-delay` stays intact as a ShapeDoc document.
	delayShape, declared := command.ShapeForCommand(cmdBgpUpdateDelay)
	require.True(t, declared)
	assert.Equal(t, command.ShapeDoc, delayShape)
	delayRaw := dispatchStage3JSON(t, d, ctx, "show bgp update-delay | json")
	assert.Empty(t, commandtest.CheckCommandPayloadContract(cmdBgpUpdateDelay, delayRaw))
}

// VALIDATES: spec-show-bgp-structured-tree AC-2, Choices C-2(a) & C-3(a) —
// server-side `| limit name`, `| limit family`, the `| capabilities` and
// `| statistics` aliases answering exactly their `| select` expansions,
// `| history` (flat array across matched peers, the same transitions each
// row's lazy branch holds), `| session-facts` (the same facts each row's lazy
// branch holds), `show bgp | status`, `show bgp | summary`, `show bgp | select
// peers`, and `| recursive`/`| depth 2` lazy expansion.
// PREVENTS: an alias answering anything but its expansion, a view diverging
// from the branch it projects, broken family or name limits, or missing lazy
// branch expansion.
func TestShowBGPPeerLimitAndViewsWiring(t *testing.T) {
	reactor := newStage3OverviewReactor()
	d, ctx := newStage3OverviewDispatcher(t, reactor)

	t.Run("limit name narrows the peer rows", func(t *testing.T) {
		rows := dispatchStage3Rows(t, d, ctx, "show bgp peer | limit name edge1 | json")
		require.Len(t, rows, 1)
		assert.Equal(t, "192.0.2.1", rows[0][fieldAddress])
		assert.Equal(t, "edge1", rows[0][fieldName])
		assert.Equal(t, fsmstate.Established.LowerString(), rows[0][fieldState])
		assert.NotContains(t, rows[0], fieldPeersNotEstablished, "a peer row holds no speaker aggregate")
	})

	t.Run("limit family absorbs show bgp family", func(t *testing.T) {
		rows := dispatchStage3Rows(t, d, ctx, "show bgp peer | limit family ipv6/unicast | json")
		require.Len(t, rows, 1)
		assert.Equal(t, "2001:db8::1", rows[0][fieldAddress])
		assert.Equal(t, false, rows[0][summaryFieldFamilyNegotiated])

		_, err := d.Dispatch(ctx, "show bgp peer | limit family bogus/safi")
		require.Error(t, err)
		var opErr *opererr.Error
		require.ErrorAs(t, err, &opErr)
		assert.Equal(t, "show bgp peer | limit family ipv4/unicast", opErr.Fix())
	})

	t.Run("capabilities is its select expansion", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | limit name edge1 | capabilities | json")
		selectRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | limit name edge1 | "+aliasCapabilitiesExpansion+" | json")
		assert.JSONEq(t, string(selectRaw), string(shortRaw))

		rows := pipeAnswerRows(t, shortRaw)
		require.Len(t, rows, 1)
		assert.Equal(t, "192.0.2.1", rows[0][fieldAddress])
		assert.Equal(t, "edge1", rows[0][fieldName])
		caps, ok := rows[0][fieldCapabilities].(map[string]any)
		require.True(t, ok, "the capabilities alias keeps the row's capabilities branch: %v", rows[0])
		assert.Equal(t, true, caps[fieldNegotiationComplete])
		assert.NotContains(t, rows[0], fieldTimers, "the alias selects the capabilities columns only")
	})

	t.Run("statistics is its select expansion", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | limit name edge1 | statistics | json")
		selectRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | limit name edge1 | "+aliasStatisticsExpansion+" | json")
		assert.JSONEq(t, string(selectRaw), string(shortRaw))

		rows := pipeAnswerRows(t, shortRaw)
		require.Len(t, rows, 1)
		assert.Equal(t, "192.0.2.1", rows[0][fieldAddress])
		assert.Equal(t, "edge1", rows[0][fieldName])
		stats, ok := rows[0][fieldStatistics].(map[string]any)
		require.True(t, ok, "the statistics alias keeps the row's statistics branch: %v", rows[0])
		assert.Contains(t, stats, fieldRateUpdatesReceived)
		assert.NotContains(t, rows[0], fieldTimers, "the alias selects the statistics columns only")
	})

	t.Run("history returns flat transition array across peers, the rows' history branches", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | history | json")

		var doc map[string]any
		require.NoError(t, json.Unmarshal(shortRaw, &doc))
		assert.EqualValues(t, 2, doc[fieldCount])
		rows, ok := doc[fieldTransitions].([]any)
		require.True(t, ok)
		require.Len(t, rows, 2)

		first, ok := rows[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "edge1", first[fieldName])
		assert.NotContains(t, first, fieldPeer)
		assert.Equal(t, "192.0.2.1", first[fieldAddress])
		assert.Equal(t, "OpenConfirm", first[fieldFrom])
		assert.Equal(t, "Established", first[fieldTo])
		assert.Equal(t, "keepalive received", first[fieldReason])
		assert.NotEmpty(t, first[fieldTimestamp])

		second, ok := rows[1].(map[string]any)
		require.True(t, ok)
		assert.NotContains(t, second, fieldName)
		assert.Equal(t, "2001:db8::1", second[fieldAddress])
		assert.Equal(t, "Idle", second[fieldFrom])
		assert.Equal(t, "Active", second[fieldTo])

		// The view's transitions are each row's lazy history branch, with the
		// row's identity added: the two producers agree.
		expanded := dispatchStage3Rows(t, d, ctx, "show bgp peer | recursive | json")
		require.Len(t, expanded, 2)
		for i, row := range expanded {
			branch, ok := row[fieldHistory].([]any)
			require.True(t, ok, "row %d must carry its history branch", i)
			require.Len(t, branch, 1)
			transition, ok := branch[0].(map[string]any)
			require.True(t, ok)
			flat, ok := rows[i].(map[string]any)
			require.True(t, ok)
			for _, key := range []string{fieldFrom, fieldTo, fieldReason, fieldTimestamp} {
				assert.Equal(t, transition[key], flat[key], "row %d %s", i, key)
			}
			assert.Equal(t, row[fieldAddress], flat[fieldAddress])
		}

		narrowRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | limit name edge1 | history | json")
		var narrowDoc map[string]any
		require.NoError(t, json.Unmarshal(narrowRaw, &narrowDoc))
		assert.EqualValues(t, 1, narrowDoc[fieldCount])
	})

	t.Run("session-facts is each row's session-facts branch", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp peer | limit name edge1 | session-facts | json")

		var doc map[string]any
		require.NoError(t, json.Unmarshal(shortRaw, &doc))
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 1)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge1", row[fieldName])
		assert.NotContains(t, row, fieldPeer)

		expanded := dispatchStage3Rows(t, d, ctx, "show bgp peer | limit name edge1 | recursive | json")
		require.Len(t, expanded, 1)
		assert.Equal(t, row, expanded[0][fieldSessionFacts], "the view's row is the row's session-facts branch")
	})

	t.Run("show bgp status absorbs show bgp health", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | status | json")
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		assert.EqualValues(t, 2, doc["peers-configured"])
		assert.EqualValues(t, 1, doc["peers-established"])
		assert.EqualValues(t, 1, doc[fieldPeersDown])
		assert.EqualValues(t, 0, doc[fieldPeersAdminDown])
		assert.Equal(t, false, doc["healthy"])
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 2)
		row0, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row0[fieldAddress])
		assert.Equal(t, "edge1", row0[fieldName])
	})

	t.Run("show bgp summary returns router aggregates and compact peer table", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | summary | json")
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		assert.Equal(t, "192.0.2.254", doc[fieldRouterID])
		assert.EqualValues(t, 1, doc[fieldPeersDown])
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 2)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge1", row[fieldName])
		assert.NotContains(t, row, fieldTimers)
		assert.NotContains(t, row, fieldMessages)
	})

	// `| peers` went with the move to `show bgp peer` (docs/architecture/api/
	// commands.md, Design decisions, 2026-12-14); `show bgp | select peers`
	// still gives the rows bare `show bgp` carries.
	t.Run("select peers returns peer rows array", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | select peers | json")
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(raw, &rows))
		require.Len(t, rows, 2)
		assert.Equal(t, "192.0.2.1", rows[0][fieldAddress])
	})

	t.Run("recursive and depth 2 lazily materialize history and session-facts", func(t *testing.T) {
		for _, line := range []string{"show bgp peer | recursive | json", "show bgp peer | depth 2 | json"} {
			rows := dispatchStage3Rows(t, d, ctx, line)
			require.Len(t, rows, 2)
			assert.Contains(t, rows[0], fieldHistory, "%s must materialize history", line)
			assert.Contains(t, rows[0], fieldSessionFacts, "%s must materialize session-facts", line)
		}
	})
}

// VALIDATES: spec-show-bgp-structured-tree AC-2, R-4, Security Review Checklist
// — `handleBgpPeers` enforces per-peer `cli:show bgp peer` bus authorization
// and `handleBgpOverview` per-peer `cli:show bgp` bus authorization
// (`compiled.MaySend`) fail-closed for plugin callers and zero-value senders.
// PREVENTS: unauthorized plugins receiving peer details, history, or
// session-facts through `show bgp peer` or bare `show bgp`.
func TestShowBGPOverviewBusAuthorization(t *testing.T) {
	reactor := &inspectionMockReactor{
		stats: plugin.ReactorStats{RouterID: 0xc00002fe, LocalAS: 65000},
		peers: []plugin.PeerInfo{
			{
				Address:       netip.MustParseAddr("192.0.2.1"),
				Name:          "edge-a",
				CanonicalPath: "/bgp/peer/edge-a",
				LocalAS:       65000,
				PeerAS:        rpc.RemoteASOf(65001),
				State:         plugin.PeerStateEstablished,
				FSMState:      fsmstate.Established,
			},
			{
				Address:       netip.MustParseAddr("192.0.2.2"),
				Name:          "edge-b",
				CanonicalPath: "/bgp/peer/edge-b",
				LocalAS:       65000,
				PeerAS:        rpc.RemoteASOf(65002),
				State:         plugin.PeerStateEstablished,
				FSMState:      fsmstate.Established,
			},
		},
		history: map[string][]plugin.FSMTransitionRecord{
			"192.0.2.1": {{From: "OpenConfirm", To: "Established", Reason: "ok"}},
			"192.0.2.2": {{From: "OpenConfirm", To: "Established", Reason: "secret-peer"}},
		},
	}

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	pm := process.NewProcessManager(nil)
	proc := process.NewProcess(plugin.PluginConfig{Name: "scoped-plugin"})
	proc.SetRegistration(&plugin.PluginRegistration{
		Done:  true,
		Sends: []rpc.MessageSendDecl{{Message: "cli:show bgp peer"}, {Message: "cli:show bgp"}},
	})
	require.NoError(t, pm.Add("scoped-plugin", proc))
	srv.SetProcessManagerForTest(pm)

	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"scoped-plugin": {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/edge-a"},
				},
			},
		},
	}
	srv.SetBusConfig(busCfg)
	require.NoError(t, srv.SetDeliveryGraph("bgp", []busgraph.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "edge-a", Path: "/bgp/peer/edge-a"},
		{Addr: "192.0.2.2", Name: "edge-b", Path: "/bgp/peer/edge-b"},
	}))

	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.Register(cmdBgp, handleBgpOverview, "The whole BGP data"))
	require.NoError(t, d.Register(cmdBgpPeer, handleBgpPeers, "The BGP peer rows"))

	authorizedCtx := func(busMessage string) *plugindispatch.CommandContext {
		return &plugindispatch.CommandContext{
			Server:              srv,
			Process:             proc,
			Sender:              plugin.SenderOf("scoped-plugin"),
			BusCLIMessage:       busMessage,
			BusCLIReportMessage: busMessage,
		}
	}

	for _, tc := range []struct {
		line, busMessage string
	}{
		{"show bgp peer | json", "cli:show bgp peer"},
		{"show bgp | json", "cli:show bgp"},
		{"show bgp | status | json", "cli:show bgp"},
		{"show bgp | summary | json", "cli:show bgp"},
		{"show bgp peer | capabilities | json", "cli:show bgp peer"},
		{"show bgp peer | statistics | json", "cli:show bgp peer"},
		{"show bgp peer | session-facts | json", "cli:show bgp peer"},
		{"show bgp peer | recursive | json", "cli:show bgp peer"},
	} {
		raw := dispatchStage3JSON(t, d, authorizedCtx(tc.busMessage), tc.line)
		assert.Contains(t, string(raw), `"192.0.2.1"`, "%s must include authorized peer edge-a", tc.line)
		assert.NotContains(t, string(raw), `"192.0.2.2"`, "%s must never leak unauthorized peer edge-b", tc.line)
		assert.NotContains(t, string(raw), "edge-b", "%s must never leak unauthorized peer name", tc.line)
	}

	// The bus message the dispatch gate hands a plugin's line is the line as
	// the plugin sent it, "cli:" before it (Server.dispatchCommandPeerResponse),
	// so a view word or a pipe typed after bare `show bgp` follows its message.
	// Each such line is bare `show bgp`'s own, and answers the peers the grant
	// admits rather than a refusal.
	for _, line := range []string{
		"show bgp summary | json",
		"show bgp status | json",
		"show bgp | summary | json",
		"show bgp | status | json",
		"show bgp peer edge-a | json",
	} {
		raw := dispatchStage3JSON(t, d, authorizedCtx("cli:"+line), line)
		assert.Contains(t, string(raw), `"192.0.2.1"`, "%s must include authorized peer edge-a", line)
		assert.NotContains(t, string(raw), `"192.0.2.2"`, "%s must never leak unauthorized peer edge-b", line)
		assert.NotContains(t, string(raw), "edge-b", "%s must never leak unauthorized peer name", line)
	}

	// A message that only starts with the command's words, with no word
	// boundary, is not the command's message, and the refusal names the message
	// the command's peers are granted on.
	for _, tc := range []struct {
		line, busMessage, granted string
	}{
		{"show bgp | json", "cli:show bgpx", "cli:show bgp,"},
		{"show bgp peer | json", "cli:show bgp peers", "cli:show bgp peer,"},
	} {
		_, err = d.Dispatch(authorizedCtx(tc.busMessage), tc.line)
		require.Error(t, err, tc.line)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, err.Error(), "at or below "+tc.granted, "%s refused on %s must name the message it is granted on", tc.line, tc.busMessage)
	}

	histRaw := dispatchStage3JSON(t, d, authorizedCtx("cli:show bgp peer"), "show bgp peer | history | json")
	assert.Contains(t, string(histRaw), `"192.0.2.1"`)
	assert.NotContains(t, string(histRaw), `"192.0.2.2"`)
	assert.NotContains(t, string(histRaw), "secret-peer")

	// Missing bus message refuses fail-closed, on both answers.
	missingBusCtx := &plugindispatch.CommandContext{
		Server: srv,
		Sender: plugin.SenderOf("scoped-plugin"),
	}
	var opErr *opererr.Error
	for _, line := range []string{"show bgp peer | json", "show bgp | json"} {
		_, err = d.Dispatch(missingBusCtx, line)
		require.Error(t, err, line)
		require.ErrorAs(t, err, &opErr)
	}

	// Zero-value sender refuses fail-closed, on both answers.
	zeroSenderCtx := &plugindispatch.CommandContext{Server: srv}
	for _, line := range []string{"show bgp peer | json", "show bgp | json"} {
		_, err = d.Dispatch(zeroSenderCtx, line)
		require.Error(t, err, line)
		require.ErrorAs(t, err, &opErr)
	}
}

// VALIDATES: the retired RPCs stay unregistered and extra words after
// `show bgp peer` get ordinary refusals with exact fixes.
// Since the owner decision of 2026-12-13
// (docs/architecture/api/commands.md, Design decisions) no former spelling is
// recognized: one word is the default `name` key's value, so the handler runs
// and refuses a peer no one holds, naming a visible peer in its fix, and two or
// more words get the leftover-word refusal before resolution, so the handler
// never runs for them.
// PREVENTS: silent acceptance of former paths, a refusal without an exact fix,
// a former spelling answered with the spelling that replaced it, and a line of
// two or more words reaching the handler.
func TestShowBGPRetiredPathsRefuseWithFixes(t *testing.T) {
	retiredWireMethods := map[string]bool{
		"ze-bgp:peer-list":       true,
		"ze-bgp:peer-history":    true,
		"ze-bgp:show-health":     true,
		"ze-bgp:overview-family": true,
	}
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		assert.False(t, retiredWireMethods[reg.WireMethod], "retired RPC %q must not remain registered", reg.WireMethod)
	}

	// The dispatcher of newStage3OverviewDispatcher, with the `show bgp peer`
	// handler counted, so a refusal the handler gave is told apart from one
	// the dispatcher gave before resolution.
	overviewCalls := 0
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.Register(cmdBgpPeer, func(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		overviewCalls++
		return handleBgpPeers(ctx, validated)
	}, "The BGP peer rows"))
	require.NoError(t, d.Register(cmdBgpUpdateDelay, handleBgpUpdateDelay, "BGP startup update-delay hold"))
	ctx := newTestContext(newStage3OverviewReactor())

	// A single word after `show bgp peer` supplies the name key's value.
	// Two or more words never supply a selector.
	cases := []struct {
		input string
		word  string
	}{
		{"show bgp peer peer", "peer"},
		{"show bgp peer peer history", ""},
		{"show bgp peer peer rib", ""},
		{"show bgp peer health", "health"},
		{"show bgp peer family ipv4 unicast", ""},
		{"show bgp peer family", "family"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			assert.Nil(t, d.Lookup(tc.input), "former path %q must not be a registered command", tc.input)

			before := overviewCalls
			resp, err := d.Dispatch(ctx, tc.input)
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Nil(t, resp.Data, "a refused line answers no data")

			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr, "refusal for %q must be an opererr.Error", tc.input)
			if tc.word == "" {
				assertLeftoverWords(t, err, tc.input)
				assert.Contains(t, resp.Error, "fix: "+leftoverFix)
				assert.Equal(t, before, overviewCalls,
					"two or more words are refused before resolution, so the show bgp handler must not run for %q", tc.input)
				return
			}
			assertUnmatchedPeer(t, err, tc.word, "show bgp peer | limit name edge1")
			assert.Contains(t, resp.Error, "fix: show bgp peer | limit name edge1")
			assert.Equal(t, before+1, overviewCalls,
				"one word runs as its pipe form, which the show bgp handler refuses: %q", tc.input)
		})
	}

	// The counter is live: the bare command reaches the handler.
	before := overviewCalls
	resp, err := d.Dispatch(ctx, cmdBgpPeer)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, before+1, overviewCalls, "the bare show bgp line runs its handler once")
}
