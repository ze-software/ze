// Design: docs/architecture/ldp/mpls-ldp.md -- the directly connected next hop

package ldp

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- LDP takes no subnet of a member of a
// named instance as connected. The subnet of an interface with no master counts, and so
// does that of an interface in a VRF device Ze did not make.
// PREVENTS: a label programmed with a next hop that only `red` reaches.
//
// MUTATION: call net.InterfaceAddrs in allConnectedPrefixes.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	vrftest.AddHostAddresses(t, vrfnet.OwnedAliasPrefix+"test")
	connected := allConnectedPrefixes()
	for address, want := range map[string]bool{
		vrftest.MemberAddress: false, vrftest.OutsideAddress: true, vrftest.HandMadeAddress: true,
	} {
		subnet := netip.PrefixFrom(netip.MustParseAddr(address), 24).Masked()
		if got := slices.Contains(connected, subnet); got != want {
			t.Errorf("%s is connected: %v, want %v (all: %v)", subnet, got, want, connected)
		}
	}
}
