// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: follow.go -- what joins the importer to the kernel
// Related: replay_test.go -- the recording bus

//go:build linux

package kernel

import (
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	wiredGateway    = "192.0.2.2"
	wirelessGateway = "198.51.100.2"
	wiredMetric     = 100
	wirelessMetric  = 200
	// rtaNHID is RTA_NH_ID of linux/rtnetlink.h, which x/sys/unix does not name.
	rtaNHID = 30
	// nexthopObjectID is the one nexthop object a test makes.
	nexthopObjectID = 7
	// announceTimeout bounds the wait for the importer to notice a change. It
	// needs two reads, a second apart.
	announceTimeout = 20 * time.Second
)

// addUplink creates an up device that holds cidr, and returns it.
func addUplink(t *testing.T, name, cidr string) netlink.Link {
	t.Helper()
	require.NoError(t, netlink.LinkAdd(&netlink.Dummy{Name: name}))
	link, err := netlink.LinkByName(name)
	require.NoError(t, err)
	require.NoError(t, netlink.LinkSetUp(link))
	addr, err := netlink.ParseAddr(cidr)
	require.NoError(t, err)
	require.NoError(t, netlink.AddrAdd(link, addr))
	return link
}

// foreignRoute is a route to the tested prefix as a DHCP client installs it.
func foreignRoute(gateway string, metric int) *netlink.Route {
	return &netlink.Route{
		Dst: &net.IPNet{
			IP:   replayPrefixOther.Addr().AsSlice(),
			Mask: net.CIDRMask(replayPrefixOther.Bits(), 32),
		},
		Gw:       net.ParseIP(gateway),
		Priority: metric,
		Protocol: unix.RTPROT_DHCP,
	}
}

// waitForAnnouncements waits until the bus recorded want, and nothing else, for
// the prefix of its first announcement.
func waitForAnnouncements(t *testing.T, bus *replayBus, want ...announcement) {
	t.Helper()
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var got []announcement
		for _, a := range bus.recorded() {
			if a.prefix == want[0].prefix {
				got = append(got, a)
			}
		}
		require.Equal(c, want, got)
	}, announceTimeout, 20*time.Millisecond)
}

// requireFallback runs the importer in a network namespace that holds the tested
// prefix through eth0 at metric 100, which addWired installs, and through wlan0 at
// metric 200. It then runs drop, for which Linux drops the first with no route
// event, and requires the second to take over. Last, it deletes the second and
// requires the prefix to be withdrawn.
func requireFallback(t *testing.T, addWired, drop func(eth0 netlink.Link)) {
	t.Helper()
	if !userns.Enter(t) {
		return
	}
	eth0 := addUplink(t, "eth0", "192.0.2.1/24")
	addUplink(t, "wlan0", "198.51.100.1/24")
	addWired(eth0)
	require.NoError(t, netlink.RouteAdd(foreignRoute(wirelessGateway, wirelessMetric)))

	bus := newReplayBus()
	runImporter(t, bus, newRouteObserver(bus))
	wired := added(replayPrefixOther, wiredGateway, wiredMetric)
	waitForAnnouncements(t, bus, wired)

	drop(eth0)
	wireless := added(replayPrefixOther, wirelessGateway, wirelessMetric)
	waitForAnnouncements(t, bus, wired, wireless)

	require.NoError(t, netlink.RouteDel(foreignRoute(wirelessGateway, wirelessMetric)))
	withdrawn := wireless
	withdrawn.action = redistevents.ActionRemove
	waitForAnnouncements(t, bus, wired, wireless, withdrawn)
}

func addWiredRoute(t *testing.T) func(netlink.Link) {
	return func(netlink.Link) {
		require.NoError(t, netlink.RouteAdd(foreignRoute(wiredGateway, wiredMetric)))
	}
}

// VALIDATES: on a real kernel, a route present before the importer started is
// announced, the route of the higher metric takes over when the link of the first
// goes down, and the prefix is withdrawn when the last route goes.
// PREVENTS: the gateway of a dead link announced for ever: Linux sends no route
// event for the routes it drops with a link.
func TestIntegration_KernelImporterFollowsALinkGoingDown(t *testing.T) {
	requireFallback(t, addWiredRoute(t), func(eth0 netlink.Link) {
		require.NoError(t, netlink.LinkSetDown(eth0))
	})
}

// VALIDATES: the same when the link is deleted.
// PREVENTS: a route through a device that no longer exists staying announced.
func TestIntegration_KernelImporterFollowsALinkDeleted(t *testing.T) {
	requireFallback(t, addWiredRoute(t), func(eth0 netlink.Link) {
		require.NoError(t, netlink.LinkDel(eth0))
	})
}

// VALIDATES: the same when the link stays up and loses its only address.
// PREVENTS: the route of an expired DHCP lease staying announced.
func TestIntegration_KernelImporterFollowsAnAddressRemoved(t *testing.T) {
	requireFallback(t, addWiredRoute(t), func(eth0 netlink.Link) {
		addr, err := netlink.ParseAddr("192.0.2.1/24")
		require.NoError(t, err)
		require.NoError(t, netlink.AddrDel(eth0, addr))
	})
}

// nexthopRequest sends one nexthop object request. The library has no call for
// these objects.
func nexthopRequest(t *testing.T, msgType, flags int, header unix.Nhmsg, attrs ...*nl.RtAttr) {
	t.Helper()
	// struct nhmsg: family, scope, protocol and a reserved octet, then u32 flags.
	body := []byte{header.Family, header.Scope, header.Protocol, 0, 0, 0, 0, 0}
	for _, attr := range attrs {
		body = append(body, attr.Serialize()...)
	}
	req := nl.NewNetlinkRequest(msgType, flags|unix.NLM_F_ACK)
	req.AddRawData(body)
	_, err := req.Execute(unix.NETLINK_ROUTE, 0)
	require.NoError(t, err)
}

// VALIDATES: the same when the route uses a nexthop object and that object is
// deleted, with its link up and its address in place.
// PREVENTS: a route installed by a daemon that uses `ip nexthop` staying announced.
func TestIntegration_KernelImporterFollowsANexthopObjectDeleted(t *testing.T) {
	requireFallback(t, func(eth0 netlink.Link) {
		addNexthopObjectRoute(t, eth0, replayPrefixOther, wiredGateway)
	}, func(netlink.Link) {
		deleteNexthopObject(t)
	})
}

// addNexthopObjectRoute makes a nexthop object with gateway behind link, and adds
// a route to prefix at wiredMetric that uses it.
func addNexthopObjectRoute(t *testing.T, link netlink.Link, prefix netip.Prefix, gateway string) {
	t.Helper()
	family := uint8(unix.AF_INET)
	if prefix.Addr().Is6() {
		family = unix.AF_INET6
	}
	nexthopRequest(t, unix.RTM_NEWNEXTHOP, unix.NLM_F_CREATE|unix.NLM_F_EXCL,
		unix.Nhmsg{Family: family, Protocol: unix.RTPROT_STATIC},
		nl.NewRtAttr(unix.NHA_ID, nl.Uint32Attr(nexthopObjectID)),
		nl.NewRtAttr(unix.NHA_OIF, nl.Uint32Attr(uint32(link.Attrs().Index))),
		nl.NewRtAttr(unix.NHA_GATEWAY, netip.MustParseAddr(gateway).AsSlice()))

	route := nl.NewRtMsg()
	route.Family = family
	route.Protocol = unix.RTPROT_DHCP
	route.Dst_len = uint8(prefix.Bits())
	req := nl.NewNetlinkRequest(unix.RTM_NEWROUTE, unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	req.AddData(route)
	req.AddData(nl.NewRtAttr(unix.RTA_DST, prefix.Addr().AsSlice()))
	req.AddData(nl.NewRtAttr(unix.RTA_PRIORITY, nl.Uint32Attr(wiredMetric)))
	req.AddData(nl.NewRtAttr(rtaNHID, nl.Uint32Attr(nexthopObjectID)))
	_, err := req.Execute(unix.NETLINK_ROUTE, 0)
	require.NoError(t, err)
}

func deleteNexthopObject(t *testing.T) {
	t.Helper()
	nexthopRequest(t, unix.RTM_DELNEXTHOP, 0, unix.Nhmsg{},
		nl.NewRtAttr(unix.NHA_ID, nl.Uint32Attr(nexthopObjectID)))
}

// VALIDATES: on a real kernel with net.ipv4.nexthop_compat_mode=0, an IPv6 route
// is withdrawn when its nexthop object is deleted.
// PREVENTS: that route announced for ever: with this setting the kernel sends no
// event for it.
func TestIntegration_KernelImporterFindsAHiddenIPv6Loss(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	require.NoError(t, os.WriteFile("/proc/sys/net/ipv4/nexthop_compat_mode", []byte("0"), 0o600))
	eth0 := addUplink(t, "eth0", "2001:db8::1/64")
	addNexthopObjectRoute(t, eth0, replayPrefixV6, "2001:db8::2")

	bus := newReplayBus()
	runImporter(t, bus, newRouteObserver(bus))
	// With this setting the kernel does not name the gateway either.
	only := announcement{action: redistevents.ActionAdd, prefix: replayPrefixV6, metric: wiredMetric}
	waitForAnnouncements(t, bus, only)

	deleteNexthopObject(t)
	withdrawn := only
	withdrawn.action = redistevents.ActionRemove
	waitForAnnouncements(t, bus, only, withdrawn)
}

// VALIDATES: on a real kernel, of two routes that differ only in their preferred
// source, the removal of the first leaves the prefix announced.
// METHOD: a route to another prefix is added after the removal. Events come in
// order, so its announcement says that the removal was handled.
// PREVENTS: the prefix withdrawn while the kernel forwards by the second route.
func TestIntegration_KernelImporterKeepsTheRouteOfAnotherSource(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	eth0 := addUplink(t, "eth0", "192.0.2.1/24")
	addr, err := netlink.ParseAddr("192.0.2.9/24")
	require.NoError(t, err)
	require.NoError(t, netlink.AddrAdd(eth0, addr))

	bus := newReplayBus()
	runImporter(t, bus, newRouteObserver(bus))
	first := foreignRoute(wiredGateway, wiredMetric)
	first.Src = net.ParseIP("192.0.2.1")
	second := foreignRoute(wiredGateway, wiredMetric)
	second.Src = net.ParseIP("192.0.2.9")
	require.NoError(t, netlink.RouteAdd(first))
	require.NoError(t, netlink.RouteAppend(second))
	require.NoError(t, netlink.RouteDel(first))
	marker := foreignRoute(wiredGateway, wiredMetric)
	marker.Dst = &net.IPNet{IP: replayPrefixB.Addr().AsSlice(), Mask: net.CIDRMask(replayPrefixB.Bits(), 32)}
	require.NoError(t, netlink.RouteAdd(marker))

	waitForAnnouncements(t, bus, added(replayPrefixB, wiredGateway, wiredMetric))
	waitForAnnouncements(t, bus, added(replayPrefixOther, wiredGateway, wiredMetric))
}

// VALIDATES: on a real kernel with net.ipv6.route.skip_notify_on_dev_down=1, an IPv6
// route is withdrawn when disable_ipv6 of its link becomes 1.
// PREVENTS: that route announced for ever: the kernel sends no route event and no
// link message for it, only the removal of the link's IPv6 addresses.
func TestIntegration_KernelImporterFollowsIPv6DisabledOnALink(t *testing.T) {
	if !userns.Enter(t) {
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
