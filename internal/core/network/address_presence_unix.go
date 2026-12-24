// Design: docs/architecture/bgp/interface-event-reactions.md -- whether the kernel lets Ze use a local address
// Overview: address_presence.go -- ProbeLocalAddress, which reads the answer

//go:build unix

package network

import (
	"fmt"
	"net/netip"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// bindLocalAddress binds a TCP socket to addr and port 0, and closes it on every
// path. It never listens and sends nothing. zone is the index of the interface
// that the zone of addr names, 0 for none. device is the device of a named
// network instance, empty for the default one. The steps and their order are
// those of RealDialer, so the kernel answers what it would answer to the dial.
func bindLocalAddress(addr netip.Addr, zone uint32, device string) error {
	var family int
	var local unix.Sockaddr
	if addr.Is4() {
		family, local = unix.AF_INET, &unix.SockaddrInet4{Addr: addr.As4()}
	} else {
		family, local = unix.AF_INET6, &unix.SockaddrInet6{Addr: addr.As16(), ZoneId: zone}
	}
	// Not every system has SOCK_CLOEXEC, so the lock keeps a fork away until the
	// flag is set.
	syscall.ForkLock.RLock()
	fd, err := unix.Socket(family, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return fmt.Errorf("open a socket to ask the kernel about the address %s: %w", addr, err)
	}
	defer unix.Close(fd) //nolint:errcheck // the socket carried nothing, and the answer of the bind stands
	if device != "" {
		if err := vrfnet.Bind(fd, device); err != nil {
			return err
		}
	}
	if err := unix.Bind(fd, local); err != nil {
		return fmt.Errorf("bind a socket to the address %s: %w", addr, err)
	}
	return nil
}
