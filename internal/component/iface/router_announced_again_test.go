// Design: docs/architecture/iface/management.md -- When a router is lost
// Related: instance_route.go -- settleRouter, refreshRouterRoutes
// Related: register.go -- handleRouterDiscovered, writeRemainingRouter
// Related: link_queue.go -- linkEventValue.bounced

package iface

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rtproto"
)

const announcedFirst = `{"name":"eth0","router-ip":"fe80::1"}`

// learnedAt is the default route of Ze over eth0 through gateway.
func learnedAt(gateway string, metric int) routeCall {
	return routeCall{"eth0", defaultRouteV6, gateway, metric, rtproto.Iface}
}

// newLearnedRouter gives a kernel with eth0, on which Ze learned the router fe80::1 at
// route-priority 5.
func newLearnedRouter(t *testing.T) (*fakeBackend, map[routerKey]routerEntry, routerKey) {
	t.Helper()
	fb := setupFakeBackendForTest(t)
	fb.ifaces["eth0"] = fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp}
	routers := map[routerKey]routerEntry{}
	handleRouterDiscovered(announcedFirst, routers, map[string]int{"eth0": 5}, slog.Default())
	require.Equal(t, []routeCall{learnedAt("fe80::1", 5)}, fb.routesHeld)
	return fb, routers, routerKey{ifaceName: "eth0", routerIP: "fe80::1"}
}

// TestAnnouncedAgainWritesTheMissingRoute announces a tracked router whose route is not in
// the kernel as the entry says.
//
// VALIDATES: the route is written again after the kernel deleted it with the link, after a
// write that failed, and at a new route-priority, whose old route goes.
// PREVENTS: an interface with a living router and no IPv6 default route, or one at the
// metric of the old config, until the cable is taken out.
//
// MUTATION: return for a tracked router in handleRouterDiscovered, and each part is red.
// Leave the removeRouterRoute call out of settleRouter, and the last part is.
func TestAnnouncedAgainWritesTheMissingRoute(t *testing.T) {
	t.Run("the kernel deleted it", func(t *testing.T) {
		fb, routers, key := newLearnedRouter(t)
		fb.routesHeld = nil
		handleRouterDiscovered(announcedFirst, routers, map[string]int{"eth0": 5}, slog.Default())
		assert.Equal(t, []routeCall{learnedAt("fe80::1", 5)}, fb.routesHeld)
		assert.Equal(t, routeMetricBase, routers[key].metricState)
	})

	t.Run("the last write failed", func(t *testing.T) {
		fb, routers, key := newLearnedRouter(t)
		fb.addRouteErr = errors.New("netlink error: network is down")
		handleLinkDownIPv6("eth0", routers, slog.Default())
		require.Equal(t, routeMetricUnknown, routers[key].metricState)
		require.Empty(t, fb.routesHeld)

		fb.addRouteErr = nil
		handleRouterDiscovered(announcedFirst, routers, map[string]int{"eth0": 5}, slog.Default())
		assert.Equal(t, []routeCall{learnedAt("fe80::1", 5)}, fb.routesHeld)
		assert.Equal(t, routeMetricBase, routers[key].metricState)
	})

	t.Run("route-priority changed", func(t *testing.T) {
		fb, routers, key := newLearnedRouter(t)
		handleRouterDiscovered(announcedFirst, routers, map[string]int{"eth0": 10}, slog.Default())
		assert.Equal(t, []routeCall{learnedAt("fe80::1", 10)}, fb.routesHeld)
		assert.Equal(t, 10, routers[key].metric)
	})
}

// TestCommitMovesTheLearnedRouteToItsNewPriority commits another route-priority, and the
// router is not announced.
//
// VALIDATES: the commit moves the learned default route, at the metric the link asks for.
// PREVENTS: a route-priority that takes effect only after the neighbor entry is deleted. The
// monitor announces a router once for each entry, and an entry in use stays for days.
//
// MUTATION: return at `!vrfnet.InUse()` in refreshRouterRoutes, and it is red when it runs
// alone: another test of the package can have marked the instances in use.
func TestCommitMovesTheLearnedRouteToItsNewPriority(t *testing.T) {
	cfg := mustParseIfaceJSON(t, `{"interface": {"ethernet": {"eth0": {"unit": {"0": {"route-priority": "10", "ipv6": {"accept-ra": "2"}}}}}}}`)
	for name, tc := range map[string]struct {
		down bool
		want int
	}{
		"link up":   {false, 10},
		"link down": {true, 10 + deprioritizedMetric},
	} {
		t.Run(name, func(t *testing.T) {
			fb, routers, key := newLearnedRouter(t)
			if tc.down {
				handleLinkDownIPv6("eth0", routers, slog.Default())
			}
			suppressRAForConfig(cfg, map[string]bool{"eth0": true}, routers, map[string]int{}, &testEventBus{}, slog.Default())
			assert.Equal(t, []routeCall{learnedAt("fe80::1", tc.want)}, fb.routesHeld)
			assert.Equal(t, 10, routers[key].metric)
		})
	}
}

// TestSecondRouterAnnouncedAgainLeavesTheGateway announces both routers of an interface
// again while the kernel holds the route that they share.
//
// VALIDATES: no announcement of a tracked router moves the route to another gateway.
// PREVENTS: a default route that changes its router each time an entry is made again.
//
// MUTATION: give settleRouter the address of its own router in place of gatewaysOf, and it
// is red.
func TestSecondRouterAnnouncedAgainLeavesTheGateway(t *testing.T) {
	const announcedSecond = `{"name":"eth0","router-ip":"fe80::2"}`
	fb, routers, _ := newLearnedRouter(t)
	priorities := map[string]int{"eth0": 5}
	handleRouterDiscovered(announcedSecond, routers, priorities, slog.Default())
	require.Equal(t, []routeCall{learnedAt("fe80::2", 5)}, fb.routesHeld)
	written := len(fb.routeAdds)

	handleRouterDiscovered(announcedFirst, routers, priorities, slog.Default())
	handleRouterDiscovered(announcedSecond, routers, priorities, slog.Default())
	assert.Equal(t, []routeCall{learnedAt("fe80::2", 5)}, fb.routesHeld)
	assert.Len(t, fb.routeAdds, written)
}

// TestCoalescedBounceWritesTheRouteTheKernelDeleted sets a link down and up while the worker
// is held, so that the worker sees one up event.
//
// VALIDATES: that up event writes again the route that the kernel deleted with the link,
// before any router is heard. An up event that replaced nothing reads no route.
// PREVENTS: no IPv6 default route until the next router advertisement.
//
// MUTATION: remove the settleRoutersOf call of applyLinkEvent, or the bounced line of push,
// and "down and up" is red. Drop `before.bounced ||` in push, and "down, up and up again" is.
// Settle at each up event, and the two last parts are.
func TestCoalescedBounceWritesTheRouteTheKernelDeleted(t *testing.T) {
	for name, tc := range map[string]struct {
		carrier []bool
		written bool
	}{
		"down and up":            {[]bool{false, true}, true},
		"down, up and up again":  {[]bool{false, true, true}, true},
		"up and up again":        {[]bool{true, true}, false},
		"one up, nothing waited": {[]bool{true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			fb, routers, _ := newLearnedRouter(t)
			fb.routesHeld = nil

			w := newBlockedWorker(t, "eth1")
			for _, up := range tc.carrier {
				w.queue.pushCarrier("eth0", up)
			}
			for _, event := range w.finish() {
				applyLinkEvent(event.key, event.value, map[dhcpUnitKey]dhcpEntry{}, routers, map[string]int{"eth0": 5}, slog.Default())
			}
			if tc.written {
				assert.Equal(t, []routeCall{learnedAt("fe80::1", 5)}, fb.routesHeld)
			} else {
				assert.Empty(t, fb.routesHeld, "this up event has no reason to read the route table")
			}
		})
	}
}

// newLeasedCard gives a kernel with eth0, whose DHCP lease has the gateway 192.0.2.1 and the
// route-priority 5. Ze wrote the default route, and the kernel deleted it with the link.
func newLeasedCard(t *testing.T) (*fakeBackend, map[dhcpUnitKey]dhcpEntry) {
	t.Helper()
	fb := setupFakeBackendForTest(t)
	fb.ifaces["eth0"] = fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp}
	const owner = "router-announced-again-test"
	require.NoError(t, RegisterLeasedAddresses("eth0", owner, []string{"192.0.2.2/24"}))
	t.Cleanup(func() { UnregisterLeasedAddresses(owner) })
	return fb, map[dhcpUnitKey]dhcpEntry{{ifaceName: "eth0", unit: "0"}: {
		params: dhcpParams{v4: true, routePriority: 5}, gateway: "192.0.2.1", metricState: routeMetricBase,
	}}
}

// TestCoalescedBounceWritesTheDHCPRoute sets the link of a DHCP uplink down and up while the
// worker is held, so that the worker sees one up event.
//
// VALIDATES: that up event writes the IPv4 default route of the lease again. An up event that
// replaced nothing does not.
// PREVENTS: an uplink with a lease and no IPv4 default route until the lease renews.
//
// MUTATION: remove the settleDHCPRoutesOf call of applyLinkEvent, and "down and up" is red.
func TestCoalescedBounceWritesTheDHCPRoute(t *testing.T) {
	lease := routeCall{"eth0", defaultRouteV4, "192.0.2.1", 5, rtproto.Iface}
	for name, tc := range map[string]struct {
		carrier []bool
		want    []routeCall
	}{
		"down and up":            {[]bool{false, true}, []routeCall{lease}},
		"one up, nothing waited": {[]bool{true}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			fb, active := newLeasedCard(t)
			w := newBlockedWorker(t, "eth1")
			for _, up := range tc.carrier {
				w.queue.pushCarrier("eth0", up)
			}
			for _, event := range w.finish() {
				applyLinkEvent(event.key, event.value, active, map[routerKey]routerEntry{}, map[string]int{}, slog.Default())
			}
			assert.Equal(t, tc.want, fb.routesHeld)
		})
	}
}

// uplinkConfig is eth0 with one unit that has the leaves.
func uplinkConfig(t *testing.T, leaves string) *ifaceConfig {
	t.Helper()
	return mustParseIfaceJSON(t, `{"interface": {"ethernet": {"eth0": {"unit": {"0": {`+leaves+`}}}}}}`)
}

const (
	uplinkOwned    = `"route-priority": "5", "ipv6": {"accept-ra": "2"}`
	uplinkAccept1  = `"route-priority": "5", "ipv6": {"accept-ra": "1"}`
	uplinkNoAccept = `"route-priority": "5", "ipv6": {"accept-ra": "0"}`
	uplinkNoLeaf   = `"route-priority": "5"`
	uplinkKernel   = `"ipv6": {"accept-ra": "2"}`
)

// TestUnacceptedAdvertisementWritesNoRoute announces a router on an interface that has a
// route-priority and does not accept Router Advertisements.
//
// VALIDATES: Ze writes no route and leaves the setting of the kernel alone, with accept-ra 0
// or 1 and with no accept-ra. With 1 the kernel accepts nothing once the interface forwards.
// A commit that turns accept-ra off takes the route away.
// PREVENTS: any host on the link that makes itself the IPv6 default router. The kernel marks
// it as a router although it does not accept the advertisement.
//
// MUTATION: remove the acceptsRAForwarding test of writtenRoutePriorities, and each part is red.
func TestUnacceptedAdvertisementWritesNoRoute(t *testing.T) {
	for name, leaves := range map[string]string{"accept-ra 0": uplinkNoAccept, "accept-ra 1": uplinkAccept1, "no accept-ra": uplinkNoLeaf} {
		t.Run(name, func(t *testing.T) {
			fb := setupFakeBackendForTest(t)
			routers, suppressed, priorities := map[routerKey]routerEntry{}, map[string]bool{}, map[string]int{}
			suppressRAForConfig(uplinkConfig(t, leaves), suppressed, routers, priorities, &testEventBus{}, slog.Default())
			handleRouterDiscovered(announcedFirst, routers, priorities, slog.Default())
			assert.Empty(t, fb.routeAdds)
			assert.Empty(t, suppressed)
		})
	}

	t.Run("turned off", func(t *testing.T) {
		fb, routers, _ := newLearnedRouter(t)
		suppressed, priorities := map[string]bool{"eth0": true}, map[string]int{"eth0": 5}
		suppressRAForConfig(uplinkConfig(t, uplinkNoAccept), suppressed, routers, priorities, &testEventBus{}, slog.Default())
		assert.Empty(t, fb.routesHeld)
		handleRouterDiscovered(announcedFirst, routers, priorities, slog.Default())
		assert.Empty(t, fb.routesHeld, "the next announcement")
	})
}

// TestCommitWritesTheRouteOfARouterKnownBefore gives Ze the default routes of an interface
// whose router was announced before, and does not announce it again.
//
// VALIDATES: the commit writes the route, when it adds route-priority, turns accept-ra on, or
// brings back what an earlier commit removed. Until then the link events write nothing for
// that router.
// PREVENTS: an uplink with no IPv6 default route: the commit deletes that of the kernel, and
// the monitor announces a router once for each neighbor entry.
//
// MUTATION: return in handleRouterDiscovered without the entry, and the first two parts are
// red. Delete the entries in restoreAcceptRaDefrtr, and the last is. Leave the metric test
// out of handleLinkDownIPv6 or handleLinkUpIPv6, and the check of the link events is.
func TestCommitWritesTheRouteOfARouterKnownBefore(t *testing.T) {
	for name, before := range map[string][]string{
		"route-priority added": {uplinkKernel},
		"accept-ra turned on":  {uplinkNoAccept},
		"both removed between": {uplinkOwned, uplinkKernel},
	} {
		t.Run(name, func(t *testing.T) {
			fb := setupFakeBackendForTest(t)
			fb.ifaces["eth0"] = fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp}
			routers, suppressed, priorities := map[routerKey]routerEntry{}, map[string]bool{}, map[string]int{}
			commit := func(leaves string) {
				suppressRAForConfig(uplinkConfig(t, leaves), suppressed, routers, priorities, &testEventBus{}, slog.Default())
			}
			commit(before[0])
			handleRouterDiscovered(announcedFirst, routers, priorities, slog.Default())
			for _, leaves := range before[1:] {
				commit(leaves)
			}
			written := len(fb.routeAdds)
			handleLinkDownIPv6("eth0", routers, slog.Default())
			handleLinkUpIPv6("eth0", routers, slog.Default())
			require.Len(t, fb.routeAdds, written, "a link event wrote a route that Ze does not own")
			require.Empty(t, fb.routesHeld)

			commit(uplinkOwned)
			assert.Equal(t, []routeCall{learnedAt("fe80::1", 5)}, fb.routesHeld)
		})
	}
}

// TestLostRouterLeavesTheGatewayThatIsThere loses a router of an interface whose route goes
// through another one.
//
// VALIDATES: the route stays as it is, with no write.
// PREVENTS: a default route that changes its router when some other router goes.
//
// MUTATION: call addRouterRoute in place of settleRouter in writeRemainingRouter, and it is
// red.
func TestLostRouterLeavesTheGatewayThatIsThere(t *testing.T) {
	fb, routers, _ := newLearnedRouter(t)
	priorities := map[string]int{"eth0": 5}
	for _, router := range []string{"fe80::2", "fe80::3"} {
		handleRouterDiscovered(`{"name":"eth0","router-ip":"`+router+`"}`, routers, priorities, slog.Default())
	}
	written := len(fb.routeAdds)
	handleRouterLost(announcedFirst, routers, slog.Default())
	assert.Equal(t, []routeCall{learnedAt("fe80::3", 5)}, fb.routesHeld)
	assert.Len(t, fb.routeAdds, written)
}

// TestLinkUpThatWritesNoRouteIsReported fails the write of an ordinary up event.
//
// VALIDATES: the failure is reported, as the one of an up event that replaced a down is.
// PREVENTS: an uplink that is up with no IPv6 default route, and only a debug line about it.
//
// MUTATION: remove the reportRouteUnlessGone call of handleLinkUpIPv6, and it is red.
func TestLinkUpThatWritesNoRouteIsReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	fb, routers, _ := newLearnedRouter(t)
	handleLinkDownIPv6("eth0", routers, slog.Default())
	fb.addRouteErr = errors.New("netlink error: no route to host")
	handleLinkUpIPv6("eth0", routers, slog.Default())
	require.NotNil(t, findReportErrorByCode(codeDoctorIfaceDefaultRoute))
}

// TestRemainingRouterNotWrittenIsReported loses the router that has the route of two routers,
// and the write of the route through the other fails.
//
// VALIDATES: the failure is reported when the device is there, and not when it was deleted.
// PREVENTS: an interface with a living router and no IPv6 default route that nothing names,
// and a warning for each router of an interface that the operator deleted.
//
// MUTATION: remove the reportRouteUnlessGone call of writeRemainingRouter, and the first
// part is red. Call reportDefaultRouteFailed in its place, and the second is.
func TestRemainingRouterNotWrittenIsReported(t *testing.T) {
	for name, present := range map[string]bool{"device present": true, "device deleted": false} {
		t.Run(name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			fb, routers, _ := newLearnedRouter(t)
			const second = `{"name":"eth0","router-ip":"fe80::2"}`
			handleRouterDiscovered(second, routers, map[string]int{"eth0": 5}, slog.Default())
			require.Equal(t, []routeCall{learnedAt("fe80::2", 5)}, fb.routesHeld)
			fb.addRouteErr = errors.New("netlink error: no such device")
			if !present {
				delete(fb.ifaces, "eth0")
			}

			handleRouterLost(second, routers, slog.Default())
			issue := findReportErrorByCode(codeDoctorIfaceDefaultRoute)
			if !present {
				assert.Nil(t, issue)
				return
			}
			require.NotNil(t, issue)
			assert.Contains(t, issue.Message, "fe80::1")
		})
	}
}
