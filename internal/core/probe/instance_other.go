//go:build !linux

// Design: docs/architecture/diagnostics/active-probes.md -- a probe inside one network instance
// Related: instance_linux.go -- the Linux half with the same signature
// Related: socket.go -- OpenICMP, the caller

package probe

import (
	"syscall"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// instanceControl refuses a named network instance, with the refusal of
// vrfnet.Bind: an instance is a Linux VRF device, and a probe that ignored the
// name would leave from the default instance. For the default instance, the
// empty device, the Control binds nothing.
func instanceControl(device string) (func(network, address string, c syscall.RawConn) error, error) {
	if device != "" {
		return nil, vrfnet.Bind(-1, device)
	}
	return func(_, _ string, _ syscall.RawConn) error { return nil }, nil
}
