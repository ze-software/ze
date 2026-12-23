// Design: docs/architecture/wire/capabilities.md -- several instances of one capability, and an NLRI SAFI above 255

package capability

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// Capability TLVs as they arrive. The SAFI 257 tuple shares its low octet with
// IPv4 unicast, the family a reader of one octet takes it for.
var (
	extNHUnicastTLV  = []byte{5, 6, 0, 1, 0, 1, 0, 2}
	extNHVPNTLV      = []byte{5, 6, 0, 1, 0, 128, 0, 2}
	extNHBothTLV     = []byte{5, 12, 0, 1, 0, 1, 0, 2, 0, 1, 0, 128, 0, 2}
	extNHSAFI257TLV  = []byte{5, 6, 0, 1, 1, 1, 0, 2}
	extNH257AndVPN   = []byte{5, 12, 0, 1, 1, 1, 0, 2, 0, 1, 0, 128, 0, 2}
	extNHOwnAFITLV   = []byte{5, 6, 0, 1, 0, 1, 0, 1}
	extNHZeroNextHop = []byte{5, 6, 0, 1, 0, 128, 0, 0}
)

// extNHParsedOpen parses the two IPv4 Multiprotocol capabilities followed by
// tlvs, the way the capabilities of an OPEN are parsed.
func extNHParsedOpen(t *testing.T, tlvs ...[]byte) []Capability {
	t.Helper()
	wire := []byte{1, 4, 0, 1, 0, 1, 1, 4, 0, 1, 0, 128}
	caps, err := Parse(slices.Concat(append([][]byte{wire}, tlvs...)...))
	require.NoError(t, err)
	return caps
}

// TestExtendedNextHopInstancesMerge negotiates OPENs that split the IPv4 unicast
// and VPN-IPv4 tuples over instances in different ways, with the split on the
// peer's side and then on Ze's.
//
// VALIDATES: the tuples of every instance count, whatever their order, and an
// identical tuple repeated changes nothing.
// PREVENTS: the last instance replacing the ones before it, which withheld every
// IPv4 route behind an IPv6 next hop but those of one family.
// MUTATION: keeping only the last instance leaves one family of the two-instance
// cases with AFI 0.
func TestExtendedNextHopInstancesMerge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		tlvs [][]byte
	}{
		{"unicast-then-vpn", [][]byte{extNHUnicastTLV, extNHVPNTLV}},
		{"vpn-then-unicast", [][]byte{extNHVPNTLV, extNHUnicastTLV}},
		{"one-instance", [][]byte{extNHBothTLV}},
		{"repeated-tuple", [][]byte{extNHUnicastTLV, extNHBothTLV, extNHUnicastTLV}},
	} {
		for _, side := range []string{"peer", "local"} {
			t.Run(tc.name+"/"+side, func(t *testing.T) {
				t.Parallel()
				local, remote := extNHParsedOpen(t, extNHBothTLV), extNHParsedOpen(t, tc.tlvs...)
				if side == "local" {
					local, remote = remote, local
				}
				neg := Negotiate(local, remote, PeerIdentity{LocalASN: 65001, PeerASN: 65002})

				require.Equal(t, AFIIPv6, extNHAnswer(t, neg, extNHIPv4Unicast))
				require.Equal(t, AFIIPv6, extNHAnswer(t, neg, extNHIPv4VPN))
				require.Empty(t, neg.CheckRequiredCodes([]Code{CodeExtendedNextHop}))
			})
		}
	}
}

// TestExtendedNextHopWideSAFINegotiatesNothing gives the peer a tuple with NLRI
// SAFI 257, alone, beside a VPN-IPv4 tuple in one instance, and in an instance of
// its own, against an OPEN of Ze's that lists both IPv4 families.
//
// VALIDATES: the OPEN parses, IPv4 unicast has no negotiated next hop, and the
// VPN-IPv4 tuple beside the skipped one still counts. A capability with no other
// tuple does not satisfy `require`, and is still one the peer advertised.
// PREVENTS: SAFI 257 read as SAFI 1, so Ze sent IPv6 next hops for IPv4 unicast
// to a peer that never offered them.
// MUTATION: converting the 16-bit SAFI to 8 bits negotiates IPv4 unicast.
func TestExtendedNextHopWideSAFINegotiatesNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		tlvs [][]byte
		vpn  AFI
	}{
		{"alone", [][]byte{extNHSAFI257TLV}, 0},
		{"beside-a-valid-tuple", [][]byte{extNH257AndVPN}, AFIIPv6},
		{"in-its-own-instance", [][]byte{extNHVPNTLV, extNHSAFI257TLV}, AFIIPv6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			neg := Negotiate(extNHParsedOpen(t, extNHBothTLV), extNHParsedOpen(t, tc.tlvs...),
				PeerIdentity{LocalASN: 65001, PeerASN: 65002})

			require.Equal(t, AFI(0), extNHAnswer(t, neg, extNHIPv4Unicast))
			require.Equal(t, tc.vpn, extNHAnswer(t, neg, extNHIPv4VPN))

			var missing []Code
			if tc.vpn == 0 {
				missing = []Code{CodeExtendedNextHop}
			}
			require.Equal(t, missing, neg.CheckRequiredCodes([]Code{CodeExtendedNextHop}))
			require.True(t, neg.PeerAdvertised(CodeExtendedNextHop))
		})
	}
}

// TestExtendedNextHopWideSAFIKeepsReceivedOctets parses SAFI 257 beside a
// VPN-IPv4 tuple and encodes the result again.
//
// VALIDATES: Families holds the VPN-IPv4 tuple alone, Tuples holds both in wire
// order with the SAFI as sent, and WriteTo answers the octets received.
// PREVENTS: a NOTIFICATION or a decoder that returns the peer's capability
// without the skipped tuple. RFC 5492 Section 5 has it encoded there as it would
// be in the OPEN.
// MUTATION: encoding from Families alone answers one tuple of the two.
func TestExtendedNextHopWideSAFIKeepsReceivedOctets(t *testing.T) {
	t.Parallel()
	parsed, ok := parseOneCapability(t, extNH257AndVPN).(*ExtendedNextHop)
	require.True(t, ok)

	require.Equal(t, []ExtendedNextHopFamily{{NLRIAFI: AFIIPv4, NLRISAFI: SAFIVPN, NextHopAFI: AFIIPv6}}, parsed.Families)
	require.Equal(t, []ExtendedNextHopTuple{
		{NLRIAFI: AFIIPv4, NLRISAFI: 257, NextHopAFI: AFIIPv6},
		{NLRIAFI: AFIIPv4, NLRISAFI: 128, NextHopAFI: AFIIPv6},
	}, parsed.Tuples())

	wire := make([]byte, parsed.Len())
	require.Equal(t, len(extNH257AndVPN), parsed.WriteTo(wire, 0))
	require.Equal(t, extNH257AndVPN, wire)
}

// TestExtendedNextHopTupleFamilyName names SAFI 255, the last a family can hold,
// and SAFI 256 and 257, the first two it cannot.
//
// VALIDATES: each is written with its own number.
// PREVENTS: 256 and 257 shown as the SAFI of their low octet, 0 and 1.
// MUTATION: a bound of 256 or more in namesFamily writes 256 as safi-0.
func TestExtendedNextHopTupleFamilyName(t *testing.T) {
	t.Parallel()
	for safi, want := range map[uint16]string{
		255: "/safi-255",
		256: "/safi-256",
		257: "/safi-257",
	} {
		tuple := ExtendedNextHopTuple{NLRIAFI: AFIIPv4, NLRISAFI: safi, NextHopAFI: AFIIPv6}
		require.Equal(t, AFIIPv4.String()+want, string(tuple.AppendNLRIFamily(nil)))
	}
}

// TestExtendedNextHopOwnAFIDoesNotDisplace has both speakers list IPv4 unicast
// with next-hop AFI 2 and with next-hop AFI 1, in both orders.
//
// VALIDATES: the IPv6 next hop stays negotiated.
// PREVENTS: a tuple that extends nothing taking the one place a family has.
// MUTATION: without the own-AFI test in negotiateExtendedNextHop the order with
// AFI 1 last answers AFI 1.
func TestExtendedNextHopOwnAFIDoesNotDisplace(t *testing.T) {
	t.Parallel()
	for name, tlvs := range map[string][][]byte{
		"own-afi-last":  {extNHUnicastTLV, extNHOwnAFITLV},
		"own-afi-first": {extNHOwnAFITLV, extNHUnicastTLV},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			neg := Negotiate(extNHParsedOpen(t, tlvs...), extNHParsedOpen(t, tlvs...),
				PeerIdentity{LocalASN: 65001, PeerASN: 65002})
			require.Equal(t, AFIIPv6, extNHAnswer(t, neg, extNHIPv4Unicast))
		})
	}
}

// TestExtendedNextHopUnlistedFamilyNotNegotiated has the peer list VPN-IPv4 with
// next-hop AFI 0, against an OPEN of Ze's that lists IPv4 unicast alone.
//
// VALIDATES: nothing is negotiated, so a required capability is missing.
// PREVENTS: a tuple only the peer listed counting as shared.
// MUTATION: reading an absent local tuple as next-hop AFI 0, as a map lookup
// without its second result does, makes `require` pass.
func TestExtendedNextHopUnlistedFamilyNotNegotiated(t *testing.T) {
	t.Parallel()
	neg := Negotiate(extNHParsedOpen(t, extNHUnicastTLV), extNHParsedOpen(t, extNHZeroNextHop),
		PeerIdentity{LocalASN: 65001, PeerASN: 65002})
	require.Equal(t, []Code{CodeExtendedNextHop}, neg.CheckRequiredCodes([]Code{CodeExtendedNextHop}))
}
