// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: held.go -- sameRoute, remove
// Related: held_test.go -- added, placed
// Related: replay_test.go -- the recording bus and the route event builders

package kernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routewatch"
)

const (
	rtnUnicast   = 1 // RTN_UNICAST of linux/rtnetlink.h
	rtnBlackhole = 6 // RTN_BLACKHOLE
)

// VALIDATES: two IPv4 routes that differ only in what the kernel also compares are
// two routes: the removal of the first leaves the prefix announced, and the
// removal of the second withdraws it.
// PREVENTS: a prefix withdrawn while the kernel forwards by the other route.
func TestKernelImporterKeepsApartWhatIPv4KeepsApart(t *testing.T) {
	for name, change := range map[string]func(*routewatch.IPv4Identity){
		"type":             func(id *routewatch.IPv4Identity) { id.Type = 2 },
		"scope":            func(id *routewatch.IPv4Identity) { id.Scope = 253 },
		"preferred source": func(id *routewatch.IPv4Identity) { id.Source = netip.MustParseAddr("192.0.2.9") },
		"metrics":          func(id *routewatch.IPv4Identity) { id.Metrics = "mtu 1400" },
	} {
		t.Run(name, func(t *testing.T) {
			bus := newReplayBus()
			importer := newRouteObserver(bus)
			first := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
			second := placed(first, routewatch.PlacementLast)
			change(&second.IPv4)

			importer.handleRouteEvent(first)
			importer.handleRouteEvent(second)
			importer.handleRouteEvent(removalOf(first))
			require.Equal(t, []announcement{added(replayPrefixA, "192.0.2.1", 100)}, bus.recorded())

			importer.handleRouteEvent(removalOf(second))
			require.False(t, bus.held(replayPrefixA))
		})
	}
}

// VALIDATES: the removal of a blackhole route that is not held drops no held
// route of its metric, and owes a read.
// PREVENTS: a removal that names no next hop taken for that of another route.
func TestKernelImporterKeepsARouteOfAnotherTypeThanTheRemoved(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	route.IPv4.Type = rtnUnicast
	blackhole := removalOf(route)
	blackhole.NextHop = netip.Addr{}
	blackhole.IPv4.Type = rtnBlackhole

	importer.handleRouteEvent(route)
	importer.handleRouteEvent(blackhole)

	require.True(t, bus.held(replayPrefixA))
	require.True(t, importer.readOwedFor(networkinstance.DefaultTableID, false))
}

// VALIDATES: a route whose nexthop object became a blackhole is held once, and
// its removal withdraws the prefix.
// PREVENTS: the route held twice, because the kernel then states another type.
func TestKernelImporterFollowsANexthopObjectTurnedBlackhole(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	before := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	before.NexthopID = 7
	before.IPv4.Type = rtnUnicast
	after := placed(before, routewatch.PlacementReplaces)
	after.NextHop = netip.Addr{}
	after.IPv4.Type = rtnBlackhole

	importer.handleRouteEvent(before)
	importer.handleRouteEvent(after)
	require.False(t, importer.readOwedFor(networkinstance.DefaultTableID, false))

	importer.handleRouteEvent(removalOf(after))
	require.False(t, bus.held(replayPrefixA))
}
