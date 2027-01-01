// Design: standards/rfc/short/rfc5880.md -- Echo Function (Section 6.4)
// Related: echo.go -- ParseEcho

package packet

import (
	"testing"
)

// VALIDATES: no datagram makes the BFD echo parser panic.
// PREVENTS: one echo packet ending the loop of every BFD session.
func FuzzParseEcho(f *testing.F) {
	f.Add(make([]byte, 24))
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = ParseEcho(data)
	})
}
