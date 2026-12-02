// Design: docs/architecture/wire/nlri.md — VPN NLRI plugin
// RFC: standards/rfc/short/rfc4364.md
//
// Package vpn implements VPN NLRI types for the vpn plugin.
// RFC 4364: BGP/MPLS IP VPNs (VPNv4)
// RFC 4659: BGP-MPLS IP VPN Extension for IPv6 VPN (VPNv6)
package vpn

import (
	"encoding/binary"
	"net/netip"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Type aliases for nlri types used by VPN.
type (
	Family             = family.Family
	AFI                = family.AFI
	SAFI               = family.SAFI
	RouteDistinguisher = nlri.RouteDistinguisher
)

// Re-export constants from nlri for local use.
const (
	AFIIPv4 = family.AFIIPv4
	AFIIPv6 = family.AFIIPv6
	SAFIVPN = family.SAFIVPN
)

// Family registrations for VPN.
var (
	IPv4VPN = family.MustRegister(AFIIPv4, SAFIVPN, "ipv4", "mpls-vpn")
	IPv6VPN = family.MustRegister(AFIIPv6, SAFIVPN, "ipv6", "mpls-vpn")
)

// Re-export parsing functions from nlri (shared types).
var (
	ParseRouteDistinguisher = nlri.ParseRouteDistinguisher
	ParseLabelStack         = nlri.ParseLabelStack
	EncodeLabelStack        = nlri.EncodeLabelStack
	ParseRDString           = nlri.ParseRDString
	PrefixBytes             = nlri.PrefixBytes
)

// VPN errors - re-export from nlri since they apply to VPN parsing.
var (
	ErrShortRead      = nlri.ErrShortRead
	ErrInvalidPrefix  = nlri.ErrInvalidPrefix
	ErrInvalidAddress = nlri.ErrInvalidAddress
)

// WriteLabelStack writes RFC 8277 label stack ENTRIES to wire format at offset.
// Returns bytes written.
var WriteLabelStack = nlri.WriteLabelStack

// VPN represents a VPNv4 or VPNv6 NLRI.
//
// RFC 4364 Section 4.3.4 defines VPNv4 NLRI encoding:
//   - AFI=1 (IPv4), SAFI=128 (MPLS-labeled VPN)
//   - Prefix = MPLS label(s) + 8-byte RD + IPv4 prefix
//
// RFC 4659 Section 3.2 defines VPNv6 NLRI encoding:
//   - AFI=2 (IPv6), SAFI=128 (MPLS-labeled VPN)
//   - Prefix = MPLS label(s) + 8-byte RD + IPv6 prefix
//
// RFC 7911 Section 3 - Extended NLRI Encodings:
// Path ID is stored but NOT included in Len()/Bytes()/WriteTo().
// Use WriteNLRI() for ADD-PATH aware encoding.
type VPN struct {
	family  Family             // RFC 4364/4659: AFI + SAFI
	rd      RouteDistinguisher // RFC 4364 Section 4.1: 8-byte RD
	labels  []uint32           // RFC 8277: MPLS label stack ENTRIES, label+TC+S per entry
	prefix  netip.Prefix       // IPv4 (RFC 4364) or IPv6 (RFC 4659) prefix
	pathID  uint32             // RFC 7911: the Path Identifier, which has no absent value
	hasPath bool               // RFC 7911: true when this NLRI carries a Path Identifier
}

// NewVPN creates a new VPN NLRI from LABEL VALUES.
//
// RFC 7911 Section 3 gives the Path Identifier four octets and reserves no
// value, so zero is an identifier like any other and cannot say that none is
// carried. hasPath is that fact, and the caller states it: a route built with
// hasPath false has no Path Identifier whatever pathID holds.
// Use WriteNLRI() with addPath=true to encode the identifier.
//
// The values are widened to RFC 3032 Section 2.1 stack entries, with a zero
// traffic class and the bottom-of-stack bit on the last. A caller relaying a
// stack it parsed uses newVPNFromEntries, so the peer's traffic class is kept.
func NewVPN(fam Family, rd RouteDistinguisher, labels []uint32, prefix netip.Prefix, pathID uint32, hasPath bool) *VPN {
	return newVPNFromEntries(fam, rd, nlri.LabelEntriesFor(labels), prefix, pathID, hasPath)
}

// newVPNFromEntries creates a VPN NLRI from label stack ENTRIES as the wire
// carries them.
func newVPNFromEntries(fam Family, rd RouteDistinguisher, entries []uint32, prefix netip.Prefix, pathID uint32, hasPath bool) *VPN {
	return &VPN{
		family:  fam,
		rd:      rd,
		labels:  entries,
		prefix:  prefix,
		pathID:  pathID,
		hasPath: hasPath,
	}
}

// parseVPNAnnounce parses a VPN NLRI from wire format.
//
// RFC 4364 Section 4.3.4 and RFC 4659 Section 3.2 define the NLRI encoding.
// Per RFC 3107, the labeled VPN NLRI format is:
//
//	+---------------------------+
//	|   Length (1 octet)        |  Total bits: labels + RD + prefix
//	+---------------------------+
//	|   MPLS Label (3+ octets)  |  One or more 3-byte labels
//	+---------------------------+
//	|   Route Distinguisher     |  8 octets (RFC 4364 Section 4.2)
//	|   (8 octets)              |
//	+---------------------------+
//	|   IP Prefix               |  Variable length
//	|   (variable)              |
//	+---------------------------+
//
// For VPNv4 (RFC 4364): AFI=1, SAFI=128.
// For VPNv6 (RFC 4659): AFI=2, SAFI=128.
func parseVPNAnnounce(afi AFI, data []byte, addpath bool) (*VPN, []byte, error) {
	return parseVPN(afi, SAFIVPN, data, addpath, false)
}

// parseVPN reads the action-specific NLRI layout without changing its native bytes.
func parseVPN(afi AFI, safi SAFI, data []byte, addpath, withdraw bool) (*VPN, []byte, error) {
	if len(data) == 0 {
		return nil, nil, ErrShortRead
	}

	offset := 0
	var pathID uint32

	// RFC 7911: Parse optional ADD-PATH path identifier
	if addpath {
		if len(data) < 4 {
			return nil, nil, ErrShortRead
		}
		pathID = binary.BigEndian.Uint32(data[:4])
		offset = 4
	}

	// RFC 3107: Parse prefix length (in bits, includes labels + RD + prefix)
	if offset >= len(data) {
		return nil, nil, ErrShortRead
	}
	totalBits := int(data[offset])
	offset++

	// Calculate bytes needed
	totalBytes := (totalBits + 7) / 8
	if offset+totalBytes > len(data) {
		return nil, nil, ErrShortRead
	}

	nlriData := data[offset : offset+totalBytes]

	// Both layouts start with at least three octets before the RD.
	if len(nlriData) < 3 {
		return nil, nil, ErrShortRead
	}
	var entries []uint32
	labelBits := 24
	if withdraw {
		// RFC 8277 Section 2.4: "Upon reception, the value of the
		// Compatibility field MUST be ignored."
		// It is exactly three octets, irrespective of the bottom-of-stack bit.
		nlriData = nlriData[3:]
	} else {
		var err error
		entries, nlriData, err = ParseLabelStack(nlriData)
		if err != nil {
			return nil, nil, err
		}
		labelBits = len(entries) * 24
	}

	// RFC 4364 Section 4.1/4.2: Parse RD (8 bytes = 64 bits)
	if len(nlriData) < 8 {
		return nil, nil, ErrShortRead
	}
	rd, err := ParseRouteDistinguisher(nlriData[:8])
	if err != nil {
		return nil, nil, err
	}
	nlriData = nlriData[8:]
	rdBits := 64

	// Remaining bits are IP prefix (IPv4 per RFC 4364, IPv6 per RFC 4659)
	prefixBits := totalBits - labelBits - rdBits
	if prefixBits < 0 {
		return nil, nil, ErrInvalidPrefix
	}
	prefixBytes := PrefixBytes(prefixBits)

	if len(nlriData) < prefixBytes {
		return nil, nil, ErrShortRead
	}

	// Build address based on AFI
	var addr netip.Addr
	if afi == AFIIPv4 {
		// RFC 4364: VPN-IPv4 (12-byte: 8-byte RD + 4-byte IPv4)
		var ip [4]byte
		copy(ip[:], nlriData[:prefixBytes])
		addr = netip.AddrFrom4(ip)
	} else {
		// RFC 4659: VPN-IPv6 (24-byte: 8-byte RD + 16-byte IPv6)
		var ip [16]byte
		copy(ip[:], nlriData[:prefixBytes])
		addr = netip.AddrFrom16(ip)
	}

	prefix, err := addr.Prefix(prefixBits)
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
	v := &VPN{
		family:  Family{AFI: afi, SAFI: safi},
		rd:      rd,
		labels:  entries,
		prefix:  prefix,
		pathID:  pathID,
		hasPath: addpath,
	}

	return v, data[offset+totalBytes:], nil
}

// Family returns the AFI/SAFI.
// RFC 4364: AFI=1, SAFI=128 for VPNv4.
// RFC 4659: AFI=2, SAFI=128 for VPNv6.
func (v *VPN) Family() Family { return v.family }

// RD returns the Route Distinguisher per RFC 4364 Section 4.1.
func (v *VPN) RD() RouteDistinguisher { return v.rd }

// Labels returns the 20-bit MPLS labels of the stack per RFC 8277.
func (v *VPN) Labels() []uint32 { return nlri.LabelValues(v.labels) }

// LabelEntries returns the stack as the wire carries it: one 3-octet entry per
// label, each holding the label, its traffic class and the bottom-of-stack bit.
func (v *VPN) LabelEntries() []uint32 { return v.labels }

// Prefix returns the IP prefix (IPv4 per RFC 4364, IPv6 per RFC 4659).
func (v *VPN) Prefix() netip.Prefix { return v.prefix }

// PathID returns the ADD-PATH path identifier. Zero is an identifier like any
// other, so a caller that needs to know whether one is carried asks HasAddPath
// rather than comparing this value against zero.
func (v *VPN) PathID() uint32 { return v.pathID }

// HasAddPath reports whether this NLRI carries an RFC 7911 Path Identifier.
//
// RFC 7911 Section 3: "In order to carry the Path Identifier in an UPDATE
// message, the NLRI encoding MUST be extended by prepending the Path Identifier
// field, which is of four octets."
//
// The field has no reserved or absent value, so an identifier of zero is a real
// identifier and PathID alone cannot say whether one is there. parseVPNAnnounce records
// the answer from the ADD-PATH negotiation it was handed.
func (v *VPN) HasAddPath() bool { return v.hasPath }

// SupportsAddPath returns true - VPN NLRIs support ADD-PATH per RFC 7911.
func (v *VPN) SupportsAddPath() bool { return true }

// Bytes returns the wire format (payload only, no path ID).
//
// Wire format:
//
//	[Length (1 byte)]              Total bits of labels + RD + prefix
//	[MPLS Labels (3+ bytes)]       RFC 3107 label stack
//	[Route Distinguisher (8 bytes)] RFC 4364 Section 4.2
//	[IP Prefix (variable)]         IPv4 (RFC 4364) or IPv6 (RFC 4659)
//
// Note: Path ID is NOT included. Use WriteNLRI() for ADD-PATH encoding.
// Bytes allocates a standalone slice and delegates to WriteTo; hot-path
// senders should call WriteTo directly with a pool buffer.
func (v *VPN) Bytes() []byte {
	buf := make([]byte, v.Len())
	v.WriteTo(buf, 0)
	return buf
}

// Len returns the wire format length (payload only, no path ID).
// Use LenWithContext() for ADD-PATH aware length calculation.
func (v *VPN) Len() int {
	return 1 + len(v.labels)*3 + 8 + PrefixBytes(v.prefix.Bits())
}

// String returns command-style format for API round-trip compatibility.
// Format: rd <rd> prefix <prefix> [label <labels>] [path-id <id>].
func (v *VPN) String() string {
	var sb textbuf.Buffer
	sb.Str("rd ").Str(v.rd.String()).Str(" prefix ").Str(v.prefix.String())
	if len(v.labels) > 0 {
		sb.Str(" label ").Uint32(nlri.LabelValue(v.labels[0]))
		for _, entry := range v.labels[1:] {
			sb.Byte(',').Uint32(nlri.LabelValue(entry))
		}
	}
	if v.hasPath {
		sb.Str(" path-id ").Uint32(v.pathID)
	}
	return sb.String()
}

// WriteTo writes the NLRI payload (without path ID) into buf at offset.
// Returns number of bytes written.
//
// RFC 4364 Section 4.3.4 / RFC 4659 Section 3.2 - VPN NLRI Format:
// Encodes as [length][labels][RD][prefix] where length is total bits.
//
// RFC 7911 Section 3: Path ID is NOT written by this method.
// Use WriteNLRI() for ADD-PATH encoding with path identifier.
func (v *VPN) WriteTo(buf []byte, off int) int {
	prefixBits := v.prefix.Bits()
	prefixBytes := PrefixBytes(prefixBits)
	labelCount := len(v.labels)

	// RFC 3107: Length field = label bits + RD bits (64) + prefix bits
	totalBits := labelCount*24 + 64 + prefixBits

	pos := off

	// Write length field
	buf[pos] = byte(totalBits)
	pos++

	// Write MPLS labels
	pos += WriteLabelStack(buf, pos, v.labels)

	// Write Route Distinguisher (8 bytes)
	binary.BigEndian.PutUint16(buf[pos:], uint16(v.rd.Type))
	copy(buf[pos+2:], v.rd.Value[:])
	pos += 8

	// Write IP prefix
	copy(buf[pos:], v.prefix.Addr().AsSlice()[:prefixBytes])
	pos += prefixBytes

	return pos - off
}

// vPNFamilies returns the registry's own name for each family this plugin can
// decode. family.MustRegister in this file joined each one from its AFI and
// SAFI parts, so no second spelling exists to drift from.
func vPNFamilies() []string {
	return []string{IPv4VPN.String(), IPv6VPN.String()}
}
