// Design: docs/architecture/core-design.md -- FIB kernel administrative-distance priority
// Related: richroute.go -- routePriority
// Related: route_recovery.go -- kernelRoutePriority

package fibkernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// VALIDATES: Administrative distance overrides raw protocol metric for Linux
// RTA_PRIORITY, keeping Ze routes out of Linux's default IPv4 (0) and IPv6
// (1024) slots even when MED or IGP metric is 0 or 1024.
// PREVENTS: IPv6 BGP default routes with MED 0 colliding with metric-1024
// system defaults (GitHub issue #50).
func TestRoutePriorityUsesAdministrativeDistance(t *testing.T) {
	v6Default := netip.MustParsePrefix("::/0")
	v4Default := netip.MustParsePrefix("0.0.0.0/0")

	cases := []struct {
		name         string
		prefix       netip.Prefix
		distance     uint8
		metric       uint32
		wantPriority uint32
		wantKernel   uint32
	}{
		{"ebgp ipv6 med 0", v6Default, 20, 0, 20, 20},
		{"ebgp ipv6 med 1024", v6Default, 20, 1024, 20, 20},
		{"ebgp ipv6 med 5000", v6Default, 20, 5000, 20, 20},
		{"ebgp ipv4 med 0", v4Default, 20, 0, 20, 20},
		{"static default distance", v6Default, 10, 0, 10, 10},
		{"ospf distance beats igp cost", v4Default, 110, 10, 110, 110},
		{"isis distance beats igp cost", v6Default, 115, 20, 115, 115},
		{"ibgp distance", v6Default, 200, 0, 200, 200},
		{"no distance keeps explicit metric", v6Default, 0, 77, 77, 77},
		{"no distance no metric ipv6 defaults to 1024", v6Default, 0, 0, 0, 1024},
		{"no distance no metric ipv4 stays 0", v4Default, 0, 0, 0, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantPriority, routePriority(tc.distance, tc.metric))
			change := incomingChange{Prefix: tc.prefix, Distance: tc.distance, Metric: tc.metric}
			assert.Equal(t, tc.wantKernel, kernelRoutePriority(&change))
		})
	}
}

// VALIDATES: A BestChangeEntry carrying Distance (and Metric 0) routes through
// the rich backend so Linux receives RTA_PRIORITY=Distance, and both monitor
// reassertion and missing-route recovery match that distance priority slot.
// PREVENTS: Distance-bearing routes taking the plain addRoute path (which omits
// RTA_PRIORITY) or recovery looking for IPv6 default slot 1024.
func TestFIBKernelDistanceRoutesThroughRichBackend(t *testing.T) {
	backend := newRichMockBackend()
	fib := newFIBKernel(backend)

	v6Default := netip.MustParsePrefix("::/0")
	gateway := netip.MustParseAddr("2001:db8:253:3::1")
	entry := incomingChange{
		Action:   routeaction.Add,
		TableID:  mainTableID,
		Prefix:   v6Default,
		NextHop:  gateway,
		Protocol: "bgp",
		Distance: 20,
		Metric:   0,
	}

	fib.processEvent(makeSysribPayload([]incomingChange{entry}))

	require.Len(t, backend.richAdded, 1, "distance-bearing route must use addRichRoute")
	assert.Empty(t, backend.added, "distance-bearing route must not fall back to plain addRoute")
	assert.Equal(t, uint8(20), backend.richAdded[0].Distance)
	assert.Equal(t, uint32(0), backend.richAdded[0].Metric)

	// External removal at metric 1024 (foreign eth0/RA default) must NOT trigger
	// reassertion of Ze's metric-20 route.
	fib.handleExternalChange(routewatch.RouteEvent{
		Action:   routewatch.ActionRemove,
		Prefix:   v6Default,
		TableID:  254,
		Protocol: rtproto.FIBKernel,
		Metric:   1024,
	})
	assert.Empty(t, backend.richReplaced, "unrelated metric-1024 event must not reassert a metric-20 route")

	// External removal at metric 20 (Ze's own slot) MUST reassert the route.
	fib.handleExternalChange(routewatch.RouteEvent{
		Action:   routewatch.ActionRemove,
		Prefix:   v6Default,
		TableID:  254,
		Protocol: rtproto.FIBKernel,
		Metric:   20,
	})
	require.Len(t, backend.richReplaced, 1, "removal at metric 20 must reassert Ze's route")
	assert.Equal(t, uint8(20), backend.richReplaced[0].Distance)

	// Missing-route recovery treats a route present at metric 20 as healthy and
	// ignores a route present only at metric 1024.
	backend.richAdded = nil
	backend.zeRoutes = []installedRoute{{prefix: v6Default.String(), metric: 20, nextHop: gateway.String(), table: mainTableID}}
	fib.recoverMissingRoutes(t.Context())
	assert.Empty(t, backend.richAdded, "present metric-20 slot needs no recovery")

	backend.zeRoutes = []installedRoute{{prefix: v6Default.String(), metric: 1024, nextHop: gateway.String(), table: mainTableID}}
	fib.recoverMissingRoutes(t.Context())
	require.Len(t, backend.richAdded, 1, "metric-1024 entry must not mask a missing metric-20 route")
	assert.Equal(t, uint8(20), backend.richAdded[0].Distance)
}
