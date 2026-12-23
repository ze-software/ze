// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: wan_lifetime_integration_linux_test.go -- newCEUnit, requireLifetimes
//
// It carries the integration tag because it writes skip_notify_on_dev_down, which
// the kernel shows only to the initial user namespace.

//go:build integration && linux

package ifacera

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: spec-vrf-2-route-tables AC-39, the first run with the link. The hosts
// learn that the CE is no default router when its WAN link goes down, on a kernel set
// to send no event for the routes dropped with a link.
// PREVENTS: hosts sending their packets to a router whose WAN session ended, for as
// long as the advertised Router Lifetime.
func TestIntegration_WANDefaultRouteLostWithItsLinkReachesTheHosts(t *testing.T) {
	if !userns.EnterAsRoot(t) {
		return
	}
	require.NoError(t, os.WriteFile("/proc/sys/net/ipv6/route/skip_notify_on_dev_down", []byte("1"), 0o600))
	unit := newCEUnit(t, "zri0", "zri1", "zri2")
	require.NoError(t, netlink.RouteAdd(unit.defaultRoute()))
	unit.requireLifetimes(t, ceLifetime, 0, func() {
		setLinkDown(t, unit.wan.Attrs().Name)
	})
}
