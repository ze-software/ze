// Design: docs/architecture/l2tp/bng-5-pppoe.md -- the Protocol field on a VPP PPP session
// Related: socket.go -- controlSocket.Read, which reads the Protocol field before the PPP session does.
// Related: ipv6_wire.go -- writeIPv6Control, which writes it.
// Related: ipv6_carrier_test.go -- the fixture, and the other tests of both.
// RFC 1661 Section 2 -- see standards/rfc/short/rfc1661.md.
package vpp

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// TestRFC1661VPPReaderTakesNoNonCompliantIPv6Protocol gives the reader of a VPP
// session a valid Router Solicitation under a Protocol that differs from 0x0057
// by one parity bit, then the same packet under 0x0057, then an LCP packet.
//
// controlSocket.Read consumes an IPv6 packet and returns every other frame to
// the PPP session, which decides what an unrecognized Protocol is owed. Read
// fills the queue of the router advertisement worker before it returns, so the
// length of the queue after a Read is final. The solicitation under 0x0057 is
// the fence: it shows that the carrier was open and the packet was one that the
// reader queues.
//
// RFC 1661 Section 2: "Frames received which don't comply with these rules MUST
// be treated as having an unrecognized Protocol."
//
// VALIDATES: RFC 1661 Section 2, both parity rules, on what controlSocket.Read
// compares.
// PREVENTS: a reader that ignores a parity bit, and so answers a solicitation
// under 0x0056 or 0x0157 as IPv6 while the PPP session never sees the frame.
//
// RFC requirement: RFC1661-2-1 negative -- on a VPP PPPoE session with an open
// IPv6 carrier, controlSocket.Read returns a valid Router Solicitation received
// under Protocol 0x0056 or 0x0157 to its caller unchanged, and neither queues it
// for the router advertisement worker nor counts it as an IPv6 discard. The same
// packet under 0x0057 is queued and is not returned.
func TestRFC1661VPPReaderTakesNoNonCompliantIPv6Protocol(t *testing.T) {
	for _, test := range []struct {
		name     string
		protocol [ppp.ProtoFieldLen]byte
	}{
		{"low-octet-even", [ppp.ProtoFieldLen]byte{0x00, 0x56}},
		{"high-octet-odd", [ppp.ProtoFieldLen]byte{0x01, 0x57}},
	} {
		t.Run(test.name, func(t *testing.T) {
			socket, carrier, endpoint := ipv6Fixture(t)
			solicitation := ipv6Vector(t, ipv6RSVector)
			illegal := bytes.Clone(solicitation)
			copy(illegal, test.protocol[:])
			lcp := []byte{0xc0, 0x21, 9, 1, 0, 4}
			endpoint.frames = [][]byte{illegal, solicitation, lcp}

			var frame [ppp.MaxFrameBufLen]byte
			n, err := socket.Read(frame[:])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(frame[:n], illegal) {
				t.Fatalf("Read returned % x, want the solicitation under Protocol % x", frame[:n], test.protocol)
			}
			if got := len(carrier.rs); got != 0 {
				t.Fatalf("a solicitation under Protocol % x left %d queued, want 0", test.protocol, got)
			}
			if got := socket.ipv6DiscardCount(); got != 0 {
				t.Fatalf("a solicitation under Protocol % x counted %d IPv6 discards, want 0", test.protocol, got)
			}

			n, err = socket.Read(frame[:])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(frame[:n], lcp) {
				t.Fatalf("after the solicitation under Protocol 00 57 Read returned % x, want the LCP packet", frame[:n])
			}
			if got := len(carrier.rs); got != 1 {
				t.Fatalf("the solicitation under Protocol 00 57 left %d queued, want 1", got)
			}
		})
	}
}

// The response vector independently fixes UDP ports, source, target, length
// and the pseudoheader checksum, including the padded final odd octet.
//
// RFC requirement: RFC1661-2-1 positive -- the DHCPv6 reply that
// ipv6Carrier.WriteDHCPv6 writes to the control socket of a VPP PPPoE session
// starts with the octets 0x00 0x57, a Protocol value whose least significant
// octet is odd and whose most significant octet is even.
func TestVPPIPv6CarrierWritesLiteralDHCPv6(t *testing.T) {
	_, carrier, endpoint := ipv6Fixture(t)
	payload := []byte{7, 0, 0, 1, 255}
	n, err := carrier.WriteDHCPv6(payload, netip.MustParseAddrPort("[fe80::2]:546"))
	if err != nil {
		t.Fatal(err)
	}
	if n != len(payload) {
		t.Fatalf("write count %d", n)
	}
	expected := ipv6Vector(t, "005760000000000d1101fe800000000000000000000000000001fe80000000000000000000000000000202230222000df88807000001ff")
	if !bytes.Equal(endpoint.writes[0], expected) {
		t.Fatalf("DHCPv6 %x, want %x", endpoint.writes[0], expected)
	}
	if _, err := carrier.WriteDHCPv6(payload, netip.MustParseAddrPort("[ff02::1]:546")); err == nil {
		t.Fatal("multicast reply target accepted")
	}
	if err := carrier.WriteRA(make([]byte, 16), 64); err == nil {
		t.Fatal("invalid RA accepted")
	}
}
