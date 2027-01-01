// Design: docs/architecture/wire/l2tp.md -- L2TP control messages
// Related: tunnel_fsm.go -- the parsers of the tunnel messages

package l2tp

import (
	"testing"
)

// VALIDATES: no octets make a parser of an L2TP control message panic.
// PREVENTS: one datagram to port 1701 ending the reactor of every tunnel.
func FuzzParseControlMessages(f *testing.F) {
	f.Add([]byte{0x80, 8, 0, 0, 0, 0, 0, 1, 0x80, 8, 0, 0, 0, 2, 1, 0, 0x80, 8, 0, 0, 0, 9, 0, 1})
	f.Add([]byte{0x80, 8, 0, 0, 0, 0, 0, 10, 0x80, 8, 0, 0, 0, 14, 0, 1})
	f.Add([]byte{0xc0, 8, 0, 0, 0, 7, 1, 2})
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = parseSCCRQ(data)
		_, _ = parseSCCRP(data)
		_, _ = parseSCCCN(data)
		_, _ = parseStopCCN(data)
		_ = parseHello(data)
		_, _ = parseICRQ(data)
		_, _ = parseICRP(data)
		_, _ = parseICCN(data)
		_, _ = parseOCRQ(data)
		_, _ = parseOCRP(data)
		_, _ = parseOCCN(data)
		_, _ = parseCDN(data)
		_, _ = parseWEN(data)
		_, _ = parseSLI(data)
	})
}
