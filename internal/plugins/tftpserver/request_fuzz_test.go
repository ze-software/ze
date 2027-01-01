// Design: docs/architecture/provisioning/tftp-server.md -- TFTP server
// Related: handler.go -- parseRRQ

package tftpserver

import (
	"strings"
	"testing"
)

// VALIDATES: no datagram makes the request parser panic, and a name it answers holds no zero octet.
// PREVENTS: one datagram to port 69 ending the server, and a name that means another file to the kernel.
func FuzzParseRRQ(f *testing.F) {
	f.Add([]byte("\x00\x01boot.img\x00octet\x00"))
	f.Add([]byte("\x00\x01boot.img\x00octet\x00blksize\x001428\x00tsize\x000\x00windowsize\x008\x00"))
	f.Add([]byte("\x00\x01\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		name, _, _, err := parseRRQ(data)
		if err != nil {
			return
		}
		if strings.ContainsRune(name, 0) {
			t.Errorf("the name %q holds a zero octet", name)
		}
	})
}
