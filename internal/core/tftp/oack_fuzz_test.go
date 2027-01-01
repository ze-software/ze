// Design: docs/architecture/appliance/on-device-installer.md -- TFTP options
// Related: oack.go -- ParseOACK

package tftp

import (
	"testing"
)

// VALIDATES: no answer of a TFTP server makes the client panic.
// PREVENTS: a forged option acknowledgment ending an installation.
func FuzzParseOACK(f *testing.F) {
	f.Add([]byte("\x00\x06blksize\x001428\x00"))
	f.Add([]byte("\x00\x06tsize\x00"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = ParseOACK(data, Request{})
	})
}
