// Related: attrparse.go -- appendOtherAttr, which writes four octets of header
// RFC: standards/rfc/short/rfc8654.md -- an UPDATE of up to 65,535 octets

package storage

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestLongestUnknownAttributesAreStored stores the attributes that grow most in the
// store: each has no value and three octets on the wire, and four in the table.
//
// VALIDATES: the route is stored whole when every type code that has no field of its
// own is there, beside one attribute that fills the longest section.
// PREVENTS: a peer that makes Ze refuse a valid route, and drop the one it replaces,
// with a single UPDATE.
//
// MUTATION: in attrtable, set ValueOctetsMax to 65535.
func TestLongestUnknownAttributesAreStored(t *testing.T) {
	const sectionMax = 65535
	var section []byte
	small := 0
	for code := 100; code < 128; code++ {
		section = append(section, 0xc0, byte(code), 0)
		small++
	}
	left := sectionMax - len(section) - 4
	section = append(section, 0xd0, 200, byte(left>>8), byte(left))
	section = append(section, make([]byte, left)...)
	require.Len(t, section, sectionMax)

	entry, err := ParseAttributes(section)
	require.NoError(t, err)
	defer entry.Release()
	others, err := entry.Attributes().OtherAttrs()
	require.NoError(t, err)
	require.Len(t, others, sectionMax+small, "each small attribute has one octet more than on the wire")
	require.Equal(t, []byte{100, 0xc0, 0, 0}, others[:4])
}
