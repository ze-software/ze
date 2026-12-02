// Design: docs/architecture/update-building.md — UPDATE builder common infrastructure
// RFC: standards/rfc/short/rfc4271.md — UPDATE message construction (Section 4.3)
// Overview: update.go — UPDATE message wire representation
// Detail: update_build_vpn.go — VPN route building
// Detail: update_build_labeled.go — labeled unicast route building
// Detail: update_build_flowspec.go — FlowSpec route building
// Detail: update_build_evpn.go — EVPN route building
// Detail: update_build_grouped.go — grouped and size-aware builders
// Related: update_split.go — UPDATE splitting and chunking
// Related: common_attrs.go — shared attribute extraction helpers
package message

import (
	"errors"
	"net/netip"
	"slices"
	"sort"
	"sync"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// updateBuilderPool amortizes UpdateBuilder + scratch allocation across one-shot
// callers (plugin encoders, peer_initial_sync family loops, reactor static
// routes). The scratch buffer is retained across Put/Get cycles so subsequent
// users reuse it. Follows the Splitter pattern (GetSplitter/PutSplitter).
var updateBuilderPool = sync.Pool{
	New: func() any { return &UpdateBuilder{} },
}

// GetUpdateBuilder returns a pool-backed UpdateBuilder with the given context.
// The scratch buffer is retained across pool cycles; callers pay the 4KB
// (or 64KB if any prior user grew it) init only on first-ever Get.
//
// Caller MUST return the builder via PutUpdateBuilder after all Build* results
// have been consumed. The Update returned by Build* aliases ub.scratch —
// returning the builder while any emitted Update is still in use will let a
// concurrent Get overwrite the live bytes.
func GetUpdateBuilder(localAS uint32, isIBGP, asn4, addPath bool) *UpdateBuilder {
	ub, _ := updateBuilderPool.Get().(*UpdateBuilder)
	ub.LocalAS = localAS
	ub.IsIBGP = isIBGP
	ub.ASN4 = asn4
	ub.AddPath = addPath
	ub.off = 0
	return ub
}

// PutUpdateBuilder returns ub to the pool for reuse. The scratch buffer is
// retained. See GetUpdateBuilder for the scratch-consumption contract.
func PutUpdateBuilder(ub *UpdateBuilder) {
	if ub == nil {
		return
	}
	updateBuilderPool.Put(ub)
}

// UpdateBuilder provides context for building UPDATE messages.
//
// RFC 4271 Section 4.3 - UPDATE messages are used to transfer routing
// information between BGP peers. The builder encapsulates peer-specific
// context needed for correct encoding.
type UpdateBuilder struct {
	// LocalAS is the local autonomous system number.
	// RFC 4271 Section 4.3b - Used for AS_PATH construction.
	LocalAS uint32

	// IsIBGP indicates whether this is an iBGP session.
	// RFC 4271 Section 5.1.5 - LOCAL_PREF is only for iBGP.
	// RFC 4271 Section 5.1.2 - AS_PATH handling differs for iBGP/eBGP.
	IsIBGP bool

	// ASN4 indicates 4-byte AS number capability is negotiated.
	// RFC 6793 - ASN4 determines AS number encoding.
	ASN4 bool

	// AddPath indicates ADD-PATH is negotiated for this family.
	// RFC 7911 - ADD-PATH requires path identifier in NLRI.
	AddPath bool

	// scratch is a reusable buffer for intermediate encoding during Build* calls.
	// Allocated once on first use, reused across calls. Sub-slices are handed out
	// via alloc() and remain valid until the next resetScratch() call.
	scratch []byte
	off     int
}

// resetScratch prepares the scratch buffer for a new Build* call.
// Called at the start of each Build* method.
func (ub *UpdateBuilder) resetScratch() {
	if ub.scratch == nil {
		ub.scratch = make([]byte, wire.StandardMaxSize) // pool-fallback
	}
	ub.off = 0
}

// alloc returns a sub-slice of length n from the scratch buffer.
// The returned slice is valid until the next resetScratch() call.
//
// First-grow path: scratch starts at StandardMaxSize (RFC 4271, 4096) and is
// resized once to ExtendedMaxSize (RFC 8654, 65535) when a Build* run needs
// extended-message capacity. A single UPDATE body cannot exceed
// ExtendedMaxSize by RFC; exceeding it means the caller passed an input
// whose encoded form is invalid. Build*WithMaxSize wrappers post-check the
// built Update against maxSize (peer-negotiated, <= ExtendedMaxSize) but
// cannot recover from a > ExtendedMaxSize alloc — that case panics.
func (ub *UpdateBuilder) alloc(n int) []byte {
	end := ub.off + n
	if end > len(ub.scratch) {
		if end > wire.ExtendedMaxSize {
			panic("BUG: UPDATE build exceeds RFC 8654 ExtendedMaxSize")
		}
		newBuf := make([]byte, wire.ExtendedMaxSize) // pool-fallback: bounded by RFC 8654
		copy(newBuf, ub.scratch[:ub.off])
		ub.scratch = newBuf
	}
	s := ub.scratch[ub.off:end:end]
	ub.off = end
	return s
}

// NewUpdateBuilder creates a new UpdateBuilder with the given context.
func NewUpdateBuilder(localAS uint32, isIBGP, asn4, addPath bool) *UpdateBuilder {
	return &UpdateBuilder{
		LocalAS: localAS,
		IsIBGP:  isIBGP,
		ASN4:    asn4,
		AddPath: addPath,
	}
}

// UnicastParams contains parameters for building a unicast route UPDATE.
//
// All fields use primitive types to avoid reactor dependencies.
// This enables the builder to be used in message/ package independently.
type UnicastParams struct {
	// Prefix is the destination prefix.
	Prefix netip.Prefix

	// PathID is the ADD-PATH path identifier (RFC 7911).
	// Only used when ADD-PATH is negotiated.
	PathID uint32

	// NextHop is the next-hop address.
	// RFC 4271 Section 5.1.3 - NEXT_HOP attribute.
	NextHop netip.Addr

	// Origin is the origin type (IGP, EGP, INCOMPLETE).
	// RFC 4271 Section 5.1.1 - ORIGIN attribute.
	Origin attribute.Origin

	// ASPath is the configured AS path (optional).
	// RFC 4271 Section 5.1.2 - AS_PATH attribute.
	// For eBGP, local AS is prepended. For iBGP, used as-is.
	ASPath []uint32

	// MED is the multi-exit discriminator, emitted only when HasMED is set.
	// RFC 4271 Section 5.1.4 - MULTI_EXIT_DISC attribute. 0 is a legal metric.
	MED uint32
	// HasMED says the route carries a MED. It is the only presence test.
	HasMED bool

	// LocalPreference is the local preference, emitted on iBGP only. Without
	// HasLocalPreference the builder sends the default 100.
	// RFC 4271 Section 5.1.5 - LOCAL_PREF attribute. 0 is a legal preference.
	LocalPreference uint32
	// HasLocalPreference says the route carries a configured LOCAL_PREF.
	HasLocalPreference bool

	// Communities is the list of standard communities (RFC 1997).
	Communities []uint32

	// ExtCommunityBytes is the raw extended community bytes (RFC 4360).
	ExtCommunityBytes []byte

	// LargeCommunities is the list of large communities (RFC 8092).
	// Each entry is [3]uint32{GlobalAdmin, LocalData1, LocalData2}.
	LargeCommunities [][3]uint32

	// AtomicAggregate indicates ATOMIC_AGGREGATE is set (RFC 4271 Section 5.1.6).
	AtomicAggregate bool

	// HasAggregator indicates AGGREGATOR is set (RFC 4271 Section 5.1.7).
	HasAggregator bool
	AggregatorASN uint32
	AggregatorIP  [4]byte

	// LinkLocalNextHop is the IPv6 link-local next-hop address (RFC 2545 Section 3).
	// When set for IPv6 routes, MP_REACH_NLRI includes 32-byte next-hop (global + link-local).
	LinkLocalNextHop netip.Addr

	// UseExtendedNextHop enables RFC 8950 extended next-hop encoding.
	// When true and prefix is IPv4 with IPv6 next-hop, uses MP_REACH_NLRI.
	UseExtendedNextHop bool

	// RawAttributeBytes contains pre-packed raw attributes to append.
	// Each entry is a complete attribute (flags+code+length+value).
	// Used for pass-through of custom attributes from config.
	RawAttributeBytes [][]byte

	// ORIGINATOR_ID (RFC 4456) - 0 means not set.
	// Used for route reflector configurations.
	OriginatorID uint32

	// CLUSTER_LIST (RFC 4456) - cluster IDs traversed.
	// Used for route reflector configurations.
	ClusterList []uint32

	// SAFI overrides the default SAFIUnicast when set.
	// Use attribute.SAFIMulticast for multicast routes.
	// Zero value defaults to SAFIUnicast.
	SAFI attribute.SAFI
}

// BuildUnicast builds an UPDATE message for a unicast route.
//
// RFC 4271 Section 4.3 - Constructs UPDATE with path attributes and NLRI.
// IPv4 unicast uses inline NLRI, IPv6 uses MP_REACH_NLRI (RFC 4760).
//
// RFC 4271 Appendix F.3 - Attributes are ordered by type code for
// consistent wire format and interoperability.
//
// Returns ErrUnicastNextHopUnusable, and no Update, when a unicast next hop
// cannot fill its address role. Callers MUST check negotiated permission for
// standalone link-local next hops before calling BuildUnicast.
func (ub *UpdateBuilder) BuildUnicast(p *UnicastParams) (*Update, error) {
	// RFC 2545 Section 3; RFC 8950 Section 3: multicast shares the plain
	// next-hop field contract rather than bypassing unicast admission.
	if err := checkUnicastNextHop(p); err != nil {
		return nil, err
	}
	isUnicast := p.SAFI == 0 || p.SAFI == attribute.SAFIUnicast

	ub.resetScratch()

	// Build attributes in a fixed-size buffer for sorting. The bound counts every
	// attribute one route can produce: ORIGIN, AS_PATH, AS4_PATH, NEXT_HOP, MED,
	// LOCAL_PREF, ATOMIC_AGGREGATE, AGGREGATOR, AS4_AGGREGATOR, COMMUNITIES,
	// ORIGINATOR_ID, CLUSTER_LIST, MP_REACH_NLRI, EXTENDED_COMMUNITIES and
	// LARGE_COMMUNITIES. An append past it still works; it allocates.
	var attrBuf [15]attribute.Attribute
	attrs := attrBuf[:0]

	// 1. ORIGIN (type 1) - RFC 4271 Section 5.1.1
	attrs = append(attrs, p.Origin)

	// 2. AS_PATH (type 2) - RFC 4271 Section 5.1.2
	// RFC 6793: AS_PATH encoding depends on ASN4 capability negotiation.
	// When ASN4=false, ASNs are 2-byte. When ASN4=true (default), ASNs are 4-byte.
	attrs = ub.appendASPath(attrs, p.ASPath)

	// 3. NEXT_HOP (type 3) - RFC 4271 Section 5.1.3
	// For IPv4 unicast with an IPv4 next hop: the route goes in the body NLRI
	// field. Extended Next Hop changes nothing here, because RFC 8950 moves only
	// an IPv6 next hop into MP_REACH_NLRI.
	if isUnicast && p.Prefix.Addr().Is4() && p.NextHop.Is4() {
		attrs = append(attrs, &attribute.NextHop{Addr: p.NextHop})
	}

	// 4. MED (type 4) - RFC 4271 Section 5.1.4
	attrs = appendMED(attrs, p.MED, p.HasMED)

	// 5. LOCAL_PREF (type 5) - RFC 4271 Section 5.1.5
	attrs = ub.appendLocalPref(attrs, p.LocalPreference, p.HasLocalPreference)

	// 6. ATOMIC_AGGREGATE (type 6) - RFC 4271 Section 5.1.6
	if p.AtomicAggregate {
		attrs = append(attrs, attribute.AtomicAggregate{})
	}

	// 7. AGGREGATOR (type 7) - RFC 4271 Section 5.1.7
	// RFC 6793: AGGREGATOR encoding depends on ASN4 capability.
	if p.HasAggregator {
		attrs = ub.appendAggregator(attrs, p.AggregatorASN, p.AggregatorIP)
	}

	// 8. COMMUNITIES (type 8) - RFC 1997
	if len(p.Communities) > 0 {
		sorted := make([]uint32, len(p.Communities))
		copy(sorted, p.Communities)
		slices.Sort(sorted)

		comms := make(attribute.Communities, len(sorted))
		for i, c := range sorted {
			comms[i] = attribute.Community(c)
		}
		attrs = append(attrs, comms)
	}

	// 9. ORIGINATOR_ID (type 9) - RFC 4456
	if p.OriginatorID != 0 {
		origIP := netip.AddrFrom4([4]byte{
			byte(p.OriginatorID >> 24), byte(p.OriginatorID >> 16),
			byte(p.OriginatorID >> 8), byte(p.OriginatorID),
		})
		attrs = append(attrs, attribute.OriginatorID(origIP))
	}

	// 10. CLUSTER_LIST (type 10) - RFC 4456
	if len(p.ClusterList) > 0 {
		cl := make(attribute.ClusterList, len(p.ClusterList))
		copy(cl, p.ClusterList)
		attrs = append(attrs, cl)
	}

	// 14. MP_REACH_NLRI (type 14) - RFC 4760
	// Non-unicast SAFIs and IPv6 always use MP_REACH_NLRI.
	// IPv4 unicast uses inline NLRI unless extended next-hop is negotiated.
	var inlineNLRI []byte
	switch {
	case !isUnicast, p.Prefix.Addr().Is6():
		// Non-unicast SAFI or IPv6: use MP_REACH_NLRI
		mpReach := ub.buildMPReach(p)
		attrs = append(attrs, mpReach)
	case p.UseExtendedNextHop && p.Prefix.Addr().Is4() && p.NextHop.Is6():
		// RFC 8950: IPv4 unicast with IPv6 next-hop via MP_REACH_NLRI
		// buildMPReach handles this - AFI is set from prefix, not next-hop
		mpReach := ub.buildMPReach(p)
		attrs = append(attrs, mpReach)
	case p.Prefix.Addr().Is4():
		// IPv4 unicast: inline NLRI written into scratch via alloc.
		inet := nlri.NewINET(family.IPv4Unicast, p.Prefix, p.PathID, ub.AddPath)
		inlineNLRI = ub.alloc(nlri.LenWithContext(inet, ub.AddPath))
		nlri.WriteNLRI(inet, inlineNLRI, 0, ub.AddPath)
	}

	// 16. EXTENDED_COMMUNITIES (type 16) - RFC 4360
	if len(p.ExtCommunityBytes) > 0 {
		// Write as raw attribute bytes (already in wire format)
		// We need a wrapper that implements Attribute interface
		attrs = append(attrs, &rawAttribute{
			flags: attribute.FlagOptional | attribute.FlagTransitive,
			code:  attribute.AttrExtCommunity,
			data:  p.ExtCommunityBytes,
		})
	}

	// 32. LARGE_COMMUNITIES (type 32) - RFC 8092
	if len(p.LargeCommunities) > 0 {
		lcs := make(attribute.LargeCommunities, len(p.LargeCommunities))
		for i, lc := range p.LargeCommunities {
			lcs[i] = attribute.LargeCommunity{
				GlobalAdmin: lc[0],
				LocalData1:  lc[1],
				LocalData2:  lc[2],
			}
		}
		attrs = append(attrs, lcs)
	}

	// Raw attributes (already packed, pass-through from config) join the sort.
	attrs = appendRawAttributes(attrs, p.RawAttributeBytes)

	// Sort attributes by type code per RFC 4271 Appendix F.3
	sort.Slice(attrs, func(i, j int) bool {
		return attrs[i].Code() < attrs[j].Code()
	})

	// Write sorted attributes into scratch-backed buffer.
	attrBytes := ub.alloc(attribute.AttributesSize(attrs))
	attribute.WriteAttributesOrdered(attrs, attrBytes, 0)

	return &Update{
		PathAttributes: attrBytes,
		NLRI:           inlineNLRI,
	}, nil
}

// ErrUnicastNextHopUnusable reports a unicast next hop whose address family or
// address role cannot be encoded.
var ErrUnicastNextHopUnusable = errors.New("unicast next hop has an unusable address family or role")

// checkUnicastNextHop admits native IPv4 or the IPv6 MP_REACH forms.
// RFC 4271 Section 5: "Some of these attributes are mandatory and MUST be
// included in every UPDATE message that contains NLRI."
// RFC 8950 Section 3 permits IPv4 NLRI with an IPv6 next hop: "This field is to
// be constructed as per Section 3 of [RFC2545]." It does not permit the reverse.
func checkUnicastNextHop(p *UnicastParams) error {
	afi := family.AFIIPv6
	if p.Prefix.Addr().Is4() {
		afi = family.AFIIPv4
		if !p.NextHop.Is4() {
			if !p.UseExtendedNextHop {
				return ErrUnicastNextHopUnusable
			}
		}
	}
	safi := family.SAFI(p.SAFI)
	if safi == 0 {
		safi = family.SAFIUnicast
	}
	// RFC 2545 Section 3; RFC 8950 Section 3.
	return ValidateFamilyNextHop(family.Family{AFI: afi, SAFI: safi}, p.NextHop, unicastLinkLocalNextHop(p))
}

// unicastLinkLocalNextHop projects the optional address actually serialized by
// buildMPReach. Native IPv4 and mapped forms never append a link-local hint.
func unicastLinkLocalNextHop(p *UnicastParams) netip.Addr {
	if p.NextHop.Is6() && !p.NextHop.Is4In6() {
		return p.LinkLocalNextHop
	}
	return netip.Addr{}
}

// ValidateFamilyNextHop checks the selected addresses a builder will serialize,
// including their profile's per-address framing. Callers MUST select address
// form before admission and separately establish negotiated permission.
// RFC 8950 Section 3: "The BGP speaker receiving the advertisement MUST use the
// Length of Next Hop Address field to determine which network-layer protocol
// the next-hop address belongs to."
func ValidateFamilyNextHop(fam family.Family, nextHop, linkLocal netip.Addr) error {
	profile := attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI))
	// RFC 2545 Section 3; RFC 9830 Section 2.1.
	return ValidateMPNextHop(profile, profile.NextHopLen(nextHop, linkLocal), nextHop, linkLocal)
}

// ValidateMPNextHop refuses RD-framed standalone IPv6 Link-Local fields, then
// admits the actual field of an IPv6-role profile, including RD framing.
// Profiles without these roles retain their separate admission for other forms.
// RFC 9830 Section 2.1: "The Length field of the next-hop address specifies the
// next-hop address family."
// Callers MUST obtain profile from attribute.MPNextHopProfile and separately
// check capability 5 and standalone link-local permission. This function never
// selects or converts an address.
func ValidateMPNextHop(profile attribute.NextHopProfile, octets int, nextHop, linkLocal netip.Addr) error {
	// draft-ietf-idr-linklocal-capability Section 3: "If an implementation
	// intends to send a single IPv6 Link-Local forwarding address in the Next
	// Hop field of the MP_REACH_NLRI, it MUST set the length of the Next Hop
	// field to 16 and include only the IPv6 Link-Local address in the Next Hop
	// field."
	// Framing constrains this form even when a VPN profile owns other address
	// roles separately. Native and mapped IPv4 Link-Local addresses are not
	// IPv6 Link-Local; a qualified unspecified-Global pair has a second address.
	if profile.RDPerAddress {
		if !linkLocal.IsValid() {
			if nextHop.IsLinkLocalUnicast() {
				if nextHop.Unmap().Is6() {
					return ErrUnicastNextHopUnusable
				}
			}
		}
	}
	if !profile.IPv6Roles {
		return nil
	}
	if !slices.Contains(profile.Lengths, octets) {
		return ErrUnicastNextHopUnusable
	}
	// The address types provide widths without conversion. The profile adds
	// their framing, so native IPv4 is 4 octets in plain fields and 12 in RD
	// fields, and a mapped single occupies the framed IPv6 width.
	if octets == profile.NextHopOctets(netip.IPv4Unspecified()) {
		if !nextHop.Is4() {
			return ErrUnicastNextHopUnusable
		}
		if linkLocal.IsValid() {
			return ErrUnicastNextHopUnusable
		}
		return nil
	}
	if profile.MappedIPv4 {
		if octets == profile.NextHopOctets(netip.IPv6Unspecified()) {
			if !linkLocal.IsValid() {
				if nextHop.Unmap().Is4() {
					// RFC 8950 Section 1 recognizes this representation.
					return nil
				}
			}
		}
	}
	// RFC 2545 Section 3: global first, optional link-local second.
	return ValidateIPv6NextHop(nextHop, linkLocal)
}

// ValidateIPv6NextHop checks address roles in an ordinary plain IPv6 field.
// RFC 2545 Section 3: "A BGP speaker shall advertise to its peer in the Network
// Address of Next Hop field the global IPv6 address of the next hop, potentially
// followed by the link-local IPv6 address of the next hop."
// The MP_REACH value holds AFI[0:2], SAFI[2], length[3], global[4:20],
// optional link-local[20:36], reserved, then NLRI.
//
// Callers MUST check negotiated permission for standalone link-local encoding
// before advertising it. This address-role check has no session capabilities.
// Family-specific mapped exceptions are selected by ValidateMPNextHop.
func ValidateIPv6NextHop(nextHop, linkLocal netip.Addr) error {
	if !nextHop.Is6() {
		return ErrUnicastNextHopUnusable
	}
	if nextHop.Is4In6() {
		return ErrUnicastNextHopUnusable
	}
	if linkLocal.IsValid() {
		if !linkLocal.Is6() {
			return ErrUnicastNextHopUnusable
		}
		if !linkLocal.IsLinkLocalUnicast() {
			return ErrUnicastNextHopUnusable
		}
	} else if nextHop.IsLinkLocalUnicast() {
		// draft-ietf-idr-linklocal-capability Section 3: "it MUST set the
		// length of the Next Hop field to 16 and include only the IPv6
		// Link-Local address in the Next Hop field."
		return nil
	}
	if !nextHop.IsGlobalUnicast() {
		return ErrUnicastNextHopUnusable
	}
	return nil
}

// localPrefDefault is the LOCAL_PREF a builder sends to an internal peer when
// the route carries none of its own.
const localPrefDefault = 100

// RFC 4271 Section 4.3: "This is an optional non-transitive attribute that is
// a four-octet unsigned integer."
//
// appendMED appends MULTI_EXIT_DISC when the route carries one. Presence is
// the hasMED flag and never the value, because 0 is a metric like any other.
func appendMED(attrs []attribute.Attribute, med uint32, hasMED bool) []attribute.Attribute {
	if !hasMED {
		return attrs
	}
	return append(attrs, attribute.MED(med))
}

// appendLocalPref appends LOCAL_PREF on an iBGP session: the route's own value
// when hasLocalPref is set, 0 included, and localPrefDefault otherwise.
//
// RFC 4271 Section 5.1.5: "LOCAL_PREF is a well-known attribute that SHALL be
// included in all UPDATE messages that a given BGP speaker sends to other
// internal peers." and "A BGP speaker MUST NOT include this attribute in
// UPDATE messages it sends to external peers".
func (ub *UpdateBuilder) appendLocalPref(attrs []attribute.Attribute, localPref uint32, hasLocalPref bool) []attribute.Attribute {
	if !ub.IsIBGP {
		return attrs
	}
	if !hasLocalPref {
		localPref = localPrefDefault
	}
	return append(attrs, attribute.LocalPref(localPref))
}

// appendASPath appends the AS_PATH attribute for configuredPath to attrs, and
// the AS4_PATH that RFC 6793 Section 4.2.2 obliges beside it.
//
// attribute.ASPathNeedsAS4 owns that condition, quotes RFC 6793 Section 4.2.2,
// and answers the forwarding rails in wireu as well.
//
// Every builder in this package appends its AS_PATH here. The obligation is on
// the attribute BLOCK a peer receives. A builder that wrote the two-octet
// AS_PATH and left the companion to its caller would send AS_TRANS with the
// real AS number carried nowhere.
//
// Both attributes are appended as scratch-backed raw bytes. That is what keeps
// the build allocation-free. attribute.AS4PathFor answers with an *AS4Path that
// RETAINS the AS path's segments. A retained slice is a heap slice on every
// build, not on the rare one that owes the attribute, because escape analysis
// cannot tell the two branches apart.
//
// So this asks the bool and writes the value through a local AS4Path that
// nothing outlives. The wire form is the same encoder either way. AS4Path.Len
// and AS4Path.WriteTo drop the confederation segments RFC 6793 Section 3
// excludes.
func (ub *UpdateBuilder) appendASPath(attrs []attribute.Attribute, configuredPath []uint32) []attribute.Attribute {
	asPath := ub.buildASPath(configuredPath)
	asPathBuf := ub.alloc(asPath.LenWithASN4(ub.ASN4))
	asPath.WriteToWithASN4(asPathBuf, 0, ub.ASN4)
	attrs = append(attrs, &rawAttribute{
		flags: asPath.Flags(),
		code:  asPath.Code(),
		data:  asPathBuf,
	})

	if !attribute.ASPathNeedsAS4(asPath, ub.ASN4) {
		return attrs
	}
	as4Path := attribute.AS4Path{Segments: asPath.Segments}
	as4Buf := ub.alloc(as4Path.Len())
	as4Path.WriteTo(as4Buf, 0)
	return append(attrs, &rawAttribute{
		flags: as4Path.Flags(),
		code:  as4Path.Code(),
		data:  as4Buf,
	})
}

// appendAggregator appends the AGGREGATOR attribute for asn and ip to attrs,
// and the AS4_AGGREGATOR that RFC 6793 Section 4.2.2 obliges beside it.
//
// RFC 6793 Section 4.2.2: "if the NEW BGP speaker has to send the AGGREGATOR
// attribute, and if the aggregating Autonomous System's AS number is a
// non-mappable four-octet AS number, then the speaker MUST use the
// AS4_AGGREGATOR attribute and set the AS number field in the existing
// AGGREGATOR attribute to the reserved AS number, AS_TRANS."
//
// packAggregator writes the AS_TRANS half. attribute.AS4AggregatorFor answers
// whether the companion is owed, which is the same question the forwarding rail
// asks at rib.appendAS4AggregatorFor.
func (ub *UpdateBuilder) appendAggregator(attrs []attribute.Attribute, asn uint32, ip [4]byte) []attribute.Attribute {
	attrs = append(attrs, &rawAttribute{
		flags: attribute.FlagOptional | attribute.FlagTransitive,
		code:  attribute.AttrAggregator,
		data:  ub.packAggregator(asn, ip),
	})

	as4Agg := attribute.AS4AggregatorFor(asn, netip.AddrFrom4(ip), ub.ASN4)
	if as4Agg == nil {
		return attrs
	}
	return append(attrs, as4Agg)
}

// buildASPath constructs the AS_PATH attribute.
//
// RFC 4271 Section 5.1.2 - AS_PATH handling:
// - iBGP: Use configured path as-is (empty if none)
// - eBGP: Prepend local AS to configured path.
func (ub *UpdateBuilder) buildASPath(configuredPath []uint32) *attribute.ASPath {
	var segments []attribute.ASPathSegment

	switch {
	case len(configuredPath) > 0:
		// Use configured path, prepend local AS for eBGP only if not already first.
		// RFC 4271 Section 5.1.2: "prepend its own AS number as the last element"
		// (last in the sequence = first when reading left-to-right).
		asns := configuredPath
		if !ub.IsIBGP && configuredPath[0] != ub.LocalAS {
			asns = make([]uint32, 0, len(configuredPath)+1)
			asns = append(asns, ub.LocalAS)
			asns = append(asns, configuredPath...)
		}
		segments = []attribute.ASPathSegment{
			{Type: attribute.ASSequence, ASNs: asns},
		}
	case ub.IsIBGP:
		// Empty AS_PATH for iBGP self-originated routes
		segments = nil
	default:
		// Prepend local AS for eBGP self-originated routes
		segments = []attribute.ASPathSegment{
			{Type: attribute.ASSequence, ASNs: []uint32{ub.LocalAS}},
		}
	}

	return &attribute.ASPath{Segments: segments}
}

// packAggregator encodes AGGREGATOR with context-dependent ASN size.
//
// RFC 6793 Section 4.2.3 - AGGREGATOR format:
//   - ASN4=true: 8 bytes (4-byte ASN + 4-byte IP).
//   - ASN4=false: 6 bytes (2-byte ASN + 4-byte IP).
//   - ASN4=false with ASN>65535: Uses AS_TRANS (23456).
//
// The AS_TRANS case loses the real AS number, so RFC 6793 Section 4.2.2 obliges
// an AS4_AGGREGATOR beside it. appendAggregator is what writes that pair, and it
// is the only caller: reaching packAggregator directly sends AS_TRANS alone.
func (ub *UpdateBuilder) packAggregator(asn uint32, ip [4]byte) []byte {
	asn4 := ub.ASN4

	if asn4 {
		// 8-byte format: 4-byte ASN + 4-byte IP
		buf := ub.alloc(8)
		buf[0] = byte(asn >> 24)
		buf[1] = byte(asn >> 16)
		buf[2] = byte(asn >> 8)
		buf[3] = byte(asn)
		copy(buf[4:8], ip[:])
		return buf
	}

	// 6-byte format: 2-byte ASN + 4-byte IP
	// RFC 6793: Large ASNs use AS_TRANS (23456)
	encodedASN := asn
	if asn > 65535 {
		encodedASN = 23456 // AS_TRANS
	}
	buf := ub.alloc(6)
	buf[0] = byte(encodedASN >> 8) //nolint:gosec // buf is 6 bytes, indices 0-5 are valid
	buf[1] = byte(encodedASN)      //nolint:gosec // buf is 6 bytes, indices 0-5 are valid
	copy(buf[2:6], ip[:])
	return buf
}

// buildMPReach constructs MP_REACH_NLRI for the given params.
//
// RFC 4760 Section 3 - MP_REACH_NLRI format.
// SAFI is determined by p.SAFI (defaults to SAFIUnicast when zero).
func (ub *UpdateBuilder) buildMPReach(p *UnicastParams) *attribute.MPReachNLRI {
	var afi attribute.AFI
	var nlriAFI family.AFI

	if p.Prefix.Addr().Is6() {
		afi = attribute.AFIIPv6
		nlriAFI = family.AFIIPv6
	} else {
		afi = attribute.AFIIPv4
		nlriAFI = family.AFIIPv4
	}

	safi := p.SAFI
	if safi == 0 {
		safi = attribute.SAFIUnicast
	}
	nlriSAFI := family.SAFI(safi)

	inet := nlri.NewINET(family.Family{AFI: nlriAFI, SAFI: nlriSAFI}, p.Prefix, p.PathID, ub.AddPath)
	nlriBytes := ub.alloc(nlri.LenWithContext(inet, ub.AddPath))
	nlri.WriteNLRI(inet, nlriBytes, 0, ub.AddPath)

	// RFC 2545 Section 3: the Next Hop field carries "the global IPv6 address of
	// the next hop, potentially followed by the link-local IPv6 address of the
	// next hop". The caller has already decided whether the second address is
	// owed (Peer.linkLocalNextHopFor, reactor/link_scope.go); the zero Addr is
	// its "in all other cases" answer and selects the 16-octet form.
	//
	// The pair is keyed on the NEXT HOP being IPv6, never on the PREFIX being
	// IPv6. RFC 8950 Section 3 carries IPv4 NLRI with an IPv6 next hop at
	// "Length of Next Hop Address = 16 or 32", and says that field "is to be
	// constructed as per Section 3 of [RFC2545]". Reading the prefix instead
	// dropped the link-local address for every IPv4 NLRI, which is the 16-octet
	// field draft-ietf-idr-linklocal-capability Section 5 refuses outside the
	// negotiated combination: "When this combination has not been negotiated, a
	// sender MUST follow the rules in Section 3 of [RFC8950] and encode the Next
	// Hop as 32 octets."
	linkLocal := unicastLinkLocalNextHop(p)
	nhCount := 1
	if linkLocal.IsValid() {
		nhCount = 2
	}
	nextHops := make([]netip.Addr, nhCount) // pool-fallback: escapes via MPReachNLRI.NextHops
	nextHops[0] = p.NextHop
	if nhCount == 2 {
		nextHops[1] = linkLocal
	}

	return attribute.NewMPReachNLRI(afi, safi, nextHops, nlriBytes)
}

// rawAttribute is a simple wrapper for pre-encoded attribute data.
type rawAttribute struct {
	flags attribute.AttributeFlags
	code  attribute.AttributeCode
	data  []byte
}

func (r *rawAttribute) Code() attribute.AttributeCode   { return r.code }
func (r *rawAttribute) Flags() attribute.AttributeFlags { return r.flags }
func (r *rawAttribute) Len() int                        { return len(r.data) }

// WriteTo writes the pre-encoded data into buf at offset.
func (r *rawAttribute) WriteTo(buf []byte, off int) int {
	return copy(buf[off:], r.data)
}

// WriteToWithContext writes pre-encoded data - context-independent.
func (r *rawAttribute) WriteToWithContext(buf []byte, off int, _, _ *bgpctx.EncodingContext) int {
	return r.WriteTo(buf, off)
}

// CheckedWriteTo validates capacity before writing.
func (r *rawAttribute) CheckedWriteTo(buf []byte, off int) (int, error) {
	needed := r.Len()
	if len(buf) < off+needed {
		return 0, wire.ErrBufferTooSmall
	}
	return r.WriteTo(buf, off), nil
}

// packAttributesOrderedInto packs attributes in the order
// attribute.OrderAttributes decides: the MP attribute first (RFC 7606
// Section 5.1), then every other attribute by type code.
// rawAttrs (pass-through config bytes) take their place in that order too.
//
// Result is a sub-slice of ub.scratch. See the Update type doc for the
// scratch-aliasing lifetime invariant.
func (ub *UpdateBuilder) packAttributesOrderedInto(attrs []attribute.Attribute, rawAttrs [][]byte) []byte {
	if len(attrs) == 0 && len(rawAttrs) == 0 {
		return nil
	}
	attrs = appendRawAttributes(attrs, rawAttrs)
	result := ub.alloc(attribute.AttributesSize(attrs))
	attribute.WriteAttributesOrdered(attrs, result, 0)
	return result
}

// RFC 4271 Section 5: "The sender of an UPDATE message SHOULD order path
// attributes within the UPDATE message in ascending order of attribute type."
// appendRawAttributes adds each pre-packed raw attribute (one complete
// attribute, header included, per slice) to attrs, so the caller's ordering
// places it by its type code rather than after the ordered block.
func appendRawAttributes(attrs []attribute.Attribute, rawAttrs [][]byte) []attribute.Attribute {
	if len(rawAttrs) == 0 {
		return attrs
	}
	held := make([]fullRawAttribute, len(rawAttrs))
	for i, raw := range rawAttrs {
		held[i] = fullRawAttribute{data: raw}
		attrs = append(attrs, &held[i])
	}
	return attrs
}
