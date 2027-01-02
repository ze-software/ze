//go:build integration && linux

// The integration tag: the tests open /dev/ppp, which needs a host grant
// (`ppp-access`) that a user namespace does not give. In the record guest the
// node is root's alone, so each test carries the guest-root directive.
//
// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the MTU of a dialed PPPoE interface
// Related: pppoe_client.go -- runSession, which sets the MTU
// Related: pppoe_config_integration_linux_test.go -- startPPPoEConfig and the operator's configuration
// Related: pppoe_kernel_integration_linux_test.go -- pppoeKernelState, which reads the addresses and the route
//
// VALIDATES: the length of the IPv4 packets that leave a PPPoE client interface
// of Ze, read on the Ethernet link by the access concentrator, against the MRU
// that concentrator negotiated.
// PREVENTS: an RFC 1332 Section 2.1 claim for the client that rests on the MTU
// it asks for, or on the packets of an L2TP session, whose MTU other code sets.

package iface_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/test/pppoeac"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	clientMTUServerMRU  = 1400
	clientMTUPort       = 32123
	clientMTUIPv4Header = 20
	clientMTUUDPHeader  = 8
)

var (
	clientMTULocal  = netip.AddrFrom4([4]byte{192, 0, 2, 2})
	clientMTUServer = netip.AddrFrom4([4]byte{192, 0, 2, 1})
)

// TestRFC1332ClientSendsNothingAboveTheServersMRU sends a packet one octet
// above the server's MRU, with the Don't Fragment flag, and then one that fits.
// The second is the fence: it takes the same path, so the first would be read
// before it.
//
// RFC requirement: RFC1332-2.1-3 negative -- on a PPPoE client interface whose server negotiated an MRU of 1400, Linux refuses with EMSGSIZE the send of an IPv4 packet of 1401 octets with the Don't Fragment flag set, on the MTU Ze set, and the first IPv4 packet that reaches the server is the one of 1400 octets sent after it
//
//ze:guest-root
func TestRFC1332ClientSendsNothingAboveTheServersMRU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	link := dialClientMTU(t)
	_, refused := link.send(clientMTUServerMRU+1, 0xb1, unix.IP_PMTUDISC_DO)
	payload, err := link.send(clientMTUServerMRU, 0xb2, unix.IP_PMTUDISC_DO)
	if err != nil {
		t.Fatalf("send a packet of %d octets: %v", clientMTUServerMRU, err)
	}
	link.requireWhole(clientMTUServerMRU, payload)
	if !errors.Is(refused, unix.EMSGSIZE) {
		t.Fatalf("the send of %d octets answered %v, want EMSGSIZE", clientMTUServerMRU+1, refused)
	}
}

// TestRFC1332ClientFragmentsAboveTheServersMRU sends an IP datagram one octet
// above the server's MRU, without the Don't Fragment flag. Every MTU above 1400
// lets it cross whole.
//
// RFC requirement: RFC1332-2.1-4 positive -- on a PPPoE client interface whose server negotiated an MRU of 1400, Linux fragments a UDP datagram of 1401 octets with its IPv4 header, on the MTU Ze set: it reaches the server as two IPv4 fragments of 1396 and 25 octets that share one Identification, follow each other without a gap and give the payload sent
//
//ze:guest-root
func TestRFC1332ClientFragmentsAboveTheServersMRU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const length = clientMTUServerMRU + 1
	link := dialClientMTU(t)
	payload, err := link.send(length, 0xc1, unix.IP_PMTUDISC_DONT)
	if err != nil {
		t.Fatalf("send a datagram of %d octets: %v", length, err)
	}
	// A fragment that is not the last holds a multiple of eight octets: 1376
	// of the 1381 after the IPv4 header, then the 5 that remain.
	first := link.next()
	if first.length != 1396 {
		t.Fatalf("a datagram of %d octets arrived first as a packet of %d octets, want a fragment of 1396", length, first.length)
	}
	if first.offset != 0 {
		t.Fatalf("the first fragment starts at octet %d, want 0", first.offset)
	}
	if !first.moreFragments {
		t.Fatal("the first fragment has the More Fragments flag clear")
	}
	last := link.next()
	if last.length != 25 {
		t.Fatalf("the second fragment has %d octets, want 25", last.length)
	}
	if last.offset != len(first.payload) {
		t.Fatalf("the second fragment starts at octet %d, want %d", last.offset, len(first.payload))
	}
	if last.moreFragments {
		t.Fatal("the second fragment has the More Fragments flag set")
	}
	if last.identification != first.identification {
		t.Fatalf("the second fragment has Identification %#x, want %#x", last.identification, first.identification)
	}
	link.requirePayload(append(bytes.Clone(first.payload), last.payload...), payload)
}

// TestRFC1332ClientDoesNotFragmentWhatFits sends an IP datagram of exactly the
// server's MRU, without the Don't Fragment flag, so the sender may cut it.
//
// RFC requirement: RFC1332-2.1-4 negative -- on a PPPoE client interface whose server negotiated an MRU of 1400, Linux does not fragment a UDP datagram of 1400 octets with its IPv4 header, on the MTU Ze set: it reaches the server as one packet of 1400 octets with Fragment Offset zero and the Don't Fragment and More Fragments flags clear
//
//ze:guest-root
func TestRFC1332ClientDoesNotFragmentWhatFits(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	link := dialClientMTU(t)
	payload, err := link.send(clientMTUServerMRU, 0xd1, unix.IP_PMTUDISC_DONT)
	if err != nil {
		t.Fatalf("send a datagram of %d octets: %v", clientMTUServerMRU, err)
	}
	if packet := link.requireWhole(clientMTUServerMRU, payload); packet.dontFragment {
		t.Fatal("the packet has the Don't Fragment flag, so Linux had no choice to fragment it")
	}
}

// clientMTULink is one PPPoE client session of Ze. The test is its server: it
// reads the Ethernet link the client dialed over.
type clientMTULink struct {
	t      *testing.T
	ctx    context.Context
	server *pppoeac.Session
}

// clientMTUPacket is one IPv4 packet the server received.
type clientMTUPacket struct {
	length         int // Total Length, header included
	identification uint16
	dontFragment   bool
	moreFragments  bool
	offset         int // octets, not units of eight
	payload        []byte
}

// dialClientMTU starts the client from the operator's configuration, which
// states an MTU of 1450, and plays a server with an MRU of 1400. It returns
// when the client installed its addresses and its default route, which it does
// after it set the MTU. It does not check that MTU: the packets do.
func dialClientMTU(t *testing.T) *clientMTULink {
	t.Helper()
	peer := pppoeac.OpenVeth(t, "zec0", "zea0", 44)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	startPPPoEConfig(t, pppoeOperatorConfig)
	server, err := peer.Accept(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// RFC 1661 Section 6.1: the Maximum-Receive-Unit, then CHAP with MD5 and
	// the Magic-Number.
	options := binary.BigEndian.AppendUint16([]byte{ppp.LCPOptMRU, 4}, clientMTUServerMRU)
	options = append(options, 3, 5, 0xc2, 0x23, 5, 5, 6, 0x10, 0x20, 0x30, 0x40)
	if err := server.LCP(ctx, 70, options, false); err != nil {
		t.Fatal(err)
	}
	if err := server.CHAP(ctx, 80, []byte{1, 3, 5, 7}, "subscriber", "secret"); err != nil {
		t.Fatal(err)
	}
	if err := server.IPCP(ctx, 90, clientMTUServer, clientMTULocal); err != nil {
		t.Fatal(err)
	}
	waitClientMTUAddressed(t, ctx)
	return &clientMTULink{t: t, ctx: ctx, server: server}
}

// waitClientMTUAddressed waits for the addresses and the default route of the
// client. It gives pppoeKernelState the MTU the interface has, whatever it is.
func waitClientMTUAddressed(t *testing.T, ctx context.Context) {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		links, err := netlink.LinkList()
		if err != nil {
			t.Fatal(err)
		}
		last := errors.New("no PPP device")
		for _, link := range links {
			if link.Type() != "ppp" {
				continue
			}
			last = pppoeKernelState(link, clientMTULocal, clientMTUServer, link.Attrs().MTU)
			if last == nil {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the PPPoE client installed no addresses and route: %v: %v", last, ctx.Err())
		case <-tick.C:
		}
	}
}

// send gives Linux one UDP datagram for the server that makes an IPv4 packet of
// length octets, and returns its payload. discover is the IP_MTU_DISCOVER mode:
// IP_PMTUDISC_DO sets the Don't Fragment flag and IP_PMTUDISC_DONT clears it.
// mark makes the payload of each call different.
func (l *clientMTULink) send(length int, mark byte, discover int) ([]byte, error) {
	l.t.Helper()
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() {
		if err := unix.Close(fd); err != nil {
			l.t.Error(err)
		}
	}()
	if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MTU_DISCOVER, discover); err != nil {
		l.t.Fatal(err)
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Addr: clientMTULocal.As4()}); err != nil {
		l.t.Fatalf("bind the address the server assigned: %v", err)
	}
	payload := make([]byte, length-clientMTUIPv4Header-clientMTUUDPHeader)
	for i := range payload {
		payload[i] = mark ^ byte(i) ^ byte(i>>8)
	}
	return payload, unix.Sendto(fd, payload, 0, &unix.SockaddrInet4{Port: clientMTUPort, Addr: clientMTUServer.As4()})
}

// next returns the next IPv4 packet the server receives. The reader answers the
// keepalive of the client, and next passes over the IPv6 packets Linux can send
// by itself on an interface that is up.
func (l *clientMTULink) next() clientMTUPacket {
	l.t.Helper()
	for {
		protocol, information, err := l.server.ReadExpectedPacket(l.ctx)
		if err != nil {
			l.t.Fatalf("no IPv4 packet reached the server: %v", err)
		}
		if protocol == ppp.ProtoIPv6 {
			continue
		}
		if protocol != ppp.ProtoIPv4 {
			l.t.Fatalf("the client sent Protocol %#04x on a session that is up: %x", protocol, information)
		}
		packet, err := parseClientMTUPacket(information)
		if err != nil {
			l.t.Fatal(err)
		}
		return packet
	}
}

// parseClientMTUPacket reads one IPv4 packet (RFC 791 Section 3.1). It must be
// UDP for the server and fill the Information field: the test sends no other.
func parseClientMTUPacket(information []byte) (clientMTUPacket, error) {
	const flagDontFragment, flagMoreFragments, offsetMask = 0x4000, 0x2000, 0x1fff
	if len(information) < clientMTUIPv4Header {
		return clientMTUPacket{}, fmt.Errorf("an Information field of %d octets holds no IPv4 packet", len(information))
	}
	if information[0] != 0x45 {
		return clientMTUPacket{}, fmt.Errorf("the packet starts %#x, want version 4 and a header of 20 octets", information[0])
	}
	if information[9] != unix.IPPROTO_UDP {
		return clientMTUPacket{}, fmt.Errorf("the packet carries IP protocol %d, want UDP", information[9])
	}
	if target := netip.AddrFrom4([4]byte(information[16:20])); target != clientMTUServer {
		return clientMTUPacket{}, fmt.Errorf("the packet is for %s, want %s", target, clientMTUServer)
	}
	length := int(binary.BigEndian.Uint16(information[2:]))
	if length != len(information) {
		return clientMTUPacket{}, fmt.Errorf("the Total Length is %d and the Information field holds %d octets", length, len(information))
	}
	fragment := binary.BigEndian.Uint16(information[6:])
	return clientMTUPacket{
		length:         length,
		identification: binary.BigEndian.Uint16(information[4:]),
		dontFragment:   fragment&flagDontFragment != 0,
		moreFragments:  fragment&flagMoreFragments != 0,
		offset:         int(fragment&offsetMask) * 8,
		payload:        information[clientMTUIPv4Header:],
	}, nil
}

// requireWhole checks that the next IPv4 packet is an unfragmented one of
// length octets that holds payload, and returns it.
func (l *clientMTULink) requireWhole(length int, payload []byte) clientMTUPacket {
	l.t.Helper()
	packet := l.next()
	if packet.moreFragments {
		l.t.Fatalf("a first fragment of %d octets arrived, want one packet of %d octets", packet.length, length)
	}
	if packet.offset != 0 {
		l.t.Fatalf("a fragment at octet %d arrived, want one packet of %d octets", packet.offset, length)
	}
	if packet.length != length {
		l.t.Fatalf("the packet that arrived has %d octets, want %d", packet.length, length)
	}
	l.requirePayload(packet.payload, payload)
	return packet
}

// requirePayload checks that a UDP datagram holds payload and nothing else.
func (l *clientMTULink) requirePayload(datagram, payload []byte) {
	l.t.Helper()
	if len(datagram) < clientMTUUDPHeader {
		l.t.Fatalf("%d octets hold no UDP datagram", len(datagram))
	}
	if port := binary.BigEndian.Uint16(datagram[2:]); port != clientMTUPort {
		l.t.Fatalf("the datagram is for port %d, want %d", port, clientMTUPort)
	}
	if !bytes.Equal(datagram[clientMTUUDPHeader:], payload) {
		l.t.Fatalf("the server received %d octets of payload that differ from the %d sent",
			len(datagram)-clientMTUUDPHeader, len(payload))
	}
}
