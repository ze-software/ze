// Design: docs/architecture/update-building.md — labeled unicast UPDATE builders
// RFC: standards/rfc/short/rfc8277.md — labeled unicast NLRI encoding
// Overview: update_build.go — core UpdateBuilder struct and unicast builders
// Related: update_build_grouped.go — grouped and size-aware UPDATE builders
package message

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

const attrPrefixSID = attribute.AttrPrefixSID

// LabeledUnicastParams contains parameters for building a labeled unicast route UPDATE.
//
// RFC 8277 - Using BGP to Bind MPLS Labels to Address Prefixes (SAFI 4).
type LabeledUnicastParams struct {
	// Prefix is the destination prefix.
	Prefix netip.Prefix

	// PathID is the ADD-PATH path identifier (RFC 7911).
	PathID uint32

	// NextHop is the next-hop address.
	NextHop netip.Addr

	// LinkLocalNextHop is the advertising speaker's IPv6 link-local address, to
	// follow an IPv6 NextHop in the 32-octet RFC 2545 Section 3 form. The caller
	// decides inclusion (Peer.linkLocalNextHopFor, reactor/link_scope.go); the
	// zero Addr means the Next Hop field carries NextHop alone.
	LinkLocalNextHop netip.Addr

	// Labels is the MPLS label stack (20-bit values per RFC 8277 Section 2).
	// RFC 8277 Section 2 - Multiple labels support.
	Labels []uint32

	// Origin is the origin type.
	Origin attribute.Origin

	// ASPath is the configured AS path.
	ASPath []uint32

	// MED is the multi-exit discriminator, emitted only when HasMED is set.
	MED uint32
	// HasMED says the route carries a MED; 0 is a legal metric.
	HasMED bool

	// LocalPreference is the local preference (iBGP only). Without
	// HasLocalPreference the builder sends the default 100.
	LocalPreference uint32
	// HasLocalPreference says the route carries a LOCAL_PREF; 0 is legal.
	HasLocalPreference bool

	// Communities is the list of standard communities.
	Communities []uint32

	// ExtCommunityBytes is the extended community attribute bytes.
	ExtCommunityBytes []byte

	// LargeCommunities is the list of large communities.
	LargeCommunities [][3]uint32

	// AtomicAggregate indicates ATOMIC_AGGREGATE is set.
	AtomicAggregate bool

	// Aggregator fields.
	HasAggregator bool
	AggregatorASN uint32
	AggregatorIP  [4]byte

	// ORIGINATOR_ID and CLUSTER_LIST (RFC 4456)
	OriginatorID uint32
	ClusterList  []uint32

	// PrefixSID is the BGP Prefix-SID attribute bytes (RFC 8669).
	PrefixSID []byte

	// RawAttributeBytes contains pre-packed raw attributes.
	RawAttributeBytes [][]byte
}

// BuildLabeledUnicast builds an UPDATE message for a labeled unicast route (SAFI 4).
//
// RFC 8277 - NLRI format: Label(3) + Prefix.
// Returns nil when the next-hop field cannot satisfy its family contract.
// Callers MUST check for nil before packing or sending the result.
func (ub *UpdateBuilder) BuildLabeledUnicast(p *LabeledUnicastParams) *Update {
	afi := family.AFIIPv4
	if p.Prefix.Addr().Is6() {
		afi = family.AFIIPv6
	}
	// RFC 8950 Section 3; RFC 4798 Section 2.
	if err := ValidateFamilyNextHop(family.Family{AFI: afi, SAFI: family.SAFIMPLSLabel}, p.NextHop, p.LinkLocalNextHop); err != nil {
		return nil
	}
	ub.resetScratch()

	var attrs []attribute.Attribute

	// 1. ORIGIN
	attrs = append(attrs, p.Origin)

	// 2. AS_PATH
	// RFC 6793: AS_PATH encoding depends on ASN4 capability negotiation.
	attrs = ub.appendASPath(attrs, p.ASPath)

	// No NEXT_HOP.
	// RFC 4760 Section 3: "An UPDATE message that carries no NLRI, other than the
	// one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the NEXT_HOP
	// attribute." The next hop rides in MP_REACH_NLRI alone.

	// 4. MED
	attrs = appendMED(attrs, p.MED, p.HasMED)

	// 5. LOCAL_PREF
	attrs = ub.appendLocalPref(attrs, p.LocalPreference, p.HasLocalPreference)

	// 6. ATOMIC_AGGREGATE
	if p.AtomicAggregate {
		attrs = append(attrs, attribute.AtomicAggregate{})
	}

	// 7. AGGREGATOR
	// RFC 6793: AGGREGATOR encoding depends on ASN4 capability.
	if p.HasAggregator {
		attrs = ub.appendAggregator(attrs, p.AggregatorASN, p.AggregatorIP)
	}

	// 8. COMMUNITIES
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

	// 9. ORIGINATOR_ID (RFC 4456)
	if p.OriginatorID != 0 {
		origIP := netip.AddrFrom4([4]byte{
			byte(p.OriginatorID >> 24), byte(p.OriginatorID >> 16),
			byte(p.OriginatorID >> 8), byte(p.OriginatorID),
		})
		attrs = append(attrs, attribute.OriginatorID(origIP))
	}

	// 10. CLUSTER_LIST (RFC 4456)
	if len(p.ClusterList) > 0 {
		cl := make(attribute.ClusterList, len(p.ClusterList))
		copy(cl, p.ClusterList)
		attrs = append(attrs, cl)
	}

	// 14. MP_REACH_NLRI for labeled unicast
	mpReach := ub.buildMPReachLabeledUnicast(p)
	attrs = append(attrs, mpReach)

	// 16. EXTENDED_COMMUNITIES
	if len(p.ExtCommunityBytes) > 0 {
		attrs = append(attrs, &rawAttribute{
			flags: attribute.FlagOptional | attribute.FlagTransitive,
			code:  attribute.AttrExtCommunity,
			data:  p.ExtCommunityBytes,
		})
	}

	// 32. LARGE_COMMUNITIES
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

	// 40. PREFIX_SID (RFC 8669)
	if len(p.PrefixSID) > 0 {
		attrs = append(attrs, &rawAttribute{
			flags: attribute.FlagOptional | attribute.FlagTransitive,
			code:  attrPrefixSID,
			data:  p.PrefixSID,
		})
	}

	// Order attributes as attribute.OrderAttributes does: the MP attribute
	// first (RFC 7606 Section 5.1), then every other attribute by code.
	// Matches the wire-byte order used by ExaBGP fixture round-trip tests.
	// Raw attributes (already-packed pass-through from config) join the same
	// ordering, so each one lands by its type code, not after the block.
	attrBytes := ub.packAttributesOrderedInto(attrs, p.RawAttributeBytes)

	return &Update{
		PathAttributes: attrBytes,
	}
}

// buildMPReachLabeledUnicast constructs MP_REACH_NLRI raw bytes for labeled unicast routes.
//
// RFC 8277 Section 2 - Labeled Unicast NLRI format:
// Length (bits) + Label (3 octets) + Prefix (variable).
//
// RFC 8277 Section 2: "This document does not specify the format of the Network
// Address of Next Hop field of the MP_REACH_NLRI attribute." For an IPv6 next
// hop the field is RFC 2545 Section 3's: "The value of the Length of Next Hop
// Network Address field on a MP_REACH_NLRI attribute shall be set to 16, when
// only a global address is present, or 32 if a link-local address is also
// included in the Next Hop field."
//
//	+0 IPv4 +4                     (IPv4 next hop)
//	+0 Global IPv6 +16             (global only)
//	+0 Global IPv6 +16 Link-Local +32
func (ub *UpdateBuilder) buildMPReachLabeledUnicast(p *LabeledUnicastParams) *rawAttribute {
	var afi uint16
	if p.Prefix.Addr().Is6() {
		afi = 2 // AFI IPv6
	} else {
		afi = 1 // AFI IPv4
	}
	safi := byte(4) // SAFI Labeled Unicast

	// Build next-hop: Plain IP address, then the decided link-local. BuildLabeledUnicast
	// admitted the pair through ValidateFamilyNextHop before this runs.
	nhLen := p.NextHop.BitLen() / 8
	if p.NextHop.Is6() {
		nhLen += p.LinkLocalNextHop.BitLen() / 8
	}

	// Build Labeled Unicast NLRI: Length + Label + Prefix
	labeledNLRI := ub.BuildLabeledUnicastNLRIBytes(p)

	// MP_REACH_NLRI value: AFI(2) + SAFI(1) + NH_Len(1) + NextHop + Reserved(1) + NLRI
	valueLen := 2 + 1 + 1 + nhLen + 1 + len(labeledNLRI)
	value := ub.alloc(valueLen)
	value[0] = byte(afi >> 8)
	value[1] = byte(afi)
	value[2] = safi
	value[3] = byte(nhLen)
	copy(value[4:4+nhLen], p.NextHop.AsSlice())
	if nhLen == 32 {
		ll := p.LinkLocalNextHop.As16()
		copy(value[4+16:4+32], ll[:])
	}
	value[4+nhLen] = 0 // Reserved
	copy(value[5+nhLen:], labeledNLRI)

	return &rawAttribute{
		flags: attribute.FlagOptional,
		code:  attribute.AttrMPReachNLRI,
		data:  value,
	}
}

// BuildLabeledUnicastNLRIBytes builds the labeled unicast NLRI bytes.
//
// RFC 8277 Section 2 - NLRI format:
// Length (1 octet, bits) + Labels (3 octets each) + Prefix (variable).
// RFC 8277 Section 2 - Multiple labels support.
func (ub *UpdateBuilder) BuildLabeledUnicastNLRIBytes(p *LabeledUnicastParams) []byte {
	// Prefix bytes
	prefixBits := p.Prefix.Bits()
	prefixBytes := (prefixBits + 7) / 8
	prefixData := p.Prefix.Addr().AsSlice()[:prefixBytes]

	// RFC 8277: Each label contributes 24 bits (3 bytes)
	labelLen := len(p.Labels) * 3
	// Total bits: labels*24 + prefix bits
	totalBits := len(p.Labels)*24 + prefixBits

	// Build: [path-id] + length + labels + prefix
	// Write labels directly via WriteLabelValues (zero-alloc).
	// RFC 7911: Path Identifier MUST be included when ADD-PATH is negotiated
	var buf []byte
	if ub.AddPath {
		// RFC 7911: Always include 4-byte path ID when ADD-PATH negotiated
		buf = ub.alloc(4 + 1 + labelLen + prefixBytes)
		buf[0] = byte(p.PathID >> 24)
		buf[1] = byte(p.PathID >> 16)
		buf[2] = byte(p.PathID >> 8)
		buf[3] = byte(p.PathID)
		buf[4] = byte(totalBits)
		nlri.WriteLabelValues(buf, 5, p.Labels)
		copy(buf[5+labelLen:], prefixData)
	} else {
		buf = ub.alloc(1 + labelLen + prefixBytes)
		buf[0] = byte(totalBits)
		nlri.WriteLabelValues(buf, 1, p.Labels)
		copy(buf[1+labelLen:], prefixData)
	}

	return buf
}
