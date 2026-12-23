// Design: docs/architecture/behavior/fsm-established.md -- the Established action lists for Events 8, 10, 11 and 23
// Related: rfc8654_fatal_length_cleanup_test.go -- the fixture with a real RIB and a downstream peer
// Related: peer_run.go -- runOnce reports the session closed before the next cycle starts
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.2, Established state, and erratum 2838

package reactor

import (
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// establishedNotifications returns the (code, subcode) of each NOTIFICATION the
// Peer has written to this neighbor.
func establishedNotifications(p *lowLivePeer) [][2]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out [][2]byte
	for _, frame := range p.frames {
		if frame[18] == byte(msgtype.TypeNOTIFICATION) {
			out = append(out, [2]byte{frame[19], frame[20]})
		}
	}
	return out
}

// closedCounterObserver records the ConnectRetryCounter of one Peer when its
// session is reported closed. The run loop makes that report before it can start
// the next cycle, and after an AutomaticStop it starts that cycle at once with an
// AutomaticStart, which sets the counter to 0. A later read could miss the 1.
type closedCounterObserver struct {
	peer     *Peer
	counters chan uint32
}

func (o *closedCounterObserver) OnPeerEstablished(*Peer) {}

func (o *closedCounterObserver) OnPeerClosed(peer *Peer, _ sessionClose) {
	if peer != o.peer {
		return
	}
	select {
	case o.counters <- peer.ConnectRetryCounter():
	default: // One session ends in each case; a second report changes no answer.
	}
}

// TestRFC4271EstablishedEventsDeleteTheRoutes ends an Established session that has
// two routes in the Adj-RIB-In and the Loc-RIB, both advertised to a second peer
// over TCP. One event per case ends it, with the Session's ConnectRetryTimer
// running first.
//
// VALIDATES: exactly one NOTIFICATION with the code of the event, then EOF; the
// Session dropped in Idle with its three timers stopped; the counter moved from 0
// to 1; both routes gone from the Adj-RIB-In and the Loc-RIB, and withdrawn from
// the second peer, which stays Established.
// PREVENTS: a teardown that is complete on the wire and leaves the dead peer's
// routes installed or advertised.
//
// RFC requirement: RFC4271-8.2.2-45 positive -- an AutomaticStop on an Established Peer (Session.teardownAutomatic, subcode 8) writes one Cease 6/8, stops a running ConnectRetryTimer with the HoldTimer and KeepaliveTimer, removes both routes received on the connection from the Adj-RIB-In and the Loc-RIB and withdraws them from a second peer, drops the TCP connection and the Session, and moves the ConnectRetryCounter from 0 to 1.
// RFC requirement: RFC4271-8.2.2-48 positive -- an OpenCollisionDump on an Established Peer (Session.CloseWithNotification 6/7) writes one Cease 6/7, stops a running ConnectRetryTimer with the HoldTimer and KeepaliveTimer, removes both routes received on the connection from the Adj-RIB-In and the Loc-RIB and withdraws them from a second peer, drops the TCP connection and the Session, and moves the ConnectRetryCounter from 0 to 1.
// RFC requirement: RFC4271-8.2.2-49 positive -- HoldTimer expiry on an Established Peer removes both routes received on the connection from the Adj-RIB-In and the Loc-RIB and withdraws them from a second peer.
func TestRFC4271EstablishedEventsDeleteTheRoutes(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*testing.T, *Session)
		code [2]byte
	}{
		{"RFC4271-8.2.2-45 AutomaticStop", func(t *testing.T, s *Session) {
			t.Helper()
			require.NoError(t, s.teardownAutomatic(message.NotifyCeaseOutOfResources, ""))
		}, [2]byte{6, message.NotifyCeaseOutOfResources}},
		{"RFC4271-8.2.2-48 OpenCollisionDump", func(t *testing.T, s *Session) {
			t.Helper()
			require.NoError(t, s.CloseWithNotification(message.NotifyCease, message.NotifyCeaseConnectionCollision))
		}, [2]byte{6, message.NotifyCeaseConnectionCollision}},
		{"RFC4271-8.2.2-49 HoldTimer", func(t *testing.T, s *Session) {
			t.Helper()
			s.timers.SetHoldTime(200 * time.Millisecond)
			s.timers.StartHoldTimer()
		}, [2]byte{4, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peers := fatalLengthInstalledPeers(t)
			source, recipient := peers[0], peers[1]
			session := source.peer.currentSession()
			require.NotNil(t, session)
			require.Equal(t, uint32(0), source.peer.ConnectRetryCounter())
			closed := &closedCounterObserver{peer: source.peer, counters: make(chan uint32, 1)}
			source.peer.reactor.addPeerObserver(closed)
			session.timers.StartConnectRetryTimer()
			require.True(t, session.timers.IsConnectRetryTimerRunning())

			tc.end(t, session)

			select {
			case counter := <-closed.counters:
				require.Equal(t, uint32(1), counter, "the ConnectRetryCounter is incremented by 1")
			case <-time.After(5 * time.Second):
				t.Fatal("the session was never reported closed")
			}
			lowEventually(t, func() bool { return source.peer.currentSession() != session }, "the Session dropped")
			require.Equal(t, fsm.StateIdle, session.State())
			require.False(t, session.timers.IsConnectRetryTimerRunning(), "ConnectRetryTimer set to zero")
			require.False(t, session.timers.IsHoldTimerRunning())
			require.False(t, session.timers.IsKeepaliveTimerRunning())
			select {
			case <-source.stopped:
			case <-time.After(5 * time.Second):
				t.Fatal("the TCP connection was never dropped")
			}
			require.NoError(t, source.remote.SetReadDeadline(time.Now().Add(time.Second)))
			var octet [1]byte
			_, err := source.remote.Read(octet[:])
			require.ErrorIs(t, err, io.EOF)
			require.Equal(t, [][2]byte{tc.code}, establishedNotifications(source))

			lowEventually(t, func() bool {
				_, routes := fatalLengthRIBSnapshot()
				return routes == 0
			}, "both routes deleted from the Adj-RIB-In")
			for _, prefix := range fatalLengthPrefixes() {
				lowEventually(t, func() bool {
					_, installed := locrib.Default().Lookup(family.IPv4Unicast, prefix)
					return !installed
				}, "the route deleted from the Loc-RIB")
			}
			lowEventually(t, func() bool {
				_, withdrawn := fatalLengthRecipientRoutes(t, recipient)
				return withdrawn == 3
			}, "both routes withdrawn from the second peer")
			require.Equal(t, PeerStateEstablished, recipient.peer.State())
		})
	}
}

// TestRFC4271EstablishedTrafficKeepsTheRoutes sends a KEEPALIVE and an UPDATE that
// changes the MED of both routes, with no stop, no collision and no expiry. The new
// MED at the second peer proves that the Peer processed them.
//
// VALIDATES: both routes stay in the Adj-RIB-In and the Loc-RIB and are never
// withdrawn; the same Session stays Established with its HoldTimer running; no
// NOTIFICATION, no peer-down, and the counter at 0.
// PREVENTS: routes deleted by an event that does not end the connection.
//
// RFC requirement: RFC4271-8.2.2-45 negative -- with no AutomaticStop, an Established Peer that receives a KEEPALIVE and an UPDATE keeps both routes in the Adj-RIB-In and the Loc-RIB, withdraws neither from a second peer, writes no NOTIFICATION, keeps its Session, and leaves the ConnectRetryCounter at 0.
// RFC requirement: RFC4271-8.2.2-48 negative -- with no OpenCollisionDump, an Established Peer that receives a KEEPALIVE and an UPDATE keeps both routes in the Adj-RIB-In and the Loc-RIB, withdraws neither from a second peer, writes no NOTIFICATION, keeps its Session, and leaves the ConnectRetryCounter at 0.
// RFC requirement: RFC4271-8.2.2-49 negative -- while its HoldTimer runs and has not expired, an Established Peer keeps both routes in the Adj-RIB-In and the Loc-RIB and withdraws neither from a second peer.
func TestRFC4271EstablishedTrafficKeepsTheRoutes(t *testing.T) {
	peers := fatalLengthInstalledPeers(t)
	source, recipient := peers[0], peers[1]
	session := source.peer.currentSession()
	require.NotNil(t, session)
	events := &peerDownRecorder{established: make(chan *Peer, 4), closed: make(chan *Peer, 4)}
	source.peer.reactor.addPeerObserver(events)

	source.send(t, automaticStartMessage(4))
	update := fatalLengthAnnouncement()
	update.PathAttributes = append(update.PathAttributes, 0x80, 4, 4, 0, 0, 0, 7) // MED 7
	source.send(t, message.PackTo(update, nil))
	lowEventually(t, func() bool { return fatalLengthRecipientMED(t, recipient) == 3 },
		"the new MED of both routes at the second peer")

	_, routes := fatalLengthRIBSnapshot()
	require.Equal(t, uint8(3), routes)
	for _, prefix := range fatalLengthPrefixes() {
		_, installed := locrib.Default().Lookup(family.IPv4Unicast, prefix)
		require.True(t, installed, "%s stays in the Loc-RIB", prefix)
	}
	_, withdrawn := fatalLengthRecipientRoutes(t, recipient)
	require.Zero(t, withdrawn)
	require.Empty(t, establishedNotifications(source))
	require.Empty(t, events.closed)
	require.Same(t, session, source.peer.currentSession())
	require.Equal(t, fsm.StateEstablished, session.State())
	require.True(t, session.timers.IsHoldTimerRunning())
	require.Equal(t, uint32(0), source.peer.ConnectRetryCounter())
}

// TestRFC4271EstablishedKeepaliveTimerSendsAndRestarts keeps a Session in
// Established for two 30 s keepalive intervals (Event 11, twice). Section 10 jitter
// puts each expiry 22.5 s to 30 s after the one before, so the counts are exact.
//
// VALIDATES: one KEEPALIVE per interval, the second of which needs the restart.
// PREVENTS: a peer that hears one KEEPALIVE and then closes on its hold timer.
//
// RFC requirement: RFC4271-8.2.2-46 positive -- an Established Session with 90 s negotiated writes one KEEPALIVE in each of two successive 30 s keepalive intervals, so the timer restarted after the first expiry, and is still Established.
func TestRFC4271EstablishedKeepaliveTimerSendsAndRestarts(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	require.NoError(t, f.session.handleOpen(validOpenBody()))
	require.NoError(t, f.session.handleKeepalive())
	require.Equal(t, fsm.StateEstablished, f.session.State())
	f.conn.reset()

	for _, step := range []struct {
		advance time.Duration
		want    int
	}{
		{22 * time.Second, 0}, // t=22
		{8 * time.Second, 1},  // t=30
		{14 * time.Second, 1}, // t=44
		{16 * time.Second, 2}, // t=60
	} {
		f.clock.Add(step.advance)
		require.Equal(t, step.want, f.keepalives(t), "KEEPALIVEs after another %s", step.advance)
		require.Equal(t, fsm.StateEstablished, f.session.State())
	}
}

// TestRFC4271EstablishedZeroHoldRunsNoKeepaliveTimer is the exception the row
// names: a zero negotiated hold time.
//
// VALIDATES: no KeepaliveTimer, and no byte written in ten minutes of Established.
// PREVENTS: a KeepaliveTimer started from the configured hold time.
//
// RFC requirement: RFC4271-8.2.2-46 negative -- an Established Session with a zero negotiated hold time runs no KeepaliveTimer and writes nothing in ten minutes.
func TestRFC4271EstablishedZeroHoldRunsNoKeepaliveTimer(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	open := validOpenBody()
	open[3], open[4] = 0, 0
	require.NoError(t, f.session.handleOpen(open))
	require.NoError(t, f.session.handleKeepalive())
	require.Equal(t, fsm.StateEstablished, f.session.State())
	require.False(t, f.session.timers.IsKeepaliveTimerRunning())
	f.conn.reset()

	f.clock.Add(10 * time.Minute)

	require.Equal(t, fsm.StateEstablished, f.session.State())
	require.Empty(t, f.conn.written())
}
