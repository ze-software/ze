// Design: docs/architecture/wire/attributes.md -- BGP Prefix-SID receive actions per family
// RFC: standards/rfc/short/rfc8669.md -- RFC8669-6-1, a malformed Prefix-SID is not advertised
// Related: session_validation.go -- applyRFC7606, which applies the discard
// Related: ../message/rfc8669_tlv_length_test.go -- the same malformed forms at the validator

package reactor

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// TestRFC8669MalformedPrefixSIDIsNotPublished receives each malformed form of a
// Prefix-SID on IPv4 and IPv6 labeled unicast, before and after MP_REACH_NLRI,
// and reads the UPDATE the session hands to the route tables and to every
// forwarding rail.
//
// VALIDATES: RFC 8669 Section 6: a malformed or invalid Prefix-SID on a labeled
// unicast prefix is ignored and not advertised to other BGP peers. The validator
// tests of the message package read the verdict. This one reads what the session
// does with it: nothing after the session can advertise an attribute the
// published UPDATE no longer has.
// PREVENTS: a verdict the session reaches and does not apply. The well-formed
// Prefix-SID in each position is the control, and it is published unchanged.
//
// RFC requirement: RFC8669-6-1 negative -- on IPv4 and IPv6 labeled unicast, with attribute 40
// before or after MP_REACH_NLRI, a Prefix-SID with a Label-Index TLV of length 6 or 8, an
// Originator SRGB TLV of length 2, 3 or 9, a TLV that runs past the attribute, octets after
// the last TLV, no Label-Index TLV, or no value at all leaves enforceRFC7606 with the
// attribute-discard action and no attribute 40, and with its ORIGIN, AS_PATH, MP_REACH_NLRI
// and COMMUNITIES unchanged.
func TestRFC8669MalformedPrefixSIDIsNotPublished(t *testing.T) {
	wellFormed := labelIndexTLV("00000064")
	zeros := func(octets int) string { return strings.Repeat("00", octets) }
	values := []struct {
		name      string
		value     string
		malformed bool
	}{
		{"well-formed label-index", wellFormed, false},
		{"label-index length 6", "010006" + zeros(6), true},
		{"label-index length 8", "010008" + zeros(8), true},
		{"srgb length 2", wellFormed + "030002" + zeros(2), true},
		{"srgb length 3", wellFormed + "030003" + zeros(3), true},
		{"srgb length 9", wellFormed + "030009" + zeros(9), true},
		{"tlv past the end", wellFormed[:len(wellFormed)-2], true},
		{"octet after the last tlv", wellFormed + "aa", true},
		{"no label-index", originatorSRGBTLV, true},
		{"empty", "", true},
	}
	for familyName, reach := range map[string]string{
		// AFI, SAFI 4, next hop, reserved, one labeled prefix.
		"ipv4/labeled-unicast": "000104" + "04c0000201" + "00" + "300006410a0102",
		"ipv6/labeled-unicast": "000204" + "1020010db8000000000000000000000001" + "00" + "5800064120010db800010000",
	} {
		for _, tc := range values {
			for _, first := range []bool{true, false} {
				position := "/after mp_reach"
				if first {
					position = "/before mp_reach"
				}
				t.Run(familyName+"/"+tc.name+position, func(t *testing.T) {
					prefixSID := rfc8669PrefixSIDAttr(tc.value, false)
					routes := "800e" + hex.EncodeToString([]byte{byte(len(reach) / 2)}) + reach
					tail := routes + prefixSID
					if first {
						tail = prefixSID + routes
					}
					attrs, err := hex.DecodeString("40010100" + "40020602010000fdea" + tail + communityAttr)
					require.NoError(t, err, "fixture hex")
					received := makeUpdateBody(nil, attrs, nil)

					// An internal session, so the boundary rule of Section 4 cannot be
					// what removes the attribute.
					s := NewSession(rfc8669DuplicateSettings(false))
					s.negotiated = &capability.Negotiated{ASN4: true}
					wu, action, err := s.enforceRFC7606(
						wireu.NewWireUpdate(append([]byte{}, received...), 0))
					require.NoError(t, err, "a Prefix-SID error never ends the session")

					published := wu.Payload()
					count, value := countAttrCode(rfc8669PathAttrs(t, published), uint8(attribute.AttrPrefixSID))
					if tc.malformed {
						require.Equal(t, message.RFC7606ActionAttributeDiscard, action)
						require.Zero(t, count, "a malformed Prefix-SID must not be published")
					} else {
						require.Equal(t, message.RFC7606ActionNone, action)
						require.Equal(t, 1, count, "a well-formed Prefix-SID is published")
						require.Equal(t, tc.value, hex.EncodeToString(value))
					}
					rfc8669DiscardRoutePreserved(t, received, published)
				})
			}
		}
	}
}
