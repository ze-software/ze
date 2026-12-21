//go:build integration && linux

// The integration tag: the test opens /dev/ppp, which needs a host grant
// (`ppp-access`) that a user namespace does not give.
//
// Design: docs/architecture/l2tp/bng-5-pppoe.md -- the kernel socket a PPPoE session runs on
// Related: kernel_linux.go -- pppoeCreate
package pppoe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

const (
	sessionCodeLink = "zepses0"
	sessionCodeID   = 0x1234
	sessionCodeWait = 5 * time.Second
)

// TestPPPoESessionFrameCodeIsZero sends PPP frames on the socket pppoeCreate
// connects and reads the Ethernet frames on the far end of the link. It sends
// both ways the kernel offers: on the socket, and through the PPP channel a Ze
// session attaches to it, since the kernel builds the PPPoE header separately
// for each.
func TestPPPoESessionFrameCodeIsZero(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC2516-6-1 positive -- every PPPoE session frame sent on the socket pppoeCreate connects, written to the socket or through its PPP channel, carries CODE 0x00 on the wire, with the session's ID and the PPP frame as sent
	pair := &netlink.Veth{PeerName: sessionCodeLink + "p"}
	pair.Name = sessionCodeLink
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

	session, err := pppoeCreate(sessionCodeLink, sessionCodeID, [EthALen]byte(peer.Attrs().HardwareAddr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, mark := range []byte{1, 2} {
		frame := sessionCodeFrame(mark)
		if _, err := session.Write(frame); err != nil {
			t.Fatalf("write a PPP frame to the session socket: %v", err)
		}
		requireSessionFrame(t, capture, frame)
	}

	channel := sessionCodeChannel(t, int(session.Fd()))
	for _, mark := range []byte{3, 4} {
		frame := sessionCodeFrame(mark)
		if _, err := unix.Write(channel, frame); err != nil {
			t.Fatalf("write a PPP frame to the session's channel: %v", err)
		}
		requireSessionFrame(t, capture, frame)
	}
}

// sessionCodeFrame is an LCP Echo-Request holding mark, protocol first.
func sessionCodeFrame(mark byte) []byte {
	return []byte{0xc0, 0x21, 9, mark, 0, 8, mark, mark, mark, mark}
}

// sessionCodeChannel attaches a /dev/ppp descriptor to the socket's channel, the
// two ioctls every kernel PPP session of Ze's starts with.
func sessionCodeChannel(t *testing.T, session int) int {
	t.Helper()
	index, err := unix.IoctlGetInt(session, unix.PPPIOCGCHAN)
	if err != nil {
		t.Fatalf("read the session's PPP channel: %v", err)
	}
	fd, err := unix.Open("/dev/ppp", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("open /dev/ppp: %v; this host must let the test's user open it", err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.IoctlSetPointerInt(fd, unix.PPPIOCATTCHAN, index); err != nil {
		t.Fatalf("attach to PPP channel %d: %v", index, err)
	}
	return fd
}

func sessionCodeCapture(t *testing.T, ifindex int) int {
	t.Helper()
	order := htons(unix.ETH_P_PPP_SES)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, int(order))
	if err != nil {
		t.Fatalf("packet socket: %v", err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Ifindex: ifindex, Protocol: order}); err != nil {
		t.Fatalf("bind the packet socket: %v", err)
	}
	return fd
}

// requireSessionFrame reads the next session frame and checks its PPPoE header
// (RFC 2516 Section 4): VER and TYPE, CODE, SESSION_ID, LENGTH.
func requireSessionFrame(t *testing.T, fd int, payload []byte) {
	t.Helper()
	const header = 14 // the Ethernet header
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
	if len(buf) < header+6 {
		t.Fatalf("a %d-octet frame holds no PPPoE header", len(buf))
	}
	pppoe := buf[header:]
	if pppoe[0] != 0x11 {
		t.Errorf("VER and TYPE = %#x, want 0x11", pppoe[0])
	}
	if pppoe[1] != 0 {
		t.Errorf("CODE = %#x, want 0x00", pppoe[1])
	}
	if id := binary.BigEndian.Uint16(pppoe[2:4]); id != sessionCodeID {
		t.Errorf("SESSION_ID = %#x, want %#x", id, sessionCodeID)
	}
	length := int(binary.BigEndian.Uint16(pppoe[4:6]))
	if length != len(payload) {
		t.Fatalf("LENGTH = %d, want %d", length, len(payload))
	}
	if len(pppoe) < 6+length {
		t.Fatalf("the frame holds %d octets after its PPPoE header, want %d", len(pppoe)-6, length)
	}
	if !bytes.Equal(pppoe[6:6+length], payload) {
		t.Fatalf("the frame carries %x, want %x", pppoe[6:6+length], payload)
	}
}
