//go:build !linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the receive requirement on the OSPFv3 socket
// Related: socket_require_linux.go -- the platform that sets it

package dataplane

import (
	"errors"
	"syscall"
)

// RequireSocketIPsec refuses: only the Linux kernel has a per-socket IPsec policy, and
// a socket reported as protected without one would receive unprotected packets.
func RequireSocketIPsec(syscall.RawConn, SocketIPsec) error {
	return errors.New("dataplane: requiring IPsec on a socket needs Linux")
}
