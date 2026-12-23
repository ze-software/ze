// VALIDATES: RFC 4632 Sections 5 and 5.1: a route is its prefix and its length,
// whatever the length, and the default route is accepted like any other.
// PREVENTS: a table that takes one length for another, and a default route that
// is refused or that stands in for a longer prefix.

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// RFC requirement: RFC4632-5-1 positive -- received routes for one network address at lengths 8, 9 and 16, and one at length 27, are each selected into the Loc-RIB under their own length, each with its own MED.
// RFC requirement: RFC4632-5-1 negative -- withdrawing 10.0.0.0/9 removes that route alone: no route of another length answers for it, and the other lengths stay.
// RFC requirement: RFC4632-5.1-2 positive -- a received route for 0.0.0.0/0 is selected into the Loc-RIB as a route of its own.
func TestRFC4632EachPrefixLengthIsItsOwnRoute(t *testing.T) {
	r, loc, _ := newAggregateTestRIB(t, nil, aggTestPeer)
	routes := []string{"0.0.0.0/0", "10.0.0.0/8", "10.0.0.0/9", "10.0.0.0/16", "192.0.2.64/27"}
	for i, route := range routes {
		insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, netip.MustParsePrefix(route),
			aggTestRoute([]uint32{aggTestPeerAS}, uint32(10+i)))
	}
	requireRoute := func(i int) {
		t.Helper()
		path, found := loc.Best(family.IPv4Unicast, netip.MustParsePrefix(routes[i]))
		require.True(t, found, "%s is not in the Loc-RIB", routes[i])
		require.Equal(t, uint32(10+i), path.Metric, "%s holds the route of another length", routes[i])
	}
	for i := range routes {
		requireRoute(i)
	}

	const withdrawn = 2
	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, netip.MustParsePrefix(routes[withdrawn]))
	_, found := loc.Best(family.IPv4Unicast, netip.MustParsePrefix(routes[withdrawn]))
	require.False(t, found, "another length answers for the withdrawn %s", routes[withdrawn])
	for i := range routes {
		if i != withdrawn {
			requireRoute(i)
		}
	}
}
