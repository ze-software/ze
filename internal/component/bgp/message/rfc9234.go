// Design: docs/architecture/wire/messages.md — BGP message types
// RFC: standards/rfc/short/rfc9234.md — Route Leak Prevention Using Roles
// Related: rfc7606.go — the attribute walk and the attrValidators table that calls this file
//
// RFC 9234 Section 5 defines the Only to Customer (OTC) Attribute and its malformation.
// The length rule names no BGP Role, session type or address family, so it stands in the
// attribute table, which judges every received UPDATE. The Section 5 ingress and egress
// procedures do depend on the Role of the peer, and they are not here.

package message

import "github.com/ze-software/ze/internal/core/textbuf"

// attrCodeOTC is the attribute type code of the OTC Attribute (RFC 9234 Section 5).
const attrCodeOTC uint8 = 35

// otcAttrOctets is the only well-formed length of the OTC Attribute value: one four-octet
// AS number (RFC 9234 Section 5).
const otcAttrOctets = 4

// validateOTCAttr judges the length of an OTC Attribute.
//
// RFC 9234 Section 5: "The OTC Attribute is considered malformed if the length value is not
// 4. An UPDATE message with a malformed OTC Attribute SHALL be handled using the approach
// of "treat-as-withdraw" [RFC7606]."
//
// The value is not read: Section 5 calls no AS number malformed.
func validateOTCAttr(code uint8, length int, _ []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if length == otcAttrOctets {
		return nil
	}
	var b textbuf.Buffer
	return &RFC7606ValidationResult{
		Action:   RFC7606ActionTreatAsWithdraw,
		AttrCode: code,
		Description: b.Reset().Str("RFC 9234 Section 5: OTC length ").Int(int64(length)).
			Str(" is not ").Int(otcAttrOctets).String(),
	}
}
