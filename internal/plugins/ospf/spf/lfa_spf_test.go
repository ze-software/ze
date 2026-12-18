// VALIDATES: RFC 5286 Section 3 -- per-neighbor SPF (A-1: Compute re-rooted at a
// neighbor yields correct D_opt(N,*)), and the per-primary backup keying (AC-10:
// each primary next-hop of an ECMP prefix carries its own backup, parallel to
// NextHops, never folded into the ECMP set).
// PREVENTS: a bespoke reverse-SPF (A-1) and a route-scalar backup that loses
// per-primary protection.
package spf

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// attachTopo builds the backbone-area graph rooted at S (1.1.1.1), runs SPF +
// BuildRoutes, then attaches LFA/TI-LFA backups, mirroring Computer.Run's
// fast-reroute pass on one area.
func attachTopo(t *testing.T, db Source, cfg FastRerouteConfig, sr SRResolver) []RouteEntry {
	t.Helper()
	area := testArea()
	root := testRID(t, "1.1.1.1")
	g := BuildGraph(db, area)
	res := Compute(g, root, 8)
	routes := BuildRoutes(res, 8, nil)
	attachAllBackups(routes, fastRerouteInput{
		root:     root,
		maxPaths: 8,
		nh:       v4NextHop{},
		results:  map[types.AreaID]*Result{area: res},
		graphs:   map[types.AreaID]*Graph{area: g},
		cfg:      cfg,
		sr:       sr,
	})
	return routes
}

func backupFor(routes []RouteEntry, prefix string) (RouteEntry, bool) {
	p := netip.MustParsePrefix(prefix)
	for _, r := range routes {
		if r.Prefix == p {
			return r, true
		}
	}
	return RouteEntry{}, false
}

// triangleAltSource: S(1.1.1.1)-E(2.2.2.2)-N(3.3.3.3) triangle, all links cost 10,
// with a stub 192.0.2.0/24 (cost 1) behind E. N is a link-protecting LFA for the
// primary S->E->stub.
func triangleAltSource(t *testing.T) Source {
	t.Helper()
	return testSource(t, testArea(),
		routerLSA(t, "1.1.1.1", p2pLink(t, "2.2.2.2", "10.0.12.1", 10), p2pLink(t, "3.3.3.3", "10.0.13.1", 10)),
		routerLSA(t, "2.2.2.2", p2pLink(t, "1.1.1.1", "10.0.12.2", 10), p2pLink(t, "3.3.3.3", "10.0.23.2", 10), stubLink(t, "192.0.2.0", 1)),
		routerLSA(t, "3.3.3.3", p2pLink(t, "1.1.1.1", "10.0.13.3", 10), p2pLink(t, "2.2.2.2", "10.0.23.3", 10)),
	)
}

func TestPerNeighborSPFDistances(t *testing.T) {
	// A-1: Compute re-rooted at neighbor N=3.3.3.3 yields D_opt(N,*) directly from
	// Nodes[*].Metric, with no new graph code.
	area := testArea()
	g := BuildGraph(triangleAltSource(t), area)
	sptN := Compute(g, testRID(t, "3.3.3.3"), 8)
	if got := vertexDist(sptN, routerVertex(testRID(t, "1.1.1.1"))); got != 10 {
		t.Fatalf("D_opt(N,S) = %d, want 10", got)
	}
	if got := vertexDist(sptN, routerVertex(testRID(t, "2.2.2.2"))); got != 10 {
		t.Fatalf("D_opt(N,E) = %d, want 10", got)
	}
	// And the base LFA attaches N (10.0.13.3) as the link-protecting backup for the
	// prefix behind E.
	routes := attachTopo(t, triangleAltSource(t), FastRerouteConfig{Enabled: true, NodeProtection: true}, nil)
	r, ok := backupFor(routes, "192.0.2.0/24")
	if !ok {
		t.Fatalf("prefix 192.0.2.0/24 not in route set")
	}
	if len(r.Backups) != 1 || !r.Backups[0].Valid() {
		t.Fatalf("no backup attached: %+v", r.Backups)
	}
	if r.Backups[0].NextHop != netip.MustParseAddr("10.0.13.3") {
		t.Fatalf("backup = %v, want 10.0.13.3 (via N)", r.Backups[0].NextHop)
	}
	if !r.Backups[0].LinkProtect {
		t.Fatalf("backup class = %s, want link-protecting", r.Backups[0].Class())
	}
}

// ecmpBackupSource: S has two equal-cost paths to D (via E1 and E2), plus a
// non-primary neighbor N reachable at cost 10 whose direct link to D (cost 20)
// makes it a loop-free alternate but never a primary.
func ecmpBackupSource(t *testing.T) Source {
	t.Helper()
	return testSource(t, testArea(),
		routerLSA(t, "1.1.1.1",
			p2pLink(t, "2.2.2.2", "10.0.12.1", 10),
			p2pLink(t, "3.3.3.3", "10.0.13.1", 10),
			p2pLink(t, "5.5.5.5", "10.0.15.1", 10)),
		routerLSA(t, "2.2.2.2", p2pLink(t, "1.1.1.1", "10.0.12.2", 10), p2pLink(t, "4.4.4.4", "10.0.24.2", 5)),
		routerLSA(t, "3.3.3.3", p2pLink(t, "1.1.1.1", "10.0.13.3", 10), p2pLink(t, "4.4.4.4", "10.0.34.3", 5)),
		routerLSA(t, "5.5.5.5", p2pLink(t, "1.1.1.1", "10.0.15.5", 10), p2pLink(t, "4.4.4.4", "10.0.45.5", 20)),
		routerLSA(t, "4.4.4.4",
			p2pLink(t, "2.2.2.2", "10.0.24.4", 5),
			p2pLink(t, "3.3.3.3", "10.0.34.4", 5),
			p2pLink(t, "5.5.5.5", "10.0.45.4", 20),
			stubLink(t, "198.51.100.0", 1)),
	)
}

func TestBackupPerPrimaryNextHop(t *testing.T) {
	// AC-10: the prefix behind D has two ECMP primaries (via E1, E2). Each primary
	// next-hop carries its own backup in a parallel slice; the backups are not
	// merged into the primary ECMP next-hop set (which stays length 2).
	routes := attachTopo(t, ecmpBackupSource(t), FastRerouteConfig{Enabled: true, NodeProtection: true}, nil)
	r, ok := backupFor(routes, "198.51.100.0/24")
	if !ok {
		t.Fatalf("prefix not in route set: %+v", routes)
	}
	if len(r.NextHops) != 2 {
		t.Fatalf("primary next-hops = %d, want 2 ECMP", len(r.NextHops))
	}
	if len(r.Backups) != len(r.NextHops) {
		t.Fatalf("backups len %d != next-hops len %d (must be per-primary parallel)", len(r.Backups), len(r.NextHops))
	}
	for i, b := range r.Backups {
		if !b.Valid() {
			t.Fatalf("primary %d (%v) has no backup", i, r.NextHops[i].Addr)
		}
	}
}

// parallelP2PSource builds two numbered point-to-point links between S (1.1.1.1)
// and one neighbor (2.2.2.2), each with its own /24, and 192.0.2.0/24 (cost 1)
// behind the neighbor. back is the order the neighbor lists its links in.
func parallelP2PSource(t *testing.T, cost1, cost2 uint16, back ...packet.RouterLink) Source {
	t.Helper()
	links := append([]packet.RouterLink{stubLink(t, "192.0.2.0", 1)}, back...)
	return testSource(t, testArea(),
		routerLSA(t, "1.1.1.1",
			p2pLink(t, "2.2.2.2", "10.111.0.2", cost1), stubLink(t, "10.111.0.0", cost1),
			p2pLink(t, "2.2.2.2", "10.112.0.2", cost2), stubLink(t, "10.112.0.0", cost2)),
		routerLSA(t, "2.2.2.2", links...),
	)
}

// VALIDATES: RFC 2328 Section 16.1.1 and RFC 5286 Section 3.6 -- with two
// point-to-point links to one neighbor, each link keeps the neighbor address that
// is on that link, so the cheaper link is the primary, the other link is its
// loop-free alternate, and two equal-cost links are two next hops.
// PREVENTS: both links resolving to the first link the neighbor lists, which hides
// the alternate, drops one equal-cost path, and can send traffic on the dearer link.
func TestParallelP2PLinksToOneNeighbor(t *testing.T) {
	first := p2pLink(t, "1.1.1.1", "10.111.0.3", 10)
	second := p2pLink(t, "1.1.1.1", "10.112.0.3", 20)
	addr1, addr2 := netip.MustParseAddr("10.111.0.3"), netip.MustParseAddr("10.112.0.3")

	cases := []struct {
		name         string
		cost1, cost2 uint16
		back         []packet.RouterLink
		primaries    []netip.Addr
		backups      []netip.Addr
	}{
		{"cheaper link listed first", 10, 20, []packet.RouterLink{first, second}, []netip.Addr{addr1}, []netip.Addr{addr2}},
		{"cheaper link listed last", 10, 20, []packet.RouterLink{second, first}, []netip.Addr{addr1}, []netip.Addr{addr2}},
		{"equal cost", 10, 10, []packet.RouterLink{first, second}, []netip.Addr{addr1, addr2}, []netip.Addr{addr2, addr1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := parallelP2PSource(t, tc.cost1, tc.cost2, tc.back...)
			routes := attachTopo(t, db, FastRerouteConfig{Enabled: true, NodeProtection: true}, nil)
			r, ok := backupFor(routes, "192.0.2.0/24")
			if !ok {
				t.Fatalf("192.0.2.0/24 not in route set: %+v", routes)
			}
			if r.Metric != 11 {
				t.Fatalf("metric = %d, want 11 over the cheaper link", r.Metric)
			}
			if len(r.NextHops) != len(tc.primaries) {
				t.Fatalf("next hops = %+v, want %v", r.NextHops, tc.primaries)
			}
			if len(r.Backups) != len(tc.backups) {
				t.Fatalf("backups = %+v, want %v", r.Backups, tc.backups)
			}
			for i := range tc.primaries {
				if r.NextHops[i].Addr != tc.primaries[i] {
					t.Fatalf("next hop %d = %s, want %s", i, r.NextHops[i].Addr, tc.primaries[i])
				}
				if r.Backups[i].NextHop != tc.backups[i] {
					t.Fatalf("backup of %s = %s, want %s", tc.primaries[i], r.Backups[i].NextHop, tc.backups[i])
				}
				// The neighbor is the destination router, so the other link protects
				// the link and can never protect the node.
				if !r.Backups[i].LinkProtect {
					t.Fatalf("backup of %s is not link-protecting: %+v", tc.primaries[i], r.Backups[i])
				}
				if r.Backups[i].NodeProtect {
					t.Fatalf("backup of %s claims node protection through the same neighbor", tc.primaries[i])
				}
			}
		})
	}
}
