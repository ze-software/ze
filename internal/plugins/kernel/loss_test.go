// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: follow.go -- the reads under test, and their pace
// Related: follow_test.go -- fakeKernel, following, pass
// Related: replay_test.go -- the recording bus and the route event builders

package kernel

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/routewatch"
)

func loseEvents(routewatch.TableHandler) error { return routewatch.ErrEventsLost }

// VALIDATES: with a kernel set to drop IPv6 routes with no event, a prefix whose
// only IPv6 route went with a link or a nexthop object is withdrawn.
// PREVENTS: that route announced until a restart: nothing else reads IPv6.
func TestKernelImporterFindsAHiddenIPv6Loss(t *testing.T) {
	only := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	k := &fakeKernel{hidesIPv6: true, routes: []routewatch.RouteEvent{only}}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.changeLink(only)
		pass(settled)
		require.False(t, bus.held(replayPrefixV6))
		require.Equal(t, 1, withdrawals(bus))
	})
}

// VALIDATES: with the same kernel, a link change costs no IPv6 read while no IPv6
// route is held.
// PREVENTS: a full IPv6 table read for nothing at every link change.
func TestKernelImporterReadsNoIPv6WhenItHoldsNone(t *testing.T) {
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{hidesIPv6: true, routes: []routewatch.RouteEvent{route}}
	following(t, k, func(t *testing.T, _ *replayBus) {
		before := len(k.readsMade())
		k.changeLink()
		pass(settled)
		require.Equal(t, []tableRead{{protocol: route.Protocol}}, k.readsMade()[before:])
	})
}

// VALIDATES: reads that may have passed over a route never withdraw it, however
// many of them miss it.
// PREVENTS: a live ::/0 withdrawn on a router whose IPv6 routes change all the time.
func TestKernelImporterDropsNothingOnReadsThatMayMiss(t *testing.T) {
	route := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	var churning atomic.Bool
	churning.Store(true)
	var missed atomic.Int32
	k.answer = func(n int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if n >= 2*listsNeeded && read.v6 && churning.Load() {
			missed.Add(1)
			return nil, true, nil
		}
		return routes, false, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.send(loseEvents)
		pass(time.Minute)
		require.Greater(t, missed.Load(), int32(2))
		churning.Store(false)
		pass(settled)
		require.Equal(t, []announcement{added(replayPrefixV6, "2001:db8::1", 1024)}, bus.recorded())
	})
}

// VALIDATES: a read during which events were lost does not make the second miss
// that withdraws a route.
// PREVENTS: a live route withdrawn because the removals that make a read miss
// were among the lost events.
func TestKernelImporterDropsNothingOnAReadThatLostEvents(t *testing.T) {
	route := mainTableAdd(replayPrefixV6, "2001:db8::1", 1024)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	var missed atomic.Int32
	k.answer = func(n int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if n < 2*listsNeeded || !read.v6 || missed.Load() == 2 {
			return routes, false, nil
		}
		if missed.Add(1) == 2 {
			k.send(loseEvents)
		}
		return nil, false, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.send(loseEvents)
		pass(settled)
		require.Equal(t, int32(2), missed.Load())
		require.Equal(t, []announcement{added(replayPrefixV6, "2001:db8::1", 1024)}, bus.recorded())
	})
}

// VALIDATES: while IPv6 is read again and again, an IPv4 prefix that lost its only
// route is withdrawn within two IPv4 pauses and the IPv6 reads under way.
// PREVENTS: an IPv4 withdrawal that waits for the pause a long IPv6 read earns.
func TestKernelImporterPacesEachFamilyAlone(t *testing.T) {
	const longRead = 2 * time.Second
	gone := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{
		gone, mainTableAdd(replayPrefixV6, "2001:db8::1", 1024),
	}}
	k.answer = func(_ int, read tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		if read.v6 {
			time.Sleep(longRead)
		}
		return routes, read.v6, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		pass(time.Minute)
		for range 5 {
			require.True(t, bus.held(replayPrefixA))
			k.changeLink(gone)
			pass(2 * (readPause + longRead))
			require.False(t, bus.held(replayPrefixA))

			// The next loss comes at another moment of the IPv6 pause.
			k.hold(gone)
			k.sendEvent(placed(gone, routewatch.PlacementFirst))
			pass(7 * time.Second)
		}
	})
}

// VALIDATES: the first read that begins after events were lost does not make the
// second miss that withdraws a route.
// PREVENTS: a live route withdrawn because the kernel went on dropping events, with
// no word of it, until that read ended.
func TestKernelImporterDropsNothingOnTheReadAfterALoss(t *testing.T) {
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	k.answer = func(n int, _ tableRead, routes []routewatch.RouteEvent) ([]routewatch.RouteEvent, bool, error) {
		switch n {
		case 2 * listsNeeded: // The check after the link change.
			return nil, false, nil
		case 2*listsNeeded + 1: // The first read after the loss.
			return nil, false, nil
		}
		return routes, false, nil
	}
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.changeLink()
		synctest.Wait()
		k.send(loseEvents)
		pass(settled)
		require.Greater(t, len(k.readsMade()), 2*listsNeeded+2)
		require.Equal(t, []announcement{added(replayPrefixA, "192.0.2.1", 100)}, bus.recorded())
	})
}

// VALIDATES: after lost events each family is read in full listsNeeded times, not
// counting the first read, during which more events can be lost.
// PREVENTS: a route added while the kernel still dropped events left to one read.
func TestKernelImporterDoesNotCountTheReadAfterALoss(t *testing.T) {
	k := &fakeKernel{}
	following(t, k, func(t *testing.T, _ *replayBus) {
		before := len(k.readsMade())
		k.send(loseEvents)
		pass(settled)
		made := map[bool]int{}
		for _, read := range k.readsMade()[before:] {
			require.Equal(t, routewatch.ProtocolAny, read.protocol)
			made[read.v6]++
		}
		require.Equal(t, map[bool]int{false: listsNeeded + 1, true: listsNeeded}, made)
	})
}

// VALIDATES: a read whose answer never comes is given up after readTimeout while
// other messages go on arriving, and the table opened next finds the loss.
// PREVENTS: one lost answer that ends every later read on a router whose routes or
// links change all the time.
func TestKernelImporterGivesUpAReadUnderSteadyEvents(t *testing.T) {
	route := mainTableAdd(replayPrefixA, "192.0.2.1", 100)
	k := &fakeKernel{routes: []routewatch.RouteEvent{route}}
	k.unanswered = func(n int) bool { return n == 2*listsNeeded }
	following(t, k, func(t *testing.T, bus *replayBus) {
		k.changeLink(route)
		for began := time.Now(); time.Since(began) < readTimeout+settled; {
			k.changeLink()
			pass(readPause / 2)
		}
		require.Equal(t, 2, k.opensMade())
		require.False(t, bus.held(replayPrefixA))
	})
}
