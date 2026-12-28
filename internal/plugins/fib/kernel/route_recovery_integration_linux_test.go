//go:build linux

// Design: docs/architecture/core-design.md -- FIB kernel route monitoring

package fibkernel

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: When one of two uplinks of an IPv6 ECMP route is deleted and
// recreated (such as a VLAN rebuild), Linux deletes only that link's sibling
// route while leaving the other sibling intact, and recoverMissingRoutes
// detects the partial loss and restores both next hops.
// PREVENTS: Multi-interface IPv6 ECMP routes staying permanently half-capacity
// after one link flaps or is rebuilt.
func TestKernelRecoveryRestoresPartialIPv6ECMP(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()

		linkA := createRecoveryDummyLink(t, h, "ze-ecmp-a", "2001:db8:11::1/64")
		createRecoveryDummyLink(t, h, "ze-ecmp-b", "2001:db8:12::1/64")

		prefix := netip.MustParsePrefix("2001:db8:99::/64")
		_, cidr, err := net.ParseCIDR(prefix.String())
		require.NoError(t, err)

		writer := newFIBKernel(newTestBackend(h))
		writer.processEvent(makeSysribPayload([]incomingChange{{
			Action:  routeaction.Add,
			TableID: mainTableID,
			Prefix:  prefix,
			NextHop: netip.MustParseAddr("2001:db8:11::2"),
			ECMPPaths: []sysribevents.ECMPPath{{
				NextHop: netip.MustParseAddr("2001:db8:12::2"),
			}},
		}}))

		listGWs := func() []string {
			routes, listErr := h.RouteListFiltered(netlink.FAMILY_V6,
				&netlink.Route{Dst: cidr, Protocol: rtprotZE},
				netlink.RT_FILTER_DST|netlink.RT_FILTER_PROTOCOL)
			require.NoError(t, listErr)
			require.Len(t, routes, 1, "expected 1 rtprotZE IPv6 route for %s", prefix)
			require.Empty(t, routes[0].MultiPath, "IPv6 ECMP route must use RTA_NH_ID instead of RTA_MULTIPATH")
			require.Equal(t, unix.RT_TABLE_MAIN, routes[0].Table)
			require.Equal(t, 1024, routes[0].Priority)
			nhGroup := requireECMPNexthopGroup(t, prefix, mainTableID, 1024)
			gws := make([]string, 0, len(nhGroup.members))
			for _, member := range nhGroup.members {
				require.Equal(t, uint8(unix.AF_INET6), member.family)
				gws = append(gws, member.gateway.String())
			}
			slices.Sort(gws)
			return gws
		}

		require.Equal(t, []string{"2001:db8:11::2", "2001:db8:12::2"}, listGWs())

		// Deleting linkA (such as a VLAN recreate or driver reset) removes only
		// linkA's IPv6 sibling route while leaving linkB's sibling intact.
		require.NoError(t, h.LinkDel(linkA))
		require.Equal(t, []string{"2001:db8:12::2"}, listGWs())

		// Recreate linkA; recoverMissingRoutes must detect the partial ECMP
		// loss (1 of 2 siblings) and restore both next hops via replaceChange.
		createRecoveryDummyLink(t, h, "ze-ecmp-a", "2001:db8:11::1/64")

		writer.recoverMissingRoutes(t.Context())
		if _, warned, _ := report.SourceWarnings(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject); warned {
			t.Fatalf("recoverMissingRoutes raised warning: %+v", report.Warnings())
		}
		require.Equal(t, []string{"2001:db8:11::2", "2001:db8:12::2"}, listGWs())
	})
}

// VALIDATES: A plain IPv4 gateway-only route (no Interface, OnLink false,
// Metric 0, matching typical eBGP routes) flushed on link-down is restored by
// recoverMissingRoutes through the plain addRoute path.
// PREVENTS: Recovery working only for rich routes with explicit interface/metric.
func TestKernelRecoveryRestoresPlainIPv4GatewayRoute(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()

		link := createRecoveryDummyLink(t, h, "ze-plain0", "192.0.2.2/24")
		prefix := netip.MustParsePrefix("198.18.2.0/26")
		_, cidr, err := net.ParseCIDR(prefix.String())
		require.NoError(t, err)

		writer := newFIBKernel(newTestBackend(h))
		writer.processEvent(makeSysribPayload([]incomingChange{{
			Action:  routeaction.Add,
			TableID: mainTableID,
			Prefix:  prefix,
			NextHop: netip.MustParseAddr("192.0.2.11"),
		}}))

		listV4 := func() []netlink.Route {
			routes, listErr := h.RouteListFiltered(netlink.FAMILY_V4,
				&netlink.Route{Dst: cidr, Protocol: rtprotZE},
				netlink.RT_FILTER_DST|netlink.RT_FILTER_PROTOCOL)
			require.NoError(t, listErr)
			return routes
		}

		require.Len(t, listV4(), 1)
		require.NoError(t, h.LinkSetDown(link))
		require.Empty(t, listV4())

		require.NoError(t, h.LinkSetUp(link))
		writer.recoverMissingRoutes(t.Context())
		routes := listV4()
		require.Len(t, routes, 1)
		require.Equal(t, "192.0.2.11", routes[0].Gw.String())
	})
}

func createRecoveryDummyLink(t *testing.T, h *netlink.Handle, name, cidr string) netlink.Link {
	t.Helper()
	dummy := &netlink.Dummy{Name: name}
	require.NoError(t, h.LinkAdd(dummy))
	link, err := h.LinkByName(name)
	require.NoError(t, err)
	addr, err := netlink.ParseAddr(cidr)
	require.NoError(t, err)
	if addr.IP.To4() == nil {
		addr.Flags = unix.IFA_F_NODAD
	}
	require.NoError(t, h.AddrAdd(link, addr))
	require.NoError(t, h.LinkSetUp(link))
	return link
}
