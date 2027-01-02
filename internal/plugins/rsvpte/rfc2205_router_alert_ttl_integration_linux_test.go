//go:build linux

// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- which received IP TTL ends a message in transit
// Related: rfc792_transit_ttl_test.go -- every relayed message type, without a kernel
// Related: rfc2205_transport_integration_linux_test.go -- the two-namespace lab this uses
package rsvpte

import (
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/userns"
)

// relayCounter counts the messages an engine gives the raw transport to relay.
type relayCounter struct {
	Transport
	relayed int
}

func (r *relayCounter) SendPath(route PathRoute, msg []byte) error {
	r.relayed++
	return r.Transport.SendPath(route, msg)
}

// VALIDATES: Linux hands the plugin a Router Alert PATH for another node whose IP TTL is
// one, where it would discard an ordinary datagram, and the engine relays nothing for it.
// The same PATH with IP TTL two is relayed through the raw socket.
// PREVENTS: a check that trusts the kernel to have judged the TTL.
//
// RFC requirement: RFC2205-3-40 positive -- a diverted PATH that arrives with IP TTL 1, then one with IP TTL 2, reaches the receiver with that TTL, although the Send_TTL inside both messages is 64.
func TestIntegrationRSVPRouterAlertExpiredTTL(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	lab := newRSVPWireLab(t)
	raw, ok := lab.sender.(*rawTransport)
	if !ok {
		t.Fatalf("lab sender is %T", lab.sender)
	}
	relay := &relayCounter{Transport: lab.receiver}
	cfg := rsvpteConfig{RouterID: lab.links[0].peerAddr, RefreshPeriod: DefaultRefreshPeriod}
	transit := newEngine(relay, newLSPTable(), newAdmissionController(), &fakeFIB{}, cfg, slogutil.DiscardLogger())

	// The Send_TTL stays 64: SendPath would copy it into the IP header, so the
	// datagram is written here with an IP TTL of its own.
	payload := buildPath(rsvpWirePSB(), lab.links[0].routerAddr, defaultIPTTL)
	source, destination := rsvpWireSource.As4(), rsvpWireEndpoint.As4()
	for _, tc := range []struct {
		ttl     uint8
		relayed int
	}{{1, 0}, {2, 1}} {
		datagram := make([]byte, 24, 24+len(payload))
		datagram[0], datagram[8], datagram[9] = 0x46, tc.ttl, rsvpProtocol
		copy(datagram[12:16], source[:])
		copy(datagram[16:20], destination[:])
		datagram[20], datagram[21] = 0x94, 4 // Router Alert, RFC 2113 Section 2.1
		datagram = append(datagram, payload...)
		if err := unix.Sendto(raw.pathFD, datagram, 0, &unix.SockaddrInet4{Addr: lab.links[0].peerAddr.As4()}); err != nil {
			t.Fatal(err)
		}
		packet := rsvpWireReceive(t, lab.receiver, payload)
		if packet.TTL != tc.ttl {
			t.Fatalf("Linux handed over IP TTL %d, want %d", packet.TTL, tc.ttl)
		}
		if packet.Dst != rsvpWireEndpoint {
			t.Fatalf("Linux handed over destination %s, want %s", packet.Dst, rsvpWireEndpoint)
		}
		relay.relayed = 0
		transit.handlePacket(packet)
		if relay.relayed != tc.relayed {
			t.Fatalf("a PATH received with IP TTL %d was relayed %d times, want %d", tc.ttl, relay.relayed, tc.relayed)
		}
	}
}
