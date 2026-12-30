package peer

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// familyLimitArgs returns ValidatedArgs carrying `| limit family <afi/safi>`.
func familyLimitArgs(fam family.Family) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{{
		Name: pipeOpLimit,
		Args: []string{limitKeyFamily, fam.String()},
	}})
}

// TestBgpSummaryFormat verifies bgp summary handler returns tabular peer data.
//
// VALIDATES: AC-3 — bgp summary returns per-peer row with address, AS, state, uptime, msg counts, route counts.
// PREVENTS: Summary handler missing peer statistics or aggregate totals.
func TestBgpSummaryFormat(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				PeerAS:             rpc.RemoteASOf(65001),
				State:              plugin.PeerStateEstablished,
				FSMState:           fsmstate.Established,
				Uptime:             5 * time.Minute,
				UpdatesReceived:    10,
				UpdatesSent:        5,
				KeepalivesReceived: 100,
				KeepalivesSent:     50,
			},
			{
				Address: netip.MustParseAddr("192.0.2.2"),
				PeerAS:  rpc.RemoteASOf(65002),
				State:   plugin.PeerStateStopped,
			},
		},
		stats: plugin.ReactorStats{
			PeerCount: 2,
			Uptime:    10 * time.Minute,
			RouterID:  0x0a000001, // 10.0.0.1
			LocalAS:   65000,
		},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)

	summary := map[string]any(data)

	// Check identity fields (AC-3: router-id, local-as)
	assert.Equal(t, "10.0.0.1", summary["router-id"])
	assert.Equal(t, asn.Of(65000), summary["local-as"])

	// Check aggregate fields
	assert.Equal(t, 2, summary["peers-configured"])
	assert.Equal(t, 1, summary["peers-established"])

	// Check per-peer rows
	peers, ok := summary["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, peers, 2)

	// First peer should have stats
	assert.Equal(t, "192.0.2.1", peers[0]["address"])
	assert.Equal(t, asn.Of(65001), peers[0]["remote-as"])
	assert.Equal(t, "established", peers[0]["state"])
	assert.Equal(t, "established", peers[0]["peer-state"])
	assert.Equal(t, uint32(10), peers[0]["updates-received"])
	assert.Equal(t, uint32(5), peers[0]["updates-sent"])
	assert.Equal(t, uint32(100), peers[0]["keepalives-received"])
	assert.Equal(t, uint32(50), peers[0]["keepalives-sent"])
}

// TestBgpSummaryNoPeers verifies summary with no peers configured.
//
// VALIDATES: Summary handles empty peer list gracefully.
// PREVENTS: Nil pointer or panic with zero peers.
func TestBgpSummaryNoPeers(t *testing.T) {
	reactor := &mockReactor{
		stats: plugin.ReactorStats{PeerCount: 0},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)

	summary := map[string]any(data)
	assert.Equal(t, 0, summary["peers-configured"])
	assert.Equal(t, 0, summary["peers-established"])
}

// TestBgpSummary_FilterByFamily verifies the selected family includes
// configured down peers and excludes peers configured solely for other families.
func TestBgpSummary_FilterByFamily(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				PeerAS:             rpc.RemoteASOf(65001),
				State:              plugin.PeerStateEstablished,
				NegotiatedFamilies: []family.Family{family.IPv4Unicast, family.IPv6Unicast},
			},
			{
				Address:            netip.MustParseAddr("192.0.2.2"),
				PeerAS:             rpc.RemoteASOf(65002),
				State:              plugin.PeerStateEstablished,
				NegotiatedFamilies: []family.Family{family.IPv4Unicast},
			},
			{
				Address:            netip.MustParseAddr("192.0.2.3"),
				PeerAS:             rpc.RemoteASOf(65003),
				State:              plugin.PeerStateStopped,
				ConfiguredFamilies: []family.Family{family.IPv6Unicast},
				FSMState:           fsmstate.Idle,
				AdministrativeDown: true,
				NegotiatedFamilies: nil,
			},
		},
		stats: plugin.ReactorStats{PeerCount: 3, RouterID: 0x0a000001, LocalAS: 65000},
	}
	ctx := newTestContext(reactor)

	// `show bgp peer` answers the rows alone, so the family scope shows in
	// the rows it keeps and in each row's family-negotiated, not in totals.
	resp, err := handleBgpPeers(ctx, familyLimitArgs(family.IPv6Unicast))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	peers := peerRowList(t, resp)
	require.Len(t, peers, 2, "the two peers of the family, of the three configured")
	assert.Equal(t, "192.0.2.1", peers[0]["address"])
	assert.Equal(t, true, peers[0]["family-negotiated"])
	assert.Equal(t, "192.0.2.3", peers[1]["address"])
	assert.Equal(t, false, peers[1]["family-negotiated"])
	assert.Equal(t, true, peers[1]["administrative-down"])
}

// TestBgpSummary_FamilyPath exercises address-family narrowing through the
// dispatcher on `show bgp peer | limit family <afi/safi>` and verifies the former
// `show bgp family <afi> <safi>` path gets the ordinary leftover-word refusal.
func TestBgpSummary_FamilyPath(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				State:              plugin.PeerStateEstablished,
				NegotiatedFamilies: []family.Family{family.IPv4Unicast},
			},
		},
		stats: plugin.ReactorStats{PeerCount: 1},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit family ipv4/unicast")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	rows := dispatchedPeerRows(t, resp)
	require.Len(t, rows, 1)
	assert.Equal(t, true, rows[0]["family-negotiated"], "the row is scoped to ipv4/unicast")

	// Three words after `show bgp` are never the default selector's value.
	const former = "show bgp peer family ipv4 unicast"
	formerResp, formerErr := ctx.Server.Dispatcher().Dispatch(ctx, former)
	assertLeftoverWords(t, formerErr, former)
	require.NotNil(t, formerResp)
	assert.Equal(t, plugin.StatusError, formerResp.Status)
	assert.Contains(t, formerResp.Error, "fix: "+leftoverFix)
}

// TestBgpSummary_UnknownFamilyRejects verifies the dispatcher refuses an
// unregistered family, judged by the `| limit family` key's address-family
// kind before the handler runs, with the valid-list in the error message.
//
// VALIDATES: exact-or-reject rule; operator gets the concrete valid set.
func TestBgpSummary_UnknownFamilyRejects(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				State:              plugin.PeerStateEstablished,
				NegotiatedFamilies: []family.Family{family.IPv4Unicast},
			},
		},
	}
	ctx := newDispatchContext(reactor)

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit family ipv4/evpn")
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	msg := resp.Error
	assert.Contains(t, msg, "ipv4/evpn")
	assert.Contains(t, msg, "ipv4/unicast")
}

// TestBgpSummary_NilReactor covers the guard at the top of
// handleBgpOverview. Covers both nil ctx and ctx with nil Reactor().
//
// VALIDATES: daemon-not-running path; no nil-pointer dereference.
func TestBgpSummary_NilReactor(t *testing.T) {
	t.Run("nil ctx", func(t *testing.T) {
		resp, err := handleBgpOverview(nil, commandtest.Args())
		assertBGPNotRunning(t, resp, err)
	})
	t.Run("nil reactor on ctx", func(t *testing.T) {
		resp, err := handleBgpOverview(newTestContext(nil), commandtest.Args())
		assertBGPNotRunning(t, resp, err)
	})
}

// TestBgpOverviewWithoutBGPConfigured covers the daemon that runs with no bgp
// block: the plugin server's coordinator is there, and no BGP reactor is.
//
// VALIDATES: `show bgp` and the peer rows of `show bgp peer` say that BGP is
// not running, why, and the command that repairs it.
// PREVENTS: "reactor not available", which names nothing the operator
// configured, and an empty peer list, which reads as peers that are gone.
func TestBgpOverviewWithoutBGPConfigured(t *testing.T) {
	ctx := newTestContext(plugin.NewCoordinator(nil))
	resp, err := handleBgpOverview(ctx, commandtest.Args())
	assertBGPNotRunning(t, resp, err)
	_, resp, err = selectPeerEntries(ctx, nil, nil, showBGPPeerBusMessage)
	assertBGPNotRunning(t, resp, err)
}

func assertBGPNotRunning(t *testing.T, resp *plugin.Response, err error) {
	t.Helper()
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "BGP is not running on this router")
	assert.Contains(t, resp.Error, "no peers or sessions to show")
	assert.True(t, strings.HasSuffix(resp.Error, "ze config edit"), "the fix must end the message: %q", resp.Error)
}

// TestBgpSummary_FamilyArgValidation covers a `| limit family` value that
// reaches the handler without the dispatcher's judgment. The operator-facing
// judgment (bound, charset, registered name) is the address-family kind's
// (TestAddressFamilyKind, internal/component/bgp/plugin) and the dispatcher's
// (TestShowBgpTailIsJudgedByTheDispatcher); the handler only converts.
//
// VALIDATES: an unjudged value, whatever it holds, is refused as the Ze
// defect it is, without a reactor call and without echoing the value.
// PREVENTS: an unjudged value answering every peer or no rows, or an
// unbounded operator string landing in the response envelope.
func TestBgpSummary_FamilyArgValidation(t *testing.T) {
	ctx := newTestContext(&mockReactor{})
	// checkEcho is false where the value is text the refusal's fixed wording
	// holds anyway (the fix names ipv4/unicast), so its absence proves nothing.
	cases := []struct {
		name      string
		arg       string
		checkEcho bool
	}{
		{"empty", "", false},
		{"too long", strings.Repeat("a", 33), true},
		{"shell meta", "ipv4;rm -rf /", true},
		{"whitespace", "ipv4 unicast", true},
		{"control char", "ipv4\n", true},
		{"short form", "ipv4", false},
		{"not lowered", "IPv4/Unicast", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := handleBgpPeers(ctx, commandtest.Args().WithPipeOperations([]command.PipeOperation{{
				Name: pipeOpLimit,
				Args: []string{limitKeyFamily, tc.arg},
			}}))
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, "did not judge")
			if tc.checkEcho {
				assert.NotContains(t, resp.Error, tc.arg, "an unjudged value is never echoed")
			}
		})
	}
}

// TestPeerCapabilitiesHandler verifies capabilities handler returns negotiated data.
//
// VALIDATES: AC-2 — `show bgp peer | capabilities` returns negotiated families, extended-message, enhanced-route-refresh.
// PREVENTS: Capabilities handler returning empty data for established peer.
func TestPeerCapabilitiesHandler(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address: netip.MustParseAddr("192.0.2.1"), State: plugin.PeerStateEstablished,
				NegotiationComplete: true,
				NegotiatedFamilies:  []family.Family{family.IPv4Unicast, family.IPv6Unicast},
				NegotiatedExtMsg:    true,
				NegotiatedAddPath:   map[string]string{"ipv4/unicast": "send"},
			},
		},
	}
	ctx := newTestContext(reactor)

	// `| capabilities` is `| select name address state capabilities` over the
	// rows (peer.go), so what it shows is the row's capabilities branch.
	resp, err := handleBgpPeers(ctx, peerLimitArgs("192.0.2.1"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data := firstPeerRow(t, resp)

	assert.Equal(t, "192.0.2.1", data[fieldAddress])
	neg := peerBranch(t, data, fieldCapabilities)
	assert.Equal(t, true, neg["negotiation-complete"])
	assert.Equal(t, []string{"ipv4/unicast", "ipv6/unicast"}, neg["families"])
	assert.Equal(t, true, neg["extended-message"])
	assert.Equal(t, false, neg["enhanced-route-refresh"])

	// AC-2: ADD-PATH per-family direction
	addPath, ok := neg["add-path"].(map[string]string)
	require.True(t, ok, "add-path should be present")
	assert.Equal(t, "send", addPath["ipv4/unicast"])
}

// TestPeerShowStatistics verifies statistics handler returns counters and rates.
//
// VALIDATES: `show bgp peer | statistics` returns updates, messages, and rate fields.
// PREVENTS: Missing counters or rate calculations in statistics output.
func TestPeerShowStatistics(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				PeerAS:             rpc.RemoteASOf(65001),
				State:              plugin.PeerStateEstablished,
				Uptime:             5 * time.Minute,
				UpdatesReceived:    1000,
				UpdatesSent:        500,
				KeepalivesReceived: 150,
				KeepalivesSent:     120,
			},
		},
	}
	ctx := newTestContext(reactor)

	// `| statistics` is a `| select` keeping the row's statistics branch.
	resp, err := handleBgpPeers(ctx, peerLimitArgs("192.0.2.1"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	row := firstPeerRow(t, resp)
	assert.Equal(t, "192.0.2.1", row["address"])
	data := peerBranch(t, row, fieldStatistics)

	// Counter fields
	assert.Equal(t, uint32(1000), data["updates-received"])
	assert.Equal(t, uint32(500), data["updates-sent"])
	assert.Equal(t, uint32(150), data["keepalives-received"])
	assert.Equal(t, uint32(120), data["keepalives-sent"])

	// Rate fields (1000 updates / 300 seconds = ~3.33 upd/s)
	rateUpdRecv, ok := data["rate-updates-received"].(float64)
	require.True(t, ok, "rate-updates-received should be float64")
	assert.InDelta(t, 3.33, rateUpdRecv, 0.01)

	rateUpdSent, ok := data["rate-updates-sent"].(float64)
	require.True(t, ok, "rate-updates-sent should be float64")
	assert.InDelta(t, 1.67, rateUpdSent, 0.01)
}

// TestPeerShowStatisticsZeroUptime verifies rates are zero when peer is not established.
//
// VALIDATES: Rate calculation handles zero uptime without division by zero.
// PREVENTS: NaN or Inf in rate fields for idle peers.
func TestPeerShowStatisticsZeroUptime(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address: netip.MustParseAddr("192.0.2.1"),
				PeerAS:  rpc.RemoteASOf(65001),
				State:   plugin.PeerStateStopped,
				// Uptime is zero (not established)
			},
		},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpPeers(ctx, peerLimitArgs("192.0.2.1"))
	require.NoError(t, err)

	data := peerBranch(t, firstPeerRow(t, resp), fieldStatistics)

	assert.Equal(t, 0.0, data["rate-updates-received"])
	assert.Equal(t, 0.0, data["rate-updates-sent"])
	assert.Equal(t, 0.0, data["rate-keepalives-received"])
	assert.Equal(t, 0.0, data["rate-keepalives-sent"])
}

// TestBgpSummaryUptimeTruncatedToSecond verifies uptime is rendered as whole
// seconds, not Go's default nanosecond-precision duration string.
//
// VALIDATES: peer and aggregate uptime are truncated to the second.
// PREVENTS: a 9-digit fraction ("6m10.766415123s") reaching operators. The CLI
// dashboard takes this string verbatim into a 10-wide Uptime column that pads
// without truncating, so an over-width value shifted every column right of it
// out of alignment.
func TestBgpSummaryUptimeTruncatedToSecond(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address: netip.MustParseAddr("192.0.2.1"),
				PeerAS:  rpc.RemoteASOf(65001),
				State:   plugin.PeerStateEstablished,
				Uptime:  6*time.Minute + 10*time.Second + 766415123*time.Nanosecond,
			},
		},
		stats: plugin.ReactorStats{
			PeerCount: 1,
			Uptime:    time.Hour + 2*time.Minute + 3*time.Second + 456789123*time.Nanosecond,
			RouterID:  0x0a000001,
			LocalAS:   65000,
		},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	summary := map[string]any(data)

	assert.Equal(t, "1h2m3s", summary["uptime"])

	peers, ok := summary["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, peers, 1)
	assert.Equal(t, "6m10s", peers[0]["uptime"])
}

// TestBgpPeerStatisticsUptimeTruncatedRatesExact verifies the statistics
// handler truncates the displayed uptime while still computing rates from the
// full-precision duration.
//
// VALIDATES: "uptime" is whole seconds; rate-* keep sub-second accuracy.
// PREVENTS: truncating the shared uptime value at the source, which would skew
// every rate. With 21 updates over 10.5s the true rate is 2.0/s; a truncated
// 10s divisor yields 2.1/s.
func TestBgpPeerStatisticsUptimeTruncatedRatesExact(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:         netip.MustParseAddr("192.0.2.1"),
				PeerAS:          rpc.RemoteASOf(65001),
				State:           plugin.PeerStateEstablished,
				Uptime:          10*time.Second + 500*time.Millisecond,
				UpdatesReceived: 21,
			},
		},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpPeers(ctx, peerLimitArgs("192.0.2.1"))
	require.NoError(t, err)

	data := firstPeerRow(t, resp)

	assert.Equal(t, "10s", data["uptime"])
	assert.Equal(t, 2.0, peerBranch(t, data, fieldStatistics)["rate-updates-received"])
}

// TestBgpSummaryEmitsStateChangedAndLastError verifies the summary peer row
// carries the two fields the birdwatcher transform reads.
//
// VALIDATES: state-changed is RFC3339; last-error names the NOTIFICATION
// code/subcode (AC-1, AC-3).
// PREVENTS: transformProtocols emitting a permanently empty state_changed /
// last_error. It reads these keys (handler_api.go), but handleBgpOverview never
// emitted them, so Alice-LG showed a blank "since" and no reason for a peer
// going down.
func TestBgpSummaryEmitsStateChangedAndLastError(t *testing.T) {
	changed := time.Date(2026, 7, 15, 10, 30, 0, 0, time.UTC)
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:         netip.MustParseAddr("192.0.2.1"),
				PeerAS:          rpc.RemoteASOf(65001),
				State:           plugin.PeerStateEstablished,
				Uptime:          5 * time.Minute,
				LastStateChange: changed,
				// Cease / Administrative Shutdown (RFC 4271 4.5, RFC 9003).
				LastNotifCode:      6,
				LastNotifSubcode:   2,
				LastNotifDirection: plugin.NotifReceived,
				LastNotifTime:      changed,
			},
		},
		stats: plugin.ReactorStats{PeerCount: 1, RouterID: 0x0a000001, LocalAS: 65000},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	summary := map[string]any(data)
	peers, ok := summary["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, peers, 1)

	assert.Equal(t, "2026-07-15T10:30:00Z", peers[0]["state-changed"])
	assert.Equal(t, "Cease/Administrative Shutdown", peers[0]["last-error"])
}

// TestBgpSummaryStateChangedAndLastErrorEmpty verifies a fresh peer reports
// neither a state change nor an error, rather than a zero epoch or a fake one.
//
// VALIDATES: AC-2 and AC-4 -- never-transitioned and never-errored peers emit "".
// PREVENTS: rendering time.Time{} as "0001-01-01T00:00:00Z" in Alice-LG, and
// inventing a "none" error for a peer that never failed.
func TestBgpSummaryStateChangedAndLastErrorEmpty(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address: netip.MustParseAddr("192.0.2.2"),
				PeerAS:  rpc.RemoteASOf(65002),
				State:   plugin.PeerStateStopped,
			},
		},
		stats: plugin.ReactorStats{PeerCount: 1, RouterID: 0x0a000001, LocalAS: 65000},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	summary := map[string]any(data)
	peers, ok := summary["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, peers, 1)

	assert.Equal(t, "", peers[0]["state-changed"])
	assert.Equal(t, "", peers[0]["last-error"])
}

// TestLastErrorFormat pins the NOTIFICATION rendering.
//
// VALIDATES: code/subcode map to a human string via message.Notification, and an
// unset notification yields "".
// PREVENTS: two things. A hostile peer cannot inject text -- unknown codes go
// through the bounded NotifyErrorCode.String() lookup ("Unknown(N)"), which
// matters because last-error is served on the PUBLIC looking glass. And no Data
// bytes are ever rendered, since PeerInfo does not carry them.
func TestLastErrorFormat(t *testing.T) {
	stamp := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		info plugin.PeerInfo
		want string
	}{
		{
			name: "cease admin shutdown",
			info: plugin.PeerInfo{
				LastNotifCode: 6, LastNotifSubcode: 2,
				LastNotifDirection: plugin.NotifSent, LastNotifTime: stamp,
			},
			want: "Cease/Administrative Shutdown",
		},
		{
			name: "hold timer expired",
			info: plugin.PeerInfo{
				LastNotifCode: 4, LastNotifSubcode: 0,
				LastNotifDirection: plugin.NotifReceived, LastNotifTime: stamp,
			},
			want: "Hold Timer Expired/Unspecific",
		},
		{
			name: "never errored",
			info: plugin.PeerInfo{},
			want: "",
		},
		{
			// Both halves are bounded renderings of the integers, never echoed
			// peer bytes: NotifyErrorCode.String() -> "Unknown(250)" and the
			// subcode default -> "Subcode(99)".
			name: "unknown code and subcode are bounded, not echoed",
			info: plugin.PeerInfo{
				LastNotifCode: 250, LastNotifSubcode: 99,
				LastNotifDirection: plugin.NotifReceived, LastNotifTime: stamp,
			},
			want: "Unknown(250)/Subcode(99)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, lastErrorString(&tc.info))
		})
	}
}

// TestParseRibRouteCounts verifies the per-peer route-counts and
// route-counts-by-owner row arrays are extracted from a
// `show rib | limit protocol bgp | status` JSON payload.
//
// VALIDATES: the Stage 3 row-array shape RIBManager.status() emits
// (`route-counts: [{address,in,out}]`, `route-counts-by-owner: [{owner,in,out}]`)
// round-trips through JSON into ribRouteCount maps.
// PREVENTS: a producer/consumer contract break between the RIB status output and
// the summary merge — the exact class of bug that left the birdwatcher fields 0.
func TestParseRibRouteCounts(t *testing.T) {
	raw := []byte(`{"running":true,"routes-in":3,` +
		`"route-counts":[{"address":"192.0.2.1","in":2,"out":3},{"address":"192.0.2.2","in":1,"out":0}],` +
		`"route-counts-by-owner":[{"owner":"7","in":4,"out":1}]}`)
	parsed := parseRIBSummary(raw)
	require.Len(t, parsed.RouteCounts, 2)
	assert.Equal(t, ribRouteCount{In: 2, Out: 3}, parsed.RouteCounts["192.0.2.1"])
	assert.Equal(t, ribRouteCount{In: 1, Out: 0}, parsed.RouteCounts["192.0.2.2"])
	require.Len(t, parsed.RouteCountsByOwner, 1)
	assert.Equal(t, ribRouteCount{In: 4, Out: 1}, parsed.RouteCountsByOwner["7"])

	// Best-effort: absent arrays, malformed JSON, and empty input all yield nil.
	assert.Nil(t, parseRIBSummary([]byte(`{"running":true}`)).RouteCounts)
	assert.Nil(t, parseRIBSummary([]byte(`not json`)).RouteCounts)
	assert.Nil(t, parseRIBSummary(nil).RouteCounts)
}

// TestMergeRibRouteCounts verifies the birdwatcher route-count keys are added
// only for peers the RIB reported, and never faked.
//
// VALIDATES: AC-1/AC-3 — routes-accepted = the RIB's Adj-RIB-In size, which
// holds only what import policy accepted (so the RIB's count is never written
// as routes-received, the peer session's count before import policy);
// routes-sent = Adj-RIB-Out size; a peer absent from the RIB map gets no keys;
// a nil map (RIB absent) adds nothing.
// PREVENTS: faking accepted/exported to 0 when the RIB is unavailable (AC-5).
func TestMergeRibRouteCounts(t *testing.T) {
	counts := map[string]ribRouteCount{"192.0.2.1": {In: 60, Out: 50}}

	row := map[string]any{"address": "192.0.2.1"}
	mergeRibRouteCounts(row, "192.0.2.1", counts)
	assert.Equal(t, 60, row["routes-accepted"], "the RIB holds only what import policy accepted")
	assert.NotContains(t, row, "routes-received", "the RIB's count is after import policy; routes-received is the session's")
	assert.Equal(t, 50, row["routes-sent"])
	_, hasFiltered := row["routes-filtered"]
	assert.False(t, hasFiltered, "routes-filtered is never emitted (AC-4)")

	// Peer not in the RIB map: no keys added.
	other := map[string]any{"address": "192.0.2.9"}
	mergeRibRouteCounts(other, "192.0.2.9", counts)
	assert.Len(t, other, 1, "absent peer gets no route-count keys")

	// Nil map (RIB absent): no keys added, no panic.
	nilRow := map[string]any{"address": "192.0.2.1"}
	mergeRibRouteCounts(nilRow, "192.0.2.1", nil)
	assert.Len(t, nilRow, 1, "nil counts (RIB absent) adds nothing, not a faked 0")
}

// TestBgpSummaryWithoutRibOmitsRouteCounts verifies the end-to-end degradation:
// with no RIB plugin registered, `show bgp` still renders and the peer rows
// carry no route-count keys.
//
// VALIDATES: AC-5 — best-effort dispatch; ForwardToPlugin returns
// ErrUnknownCommand, so the counts are omitted, not faked.
// PREVENTS: a hard dependency on the RIB plugin breaking `show bgp` on a
// minimal build.
func TestBgpSummaryWithoutRibOmitsRouteCounts(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001), State: plugin.PeerStateEstablished},
		},
		stats: plugin.ReactorStats{PeerCount: 1, RouterID: 0x0a000001, LocalAS: 65000},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	summary := map[string]any(data)
	peers, ok := summary["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, peers, 1)

	for _, key := range []string{"routes-received", "routes-accepted", "routes-sent", "routes-filtered"} {
		_, has := peers[0][key]
		assert.False(t, has, "%s must be omitted when the RIB plugin is absent", key)
	}
}

// TestPeerCapabilitiesNotEstablished verifies capabilities for non-established peer.
//
// VALIDATES: AC-8 — non-Established peer returns negotiation-complete=false.
// PREVENTS: Returning negotiated data when OPEN exchange not complete.
func TestPeerCapabilitiesNotEstablished(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{Address: netip.MustParseAddr("192.0.2.1"), State: plugin.PeerStateStopped},
		},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpPeers(ctx, peerLimitArgs("192.0.2.1"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	caps := peerBranch(t, firstPeerRow(t, resp), fieldCapabilities)
	assert.Equal(t, false, caps["negotiation-complete"])
	assert.NotContains(t, caps, "families", "no negotiated families before the OPEN exchange completes")
}

// peerRowList answers the rows of a `show bgp peer` answer, which is the list
// of peer rows itself, refusing any other shape.
func peerRowList(t *testing.T, resp *plugin.Response) plugin.Slice[plugin.Map] {
	t.Helper()

	rows, isList := resp.Data.(plugin.Slice[plugin.Map])
	require.True(t, isList, "show bgp peer answers a list of peer rows, got %#v", resp.Data)
	return rows
}

// firstPeerRow answers the first row of a `show bgp peer` answer. The handler
// answers one row for each matched peer whatever the number matched, so a test
// with one peer configured reads its row from the same place a test with
// several does.
func firstPeerRow(t *testing.T, resp *plugin.Response) plugin.Map {
	t.Helper()

	rows := peerRowList(t, resp)
	require.NotEmpty(t, rows, "the answer carries no row")
	return rows[0]
}

// peerBranch answers a nested branch of a peer row (`capabilities`,
// `statistics`), the data the `| capabilities` and `| statistics` aliases
// select.
func peerBranch(t *testing.T, row plugin.Map, branch string) map[string]any {
	t.Helper()

	nested, ok := row[branch].(map[string]any)
	require.True(t, ok, "the row holds no %s branch: %#v", branch, row)
	return nested
}

// peerRowHandler is the shape of a `show bgp` handler that builds one row
// for each matched peer.
type peerRowHandler func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error)

// answerSpelling describes the externally visible spelling of an answer: its
// sorted top-level keys and the number of rows `| count` finds in its encoded
// form.
type answerSpelling struct {
	keys []string
	rows int
}

// testPeers builds count peers at 192.0.2.1 upwards, each established with a
// distinct AS and counters, so a row carries values a renderer can tell apart.
func testPeers(count int) []plugin.PeerInfo {
	peers := make([]plugin.PeerInfo, 0, count)
	for i := range count {
		peers = append(peers, plugin.PeerInfo{
			Address:         netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)}),
			PeerAS:          rpc.RemoteASOf(uint32(65001 + i)),
			State:           plugin.PeerStateEstablished,
			Uptime:          5 * time.Minute,
			UpdatesReceived: uint32(100 * (i + 1)),
		})
	}
	return peers
}

// spellingOf runs a peer row handler over peers with the given selector, takes
// its answer through the JSON encoding and the view's pipe chain (an alias's
// `| select` expansion, as the dispatcher expands it), and describes the shape
// of what the view answers: the sorted keys of its rows and the number of rows
// the row-counting path an operator's `| count` reaches finds.
func spellingOf(t *testing.T, handler peerRowHandler, view string, peers []plugin.PeerInfo, selector string) answerSpelling {
	t.Helper()

	for i := range peers {
		peers[i].NegotiationComplete = true
		peers[i].NegotiatedFamilies = []family.Family{family.IPv4Unicast}
		peers[i].NegotiatedASN4 = true
	}
	ctx := newTestContext(&mockReactor{peers: peers})

	resp, err := handler(ctx, peerLimitArgs(selector))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	encoded, err := json.Marshal(resp.Data)
	require.NoError(t, err)

	// ParsePipe answers the operators and the command half is discarded here,
	// so one chain serves every view.
	_, viewOps := command.ParsePipe("command | " + view + " | json")
	viewed, refusal := command.ApplyPipes(string(encoded), viewOps, nil, nil)
	require.Empty(t, refusal, "`| %s` refused the answer: %s", view, encoded)

	_, countOps := command.ParsePipe("command | " + view + " | count")
	counted, refusal := command.ApplyPipes(string(encoded), countOps, nil, nil)
	require.Empty(t, refusal, "`| %s | count` refused the answer: %s", view, encoded)

	var counter struct {
		Count int `json:"count"`
	}
	require.NoError(t, json.Unmarshal([]byte(counted), &counter))

	spelling := answerSpelling{rows: counter.Count}
	var rows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(viewed), &rows), "the view does not answer a list of rows: %s", viewed)
	require.NotEmpty(t, rows)
	for key := range rows[0] {
		spelling.keys = append(spelling.keys, key)
	}
	slices.Sort(spelling.keys)
	return spelling
}

// assertOneShapeWhateverTheInput holds a peer view, the `| select` expansion
// of one of the `show bgp peer` aliases, to ONE answer shape whatever the
// number of matched peers: rows holding exactly the expansion's columns.
func assertOneShapeWhateverTheInput(t *testing.T, handler peerRowHandler, view string, columns []string) {
	t.Helper()

	several := testPeers(3)
	severalMatched := spellingOf(t, handler, view, several, "*")
	oneOfSeveral := spellingOf(t, handler, view, several, "192.0.2.1")
	oneConfigured := spellingOf(t, handler, view, testPeers(1), "*")

	// The several-peer answer is pinned too. Without it, a later change that
	// moved the many-peer branch to the one-peer spelling would leave the
	// equalities below green while both spellings changed together.
	assert.Equal(t, columns, severalMatched.keys)
	assert.Equal(t, 3, severalMatched.rows)

	assert.Equal(t, severalMatched.keys, oneOfSeveral.keys)
	assert.Equal(t, 1, oneOfSeveral.rows)

	assert.Equal(t, severalMatched.keys, oneConfigured.keys)
	assert.Equal(t, 1, oneConfigured.rows)
}

// peerViewArgs returns ValidatedArgs carrying one declared peer view pipe
// operation (`capabilities` or `statistics`).
func peerViewArgs(pipeName string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeName}})
}

// TestPeerStatisticsAnswersRowsForOnePeer holds `| statistics` to
// one answer shape whatever its input.
//
// VALIDATES: AC-8, AC-9 -- one matched peer answers rows in the same spelling
// several matched peers use, and `| count` answers 1 over that answer.
// PREVENTS: an answer that changes shape with its input. The handler answered a
// flat object for one matched peer and an array for several, so
// `show bgp peer | statistics | count` answered on a three-peer router
// and was refused on a one-peer router, and no declaration can describe both.
func TestPeerStatisticsAnswersRowsForOnePeer(t *testing.T) {
	assertOneShapeWhateverTheInput(t, handleBgpPeers, aliasStatisticsExpansion,
		[]string{fieldAddress, fieldRemoteAS, fieldState, fieldStatistics, summaryFieldUpDown})
}

// TestPeerCapabilitiesAnswersRowsForOnePeer holds `| capabilities`
// to one answer shape whatever its input.
//
// VALIDATES: AC-10 -- one matched peer answers rows in the same spelling
// several matched peers use.
// PREVENTS: the same input-dependent shape on the second of the two views
// that carried it.
func TestPeerCapabilitiesAnswersRowsForOnePeer(t *testing.T) {
	assertOneShapeWhateverTheInput(t, handleBgpPeers, aliasCapabilitiesExpansion,
		[]string{fieldAddress, fieldCapabilities, fieldState})
}

// declaredColumnNames returns the union of every column name declared across
// all ColumnOrders registered for cmd.
func declaredColumnNames(t *testing.T, cmd string) map[string]bool {
	t.Helper()

	orders := command.ColumnsForCommand(cmd)
	require.NotEmpty(t, orders, "%s declares no column order", cmd)
	names := make(map[string]bool)
	for _, order := range orders {
		for _, name := range order {
			names[name] = true
		}
	}
	return names
}

// VALIDATES: every column `show bgp peer` declares matches every key of its
// peer row, and every column `show bgp` declares across its overview, summary
// and status records and their rows matches every key its handler builds (R-2, A-4).
// PREVENTS: a renamed or added key silently drifting out of the declared column order.
func TestBgpSummaryColumnsMatchPayload(t *testing.T) {
	establishedAt := time.Date(2026, 12, 1, 13, 42, 0, 0, time.UTC)
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:                 netip.MustParseAddr("192.0.2.1"),
				Name:                    "edge1",
				PeerHostname:            "edge1",
				PeerDomainName:          "example.net",
				PeerAS:                  rpc.RemoteASOf(65001),
				State:                   plugin.PeerStateEstablished,
				NegotiatedFamilies:      []family.Family{family.IPv4Unicast},
				EstablishedAt:           establishedAt,
				ReasonDetail:            "test reason detail",
				NextRetry:               establishedAt.Add(time.Minute),
				WireMessagesMeasured:    true,
				SessionMessagesMeasured: true,
				IncomingQueueMeasured:   true,
				OutgoingQueueMeasured:   true,
				OutgoingBufferMeasured:  true,
			},
		},
		stats: plugin.ReactorStats{PeerCount: 1, RouterID: 0x0a000001, LocalAS: 65000, PeerRecordSizeBytes: 256},
	}
	ctx := newTestContext(reactor)

	// The peer row of `show bgp peer`, scoped to one family so it carries
	// family-negotiated, with the RIB's counts merged as the handler merges them.
	peerResp, err := handleBgpPeers(ctx, familyLimitArgs(family.IPv4Unicast))
	require.NoError(t, err)
	row := firstPeerRow(t, peerResp)
	in, out := 6, 3
	ribCounts := map[string]ribRouteCount{
		"192.0.2.1": {In: 7, Out: 3, AcceptedPrefixes: &in, SentPrefixes: &out},
	}
	mergeRibRouteCounts(row, "192.0.2.1", ribCounts)

	// The records of bare `show bgp`, `show bgp | summary` and
	// `show bgp | status`, with the RIB's table figures merged.
	rib := parseRIBSummary([]byte(`{"rib-entries":7,"rib-record-bytes":512,"table-version":7}`))
	records := map[string]plugin.Map{}
	for name, view := range map[string]string{"overview": "", "summary": pipeOpSummary, "status": pipeOpStatus} {
		args := commandtest.Args()
		if view != "" {
			args = peerViewArgs(view)
		}
		resp, err := handleBgpOverview(ctx, args)
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, "%s answers a record", name)
		mergeRIBTableStats(data, rib)
		records[name] = data
	}
	assert.Equal(t, uint64(512), records["overview"][fieldRIBRecordBytes])

	// `show bgp peer` declares the peer row's columns, both ways.
	peerDeclared := declaredColumnNames(t, cmdBgpPeer)
	for key := range row {
		assert.True(t, peerDeclared[key], "peer row key %q is not declared on show bgp peer, so it renders after the ordered columns", key)
	}
	for name := range peerDeclared {
		_, inRow := row[name]
		assert.True(t, inRow, "show bgp peer declares column %q that its row does not carry", name)
	}

	// `show bgp` declares its records', its rows' and its views' columns. The
	// `show bgp peer` row above is not one of them: it carries family-negotiated
	// under `| limit family`, a key `show bgp` does not take, and is checked both
	// ways against `show bgp peer`'s own declaration.
	declared := declaredColumnNames(t, cmdBgp)
	payloads := []map[string]any{}
	for name, record := range records {
		payloads = append(payloads, record)
		rows, ok := record[fieldPeers].(plugin.Slice[plugin.Map])
		require.True(t, ok, "%s holds its rows under peers", name)
		require.NotEmpty(t, rows)
		// The RIB's counts merged into the row as the handler merges them.
		mergeRibRouteCounts(rows[0], "192.0.2.1", ribCounts)
		payloads = append(payloads, rows[0])
	}
	for _, payload := range payloads {
		for key := range payload {
			assert.True(t, declared[key], "show bgp key %q is not declared", key)
		}
	}
	for name := range declared {
		found := false
		for _, payload := range payloads {
			if _, ok := payload[name]; ok {
				found = true
			}
		}
		assert.True(t, found, "declared column %q is in no payload the handlers build", name)
	}
}

// VALIDATES: bare `show bgp` emits peer rows matching its declared peer column
// order and the retired `show bgp peer` path declares no column order.
// PREVENTS: declared column names drifting from the unified overview row or
// retired `show bgp peer` leaking metadata.
func TestBgpPeerListColumnsMatchPayload(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:        netip.MustParseAddr("192.0.2.1"),
				Name:           "peer1",
				PeerHostname:   "edge1",
				PeerDomainName: "example.net",
				GroupName:      "transit",
				PeerAS:         rpc.RemoteASOf(65001),
				State:          plugin.PeerStateEstablished,
				Uptime:         time.Minute,
				ReasonDetail:   "test reason detail",
				NextRetry:      time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC),
			},
		},
		stats: plugin.ReactorStats{PeerCount: 1},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, ok := data["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, rows, 1)
	row := rows[0]

	peerResp, err := handleBgpPeers(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, row, firstPeerRow(t, peerResp), "show bgp peer answers the row bare show bgp carries")

	for _, cmd := range []string{cmdBgp, cmdBgpPeer} {
		declared := declaredColumnNames(t, cmd)
		for key := range row {
			assert.True(t, declared[key], "%s row key %q is not in any declared column order", cmd, key)
		}
	}
	assert.Equal(t, []command.ColumnOrder{bgpPeerRowColumns}, command.ColumnsForCommand(cmdBgpPeer),
		"show bgp peer answers peer rows alone, so it declares the peer-row order alone")
}

// TestBgpSummaryPayloadIsFlat verifies the summary answer carries its
// aggregates and its peer rows as siblings at the top level.
//
// VALIDATES: AC-1 — no "summary" envelope; router-id, local-as, uptime,
// peers-configured, peers-established and peers are top-level keys.
// PREVENTS: reintroducing an envelope that a pipe operator would have to
// descend into, which no other handler in the tree requires.
func TestBgpSummaryPayloadIsFlat(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address: netip.MustParseAddr("192.0.2.1"),
				PeerAS:  rpc.RemoteASOf(65001),
				State:   plugin.PeerStateEstablished,
			},
		},
		stats: plugin.ReactorStats{
			PeerCount: 1,
			Uptime:    10 * time.Minute,
			RouterID:  0x0a000001, // 10.0.0.1
			LocalAS:   65000,
		},
	}

	resp, err := handleBgpOverview(newTestContext(reactor), commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)

	_, wrapped := data["summary"]
	assert.False(t, wrapped, "the summary envelope must be gone, not kept beside the flat form")

	assert.Equal(t, "10.0.0.1", data["router-id"])
	assert.Equal(t, asn.Of(65000), data["local-as"])
	assert.Equal(t, "10m0s", data["uptime"])
	assert.Equal(t, 1, data["peers-configured"])
	assert.Equal(t, 1, data["peers-established"])

	peers, ok := data["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok, "the peer rows are a sibling of the aggregates")
	require.Len(t, peers, 1)
	assert.Equal(t, "192.0.2.1", peers[0]["address"])

	// An unfiltered summary states no family, so those two keys stay absent.
	assert.NotContains(t, data, "family")
	assert.NotContains(t, data, "peers-in-family")
}

// TestBgpSummaryFamilyKeysAreSiblings verifies the family scope of
// `show bgp peer | limit family`: the answer is the rows of the peers of that
// family, each carrying family-negotiated, with no aggregate beside them
// (docs/architecture/api/commands.md, Design decisions, the second 2026-12-14
// row: `show bgp peer` answers the rows themselves).
//
// VALIDATES: AC-2.
// PREVENTS: a peer outside the family answered, or a family aggregate wrapping
// the rows.
func TestBgpSummaryFamilyKeysAreSiblings(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				PeerAS:             rpc.RemoteASOf(65001),
				State:              plugin.PeerStateEstablished,
				NegotiatedFamilies: []family.Family{family.IPv4Unicast},
			},
			{
				Address:            netip.MustParseAddr("192.0.2.2"),
				PeerAS:             rpc.RemoteASOf(65002),
				State:              plugin.PeerStateEstablished,
				NegotiatedFamilies: []family.Family{family.IPv6Unicast},
			},
		},
		stats: plugin.ReactorStats{PeerCount: 2, RouterID: 0x0a000001, LocalAS: 65000},
	}

	resp, err := handleBgpPeers(newTestContext(reactor), familyLimitArgs(family.IPv4Unicast))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	rows := peerRowList(t, resp)
	require.Len(t, rows, 1, "one of the two peers is in the family")
	assert.Equal(t, "192.0.2.1", rows[0][fieldAddress])
	assert.Equal(t, true, rows[0][summaryFieldFamilyNegotiated])
	for _, aggregate := range []string{"family", "peers-in-family", fieldPeersConfigured} {
		assert.NotContains(t, rows[0], aggregate, "a peer row holds no aggregate")
	}

	// Bare `show bgp` counts every configured peer whatever a selection.
	overview, err := handleBgpOverview(newTestContext(reactor), commandtest.Args())
	require.NoError(t, err)
	data, ok := overview.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 2, data[fieldPeersConfigured], "peers-configured counts every peer")
}

// TestBgpOverviewAnswersTheSummary verifies AC-1 and AC-6.
//
// VALIDATES: `show bgp` typed with no subcommand gives the overview.
//
// PREVENTS: the object command answering anything but the overview tree for
// the bare command.
func TestBgpOverviewAnswersTheSummary(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:            netip.MustParseAddr("192.0.2.1"),
				PeerAS:             rpc.RemoteASOf(65001),
				State:              plugin.PeerStateEstablished,
				NegotiatedFamilies: []family.Family{family.IPv4Unicast},
			},
		},
		stats: plugin.ReactorStats{PeerCount: 1},
	}

	t.Run("bare", func(t *testing.T) {
		resp, err := handleBgpOverview(newTestContext(reactor), commandtest.Args())
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)

		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, 1, data["peers-configured"])
		assert.Equal(t, 1, data["peers-established"])
		peers, ok := data["peers"].(plugin.Slice[plugin.Map])
		require.True(t, ok)
		require.Len(t, peers, 1)
		assert.Equal(t, "192.0.2.1", peers[0]["address"])
	})

	// The words typed after `show bgp` (a retired family, an oversized word,
	// a peer name, the `summary` view word) never reach this handler: the
	// dispatcher judges them first, and TestShowBgpTailIsJudgedByTheDispatcher
	// (summary_trailing_token_test.go) drives each through it.
}

// aliasNames returns the name of every pipe alias a command answers to.
func aliasNames(t *testing.T, cmd string) map[string]bool {
	t.Helper()

	names := make(map[string]bool)
	for _, alias := range command.AliasesForCommand(cmd) {
		names[alias.Name] = true
	}
	return names
}

// TestShowBgpCarriesTheSummaryOrder verifies AC-1.
//
// VALIDATES: the column orders and the declared views resolve against
// `show bgp peer`, the command that answers the summary, and no `| peers`
// alias remains (docs/architecture/api/commands.md, Design decisions,
// 2026-12-14).
// PREVENTS: `show bgp peer` rendering alphabetically. The registrations once
// named a path other than the one an operator types, and commandMatchesPrefix
// (internal/component/command/column_order.go) refuses a command shorter than
// the registered prefix, so the command that answers the summary reached
// neither.
func TestShowBgpCarriesTheSummaryOrder(t *testing.T) {
	// The path an operator types, spelled out rather than read from cmdBgpPeer. A
	// lookup through the constant the registration uses moves with it, so it
	// stays green when the registration goes back onto a longer path.
	const showBgpPeer = "show bgp peer"
	const showBgp = "show bgp"

	peerOrders := command.ColumnsForCommand(showBgpPeer)
	require.Len(t, peerOrders, 1, "`show bgp peer` renders one record shape, the peer row")
	assert.Equal(t, "address", peerOrders[0][0], "a peer row opens with the peer address")
	assert.Contains(t, peerOrders[0], "connections-dropped", "the peer-row order carries the counters")

	orders := command.ColumnsForCommand(showBgp)
	require.Len(t, orders, 4, "`show bgp` renders four record shapes (its record, the peer row, the summary row, the status health row)")
	assert.Equal(t, "router-id", orders[0][0], "the record holding the rows opens with the router id")
	assert.Contains(t, orders[0], "peers-established", "the aggregate order carries the peer counts")
	assert.Contains(t, orders[0], fieldPeersNotEstablished, "the aggregate order carries the non-established peer count")
	assert.Contains(t, orders[0], fieldPeersAdminDown, "the aggregate order carries the administratively down count")
	assert.Equal(t, bgpOverviewPeerRowColumns, orders[1], "peer row order")
	assert.NotContains(t, orders[1], summaryFieldFamilyNegotiated, "show bgp takes no `| limit family`, so its rows never carry family-negotiated")
	assert.Equal(t, command.ColumnOrder(bgpSummaryPeerFields), orders[2], "summary row order")
	// The | status health rows (AC-11(c)), spelled out so a change of the
	// registration cannot carry the expectation with it.
	assert.Equal(t, command.ColumnOrder{
		"address", "name", "remote-as", "state", "peer-state", "state-reason",
		"reason-detail", "next-retry", "administrative-down", "up-down",
		"description", "last-error",
	}, orders[3], "status health row order")

	names := aliasNames(t, showBgpPeer)
	assert.False(t, names["summary"], "`| summary` is no alias of show bgp peer")
	assert.False(t, names["peers"], "`| peers` is gone: the subject is the peer list")
	assert.True(t, names[pipeOpCapabilities])
	assert.True(t, names[pipeOpStatistics])

	filterNames := func(cmd string) []string {
		filters := command.PipeFiltersForCommand(cmd)
		out := make([]string, 0, len(filters))
		for _, f := range filters {
			out = append(out, f.Name)
		}
		return out
	}
	assert.Equal(t, []string{
		pipeOpDepth, pipeOpGet, pipeOpHistory,
		pipeOpLimit, pipeOpRecursive, pipeOpSessionFacts,
	}, filterNames(showBgpPeer))
	assert.Equal(t, []string{
		pipeOpDepth, pipeOpGet, pipeOpRecursive, pipeOpStatus, pipeOpSummary,
	}, filterNames(showBgp))
}

// TestChildCommandsDoNotInheritTheSummaryOrder verifies AC-7 and A-1, driven
// per command path rather than for one example.
//
// VALIDATES: no command path under `show bgp` takes the column orders or the
// pipe aliases registered on it, and each active subject keeps the order it
// declares itself.
// PREVENTS: a path under `show bgp` rendering peer columns and offering
// `| peers` over its own output, the deleted `show bgp rib` and
// `show bgp rib rpf` among them, whose routes and `| status` record
// `show rib | limit protocol bgp` and `show rib | limit protocol bgp | status`
// now answer. commandRegistry.lookup resolves by the longest matching prefix
// (internal/component/command/column_order.go), so `show bgp` reaches every one
// of these paths unless a registered ancestor of it declares emptiness.
func TestChildCommandsDoNotInheritTheSummaryOrder(t *testing.T) {
	irrEntries := command.ColumnOrder{
		"asn", "filter", "as-set", "selected-by", "status", "reason", "error",
		"ipv4-count", "ipv6-count", "server", "generation", "checked-at", "refreshed-at", "peers",
	}
	// The orders the route server, RPKI and healthcheck plugins declare in-core
	// from their own init(), out of the commandDecls their Stage 1 sends
	// (command.RegisterDeclaredShapes in rs/register.go, rpki/register.go and
	// healthcheck/register_shapes.go), because the daemon serves each through a
	// builtin proxy.
	rsOrders := []command.ColumnOrder{{"name", "address", "remote", "up"}}
	rpkiOrders := []command.ColumnOrder{{
		"address", "port", "preference", "state", "synced", "version",
		"session-id", "serial", "refresh-interval", "retry-interval",
		"expire-interval",
	}}
	healthcheckOrders := []command.ColumnOrder{{
		"name", "group", "state", "command",
		"interval", "rise", "fall",
		"up-metric", "down-metric", "disabled-metric",
	}}

	// Original branch regression cases, each at its shallowest path.
	branches := []commandOrder{
		{command: "show bgp adj-rib-in"},
		{command: "show bgp decode"},
		{command: "show bgp encode"},
		{command: "show bgp health"},
		{command: "show bgp healthcheck", orders: healthcheckOrders},
		{command: "show bgp irr", orders: []command.ColumnOrder{irrEntries}},
		{command: "show bgp rib"},
		{command: "show bgp rpki", orders: rpkiOrders},
		{command: "show bgp rs", orders: rsOrders},
		// The one branch this package ANSWERS. It declares an order of its own
		// rather than the nothing the plugin-answered branches declare, so the
		// row carries that order (cmdBgpUpdateDelayColumns, peer.go).
		{command: "show bgp update-delay", orders: []command.ColumnOrder{{
			"configured", "holding", "released",
			"reason",
			"expected-peers", "peers-held", "peers-converged",
			"max-delay-seconds", "max-delay-default", "establish-wait-seconds",
		}}},
	}
	// Commands BENEATH those branches, as an operator types them.
	commands := []commandOrder{
		{command: "show bgp irr check", orders: []command.ColumnOrder{{
			"prefix", "asn", "filter", "as-set", "selected-by", "accepted", "reason", "matched-entry",
		}}},
		{command: "show bgp peer history"},
		{command: "show bgp peer rib"},
		{command: "show bgp rib best"},
		{command: "show bgp rib best status"},
		{command: "show bgp rib commands"},
		{command: "show bgp rib rpf"},
		{command: "show bgp rib status"},
		{command: "show bgp adj-rib-in status"},
		// None of these words is a child command. `status`, `summary` and
		// `cache` are views `show bgp rpki` runs, and `status` one `show bgp rs`
		// runs; `aspa`, `roa` and the `peers` of `show bgp rs peers` are words
		// those commands do not take, which the dispatcher refuses with the
		// ordinary leftover-word refusal. Each line is its command's, so it
		// resolves that command's own order, never `show bgp`'s.
		{command: "show bgp rpki aspa", orders: rpkiOrders},
		{command: "show bgp rpki cache", orders: rpkiOrders},
		{command: "show bgp rpki roa", orders: rpkiOrders},
		{command: "show bgp rpki status", orders: rpkiOrders},
		{command: "show bgp rpki summary", orders: rpkiOrders},
		{command: "show bgp rs peers", orders: rsOrders},
		{command: "show bgp rs status", orders: rsOrders},
	}

	// A branch resolves an order the same way a command under it does, so one
	// loop drives both populations.
	paths := make([]commandOrder, 0, len(branches)+len(commands))
	paths = append(paths, branches...)
	paths = append(paths, commands...)

	for _, path := range paths {
		t.Run(path.command, func(t *testing.T) {
			orders := command.ColumnsForCommand(path.command)
			if len(path.orders) == 0 {
				assert.Empty(t, orders, "declares no column order, so it must resolve none rather than inherit `show bgp`")
			} else {
				require.Len(t, orders, len(path.orders), "resolves one column order for each record shape it renders")
				assert.Equal(t, path.orders, orders, "resolves the orders declared for it, never `show bgp`'s")
			}

			names := aliasNames(t, path.command)
			assert.False(t, names["summary"], "`| summary` names aggregate fields this answer does not carry")
			assert.False(t, names["peers"], "`| peers` names peer rows this answer does not carry")
		})
	}
}

// commandOrder is one command path and the column orders it RESOLVES: the ones
// declared on it, or the ones declared on the longest registered path above it.
// A command declares one order per record shape, so a command answering an
// envelope and rows that share a key name resolves two.
//
// No order at all means none resolves for it, which is what an empty
// declaration gives every child of `show bgp` that declares nothing of its own.
type commandOrder struct {
	command string
	orders  []command.ColumnOrder
}

// TestSummaryCarriesDescriptionAndGroup verifies that a `show bgp` peer row
// answers the operator's label under `description` and the peer-group under
// `group`, each from its own PeerInfo field.
//
// VALIDATES: AC-14 -- `description` is PeerInfo.Description and `group` is
// PeerInfo.GroupName; a peer whose config states no description answers "".
// PREVENTS: `description` carrying the group name, as it did until 2026-11-18,
// so the looking glass showed a group under "Description" and the operator's
// own label nowhere. And a label derived for a peer that has none.
//
// DISCRIMINATION: the two fields hold different text on the first peer, so a
// row that reads either key from the other field fails. The second peer has a
// group and no description, which is the case the old code answered with the
// group name.
func TestSummaryCarriesDescriptionAndGroup(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:     netip.MustParseAddr("192.0.2.1"),
				Name:        "edge1",
				Description: "transit to AS65001, rack 12",
				GroupName:   "transit",
				PeerAS:      rpc.RemoteASOf(65001),
				State:       plugin.PeerStateEstablished,
			},
			{
				Address:   netip.MustParseAddr("192.0.2.2"),
				Name:      "edge2",
				GroupName: "ix-lan",
				PeerAS:    rpc.RemoteASOf(65002),
				State:     plugin.PeerStateEstablished,
			},
			{
				Address: netip.MustParseAddr("192.0.2.3"),
				Name:    "edge3",
				PeerAS:  rpc.RemoteASOf(65003),
				State:   plugin.PeerStateEstablished,
			},
		},
		stats: plugin.ReactorStats{PeerCount: 3, RouterID: 0x0a000001, LocalAS: 65000},
	}
	ctx := newTestContext(reactor)

	resp, err := handleBgpOverview(ctx, commandtest.Args())
	require.NoError(t, err)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	peers, ok := map[string]any(data)["peers"].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, peers, 3)

	assert.Equal(t, "transit to AS65001, rack 12", peers[0]["description"],
		"description is the label the operator wrote")
	assert.Equal(t, "transit", peers[0]["group"], "group is the peer-group")

	assert.Equal(t, "", peers[1]["description"],
		"a peer with a group and no description answers an empty description, never the group name")
	assert.Equal(t, "ix-lan", peers[1]["group"])

	// A standalone peer keeps both keys, empty: one row shape for every reader.
	description, present := peers[2]["description"]
	require.True(t, present, "the description key is present on every row")
	assert.Equal(t, "", description)
	group, present := peers[2]["group"]
	require.True(t, present, "the group key is present on every row")
	assert.Equal(t, "", group)
}
