// RFC: standards/rfc/short/rfc2865.md -- the minimum of the packet Length field, Section 3
// Related: packet.go -- Decode, which reads the Length field

package radius

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a Length field under the minimum is refused although the datagram
// itself holds enough octets.
// PREVENTS: a decoder that bounds the datagram and never the Length field, and
// so reads a packet that says it is shorter than its own header.
//
// RFC requirement: RFC2865-3-1 negative -- Decode refuses a 20-octet datagram
// whose Length field says 19, and accepts the same datagram when the field
// says 20 (packet.go Decode).
func TestRFC2865LengthFieldUnderTheMinimumIsRefused(t *testing.T) {
	wire := packetOfLength(t, MinPacketLen)
	_, err := Decode(wire)
	require.NoError(t, err, "a Length field of 20 is the minimum")

	binary.BigEndian.PutUint16(wire[2:4], MinPacketLen-1)
	_, err = Decode(wire)
	require.Error(t, err, "a Length field of 19 is under the minimum")
}
