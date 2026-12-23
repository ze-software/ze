// Design: docs/architecture/wire/attributes.md -- attribute flags, non-transitive extended communities, and LARGE_COMMUNITY on send
// Overview: session_write.go -- writeUpdateBody, the writer every UPDATE funnels through
// Related: session_prefix_sid.go -- clearLabelIndexTLVs, the Prefix-SID step
// Related: session_non_transitive.go -- communityBoundary, the extended communities that leave on an external session
// Related: session_origin_validation.go -- originValidationStateSendAllowedTo, the RFC 8097 EBGP boundary check
// Related: rfc8092_large_community.go -- largeCommunityRedundant, the repeat check
// RFC: standards/rfc/short/rfc4271.md, standards/rfc/short/rfc4360.md, standards/rfc/short/rfc4760.md, standards/rfc/short/rfc5701.md, standards/rfc/short/rfc8092.md, standards/rfc/short/rfc8097.md, standards/rfc/short/rfc8669.md, standards/rfc/short/rfc8277.md

package reactor

import (
	"bytes"
	"encoding/binary"
	"hash/maphash"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

const (
	// attrFlagsUnusedMask is the lower-order four bits of the Attribute Flags octet.
	attrFlagsUnusedMask = 0x0F
	// extCommunityOctets is the RFC 4360 Section 2 wire length of one extended community.
	extCommunityOctets = 8
)

// normalizeTransmittedUpdate applies normalizeTransmittedUpdateAt as for an
// internal peer, which keeps every extended community (for direct callers and
// tests).
func normalizeTransmittedUpdate(body []byte, encoding *bgpctx.EncodingContext) {
	normalizeTransmittedUpdateAt(body, encoding, communityBoundary{})
}

// normalizeTransmittedUpdateWith applies normalizeTransmittedUpdateAt to a body
// with no provenance and no send context, so without ADD-PATH. When external is
// true the peer is external, with no setting and no exemption, so every
// non-transitive extended community is removed; when false the peer is internal.
func normalizeTransmittedUpdateWith(body []byte, external bool) int {
	return normalizeTransmittedUpdateAt(body, nil, communityBoundary{external: external})
}

// normalizeTransmittedUpdateAt applies, in one walk over the path attributes,
// the rules that bind what Ze transmits whatever produced the attribute: a
// local encoder, a policy edit, a relay of the received bytes, or a plugin's raw
// body. It returns the body's new length; LARGE_COMMUNITY deduplication and the
// removal of non-transitive extended communities can shorten it. encoding is the
// session's send context, read for the ADD-PATH framing of a labeled
// MP_UNREACH_NLRI (setWithdrawalCompatibility). boundary decides which entries
// of EXTENDED_COMMUNITIES and IPV6_EXTENDED_COMMUNITIES leave
// (communityBoundary.filter); an attribute left with none is omitted. An
// attribute whose length is not a multiple of its entry length is left as it is.
//
// body MUST be the session's private write buffer: received bytes are shared by
// every destination and the forward cache, and are never edited.
//
// The walk is bounded by the total path attribute length. On an attribute whose
// header or length overruns the section it stops, leaving that attribute and the
// rest as they are: malformed framing is the validator's, never repaired here.
//
// UPDATE body (RFC 4271 Section 4.3) and one path attribute:
//
//	+-----------------------------------------------------+
//	|   Withdrawn Routes Length (2 octets)                |
//	|   Withdrawn Routes (variable)                       |
//	|   Total Path Attribute Length (2 octets)            | <- rewritten on shrink
//	|   Path Attributes (variable)                        |
//	|   Network Layer Reachability Information (variable) | <- moved up on shrink
//	+-----------------------------------------------------+
//
//	 0                   1                   2
//	+---------------+---------------+---------------+---------------+
//	|  Attr. Flags  |Attr. Type Code| Length (1, or 2 when Extended |
//	|O|T|P|E|0 0 0 0|               |  Length is set)               |
//	+---------------+---------------+---------------+---------------+
func normalizeTransmittedUpdateAt(body []byte, encoding *bgpctx.EncodingContext, boundary communityBoundary) int {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return len(body)
	}
	attrStart := 2 + sections.WithdrawnLen() + 2
	attrsLen := sections.AttrsLen()
	end := len(body)
	for pos := 0; pos+3 <= attrsLen; {
		attrs := body[attrStart : attrStart+attrsLen]
		flags := attribute.AttributeFlags(attrs[pos])
		header := 3
		length := int(attrs[pos+2])
		if flags.IsExtLength() {
			if pos+4 > attrsLen {
				break
			}
			header = 4
			length = int(binary.BigEndian.Uint16(attrs[pos+2:]))
		}
		valueStart := pos + header
		if valueStart+length > attrsLen {
			break
		}
		// RFC 4271 Section 4.3: "The lower-order four bits of the Attribute
		// Flags octet are unused. They MUST be zero when sent and MUST be
		// ignored when received."
		attrs[pos] &^= attrFlagsUnusedMask
		value := attrs[valueStart : valueStart+length]
		code := attribute.AttributeCode(attrs[pos+1])
		if code == attribute.AttrPrefixSID {
			// RFC 8669 Section 3.1
			clearLabelIndexTLVs(attrs, value)
		}
		if code == attribute.AttrMPReachNLRI {
			// RFC 4760 Section 3
			clearMPReachReserved(value)
		}
		if code == attribute.AttrMPUnreachNLRI {
			// RFC 8277 Section 2.4
			setWithdrawalCompatibility(value, encoding)
		}
		if octets := extendedCommunityOctets(code); octets != 0 && length%octets == 0 {
			// RFC 4360 Section 6, RFC 5701 Section 2, RFC 8097 Section 2
			kept := boundary.filter(body[:end], value, code, octets)
			if kept < length {
				if kept == 0 {
					gap := header + length
					attrEnd := attrStart + valueStart + length
					copy(body[attrStart+pos:], body[attrEnd:end])
					end -= gap
					attrsLen -= gap
					//nolint:gosec // attrsLen only shrank from a 16-bit length.
					binary.BigEndian.PutUint16(body[attrStart-2:], uint16(attrsLen))
					continue
				}
				gap := length - kept
				valueEnd := attrStart + valueStart + length
				copy(body[valueEnd-gap:], body[valueEnd:end])
				end -= gap
				attrsLen -= gap
				length = kept
				if header == 4 {
					//nolint:gosec // kept is at most the received length, which fit in 16 bits.
					binary.BigEndian.PutUint16(body[attrStart+pos+2:], uint16(kept))
				} else {
					//nolint:gosec // kept is at most the received length, which fit in 8 bits.
					body[attrStart+pos+2] = byte(kept)
				}
				//nolint:gosec // attrsLen only shrank from a 16-bit length.
				binary.BigEndian.PutUint16(body[attrStart-2:], uint16(attrsLen))
			}
		}
		if code == attribute.AttrLargeCommunity && length%largeCommunityOctets == 0 && largeCommunityRedundant(value) {
			// RFC 8092 Section 3: "Duplicate BGP Large Community values MUST NOT
			// be transmitted."
			kept := compactLargeCommunities(value)
			gap := length - kept
			valueEnd := attrStart + valueStart + length
			copy(body[valueEnd-gap:], body[valueEnd:end])
			end -= gap
			attrsLen -= gap
			length = kept
			if header == 4 {
				//nolint:gosec // kept is at most the received length, which fit in 16 bits.
				binary.BigEndian.PutUint16(body[attrStart+pos+2:], uint16(kept))
			} else {
				//nolint:gosec // kept is at most the received length, which fit in 8 bits.
				body[attrStart+pos+2] = byte(kept)
			}
			//nolint:gosec // attrsLen only shrank from a 16-bit length.
			binary.BigEndian.PutUint16(body[attrStart-2:], uint16(attrsLen))
		}
		pos = valueStart + length
	}
	return end
}

// clearMPReachReserved zeroes the Reserved octet of an MP_REACH_NLRI value, the
// one octet between the next hop and the NLRI. Ze's own encoders already write 0
// there; a relayed attribute carries whatever octet its sender put there.
//
// RFC 4760 Section 3: "A 1 octet field that MUST be set to 0, and SHOULD be
// ignored upon receipt."
//
// value MUST lie in the session's private write buffer, as for
// normalizeTransmittedUpdateWith. A value too short to hold the Length of Next
// Hop octet, or whose next hop leaves no octet after it, is left as it is:
// malformed framing is the validator's, never repaired here.
//
// MP_REACH_NLRI value (RFC 4760 Section 3), with N the Length of Next Hop:
//
//	offset 0    +---------------------------------------------+
//	            | Address Family Identifier (2 octets)        |
//	offset 2    | Subsequent Address Family Identifier (1)    |
//	offset 3    | Length of Next Hop Network Address (1) = N  |
//	offset 4    | Network Address of Next Hop (N octets)      |
//	offset 4+N  | Reserved (1 octet)                          | <- set to 0
//	offset 5+N  | Network Layer Reachability Information      |
//	            +---------------------------------------------+
func clearMPReachReserved(value []byte) {
	if len(value) < 4 {
		return
	}
	reserved := 4 + int(value[3])
	if reserved < len(value) {
		value[reserved] = 0
	}
}

// compactLargeCommunities keeps the first occurrence of each 12-octet value in
// value, in order, moving the kept values to the front in place, and returns the
// octets kept. It allocates nothing: up to largeCommunityPairScanMax values it
// compares against the kept prefix, above it a stack filter whose set bits are
// confirmed against the kept prefix, so the answer is exact either way.
//
// RFC 8092 Section 3: "Duplicate BGP Large Community values MUST NOT be
// transmitted.".
func compactLargeCommunities(value []byte) int {
	count := len(value) / largeCommunityOctets
	filtered := count > largeCommunityPairScanMax
	var seen [1024]uint64
	kept := 0
	for i := range count {
		current := value[i*largeCommunityOctets : (i+1)*largeCommunityOctets]
		check := true
		if filtered {
			bit := uint16(maphash.Bytes(largeCommunitySeed, current))
			word, mask := bit>>6, uint64(1)<<(bit&63)
			check = seen[word]&mask != 0
			seen[word] |= mask
		}
		if check && largeCommunityHeld(value[:kept], current) {
			continue
		}
		copy(value[kept:], current)
		kept += largeCommunityOctets
	}
	return kept
}

// largeCommunityHeld reports whether the whole 12-octet values in held contain
// current.
func largeCommunityHeld(held, current []byte) bool {
	for j := 0; j < len(held); j += largeCommunityOctets {
		if bytes.Equal(current, held[j:j+largeCommunityOctets]) {
			return true
		}
	}
	return false
}

// setWithdrawalCompatibility writes 0x800000 into the Compatibility field of
// every NLRI an MP_UNREACH_NLRI value withdraws, when its family carries the
// field (nlrisplit.CompatibilitySplitter: labeled unicast and VPN). It binds
// every UPDATE Ze transmits, whatever produced it: an API or config withdrawal
// naming a label, a relay of a received withdrawal, or a plugin's raw body.
// normalizeTransmittedUpdate calls it from its one attribute walk. The length
// never changes. encoding is the session's send context, which says whether
// each NLRI leads with an ADD-PATH identifier.
//
// value MUST lie in the session's private write buffer, as for
// normalizeTransmittedUpdate. A section whose framing does not parse is left
// as it is: malformed framing is the validator's, never repaired here. It
// allocates nothing: the marking callbacks capture no variable, so passing one
// to the family's splitter puts nothing on the heap.
//
// MP_UNREACH_NLRI value (RFC 4760 Section 4) and one withdrawn NLRI (RFC 8277
// Section 2.4, Figure 4), after the four-octet Path Identifier when ADD-PATH is
// negotiated for the family (RFC 7911 Section 3):
//
//	+---------------------------------------------------------+
//	| AFI (2 octets) | SAFI (1 octet) | Withdrawn Routes (var) |
//	+---------------------------------------------------------+
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|    Length     |        Compatibility                          |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                          Prefix (RD first for SAFI 128)       ~
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Offset 0 is the Length octet, offsets 1 to 3 the Compatibility field.
func setWithdrawalCompatibility(value []byte, encoding *bgpctx.EncodingContext) {
	if len(value) < 3 {
		return
	}
	fam := family.Family{AFI: family.AFI(binary.BigEndian.Uint16(value)), SAFI: family.SAFI(value[2])}
	split := nlrisplit.CompatibilitySplitter(fam)
	if split == nil {
		return
	}
	section := value[3:]
	addPath := encoding.AddPathFor(fam)
	// The counting pass: nothing is rewritten unless the whole section frames,
	// so a malformed section reaches the wire unchanged.
	if _, err := split(section, addPath, nil); err != nil {
		return
	}
	mark := markCompatibility
	if addPath {
		mark = markCompatibilityAddPath
	}
	_, _ = split(section, addPath, mark) //nolint:errcheck // the counting pass above framed this section without error
}

// markCompatibility sets the Compatibility field of one withdrawn NLRI framed
// with no ADD-PATH identifier: [length:1][Compatibility:3][prefix].
func markCompatibility(route []byte) bool {
	writeCompatibility(route, 1)
	return true
}

// markCompatibilityAddPath is markCompatibility after the four-octet Path
// Identifier: [path id:4][length:1][Compatibility:3][prefix].
func markCompatibilityAddPath(route []byte) bool {
	writeCompatibility(route, 5)
	return true
}

// writeCompatibility writes 0x800000 at route[field:field+3], when route holds
// it.
func writeCompatibility(route []byte, field int) {
	if len(route) < field+3 {
		return
	}
	// RFC 8277 Section 2.4: "Upon transmission, the Compatibility field SHOULD
	// be set to 0x800000."
	route[field], route[field+1], route[field+2] = 0x80, 0x00, 0x00
}
