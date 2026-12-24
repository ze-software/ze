// Design: docs/architecture/bfd.md -- a loop follows the device its sockets are bound to
// Related: udp.go -- Send, forgetEgress and egressLinkOf under test

package transport

import (
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
)

// newRereadFixture is a started transport on the loopback interface of the host, with a cached
// answer that says the interface has no address, read now.
func newRereadFixture(t *testing.T) (u *UDP, clk *steppedClock, stale *egressLink, out Outbound) {
	t.Helper()
	loopback := hostLoopback(t)
	device, err := net.InterfaceByName(loopback)
	if err != nil {
		t.Fatalf("InterfaceByName: %v", err)
	}
	// Send writes to the port it binds, so that port is a real one that is free.
	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	bind, err := netip.ParseAddrPort(probe.LocalAddr().String())
	if err != nil {
		t.Fatalf("ParseAddrPort: %v", err)
	}
	if err := probe.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	clk = &steppedClock{t: time.Date(2026, time.December, 24, 0, 0, 0, 0, time.UTC)}
	stale = &egressLink{index: device.Index, loopback: true, at: clk.Now()}
	u = &UDP{Bind: bind, Mode: api.SingleHop, Clock: clk, egressPins: map[string]*egressLink{loopback: stale}}
	if err := u.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { u.Stop() }) //nolint:errcheck // Test cleanup; the transport is discarded.
	return u, clk, stale, Outbound{
		To: netip.MustParseAddr("127.0.0.1"), Interface: loopback, Mode: api.SingleHop, Bytes: make([]byte, 24),
	}
}

// VALIDATES: spec-vrf-4d AC-19: the sockets are opened before the new interface has its address.
// The first packet is refused. The interface gets its address, and the next packet of a session
// that is Down, 750 ms later at the soonest, leaves.
// PREVENTS: a session that stays down for 30 seconds after its interface is back, with a warning
// about packets that cannot be sent.
// MUTATION: drop the forgetEgress call of Send, or make egressRereadMin longer than 750 ms.
func TestAddressAfterARefusedSendIsSeen(t *testing.T) {
	u, clk, _, out := newRereadFixture(t)
	if err := u.Send(out); !errors.Is(err, errUDPOffSubnet) {
		t.Fatalf("Send with no address = %v, want errUDPOffSubnet", err)
	}
	clk.advance(750 * time.Millisecond)
	if err := u.Send(out); err != nil {
		t.Errorf("Send after the interface got its address: %v", err)
	}
}

// VALIDATES: a packet that stays refused costs one read of the interface in egressRereadMin, however
// many packets are refused meanwhile.
// PREVENTS: a peer that makes Ze read the interfaces of the host once for each packet it sends.
// MUTATION: drop the age guard of forgetEgress.
func TestRefusedSendsShareOneRead(t *testing.T) {
	u, clk, stale, out := newRereadFixture(t)
	out.To = netip.MustParseAddr("192.0.2.77")
	refuse := func() *egressLink {
		t.Helper()
		if err := u.Send(out); !errors.Is(err, errUDPOffSubnet) {
			t.Fatalf("Send to 192.0.2.77 on %s = %v, want errUDPOffSubnet", out.Interface, err)
		}
		return u.egressPins[out.Interface]
	}

	clk.advance(egressRereadMin - time.Millisecond)
	if refuse() != stale {
		t.Fatal("the interface was read again before egressRereadMin")
	}
	clk.advance(time.Millisecond)
	read := refuse()
	if read == stale {
		t.Fatal("the interface was not read again after egressRereadMin")
	}
	for range 10 {
		if refuse() != read {
			t.Fatal("a refused packet read the interface again at once")
		}
	}
}
