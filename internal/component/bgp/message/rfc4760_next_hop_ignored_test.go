// Design: docs/architecture/wire/messages.md -- NEXT_HOP beside MP_REACH_NLRI
// RFC: standards/rfc/short/rfc4760.md -- Section 3, the ignored NEXT_HOP
// Overview: rfc7606.go -- validateNextHopAttr, validateNextHopValue

package message

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// nonHostNextHops are NEXT_HOP attributes of the right length whose address is
// not a unicast host address.
var nonHostNextHops = map[string][]byte{
	"0.0.0.0":   {0x40, attrCodeNextHop, 4, 0, 0, 0, 0},
	"127.0.0.1": {0x40, attrCodeNextHop, 4, 127, 0, 0, 1},
	"224.0.0.1": {0x40, attrCodeNextHop, 4, 224, 0, 0, 1},
}

// TestRFC4760NextHopIgnoredWithoutLegacyNLRI validates an UPDATE that announces
// 2001:db8::/64 in MP_REACH_NLRI, has no legacy NLRI, and carries a NEXT_HOP.
//
// RFC 4760 Section 3: "If such a message contains the NEXT_HOP attribute, the BGP
// speaker that receives the message SHOULD ignore this attribute."
//
// VALIDATES: a NEXT_HOP address that is no unicast host address raises no error.
// PREVENTS: a valid IPv6 route withdrawn over an attribute it does not use.
// RFC requirement: RFC4760-3-8 positive -- with a valid IPv6 MP_REACH_NLRI and an empty legacy NLRI field, a NEXT_HOP of 0.0.0.0, 127.0.0.1 or 224.0.0.1 leaves the UPDATE accepted with no error action.
func TestRFC4760NextHopIgnoredWithoutLegacyNLRI(t *testing.T) {
	for name, nextHop := range nonHostNextHops {
		t.Run(name, func(t *testing.T) {
			result := ValidateUpdateRFC7606(sJoin(sOrigin, sASPath, nextHop, mpReachIPv6Attr()), false, false, true)
			require.Equal(t, RFC7606ActionNone, result.Action, result.Description)
			require.True(t, result.HasReachableNLRI, "the IPv6 route must stay announced")
		})
	}
}

// TestRFC4760NextHopJudgedWithLegacyNLRI validates the same attributes with routes
// in the legacy NLRI field, which use the NEXT_HOP attribute.
//
// VALIDATES: the address is judged and the UPDATE is treated as withdrawn.
// PREVENTS: the exemption reaching a legacy route, which would keep an unusable next hop.
// RFC requirement: RFC4760-3-8 negative -- the same NEXT_HOP and MP_REACH_NLRI with a non-empty legacy NLRI field are treat-as-withdraw over NEXT_HOP, so the attribute is ignored only when no legacy route uses it.
func TestRFC4760NextHopJudgedWithLegacyNLRI(t *testing.T) {
	for name, nextHop := range nonHostNextHops {
		t.Run(name, func(t *testing.T) {
			result := ValidateUpdateRFC7606(sJoin(sOrigin, sASPath, nextHop, mpReachIPv6Attr()), true, false, true)
			require.Equal(t, RFC7606ActionTreatAsWithdraw, result.Action, result.Description)
			require.Equal(t, attrCodeNextHop, result.AttrCode)
		})
	}
}

// TestNextHopLengthJudgedWithoutLegacyNLRI validates a NEXT_HOP of eight octets
// beside the MP_REACH_NLRI, with no legacy NLRI.
//
// RFC 7606 Section 7.3: "The attribute is considered malformed if its length is
// not 4 [RFC4271]."
//
// VALIDATES: the length is judged whether or not a legacy route uses the attribute.
// PREVENTS: the RFC 4760 Section 3 exemption covering a malformed attribute.
func TestNextHopLengthJudgedWithoutLegacyNLRI(t *testing.T) {
	nextHop := []byte{0x40, attrCodeNextHop, 8, 192, 0, 2, 1, 192, 0, 2, 2}
	result := ValidateUpdateRFC7606(sJoin(sOrigin, sASPath, nextHop, mpReachIPv6Attr()), false, false, true)
	require.Equal(t, RFC7606ActionTreatAsWithdraw, result.Action, result.Description)
	require.Equal(t, attrCodeNextHop, result.AttrCode)
}
