// Design: docs/features/interfaces.md -- tunnel kinds
// Related: tunnel_packetlab_linux_test.go -- the router and the wires these tests drive
// Related: tunnel_linux.go -- buildSittun, which writes PMtuDisc and Ttl
//
// VALIDATES: RFC 4213 Section 3.2: a sit tunnel Ze installs has either the
// operator's static MTU, sent with the Don't Fragment bit clear, or an MTU that
// follows the IPv4 path MTU to the tunnel endpoint.
// PREVENTS: a tunnel that takes packets of up to 64 kilobytes and leaves them
// to IPv4 fragmentation.

//go:build linux

package ifacenetlink

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

// outerDontFragment answers the Don't Fragment bit of an IPv4 packet.
func outerDontFragment(outer []byte) bool { return outer[6]&0x40 != 0 }

// fragmentationNeeded sends the router the ICMP error an underlay router
// answers a too big outer packet with (RFC 1191 Section 4).
func (l *tunnelLab) fragmentationNeeded(t *testing.T, outer []byte, mtu uint16) {
	t.Helper()
	const unreachable, fragmentationNeeded = 3, 4
	message := make([]byte, icmpHeaderLen, icmpHeaderLen+len(outer))
	message[0], message[1] = unreachable, fragmentationNeeded
	binary.BigEndian.PutUint16(message[6:], mtu)
	message = append(message, outer[:min(len(outer), 548)]...)
	binary.BigEndian.PutUint16(message[2:], ^uint16(onesSum(0, message)))
	l.under.send(t, buildIPv4(labTransit4, labRouter4, protoICMPv4, false, message))
}

// RFC requirement: RFC4213-3.2-1 positive -- a sit tunnel Ze installs with path MTU discovery off and the operator's mtu 1400 encapsulates a 1400-octet IPv6 packet and answers a 1401-octet one with ICMPv6 Packet Too Big carrying MTU 1400, sending nothing: it uses the fixed static MTU.
// RFC requirement: RFC4213-3.2-2 positive -- the packet reported too big is 1401 octets long, far below 65535-20, and nothing is encapsulated for it.
// RFC requirement: RFC4213-3.2-3 positive -- the tunnel's limit is the static 1400 octets, not 64 kilobytes.
// RFC requirement: RFC4213-3.2.1-4 positive -- with that static MTU, path MTU discovery off and ttl 0, the encapsulating IPv4 header leaves with the Don't Fragment bit clear.
func TestRFC4213StaticTunnelMTU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		spec := sitSpec("tsit1", labRemote4)
		// The kernel sets Don't Fragment for a non-zero ttl whatever PMtuDisc
		// says, so the static MTU needs both values at 0.
		spec.NoPMTUDiscovery, spec.TTL = true, 0
		lab.create(t, spec, farPrefix6)
		if err := b.SetMTU("tsit1", 1400); err != nil {
			t.Fatalf("set the operator's mtu: %v", err)
		}

		fits := buildUDP(labHost6, labFar6, 4001, 1400)
		lab.inside.send(t, fits)
		outer := lab.under.receive(t, "the encapsulated 1400-octet packet", inSixInFour(fits))
		if outerDontFragment(outer) {
			t.Fatalf("static tunnel MTU: the outer header has Don't Fragment set: %x", outer[:ipv4HeaderLen])
		}

		over := buildUDP(labHost6, labFar6, 4002, 1401)
		lab.inside.send(t, over)
		lab.inside.receiveICMPError(t, over, icmp6TooBig, 0, 1400)
		lab.under.silent(t, "the encapsulated 1401-octet packet", inSixInFour(over))
	})
}

// RFC requirement: RFC4213-3.2-1 positive -- a sit tunnel Ze installs with its default values encapsulates a 1480-octet IPv6 packet over a 1500-octet underlay and reports a 1481-octet one too big with MTU 1480. Once an underlay router reports an IPv4 path MTU of 1400, it reports a 1480-octet packet too big with MTU 1380 and still encapsulates a 1380-octet one.
// RFC requirement: RFC4213-3.2-2 positive -- each ICMPv6 Packet Too Big comes at the IPv4 path MTU less 20 octets, 1480 and then 1380, never at 65535-20.
// RFC requirement: RFC4213-3.2-3 positive -- the tunnel's limit is the IPv4 path MTU less 20 octets, not 64 kilobytes.
// RFC requirement: RFC4213-3.2.1-4 negative -- a tunnel that does not use a static MTU, because path MTU discovery is on, sends its encapsulating IPv4 header with the Don't Fragment bit set.
func TestRFC4213DynamicTunnelMTU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, sitSpec("tsit1", labRemote4), farPrefix6)

		fits := buildUDP(labHost6, labFar6, 4001, 1480)
		lab.inside.send(t, fits)
		outer := lab.under.receive(t, "the encapsulated 1480-octet packet", inSixInFour(fits))
		if !outerDontFragment(outer) {
			t.Fatalf("path MTU discovery on: the outer header has Don't Fragment clear: %x", outer[:ipv4HeaderLen])
		}
		over := buildUDP(labHost6, labFar6, 4002, 1481)
		lab.inside.send(t, over)
		lab.inside.receiveICMPError(t, over, icmp6TooBig, 0, 1480)
		lab.under.silent(t, "the encapsulated 1481-octet packet", inSixInFour(over))

		lab.fragmentationNeeded(t, outer, 1400)
		nowOver := buildUDP(labHost6, labFar6, 4003, 1480)
		tooBig := lab.inside.receiveAfterSending(t, "ICMPv6 Packet Too Big once the path MTU is 1400",
			nowOver, icmpErrorAbout(nowOver, icmp6TooBig))
		requireICMPError(t, tooBig, 0, 1380)

		// The path MTU is known now, so a further packet never leaves.
		dropped := buildUDP(labHost6, labFar6, 4004, 1381)
		lab.inside.send(t, dropped)
		lab.inside.receiveICMPError(t, dropped, icmp6TooBig, 0, 1380)
		lab.under.silent(t, "the encapsulated 1381-octet packet", inSixInFour(dropped))

		nowFits := buildUDP(labHost6, labFar6, 4005, 1380)
		lab.inside.send(t, nowFits)
		outer = lab.under.receive(t, "the encapsulated 1380-octet packet", inSixInFour(nowFits))
		if !outerDontFragment(outer) {
			t.Fatalf("path MTU 1400: the outer header has Don't Fragment clear: %x", outer[:ipv4HeaderLen])
		}
	})
}

// receiveAfterSending sends pkt again until a packet that satisfies match
// arrives, because the router can still be taking in the error before it.
func (w *labWire) receiveAfterSending(t *testing.T, what string, pkt []byte, match func([]byte) bool) []byte {
	t.Helper()
	for deadline := time.Now().Add(labWait); time.Now().Before(deadline); {
		w.send(t, pkt)
		if got, ok := w.find(t, labQuiet, match); ok {
			return got
		}
	}
	t.Fatalf("not received within %s: %s", labWait, what)
	return nil
}
