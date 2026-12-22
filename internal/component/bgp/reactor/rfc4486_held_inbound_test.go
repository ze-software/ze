// Design: docs/architecture/behavior/peer-lifecycle.md -- what a held peer answers an inbound connection
// RFC: standards/rfc/short/rfc4486.md -- Section 4, Connection Rejected
// Related: peer_admin.go -- refuseHeldInbound, the refusal both holds share
// Related: peer_prefix_hold_test.go -- the prefix-limit hold driven directly
// Related: incoming_candidate.go -- handlePendingCollision, which fills the inbound slot with a candidate

package reactor

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
)

// holdAfterPrefixLimit parks peer as a prefix-limit teardown does.
func holdAfterPrefixLimit(peer *Peer) {
	peer.holdDownAfterPrefixTeardown(&prefixLimitError{Family: "ipv4/unicast", Count: 2, Maximum: 1})
}

// heldInboundPeer is a peer whose run loop the test does not start, so the test
// alone decides when a hold takes the inbound slot.
func heldInboundPeer(t *testing.T) (*Reactor, *Peer) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	settings := NewPeerSettings(mustParseAddr("127.0.0.1"), 65000, 65001, 0x01010101)
	settings.Connection = ConnectionBoth
	r, peer := newSwapTestReactor(t, settings, settings)
	cleanupPendingFixturePeer(t, peer)
	return r, peer
}

// startHold runs hold in the place of the peer's run loop, after its session
// ended. The hold ends with the test.
func startHold(t *testing.T, peer *Peer, hold func(*Peer)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	peer.mu.Lock()
	peer.ctx = ctx
	peer.session = nil
	peer.mu.Unlock()
	held := make(chan struct{})
	go func() {
		defer close(held)
		hold(peer)
	}()
	t.Cleanup(func() {
		cancel()
		incomingCorrectionAwait(t, held, "the hold")
	})
}

// requireConnectionRejected reads the refusal of a held peer: one Cease,
// Connection Rejected with no data, then the close.
func requireConnectionRejected(t *testing.T, conn net.Conn) {
	t.Helper()
	require.Equal(t, message.PackTo(&message.Notification{
		ErrorCode: message.NotifyCease, ErrorSubcode: message.NotifyCeaseConnectionRejected,
	}, nil), delayOpenReadType(t, conn, byte(msgtype.TypeNOTIFICATION)))
	incomingIngressEOF(t, conn)
}

// TestRFC4486PrefixHoldRejectsConnection hands the reactor a connection to a
// peer that a prefix limit holds down, as the listener does.
//
// VALIDATES: the neighbor is told why it is refused.
// PREVENTS: a silent close, which the neighbor cannot tell from a transport
// failure.
//
// RFC requirement: RFC4486-4-5 positive -- a connection that the reactor accepts for a peer held down after a prefix-limit teardown is answered with exactly one Cease / Connection Rejected (6/5), and is then closed.
func TestRFC4486PrefixHoldRejectsConnection(t *testing.T) {
	r, peer := heldInboundPeer(t)
	startHold(t, peer, holdAfterPrefixLimit)
	require.Eventually(t, func() bool { return peer.State() == PeerStateIdleHold },
		5*time.Second, time.Millisecond, "the prefix limit did not hold the peer")

	remote, local := collisionProofTCPPair(t)
	require.True(t, r.acceptOrReject(local, peer, nil))
	requireConnectionRejected(t, remote)
}

// TestHeldPeerRefusesCandidateThroughItsSession leaves a collision winner in the
// inbound slot of a peer whose session then ends in a hold. The winner came
// through the real accept path, so its own Session owns the socket. The test
// stands in for that Session's writer, halfway through a KEEPALIVE.
//
// VALIDATES: both holds send the Cease through the Session that owns the
// socket: it waits for the message in flight, exactly one NOTIFICATION follows,
// and the candidate is retired. The peer then answers a later connection the
// same way.
// PREVENTS: a NOTIFICATION written into the middle of another message, and a
// collision reservation that outlives the candidate, after which every later
// connection is closed with no NOTIFICATION.
func TestHeldPeerRefusesCandidateThroughItsSession(t *testing.T) {
	for _, hold := range []struct {
		name string
		run  func(*Peer)
	}{
		{"administrative", func(peer *Peer) {
			peer.adminDown.Store(true)
			peer.holdAdminDown()
		}},
		{"prefix limit", holdAfterPrefixLimit},
	} {
		for _, established := range []bool{false, true} {
			name := hold.name + ", candidate with an unprocessed OPEN"
			if established {
				name = hold.name + ", candidate past its handshake"
			}
			t.Run(name, func(t *testing.T) {
				r, peer := heldInboundPeer(t)
				candidate, remote, local := heldInboundCandidate(t, r, peer, established)

				keepalive := message.PackTo(message.NewKeepalive(), nil)
				const sent = message.HeaderLen / 2
				candidate.session.writeMu.Lock()
				release := sync.OnceFunc(candidate.session.writeMu.Unlock)
				_, err := local.Write(keepalive[:sent])
				require.NoError(t, err)

				startHold(t, peer, hold.run)
				// Registered after startHold, so it runs first: the hold cannot
				// end while its write waits for this path.
				t.Cleanup(release)
				require.Eventually(t, candidate.session.tearingDown.Load, 5*time.Second, time.Millisecond,
					"the hold did not refuse the connection through the Session that owns it")

				_, err = local.Write(keepalive[sent:])
				require.NoError(t, err)
				release()
				require.Equal(t, keepalive, delayOpenReadType(t, remote, byte(msgtype.TypeKEEPALIVE)),
					"the message in flight must reach the neighbor whole")
				requireConnectionRejected(t, remote)
				incomingCorrectionAwait(t, candidate.session.done, "candidate retirement")
				require.Eventually(t, func() bool {
					peer.mu.RLock()
					defer peer.mu.RUnlock()
					return !peer.collisionHandoff
				}, 5*time.Second, time.Millisecond, "the refused candidate kept its reservation")

				later, laterLocal := collisionProofTCPPair(t)
				require.True(t, r.acceptOrReject(laterLocal, peer, nil))
				requireConnectionRejected(t, later)
			})
		}
	}
}

// heldInboundCandidate makes a second connection win the collision against the
// peer's session, and returns once the inbound slot holds it. With established
// false the slot holds a validated OPEN that nothing processed yet
// (candidateOpen). With established true it holds a Session past its handshake
// (candidateReady).
func heldInboundCandidate(t *testing.T, r *Reactor, peer *Peer, established bool) (candidate *incomingCandidate, remote, local net.Conn) {
	t.Helper()
	incumbent := peer.newSession()
	incumbent.SetClock(sim.NewFakeClock(time.Now()))
	peer.mu.Lock()
	peer.session = incumbent
	peer.mu.Unlock()
	outgoing, _ := incomingCorrectionStart(t, incumbent, false)
	if !established {
		// RFC 4271 Section 6.8 compares identifiers with an incumbent in
		// OpenConfirm, so the second OPEN decides at once.
		processed := incomingCorrectionProcess(t, incumbent, outgoing)
		delayOpenWrite(t, outgoing, delayOpenRemote(0x02020202))
		delayOpenReadType(t, outgoing, byte(msgtype.TypeKEEPALIVE))
		require.NoError(t, <-processed)
	}

	remote, local = collisionProofTCPPair(t)
	require.True(t, r.acceptOrReject(local, peer, nil))
	delayOpenReadType(t, remote, byte(msgtype.TypeOPEN))
	delayOpenWrite(t, remote, delayOpenRemote(0x03030303))
	if established {
		delayOpenReadType(t, remote, byte(msgtype.TypeKEEPALIVE))
		delayOpenWrite(t, remote, message.NewKeepalive())
	}
	require.Eventually(t, func() bool {
		candidate = peer.selectedIncomingCandidate()
		return candidate != nil
	}, 5*time.Second, time.Millisecond, "the second connection did not win the collision")
	incomingCorrectionAwait(t, candidate.readDone, "candidate reader")
	incomingCorrectionAwait(t, candidate.handoffDone, "collision handoff")
	require.Same(t, candidate, peer.selectedIncomingCandidate(), "the handoff took the winner back")
	require.Equal(t, established, candidate.session.State() == fsm.StateEstablished)
	return candidate, remote, local
}
