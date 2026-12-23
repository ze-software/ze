//go:build linux

// Design: docs/architecture/gtsm.md -- a link-local peer and the link it is on
// Overview: link_local_linux.go -- peerKey, peerLink, onLink and resolvePeer, the code under test
// Related: route_linux_test.go -- standInRoutes; netns_linux_test.go -- the namespace and the veth pair

package gtsm

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
)

// standInLinks replaces the interfaces of the kernel. The first name has the
// index 2, and each name after it the next index. The route to a link-local
// address is then on the interface that the question names.
func standInLinks(t *testing.T, names ...string) {
	t.Helper()
	links, resolve := kernelLinks, routeResolveOn
	t.Cleanup(func() { kernelLinks, routeResolveOn = links, resolve })
	held := make([]net.Interface, 0, len(names))
	for i, name := range names {
		held = append(held, net.Interface{Index: i + 2, Name: name})
	}
	kernelLinks = func() ([]net.Interface, error) { return held, nil }
	routeResolveOn = func(_ net.IP, link int) ([]netlink.Route, error) {
		return []netlink.Route{{LinkIndex: link}}, nil
	}
}

// standInTable gives the code a routing table that keeps what is written to it.
// A delete takes the route to that address on that interface.
func standInTable(t *testing.T) *[]netlink.Route {
	t.Helper()
	keep := false
	standInRoutes(t, nil, &keep) // restores the calls replaced here
	table := &[]netlink.Route{}
	routeAdd = func(route *netlink.Route) error {
		*table = append(*table, *route)
		return nil
	}
	routeDel = func(route *netlink.Route) error {
		*table = slices.DeleteFunc(*table, func(held netlink.Route) bool {
			return held.Dst.IP.Equal(route.Dst.IP) && held.LinkIndex == route.LinkIndex
		})
		return nil
	}
	routeList = func(family int) ([]netlink.Route, error) {
		if family == unix.AF_INET {
			return nil, nil
		}
		return slices.Clone(*table), nil
	}
	return table
}

func linkLocalPeer(addr string) Peer {
	return Peer{Addr: netip.MustParseAddr(addr), Port: 179, HopLimit: 255, Floor: 255}
}

// routeLinks answers the interface of each route, in order.
func routeLinks(routes []netlink.Route) []int {
	links := make([]int, 0, len(routes))
	for i := range routes {
		links = append(links, routes[i].LinkIndex)
	}
	slices.Sort(links)
	return links
}

// TestEachLinkLocalPeerHasTheRouteOfItsOwnLink publishes two peers with one
// address on two interfaces, then removes one.
//
// VALIDATES: each peer gets a route on its own interface, and the removed peer
// loses its own route and not the one of the other.
// PREVENTS: the second peer with no route, or a route on the wrong link, because
// a route was looked up, or its peer recognized, without the interface.
func TestEachLinkLocalPeerHasTheRouteOfItsOwnLink(t *testing.T) {
	table := standInTable(t)
	standInLinks(t, "eth1", "eth2")
	first, second := linkLocalPeer("fe80::1%eth1"), linkLocalPeer("fe80::1%eth2")
	both := []Peer{first, second}

	if err := applyHopLimitRoutes(both, nil); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	if got := routeLinks(*table); !slices.Equal(got, []int{2, 3}) {
		t.Fatalf("the routes are on the interfaces %v, want one on 2 and one on 3", got)
	}
	if err := applyHopLimitRoutes([]Peer{second}, both); err != nil {
		t.Fatalf("applyHopLimitRoutes without the first peer: %v", err)
	}
	if got := routeLinks(*table); !slices.Equal(got, []int{3}) {
		t.Errorf("the routes are on the interfaces %v, want the one of the second peer, on 3", got)
	}
}

// TestRouteOfARenamedInterfaceGoesWithItsPeer writes the route of a peer on eth1,
// which has the index 2, gives the interface another name, and changes the peers.
//
// VALIDATES: the route goes with the last peer that can have it, also when another
// interface took the old name. It stays for a peer that is written with the new name
// of the interface, and for one that still has the old name.
// PREVENTS: a route that stays for good, because no interface has the name that the
// withdrawal was given, and a withdrawal that takes the route of a peer that stays.
func TestRouteOfARenamedInterfaceGoesWithItsPeer(t *testing.T) {
	old := linkLocalPeer("fe80::1%eth1")
	moved := linkLocalPeer("fe80::1%eth9")
	other := linkLocalPeer("fe80::1%eth2")
	changed := old
	changed.Floor = 253
	for _, tc := range []struct {
		name     string
		links    []string // from the index 2
		previous []Peer
		wanted   []Peer
		want     []int
	}{
		{"the peer goes", []string{"eth9", "eth2"}, []Peer{old}, nil, []int{}},
		{"the old name is on another interface", []string{"eth9", "eth1"}, []Peer{old}, nil, []int{}},
		{"the peer gets the new name", []string{"eth9", "eth2"}, []Peer{old}, []Peer{moved}, []int{2}},
		{"the peer keeps the old name", []string{"eth9", "eth2"}, []Peer{old, other}, []Peer{old}, []int{2}},
		{"the other peer stays", []string{"eth9", "eth2"}, []Peer{old, other}, []Peer{other}, []int{3}},
		{"the interface keeps its name", []string{"eth1", "eth2"}, []Peer{old, other}, []Peer{other}, []int{3}},
		{"only the floor changes", []string{"eth1", "eth2"}, []Peer{old}, []Peer{changed}, []int{2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table := standInTable(t)
			standInLinks(t, "eth1", "eth2")
			if err := applyHopLimitRoutes(tc.previous, nil); err != nil {
				t.Fatalf("applyHopLimitRoutes before the rename: %v", err)
			}
			standInLinks(t, tc.links...)
			// A peer under a name that no interface has is an error of its own.
			err := applyHopLimitRoutes(tc.wanted, tc.previous)
			if _, left := errors.AsType[*routesLeftError](err); left {
				t.Errorf("applyHopLimitRoutes = %v, want no route left", err)
			}
			if got := routeLinks(*table); !slices.Equal(got, tc.want) {
				t.Errorf("the routes are on the interfaces %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRouteOfARenamedInterfaceIsNamedWhenItStays has the kernel refuse the delete of
// the route on the interface that got another name.
//
// VALIDATES: the error names the route with the name the interface has now.
// PREVENTS: a later try, and a command of the doctor, that name an interface which
// does not exist.
func TestRouteOfARenamedInterfaceIsNamedWhenItStays(t *testing.T) {
	standInTable(t)
	standInLinks(t, "eth1")
	old := linkLocalPeer("fe80::1%eth1")
	if err := applyHopLimitRoutes([]Peer{old}, nil); err != nil {
		t.Fatalf("applyHopLimitRoutes before the rename: %v", err)
	}
	standInLinks(t, "eth9")
	routeDel = func(*netlink.Route) error { return unix.EBUSY }

	left, ok := errors.AsType[*routesLeftError](applyHopLimitRoutes(nil, []Peer{old}))
	if !ok || len(left.peers) != 1 || left.peers[0].Addr.String() != "fe80::1%eth9" {
		t.Errorf("the routes left are %+v, want fe80::1%%eth9 alone", left)
	}
}

// TestGTSMDoctorTellsTheLinkOfALinkLocalRoute has the route of one of two peers
// with one address.
//
// VALIDATES: the finding is about the peer whose own interface has no route.
// PREVENTS: a doctor that takes the route on another link for the peer's own.
func TestGTSMDoctorTellsTheLinkOfALinkLocalRoute(t *testing.T) {
	standInLinks(t, "eth1", "eth2")
	first, second := linkLocalPeer("fe80::1%eth1"), linkLocalPeer("fe80::1%eth2")
	peers := []Peer{first, second}
	publishedInThisProcess(t, peers...)
	route := installedRoute(first, 255)
	route.LinkIndex = 2
	standInKernel(t, &kernelStandIn{routes: []netlink.Route{route}, tables: FilterTables(peers, nil)})

	diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(diags) != 1 || diags[0].Path != second.Addr.String() {
		t.Errorf("diagnostics = %+v, want one for %s", diags, second.Addr)
	}
}

// TestGTSMDoctorDeletesTheRouteOfOneLink has a route the kernel did not give up,
// in a daemon that runs no BGP any more.
//
// VALIDATES: the command names the interface of the route.
// PREVENTS: a command that deletes the route to the same address on another link.
func TestGTSMDoctorDeletesTheRouteOfOneLink(t *testing.T) {
	captureSeams(t)
	routesLeft = []Peer{linkLocalPeer("fe80::1%eth1")}
	diags := unsettledDiagnostics(false)
	const want = "ip -6 route del fe80::1/128 dev eth1 table main proto 249"
	if len(diags) != 1 || diags[0].Fix != want {
		t.Errorf("diagnostics = %+v, want one with the fix %q", diags, want)
	}
}

// TestLinkLocalPeerWithoutItsInterface publishes a link-local peer that names no
// interface, and one whose interface the kernel does not have.
//
// VALIDATES: neither gets a route, and the error says what is wrong.
// PREVENTS: a route on whichever link the kernel happened to choose.
func TestLinkLocalPeerWithoutItsInterface(t *testing.T) {
	for addr, want := range map[string]string{
		"fe80::1":      "fe80::1%eth0",
		"fe80::1%eth9": "no interface eth9",
	} {
		t.Run(addr, func(t *testing.T) {
			table := standInTable(t)
			standInLinks(t, "eth1")
			err := applyHopLimitRoutes([]Peer{linkLocalPeer(addr)}, nil)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("applyHopLimitRoutes = %v, want %q in the error", err, want)
			}
			if len(*table) != 0 {
				t.Errorf("the routes are %v, want none", *table)
			}
		})
	}
}

// TestEarlierLinkLocalRouteNamesItsInterface lists the routes of an earlier run,
// one of them on an interface that went away during the read.
//
// VALIDATES: the address has the name of the interface as its zone.
// PREVENTS: a withdrawal that finds no route, because the address it was given
// names no interface, so the route of the earlier run stays for good.
func TestEarlierLinkLocalRouteNamesItsInterface(t *testing.T) {
	table := standInTable(t)
	standInLinks(t, "eth1", "eth2")
	for _, link := range []int{3, 9} {
		route := hostRoute(netip.MustParseAddr("fe80::1"))
		route.LinkIndex = link
		*table = append(*table, route)
	}
	earlier, err := listHopLimitRoutes()
	if err != nil {
		t.Fatalf("listHopLimitRoutes: %v", err)
	}
	if len(earlier) != 1 || earlier[0].Addr.String() != "fe80::1%eth2" {
		t.Errorf("listHopLimitRoutes = %v, want fe80::1%%eth2 alone", earlier)
	}
}

// TestPeerLinkPrefersAName has an interface whose name is a number.
//
// VALIDATES: a zone is a name first and an index second, as for the socket.
// PREVENTS: a route on another interface than the session of the peer.
func TestPeerLinkPrefersAName(t *testing.T) {
	standInLinks(t, "eth1", "eth2", "3") // the indexes 2, 3 and 4
	for zone, want := range map[string]int{"eth2": 3, "2": 2, "3": 4} {
		got, err := peerLink(netip.MustParseAddr("fe80::1%" + zone))
		if err != nil || got != want {
			t.Errorf("peerLink of the zone %q = %d, %v, want %d", zone, got, err, want)
		}
	}
}

// TestOccupiedRouteIsOnTheSameLink has the kernel refuse a link-local route while
// a GTSM route to the same address is on another interface.
//
// VALIDATES: the error names the owner of the route on the wanted interface.
// PREVENTS: an operator sent to a route that is in nobody's way.
func TestOccupiedRouteIsOnTheSameLink(t *testing.T) {
	previous := routesAt
	t.Cleanup(func() { routesAt = previous })
	wanted := hostRoute(netip.MustParseAddr("fe80::1"))
	wanted.LinkIndex = 3
	elsewhere, here := wanted, wanted
	elsewhere.LinkIndex = 2
	here.Protocol = netlink.RouteProtocol(rtproto.Static)
	routesAt = func(*net.IPNet) ([]netlink.Route, error) { return []netlink.Route{elsewhere, here}, nil }

	err := occupiedRouteError(&wanted, unix.EEXIST)
	if !errors.Is(err, unix.EEXIST) || !strings.Contains(err.Error(), "ze-static") {
		t.Errorf("occupiedRouteError = %v, want the static route named", err)
	}
}

// TestKernelHoldsALinkLocalRouteOnEachLink uses the real kernel, with one
// link-local address on two veth pairs.
//
// VALIDATES: the kernel takes both routes and answers for each interface with the
// hop limit 255. The withdrawal of one leaves the other, and a later process
// finds the route with its interface.
// PREVENTS: a second route that the kernel refuses with NLM_F_EXCL, a multipath
// route made of the two, and a delete that takes the route of the other link.
func TestKernelHoldsALinkLocalRouteOnEachLink(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	bed := newTestbed(t)
	if err := netlink.LinkAdd(&netlink.Veth{Name: "zegtsm2", PeerName: "zegtsm3"}); err != nil {
		t.Fatalf("create the second veth pair: %v", err)
	}
	indexes := make(map[string]int)
	for _, name := range []string{"zegtsm0", "zegtsm2", "zegtsm3"} {
		link, err := netlink.LinkByName(name)
		if err != nil {
			t.Fatalf("find %s: %v", name, err)
		}
		if err := netlink.LinkSetUp(link); err != nil {
			t.Fatalf("link up %s: %v", name, err)
		}
		indexes[name] = link.Attrs().Index
		if name != "zegtsm3" {
			// The kernel adds the link-local subnet of the interface with the address.
			bed.addAddress(link, netip.MustParseAddr("fe80::2"), 64)
		}
	}
	first, second := linkLocalPeer("fe80::1%zegtsm0"), linkLocalPeer("fe80::1%zegtsm2")
	both := []Peer{first, second}
	hopLimit := func(p Peer) int {
		t.Helper()
		routes, err := resolvePeer(p.Addr)
		if err != nil || len(routes) != 1 {
			t.Fatalf("the route to %s is %v, %v, want one", p.Addr, routes, err)
		}
		if want := indexes[p.Addr.Zone()]; routes[0].LinkIndex != want {
			t.Fatalf("the route to %s is on the interface %d, want %d", p.Addr, routes[0].LinkIndex, want)
		}
		return routes[0].Hoplimit
	}

	if err := applyHopLimitRoutes(both, nil); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	want := []int{indexes["zegtsm0"], indexes["zegtsm2"]}
	slices.Sort(want)
	if got := routeLinks(routesOf(t, netip.MustParseAddr("fe80::1"), rtproto.GTSM)); !slices.Equal(got, want) {
		t.Fatalf("the GTSM routes are on the interfaces %v, want %v", got, want)
	}
	for _, p := range both {
		if got := hopLimit(p); got != 255 {
			t.Errorf("the kernel sends to %s with the hop limit %d, want 255", p.Addr, got)
		}
	}

	if err := applyHopLimitRoutes([]Peer{first}, both); err != nil {
		t.Fatalf("applyHopLimitRoutes without the second peer: %v", err)
	}
	if got := hopLimit(first); got != 255 {
		t.Errorf("the kernel sends to %s with the hop limit %d, want 255", first.Addr, got)
	}
	if got := hopLimit(second); got == 255 {
		t.Errorf("the removed peer %s still has the hop limit 255", second.Addr)
	}
	earlier, err := listHopLimitRoutes()
	if err != nil {
		t.Fatalf("listHopLimitRoutes: %v", err)
	}
	if len(earlier) != 1 || earlier[0].Addr != first.Addr {
		t.Errorf("listHopLimitRoutes = %v, want %s alone", earlier, first.Addr)
	}
}
