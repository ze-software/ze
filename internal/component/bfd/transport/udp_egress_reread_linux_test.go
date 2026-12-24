//go:build linux

// Design: docs/architecture/bfd.md -- a loop follows the device its sockets are bound to
// Related: udp_egress_reread_test.go -- newRereadFixture

package transport

import (
	"net/netip"
	"testing"
)

// VALIDATES: a socket bound to no device pins a packet to the index of its interface. The
// interface was made again, so the kernel refuses the old index, and the next packet has the new one.
// PREVENTS: 30 seconds of refused packets after an interface of an unbound loop is made again.
// MUTATION: drop the forgetEgress call after WriteMsgUDP in Send.
func TestRefusedIndexIsReadAgain(t *testing.T) {
	u, clk, stale, out := newRereadFixture(t)
	stale.index = 1 << 30 // an index that no interface has
	stale.subnets = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	clk.advance(egressRereadMin)
	if err := u.Send(out); err == nil {
		t.Fatal("setup: the kernel sent a packet on an interface that does not exist")
	}
	if err := u.Send(out); err != nil {
		t.Errorf("Send after the refused index: %v", err)
	}
}
