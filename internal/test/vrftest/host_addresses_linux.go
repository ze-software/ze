// Design: docs/architecture/iface/management.md -- which addresses belong to the default network instance

package vrftest

import "testing"

// The addresses AddHostAddresses makes, one on each kind of interface.
const (
	// MemberAddress is on a member of a named instance: no feature of the default
	// instance may take it for an address of its own.
	MemberAddress = "192.0.2.1"
	// OutsideAddress is on an interface with no master.
	OutsideAddress = "198.51.100.1"
	// HandMadeAddress is on an interface of a VRF device that carries no mark. That
	// device is no instance, so the address counts as one of the default instance.
	HandMadeAddress = "203.0.113.1"
)

// AddHostAddresses makes the three interfaces whose addresses the constants above name,
// each with a /24. The alias marks the device of the named instance: the caller passes
// vrfnet.OwnedAliasPrefix and a word, because the tests of vrfnet import this package. A
// kernel without the VRF driver skips the test.
func AddHostAddresses(t *testing.T, alias string) {
	t.Helper()
	AddDummy(t, "member", AddDevice(t, "red", 1000, alias), MemberAddress+"/24")
	AddDummy(t, "handmember", AddDevice(t, "hand", 900, ""), HandMadeAddress+"/24")
	AddDummy(t, "outside", nil, OutsideAddress+"/24")
}
