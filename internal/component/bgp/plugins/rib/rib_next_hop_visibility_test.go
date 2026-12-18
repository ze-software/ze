// Design: docs/architecture/route-selection.md -- show rib bgp and inject visibility for unresolved next hops
// Related: rib_pipeline.go, rib_commands.go, rib_next_hop.go
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func showBGPRIBRows(t *testing.T, r *RIBManager, pipe ...string) []map[string]any {
	t.Helper()
	status, payload, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(pipe...)...)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var doc struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(dataStr(t, payload)), &doc))
	return doc.Routes
}

func findRowByPrefix(t *testing.T, rows []map[string]any, prefix string) map[string]any {
	t.Helper()
	for _, row := range rows {
		if row[rowKeyPrefix] == prefix {
			return row
		}
	}
	require.Failf(t, "missing route row", "prefix %s not found in %v", prefix, rows)
	return nil
}

// TestShowBGPRIBMarksUnresolvedNextHop verifies AC-1: stored routes whose next
// hop fails forwarding admission carry hidden=true and
// hidden-reason=next-hop-unresolvable in the BGP RIB's rows, filterable with
// | match next-hop-unresolvable, while resolvable and no-next-hop routes carry
// hidden=false and a null hidden-reason, and so does a resolved route after a
// cover arrives.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-4 and C-4: the rows hide unresolved and
// prospectively self-capturing routes with their reason, hide no valid or
// no-NH route, stop hiding a route once a covering route resolves its next
// hop, and write neither next-hop-resolvable nor ineligible-reason.
// PREVENTS: operators seeing routes in show rib bgp with empty show rib bgp | best
// and no explanation of why the route is ineligible.
func TestShowBGPRIBMarksUnresolvedNextHop(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)

	// Install one cover for the reachable next hop and a less-specific /8 cover
	// to exercise prospective self-capture on 10.80.4.0/24 via 10.80.4.1.
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/25"), igpRoute(0))
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("10.0.0.0/8"), igpRoute(0))

	unresolvedWire := ipv4Prefix(24, 10, 80, 1)
	resolvableWire := ipv4Prefix(24, 10, 80, 2)
	selfCaptureWire := ipv4Prefix(24, 10, 80, 4)

	nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("198.51.100.129"), 100, unresolvedWire)
	nextHopReachabilityPath(t, r, 2, netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("198.51.100.1"), 100, resolvableWire)
	nextHopReachabilityPath(t, r, 4, netip.MustParseAddr("192.0.2.4"), netip.MustParseAddr("10.80.4.1"), 100, selfCaptureWire)

	r.checkBestPathChange(family.IPv4Unicast, unresolvedWire, false, nil)
	r.checkBestPathChange(family.IPv4Unicast, resolvableWire, false, nil)
	r.checkBestPathChange(family.IPv4Unicast, selfCaptureWire, false, nil)

	// Route with no address next hop (manual inject without nexthop).
	status, _, err := r.handleCommand("request bgp rib inject", "", []string{"192.0.2.3", "ipv4/unicast", "10.80.3.0/24"})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	rows := showBGPRIBRows(t, r, "received")

	unresolvedRow := findRowByPrefix(t, rows, "10.80.1.0/24")
	require.Equal(t, true, unresolvedRow["hidden"], "unresolved route must be hidden")
	require.Equal(t, "next-hop-unresolvable", unresolvedRow["hidden-reason"])

	selfCaptureRow := findRowByPrefix(t, rows, "10.80.4.0/24")
	require.Equal(t, true, selfCaptureRow["hidden"], "prospectively self-capturing route must be hidden")
	require.Equal(t, "next-hop-unresolvable", selfCaptureRow["hidden-reason"])

	resolvableRow := findRowByPrefix(t, rows, "10.80.2.0/24")
	require.Equal(t, false, resolvableRow["hidden"], "resolvable route must not be hidden")
	reason, hasReason := resolvableRow["hidden-reason"]
	require.True(t, hasReason, "resolvable route must carry the hidden-reason key")
	require.Nil(t, reason, "resolvable route states no hidden-reason")

	noNHRow := findRowByPrefix(t, rows, "10.80.3.0/24")
	require.Equal(t, false, noNHRow["hidden"], "route without an address next hop must not be hidden")
	reason, hasReason = noNHRow["hidden-reason"]
	require.True(t, hasReason, "route without an address next hop must carry the hidden-reason key")
	require.Nil(t, reason, "route without an address next hop states no hidden-reason")

	matchedRows := showBGPRIBRows(t, r, "received", "match", "next-hop-unresolvable")
	require.Len(t, matchedRows, 2)

	// Install a covering route for 198.51.100.129 and re-elect 10.80.1.0/24.
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.128/25"), igpRoute(0))
	r.checkBestPathChange(family.IPv4Unicast, unresolvedWire, false, nil)

	rowsAfter := showBGPRIBRows(t, r, "received")
	nowResolvableRow := findRowByPrefix(t, rowsAfter, "10.80.1.0/24")
	require.Equal(t, false, nowResolvableRow["hidden"], "resolved route must no longer be hidden")
	reason, hasReason = nowResolvableRow["hidden-reason"]
	require.True(t, hasReason, "resolved route must carry the hidden-reason key")
	require.Nil(t, reason, "resolved route must no longer state a hidden-reason")

	// The keys `hidden` and `hidden-reason` replaced are written by no row.
	for _, answered := range [][]map[string]any{rows, matchedRows, rowsAfter} {
		for _, row := range answered {
			require.NotContains(t, row, "next-hop-resolvable", "row of %v", row["prefix"])
			require.NotContains(t, row, "ineligible-reason", "row of %v", row["prefix"])
		}
	}
}

// TestInjectRouteWarnsOnUnresolvedNextHop verifies AC-2: injecting a route
// with an unresolved IPv4 or IPv6 next hop retains the route in Adj-RIB-In,
// keeps the three base keys, adds hidden=true, hidden-reason=next-hop-unresolvable
// (C-4 of spec-show-rib-5-bgp-rib, the marks the route's row carries) and a
// warning, and logs one WARN with doctor-bgp-next-hop-unresolvable; resolvable and
// no-next-hop injects return the exact 3-key response with no warning.
//
// VALIDATES: injectRoute warns on unresolved IPv4/IPv6 next hops while keeping
// Adj-RIB-In retention and preserving clean output for resolvable/no-NH injects.
// PREVENTS: silent best-path exclusion after request bgp rib inject reports done.
func TestInjectRouteWarnsOnUnresolvedNextHop(t *testing.T) {
	t.Run("unresolved_ipv4_next_hop", func(t *testing.T) {
		r, _ := nextHopReachabilityRIB(t)
		logs := captureRIBLogs(t)

		status, payload, err := r.handleCommand("request bgp rib inject", "", []string{
			"192.0.2.1", "ipv4/unicast", "10.90.1.0/24", "nexthop", "198.51.100.55",
		})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)

		resp, ok := payload.(map[string]any)
		require.True(t, ok)
		require.Equal(t, "10.90.1.0/24", resp[jsonKeyInjected])
		require.Equal(t, "192.0.2.1", resp[rowKeyPeer])
		require.Equal(t, "ipv4/unicast", resp[rowKeyFamily])

		hidden, hasHidden := resp["hidden"]
		require.True(t, hasHidden, "unresolved inject must say the route is hidden")
		require.Equal(t, true, hidden)
		require.Equal(t, "next-hop-unresolvable", resp["hidden-reason"])

		warning, hasWarning := resp["warning"].(string)
		require.True(t, hasWarning, "unresolved inject must include warning text")
		require.Contains(t, warning, "198.51.100.55")
		require.Contains(t, warning, "show rib bgp", "warning must name show rib bgp: %q", warning)

		// Route stays retained in Adj-RIB-In.
		findRowByPrefix(t, showBGPRIBRows(t, r, "received"), "10.90.1.0/24")
		require.Equal(t, 1, logs.count(t, "WARN", codeDoctorBGPNextHopUnresolvable))
	})

	t.Run("unresolved_ipv6_next_hop", func(t *testing.T) {
		r, _ := nextHopReachabilityRIB(t)
		logs := captureRIBLogs(t)

		status, payload, err := r.handleCommand("request bgp rib inject", "", []string{
			"2001:db8::1", "ipv6/unicast", "2001:db8:90::/48", "nexthop", "2001:db8::55",
		})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)

		resp, ok := payload.(map[string]any)
		require.True(t, ok)
		require.Equal(t, "2001:db8:90::/48", resp[jsonKeyInjected])
		require.Equal(t, "2001:db8::1", resp[rowKeyPeer])
		require.Equal(t, "ipv6/unicast", resp[rowKeyFamily])

		hidden, hasHidden := resp["hidden"]
		require.True(t, hasHidden, "unresolved IPv6 inject must say the route is hidden")
		require.Equal(t, true, hidden)
		require.Equal(t, "next-hop-unresolvable", resp["hidden-reason"])

		warning, hasWarning := resp["warning"].(string)
		require.True(t, hasWarning, "unresolved IPv6 inject must include warning text")
		require.Contains(t, warning, "2001:db8::55")
		require.Contains(t, warning, "show rib bgp", "warning must name show rib bgp: %q", warning)

		findRowByPrefix(t, showBGPRIBRows(t, r, "received"), "2001:db8:90::/48")
		require.Equal(t, 1, logs.count(t, "WARN", codeDoctorBGPNextHopUnresolvable))
	})

	t.Run("resolvable_ipv4_and_ipv6_omit_warning", func(t *testing.T) {
		r, loc := nextHopReachabilityRIB(t)
		logs := captureRIBLogs(t)

		loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(0))
		coverV6 := igpRoute(0)
		coverV6.NextHop = netip.MustParseAddr("fe80::1")
		loc.Insert(family.IPv6Unicast, netip.MustParsePrefix("2001:db8::/64"), coverV6)
		require.True(t, igpcost.Resolve(loc, netip.MustParseAddr("198.51.100.1")).Resolved)
		require.True(t, igpcost.Resolve(loc, netip.MustParseAddr("2001:db8::10")).Resolved)

		status, payload, err := r.handleCommand("request bgp rib inject", "", []string{
			"192.0.2.1", "ipv4/unicast", "10.90.2.0/24", "nexthop", "198.51.100.1",
		})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		require.Equal(t, map[string]any{
			jsonKeyInjected: "10.90.2.0/24",
			rowKeyPeer:      "192.0.2.1",
			rowKeyFamily:    "ipv4/unicast",
		}, payload)

		status, payload, err = r.handleCommand("request bgp rib inject", "", []string{
			"2001:db8::1", "ipv6/unicast", "2001:db8:91::/48", "nexthop", "2001:db8::10",
		})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		require.Equal(t, map[string]any{
			jsonKeyInjected: "2001:db8:91::/48",
			rowKeyPeer:      "2001:db8::1",
			rowKeyFamily:    "ipv6/unicast",
		}, payload)

		require.Zero(t, logs.count(t, "WARN", codeDoctorBGPNextHopUnresolvable))
	})

	t.Run("no_next_hop_omits_warning", func(t *testing.T) {
		r, _ := nextHopReachabilityRIB(t)
		logs := captureRIBLogs(t)

		status, payload, err := r.handleCommand("request bgp rib inject", "", []string{
			"192.0.2.1", "ipv4/unicast", "10.90.3.0/24",
		})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		require.Equal(t, map[string]any{
			jsonKeyInjected: "10.90.3.0/24",
			rowKeyPeer:      "192.0.2.1",
			rowKeyFamily:    "ipv4/unicast",
		}, payload)

		require.Zero(t, logs.count(t, "WARN", codeDoctorBGPNextHopUnresolvable))
	})
}

// TestShowBGPRIBUsesCachedNextHopDuringRemoteMetricOutage verifies that when
// forked route-metrics lookups are actively failing, show rib bgp returns
// immediately from cached metric answers (fail-closed on miss) without issuing
// blocking per-row RouteMetrics RPCs.
//
// VALIDATES: entryNextHopResolvedForShow uses prospectiveDistanceCached /
// igpDistanceCached while metricFailureActive is true, preserves cached
// resolvable answers, marks uncached rows next-hop-unresolvable, and invokes
// zero engine RPCs during show rib bgp.
// PREVENTS: 5s*N blocking RPC storms in show rib bgp during engine outages.
func TestShowBGPRIBUsesCachedNextHopDuringRemoteMetricOutage(t *testing.T) {
	registerBuiltinCommands()

	var failLookups atomic.Bool
	var blockLookups atomic.Bool
	var rpcCalls atomic.Int64

	clientSide, engineSide := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDeliverEvents(func([]string) error { return nil })
	bridge.SetDispatchRPC(func(ctx context.Context, method string, body json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodRouteMetrics {
			return nil, errors.New("unexpected engine RPC method: " + method)
		}
		rpcCalls.Add(1)
		if blockLookups.Load() {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		if failLookups.Load() {
			return nil, errors.New("controlled engine route-metrics failure")
		}
		var input rpc.RouteMetricsInput
		if err := json.Unmarshal(body, &input); err != nil {
			return nil, err
		}
		distances := make([]rpc.RouteMetric, len(input.Addresses))
		for i := range distances {
			distances[i] = rpc.RouteMetric{Resolved: true, Cost: 10}
		}
		return json.Marshal(rpc.RouteMetricsOutput{Revision: 1, Distances: distances})
	})
	bridge.SetReady()

	client := sdk.NewWithConn("bgp-rib", rpc.NewBridgedConn(clientSide, bridge))
	t.Cleanup(func() {
		require.NoError(t, client.Close())
		require.NoError(t, engineSide.Close())
	})

	r := newRIBManager(client)
	r.forkRIB = &remoteRIB{
		ctx:    t.Context(),
		client: client,
		costs:  make(map[netip.Addr]igpcost.Distance),
	}

	cachedWire := ipv4Prefix(24, 10, 81, 1)
	uncachedWireA := ipv4Prefix(24, 10, 81, 2)
	uncachedWireB := ipv4Prefix(24, 10, 81, 3)

	cachedNH := netip.MustParseAddr("198.51.100.11")
	uncachedNHA := netip.MustParseAddr("198.51.100.12")
	uncachedNHB := netip.MustParseAddr("198.51.100.13")

	routes := nextHopReachabilityPath(t, r, 1, netip.MustParseAddr("192.0.2.1"), cachedNH, 100, cachedWire)
	routes.Insert(family.IPv4Unicast, aigpSelectionAttrs(uncachedNHA.As4(), nil, 100, 1), uncachedWireA)
	routes.Insert(family.IPv4Unicast, aigpSelectionAttrs(uncachedNHB.As4(), nil, 100, 1), uncachedWireB)

	// Warm the prospective cache for 10.81.1.0/24 while the engine is healthy.
	cachedPath := locrib.Path{
		Source:   bgpProtocolID,
		Instance: bgpLocRIBInstance,
		NextHop:  cachedNH,
		IsBGP:    true,
		IsEBGP:   false,
	}
	warmed := r.forkRIB.prospectiveDistance(family.IPv4Unicast, netip.MustParsePrefix("10.81.1.0/24"), cachedPath)
	require.True(t, warmed.Resolved)

	// Transition metricFailureActive() to true via one failed probe, then make
	// any subsequent RPC block until timeout so any stray RPC would stall and
	// increment rpcCalls.
	failLookups.Store(true)
	probePath := locrib.Path{
		Source:   bgpProtocolID,
		Instance: bgpLocRIBInstance,
		NextHop:  uncachedNHA,
		IsBGP:    true,
		IsEBGP:   false,
	}
	failed := r.forkRIB.prospectiveDistance(family.IPv4Unicast, netip.MustParsePrefix("10.81.2.0/24"), probePath)
	require.False(t, failed.Resolved)
	require.True(t, r.forkRIB.metricFailureActive())

	blockLookups.Store(true)
	callsBeforeShow := rpcCalls.Load()

	rows := showBGPRIBRows(t, r, "received")
	matchedRows := showBGPRIBRows(t, r, "received", "match", "next-hop-unresolvable")

	require.Equal(t, callsBeforeShow, rpcCalls.Load(),
		"show rib bgp must not issue RouteMetrics RPCs while metricFailureActive is true")

	cachedRow := findRowByPrefix(t, rows, "10.81.1.0/24")
	require.Equal(t, false, cachedRow["hidden"], "cached resolvable row must stay clean during outage")
	reason, hasReason := cachedRow["hidden-reason"]
	require.True(t, hasReason, "cached resolvable row must carry the hidden-reason key during outage")
	require.Nil(t, reason, "cached resolvable row must state no hidden-reason during outage")

	for _, prefix := range []string{"10.81.2.0/24", "10.81.3.0/24"} {
		row := findRowByPrefix(t, rows, prefix)
		require.Equal(t, true, row["hidden"])
		require.Equal(t, "next-hop-unresolvable", row["hidden-reason"])
	}
	require.Len(t, matchedRows, 2)
}
