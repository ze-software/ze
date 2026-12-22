// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: follow.go -- what joins the importer to the kernel
// Related: kernel_integration_linux_test.go -- addUplink, runImporter
//
// It carries the integration tag because it writes skip_notify_on_dev_down, which
// the kernel shows only to the initial user namespace.

//go:build integration && linux

package kernel

import (
	"net"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: on a real kernel with net.ipv6.route.skip_notify_on_dev_down=1, an IPv6
// route is withdrawn when disable_ipv6 of its link becomes 1.
// PREVENTS: that route announced for ever: the kernel sends no route event and no
// link message for it, only the removal of the link's IPv6 addresses.
func TestIntegration_KernelImporterFollowsIPv6DisabledOnALink(t *testing.T) {
	if !userns.EnterAsRoot(t) {
		return
	}
	require.NoError(t, os.WriteFile("/proc/sys/net/ipv6/route/skip_notify_on_dev_down", []byte("1"), 0o600))
	eth0 := addUplink(t, "eth0", "2001:db8::1/64")
	require.NoError(t, netlink.RouteAdd(&netlink.Route{
		LinkIndex: eth0.Attrs().Index,
		Dst: &net.IPNet{
			IP:   replayPrefixV6.Addr().AsSlice(),
			Mask: net.CIDRMask(replayPrefixV6.Bits(), 128),
		},
		Gw:       net.ParseIP("2001:db8::2"),
		Priority: wiredMetric,
		Protocol: unix.RTPROT_DHCP,
	}))

	bus := newReplayBus()
	runImporter(t, bus, newRouteObserver(bus))
	only := added(replayPrefixV6, "2001:db8::2", wiredMetric)
	waitForAnnouncements(t, bus, only)

	require.NoError(t, os.WriteFile("/proc/sys/net/ipv6/conf/eth0/disable_ipv6", []byte("1"), 0o600))
	withdrawn := only
	withdrawn.action = redistevents.ActionRemove
	waitForAnnouncements(t, bus, only, withdrawn)
}
