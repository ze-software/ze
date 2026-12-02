// Design: docs/architecture/wire/attributes.md -- AS-PATH wire encoding
// RFC: standards/rfc/short/rfc6793.md -- ASN4-to-ASN2 transcoding for RS-client forwarding
// RFC: standards/rfc/short/rfc7947.md -- Route Server: MUST NOT modify AS_PATH semantics
// Related: aspath_slot.go -- ASPathEdit, the edit-set rail that prepends on EBGP egress
// Related: aspath_collapse.go -- CollapseAS4Family, the ingest step that makes every
// payload here four-octet truth, which is why this file only narrows
// Related: aspath_as4.go -- shared AS4_PATH construction rule (RFC 6793 Section 4.2.2)

package wireu

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TranscodeASPath narrows the AS-path family of a four-octet UPDATE payload for
// an OLD-speaker destination, without prepending any AS numbers.
//
// It narrows only. Every payload on the forward path is four-octet truth,
// because the ingest collapse reconciles the AS-path family once per received
// UPDATE (aspath_collapse.go, CollapseAS4Family) and relabels the encoding
// context, so widening has no caller left and the direction is a defect rather
// than a request. A two-octet source is therefore REFUSED: answering 0 would
// hand the destination a two-octet AS_PATH labeled four-octet, which is a
// silently wrong answer rather than a reported one (ai/rules/principles.md).
//
// RFC 6793 Section 4.2.2: when sending to an OLD speaker, an AS number above
// 65535 is encoded as AS_TRANS (23456) in AS_PATH, and the real four-octet
// values are carried in a new AS4_PATH attribute. The AGGREGATOR follows the
// same rule through AS4_AGGREGATOR.
//
// RFC 7947 Section 2.2.2: a route server MUST NOT modify AS_PATH for an RS
// client. Narrowing preserves the AS numbers and changes only the wire
// encoding, so it does not violate that rule.
//
// Returns 0 when srcASN4 == dstASN4, which is the destination that needs no
// work at all. Returns the number of bytes written to dst on success.
//
// RFC 4271 Section 4.3: "This 2-octet unsigned integer indicates the total
// length of the Path Attributes field in octets."
//
// RFC 4271 Section 5: "If a path with a recognized, transitive optional attribute
// is accepted and passed along to other BGP peers and the Partial bit in the
// Attribute Flags octet is set to 1 by some previous AS, it MUST NOT be set back
// to 0 by the current AS." Narrowing a surviving AGGREGATOR retains that fact.
//
// UPDATE body offsets (w = withdrawn length, a = total attribute length):
//
//	0       2       2+w     4+w             4+w+a
//	+-------+-------+-------+---------------+-------------+
//	| w (2) | routes| a (2) | attributes(a) | NLRI        |
//	+-------+-------+-------+---------------+-------------+
//
// Headers and values must fit inside the attribute section, not in the NLRI.
func TranscodeASPath(dst, payload []byte, srcASN4, dstASN4 bool) (int, error) {
	if srcASN4 == dstASN4 {
		return 0, nil
	}
	if !srcASN4 {
		return 0, fmt.Errorf("transcode AS_PATH: %w", ErrASPathSourceNotASN4)
	}

	if len(payload) < 4 {
		return 0, fmt.Errorf("transcode AS_PATH: %w", ErrUpdateTruncated)
	}

	wdLen := int(binary.BigEndian.Uint16(payload[0:2]))
	if len(payload) < 2+wdLen+2 {
		return 0, fmt.Errorf("transcode AS_PATH: %w", ErrUpdateTruncated)
	}

	attrLenOff := 2 + wdLen
	attrLen := int(binary.BigEndian.Uint16(payload[attrLenOff : attrLenOff+2]))
	attrsStart := attrLenOff + 2
	attrsEnd := attrsStart + attrLen

	if len(payload) < attrsEnd {
		return 0, fmt.Errorf("transcode AS_PATH: %w", ErrUpdateTruncated)
	}

	aspAttrOff := -1
	aspHdrLen := 0
	aspValueLen := 0
	as4AttrOff := -1
	as4HdrLen := 0
	as4ValueLen := 0
	aggAttrOff := -1
	aggHdrLen := 0
	aggValueLen := 0
	as4AggAttrOff := -1
	as4AggHdrLen := 0
	as4AggValueLen := 0

	off := attrsStart
	for off < attrsEnd {
		if off+3 > attrsEnd {
			return 0, fmt.Errorf("transcode AS_PATH: truncated attribute at offset %d: %w", off, ErrUpdateMalformed)
		}

		flags := attribute.AttributeFlags(payload[off])
		code := attribute.AttributeCode(payload[off+1])

		var length int
		var hdrLen int
		if flags.IsExtLength() {
			if off+4 > attrsEnd {
				return 0, fmt.Errorf("transcode AS_PATH: truncated ext-length attribute: %w", ErrUpdateMalformed)
			}
			length = int(binary.BigEndian.Uint16(payload[off+2 : off+4]))
			hdrLen = 4
		} else {
			length = int(payload[off+2])
			hdrLen = 3
		}

		if off+hdrLen+length > attrsEnd {
			return 0, fmt.Errorf("transcode AS_PATH: attribute value overflows the attribute section: %w", ErrUpdateMalformed)
		}

		if code == attribute.AttrASPath {
			aspAttrOff = off
			aspHdrLen = hdrLen
			aspValueLen = length
		}
		if code == attribute.AttrAS4Path {
			as4AttrOff = off
			as4HdrLen = hdrLen
			as4ValueLen = length
		}
		if code == attribute.AttrAggregator {
			aggAttrOff = off
			aggHdrLen = hdrLen
			aggValueLen = length
		}
		if code == attribute.AttrAS4Aggregator {
			as4AggAttrOff = off
			as4AggHdrLen = hdrLen
			as4AggValueLen = length
		}

		off += hdrLen + length
	}

	if aspAttrOff == -1 && aggAttrOff == -1 {
		if len(dst) < len(payload) {
			return 0, fmt.Errorf("transcode AS_PATH: destination buffer holds %d octets, need %d",
				len(dst), len(payload))
		}
		return copy(dst, payload), nil
	}

	// --- AS_PATH transcoding ---

	var existingPath *attribute.ASPath
	var newASPValueLen, newASPHdrLen int
	if aspAttrOff != -1 {
		aspValueStart := aspAttrOff + aspHdrLen
		aspValue := payload[aspValueStart : aspValueStart+aspValueLen]

		var err error
		existingPath, err = attribute.ParseASPath(aspValue, srcASN4)
		if err != nil {
			return 0, fmt.Errorf("transcode AS_PATH: parse existing: %w", err)
		}

		newASPValueLen = existingPath.LenWithASN4(dstASN4)
		newASPHdrLen = 3
		if newASPValueLen > 255 {
			newASPHdrLen = 4
		}
	}

	// RFC 6793 Section 4.2.2: emit AS4_PATH when the path holds a non-mappable
	// ASN and the destination is an OLD speaker. as4PathForPath owns the rule.
	as4Path := as4PathForPath(existingPath, dstASN4)
	newAS4WireSize := as4PathWireSize(as4Path)

	// --- AGGREGATOR transcoding (RFC 6793 Section 4.2.2) ---

	var aggASN uint32
	var aggIP []byte
	var needAS4Agg bool
	var newAggValueLen int
	if aggAttrOff != -1 && aggValueLen == 8 {
		aggValueStart := aggAttrOff + aggHdrLen
		aggASN = binary.BigEndian.Uint32(payload[aggValueStart : aggValueStart+4])
		aggIP = payload[aggValueStart+4 : aggValueStart+8]
		needAS4Agg = aggASN > 65535
		newAggValueLen = 6
	}

	// --- Compute new attrLen ---

	newAttrLen := attrLen

	if aspAttrOff != -1 {
		newAttrLen += (newASPHdrLen + newASPValueLen) - (aspHdrLen + aspValueLen)
	}
	if as4AttrOff != -1 {
		newAttrLen -= as4HdrLen + as4ValueLen
	}
	newAttrLen += newAS4WireSize

	if newAggValueLen != 0 {
		newAggHdrLen := 3
		newAttrLen += (newAggHdrLen + newAggValueLen) - (aggHdrLen + aggValueLen)
	}
	if as4AggAttrOff != -1 && newAggValueLen != 0 {
		newAttrLen -= as4AggHdrLen + as4AggValueLen
	}
	if needAS4Agg {
		newAttrLen += 3 + 8 // header(3) + AS4_AGGREGATOR value(8)
	}

	// An AGGREGATOR value under two octets is discarded below and marked by a
	// REBUILT tombstone rather than an in-place one, because the space it
	// occupies cannot hold the (code, reason) pair. The marker's header preserves
	// the original Extended Length bit (0x50 mask), so only the value length
	// changes from aggValueLen to TombstoneMinValueLen.
	rebuiltTombstone := aggAttrOff != -1 && aggValueLen < TombstoneMinValueLen
	if rebuiltTombstone {
		newAttrLen += TombstoneMinValueLen - aggValueLen
	}

	if newAttrLen < 0 {
		return 0, fmt.Errorf("transcode AS_PATH: computed negative path attributes length %d: %w",
			newAttrLen, ErrUpdateMalformed)
	}
	if newAttrLen > math.MaxUint16 {
		return 0, fmt.Errorf("transcode AS_PATH: transcoded path attributes length %d exceeds max %d",
			newAttrLen, math.MaxUint16)
	}
	requiredSize := attrsStart + newAttrLen + (len(payload) - attrsEnd)
	if len(dst) < requiredSize {
		return 0, fmt.Errorf("transcode AS_PATH: destination buffer holds %d octets, need %d",
			len(dst), requiredSize)
	}

	// --- Build output: iterate attributes, replace/skip special ones ---

	n := copy(dst, payload[:attrsStart])

	off = attrsStart
	for off < attrsEnd {
		flags := attribute.AttributeFlags(payload[off])
		code := attribute.AttributeCode(payload[off+1])
		var length, hdrLen int
		if flags.IsExtLength() {
			length = int(binary.BigEndian.Uint16(payload[off+2 : off+4]))
			hdrLen = 4
		} else {
			length = int(payload[off+2])
			hdrLen = 3
		}

		// Transcode only AS-path-family attributes; copy all other codes unchanged.
		// Matching by offset keeps the written byte count identical to newAttrLen
		// even if a malformed input carried a duplicate attribute code.
		//exhaustive:ignore
		switch code {
		case attribute.AttrASPath:
			if off == aspAttrOff {
				n += attribute.WriteHeaderTo(dst, n, attribute.FlagTransitive,
					attribute.AttrASPath, uint16(newASPValueLen)) //nolint:gosec // bounded by newAttrLen <= math.MaxUint16
				n += existingPath.WriteToWithASN4(dst, n, dstASN4)
			} else {
				n += copy(dst[n:], payload[off:off+hdrLen+length])
			}

		case attribute.AttrAS4Path:
			if off != as4AttrOff {
				n += copy(dst[n:], payload[off:off+hdrLen+length])
			}
			// Otherwise skip: replaced by new AS4_PATH appended at end.

		case attribute.AttrAggregator:
			if off != aggAttrOff {
				n += copy(dst[n:], payload[off:off+hdrLen+length])
				break
			}
			switch {
			case newAggValueLen != 0:
				n += attribute.WriteHeaderTo(dst, n,
					attribute.FlagOptional|attribute.FlagTransitive|(flags&attribute.FlagPartial),
					attribute.AttrAggregator, uint16(newAggValueLen)) //nolint:gosec // bounded by BGP max
				// RFC 6793 Section 4.2.2: "set the AS number field in the existing
				// AGGREGATOR attribute to the reserved AS number, AS_TRANS".
				asn := aggASN
				if asn > 65535 {
					asn = asTrans
				}
				binary.BigEndian.PutUint16(dst[n:], uint16(asn)) //nolint:gosec // AS_TRANS handles overflow
				n += 2
				n += copy(dst[n:], aggIP)
			case length != 6 && length != 8:
				// Genuinely malformed: no other AGGREGATOR length is readable
				// (RFC 4271 Section 5.1.7, RFC 6793 Section 4.2.2). RFC 7606
				// Section 7.7 makes it an "attribute discard", and Section 2 says
				// what that is: "the malformed attribute MUST be discarded and the
				// UPDATE message continues to be processed." Discarded is not
				// forwarded, so the attribute does not survive either branch below.
				//
				// The two branches differ only in the FORM of the marker, because
				// they differ in the space available. WriteTombstone marks the
				// attribute where it sits and inherits its length, which needs the
				// two octets the (code, reason) pair occupies; its zero return is
				// the guard that says the in-place form does not fit. Under that
				// length the discard takes the rebuild procedure of
				// draft-mangin-idr-attr-tombstone-00 Section 5.1 instead, writing a
				// marker of fixed size in place of the attribute, which is also
				// what the prepend rail records for every malformed length
				// (aspath_slot.go, recordAggregatorDiscard).
				if tn := WriteTombstone(dst, n, payload[off], attribute.AttrAggregator, hdrLen, length, TombstoneInvalidLength); tn > 0 {
					n += tn
					break
				}
				n += attribute.WriteHeaderTo(dst, n,
					// draft-mangin-idr-attr-tombstone-00 Section 4.2:
					// new_flags = 0x80 | (original_flags & 0x50).
					attribute.AttributeFlags(0x80|(payload[off]&0x50)),
					attribute.AttrTombstone, TombstoneMinValueLen)
				dst[n] = byte(attribute.AttrAggregator)
				dst[n+1] = TombstoneInvalidLength
				n += TombstoneMinValueLen
			default:
				// Well formed but not re-encodable at this width. Optional
				// transitive, so it travels on unchanged (RFC 4271 Section 5.1.7).
				n += copy(dst[n:], payload[off:off+hdrLen+length])
			}

		case attribute.AttrAS4Aggregator:
			if off == as4AggAttrOff {
				if newAggValueLen != 0 {
					// Skip: replaced by new AS4_AGGREGATOR appended at end.
					break
				}
			}
			n += copy(dst[n:], payload[off:off+hdrLen+length])

		default:
			n += copy(dst[n:], payload[off:off+hdrLen+length])
		}

		off += hdrLen + length
	}

	// Append new AS4_PATH.
	n += writeAS4PathAttr(dst, n, as4Path)

	// Append new AS4_AGGREGATOR.
	if needAS4Agg {
		n += attribute.WriteHeaderTo(dst, n,
			attribute.FlagOptional|attribute.FlagTransitive,
			attribute.AttrAS4Aggregator, 8)
		binary.BigEndian.PutUint32(dst[n:], aggASN)
		n += 4
		n += copy(dst[n:], aggIP)
	}

	// Copy NLRI.
	n += copy(dst[n:], payload[attrsEnd:])

	// Update attrLen.
	binary.BigEndian.PutUint16(dst[attrLenOff:attrLenOff+2], uint16(newAttrLen)) //nolint:gosec // checked <= math.MaxUint16 above

	return n, nil
}
