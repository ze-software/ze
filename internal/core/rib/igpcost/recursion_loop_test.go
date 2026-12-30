// Design: docs/architecture/route-selection.md -- why a next hop does not resolve
// Related: igpcost.go, prospective.go
package igpcost

import (
	"fmt"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

// VALIDATES: an unresolved next hop says whether the routes that lead to it
// resolve each other or themselves (RFC 4271 Section 9.1.2.1).
// PREVENTS: a missing route, a discard route or a long chain being reported as a
// recursion, and a recursion being reported as a missing route.
// MUTATION: return RecursionLoop false from resolve.
func TestResolveNamesRecursionLoop(t *testing.T) {
	source := redistevents.RegisterProtocol("recursion-loop-test")
	nextHop := netip.MustParseAddr("198.51.100.1")
	type route struct {
		prefix string
		path   locrib.Path
	}
	via := func(hop string) locrib.Path {
		return locrib.Path{Source: source, NextHop: netip.MustParseAddr(hop), MetricRecursive: true}
	}

	// Nine recursive routes in a line end on a route that would resolve, so only
	// the hop limit fails this lookup and no next hop is met twice.
	longChain := []route{{"198.51.100.0/24", via("10.250.0.1")}}
	for i := range 8 {
		longChain = append(longChain, route{fmt.Sprintf("10.250.%d.0/24", i), via(fmt.Sprintf("10.250.%d.1", i+1))})
	}
	longChain = append(longChain, route{"10.250.8.0/24", locrib.Path{Source: source, Interface: "eth0", Metric: 1}})

	for _, tc := range []struct {
		name   string
		routes []route
		loop   bool
	}{
		{"self", []route{{"198.51.100.0/24", via("198.51.100.1")}}, true},
		{"mutual", []route{
			{"198.51.100.0/24", via("203.0.113.1")},
			{"203.0.113.0/24", via("198.51.100.1")},
		}, true},
		{"loop behind the first hop", []route{
			{"198.51.100.0/24", via("203.0.113.1")},
			{"203.0.113.0/24", via("192.0.2.1")},
			{"192.0.2.0/24", via("203.0.113.1")},
		}, true},
		{"no route", nil, false},
		{"discard route", []route{{"198.51.100.0/24", locrib.Path{Source: source, RouteType: routetype.Blackhole}}}, false},
		{"long chain without a repeat", longChain, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rib := locrib.NewRIB()
			for _, r := range tc.routes {
				rib.Insert(family.IPv4Unicast, netip.MustParsePrefix(r.prefix), r.path)
			}
			distance := Resolve(rib, nextHop)
			require.False(t, distance.Resolved)
			require.Equal(t, tc.loop, distance.RecursionLoop)
		})
	}
}

// VALIDATES: a route that would capture its own next hop once installed is named
// as a recursion, while the same next hop resolves before the installation.
// PREVENTS: the overlay read answering a loop with the reason of a missing route.
// MUTATION: return RecursionLoop false from resolve.
func TestResolveProspectiveNamesRecursionLoop(t *testing.T) {
	source := redistevents.RegisterProtocol("recursion-loop-test")
	nextHop := netip.MustParseAddr("198.51.100.1")
	rib := locrib.NewRIB()
	rib.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.0.0/16"), locrib.Path{Source: source, Interface: "eth0", Metric: 1})

	before := Resolve(rib, nextHop)
	require.True(t, before.Resolved)
	require.False(t, before.RecursionLoop, "a resolved next hop is never a loop")

	offered := locrib.Path{Source: source, Instance: 1, NextHop: nextHop, IsBGP: true}
	after := ResolveProspective(rib, nextHop, family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), offered)
	require.False(t, after.Resolved)
	require.True(t, after.RecursionLoop)
}

// VALIDATES: an unresolved answer says whether the lookup followed a next hop.
// PREVENTS: a caller sharing the answer between prefixes although a route further
// along the chain can change it.
func TestUnresolvedAnswerSaysWhetherItFollowedANextHop(t *testing.T) {
	source := redistevents.RegisterProtocol("unresolved-recursive-test")
	rib := locrib.NewRIB()
	rib.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"),
		locrib.Path{Source: source, NextHop: netip.MustParseAddr("203.0.113.1"), MetricRecursive: true})

	followed := Resolve(rib, netip.MustParseAddr("198.51.100.1"))
	require.False(t, followed.Resolved)
	require.True(t, followed.Recursive, "the lookup went on to 203.0.113.1")

	missing := Resolve(rib, netip.MustParseAddr("192.0.2.1"))
	require.False(t, missing.Resolved)
	require.False(t, missing.Recursive, "no route covers the address itself")
}
