// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: wan_lifetime_integration_linux_test.go -- ceUnit, the LAN under test
// Related: sender_linux.go -- the send loop, which passes the table of its spec on

//go:build linux

package ifacera

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/ndp"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: a LAN and its WAN in one VRF device. The first advertisement has Router
// Lifetime 0 while the table of the instance holds only the unreachable default route,
// although the main table has a default route through that same WAN. Once the table of
// the instance has one, the next advertisement has the configured Router Lifetime
// (RFC 7084 G-4).
// METHOD: the real sender against the real kernel, read on the other end of a veth.
// PREVENTS: IPv6 hosts in a network instance with no default router.
// MUTATION: a watchWAN in run that follows table 0 sends the configured Router Lifetime
// in the first advertisement.
func TestIntegration_MemberAdvertisesByTheTableOfItsInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	unit := newCEUnit(t, "zrj0", "zrj1", "zrj2")
	red := vrftest.AddDevice(t, "red", testRedTable, "")
	lan, err := netlink.LinkByName("zrj0")
	require.NoError(t, err)
	for _, member := range []netlink.Link{lan, unit.wan} {
		require.NoError(t, netlink.LinkSetMaster(member, red))
	}
	// A join takes the device down for a moment, and with it its addresses and routes.
	waitLinkLocal(t, "zrj0", 5*time.Second)

	require.NoError(t, netlink.RouteAdd(unit.defaultRoute()))
	refusing := unit.defaultRoute()
	refusing.LinkIndex, refusing.Gw, refusing.Priority = 0, nil, 4096
	refusing.Type, refusing.Table = unix.RTN_UNREACHABLE, testRedTable
	require.NoError(t, netlink.RouteAdd(refusing))

	unit.spec.Table = testRedTable
	inRed := unit.defaultRoute()
	inRed.Table = testRedTable
	unit.requireLifetimes(t, 0, ceLifetime, func() {
		require.NoError(t, netlink.RouteAdd(inRed))
	})
}

// VALIDATES: a running sender whose LAN goes to an instance with no default route sends
// Router Lifetime 0 before its next periodic advertisement (RFC 7084 G-5), with no
// restart.
// METHOD: the real sender against the real kernel. Only the table counts here, so no
// VRF device is needed.
// PREVENTS: hosts sending to a router that has no way out for them after a move.
// MUTATION: run without its watchWAN call after an update sends nothing before the
// periodic advertisement.
func TestIntegration_MoveToAnInstanceReachesTheHosts(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	unit := newCEUnit(t, "zrk0", "zrk1", "zrk2")
	require.NoError(t, netlink.RouteAdd(unit.defaultRoute()))
	sender := startSender(t, unit.spec)
	defer sender.Stop()
	first, err := unit.capture.next(10 * time.Second)
	require.NoError(t, err, "no first advertisement")
	require.Equal(t, uint16(ceLifetime), first.message.routerLifetime)

	moved := unit.spec
	moved.Table = testRedTable
	sender.Update(moved)
	second, err := unit.capture.next(time.Until(first.at.Add(ndp.MaxInitialAdvertInterval - time.Second)))
	require.NoError(t, err, "no advertisement before the periodic one")
	require.Zero(t, second.message.routerLifetime)
	unit.requirePrefix(t, second)
}
