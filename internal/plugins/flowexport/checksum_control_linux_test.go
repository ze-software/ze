// Design: docs/architecture/flowexport/flow-export-0-umbrella.md -- IPFIX UDP sender.
// RFC: standards/rfc/short/rfc7011.md -- UDP checksum on the sender socket.

//go:build integration && linux

package flowexport

import (
	"errors"
	"net"
	"testing"

	"golang.org/x/sys/unix"
)

// disableLoopbackUDPChecksum is the negative control for the sender checksum
// observation. Only connected IPv4 sockets with two loopback endpoints qualify.
func disableLoopbackUDPChecksum(conn *net.UDPConn) error {
	local, localOK := conn.LocalAddr().(*net.UDPAddr)
	remote, remoteOK := conn.RemoteAddr().(*net.UDPAddr)
	if !localOK || !remoteOK || local.IP.To4() == nil || remote.IP.To4() == nil ||
		!local.IP.IsLoopback() || !remote.IP.IsLoopback() {
		return errors.New("checksum control requires an IPv4 loopback connection")
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var setErr error
	if err := raw.Control(func(fd uintptr) {
		setErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_NO_CHECK, 1)
	}); err != nil {
		return err
	}
	return setErr
}

// TestSenderChecksumObservationIsPerSocket checks the same readback as the RFC
// test against two sockets to one loopback collector. The control socket opts
// out, while the independently constructed sender must retain checksumming.
func TestSenderChecksumObservationIsPerSocket(t *testing.T) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	addr, ok := listener.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatal("unexpected collector address type")
	}
	control, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	if err := disableLoopbackUDPChecksum(control); err != nil {
		t.Fatal(err)
	}
	sender, err := NewSender(addr.IP.String(), addr.Port, "auto", DatagramSizeDefault)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sender.Close() })
	if got := sockoptInt(t, &Sender{conn: control}, unix.SOL_SOCKET, unix.SO_NO_CHECK); got != 1 {
		t.Errorf("control SO_NO_CHECK = %d, want 1", got)
	}
	if got := sockoptInt(t, sender, unix.SOL_SOCKET, unix.SO_NO_CHECK); got != 0 {
		t.Errorf("sender SO_NO_CHECK = %d, want 0", got)
	}
}
