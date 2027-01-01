// Design: docs/architecture/ospf/ospfv3-2-wire.md -- OSPFv3 packet codec
// Related: header.go -- DecodePacket

package packet

import (
	"testing"
)

// VALIDATES: no octets make a decoder of an OSPFv3 packet or LSA panic.
// PREVENTS: one packet from a host on the link ending the receive worker of every interface.
func FuzzDecodeOSPFv3(f *testing.F) {
	f.Add([]byte{3, 1, 0, 36, 192, 0, 2, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 0, 0, 19, 0, 10, 0, 40, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{3, 4, 0, 40, 192, 0, 2, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 1, 0x20, 1, 0, 0, 0, 0, 192, 0, 2, 1, 0x80, 0, 0, 1, 0, 0, 0, 20})
	f.Add([]byte{0, 0, 0, 1, 64, 0, 0, 0, 0x20, 1, 0x0d, 0xb8, 0, 0, 0, 1})
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = DecodePacket(data)
		_, _ = DecodeHello(data)
		_, _ = DecodeDBDesc(data)
		_, _ = DecodeLSReq(data)
		_, _ = DecodeLSUpdate(data)
		_, _ = DecodeLSAck(data)
		_, _ = DecodeLSA(data)
		_, _ = DecodeRouterLSA(data)
		_, _ = DecodeNetworkLSA(data)
		_, _ = DecodeExternalLSA(data)
		_, _ = DecodeExtendedLSABody(data)
		_, _ = decodeLinkLSA(data)
		_, _ = decodeInterAreaPrefixLSA(data)
		_, _ = decodeInterAreaRouterLSA(data)
		_, _ = decodeIntraAreaPrefixLSA(data)
		_, _ = decodeGraceLSA(data)
	})
}
