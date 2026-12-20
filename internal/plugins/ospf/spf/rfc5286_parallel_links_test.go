// VALIDATES: RFC 2328 Section 16.1.1 for parallel links to one neighbor whose
// Router-LSAs alone do not say which end belongs to which link: no covering subnet
// (Point-to-MultiPoint, RFC 2328 Section 12.4.1.4), one subnet on two links, a
// neighbor end without an address. The adjacency on the local interface decides.
// Also the RFC 5286 Section 3.5 reverse cost of each link, and loop-free alternates
// across links whose next hops differ by interface alone.
// PREVENTS: a link silently taking the address of another link, traffic kept on a
// link the neighbor withdrew, and an alternate over a costed-out link.
package spf

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const parallelDest = "192.0.2.0/24"

// NextHopFromAddress answers a numbered link from the same table as NextHopOnLink:
// its row's localID holds the interface address (see numberedAdjacency).
func (f *fakeLinkAdjacency) NextHopFromAddress(area types.AreaID, root types.RouterID, local [4]byte, id types.RouterID) (netip.Addr, string, bool) {
	return f.NextHopOnLink(area, root, binary.BigEndian.Uint32(local[:]), id)
}

func numberedAdjacency(t *testing.T, local, router, addr, iface string) unnumberedAdjacency {
	t.Helper()
	octets := testIP(t, local)
	return unnumberedAdjacency{
		key:  adjacencyKey{localID: binary.BigEndian.Uint32(octets[:]), router: testRID(t, router)},
		addr: netip.MustParseAddr(addr), name: iface,
	}
}

// hostStub is the cost 0 host route a Point-to-MultiPoint interface advertises for
// its own address (RFC 2328 Section 12.4.1.4).
func hostStub(t *testing.T, addr string) packet.RouterLink {
	t.Helper()
	return packet.RouterLink{LinkID: testLSID(t, addr), LinkData: testIP(t, "255.255.255.255"), Type: packet.RouterLinkTypeStub}
}

// twoAdjacencies is the Full adjacency with 2.2.2.2 on eth1 and on eth2.
func twoAdjacencies(t *testing.T) []unnumberedAdjacency {
	t.Helper()
	return []unnumberedAdjacency{
		numberedAdjacency(t, "10.111.0.2", "2.2.2.2", "10.111.0.3", "eth1"),
		numberedAdjacency(t, "10.112.0.2", "2.2.2.2", "10.112.0.3", "eth2"),
	}
}

// parallelRoute runs the whole computation, fast reroute on, for 1.1.1.1 with
// rootLinks toward 2.2.2.2, which answers with back and hosts 192.0.2.0/24.
func parallelRoute(t *testing.T, rootLinks, back []packet.RouterLink, adj LinkAdjacency, resolver InterfaceResolver) (RouteEntry, bool) {
	t.Helper()
	c := NewComputer(Config{
		Source: testSource(t, testArea(),
			routerLSA(t, "1.1.1.1", rootLinks...),
			routerLSA(t, "2.2.2.2", append([]packet.RouterLink{stubLink(t, "192.0.2.0", 1)}, back...)...)),
		Root:     testRID(t, "1.1.1.1"),
		Areas:    []types.AreaID{testArea()},
		Resolver: resolver,
		Strategy: NewV4Strategy(adj),
	})
	c.SetFastReroute(FastRerouteConfig{Enabled: true, NodeProtection: true})
	c.Run()
	return backupFor(c.Routes(), parallelDest)
}

// ptmpRootLinks are two Point-to-MultiPoint links of 1.1.1.1 to 2.2.2.2: host
// routes alone, so no stub link covers the neighbor's end.
func ptmpRootLinks(t *testing.T) []packet.RouterLink {
	t.Helper()
	return []packet.RouterLink{
		p2pLink(t, "2.2.2.2", "10.111.0.2", 10), hostStub(t, "10.111.0.2"),
		p2pLink(t, "2.2.2.2", "10.112.0.2", 20), hostStub(t, "10.112.0.2"),
	}
}

func wantPrimaryAndBackup(t *testing.T, r RouteEntry, primary NextHop, backupAddr, backupIface string) {
	t.Helper()
	if len(r.NextHops) != 1 {
		t.Fatalf("next hops = %+v, want one", r.NextHops)
	}
	if got := r.NextHops[0]; got != primary {
		t.Fatalf("next hop = %+v, want %+v", got, primary)
	}
	if len(r.Backups) != 1 {
		t.Fatalf("backups = %+v, want one", r.Backups)
	}
	b := r.Backups[0]
	if b.NextHop != netip.MustParseAddr(backupAddr) {
		t.Fatalf("backup = %+v, want %s", b, backupAddr)
	}
	if b.Interface != backupIface {
		t.Fatalf("backup = %+v, want it on %s", b, backupIface)
	}
	if !b.LinkProtect {
		t.Fatalf("backup = %+v, want link-protecting", b)
	}
}

// TestParallelLinksWithoutSubnetUseTheAdjacency lists the neighbor's ends with the
// dearer link first, so the first link back is the wrong answer for the primary.
func TestParallelLinksWithoutSubnetUseTheAdjacency(t *testing.T) {
	back := []packet.RouterLink{
		p2pLink(t, "1.1.1.1", "10.112.0.3", 20), hostStub(t, "10.112.0.3"),
		p2pLink(t, "1.1.1.1", "10.111.0.3", 10), hostStub(t, "10.111.0.3"),
	}
	r, ok := parallelRoute(t, ptmpRootLinks(t), back, &fakeLinkAdjacency{rows: twoAdjacencies(t)}, nil)
	if !ok {
		t.Fatal("no route through two Point-to-MultiPoint links")
	}
	primary := NextHop{Addr: netip.MustParseAddr("10.111.0.3"), Interface: "eth1", Router: testRID(t, "2.2.2.2")}
	wantPrimaryAndBackup(t, r, primary, "10.112.0.3", "eth2")

	// With no Full adjacency on either link, the first address the neighbor lists
	// keeps the route, and no link is claimed to protect it.
	for _, adj := range []LinkAdjacency{nil, &fakeLinkAdjacency{}} {
		r, ok := parallelRoute(t, ptmpRootLinks(t), back, adj, nil)
		if !ok {
			t.Fatal("route lost with no adjacency on either link, although the neighbor lists both")
		}
		wantBorrowedPrimary(t, r, "10.112.0.3")
	}
}

// wantBorrowedPrimary requires one next hop, at an address the neighbor lists and on no
// named link, and no fast-reroute alternate.
func wantBorrowedPrimary(t *testing.T, r RouteEntry, addr string) {
	t.Helper()
	want := NextHop{Addr: netip.MustParseAddr(addr), Router: testRID(t, "2.2.2.2"), Borrowed: true}
	if len(r.NextHops) != 1 || r.NextHops[0] != want {
		t.Fatalf("next hops = %+v, want %+v alone", r.NextHops, want)
	}
	if len(r.Backups) != 0 {
		t.Fatalf("backups = %+v for a next hop whose link is not known, want none", r.Backups)
	}
}

// TestParallelLinkWithoutItsAdjacencyKeepsTheRoute leaves the cheaper of two
// Point-to-MultiPoint links without an adjacency that answers, as just after it left Full,
// while this router's Router-LSA still lists the link. The link is still on the shortest
// path, so the route MUST stay, over the first end the neighbor lists that carries an
// address. The Full adjacency on the dearer link is not claimed as protection.
func TestParallelLinkWithoutItsAdjacencyKeepsTheRoute(t *testing.T) {
	cheap, dear := p2pLink(t, "1.1.1.1", "10.111.0.3", 10), p2pLink(t, "1.1.1.1", "10.112.0.3", 20)
	onlyDear := &fakeLinkAdjacency{rows: twoAdjacencies(t)[1:]}
	cases := []struct {
		name string
		back []packet.RouterLink
		adj  LinkAdjacency
		want string
	}{
		{"own end listed first", []packet.RouterLink{cheap, dear}, onlyDear, "10.111.0.3"},
		{"other end listed first", []packet.RouterLink{dear, cheap}, onlyDear, "10.112.0.3"},
		{"unnumbered end listed first", []packet.RouterLink{unnumberedLink(t, "1.1.1.1", 7), dear}, &fakeLinkAdjacency{}, "10.112.0.3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, ok := parallelRoute(t, ptmpRootLinks(t), tc.back, tc.adj, nil)
			if !ok {
				t.Fatal("route lost although the neighbor lists both links")
			}
			if r.Metric != 11 {
				t.Fatalf("metric = %d, want 11 over the cheaper link", r.Metric)
			}
			wantBorrowedPrimary(t, r, tc.want)
		})
	}
}

// TestBorrowedAddressIsNoAlternate costs out this router's third link and lists its far
// end first. The second link has no Full adjacency, so it borrows that end's address: an
// alternate there would go along the link RFC 5286 Section 3.5 bars.
func TestBorrowedAddressIsNoAlternate(t *testing.T) {
	root := append(ptmpRootLinks(t), p2pLink(t, "2.2.2.2", "10.113.0.2", 0xffff), hostStub(t, "10.113.0.2"))
	back := []packet.RouterLink{
		p2pLink(t, "1.1.1.1", "10.113.0.3", 30),
		p2pLink(t, "1.1.1.1", "10.111.0.3", 10),
		p2pLink(t, "1.1.1.1", "10.112.0.3", 20),
	}
	adj := &fakeLinkAdjacency{rows: []unnumberedAdjacency{
		numberedAdjacency(t, "10.111.0.2", "2.2.2.2", "10.111.0.3", "eth1"),
		numberedAdjacency(t, "10.113.0.2", "2.2.2.2", "10.113.0.3", "eth3"),
	}}
	r, ok := parallelRoute(t, root, back, adj, nil)
	if !ok {
		t.Fatal("no route over the link whose adjacency is Full")
	}
	want := NextHop{Addr: netip.MustParseAddr("10.111.0.3"), Interface: "eth1", Router: testRID(t, "2.2.2.2")}
	if len(r.NextHops) != 1 || r.NextHops[0] != want {
		t.Fatalf("next hops = %+v, want %+v alone", r.NextHops, want)
	}
	if len(r.Backups) != 0 {
		t.Fatalf("backups = %+v, want none: 10.113.0.3 is on the costed-out link", r.Backups)
	}
}

// TestTILFANeverTakesABorrowedAddress protects the path through 2.2.2.2 with a repair
// through 3.3.3.3, which is not loop-free by itself. 3.3.3.3 lists the far end of a
// costed-out link first. While the cheap link to it has no Full adjacency, that address is
// borrowed there, and RFC 5286 Section 3.5 bars its link: there is no repair. Once the
// adjacency is Full, the same topology has one, over the cheap link.
func TestTILFANeverTakesABorrowedAddress(t *testing.T) {
	costedOut := numberedAdjacency(t, "10.114.0.2", "3.3.3.3", "10.114.0.3", "eth4")
	cheap := numberedAdjacency(t, "10.113.0.2", "3.3.3.3", "10.113.0.3", "eth3")
	repair := func(rows ...unnumberedAdjacency) RouteEntry {
		t.Helper()
		c := NewComputer(Config{
			Source: testSource(t, testArea(),
				routerLSA(t, "1.1.1.1", p2pLink(t, "2.2.2.2", "10.0.12.1", 10),
					p2pLink(t, "3.3.3.3", "10.113.0.2", 10), hostStub(t, "10.113.0.2"),
					p2pLink(t, "3.3.3.3", "10.114.0.2", 0xffff), hostStub(t, "10.114.0.2")),
				routerLSA(t, "2.2.2.2", p2pLink(t, "1.1.1.1", "10.0.12.2", 10), p2pLink(t, "4.4.4.4", "10.0.24.2", 10)),
				routerLSA(t, "3.3.3.3", p2pLink(t, "1.1.1.1", "10.114.0.3", 10), p2pLink(t, "1.1.1.1", "10.113.0.3", 10),
					p2pLink(t, "4.4.4.4", "10.0.34.3", 30)),
				routerLSA(t, "4.4.4.4", p2pLink(t, "2.2.2.2", "10.0.24.4", 10), p2pLink(t, "3.3.3.3", "10.0.34.4", 30),
					stubLink(t, "192.0.2.0", 1)),
			),
			Root:     testRID(t, "1.1.1.1"),
			Areas:    []types.AreaID{testArea()},
			Strategy: NewV4Strategy(&fakeLinkAdjacency{rows: rows}),
		})
		c.SetSRResolver(tilfaResolver())
		c.SetFastReroute(FastRerouteConfig{Enabled: true, Mode: FastRerouteTILFA, NodeProtection: true})
		c.Run()
		r, ok := backupFor(c.Routes(), parallelDest)
		if !ok {
			t.Fatal("no route through 2.2.2.2")
		}
		if len(r.NextHops) != 1 || r.NextHops[0].Addr != netip.MustParseAddr("10.0.12.2") {
			t.Fatalf("next hops = %+v, want 10.0.12.2 alone", r.NextHops)
		}
		return r
	}

	if r := repair(costedOut); len(r.Backups) != 0 {
		t.Fatalf("backups = %+v, want none: 10.114.0.3 is on the costed-out link", r.Backups)
	}
	r := repair(cheap, costedOut)
	if len(r.Backups) != 1 {
		t.Fatalf("backups = %+v with a Full adjacency on the cheap link, want one", r.Backups)
	}
	b := r.Backups[0]
	if b.Kind != BackupTILFA || b.NextHop != netip.MustParseAddr("10.113.0.3") || b.Interface != "eth3" {
		t.Fatalf("backup = %+v, want a TI-LFA repair at 10.113.0.3 on eth3", b)
	}
}

// TestNumberedLinkToOneUnnumberedEnd has a single link back, and it carries an ifIndex:
// the adjacency gives the address, as it does when the neighbor lists several links.
func TestNumberedLinkToOneUnnumberedEnd(t *testing.T) {
	root := []packet.RouterLink{p2pLink(t, "2.2.2.2", "10.111.0.2", 10), stubLink(t, "10.111.0.0", 10)}
	adj := &fakeLinkAdjacency{rows: []unnumberedAdjacency{
		numberedAdjacency(t, "10.111.0.2", "2.2.2.2", "198.51.100.2", "eth1"),
	}}
	r, ok := parallelRoute(t, root, []packet.RouterLink{unnumberedLink(t, "1.1.1.1", 7)}, adj, nil)
	if !ok {
		t.Fatal("no route through the only link, whose far end is unnumbered")
	}
	want := NextHop{Addr: netip.MustParseAddr("198.51.100.2"), Interface: "eth1", Router: testRID(t, "2.2.2.2")}
	if len(r.NextHops) != 1 || r.NextHops[0] != want {
		t.Fatalf("next hops = %+v, want %+v alone", r.NextHops, want)
	}
}

// TestParallelLinksInOneSubnetUseTheAdjacency puts both links in 10.111.0.0/24, so
// the subnet holds both of the neighbor's ends and cannot tell them apart.
func TestParallelLinksInOneSubnetUseTheAdjacency(t *testing.T) {
	root := []packet.RouterLink{
		p2pLink(t, "2.2.2.2", "10.111.0.2", 10), stubLink(t, "10.111.0.0", 10),
		p2pLink(t, "2.2.2.2", "10.111.0.4", 20),
	}
	back := []packet.RouterLink{p2pLink(t, "1.1.1.1", "10.111.0.5", 20), p2pLink(t, "1.1.1.1", "10.111.0.3", 10)}
	adj := &fakeLinkAdjacency{rows: []unnumberedAdjacency{
		numberedAdjacency(t, "10.111.0.2", "2.2.2.2", "10.111.0.3", "eth1"),
		numberedAdjacency(t, "10.111.0.4", "2.2.2.2", "10.111.0.5", "eth2"),
	}}
	r, ok := parallelRoute(t, root, back, adj, nil)
	if !ok {
		t.Fatal("no route through two links of one subnet")
	}
	primary := NextHop{Addr: netip.MustParseAddr("10.111.0.3"), Interface: "eth1", Router: testRID(t, "2.2.2.2")}
	wantPrimaryAndBackup(t, r, primary, "10.111.0.5", "eth2")
}

// TestParallelLinkWithUnnumberedNeighborEnd gives the neighbor's end of the cheaper
// link an ifIndex: no address in its Router-LSA names that end, so the adjacency's
// address stands although the LSA does not list it.
func TestParallelLinkWithUnnumberedNeighborEnd(t *testing.T) {
	root := []packet.RouterLink{
		p2pLink(t, "2.2.2.2", "10.111.0.2", 10), stubLink(t, "10.111.0.0", 10),
		p2pLink(t, "2.2.2.2", "10.112.0.2", 20), stubLink(t, "10.112.0.0", 20),
	}
	back := []packet.RouterLink{p2pLink(t, "1.1.1.1", "10.112.0.3", 20), unnumberedLink(t, "1.1.1.1", 7)}
	adj := &fakeLinkAdjacency{rows: []unnumberedAdjacency{
		numberedAdjacency(t, "10.111.0.2", "2.2.2.2", "198.51.100.2", "eth1"),
	}}
	r, ok := parallelRoute(t, root, back, adj, staticInterfaceResolver{"10.112.0.3": "eth2"})
	if !ok {
		t.Fatal("no route through the link whose far end is unnumbered")
	}
	primary := NextHop{Addr: netip.MustParseAddr("198.51.100.2"), Interface: "eth1", Router: testRID(t, "2.2.2.2")}
	wantPrimaryAndBackup(t, r, primary, "10.112.0.3", "eth2")
}

// TestParallelLinkTheNeighborWithdrew keeps the local adjacency on eth1 Full while
// the neighbor no longer lists its end, as between a far-end cut and the local dead
// timer. The next hop MUST already be on a link the neighbor still lists.
func TestParallelLinkTheNeighborWithdrew(t *testing.T) {
	root := []packet.RouterLink{
		p2pLink(t, "2.2.2.2", "10.111.0.2", 10), stubLink(t, "10.111.0.0", 10),
		p2pLink(t, "2.2.2.2", "10.112.0.2", 20), stubLink(t, "10.112.0.0", 20),
		p2pLink(t, "2.2.2.2", "10.113.0.2", 30), stubLink(t, "10.113.0.0", 30),
	}
	second, third := p2pLink(t, "1.1.1.1", "10.112.0.3", 20), p2pLink(t, "1.1.1.1", "10.113.0.3", 30)
	for name, back := range map[string][]packet.RouterLink{
		"two links still listed": {second, third},
		"one link still listed":  {second},
	} {
		t.Run(name, func(t *testing.T) {
			r, ok := parallelRoute(t, root, back, &fakeLinkAdjacency{rows: twoAdjacencies(t)}, nil)
			if !ok {
				t.Fatal("route lost although the neighbor still lists a link")
			}
			if len(r.NextHops) != 1 || r.NextHops[0].Addr != netip.MustParseAddr("10.112.0.3") {
				t.Fatalf("next hops = %+v, want 10.112.0.3, a link the neighbor still lists", r.NextHops)
			}
		})
	}
}

// TestParallelUnnumberedLinksBackEachOther gives the neighbor one donor address on
// both links: the two next hops differ by interface alone.
func TestParallelUnnumberedLinksBackEachOther(t *testing.T) {
	second := unnumberedLink(t, "2.2.2.2", 13)
	second.Metric = metric(t, 20)
	root := []packet.RouterLink{unnumberedLink(t, "2.2.2.2", 12), second}
	back := []packet.RouterLink{unnumberedLink(t, "1.1.1.1", 21), unnumberedLink(t, "1.1.1.1", 22)}
	donor := netip.MustParseAddr("198.51.100.2")
	adj := &fakeLinkAdjacency{rows: []unnumberedAdjacency{
		{key: adjacencyKey{localID: 12, router: testRID(t, "2.2.2.2")}, addr: donor, name: "eth12"},
		{key: adjacencyKey{localID: 13, router: testRID(t, "2.2.2.2")}, addr: donor, name: "eth13"},
	}}
	r, ok := parallelRoute(t, root, back, adj, nil)
	if !ok {
		t.Fatal("no route through two unnumbered links")
	}
	primary := NextHop{Addr: donor, Interface: "eth12", Router: testRID(t, "2.2.2.2"), OnLink: true}
	wantPrimaryAndBackup(t, r, primary, "198.51.100.2", "eth13")
}

// TestUnnumberedLinkBesideALANToOneNeighbor borrows the neighbor's LAN address on
// its point-to-point link. The primary is the point-to-point link, so the LAN is a
// link-protecting alternate: it must not be judged as a path over its own LAN.
func TestUnnumberedLinkBesideALANToOneNeighbor(t *testing.T) {
	src := testSource(t, testArea(),
		routerLSA(t, "1.1.1.1", unnumberedLink(t, "2.2.2.2", 12), transitLinkDR(t, "10.0.0.2", "10.0.0.1", 20)),
		routerLSA(t, "2.2.2.2", unnumberedLink(t, "1.1.1.1", 21), transitLinkDR(t, "10.0.0.2", "10.0.0.2", 20), stubLink(t, "192.0.2.0", 1)),
		networkLSA(t, "10.0.0.2", "2.2.2.2", "255.255.255.0", "1.1.1.1", "2.2.2.2"),
	)
	lanAddr := netip.MustParseAddr("10.0.0.2")
	c := NewComputer(Config{
		Source: src, Root: testRID(t, "1.1.1.1"), Areas: []types.AreaID{testArea()},
		Resolver: staticInterfaceResolver{"10.0.0.2": "eth0"},
		Strategy: NewV4Strategy(&fakeLinkAdjacency{rows: []unnumberedAdjacency{
			{key: adjacencyKey{localID: 12, router: testRID(t, "2.2.2.2")}, addr: lanAddr, name: "eth12"},
		}}),
	})
	c.SetFastReroute(FastRerouteConfig{Enabled: true, NodeProtection: true})
	c.Run()
	r, ok := backupFor(c.Routes(), parallelDest)
	if !ok {
		t.Fatal("no route through the unnumbered link")
	}
	primary := NextHop{Addr: lanAddr, Interface: "eth12", Router: testRID(t, "2.2.2.2"), OnLink: true}
	wantPrimaryAndBackup(t, r, primary, "10.0.0.2", "eth0")
}

// TestParallelLinkReverseCostIsItsOwn costs out the neighbor's end of one link. RFC
// 5286 Section 3.5 bars that link as an alternate although the other link back is
// finite, and the same topology with a finite cost keeps it.
//
// RFC requirement: RFC5286-x-2 negative -- with two links to one neighbor, the link whose own reverse cost is 0xffff carries no alternate, although the other link back costs 10.
func TestParallelLinkReverseCostIsItsOwn(t *testing.T) {
	first := p2pLink(t, "1.1.1.1", "10.111.0.3", 10)
	cfg := FastRerouteConfig{Enabled: true, NodeProtection: true}

	routes := attachTopo(t, parallelP2PSource(t, 10, 20, first, p2pLink(t, "1.1.1.1", "10.112.0.3", 0xffff)), cfg, nil)
	r, ok := backupFor(routes, parallelDest)
	if !ok {
		t.Fatal("no route over the link that is not costed out")
	}
	if len(r.Backups) != 0 {
		t.Fatalf("backups = %+v over a link whose reverse cost is 0xffff, want none", r.Backups)
	}

	routes = attachTopo(t, parallelP2PSource(t, 10, 20, first, p2pLink(t, "1.1.1.1", "10.112.0.3", 0xfffe)), cfg, nil)
	r, ok = backupFor(routes, parallelDest)
	if !ok || len(r.Backups) != 1 || r.Backups[0].NextHop != netip.MustParseAddr("10.112.0.3") {
		t.Fatalf("route = %+v, want backup 10.112.0.3 over the 0xfffe link", r)
	}
}

// TestAdjacencyNamesTheReverseCostLink costs out the neighbor's end of the dearer of two
// Point-to-MultiPoint links. No subnet names that end, the adjacency's address does, so
// its cost bars the link although the other link back is finite. An address the neighbor
// lists twice names neither end, so the minimum cost back stands (RFC 5286 Section 3.5).
func TestAdjacencyNamesTheReverseCostLink(t *testing.T) {
	for _, tc := range []struct {
		name    string
		costs   []uint16 // of each link back that lists 10.112.0.3
		backups int
	}{
		{"costed out", []uint16{0xffff}, 0},
		{"finite", []uint16{0xfffe}, 1},
		{"address listed twice", []uint16{0xffff, 20}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			back := []packet.RouterLink{p2pLink(t, "1.1.1.1", "10.111.0.3", 10)}
			for _, cost := range tc.costs {
				back = append(back, p2pLink(t, "1.1.1.1", "10.112.0.3", cost))
			}
			r, ok := parallelRoute(t, ptmpRootLinks(t), back, &fakeLinkAdjacency{rows: twoAdjacencies(t)}, nil)
			if !ok {
				t.Fatal("no route over the link that is not costed out")
			}
			if len(r.Backups) != tc.backups {
				t.Fatalf("backups = %+v, want %d", r.Backups, tc.backups)
			}
		})
	}
}

// TestReverseCostOfAnUnnumberedEndIsTheMinimum borrows the neighbor's costed-out address
// on its unnumbered link. That address names the end of the numbered link, not this one,
// so RFC 5286 Section 3.5 asks for the minimum cost back, which is finite.
func TestReverseCostOfAnUnnumberedEndIsTheMinimum(t *testing.T) {
	second := unnumberedLink(t, "2.2.2.2", 13)
	second.Metric = metric(t, 20)
	root := []packet.RouterLink{p2pLink(t, "2.2.2.2", "10.112.0.2", 10), stubLink(t, "10.112.0.0", 10), second}
	back := []packet.RouterLink{p2pLink(t, "1.1.1.1", "10.112.0.3", 0xffff), unnumberedLink(t, "1.1.1.1", 22)}
	adj := &fakeLinkAdjacency{rows: []unnumberedAdjacency{
		{key: adjacencyKey{localID: 13, router: testRID(t, "2.2.2.2")}, addr: netip.MustParseAddr("10.112.0.3"), name: "eth13"},
	}}
	r, ok := parallelRoute(t, root, back, adj, staticInterfaceResolver{"10.112.0.3": "eth1"})
	if !ok {
		t.Fatal("no route over the numbered link")
	}
	primary := NextHop{Addr: netip.MustParseAddr("10.112.0.3"), Interface: "eth1", Router: testRID(t, "2.2.2.2")}
	wantPrimaryAndBackup(t, r, primary, "10.112.0.3", "eth13")
}

// TestVirtualLinkNextHopIsNotResolvedByAdjacency keeps a virtual link's placeholder
// next hop, which RFC 2328 Section 16.3 replaces, on the neighbor's Router-LSA: the
// synthetic interface's adjacency is never asked, however many links lead back.
func TestVirtualLinkNextHopIsNotResolvedByAdjacency(t *testing.T) {
	virtual := func(router, local string) packet.RouterLink {
		l := p2pLink(t, router, local, 10)
		l.Type = packet.RouterLinkTypeVirtual
		return l
	}
	g := BuildGraph(testSource(t, testArea(),
		routerLSA(t, "1.1.1.1", virtual("2.2.2.2", "10.1.0.1")),
		routerLSA(t, "2.2.2.2", virtual("1.1.1.1", "10.1.0.2"), virtual("1.1.1.1", "10.2.0.2")),
	), testArea())
	adj := &fakeLinkAdjacency{rows: []unnumberedAdjacency{numberedAdjacency(t, "10.1.0.1", "2.2.2.2", "10.2.0.2", "vlink0")}}
	root, neighbor := testRID(t, "1.1.1.1"), testRID(t, "2.2.2.2")
	hop, ok := v4NextHop{adj: adj}.P2PNextHop(g, neighbor, root, g.Routers[root].Links[0])
	if want := (NextHop{Addr: netip.MustParseAddr("10.1.0.2"), Router: neighbor}); !ok || hop != want {
		t.Fatalf("virtual next hop = %+v ok=%v, want %+v", hop, ok, want)
	}
	if len(adj.roots) != 0 {
		t.Fatalf("adjacency asked %d times for a virtual link, want never", len(adj.roots))
	}
}

// TestVirtualEndpointOnTheShortestParallelLink gives the endpoint two links to the
// last transit router. RFC 2328 Section 16.1 names the endpoint's address on the
// shortest path, here the higher address of the two.
func TestVirtualEndpointOnTheShortestParallelLink(t *testing.T) {
	transit := areaID(t, "0.0.0.1")
	res := Compute(BuildGraph(testSource(t, transit,
		routerLSA(t, "1.1.1.1",
			p2pLink(t, "9.9.9.9", "10.111.0.2", 50), stubLink(t, "10.111.0.0", 50),
			p2pLink(t, "9.9.9.9", "10.112.0.2", 10), stubLink(t, "10.112.0.0", 10)),
		routerLSA(t, "9.9.9.9", p2pLink(t, "1.1.1.1", "10.111.0.9", 50), p2pLink(t, "1.1.1.1", "10.112.0.9", 10)),
	), transit), testRID(t, "1.1.1.1"), DefaultMaxPaths)
	got := resolveVirtualNeighbor(res, testRID(t, "9.9.9.9"))
	if !got.Reachable || got.Address != netip.MustParseAddr("10.112.0.9") {
		t.Fatalf("virtual endpoint = %+v, want 10.112.0.9 on the cost 10 link", got)
	}
}
