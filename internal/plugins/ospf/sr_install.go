// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing reception->install
// driver. Reads remote SR capabilities (RI LSAs) and Prefix-SIDs (Extended Prefix
// LSAs) from the LSDB, computes each outgoing label from the SPF NEXT-HOP router's
// advertised SRGB (RFC 8665 §5: the pushed/swapped label is
// SRGB(next-hop).Label(index)), applies the NP/E PHP/Explicit-NULL rules ONLY when
// the next-hop router itself advertised the SID (this node is the penultimate hop),
// with that router's own flags whether or not the best path ends at it, and swaps
// unconditionally at a transit hop, and decides PHP for a Mapping Server SID
// (M-Flag) from the route type and A-Flag advertisers.
//
// Primary ingress pushes are attached directly onto spf.RouteEntry.Labels before
// Installer.Apply (attachPrimaryLabels -> locrib.Path.Labels, in-process and forked).
// The post-SPF hook (installRoutes) emits only AF_MPLS transit swap/pop entries on
// mpls-fib toward the SPF next-hop and withdraws stale transit in-labels
// idempotently. Shared logic; only the LSDB carriage the maps are built from differs
// by address family.
// RFC: standards/rfc/short/rfc8665.md -- §5 outgoing label
// RFC: standards/rfc/short/rfc8666.md -- §6 outgoing label
// RFC: standards/rfc/short/rfc3032.md -- §2.1 Implicit NULL never appears on wire

package ospf

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// srNextHop is one resolved SPF next-hop: the next-hop address plus the Router ID
// at the far end of the first hop (the SPF next-hop router). The label source is
// this router's SRGB (RFC 8665 §5), and the NP/E/M rules apply only when it equals
// the SID originator (penultimate hop).
type srNextHop struct {
	Addr   netip.Addr
	Router types.RouterID
}

// srRoute is the slim SPF route view the installer needs: the destination prefix,
// its advertising router (originator), its path type, the resolved next-hops, and the
// routers whose Extended Prefix TLV for this prefix carries the A-Flag with a route
// type of the same class (inter-area, or external). Type and Attached decide PHP for a
// Mapping Server Prefix-SID (M-Flag set), whose NP and E flags are ignored.
type srRoute struct {
	Prefix   netip.Prefix
	Origin   types.RouterID
	Type     ospfspf.RouteType
	NextHops []srNextHop
	Attached []types.RouterID
}

// srRemotePrefixSID is a Prefix-SID received for one prefix, with its originator
// and a Duplicate marker (RFC 8665 §5: multiple Prefix-SIDs for the same prefix,
// topology and algorithm are all ignored). Also lists every other router whose own
// surviving Prefix-SID binds the same SID to the prefix (an anycast prefix, or ABRs
// propagating one Prefix-SID), each with the flags that router advertised, so the
// installer can apply a next hop's own flags whichever advertiser the best path reaches.
type srRemotePrefixSID struct {
	Originator types.RouterID
	SID        sr.PrefixSID
	Also       []srPrefixSIDAdvertisement
	Duplicate  bool
}

// srPrefixSIDAdvertisement is one router's own Prefix-SID for a prefix.
type srPrefixSIDAdvertisement struct {
	Router types.RouterID
	SID    sr.PrefixSID
}

// advertisedBy returns the Prefix-SID router itself advertised for the prefix, and false
// when router advertised none that survived the duplicate rules.
func (rs *srRemotePrefixSID) advertisedBy(router types.RouterID) (sr.PrefixSID, bool) {
	if router == rs.Originator {
		return rs.SID, true
	}
	for _, adv := range rs.Also {
		if adv.Router == router {
			return adv.SID, true
		}
	}
	return sr.PrefixSID{}, false
}

// srInstaller programs SR MPLS forwarding for one address family. It tracks the
// transit in-label installed per FEC so a FEC no longer present can be withdrawn.
type srInstaller struct {
	fib          *srFIB
	af           string
	explicitNull uint32
	active       map[netip.Prefix]uint32 // FEC -> transit in-label (0 = none)
}

// srForwardingStatus names the outcome of resolving one next-hop's SR outgoing
// label so callers distinguish a resolved label, a non-SR skip, and an SRGB
// index-out-of-range error explicitly.
type srForwardingStatus uint8

const (
	srForwardUnspecified srForwardingStatus = iota
	srForwardOK
	srForwardSkip
	srForwardOutOfRange
)

func newSRInstaller(fib *srFIB, af string, explicitNull uint32) *srInstaller {
	return &srInstaller{fib: fib, af: af, explicitNull: explicitNull, active: make(map[netip.Prefix]uint32)}
}

// attachPrimaryLabels populates RouteEntry.Labels on each selected SPF route
// from remote Prefix-SIDs and SR capabilities right before Loc-RIB installation.
// Each route's Labels slice is aligned with NextHops:
//   - ActionKeep         -> []uint32{outLabel}
//   - ActionExplicitNull -> []uint32{explicitNull}
//   - ActionPHP          -> nil (plain IP, RFC 3032 Section 2.1)
//
// Routes with no applicable primary SR label leave Labels nil so the route is
// installed as plain IP.
func (s *srInstaller) attachPrimaryLabels(
	routes []ospfspf.RouteEntry,
	attached map[srAttachKey][]types.RouterID,
	prefixSIDs map[netip.Prefix]srRemotePrefixSID,
	remoteCaps map[types.RouterID]sr.SRGB,
	algos map[types.RouterID][]uint8,
) {
	installedPush := 0
	for i := range routes {
		r := &routes[i]
		r.Labels = nil
		if !r.Prefix.IsValid() {
			continue
		}
		if len(r.NextHops) == 0 {
			continue
		}
		rs, ok := prefixSIDs[r.Prefix]
		if !ok {
			continue
		}
		if rs.Duplicate {
			continue
		}
		// RFC 8665 §5 / RFC 8666 §6: only Algorithm 0 is computed and must be
		// advertised by the originator.
		if rs.SID.Algorithm != 0 {
			continue
		}
		if !sr.HasAlgorithm(algos[rs.Originator], 0) {
			continue
		}
		srr := srRoute{Prefix: r.Prefix, Origin: r.Origin, Type: r.Type}
		if r.Type != ospfspf.RouteIntraArea && attached != nil {
			srr.Attached = attached[srAttachKey{prefix: r.Prefix, external: r.Type != ospfspf.RouteInterArea}]
		}
		var labels [][]uint32
		for j, nh := range r.NextHops {
			if !nh.Addr.IsValid() {
				continue
			}
			outLabel, action, status := s.resolveForwarding(&srr, rs, srNextHop{Addr: nh.Addr, Router: nh.Router}, remoteCaps)
			if status != srForwardOK {
				continue
			}
			// RFC 3032 Section 2.1: "A value of 3 represents the 'Implicit NULL
			// Label'. This is a label that an LSR may assign and distribute, but
			// which never actually appears in the encapsulation." For ActionPHP,
			// OutgoingLabel returns impose=false so Labels[j] remains nil.
			label, impose := sr.OutgoingLabel(outLabel, action, s.explicitNull)
			if !impose {
				continue
			}
			if labels == nil {
				labels = make([][]uint32, len(r.NextHops))
			}
			labels[j] = []uint32{label}
			installedPush++
		}
		r.Labels = labels
	}
	srMetrics.Load().observeLabelsInstalled(s.af, "push", installedPush)
}

// installRoutes computes and installs AF_MPLS transit SR forwarding (OpSwap and
// OpPop for this node's own SID in-label) for the current SPF routes and withdraws
// any transit in-label that is no longer active. Primary ingress pushes ride
// RouteEntry.Labels -> locrib.Path.Labels rather than mpls-fib. remoteCaps maps an
// originator to its advertised SRGB; algos maps an originator to its advertised
// SR-Algorithm list; mySRGB is this node's SRGB (for the transit swap/pop in-label).
func (s *srInstaller) installRoutes(
	routes []srRoute,
	prefixSIDs map[netip.Prefix]srRemotePrefixSID,
	remoteCaps map[types.RouterID]sr.SRGB,
	algos map[types.RouterID][]uint8,
	mySRGB sr.SRGB,
) {
	if s.active == nil {
		s.active = make(map[netip.Prefix]uint32)
	}
	next := make(map[netip.Prefix]uint32)
	installedSwap := 0
	installedPop := 0
	for _, r := range routes {
		rs, ok := prefixSIDs[r.Prefix]
		if !ok {
			continue
		}
		if rs.Duplicate {
			srMetrics.Load().observeComputeError(s.af, "duplicate")
			continue
		}
		// RFC 8665 §5 / RFC 8666 §6: a Prefix-SID for an algorithm Ze does not compute
		// (only Algorithm 0), or one whose algorithm the originator did not advertise, is
		// recorded but not installed.
		if rs.SID.Algorithm != 0 {
			srMetrics.Load().observeComputeError(s.af, "unknown-algorithm")
			continue
		}
		if !sr.HasAlgorithm(algos[rs.Originator], 0) {
			continue // non-SR / algorithm-not-advertised originator
		}
		// The transit swap/pop in-label is this node's own SID label for the destination.
		var myLabel uint32
		myOK := false
		if !rs.SID.IsLabel {
			myLabel, myOK = mySRGB.Label(rs.SID.Index)
		}
		installedFEC := false
		for _, nh := range r.NextHops {
			outLabel, action, ok := s.forwarding(&r, rs, nh, remoteCaps)
			if !ok {
				continue // next-hop not SR-capable, or index out of its SRGB
			}
			if !myOK {
				continue
			}
			s.fib.installTransitPrefixSID(action, myLabel, outLabel, s.explicitNull, nh.Addr)
			if action == sr.ActionPHP {
				installedPop++
			} else {
				installedSwap++
			}
			installedFEC = true
		}
		if installedFEC {
			next[r.Prefix] = myLabel
		}
	}
	// Withdraw transit in-labels installed on a previous run that are no longer
	// active (or whose local in-label changed after an SRGB update).
	for fec, inLabel := range s.active {
		if nextLabel, still := next[fec]; still && nextLabel == inLabel {
			continue
		}
		if inLabel != 0 {
			s.fib.removeSwap(inLabel)
			s.fib.removePop(inLabel)
		}
	}
	s.active = next
	srMetrics.Load().observeLabelsInstalled(s.af, "swap", installedSwap)
	srMetrics.Load().observeLabelsInstalled(s.af, "pop", installedPop)
}

// forwarding resolves the outgoing label and forwarding action for one SPF next-hop
// toward a received Prefix-SID (RFC 8665 §5 / RFC 8666 §6). The pushed/swapped label
// is computed from the SRGB of the NEXT-HOP router (the far end of the first hop),
// NOT the SID originator: a SID index is global and each hop maps it through its own
// SRGB. The NP/E PHP/Explicit-NULL rules apply ONLY when the next-hop router itself
// advertised the SID for the prefix, and then with the flags IT advertised, whether or not
// the best path ends at it; at a transit hop the label is swapped unconditionally
// (ActionKeep). A Mapping Server SID (M-Flag set) has its NP and E ignored, and
// srMappedSIDAction decides PHP from the route instead. A next-hop that advertised no
// SRGB is not SR-capable (R-13): no install toward it. An out-of-range index yields no
// label.
//
// RFC 8665 Section 5 / RFC 8666 Section 6: "When calculating the outgoing label for the
// prefix, the router MUST take into account, as described below, the E-, NP-, and M-Flags
// advertised by the next-hop router if that router advertised the SID for the prefix.
// This MUST be done regardless of whether the next-hop router contributes to the best
// path to the prefix." advertisedBy finds that router's own advertisement.
func (s *srInstaller) forwarding(r *srRoute, rs srRemotePrefixSID, nh srNextHop, remoteCaps map[types.RouterID]sr.SRGB) (uint32, sr.OutgoingAction, bool) {
	label, action, status := s.resolveForwarding(r, rs, nh, remoteCaps)
	switch status {
	case srForwardOK:
		return label, action, true
	case srForwardOutOfRange:
		srMetrics.Load().observeComputeError(s.af, "index-out-of-range")
		return 0, sr.ActionKeep, false
	case srForwardSkip:
		return 0, sr.ActionKeep, false
	case srForwardUnspecified:
		panic("BUG: srInstaller.forwarding: unspecified forwarding status")
	default:
		panic("BUG: srInstaller.forwarding: invalid forwarding status")
	}
}

// resolveForwarding is the metric-free core of forwarding so attachPrimaryLabels
// and installRoutes share the exact RFC 8665 §5 / RFC 8666 §6 label computation
// without double-counting compute error metrics in a single SPF run.
func (s *srInstaller) resolveForwarding(r *srRoute, rs srRemotePrefixSID, nh srNextHop, remoteCaps map[types.RouterID]sr.SRGB) (uint32, sr.OutgoingAction, srForwardingStatus) {
	own, advertised := rs.advertisedBy(nh.Router)
	if rs.SID.IsLabel {
		// An absolute local label (V=1/L=1) is assigned by its advertiser and is only
		// meaningful where the next-hop is that advertiser (directly attached). Apply the
		// next-hop's own NP/E/M flags; a transit next-hop cannot map an absolute label.
		if !advertised {
			return 0, sr.ActionKeep, srForwardSkip
		}
		return own.Label, sr.OutgoingActionFor(own.Flags), srForwardOK
	}
	srgb, ok := remoteCaps[nh.Router]
	if !ok {
		return 0, sr.ActionKeep, srForwardSkip // next-hop is not SR-capable (R-13)
	}
	if srgb.Empty() {
		return 0, sr.ActionKeep, srForwardSkip // next-hop is not SR-capable (R-13)
	}
	label, ok := srgb.Label(rs.SID.Index)
	if !ok {
		return 0, sr.ActionKeep, srForwardOutOfRange
	}
	// Penultimate hop (the next-hop advertised the SID): apply the PHP/E rules of its own
	// advertisement. RFC 8665 Section 5: "When the M-Flag is set, the NP-Flag and the
	// E-Flag MUST be ignored on reception."
	if advertised {
		if own.Flags.M {
			return label, srMappedSIDAction(r, nh), srForwardOK
		}
		return label, sr.OutgoingActionFor(own.Flags), srForwardOK
	}
	if rs.SID.Flags.M {
		return label, srMappedSIDAction(r, nh), srForwardOK
	}
	// Transit hop: swap the label on unconditionally (ActionKeep).
	return label, sr.ActionKeep, srForwardOK
}

// srMappedSIDAction is the forwarding action toward nh for a Prefix-SID a Mapping Server
// advertised (M-Flag set). The advertiser is not the prefix originator, so its NP and E
// say nothing about the last hop; the route's own type and originator decide. Every case
// the RFC does not list keeps the label, which is also the answer for a route whose type
// is unspecified.
//
// RFC 8665 Section 5: "As the Mapping Server does not specify the originator of a prefix
// advertisement, it is not possible to determine PHP behavior solely based on the Mapping
// Server Advertisement. However, PHP behavior SHOULD be done in the following cases: The
// Prefix is intra-area type and the downstream neighbor is the originator of the prefix.
// The Prefix is inter-area type and the downstream neighbor is an ABR, which is advertising
// prefix reachability and is also generating the Extended Prefix TLV with the A-Flag set
// for this prefix as described in Section 2.1 of [RFC7684]. The Prefix is external type and
// the downstream neighbor is an ASBR, which is advertising prefix reachability and is also
// generating the Extended Prefix TLV with the A-Flag set for this prefix as described in
// Section 2.1 of [RFC7684]." The A-Flag advertisers come from srAttachedAdvertisers.
func srMappedSIDAction(r *srRoute, nh srNextHop) sr.OutgoingAction {
	// Only these Mapping Server PHP relationships pop; all others keep the label.
	//exhaustive:ignore
	switch r.Type {
	case ospfspf.RouteIntraArea:
		if nh.Router == r.Origin {
			return sr.ActionPHP
		}
	case ospfspf.RouteInterArea, ospfspf.RouteExternalType1, ospfspf.RouteExternalType2:
		if slices.Contains(r.Attached, nh.Router) {
			return sr.ActionPHP
		}
	}
	return sr.ActionKeep
}

// withdrawAll withdraws every currently-installed SR forwarding entry (SR disabled
// or the engine stopping).
func (s *srInstaller) withdrawAll() { s.installRoutes(nil, nil, nil, nil, sr.SRGB{}) }

// ---- Engine driver: build the maps from the LSDB and drive the installer ----

// srAttachPrimaryLabels is the pre-install SPF hook (SetPrimaryLabeler). It reads
// remote SR capabilities and Prefix-SIDs from the LSDB and attaches primary
// outgoing Prefix-SID label stacks onto selected RouteEntry values before
// Installer.Apply inserts locrib.Path values (in-process and forked alike).
func (e *engine) srAttachPrimaryLabels(routes []ospfspf.RouteEntry) {
	if e.srInstaller == nil {
		return
	}
	if e.lsdb == nil {
		return
	}
	e.mu.Lock()
	routerID := e.cfg.RouterID
	e.mu.Unlock()
	cfg, enabled := srWire.get(routerID)
	if !enabled {
		srMetrics.Load().observeLabelsInstalled(e.srAF(), "push", 0)
		return
	}
	if !cfg.Enabled {
		srMetrics.Load().observeLabelsInstalled(e.srAF(), "push", 0)
		return
	}
	remoteCaps, algos := e.srRemoteCapabilities()
	prefixSIDs := e.srRemotePrefixSIDs()
	attached := e.srAttachedAdvertisers()
	e.srInstaller.attachPrimaryLabels(routes, attached, prefixSIDs, remoteCaps, algos)
}

// srInstallFromRoutes is the post-SPF hook. It rebuilds the remote SR state from the
// LSDB and (re)installs transit AF_MPLS swap/pop entries for the current SPF routes.
// Primary ingress pushes were already attached onto locrib.Path.Labels before
// Installer.Apply. IPv4 reads the RFC 7684 Extended Prefix Opaque LSAs; IPv6 reads
// the RFC 8362 Extended prefix LSAs (srRemotePrefixSIDs dispatches by address family).
// The label computation, NP/E/M forwarding decision and mpls-fib install are shared.
func (e *engine) srInstallFromRoutes() {
	if e.srInstaller == nil || e.spf == nil || e.lsdb == nil {
		return
	}
	// The SPF computer runs this hook on its own goroutine while reconcile
	// and setConfig replace e.cfg under e.mu, so the router ID is read under
	// the same lock.
	e.mu.Lock()
	routerID := e.cfg.RouterID
	e.mu.Unlock()
	cfg, enabled := srWire.get(routerID)
	if !enabled || !cfg.Enabled {
		e.srInstaller.withdrawAll()
		return
	}
	remoteCaps, algos := e.srRemoteCapabilities()
	prefixSIDs := e.srRemotePrefixSIDs()
	mySRGB := sr.NewSRGB(cfg.SRGB)
	e.srInstaller.installRoutes(e.srRoutes(), prefixSIDs, remoteCaps, algos, mySRGB)
}

// srRoutes flattens the SPF route table into the installer's slim view, with the A-Flag
// advertisers of each inter-area and external prefix.
func (e *engine) srRoutes() []srRoute {
	entries := e.spf.Routes()
	attached := e.srAttachedAdvertisers()
	out := make([]srRoute, 0, len(entries))
	for _, r := range entries {
		if !r.Prefix.IsValid() || len(r.NextHops) == 0 {
			continue
		}
		hops := make([]srNextHop, 0, len(r.NextHops))
		for _, nh := range r.NextHops {
			if nh.Addr.IsValid() {
				hops = append(hops, srNextHop{Addr: srScopedNextHop(nh.Addr, nh.Interface), Router: nh.Router})
			}
		}
		if len(hops) == 0 {
			continue
		}
		route := srRoute{Prefix: r.Prefix, Origin: r.Origin, Type: r.Type, NextHops: hops}
		if r.Type != ospfspf.RouteIntraArea {
			route.Attached = attached[srAttachKey{prefix: r.Prefix, external: r.Type != ospfspf.RouteInterArea}]
		}
		out = append(out, route)
	}
	return out
}

// srAttachKey names one prefix and the class of route, inter-area or external, an
// A-Flag Extended Prefix TLV was generated for.
type srAttachKey struct {
	prefix   netip.Prefix
	external bool
}

// srAttachedAdvertisers indexes, per prefix and route class, the routers generating an
// Extended Prefix TLV with the A-Flag set for it (RFC 7684 Section 2.1), read from the
// IPv4 Extended Prefix Opaque LSAs. srMappedSIDAction reads it to decide PHP for a
// Mapping Server SID of an inter-area or external prefix. OSPFv3 answers nil: RFC 8666
// Section 6 states the same cases on the LA-bit of the Prefix Options, which this does
// not read, so a mapped inter-area or external IPv6 SID keeps its label.
func (e *engine) srAttachedAdvertisers() map[srAttachKey][]types.RouterID {
	if e.lsdb == nil {
		return nil
	}
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		return nil
	}
	out := make(map[srAttachKey][]types.RouterID)
	for _, v := range e.lsdb.OpaqueLSAsByType(packet.ExtPrefixOpaqueType) {
		lsa, err := packet.DecodeExtPrefixLSA(v.Body)
		if err != nil {
			continue
		}
		// RFC 8665 Section 9: a malformed LSA is ignored, its A-Flags included.
		if srExtPrefixLengthInvalid(&lsa) {
			continue
		}
		for i := range lsa.Prefixes {
			tlv := &lsa.Prefixes[i]
			if tlv.AF != packet.ExtPrefixAFIPv4Unicast {
				continue
			}
			if !tlv.HasFlag(packet.ExtPrefixFlagA) {
				continue
			}
			external, ok := srAttachClass(tlv.RouteType)
			if !ok {
				continue
			}
			pfx := netip.PrefixFrom(netip.AddrFrom4(tlv.AddressPrefix), int(tlv.PrefixLength))
			key := srAttachKey{prefix: pfx, external: external}
			out[key] = append(out[key], v.AdvertisingRouter)
		}
	}
	return out
}

// srAttachClass maps an Extended Prefix TLV Route Type to the route class an ABR or ASBR
// attaches: inter-area (3) answers false, AS-external (5) and NSSA-external (7) answer
// true. Any other type is not one RFC 8665 Section 5 lists, and ok is false.
func srAttachClass(routeType uint8) (external, ok bool) {
	switch routeType {
	case packet.ExtRouteTypeInterArea:
		return false, true
	case packet.ExtRouteTypeASExternal, packet.ExtRouteTypeNSSAExternal:
		return true, true
	}
	return false, false
}

// srRemoteCapabilities reads every RI LSA in the LSDB and returns each originator's
// SRGB and advertised algorithm list (RFC 8665 §3.1/§3.2). The RI TLV stream is the
// same format in both families (RFC 8666 §4); only the carrier differs -- the IPv4
// family reads the RFC 7770 opaque RI LSA, the IPv6 family the native OSPFv3 RI LSA.
func (e *engine) srRemoteCapabilities() (map[types.RouterID]sr.SRGB, map[types.RouterID][]uint8) {
	caps := make(map[types.RouterID]sr.SRGB)
	algos := make(map[types.RouterID][]uint8)
	af := e.srAF()
	record := func(router types.RouterID, body []byte) {
		rc := srDecodeRemoteCapabilities(af, body)
		if rc.SRGB.Empty() && len(rc.Algorithms) == 0 {
			return
		}
		caps[router] = rc.SRGB
		algos[router] = rc.Algorithms
	}
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		for _, sc := range riV3Scopes {
			for _, v := range e.lsdb.LSAViewsByType(sc.typ) {
				record(v.AdvertisingRouter, v.Body)
			}
		}
		return caps, algos
	}
	for _, v := range e.lsdb.OpaqueLSAsByType(packet.RIOpaqueType) {
		record(v.AdvertisingRouter, v.Body)
	}
	return caps, algos
}

// srRemotePrefixSIDs reads the received Prefix-SID per prefix from the address family's
// carriage. The duplicate judgement is per prefix, topology and algorithm, and per
// advertising router in each area (srPrefixSIDScope.resolve, RFC 8665 Section 5 / RFC 8666
// Section 6). The IPv6 family reads
// the RFC 8362 Extended prefix LSAs (sr_reception_v6.go); the IPv4 family reads the RFC
// 7684 Extended Prefix Opaque LSAs.
func (e *engine) srRemotePrefixSIDs() map[netip.Prefix]srRemotePrefixSID {
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		return e.srRemotePrefixSIDsV6()
	}
	table := newSRPrefixSIDTable()
	for _, v := range e.lsdb.OpaqueLSAsByType(packet.ExtPrefixOpaqueType) {
		lsa, err := packet.DecodeExtPrefixLSA(v.Body)
		if err != nil {
			continue
		}
		// RFC 8665 Section 9: "if the length is invalid, the LSA in which it is advertised
		// is considered malformed and MUST be ignored."
		if srExtPrefixLengthInvalid(&lsa) {
			srMetrics.Load().observeMalformed(e.srAF(), "prefix-sid")
			continue
		}
		for i := range lsa.Prefixes {
			tlv := &lsa.Prefixes[i]
			if tlv.AF != 0 {
				continue // IPv4 unicast only in the Extended Prefix Opaque LSA
			}
			pfx := netip.PrefixFrom(netip.AddrFrom4(tlv.AddressPrefix), int(tlv.PrefixLength))
			for _, sub := range tlv.SubTLVs {
				if sub.Type != sr.V4TypePrefixSID {
					continue
				}
				// A Prefix-SID with an invalid V/L-Flag combination is ignored alone (RFC
				// 8665 Section 5); a length error was already judged for the whole LSA.
				ps, derr := sr.DecodePrefixSIDValue(sub.Value)
				if derr != nil {
					srMetrics.Load().observeMalformed(e.srAF(), "prefix-sid")
					continue
				}
				table.add(srRemotePrefixSID{Originator: v.AdvertisingRouter, SID: ps}, pfx, v.Area)
			}
		}
	}
	return table.byPrefix()
}

// srAF returns this engine's SR address-family metric label.
func (e *engine) srAF() string {
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		return interfaceFamilyIPv6
	}
	return interfaceFamilyIPv4
}

// srExplicitNull returns the Explicit NULL label for this engine's address family
// (RFC 8665 §5 IPv4 label 0; RFC 8666 §6 IPv6 label 2).
func (e *engine) srExplicitNull() uint32 {
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		return sr.ExplicitNullV6
	}
	return sr.ExplicitNullV4
}

// srSourceTag returns the mpls-fib Source tag for this engine's address family.
func (e *engine) srSourceTag() uint16 {
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		return mplsSourceOSPFv3SR
	}
	return mplsSourceOSPFSR
}
