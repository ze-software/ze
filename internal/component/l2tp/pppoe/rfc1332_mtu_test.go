// Design: docs/architecture/l2tp/bng-5-pppoe.md -- the MTU of an admitted subscriber's PPP interface
// Related: server.go -- handlePADR, which builds the StartSession with the limit of the server
// Related: current_core_fixture_test.go -- the PPP channel and the peer's side of it
// Related: ../rfc1332_mtu_integration_linux_test.go -- the packets Linux sends at a given MTU
//
// VALIDATES: the MTU the PPPoE server asks for, from the PADR to the end of
// IPCP, when the subscriber states no MRU.
// PREVENTS: an RFC 1332 Section 2.1 claim for this server that rests on a
// StartSession written by a test, which would supply the limit under test.

package pppoe

import (
	"context"
	"log/slog"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
)

// TestRFC1332ServerAsksForNoMoreThanPPPoEAllows admits a subscriber whose LCP
// Configure-Request holds no MRU option. That means 1500 octets, which a PPPoE
// session cannot carry.
//
// RFC 2516 Section 7: "the PPP MTU MUST NOT be greater than 1492."
//
// RFC requirement: RFC1332-2.1-3 negative -- for a subscriber that handlePADR admits and whose LCP Configure-Request holds no MRU option, the one MTU the PPPoE server asks for is 1492, not the 1500 an absent option means. This test sends no packet: TestRFC1332NothingAboveNegotiatedMRUIsSent reads packets, on an L2TP session
func TestRFC1332ServerAsksForNoMoreThanPPPoEAllows(t *testing.T) {
	old := fixtureOpened(t, "ppp7")
	wire := &fixtureCurrentWire{old: old, input: make(chan []byte, 32), output: make(chan []byte, 32), done: make(chan struct{})}
	owner := &mtuRecorder{fixtureCurrentWire: wire, mtus: make(chan int, 4)}
	driver := ppp.NewProductionDriver(slog.Default())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	lcp, err := ppp.NewLCPConfig(3*time.Second, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}

	var sent [][]byte
	server := newRecordingServer(&sent, nil, 8)
	server.lcpConfig = lcp
	server.pppDriver = driver
	server.openSession = func(context.Context, dataplane.Request) (dataplane.OpenedSession, error) {
		return dataplane.NewOpenedSession(wire, owner, fixtureCurrentTransport{old})
	}
	server.handlePADR(padrFrom(server, [EthALen]byte{0x02, 0, 0, 0, 0, 0x07}, "", nil, nil))

	openWithoutMRU(t, &fixtureCurrentPPP{driver: driver, wire: wire, method: ppp.AuthMethodNone, packets: make(map[uint16][]ppp.LCPPacket)})
	var asked []int
	for len(owner.mtus) > 0 {
		asked = append(asked, <-owner.mtus)
	}
	if !slices.Equal(asked, []int{1492}) {
		t.Fatalf("the server asked for MTU %v, want 1492 once", asked)
	}
}

// mtuRecorder is fixtureCurrentWire as a data-plane owner that keeps each MTU
// the driver asks for.
type mtuRecorder struct {
	*fixtureCurrentWire
	mtus chan int
}

func (owner *mtuRecorder) SetMTU(mtu int) error {
	owner.mtus <- mtu
	return nil
}

// openWithoutMRU plays the subscriber until the session is up, which the driver
// reports after it asked for the MTU. The subscriber's LCP Configure-Request
// holds no option at all. The server asks for no authentication, and the
// address pool has IPv4 alone.
func openWithoutMRU(t *testing.T, peer *fixtureCurrentPPP) {
	t.Helper()
	request := peer.read(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
	peer.send(t, ppp.ProtoLCP, ppp.LCPConfigureAck, request.Identifier, request.Data)
	peer.send(t, ppp.ProtoLCP, ppp.LCPConfigureRequest, 0x21, nil)
	if ack := peer.read(t, ppp.ProtoLCP, ppp.LCPConfigureAck); len(ack.Data) != 0 {
		t.Fatalf("the server acknowledged the options %x, want none", ack.Data)
	}
	opened, ok := peer.next(t).(ppp.EventLCPUp)
	if !ok {
		t.Fatal("the driver did not report LCP up")
	}
	peer.control = opened.Control
	peer.authenticate(t, &fixtureCurrentAuthConfig{})

	address := netip.AddrFrom4([4]byte{192, 0, 2, 2})
	for range 2 { // one request for each address family
		select {
		case event := <-peer.driver.IPEventsOut():
			wanted, ok := event.(ppp.EventIPRequest)
			if !ok {
				t.Fatalf("the driver sent %T, want an address request", event)
			}
			answer := ppp.IPResponseArgs{Family: wanted.Family}
			if wanted.Family == ppp.AddressFamilyIPv4 {
				answer.Accept = true
				answer.Local = netip.AddrFrom4([4]byte{192, 0, 2, 1})
				answer.Peer = address
			}
			if err := peer.driver.IPResponse(wanted, answer); err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the driver asked for no address")
		}
	}
	request = peer.read(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
	peer.send(t, ppp.ProtoIPCP, ppp.LCPConfigureAck, request.Identifier, request.Data)
	peer.send(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest, 0x22, append([]byte{ppp.IPCPOptIPAddress, 6}, address.AsSlice()...))

	for range 8 {
		event := peer.next(t)
		if assigned, ok := event.(ppp.EventSessionIPAssigned); ok {
			assigned.Acknowledge()
			continue
		}
		if down, ok := event.(ppp.EventSessionDown); ok {
			t.Fatalf("the PPP session ended: %s", down.Reason)
		}
		if _, ok := event.(ppp.EventSessionUp); ok {
			return
		}
	}
	t.Fatal("the PPP session did not come up")
}
