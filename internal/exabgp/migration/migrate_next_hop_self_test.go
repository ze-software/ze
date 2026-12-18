package migration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigrateNextHopSelfOnIPv6Neighbor migrates `next-hop self` routes of both
// address families on an IPv6 and an IPv4 neighbor.
//
// VALIDATES: an IPv4 self route of an IPv6 neighbor is written with the
// router-id, as ExaBGP 4.2, 5.0 (Neighbor.ip_self) and 6.0 (Session.ip_self)
// send it: with local-address auto (6.0), from a template, and for a VPN route
// too. Every other route keeps its next hop.
// PREVENTS: the IPv4 route never sent, because ze resolves self to the IPv6
// address of the session; and a router-id written into a route ExaBGP sends
// with its local-address.
func TestMigrateNextHopSelfOnIPv6Neighbor(t *testing.T) {
	const (
		asns     = "\tlocal-as 65001;\n\tpeer-as 65002;\n"
		routerID = "\trouter-id 1.1.1.1;\n"
		routes   = "\tstatic {\n" +
			"\t\troute 192.0.2.0/24 next-hop self;\n" +
			"\t\troute 198.51.100.0/24 next-hop 203.0.113.9;\n" +
			"\t\troute 2001:db8:1::/48 next-hop self;\n" +
			"\t}\n"
		ipv6 = "neighbor 2001:db8::1 {\n"
	)
	cases := []struct {
		name     string
		input    string
		neighbor string
		ipv4Self string // the next hop of 192.0.2.0/24
	}{
		{"IPv6 neighbor", ipv6 + asns + routerID + "\tlocal-address 2001:db8::2;\n" + routes + "}\n", "2001:db8::1", "1.1.1.1"},
		{"local-address auto", ipv6 + asns + routerID + "\tlocal-address auto;\n" + routes + "}\n", "2001:db8::1", "1.1.1.1"},
		{"from a template", "template {\n\tneighbor base {\n" + asns + routerID + routes + "\t}\n}\n" + ipv6 + "\tinherit base;\n\tlocal-address 2001:db8::2;\n}\n", "2001:db8::1", "1.1.1.1"},
		{"no router-id", ipv6 + asns + "\tlocal-address 2001:db8::2;\n" + routes + "}\n", "2001:db8::1", nextHopSelf},
		{"IPv4 neighbor", "neighbor 10.0.0.1 {\n" + asns + routerID + "\tlocal-address 10.0.0.2;\n" + routes + "}\n", "10.0.0.1", nextHopSelf},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			output, result := migrateText(t, tc.input)
			assert.Equal(t, map[string]string{
				"add 192.0.2.0/24":    tc.ipv4Self,
				"add 198.51.100.0/24": "203.0.113.9",
				"add 2001:db8:1::/48": nextHopSelf,
			}, nextHopsByRoute(t, result, tc.neighbor))
			require.NoError(t, parseZeConfig(t, output), "ze refuses the migrated config:\n%s", output)
		})
	}

	vpn := migrateResult(t, ipv6+asns+routerID+"\tlocal-address 2001:db8::2;\n"+
		"\tstatic {\n\t\troute 192.0.2.0/24 rd 65000:1 label 100 next-hop self;\n\t}\n}\n")
	nextHops := nextHopsByRoute(t, vpn, "2001:db8::1")
	require.Len(t, nextHops, 1)
	for route, nextHop := range nextHops {
		assert.Equal(t, "1.1.1.1", nextHop, route)
	}
}
