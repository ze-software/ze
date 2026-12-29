// Design: docs/architecture/rib/unified-locrib.md -- candidate and path model
// RFC: standards/rfc/short/rfc7999.md -- Section 2, the discard action RouteType carries
// Related: entry.go -- Entry holds the per-prefix PathGroup these Paths live in
// Related: ../routetype/routetype.go -- the forwarding actions RouteType names

package locrib

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/nexthop"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

// NextHop is the forwarding target a Path's equal-cost group is built from. It
// is the leaf-package type, not a second declaration: the best-change event
// contract carries the same value, and neither package may depend on the other.
type NextHop = nexthop.NextHop

// ECMPMember is one selected sibling's target and forwarding metadata. Labels
// follow Path's immutable producer-storage contract; a consumer retaining an
// owned value MUST copy them. Its zero value names no forwarding target.
// NextHop remains comparable for target membership and dependency tracking.
// NextHopTableID is the member's own Path.NextHopTableID: one address looked up
// in two tables is two targets.
type ECMPMember struct {
	NextHop
	Labels         []uint32
	SRv6SID        netip.Addr
	NextHopTableID uint32
}

// Path is one route option for a single (family, prefix), contributed by one
// source (protocol + instance). Value-typed and self-contained so copies
// cross component boundaries without pointer aliasing per rules/memory.md.
//
// Cross-protocol best-path is resolved by AdminDistance first (lower wins),
// then Metric (lower wins). Within-protocol tiebreakers (e.g. BGP RFC 4271
// §9.1.2.2) are applied by the producing protocol before it publishes its
// best Path here -- Loc-RIB never sees the internal candidate list of any
// single protocol.
//
// The type is called Path (rather than Candidate) because each entry here
// represents one already-selected best path per (source, instance) pair;
// Loc-RIB arbitrates across sources, not across raw candidates within one.
type Path struct {
	// Source is the numeric protocol identity (registered via
	// redistevents.RegisterProtocol). Zero is ProtocolUnspecified and
	// marks an invalid path.
	Source redistevents.ProtocolID

	// Instance is a within-protocol identifier used to distinguish multiple
	// route advertisements from the same protocol for the same prefix.
	// Examples: 0 for BGP, whose RIB elects one best path per prefix across
	// every peer and ADD-PATH path before mirroring it here; a process-ID
	// for OSPF; 0 for kernel and connected. Upsert replaces on (Source,
	// Instance) match.
	Instance uint32

	// NextHop is the IP address the FIB should forward to. The zero Addr
	// means "directly connected" or "reject" depending on protocol.
	NextHop netip.Addr

	// Interface is the name of the outgoing interface for NextHop, for a
	// producer that forwards out a named device rather than to a gateway a
	// route lookup finds. Empty when the address alone names the next-hop.
	// Link-state protocols also name the device for an on-link adjacency.
	// The FIB resolves the name to a kernel ifindex; the Loc-RIB carries the
	// name because an ifindex is not stable across a device replacement.
	//
	// Carry-through metadata on the Labels contract: EXCLUDED from key(), so a
	// source that moves a prefix to another device is the same path updated,
	// and IS compared by Equal, because the FIB must observe the move.
	Interface string

	// OnLink means the protocol has established direct link-layer reachability
	// to NextHop on Interface, even outside the interface's IP subnet. The
	// resolver MUST NOT replace this adjacency with a recursively resolved hop.
	// Excluded from key(), compared by Equal so changes reach the FIB.
	OnLink bool

	// Weight is this next-hop's share of a weighted multipath group, as the
	// operator declared it. Zero means the producer states no weight, and the
	// FIB then gives every member an equal share. Set together with ECMP by a
	// producer whose one route names several weighted next-hops.
	//
	// Carry-through metadata, excluded from key(), compared by Equal: a reweight
	// with an unchanged next-hop set is a change the kernel must see.
	Weight uint8

	// AdminDistance is the rank the Loc-RIB gave this path: lower wins across
	// protocols. The RIB OWNS it. Every insert, and every Reselect after the
	// declaration `rib { distance { } }` changes, overwrites it with
	// resolvedDistance (distance.go), so a producer's value here is discarded.
	// A producer states no protocol-wide distance; it reads this field only on a
	// Path the RIB handed back (Best, Lookup, LPM, a Change).
	AdminDistance uint8

	// DistanceOverride is this one route's own distance, which wins over the
	// distance declared for its protocol. It is meaningful only when
	// HasDistanceOverride is set, because 0 is a real distance (the best one).
	// The static plugin is the producer: a route that names `distance` in its
	// config. Compared by Equal, so changing it re-programs the FIB.
	DistanceOverride    uint8
	HasDistanceOverride bool

	// Metric is the per-protocol tiebreaker when AdminDistance ties. Lower
	// wins. Semantics are protocol-defined (BGP MED, OSPF cost, hop count).
	Metric uint32

	// Labels is the MPLS label stack to impose toward NextHop (outermost
	// first), for label-carrying sources such as BGP labeled-unicast (SAFI 4).
	// Empty for a plain IP route. A BGP path keeps Implicit NULL (3) as it was
	// received, and the system RIB drops it from what it sends the FIB (RFC 3032
	// Section 2.1). The producer builds a fresh slice per
	// best-path change and does not mutate it afterward, so it is shared (not
	// copied) into the Loc-RIB and on to the FIB, the same as the event-bus
	// BestChange path.
	Labels []uint32

	// PathMTU is the minimum downstream frame payload MTU carried by an
	// ingress tunnel route (such as an RSVP-TE ingress LSP), including any
	// imposed MPLS label stack. Zero means unset (use the output device MTU).
	//
	// Carry-through metadata on the Labels contract: EXCLUDED from key() and
	// from best-path arbitration (AdminDistance then Metric), and compared by
	// Equal so a PathMTU-only change re-programs the FIB.
	PathMTU uint32

	// NextHopTableID is the route table NextHop is looked up in. Zero means the
	// table of the store that holds the path, so a producer that never sets it
	// resolves its next hop beside its route; Insert stores that table's own
	// number as zero. It applies to every target of the
	// path, the members of ECMP included. The Loc-RIB does not judge the number:
	// a producer that takes one from outside Ze MUST pass it through
	// networkinstance.ValidateRouteTable first.
	//
	// Carry-through metadata on the Labels contract: EXCLUDED from key(), so a
	// source that moves a route's next hop to another table updates its one
	// path, and compared by Equal, because the resolved gateway can move.
	NextHopTableID uint32

	// SRv6SID is the Service SID selected from the route's Prefix-SID
	// attribute. It is forwarding metadata, like Labels, and MUST survive
	// local changes, replay and the forked route-install transport.
	SRv6SID netip.Addr

	// IsEBGP marks a BGP-sourced path learned from an external peer. Like
	// Labels, it is carry-through metadata: Loc-RIB never uses it for
	// arbitration (selection is AdminDistance then Metric). The producing BGP
	// RIB sets it from the peer ASN relationship, and sysrib reads it to key
	// its own distance override by protocol type ("ebgp"/"ibgp") without
	// re-deriving the class from the (operator-overridable) AdminDistance.
	// False for non-BGP sources. Excluded from Equal/key: a single
	// (Source, Instance) cannot change its eBGP/iBGP class because a peer's
	// ASN relationship is fixed.
	IsEBGP bool

	// IsBGP identifies a BGP route whose received AIGP metric participates in
	// recursive distance computation. Absence is distinct from zero and makes
	// AIGP next-hop-self propagation invalid.
	IsBGP       bool
	AIGP        uint64
	AIGPPresent bool

	// MetricRecursive means a non-BGP route's Metric is not an interior
	// distance: follow NextHop instead. Static routes without an outgoing
	// interface require this resolution; an IGP route's Metric is terminal.
	MetricRecursive bool

	// BackupNextHop is a pre-computed fast-reroute backup next-hop for NextHop
	// (an IP fast-reroute alternate). sysrib forwards it to the FIB writer, which
	// does not program it yet: the Linux kernel has no standby multipath member.
	// It is generic carry-through metadata: an invalid Addr means "no
	// backup". Like Labels it is EXCLUDED from key() and from best-path
	// arbitration (arbitration stays AdminDistance then Metric), so a source's
	// backup can never change which path wins. It IS compared by Equal so a
	// backup-only change re-programs the FIB (the same contract as Labels: a
	// change the FIB must observe is in Equal, not in the arbitration key).
	BackupNextHop netip.Addr

	// BackupInterface and BackupOnLink are BackupNextHop's outgoing device and
	// on-link flag, on the contract Interface and OnLink hold for NextHop: an
	// alternate across an unnumbered link has a gateway outside every prefix of
	// its device, and the kernel refuses that gateway without the flag.
	// Carry-through metadata, excluded from key() and compared by Equal.
	BackupInterface string
	BackupOnLink    bool

	// BackupRepairLabels is the MPLS repair label stack to impose toward
	// BackupNextHop (outermost first), for a Segment-Routing repair tunnel
	// (TI-LFA). Empty for a plain IP backup. Built once per best-path change and
	// shared, not mutated, exactly like Labels.
	BackupRepairLabels []uint32

	// ECMP carries this best Path's own equal-cost multipath next-hops, for a
	// source that arbitrates ONE best across many candidates (BGP multipath:
	// best-path selection picks one winner across peers, so the equal-cost
	// siblings never enter the PathGroup as separate Paths the way IS-IS/OSPF
	// insert one Path per next-hop; the static plugin does the same, because one
	// configured route names its whole next-hop set). siblingNextHops returns
	// this set directly when present; intra-source producers leave it nil and
	// let the PathGroup scan compute their siblings. EXCLUDED from key() and
	// Equal (an ECMP-set change is detected by the selected sibling comparison,
	// not best identity), so it never affects arbitration. Built once per
	// best-path change, shared not mutated, exactly like Labels.
	ECMP []NextHop

	// RouteType is the forwarding action the FIB programs for this path: an
	// ordinary next-hop, or a discard. The zero value is "unset" and the FIB
	// installs an ordinary route, so a producer that never sets it is unchanged.
	//
	// Carry-through metadata, on the same contract as Labels and BackupNextHop.
	// EXCLUDED from key(), because a source re-advertising a prefix with a new
	// forwarding action is the same path updated rather than a second one. It IS
	// compared by Equal, because the FIB must observe the change. A prefix that
	// becomes a discard with an unchanged next-hop is otherwise suppressed as a
	// no-op, and keeps forwarding.
	//
	// BGP sets it for two routes: a BLACKHOLE-tagged prefix a peer is authorized
	// for, on a session where the operator agreed to honor it (RFC 7999
	// Section 2), and an aggregate this router made (RFC 9774 Section 6.3).
	RouteType routetype.Type

	// LocalAggregate marks the route this router made by aggregating more
	// specific ones. While such a path is valid and not hidden, no other path
	// of its Source is selected for the prefix, whatever the distances and
	// metrics say (selectBest). Against another source it ranks as any path.
	// RouteType cannot say this: a BLACKHOLE route a peer sent discards too.
	//
	// Excluded from key(), compared by Equal: selectBest reads it, so a path that
	// gains or loses the mark can change which path is selected.
	LocalAggregate bool

	// Tag is the route's administrative tag: an OSPF external route tag, or a
	// static route's `tag` leaf. It is meaningful only when HasTag is set,
	// because 0 is a real tag. An import chain may read it and may replace it
	// (internal/core/rib/policy).
	//
	// Carry-through metadata: EXCLUDED from key(), so a source re-advertising a
	// prefix with a new tag updates its one path, and compared by Equal, so the
	// change re-runs the import chains and reaches consumers.
	Tag    uint32
	HasTag bool

	// Level is the IS-IS level of the route IS-IS already selected; zero means
	// the path carries no level. IS-IS resolves level preference inside SPF and
	// publishes one path per prefix, so an import chain that reads the level
	// never changes which level IS-IS prefers.
	// Excluded from key(), compared by Equal, on the Tag contract.
	Level ribpolicy.ISISLevel

	// OSPFRouteType is the OSPF path type (intra-area, inter-area, external 1
	// or 2, NSSA 1 or 2) of the route OSPF already selected; zero means the
	// path carries none. It is not RouteType, the forwarding action.
	// Excluded from key(), compared by Equal, on the Tag contract.
	OSPFRouteType ribpolicy.OSPFRouteType

	// Hidden means an import chain rejected the path. The RIB OWNS it, as it
	// owns AdminDistance: every insert, and every Reselect, overwrites it from
	// the published policy (admit, policy.go), so a producer's value here is
	// discarded. A hidden path is stored, so Lookup, Inspect and Iterate list
	// it, but selectBest and siblingNextHops skip it, so Best, LPM and a Change
	// never carry one. Compared by Equal, excluded from key().
	Hidden bool

	// HiddenBy names the chain that hid the path, the source's own chain or
	// the central one, so `show rib` (a hidden row's `attributes.hidden-by`)
	// and the rejection counter say which chain to relax. ChainRoleUnspecified exactly when Hidden is false.
	// Owned by the RIB like Hidden (admit). Compared by Equal, excluded from
	// key().
	HiddenBy ribpolicy.ChainRole

	// Stale means the source held the path in the previous run of Ze and has not
	// selected it again in this one: the forwarding plane still holds its route.
	// The RIB OWNS it, so a producer's value here is discarded: InsertStale sets
	// it, and every other insert clears it. Reselect keeps it. Selection and the
	// forwarding members do not read it, so a stale path competes as any other.
	//
	// Compared by Equal, excluded from key(): a fresh path takes the place of the
	// stale one, and consumers MUST see that even when nothing else moved,
	// because the route they left alone in the kernel then needs its refresh.
	Stale bool

	// original keeps the producer's own values of the fields an import chain
	// may set, so every evaluation starts from them rather than from an earlier
	// evaluation's result (admit, policy.go). Written only by admit; EXCLUDED
	// from Equal, because consumers see only the values in effect.
	original producerValues
}

// Valid reports whether p can be selected as a best path. An invalid Path is
// never returned by (*Manager).Best.
func (p Path) Valid() bool {
	return p.Source != redistevents.ProtocolUnspecified
}

// Equal reports whether two Paths are identical for change detection: every
// selection field, the outgoing interface and weight, the MPLS label stack,
// the path MTU, the next-hop table, the forwarding action, the tag, level and
// OSPF route type the import chains read, the hidden flag, the stale mark, and
// the mark of an aggregate this router made. The producer's original values are not compared: consumers see only the values in effect. Required because Path
// has a slice field (Labels) and cannot be compared with ==/!=. Without the
// label comparison a relabel is missed: same next hop, new label. Without the
// RouteType comparison a prefix turning into a discard with an unchanged
// next-hop is missed the same way.
func (p Path) Equal(q Path) bool {
	return p.Source == q.Source &&
		p.Instance == q.Instance &&
		p.NextHop == q.NextHop &&
		p.Interface == q.Interface &&
		p.OnLink == q.OnLink &&
		p.Weight == q.Weight &&
		p.AdminDistance == q.AdminDistance &&
		p.DistanceOverride == q.DistanceOverride &&
		p.HasDistanceOverride == q.HasDistanceOverride &&
		p.Metric == q.Metric &&
		p.PathMTU == q.PathMTU &&
		p.NextHopTableID == q.NextHopTableID &&
		p.IsBGP == q.IsBGP &&
		p.AIGP == q.AIGP &&
		p.AIGPPresent == q.AIGPPresent &&
		p.MetricRecursive == q.MetricRecursive &&
		p.SRv6SID == q.SRv6SID &&
		p.BackupNextHop == q.BackupNextHop &&
		p.BackupInterface == q.BackupInterface &&
		p.BackupOnLink == q.BackupOnLink &&
		p.RouteType == q.RouteType &&
		p.Tag == q.Tag &&
		p.HasTag == q.HasTag &&
		p.Level == q.Level &&
		p.OSPFRouteType == q.OSPFRouteType &&
		p.Hidden == q.Hidden &&
		p.HiddenBy == q.HiddenBy &&
		p.Stale == q.Stale &&
		p.LocalAggregate == q.LocalAggregate &&
		slices.Equal(p.Labels, q.Labels) &&
		slices.Equal(p.BackupRepairLabels, q.BackupRepairLabels)
}

// key returns the (Source, Instance) identity used to dedup a Path within an
// Entry. Two Paths with the same key are the same source re-advertising;
// Insert replaces in place.
func (p Path) key() pathKey {
	return pathKey{source: p.Source, instance: p.Instance}
}

type pathKey struct {
	source   redistevents.ProtocolID
	instance uint32
}
