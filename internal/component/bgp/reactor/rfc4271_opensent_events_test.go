// Design: docs/architecture/behavior/fsm-open-sent.md -- the OpenSent action lists for Events 10, 18 and 19
// Related: rfc4271_fsm_teardown_peer_test.go -- requireReleased, the shared teardown assertion
// Related: rfc4271_delay_open_events_test.go -- delayOpenEventFixture, a Session on a fake clock
// Related: peer_run_backoff_test.go -- backoffClock records and releases the Peer's retry wait
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.2, OpenSent state

package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// TestRFC4271OpenSentHoldExpiryClearsConnectRetry lets the HoldTimer of a running
// Peer expire in OpenSent (Event 10), with the Session's ConnectRetryTimer running.
//
// VALIDATES: one NOTIFICATION 4/0, EOF, the Session dropped with its three timers
// stopped, and the counter moved from 0 to 1.
// PREVENTS: a ConnectRetryTimer that outlives the connection it belonged to.
//
// RFC requirement: RFC4271-8.2.2-37 positive -- HoldTimer expiry on a running Peer in OpenSent writes one NOTIFICATION 4/0 (Hold Timer Expired), stops a running ConnectRetryTimer with the HoldTimer and KeepaliveTimer, drops the TCP connection and the Session, and moves the ConnectRetryCounter from 0 to 1.
func TestRFC4271OpenSentHoldExpiryClearsConnectRetry(t *testing.T) {
	n := startOpenSentNeighbor(t)
	require.Equal(t, uint32(0), n.peer.ConnectRetryCounter())
	n.session.timers.StartConnectRetryTimer()
	require.True(t, n.session.timers.IsConnectRetryTimerRunning())

	n.session.timers.SetHoldTime(150 * time.Millisecond)
	n.session.timers.StartHoldTimer()

	requireReleased(t, n, [][2]byte{{uint8(message.NotifyHoldTimerExpired), 0}}, 1)
}

// TestRFC4271OpenSentOpenBeforeHoldExpiryKeepsTheSession answers Ze's OPEN 1 s
// before the 120 s OpenSent HoldTimer expires, then passes that deadline.
//
// VALIDATES: no NOTIFICATION before the answer or after the old deadline, and the
// Session is in OpenConfirm.
// PREVENTS: a deadline that fires although the OPEN arrived in time.
//
// RFC requirement: RFC4271-8.2.2-37 negative -- a Session in OpenSent whose peer sends its OPEN 1 s before the 120 s HoldTimer expires writes no NOTIFICATION, and is in OpenConfirm with its connection 1 s after that deadline.
func TestRFC4271OpenSentOpenBeforeHoldExpiryKeepsTheSession(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	require.Equal(t, 120*time.Second, f.session.timers.HoldBudget().Remaining)
	f.clock.Add(119 * time.Second)
	require.Equal(t, fsm.StateOpenSent, f.session.State())

	require.NoError(t, f.session.handleOpen(validOpenBody()))
	f.clock.Add(2 * time.Second)

	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.NotNil(t, f.session.Conn())
	require.Empty(t, notifications(t, f.conn.written()))
}

// TestRFC4271OpenSentTCPFailureRetriesAndListens closes the TCP connection of a
// running Peer in OpenSent (Event 18). Ze's ConnectRetryTimer is the wait of the
// Peer run loop, so the test reads the wait that loop asks for. Section 8.2.2 names
// no initial value in this list, and the wait here is the Peer's reconnect delay.
//
// VALIDATES: the Session is in Active without its socket, the counter does not
// move, and the Peer waits once. When the wait ends it dials again and sends an
// OPEN. When a connection arrives during the wait it sends its OPEN on that one.
// PREVENTS: a failed OpenSent that is never retried, or a Peer deaf until it is.
//
// RFC requirement: RFC4271-8.2.2-38 positive -- when the TCP connection of a running Peer fails in OpenSent, the Session drops its socket and enters Active with the ConnectRetryCounter still 0, and the Peer starts one jittered retry wait (base 5 s here); the end of that wait makes it dial and send an OPEN, and an inbound connection handed to it during the wait gets an OPEN without the wait ending.
func TestRFC4271OpenSentTCPFailureRetriesAndListens(t *testing.T) {
	fail := func(t *testing.T, mode ConnectionMode) (*automaticStartNeighbor, *backoffClock) {
		t.Helper()
		n, clk := startBackoffNeighbor(t, time.Minute, func(settings *PeerSettings) { settings.Connection = mode })
		conn := n.accept(t)
		old := n.peer.currentSession()
		require.NotNil(t, old)
		require.Equal(t, fsm.StateOpenSent, old.State())

		require.NoError(t, conn.Close())

		requireBackoffBase(t, clk.awaitWait(t), backoffReconnectMin, "the retry wait")
		require.Nil(t, n.peer.currentSession(), "the failed connection is released")
		require.Nil(t, old.Conn())
		require.Equal(t, fsm.StateActive, old.State())
		require.Equal(t, uint32(0), n.peer.ConnectRetryCounter())
		return n, clk
	}

	t.Run("retry", func(t *testing.T) {
		n, clk := fail(t, ConnectionActive)
		clk.release()
		n.accept(t) // Fails unless the Peer dials and sends an OPEN.
	})
	t.Run("listen", func(t *testing.T) {
		n, _ := fail(t, ConnectionBoth)
		remote, local := collisionProofTCPPair(t)
		require.Equal(t, inboundKept, n.peer.setInboundConnection(local))
		delayOpenReadType(t, remote, 1)
	})
}

// TestRFC4271OpenSentWithoutTCPFailureStartsNoRetry answers the OPEN of the same
// Peer with a well-formed OPEN.
//
// VALIDATES: OpenConfirm on the same Session and socket, and no retry wait.
// PREVENTS: the Event 18 actions running for a healthy connection.
//
// RFC requirement: RFC4271-8.2.2-38 negative -- a running Peer in OpenSent whose TCP connection stays up and whose peer sends a well-formed OPEN enters OpenConfirm and not Active, keeps its Session and socket, and starts no retry wait.
func TestRFC4271OpenSentWithoutTCPFailureStartsNoRetry(t *testing.T) {
	n, clk := startBackoffNeighbor(t, time.Minute, nil)
	conn := n.accept(t)
	session := n.peer.currentSession()
	require.NotNil(t, session)

	_, err := conn.Write(wellFormedOpen())
	require.NoError(t, err)
	delayOpenReadType(t, conn, 4)

	require.Equal(t, fsm.StateOpenConfirm, session.State())
	require.Same(t, session, n.peer.currentSession())
	require.NotNil(t, session.Conn())
	clk.requireNoWait(t, "the TCP connection did not fail")
}

// TestRFC4271OpenSentValidOpenConfirms delivers a correct OPEN with hold time 30 s
// (Event 19) to a Session that reached OpenSent when its DelayOpenTimer expired, so
// both wait timers had run on this Session.
//
// VALIDATES: one KEEPALIVE, OpenConfirm, both wait timers at zero, a HoldTimer with
// the negotiated 30 s left, and a second KEEPALIVE within the 10 s interval.
// PREVENTS: the 120 s OpenSent hold time staying in force, or a KeepaliveTimer that
// is never set.
//
// RFC requirement: RFC4271-8.2.2-39 positive -- a correct OPEN with hold time 30 s received in OpenSent is answered by one KEEPALIVE; the Session enters OpenConfirm with no DelayOpenTimer or ConnectRetryTimer running, its HoldTimer has the negotiated 30 s left, and its KeepaliveTimer sends a second KEEPALIVE within 10 s.
func TestRFC4271OpenSentValidOpenConfirms(t *testing.T) {
	f := newDelayOpenEventFixture(t, fsm.StateActive, delayOpenEventDelay)
	f.clock.Add(delayOpenEventDelay)
	require.Equal(t, fsm.StateOpenSent, f.session.State())
	f.conn.reset()
	open := validOpenBody()
	open[3], open[4] = 0, 30

	require.NoError(t, f.session.handleOpen(open))

	require.Equal(t, []msgtype.MessageType{msgtype.TypeKEEPALIVE}, f.sent(t))
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.False(t, f.session.timers.IsDelayOpenTimerRunning())
	require.False(t, f.session.timers.IsConnectRetryTimerRunning())
	hold := f.session.timers.HoldBudget()
	require.Equal(t, fsm.HoldBudgetArmed, hold.State)
	require.Equal(t, 30*time.Second, hold.Remaining)
	f.clock.Add(10 * time.Second)
	require.Equal(t, []msgtype.MessageType{msgtype.TypeKEEPALIVE, msgtype.TypeKEEPALIVE}, f.sent(t))
}

// TestRFC4271OpenSentBadOpenIsNotConfirmed delivers an OPEN with version 3.
//
// VALIDATES: one NOTIFICATION 2/1 and no KEEPALIVE, no KeepaliveTimer, Idle.
// PREVENTS: a KEEPALIVE sent before the OPEN is checked.
//
// RFC requirement: RFC4271-8.2.2-39 negative -- an OPEN with an error (version 3) received in OpenSent draws one NOTIFICATION 2/1 and no KEEPALIVE, starts no KeepaliveTimer, and the Session enters Idle and not OpenConfirm.
func TestRFC4271OpenSentBadOpenIsNotConfirmed(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	f.conn.reset()
	open := validOpenBody()
	open[0] = 3

	require.ErrorIs(t, f.session.handleOpen(open), ErrUnsupportedVersion)

	require.Equal(t, [][2]byte{{uint8(message.NotifyOpenMessage), message.NotifyOpenUnsupportedVersion}},
		notifications(t, f.conn.written()))
	require.Zero(t, f.keepalives(t))
	require.False(t, f.session.timers.IsKeepaliveTimerRunning())
	require.Equal(t, fsm.StateIdle, f.session.State())
}
