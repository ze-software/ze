// Design: docs/architecture/resolve.md -- IRR client
// Related: client.go -- parseReply

package irr

import (
	"testing"
)

// VALIDATES: no answer of a routing registry makes its parser panic.
// PREVENTS: a changed answer on a connection with no protection ending a prefix refresh.
func FuzzParseReply(f *testing.F) {
	f.Add("A12\nAS64500 AS-X\nC\n")
	f.Add("D\n")
	f.Add("F refused\n")
	f.Fuzz(func(_ *testing.T, reply string) {
		payload, _, _ := parseReply(reply)
		_, _ = parseASN(payload)
	})
}
