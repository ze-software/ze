// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS wire format
// Related: packet.go -- Decode

package radius

import (
	"testing"
)

// VALIDATES: no datagram makes the RADIUS decoder panic.
// PREVENTS: one forged answer or CoA request ending its reader.
func FuzzDecodePacket(f *testing.F) {
	header := append([]byte{2, 1, 0, 26}, make([]byte, 16)...)
	f.Add(append(header, 1, 6, 'u', 's', 'e', 'r'))
	f.Add([]byte{43, 1, 0, 20})
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = Decode(data)
	})
}
