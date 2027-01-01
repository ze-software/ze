//go:build integration && linux && ze_vpp

// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- a leftover that another VPP source hides
// Related: routesource.go -- readLeftovers, sweepHiddenRoutes
// Related: rfc4724_hidden_leftover_test.go -- the same case on a fake that hides routes this way
// Related: drift_deployment_integration_linux_test.go -- the VPP container and route helpers

package fibvpp

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip"
)

const (
	vppHiddenListed  = "10.0.1.0/24"     // Ze's alone
	vppHiddenGone    = "198.51.100.0/24" // Ze's, and later connected
	vppHiddenKept    = "203.0.113.0/24"  // the same, and announced again
	vppHiddenForeign = "192.0.2.0/24"    // connected, and never sent by Ze
	vppHiddenNowhere = "10.250.0.0/24"   // in no source
)

// vppExactRoute answers the route VPP forwards exactly prefix by in table 0, and
// whether it has one.
func vppExactRoute(t *testing.T, ch api.Channel, prefix string) (ip.IPRouteV2, bool) {
	t.Helper()
	reply := &ip.IPRouteLookupV2Reply{}
	req := &ip.IPRouteLookupV2{Exact: 1, Prefix: toVPPPrefix(netip.MustParsePrefix(prefix))}
	err := ch.SendRequest(req).ReceiveReply(reply)
	if errors.Is(err, api.NO_SUCH_ENTRY) {
		return ip.IPRouteV2{}, false
	}
	require.NoError(t, err)
	return reply.Route, true
}

// TestVPPHiddenLeftoverDeployment leaves two routes of Ze under connected networks of
// a live VPP v26.06, opens the writer of the next run, sweeps, and removes the
// networks. The test sweeps by hand, because no system RIB runs here.
//
// VALIDATES: RFC 4724 Section 4.1 on a real VPP -- one walk of each table without a
// source lists every prefix with the source that forwards it, the sweep removes a
// leftover that a connected network hides, and the removal of a route Ze does not have
// changes nothing of the other source.
// PREVENTS: VPP forwarding by a route of a previous run once an address is removed.
// Red when: readLeftovers leaves the prefixes of other sources out, sweepHiddenRoutes
// sends no removal, or VPP removes more than the source of Ze. The route announced
// again is the control: VPP forwards by it once its network goes, which is what a
// leftover would do.
func TestVPPHiddenLeftoverDeployment(t *testing.T) {
	conn, vppctl := startVPPDriftContainer(t, "256M", "64M")
	ch, err := conn.NewChannel()
	require.NoError(t, err)
	t.Cleanup(ch.Close)
	command := func(line string) {
		t.Helper()
		if out := strings.TrimSpace(vppctl(strings.Fields(line)...)); out != "" {
			t.Logf("%s: %s", line, out)
		}
	}
	for _, line := range []string{
		"create packet-generator interface " + vppDriftCorePG,
		"set interface ip address " + vppDriftCorePG + " 192.0.2.1/24",
		"set interface state " + vppDriftCorePG + " up",
		"create packet-generator interface " + vppDriftSecondPG,
		"set interface state " + vppDriftSecondPG + " up",
	} {
		command(line)
	}

	previous, err := openFibVPPWriter(conn, 0, nil, nil)
	require.NoError(t, err)
	previous.processEvent(makeBatch(vppDriftVia(vppHiddenListed, vppDriftPeer, ""),
		vppDriftVia(vppHiddenGone, vppDriftPeer, ""), vppDriftVia(vppHiddenKept, vppDriftPeer, "")))
	require.Empty(t, previous.routeFailures)
	for _, prefix := range []string{vppHiddenListed, vppHiddenGone, vppHiddenKept} {
		route, found := vppExactRoute(t, ch, prefix)
		require.True(t, found, prefix)
		require.Equal(t, previous.routes.id, route.Src, prefix)
	}
	command("set interface ip address " + vppDriftSecondPG + " 198.51.100.1/24")
	command("set interface ip address " + vppDriftSecondPG + " 203.0.113.1/24")
	for _, prefix := range []string{vppHiddenGone, vppHiddenKept} {
		route, found := vppExactRoute(t, ch, prefix)
		require.True(t, found, prefix)
		require.NotEqual(t, previous.routes.id, route.Src, "%s: the connected network does not hide the route", prefix)
	}
	require.NoError(t, previous.backend.close(), "the previous run ends, and VPP runs on")

	next, err := openFibVPPWriter(conn, 0, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, next.backend.close()) })
	require.Equal(t, previous.routes.id, next.routes.id, "both runs use one source")
	t.Logf("source of Ze %d at priority %d, all priorities %v, prefixes another source can hide: %v",
		next.routes.id, next.routes.priority, next.routes.priorities, next.routes.hiddenKeys(everyTable))
	assert.Equal(t, map[ipRouteKey]struct{}{staleKey(0, vppHiddenListed): {}}, next.routes.stale)
	assert.Subset(t, next.routes.hiddenKeys(everyTable), []ipRouteKey{staleKey(0, vppHiddenGone),
		staleKey(0, vppHiddenKept), staleKey(0, vppHiddenForeign)})

	foreign, found := vppExactRoute(t, ch, vppHiddenForeign)
	require.True(t, found)
	next.processEvent(makeBatch(vppDriftVia(vppHiddenKept, vppDriftPeer, ""))) // the replay
	next.sweepStaleRoutes()
	assert.Empty(t, staleRouteDoctorFindings(next, nil))
	assert.Empty(t, next.routes.hiddenKeys(everyTable), "VPP carried every removal out")
	assert.Empty(t, next.routes.stale)

	// The writer reads a missing route as success. Log which answer VPP gives.
	for _, prefix := range []string{vppHiddenForeign, vppHiddenNowhere} {
		req := &ip.IPRouteAddDelV2{Route: ip.IPRouteV2{Prefix: toVPPPrefix(netip.MustParsePrefix(prefix)), Src: next.routes.id}}
		answer := ch.SendRequest(req).ReceiveReply(&ip.IPRouteAddDelV2Reply{})
		t.Logf("VPP answers the removal of %s, where Ze has no route, with: %v", prefix, answer)
		if answer != nil {
			assert.ErrorIs(t, answer, api.NO_SUCH_ENTRY, prefix)
		}
	}
	after, found := vppExactRoute(t, ch, vppHiddenForeign)
	require.True(t, found, "the removal took the route of the other source away")
	assert.Equal(t, foreign.Src, after.Src)
	assert.Equal(t, foreign.Paths, after.Paths)
	t.Logf("show ip fib %s:\n%s", vppHiddenForeign, vppctl("show", "ip", "fib", vppHiddenForeign))

	command("set interface ip address del " + vppDriftSecondPG + " 198.51.100.1/24")
	command("set interface ip address del " + vppDriftSecondPG + " 203.0.113.1/24")
	kept, found := vppExactRoute(t, ch, vppHiddenKept)
	require.True(t, found, "a hidden route of Ze does not come back, so this test would prove nothing")
	assert.Equal(t, next.routes.id, kept.Src)
	gone, found := vppExactRoute(t, ch, vppHiddenGone)
	assert.False(t, found, "VPP still forwards %s, by source %d", vppHiddenGone, gone.Src)
	t.Logf("show ip fib %s:\n%s", vppHiddenGone, vppctl("show", "ip", "fib", vppHiddenGone))
}
