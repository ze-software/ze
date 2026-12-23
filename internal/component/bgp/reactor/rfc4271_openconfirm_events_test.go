// Design: docs/architecture/behavior/fsm-open-confirm.md -- the OpenConfirm action lists
// Related: rfc4271_fsm_teardown_peer_test.go -- startOpenConfirmNeighbor, requireReleased
// Related: openconfirm_keepalive_test.go -- openConfirmFixture, a Session on a fake clock
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.2, OpenConfirm, Events 8, 10, 11 and 21-23
// RFC: standards/rfc/short/rfc6608.md -- Section 4, an OPEN received in OpenConfirm

package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
)

// TestRFC4271OpenConfirmEventsReleaseTheConnection drives a running Peer to
// OpenConfirm over TCP and ends the connection with one event per case. The
// Session's ConnectRetryTimer runs first, so its stop is an observed change.
//
// VALIDATES: for each case exactly one NOTIFICATION with the code of its event,
// EOF at the far end, the Session dropped in Idle with its three timers stopped,
// and the ConnectRetryCounter moved from 0 to 1.
// PREVENTS: a silent close, the wrong code, a timer or a socket that stays, or an
// attempt that is not counted or counted twice.
//
// Case "RFC4271-8.2.2-43 OPEN" is an OPEN with version 3. Ze refuses every OPEN in
// OpenConfirm before it checks the content, so the code is the one RFC 6608 Section
// 4 requires there, Finite State Machine Error, and not OPEN Message Error.
//
// RFC requirement: RFC4271-8.2.2-40 positive -- an AutomaticStop on a running Peer in OpenConfirm (Session.teardownAutomatic, subcode 8) writes one Cease 6/8, stops a running ConnectRetryTimer with the HoldTimer and KeepaliveTimer, drops the TCP connection and the Session, and moves the ConnectRetryCounter from 0 to 1.
// RFC requirement: RFC4271-8.2.2-41 positive -- HoldTimer expiry on a running Peer in OpenConfirm that received no KEEPALIVE writes one NOTIFICATION 4/0 (Hold Timer Expired), stops a running ConnectRetryTimer with the HoldTimer and KeepaliveTimer, drops the TCP connection and the Session, and moves the ConnectRetryCounter from 0 to 1.
// RFC requirement: RFC4271-8.2.2-43 positive -- a header with an all-zero Marker, a header with Length 18, or an OPEN with version 3 received by a running Peer in OpenConfirm draws one NOTIFICATION 1/1, 1/2 or 5/2 (for the OPEN, the code RFC 6608 Section 4 gives), stops a running ConnectRetryTimer with the HoldTimer and KeepaliveTimer, drops the TCP connection and the Session, and moves the ConnectRetryCounter from 0 to 1.
// RFC requirement: RFC4271-8.2.2-44 positive -- an OpenCollisionDump on a running Peer in OpenConfirm (Session.CloseWithNotification 6/7) writes one Cease 6/7, stops a running ConnectRetryTimer with the HoldTimer and KeepaliveTimer, drops the TCP connection and the Session, and moves the ConnectRetryCounter from 0 to 1.
func TestRFC4271OpenConfirmEventsReleaseTheConnection(t *testing.T) {
	zeroMarker := automaticStartMessage(4)
	clear(zeroMarker[:message.MarkerLen])
	shortLength := automaticStartMessage(4)
	shortLength[17] = message.HeaderLen - 1
	badVersion := message.PackTo(&message.Open{Version: 3, MyAS: 65001, HoldTime: 90, BGPIdentifier: 0x02020202}, nil)

	send := func(wire []byte) func(*testing.T, *openSentNeighbor) {
		return func(t *testing.T, n *openSentNeighbor) {
			t.Helper()
			_, err := n.conn.Write(wire)
			require.NoError(t, err)
		}
	}
	for _, tc := range []struct {
		name string
		end  func(*testing.T, *openSentNeighbor)
		code [2]byte
	}{
		{"RFC4271-8.2.2-40 AutomaticStop", func(t *testing.T, n *openSentNeighbor) {
			t.Helper()
			require.NoError(t, n.session.teardownAutomatic(message.NotifyCeaseOutOfResources, ""))
		}, [2]byte{6, message.NotifyCeaseOutOfResources}},
		{"RFC4271-8.2.2-41 HoldTimer", func(t *testing.T, n *openSentNeighbor) {
			t.Helper()
			n.session.timers.SetHoldTime(150 * time.Millisecond)
			n.session.timers.StartHoldTimer()
		}, [2]byte{4, 0}},
		{"RFC4271-8.2.2-43 Marker", send(zeroMarker), [2]byte{1, 1}},
		{"RFC4271-8.2.2-43 Length", send(shortLength), [2]byte{1, 2}},
		{"RFC4271-8.2.2-43 OPEN", send(badVersion), [2]byte{5, 2}},
		{"RFC4271-8.2.2-44 OpenCollisionDump", func(t *testing.T, n *openSentNeighbor) {
			t.Helper()
			require.NoError(t, n.session.CloseWithNotification(message.NotifyCease, message.NotifyCeaseConnectionCollision))
		}, [2]byte{6, message.NotifyCeaseConnectionCollision}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := startOpenConfirmNeighbor(t)
			require.Equal(t, uint32(0), n.peer.ConnectRetryCounter())
			n.session.timers.StartConnectRetryTimer()
			require.True(t, n.session.timers.IsConnectRetryTimerRunning())

			tc.end(t, n)

			requireReleased(t, n, [][2]byte{tc.code}, 1)
			require.Equal(t, fsm.StateIdle, n.session.State())
		})
	}
}

// TestRFC4271OpenConfirmKeepaliveRunsNoTeardown is the input none of those rows
// names: a well-formed KEEPALIVE, before the HoldTimer expires, with no stop.
//
// VALIDATES: Established, no NOTIFICATION for 500 ms, the same Session and TCP
// connection, and the ConnectRetryCounter left at 3.
// PREVENTS: an OpenConfirm that ends the connection on any event.
//
// RFC requirement: RFC4271-8.2.2-40 negative -- with no AutomaticStop, a running Peer in OpenConfirm that receives a KEEPALIVE reaches Established, writes no Cease in 500 ms, keeps its Session and TCP connection, and leaves its ConnectRetryCounter at 3.
// RFC requirement: RFC4271-8.2.2-41 negative -- a running Peer in OpenConfirm that receives a KEEPALIVE before its HoldTimer expires reaches Established, writes no Hold Timer Expired NOTIFICATION in 500 ms, keeps its Session and TCP connection, and leaves its ConnectRetryCounter at 3.
// RFC requirement: RFC4271-8.2.2-43 negative -- a KEEPALIVE with a correct header received by a running Peer in OpenConfirm draws no NOTIFICATION in 500 ms; the Peer reaches Established, keeps its Session and TCP connection, and leaves its ConnectRetryCounter at 3.
// RFC requirement: RFC4271-8.2.2-44 negative -- with no OpenCollisionDump, a running Peer in OpenConfirm that receives a KEEPALIVE reaches Established, writes no Cease in 500 ms, keeps its Session and TCP connection, and leaves its ConnectRetryCounter at 3.
func TestRFC4271OpenConfirmKeepaliveRunsNoTeardown(t *testing.T) {
	n := startOpenConfirmNeighbor(t)
	for range 3 {
		n.peer.connectRetryCounter.Increment()
	}

	_, err := n.conn.Write(automaticStartMessage(4))
	require.NoError(t, err)
	delayOpenAwait(t, func() bool { return n.session.State() == fsm.StateEstablished })
	wire, closed := n.readUntil(t, 500*time.Millisecond)

	require.Empty(t, notifications(t, wire))
	require.False(t, closed, "the TCP connection stays up")
	require.Same(t, n.session, n.peer.currentSession())
	require.Equal(t, fsm.StateEstablished, n.session.State())
	require.Equal(t, uint32(3), n.peer.ConnectRetryCounter())
}

// TestRFC4271OpenConfirmKeepaliveTimerSendsAndRestarts keeps a Session in
// OpenConfirm for two 30 s keepalive intervals (Event 11, twice).
//
// VALIDATES: one KEEPALIVE per interval, and OpenConfirm after each. The second one
// needs the restart.
// PREVENTS: a single KEEPALIVE, or a timer event that moves the state.
//
// RFC requirement: RFC4271-8.2.2-42 positive -- a Session held in OpenConfirm with 90 s negotiated writes one KEEPALIVE in each of two successive 30 s keepalive intervals, so the timer restarted after the first expiry, and is in OpenConfirm after both.
func TestRFC4271OpenConfirmKeepaliveTimerSendsAndRestarts(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	require.NoError(t, f.session.handleOpen(validOpenBody()))
	f.requireOneKeepalivePerInterval(t)
}

// TestRFC4271OpenConfirmWithoutKeepaliveTimerSendsNothing negotiates a zero hold
// time, so the KeepaliveTimer never starts and Event 11 never comes.
//
// VALIDATES: only the KEEPALIVE that answers the OPEN, in ten minutes.
// PREVENTS: KEEPALIVEs sent on a schedule that is not the KeepaliveTimer's.
//
// RFC requirement: RFC4271-8.2.2-42 negative -- a Session in OpenConfirm with a zero negotiated hold time runs no KeepaliveTimer, and in ten minutes writes no KEEPALIVE after the one that answered the OPEN.
func TestRFC4271OpenConfirmWithoutKeepaliveTimerSendsNothing(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	open := validOpenBody()
	open[3], open[4] = 0, 0
	require.NoError(t, f.session.handleOpen(open))
	require.False(t, f.session.timers.IsKeepaliveTimerRunning())

	f.clock.Add(10 * time.Minute)

	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.Equal(t, 1, f.keepalives(t))
}
