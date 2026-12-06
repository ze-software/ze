// Design: docs/architecture/core-design.md -- ECMP grouping
// Related: sysrib.go -- recomputeForwarding renders authority-selected members.

package sysrib

import (
	"cmp"
	"net/netip"
	"slices"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/nexthop"
)

// forwardingPath is one next-hop a prefix can be forwarded over, with
// everything that belongs to THAT path: where the packet goes, out of which
// device, what share of the group it takes, and what the path imposes on it.
//
// The split it names is the one a FIB entry is built from. A path field
// belongs to the route that owns the NEXT-HOP, which is the winner for an
// ordinary entry and the promoted member when the winner's gateway resolves to
// nothing. Everything else belongs to the PREFIX -- the protocol credited with
// it, the forwarding action, the metric, the fast-reroute alternate the
// winner's protocol computed for it -- and comes from the winner whichever
// path carries the traffic (fibimport.go, fibChange).
//
// A field added to sysribevents.BestChangeEntry belongs to one side or the
// other, and adding it to this struct or to fibChange's route fields IS that
// decision. Enumerating the path fields at the promotion instead was the MPLS
// misforward in plan/journal/helper-bypassed-by-an-open-coded-copy.md: the
// list was correct for the two fields it named and silently wrong for the
// three it did not.
//
// The embedded ECMPPath is the part a group MEMBER carries on the wire. The
// SID is not on it: a FIB backend programs one SID for the entry, so a member
// that owns one can only carry it by being promoted to the primary next-hop.
type forwardingPath struct {
	sysribevents.ECMPPath
	srv6SID  netip.Addr
	protocol string
}

// routePath is the forwarding path a route names for itself. nextHop is the
// address the FIB programs, which is the direct address the resolver proved
// where it proved one, and the route's own gateway where there was nothing to
// resolve or the resolver proved nothing.
func routePath(route *protocolRoute, nextHop netip.Addr) forwardingPath {
	path := sysribevents.ECMPPath{
		NextHop:   nextHop,
		Interface: route.nextHopInterface,
		OnLink:    route.nextHopOnLink,
		Weight:    route.nextHopWeight,
		Labels:    route.labels,
	}
	return forwardingPath{ECMPPath: path, srv6SID: route.srv6SID, protocol: route.protocol}
}

// memberPath is the forwarding path of one equal-cost group member: the route
// that produced it, over the target the member names rather than the route's
// own. A member's share is rendered for the FIB here, because a group member
// with no stated share takes an equal one (ecmpWeight).
func memberPath(route *protocolRoute, nextHop netip.Addr, iface string, weight uint8, onLink bool) forwardingPath {
	path := sysribevents.ECMPPath{
		NextHop:   nextHop,
		Interface: iface,
		OnLink:    onLink,
		Weight:    ecmpWeight(weight),
		Labels:    route.labels,
	}
	return forwardingPath{ECMPPath: path, srv6SID: route.srv6SID, protocol: route.protocol}
}

// siblingPath reads the target and its aligned metadata together. Explicit
// sets on one producer Path share that Path's metadata; separately inserted
// selected siblings retain the metadata each member owns, including an empty
// stack or SID that differs from the winner's.
func siblingPath(route *protocolRoute, index int) forwardingPath {
	hop := route.ecmpNextHops[index]
	path := memberPath(route, hop.Addr, hop.Interface, hop.Weight, hop.OnLink)
	path.protocol = siblingProtocol(route, index)
	if route.ecmpMetadata != nil {
		path.Labels = route.ecmpMetadata[index].labels
		path.srv6SID = route.ecmpMetadata[index].sid
	}
	return path
}

// siblingProtocol resolves ownership independently of the rendered target.
// Nil metadata is the producer's explicit same-source set; captured selected
// metadata carries the authority's numeric member source.
func siblingProtocol(route *protocolRoute, index int) string {
	if route.ecmpMetadata == nil {
		return route.protocol
	}
	source := route.ecmpMetadata[index].source
	if source == redistevents.ProtocolUnspecified {
		return route.protocol
	}
	return redistevents.ProtocolName(source)
}

// ecmpPaths renders a collected group as the wire form a FIB entry carries.
func ecmpPaths(paths []forwardingPath) []sysribevents.ECMPPath {
	if len(paths) == 0 {
		return nil
	}
	wire := make([]sysribevents.ECMPPath, len(paths))
	for i, path := range paths {
		wire[i] = path.ECMPPath
	}
	return wire
}

// The daemon supplies complete forwarding membership from its authoritative
// group, including cross-source members. Both local capture and projection
// retain each target's ownership and metadata before this collector runs.

// ecmpCollect gathers all routes for a prefix that are equal-cost to the
// winner (same effective priority and metric). It includes both INTER-protocol
// equal-cost routes (other protocols in protocols at the same priority/metric)
// and the winner's INTRA-protocol equal-cost siblings (winner.ecmpNextHops, the
// Loc-RIB path-group expansion for protocols like IS-IS that insert one Path per
// next-hop; isis-9, umbrella A-2). Returns nil when no sibling next-hop exists.
// The winner's own next-hop is NOT included (it stays in BestChangeEntry.NextHop).
//
// A member from a protocol `rib { fib-withhold }` names is left out. A member is
// programmed exactly as the winner is, so keeping it would forward traffic over
// the gateway of a protocol the operator declined, which is the one thing the
// setting exists to prevent. The winner's own siblings carry the winner's
// protocol, so one test covers both loops.
//
// REQUIRES: the caller holds s.mu. The permission read takes fibMu, which is
// the lock order every caller of this package uses (mu, then fibMu).
func (s *sysRIB) ecmpCollect(protocols map[string]*protocolRoute, winner *protocolRoute) []forwardingPath {
	if !s.fibPermitted(winner.protocol) {
		// The winner is not programmed either, so the group has no member to
		// carry. recordWithheldWinner stores what this returns and emits
		// nothing, and the sweep recomputes the group when the winner is
		// permitted again.
		return nil
	}
	return s.ecmpGroup(protocols, winner, s.fibPermitted)
}

// ecmpRIBGroup gathers the equal-cost group as SELECTION holds it, with no FIB
// permission filter. It is the view `show rib` and `show ecmp-groups` report:
// both name the RIB, and a withheld route is not a dropped route, so an
// operator reading them sees the paths that competed for the prefix whether or
// not any of them is programmed. What the FIB holds is the emitted state, and
// ecmpCollect is what produces that.
//
// REQUIRES: the caller holds s.mu.
func (s *sysRIB) ecmpRIBGroup(protocols map[string]*protocolRoute, winner *protocolRoute) []forwardingPath {
	return s.ecmpGroup(protocols, winner, everyProtocol)
}

// everyProtocol is the membership test that filters nothing. It names the RIB
// view at the call site, so a reader of ecmpRIBGroup does not have to decide
// what a bare `true` there would have meant.
func everyProtocol(string) bool { return true }

// ecmpGroup walks the equal-cost members of a prefix and keeps the ones permits
// accepts. It holds the membership rules -- same priority, same metric, a named
// target, the winner excluded -- once, so the FIB view and the RIB view cannot
// disagree about what a group MEMBER is.
//
// REQUIRES: the caller holds s.mu. A permits that reads the permission set
// takes fibMu, which is the lock order every caller of this package uses.
func (s *sysRIB) ecmpGroup(protocols map[string]*protocolRoute, winner *protocolRoute,
	permits func(protocol string) bool) []forwardingPath {
	var paths []forwardingPath
	for _, route := range protocols {
		if route == winner {
			continue
		}
		if route.priority != winner.priority {
			continue
		}
		if route.metric != winner.metric {
			continue
		}
		if !namesATarget(route.nextHop, route.nextHopInterface) {
			continue
		}
		if !permits(route.protocol) {
			continue
		}
		paths = append(paths, memberPath(route, route.nextHop, route.nextHopInterface, route.nextHopWeight, route.nextHopOnLink))
	}
	// Intra-protocol equal-cost siblings of the winner (same source, same
	// admin distance + metric, different next-hop), recovered from the Loc-RIB
	// path-group. The target and metadata belong to that selected member.
	for i, nh := range winner.ecmpNextHops {
		if !namesATarget(nh.Addr, nh.Interface) {
			continue
		}
		if sameTarget(nh, winner) {
			if siblingProtocol(winner, i) == winner.protocol {
				continue
			}
		}
		if !permits(siblingProtocol(winner, i)) {
			continue
		}
		paths = append(paths, siblingPath(winner, i))
	}
	return finishECMP(paths)
}

// ecmpWeight renders a producer's declared share for the FIB. A producer that
// states no weight sends zero, and every member of the group then takes an equal
// share -- which the FIB spells as 1, the value every group carried before a
// producer could state one. Mapping it here rather than at each call site keeps
// an unweighted group byte-identical for the protocols this arbitration does not
// otherwise touch.
func ecmpWeight(declared uint8) uint8 {
	if declared == 0 {
		return 1
	}
	return declared
}

// namesATarget reports whether a next-hop names somewhere to forward to: a
// gateway address, an outgoing device, or both. A member that names neither is
// not a next-hop and never enters a multipath group.
func namesATarget(addr netip.Addr, iface string) bool {
	return addr.IsValid() || iface != ""
}

// sameTarget reports whether a sibling next-hop is the winner's own. The winner
// stays in BestChangeEntry.NextHop, so the group lists the others; a device-only
// next-hop is told apart by its device, because its address is invalid on both
// sides and would otherwise compare equal to every other device-only sibling.
func sameTarget(nh nexthop.NextHop, winner *protocolRoute) bool {
	return nh.Addr == winner.nextHop && nh.Interface == winner.nextHopInterface
}

// finishECMP sorts, dedups and bounds a collected group. Both collectors end
// this way, so the ordering the FIB sees does not depend on which one ran.
func finishECMP(paths []forwardingPath) []forwardingPath {
	if len(paths) == 0 {
		return nil
	}
	slices.SortFunc(paths, func(a, b forwardingPath) int { return ecmpPathCompare(a.ECMPPath, b.ECMPPath) })
	paths = dedupECMP(paths)
	if len(paths) > sysribevents.MaxECMPPaths-1 {
		paths = paths[:sysribevents.MaxECMPPaths-1]
	}
	return paths
}

// backupPaths returns the winner's fast-reroute backup as a DEDICATED next-hop
// list (never merged into ecmpCollect). A backup is used only on primary
// failure; ECMP siblings load-share. Nil when the route has no backup.
func backupPaths(route *protocolRoute) []sysribevents.ECMPPath {
	if route == nil || !route.backupNextHop.IsValid() {
		return nil
	}
	return []sysribevents.ECMPPath{{
		NextHop:   route.backupNextHop,
		Interface: route.backupInterface,
		OnLink:    route.backupOnLink,
		Weight:    1,
		Labels:    route.backupLabels,
	}}
}

// dedupKey is the identity of one member of a multipath group: the gateway and
// the outgoing device together. The device is part of it because a route may
// name several device-only next-hops, whose addresses are all invalid.
type dedupKey struct {
	addr  netip.Addr
	iface string
}

// dedupECMP removes duplicate next-hops from a sorted ECMP slice, keeping the
// first occurrence. A next-hop can appear both as an inter-protocol route and an
// intra-protocol sibling; the kernel multipath must list it once. Two members
// are the same next-hop only when their gateway AND their device agree.
func dedupECMP(paths []forwardingPath) []forwardingPath {
	if len(paths) <= 1 {
		return paths
	}
	key := func(p forwardingPath) dedupKey {
		return dedupKey{addr: p.NextHop, iface: p.Interface}
	}
	out := paths[:1]
	for _, p := range paths[1:] {
		if key(p) != key(out[len(out)-1]) {
			out = append(out, p)
		}
	}
	return out
}

// ecmpChanged reports whether two ECMP path sets differ. It compares the FULL
// path (next-hop, weight, and label stack), not the next-hop alone: a relabel
// of the same multipath (identical next-hops, new MPLS label stack) MUST be
// treated as a change so the kernel's stale label stack is replaced. Comparing
// next-hops only silently dropped relabels (isis-9 ECMP). The two slices are
// already next-hop-sorted by ecmpCollect / ecmpCollectResolved, but ecmpChanged
// sorts defensive copies so it does not depend on caller ordering.
func ecmpChanged(a, b []sysribevents.ECMPPath) bool {
	if len(a) != len(b) {
		return true
	}
	if len(a) == 0 {
		return false
	}
	sa := slices.Clone(a)
	sb := slices.Clone(b)
	slices.SortFunc(sa, ecmpPathCompare)
	slices.SortFunc(sb, ecmpPathCompare)
	for i := range sa {
		if !ecmpPathEqual(sa[i], sb[i]) {
			return true
		}
	}
	return false
}

// ecmpPathCompare orders ECMP paths by next-hop, then outgoing device, then
// weight, then label stack, giving a stable total order so two equal sets sort
// identically. The device is compared before the weight so that device-only
// members, whose addresses are all invalid, still sort apart from each other.
func ecmpPathCompare(a, b sysribevents.ECMPPath) int {
	if c := a.NextHop.Compare(b.NextHop); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Interface, b.Interface); c != 0 {
		return c
	}
	if a.OnLink != b.OnLink {
		if a.OnLink {
			return -1
		}
		return 1
	}
	if a.Weight != b.Weight {
		if a.Weight < b.Weight {
			return -1
		}
		return 1
	}
	return slices.Compare(a.Labels, b.Labels)
}

// ecmpPathEqual reports whether two ECMP paths are identical in next-hop,
// outgoing device, weight, and label stack.
func ecmpPathEqual(a, b sysribevents.ECMPPath) bool {
	return a.NextHop == b.NextHop && a.Interface == b.Interface &&
		a.OnLink == b.OnLink && a.Weight == b.Weight && slices.Equal(a.Labels, b.Labels)
}
