// Design: docs/architecture/wire/messages.md -- NOTIFICATION for a repeated MP attribute
// RFC: standards/rfc/short/rfc7606.md -- Section 3 (g)
// Overview: rfc7606.go -- incorrectMPAttributeReset, duplicateMPAttributeReset

package message

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRFC7606RepeatedIncorrectMPAttribute validates UPDATEs that repeat an MP
// attribute whose first occurrence is also incorrect, one per check that resets
// before the walk reads the second occurrence.
//
// RFC 7606 Section 3 (g): "If the MP_REACH_NLRI attribute or the MP_UNREACH_NLRI
// [RFC4760] attribute appears more than once in the UPDATE message, then a
// NOTIFICATION message MUST be sent with the Error Subcode "Malformed Attribute
// List"."
//
// VALIDATES: the verdict is the session reset with no Notification of its own,
// which the reactor sends as Malformed Attribute List (3/1). The control, the same
// incorrect attribute once, carries Optional Attribute Error (3/9).
// PREVENTS: the RFC 4760 Section 7 subcode, a SHOULD, replacing the one Section
// 3 (g) fixes with a MUST.
// RFC requirement: RFC7606-3.g-1 negative -- an MP_REACH_NLRI or MP_UNREACH_NLRI that appears twice is reset without the Optional Attribute Error NOTIFICATION its first occurrence earns alone, whether that occurrence has conflicting flags, a short length, an inadmissible next-hop length or unparseable NLRI.
func TestRFC7606RepeatedIncorrectMPAttribute(t *testing.T) {
	flagged := mpReachIPv6Attr()
	flagged[0] = 0xC0 // Optional and Transitive: RFC 4760 defines it non-transitive.
	for name, attr := range map[string][]byte{
		"mp_reach flags":       flagged,
		"mp_unreach flags":     {0xC0, attrCodeMPUnreachNLRI, 7, 0, 1, 1, 24, 10, 0, 0},
		"mp_reach length":      {attrFlagOptional, attrCodeMPReachNLRI, 2, 0, 1},
		"mp_unreach length":    {attrFlagOptional, attrCodeMPUnreachNLRI, 2, 0, 1},
		"mp_reach next hop":    {attrFlagOptional, attrCodeMPReachNLRI, 10, 0, 1, 1, 5, 192, 0, 2, 1, 1, 0},
		"mp_unreach NLRI":      {attrFlagOptional, attrCodeMPUnreachNLRI, 5, 0, 1, 1, 24, 10},
		"mp_reach NLRI length": {attrFlagOptional, attrCodeMPReachNLRI, 10, 0, 1, 1, 4, 192, 0, 2, 1, 0, 33},
	} {
		t.Run(name, func(t *testing.T) {
			once := ValidateUpdateRFC7606(sJoin(sOrigin, sASPath, attr), false, false, true)
			require.NotNil(t, once)
			require.Equal(t, RFC7606ActionSessionReset, once.Action, once.Description)
			require.NotNil(t, once.Notification, "one incorrect attribute is reset with its own NOTIFICATION")
			require.Equal(t, NotifyUpdateOptionalAttr, once.Notification.ErrorSubcode)

			twice := ValidateUpdateRFC7606(sJoin(sOrigin, sASPath, attr, attr), false, false, true)
			require.NotNil(t, twice)
			require.Equal(t, RFC7606ActionSessionReset, twice.Action, twice.Description)
			require.Nil(t, twice.Notification, "a repeated attribute is a fault of the list: the reactor sends 3/1")
		})
	}
}
