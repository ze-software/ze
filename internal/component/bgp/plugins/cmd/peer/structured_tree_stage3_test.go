// Design: docs/architecture/api/commands.md — Stage 3 unified `show bgp` structured tree, views, bus authorization, and retired-path refusals.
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
		peerCaps: &plugin.PeerCapabilitiesInfo{
			Families:        []string{"ipv4/unicast"},
			ASN4:            true,
			ExtendedMessage: true,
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

func newStage3OverviewDispatcher(t *testing.T, reactor plugin.ReactorLifecycle) (*pluginserver.Dispatcher, *pluginserver.CommandContext) {
	t.Helper()
	d := pluginserver.NewDispatcher()
	require.NoError(t, d.Register(cmdBgp, handleBgpOverview, "BGP speaker and peer overview"))
	require.NoError(t, d.Register(cmdBgpUpdateDelay, handleBgpUpdateDelay, "BGP startup update-delay hold"))
	return d, newTestContext(reactor)
}

func dispatchStage3JSON(t *testing.T, d *pluginserver.Dispatcher, ctx *pluginserver.CommandContext, line string) []byte {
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

// VALIDATES: spec-show-bgp-structured-tree AC-1, AC-K1 — `show bgp | json`
// emits speaker totals (including `peers-not-established`) beside `peers` as a
// JSON array where each row holds its peer IP under `address`, its configured
// name under `peer` (omitted when unnamed), nested `timers`/`messages`/
// `capabilities`/`statistics`/`last-notification`, omits lazy `history` and
// `session-facts` on bare calls, satisfies `CheckCommandPayloadContract`, and
// keeps `show bgp update-delay` intact as `ShapeDoc`.
// PREVENTS: identity-keyed `peers` maps, missing `peers-not-established`,
// eager serialization of lazy branches, or broken payload contracts.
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
	assert.Equal(t, "edge1", named[fieldPeer])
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
	assert.NotContains(t, unnamed, fieldPeer, "unnamed peer row must omit peer key")

	// Gate 4 runtime contract on bare `show bgp`: shape, named list envelope,
	// lower-kebab keys, address fields, pipe aliases, and all 5 renderers must
	// pass with zero violations. Declared column-orders span bare + conditional
	// views (`| limit family`, `| capabilities`, `| statistics`, RIB merge),
	// whose bidirectional parity is verified by TestBgpSummaryColumnsMatchPayload.
	for _, diag := range commandtest.CheckCommandPayloadContract(cmdBgp, raw) {
		if !strings.HasPrefix(diag, "declared column-orders key ") {
			t.Errorf("show bgp payload contract violation: %s", diag)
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
// server-side `| limit peer`, `| limit family`, `| capabilities`/`| get capabilities`,
// `| statistics`/`| get statistics`, `| history`/`| get history` (flat array
// across matched peers), `| session-facts`/`| get session-facts`, `| status`,
// `| summary`, `| peers`, and `| recursive`/`| depth 2` lazy expansion.
// PREVENTS: divergent short-view vs `| get` answers, broken family/peer limits,
// or missing lazy branch expansion.
func TestShowBGPPeerLimitAndViewsWiring(t *testing.T) {
	reactor := newStage3OverviewReactor()
	d, ctx := newStage3OverviewDispatcher(t, reactor)

	t.Run("limit peer narrows peers array", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | json")
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 1)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge1", row[fieldPeer])
		assert.EqualValues(t, 0, doc[fieldPeersNotEstablished])
	})

	t.Run("limit family absorbs show bgp family", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | limit family ipv6/unicast | json")
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		assert.Equal(t, "ipv6/unicast", doc[fieldFamily])
		assert.EqualValues(t, 1, doc["peers-in-family"])
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 1)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "2001:db8::1", row[fieldAddress])
		assert.Equal(t, false, row[summaryFieldFamilyNegotiated])

		_, err := d.Dispatch(ctx, "show bgp | limit family bogus/safi")
		require.Error(t, err)
		var opErr *opererr.Error
		require.ErrorAs(t, err, &opErr)
		assert.Equal(t, "show bgp | limit family ipv4/unicast", opErr.Fix())
	})

	stripPipe := func(t *testing.T, raw []byte) map[string]any {
		t.Helper()
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		delete(doc, "pipe")
		return doc
	}

	t.Run("capabilities matches get capabilities", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | capabilities | json")
		getRaw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | get capabilities | json")
		assert.Equal(t, stripPipe(t, shortRaw), stripPipe(t, getRaw))

		var doc map[string]any
		require.NoError(t, json.Unmarshal(shortRaw, &doc))
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 1)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge1", row[fieldPeer])
		assert.Equal(t, true, row[fieldNegotiationComplete])
	})

	t.Run("statistics matches get statistics", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | statistics | json")
		getRaw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | get statistics | json")
		assert.Equal(t, stripPipe(t, shortRaw), stripPipe(t, getRaw))

		var doc map[string]any
		require.NoError(t, json.Unmarshal(shortRaw, &doc))
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 1)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge1", row[fieldPeer])
		assert.Contains(t, row, fieldRateUpdatesReceived)
	})

	t.Run("history matches get history and returns flat transition array across peers", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp | history | json")
		getRaw := dispatchStage3JSON(t, d, ctx, "show bgp | get history | json")
		assert.Equal(t, stripPipe(t, shortRaw), stripPipe(t, getRaw))

		var doc map[string]any
		require.NoError(t, json.Unmarshal(shortRaw, &doc))
		assert.EqualValues(t, 2, doc[fieldCount])
		rows, ok := doc[fieldTransitions].([]any)
		require.True(t, ok)
		require.Len(t, rows, 2)

		first, ok := rows[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "edge1", first[fieldPeer])
		assert.Equal(t, "192.0.2.1", first[fieldAddress])
		assert.Equal(t, "OpenConfirm", first[fieldFrom])
		assert.Equal(t, "Established", first[fieldTo])
		assert.Equal(t, "keepalive received", first[fieldReason])
		assert.NotEmpty(t, first[fieldTimestamp])

		second, ok := rows[1].(map[string]any)
		require.True(t, ok)
		assert.NotContains(t, second, fieldPeer)
		assert.Equal(t, "2001:db8::1", second[fieldAddress])
		assert.Equal(t, "Idle", second[fieldFrom])
		assert.Equal(t, "Active", second[fieldTo])

		narrowRaw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | history | json")
		var narrowDoc map[string]any
		require.NoError(t, json.Unmarshal(narrowRaw, &narrowDoc))
		assert.EqualValues(t, 1, narrowDoc[fieldCount])
	})

	t.Run("session-facts matches get session-facts", func(t *testing.T) {
		shortRaw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | session-facts | json")
		getRaw := dispatchStage3JSON(t, d, ctx, "show bgp | limit peer edge1 | get session-facts | json")
		assert.Equal(t, stripPipe(t, shortRaw), stripPipe(t, getRaw))

		var doc map[string]any
		require.NoError(t, json.Unmarshal(shortRaw, &doc))
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 1)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge1", row[fieldPeer])
	})

	t.Run("status absorbs show bgp health", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | status | json")
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		assert.EqualValues(t, 2, doc["peers-configured"])
		assert.EqualValues(t, 1, doc["peers-established"])
		assert.EqualValues(t, 1, doc[fieldPeersNotEstablished])
		assert.Equal(t, false, doc["healthy"])
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 2)
		row0, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row0[fieldAddress])
		assert.Equal(t, "edge1", row0[fieldPeer])
	})

	t.Run("summary returns router aggregates and compact peer table", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | summary | json")
		var doc map[string]any
		require.NoError(t, json.Unmarshal(raw, &doc))
		assert.Equal(t, "192.0.2.254", doc[fieldRouterID])
		assert.EqualValues(t, 1, doc[fieldPeersNotEstablished])
		peers, ok := doc[fieldPeers].([]any)
		require.True(t, ok)
		require.Len(t, peers, 2)
		row, ok := peers[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "192.0.2.1", row[fieldAddress])
		assert.Equal(t, "edge1", row[fieldPeer])
		assert.NotContains(t, row, fieldTimers)
		assert.NotContains(t, row, fieldMessages)
	})

	t.Run("peers alias returns peer rows array", func(t *testing.T) {
		raw := dispatchStage3JSON(t, d, ctx, "show bgp | peers | json")
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(raw, &rows))
		require.Len(t, rows, 2)
		assert.Equal(t, "192.0.2.1", rows[0][fieldAddress])
	})

	t.Run("recursive and depth 2 lazily materialize history and session-facts", func(t *testing.T) {
		for _, line := range []string{"show bgp | recursive | json", "show bgp | depth 2 | json"} {
			raw := dispatchStage3JSON(t, d, ctx, line)
			var doc map[string]any
			require.NoError(t, json.Unmarshal(raw, &doc))
			peers, ok := doc[fieldPeers].([]any)
			require.True(t, ok)
			require.Len(t, peers, 2)
			row, ok := peers[0].(map[string]any)
			require.True(t, ok)
			assert.Contains(t, row, fieldHistory, "%s must materialize history", line)
			assert.Contains(t, row, fieldSessionFacts, "%s must materialize session-facts", line)
		}
	})
}

// VALIDATES: spec-show-bgp-structured-tree AC-2, R-4, Security Review Checklist
// — `handleBgpOverview` enforces per-peer `cli:show bgp` bus authorization
// (`compiled.MaySend`) fail-closed for plugin callers and zero-value senders.
// PREVENTS: unauthorized plugins receiving peer details, history, or
// session-facts after `show bgp peer` is retired into `show bgp`.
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
		Sends: []rpc.MessageSendDecl{{Message: "cli:show bgp"}},
	})
	require.NoError(t, pm.AddProcess("scoped-plugin", proc))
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
	require.NoError(t, srv.SetDeliveryGraph("bgp", []pluginserver.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "edge-a", Path: "/bgp/peer/edge-a"},
		{Addr: "192.0.2.2", Name: "edge-b", Path: "/bgp/peer/edge-b"},
	}))

	d := pluginserver.NewDispatcher()
	require.NoError(t, d.Register(cmdBgp, handleBgpOverview, "BGP speaker and peer overview"))

	authorizedCtx := &pluginserver.CommandContext{
		Server:              srv,
		Process:             proc,
		Sender:              plugin.ProcessSender("scoped-plugin"),
		BusCLIMessage:       "cli:show bgp",
		BusCLIReportMessage: "cli:show bgp",
	}

	for _, line := range []string{
		"show bgp | json",
		"show bgp | status | json",
		"show bgp | summary | json",
		"show bgp | capabilities | json",
		"show bgp | statistics | json",
		"show bgp | session-facts | json",
		"show bgp | recursive | json",
	} {
		raw := dispatchStage3JSON(t, d, authorizedCtx, line)
		assert.Contains(t, string(raw), `"192.0.2.1"`, "%s must include authorized peer edge-a", line)
		assert.NotContains(t, string(raw), `"192.0.2.2"`, "%s must never leak unauthorized peer edge-b", line)
		assert.NotContains(t, string(raw), "edge-b", "%s must never leak unauthorized peer name", line)
	}

	histRaw := dispatchStage3JSON(t, d, authorizedCtx, "show bgp | history | json")
	assert.Contains(t, string(histRaw), `"192.0.2.1"`)
	assert.NotContains(t, string(histRaw), `"192.0.2.2"`)
	assert.NotContains(t, string(histRaw), "secret-peer")

	// Missing bus message refuses fail-closed.
	missingBusCtx := &pluginserver.CommandContext{
		Server: srv,
		Sender: plugin.ProcessSender("scoped-plugin"),
	}
	_, err = d.Dispatch(missingBusCtx, "show bgp | json")
	require.Error(t, err)
	var opErr *opererr.Error
	require.ErrorAs(t, err, &opErr)

	// Zero-value sender refuses fail-closed.
	zeroSenderCtx := &pluginserver.CommandContext{Server: srv}
	_, err = d.Dispatch(zeroSenderCtx, "show bgp | json")
	require.Error(t, err)
	require.ErrorAs(t, err, &opErr)
}

// VALIDATES: spec-show-bgp-structured-tree AC-3 — all five retired paths
// (`show bgp peer`, `show bgp peer history`, `show bgp peer rib`,
// `show bgp health`, `show bgp family`) are unregistered and return actionable
// `opererr` refusals with exact Stage 3 fixes. Since
// spec-cli-command-rationalization-families AC-11 the refusal is the
// dispatcher's answer to a retired spelling `show bgp` declares
// (show_bgp_retired.go): it names the line typed, the declared why and the
// replacement, and it is given before resolution, so the `show bgp` handler
// never runs for a retired line.
// PREVENTS: silent acceptance of retired paths, missing replacement fixes, and
// a retired line reaching the handler that no longer judges its words.
func TestShowBGPRetiredPathsRefuseWithFixes(t *testing.T) {
	retiredWireMethods := map[string]bool{
		"ze-bgp:peer-list":       true,
		"ze-bgp:peer-history":    true,
		"ze-bgp:show-health":     true,
		"ze-bgp:overview-family": true,
	}
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		assert.False(t, retiredWireMethods[reg.WireMethod], "retired RPC %q must not remain registered", reg.WireMethod)
	}

	// The dispatcher of newStage3OverviewDispatcher, with the `show bgp`
	// handler counted, so a refusal the handler gave is told apart from one
	// the dispatcher gave before resolution.
	overviewCalls := 0
	d := pluginserver.NewDispatcher()
	require.NoError(t, d.Register(cmdBgp, func(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		overviewCalls++
		return handleBgpOverview(ctx, validated)
	}, "BGP speaker and peer overview"))
	require.NoError(t, d.Register(cmdBgpUpdateDelay, handleBgpUpdateDelay, "BGP startup update-delay hold"))
	ctx := newTestContext(newStage3OverviewReactor())

	cases := []struct {
		input   string
		wantWhy string
		wantFix string
	}{
		{"show bgp peer", "peer inspection moved onto show bgp; narrow by peer with | limit peer <sel>", "show bgp"},
		{"show bgp peer history", "peer FSM history moved onto show bgp; narrow by peer with | limit peer <sel>", "show bgp | history"},
		{"show bgp peer rib", "per-peer RIB inspection moved onto show bgp rib narrowed by | limit peer <sel>", "show bgp rib | limit peer <sel>"},
		{"show bgp health", "BGP speaker health moved onto show bgp as the | status pipe view", "show bgp | status"},
		{"show bgp family ipv4 unicast", "BGP address-family scoping moved onto show bgp with | limit family <afi/safi>", "show bgp | limit family ipv4/unicast"},
		{"show bgp family", "BGP address-family scoping moved onto show bgp with | limit family <afi/safi>", "show bgp | limit family <afi/safi>"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			assert.Nil(t, d.Lookup(tc.input), "retired path %q must not be a registered command", tc.input)

			resp, err := d.Dispatch(ctx, tc.input)
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Nil(t, resp.Data, "a refused line answers no data")

			var opErr *opererr.Error
			require.ErrorAs(t, err, &opErr, "refusal for %q must be an opererr.Error", tc.input)
			assert.Equal(t, `"`+tc.input+`" is a retired spelling`, opErr.Problem())
			assert.Equal(t, tc.wantWhy, opErr.Why())
			assert.Equal(t, tc.wantFix, opErr.Fix())
			assert.Contains(t, resp.Error, "fix: "+tc.wantFix)
			assert.Zero(t, overviewCalls, "the show bgp handler must not run for retired %q", tc.input)
		})
	}

	// The counter is live: the bare command reaches the handler.
	resp, err := d.Dispatch(ctx, cmdBgp)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, 1, overviewCalls, "the bare show bgp line runs its handler once")
}
