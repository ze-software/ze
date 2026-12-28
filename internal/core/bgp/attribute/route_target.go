// Design: docs/architecture/wire/attributes.md -- Route Target extended community helpers
// RFC: standards/rfc/short/rfc4360.md -- Route Target transitive extended community (Sections 2, 4)
// RFC: standards/rfc/short/rfc5668.md -- 4-Octet AS Specific Route Target Extended Community (Section 2)
// RFC: standards/rfc/short/rfc5396.md -- asdot ASN notation
// Related: builder_parse.go -- ParseSingleExtCommunity
// Related: extcomm_decoded.go -- AppendDecoded

package attribute

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// IsRouteTarget reports whether ec carries one of the RFC 4360 / RFC 5668
// Route Target extended community wire types across all 8 octets.
//
// RFC 4360 Section 2: "The value of the high-order octet of this type field
// MUST be 0x00, 0x01, or 0x02" for IANA transitive extended communities;
// RFC 4360 Section 4 and RFC 5668 Section 2 assign Sub-Type 0x02 to Route
// Target across Two-Octet AS (0x0002), IPv4 Address (0x0102), and Four-Octet
// AS (0x0202).
func IsRouteTarget(ec ExtendedCommunity) bool {
	switch binary.BigEndian.Uint16(ec[0:2]) {
	case extCommRouteTargetAS2, extCommRouteTargetIPv4, extCommRouteTargetAS4:
		return true
	default:
		return false
	}
}

// ParseRouteTarget parses a Route Target string into its canonical 8-octet
// RFC 4360 / RFC 5668 extended community representation.
//
// Accepted spellings: `<asn>:<n>`, `<asdot>:<n>` (RFC 5396), `<ipv4>:<n>`,
// `target:<admin>:<n>`, and `rt:<admin>:<n>`. Raw hex and non-Route-Target
// extended communities such as `origin:` are refused.
func ParseRouteTarget(s string) (ExtendedCommunity, error) {
	if s == "" {
		return ExtendedCommunity{}, errors.New("invalid route target: empty value")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return ExtendedCommunity{}, fmt.Errorf("invalid route target %q: whitespace is not allowed", s)
	}
	if isHexPrefixed(s) {
		return ExtendedCommunity{}, fmt.Errorf("invalid route target %q: expected <admin>:<n> or target:<admin>:<n>", s)
	}

	spelling, err := normalizeRouteTargetSpelling(s)
	if err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid route target %q: %w", s, err)
	}

	ec, err := ParseSingleExtCommunity(spelling)
	if err != nil {
		return ExtendedCommunity{}, fmt.Errorf("invalid route target %q: %w", s, err)
	}
	// RFC 4360 Section 2 / Section 4, RFC 5668 Section 2: Route Target MUST use
	// transitive high type octet 0x00, 0x01, or 0x02 and low type octet 0x02.
	if !IsRouteTarget(ec) {
		return ExtendedCommunity{}, fmt.Errorf("invalid route target %q: not a Route Target extended community", s)
	}
	return ec, nil
}

// FormatRouteTarget formats an 8-octet Route Target extended community in its
// canonical `<admin>:<assigned>` text form (without a `target:` prefix).
func FormatRouteTarget(ec ExtendedCommunity) (string, error) {
	if !IsRouteTarget(ec) {
		return "", fmt.Errorf("extended community type 0x%04x is not a Route Target", binary.BigEndian.Uint16(ec[0:2]))
	}
	// Longest output is IPv4 + ":" + uint16 ("255.255.255.255:65535", 21 bytes).
	var buf [32]byte
	switch binary.BigEndian.Uint16(ec[0:2]) {
	case extCommRouteTargetAS2:
		return string(appendExtCommAS2Specific(buf[:0], "", ec)), nil
	case extCommRouteTargetIPv4:
		return string(appendExtCommIPv4Specific(buf[:0], "", ec)), nil
	case extCommRouteTargetAS4:
		return string(appendExtCommAS4Specific(buf[:0], "", ec)), nil
	default:
		return "", fmt.Errorf("extended community type 0x%04x is not a Route Target", binary.BigEndian.Uint16(ec[0:2]))
	}
}

func isHexPrefixed(s string) bool {
	if strings.HasPrefix(s, "0x") {
		return true
	}
	return strings.HasPrefix(s, "0X")
}

func normalizeRouteTargetSpelling(s string) (string, error) {
	colonCount := strings.Count(s, ":")
	if colonCount == 1 {
		if err := validateAssignedDigits(s); err != nil {
			return "", err
		}
		return "target:" + s, nil
	}
	if colonCount != 2 {
		return "", errors.New("expected <admin>:<n> or target:<admin>:<n>")
	}
	prefix, rest, _ := strings.Cut(s, ":")
	lowerPrefix := strings.ToLower(prefix)
	if lowerPrefix != "target" {
		if lowerPrefix != "rt" {
			return "", fmt.Errorf("unexpected prefix %q", prefix)
		}
	}
	if err := validateAssignedDigits(rest); err != nil {
		return "", err
	}
	return "target:" + rest, nil
}

func validateAssignedDigits(adminAssigned string) error {
	admin, assigned, ok := strings.Cut(adminAssigned, ":")
	if !ok {
		return errors.New("expected <admin>:<n>")
	}
	if admin == "" {
		return errors.New("empty administrator field")
	}
	if assigned == "" {
		return errors.New("empty assigned number field")
	}
	if _, err := strconv.ParseUint(assigned, 10, 32); err != nil {
		return fmt.Errorf("invalid assigned number %q", assigned)
	}
	return nil
}
