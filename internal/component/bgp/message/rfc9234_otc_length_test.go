package message

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// RFC 9234 Section 5: "The OTC Attribute is considered malformed if the length value is
// not 4. An UPDATE message with a malformed OTC Attribute SHALL be handled using the
// approach of "treat-as-withdraw" [RFC7606]."
//
// Every case drives ValidateUpdateRFC7606, which is told the session type and nothing about
// a BGP Role: the sentence names no role, session type or address family.

// otcLengthAttr builds an OTC attribute (optional transitive, code 35) with a value of
// octets zero octets. A value over 255 octets takes the extended length form.
func otcLengthAttr(octets int) []byte {
	value := make([]byte, octets)
	if octets <= 0xff {
		return optAttr(0xc0, 35, value)
	}
	return append([]byte{0xd0, 35, byte(octets >> 8), byte(octets)}, value...)
}

// otcMPReachVPNv4 is an MP_REACH_NLRI (AFI 1, SAFI 128) that announces 10.0.0.0/24 with
// RD 0:0 and one label.
func otcMPReachVPNv4() []byte {
	return optAttr(0x80, attrCodeMPReachNLRI, []byte{
		0x00, 0x01, 0x80, // AFI 1, SAFI 128
		12, 0, 0, 0, 0, 0, 0, 0, 0, 192, 0, 2, 1, // next hop: RD 0, 192.0.2.1
		0,                // reserved
		112,              // 24 label bits, 64 RD bits, 24 prefix bits
		0x00, 0x06, 0x41, // label 100, bottom of stack
		0, 0, 0, 0, 0, 0, 0, 0, // RD
		10, 0, 0,
	})
}

// otcMPReachIPv6 is an MP_REACH_NLRI (AFI 2, SAFI 1) that announces 2001:db8::/32.
func otcMPReachIPv6() []byte {
	return optAttr(0x80, attrCodeMPReachNLRI, []byte{
		0x00, 0x02, 0x01, // AFI 2, SAFI 1
		16, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, // next hop 2001:db8::1
		0, // reserved
		32, 0x20, 0x01, 0x0d, 0xb8,
	})
}

// otcAnnouncement is one UPDATE shape that announces a route. attrs places the OTC
// attribute among the path attributes.
type otcAnnouncement struct {
	name    string
	hasNLRI bool
	attrs   func(otc []byte) []byte
}

func otcAnnouncements() []otcAnnouncement {
	return []otcAnnouncement{
		{"ipv4 unicast", true, func(otc []byte) []byte { return updateWith(otc) }},
		{"ipv6 unicast, otc after mp-reach", false, func(otc []byte) []byte { return updateWith(otcMPReachIPv6(), otc) }},
		{"ipv6 unicast, otc before mp-reach", false, func(otc []byte) []byte { return updateWith(otc, otcMPReachIPv6()) }},
		{"vpnv4, otc after mp-reach", false, func(otc []byte) []byte { return updateWith(otcMPReachVPNv4(), otc) }},
		{"vpnv4, otc before mp-reach", false, func(otc []byte) []byte { return updateWith(otc, otcMPReachVPNv4()) }},
	}
}

// otcSessions names the two session types of the isIBGP argument.
var otcSessions = []struct {
	name string
	ibgp bool
}{{"ebgp", false}, {"ibgp", true}}

// RFC requirement: RFC9234-5-12 positive -- an UPDATE that announces a route and carries an
// OTC Attribute of length 0, 3, 5, 8 or 260 gets the verdict treat-as-withdraw for attribute
// 35, on an eBGP and on an iBGP session, for IPv4 unicast, IPv6 unicast and VPNv4, with the
// OTC before and after MP_REACH_NLRI. No BGP Role is an input of the verdict.
//
// VALIDATES: the OTC length is judged by the attribute table on every session.
// PREVENTS: a malformed OTC from a peer with no role being accepted, and then read as absent
// on egress. Length 260 is 0x0104: a check of the low length octet alone reads it as 4.
// MUTATION: in rfc7606.go init, remove the attrValidators entry of attrCodeOTC: every case
// answers RFC7606ActionNone.
func TestRFC9234OTCLengthNotFourIsTreatAsWithdraw(t *testing.T) {
	for _, session := range otcSessions {
		for _, update := range otcAnnouncements() {
			t.Run(session.name+" "+update.name, func(t *testing.T) {
				for _, octets := range []int{0, 3, 5, 8, 260} {
					result := ValidateUpdateRFC7606(update.attrs(otcLengthAttr(octets)), update.hasNLRI, session.ibgp, true)
					require.Equal(t, RFC7606ActionTreatAsWithdraw, result.Action, "OTC length %d", octets)
					require.Equal(t, uint8(35), result.AttrCode, "OTC length %d", octets)
					require.Contains(t, result.Description, "RFC 9234 Section 5", "OTC length %d", octets)
				}
			})
		}
	}
}

// RFC requirement: RFC9234-5-12 negative -- the same UPDATEs with an OTC Attribute of length
// 4 get no error action, on an eBGP and on an iBGP session, for IPv4 unicast, IPv6 unicast
// and VPNv4, with the OTC before and after MP_REACH_NLRI.
//
// VALIDATES: length 4 is the one well-formed length.
// PREVENTS: a validator that refuses every OTC Attribute.
// MUTATION: in validateOTCAttr, make the length 4 return a verdict too: every case is red.
func TestRFC9234OTCLengthFourIsAccepted(t *testing.T) {
	for _, session := range otcSessions {
		for _, update := range otcAnnouncements() {
			t.Run(session.name+" "+update.name, func(t *testing.T) {
				result := ValidateUpdateRFC7606(update.attrs(otcLengthAttr(4)), update.hasNLRI, session.ibgp, true)
				require.Equal(t, RFC7606ActionNone, result.Action, result.Description)
			})
		}
	}
}

// TestOTCLengthInAnUpdateThatAnnouncesNothing gives the validator attributes with no
// reachable NLRI. RFC 7606 Section 5.2: "if any path attribute errors are encountered in
// such an UPDATE message and if any encountered error specifies an error-handling approach
// other than "attribute discard", then the "session reset" approach MUST be used."
//
// VALIDATES: a malformed OTC follows Section 5.2 as every other treat-as-withdraw error does,
// and a well-formed OTC in the same UPDATE raises nothing.
// PREVENTS: an OTC verdict that never reaches the Section 5.2 escalation.
// MUTATION: in rfc7606.go init, remove the attrValidators entry of attrCodeOTC: the first
// call answers RFC7606ActionNone.
func TestOTCLengthInAnUpdateThatAnnouncesNothing(t *testing.T) {
	malformed := ValidateUpdateRFC7606(updateWith(otcLengthAttr(3)), false, false, true)
	require.Equal(t, RFC7606ActionSessionReset, malformed.Action)
	require.Equal(t, uint8(35), malformed.AttrCode)
	require.Contains(t, malformed.Description, "RFC 7606 Section 5.2")

	wellFormed := ValidateUpdateRFC7606(updateWith(otcLengthAttr(4)), false, false, true)
	require.Equal(t, RFC7606ActionNone, wellFormed.Action, wellFormed.Description)
}
