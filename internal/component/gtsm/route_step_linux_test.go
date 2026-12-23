//go:build linux

// Design: docs/architecture/gtsm.md -- which routes a route step writes, and what stays after a failure
// Overview: route_linux.go -- applyHopLimitRoutes, ownRoutes and addRoute, the code under test
// Related: route_linux_test.go -- standInRoutes; earlier_run_integration_linux_test.go -- the namespace tests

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

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
)

// ownRouteThrough is the GTSM host route of a peer, as the kernel lists it.
func ownRouteThrough(p Peer, gateway net.IP) netlink.Route {
	route := hostRoute(p.Addr)
	route.LinkIndex = 2
	route.Gw = gateway
	route.Hoplimit = int(p.HopLimit)
	return route
}

// recordAdds keeps every route the code writes. A write answers what refuse
// answers for its number, from 0.
func recordAdds(refuse func(write int) error) *[]netlink.Route {
	added := &[]netlink.Route{}
	routeAdd = func(route *netlink.Route) error {
		*added = append(*added, *route)
		return refuse(len(*added) - 1)
	}
	return added
}

func acceptEveryWrite(int) error { return nil }

// TestFailedInstallPutsTheEarlierRouteBack withdraws a route that worked, then
// fails the lookup, and in the second case the write.
//
// VALIDATES: the earlier route is written again with its next hop and its hop
// limit, and the error names the peer, so the next publication tries again.
// PREVENTS: a peer that loses the hop limit 255 on its ICMP errors because the
// kernel answered one question badly.
func TestFailedInstallPutsTheEarlierRouteBack(t *testing.T) {
	peer := gtsmPeer()
	gateway := net.IPv4(192, 0, 2, 9)
	for name, test := range map[string]struct {
		resolveErr error
		refuse     func(int) error
		writes     int
	}{
		"the lookup fails": {resolveErr: unix.ENETUNREACH, refuse: acceptEveryWrite, writes: 1},
		"the write fails": {writes: 2, refuse: func(write int) error {
			if write == 0 {
				return unix.ENETUNREACH
			}
			return nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			keep := false
			standInRoutes(t, []netlink.Route{ownRouteThrough(peer, gateway)}, &keep)
			if test.resolveErr != nil {
				routeResolve = func(net.IP) ([]netlink.Route, error) { return nil, test.resolveErr }
			}
			added := recordAdds(test.refuse)

			err := applyHopLimitRoutes([]Peer{peer}, nil)
			missing, ok := errors.AsType[*routesMissingError](err)
			if !ok || !slices.Equal(missing.peers, []Peer{peer}) {
				t.Fatalf("applyHopLimitRoutes = %v, want a routesMissingError with the peer", err)
			}
			if !errors.Is(err, unix.ENETUNREACH) {
				t.Errorf("the error %v does not carry the answer of the kernel", err)
			}
			if len(*added) != test.writes {
				t.Fatalf("wrote %v, want %d writes", *added, test.writes)
			}
			back := (*added)[test.writes-1]
			if !back.Gw.Equal(gateway) || back.Hoplimit != 255 || back.LinkIndex != 2 {
				t.Errorf("the last write is %v, want the earlier route through %s", back, gateway)
			}
		})
	}
}

// TestRouteStepLeavesAnUnchangedPeerAlone adds a second peer beside one that has
// its route, then loses that route.
//
// VALIDATES: the first step writes the route of the new peer alone, and deletes
// nothing. The second one writes the route the kernel lost.
// PREVENTS: every GTSM peer going without its route for a moment each time a
// dynamic member connects.
func TestRouteStepLeavesAnUnchangedPeerAlone(t *testing.T) {
	first, second := gtsmPeer(), otherPeer()
	keep := false
	deleted := standInRoutes(t, []netlink.Route{ownRouteThrough(first, nil)}, &keep)
	added := recordAdds(acceptEveryWrite)

	if err := applyHopLimitRoutes([]Peer{first, second}, []Peer{first}); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	if len(*deleted) != 0 {
		t.Errorf("deleted %v, want nothing", *deleted)
	}
	if len(*added) != 1 || (*added)[0].Dst.IP.String() != second.Addr.String() {
		t.Fatalf("wrote %v, want the route of the new peer alone", *added)
	}

	routeList = func(int) ([]netlink.Route, error) { return nil, nil }
	*added = nil
	if err := applyHopLimitRoutes([]Peer{first}, []Peer{first}); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	if len(*added) != 1 || (*added)[0].Dst.IP.String() != first.Addr.String() {
		t.Errorf("wrote %v, want the route the kernel lost", *added)
	}
}

// TestPublicationResolvesOnlyThePeerThatFailed publishes two peers, of which the
// kernel refuses one, and publishes them again.
//
// VALIDATES: the second route step gets the peer that has its route as an earlier
// one, and the refused peer as a new one. A third publication does nothing.
// PREVENTS: a peer that keeps no route because its failure was forgotten, and one
// peer without a path making Ze write the routes of all.
func TestPublicationResolvesOnlyThePeerThatFailed(t *testing.T) {
	c := captureSeams(t)
	good, bad := gtsmPeer(), otherPeer()
	refusals := 1
	applyRoutes = func(_, previous []Peer) error {
		c.routesGone = append(c.routesGone, previous)
		if refusals > 0 {
			refusals--
			return errors.Join(&routesMissingError{peers: []Peer{bad}, cause: errKernelRefused})
		}
		return nil
	}

	if err := SetPeers([]Peer{good, bad}, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the refusal", err)
	}
	for range 2 {
		if err := SetPeers([]Peer{good, bad}, nil); err != nil {
			t.Fatalf("SetPeers: %v", err)
		}
	}
	if len(c.routesGone) != 2 {
		t.Fatalf("the route step ran %d times, want 2", len(c.routesGone))
	}
	if !slices.Equal(c.routesGone[1], []Peer{good}) {
		t.Errorf("the second route step takes %v for settled, want %v alone", c.routesGone[1], good)
	}
}

// routesOf answers the routes of the main table to addr that have the protocol.
func routesOf(t *testing.T, addr netip.Addr, protocol rtproto.Proto) []netlink.Route {
	t.Helper()
	routes, err := routesAt(hostRoute(addr).Dst)
	if err != nil {
		t.Fatalf("list the routes to %s: %v", addr, err)
	}
	return slices.DeleteFunc(routes, func(route netlink.Route) bool {
		return route.Protocol != netlink.RouteProtocol(protocol)
	})
}

// TestIPv6RouteOfAnotherOwnerStays has a static host route with the metric of a
// GTSM route in the kernel, and installs the route of the same peer.
//
// VALIDATES: the static route is still there, there is no GTSM route, and the
// error names the owner.
// PREVENTS: Ze replacing the route of another owner, because the kernel compares
// only the prefix and the metric of an IPv6 route.
func TestIPv6RouteOfAnotherOwnerStays(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	bed := newTestbed(t)
	other := hostRoute(peerV6)
	other.Protocol = netlink.RouteProtocol(rtproto.Static)
	other.LinkIndex = bed.zeIndex
	if err := netlink.RouteAdd(&other); err != nil {
		t.Fatalf("add the route of another owner: %v", err)
	}

	err := applyHopLimitRoutes([]Peer{{Addr: peerV6, Port: bgpPort, HopLimit: 255, Floor: 255}}, nil)
	if !errors.Is(err, unix.EEXIST) || !strings.Contains(err.Error(), "ze-static") {
		t.Errorf("applyHopLimitRoutes = %v, want an error that names ze-static", err)
	}
	if held := routesOf(t, peerV6, rtproto.Static); len(held) != 1 {
		t.Errorf("the static routes to %s are %v, want the one from before", peerV6, held)
	}
	if held := routesOf(t, peerV6, rtproto.GTSM); len(held) != 0 {
		t.Errorf("the GTSM routes to %s are %v, want none", peerV6, held)
	}
}

// TestRouteStepUnderAPolicyRule has a rule send the question for the peer to
// another table, which answers with its own route, and installs the peer's route
// twice, as after a failure.
//
// VALIDATES: the second step gives no error and leaves one GTSM route.
// PREVENTS: a second write that the kernel refuses because Ze asked how it
// reaches the peer, and so never saw the route it had written.
func TestRouteStepUnderAPolicyRule(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	newTestbed(t)
	peer := Peer{Addr: netip.MustParseAddr("198.51.100.7"), Port: bgpPort, HopLimit: 255, Floor: 255}
	const table = 100
	path := kernelRoute(t, "198.51.100.0/24", "192.0.2.3")
	path.Table = table
	if err := netlink.RouteAdd(path); err != nil {
		t.Fatalf("add the route of table %d: %v", table, err)
	}
	rule := netlink.NewRule()
	rule.Family = unix.AF_INET
	rule.Dst = hostRoute(peer.Addr).Dst
	rule.Table = table
	rule.Priority = 100
	if err := netlink.RuleAdd(rule); err != nil {
		t.Fatalf("add the rule: %v", err)
	}

	for step := range 2 {
		if err := applyHopLimitRoutes([]Peer{peer}, nil); err != nil {
			t.Fatalf("route step %d: %v", step+1, err)
		}
		requireGateway(t, "under a policy rule", peer.Addr, rtproto.GTSM, "192.0.2.3")
	}
	if err := applyHopLimitRoutes(nil, []Peer{peer}); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if held := routesOf(t, peer.Addr, rtproto.GTSM); len(held) != 0 {
		t.Errorf("the GTSM routes after the withdrawal are %v, want none", held)
	}
}
