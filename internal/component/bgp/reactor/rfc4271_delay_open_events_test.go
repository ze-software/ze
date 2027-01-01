// Design: docs/architecture/behavior/fsm.md -- the DelayOpen action lists of Connect and Active
// Related: session_delay_open.go -- delayOpenExpired, the Event 12 wire action
// Related: delay_open_test.go -- startDelayOpenPeer and the wire helpers
// Related: peer_run_backoff_test.go -- backoffClock records the Peer's retry wait
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.2, Connect and Active, Events 12, 16-18, 20 and 24

package reactor

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/test/sim"
)

// delayOpenEventDelay is the DelayOpenTime of the Session tests in this file. It
// is below 90 s, the shortest jittered ConnectRetryTime, so a ConnectRetryTimer
// armed beside the DelayOpenTimer is still running when the delay ends.
const delayOpenEventDelay = 60 * time.Second

// delayOpenEventFixture is a Session whose TCP connection has just come up, on a
// fake clock. Every timer callback runs inside clock.Add.
type delayOpenEventFixture struct {
	session *Session
	conn    *recordingConn
	clock   *sim.FakeClock
}

// newDelayOpenEventFixture starts a Session in state (Connect or Active), arms its
// ConnectRetryTimer, and then completes the TCP connection. Ze's retry wait lives
// in the Peer run loop, so the test arms the Session's own timer: without that, an
// assertion that an event stopped it would hold whatever the event did.
func newDelayOpenEventFixture(t *testing.T, state fsm.State, delay time.Duration) *delayOpenEventFixture {
	t.Helper()
	f := &delayOpenEventFixture{conn: &recordingConn{}, clock: sim.NewFakeClock(time.Now())}

	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionActive
	if state == fsm.StateActive {
		settings.Connection = ConnectionPassive
	}
	settings.ReceiveHoldTime = 90 * time.Second
	settings.DelayOpen = delay
	f.session = NewSession(settings)
	f.session.SetClock(f.clock)
	t.Cleanup(func() {
		f.session.timers.StopAll()
		f.session.closeConn()
	})
	require.NoError(t, f.session.Start())
	require.Equal(t, state, f.session.State())
	f.armConnectRetry(t)
	require.NoError(t, f.session.connectionEstablished(f.conn))
	return f
}

// armConnectRetry starts the Session's ConnectRetryTimer.
func (f *delayOpenEventFixture) armConnectRetry(t *testing.T) {
	t.Helper()
	f.session.timers.StartConnectRetryTimer()
	require.True(t, f.session.timers.IsConnectRetryTimerRunning(), "precondition: the ConnectRetryTimer runs")
}

// sent returns the type of each message written on the connection, in order.
func (f *delayOpenEventFixture) sent(t *testing.T) []msgtype.MessageType {
	t.Helper()
	types := []msgtype.MessageType{}
	for _, msg := range splitMessages(t, f.conn.written()) {
		types = append(types, msgtype.MessageType(msg[message.HeaderLen-1]))
	}
	return types
}

// requireHeld asserts that the Session waits for its DelayOpenTimer in state: it
// has written nothing and has no HoldTimer.
func (f *delayOpenEventFixture) requireHeld(t *testing.T, state fsm.State) {
	t.Helper()
	require.Equal(t, state, f.session.State())
	require.Empty(t, f.conn.written(), "nothing is sent while the DelayOpenTimer runs")
	require.True(t, f.session.timers.IsDelayOpenTimerRunning())
	require.False(t, f.session.timers.IsHoldTimerRunning())
}

// delayOpenStates are the two states that hold a connection for DelayOpen. Each
// is the name of the subtest that carries its row.
var delayOpenStates = []fsm.State{fsm.StateConnect, fsm.StateActive}

// TestRFC4271DelayOpenTCPSuccessHoldsTheOpen completes the TCP connection of a
// Session with DelayOpen set, once from Connect and once from Active.
//
// VALIDATES: the running ConnectRetryTimer stops, no byte is sent, the state does
// not change, and the DelayOpenTimer ends exactly one DelayOpenTime later.
// PREVENTS: an OPEN sent at once, or a delay that is not the configured one.
//
// RFC requirement: RFC4271-8.2.2-31 positive -- in Connect with DelayOpen set to 60 s, TCP success stops a running ConnectRetryTimer, writes nothing and stays in Connect with the DelayOpenTimer running until 1 ns before 60 s, and the OPEN leaves at 60 s.
// RFC requirement: RFC4271-8.2.2-32 positive -- in Active with DelayOpen set to 60 s, TCP success stops a running ConnectRetryTimer, writes nothing and stays in Active with the DelayOpenTimer running until 1 ns before 60 s, and the OPEN leaves at 60 s.
func TestRFC4271DelayOpenTCPSuccessHoldsTheOpen(t *testing.T) {
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			f := newDelayOpenEventFixture(t, state, delayOpenEventDelay)
			require.False(t, f.session.timers.IsConnectRetryTimerRunning(), "ConnectRetryTimer stopped")
			f.requireHeld(t, state)

			f.clock.Add(delayOpenEventDelay - time.Nanosecond)
			f.requireHeld(t, state)
			f.clock.Add(time.Nanosecond)
			require.Equal(t, []msgtype.MessageType{msgtype.TypeOPEN}, f.sent(t))
		})
	}
}

// TestRFC4271NoDelayOpenTCPSuccessSendsTheOpen is the same TCP success with
// DelayOpen not set.
//
// VALIDATES: the OPEN is on the wire at once, the state is OpenSent, and no
// DelayOpenTimer runs.
// PREVENTS: a hold applied to a peer that did not ask for one.
//
// RFC requirement: RFC4271-8.2.2-31 negative -- in Connect with DelayOpen not set, TCP success writes one OPEN at once, enters OpenSent instead of staying in Connect, and starts no DelayOpenTimer.
// RFC requirement: RFC4271-8.2.2-32 negative -- in Active with DelayOpen not set, TCP success writes one OPEN at once, enters OpenSent instead of staying in Active, and starts no DelayOpenTimer.
func TestRFC4271NoDelayOpenTCPSuccessSendsTheOpen(t *testing.T) {
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			f := newDelayOpenEventFixture(t, state, 0)
			require.Equal(t, []msgtype.MessageType{msgtype.TypeOPEN}, f.sent(t))
			require.Equal(t, fsm.StateOpenSent, f.session.State())
			require.False(t, f.session.timers.IsDelayOpenTimerRunning())
		})
	}
}

// TestRFC4271DelayOpenExpirySendsTheOpen lets the DelayOpenTimer expire (Event 12)
// with a ConnectRetryTimer running beside it.
//
// VALIDATES: exactly one OPEN, OpenSent, both timers stopped, and a HoldTimer of
// 120 s, larger than the 90 s hold time the Session offers.
// PREVENTS: an expiry that leaves OpenSent unbounded, or a timer from the wait.
//
// RFC requirement: RFC4271-8.2.2-29 positive -- when the DelayOpenTimer expires in Connect, the Session writes one OPEN, enters OpenSent, and runs its HoldTimer with 120 s left, above the 90 s hold time it offers.
// RFC requirement: RFC4271-8.2.2-30 positive -- when the DelayOpenTimer expires in Active, the Session stops a running ConnectRetryTimer and the DelayOpenTimer, writes one OPEN, enters OpenSent, and runs its HoldTimer with 120 s left, above the 90 s hold time it offers.
func TestRFC4271DelayOpenExpirySendsTheOpen(t *testing.T) {
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			f := newDelayOpenEventFixture(t, state, delayOpenEventDelay)
			f.armConnectRetry(t)

			f.clock.Add(delayOpenEventDelay)

			require.Equal(t, []msgtype.MessageType{msgtype.TypeOPEN}, f.sent(t))
			require.Equal(t, fsm.StateOpenSent, f.session.State())
			require.False(t, f.session.timers.IsConnectRetryTimerRunning(), "ConnectRetryTimer set to zero")
			require.False(t, f.session.timers.IsDelayOpenTimerRunning(), "DelayOpenTimer stopped and cleared")
			hold := f.session.timers.HoldBudget()
			require.Equal(t, fsm.HoldBudgetArmed, hold.State)
			require.Equal(t, 120*time.Second, hold.Remaining)
			require.Greater(t, hold.Remaining, f.session.settings.ReceiveHoldTime, "a large value")
		})
	}
}

// TestRFC4271DelayOpenBeforeExpirySendsNothing stops 1 ns before Event 12.
//
// VALIDATES: no OPEN, no HoldTimer and no state change before the expiry.
// PREVENTS: the Event 12 actions running for any other reason.
//
// RFC requirement: RFC4271-8.2.2-29 negative -- 1 ns before the DelayOpenTimer expires, a Session in Connect has written nothing, runs no HoldTimer, and is still in Connect.
// RFC requirement: RFC4271-8.2.2-30 negative -- 1 ns before the DelayOpenTimer expires, a Session in Active has written nothing, runs no HoldTimer, still runs its DelayOpenTimer and a ConnectRetryTimer armed beside it, and is still in Active.
func TestRFC4271DelayOpenBeforeExpirySendsNothing(t *testing.T) {
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			f := newDelayOpenEventFixture(t, state, delayOpenEventDelay)
			f.armConnectRetry(t)
			f.clock.Add(delayOpenEventDelay - time.Nanosecond)
			f.requireHeld(t, state)
			require.True(t, f.session.timers.IsConnectRetryTimerRunning(), "no event stopped it")
		})
	}
}

// TestRFC4271DelayOpenReceivedOpenConfirms delivers the peer's OPEN while the
// DelayOpenTimer runs (Event 20), with a hold time of 30 s and of zero.
//
// VALIDATES: an OPEN then a KEEPALIVE, OpenConfirm, and both wait timers stopped.
// With 30 s negotiated the HoldTimer has 30 s left and one more KEEPALIVE leaves
// within 10 s. With zero negotiated neither timer runs and nothing else is sent in
// ten minutes.
// PREVENTS: the two messages in the wrong order, a second OPEN when the delay
// would have ended, or a timer that a zero hold time forbids.
//
// RFC requirement: RFC4271-8.2.2-34 positive -- an OPEN received in Connect while the DelayOpenTimer runs stops that timer and a running ConnectRetryTimer, writes an OPEN then a KEEPALIVE, and enters OpenConfirm; with 30 s negotiated the HoldTimer has 30 s left and a periodic KEEPALIVE leaves within 10 s, and with zero negotiated neither timer runs and nothing more is sent in ten minutes.
// RFC requirement: RFC4271-8.2.2-35 positive -- an OPEN received in Active while the DelayOpenTimer runs stops that timer and a running ConnectRetryTimer, writes an OPEN then a KEEPALIVE, and enters OpenConfirm; with 30 s negotiated the HoldTimer has 30 s left and a periodic KEEPALIVE leaves within 10 s, and with zero negotiated neither timer runs and nothing more is sent in ten minutes.
func TestRFC4271DelayOpenReceivedOpenConfirms(t *testing.T) {
	answer := []msgtype.MessageType{msgtype.TypeOPEN, msgtype.TypeKEEPALIVE}
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			for _, holdSeconds := range []byte{30, 0} {
				f := newDelayOpenEventFixture(t, state, delayOpenEventDelay)
				f.armConnectRetry(t)
				open := validOpenBody()
				open[3], open[4] = 0, holdSeconds

				require.NoError(t, f.session.handleOpen(open))

				require.Equal(t, answer, f.sent(t))
				require.Equal(t, fsm.StateOpenConfirm, f.session.State())
				require.False(t, f.session.timers.IsConnectRetryTimerRunning(), "ConnectRetryTimer set to zero")
				require.False(t, f.session.timers.IsDelayOpenTimerRunning(), "DelayOpenTimer stopped and cleared")
				hold := f.session.timers.HoldBudget()
				if holdSeconds == 0 {
					require.Equal(t, fsm.HoldBudgetDisabled, hold.State)
					require.False(t, f.session.timers.IsKeepaliveTimerRunning())
					f.clock.Add(10 * time.Minute)
					require.Equal(t, answer, f.sent(t))
					continue
				}
				require.Equal(t, fsm.HoldBudgetArmed, hold.State)
				require.Equal(t, 30*time.Second, hold.Remaining)
				f.clock.Add(10 * time.Second)
				require.Equal(t, append(append([]msgtype.MessageType{}, answer...), msgtype.TypeKEEPALIVE), f.sent(t))
			}
		})
	}
}

// TestRFC4271ReceivedOpenWithoutDelayOpenSendsNoSecondOpen delivers the same OPEN
// to a Session whose DelayOpenTimer does not run: it sent its OPEN on TCP success.
//
// VALIDATES: the received OPEN is answered by one KEEPALIVE and no OPEN.
// PREVENTS: Event 20's list running for Event 19, which would send two OPENs.
//
// RFC requirement: RFC4271-8.2.2-34 negative -- when a Session that came from Connect runs no DelayOpenTimer, it is in OpenSent when the peer's OPEN arrives and answers it with a KEEPALIVE only, never a second OPEN.
// RFC requirement: RFC4271-8.2.2-35 negative -- when a Session that came from Active runs no DelayOpenTimer, it is in OpenSent when the peer's OPEN arrives and answers it with a KEEPALIVE only, never a second OPEN.
func TestRFC4271ReceivedOpenWithoutDelayOpenSendsNoSecondOpen(t *testing.T) {
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			f := newDelayOpenEventFixture(t, state, 0)
			require.Equal(t, fsm.StateOpenSent, f.session.State())
			f.conn.reset()

			require.NoError(t, f.session.handleOpen(validOpenBody()))

			require.Equal(t, []msgtype.MessageType{msgtype.TypeKEEPALIVE}, f.sent(t))
		})
	}
}

// TestRFC4271ConnectDelayOpenFailureRetriesAndListens closes the TCP connection of
// a running Peer that dialed it and holds its OPEN in Connect (Event 18). The Peer
// also accepts connections. Its ordinary backoff is an hour.
//
// VALIDATES: the old Session is in Active with its DelayOpenTimer stopped and its
// socket gone, the Peer asks for one jittered ConnectRetryTime (90 s to 120 s) and
// not its backoff, and an inbound connection handed to it during that wait reaches
// Established.
// PREVENTS: a retry on the backoff, or a Peer deaf until the retry is due.
//
// RFC requirement: RFC4271-8.2.2-33 positive -- when the TCP connection of a running Peer fails in Connect with the DelayOpenTimer running, the Session stops that timer and enters Active, the Peer waits one jittered ConnectRetryTime (90 s to 120 s) and not its one-hour backoff, and an inbound connection handed to it during that wait establishes.
func TestRFC4271ConnectDelayOpenFailureRetriesAndListens(t *testing.T) {
	backoff := newBackoffClock()
	peer, old, far, _ := startDelayOpenPeer(t, false, 240*time.Second, func(peer *Peer) {
		peer.SetClock(backoff)
	})
	require.Equal(t, fsm.StateConnect, old.State())

	closeConnQuietly(far)

	requireBackoffBase(t, backoff.awaitWait(t), fsm.DefaultConnectRetryTime, "the initial value")
	require.Nil(t, peer.currentSession(), "the failed connection is released")
	require.Nil(t, old.Conn())
	require.Equal(t, fsm.StateActive, old.State())
	require.False(t, old.timers.IsDelayOpenTimerRunning())

	remote, local := collisionProofTCPPair(t)
	require.Equal(t, inboundKept, peer.setInboundConnection(local))
	delayOpenWrite(t, remote, delayOpenRemote(0x02020202))
	delayOpenReadType(t, remote, 1)
	delayOpenReadType(t, remote, 4)
	delayOpenWrite(t, remote, &message.Keepalive{})
	delayOpenAwait(t, func() bool {
		next := peer.currentSession()
		return next != nil && next.State() == fsm.StateEstablished
	})
}

// refusedDialer fails every dial, as a neighbor with no listener does.
type refusedDialer struct{}

var errDialRefused = errors.New("connection refused")

func (refusedDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errDialRefused
}

// TestRFC4271ConnectFailureWithoutDelayOpenGoesIdle fails the dial of a Session
// that has DelayOpen set. The TCP connection never came up, so the DelayOpenTimer
// does not run when Event 18 arrives.
//
// VALIDATES: Idle, no ConnectRetryTimer, and no retry deadline handed to the Peer.
// PREVENTS: the running-timer branch chosen from the setting and not the timer.
//
// RFC requirement: RFC4271-8.2.2-33 negative -- when the TCP connection fails in Connect with DelayOpen set but the DelayOpenTimer not running, the Session enters Idle and not Active, and stops a running ConnectRetryTimer instead of restarting it.
func TestRFC4271ConnectFailureWithoutDelayOpenGoesIdle(t *testing.T) {
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionActive
	settings.DelayOpen = delayOpenEventDelay
	session := NewSession(settings)
	session.SetClock(sim.NewFakeClock(time.Now()))
	session.SetDialer(refusedDialer{})
	t.Cleanup(session.timers.StopAll)
	require.NoError(t, session.Start())
	require.Equal(t, fsm.StateConnect, session.State())
	session.timers.StartConnectRetryTimer()
	require.True(t, session.timers.IsConnectRetryTimerRunning())

	require.ErrorIs(t, session.Connect(t.Context()), errDialRefused)

	require.Equal(t, fsm.StateIdle, session.State())
	require.False(t, session.timers.IsConnectRetryTimerRunning())
	require.Nil(t, session.timers.ConnectRetryBudget(), "no retry deadline")
}

// endDelayOpenHoldWith sends notification to a running Peer that holds its OPEN,
// from Connect or Active, with its ConnectRetryCounter at 2. It asserts the
// teardown both NOTIFICATIONs share and returns the counter after it.
func endDelayOpenHoldWith(t *testing.T, state fsm.State, notification *message.Notification) uint32 {
	t.Helper()
	peer, session, far, _ := startDelayOpenPeer(t, state == fsm.StateActive, 240*time.Second)
	require.Equal(t, state, session.State())
	peer.connectRetryCounter.Increment()
	peer.connectRetryCounter.Increment()
	session.timers.StartConnectRetryTimer()
	require.True(t, session.timers.IsConnectRetryTimerRunning())

	// Before the write: the Peer can close the pipe as soon as it has read the
	// NOTIFICATION, and a closed pipe takes no deadline.
	require.NoError(t, far.SetReadDeadline(time.Now().Add(5*time.Second)))
	delayOpenWrite(t, far, notification)

	var octet [1]byte
	n, err := far.Read(octet[:])
	require.Zero(t, n, "a NOTIFICATION is not answered")
	require.ErrorIs(t, err, io.EOF, "the TCP connection is dropped")
	delayOpenAwait(t, func() bool { return peer.currentSession() != session })
	require.Equal(t, fsm.StateIdle, session.State())
	require.Nil(t, session.Conn())
	require.False(t, session.timers.IsConnectRetryTimerRunning(), "ConnectRetryTimer set to zero")
	require.False(t, session.timers.IsDelayOpenTimerRunning(), "DelayOpenTimer stopped and reset")
	require.False(t, session.timers.IsHoldTimerRunning())
	require.False(t, session.timers.IsKeepaliveTimerRunning())
	return peer.ConnectRetryCounter()
}

// TestRFC4271DelayOpenVersionErrorReleasesTheConnection sends a version error
// NOTIFICATION (Event 24) to a running Peer whose DelayOpenTimer runs.
//
// VALIDATES: EOF with no byte before it, the Session dropped in Idle with its four
// timers stopped, and the ConnectRetryCounter left at 2.
// PREVENTS: the other Event 24 branch, whose list adds a counter increment.
//
// RFC requirement: RFC4271-8.2.2-36 positive -- a running Peer in Connect or Active with the DelayOpenTimer running that receives NOTIFICATION 2/1 writes nothing, drops the TCP connection, stops a running ConnectRetryTimer and the DelayOpenTimer, drops the Session in Idle, and leaves its ConnectRetryCounter at 2.
func TestRFC4271DelayOpenVersionErrorReleasesTheConnection(t *testing.T) {
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			counter := endDelayOpenHoldWith(t, state, &message.Notification{
				ErrorCode: message.NotifyOpenMessage, ErrorSubcode: message.NotifyOpenUnsupportedVersion, Data: []byte{0, 4},
			})
			require.Equal(t, uint32(2), counter, "this branch has no counter action")
		})
	}
}

// TestRFC4271DelayOpenCeaseCountsTheAttempt sends a Cease (Event 25) instead.
//
// VALIDATES: the ConnectRetryCounter goes from 2 to 3.
// PREVENTS: every NOTIFICATION treated as the version error.
//
// RFC requirement: RFC4271-8.2.2-36 negative -- a NOTIFICATION that is not a version error (Cease 6/2), received in Connect or Active with the DelayOpenTimer running, does not take the Event 24 branch: the ConnectRetryCounter goes from 2 to 3.
func TestRFC4271DelayOpenCeaseCountsTheAttempt(t *testing.T) {
	for _, state := range delayOpenStates {
		t.Run(state.String(), func(t *testing.T) {
			counter := endDelayOpenHoldWith(t, state, &message.Notification{
				ErrorCode: message.NotifyCease, ErrorSubcode: message.NotifyCeaseAdminShutdown,
			})
			require.Equal(t, uint32(3), counter)
		})
	}
}
