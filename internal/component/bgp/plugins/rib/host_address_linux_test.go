// Design: docs/architecture/plugin/rib-storage-design.md -- the NEXT_HOP of an aggregate

package rib

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- the addresses an aggregate takes its
// NEXT_HOP from hold none of a member of a named instance. The address of an interface
// with no master counts, and so does that in a VRF device Ze did not make.
// PREVENTS: an aggregate announced with a NEXT_HOP the peers of the default instance
// cannot reach.
//
// MUTATION: call net.InterfaceAddrs in systemLocalInterfaceAddrs.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	vrftest.AddHostAddresses(t, vrfnet.OwnedAliasPrefix+"test")
	addresses, err := systemLocalInterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string]bool{
		vrftest.MemberAddress: false, vrftest.OutsideAddress: true, vrftest.HandMadeAddress: true,
	} {
		if got := slices.Contains(addresses, netip.MustParseAddr(address)); got != want {
			t.Errorf("%s is a local address: %v, want %v (all: %v)", address, got, want, addresses)
		}
	}
}
