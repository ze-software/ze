// Design: docs/architecture/bgp/interface-event-reactions.md -- whether the kernel lets Ze use a local address
// Overview: address_presence.go -- ProbeLocalAddress, which reads the answer

//go:build !unix

package network

import (
	"errors"
	"fmt"
	"net/netip"
)

// bindLocalAddress refuses: Ze has no such bind for this system. ProbeLocalAddress
// then answers AddressPresenceUnknown, and never that the address is absent.
func bindLocalAddress(addr netip.Addr, _ uint32, _ string) error {
	return fmt.Errorf("ask the kernel about the address %s: %w", addr, errors.ErrUnsupported)
}
