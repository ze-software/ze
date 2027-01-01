// Design: docs/architecture/api/commands.md -- ICMP probes
// Related: icmp.go -- ParseEchoReply

package probe

import (
	"testing"
)

// VALIDATES: no ICMP message makes the reply parser panic.
// PREVENTS: a forged reply ending a ping or an MTU search.
func FuzzParseEchoReply(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 1, 0, 1}, byte(0))
	f.Fuzz(func(_ *testing.T, data []byte, kind byte) {
		_, _, _ = ParseEchoReply(data, kind)
	})
}
