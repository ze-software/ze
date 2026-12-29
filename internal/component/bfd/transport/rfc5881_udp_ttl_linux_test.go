//go:build linux

package transport

import (
	"bytes"
	"encoding/binary"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/bfd/api"
)

// VALIDATES: RFC 5881 Section 5 -- a UDP socket with IP_TTL=255 applied
// at Start produces packets whose on-wire TTL is 255, observable via a
// second socket with IP_RECVTTL enabled.
// PREVENTS: regression where Start skips the setsockopt and the kernel
// default TTL (usually 64) is used instead.
//
// RFC requirement: RFC5881-5-1 positive -- after Start the bound single-hop IPv4
// socket reports IP_TTL 255, and a Control packet with the A bit clear, sent
// through a single-hop IPv4 transport, arrives with TTL 255 at a plain UDP socket.
// RFC requirement: RFC5881-5-3 positive -- a Control packet with the A bit set
// and a Simple Password section, sent through a single-hop IPv4 transport,
// arrives with TTL 255 at a plain UDP socket.
func TestUDPSetOutboundTTL255(t *testing.T) {
	u := &UDP{
		Bind: netip.MustParseAddrPort("127.0.0.1:0"),
		Mode: api.SingleHop,
	}
	if err := u.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		if err := u.Stop(); err != nil {
			t.Errorf("Stop: %v", err)
		}
	}()

	// Read the socket option back from the bound fd.
	raw, err := u.conn.SyscallConn()
	if err != nil {
		t.Fatalf("SyscallConn: %v", err)
	}
	var (
		ttl    int
		optErr error
	)
	err = raw.Control(func(fd uintptr) {
		ttl, optErr = unix.GetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_TTL)
	})
	if err != nil {
		t.Fatalf("Control: %v", err)
	}
	if optErr != nil {
		t.Fatalf("GetsockoptInt IP_TTL: %v", optErr)
	}
	if ttl != 255 {
		t.Fatalf("IP_TTL = %d, want 255", ttl)
	}

	// The packets themselves are read too, because the option above says nothing
	// about what Send does with a packet, authenticated or not.
	probe, port := newSourceProbe(t)
	sender := sourceSender(t, port, api.SingleHop)
	for _, c := range []struct {
		name          string
		authenticated bool
	}{{"unauthenticated", false}, {"authenticated", true}} {
		out := Outbound{To: netip.MustParseAddr("127.0.0.1"), Mode: api.SingleHop, Bytes: rfc5881ControlBytes(c.authenticated)}
		if got := sentTTL(t, probe, sender, out); got != 255 {
			t.Fatalf("an %s Control packet left with TTL %d, want 255", c.name, got)
		}
	}
}

// sentTTL sends out through u and answers the TTL the packet reached probe with,
// read from the IP_TTL control message the kernel attaches under IP_RECVTTL.
func sentTTL(t *testing.T, probe *sourceProbe, u *UDP, out Outbound) int {
	t.Helper()
	raw, err := probe.conn.SyscallConn()
	if err != nil {
		t.Fatalf("probe SyscallConn: %v", err)
	}
	var optErr error
	if err := raw.Control(func(fd uintptr) {
		optErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_RECVTTL, 1)
	}); err != nil {
		t.Fatalf("probe Control: %v", err)
	}
	if optErr != nil {
		t.Fatalf("probe IP_RECVTTL: %v", optErr)
	}
	if err := u.Send(out); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := probe.conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("probe read deadline: %v", err)
	}
	buf := make([]byte, 128)
	oob := make([]byte, 64)
	n, oobn, _, _, err := probe.conn.ReadMsgUDP(buf, oob)
	if err != nil {
		t.Fatalf("probe read: %v", err)
	}
	if !bytes.Equal(buf[:n], out.Bytes) {
		t.Fatalf("the probe read %x, want the packet sent, %x", buf[:n], out.Bytes)
	}
	messages, err := unix.ParseSocketControlMessage(oob[:oobn])
	if err != nil {
		t.Fatalf("parse the probe's control messages: %v", err)
	}
	for _, m := range messages {
		if m.Header.Level != unix.IPPROTO_IP || m.Header.Type != unix.IP_TTL {
			continue
		}
		if len(m.Data) < 4 {
			t.Fatalf("the IP_TTL control message holds %d octets, want 4", len(m.Data))
		}
		return int(binary.NativeEndian.Uint32(m.Data))
	}
	t.Fatal("the packet arrived with no IP_TTL control message")
	return 0
}

// VALIDATES: RFC 5881 Section 5 -- a UDP socket with IP_RECVTTL enabled
// surfaces the received TTL on Inbound.TTL. A test helper sends a packet
// from an ephemeral sender socket (which inherits the kernel default
// TTL, 64 on Linux) and the BFD transport's RX channel delivers an
// Inbound with TTL=64.
// PREVENTS: regression where readLoop hard-codes Inbound.TTL=0 or fails
// to parse the IP_TTL control message.
func TestUDPRecvTTLExtraction(t *testing.T) {
	u := &UDP{
		Bind: netip.MustParseAddrPort("127.0.0.1:0"),
		Mode: api.SingleHop,
	}
	if err := u.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		if err := u.Stop(); err != nil {
			t.Errorf("Stop: %v", err)
		}
	}()

	// Resolve the bound port so the sender knows where to send.
	localAddr, ok := u.conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("LocalAddr type = %T, want *net.UDPAddr", u.conn.LocalAddr())
	}

	sender, err := net.DialUDP("udp4", nil, localAddr)
	if err != nil {
		t.Fatalf("DialUDP: %v", err)
	}
	defer func() { _ = sender.Close() }()

	payload := bytes.Repeat([]byte{0xAB}, 24)
	if _, err := sender.Write(payload); err != nil {
		t.Fatalf("sender Write: %v", err)
	}

	select {
	case in := <-u.rx:
		defer in.Release()
		if !bytes.Equal(in.Bytes, payload) {
			t.Fatalf("payload mismatch: got %x want %x", in.Bytes, payload)
		}
		// Linux default IP_TTL on an ephemeral socket is 64 unless
		// the sysctl net.ipv4.ip_default_ttl is changed. We accept
		// any non-zero value to be robust on kernels with a custom
		// default; the important thing is that Inbound.TTL is NOT
		// zero, proving IP_RECVTTL extraction worked.
		if in.TTL == 0 {
			t.Fatalf("Inbound.TTL is zero; IP_RECVTTL extraction failed")
		}
		t.Logf("observed receive TTL = %d", in.TTL)
	case <-time.After(2 * time.Second):
		t.Fatal("did not receive packet within 2s")
	}
}

// VALIDATES: A second UDP transport bound with the same setsockopt path
// on the same loopback port fails (EADDRINUSE), proving that the real
// socket (and not a no-op stub) is in place.
// PREVENTS: regression where Start silently returns success without
// actually binding the kernel socket.
func TestUDPBindConflict(t *testing.T) {
	port := netip.MustParseAddrPort("127.0.0.1:0")
	first := &UDP{Bind: port, Mode: api.SingleHop}
	if err := first.Start(); err != nil {
		t.Fatalf("first Start: %v", err)
	}
	defer func() { _ = first.Stop() }()

	// Grab the actual port the kernel handed out.
	ua, ok := first.conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("LocalAddr type = %T, want *net.UDPAddr", first.conn.LocalAddr())
	}
	second := &UDP{
		Bind: netip.MustParseAddrPort(net.JoinHostPort("127.0.0.1", strconv.Itoa(ua.Port))),
		Mode: api.SingleHop,
	}
	err := second.Start()
	if err == nil {
		_ = second.Stop()
		t.Fatal("second Start succeeded; expected bind conflict")
	}
}

// A plain UDP socket that did not run applySocketOptions reports the kernel
// default TTL, which is not 255, so the 255 TestUDPSetOutboundTTL255 reads is
// Ze's setsockopt and not the default. The RFC5881-5-1 and 5-3 negatives are
// on Ze's receive path: engine/rfc5881_ttl_wire_linux_test.go. The RFC5881-6-1
// one-hop path is observed on the wire in rfc5881_one_hop_path_linux_test.go.
func TestUDPDefaultTTLNot255(t *testing.T) {
	// A bare UDP socket with no BFD socket options applied.
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer func() { _ = conn.Close() }()

	raw, err := conn.SyscallConn()
	if err != nil {
		t.Fatalf("SyscallConn: %v", err)
	}
	var (
		ttl    int
		optErr error
	)
	if err := raw.Control(func(fd uintptr) {
		ttl, optErr = unix.GetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_TTL)
	}); err != nil {
		t.Fatalf("Control: %v", err)
	}
	if optErr != nil {
		t.Fatalf("GetsockoptInt IP_TTL: %v", optErr)
	}
	if ttl == 255 {
		t.Fatal("a plain UDP socket already reports IP_TTL 255; the test cannot prove ze's setsockopt is what produces 255")
	}
}
