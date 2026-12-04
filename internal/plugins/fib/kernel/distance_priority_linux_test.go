//go:build linux

// Design: docs/architecture/core-design.md -- Linux kernel rich route programming
// Related: nexthop_linux.go -- buildRichRoute
// Related: richroute.go -- routePriority

package fibkernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: buildRichRoute writes RichRoute.Distance into netlink.Route.Priority
// (RTA_PRIORITY) across IPv4 and IPv6 regardless of raw protocol Metric, and
// preserves Metric when Distance is zero.
// PREVENTS: BGP routes with MED 0 omitting RTA_PRIORITY and landing in Linux's
// default metric 0 (IPv4) or 1024 (IPv6) slot.
func TestBuildRichRouteUsesAdministrativeDistanceAsPriority(t *testing.T) {
	cases := []struct {
		name     string
		route    RichRoute
		wantPrio int
	}{
		{
			name: "ebgp ipv6 default with med 0",
			route: RichRoute{
				Prefix:   netip.MustParsePrefix("::/0"),
				NextHop:  netip.MustParseAddr("2001:db8:253:3::1"),
				Distance: 20,
				Metric:   0,
			},
			wantPrio: 20,
		},
		{
			name: "ebgp ipv6 default with med 1024",
			route: RichRoute{
				Prefix:   netip.MustParsePrefix("::/0"),
				NextHop:  netip.MustParseAddr("2001:db8:253:3::1"),
				Distance: 20,
				Metric:   1024,
			},
			wantPrio: 20,
		},
		{
			name: "ebgp ipv4 default with med 0",
			route: RichRoute{
				Prefix:   netip.MustParsePrefix("0.0.0.0/0"),
				NextHop:  netip.MustParseAddr("192.0.2.1"),
				Distance: 20,
				Metric:   0,
			},
			wantPrio: 20,
		},
		{
			name: "static default distance",
			route: RichRoute{
				Prefix:   netip.MustParsePrefix("2001:db8::/32"),
				NextHop:  netip.MustParseAddr("2001:db8:1::1"),
				Distance: 10,
				Metric:   0,
			},
			wantPrio: 10,
		},
		{
			name: "ospf distance over igp cost",
			route: RichRoute{
				Prefix:   netip.MustParsePrefix("198.51.100.0/24"),
				NextHop:  netip.MustParseAddr("192.0.2.2"),
				Distance: 110,
				Metric:   15,
			},
			wantPrio: 110,
		},
		{
			name: "isis distance over igp cost",
			route: RichRoute{
				Prefix:   netip.MustParsePrefix("2001:db8:10::/48"),
				NextHop:  netip.MustParseAddr("2001:db8:1::2"),
				Distance: 115,
				Metric:   30,
			},
			wantPrio: 115,
		},
		{
			name: "ibgp distance",
			route: RichRoute{
				Prefix:   netip.MustParsePrefix("::/0"),
				NextHop:  netip.MustParseAddr("2001:db8:1::3"),
				Distance: 200,
				Metric:   0,
			},
			wantPrio: 200,
		},
		{
			name: "zero distance falls back to explicit metric",
			route: RichRoute{
				Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
				NextHop: netip.MustParseAddr("192.0.2.3"),
				Metric:  77,
			},
			wantPrio: 77,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			built, err := buildRichRoute(tc.route)
			require.NoError(t, err)
			assert.Equal(t, tc.wantPrio, built.Priority)
		})
	}
}
