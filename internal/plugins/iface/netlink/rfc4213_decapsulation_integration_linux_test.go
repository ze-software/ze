// Design: docs/features/interfaces.md -- tunnel kinds
// Related: tunnel_packetlab_linux_test.go -- the router and the wires these tests drive
// Related: tunnel_linux.go -- buildSittun, which writes the remote endpoint
//
// VALIDATES: RFC 4213 Sections 3.6 and 5: the sit tunnel Ze installs reassembles
// what the IPv4 path fragmented, takes the length of the inner packet from its
// IPv6 header, and discards a packet with a wrong outer source or an invalid
// inner source.
// PREVENTS: a decapsulator that lets a host other than the configured endpoint
// inject IPv6 packets, or that loses the large packets a valid encapsulator sends.

//go:build linux

package ifacenetlink

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	// tunnelRouter6 is the router's own address on a sit tunnel, and
	// tunnelNeighbor6 the remote end's.
	tunnelRouter6   = "2001:db8:c::1"
	tunnelNeighbor6 = "2001:db8:c::2"
)

// fragmentIPv4 splits an IPv4 packet with a 20-octet header into fragments
// that hold up to 1400 octets of its payload each.
func fragmentIPv4(pkt []byte) [][]byte {
	const chunk = 1400 // A multiple of 8, as the Fragment Offset needs.
	source, _ := netip.AddrFromSlice(pkt[12:16])
	destination, _ := netip.AddrFromSlice(pkt[16:20])
	payload := pkt[ipv4HeaderLen:]
	var fragments [][]byte
	for offset := 0; offset < len(payload); offset += chunk {
		end := min(offset+chunk, len(payload))
		fragment := buildIPv4(source, destination, pkt[9], false, payload[offset:end])
		field := uint16(offset / 8)
		if end < len(payload) {
			field |= 0x2000 // More Fragments.
		}
		binary.BigEndian.PutUint16(fragment[6:], field)
		binary.BigEndian.PutUint16(fragment[10:], 0)
		binary.BigEndian.PutUint16(fragment[10:], ^uint16(onesSum(0, fragment[:ipv4HeaderLen])))
		fragments = append(fragments, fragment)
	}
	return fragments
}

// RFC requirement: RFC4213-3.2.1-3 positive -- the decapsulator Ze installs reassembles IPv4 fragments into Protocol 41 packets of 1500 and 9000 octets, and delivers inner IPv6 packets of 1500 and 9000 octets.
// RFC requirement: RFC4213-3.6-3 positive -- inner IPv6 packets of 1500 and of 9000 octets, the largest MTU of the decapsulator's links, reach a UDP socket whole through a tunnel interface whose own MTU is 1480. So does one of 65515 octets, all an IPv4 packet can carry.
// RFC requirement: RFC4213-3.6-4 positive -- fragments that reassemble to IPv4 packets of 1500 and of 9000 octets, the largest MTU of the decapsulator's links, are reassembled and their content delivered.
func TestRFC4213DecapsulatorReassemblyAndMRU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		const largestLinkMTU = 9000
		lab := newTunnelLab(t, b, largestLinkMTU)
		tunnel := lab.create(t, sitSpec("tsit1", labRemote4), "")
		labAddress(t, tunnel, tunnelRouter6+"/64")
		if mtu := tunnel.Attrs().MTU; mtu != labUnderlayMTU-ipv4HeaderLen {
			t.Fatalf("tunnel MTU = %d, want %d", mtu, labUnderlayMTU-ipv4HeaderLen)
		}

		const port = 4100
		conn, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.ParseIP(tunnelRouter6), Port: port})
		if err != nil {
			t.Fatalf("listen on the tunnel address: %v", err)
		}
		defer conn.Close() //nolint:errcheck // test socket
		buf := make([]byte, 1<<16)

		cases := []struct {
			name  string
			inner int // The size of the IPv6 packet. The IPv4 packet is 20 more.
		}{
			{"an IPv4 packet of 1500 octets", 1500 - ipv4HeaderLen},
			{"an IPv6 packet of 1500 octets", 1500},
			{"an IPv4 packet of the largest link MTU", largestLinkMTU - ipv4HeaderLen},
			{"an IPv6 packet of the largest link MTU", largestLinkMTU},
			{"the largest IPv6 packet an IPv4 packet holds", 65535 - ipv4HeaderLen},
		}
		for _, tc := range cases {
			inner := buildUDP(netip.MustParseAddr(tunnelNeighbor6), netip.MustParseAddr(tunnelRouter6), port, tc.inner)
			fragments := fragmentIPv4(buildIPv4(labRemote4, labRouter4, protoIPv6, false, inner))
			if len(fragments) < 2 {
				t.Fatalf("%s: sent whole, want fragments", tc.name)
			}
			for _, fragment := range fragments {
				lab.under.send(t, fragment)
			}
			if err := conn.SetReadDeadline(time.Now().Add(labWait)); err != nil {
				t.Fatalf("read deadline: %v", err)
			}
			n, err := conn.Read(buf)
			if err != nil {
				t.Fatalf("%s, in %d fragments, was not delivered: %v", tc.name, len(fragments), err)
			}
			if !bytes.Equal(buf[:n], inner[ipv6HeaderLen+udpHeaderLen:]) {
				t.Fatalf("%s: delivered %d octets that differ from the %d sent", tc.name, n, tc.inner-ipv6HeaderLen-udpHeaderLen)
			}
		}
	})
}

// RFC requirement: RFC4213-3.6-6 positive -- an IPv4 packet with 37 octets of padding after the inner IPv6 packet is decapsulated and forwarded as an IPv6 packet of exactly the length its IPv6 header states, without the padding.
func TestRFC4213DecapsulatedLengthComesFromTheIPv6Header(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, sitSpec("tsit1", labRemote4), "")

		inner := buildUDP(labFar6, labHost6, 4200, 200)
		lab.fromTunnel(t, labRemote4, append(bytes.Clone(inner), bytes.Repeat([]byte{0xee}, 37)...))
		forwarded := lab.inside.receive(t, "the decapsulated packet", func(pkt []byte) bool {
			return bytes.HasPrefix(belowHops(pkt), belowHops(inner))
		})
		if len(forwarded) != len(inner) {
			t.Fatalf("forwarded %d octets, want the %d its IPv6 header states", len(forwarded), len(inner))
		}
	})
}

// anyICMPError matches any ICMP message the router sends on the underlay, and
// any ICMPv6 error it sends through the tunnel.
func anyICMPError(pkt []byte) bool {
	if len(pkt) < ipv4HeaderLen || pkt[0] != 0x45 {
		return false
	}
	if pkt[9] == protoICMPv4 {
		return true
	}
	if pkt[9] != protoIPv6 || len(pkt) <= ipv4HeaderLen+ipv6HeaderLen {
		return false
	}
	inner := pkt[ipv4HeaderLen:]
	return inner[6] == protoICMPv6 && inner[ipv6HeaderLen] < 128
}

// RFC requirement: RFC4213-3.6-7 positive -- a decapsulated packet whose IPv6 source is a multicast address, and one whose source is the loopback address, are neither forwarded nor answered with an ICMP message, while the same packet from a valid source is forwarded.
// RFC requirement: RFC4213-5-2 positive -- packets received from the tunnel with the obviously invalid IPv6 sources ff02::1, ff0e::1 and ::1 are discarded, and one with a valid source is forwarded.
func TestRFC4213InvalidInnerSourceDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, sitSpec("tsit1", labRemote4), farPrefix6)

		for _, source := range []string{"ff02::1", "ff0e::1", "::1"} {
			inner := buildUDP(netip.MustParseAddr(source), labHost6, 4300, 100)
			lab.fromTunnel(t, labRemote4, inner)
			lab.inside.silent(t, "a decapsulated packet from "+source, samePacket(inner))
			lab.under.silent(t, "an ICMP message about a packet from "+source, anyICMPError)
		}
		valid := buildUDP(labFar6, labHost6, 4300, 100)
		lab.fromTunnel(t, labRemote4, valid)
		lab.inside.receive(t, "the decapsulated packet from a valid source", samePacket(valid))
	})
}

// sit0IsUp reports whether the kernel's sit0 fallback device is up. A kernel
// configured to create no fallback device in a namespace has none.
func sit0IsUp(t *testing.T) bool {
	t.Helper()
	link, err := netlink.LinkByName("sit0")
	if _, missing := errors.AsType[netlink.LinkNotFoundError](err); missing {
		return false
	}
	if err != nil {
		t.Fatalf("lookup sit0: %v", err)
	}
	return link.Attrs().Flags&net.FlagUp != 0
}

// RFC requirement: RFC4213-3.6-2 positive -- after Ze installs a sit tunnel to 192.0.2.2, with the kernel's sit0 left down, a Protocol 41 packet from 192.0.2.66 is not decapsulated: its inner packet is not forwarded, while the same inner packet from 192.0.2.2 is.
// RFC requirement: RFC4213-5-1 positive -- the inner packet is forwarded when the outer IPv4 source is the endpoint configured for the tunnel, and not when it is another address.
// RFC requirement: RFC4213-5-4 positive -- the packet from 192.0.2.66, which matches the source address of no tunnel, is discarded.
func TestRFC4213UnmatchedOuterSourceDiscarded(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, sitSpec("tsit1", labRemote4), "")
		if sit0IsUp(t) {
			t.Fatal("sit0 is up after Ze installed a tunnel; it decapsulates from any source")
		}

		inner := buildUDP(labFar6, labHost6, 4400, 100)
		lab.fromTunnel(t, labStranger4, inner)
		lab.inside.silent(t, "a packet decapsulated from an unconfigured source", samePacket(inner))
		// Reported, not required: RFC 4213 Section 3.6 lets a node that answers
		// an unknown protocol with an ICMP message send the same one here.
		if answer, ok := lab.under.find(t, labQuiet, anyICMPError); ok {
			t.Logf("the kernel answered the unconfigured source with ICMP type %d code %d",
				answer[ipv4HeaderLen], answer[ipv4HeaderLen+1])
		}

		lab.fromTunnel(t, labRemote4, inner)
		lab.inside.receive(t, "the packet decapsulated from the configured remote", samePacket(inner))
	})
}

// TestSit0UpDecapsulatesFromAnySource records why the discard above depends on
// sit0 staying down: once sit0 is set up through the backend, the kernel
// decapsulates a packet from a source no tunnel names. It claims no RFC
// requirement: it shows the state in which RFC 4213 Section 3.6 is not met.
func TestSit0UpDecapsulatesFromAnySource(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withTunnelNetNS(t, func(b iface.Backend) {
		lab := newTunnelLab(t, b, 1500)
		lab.create(t, sitSpec("tsit1", labRemote4), "")
		var missing netlink.LinkNotFoundError
		if _, err := netlink.LinkByName("sit0"); errors.As(err, &missing) {
			t.Skip("the kernel creates no sit0 in this namespace (net.core.fb_tunnels_only_for_init_net)")
		}
		if err := b.SetAdminUp("sit0"); err != nil {
			t.Fatalf("set sit0 up: %v", err)
		}
		inner := buildUDP(labFar6, labHost6, 4500, 100)
		lab.fromTunnel(t, labStranger4, inner)
		lab.inside.receive(t, "the packet sit0 decapsulates from an unconfigured source", samePacket(inner))
	})
}
