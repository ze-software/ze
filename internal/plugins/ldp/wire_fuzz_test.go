// Design: docs/architecture/ldp/mpls-ldp.md -- LDP wire format
// Related: wire.go -- the decoders of what a peer sends

package ldp

import (
	"testing"
)

// VALIDATES: no octets a host sends to port 646 make a decoder of LDP panic.
// PREVENTS: one Hello or message ending the LDP reader.
func FuzzDecodeMessages(f *testing.F) {
	f.Add([]byte{0, 1, 0, 30, 192, 0, 2, 1, 0, 0, 1, 0, 0, 20, 0, 0, 0, 1, 4, 0, 0, 4, 0, 15, 0, 0, 4, 1, 0, 4, 192, 0, 2, 1})
	f.Add([]byte{1, 0, 0, 8, 2, 0, 1, 24, 10, 0, 0, 0, 2, 0, 0, 4, 0, 0, 0, 16})
	f.Add([]byte{1, 1, 0, 6, 0, 1, 192, 0, 2, 1})
	f.Add([]byte{3, 0, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = decodePDUHeader(data)
		_, _ = decodeMessageHeader(data)
		_, _, _ = DecodeTLV(data)
		_, _ = DecodeHello(1, data)
		_, _ = DecodeInit(1, data)
		_, _ = decodeNotification(1, data)
		_, _ = decodeLabelMapping(1, data)
		_, _ = decodeAddressList(1, data)
		_, _ = decodeFECElement(data)
		_, _ = decodeGenericLabel(data)
	})
}
