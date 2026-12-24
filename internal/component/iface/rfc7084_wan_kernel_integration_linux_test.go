//go:build linux

// Design: docs/architecture/iface/management.md -- the addresses and IPv6 sysctls Ze installs, and what the kernel does with them
// Related: nd_bench_integration_linux_test.go -- the link, the capture and the message builders
// Related: rfc7084_ce_router_test.go -- the RFC 7084 obligations Ze's own code meets
//
// RFC 7084 Sections 4.1 and 4.2: what the kernel does for the WAN interface of
// an IPv6 customer edge router, which forwards and still accepts Router
// Advertisements, both through leaves Ze applies.

package iface

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/rfcgap"
	"github.com/ze-software/ze/internal/test/userns"
)

// ndSecondDevice is another interface of the router, off the link under test.
const (
	ndSecondDevice = "ndd0"
	ndSecondCIDR   = "2001:db8:9::1/64"
)

var ndSecondNet = netip.MustParsePrefix("2001:db8:9::/64")

// addSecondInterface gives the router ndSecondDevice with ndSecondCIDR, through
// Ze, and answers the address.
func (b *ndBench) addSecondInterface() netip.Addr {
	b.t.Helper()
	createDummyForTest(b.t, ndSecondDevice)
	ndTune(b.t, ndSecondDevice, ndConfAcceptDAD, "0")
	ndTune(b.t, ndSecondDevice, ndConfDisableIPv6, "0")
	if err := SetAdminUp(ndSecondDevice); err != nil {
		b.t.Fatalf("SetAdminUp %s: %v", ndSecondDevice, err)
	}
	if err := AddAddress(ndSecondDevice, ndSecondCIDR); err != nil {
		b.t.Fatalf("AddAddress %s on %s: %v", ndSecondCIDR, ndSecondDevice, err)
	}
	addr := netip.MustParsePrefix(ndSecondCIDR).Addr()
	b.until("answer from "+addr.String()+" to the router itself", func() bool {
		local, err := AddressIsLocal(networkinstance.Ref{}, addr)
		return err == nil && local
	})
	return addr
}

// VALIDATES: the ICMPv6 messages of RFC 4443 the kernel originates and answers
// from the addresses Ze installed: the reply and one error of each type.
// PREVENTS: a router that drops a packet without telling its sender why.
//
// Each case has a sender of its own, so the kernel's per-destination limit on
// ICMPv6 errors never decides a case.
//
// RFC7084-4.1-1 asks for all of RFC 4443, and the row is not tagged here: these
// messages are only part of it, and Linux breaks another MUST of that RFC, the
// point-to-point link rule of its Section 3.1
// (TestRFC7084PointToPointLinkReturnsNothing). The row is a gap for as long as
// that one is.
func TestRFC7084RouterImplementsICMPv6(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	b := newNDBench(t, ndRoleCustomerEdge, nil)
	b.addAddress(ndGlobalCIDR)
	b.addSecondInterface()
	if err := SetMTU(ndSecondDevice, 1280); err != nil {
		t.Fatalf("SetMTU: %v", err)
	}
	beyond := ndHostIn(ndSecondNet)
	unrouted := netip.MustParseAddr("2001:db8:dead::1")

	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	request := ndEcho(7)
	b.send(b.packet(ndNeighbor, ndGlobal, request))
	reply := b.await("echo reply", func(f *ndFrame) bool { return f.is(ndTypeEchoReply) && f.dst == ndNeighbor.addr })
	if reply.src != ndGlobal || !bytes.Equal(reply.payload[4:], request[4:]) {
		t.Errorf("the echo reply from %s holds % x, want % x from %s", reply.src, reply.payload[4:], request[4:], ndGlobal)
	}

	datagram := func(size int) func(src, dst netip.Addr) []byte {
		return func(src, dst netip.Addr) []byte { return ndDatagram(src, dst, 9, make([]byte, size)) }
	}
	for i, c := range []struct {
		name       string
		dst        netip.Addr
		nextHeader uint8
		hopLimit   uint8
		payload    func(src, dst netip.Addr) []byte
		kind, code uint8
		word       uint32 // the four octets after the checksum
	}{
		{"closed port", ndGlobal, ndProtoUDP, 64, datagram(8), 1, 4, 0},
		{"no route", unrouted, ndProtoUDP, 64, datagram(8), 1, 0, 0},
		{"packet over the MTU", beyond, ndProtoUDP, 64, datagram(1300), 2, 0, 1280},
		{"Hop Limit spent", beyond, ndProtoUDP, 1, datagram(8), 3, 0, 0},
		{"unknown Next Header", ndGlobal, 253, 64, func(_, _ netip.Addr) []byte { return make([]byte, 8) }, 4, 1, 6},
	} {
		sender := ndNode(i + 1)
		b.cache(sender, netlink.NUD_STALE, false)
		b.sendIPv6(sender, ndStation{c.dst, b.mac}, c.nextHeader, c.hopLimit, c.payload(sender.addr, c.dst))
		report := b.await(c.name+": ICMPv6 error", func(f *ndFrame) bool {
			return f.nextHeader == ndProtoICMPv6 && f.dst == sender.addr && len(f.payload) >= 8+40 && f.payload[0] < 128
		})
		if report.payload[0] != c.kind || report.payload[1] != c.code {
			t.Errorf("%s: ICMPv6 type %d code %d, want type %d code %d", c.name, report.payload[0], report.payload[1], c.kind, c.code)
		}
		if got := binary.BigEndian.Uint32(report.payload[4:8]); got != c.word {
			t.Errorf("%s: the message's parameter is %d, want %d", c.name, got, c.word)
		}
		if from, to := report.addressAt(8+8), report.addressAt(8+24); from != sender.addr || to != c.dst {
			t.Errorf("%s: the error holds a packet from %s to %s, want from %s to %s", c.name, from, to, sender.addr, c.dst)
		}
	}
}

// VALIDATES: the order of the WAN interface's first messages: the probe for the
// link-local address, the wait for an answer, then the solicitation.
// PREVENTS: a solicitation from an address another node on the link holds.
func TestRFC7084SolicitsAfterDuplicateAddressDetection(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC7084-4.2-2 positive -- on a forwarding interface with accept-ra 2, the first Router Solicitation leaves at least one second, the Retrans Timer, after the Duplicate Address Detection probe for the generated link-local address, and none leaves before the probe
	// RFC requirement: RFC7084-4.2-3 positive -- the source address of that Router Solicitation is the link-local address of the WAN interface
	b := newNDBench(t, ndRoleCustomerEdge, map[string]string{
		ndConfAcceptDAD: "1", ndConfSolicits: "3", ndConfSolicitDelay: "0",
	})
	probing := func(f *ndFrame) bool { return f.concerns(ndTypeNeighborSolicit, b.lla) && f.src.IsUnspecified() }
	first := b.await("probe for the link-local address or Router Solicitation", func(f *ndFrame) bool {
		return probing(f) || f.is(ndTypeRouterSolicit)
	})
	if first.is(ndTypeRouterSolicit) {
		t.Fatal("a Router Solicitation left before the probe for the link-local address")
	}
	solicitation := b.await("Router Solicitation", func(f *ndFrame) bool { return f.is(ndTypeRouterSolicit) })
	if solicitation.src != b.lla {
		t.Errorf("the Router Solicitation came from %s, want %s", solicitation.src, b.lla)
	}
	// 20 ms allows for the timer tick between arming the timer and the probe
	// reaching the wire.
	if waited := solicitation.at.Sub(first.at); waited+20*time.Millisecond < time.Second {
		t.Errorf("the Router Solicitation left %s after the probe, want at least one second", waited)
	}
}

// VALIDATES: IPv6 over Ethernet as RFC 2464 defines it, on the interface Ze
// addressed.
// PREVENTS: a WAN port no Ethernet neighbor understands.
func TestRFC7084IPv6OverEthernet(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC7084-4.2-8 positive -- on an Ethernet interface the IPv6 MTU is 1500, the link-local address holds the EUI-64 form of the interface's Ethernet address, a multicast packet leaves for 33:33 and the group's last four octets, link-layer address options hold one unit with the six-octet address, and a unicast packet leaves for the neighbor's address from the interface's own, all under Ethernet type 86DD, the only one the capture reads
	b := newNDBench(t, ndRoleCustomerEdge, nil)
	b.addAddress(ndGlobalCIDR)

	if got := b.setting(ndConfMTU); got != "1500" {
		t.Errorf("the IPv6 MTU is %s, want 1500", got)
	}
	m := b.mac
	identifier := []byte{m[0] ^ 0x02, m[1], m[2], 0xff, 0xfe, m[3], m[4], m[5]}
	if lla := b.lla.As16(); !bytes.Equal(lla[8:], identifier) {
		t.Errorf("the interface identifier of %s is % x, want % x", b.lla, lla[8:], identifier)
	}

	ns := b.solicitationFor("resolution", ndNeighbor.addr)
	group := ndNeighbor.addr.As16()
	if want := (net.HardwareAddr{0x33, 0x33, 0xff, group[13], group[14], group[15]}); !bytes.Equal(ns.ethDst, want) {
		t.Errorf("the multicast solicitation left for %s, want %s", ns.ethDst, want)
	}
	b.requireLinkLayer("the solicitation", &ns, ndOptSourceLLA, m)
	b.send(b.packet(ndNeighbor, ndGlobal,
		ndAdvert(ndFlagSolicited|ndFlagOverride, ndNeighbor.addr, ndLinkLayer(ndOptTargetLLA, ndNeighbor.mac))))
	datagram := b.await("the resolved datagram", ndDatagramTo(ndNeighbor.addr))
	if !bytes.Equal(datagram.ethDst, ndNeighbor.mac) || !bytes.Equal(datagram.ethSrc, m) {
		t.Errorf("the datagram left from %s for %s, want from %s for %s", datagram.ethSrc, datagram.ethDst, m, ndNeighbor.mac)
	}
}

// VALIDATES: the WAN interface takes a prefix for on-link only from the L flag,
// never from the address it formed in it.
// PREVENTS: packets for other customers in a shared prefix being resolved on
// the access link, where nobody answers.
func TestRFC7084OnLinkOnlyFromLFlag(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC7084-4.2-12 positive -- on a forwarding interface with accept-ra 2, a Prefix Information option with the A flag set and the L flag clear forms an address, makes no on-link prefix, and a datagram to another address in the prefix leaves for the router, while an option with the L flag set makes its prefix on-link and the interface resolves the address itself
	b := newNDBench(t, ndRoleCustomerEdge, nil)
	b.advertise(ndRouterOne, ndRouterFields{lifetime: 1800}, ndLinkLayer(ndOptSourceLLA, ndRouterOne.mac),
		ndPrefixInfo(ndPrefixOne, ndPrefixAuto, 7200, 3600),
		ndPrefixInfo(ndPrefixTwo, ndPrefixAuto|ndPrefixOnLink, 7200, 3600))
	b.awaitUsable(b.autoconfigured(ndPrefixOne))
	b.awaitUsable(b.autoconfigured(ndPrefixTwo))

	if b.prefixOnLink(ndPrefixOne) {
		t.Errorf("%s is on-link though its L flag was clear", ndPrefixOne)
	}
	b.requireFirstHop("L flag clear", ndHostIn(ndPrefixOne), ndRouterOne.mac)
	if !b.prefixOnLink(ndPrefixTwo) {
		t.Errorf("%s is not on-link though its L flag was set", ndPrefixTwo)
	}
	b.solicitationFor("L flag set", ndHostIn(ndPrefixTwo))
}

// VALIDATES: the weak host model on both sides of the WAN interface.
// PREVENTS: a router with an unnumbered WAN port that can neither send nor be
// reached from it.
func TestRFC7084WeakHostModel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC7084-4.2-18 positive -- a datagram the router sends to a global destination by the WAN interface, which has only a link-local address, has the global address of another interface as its source, and an echo request that arrives on the WAN interface for that address is answered from it
	b := newNDBench(t, ndRoleCustomerEdge, nil)
	other := b.addSecondInterface()
	b.learnRouter(ndRouterOne)

	sent := b.datagramTo(ndOffLink)
	if sent.src != other {
		t.Errorf("the datagram left from %s, want %s of the other interface", sent.src, other)
	}
	if !bytes.Equal(sent.ethDst, ndRouterOne.mac) {
		t.Errorf("the datagram left for %s, want the router %s", sent.ethDst, ndRouterOne.mac)
	}

	b.send(b.packet(ndRouterOne, other, ndEcho(1)))
	reply := b.await("echo reply", func(f *ndFrame) bool { return f.is(ndTypeEchoReply) && f.dst == ndRouterOne.addr })
	if reply.src != other {
		t.Errorf("the echo reply came from %s, want %s", reply.src, other)
	}
}

// ndTunnelDevice is a point-to-point link of the router: a TUN device Ze
// numbers, whose far end the test reads and writes.
const (
	ndTunnelDevice = "ndt0"
	ndTunnelCIDR   = "2001:db8:7::1/64"
)

var (
	ndTunnelNear  = netip.MustParseAddr("2001:db8:7::1")
	ndTunnelFar   = netip.MustParseAddr("2001:db8:7::2")
	ndTunnelOther = netip.MustParseAddr("2001:db8:7::99") // in the link's subnet, and no node's address
)

// openTunnel gives the router ndTunnelDevice with ndTunnelCIDR, through Ze, and
// answers the descriptor of its far end.
func (b *ndBench) openTunnel() int {
	b.t.Helper()
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		b.t.Fatalf("open /dev/net/tun: %v", err)
	}
	b.t.Cleanup(func() { _ = unix.Close(fd) })
	request, err := unix.NewIfreq(ndTunnelDevice)
	if err != nil {
		b.t.Fatalf("name the TUN device: %v", err)
	}
	request.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, request); err != nil {
		b.t.Fatalf("create the TUN device: %v", err)
	}
	if ndLink(b.t, ndTunnelDevice).Attrs().RawFlags&unix.IFF_POINTOPOINT == 0 {
		b.t.Fatalf("%s is not a point-to-point link", ndTunnelDevice)
	}
	ndTune(b.t, ndTunnelDevice, ndConfAcceptDAD, "0")
	ndTune(b.t, ndTunnelDevice, ndConfSolicits, "0")
	ndTune(b.t, ndTunnelDevice, ndConfDisableIPv6, "0")
	if err := SetAdminUp(ndTunnelDevice); err != nil {
		b.t.Fatalf("SetAdminUp %s: %v", ndTunnelDevice, err)
	}
	if err := AddAddress(ndTunnelDevice, ndTunnelCIDR); err != nil {
		b.t.Fatalf("AddAddress %s on %s: %v", ndTunnelCIDR, ndTunnelDevice, err)
	}
	b.until("answer from "+ndTunnelNear.String()+" to the router itself", func() bool {
		local, err := AddressIsLocal(networkinstance.Ref{}, ndTunnelNear)
		return err == nil && local
	})
	return fd
}

// tunnelAnswers sends a datagram for dst into the router from the far end fd of
// the tunnel, then an echo request for the router's own address, and answers
// what came back before the echo reply. The reply is what makes a packet
// missing from the answer a refusal: the link was alive.
func (b *ndBench) tunnelAnswers(fd int, dst netip.Addr) [][]byte {
	b.t.Helper()
	write := func(to netip.Addr, nextHeader uint8, payload []byte) {
		b.t.Helper()
		if _, err := unix.Write(fd, append(ndIPv6Header(ndTunnelFar, to, nextHeader, 64, len(payload)), payload...)); err != nil {
			b.t.Fatalf("send into %s: %v", ndTunnelDevice, err)
		}
	}
	write(dst, ndProtoUDP, ndDatagram(ndTunnelFar, dst, 9, []byte("ze")))
	echo := ndEcho(1)
	binary.BigEndian.PutUint16(echo[2:4], ndChecksum(ndTunnelFar, ndTunnelNear, ndProtoICMPv6, echo))
	write(ndTunnelNear, ndProtoICMPv6, echo)

	var answers [][]byte
	buf := make([]byte, 2048)
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for deadline := time.Now().Add(ndWait); time.Now().Before(deadline); {
		n, err := unix.Read(fd, buf)
		if errors.Is(err, unix.EAGAIN) {
			if _, err := unix.Poll(poll, 10); err != nil && !errors.Is(err, unix.EINTR) {
				b.t.Fatalf("poll %s: %v", ndTunnelDevice, err)
			}
			continue
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			b.t.Fatalf("read %s: %v", ndTunnelDevice, err)
		}
		if n < 40+8 {
			continue
		}
		packet := bytes.Clone(buf[:n])
		if packet[6] == ndProtoICMPv6 && packet[40] == ndTypeEchoReply {
			return answers
		}
		answers = append(answers, packet)
	}
	b.t.Fatalf("%s answers no echo request within %s", ndTunnelDevice, ndWait)
	return nil
}

// ndUnreachableCode answers the code of the first ICMPv6 Destination
// Unreachable among packets.
func ndUnreachableCode(packets [][]byte) (code uint8, found bool) {
	for _, packet := range packets {
		if packet[6] == ndProtoICMPv6 && packet[40] == ndTypeUnreachable {
			return packet[41], true
		}
	}
	return 0, false
}

// VALIDATES: a packet that arrives on a point-to-point link for another address
// of that link's subnet is refused, as RFC 4443 Section 3.1 describes.
// PREVENTS: a packet that crosses the link back and forth until its Hop Limit is
// spent.
//
// The first two exchanges show the router forwards what the link brings it and
// reports an undeliverable packet to its sender, so what is missing from the
// third is this case and not the path.
func TestRFC7084PointToPointLinkReturnsNothing(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC7084-4.1-2 gap -- a packet received from a point-to-point link for another address of the subnet assigned to that link is not forwarded back onto it, and draws a Destination Unreachable with code 3
	b := newNDBench(t, ndRoleRouter, nil)
	b.addAddress(ndGlobalCIDR)
	b.cache(ndNeighbor, netlink.NUD_STALE, false)
	tunnel := b.openTunnel()

	b.drain()
	b.tunnelAnswers(tunnel, ndNeighbor.addr)
	b.await("datagram forwarded from the tunnel", ndDatagramTo(ndNeighbor.addr))
	code, found := ndUnreachableCode(b.tunnelAnswers(tunnel, netip.MustParseAddr("2001:db8:dead::1")))
	if !found || code != 0 {
		t.Fatalf("a destination with no route drew Destination Unreachable %v with code %d, want one with code 0", found, code)
	}

	answers := b.tunnelAnswers(tunnel, ndTunnelOther)
	rfcgap.Demonstrate(t, "RFC7084-4.1-2", func(tb testing.TB) {
		for _, packet := range answers {
			if packet[6] == ndProtoUDP && bytes.Equal(packet[24:40], ndTunnelOther.AsSlice()) {
				tb.Errorf("the packet for %s was forwarded back onto the point-to-point link", ndTunnelOther)
			}
		}
		if code, found := ndUnreachableCode(answers); !found || code != 3 {
			tb.Errorf("the packet for %s drew Destination Unreachable %v with code %d, want one with code 3", ndTunnelOther, found, code)
		}
	})
}
