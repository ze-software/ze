// Design: docs/architecture/wire/attributes.md — path attribute encoding

package attribute

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

var errEmptyOriginValue = errors.New("empty origin value")

// originExaBGPIncomplete is ExaBGP's spelling of the INCOMPLETE origin. It is
// not an RFC 4271 name and not a value of the `origin` YANG enumeration, so it
// is handled here rather than in the name table.
const originExaBGPIncomplete = "?"

// ParseOrigin parses an origin string: "igp", "egp", "incomplete", or "?".
// Replaces any previously set origin value.
func (b *Builder) ParseOrigin(s string) error {
	if s == "" {
		return errEmptyOriginValue
	}
	lower := strings.ToLower(s)
	if lower == originExaBGPIncomplete {
		b.SetOrigin(uint8(OriginIncomplete))
		return nil
	}
	origin, ok := OriginFromText(lower)
	if !ok {
		return fmt.Errorf("invalid origin: %s (expected %s)", s, strings.Join(OriginTextNames(), ", "))
	}
	b.SetOrigin(uint8(origin))
	return nil
}

// ParseMED parses a MED value from string.
// Replaces any previously set MED value.
func (b *Builder) ParseMED(s string) error {
	med, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return fmt.Errorf("invalid med: %s", s)
	}
	b.SetMED(uint32(med)) //nolint:gosec // G115: bounded by ParseUint 32-bit
	return nil
}

// ParseLocalPref parses a LOCAL_PREF value from string.
// Replaces any previously set LOCAL_PREF value.
func (b *Builder) ParseLocalPref(s string) error {
	lp, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return fmt.Errorf("invalid local-preference: %s", s)
	}
	b.SetLocalPref(uint32(lp)) //nolint:gosec // G115: bounded by ParseUint 32-bit
	return nil
}

// ParseCommunity parses a community string.
// APPENDS to any previously set communities (does not replace).
// Supports formats:
//   - "65000:100" - ASN:value
//   - "no-export" - well-known community
//   - "[65000:100 65000:200]" - bracketed list
//   - "65000:100 65000:200" - space-separated
func (b *Builder) ParseCommunity(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	// Handle brackets
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	s = strings.TrimSpace(s)

	tokens := strings.FieldsSeq(s)
	for tok := range tokens {
		comm, err := parseSingleCommunity(tok)
		if err != nil {
			return err
		}
		b.communities = append(b.communities, Community(comm))
	}

	return nil
}

func parseSingleCommunity(s string) (uint32, error) {
	// Check well-known communities first, against the one registry. A private
	// table here accepted 5 names while the package parser accepted 31, so the
	// same community name resolved or failed depending on the entry point.
	if v, ok := communityValue(s); ok {
		return uint32(v), nil
	}

	// Parse ASN:value format
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid community format: %s (expected ASN:value or well-known name)", s)
	}

	high, err := strconv.ParseUint(parts[0], 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid community ASN: %s", parts[0])
	}

	low, err := strconv.ParseUint(parts[1], 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid community value: %s", parts[1])
	}

	return uint32(high)<<16 | uint32(low), nil //nolint:gosec // G115: bounded by ParseUint 16-bit
}

// ParseLargeCommunity parses a large community string.
// APPENDS to any previously set large communities (does not replace).
// Supports formats:
//   - "65000:1:2" - global:local1:local2
//   - "[65000:1:2 65001:3:4]" - bracketed list
//   - "65000:1:2 65001:3:4" - space-separated
func (b *Builder) ParseLargeCommunity(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	// Handle brackets
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	s = strings.TrimSpace(s)

	tokens := strings.FieldsSeq(s)
	for tok := range tokens {
		lc, err := ParseLargeCommunity(tok)
		if err != nil {
			return err
		}
		b.largeCommunities = append(b.largeCommunities, lc)
	}

	return nil
}

// ParseAIGP parses an AIGP metric value from string.
// Replaces any previously set AIGP value.
func (b *Builder) ParseAIGP(s string) error {
	metric, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid aigp: %s", s)
	}
	b.SetAIGP(metric)
	return nil
}

// ParseExtCommunity parses an extended community string.
// APPENDS to any previously set extended communities (does not replace).
// Supports formats:
//   - "target:65000:100" or "rt:65000:100" - Route Target (2-byte ASN)
//   - "origin:65000:100" or "soo:65000:100" - Route Origin (2-byte ASN)
//   - "target:1.2.3.4:100" / "origin:1.2.3.4:100" - IPv4 administrator
//   - "target:65536:100" / "origin:65536:100" - 4-byte ASN administrator
//   - "mup:[direct|interwork:]<admin>:<val>" / "mup-direct:<admin>:<val>" /
//     "mup-interwork:<admin>:<val>" - MUP Segment Identifier (2-byte ASN, IPv4, 4-byte ASN)
func (b *Builder) ParseExtCommunity(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	// Handle brackets
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	s = strings.TrimSpace(s)

	tokens := strings.FieldsSeq(s)
	for tok := range tokens {
		ec, err := ParseSingleExtCommunity(tok)
		if err != nil {
			return err
		}
		b.extCommunities = append(b.extCommunities, ec)
	}

	return nil
}

// ParseSingleExtCommunity reads one extended community in the NAMED vocabulary
// AppendDecoded renders -- target:65000:1, rate-limit:1000:packets -- and returns
// its eight wire octets. It also reads the two hex forms: the raw 8-octet
// "0x<16 hex digits>" an operator writes for a type Ze has no keyword for, and
// the "0x<type><subtype>:<value>" fallback AppendDecoded writes for one.
//
// Exported because the decode and the encode directions must agree on one
// vocabulary. AppendDecoded (extcomm_decoded.go) is the only renderer, and a
// consumer that reads its output back has to parse what it writes; a second
// spelling is how the ribOut path came to drop every community it was handed.
func ParseSingleExtCommunity(s string) (ExtendedCommunity, error) {
	if ec, matched, err := ParseExtendedCommunityKeyword(s); matched {
		return ec, err
	}
	if IsExtendedCommunityHex(s) {
		return ParseExtendedCommunityHex(s)
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return parseExtCommunityTypedHex(s)
	}

	parts := strings.SplitN(s, ":", 3)
	if len(parts) != 3 {
		return ExtendedCommunity{}, fmt.Errorf("invalid extended-community format: %s (expected type:admin:value)", s)
	}

	var ec ExtendedCommunity

	// Determine subtype from keyword
	// RFC 4360: Subtype 0x02 = Route Target, Subtype 0x03 = Route Origin
	var subtype byte
	switch strings.ToLower(parts[0]) {
	case "target", "rt":
		subtype = 0x02 // Route Target
	case "origin", "soo":
		subtype = 0x03 // Route Origin
	case "mup":
		// draft-ietf-bess-mup-safi Section 3.2: the MUP Extended Community uses
		// type 0x0c with Direct Segment (0x00 AS2, 0x01 IPv4, 0x02 AS4) and
		// Interwork Segment (0x03 AS2, 0x04 IPv4, 0x05 AS4) sub-types, chosen
		// by administrator form just as for Route Target and Route Origin.
		return parseMUPExtCommunity(parts[1], parts[2])
	case "mup-direct":
		return parseMUPSegmentIdentifier(parts[1], parts[2], false)
	case "mup-interwork":
		return parseMUPSegmentIdentifier(parts[1], parts[2], true)
	default:
		return ExtendedCommunity{}, fmt.Errorf("unknown extended-community type: %s (expected target, origin, mup, mup-direct or mup-interwork)", parts[0])
	}

	// Detect admin field format: IPv4 address or ASN
	// RFC 4360: Type 0x00 = 2-byte ASN, Type 0x01 = IPv4, Type 0x02 = 4-byte ASN
	//
	// netip answers "is this an address", rather than a search for a dot.
	// RFC 5396 Section 2 writes AS 65546 as `1.10`, which netip refuses, so
	// a dotted AS number reaches the AS branch below.
	if addr, addrErr := netip.ParseAddr(parts[1]); addrErr == nil && addr.Unmap().Is4() {
		// IPv4 address format: target:1.2.3.4:100
		// Type 0x01 (IPv4 Address), 4-byte IP, 2-byte value
		ip4 := addr.Unmap().As4()

		val, err := strconv.ParseUint(parts[2], 10, 16)
		if err != nil {
			return ExtendedCommunity{}, fmt.Errorf("invalid extended-community value (IPv4 format max 65535): %s", parts[2])
		}

		ec[0] = 0x01 // Type: IPv4 Address
		ec[1] = subtype
		copy(ec[2:6], ip4[:])
		binary.BigEndian.PutUint16(ec[6:8], uint16(val)) //nolint:gosec // G115: bounded by ParseUint 16-bit
	} else {
		// ASN format: ParseExtCommunityAdmin reads every RFC 5396 spelling and
		// the "L" suffix that forces 4-byte encoding (e.g. "120000L").
		asn, forced4Byte, err := ParseExtCommunityAdmin(parts[1])
		if err != nil {
			return ExtendedCommunity{}, fmt.Errorf("invalid extended-community ASN: %s", parts[1])
		}

		if !forced4Byte && asn <= 65535 {
			// 2-byte ASN format: target:65000:100
			// Type 0x00 (2-byte AS), 2-byte ASN, 4-byte value
			local, err := parseExtCommunityLocalAdmin4(parts[2])
			if err != nil {
				return ExtendedCommunity{}, err
			}

			ec[0] = 0x00 // Type: 2-byte AS
			ec[1] = subtype
			binary.BigEndian.PutUint16(ec[2:4], uint16(asn)) //nolint:gosec // G115: bounded by check
			binary.BigEndian.PutUint32(ec[4:8], local)
		} else {
			// 4-byte ASN format: target:4200000001:100
			// Type 0x02 (4-byte AS), 4-byte ASN, 2-byte value
			val, err := strconv.ParseUint(parts[2], 10, 16)
			if err != nil {
				return ExtendedCommunity{}, fmt.Errorf("invalid extended-community value (4-byte ASN format max 65535): %s", parts[2])
			}

			ec[0] = 0x02 // Type: 4-byte ASN
			ec[1] = subtype
			binary.BigEndian.PutUint32(ec[2:6], asn)
			binary.BigEndian.PutUint16(ec[6:8], uint16(val)) //nolint:gosec // G115: bounded by ParseUint 16-bit
		}
	}

	return ec, nil
}

// parseExtCommunityTypedHex reads "0x<type><subtype>:<value>", the form
// AppendDecoded writes for a type it does not name: four hex digits of type
// and sub-type, a colon, then the twelve hex digits of the six value octets.
// RFC 4360 Section 2: "Each Extended Community is encoded as an 8-octet
// quantity". Without this reader, a community of an unnamed type that one
// consumer rendered could not be handed back to the engine (a filter's set).
func parseExtCommunityTypedHex(s string) (ExtendedCommunity, error) {
	typeDigits, valueDigits, found := strings.Cut(s[2:], ":")
	if !found {
		return ExtendedCommunity{}, fmt.Errorf("invalid extended community %q: expected 0x<type><subtype>:<value>", s)
	}
	if len(typeDigits) != 4 {
		return ExtendedCommunity{}, fmt.Errorf(
			"invalid extended community %q: the type and sub-type are 4 hex digits, got %d", s, len(typeDigits))
	}
	if len(valueDigits) != 12 {
		return ExtendedCommunity{}, fmt.Errorf(
			"invalid extended community %q: the value is 12 hex digits (6 octets), got %d", s, len(valueDigits))
	}
	var ec ExtendedCommunity
	if _, err := hex.Decode(ec[0:2], []byte(typeDigits)); err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid extended community %q: %w", s, err)
	}
	if _, err := hex.Decode(ec[2:8], []byte(valueDigits)); err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid extended community %q: %w", s, err)
	}
	// RFC 8097 Section 2: "The Reserved field MUST be set to 0 and ignored upon
	// the receipt of this community."
	if err := validateOriginValidationStateExtCommunityForSend(ec); err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid extended community %q: %w", s, err)
	}
	return ec, nil
}

// parseExtCommunityLocalAdmin4 reads the 4-octet Local Administrator of a
// two-octet AS specific extended community, in both spellings Ze writes.
//
// A number is the plain form RFC 4360 Section 3.1 describes, and Route Target
// uses it. Route Origin's four octets are also written as a dotted quad --
// `origin:100:0.0.3.232` -- which is what AppendDecoded renders
// (appendExtCommOriginAS2, extcomm_decoded.go) and what ExaBGP prints, so this
// parser reads its own renderer's output back.
//
// Accepting both here rather than branching on the sub-type keeps one answer
// for one field: the octets are the same four either way, and refusing a
// spelling would only mean refusing something a peer or an operator already
// wrote.
func parseExtCommunityLocalAdmin4(text string) (uint32, error) {
	if addr, err := netip.ParseAddr(text); err == nil && addr.Unmap().Is4() {
		octets := addr.Unmap().As4()
		return binary.BigEndian.Uint32(octets[:]), nil
	}
	value, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid extended-community value: %s", text)
	}
	return uint32(value), nil //nolint:gosec // G115: bounded by ParseUint 32-bit
}

const (
	// draft-ietf-bess-mup-safi Section 3.2: BGP MUP Extended Community wire
	// type and sub-type bases. The administrator form adds +0 (2-octet AS,
	// Section 3.2.1), +1 (IPv4 address, Section 3.2.2), or +2 (4-octet AS,
	// Section 3.2.3).
	extCommTypeMUP          byte = 0x0c
	mupSubtypeDirectBase    byte = 0x00
	mupSubtypeInterworkBase byte = 0x03
)

// parseMUPExtCommunity dispatches `mup:<admin>:<val>`, `mup:direct:<admin>:<val>`,
// and `mup:interwork:<admin>:<val>` to parseMUPSegmentIdentifier.
func parseMUPExtCommunity(first, rest string) (ExtendedCommunity, error) {
	switch strings.ToLower(first) {
	case "direct":
		admin, value, ok := strings.Cut(rest, ":")
		if !ok {
			return ExtendedCommunity{}, fmt.Errorf("invalid mup direct extended-community format: %s (expected mup:direct:admin:value)", rest)
		}
		return parseMUPSegmentIdentifier(admin, value, false)
	case "interwork":
		admin, value, ok := strings.Cut(rest, ":")
		if !ok {
			return ExtendedCommunity{}, fmt.Errorf("invalid mup interwork extended-community format: %s (expected mup:interwork:admin:value)", rest)
		}
		return parseMUPSegmentIdentifier(admin, value, true)
	default:
		return parseMUPSegmentIdentifier(first, rest, false)
	}
}

// parseMUPSegmentIdentifier parses a BGP MUP Extended Community into the eight
// wire octets defined by draft-ietf-bess-mup-safi Section 3.2 (type 0x0c).
//
// The administrator selects the format and sub-type offset just as for Route
// Target and Route Origin (RFC 4360 Sections 3.1/3.2, RFC 5668 Section 2):
//   - 2-octet AS + 4-octet local administrator -> sub-type 0x00 (Direct) or 0x03 (Interwork)
//   - IPv4 address + 2-octet local administrator -> sub-type 0x01 (Direct) or 0x04 (Interwork)
//   - 4-octet AS + 2-octet local administrator -> sub-type 0x02 (Direct) or 0x05 (Interwork)
func parseMUPSegmentIdentifier(admin, value string, interwork bool) (ExtendedCommunity, error) {
	baseSubtype := mupSubtypeDirectBase
	if interwork {
		baseSubtype = mupSubtypeInterworkBase
	}

	var ec ExtendedCommunity
	ec[0] = extCommTypeMUP

	if addr, addrErr := netip.ParseAddr(admin); addrErr == nil && addr.Unmap().Is4() {
		// draft-ietf-bess-mup-safi Section 3.2.2: IPv4 address global admin (4 octets) + local admin (2 octets).
		ip4 := addr.Unmap().As4()
		val, err := strconv.ParseUint(value, 10, 16)
		if err != nil {
			return ExtendedCommunity{}, fmt.Errorf("invalid mup segment identifier value (IPv4 format max 65535): %s", value)
		}
		ec[1] = baseSubtype + 1
		copy(ec[2:6], ip4[:])
		binary.BigEndian.PutUint16(ec[6:8], uint16(val)) //nolint:gosec // G115: bounded by ParseUint 16-bit
		return ec, nil
	}

	asn, forced4Byte, err := ParseExtCommunityAdmin(admin)
	if err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid mup segment identifier administrator: %s", admin)
	}

	if !forced4Byte && asn <= 65535 {
		// draft-ietf-bess-mup-safi Section 3.2.1: 2-octet AS global admin (2 octets) + local admin (4 octets).
		local, localErr := parseExtCommunityLocalAdmin4(value)
		if localErr != nil {
			return ExtendedCommunity{}, fmt.Errorf("invalid mup segment identifier value: %s", value)
		}
		ec[1] = baseSubtype
		binary.BigEndian.PutUint16(ec[2:4], uint16(asn)) //nolint:gosec // G115: bounded by check
		binary.BigEndian.PutUint32(ec[4:8], local)
		return ec, nil
	}

	// draft-ietf-bess-mup-safi Section 3.2.3: 4-octet AS global admin (4 octets) + local admin (2 octets).
	val, valErr := strconv.ParseUint(value, 10, 16)
	if valErr != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid mup segment identifier value (4-byte ASN format max 65535): %s", value)
	}
	ec[1] = baseSubtype + 2
	binary.BigEndian.PutUint32(ec[2:6], asn)
	binary.BigEndian.PutUint16(ec[6:8], uint16(val)) //nolint:gosec // G115: bounded by ParseUint 16-bit
	return ec, nil
}
