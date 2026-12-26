// Design: docs/architecture/bgp/interface-event-reactions.md -- a listener waits for an address in duplicate address detection

//go:build !linux

package network

import "net/netip"

// AddressInDetection answers no: Ze reads the state of duplicate address
// detection on Linux only, so elsewhere an address the kernel cannot bind is
// refused.
func AddressInDetection(addr netip.Addr) (bool, error) {
	return AddressInDetectionInInstance("", addr)
}

// AddressInDetectionInInstance answers no on non-Linux hosts where neither
// Linux DAD flags nor named network instances exist.
func AddressInDetectionInInstance(string, netip.Addr) (bool, error) { return false, nil }
