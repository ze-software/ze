//go:build linux

// Design: docs/architecture/diagnostics/active-probes.md -- a probe inside one network instance
// Related: instance_other.go -- the refusal off Linux, with the same signature
// Related: socket.go -- OpenICMP, which binds the raw socket through instanceControl
// Related: socket_linux.go -- listenDatagramICMP, which binds the datagram socket
// Related: errqueue_linux.go -- KernelPathMTU, which binds the socket it asks with

package probe

import (
	"fmt"
	"syscall"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// bindInstance puts the socket fd in the network instance with this device,
// before the socket gets an address. An empty device is the default instance,
// and the socket is then bound to no device. A device the kernel does not have
// is an error that names it: the probe MUST NOT leave from the default
// instance in its place.
func bindInstance(fd int, device string) error {
	if device == "" {
		return nil
	}
	return vrfnet.Bind(fd, device)
}

// instanceControl is the net.ListenConfig and net.Dialer Control that binds a
// socket through bindInstance.
func instanceControl(device string) (func(network, address string, c syscall.RawConn) error, error) {
	return func(_, _ string, c syscall.RawConn) error {
		var bindErr error
		if err := c.Control(func(fd uintptr) { bindErr = bindInstance(int(fd), device) }); err != nil {
			return fmt.Errorf("rawconn Control: %w", err)
		}
		return bindErr
	}, nil
}
