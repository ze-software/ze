//go:build linux

// Design: docs/architecture/wire/l2tp.md -- the L2TPv2 header of a data message
// Related: kernel_linux.go -- pppSetupReal, which builds the session this test receives on
package l2tp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	dataNrTunnel  = 4000
	dataNrSession = 40
	dataNrWait    = 5 * time.Second
)

// TestDataMessageNrIsIgnored sends sequenced data messages whose Nr field holds
// arbitrary values to a session built the way pppSetupReal builds one: the
// genetlink tunnel and session, then openKernelPPPTransport and the sequence
// options. The PPPoL2TP socket has no PPP channel attached, so the kernel queues
// each accepted PPP frame on the socket itself, where the test reads it.
func TestDataMessageNrIsIgnored(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC2661-3.1-7 positive -- data messages with the S bit set, Ns in order and Nr values 0, 1, 32767, 65535 and 0 are all delivered, on a session with sequencing required and on one without
	// RFC requirement: RFC2661-3.1-7 negative -- the kernel does read the field beside it: a message with an Ns already received is not delivered, though its Nr is the value a receiver would expect
	if res := l2tpSessionProbe(); res.State != kernelcap.StatePresent {
		t.Fatalf("this test needs PPPoL2TP: %s (%v)", res.State, res.Reason)
	}
	for i, tc := range []struct {
		name       string
		sequencing bool
	}{{"sequencing", true}, {"no-sequencing", false}} {
		t.Run(tc.name, func(t *testing.T) {
			tunnel := uint16(dataNrTunnel + i)
			peer, to, session := dataNrSessionSocket(t, tunnel, tc.sequencing)
			send := func(ns, nr uint16, frame []byte) {
				t.Helper()
				if err := unix.Sendto(peer, dataNrMessage(tunnel, ns, nr, frame), 0, to); err != nil {
					t.Fatalf("send a data message: %v", err)
				}
			}
			numbers := []uint16{0, 1, 32767, 65535, 0}
			for ns, nr := range numbers {
				frame := dataNrFrame(byte(ns))
				send(uint16(ns), nr, frame)
				if got := dataNrReceive(t, session); !bytes.Equal(got, frame) {
					t.Fatalf("Ns %d, Nr %d: the session received %x, want %x", ns, nr, got, frame)
				}
			}
			next := uint16(len(numbers))
			send(0, next, dataNrFrame(0xee))
			last := dataNrFrame(0x77)
			send(next, 0, last)
			if got := dataNrReceive(t, session); !bytes.Equal(got, last) {
				t.Fatalf("after a repeated Ns the session received %x, want %x", got, last)
			}
		})
	}
}

// dataNrSessionSocket builds one L2TPv2 tunnel and session over loopback. It
// returns the peer's UDP socket, the address of Ze's, and the descriptor of the
// session's PPPoL2TP socket.
func dataNrSessionSocket(t *testing.T, tunnel uint16, sequencing bool) (int, unix.Sockaddr, int) {
	t.Helper()
	genl, err := resolveGenlFamily()
	if err != nil {
		t.Fatal(err)
	}
	listener, listenerAddress := dataNrUDPSocket(t)
	peer, peerAddress := dataNrUDPSocket(t)
	remote := netip.AddrPortFrom(netip.AddrFrom4(peerAddress.Addr), uint16(peerAddress.Port))
	connection, err := genl.tunnelCreate(tunnel, tunnel, listener, remote)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(genl.tunnelDelete(tunnel), unix.Close(connection)); err != nil {
			t.Error(err)
		}
	})
	if err := genl.sessionCreate(sessionCreateParams{
		tunnelID: tunnel, localSID: dataNrSession, remoteSID: dataNrSession,
		sendSeq: sequencing, recvSeq: sequencing,
	}); err != nil {
		t.Fatal(err)
	}
	transport, fd, err := openKernelPPPTransport(connection, remote, tunnel, dataNrSession, tunnel, dataNrSession)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close() })
	if sequencing {
		if err := errors.Join(pppoxSetSendSeq(fd, true), pppoxSetRecvSeq(fd, true)); err != nil {
			t.Fatalf("require sequencing: %v", err)
		}
	}
	return peer, listenerAddress, fd
}

func dataNrUDPSocket(t *testing.T) (int, *unix.SockaddrInet4) {
	t.Helper()
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEPORT, 1); err != nil {
		t.Fatal(err)
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}
	name, err := unix.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	address, ok := name.(*unix.SockaddrInet4)
	if !ok {
		t.Fatalf("a loopback socket has address type %T", name)
	}
	return fd, address
}

// dataNrFrame is one PPP frame without Address and Control, which the kernel
// strips on receipt: an LCP Echo-Request holding mark.
func dataNrFrame(mark byte) []byte {
	return []byte{0xc0, 0x21, 9, mark, 0, 12, 0, 0, 0, 0, mark, mark, mark, mark}
}

// dataNrMessage builds a data message with the L and S bits set (RFC 2661
// Section 3.1): flags and version, Length, Tunnel ID, Session ID, Ns, Nr, then
// the PPP frame with its Address and Control octets.
func dataNrMessage(tunnel, ns, nr uint16, frame []byte) []byte {
	const flags = 0x4000 | 0x0800 | 2
	message := make([]byte, 12, 14+len(frame))
	for i, field := range []uint16{flags, uint16(14 + len(frame)), tunnel, dataNrSession, ns, nr} {
		binary.BigEndian.PutUint16(message[2*i:], field)
	}
	message = append(message, 0xff, 0x03)
	return append(message, frame...)
}

// dataNrReceive reads one PPP frame the session accepted.
func dataNrReceive(t *testing.T, fd int) []byte {
	t.Helper()
	buf := make([]byte, 256)
	deadline := time.Now().Add(dataNrWait)
	for {
		n, _, err := unix.Recvfrom(fd, buf, unix.MSG_DONTWAIT)
		if err == nil {
			return buf[:n]
		}
		if !errors.Is(err, unix.EAGAIN) {
			t.Fatalf("read the session's socket: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the session delivered nothing inside %s", dataNrWait)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
