// Design: docs/architecture/ospf/ospf-8-spf-rib.md -- RFC 2328 intra-area SPF.
// RFC 2328 Section 16.1: stage 1 runs Dijkstra over router and transit-network
// vertices with a two-way check; stage 2 attaches stub networks to reached
// router vertices.

package spf

import (
	"net/netip"
	"slices"
	"sort"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// LSInfinity is the RFC 2328 unreachable OSPF cost ceiling. A path cost at or
// above this value is excluded from the tree and route table.
const LSInfinity uint64 = 0x00ff_ffff

// DefaultMaxPaths is the umbrella committed ECMP cap.
const DefaultMaxPaths = 8

// NextHop is one resolved equal-cost OSPF next-hop. Router is the Router ID at
// the far end of the FIRST hop toward the destination (the SPF next-hop router):
// for a vertex reached directly from root it is the neighbor; for a deeper vertex
// it is inherited from the first hop. IPv6 link-local addresses require Interface
// to identify the adjacency. Router drives the RFC 8665 §5 / RFC 8666 §6 SR-MPLS
// label source (the next-hop router's SRGB, not the SID originator's).
//
// OnLink marks a gateway that is not inside any prefix of Interface: the
// neighbor across an unnumbered point-to-point link. The FIB installs it with the
// kernel onlink flag, so the gateway is reached on Interface without a covering
// connected route.
//
// Borrowed marks an OSPFv2 address the neighbor lists, taken for a link whose own far
// end is not known (v4NextHop.parallelNextHop). It reaches Router, but over which link
// is open, so fast reroute neither offers it as an alternate nor counts another link to
// Router as protection for it.
type NextHop struct {
	Addr      netip.Addr
	Interface string
	Router    types.RouterID
	OnLink    bool
	Borrowed  bool
}

// InterfaceResolver optionally fills an unscoped IPv4 next-hop's outgoing interface.
// IPv6 adjacency scope comes from NextHopSource, never an address-only lookup.
type InterfaceResolver interface {
	ResolveInterface(netip.Addr) (string, bool)
}

// NodeResult is the stage-1 SPF result for one reached transit vertex.
type NodeResult struct {
	ID       VertexID
	Metric   uint64
	NextHops []NextHop
}

// Result is the complete stage-1 SPF tree for one area.
type Result struct {
	Area    types.AreaID
	Root    types.RouterID
	Nodes   map[VertexID]*NodeResult
	Graph   *Graph
	MaxPath uint64
}

type tent struct {
	dist     uint64
	nextHops []NextHop
	settled  bool
}

type heapItem struct {
	id   VertexID
	dist uint64
}

type spfHeap []heapItem

func (h spfHeap) less(i, j int) bool {
	if h[i].dist != h[j].dist {
		return h[i].dist < h[j].dist
	}
	if h[i].id.Kind != h[j].id.Kind {
		return h[i].id.Kind == VertexNetwork
	}
	return compareVertexID(h[i].id, h[j].id) < 0
}

func (h *spfHeap) push(it heapItem) {
	*h = append(*h, it)
	s := *h
	i := len(s) - 1
	for i > 0 {
		parent := (i - 1) / 2
		if !s.less(i, parent) {
			break
		}
		s[i], s[parent] = s[parent], s[i]
		i = parent
	}
}

func (h *spfHeap) pop() heapItem {
	s := *h
	n := len(s)
	it := s[0]
	s[0] = s[n-1]
	s = s[:n-1]
	*h = s
	i := 0
	for {
		left := 2*i + 1
		if left >= len(s) {
			break
		}
		j := left
		if right := left + 1; right < len(s) && s.less(right, left) {
			j = right
		}
		if !s.less(j, i) {
			break
		}
		s[i], s[j] = s[j], s[i]
		i = j
	}
	return it
}

// NextHopSource resolves the first-hop adjacency on a root Router-LSA link.
// OSPFv2 obtains its address from the reciprocal link; OSPFv3 resolves its address
// and interface from the local adjacency identified by the graph link's LinkData.
type NextHopSource interface {
	// P2PNextHop returns the next-hop to a point-to-point neighbor reached from root.
	P2PNextHop(g *Graph, neighbor, root types.RouterID, link packet.RouterLink) (NextHop, bool)
	// TransitNextHop returns the next-hop to a router reached via a root-attached
	// transit network.
	TransitNextHop(g *Graph, router, root types.RouterID, link packet.RouterLink) (NextHop, bool)
}

// LinkAdjacency resolves the adjacency with router id on the local interface whose
// Interface ID (the ifIndex for OSPFv2) is localID: its Hello source address and the
// interface name. The adjacency is Full, or this router helps id through a graceful
// restart and answers from what it knew before (RFC 3623 Section 3). The neighbor
// table implements it.
//
// NextHopFromAddress is the same answer for an OSPFv2 interface named by its own
// IPv4 address, the Link Data of a numbered link.
type LinkAdjacency interface {
	NextHopOnLink(area types.AreaID, root types.RouterID, localID uint32, id types.RouterID) (netip.Addr, string, bool)
	NextHopFromAddress(area types.AreaID, root types.RouterID, local [4]byte, id types.RouterID) (netip.Addr, string, bool)
}

// v4NextHop is the OSPFv2 NextHopSource: the next-hop is the neighbor's IPv4
// interface address carried in the reciprocal Router-LSA link data. adj answers
// where the Router-LSAs do not: an unnumbered root link names no address, and
// parallel links can leave open which end belongs to which link. With a nil adj the
// first has no next hop, and the second borrows an address (NextHop.Borrowed).
type v4NextHop struct {
	adj LinkAdjacency
}

func (n v4NextHop) P2PNextHop(g *Graph, neighbor, root types.RouterID, link packet.RouterLink) (NextHop, bool) {
	// RFC 2328 Section 16.1.1: "If the destination is a router connected to the
	// calculating router via a virtual link, the setting of the next hop should be
	// deferred until the calculation in Section 16.3." The address taken here only
	// marks the virtual neighbor: transitAreaPass replaces it.
	if link.Type == packet.RouterLinkTypeVirtual {
		back := linksBack(g, neighbor, root)
		if len(back) == 0 {
			return NextHop{}, false
		}
		return listedNextHop(neighbor, back[0])
	}
	if linkDataIsIfIndex(link.LinkData) {
		// RFC 2328 Section 16.1.1, Section 12.4.1.1
		return n.unnumberedNextHop(g, neighbor, root, link)
	}
	// RFC 2328 Section 16.1.1
	if end, ok := reciprocalLink(g, root, neighbor, link); ok {
		// An end that carries an ifIndex names no address: the adjacency does.
		if !linkDataIsIfIndex(end.LinkData) {
			return NextHop{Addr: addrFrom4(end.LinkData), Router: neighbor}, true
		}
	}
	// RFC 2328 Section 16.1.1
	return n.parallelNextHop(g, neighbor, root, link)
}

// listedNextHop is the next hop at the address the neighbor's link end carries.
func listedNextHop(neighbor types.RouterID, end packet.RouterLink) (NextHop, bool) {
	// Guard: RFC 2328 Section 12.4.1.1 puts the MIB-II ifIndex in the Link Data of an
	// unnumbered link, which names no next-hop address.
	if end.Type == packet.RouterLinkTypeP2P && linkDataIsIfIndex(end.LinkData) {
		return NextHop{}, false
	}
	return NextHop{Addr: addrFrom4(end.LinkData), Router: neighbor}, true
}

// parallelNextHop resolves a numbered root link whose far end the Router-LSAs do not
// name by address: a Point-to-MultiPoint interface advertises a host route and no
// subnet (RFC 2328 Section 12.4.1.4), two links can share one subnet, and the
// neighbor's end can be unnumbered or outside this router's subnet.
//
// RFC 2328 Section 16.1.1: "The outgoing interface in this case is simply the OSPF
// interface connecting to the destination network/router." The root link carries
// that interface's address, so the adjacency there names the neighbor's end.
//
// Two cases have no such answer, and take the first address the neighbor lists
// (NextHop.Borrowed), which reaches it:
//   - No adjacency answers on that interface. It has just left Full, and this router's
//     Router-LSA lists the link until it is originated again.
//   - The neighbor lists every end by address and the adjacency's is not among them.
//     It took its end down, and the adjacency stands only until its dead timer.
//
// Two local interfaces that borrow one address are the case left open. Their
// Router-LSA links carry the same Link Data, which holds no interface identity, so
// both links resolve to one of the two adjacencies (NextHopFromAddress).
func (n v4NextHop) parallelNextHop(g *Graph, neighbor, root types.RouterID, link packet.RouterLink) (NextHop, bool) {
	back := linksBack(g, neighbor, root)
	if n.adj != nil {
		addr, iface, ok := n.adj.NextHopFromAddress(g.Area, root, link.LinkData, neighbor)
		if ok && canEndAt(back, addr) {
			return NextHop{Addr: addr, Interface: iface, Router: neighbor}, true
		}
	}
	for _, end := range back {
		if !linkDataIsIfIndex(end.LinkData) {
			return NextHop{Addr: addrFrom4(end.LinkData), Router: neighbor, Borrowed: true}, true
		}
	}
	return NextHop{}, false
}

// canEndAt reports whether one of the neighbor's links back can be at addr: it lists
// addr, or it is unnumbered and carries no address at all.
func canEndAt(back []packet.RouterLink, addr netip.Addr) bool {
	return slices.ContainsFunc(back, func(end packet.RouterLink) bool {
		return linkDataIsIfIndex(end.LinkData) || addrFrom4(end.LinkData) == addr
	})
}

// linksBack returns the point-to-point and virtual links router's Router-LSA lists
// toward to, in LSA order.
func linksBack(g *Graph, router, to types.RouterID) []packet.RouterLink {
	r := g.Routers[router]
	if r == nil {
		return nil
	}
	want := linkStateIDFromRouterID(to)
	var out []packet.RouterLink
	for _, l := range r.Links {
		if (l.Type == packet.RouterLinkTypeP2P || l.Type == packet.RouterLinkTypeVirtual) && l.LinkID == want {
			out = append(out, l)
		}
	}
	return out
}

// reciprocalLink returns neighbor's end of link, a numbered point-to-point link
// that owner's Router-LSA lists toward neighbor. One link back is that end. Among
// several, it is the one whose address is in the subnet owner advertises for link.
// ok is false when the two Router-LSAs do not single out one end.
//
// RFC 2328 Section 16.1.1: "each link pointing back to the calculating router and
// having a Link Data field belonging to the Point-to-MultiPoint network provides an
// IP address of the next hop router." The same test tells parallel numbered
// point-to-point links apart, each of which has a subnet of its own.
func reciprocalLink(g *Graph, owner, neighbor types.RouterID, link packet.RouterLink) (packet.RouterLink, bool) {
	back := linksBack(g, neighbor, owner)
	if len(back) == 1 {
		return back[0], true
	}
	subnet, ok := linkSubnet(g.Routers[owner], link)
	if !ok {
		return packet.RouterLink{}, false
	}
	var end packet.RouterLink
	found := false
	for _, l := range back {
		if !subnet.Contains(addrFrom4(l.LinkData)) {
			continue
		}
		if found {
			return packet.RouterLink{}, false
		}
		end, found = l, true
	}
	return end, found
}

// linkSubnet returns the subnet r advertises for its numbered point-to-point link:
// its longest stub network that holds the link's own address. A host route holds
// that address alone, so it matches no neighbor.
//
// RFC 2328 Section 12.4.1.1: "If a subnet has been assigned to the point-to-point
// link, set the Link ID of the Type 3 link to the subnet's IP address, the Link Data
// to the subnet's mask, and the cost to the interface's configured output cost."
func linkSubnet(r *RouterVertex, link packet.RouterLink) (netip.Prefix, bool) {
	if r == nil {
		return netip.Prefix{}, false
	}
	var subnet netip.Prefix
	for _, l := range r.Links {
		if l.Type != packet.RouterLinkTypeStub {
			continue
		}
		stub, ok := stubPrefix(l.LinkID, l.LinkData)
		if !ok {
			continue
		}
		if !stub.Contains(addrFrom4(link.LinkData)) {
			continue
		}
		if !subnet.IsValid() || stub.Bits() > subnet.Bits() {
			subnet = stub
		}
	}
	return subnet, subnet.IsValid()
}

// RFC 2328 Section 16.1.1: "If there is at least one intervening router in the
// current shortest path between the destination and the root, the destination
// simply inherits the set of next hops from the parent. Otherwise, there are two
// cases. In the first case, the parent vertex is the root (the calculating router
// itself). This means that the destination is either a directly connected network
// or directly connected router. The outgoing interface in this case is simply the
// OSPF interface connecting to the destination network/router." and "If the
// destination is a directly connected network, or a router which connects to the
// calculating router via a point-to-point interface, no next hop IP address is
// required."
//
// The root's own unnumbered link carries its ifIndex (RFC 2328 Section 12.4.1.1),
// so the outgoing interface is the one with that ifIndex. Ze still names the
// address the Full neighbor sends its Hellos from (its donor address), or the one
// recorded while this router helps it restart (RFC 3623 Section 3), as the gateway,
// installed on-link: a gateway-less route on an Ethernet device would
// need proxy-ARP on the neighbor, and the on-link gateway is the form FRR installs.
func (n v4NextHop) unnumberedNextHop(g *Graph, neighbor, root types.RouterID, link packet.RouterLink) (NextHop, bool) {
	if n.adj == nil {
		return NextHop{}, false
	}
	ifIndex := uint32(link.LinkData[0])<<24 | uint32(link.LinkData[1])<<16 | uint32(link.LinkData[2])<<8 | uint32(link.LinkData[3])
	addr, iface, ok := n.adj.NextHopOnLink(g.Area, root, ifIndex, neighbor)
	if !ok {
		return NextHop{}, false
	}
	return NextHop{Addr: addr, Interface: iface, Router: neighbor, OnLink: true}, true
}

// linkDataIsIfIndex reports whether a point-to-point Link Data holds an ifIndex
// (RFC 2328 Section 12.4.1.1, unnumbered) rather than an interface address:
// 0.0.0.0/8 holds no interface address, so a first octet of zero is an ifIndex.
func linkDataIsIfIndex(data [4]byte) bool {
	return data[0] == 0
}

func (v4NextHop) TransitNextHop(g *Graph, router, _ types.RouterID, link packet.RouterLink) (NextHop, bool) {
	addr, ok := transitRouterAddress(g, router, link.LinkID)
	return NextHop{Addr: addr, Router: router}, ok
}

// Compute runs RFC 2328 Section 16.1 stage 1 for one area with the OSPFv2 next-hop
// source. The root must have a Router-LSA in the graph or only an empty result is
// returned.
func Compute(g *Graph, root types.RouterID, maxPaths int) *Result {
	return computeWithNextHop(g, root, maxPaths, v4NextHop{})
}

// computeWithNextHop is Compute parameterized by the address-family next-hop
// source, so the v6 family can resolve next-hops from its adjacency table.
func computeWithNextHop(g *Graph, root types.RouterID, maxPaths int, nh NextHopSource) *Result {
	if maxPaths <= 0 {
		maxPaths = DefaultMaxPaths
	}
	res := &Result{Root: root, Nodes: make(map[VertexID]*NodeResult), Graph: g, MaxPath: LSInfinity}
	if g == nil {
		return res
	}
	res.Area = g.Area
	rootID := routerVertex(root)
	if g.Routers[root] == nil {
		return res
	}

	tents := map[VertexID]*tent{rootID: {dist: 0}}
	h := &spfHeap{{id: rootID, dist: 0}}

	// RFC 2328 Section 16.1: stage 1 considers only router and transit-network
	// vertices. Stub networks are leaves and are attached later in route.go.
	for len(*h) > 0 {
		item := h.pop()
		cur := tents[item.id]
		if cur == nil || cur.settled || item.dist > cur.dist {
			continue
		}
		cur.settled = true
		for _, e := range transitEdges(g, item.id, cur, rootID, nh) {
			relax(h, tents, cur, e, maxPaths)
		}
	}

	for id, t := range tents {
		if !t.settled {
			continue
		}
		hops := make([]NextHop, len(t.nextHops))
		copy(hops, t.nextHops)
		res.Nodes[id] = &NodeResult{ID: id, Metric: t.dist, NextHops: hops}
	}
	return res
}

type edge struct {
	to       VertexID
	metric   uint64
	nextHops []NextHop
}

func transitEdges(g *Graph, from VertexID, cur *tent, rootID VertexID, nh NextHopSource) []edge {
	switch from.Kind {
	case VertexRouter:
		r := g.Routers[from.Router]
		if r == nil {
			return nil
		}
		out := make([]edge, 0, len(r.Links))
		for _, l := range r.Links {
			switch l.Type {
			case packet.RouterLinkTypeP2P, packet.RouterLinkTypeVirtual:
				toRouter := routerIDFromLinkStateID(l.LinkID)
				to := routerVertex(toRouter)
				if !twoWayRouterLink(g, from.Router, toRouter) {
					continue
				}
				hops := nextHopsForP2P(g, cur, from, rootID, toRouter, l, nh)
				out = append(out, edge{to: to, metric: uint64(l.Metric), nextHops: hops})
			case packet.RouterLinkTypeTransit:
				to := networkVertex(l.LinkID)
				if !twoWayRouterNetworkLink(g, from.Router, l.LinkID) {
					continue
				}
				hops := inheritedHops(cur)
				out = append(out, edge{to: to, metric: uint64(l.Metric), nextHops: hops})
			}
		}
		return out
	case VertexNetwork:
		n := g.Networks[from.Network]
		if n == nil {
			return nil
		}
		out := make([]edge, 0, len(n.AttachedRouters))
		for _, rid := range n.AttachedRouters {
			if !twoWayRouterNetworkLink(g, rid, from.Network) {
				continue
			}
			hops := nextHopsForNetwork(g, cur, from, rootID, rid, nh)
			out = append(out, edge{to: routerVertex(rid), metric: 0, nextHops: hops})
		}
		return out
	default:
		panic("BUG: transitEdges: invalid vertex kind")
	}
}

func relax(h *spfHeap, tents map[VertexID]*tent, cur *tent, e edge, maxPaths int) {
	nd := clampMetric(cur.dist, e.metric)
	if nd >= LSInfinity {
		return
	}
	hops := capNextHops(e.nextHops, maxPaths)
	nt, ok := tents[e.to]
	if !ok {
		tents[e.to] = &tent{dist: nd, nextHops: hops}
		h.push(heapItem{id: e.to, dist: nd})
		return
	}
	if nd < nt.dist {
		nt.dist = nd
		nt.nextHops = hops
		nt.settled = false
		h.push(heapItem{id: e.to, dist: nd})
		return
	}
	if nd == nt.dist {
		merged, changed := mergeNextHops(nt.nextHops, hops, maxPaths)
		if changed {
			nt.nextHops = merged
			nt.settled = false
			h.push(heapItem{id: e.to, dist: nd})
		}
	}
}

func clampMetric(base, delta uint64) uint64 {
	sum := base + delta
	if sum < base || sum >= LSInfinity {
		return LSInfinity
	}
	return sum
}

// RFC 2328 Section 16.1 step 2b: a transit link is usable only when the target
// vertex has an LSA that links back to the current vertex.
func twoWayRouterLink(g *Graph, from, to types.RouterID) bool {
	tr := g.Routers[to]
	if tr == nil {
		return false
	}
	want := linkStateIDFromRouterID(from)
	for _, l := range tr.Links {
		if (l.Type == packet.RouterLinkTypeP2P || l.Type == packet.RouterLinkTypeVirtual) && l.LinkID == want {
			return true
		}
	}
	return false
}

func twoWayRouterNetworkLink(g *Graph, router types.RouterID, network types.LinkStateID) bool {
	n := g.Networks[network]
	if n == nil || !slices.Contains(n.AttachedRouters, router) {
		return false
	}
	r := g.Routers[router]
	if r == nil {
		return false
	}
	for _, l := range r.Links {
		if l.Type == packet.RouterLinkTypeTransit && l.LinkID == network {
			return true
		}
	}
	return false
}

// RFC 2328 Section 16.1.1: when the parent is the root, the P2P next-hop is the
// neighbor's interface address on that same link (v4NextHop.P2PNextHop for OSPFv2).
// Deeper vertices inherit the parent's next-hop set.
func nextHopsForP2P(g *Graph, cur *tent, from, rootID VertexID, to types.RouterID, link packet.RouterLink, nh NextHopSource) []NextHop {
	if from == rootID {
		// Directly-reached neighbor: the next-hop router IS `to`. Record it so the SR
		// installer can source the label from this neighbor's SRGB (RFC 8665 §5).
		if hop, ok := nh.P2PNextHop(g, to, rootID.Router, link); ok {
			return []NextHop{hop}
		}
		return nil
	}
	return inheritedHops(cur)
}

// RFC 2328 Section 16.1.1: for a router reached through a root-attached transit
// network, the next hop is that router's interface address on the network,
// carried in the router's transit Router-LSA link data. Deeper vertices inherit.
func nextHopsForNetwork(g *Graph, cur *tent, from, rootID VertexID, to types.RouterID, nh NextHopSource) []NextHop {
	if from.Kind == VertexNetwork && len(cur.nextHops) == 0 {
		root := g.Routers[rootID.Router]
		if root == nil {
			return nil
		}
		var hops []NextHop
		for _, link := range root.Links {
			if link.Type != packet.RouterLinkTypeTransit || link.LinkID != from.Network || uint64(link.Metric) != cur.dist {
				continue
			}
			if hop, ok := nh.TransitNextHop(g, to, rootID.Router, link); ok && !containsNextHop(hops, hop) {
				hops = append(hops, hop)
			}
		}
		return hops
	}
	return inheritedHops(cur)
}

func inheritedHops(cur *tent) []NextHop {
	if cur == nil || len(cur.nextHops) == 0 {
		return nil
	}
	out := make([]NextHop, len(cur.nextHops))
	copy(out, cur.nextHops)
	return out
}

func transitRouterAddress(g *Graph, router types.RouterID, network types.LinkStateID) (netip.Addr, bool) {
	r := g.Routers[router]
	if r == nil {
		return netip.Addr{}, false
	}
	for _, l := range r.Links {
		if l.Type == packet.RouterLinkTypeTransit && l.LinkID == network {
			return addrFrom4(l.LinkData), true
		}
	}
	return netip.Addr{}, false
}

func mergeNextHops(a, b []NextHop, maxPaths int) ([]NextHop, bool) {
	out := make([]NextHop, len(a), len(a)+len(b))
	copy(out, a)
	changed := false
	for _, nh := range b {
		if !nh.Addr.IsValid() {
			continue
		}
		if containsNextHop(out, nh) {
			continue
		}
		if maxPaths > 0 && len(out) >= maxPaths {
			continue
		}
		out = append(out, nh)
		changed = true
	}
	return out, changed
}

func capNextHops(in []NextHop, maxPaths int) []NextHop {
	if len(in) == 0 {
		return nil
	}
	out := make([]NextHop, 0, len(in))
	for _, nh := range in {
		if !nh.Addr.IsValid() || containsNextHop(out, nh) {
			continue
		}
		if maxPaths > 0 && len(out) >= maxPaths {
			break
		}
		out = append(out, nh)
	}
	return out
}

func containsNextHop(hops []NextHop, nh NextHop) bool {
	return slices.ContainsFunc(hops, func(x NextHop) bool { return x.Addr == nh.Addr && x.Interface == nh.Interface })
}

func sortNextHops(hops []NextHop) {
	sort.Slice(hops, func(i, j int) bool {
		if c := hops[i].Addr.Compare(hops[j].Addr); c != 0 {
			return c < 0
		}
		return hops[i].Interface < hops[j].Interface
	})
}

func addrFrom4(a [4]byte) netip.Addr { return netip.AddrFrom4(a) }

func linkStateIDFromRouterID(id types.RouterID) types.LinkStateID { return types.LinkStateID(id) }

func routerIDFromLinkStateID(id types.LinkStateID) types.RouterID { return types.RouterID(id) }

func compareVertexID(a, b VertexID) int {
	if a.Kind != b.Kind {
		if a.Kind < b.Kind {
			return -1
		}
		return 1
	}
	if a.Kind == VertexRouter {
		return compare4(a.Router, b.Router)
	}
	return compare4(a.Network, b.Network)
}

func compare4[A ~[4]byte](a, b A) int {
	for i := range 4 {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}
