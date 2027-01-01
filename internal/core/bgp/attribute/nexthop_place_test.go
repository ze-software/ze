// Related: nexthop_place.go -- NextHopInsertOffset, WriteWithNextHop

package attribute

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestWriteWithNextHop writes a block that lacks NEXT_HOP into the middle of a
// buffer, with one for each place the attribute can take.
//
// VALIDATES: every octet of block comes back in order, the attribute stands at
// NextHopInsertOffset with the header 40 03 04, and the answer is the number of
// octets written.
// PREVENTS: an octet lost or doubled where the block is cut, and a write before off
// or past the end.
//
// MUTATION: write block[at:] before the attribute.
func TestWriteWithNextHop(t *testing.T) {
	var (
		origin  = []byte{0x40, 1, 1, 0}
		path    = []byte{0x40, 2, 0}
		med     = []byte{0x80, 4, 4, 0, 0, 0, 9}
		atomic  = []byte{0x40, 6, 0}
		tagged  = []byte{0xc0, 8, 4, 0xfd, 0xe9, 0, 1}
		reach   = []byte{0x80, 14, 5, 0, 1, 1, 0, 0}
		unreach = []byte{0x80, 15, 3, 0, 2, 1}
		added   = []byte{0x40, 3, 4, 192, 0, 2, 1}
	)
	for name, row := range map[string]struct{ before, after [][]byte }{
		"empty block":                 {nil, nil},
		"before a higher code":        {[][]byte{origin, path}, [][]byte{med, tagged}},
		"first":                       {nil, [][]byte{med, tagged}},
		"last":                        {[][]byte{origin, path}, nil},
		"before the first of two":     {[][]byte{origin}, [][]byte{tagged, path, med}},
		"in the place of MP_REACH":    {[][]byte{origin, atomic}, [][]byte{reach, tagged}},
		"MP_UNREACH is no such place": {[][]byte{unreach, origin}, [][]byte{med}},
	} {
		t.Run(name, func(t *testing.T) {
			before, after := bytes.Join(row.before, nil), bytes.Join(row.after, nil)
			block := bytes.Join([][]byte{before, after}, nil)
			received := bytes.Clone(block)
			lead, trail := []byte{0xaa, 0xbb}, []byte{0xcc, 0xdd}
			buf := bytes.Repeat([]byte{0xee}, len(lead)+len(block)+NextHopAttributeOctets+len(trail))
			copy(buf, lead)
			copy(buf[len(buf)-len(trail):], trail)

			n := WriteWithNextHop(buf, len(lead), block, [4]byte{192, 0, 2, 1})

			require.Equal(t, len(block)+NextHopAttributeOctets, n)
			require.Equal(t, bytes.Join([][]byte{lead, before, added, after, trail}, nil), buf)
			require.Equal(t, received, block, "block is only read")
		})
	}
}
