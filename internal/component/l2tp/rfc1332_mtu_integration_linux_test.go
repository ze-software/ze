//go:build integration && linux

// The integration tag: the tests open /dev/ppp, which needs a host grant
// (`ppp-access`) that a user namespace does not give. In the record guest the
// node is root's alone, so each test carries the guest-root directive.
//
// Design: docs/architecture/l2tp/README.md -- an LNS session, from the kernel worker to the PPP driver
// Related: reactor_kernel.go -- handleKernelSuccess, which hands the session to the driver in the daemon
// Related: rfc1661_address_control_integration_linux_test.go -- acfcPacket, the LCP packet builder
// Related: ppp/rfc1332_mtu_test.go -- the MTU Ze asks for, read on a fake interface
//
// VALIDATES: the length of the IPv4 packets that leave a PPP interface of Ze,
// read at the far end of an L2TP session, against the MRU that end negotiated.
// PREVENTS: an RFC 1332 Section 2.1 claim that rests on the MTU Ze asks for,
// with no IP packet sent.
package l2tp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	mtuWireTunnel     = 4200
	mtuWirePeerMRU    = 1400
	mtuWirePort       = 32123
	mtuWireWait       = 15 * time.Second
	mtuWireIPv4Header = 20
	mtuWireUDPHeader  = 8
)

var (
	mtuWireLocal = [4]byte{192, 0, 2, 1}
	mtuWirePeer  = [4]byte{192, 0, 2, 2}
)

// TestRFC1332DefaultMRUCarries1500Whole sends one IP datagram to a peer whose
// LCP Configure-Request holds no MRU option.
//
// RFC 1661 Section 6.1: "The default value is 1500 octets."
//
// RFC requirement: RFC1332-2.1-3 positive -- over L2TP, a UDP datagram that makes an IPv4 packet of 1500 octets, sent to a peer that proposed no MRU, arrives as one packet of 1500 octets that fills the Information field and holds the payload sent
//
//ze:guest-root
func TestRFC1332DefaultMRUCarries1500Whole(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	link := newMTUWire(t)
	link.open()
	payload, err := link.send(1500, 0xa1, unix.IP_PMTUDISC_DONT)
	if err != nil {
		t.Fatalf("send a datagram of 1500 octets: %v", err)
	}
	link.requireWhole(1500, payload)
}

// TestRFC1332NothingAboveNegotiatedMRUIsSent sends a packet one octet above the
// peer's MRU, with the Don't Fragment flag, and then one that fits. The second
// is the fence: it takes the same path, so the first would be read before it.
//
// RFC requirement: RFC1332-2.1-3 negative -- over L2TP, with a peer MRU of 1400, Linux refuses with EMSGSIZE the send of an IPv4 packet of 1401 octets with the Don't Fragment flag set, on the MTU Ze set, and the first packet that reaches the peer is the one of 1400 octets sent after it
//
//ze:guest-root
func TestRFC1332NothingAboveNegotiatedMRUIsSent(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	link := newMTUWire(t)
	link.open(mtuWireMRUOption(mtuWirePeerMRU)...)
	_, refused := link.send(mtuWirePeerMRU+1, 0xb1, unix.IP_PMTUDISC_DO)
	payload, err := link.send(mtuWirePeerMRU, 0xb2, unix.IP_PMTUDISC_DO)
	if err != nil {
		t.Fatalf("send a packet of %d octets: %v", mtuWirePeerMRU, err)
	}
	link.requireWhole(mtuWirePeerMRU, payload)
	if !errors.Is(refused, unix.EMSGSIZE) {
		t.Fatalf("the send of %d octets answered %v, want EMSGSIZE", mtuWirePeerMRU+1, refused)
	}
}

// TestRFC1332LinuxFragmentsAboveNegotiatedMRU sends an IP datagram one octet
// above the peer's MRU, without the Don't Fragment flag. Every MTU above 1400
// lets it cross whole.
//
// RFC requirement: RFC1332-2.1-4 positive -- over L2TP, with a peer MRU of 1400, Linux fragments a UDP datagram of 1401 octets with its IPv4 header, on the MTU Ze set: it reaches the peer as two IPv4 fragments of 1396 and 25 octets that share one Identification, follow each other without a gap and give the payload sent
//
//ze:guest-root
func TestRFC1332LinuxFragmentsAboveNegotiatedMRU(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const length = mtuWirePeerMRU + 1
	link := newMTUWire(t)
	link.open(mtuWireMRUOption(mtuWirePeerMRU)...)
	payload, err := link.send(length, 0xc1, unix.IP_PMTUDISC_DONT)
	if err != nil {
		t.Fatalf("send a datagram of %d octets: %v", length, err)
	}

	var datagram []byte
	var identification uint16
	var lengths []int
	for last := false; !last; {
		packet := link.next()
		if packet.length > mtuWirePeerMRU {
			t.Fatalf("an IP packet of %d octets reached a peer with an MRU of %d", packet.length, mtuWirePeerMRU)
		}
		if packet.offset != len(datagram) {
			t.Fatalf("fragment %d starts at octet %d, want %d", len(lengths), packet.offset, len(datagram))
		}
		if len(lengths) == 0 {
			identification = packet.identification
		}
		if packet.identification != identification {
			t.Fatalf("fragment %d has Identification %#x, want %#x", len(lengths), packet.identification, identification)
		}
		datagram = append(datagram, packet.payload...)
		lengths = append(lengths, packet.length)
		last = !packet.moreFragments
	}
	// A fragment that is not the last holds a multiple of eight octets: 1376
	// of the 1381 after the IPv4 header, then the 5 that remain.
	if want := []int{1396, 25}; !slices.Equal(lengths, want) {
		t.Fatalf("a datagram of %d octets arrived in packets of %v octets, want %v", length, lengths, want)
	}
	link.requirePayload(datagram, payload)
}

// TestRFC1332DatagramThatFitsIsNotFragmented sends an IP datagram of exactly
// the peer's MRU, without the Don't Fragment flag, so the sender may cut it.
//
// RFC requirement: RFC1332-2.1-4 negative -- over L2TP, with a peer MRU of 1400, Linux does not fragment a UDP datagram of 1400 octets with its IPv4 header, on the MTU Ze set: it reaches the peer as one packet of 1400 octets with Fragment Offset zero and the Don't Fragment and More Fragments flags clear
//
//ze:guest-root
func TestRFC1332DatagramThatFitsIsNotFragmented(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	link := newMTUWire(t)
	link.open(mtuWireMRUOption(mtuWirePeerMRU)...)
	payload, err := link.send(mtuWirePeerMRU, 0xd1, unix.IP_PMTUDISC_DONT)
	if err != nil {
		t.Fatalf("send a datagram of %d octets: %v", mtuWirePeerMRU, err)
	}
	if packet := link.requireWhole(mtuWirePeerMRU, payload); packet.dontFragment {
		t.Fatal("the packet has the Don't Fragment flag, so Linux had no choice to fragment it")
	}
}

// mtuWire is one L2TP session with a PPP interface of Ze at one end. The other
// end is the peer, a UDP socket that speaks LCP and IPCP and reads what Linux
// sends on the interface.
type mtuWire struct {
	t      *testing.T
	driver *ppp.Driver
	fd     int
	to     unix.Sockaddr
	ns     uint16
}

// mtuWirePacket is one IPv4 packet the peer received.
type mtuWirePacket struct {
	length         int // Total Length, header included
	identification uint16
	dontFragment   bool
	moreFragments  bool
	offset         int // octets, not units of eight
	payload        []byte
}

// newMTUWire builds the session as the daemon does. The kernel worker creates
// the tunnel, the session and the PPP unit, and the PPP driver takes the unit
// over. Only the reactor is not here: the StartSession below holds the fields
// handleKernelSuccess fills for an LNS that asks for no authentication, with
// IPv6CP off.
func newMTUWire(t *testing.T) *mtuWire {
	t.Helper()
	if res := l2tpSessionProbe(); res.State != kernelcap.StatePresent {
		t.Fatalf("this test needs PPPoL2TP: %s (%v)", res.State, res.Reason)
	}
	listener, listenerAddress := dataNrUDPSocket(t)
	peer, peerAddress := dataNrUDPSocket(t)
	remote := netip.AddrPortFrom(netip.AddrFrom4(peerAddress.Addr), uint16(peerAddress.Port))
	backend := kernelCounterNativeBackend(t)

	failures := make(chan kernelSetupFailed, 1)
	successes := make(chan kernelSetupSucceeded, 1)
	worker, err := newSubsystemKernelWorker(failures, successes, discardLogger(),
		func() (pppkernel.InterfaceOperations, error) { return backend, nil })
	if err != nil {
		t.Fatal(err)
	}
	worker.Start()
	t.Cleanup(func() {
		worker.Stop()
		worker.teardownAll()
		if err := worker.pendingCleanup(); err != nil {
			t.Errorf("release the kernel session: %v", err)
		}
	})
	// Registered after the worker, so it runs first: the driver closes the PPP
	// unit and its channel before the worker closes the session's socket.
	driver := ppp.NewProductionDriver(discardLogger())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)

	session := newFixtureL2TPSession(t, &L2TPSession{localSID: dataNrSession, remoteSID: dataNrSession})
	worker.Enqueue(kernelSetupEvent{
		localTID: mtuWireTunnel, remoteTID: mtuWireTunnel, peerAddr: remote,
		localSID: dataNrSession, remoteSID: dataNrSession,
		session: session, socketFD: listener, lnsMode: true,
	})
	var ready kernelSetupSucceeded
	select {
	case ready = <-successes:
	case failure := <-failures:
		t.Fatalf("the kernel worker built no PPP interface: %v", failure.err)
	case <-time.After(mtuWireWait):
		t.Fatalf("the kernel worker answered nothing inside %s", mtuWireWait)
	}
	transfer, current, err := worker.preparePPPTransfer(ready, backend)
	if err != nil {
		t.Fatal(err)
	}
	if !current {
		t.Fatal("the kernel worker no longer owns the session it built")
	}
	config, claimed := worker.takePPPConfig(ready, transfer)
	if !claimed {
		t.Fatal("the kernel worker refused to hand its PPP unit over")
	}
	frames, dataplane, err := pppkernel.NewSession(config)
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := ppp.NewSessionAttempt(session.SubscriberID(), dataplane)
	if err != nil {
		t.Fatal(errors.Join(err, dataplane.Close()))
	}
	driver.SessionsIn() <- ppp.StartSession{
		LCP:      testLCPConfig(),
		TunnelID: mtuWireTunnel, SessionID: dataNrSession,
		SubscriberID: session.SubscriberID(), L2TPBirth: session.Birth(),
		Attempt: attempt, Frames: frames, Dataplane: dataplane,
		LNSMode: true, PeerAddr: remote,
		MaxMRU:        DefaultMRU,
		DisableIPv6CP: true,
		// Longer than the test, so no Echo-Request stands between IP packets.
		EchoInterval: time.Minute,
	}
	return &mtuWire{t: t, driver: driver, fd: peer, to: listenerAddress}
}

// mtuWireMRUOption is the LCP Maximum-Receive-Unit option (RFC 1661 Section
// 6.1): Type, Length, and the MRU in two octets.
func mtuWireMRUOption(mru uint16) []byte {
	return binary.BigEndian.AppendUint16([]byte{ppp.LCPOptMRU, 4}, mru)
}

// open plays the peer's side of LCP and IPCP until Ze reports the session up,
// which it does after it set the MTU and brought the interface up. lcpOptions
// is all that the peer's LCP Configure-Request holds.
func (l *mtuWire) open(lcpOptions ...byte) {
	l.t.Helper()
	proposals := map[uint16][]byte{
		ppp.ProtoLCP:  lcpOptions,
		ppp.ProtoIPCP: append([]byte{ppp.IPCPOptIPAddress, 6}, mtuWirePeer[:]...),
	}
	proposed := make(map[uint16]bool, len(proposals))
	// After 3 seconds without an answer Ze repeats its LCP Configure-Request
	// unchanged, Identifier included. The answer to the first one is then on
	// its way, and loopback loses nothing. A second Configure-Ack would match
	// too, and one that arrives in Opened makes Ze negotiate again. So a
	// repeat is passed over. A request that differs is answered.
	answered := make(map[uint16][]byte, len(proposals))
	deadline := time.Now().Add(mtuWireWait)
	for !l.serveDriver() {
		if time.Now().After(deadline) {
			l.t.Fatalf("the PPP session did not come up inside %s", mtuWireWait)
		}
		protocol, information, ok := l.receive()
		if !ok {
			time.Sleep(2 * time.Millisecond) // the gap between two reads, not a proof
			continue
		}
		if protocol == ppp.ProtoIPv6 {
			continue // Linux can send one between interface up and the event.
		}
		proposal, known := proposals[protocol]
		if !known {
			l.t.Fatalf("Ze sent Protocol %#04x before the session was up: %x", protocol, information)
		}
		if len(information) < 4 {
			l.t.Fatalf("Ze sent a control packet of %d octets", len(information))
		}
		const identifier = 0x51
		switch information[0] {
		case ppp.LCPConfigureRequest:
			if bytes.Equal(information, answered[protocol]) {
				continue
			}
			answered[protocol] = information
			l.control(protocol, acfcPacket(ppp.LCPConfigureAck, information[1], information[4:]...))
			if !proposed[protocol] {
				proposed[protocol] = true
				l.control(protocol, acfcPacket(ppp.LCPConfigureRequest, identifier, proposal...))
			}
		case ppp.LCPConfigureAck:
			if want := acfcPacket(ppp.LCPConfigureAck, identifier, proposal...); !bytes.Equal(information, want) {
				l.t.Fatalf("Ze acknowledged %x, want %x", information, want)
			}
		default:
			l.t.Fatalf("Ze answered Protocol %#04x with %x, want a Configure-Ack", protocol, information)
		}
	}
}

// serveDriver answers what the driver asked since the last call, as the
// reactor, the auth handler and the address pool do in the daemon. It reports
// whether the session is up.
func (l *mtuWire) serveDriver() bool {
	l.t.Helper()
	for {
		select {
		case event := <-l.driver.EventsOut():
			switch event := event.(type) {
			case ppp.EventSessionIPAssigned:
				event.Acknowledge()
			case ppp.EventSessionUp:
				return true
			case ppp.EventSessionDown:
				l.t.Fatalf("the PPP session ended: %s", event.Reason)
			case ppp.EventSessionRejected:
				l.t.Fatalf("the PPP driver refused the session: %s", event.Reason)
			}
		case event := <-l.driver.AuthEventsOut():
			if request, ok := event.(ppp.EventAuthRequest); ok {
				if err := l.driver.AuthResponse(request, true, "", nil); err != nil {
					l.t.Fatal(err)
				}
			}
		case event := <-l.driver.IPEventsOut():
			if request, ok := event.(ppp.EventIPRequest); ok {
				if err := l.driver.IPResponse(request, ppp.IPResponseArgs{
					Accept: true, Family: request.Family,
					Local: netip.AddrFrom4(mtuWireLocal), Peer: netip.AddrFrom4(mtuWirePeer),
				}); err != nil {
					l.t.Fatal(err)
				}
			}
		default:
			return false
		}
	}
}

// control sends one control packet to Ze.
func (l *mtuWire) control(protocol uint16, packet []byte) {
	l.t.Helper()
	frame := append(binary.BigEndian.AppendUint16(nil, protocol), packet...)
	if err := unix.Sendto(l.fd, dataNrMessage(mtuWireTunnel, l.ns, 0, frame), 0, l.to); err != nil {
		l.t.Fatalf("send Protocol %#04x: %v", protocol, err)
	}
	l.ns++
}

// receive returns the Protocol and the Information field of the next PPP frame
// Ze sent, and false when none is there. The frame is in an L2TPv2 data message
// (RFC 2661 Section 3.1), after its Address and Control octets.
func (l *mtuWire) receive() (protocol uint16, information []byte, ok bool) {
	l.t.Helper()
	const (
		flagControl  = 0x8000
		flagLength   = 0x4000
		flagSequence = 0x0800
		flagOffset   = 0x0200
	)
	buf := make([]byte, 4096)
	n, _, err := unix.Recvfrom(l.fd, buf, unix.MSG_DONTWAIT)
	if errors.Is(err, unix.EAGAIN) {
		return 0, nil, false
	}
	if err != nil {
		l.t.Fatalf("read the peer's socket: %v", err)
	}
	message := buf[:n]
	if len(message) < 2 {
		l.t.Fatalf("a %d-octet datagram holds no L2TP data message", len(message))
	}
	flags := binary.BigEndian.Uint16(message)
	if flags&(flagControl|flagOffset) != 0 {
		l.t.Fatalf("L2TP flags = %#x, want a data message without an Offset field", flags)
	}
	at := 2 + 4 // flags and version, Tunnel ID, Session ID
	if flags&flagLength != 0 {
		at += 2
	}
	if flags&flagSequence != 0 {
		at += 4
	}
	if len(message) < at+4 {
		l.t.Fatalf("the data message %x is too short for a PPP frame", message)
	}
	if !bytes.Equal(message[at:at+2], []byte{0xff, 0x03}) {
		l.t.Fatalf("the PPP frame starts %x, want Address ff and Control 03", message[at:at+2])
	}
	return binary.BigEndian.Uint16(message[at+2:]), message[at+4:], true
}

// send gives Linux one UDP datagram for the peer that makes an IPv4 packet of
// length octets, and returns its payload. discover is the IP_MTU_DISCOVER mode:
// IP_PMTUDISC_DO sets the Don't Fragment flag and IP_PMTUDISC_DONT clears it.
// mark makes the payload of each call different.
func (l *mtuWire) send(length int, mark byte, discover int) ([]byte, error) {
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
	if err := unix.Bind(fd, &unix.SockaddrInet4{Addr: mtuWireLocal}); err != nil {
		l.t.Fatalf("bind Ze's address of the PPP interface: %v", err)
	}
	payload := make([]byte, length-mtuWireIPv4Header-mtuWireUDPHeader)
	for i := range payload {
		payload[i] = mark ^ byte(i) ^ byte(i>>8)
	}
	return payload, unix.Sendto(fd, payload, 0, &unix.SockaddrInet4{Port: mtuWirePort, Addr: mtuWirePeer})
}

// next returns the next IPv4 packet the peer receives. It passes over control
// packets, which a repeated LCP or IPCP packet of Ze's can leave on the socket.
func (l *mtuWire) next() mtuWirePacket {
	l.t.Helper()
	deadline := time.Now().Add(mtuWireWait)
	for {
		if time.Now().After(deadline) {
			l.t.Fatalf("no IP packet reached the peer inside %s", mtuWireWait)
		}
		protocol, information, ok := l.receive()
		if !ok {
			time.Sleep(2 * time.Millisecond) // the gap between two reads, not a proof
			continue
		}
		if protocol == ppp.ProtoIPv4 {
			return l.parse(information)
		}
	}
}

// parse reads one IPv4 packet (RFC 791 Section 3.1). It must be UDP for the
// peer and fill the Information field: the test sends no other IPv4 packet.
func (l *mtuWire) parse(information []byte) mtuWirePacket {
	l.t.Helper()
	const flagDontFragment, flagMoreFragments, offsetMask = 0x4000, 0x2000, 0x1fff
	if len(information) < mtuWireIPv4Header {
		l.t.Fatalf("an Information field of %d octets holds no IPv4 packet", len(information))
	}
	if information[0] != 0x45 {
		l.t.Fatalf("the packet starts %#x, want version 4 and a header of 20 octets", information[0])
	}
	if information[9] != unix.IPPROTO_UDP {
		l.t.Fatalf("the packet carries IP protocol %d, want UDP", information[9])
	}
	if !bytes.Equal(information[16:20], mtuWirePeer[:]) {
		l.t.Fatalf("the packet is for %v, want %v", information[16:20], mtuWirePeer)
	}
	length := int(binary.BigEndian.Uint16(information[2:]))
	if length != len(information) {
		l.t.Fatalf("Total Length = %d and the Information field holds %d octets", length, len(information))
	}
	fragment := binary.BigEndian.Uint16(information[6:])
	return mtuWirePacket{
		length:         length,
		identification: binary.BigEndian.Uint16(information[4:]),
		dontFragment:   fragment&flagDontFragment != 0,
		moreFragments:  fragment&flagMoreFragments != 0,
		offset:         int(fragment&offsetMask) * 8,
		payload:        information[mtuWireIPv4Header:],
	}
}

// requireWhole checks that the next IPv4 packet is an unfragmented one of
// length octets that holds payload, and returns it.
func (l *mtuWire) requireWhole(length int, payload []byte) mtuWirePacket {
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
func (l *mtuWire) requirePayload(datagram, payload []byte) {
	l.t.Helper()
	if len(datagram) < mtuWireUDPHeader {
		l.t.Fatalf("%d octets hold no UDP datagram", len(datagram))
	}
	if port := binary.BigEndian.Uint16(datagram[2:]); port != mtuWirePort {
		l.t.Fatalf("the datagram is for port %d, want %d", port, mtuWirePort)
	}
	if !bytes.Equal(datagram[mtuWireUDPHeader:], payload) {
		l.t.Fatalf("the peer received %d octets of payload that differ from the %d sent",
			len(datagram)-mtuWireUDPHeader, len(payload))
	}
}
