//go:build linux

// Design: docs/architecture/gtsm.md -- per-peer RTAX_HOPLIMIT host routes
// Overview: route_linux.go -- applyHopLimitRoutes and listHopLimitRoutes, the code under test
//
// These tests stand in for the kernel through the kernel-call vars of route_linux.go,
// so they need no privilege.

package gtsm

import (
	"errors"
	"net"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// standInRoutes replaces the netlink calls with a table that holds held, and
// answers the addresses the code deletes. A delete fails while refuse is true.
func standInRoutes(t *testing.T, held []netlink.Route, refuse *bool) *[]string {
	t.Helper()
	add, del, resolve, list, addrs := routeAdd, routeDel, routeResolve, routeList, interfaceAddrs
	t.Cleanup(func() { routeAdd, routeDel, routeResolve, routeList, interfaceAddrs = add, del, resolve, list, addrs })
	interfaceAddrs = func() ([]netlink.Addr, error) { return nil, nil }

	deleted := &[]string{}
	routeAdd = func(*netlink.Route) error { return nil }
	routeResolve = func(net.IP) ([]netlink.Route, error) { return []netlink.Route{{LinkIndex: 2}}, nil }
	routeDel = func(route *netlink.Route) error {
		if *refuse {
			return unix.EBUSY
		}
		*deleted = append(*deleted, route.Dst.IP.String())
		return nil
	}
	routeList = func(family int) ([]netlink.Route, error) {
		var routes []netlink.Route
		for i := range held {
			if (held[i].Dst.IP.To4() != nil) == (family == unix.AF_INET) {
				routes = append(routes, held[i])
			}
		}
		return routes, nil
	}
	return deleted
}

// TestHopLimitRouteGoesWithTheHopLimit reconciles a peer that had `ttl max` and
// has only `ttl min` now.
//
// VALIDATES: its host route is withdrawn, and a peer that never had a hop limit
// causes no delete.
// PREVENTS: a route that stays because its address still names a peer.
func TestHopLimitRouteGoesWithTheHopLimit(t *testing.T) {
	refuse := false
	had := gtsmPeer()
	receiveOnly := had
	receiveOnly.HopLimit = 0
	deleted := standInRoutes(t, []netlink.Route{hostRoute(had.Addr)}, &refuse)

	if err := applyHopLimitRoutes([]Peer{receiveOnly}, []Peer{had}); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	if !slices.Equal(*deleted, []string{had.Addr.String()}) {
		t.Fatalf("deleted %v, want the route of the peer that lost its hop limit", *deleted)
	}
	if err := applyHopLimitRoutes(nil, []Peer{receiveOnly}); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	if len(*deleted) != 1 {
		t.Errorf("deleted %v, want nothing for a peer that had no hop limit", *deleted)
	}
}

// TestRefusedWithdrawalNamesTheRouteLeft refuses the delete of a removed peer's
// route.
//
// VALIDATES: the error names the peer, which is what lets SetPeers withdraw it
// at the next publication.
// PREVENTS: a failed withdrawal that nothing remembers.
func TestRefusedWithdrawalNamesTheRouteLeft(t *testing.T) {
	refuse := true
	gone := gtsmPeer()
	standInRoutes(t, []netlink.Route{hostRoute(gone.Addr)}, &refuse)

	err := applyHopLimitRoutes(nil, []Peer{gone})
	left, ok := errors.AsType[*routesLeftError](err)
	if !ok {
		t.Fatalf("applyHopLimitRoutes = %v, want a routesLeftError", err)
	}
	if !slices.Equal(left.peers, []Peer{gone}) {
		t.Errorf("routes left = %v, want %v", left.peers, gone)
	}
	if !errors.Is(err, unix.EBUSY) {
		t.Errorf("the error %v does not carry the kernel's answer", err)
	}
}

// TestListHopLimitRoutesReadsOnlyGTSMRoutes lists a kernel that holds a GTSM
// route in each family and a static route.
//
// VALIDATES: the answer holds the two GTSM routes, each with a hop limit, so
// applyHopLimitRoutes withdraws them.
// PREVENTS: a first publication that deletes a route of another owner.
func TestListHopLimitRoutesReadsOnlyGTSMRoutes(t *testing.T) {
	refuse := false
	v4, v6 := gtsmPeer(), ipv6Peer()
	other := hostRoute(otherPeer().Addr)
	other.Protocol = netlink.RouteProtocol(rtproto.Static)
	standInRoutes(t, []netlink.Route{hostRoute(v4.Addr), other, hostRoute(v6.Addr)}, &refuse)

	held, err := listHopLimitRoutes()
	if err != nil {
		t.Fatalf("listHopLimitRoutes: %v", err)
	}
	want := []Peer{{Addr: v4.Addr, HopLimit: 255}, {Addr: v6.Addr, HopLimit: 255}}
	if !slices.Equal(held, want) {
		t.Errorf("held = %v, want %v", held, want)
	}
}

// TestInstallResolvesWithoutThePeersOwnRoute installs the route of a peer whose
// GTSM route is in the kernel with an old next hop, after the path changed.
//
// VALIDATES: the own route goes before the kernel is asked for the next hop, and
// the new route has the new next hop.
// PREVENTS: the old next hop written again for ever, because the kernel answers
// the question with the route of the answer before.
func TestInstallResolvesWithoutThePeersOwnRoute(t *testing.T) {
	refuse := false
	peer := gtsmPeer()
	own := hostRoute(peer.Addr)
	deleted := standInRoutes(t, []netlink.Route{own}, &refuse)
	oldHop, newHop := net.IPv4(192, 0, 2, 9), net.IPv4(192, 0, 2, 10)
	routeResolve = func(net.IP) ([]netlink.Route, error) {
		if len(*deleted) == 0 {
			return []netlink.Route{{LinkIndex: 2, Gw: oldHop}}, nil
		}
		return []netlink.Route{{LinkIndex: 2, Gw: newHop}}, nil
	}
	var added []netlink.Route
	routeAdd = func(route *netlink.Route) error {
		added = append(added, *route)
		return nil
	}

	// No previous set: the peer is one whose last install failed, or the first of
	// this process, and both are resolved.
	if err := applyHopLimitRoutes([]Peer{peer}, nil); err != nil {
		t.Fatalf("applyHopLimitRoutes: %v", err)
	}
	if len(added) != 1 || !added[0].Gw.Equal(newHop) {
		t.Fatalf("installed %v, want one route through %s", added, newHop)
	}

	// A route the kernel keeps refuses the install: its next hop is not known.
	refuse = true
	if err := applyHopLimitRoutes([]Peer{peer}, nil); !errors.Is(err, unix.EBUSY) {
		t.Errorf("applyHopLimitRoutes = %v, want the refused withdrawal", err)
	}
	if len(added) != 1 {
		t.Errorf("installed %v, want nothing after a refused withdrawal", added[1:])
	}
}
