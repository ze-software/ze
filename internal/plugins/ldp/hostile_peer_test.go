// Design: docs/architecture/ldp/mpls-ldp.md -- what a neighbor that is not trusted can send
// Related: session.go -- processMessages, which reads each message of a PDU
// Related: register.go -- startSessionForAdj, which dials what a Hello names

package ldp

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"
)

// VALIDATES: RFC 5036 Section 3.5.1.2.1: a Message Length that is too small, or
// that goes past the PDU, "is a fatal error signaled by the Bad Message Length
// Status Code".
// PREVENTS: a length below the Message ID ending the session in a contained
// panic, and a length past the PDU dropping the rest of it in silence.
func TestBadMessageLengthEndsTheSession(t *testing.T) {
	for _, length := range []uint16{0, 1, 2, 3, 5, 0xffff} {
		local, remote := net.Pipe()
		rx := rfcTestSession(local)
		rx.state = StateOperational
		body := make([]byte, ldpMsgHdrLen)
		binary.BigEndian.PutUint16(body[0:2], MsgTypeKeepAlive)
		binary.BigEndian.PutUint16(body[2:4], length)
		binary.BigEndian.PutUint32(body[4:8], 7)

		done := make(chan error, 1)
		go func() {
			defer func() {
				if got := recover(); got != nil {
					t.Errorf("length %d: panic: %v", length, got)
					_ = local.Close()
				}
			}()
			done <- rx.processMessages(body, [4]byte{10, 0, 0, 2}, 0, nil, nil, nil)
		}()
		_ = remote.SetReadDeadline(time.Now().Add(ldpReadTimeout))
		status, _, referType := readNotificationStatus(t, remote)
		if status != statusBadMessageLength {
			t.Errorf("length %d: status %#08x, want %#08x (Bad Message Length)", length, status, statusBadMessageLength)
		}
		if referType != MsgTypeKeepAlive {
			t.Errorf("length %d: the status refers to type %#x, want %#x", length, referType, MsgTypeKeepAlive)
		}
		if err := <-done; err == nil {
			t.Errorf("length %d: the session goes on after a fatal error", length)
		}
		_ = local.Close()
		_ = remote.Close()
	}
}

// VALIDATES: a Hello whose transport address does not answer delays no other
// neighbor and no show command.
// PREVENTS: one Hello in five seconds stopping every LDP session of the router.
func TestADialThatHangsBlocksNobody(t *testing.T) {
	h := newSessionEndHarness(t)
	release := make(chan struct{})
	answering := dialSession
	dialSession = func(ctx context.Context, local netip.Addr, address string) (net.Conn, error) {
		if address == "10.0.0.66:646" {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil, net.ErrClosed
		}
		return answering(ctx, local, address)
	}

	silent := &Adjacency{PeerLSRID: [4]byte{10, 0, 0, 66}, TransportAddr: netip.MustParseAddr("10.0.0.66")}
	valid := &Adjacency{PeerLSRID: [4]byte{10, 0, 0, 2}, TransportAddr: netip.MustParseAddr("10.0.0.2")}
	finished := make(chan net.Conn, 1)
	go func() {
		h.hello(silent)
		h.hello(silent)
		showNeighbors(newAdjacencyTable(), h.sessions, &h.mu)
		finished <- h.start(valid)
	}()
	select {
	case remote := <-finished:
		if remote == nil {
			t.Error("the valid neighbor got no session while the silent one was dialed")
		}
	case <-time.After(ldpReadTimeout):
		t.Error("the dial of a silent neighbor blocks discovery and show")
	}
	close(release)
}

// VALIDATES: a neighbor is dialed once at a time, and the neighbors dialed at
// once are bounded.
// PREVENTS: Hellos with invented LSR-IDs opening a socket each.
func TestDialsAreBounded(t *testing.T) {
	h := newSessionEndHarness(t)
	var calls = make(chan struct{}, 10*setupDialsMax)
	dialSession = func(ctx context.Context, _ netip.Addr, _ string) (net.Conn, error) {
		calls <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	for i := range 2 * setupDialsMax {
		adj := &Adjacency{PeerLSRID: [4]byte{10, 1, byte(i >> 8), byte(i)}, TransportAddr: netip.MustParseAddr("10.0.0.66")}
		h.hello(adj)
		h.hello(adj)
	}
	time.Sleep(50 * time.Millisecond)
	if got := len(calls); got != setupDialsMax {
		t.Errorf("%d dials run at once, want %d", got, setupDialsMax)
	}
}
