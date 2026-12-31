// Design: docs/research/l2tpv2-implementation-guide.md -- /dev/ppp fd wrapping for blocking PPP I/O

//go:build linux

package kernel

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// NewFDFile wraps a channel or unit descriptor for blocking PPP I/O.
// A blocking descriptor passed to os.NewFile is not registered with the
// runtime poller, so a waiting Read holds an OS thread. Kernel sessions use
// interruptibleFDFile, which does not. os.File still serializes Close with new
// operations and retains the descriptor until in-flight syscalls return,
// preventing reads or repeated closes from using a recycled descriptor.
//
// Caller MUST NOT close the original fd after this call.
func NewFDFile(fd int, name string) io.ReadWriteCloser {
	// Ensure blocking mode: the fd may have been set non-blocking by
	// Go's os.OpenFile or inherited from a dup'd file description.
	unix.SetNonblock(fd, false) //nolint:errcheck // best-effort
	return os.NewFile(uintptr(fd), name)
}
