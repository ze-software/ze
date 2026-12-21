//go:build integration && linux

// The integration tag: the test opens /dev/ppp, which needs a host grant
// (`ppp-access`) that a user namespace does not give.
//
// Design: docs/architecture/wire/l2tp.md -- the L2TPv2 header of a data message
// Related: rfc2661_data_nr_integration_linux_test.go -- dataNrSessionSocket, the session LCP runs on here
// Related: ppp_session_fixture_linux_test.go -- the stream owner the PPP driver takes
//
// VALIDATES: the Address and Control octets in front of the PPP frames that
// leave on an L2TP session, before and after the peer negotiated ACFC.
// PREVENTS: an RFC 1661 Section 6.6 claim that rests on what Ze writes to
// /dev/ppp, where those two octets are not visible.
package l2tp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	acfcTunnel      = 4100
	acfcUnknownCode = 99 // no LCP Code of RFC 1661 Section 5
)

// TestPPPFramesKeepAddressAndControl runs Ze's LCP over a kernel L2TP session
// against a peer the test plays, and reads the L2TP datagrams that peer gets.
//
// Ze's own code is the PPP driver: it negotiates LCP, acknowledges the peer's
// ACFC option and answers the peer. It hands each frame to /dev/ppp from the
// Protocol field on. The kernel puts 0xFF 0x03 in front of it, so those two
// octets are the kernel's work. The /dev/ppp descriptor is attached here with
// the two ioctls Ze's session setup uses, and no PPP unit exists, because LCP
// runs on the channel alone.
func TestPPPFramesKeepAddressAndControl(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC1661-6.6-1 positive -- over L2TP, the first frame Ze sends, before any option is negotiated, starts with Address 0xFF and Control 0x03, and so does every later one the peer receives
	// RFC requirement: RFC1661-6.6-2 positive -- over L2TP, the LCP Configure-Ack that accepts the peer's ACFC option, and the Echo-Reply and Code-Reject Ze sends after it, all start with 0xFF 0x03
	if res := l2tpSessionProbe(); res.State != kernelcap.StatePresent {
		t.Fatalf("this test needs PPPoL2TP: %s (%v)", res.State, res.Reason)
	}
	// This cleanup is registered first, so it runs last. The driver's reader
	// blocks on /dev/ppp until the session's socket closes and its channel goes.
	driver := ppp.NewProductionDriver(discardLogger())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)
	fd, to, session := dataNrSessionSocket(t, acfcTunnel, false)
	peer := &acfcPeer{t: t, fd: fd, to: to}
	acfcStartLCP(t, driver, session)

	request := peer.next(time.Now().Add(dataNrWait))
	if request[0] != ppp.LCPConfigureRequest {
		t.Fatalf("Ze's first LCP packet is %x, want a Configure-Request", request)
	}
	peer.acknowledge(request)

	acfc := []byte{ppp.LCPOptACFC, 2}
	peer.send(acfcPacket(ppp.LCPConfigureRequest, 0x31, acfc...))
	ack := peer.await(ppp.LCPConfigureAck)
	if want := acfcPacket(ppp.LCPConfigureAck, 0x31, acfc...); !bytes.Equal(ack, want) {
		t.Fatalf("Ze answered the ACFC request with %x, want the Configure-Ack %x", ack, want)
	}

	peer.send(acfcPacket(ppp.LCPEchoRequest, 0x32, 0, 0, 0, 0))
	if reply := peer.await(ppp.LCPEchoReply); reply[1] != 0x32 {
		t.Fatalf("Echo-Reply Identifier = %#x, want 0x32", reply[1])
	}
	unknown := acfcPacket(acfcUnknownCode, 0x33)
	peer.send(unknown)
	if reject := peer.await(ppp.LCPCodeReject); !bytes.Equal(reject[4:], unknown) {
		t.Fatalf("Code-Reject carries %x, want the rejected packet %x", reject[4:], unknown)
	}
}

// acfcStartLCP attaches a /dev/ppp descriptor to the session's PPP channel and
// gives it to the driver, which starts LCP. Authentication is never answered,
// so the session stays in the phase where it only serves LCP.
func acfcStartLCP(t *testing.T, driver *ppp.Driver, session int) {
	t.Helper()
	index, err := unix.IoctlGetInt(session, unix.PPPIOCGCHAN)
	if err != nil {
		t.Fatalf("read the session's PPP channel: %v", err)
	}
	channel, err := unix.Open("/dev/ppp", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("open /dev/ppp: %v; this host must let the test's user open it", err)
	}
	if err := unix.IoctlSetPointerInt(channel, unix.PPPIOCATTCHAN, index); err != nil {
		t.Fatalf("attach to PPP channel %d: %v", index, errors.Join(err, unix.Close(channel)))
	}
	unit, err := unix.Open(os.DevNull, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(errors.Join(err, unix.Close(channel)))
	}
	frames, owner, err := ownedProtocolSessionFixture(
		pppkernel.SessionConfig{ChanFD: channel, UnitFD: unit}, protocolFixtureIdentity("ppp0", 1))
	if err != nil {
		t.Fatal(err)
	}
	birth := newFixtureBirth(t)
	attempt, err := ppp.NewSessionAttempt(birth.String(), owner)
	if err != nil {
		t.Fatal(errors.Join(err, owner.Close()))
	}
	driver.SessionsIn() <- ppp.StartSession{
		LCP:      testLCPConfig(),
		TunnelID: acfcTunnel, SessionID: dataNrSession,
		L2TPBirth: birth, SubscriberID: birth.String(),
		Attempt: attempt,
		Frames:  frames, Dataplane: owner,
		LNSMode: true,
	}
}

// acfcPeer is the far end of the L2TP session: a UDP socket that speaks LCP.
// It checks the Address and Control octets of every frame it receives.
type acfcPeer struct {
	t  *testing.T
	fd int
	to unix.Sockaddr
	ns uint16
}

// acfcPacket builds one LCP packet (RFC 1661 Section 5): Code, Identifier,
// Length, Data.
func acfcPacket(code, identifier uint8, data ...byte) []byte {
	packet := make([]byte, 4, 4+len(data))
	packet[0], packet[1] = code, identifier
	binary.BigEndian.PutUint16(packet[2:], uint16(4+len(data)))
	return append(packet, data...)
}

// send sends one LCP packet to Ze, with its Address and Control octets.
func (p *acfcPeer) send(packet []byte) {
	p.t.Helper()
	frame := append([]byte{0xc0, 0x21}, packet...)
	if err := unix.Sendto(p.fd, dataNrMessage(acfcTunnel, p.ns, 0, frame), 0, p.to); err != nil {
		p.t.Fatalf("send LCP packet %x: %v", packet, err)
	}
	p.ns++
}

// acknowledge answers one Configure-Request of Ze's with all its options.
func (p *acfcPeer) acknowledge(request []byte) {
	p.t.Helper()
	p.send(acfcPacket(ppp.LCPConfigureAck, request[1], request[4:]...))
}

// await returns the next LCP packet with the given Code. A Configure-Request Ze
// sent again before it read its answer is acknowledged again.
func (p *acfcPeer) await(code uint8) []byte {
	p.t.Helper()
	deadline := time.Now().Add(dataNrWait)
	for {
		packet := p.next(deadline)
		if packet[0] == code {
			return packet
		}
		if packet[0] == ppp.LCPConfigureRequest {
			p.acknowledge(packet)
		}
	}
}

// next returns the LCP packet of the next L2TP data message, after it checked
// the Address and Control octets in front of the Protocol field.
func (p *acfcPeer) next(deadline time.Time) []byte {
	p.t.Helper()
	buf := make([]byte, 2048)
	for {
		n, _, err := unix.Recvfrom(p.fd, buf, unix.MSG_DONTWAIT)
		if err == nil {
			return p.lcpPacket(buf[:n])
		}
		if !errors.Is(err, unix.EAGAIN) {
			p.t.Fatalf("read the peer's socket: %v", err)
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("no L2TP data message inside %s", dataNrWait)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// lcpPacket reads one L2TPv2 data message (RFC 2661 Section 3.1): flags and
// version, an optional Length, Tunnel ID, Session ID, optional Ns and Nr, then
// the PPP frame.
func (p *acfcPeer) lcpPacket(message []byte) []byte {
	p.t.Helper()
	const (
		flagControl  = 0x8000
		flagLength   = 0x4000
		flagSequence = 0x0800
		flagOffset   = 0x0200
	)
	if len(message) < 8 {
		p.t.Fatalf("a %d-octet datagram holds no L2TP data message", len(message))
	}
	flags := binary.BigEndian.Uint16(message)
	if flags&(flagControl|flagOffset) != 0 {
		p.t.Fatalf("L2TP flags = %#x, want a data message without an Offset field", flags)
	}
	at := 2
	if flags&flagLength != 0 {
		at += 2
	}
	if id := binary.BigEndian.Uint16(message[at:]); id != acfcTunnel {
		p.t.Fatalf("Tunnel ID = %d, want %d", id, acfcTunnel)
	}
	if id := binary.BigEndian.Uint16(message[at+2:]); id != dataNrSession {
		p.t.Fatalf("Session ID = %d, want %d", id, dataNrSession)
	}
	at += 4
	if flags&flagSequence != 0 {
		at += 4
	}
	if len(message) < at+8 {
		p.t.Fatalf("the data message %x is too short for an LCP packet", message)
	}
	frame := message[at:]
	if !bytes.Equal(frame[:4], []byte{0xff, 0x03, 0xc0, 0x21}) {
		p.t.Fatalf("the PPP frame starts %x, want Address ff, Control 03 and Protocol c021", frame[:4])
	}
	return bytes.Clone(frame[4:])
}
