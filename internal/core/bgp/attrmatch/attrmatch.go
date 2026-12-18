// Design: docs/architecture/wire/README.md -- shared BGP attribute match predicates
// RFC: standards/rfc/short/rfc1997.md -- COMMUNITIES attribute membership
// RFC: standards/rfc/short/rfc4271.md -- ORIGIN attribute (Section 4.3, Section 5.1.1)

// Package attrmatch holds pure BGP path-attribute membership and equality
// predicates shared by bgp-rib and bgp-adj-rib-in. As a core leaf package
// under internal/core/bgp, it imports no internal/component package.
package attrmatch

import (
	"encoding/binary"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// communityWidth is the RFC 1997 size of one standard community in octets.
const communityWidth = 4

// WireContainsCommunity reports whether raw COMMUNITIES attribute value bytes
// (RFC 1997: a sequence of 4-octet big-endian values) contain target. Returns
// false for empty data or any length that is not a multiple of 4 octets.
func WireContainsCommunity(data []byte, target attribute.Community) bool {
	if len(data) == 0 {
		return false
	}
	if len(data)%communityWidth != 0 {
		return false
	}
	want := uint32(target)
	for i := 0; i < len(data); i += communityWidth {
		if binary.BigEndian.Uint32(data[i:i+communityWidth]) == want {
			return true
		}
	}
	return false
}

// WireAttrsContainCommunity reports whether a wire-encoded BGP path-attributes
// block carries a COMMUNITIES attribute (Type Code 8) containing target.
// Returns false when the attribute is absent or malformed.
func WireAttrsContainCommunity(attrBytes []byte, target attribute.Community) bool {
	if len(attrBytes) == 0 {
		return false
	}
	iter := attribute.NewAttrIterator(attrBytes)
	for {
		code, _, raw, more := iter.Next()
		if !more {
			return false
		}
		if code == attribute.AttrCommunity {
			return WireContainsCommunity(raw, target)
		}
	}
}

// ParseOrigin parses a canonical ORIGIN filter word ("igp", "egp", or
// "incomplete", case-insensitively) into its RFC 4271 Section 4.3 wire value.
// Returns false for any unrecognized or empty word.
func ParseOrigin(word string) (attribute.Origin, bool) {
	if word == "" {
		return 0, false
	}
	return attribute.OriginFromText(strings.ToLower(word))
}

// MatchOrigin reports whether a path carrying origin (when present is true)
// matches want. A path carrying no ORIGIN attribute (present is false) matches
// no value, including OriginIGP whose wire value is zero (RFC 4271 Section 4.3).
func MatchOrigin(origin attribute.Origin, present bool, want attribute.Origin) bool {
	if !present {
		return false
	}
	if origin > attribute.OriginIncomplete {
		return false
	}
	return origin == want
}

// MatchOriginWire reports whether raw ORIGIN attribute value bytes (RFC 4271
// Section 4.3: exactly 1 octet with value 0, 1, or 2) match want. Empty,
// multi-octet, or out-of-range values match nothing.
func MatchOriginWire(data []byte, want attribute.Origin) bool {
	if len(data) != 1 {
		return false
	}
	origin, err := attribute.ParseOrigin(data)
	if err != nil {
		return false
	}
	return origin == want
}

// WireAttrsMatchOrigin reports whether a wire-encoded BGP path-attributes
// block carries an ORIGIN attribute (Type Code 1) matching want. A path
// carrying no ORIGIN attribute matches no value.
func WireAttrsMatchOrigin(attrBytes []byte, want attribute.Origin) bool {
	if len(attrBytes) == 0 {
		return false
	}
	iter := attribute.NewAttrIterator(attrBytes)
	for {
		code, _, raw, more := iter.Next()
		if !more {
			return false
		}
		if code == attribute.AttrOrigin {
			return MatchOriginWire(raw, want)
		}
	}
}
