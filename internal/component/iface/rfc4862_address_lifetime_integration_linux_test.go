//go:build linux

// Design: docs/architecture/iface/management.md -- the addresses and IPv6 sysctls Ze installs, and what the kernel does with them
// Related: nd_bench_integration_linux_test.go -- the link, the capture and the message builders
//
// RFC 4862 Section 5.5: the addresses the kernel forms on an interface whose
// autoconf and accept-ra leaves Ze applied, and what it does with them once
// their preferred and their valid lifetimes have passed.

package iface

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/rfcgap"
	"github.com/ze-software/ze/internal/test/userns"
)

// lease advertises ndPrefixOne for autoconfiguration with the given lifetimes
// in seconds and answers the address the kernel formed.
//
//nolint:unparam // every caller prefers the address for one second, and the parameter keeps both lifetimes visible in the RFC-tagged tests that call this.
func (b *ndBench) lease(valid, preferred uint32) netip.Addr {
	b.t.Helper()
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac),
		ndPrefixInfo(ndPrefixOne, ndPrefixAuto, valid, preferred))
	addr := b.autoconfigured(ndPrefixOne)
	b.awaitUsable(addr)
	return addr
}

// ndEchoReplyTo matches an echo reply to node.
func ndEchoReplyTo(node ndStation) func(*ndFrame) bool {
	return func(f *ndFrame) bool { return f.is(ndTypeEchoReply) && f.dst == node.addr }
}

// ndFrom answers the socket address of addr with a port the kernel picks.
func ndFrom(addr netip.Addr) *net.UDPAddr {
	return net.UDPAddrFromAddrPort(netip.AddrPortFrom(addr, 0))
}

// VALIDATES: the kernel forms an address only from a prefix whose length and
// its 64-bit interface identifier make 128 bits.
// PREVENTS: an address whose identifier overlaps, or falls short of, the prefix.
func TestRFC4862PrefixLengthMustFitIdentifier(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4862-5.5.3-2 positive -- with autoconf applied, Prefix Information options with the A flag and a prefix length of 48, 63, 65 or 96 form no address, and one with a length of 64 forms one
	b := newNDBench(t, ndRoleHost, nil)
	advertise := func(bits int) {
		t.Helper()
		b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800},
			ndPrefixInfo(netip.PrefixFrom(ndPrefixOne.Addr(), bits), ndPrefixAuto, 7200, 3600))
	}
	for _, bits := range []int{48, 63, 65, 96} {
		advertise(bits)
		if list := b.addresses(); len(list) != 1 {
			t.Errorf("a /%d prefix left the interface with %d addresses, want the link-local one alone: %v", bits, len(list), list)
		}
	}
	advertise(64)
	b.awaitUsable(b.autoconfigured(ndPrefixOne))
}

// VALIDATES: an address past its preferred lifetime works as before for what
// arrives at it, and for a program that chooses it.
// PREVENTS: sessions cut when a prefix is renumbered.
func TestRFC4862DeprecatedAddressStillWorks(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4862-5.5.4-3 positive -- once the kernel marks an autoconfigured address deprecated, an echo request to it is answered, a UDP datagram to it reaches the socket bound to it, and a TCP SYN to it is answered with a SYN and ACK from that address
	// RFC requirement: RFC4862-5.5.4-5 positive -- with no setting beyond the ones Ze applies, a new UDP socket bound to the deprecated address sends from it, so no facility that prevents new communication from a deprecated address is in force for system management to disable
	// RFC requirement: RFC4862-5.5.4-6 positive -- on the default settings a new UDP socket bound to the deprecated address sends from it, so a facility that would prevent this is not enabled by default
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	addr := b.lease(3600, 1)
	b.until("deprecation of "+addr.String(), func() bool {
		flags, ok := b.addressFlags(addr)
		return ok && flags&unix.IFA_F_DEPRECATED != 0
	})
	ze := ndStation{addr, b.mac}

	b.send(b.packet(ndNeighbor, addr, ndEcho(1)))
	if reply := b.await("echo reply from the deprecated address", ndEchoReplyTo(ndNeighbor)); reply.src != addr {
		t.Errorf("the echo reply came from %s, want %s", reply.src, addr)
	}

	var config net.ListenConfig
	packets, err := config.ListenPacket(t.Context(), "udp6", netip.AddrPortFrom(addr, 0).String())
	if err != nil {
		t.Fatalf("bind a UDP socket to the deprecated address: %v", err)
	}
	t.Cleanup(func() { _ = packets.Close() })
	bound, err := netip.ParseAddrPort(packets.LocalAddr().String())
	if err != nil {
		t.Fatalf("read the UDP socket's address: %v", err)
	}
	b.sendIPv6(ndNeighbor, ze, ndProtoUDP, 64, ndDatagram(ndNeighbor.addr, addr, bound.Port(), []byte("to a deprecated address")))
	if err := packets.SetReadDeadline(time.Now().Add(ndWait)); err != nil {
		t.Fatalf("bound the UDP read: %v", err)
	}
	received := make([]byte, 64)
	n, _, err := packets.ReadFrom(received)
	if err != nil {
		t.Fatalf("no datagram reached the socket on the deprecated address: %v", err)
	}
	if got := string(received[:n]); got != "to a deprecated address" {
		t.Errorf("the socket received %q", got)
	}

	listener, err := config.Listen(t.Context(), "tcp6", netip.AddrPortFrom(addr, 0).String())
	if err != nil {
		t.Fatalf("listen on the deprecated address: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	service, err := netip.ParseAddrPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("read the listener's address: %v", err)
	}
	const flagSYN, flagACK = 0x02, 0x10
	syn := make([]byte, 20)
	binary.BigEndian.PutUint16(syn[0:2], 40001)
	binary.BigEndian.PutUint16(syn[2:4], service.Port())
	syn[7], syn[12], syn[13], syn[14] = 1, 5<<4, flagSYN, 0xff
	binary.BigEndian.PutUint16(syn[16:18], ndChecksum(ndNeighbor.addr, addr, ndProtoTCP, syn))
	b.sendIPv6(ndNeighbor, ze, ndProtoTCP, 64, syn)
	answer := b.await("TCP answer to the SYN", func(f *ndFrame) bool {
		return f.nextHeader == ndProtoTCP && f.dst == ndNeighbor.addr && len(f.payload) >= 20
	})
	if got := answer.payload[13]; got != flagSYN|flagACK {
		t.Errorf("the TCP answer has flags %#x, want SYN and ACK", got)
	}
	if answer.src != addr {
		t.Errorf("the TCP answer came from %s, want %s", answer.src, addr)
	}

	dialer := net.Dialer{LocalAddr: ndFrom(addr)}
	conn, err := dialer.DialContext(t.Context(), "udp6", netip.AddrPortFrom(ndNeighbor.addr, 4789).String())
	if err != nil {
		t.Fatalf("a new UDP socket was refused the deprecated address: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	b.drain()
	b.write(conn)
	if sent := b.await("datagram from the deprecated address", ndDatagramTo(ndNeighbor.addr)); sent.src != addr {
		t.Errorf("the new datagram left from %s, want %s", sent.src, addr)
	}
}

// VALIDATES: an address past its valid lifetime is no destination of the
// interface, and no new communication starts from it.
// PREVENTS: the router answering for an address that may belong to another
// node by now.
//
// The part on sources proves only what new sockets do, so it carries no tag:
// RFC 4862 Section 5.5.4 forbids the source to every outgoing communication, a
// socket bound before the expiry included, and that one still sends
// (TestRFC4862ExpiredAddressAsSource).
func TestRFC4862ExpiredAddress(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4862-5.5.4-8 positive -- an echo request to an autoconfigured address is answered while the address is valid, and draws neither an echo reply nor a Neighbor Advertisement for the address once its valid lifetime of five seconds has passed, while another address of the interface still answers
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	addr := b.lease(5, 1)
	b.send(b.packet(ndNeighbor, addr, ndEcho(1)))
	if reply := b.await("echo reply from the valid address", ndEchoReplyTo(ndNeighbor)); reply.src != addr {
		t.Errorf("the echo reply came from %s, want %s", reply.src, addr)
	}

	b.until("expiry of "+addr.String(), func() bool {
		_, ok := b.addressFlags(addr)
		return !ok
	})
	b.drain()
	b.send(b.packet(ndNeighbor, addr, ndEcho(2)))
	b.send(b.packet(ndNeighborTwo, ndSolicitedNode(addr), ndSolicit(addr, ndLinkLayer(ndOptSourceLLA, ndNeighborTwo.mac))))
	b.send(b.packet(ndNeighbor, ndGlobal, ndEcho(3)))
	frames := b.settle()
	if replies := ndSelect(frames, ndEchoReplyTo(ndNeighbor)); len(replies) != 1 || replies[0].src != ndGlobal {
		t.Errorf("%d echo replies after the expiry, want one, from %s", len(replies), ndGlobal)
	}
	if claims := ndSelect(frames, ndAdvertisementFor(addr)); len(claims) != 0 {
		t.Errorf("%d Neighbor Advertisements still claim the expired address", len(claims))
	}

	if sent := b.datagramTo(ndOffLink); sent.src != ndGlobal {
		t.Errorf("a new datagram left from %s, want %s", sent.src, ndGlobal)
	}
	conn, err := (&net.Dialer{LocalAddr: ndFrom(addr)}).DialContext(t.Context(), "udp6",
		netip.AddrPortFrom(ndNeighbor.addr, 4789).String())
	if err == nil {
		_ = conn.Close()
		t.Fatal("a new socket was bound to the expired address")
	}
	if !errors.Is(err, unix.EADDRNOTAVAIL) {
		t.Errorf("binding a new socket to the expired address failed with %v, want EADDRNOTAVAIL", err)
	}
}

// VALIDATES: a socket bound to an address stops sending from it once the
// address's valid lifetime has passed.
// PREVENTS: RFC4862-5.5.4-7 read as met because no new socket can take the
// address.
func TestRFC4862ExpiredAddressAsSource(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4862-5.5.4-7 gap -- a UDP socket bound to an autoconfigured address while it was valid sends no datagram from it once its valid lifetime of five seconds has passed
	b := newNDBench(t, ndRoleHost, nil)
	b.addAddress(ndGlobalCIDR)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	addr := b.lease(5, 1)
	conn, err := (&net.Dialer{LocalAddr: ndFrom(addr)}).DialContext(t.Context(), "udp6",
		netip.AddrPortFrom(ndNeighbor.addr, 4789).String())
	if err != nil {
		t.Fatalf("bind a socket to the valid address: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	b.drain()
	b.write(conn)
	if sent := b.await("datagram from the valid address", ndDatagramTo(ndNeighbor.addr)); sent.src != addr {
		t.Fatalf("the datagram of the bound socket left from %s, want %s", sent.src, addr)
	}

	b.until("expiry of "+addr.String(), func() bool {
		_, ok := b.addressFlags(addr)
		return !ok
	})
	// The path to the same neighbor is alive for a source the interface holds.
	if sent := b.datagramTo(ndNeighbor.addr); sent.src != ndGlobal {
		t.Fatalf("a new datagram after the expiry left from %s, want %s", sent.src, ndGlobal)
	}
	b.drain()
	// A refused send meets the requirement as well as a dropped one does, so
	// its error is only logged.
	_, err = conn.Write([]byte("ze"))
	t.Logf("sending from the socket bound to the expired address answered: %v", err)
	sent := ndSelect(b.settle(), func(f *ndFrame) bool { return f.nextHeader == ndProtoUDP && f.src == addr })

	rfcgap.Demonstrate(t, "RFC4862-5.5.4-7", func(tb testing.TB) {
		if len(sent) != 0 {
			tb.Errorf("%d datagrams left from %s after its valid lifetime, want none", len(sent), addr)
		}
	})
}
