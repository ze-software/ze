// Design: docs/architecture/plugin/rib-storage-design.md -- RTR session lifecycle
// Related: rtr_pdu.go -- the PDU parsers

package rpki

import (
	"testing"
)

// VALIDATES: no octets of a cache make a parser of an RTR PDU panic.
// PREVENTS: one PDU ending the load of a cache group.
func FuzzParsePDUs(f *testing.F) {
	f.Add([]byte{1, 4, 0, 0, 0, 0, 0, 20, 1, 24, 24, 0, 192, 0, 2, 0, 0, 0, 0xfb, 0xf4})
	f.Add([]byte{1, 7, 0, 1, 0, 0, 0, 24, 0, 0, 0, 1, 0, 0, 14, 16, 0, 0, 2, 88, 0, 0, 28, 32})
	f.Add([]byte{2, 11, 1, 0, 0, 0, 0, 16, 0, 0, 0xfb, 0xf4, 0, 0, 0xfb, 0xf5})
	f.Fuzz(func(_ *testing.T, data []byte) {
		if _, err := parseHeader(data); err != nil {
			return
		}
		_, _, _ = parseIPv4Prefix(data)
		_, _, _ = parseIPv6Prefix(data)
		_, _ = parseEndOfData(data)
		_, _, _ = parseASPAPDU(data)
		_, _, _ = parseRouterKeyPDU(data)
	})
}
