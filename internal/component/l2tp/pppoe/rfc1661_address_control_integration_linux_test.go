//go:build integration && linux

// The integration tag: the test opens /dev/ppp, which needs a host grant
// (`ppp-access`) that a user namespace does not give.
//
// Design: docs/architecture/l2tp/bng-5-pppoe.md -- the kernel socket a PPPoE session runs on
// Related: rfc2516_session_code_integration_linux_test.go -- the capture socket and the PPP channel
// Related: dataplane_fixture_linux_test.go -- the stream owner the PPP driver takes
//
// VALIDATES: where the PPP frame starts in an Ethernet frame Ze's PPP driver
// sends on a PPPoE session.
// PREVENTS: an RFC 1661 Section 6.6 claim for PPPoE that rests on L2TP, where
// the kernel adds two octets that PPPoE framing does not have.
package pppoe

import (
	"encoding/binary"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	addressControlLink    = "zepacf0"
	addressControlSession = 0x2345
)

// TestPPPoEFrameHasNoAddressAndControl starts Ze's LCP on a kernel PPPoE
// session and reads the first Ethernet frame at the far end of the link.
//
// Ze's PPP driver builds the Configure-Request and hands it to /dev/ppp from
// the Protocol field on. The kernel builds the PPPoE and Ethernet headers, and
// it is the kernel that puts nothing between them and the Protocol field.
//
// RFC 2516 Section 6: "The frame begins with the PPP Protocol-ID."
func TestPPPoEFrameHasNoAddressAndControl(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC1661-6.6-1 positive -- over PPPoE, whose framing has no Address and Control fields, the LCP Configure-Request Ze sends follows the PPPoE header directly, Protocol field first, and fills the PPPoE LENGTH
	driver := ppp.NewProductionDriver(slog.New(slog.DiscardHandler))
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Stop)

	pair := &netlink.Veth{PeerName: addressControlLink + "p"}
	pair.Name = addressControlLink
	if err := netlink.LinkAdd(pair); err != nil {
		t.Fatalf("create the veth pair: %v", err)
	}
	t.Cleanup(func() { _ = netlink.LinkDel(pair) })
	peer, err := netlink.LinkByName(pair.PeerName)
	if err != nil {
		t.Fatal(err)
	}
	for _, end := range []netlink.Link{pair, peer} {
		if err := netlink.LinkSetUp(end); err != nil {
			t.Fatalf("bring %s up: %v", end.Attrs().Name, err)
		}
	}
	capture := sessionCodeCapture(t, peer.Attrs().Index)
	session, err := pppoeCreate(addressControlLink, addressControlSession, [EthALen]byte(peer.Attrs().HardwareAddr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	addressControlStartLCP(t, driver, sessionCodeChannel(t, int(session.Fd())))

	payload := addressControlPayload(t, capture)
	if len(payload) < 6 {
		t.Fatalf("the PPPoE payload %x is too short for an LCP packet", payload)
	}
	if protocol := binary.BigEndian.Uint16(payload); protocol != ppp.ProtoLCP {
		t.Fatalf("the PPPoE payload starts %x, want the LCP Protocol field c021", payload[:2])
	}
	if payload[2] != ppp.LCPConfigureRequest {
		t.Fatalf("LCP Code = %d, want a Configure-Request", payload[2])
	}
	if length := int(binary.BigEndian.Uint16(payload[4:])); length != len(payload)-2 {
		t.Fatalf("the LCP Length is %d and the PPPoE payload holds %d octets after the Protocol field", length, len(payload)-2)
	}
}

// addressControlStartLCP gives the driver a copy of the channel's descriptor,
// which stays the caller's, and starts LCP on it.
func addressControlStartLCP(t *testing.T, driver *ppp.Driver, channel int) {
	t.Helper()
	control, err := unix.Dup(channel)
	if err != nil {
		t.Fatal(err)
	}
	unit, err := unix.Open(os.DevNull, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(errors.Join(err, unix.Close(control)))
	}
	frames, handle := fixtureSyntheticSession(t, control, unit, ppp.SessionIdentity{InterfaceName: "ppp0", NativeIndex: 1})
	subscriberID := pppoeSessionID(1, addressControlSession)
	attempt, err := ppp.NewSessionAttempt(subscriberID, handle)
	if err != nil {
		t.Fatal(err)
	}
	driver.SessionsIn() <- ppp.StartSession{
		LCP:          testLCPConfig(),
		SubscriberID: subscriberID, Attempt: attempt,
		SessionID: addressControlSession, Frames: frames, Dataplane: handle,
		LNSMode: true, PPPoE: true, MaxMRU: 1492,
	}
}

// addressControlPayload returns what the next session frame carries after its
// PPPoE header, as many octets as the LENGTH field counts.
func addressControlPayload(t *testing.T, fd int) []byte {
	t.Helper()
	const headers = 14 + 6 // Ethernet, then PPPoE
	buf := make([]byte, 2048)
	deadline := time.Now().Add(sessionCodeWait)
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err == nil {
			buf = buf[:n]
			break
		}
		if !errors.Is(err, unix.EAGAIN) {
			t.Fatalf("read the packet socket: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no PPPoE session frame inside %s", sessionCodeWait)
		}
		time.Sleep(2 * time.Millisecond)
	}
	if len(buf) < headers {
		t.Fatalf("a %d-octet frame holds no PPPoE header", len(buf))
	}
	if id := binary.BigEndian.Uint16(buf[16:18]); id != addressControlSession {
		t.Fatalf("SESSION_ID = %#x, want %#x", id, addressControlSession)
	}
	length := int(binary.BigEndian.Uint16(buf[18:20]))
	if len(buf) < headers+length {
		t.Fatalf("LENGTH = %d and the frame holds %d octets after its PPPoE header", length, len(buf)-headers)
	}
	return buf[headers : headers+length]
}
