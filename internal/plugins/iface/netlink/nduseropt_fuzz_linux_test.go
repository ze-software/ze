// Design: docs/features/interfaces.md -- Kernel interface monitor
// Related: nduseropt_linux.go -- decodeNDUserOpt

package ifacenetlink

import (
	"testing"
)

// VALIDATES: no option of a Router Advertisement makes its decoder panic.
// PREVENTS: one advertisement from a host on the link ending the interface monitor.
func FuzzDecodeNDUserOpt(f *testing.F) {
	f.Add([]byte{10, 0, 8, 0, 2, 0, 0, 0, 134, 0, 0, 0, 0, 0, 0, 0, 25, 1, 0, 0, 0, 0, 0, 60})
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = decodeNDUserOpt(data)
	})
}
