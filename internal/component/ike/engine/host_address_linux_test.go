// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the local address of an IKE SA

package engine

import (
	"net"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20 -- the three readers of the IKE engine take
// no address of a member of a named instance as held: the source of a MOBIKE session, the
// source of a session the routing table chose, and the local prefix of a bypass. The
// address of an interface with no master is held, and so is that in a VRF device Ze did
// not make.
// PREVENTS: a session that stays on an address which moved to `red`, and a bypass
// accepted for traffic that Ze forwards.
//
// MUTATION: call net.InterfaceAddrs in mobikeRouteSource, in hostHoldsAddrFn or in
// readHeldAddresses. Each reddens the line that names it.
func TestHostAddressReadersLeaveOutMembers(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	vrftest.AddHostAddresses(t, vrfnet.OwnedAliasPrefix+"test")
	held, err := readHeldAddresses()
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string]bool{
		vrftest.MemberAddress: false, vrftest.OutsideAddress: true, vrftest.HandMadeAddress: true,
	} {
		if got := held[netip.MustParseAddr(address)]; got != want {
			t.Errorf("readHeldAddresses: %s is held: %v, want %v", address, got, want)
		}
		if got, err := hostHoldsAddrFn(net.ParseIP(address)); err != nil || got != want {
			t.Errorf("hostHoldsAddrFn: %s is held: %v, error %v, want %v", address, got, err, want)
		}

		// No route leads to this peer, so a session that cannot keep its address gets an
		// error from the routing table and never reaches the transport.
		local := &net.UDPAddr{IP: net.ParseIP(address), Port: 500}
		sa := &SA{peerEndpoint: &net.UDPAddr{IP: net.IPv4(100, 64, 0, 9), Port: 500}}
		sa.mobike.local = local
		source, err := mobikeRouteSource(sa, nil)
		if kept := err == nil && source == local; kept != want {
			t.Errorf("mobikeRouteSource: %s is kept: %v (source %v, error %v), want %v", address, kept, source, err, want)
		}
	}
}
