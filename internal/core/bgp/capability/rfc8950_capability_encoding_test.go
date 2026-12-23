// Design: docs/architecture/wire/capabilities.md -- Extended Next Hop Encoding wire form
// RFC: standards/rfc/short/rfc8950.md -- the Capability Length and Capability Value fields (Section 4)
// RFC: standards/rfc/short/rfc5549.md -- the same two fields in the document RFC 8950 obsoletes (Section 4)

package capability

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRFC8950CapabilityEncodingOctets encodes the triples <1, 1, 2> and
// <1, 128, 2> and compares every octet with the layout of RFC 8950 Section 4.
//
// VALIDATES: code 5, then Capability Length 12, then two triples of three
// 2-octet fields: "NLRI AFI (2 octets)", "NLRI SAFI (2 octets)", "Nexthop AFI
// (2 octets)".
// PREVENTS: a round trip that passes because the encoder and the parser share
// one mistake, such as a 1-octet NLRI SAFI.
// MUTATION: writing the SAFI at offset 3 of the triple, or a Length that counts
// triples and not octets, changes the octets compared here.
//
// RFC requirement: RFC8950-4-3 positive -- WriteTo writes the Capability Code octet 0x05.
// RFC requirement: RFC5549-4-3 positive -- WriteTo writes the Capability Code octet 0x05.
// RFC requirement: RFC8950-4-4 positive -- WriteTo of two triples writes Capability Length 12, and 12 octets of Capability Value follow it.
// RFC requirement: RFC8950-4-5 positive -- WriteTo of <1, 1, 2> and <1, 128, 2> writes the Capability Value 0001 0001 0002 0001 0080 0002.
// RFC requirement: RFC5549-4-6 positive -- WriteTo of two triples writes Capability Length 12, and 12 octets of Capability Value follow it.
// RFC requirement: RFC5549-4-7 positive -- WriteTo of <1, 1, 2> and <1, 128, 2> writes the Capability Value 0001 0001 0002 0001 0080 0002.
func TestRFC8950CapabilityEncodingOctets(t *testing.T) {
	t.Parallel()
	capability := &ExtendedNextHop{Families: []ExtendedNextHopFamily{
		{NLRIAFI: 1, NLRISAFI: 1, NextHopAFI: 2},
		{NLRIAFI: 1, NLRISAFI: 128, NextHopAFI: 2},
	}}
	want := []byte{
		0x05, 0x0c,
		0x00, 0x01, 0x00, 0x01, 0x00, 0x02,
		0x00, 0x01, 0x00, 0x80, 0x00, 0x02,
	}

	require.Equal(t, len(want), capability.Len())
	wire := make([]byte, capability.Len())
	require.Equal(t, len(want), capability.WriteTo(wire, 0))
	require.Equal(t, want, wire)
	require.Len(t, wire[2:], int(wire[1]), "the Length is the number of octets after it")
}

// TestRFC8950CapabilityLengthPastTheValue parses a capability whose Length says
// 12 while one triple of 6 octets follows it.
//
// VALIDATES: the capability is refused with ErrShortRead.
// PREVENTS: reading the triple that is there and ignoring a Length that is wrong.
// MUTATION: taking the octets left when Length passes the end makes Parse answer
// one triple and no error.
//
// RFC requirement: RFC8950-4-4 negative -- a Capability Length of 12 followed by 6 octets is refused with ErrShortRead.
// RFC requirement: RFC5549-4-6 negative -- a Capability Length of 12 followed by 6 octets is refused with ErrShortRead.
func TestRFC8950CapabilityLengthPastTheValue(t *testing.T) {
	t.Parallel()
	caps, err := Parse([]byte{0x05, 0x0c, 0x00, 0x01, 0x00, 0x01, 0x00, 0x02})
	require.ErrorIs(t, err, ErrShortRead)
	require.Nil(t, caps)
}

// TestRFC8950CapabilityValueNotWholeTriples parses a capability whose Length is
// 7 and whose 7 octets are all present, so only the triple layout is broken.
//
// VALIDATES: the capability is refused with ErrShortRead.
// PREVENTS: reading the whole triple and dropping the octet after it.
// MUTATION: without the modulo test in DecodeExtendedNextHopTuples, Parse
// answers one triple and no error.
//
// RFC requirement: RFC8950-4-5 negative -- a Capability Value of 7 octets, one triple and one octet more, is refused with ErrShortRead.
// RFC requirement: RFC5549-4-7 negative -- a Capability Value of 7 octets, one triple and one octet more, is refused with ErrShortRead.
func TestRFC8950CapabilityValueNotWholeTriples(t *testing.T) {
	t.Parallel()
	caps, err := Parse([]byte{0x05, 0x07, 0x00, 0x01, 0x00, 0x01, 0x00, 0x02, 0x00})
	require.ErrorIs(t, err, ErrShortRead)
	require.Nil(t, caps)
}
