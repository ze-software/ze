// Design: docs/architecture/fib/fib-depth-4-srv6.md -- the steering a restart finds in VPP
// Related: srv6_state.go -- dumpRoutes, restore
// Related: rfc9252_srv6_encap_red_test.go -- srModelChannel, the model of VPP's SRv6 state

package fibvpp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/sr_types"
)

// TestSRv6RestoreKeepsIPv6DefaultRoute restarts a writer that steers the IPv6
// default route. VPP v26.06 answers its prefix as 0.0.0.0/0 in
// sr_steering_pol_details, and names IPv6 in the traffic type.
//
// VALIDATES: the restarted writer finds its own steering and accepts the next
// change.
// PREVENTS: "SRv6 policy has foreign steering reference 0.0.0.0/0", which
// stopped every SRv6 change after a restart of Ze.
func TestSRv6RestoreKeepsIPv6DefaultRoute(t *testing.T) {
	ch := newSRv6Model(0)
	store := newSRv6TestStore(t)
	defaultRoute := netip.MustParsePrefix("::/0")
	first := newGovppSRv6Backend(ch, 0, store, defaultTestSRv6Locators())
	require.NoError(t, first.addSRv6Steer(defaultRoute, steeredSID, 0))
	require.Len(t, ch.steers, 1)
	ch.steers[0].Prefix.Address = ip_types.Address{Af: ip_types.ADDRESS_IP4}

	restarted := newGovppSRv6Backend(ch, 0, store, defaultTestSRv6Locators())
	require.NoError(t, restarted.restore())
	require.Contains(t, restarted.routes, srv6RouteKey{prefix: defaultRoute, table: 0})
}

// TestSRv6SteeringDumpReadsFamilyFromTrafficType reads one steering entry of
// each kind.
//
// VALIDATES: the traffic type decides the family of the prefix, and an IPv6
// address in an IPv4 entry is refused.
// PREVENTS: an IPv6 prefix recorded as an IPv4 one, and a malformed entry read
// as either.
func TestSRv6SteeringDumpReadsFamilyFromTrafficType(t *testing.T) {
	cases := []struct {
		name    string
		address string
		bits    uint8
		traffic sr_types.SrSteer
		want    string
	}{
		{name: "IPv4 default", address: "0.0.0.0", traffic: sr_types.SR_STEER_API_IPV4, want: "0.0.0.0/0"},
		{name: "IPv6 default", address: "0.0.0.0", traffic: sr_types.SR_STEER_API_IPV6, want: "::/0"},
		{name: "IPv6 prefix", address: "2001:db8::", bits: 32, traffic: sr_types.SR_STEER_API_IPV6, want: "2001:db8::/32"},
		{name: "IPv6 address in an IPv4 entry", address: "2001:db8::", bits: 32, traffic: sr_types.SR_STEER_API_IPV4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ch := newSRv6Model(0)
			backend := newGovppSRv6Backend(ch, 0, newSRv6TestStore(t), defaultTestSRv6Locators())
			require.NoError(t, backend.addSRv6Steer(steeredPrefix, steeredSID, 0))
			ch.steers[0].TrafficType = tc.traffic
			ch.steers[0].Prefix = ip_types.Prefix{
				Address: ip_types.NewAddress(netip.MustParseAddr(tc.address).AsSlice()),
				Len:     tc.bits,
			}
			routes, err := backend.dumpRoutes()
			if tc.want == "" {
				require.ErrorContains(t, err, "an IPv6 address in an IPv4 entry")
				return
			}
			require.NoError(t, err)
			require.Len(t, routes, 1)
			require.Contains(t, routes, srv6RouteKey{prefix: netip.MustParsePrefix(tc.want), table: 0})
		})
	}
}
