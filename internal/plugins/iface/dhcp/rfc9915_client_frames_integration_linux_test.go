// Design: docs/features/interfaces.md -- DHCPv6 client lifecycle
// Related: dhcp_shortframe_integration_linux_test.go -- the veth pair the lab is built on
// Related: dhcp_v6_exchange_linux.go -- dialV6Link and v6Identified, reached through the client
//
// VALIDATES: the RFC 9915 requirements the vendored DHCPv6 library meets for
// Ze's client: the ports it uses, and that repeated options stay separate.
// PREVENTS: a library update that breaks one of them unseen, since no Ze code
// writes a port or decodes an option.

//go:build linux

package ifacedhcp

import (
	"bytes"
	"encoding/binary"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv6"
	"github.com/mdlayher/packet"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	// wireRead bounds the wait for one client message: the Solicit waits up to
	// a second of random delay, and a client that failed to open its socket
	// tries again after five.
	wireRead = 15 * time.Second
	// wireSettle bounds the wait for state the client sets up in the kernel or
	// in its resolver registry.
	wireSettle = 10 * time.Second
	// wireIPv6HeaderLen is the fixed IPv6 header, the only one this lab uses.
	wireIPv6HeaderLen = 40
)

var (
	// wireServerIP is the link-local source of every answer the lab writes.
	wireServerIP = net.ParseIP("fe80::547")
	wireLeased   = net.ParseIP("2001:db8:1::50")
	wireStray    = net.ParseIP("2001:db8:1::77")
)

// wireLab is a veth pair with a running DHCPv6 client on one end and a raw
// IPv6 socket on the other.
type wireLab struct {
	t         *testing.T
	zeSide    string
	zeMAC     net.HardwareAddr
	zeAddr    net.IP // the client's link-local address
	conn      *packet.Conn
	client    *DHCPClient
	resolvers *system.Resolvers // where the lease's DNS servers go; it writes no file
}

// wireFrame is one DHCPv6 message the client sent, with its UDP ports.
type wireFrame struct {
	msg                    *dhcpv6.Message
	sourcePort, targetPort uint16
}

// wireStart builds the lab, waits for the client's link-local address to pass
// duplicate address detection, and starts the client.
func wireStart(t *testing.T) *wireLab {
	t.Helper()

	zeSide, _ := sfSetupLab(t)
	zeIfc, err := net.InterfaceByName(zeSide)
	if err != nil {
		t.Fatalf("InterfaceByName(%s): %v", zeSide, err)
	}
	peerSide := strings.Replace(zeSide, "zedhcpz", "zedhcpp", 1)
	peerIfc, err := net.InterfaceByName(peerSide)
	if err != nil {
		t.Fatalf("InterfaceByName(%s): %v", peerSide, err)
	}
	conn, err := packet.Listen(peerIfc, packet.Datagram, unix.ETH_P_IPV6, nil)
	if err != nil {
		t.Fatalf("raw IPv6 socket on %s: %v", peerSide, err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	lab := &wireLab{t: t, zeSide: zeSide, zeMAC: zeIfc.HardwareAddr, conn: conn, resolvers: &system.Resolvers{}}
	lab.await("a usable link-local address on "+zeSide, func() bool {
		for _, addr := range lab.addresses() {
			if addr.IP.IsLinkLocalUnicast() && addr.Flags&unix.IFA_F_TENTATIVE == 0 {
				lab.zeAddr = addr.IP
				return true
			}
		}
		return false
	})

	client, err := newDHCPClient(zeSide, "0", &recordingBus{}, false, true, dHCPConfig{Resolvers: lab.resolvers}, clock.RealClock{})
	if err != nil {
		t.Fatalf("newDHCPClient(%s): %v", zeSide, err)
	}
	if err := client.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(client.Stop)
	lab.client = client
	return lab
}

// await polls until holds answers true.
func (l *wireLab) await(what string, holds func() bool) {
	l.t.Helper()

	deadline := time.Now().Add(wireSettle)
	for !holds() {
		if time.Now().After(deadline) {
			l.t.Fatalf("no %s within %s", what, wireSettle)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// addresses lists the IPv6 addresses of the client's link.
func (l *wireLab) addresses() []netlink.Addr {
	l.t.Helper()

	link, err := netlink.LinkByName(l.zeSide)
	if err != nil {
		l.t.Fatalf("LinkByName(%s): %v", l.zeSide, err)
	}
	addrs, err := netlink.AddrList(link, netlink.FAMILY_V6)
	if err != nil {
		l.t.Fatalf("AddrList(%s): %v", l.zeSide, err)
	}
	return addrs
}

// hasAddress reports whether ip is configured on the client's link.
func (l *wireLab) hasAddress(ip net.IP) bool {
	l.t.Helper()

	return slices.ContainsFunc(l.addresses(), func(addr netlink.Addr) bool { return addr.IP.Equal(ip) })
}

// read returns the next message of type kind the client multicasts, on
// whatever UDP port. Messages of another type are skipped: the client
// retransmits on its own schedule.
func (l *wireLab) read(kind dhcpv6.MessageType) wireFrame {
	l.t.Helper()

	if err := l.conn.SetReadDeadline(time.Now().Add(wireRead)); err != nil {
		l.t.Fatalf("SetReadDeadline: %v", err)
	}
	buf := make([]byte, 2048)
	// The read deadline bounds the loop.
	for {
		n, _, err := l.conn.ReadFrom(buf)
		if err != nil {
			l.t.Fatalf("no %s from the client within %s: %v", kind, wireRead, err)
		}
		frame, ok := wireParse(buf[:n])
		if ok && frame.msg.MessageType == kind {
			return frame
		}
	}
}

// answer builds a message of type kind answering request as server, with the
// Client Identifier of request and options.
func (l *wireLab) answer(request *dhcpv6.Message, kind dhcpv6.MessageType, server dhcpv6.DUID, options ...dhcpv6.Option) *dhcpv6.Message {
	l.t.Helper()

	duid := request.Options.ClientID()
	if duid == nil {
		l.t.Fatalf("%s carries no Client Identifier", request.MessageType)
	}
	return wireMessage(request, kind, server, append([]dhcpv6.Option{dhcpv6.OptClientID(duid)}, options...)...)
}

// wireMessage builds an answer to request that carries server and options, and
// no Client Identifier but one options hold.
func wireMessage(request *dhcpv6.Message, kind dhcpv6.MessageType, server dhcpv6.DUID, options ...dhcpv6.Option) *dhcpv6.Message {
	msg := &dhcpv6.Message{MessageType: kind, TransactionID: request.TransactionID}
	msg.AddOption(dhcpv6.OptServerID(server))
	for _, option := range options {
		msg.AddOption(option)
	}
	return msg
}

// lease is an IA_NA for the client's own IAID, read from request, leasing ip
// with the T1 given and a T2 it never reaches.
func (l *wireLab) lease(request *dhcpv6.Message, t1 time.Duration, ip net.IP) *dhcpv6.OptIANA {
	l.t.Helper()

	asked := request.Options.OneIANA()
	if asked == nil {
		l.t.Fatalf("%s carries no IA_NA", request.MessageType)
	}
	return wireIANA(asked.IaId, t1, ip)
}

func wireIANA(iaid [4]byte, t1 time.Duration, ip net.IP) *dhcpv6.OptIANA {
	ia := &dhcpv6.OptIANA{IaId: iaid, T1: t1, T2: 30 * time.Minute}
	ia.Options.Add(&dhcpv6.OptIAAddress{IPv6Addr: ip, PreferredLifetime: time.Hour, ValidLifetime: 2 * time.Hour})
	return ia
}

// send writes msg to the client's link-local address and UDP port.
func (l *wireLab) send(port uint16, msg *dhcpv6.Message) {
	l.t.Helper()

	frame := wireUDPFrame(l.zeAddr, port, msg.ToBytes())
	if _, err := l.conn.WriteTo(frame, &packet.Addr{HardwareAddr: l.zeMAC}); err != nil {
		l.t.Fatalf("write %s: %v", msg.MessageType, err)
	}
}

// wireParse reads an IPv6 frame as a DHCPv6 message a client multicasts to
// All_DHCP_Relay_Agents_and_Servers.
//
//	octets 0-39   IPv6 header: next header at 6, destination at 24-39
//	octets 40-47  UDP header: source port, destination port, length, checksum
//	octets 48-    DHCPv6 message
func wireParse(frame []byte) (wireFrame, bool) {
	if len(frame) < wireIPv6HeaderLen+sfUDPHeaderLen {
		return wireFrame{}, false
	}
	if frame[6] != unix.IPPROTO_UDP {
		return wireFrame{}, false
	}
	if !net.IP(frame[24:40]).Equal(dhcpv6.AllDHCPRelayAgentsAndServers) {
		return wireFrame{}, false
	}
	udp := frame[wireIPv6HeaderLen:]
	msg, err := dhcpv6.MessageFromBytes(udp[sfUDPHeaderLen:])
	if err != nil {
		return wireFrame{}, false
	}
	return wireFrame{
		msg:        msg,
		sourcePort: binary.BigEndian.Uint16(udp[0:2]),
		targetPort: binary.BigEndian.Uint16(udp[2:4]),
	}, true
}

// wireUDPFrame wraps payload in the headers a server at wireServerIP, port 547,
// sends. IPv6 makes the UDP checksum mandatory, so it is computed.
func wireUDPFrame(target net.IP, port uint16, payload []byte) []byte {
	length := uint16(sfUDPHeaderLen + len(payload))
	udp := make([]byte, sfUDPHeaderLen, int(length)+1)
	binary.BigEndian.PutUint16(udp[0:2], dhcpv6.DefaultServerPort)
	binary.BigEndian.PutUint16(udp[2:4], port)
	binary.BigEndian.PutUint16(udp[4:6], length)
	udp = append(udp, payload...)

	// The pseudo-header: both addresses, the length and the next header, each
	// of the last two in 32 bits. sfChecksum reads whole 16-bit words.
	summed := slices.Concat(wireServerIP, target.To16(), []byte{0, 0, byte(length >> 8), byte(length), 0, 0, 0, unix.IPPROTO_UDP}, udp)
	if len(summed)%2 != 0 {
		summed = append(summed, 0)
	}
	checksum := sfChecksum(summed)
	if checksum == 0 {
		checksum = 0xffff // zero on the wire means no checksum
	}
	binary.BigEndian.PutUint16(udp[6:8], checksum)

	header := make([]byte, wireIPv6HeaderLen, wireIPv6HeaderLen+len(udp))
	header[0] = 0x60 // version 6
	binary.BigEndian.PutUint16(header[4:6], length)
	header[6] = unix.IPPROTO_UDP
	header[7] = 64 // hop limit
	copy(header[8:24], wireServerIP)
	copy(header[24:40], target.To16())
	return append(header, udp...)
}

// TestRFC9915ClientPortsOnVeth reads the UDP ports of a client that takes a
// lease, renews it and releases it.
//
// Method: the Solicit draws two Advertises. The first carries preference 255,
// which a client takes at once, and goes to UDP port 547; the second carries no
// preference and goes to port 546. The Request must name the second server, so
// the client listens on 546 and what reached another port was not read.
func TestRFC9915ClientPortsOnVeth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	lab := wireStart(t)

	solicit := lab.read(dhcpv6.MessageTypeSolicit)
	lab.send(dhcpv6.DefaultServerPort, lab.answer(solicit.msg, dhcpv6.MessageTypeAdvertise, v6ServerB,
		dhcpv6.OptPreference(255), lab.lease(solicit.msg, time.Second, wireStray)))
	lab.send(dhcpv6.DefaultClientPort, lab.answer(solicit.msg, dhcpv6.MessageTypeAdvertise, v6ServerA,
		lab.lease(solicit.msg, time.Second, wireLeased)))

	request := lab.read(dhcpv6.MessageTypeRequest)
	// RFC requirement: RFC9915-7.2-1 positive -- an Advertise sent to the client's UDP port 546 is answered with a Request to the server that sent it.
	// RFC requirement: RFC9915-7.2-1 negative -- an Advertise of preference 255 sent to the client's UDP port 547 instead is not read: the Request does not go to its server.
	if got := request.msg.Options.ServerID(); got == nil || !got.Equal(v6ServerA) {
		t.Fatalf("Request names server %v, want %v, whose Advertise went to port 546", got, v6ServerA)
	}
	// T1 is one second, so the Renew follows the bind.
	lab.send(dhcpv6.DefaultClientPort, lab.answer(request.msg, dhcpv6.MessageTypeReply, v6ServerA,
		lab.lease(request.msg, time.Second, wireLeased)))
	lab.await("leased address on the client's link", func() bool { return lab.hasAddress(wireLeased) })
	renew := lab.read(dhcpv6.MessageTypeRenew)
	// The client sends its Release from Stop, which returns within
	// v6ReleaseBound with no answer; the frame waits in the lab's socket.
	lab.client.Stop()
	release := lab.read(dhcpv6.MessageTypeRelease)

	for _, sent := range []wireFrame{solicit, request, renew, release} {
		// RFC requirement: RFC9915-7.2-3 positive -- the Solicit, the Request, the Renew and the Release the client sends go to UDP destination port 547.
		if sent.targetPort != dhcpv6.DefaultServerPort {
			t.Errorf("%s sent to UDP port %d, want %d", sent.msg.MessageType, sent.targetPort, dhcpv6.DefaultServerPort)
		}
		if sent.sourcePort != dhcpv6.DefaultClientPort {
			t.Errorf("%s sent from UDP port %d, want %d", sent.msg.MessageType, sent.sourcePort, dhcpv6.DefaultClientPort)
		}
	}
}

// TestRFC9915RepeatedOptionsStaySeparateOnVeth answers the Request with options
// that occur twice.
//
// Method: a first Reply splits the client's DUID over two Client Identifier
// options, so only a client that joins their data finds its own DUID and takes
// the Reply. A second Reply names the client once and repeats two other
// options: two DNS Recursive Name Server options with one server each, and two
// IA_NA options, one for the client's IAID and one for another. What the lease
// configures shows what the client read.
func TestRFC9915RepeatedOptionsStaySeparateOnVeth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	lab := wireStart(t)

	solicit := lab.read(dhcpv6.MessageTypeSolicit)
	lab.send(dhcpv6.DefaultClientPort, lab.answer(solicit.msg, dhcpv6.MessageTypeAdvertise, v6ServerA,
		dhcpv6.OptPreference(255), lab.lease(solicit.msg, 20*time.Minute, wireLeased)))
	request := lab.read(dhcpv6.MessageTypeRequest)

	const splitServer, firstServer, secondServer = "2001:db8:53::1", "2001:db8:53::2", "2001:db8:53::3"
	duid := request.msg.Options.ClientID().ToBytes()
	half := len(duid) / 2
	lab.send(dhcpv6.DefaultClientPort, wireMessage(request.msg, dhcpv6.MessageTypeReply, v6ServerA,
		&dhcpv6.OptionGeneric{OptionCode: dhcpv6.OptionClientID, OptionData: duid[:half]},
		&dhcpv6.OptionGeneric{OptionCode: dhcpv6.OptionClientID, OptionData: duid[half:]},
		lab.lease(request.msg, 20*time.Minute, wireStray),
		dhcpv6.OptDNS(net.ParseIP(splitServer))))

	own := lab.lease(request.msg, 20*time.Minute, wireLeased)
	other := wireIANA([4]byte{^own.IaId[0], own.IaId[1], own.IaId[2], own.IaId[3]}, 20*time.Minute, wireStray)
	reply := lab.answer(request.msg, dhcpv6.MessageTypeReply, v6ServerA, own, other,
		dhcpv6.OptDNS(net.ParseIP(firstServer)), dhcpv6.OptDNS(net.ParseIP(secondServer)))
	if repeated := bytes.Count(reply.ToBytes(), []byte{0, byte(dhcpv6.OptionDNSRecursiveNameServer), 0, net.IPv6len}); repeated != 2 {
		t.Fatalf("the Reply carries %d DNS options of one server on the wire, want 2", repeated)
	}
	lab.send(dhcpv6.DefaultClientPort, reply)

	// The resolver registry is the last thing a Reply updates, after the
	// addresses are installed.
	lab.await("DNS server from the lease", func() bool { return len(lab.resolvers.Servers()) > 0 })
	// RFC requirement: RFC9915-21-1 positive -- a Reply whose two Client Identifier options hold the client's DUID in halves is not taken; of two DNS Recursive Name Server options the client uses the servers of the first alone; and of two IA_NA options it configures the address of its own.
	if got := lab.resolvers.Servers(); !slices.Equal(got, []string{firstServer}) {
		t.Errorf("DNS servers = %v, want %s alone, the first option of the second Reply", got, firstServer)
	}
	if !lab.hasAddress(wireLeased) {
		t.Errorf("address %v of the client's IA_NA is not configured", wireLeased)
	}
	if lab.hasAddress(wireStray) {
		t.Errorf("address %v of another IA_NA or of the refused Reply is configured", wireStray)
	}
}
