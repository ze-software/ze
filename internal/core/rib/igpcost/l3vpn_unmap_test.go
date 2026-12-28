// Design: docs/architecture/rib/unified-locrib.md -- RFC 4659 IPv4-mapped IPv6 next-hop distance resolution
// RFC: standards/rfc/short/rfc4659.md -- Section 3.2.1.2

package igpcost

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// VALIDATES: Resolve and ResolveProspective unmap IPv4-mapped IPv6 next-hop
// addresses (::ffff:a.b.c.d) against IPv4 transport routes in the Loc-RIB.
// PREVENTS: RFC 4659 VPN-IPv6 routes over IPv4 sessions failing next-hop
// resolution because LPM queries the IPv6 table for an IPv4 transport peer.
// MUTATION: remove addr.Unmap() normalization in resolve.
func TestResolveUnmapsIPv4MappedNextHop(t *testing.T) {
	source := redistevents.RegisterProtocol("l3vpn-unmap-test")
	mappedNH := netip.MustParseAddr("::ffff:203.0.113.1")

	emptyRIB := locrib.NewRIB()
	require.False(t, Resolve(emptyRIB, mappedNH).Resolved, "absent IPv4 transport route must stay unresolved")

	rib := locrib.NewRIB()
	rib.Insert(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.1/32"), locrib.Path{
		Source:    source,
		Interface: "eth0",
		Metric:    15,
	})

	resolved := Resolve(rib, mappedNH)
	require.True(t, resolved.Resolved, "::ffff:203.0.113.1 must resolve against IPv4 203.0.113.1/32")
	require.Equal(t, uint64(15), resolved.Cost)

	offered := locrib.Path{
		Source:   source,
		Instance: 1,
		NextHop:  mappedNH,
		IsBGP:    true,
	}
	prospective := ResolveProspective(rib, mappedNH, family.IPv6Unicast, netip.MustParsePrefix("2001:db8:99::/48"), offered)
	require.True(t, prospective.Resolved, "ResolveProspective must resolve ::ffff:203.0.113.1 against IPv4 203.0.113.1/32")
	require.Equal(t, uint64(15), prospective.Cost)
}
