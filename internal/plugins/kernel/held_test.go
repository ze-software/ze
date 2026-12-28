// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: held.go -- the routes held for a prefix and the preferred one
// Related: replay_test.go -- the recording bus and the route event builders
// Related: follow_test.go -- the reads that drop what no event tells

package kernel

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/routewatch"
)

func added(prefix netip.Prefix, nextHop string, metric uint32) announcement {
	return announcement{
		action: redistevents.ActionAdd, prefix: prefix,
		nextHop: netip.MustParseAddr(nextHop), metric: metric,
	}
}

func placed(ev routewatch.RouteEvent, placement routewatch.Placement) routewatch.RouteEvent {
	ev.Placement = placement
	return ev
}

// multipathAdd is the add the kernel sends for an IPv6 multipath route: it names
// every next hop.
func multipathAdd(prefix netip.Prefix, metric uint32, nextHops ...string) routewatch.RouteEvent {
	hops := make([]routewatch.Hop, len(nextHops))
	for i, nextHop := range nextHops {
		hops[i] = routewatch.Hop{NextHop: netip.MustParseAddr(nextHop)}
	}
	ev := placed(mainTableAdd(prefix, nextHops[0], metric), routewatch.PlacementLast)
	ev.NextHop = netip.Addr{}
	ev.Multipath = &hops
	return ev
}

// VALIDATES: with two routes for one prefix at different metrics, the lower
// metric is announced, removing it announces the other, and only the last
// removal withdraws the prefix.
// PREVENTS: a prefix withdrawn, or announced through the wrong gateway, while
// the kernel still forwards it.
func TestKernelImporterFollowsThePreferredRoute(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	low := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	high := mainTableAdd(replayPrefixA, "192.0.2.2", 200)

	importer.handleRouteEvent(high)
	importer.handleRouteEvent(low)
	importer.handleRouteEvent(removalOf(low))
	require.Equal(t, []announcement{
		added(replayPrefixA, "192.0.2.2", 200),
		added(replayPrefixA, "192.0.2.1", 100),
		added(replayPrefixA, "192.0.2.2", 200),
	}, bus.recorded())

	importer.handleRouteEvent(removalOf(high))
	require.Len(t, bus.recorded(), 4)
	require.False(t, bus.held(replayPrefixA), "no route is left")
}

// VALIDATES: the arrival, the repeat and the removal of a route the kernel does
// not prefer announce nothing.
// PREVENTS: consumers rewriting a route that did not change.
func TestKernelImporterIsSilentWhenThePreferredRouteStays(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	low := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	high := mainTableAdd(replayPrefixA, "192.0.2.2", 200)

	importer.handleRouteEvent(low)
	importer.handleRouteEvent(high)
	importer.handleRouteEvent(low)
	importer.handleRouteEvent(removalOf(high))

	require.Equal(t, []announcement{added(replayPrefixA, "192.0.2.1", 100)}, bus.recorded())
}

// VALIDATES: routes of one metric are kept apart by next hop and preferred in
// kernel order: an appended one waits, a prepended one takes over, and the
// removal of one leaves the others.
// PREVENTS: the removal of one such route withdrawing the prefix.
func TestKernelImporterKeepsRoutesOfOneMetricApart(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	first := placed(mainTableAdd(replayPrefixA, "192.0.2.1", 100), routewatch.PlacementFirst)
	appended := placed(mainTableAdd(replayPrefixA, "192.0.2.2", 100), routewatch.PlacementLast)
	prepended := placed(mainTableAdd(replayPrefixA, "192.0.2.3", 100), routewatch.PlacementFirst)

	importer.handleRouteEvent(first)
	importer.handleRouteEvent(appended)
	importer.handleRouteEvent(prepended)
	importer.handleRouteEvent(removalOf(prepended))
	importer.handleRouteEvent(removalOf(first))

	require.Equal(t, []announcement{
		added(replayPrefixA, "192.0.2.1", 100),
		added(replayPrefixA, "192.0.2.3", 100),
		added(replayPrefixA, "192.0.2.1", 100),
		added(replayPrefixA, "192.0.2.2", 100),
	}, bus.recorded())
}

// VALIDATES: a removal that fits two held routes and names neither drops none,
// and owes the read that tells which one is gone.
// PREVENTS: the wrong gateway withdrawn on a guess.
func TestKernelImporterDropsNothingOnAnUnclearRemoval(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 100))
	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.2", 100))
	require.False(t, importer.readOwedFor(networkinstance.DefaultTableID, false))

	unclear := removalOf(mainTableAdd(replayPrefixA, "192.0.2.1", 100))
	unclear.NextHop = netip.Addr{}
	importer.handleRouteEvent(unclear)

	require.Equal(t, []announcement{added(replayPrefixA, "192.0.2.1", 100)}, bus.recorded())
	require.True(t, importer.readOwedFor(networkinstance.DefaultTableID, false))
}

// VALIDATES: a route limited to a TOS is another route than the one of the same
// metric without, and is not preferred to it.
// PREVENTS: its removal withdrawing the prefix, or its gateway being announced
// for packets the kernel sends elsewhere.
func TestKernelImporterKeepsATOSRouteApart(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	marked := mainTableAdd(replayPrefixA, "192.0.2.2", 50)
	marked.TOS = 0x10

	importer.handleRouteEvent(mainTableAdd(replayPrefixA, "192.0.2.1", 50))
	importer.handleRouteEvent(marked)
	importer.handleRouteEvent(removalOf(marked))

	require.Equal(t, []announcement{added(replayPrefixA, "192.0.2.1", 50)}, bus.recorded())
}

// VALIDATES: an IPv6 route that grows into a multipath route is held once, and
// losing its next hops one at a time withdraws the prefix with the last of them.
// PREVENTS: the prefix withdrawn with the first next hop, or never withdrawn.
func TestKernelImporterFollowsAnIPv6Multipath(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	one := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	two := mainTableAdd(replayPrefixV6, "2001:db8::2", 1024)

	importer.handleRouteEvent(one)
	importer.handleRouteEvent(multipathAdd(replayPrefixV6, 1024, "2001:db8::1", "2001:db8::2"))
	importer.handleRouteEvent(removalOf(one))
	require.True(t, bus.held(replayPrefixV6), "one next hop is left")
	last := bus.recorded()
	require.Equal(t, added(replayPrefixV6, "2001:db8::2", 1024), last[len(last)-1])

	importer.handleRouteEvent(removalOf(two))
	require.False(t, bus.held(replayPrefixV6))
}

// VALIDATES: a route stated again because its nexthop object changed takes the
// new gateway, is held once, and owes no read.
// PREVENTS: the old gateway announced on, or the route held twice.
func TestKernelImporterFollowsAChangedNexthopObject(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	before := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	before.NexthopID = 7
	after := placed(mainTableAdd(replayPrefixA, "192.0.2.2", 100), routewatch.PlacementReplaces)
	after.NexthopID = 7

	importer.handleRouteEvent(before)
	importer.handleRouteEvent(after)
	require.Equal(t, []announcement{
		added(replayPrefixA, "192.0.2.1", 100),
		added(replayPrefixA, "192.0.2.2", 100),
	}, bus.recorded())
	require.False(t, importer.readOwedFor(networkinstance.DefaultTableID, false))

	importer.handleRouteEvent(removalOf(after))
	require.False(t, bus.held(replayPrefixA))
}

// VALIDATES: a read that reaches a stopped importer announces nothing.
// PREVENTS: an announcement nobody is left to withdraw.
func TestKernelStoppedImporterIgnoresARead(t *testing.T) {
	bus := newReplayBus()
	importer := newRouteObserver(bus)
	importer.beginRead(tableRead{protocol: routewatch.ProtocolAny})
	importer.withdrawAll()

	importer.listRoute(mainTableAdd(replayPrefixA, "192.0.2.1", 100))
	importer.endRead(false, nil)

	require.Empty(t, bus.recorded())
}
