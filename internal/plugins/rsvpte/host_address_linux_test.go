// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- the addresses of this node

package rsvpte

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- an address of a member of a named
// instance is not one of this node's own addresses. That of an interface with no master
// is, and so is that in a VRF device Ze did not make.
// PREVENTS: an RSVP message for a router behind the default instance that ends here,
// because an interface of `red` has the same address.
//
// MUTATION: put every link in the interfaces map of rawTransport.LocalAddresses.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	vrftest.AddHostAddresses(t, vrfnet.OwnedAliasPrefix+"test")
	routes, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		t.Fatal(err)
	}
	defer routes.Close()
	addresses, err := (&rawTransport{routes: routes}).LocalAddresses()
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string]bool{
		vrftest.MemberAddress: false, vrftest.OutsideAddress: true, vrftest.HandMadeAddress: true,
	} {
		got := slices.ContainsFunc(addresses, func(local InterfaceAddress) bool {
			return local.Address == netip.MustParseAddr(address)
		})
		if got != want {
			t.Errorf("%s is an address of this node: %v, want %v (all: %v)", address, got, want, addresses)
		}
	}
}
