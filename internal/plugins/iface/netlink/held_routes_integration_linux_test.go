// Design: docs/architecture/config/apply-ordering.md -- the routes of somebody else that go with an address
// Related: held_routes_linux.go -- the code under test

//go:build linux

package ifacenetlink

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	heldLink    = "zehold0"
	heldAddr4   = "192.0.2.10/24"
	heldAddr6   = "2001:db8::10/64"
	heldGateway = "192.0.2.1"
)

func setHeldLinkUp(t *testing.T, addresses ...string) netlink.Link {
	t.Helper()
	link, err := netlink.LinkByName(heldLink)
	require.NoError(t, err)
	require.NoError(t, netlink.LinkSetUp(link))
	for _, cidr := range addresses {
		address, err := netlink.ParseAddr(cidr)
		require.NoError(t, err)
		require.NoError(t, netlink.AddrReplace(link, address))
	}
	return link
}

// routeTexts answers the routes over the device, in the words of `ip route add`.
func routeTexts(t *testing.T, b *netlinkBackend) (texts []string, held []iface.HeldRoute) {
	t.Helper()
	routes, err := b.HoldRoutes(map[string]bool{heldLink: true})
	require.NoError(t, err)
	for i := range routes[heldLink] {
		texts = append(texts, routes[heldLink][i].Text)
	}
	return texts, routes[heldLink]
}

func requireReturned(t *testing.T, b *netlinkBackend, held []iface.HeldRoute) {
	t.Helper()
	for i, err := range b.ReturnRoutes(held) {
		require.NoError(t, err, held[i].Text)
	}
}

// VALIDATES: the routes of the operator, of both families, with a source address, a metric and
// another table, are the same again after the device went down, and after it was made again with
// another index. A second return changes nothing.
// PREVENTS: a router that a refused commit leaves without its default route.
//
// MUTATION: drop PutUint32 from messageNow, and "made again" fails. Drop one family from
// HoldRoutes, or the order by gateway, and both fail.
func TestHeldRoutesComeBack(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	b := &netlinkBackend{}
	require.NoError(t, b.CreateDummy(heldLink))
	index := setHeldLinkUp(t, heldAddr4, heldAddr6).Attrs().Index
	_, far, err := net.ParseCIDR("198.51.100.0/24")
	require.NoError(t, err)
	for _, route := range []netlink.Route{
		{LinkIndex: index, Gw: net.ParseIP(heldGateway), Src: net.ParseIP("192.0.2.10"), Priority: 50, Protocol: unix.RTPROT_STATIC},
		{LinkIndex: index, Dst: far, Gw: net.ParseIP(heldGateway), Table: 1234, Protocol: unix.RTPROT_STATIC},
		{LinkIndex: index, Gw: net.ParseIP("fe80::1"), Src: net.ParseIP("2001:db8::10"), Protocol: unix.RTPROT_STATIC},
	} {
		require.NoError(t, netlink.RouteAdd(&route))
	}
	want, held := routeTexts(t, b)
	require.Len(t, want, 3)

	link, err := netlink.LinkByName(heldLink)
	require.NoError(t, err)
	require.NoError(t, netlink.LinkSetDown(link))
	setHeldLinkUp(t, heldAddr4, heldAddr6)
	gone, _ := routeTexts(t, b)
	require.Empty(t, gone, "the kernel deletes them")
	requireReturned(t, b, held)
	got, _ := routeTexts(t, b)
	assert.ElementsMatch(t, want, got)
	requireReturned(t, b, held)
	got, _ = routeTexts(t, b)
	assert.ElementsMatch(t, want, got, "a route that is there is no error, and no second one")

	require.NoError(t, netlink.LinkDel(link))
	require.NoError(t, b.CreateDummy("zeother0"))
	require.NoError(t, b.CreateDummy(heldLink))
	require.NotEqual(t, index, setHeldLinkUp(t, heldAddr4, heldAddr6).Attrs().Index)
	requireReturned(t, b, held)
	got, _ = routeTexts(t, b)
	assert.ElementsMatch(t, want, got, "made again")
}

// VALIDATES: a route is refused with an error when its device is not there or its gateway is not
// reachable.
// PREVENTS: a route that is lost with no warning.
//
// MUTATION: answer nil for the error of messageNow or of addRouteFrom from returnRoute.
func TestAHeldRouteThatCannotComeBackIsAnError(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	b := &netlinkBackend{}
	require.NoError(t, b.CreateDummy(heldLink))
	link := setHeldLinkUp(t, heldAddr4)
	require.NoError(t, netlink.RouteAdd(&netlink.Route{LinkIndex: link.Attrs().Index, Gw: net.ParseIP(heldGateway), Protocol: unix.RTPROT_STATIC}))
	_, held := routeTexts(t, b)
	require.Len(t, held, 1)

	address, err := netlink.ParseAddr(heldAddr4)
	require.NoError(t, err)
	require.NoError(t, netlink.AddrDel(link, address))
	require.Error(t, b.ReturnRoutes(held)[0], "the gateway is not reachable")
	require.NoError(t, netlink.LinkDel(link))
	require.ErrorContains(t, b.ReturnRoutes(held)[0], heldLink)
}

// VALIDATES: an IPv6 route has its source address again, though the kernel kept the route without
// it, and though it still checks the address for a duplicate. A veth has that check and a dummy
// has none.
// PREVENTS: a router that answers from another address after a refused commit.
//
// MUTATION: drop returnSource from returnRoute, or the wait from addRouteFrom.
func TestAHeldRouteGetsItsSourceBack(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	b := &netlinkBackend{}
	attributes := netlink.NewLinkAttrs()
	attributes.Name = heldLink
	require.NoError(t, netlink.LinkAdd(&netlink.Veth{LinkAttrs: attributes, PeerName: "zepeer0"}))
	peer, err := netlink.LinkByName("zepeer0")
	require.NoError(t, err)
	require.NoError(t, netlink.LinkSetUp(peer))
	link := setHeldLinkUp(t)
	source, err := netlink.ParseAddr(heldAddr6)
	require.NoError(t, err)
	source.Flags = unix.IFA_F_NODAD // For the first time only.
	require.NoError(t, netlink.AddrAdd(link, source))
	require.NoError(t, netlink.RouteAdd(&netlink.Route{
		LinkIndex: link.Attrs().Index, Gw: net.ParseIP("fe80::1"), Src: net.ParseIP("2001:db8::10"), Protocol: unix.RTPROT_STATIC,
	}))
	want, held := routeTexts(t, b)
	require.Len(t, want, 1)
	require.Contains(t, want[0], " src 2001:db8::10")

	require.NoError(t, netlink.AddrDel(link, source))
	setHeldLinkUp(t, heldAddr6)
	requireReturned(t, b, held)
	got, _ := routeTexts(t, b)
	assert.Equal(t, want, got)
}

// VALIDATES: a route over a nexthop object that went with the device comes back over the gateway
// of the object.
// PREVENTS: a route that is lost because the kernel refuses the object and the gateway together.
//
// MUTATION: answer the first form alone from newRouteForms.
func TestAHeldRouteOverANexthopObjectComesBack(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const newNexthop = 104 // RTM_NEWNEXTHOP
	const nexthopID, nexthopDevice, nexthopGateway = 1, 5, 6
	b := &netlinkBackend{}
	require.NoError(t, b.CreateDummy(heldLink))
	link := setHeldLinkUp(t, heldAddr4)
	object := []byte{unix.AF_INET, 0, unix.RTPROT_STATIC, 0, 0, 0, 0, 0} // struct nhmsg
	object = append(object, nl.NewRtAttr(nexthopID, number(7)).Serialize()...)
	object = append(object, nl.NewRtAttr(nexthopDevice, number(uint32(link.Attrs().Index))).Serialize()...) //nolint:gosec // an interface index is positive
	object = append(object, nl.NewRtAttr(nexthopGateway, []byte{192, 0, 2, 1}).Serialize()...)
	request := nl.NewNetlinkRequest(newNexthop, unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	request.AddRawData(object)
	_, err := request.Execute(unix.NETLINK_ROUTE, 0)
	require.NoError(t, err)
	require.NoError(t, writeRoute(routeMessage(unix.RTPROT_STATIC, 0, testAttr{attrNexthopID, number(7)}), unix.NLM_F_EXCL))
	texts, held := routeTexts(t, b)
	require.Len(t, texts, 1)
	require.Contains(t, texts[0], " nhid 7")

	require.NoError(t, netlink.LinkSetDown(link)) // The object goes with it.
	setHeldLinkUp(t, heldAddr4)
	requireReturned(t, b, held)
	got, _ := routeTexts(t, b)
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "default via "+heldGateway+" dev "+heldLink)
}
