// Design: docs/architecture/provisioning/dhcp-server.md -- a client that never answers holds no address
// Related: pool.go -- the offers and declined addresses these tests let expire

package dhcpserver

import (
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/test/sim"
)

// starvablePool answers a server with three addresses on a fake clock.
func starvablePool(t *testing.T) (*dhcpHandler, *sim.FakeClock) {
	t.Helper()
	sub := subnetConfig{
		Prefix:        netip.MustParsePrefix("192.168.1.0/24"),
		Ranges:        []addressRange{{Name: "pool", Start: netip.MustParseAddr("192.168.1.100"), Stop: netip.MustParseAddr("192.168.1.102")}},
		LeaseTimeSec:  3600,
		DefaultRouter: netip.MustParseAddr("192.168.1.1"),
		// With no resolver to hand out the lease is shortLeaseSec.
		DNSServers: []netip.Addr{netip.MustParseAddr("192.0.2.53")},
	}
	clk := newTestLeaseClock()
	p := newPool(sub.Ranges, sub.StaticMappings, clk)
	h := newDHCPHandlerWithTables(sub, pxeConfig{}, p, newLeaseTable(p, clk))
	t.Cleanup(h.leases.stop)
	return h, clk
}

func testMAC(last byte) net.HardwareAddr {
	return net.HardwareAddr{0x02, 0, 0, 0, 1, last}
}

// offered answers the address the server offers mac, and false for silence.
func offered(h *dhcpHandler, mac net.HardwareAddr) (netip.Addr, bool) {
	offer := h.handle(buildDiscover(mac, 1))
	if offer == nil {
		return netip.Addr{}, false
	}
	return netip.AddrFrom4([4]byte(offer[16:20])), true
}

// bound takes mac through the whole exchange and answers its address.
func bound(t *testing.T, h *dhcpHandler, mac net.HardwareAddr) netip.Addr {
	t.Helper()
	addr, ok := offered(h, mac)
	if !ok {
		t.Fatalf("no OFFER for %s", mac)
	}
	ack := h.handle(buildRequest(mac, 1, addr, serverAddr(h)))
	if getResponseMsgType(ack) != msgAck {
		t.Fatalf("no ACK for %s", mac)
	}
	return addr
}

func buildDecline(mac net.HardwareAddr, addr netip.Addr) []byte {
	pkt := make([]byte, 300)
	pkt[0] = opRequest
	pkt[1] = htypeEthernet
	pkt[2] = hlenEthernet
	copy(pkt[28:34], mac)
	binary.BigEndian.PutUint32(pkt[236:240], magicCookie)
	copy(pkt[240:], []byte{optMessageType, 1, msgDecline, optRequestedIP, 4})
	ip := addr.As4()
	copy(pkt[245:], ip[:])
	pkt[249] = optEnd
	return pkt
}

// VALIDATES: RFC 2131 Section 3.1: "The server SHOULD mark an address offered to
// a client in a DHCPOFFER message as available if the server receives no
// DHCPREQUEST message from that client."
// PREVENTS: clients that ask and never answer, one packet each, taking every
// address until the daemon restarts.
func TestUnansweredOffersGiveTheirAddressesBack(t *testing.T) {
	h, clk := starvablePool(t)
	for last := range byte(3) {
		if _, ok := offered(h, testMAC(last)); !ok {
			t.Fatalf("no OFFER for client %d", last)
		}
	}
	if addr, ok := offered(h, testMAC(9)); ok {
		t.Fatalf("%s was offered to two clients at once", addr)
	}

	clk.Add(offerHold)
	if _, ok := offered(h, testMAC(9)); !ok {
		t.Fatal("no address came back from three offers that no client answered")
	}
}

// VALIDATES: a client that bound its address keeps it past the life of an offer,
// and a client that asks again keeps the address it was offered.
// PREVENTS: the expiry of an offer taking an address away from a valid client.
func TestAnOfferExpiresOnlyForASilentClient(t *testing.T) {
	h, clk := starvablePool(t)
	kept := bound(t, h, testMAC(1))
	waiting, ok := offered(h, testMAC(2))
	if !ok {
		t.Fatal("no OFFER")
	}

	clk.Add(offerHold - time.Second)
	if again, _ := offered(h, testMAC(2)); again != waiting {
		t.Fatalf("the repeated DISCOVER was offered %s, want %s", again, waiting)
	}
	clk.Add(offerHold - time.Second)

	others := map[netip.Addr]bool{}
	for last := byte(3); last < 10; last++ {
		if addr, ok := offered(h, testMAC(last)); ok {
			others[addr] = true
		}
	}
	if others[kept] {
		t.Errorf("%s is bound, and was offered to another client", kept)
	}
	if others[waiting] {
		t.Errorf("%s was offered again %s ago, and was offered to another client", waiting, offerHold-time.Second)
	}
	ack := h.handle(buildRequest(testMAC(2), 1, waiting, serverAddr(h)))
	if getResponseMsgType(ack) != msgAck {
		t.Error("the client that asked twice could not take its address")
	}
}

// VALIDATES: a REQUEST that arrives after its offer expired is still granted
// while the address is free.
func TestALateRequestTakesAFreeAddress(t *testing.T) {
	h, clk := starvablePool(t)
	addr, ok := offered(h, testMAC(1))
	if !ok {
		t.Fatal("no OFFER")
	}
	clk.Add(2 * offerHold)
	ack := h.handle(buildRequest(testMAC(1), 1, addr, serverAddr(h)))
	if getResponseMsgType(ack) != msgAck {
		t.Fatal("a late REQUEST for a free address was refused")
	}
}

// VALIDATES: a DECLINE counts only from the client the address was given to.
// PREVENTS: one packet for each address taking the pool away from everybody.
func TestDeclineOfAnotherClientsAddressIsIgnored(t *testing.T) {
	h, _ := starvablePool(t)
	for last := byte(100); last < 103; last++ {
		h.handle(buildDecline(testMAC(9), netip.AddrFrom4([4]byte{192, 168, 1, last})))
	}
	for last := range byte(3) {
		if _, ok := offered(h, testMAC(last)); !ok {
			t.Fatalf("client %d finds no address after a stranger declined them all", last)
		}
	}
}

// VALIDATES: RFC 2131 Section 4.3.3: "The server MUST mark the network address
// as not available", for the client that was given it too, and the address is
// offered again after declineHold.
// PREVENTS: a client that declines and asks again getting the same address, and
// one that repeats the whole exchange emptying the pool for good.
func TestADeclinedAddressComesBackLater(t *testing.T) {
	h, clk := starvablePool(t)
	declined := make(map[netip.Addr]bool)
	for last := range byte(3) {
		addr := bound(t, h, testMAC(last))
		if declined[addr] {
			t.Fatalf("declined address %s was given out again", addr)
		}
		h.handle(buildDecline(testMAC(last), addr))
		declined[addr] = true
	}
	if addr, ok := offered(h, testMAC(0)); ok {
		t.Fatalf("declined address %s was offered", addr)
	}

	clk.Add(declineHold)
	if _, ok := offered(h, testMAC(0)); !ok {
		t.Fatal("no declined address came back")
	}
}

// VALIDATES: a client that is offered one address and takes another holds one.
// PREVENTS: each change of mind, from one MAC, costing the pool an address.
func TestAClientThatTakesAnotherAddressHoldsOne(t *testing.T) {
	h, _ := starvablePool(t)
	first, ok := offered(h, testMAC(1))
	if !ok {
		t.Fatal("no OFFER")
	}
	other := first.Next()
	ack := h.handle(buildRequest(testMAC(1), 1, other, serverAddr(h)))
	if getResponseMsgType(ack) != msgAck {
		t.Fatalf("the REQUEST for the free address %s was refused", other)
	}
	if _, allocated, _ := h.pool.stats(); allocated != 1 {
		t.Fatalf("one client holds %d addresses", allocated)
	}
}
