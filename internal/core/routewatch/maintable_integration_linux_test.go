// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: maintable_linux.go -- AwaitLinkChanges, and the link changes delivered
// Related: maintable_linux_test.go -- tableRecorder

//go:build linux

package routewatch

import (
	"errors"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

func onlyDHCP(protocol int) bool { return protocol == unix.RTPROT_DHCP }

// addDeviceRoutes adds count routes through link, each to a prefix of its own.
func addDeviceRoutes(t *testing.T, link netlink.Link, count int) {
	t.Helper()
	handle, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	require.NoError(t, err)
	defer handle.Close()
	for i := range count {
		require.NoError(t, handle.RouteAdd(&netlink.Route{
			LinkIndex: link.Attrs().Index,
			Dst:       &net.IPNet{IP: net.IPv4(10, byte(i>>8), byte(i), 0), Mask: net.CIDRMask(24, 32)},
			Scope:     netlink.SCOPE_LINK,
			Protocol:  unix.RTPROT_DHCP,
		}))
	}
}

// linkIsUp reads the flags of a link with an ioctl, which takes no RTNL lock. A
// netlink link request takes it on some kernels, and would then wait for the link
// change as AwaitLinkChanges does.
func linkIsUp(t *testing.T, name string) bool {
	t.Helper()
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, unix.Close(fd)) }()
	request, err := unix.NewIfreq(name)
	require.NoError(t, err)
	require.NoError(t, unix.IoctlIfreq(fd, unix.SIOCGIFFLAGS, request))
	return request.Uint16()&unix.IFF_UP != 0
}

// VALIDATES: on a real kernel, once AwaitLinkChanges returned after the message of
// a link going down, a read finds none of the routes of that link.
// METHOD: thousands of routes make the kernel take long to drop them, so a read
// that does not wait starts while they are still there. The link is seen down
// first, so the message of an earlier change is not taken for this one.
// PREVENTS: a read that finds the dead routes, with no message left to read again.
func TestIntegration_AwaitLinkChanges(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	require.NoError(t, netlink.LinkAdd(&netlink.Dummy{Name: "eth0"}))
	link, err := netlink.LinkByName("eth0")
	require.NoError(t, err)

	readAfterLinkDown := func() []RouteEvent {
		require.NoError(t, netlink.LinkSetUp(link))
		addDeviceRoutes(t, link, 4096)
		table, err := OpenMainTable(onlyDHCP)
		require.NoError(t, err)
		defer table.Close()

		down := make(chan error, 1)
		go func() { down <- netlink.LinkSetDown(link) }()
		var got tableRecorder
		for got.linkChanges == 0 || linkIsUp(t, "eth0") {
			require.NoError(t, table.Receive(5*time.Second, &got))
		}
		require.NoError(t, table.AwaitLinkChanges())
		require.NoError(t, table.ReadRoutes(false, unix.RTPROT_DHCP))
		for got.ended == 0 {
			require.NoError(t, table.Receive(5*time.Second, &got))
		}
		require.NoError(t, got.readErr)
		require.NoError(t, <-down)
		return got.listed
	}
	for range 5 {
		require.Empty(t, readAfterLinkDown())
	}
}

// VALIDATES: on a real kernel, a MainTable whose queue overflowed says so, and a
// read made on it afterwards finds every route.
// PREVENTS: lost events taken for a failure of the socket, or never told.
func TestIntegration_MainTableTellsOfLostEvents(t *testing.T) {
	const routes = 200
	if !userns.Enter(t) {
		return
	}
	lo, err := netlink.LinkByName("lo")
	require.NoError(t, err)
	table, err := OpenMainTable(onlyDHCP)
	require.NoError(t, err)
	defer table.Close()
	// The kernel raises this to its minimum, which holds a few events.
	require.NoError(t, table.sock.SetReceiveBufferSize(1, false))
	addDeviceRoutes(t, lo, routes)

	var got tableRecorder
	lost := 0
	for {
		err := table.Receive(100*time.Millisecond, &got)
		if errors.Is(err, ErrNoMessage) {
			break
		}
		if errors.Is(err, ErrEventsLost) {
			lost++
			continue
		}
		require.NoError(t, err)
	}
	require.Positive(t, lost)
	require.Less(t, len(got.changed), routes)

	require.NoError(t, table.ReadRoutes(false, ProtocolAny))
	for got.ended == 0 {
		require.NoError(t, table.Receive(5*time.Second, &got))
	}
	require.NoError(t, got.readErr)
	require.Len(t, got.listed, routes)
}

// VALIDATES: a link or nexthop change tells of IPv6 losses only while the kernel is
// set to hide them, and an IPv6 read under way may then miss a route. The loss of
// an IPv4 address never does.
// PREVENTS: an IPv6 read for every link change of an ordinary router, or none on
// one that hides its losses.
func TestIntegration_LinkChangeTellsOfHiddenIPv6Losses(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, tc := range []struct {
		compatMode string
		message    uint16
		hidden     bool
	}{
		{"1", unix.RTM_DELNEXTHOP, false},
		{"0", unix.RTM_DELNEXTHOP, true},
		{"0", unix.RTM_NEWLINK, true},
		{"0", unix.RTM_DELADDR, false},
	} {
		require.NoError(t, os.WriteFile("/proc/sys/net/ipv4/nexthop_compat_mode", []byte(tc.compatMode), 0o600))
		table := &MainTable{portID: 1, read: tableRead{active: true, ipv6: true}}
		message := syscall.NetlinkMessage{Header: syscall.NlMsghdr{Type: tc.message}}
		var got tableRecorder
		require.NoError(t, table.deliver(&message, &got))
		require.Equal(t, 1, got.linkChanges)
		require.Equal(t, tc.hidden, got.hiddenIPv6, tc)
		require.Equal(t, tc.hidden, table.read.mayMiss, tc)
	}
}
