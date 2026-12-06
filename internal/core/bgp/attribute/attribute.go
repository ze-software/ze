// Design: docs/architecture/wire/attributes.md — path attribute encoding
// RFC: rfc/short/rfc4271.md — path attribute definitions (Section 5)
// Related: builder.go — the intent collector that emits through WriteAttrTo and AttrWireLen
//
// Package attribute implements BGP path attributes.
//
// RFC 4271 Section 4.3 defines the path attribute format:
//   - Attribute Type: 2 octets (flags + type code)
//   - Attribute Length: 1 or 2 octets (based on Extended Length flag)
//   - Attribute Value: variable
//
// RFC 4271 Section 5 defines path attribute semantics and categories:
//   - Well-known mandatory
//   - Well-known discretionary
//   - Optional transitive
//   - Optional non-transitive
package attribute

import (
	"encoding/binary"
	"errors"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Errors for attribute parsing and validation.
// RFC 4271 Section 6.3 specifies UPDATE message error handling.
var (
	ErrShortData      = errors.New("attribute: short data")
	ErrInvalidLength  = errors.New("attribute: invalid length")
	ErrUnknownCode    = errors.New("attribute: unknown code")
	ErrMalformedValue = errors.New("attribute: malformed value")
	// ErrMalformedASPath indicates a malformed AS_PATH attribute.
	// RFC 4271 Section 6.3: Error Subcode 11 - Malformed AS_PATH.
	// Returned when segment type is invalid (not 1-4) or path exceeds max length.
	ErrMalformedASPath = errors.New("attribute: malformed AS_PATH")
)

// AttributeCode identifies a path attribute type (RFC 4271 Section 5).
type AttributeCode uint8

// Path attribute type codes.
// RFC 4271 Section 4.3 defines type codes 1-7.
// RFC 4271 Section 5 defines attribute semantics.
const (
	AttrOrigin             AttributeCode = 1   // RFC 4271 Section 4.3a, 5.1.1 - well-known mandatory
	AttrASPath             AttributeCode = 2   // RFC 4271 Section 4.3b, 5.1.2 - well-known mandatory
	AttrNextHop            AttributeCode = 3   // RFC 4271 Section 4.3c, 5.1.3 - well-known mandatory
	AttrMED                AttributeCode = 4   // RFC 4271 Section 4.3d, 5.1.4 - optional non-transitive
	AttrLocalPref          AttributeCode = 5   // RFC 4271 Section 4.3e, 5.1.5 - well-known (IBGP only)
	AttrAtomicAggregate    AttributeCode = 6   // RFC 4271 Section 4.3f, 5.1.6 - well-known discretionary
	AttrAggregator         AttributeCode = 7   // RFC 4271 Section 4.3g, 5.1.7 - optional transitive
	AttrCommunity          AttributeCode = 8   // RFC 1997
	AttrOriginatorID       AttributeCode = 9   // RFC 4456
	AttrClusterList        AttributeCode = 10  // RFC 4456
	AttrMPReachNLRI        AttributeCode = 14  // RFC 4760
	AttrMPUnreachNLRI      AttributeCode = 15  // RFC 4760
	AttrExtCommunity       AttributeCode = 16  // RFC 4360
	AttrAS4Path            AttributeCode = 17  // RFC 6793
	AttrAS4Aggregator      AttributeCode = 18  // RFC 6793
	AttrTunnelEncap        AttributeCode = 23  // RFC 9012
	AttrTrafficEngineering AttributeCode = 24  // RFC 5543
	AttrIPv6ExtCommunity   AttributeCode = 25  // RFC 5701
	AttrAIGP               AttributeCode = 26  // RFC 7311
	AttrLargeCommunity     AttributeCode = 32  // RFC 8092
	AttrPrefixSID          AttributeCode = 40  // RFC 8669
	AttrSet                AttributeCode = 128 // RFC 6368
	AttrTombstone          AttributeCode = 252 // draft-mangin-idr-attr-tombstone-00 (provisional)
)

// attrCodeNames is written by RegisterName and RegisterNameOnly, never authored: the core
// attributes arrive from coreAttributes (flags_spec.go) and a plugin's attribute from its
// own registration.
var attrCodeNames = map[AttributeCode]string{}

// recognizedCodes is attrCodeNames in bit-set form: bit N is set when ze holds a
// meaning for attribute type code N. It is DERIVED from that map, never authored,
// so the map stays the one place a recognized attribute is declared.
//
// A bit set rather than the map itself because the receive path asks this question
// once per attribute per UPDATE (ai/rules/performance.md): the answer is a shift
// and a mask over 32 bytes, with no hash and no pointer chase. SpanIndex.presence
// carries the same 256-bit-set idiom for the same reason.
var recognizedCodes [4]uint64

func markRecognized(c AttributeCode) { recognizedCodes[c>>6] |= 1 << (c & 63) }

// RegisterName registers an attribute code, its display name, and the Optional and
// Transitive values its own specification fixes.
// MUST only be called from init() functions. Not safe for concurrent use.
//
// Registering a name is also what makes the code RECOGNIZED (see Recognized), so
// a plugin that stops being built takes its attribute's recognition with it and
// ze passes that attribute along as an unknown one again.
//
// The flags specification travels with the name because RFC 7606 Section 3.c judges a
// received Attribute Flags octet against the values the attribute's own specification
// fixes, and an attribute ze recognizes but declares nothing for is accepted with any
// flags. The two arguments make that state unreachable from outside this package:
// FlagsSpec has no exported field, so the three constructors in flags_spec.go are the only
// way to build one, and the zero value declares nothing and panics here. A plugin author
// who has no answer for an attribute's flags has RegisterNameOnly, which claims no
// recognition either.
func RegisterName(code AttributeCode, name string, flags FlagsSpec) {
	if !flags.declared() {
		// A programmer error at init, so the daemon refuses to start rather than run with
		// an attribute nothing judges the flags of (docs/contributing/ze-go-style.md,
		// "Assertions, in a language that has none").
		panic("BUG: attribute " + name + " registered with no Optional or Transitive declaration")
	}
	attrCodeNames[code] = name
	flagsSpecs[code] = flags
	markRecognized(code)
}

// RegisterNameOnly registers a display name WITHOUT claiming ze holds a meaning
// for the code.
//
// The two are separate questions and only one of them is about rendering. A name
// makes a log line and a JSON dump readable; RECOGNITION is what RFC 4271
// Section 5 hangs its forwarding obligations on, and claiming it for an
// attribute no parser reads makes ze forward an unrecognized OPTIONAL TRANSITIVE
// attribute with the Partial bit CLEAR, which Section 9 forbids. The next
// speaker is then told ze understood something it never looked at.
//
// Use this when ze can NAME an attribute and nothing more. Use RegisterName when
// a parser exists, which is the claim that function makes.
//
// It declares no flags specification either, and that is the same claim read twice: an
// attribute ze does not recognize is passed on unchanged under RFC 4271 Section 5, so ze
// judges no bit of a flags octet it holds no specified values for.
func RegisterNameOnly(code AttributeCode, name string) {
	attrCodeNames[code] = name
}

// Recognized reports whether ze holds a meaning for this attribute type code.
//
// RFC 4271 Section 5 hangs two obligations on the answer: an UNRECOGNIZED
// transitive optional attribute must be passed along with the Partial bit set,
// and an unrecognized non-transitive one must not be passed along at all. The set
// is the names registry, which every attribute ze implements joins -- the core
// codes in attrCodeNames, and a plugin's own code through RegisterName.
func (c AttributeCode) Recognized() bool {
	return recognizedCodes[c>>6]&(1<<(c&63)) != 0
}

// String returns the attribute name.
func (c AttributeCode) String() string {
	if name, ok := attrCodeNames[c]; ok {
		return name
	}
	var b textbuf.Buffer
	return b.Reset().Str("UNKNOWN(").Int(int64(c)).Byte(')').String()
}

// AttributeFlags are the attribute flags (RFC 4271 Section 4.3).
//
// RFC 4271 Section 4.3 defines the Attribute Flags octet:
//   - Bit 0 (0x80): Optional bit - 1=optional, 0=well-known
//   - Bit 1 (0x40): Transitive bit - 1=transitive, 0=non-transitive
//   - Bit 2 (0x20): Partial bit - 1=partial, 0=complete
//   - Bit 3 (0x10): Extended Length bit - 1=2-octet length, 0=1-octet length
//   - Bits 4-7: Unused, MUST be zero when sent, MUST be ignored when received
type AttributeFlags uint8

// Attribute flag bits per RFC 4271 Section 4.3.
const (
	// FlagOptional: RFC 4271 Section 4.3 - "defines whether the attribute is
	// optional (if set to 1) or well-known (if set to 0).".
	FlagOptional AttributeFlags = 0x80

	// FlagTransitive: RFC 4271 Section 4.3 - "defines whether an optional
	// attribute is transitive (if set to 1) or non-transitive (if set to 0).
	// For well-known attributes, the Transitive bit MUST be set to 1.".
	FlagTransitive AttributeFlags = 0x40

	// FlagPartial: RFC 4271 Section 4.3 - "defines whether the information
	// contained in the optional transitive attribute is partial (if set to 1)
	// or complete (if set to 0). For well-known attributes and for optional
	// non-transitive attributes, the Partial bit MUST be set to 0.".
	FlagPartial AttributeFlags = 0x20

	// FlagExtLength: RFC 4271 Section 4.3 - "defines whether the Attribute
	// Length is one octet (if set to 0) or two octets (if set to 1).".
	FlagExtLength AttributeFlags = 0x10
)

// IsOptional returns true if the optional flag is set (RFC 4271 Section 4.3 bit 0).
func (f AttributeFlags) IsOptional() bool { return f&FlagOptional != 0 }

// IsTransitive returns true if the transitive flag is set (RFC 4271 Section 4.3 bit 1).
func (f AttributeFlags) IsTransitive() bool { return f&FlagTransitive != 0 }

// IsPartial returns true if the partial flag is set (RFC 4271 Section 4.3 bit 2).
func (f AttributeFlags) IsPartial() bool { return f&FlagPartial != 0 }

// IsExtLength returns true if extended length is used (RFC 4271 Section 4.3 bit 3).
func (f AttributeFlags) IsExtLength() bool { return f&FlagExtLength != 0 }

// ParseHeader parses an attribute header and returns flags, code, length, header length.
//
// RFC 4271 Section 4.3 defines the path attribute header format:
//
//	 0                   1
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Attr. Flags  |Attr. Type Code|
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// If Extended Length bit is 0: third octet contains 1-octet length (header=3).
// If Extended Length bit is 1: third/fourth octets contain 2-octet length (header=4).
func ParseHeader(data []byte) (flags AttributeFlags, code AttributeCode, length uint16, hdrLen int, err error) {
	if len(data) < 3 {
		return 0, 0, 0, 0, ErrShortData
	}

	flags = AttributeFlags(data[0])
	code = AttributeCode(data[1])

	// RFC 4271 Section 4.3: Extended Length bit determines length field size
	if flags.IsExtLength() {
		if len(data) < 4 {
			return 0, 0, 0, 0, ErrShortData
		}
		length = binary.BigEndian.Uint16(data[2:4])
		hdrLen = 4
	} else {
		length = uint16(data[2])
		hdrLen = 3
	}

	return flags, code, length, hdrLen, nil
}

// Attribute is the interface for all BGP path attributes.
//
// RFC 4271 Section 4.3 defines path attributes as triples:
// <attribute type, attribute length, attribute value>
//
// RFC 4271 Section 5 defines attribute categories and processing rules.
type Attribute interface {
	// Code returns the attribute type code (RFC 4271 Section 4.3).
	Code() AttributeCode

	// Flags returns the attribute flags (RFC 4271 Section 4.3).
	Flags() AttributeFlags

	// Len returns the attribute value length in octets (excluding header).
	Len() int

	// WriteTo writes the attribute value (excluding header) into buf at offset.
	// Returns number of bytes written.
	// Caller guarantees buf has sufficient capacity.
	WriteTo(buf []byte, off int) int

	// WriteToWithContext writes the attribute value with context-dependent encoding.
	// Returns number of bytes written.
	//
	// Caller guarantees buf has sufficient capacity. ValueLenWithContext under
	// the SAME dstCtx is the query that establishes it. Len() counts the
	// four-octet AS form, so it over-counts a two-octet destination and never
	// under-counts it (RFC 6793 Section 4.1). Any other size can be short.
	//
	// There is no checked counterpart, by design. Every caller sizes its buffer
	// from that query first. A bounds check here re-derives the same number one
	// call deeper, so it always agrees.
	//
	//   - attribute.packWithContext sums AttributesSizeWithContext.
	//   - rib.packAttributesWithASPath sums AttrWireLen, AttrWireLenWithContext
	//     and AttributesSizeWithContext.
	//   - reactor.announceAttrs.add reserves ValueLenWithContext octets, then
	//     rejects a write whose return disagrees with that count.
	WriteToWithContext(buf []byte, off int, srcCtx, dstCtx *bgpctx.EncodingContext) int
}

// WriteHeaderTo writes an attribute header into buf at offset.
// Returns number of bytes written (3 or 4).
// Automatically sets FlagExtLength if length > 255.
func WriteHeaderTo(buf []byte, off int, flags AttributeFlags, code AttributeCode, length uint16) int {
	if length > 255 {
		flags |= FlagExtLength
	}

	if flags.IsExtLength() {
		buf[off] = byte(flags)
		buf[off+1] = byte(code)
		buf[off+2] = byte(length >> 8)
		buf[off+3] = byte(length)
		return 4
	}

	buf[off] = byte(flags)
	buf[off+1] = byte(code)
	buf[off+2] = byte(length)
	return 3
}

// AttrWireLen returns the total wire size (header + value) WriteAttrTo writes for
// attr.
//
// It has to agree with WriteHeaderTo, which promotes to the 4-octet extended-length
// header when the value exceeds 255 octets (RFC 4271 Section 4.3). A caller that
// sizes a buffer, shifts a tail, or bounds a region by this number and then writes
// with WriteAttrTo would corrupt the block on a disagreement rather than merely
// mis-size it, so both derive the header class from the same two conditions.
func AttrWireLen(attr Attribute) int {
	return attrWireLenForValue(attr, attr.Len())
}

// AttrWireLenWithContext is AttrWireLen for a destination encoding context, so an
// AS_PATH or AGGREGATOR sized here matches what WriteAttrToWithContext writes
// (RFC 6793: two- versus four-octet AS numbers).
//
// Exported for the same reason AttrWireLen is. A caller outside this package that
// sizes one attribute under a context has to derive the header class from the two
// conditions WriteHeaderTo uses, and a local re-statement of that arithmetic is a
// second declaration of the fact this function owns. The rib commit rail carried
// one until 2026-09-07, and it had dropped the IsExtLength term, so it under-sized
// by one octet any attribute whose flags already carried the bit over a value of
// 255 octets or fewer.
func AttrWireLenWithContext(attr Attribute, dstCtx *bgpctx.EncodingContext) int {
	return attrWireLenForValue(attr, ValueLenWithContext(attr, dstCtx))
}

func attrWireLenForValue(attr Attribute, valueLen int) int {
	if valueLen < 0 {
		return -1
	}
	if valueLen > 255 || attr.Flags().IsExtLength() {
		return 4 + valueLen
	}
	return 3 + valueLen
}

// ValueLenWithContext returns the attribute VALUE length under a destination
// encoding context, which is the length WriteAttrToWithContext puts in the header.
//
// It exposes the arithmetic WriteAttrToWithContext already does internally, so a
// caller that must know the value size before writing (a size query, a region
// bound) reads it from the same place rather than restating the context-dependent
// type switch (RFC 6793 Section 4.1).
func ValueLenWithContext(attr Attribute, dstCtx *bgpctx.EncodingContext) int {
	return attrLenWithContext(attr, dstCtx)
}

// WriteAttrTo writes a complete attribute (header + value) into buf at offset.
// Returns total bytes written.
func WriteAttrTo(attr Attribute, buf []byte, off int) int {
	valueLen := attr.Len()
	hdrLen := WriteHeaderTo(buf, off, attr.Flags(), attr.Code(), uint16(valueLen)) //nolint:gosec // G115: valueLen bounded by BGP attr max (65535)
	n := attr.WriteTo(buf, off+hdrLen)
	return hdrLen + n
}

// WriteAttrToWithLen writes a complete attribute (header + value) into buf at offset,
// using a pre-computed value length to avoid a redundant Len() call.
// Use when the caller already knows the attribute's value length.
func WriteAttrToWithLen(attr Attribute, buf []byte, off, valueLen int) int {
	hdrLen := WriteHeaderTo(buf, off, attr.Flags(), attr.Code(), uint16(valueLen)) //nolint:gosec // G115: valueLen bounded by BGP attr max (65535)
	n := attr.WriteTo(buf, off+hdrLen)
	return hdrLen + n
}

// WriteAttrToWithContext writes a complete attribute with context-dependent encoding.
// Returns total bytes written.
// Zero-allocation: calculates length without packing.
func WriteAttrToWithContext(attr Attribute, buf []byte, off int, srcCtx, dstCtx *bgpctx.EncodingContext) int {
	// Get context-dependent length
	// For AS_PATH, length depends on ASN4 context; for others, Len() is sufficient
	valueLen := attrLenWithContext(attr, dstCtx)

	hdrLen := WriteHeaderTo(buf, off, attr.Flags(), attr.Code(), uint16(valueLen)) //nolint:gosec // G115: valueLen bounded by BGP attr max (65535)
	n := attr.WriteToWithContext(buf, off+hdrLen, srcCtx, dstCtx)
	return hdrLen + n
}

// attrLenWithContext returns the attribute value length accounting for context.
//
// Context-dependent attributes (RFC 6793):
//   - AS_PATH: 2-byte vs 4-byte ASN encoding
//   - AGGREGATOR: 6-byte vs 8-byte format
//
// For other attributes: returns Len() (context-independent).
func attrLenWithContext(attr Attribute, dstCtx *bgpctx.EncodingContext) int {
	switch a := Unwrap(attr).(type) {
	case *ASPath:
		return a.LenWithContext(nil, dstCtx)
	case *Aggregator:
		return a.LenWithContext(nil, dstCtx)
	}
	// All other attributes have context-independent length
	return attr.Len()
}
