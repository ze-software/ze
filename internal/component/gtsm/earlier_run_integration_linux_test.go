//go:build linux

// Design: docs/architecture/gtsm.md -- when Ze resolves the next hop of a peer, and what an earlier process left
// Overview: route_linux.go, filter_linux.go -- the kernel state these tests read back
// Related: netns_linux_test.go -- the namespace and the veth pair
//
// These tests use the real kernel. Each runs in a user namespace of its own
// (userns.Enter), as the RFC 5082 proofs of this package do.

package gtsm

import (
	"net"
	"net/netip"
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
)

// kernelRoute is a route of the main table to prefix through gateway, as
// another owner than GTSM installs it.
func kernelRoute(t *testing.T, prefix, gateway string) *netlink.Route {
	t.Helper()
	_, dst, err := net.ParseCIDR(prefix)
	if err != nil {
		t.Fatal(err)
	}
	return &netlink.Route{
		Dst:      dst,
		Gw:       net.ParseIP(gateway),
		Table:    unix.RT_TABLE_MAIN,
		Protocol: netlink.RouteProtocol(rtproto.Static),
	}
}

// hostRouteGateways answers the gateway of each host route to addr that has the
// protocol.
func hostRouteGateways(t *testing.T, addr netip.Addr, protocol rtproto.Proto) []string {
	t.Helper()
	filter := hostRoute(addr)
	filter.Protocol = netlink.RouteProtocol(protocol)
	routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4, &filter,
		netlink.RT_FILTER_DST|netlink.RT_FILTER_PROTOCOL|netlink.RT_FILTER_TABLE)
	if err != nil {
		t.Fatalf("list the host routes to %s: %v", addr, err)
	}
	gateways := make([]string, 0, len(routes))
	for i := range routes {
		gateways = append(gateways, routes[i].Gw.String())
	}
	return gateways
}

// requireGateway fails unless exactly one such host route exists, through want.
func requireGateway(t *testing.T, step string, addr netip.Addr, protocol rtproto.Proto, want string) {
	t.Helper()
	if got := hostRouteGateways(t, addr, protocol); len(got) != 1 || got[0] != want {
		t.Fatalf("%s: the host routes to %s go through %v, want one through %s", step, addr, got, want)
	}
}

// TestHostRouteFollowsThePathOfThePeer starts with only a default route, gets a
// more specific route before the peers start, and changes that route later.
//
// VALIDATES: SetFilter installs no route, SetPeers uses the more specific one,
// and keeps it when another peer joins. The peer gets the path that replaced it
// once it is removed and added. The host route of another owner stays under the
// GTSM route and after it.
// PREVENTS: a peer reached for the whole run through the default route, a
// resolution that reads back the route it replaces, and a withdrawal that takes
// the peer's own path.
func TestHostRouteFollowsThePathOfThePeer(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	newTestbed(t)
	peer := Peer{Addr: netip.MustParseAddr("198.51.100.7"), Port: bgpPort, HopLimit: 255, Floor: 255}
	second := Peer{Addr: netip.MustParseAddr("198.51.100.8"), Port: bgpPort, HopLimit: 255, Floor: 255}
	if err := netlink.RouteAdd(kernelRoute(t, "0.0.0.0/0", "192.0.2.2")); err != nil {
		t.Fatalf("add the default route: %v", err)
	}

	if err := SetFilter([]Peer{peer}, nil); err != nil {
		t.Fatalf("SetFilter: %v", err)
	}
	if got := hostRouteGateways(t, peer.Addr, rtproto.GTSM); len(got) != 0 {
		t.Fatalf("SetFilter installed host routes through %v, want none", got)
	}

	if err := netlink.RouteAdd(kernelRoute(t, "198.51.100.0/24", "192.0.2.3")); err != nil {
		t.Fatalf("add the specific route: %v", err)
	}
	if err := SetPeers([]Peer{peer}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	requireGateway(t, "the start of the peers", peer.Addr, rtproto.GTSM, "192.0.2.3")

	if err := netlink.RouteReplace(kernelRoute(t, "198.51.100.0/24", "192.0.2.4")); err != nil {
		t.Fatalf("change the specific route: %v", err)
	}
	if err := netlink.RouteAdd(kernelRoute(t, "198.51.100.8/32", "192.0.2.5")); err != nil {
		t.Fatalf("add the host route of another owner: %v", err)
	}
	if err := SetPeers([]Peer{peer, second}, nil); err != nil {
		t.Fatalf("SetPeers with a second peer: %v", err)
	}
	requireGateway(t, "while the peer is unchanged", peer.Addr, rtproto.GTSM, "192.0.2.3")
	requireGateway(t, "over a host route", second.Addr, rtproto.GTSM, "192.0.2.5")
	requireGateway(t, "over a host route", second.Addr, rtproto.Static, "192.0.2.5")

	for _, peers := range [][]Peer{{second}, {peer, second}} {
		if err := SetPeers(peers, nil); err != nil {
			t.Fatalf("SetPeers %v: %v", peers, err)
		}
	}
	requireGateway(t, "after the peer was removed and added", peer.Addr, rtproto.GTSM, "192.0.2.4")

	if err := SetPeers(nil, nil); err != nil {
		t.Fatalf("SetPeers with no peer: %v", err)
	}
	if got := hostRouteGateways(t, second.Addr, rtproto.GTSM); len(got) != 0 {
		t.Errorf("a removed peer keeps host routes through %v", got)
	}
	requireGateway(t, "after the withdrawal", second.Addr, rtproto.Static, "192.0.2.5")
}

// TestHostRouteLeavesTheDefaultRouteWhenItsInterfaceIsUp publishes a directly
// connected peer while its interface is down, so the kernel answers with the
// default route. The interface then comes up and another peer joins.
//
// VALIDATES: the peer's route goes through the default gateway first, and straight
// to its own interface after the second publication.
// PREVENTS: a directly connected peer that sends to the default gateway for the
// whole run. Its packets then arrive with a TTL below 255, so a neighbor that
// demands 255 drops them and the session never establishes.
func TestHostRouteLeavesTheDefaultRouteWhenItsInterfaceIsUp(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	bed := newTestbed(t)
	peer := Peer{Addr: netip.MustParseAddr("203.0.113.7"), Port: bgpPort, HopLimit: 255, Floor: 255}
	second := Peer{Addr: netip.MustParseAddr("203.0.113.8"), Port: bgpPort, HopLimit: 255, Floor: 255}
	if err := netlink.RouteAdd(kernelRoute(t, "0.0.0.0/0", "192.0.2.2")); err != nil {
		t.Fatalf("add the default route: %v", err)
	}
	if err := netlink.LinkAdd(&netlink.Veth{Name: "zegtsm2", PeerName: "zegtsm3"}); err != nil {
		t.Fatalf("create the second veth pair: %v", err)
	}
	near, err := netlink.LinkByName("zegtsm2")
	if err != nil {
		t.Fatalf("veth end zegtsm2: %v", err)
	}
	far, err := netlink.LinkByName("zegtsm3")
	if err != nil {
		t.Fatalf("veth end zegtsm3: %v", err)
	}
	bed.addAddress(near, netip.MustParseAddr("203.0.113.1"), 24)

	if err := SetPeers([]Peer{peer}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	requireGateway(t, "while the interface is down", peer.Addr, rtproto.GTSM, "192.0.2.2")

	for _, link := range []netlink.Link{far, near} {
		if err := netlink.LinkSetUp(link); err != nil {
			t.Fatalf("link up %s: %v", link.Attrs().Name, err)
		}
	}
	if err := SetPeers([]Peer{peer, second}, nil); err != nil {
		t.Fatalf("SetPeers with a second peer: %v", err)
	}
	var kernel ownRoutes
	routes, err := kernel.of(peer.Addr)
	if err != nil {
		t.Fatalf("list the routes of the peer: %v", err)
	}
	if len(routes) != 1 || routes[0].Gw != nil || routes[0].LinkIndex != near.Attrs().Index {
		t.Errorf("the routes of the peer are %+v, want one straight to interface %d", routes, near.Attrs().Index)
	}
}

// TestFirstEmptySetRemovesTheKernelTable puts a ze_gtsm table with a drop rule
// in the kernel, as a process that was killed leaves it, and publishes an empty
// set.
//
// VALIDATES: the kernel holds the table before the call and not after it.
// PREVENTS: rules of an earlier configuration that drop a neighbor's packets
// until an operator deletes them.
func TestFirstEmptySetRemovesTheKernelTable(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	newTestbed(t)
	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("open nftables: %v", err)
	}
	table := conn.AddTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: filterTableName})
	chain := conn.AddChain(&nftables.Chain{
		Name: "input", Table: table, Type: nftables.ChainTypeFilter,
		Hooknum: nftables.ChainHookInput, Priority: nftables.ChainPriorityFilter,
	})
	conn.AddRule(&nftables.Rule{Table: table, Chain: chain, Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictDrop}}})
	if err := conn.Flush(); err != nil {
		t.Fatalf("create the earlier table: %v", err)
	}
	if held, err := kernelFilterHeld(); err != nil || !held {
		t.Fatalf("kernelFilterHeld before the start = %v, %v; want true", held, err)
	}

	if err := SetFilter(nil, nil); err != nil {
		t.Fatalf("SetFilter: %v", err)
	}
	if held, err := kernelFilterHeld(); err != nil || held {
		t.Errorf("kernelFilterHeld after the start = %v, %v; want false", held, err)
	}
}
