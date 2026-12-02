// Design: docs/architecture/wire/nlri.md — NLRI encoding and decoding
// RFC: standards/rfc/short/rfc4271.md — IPv4 unicast NLRI encoding (Section 4.3)
//
// Package nlri implements BGP Network Layer Reachability Information encoding.
//
// RFC 4271 Section 4.3 - UPDATE Message Format:
// NLRI is encoded as one or more 2-tuples of the form <length, prefix>:
//
//	+---------------------------+
//	|   Length (1 octet)        |
//	+---------------------------+
//	|   Prefix (variable)       |
//	+---------------------------+
//
// RFC 4760 Section 5 - NLRI Encoding:
// Extends RFC 4271 NLRI encoding for multiprotocol (IPv6, VPN, etc.).
// Same <length, prefix> format applies to all address families.
//
// RFC 7911 Section 3 - Extended NLRI Encodings:
// ADD-PATH extends NLRI by prepending a 4-octet Path Identifier.
// Path ID handling is done by WriteNLRI(), not by the NLRI type itself.
package nlri

import (
	"encoding/binary"
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
)

// Errors for INET parsing.
var (
	ErrShortRead      = errors.New("nlri: short read")
	ErrInvalidPrefix  = errors.New("nlri: invalid prefix length")
	ErrInvalidAddress = errors.New("nlri: invalid address")

	// ErrPathIDTruncated reports a section that ADD-PATH says carries a 4-octet
	// Path Identifier and that holds fewer than four octets.
	ErrPathIDTruncated = errors.New("nlri: truncated ADD-PATH path identifier")
)

// INET represents an IPv4 or IPv6 unicast/multicast NLRI.
//
// RFC 4271 Section 4.3 - Network Layer Reachability Information:
// Each prefix is encoded as <length, prefix> where length is in bits
// and prefix contains the minimum octets needed for the prefix.
//
// RFC 7911 Section 3 - Extended NLRI Encodings:
// Path ID is stored but NOT included in Len()/Bytes()/WriteTo().
// Use WriteNLRI() for ADD-PATH aware encoding.
type INET struct {
	prefixNLRI
}

// NewINET creates a new INET NLRI. hasPathID states whether it carries pathID
// as its RFC 7911 Path Identifier, and the caller takes it from the ADD-PATH
// negotiation or from the operator's explicit identifier, never from the value:
// zero is an identifier like any other. With hasPathID false the NLRI carries
// no identifier and pathID is no part of it for any reader but WriteNLRI.
//
// The encoder still takes the wire layout from the session's EncodingContext
// through WriteNLRI; hasPathID is what HasPathID reports to every other reader.
func NewINET(fam family.Family, prefix netip.Prefix, pathID uint32, hasPathID bool) *INET {
	return &INET{prefixNLRI{
		fam:     fam,
		prefix:  prefix,
		pathID:  pathID,
		addPath: hasPathID,
	}}
}

// ParseINET parses an INET NLRI from wire format.
//
// RFC 4271 Section 4.3 - UPDATE Message Format:
// Parses the <length, prefix> encoding where:
//   - Length (1 octet): prefix length in bits (0-32 for IPv4, 0-128 for IPv6)
//   - Prefix (variable): minimum octets to contain the prefix bits
//
// RFC 4760 Section 5 - NLRI Encoding:
// Same encoding applies for IPv6 (AFI=2) with 128-bit maximum prefix length.
//
// RFC 7911 Section 3 - Extended NLRI Encodings:
// When addpath=true, a 4-octet Path Identifier precedes the <length, prefix>.
//
// Returns the parsed NLRI, remaining bytes, and any error.
func ParseINET(afi family.AFI, safi family.SAFI, data []byte, addpath bool) (NLRI, []byte, error) {
	if len(data) == 0 {
		return nil, nil, ErrShortRead
	}

	offset := 0
	var pathID uint32

	// RFC 7911 Section 3: Parse optional 4-octet Path Identifier (ADD-PATH)
	if addpath {
		if len(data) < 4 {
			return nil, nil, ErrShortRead
		}
		pathID = binary.BigEndian.Uint32(data[:4])
		offset = 4
	}

	// RFC 4271 Section 4.3: Parse prefix length (1 octet, value in bits)
	// "The Length field indicates the length in bits of the IP address prefix."
	if offset >= len(data) {
		return nil, nil, ErrShortRead
	}
	prefixLen := int(data[offset])
	offset++

	// RFC 4271 Section 4.3: IPv4 prefix length is 0-32 bits
	// RFC 4760 Section 5: IPv6 prefix length is 0-128 bits
	maxLen := 32
	if afi == family.AFIIPv6 {
		maxLen = 128
	}
	if prefixLen > maxLen {
		return nil, nil, ErrInvalidPrefix
	}

	// RFC 4271 Section 4.3: Calculate minimum octets for prefix
	// "The Prefix field contains an IP address prefix, followed by enough
	// trailing bits to make the end of the field fall on an octet boundary."
	prefixBytes := PrefixBytes(prefixLen)

	if offset+prefixBytes > len(data) {
		return nil, nil, ErrShortRead
	}

	// Build address from prefix bytes
	var addr netip.Addr
	if afi == family.AFIIPv4 {
		var ip [4]byte
		copy(ip[:], data[offset:offset+prefixBytes])
		addr = netip.AddrFrom4(ip)
	} else {
		var ip [16]byte
		copy(ip[:], data[offset:offset+prefixBytes])
		addr = netip.AddrFrom16(ip)
	}

	prefix, err := addr.Prefix(prefixLen)
	if err != nil {
		return nil, nil, ErrInvalidAddress
	}

	// RFC 7911 Section 3: "In order to carry the Path Identifier in an UPDATE
	// message, the NLRI encoding MUST be extended by prepending the Path
	// Identifier field, which is of four octets."
	//
	// The layout is recorded, not inferred from the identifier. Zero is a valid
	// Path Identifier, so a reader comparing pathID against zero cannot tell a
	// route that carried one from a route that carried none.
	inet := &INET{prefixNLRI{
		fam:     family.Family{AFI: afi, SAFI: safi},
		prefix:  prefix,
		pathID:  pathID,
		addPath: addpath,
	}}

	return inet, data[offset+prefixBytes:], nil
}

// Family, Prefix, PathID methods inherited from prefixNLRI.

// Bytes returns the wire-format encoding (payload only, no path ID).
//
// RFC 4271 Section 4.3 - UPDATE Message Format:
// Encodes as <length, prefix> where length is prefix bits and prefix is
// the minimum octets needed (trailing bits are zero-padded to octet boundary).
//
// Note: Path ID is NOT included. Use WriteNLRI() for ADD-PATH encoding.
func (i *INET) Bytes() []byte {
	prefixLen := i.prefix.Bits()
	prefixBytes := PrefixBytes(prefixLen)

	buf := make([]byte, 1+prefixBytes) // pool-fallback: result owned by caller
	buf[0] = byte(prefixLen)
	copy(buf[1:], i.prefix.Addr().AsSlice()[:prefixBytes])

	return buf
}

// Len returns the wire-format length in bytes (payload only, no path ID).
// Use LenWithContext() for ADD-PATH aware length calculation.
func (i *INET) Len() int {
	return 1 + PrefixBytes(i.prefix.Bits())
}

// Key returns the compact unique identifier for this NLRI: just the CIDR.
// Used for map keys where the type keyword is redundant within a family.
func (i *INET) Key() string {
	return i.prefix.String()
}

// String returns the CIDR representation of the prefix (e.g., "10.0.0.0/24").
func (i *INET) String() string {
	return i.prefix.String()
}

// AppendKey appends the compact unique identifier (bare CIDR) to b.
// Zero-alloc alternative to Key() for hot paths.
func (i *INET) AppendKey(b []byte) []byte {
	return i.prefix.AppendTo(b)
}

// AppendString appends the CIDR representation to b.
// Zero-alloc alternative to String() for hot paths.
func (i *INET) AppendString(b []byte) []byte {
	return i.prefix.AppendTo(b)
}

// WriteTo writes the NLRI payload (without path ID) into buf at offset.
// Returns number of bytes written.
//
// RFC 4271 Section 4.3 - UPDATE Message Format:
// Encodes as <length, prefix> where length is prefix bits and prefix is
// the minimum octets needed (trailing bits zero-padded to octet boundary).
//
// RFC 7911 Section 3: Path ID is NOT written by this method.
// Use WriteNLRI() for ADD-PATH encoding with path identifier.
func (i *INET) WriteTo(buf []byte, off int) int {
	prefixLen := i.prefix.Bits()
	prefixBytes := PrefixBytes(prefixLen)

	pos := off

	// Write prefix length
	buf[pos] = byte(prefixLen)
	pos++

	// Write prefix bytes
	copy(buf[pos:], i.prefix.Addr().AsSlice()[:prefixBytes])
	pos += prefixBytes

	return pos - off
}
