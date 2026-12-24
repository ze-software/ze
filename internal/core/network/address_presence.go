// Design: docs/architecture/bgp/interface-event-reactions.md -- whether the kernel lets Ze use a local address
// Detail: address_presence_unix.go -- the bind that asks the kernel
// Detail: address_presence_other.go -- a system that Ze cannot ask

package network

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"syscall"
)

// AddressPresence is what the kernel says about one local address.
type AddressPresence uint8

const (
	// AddressPresenceUnknown is the zero value: the question got no answer about
	// the address, and the error beside it says why. A caller MUST NOT read it as
	// AddressAbsent.
	AddressPresenceUnknown AddressPresence = iota
	// AddressPresent: the kernel lets a socket use the address.
	AddressPresent
	// AddressAbsent: the kernel refuses the address, or its zone names no
	// interface of this host. An IPv6 address in duplicate address detection is
	// refused too.
	AddressAbsent
)

// errNoAddress is the answer for the zero netip.Addr.
var errNoAddress = errors.New("ask the kernel about a local address: no address given")

// ProbeLocalAddress asks the kernel whether a socket of one network instance can
// use addr, by binding a TCP socket to it. device is the device of a named
// instance, and empty for the default one. The zone of addr is the name or the
// index of an interface. The error is not nil exactly when the answer is
// AddressPresenceUnknown: a missing device, no free descriptor, or a system
// that Ze cannot ask.
//
// The answer is the kernel's and not that of the address table, so an address
// that only a route or ip_nonlocal_bind allows is present. It holds for the
// moment of the call. Safe for concurrent use. The call makes system calls, so
// it belongs at a session or configuration boundary, never on a per-message path.
func ProbeLocalAddress(addr netip.Addr, device string) (AddressPresence, error) {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return AddressPresenceUnknown, errNoAddress
	}
	var zone uint32
	if name := addr.Zone(); name != "" {
		index, held, err := zoneInterface(name)
		if err != nil {
			return AddressPresenceUnknown, err
		}
		// refuse-by-default: guards bindLocalAddress -- an address on an interface this host does not have is absent
		if !held {
			return AddressAbsent, nil
		}
		zone = index
	}
	err := bindLocalAddress(addr, zone, device)
	if err == nil {
		return AddressPresent, nil
	}
	if errors.Is(err, syscall.EADDRNOTAVAIL) {
		return AddressAbsent, nil
	}
	return AddressPresenceUnknown, err
}

// zoneInterface answers the index of the interface that zone names, by name
// first and then by index. held is false when this host has no such interface.
// It reads the whole list, because a lookup by name does not tell a missing
// interface from a list that could not be read.
func zoneInterface(zone string) (index uint32, held bool, err error) {
	links, err := net.Interfaces()
	if err != nil {
		return 0, false, fmt.Errorf("find the interface %q of a local address: %w", zone, err)
	}
	for i := range links {
		if links[i].Name == zone {
			return uint32(links[i].Index), true, nil //nolint:gosec // an interface index is never negative
		}
	}
	for i := range links {
		if strconv.Itoa(links[i].Index) == zone {
			return uint32(links[i].Index), true, nil //nolint:gosec // an interface index is never negative
		}
	}
	return 0, false, nil
}
