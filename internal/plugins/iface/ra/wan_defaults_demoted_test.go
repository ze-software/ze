// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: wan_defaults.go -- isDefaultIn

package ifacera

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// TestDemotedRouteIsNoWANDefault asks for the copy of a default route that the kernel keeps
// behind that of Ze.
//
// VALIDATES: it is no default route of the WAN, and the route of Ze and one of the kernel at its
// own metric are.
// PREVENTS: a Router Lifetime above 0 while Ze has no route to a router that answers.
//
// MUTATION: answer true for the default prefix in isDefaultIn, and it is red.
func TestDemotedRouteIsNoWANDefault(t *testing.T) {
	for name, tc := range map[string]struct {
		proto  rtproto.Proto
		metric uint32
		want   bool
	}{
		"the copy of the kernel":  {rtproto.RA, rtproto.DemotedRAMetric, false},
		"a route Ze left alone":   {rtproto.RA, 1024, true},
		"the route that Ze wrote": {rtproto.Iface, 5, true},
	} {
		ev := routewatch.RouteEvent{
			Prefix: netip.MustParsePrefix("::/0"), NextHop: netip.MustParseAddr("fe80::1"),
			Protocol: int(tc.proto), Metric: tc.metric, TableID: mainRouteTable, OutIfindex: testWANIfindex,
		}
		if got := isDefaultIn(ev, mainRouteTable); got != tc.want {
			t.Errorf("%s: isDefaultIn answers %v, want %v", name, got, tc.want)
		}
	}
}
