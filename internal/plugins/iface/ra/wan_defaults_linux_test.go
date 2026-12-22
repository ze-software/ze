// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: sender_linux.go -- watchDefaultRoutes

//go:build linux

package ifacera

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/userns"
)

// watchTimeout bounds the wait for a removal, with room for a loaded machine.
const watchTimeout = 15 * time.Second

// VALIDATES: the watch of a CE unit holds a default route the kernel had before the
// watch started by the time it returns, drops the route once it is removed, and
// ends when it is told to (RFC 7084 G-4 and G-5).
// METHOD: in a network namespace of the test's own, against the real kernel.
// PREVENTS: a first advertisement with Router Lifetime 0 while the WAN has its
// default route, and a Router Lifetime above 0 once it has none.
func TestIntegration_WatchDefaultRoutesFollowsTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	h, err := netlink.NewHandle()
	require.NoError(t, err)
	defer h.Close()
	require.NoError(t, h.LinkAdd(&netlink.Dummy{Name: "wan0"}))
	wan, err := h.LinkByName("wan0")
	require.NoError(t, err)
	require.NoError(t, h.LinkSetUp(wan))
	route := &netlink.Route{
		LinkIndex: wan.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 8*net.IPv6len)},
		Gw:        net.ParseIP("fe80::1"),
		Protocol:  unix.RTPROT_RA,
		Priority:  1024,
		Table:     unix.RT_TABLE_MAIN,
	}
	require.NoError(t, h.RouteAdd(route))

	s := &Sender{spec: iface.RASenderSpec{Interface: "lan0"}, log: slogutil.DiscardLogger()}
	defaults := newWANDefaults()
	changed := make(chan struct{}, 1)
	stop := s.watchDefaultRoutes(t.Context(), defaults, changed)
	defer stop()
	require.True(t, defaults.holds(wan.Attrs().Index), "the existing default route is not held when the watch returns")

	require.NoError(t, h.RouteDel(route))
	deadline := time.After(watchTimeout)
	for defaults.holds(wan.Attrs().Index) {
		select {
		case <-changed:
		case <-deadline:
			t.Fatal("the removed default route is still held")
		}
	}
}
