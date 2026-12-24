// Design: docs/architecture/bgp/interface-event-reactions.md -- whether the kernel lets Ze use a local address
// Related: address_presence.go -- ProbeLocalAddress
// Related: address_presence_linux_test.go -- the answers about addresses a test adds and removes

//go:build unix

package network

import (
	"net/netip"
	"os"
	"testing"
)

// VALIDATES: spec-bgp-local-address-lifecycle A-2 -- on the host the test runs on, an address
// that loopback holds is present and one that no interface holds is absent. A zone that names
// no interface is absent. No address at all is no answer, with an error.
// Method: 192.0.2.1 is an address for documentation (RFC 5737), so no host has it.
// PREVENTS: a probe that reads each refusal as an absent address, or none as one.
//
// MUTATION: in ProbeLocalAddress, drop the EADDRNOTAVAIL branch, and "absent" is unknown.
// Drop the held check, and on Linux "a zone with no interface" is unknown, because the kernel
// refuses a link-local address with no zone as invalid. Drop the IsValid check, and "no
// address" is present, because the socket is bound to every address.
func TestProbeLocalAddress(t *testing.T) {
	for _, tc := range []struct {
		name string
		addr netip.Addr
		want AddressPresence
	}{
		{"present", netip.MustParseAddr("127.0.0.1"), AddressPresent},
		{"present, IPv4 in IPv6", netip.MustParseAddr("::ffff:127.0.0.1"), AddressPresent},
		{"absent", netip.MustParseAddr("192.0.2.1"), AddressAbsent},
		{"a zone with no interface", netip.MustParseAddr("fe80::1%ze-none0"), AddressAbsent},
		{"no address", netip.Addr{}, AddressPresenceUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ProbeLocalAddress(tc.addr, "")
			if got != tc.want {
				t.Errorf("the answer is %d, want %d (error %v)", got, tc.want, err)
			}
			if (err != nil) != (tc.want == AddressPresenceUnknown) {
				t.Errorf("the error is %v with the answer %d", err, got)
			}
		})
	}
}

// VALIDATES: spec-bgp-local-address-lifecycle Phase 2 -- the probe closes its socket when the
// kernel takes the address, when it refuses it, and when the device cannot be bound.
// Method: the kernel gives a new descriptor the lowest free number, so the number of a file
// opened after many probes says whether they left descriptors behind.
// PREVENTS: a daemon that runs out of descriptors because a peer waits for its address.
//
// MUTATION: remove the deferred Close in bindLocalAddress.
func TestProbeLocalAddressClosesItsSocket(t *testing.T) {
	const probes = 200
	descriptor := func() uintptr {
		t.Helper()
		file, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer closeOrLog(t, file)
		return file.Fd()
	}
	for _, tc := range []struct {
		name, addr, device string
		want               AddressPresence
	}{
		{"present", "127.0.0.1", "", AddressPresent},
		{"absent", "192.0.2.1", "", AddressAbsent},
		{"no such device", "127.0.0.1", "ze-none0", AddressPresenceUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr := netip.MustParseAddr(tc.addr)
			before := descriptor()
			for range probes {
				if got, err := ProbeLocalAddress(addr, tc.device); got != tc.want {
					t.Fatalf("the answer is %d, want %d (error %v)", got, tc.want, err)
				}
			}
			// Another part of the test binary may hold a few descriptors more by now.
			if after := descriptor(); after >= before+probes/2 {
				t.Errorf("the next descriptor went from %d to %d in %d probes", before, after, probes)
			}
		})
	}
}
