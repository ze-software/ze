// Design: docs/architecture/behavior/peer-lifecycle.md -- what a refused connection tells the neighbor
// RFC: standards/rfc/short/rfc4486.md -- Section 4, Connection Rejected
// Related: inbound_refusal_diagnostic.go -- refuseInbound, which tells the neighbor and the operator
// Related: inbound_refusal_diagnostic_test.go -- what a refused connection tells the operator
// Related: rfc4486_held_inbound_test.go -- the connections that a held peer refuses

package reactor

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"runtime"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

const (
	refusedTestPeer  = "198.51.100.2"
	refusedTestLocal = "192.0.2.1"
	refusedTestPort  = 1179
)

// drainNeighbor reads and drops all that arrives at far, the neighbor's end of a
// net.Pipe, until the pipe closes. A pipe holds each write until it is read, so
// without it the Cease of a refused connection blocks until its write deadline.
// It ends with the test.
func drainNeighbor(t *testing.T, far net.Conn) {
	t.Helper()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		// The pipe closes under the read, so its error says nothing.
		_, _ = io.Copy(io.Discard, far)
	}()
	t.Cleanup(func() {
		require.NoError(t, far.Close())
		<-drained
	})
}

// refusedTestReactor returns a reactor with no peer, the captured warnings, and
// an empty report bus.
func refusedTestReactor(t *testing.T) (*Reactor, *syncBuffer) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	log := captureReactorLog(t)
	return newTestReactor(t), log
}

// addRefusedTestPeer puts an idle peer at address in r. It listens on
// refusedTestLocal and refusedTestPort unless change says otherwise.
func addRefusedTestPeer(r *Reactor, address string, change func(*PeerSettings)) *Peer {
	settings := NewPeerSettings(netip.MustParseAddr(address), 65000, 65001, 0x01020304)
	settings.LocalAddress = netip.MustParseAddr(refusedTestLocal)
	settings.LocalPort = refusedTestPort
	settings.Connection = ConnectionBoth
	if change != nil {
		change(settings)
	}
	peer := NewPeer(settings)
	r.peers[settings.PeerKey()] = peer
	return peer
}

// refusedTestConn is a connection from remote to the local endpoint of Ze.
func refusedTestConn(t *testing.T, local, remote string) *replacementTestConn {
	t.Helper()
	conn := newReplacementTestConn(t, remote)
	conn.local = netip.MustParseAddrPort(local)
	return conn
}

// requireOneRefusal checks that the operator read one warning, with the reason
// of outcome.
func requireOneRefusal(t *testing.T, log *syncBuffer, outcome inboundOutcome) {
	t.Helper()
	lines := refusalLines(log)
	require.Len(t, lines, 1)
	require.Contains(t, lines[0], outcome.why())
}

// TestOtherLocalAddressIsRejected gives the reactor a connection from a
// configured neighbor that arrived on another local address than the one the
// peer names, as the listener of that address does. The peer that names no local
// address is the control.
//
// VALIDATES: the neighbor reads Cease, Connection Rejected, and the operator
// one warning and one event.
// PREVENTS: a neighbor that dials the wrong address of Ze seeing a closed socket
// and no reason; and a peer that is tied to no address refusing its neighbor.
// MUTATION: `return true` replaced by `return false` in inboundOutcome.tellsNeighbor
// closes the connection with no message.
//
// RFC requirement: RFC4486-4-5 positive -- a connection from a configured neighbor that the reactor accepts on another local address than the one its peer names is answered with exactly one Cease / Connection Rejected (6/5), and is then closed.
// RFC requirement: RFC4486-4-5 negative -- the same connection to a peer that names no local address is not disallowed: it stays open, held for the peer, and nothing is written on it.
func TestOtherLocalAddressIsRejected(t *testing.T) {
	const other = "192.0.2.9"
	listener := netip.MustParseAddr(other)

	t.Run("the peer names another address", func(t *testing.T) {
		r, log := refusedTestReactor(t)
		addRefusedTestPeer(r, refusedTestPeer, nil)
		conn := refusedTestConn(t, other+":1179", refusedTestPeer+":50000")
		r.handleListenerConnection(conn, listener, refusedTestPort)

		requireRejected(t, conn)
		requireOneRefusal(t, log, inboundRefusedLocalAddress)
		require.Len(t, report.Errors(0), 1)
	})
	t.Run("the peer names no address", func(t *testing.T) {
		r, log := refusedTestReactor(t)
		peer := addRefusedTestPeer(r, refusedTestPeer, func(settings *PeerSettings) {
			settings.LocalAddress = netip.Addr{}
		})
		conn := refusedTestConn(t, other+":1179", refusedTestPeer+":50000")
		r.handleListenerConnection(conn, listener, refusedTestPort)

		requireHolds(t, peer, conn)
		require.Empty(t, refusalLines(log))
	})
}

// TestPasswordOnAnotherPortIsRejected gives the reactor a connection from a
// neighbor with a TCP-MD5 password, accepted by the socket of another port. That
// socket does not hold the password, so nothing checked it. The same connection
// to a peer with no password is the control.
//
// VALIDATES: the neighbor reads Cease, Connection Rejected, and the operator one
// warning.
// PREVENTS: a neighbor that dials the wrong port of Ze seeing a closed socket and
// no reason.
// MUTATION: `return true` replaced by `return false` in inboundOutcome.tellsNeighbor
// closes the connection with no message.
//
// RFC requirement: RFC4486-4-5 positive -- a connection that the reactor accepts on a port whose socket does not hold the TCP-MD5 password of its peer is answered with exactly one Cease / Connection Rejected (6/5), and is then closed.
func TestPasswordOnAnotherPortIsRejected(t *testing.T) {
	deliver := func(t *testing.T, password string) (*Peer, *replacementTestConn, *syncBuffer) {
		t.Helper()
		r, log := refusedTestReactor(t)
		addRefusedTestPeer(r, "198.51.100.1", func(settings *PeerSettings) {
			settings.LocalPort = DefaultBGPPort
		})
		peer := addRefusedTestPeer(r, refusedTestPeer, func(settings *PeerSettings) {
			settings.MD5Key = password
		})
		conn := refusedTestConn(t, refusedTestLocal+":179", refusedTestPeer+":50000")
		r.handleListenerConnection(conn, netip.MustParseAddr(refusedTestLocal), DefaultBGPPort)
		return peer, conn, log
	}

	t.Run("password", func(t *testing.T) {
		_, conn, log := deliver(t, passwordTestOld)
		requireRejected(t, conn)
		requireOneRefusal(t, log, inboundRefusedLocalAddress)
	})
	t.Run("no password", func(t *testing.T) {
		peer, conn, log := deliver(t, "")
		requireHolds(t, peer, conn)
		require.Empty(t, refusalLines(log))
	})
}

// TestUnknownSenderIsRejected gives the reactor two connections from an address
// that no peer and no dynamic group answers.
//
// VALIDATES: each sender reads Cease, Connection Rejected. The operator reads one
// warning for both, and `show errors` stays empty.
// PREVENTS: a router whose peer is not configured on Ze seeing a closed socket
// and no reason; and a scan of the port filling the log.
// MUTATION: rejectInboundConnection replaced by closeConnQuietly where
// refuseInbound has no peer.
//
// RFC requirement: RFC4486-4-5 positive -- each connection that the reactor accepts from an address no configured peer and no dynamic group answers is answered with exactly one Cease / Connection Rejected (6/5), and is then closed.
func TestUnknownSenderIsRejected(t *testing.T) {
	r, log := refusedTestReactor(t)
	addRefusedTestPeer(r, refusedTestPeer, nil)
	for _, remote := range []string{"203.0.113.9:50000", "203.0.113.9:50001"} {
		conn := refusedTestConn(t, refusedTestLocal+":1179", remote)
		r.handleConnection(conn)
		requireRejected(t, conn)
	}
	requireOneRefusal(t, log, inboundRefusedNoPeer)
	require.Empty(t, report.Errors(0))
}

// TestAcceptFalseIsRejected gives the reactor a connection to a peer that only
// connects.
//
// VALIDATES: the neighbor reads Cease, Connection Rejected, and `show errors`
// stays empty, because the configuration asks for the refusal.
// PREVENTS: two routers that both wait for the other one, with nothing to read
// on the side that dials.
// MUTATION: inboundRefusedNotAccepted added to the silent outcomes of
// inboundOutcome.tellsNeighbor.
func TestAcceptFalseIsRejected(t *testing.T) {
	r, log := refusedTestReactor(t)
	addRefusedTestPeer(r, refusedTestPeer, func(settings *PeerSettings) {
		settings.Connection = ConnectionActive
	})
	conn := refusedTestConn(t, refusedTestLocal+":1179", refusedTestPeer+":50000")
	r.handleConnection(conn)

	requireRejected(t, conn)
	requireOneRefusal(t, log, inboundRefusedNotAccepted)
	require.Empty(t, report.Errors(0))
}

// TestConnectionDuringACollisionHandoffIsRejected gives the reactor a connection
// to a peer whose next session already has the winner of a collision.
//
// VALIDATES: the neighbor reads Cease, Connection Rejected, and the reserved
// place of the winner stays reserved.
// PREVENTS: a third connection that closes with nothing to read.
// MUTATION: inboundRefusedHandoff added to the silent outcomes of
// inboundOutcome.tellsNeighbor.
func TestConnectionDuringACollisionHandoffIsRejected(t *testing.T) {
	r, log := refusedTestReactor(t)
	peer := addRefusedTestPeer(r, refusedTestPeer, nil)
	peer.collisionHandoff = true
	conn := refusedTestConn(t, refusedTestLocal+":1179", refusedTestPeer+":50000")
	r.handleConnection(conn)

	requireRejected(t, conn)
	requireOneRefusal(t, log, inboundRefusedHandoff)
	require.True(t, peer.collisionHandoff)
}

// writeProbeConn runs before each write, and answers its error when it has one.
type writeProbeConn struct {
	*replacementTestConn
	before func() error
}

func (c *writeProbeConn) Write(p []byte) (int, error) {
	if err := c.before(); err != nil {
		return 0, err
	}
	return c.replacementTestConn.Write(p)
}

// TestPeerWithATooLargeOpenRejectsConnection hands a connection to a peer that
// never started, because its OPEN is too large. The inbound slot refuses it.
//
// VALIDATES: the neighbor reads Cease, Connection Rejected, and neither the lock
// of the peer nor the lock of the reactor is held during the write.
// PREVENTS: a neighbor that reads nothing holding up a commit for as long as the
// write deadline.
// MUTATION: closeConnQuietly(conn) put back before setInboundConnection answers
// inboundRefusedOpenTooLarge; or p.mu released after the write.
func TestPeerWithATooLargeOpenRejectsConnection(t *testing.T) {
	r, log := refusedTestReactor(t)
	peer := addRefusedTestPeer(r, refusedTestPeer, nil)
	peer.openTooLarge.Store(&OpenTooLargeError{Peer: refusedTestPeer, Size: 5000, Limit: 4096})
	writes := 0
	conn := &writeProbeConn{
		replacementTestConn: refusedTestConn(t, refusedTestLocal+":1179", refusedTestPeer+":50000"),
		before: func() error {
			writes++
			if !peer.mu.TryLock() {
				return errors.New("the peer lock is held during the write")
			}
			peer.mu.Unlock()
			if !r.mu.TryLock() {
				return errors.New("the reactor lock is held during the write")
			}
			r.mu.Unlock()
			return nil
		},
	}
	r.handleConnection(conn)

	requireRejected(t, conn.replacementTestConn)
	require.Equal(t, 1, writes, "the refusal is one write")
	require.Nil(t, peer.takeInboundConnection(), "a peer with no run loop kept a connection it refused")
	requireOneRefusal(t, log, inboundRefusedOpenTooLarge)
}

// TestRefusalsThatStaySilent checks the connections that close with no message.
//
// VALIDATES: refuseInbound writes nothing after a failed accept, for a peer that
// has left, and when the reactor stops. The control is the same connection with
// an outcome that tells the neighbor.
// PREVENTS: a NOTIFICATION inside or after the octets of a Session that had the
// connection; and a stop that must stay silent speaking to a neighbor.
// MUTATION: inboundRefusedAcceptFailed or inboundPeerLeft removed from the silent
// outcomes of inboundOutcome.tellsNeighbor; or the stopping branch removed from
// refuseInbound.
func TestRefusalsThatStaySilent(t *testing.T) {
	for _, test := range []struct {
		name     string
		outcome  inboundOutcome
		noPeer   bool
		stopping bool
		told     bool
	}{
		{name: "failed accept", outcome: inboundRefusedAcceptFailed},
		{name: "peer that left", outcome: inboundPeerLeft},
		{name: "stopping, configured peer", outcome: inboundRefusedNotAccepted, stopping: true},
		{name: "stopping, unknown sender", outcome: inboundRefusedNoPeer, noPeer: true, stopping: true},
		{name: "control", outcome: inboundRefusedNotAccepted, told: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, _ := refusedTestReactor(t)
			peer := addRefusedTestPeer(r, refusedTestPeer, nil)
			if test.noPeer {
				peer = nil
			}
			r.mu.Lock()
			r.stopping = test.stopping
			r.mu.Unlock()
			conn := refusedTestConn(t, refusedTestLocal+":1179", refusedTestPeer+":50000")
			r.refuseInbound(conn, peer, test.outcome, nil)
			if test.told {
				requireRejected(t, conn)
				return
			}
			require.True(t, conn.closed.Load(), "the refused connection was left open")
			require.Empty(t, conn.wrote.String(), "the neighbor was told something")
		})
	}
}

// TestRefusalOfANeighborThatLeftIsNoFault refuses connections whose neighbor has
// gone, so that the write fails.
//
// VALIDATES: the connection closes, the operator reads the refusal alone, and
// `show errors` stays empty.
// PREVENTS: a second warning and an error event for a neighbor, or a port scan,
// that closed its end first.
// MUTATION: rejectInboundConnection replaced by rejectPendingConnection in
// refuseInbound.
func TestRefusalOfANeighborThatLeftIsNoFault(t *testing.T) {
	for _, test := range []struct {
		name    string
		outcome inboundOutcome
		noPeer  bool
	}{
		{name: "configured peer", outcome: inboundRefusedNotAccepted},
		{name: "unknown sender", outcome: inboundRefusedNoPeer, noPeer: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, log := refusedTestReactor(t)
			peer := addRefusedTestPeer(r, refusedTestPeer, nil)
			if test.noPeer {
				peer = nil
			}
			writes := 0
			conn := &writeProbeConn{
				replacementTestConn: refusedTestConn(t, refusedTestLocal+":1179", refusedTestPeer+":50000"),
				before:              func() error { writes++; return syscall.EPIPE },
			}
			r.refuseInbound(conn, peer, test.outcome, nil)

			require.Equal(t, 1, writes, "the refusal never tried to tell the neighbor, so this test proves nothing")
			require.True(t, conn.closed.Load(), "the refused connection was left open")
			requireOneRefusal(t, log, test.outcome)
			require.NotContains(t, log.String(), codePendingRefusalUndelivered)
			require.Empty(t, report.Errors(0))
		})
	}
}

// socketTTL reads the TTL that the kernel puts on each packet of the socket.
func socketTTL(t *testing.T, socket *os.File) int {
	t.Helper()
	raw, err := socket.SyscallConn()
	require.NoError(t, err)
	var ttl int
	var optErr error
	require.NoError(t, raw.Control(func(fd uintptr) {
		ttl, optErr = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL)
	}))
	require.NoError(t, optErr)
	return ttl
}

// TestRefusalCarriesTheTTLOfThePeer refuses a TCP connection of a peer with GTSM.
//
// Method: the test keeps a second descriptor of the socket, which still answers
// the TTL after the refusal closed the connection. A TTL that is set after the
// write is too late for the close too, so the socket then keeps the default TTL.
//
// VALIDATES: refuseInbound applies the settings of the peer before it writes.
// PREVENTS: a neighbor with GTSM dropping the Cease, because it carries the
// default TTL.
// MUTATION: the tuneRefusedConnection call removed from refuseInbound, or moved
// after rejectInboundConnection.
func TestRefusalCarriesTheTTLOfThePeer(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Ze sets the TTL of a socket on Linux only (internal/core/network/ttl_other.go)")
	}
	const gtsm = 255
	r, _ := refusedTestReactor(t)
	peer := addRefusedTestPeer(r, refusedTestPeer, func(settings *PeerSettings) {
		settings.OutTTL = gtsm
	})
	neighbor, accepted := collisionProofTCPPair(t)
	tcp, isTCP := accepted.(*net.TCPConn)
	require.True(t, isTCP)
	socket, err := tcp.File()
	require.NoError(t, err)
	t.Cleanup(func() { _ = socket.Close() }) // The test closes it first.
	require.NotEqual(t, gtsm, socketTTL(t, socket), "precondition: the socket already has the TTL")

	r.refuseInbound(accepted, peer, inboundRefusedNotAccepted, nil)

	require.Equal(t, gtsm, socketTTL(t, socket))
	// The neighbor reads the end of the connection once both descriptors closed.
	require.NoError(t, socket.Close())
	requireConnectionRejected(t, neighbor)
}
