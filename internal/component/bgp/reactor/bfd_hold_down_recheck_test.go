// Design: docs/architecture/behavior/fsm.md -- the BFD Hold-Down Timer.
// Related: session_bfd_strict.go -- releaseBFDHoldDown, bfdHoldDownPending, awaitBFDHoldDownRelease
// Related: openconfirm_keepalive_test.go -- the fixtures on a fake clock
// RFC: standards/rfc/drafts/draft-ietf-idr-bgp-bfd-strict-mode.txt -- Sections 8.6 and 10
package reactor

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"sync"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// holdDownPaths names the two orders of the peer's KEEPALIVE and BFD Up.
var holdDownPaths = []struct {
	name  string
	early bool
}{
	{name: "keepalive-before-up", early: true},
	{name: "keepalive-after-up", early: false},
}

// requireHeldInOpenConfirm requires a session that still serves the interval.
func requireHeldInOpenConfirm(t *testing.T, f *openConfirmFixture, when string) {
	t.Helper()
	require.Equal(t, fsm.StateOpenConfirm, f.session.State(), when)
	require.True(t, f.session.timers.IsBfdHoldDownTimerRunning(), when)
}

// lastNotification returns the code and subcode of the last message Ze wrote,
// which must be a NOTIFICATION.
func lastNotification(t *testing.T, f *openConfirmFixture) []byte {
	t.Helper()
	messages := splitMessages(t, f.conn.written())
	last := messages[len(messages)-1]
	require.Equal(t, byte(msgtype.TypeNOTIFICATION), last[message.HeaderLen-1])
	return last[message.HeaderLen : message.HeaderLen+2]
}

// TestBFDHoldDownMeasuresTheLatestUpTime flaps BFD inside the interval the way
// a neighbor's AdminDown does: no event that OpenConfirm acts on, and a new Up
// time.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 10: Established is permitted when
// "the BFD session has been Up for the desired amount of time". RFC 5882
// Section 4.2 is why the Down closes nothing.
//
// VALIDATES: Up at 0, Down at 10 and Up at 50 with an 80 s interval establishes
// at 130, and not at 80.
// PREVENTS: the first Up time deciding, which establishes with BFD Up for 30 s.
// MUTATION: release at expiry without reading the Up time again.
func TestBFDHoldDownMeasuresTheLatestUpTime(t *testing.T) {
	for _, tc := range holdDownPaths {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldDownFixture(t, tc.early, true)
			f.clock.Add(10 * time.Second)
			f.bfd, f.since = api.StateDown, f.clock.Now()
			f.clock.Add(40 * time.Second) // t=50.
			f.bfd, f.since = api.StateUp, f.clock.Now()
			require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
			require.NoError(t, f.session.handleKeepalive())

			f.clock.Add(30 * time.Second) // t=80, the end counted from the first Up.
			requireHeldInOpenConfirm(t, f, "BFD has been Up for 30 s of the 80 s")
			require.NoError(t, f.session.handleKeepalive())
			f.clock.Add(49 * time.Second) // t=129.
			requireHeldInOpenConfirm(t, f, "BFD has been Up for 79 s of the 80 s")
			f.clock.Add(time.Second) // t=130.
			require.Equal(t, fsm.StateEstablished, f.session.State())
			require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
		})
	}
}

// TestBFDHoldDownWaitsWhileBFDIsInInit ends the interval while a neighbor that
// switched BFD on again still completes the handshake.
//
// VALIDATES: the session neither establishes nor closes while BFD is in Init, and
// establishes once BFD has been Up for the whole interval.
// PREVENTS: a hold-down that ends in Init and establishes, and one that arms no
// timer for a BFD session that comes back.
// MUTATION: return false from bfdHoldDownPending for every state but Up.
func TestBFDHoldDownWaitsWhileBFDIsInInit(t *testing.T) {
	for _, tc := range holdDownPaths {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldDownFixture(t, tc.early, true)
			f.clock.Add(10 * time.Second)
			f.bfd, f.since = api.StateInit, f.clock.Now()
			f.clock.Add(30 * time.Second) // t=40.
			require.NoError(t, f.session.handleKeepalive())
			f.clock.Add(40 * time.Second) // t=80, the end counted from the first Up.
			requireHeldInOpenConfirm(t, f, "BFD is in Init")
			require.NoError(t, f.session.handleKeepalive())

			f.clock.Add(20 * time.Second) // t=100.
			f.bfd, f.since = api.StateUp, f.clock.Now()
			require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
			require.NoError(t, f.session.handleKeepalive())
			f.clock.Add(60 * time.Second) // t=160.
			requireHeldInOpenConfirm(t, f, "BFD has been Up for 60 s of the 80 s")
			require.NoError(t, f.session.handleKeepalive())
			f.clock.Add(19 * time.Second) // t=179.
			requireHeldInOpenConfirm(t, f, "BFD has been Up for 79 s of the 80 s")
			f.clock.Add(time.Second) // t=180.
			require.Equal(t, fsm.StateEstablished, f.session.State())
			for _, sent := range splitMessages(t, f.conn.written()) {
				require.NotEqual(t, byte(msgtype.TypeNOTIFICATION), sent[message.HeaderLen-1])
			}
		})
	}
}

// TestBFDHoldDownExpiryAfterCloseArmsNothing runs the timer callback after the
// session closed. That is a callback that waited for openMu behind the teardown.
//
// VALIDATES: a closed session arms no hold-down, although BFD still owes a part
// of the interval, and it keeps no reader waiting.
// PREVENTS: a timer that runs again and again on a session that is over.
// MUTATION: drop the OpenConfirm test from releaseBFDHoldDown.
func TestBFDHoldDownExpiryAfterCloseArmsNothing(t *testing.T) {
	f := newHoldDownFixture(t, true, true)
	f.clock.Add(10 * time.Second)
	f.since = f.clock.Now()
	f.session.handleConnectionClose()
	require.Equal(t, fsm.StateIdle, f.session.State())
	written := f.conn.written()

	f.session.releaseBFDHoldDown()
	require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
	require.False(t, f.session.bfdHoldsReader())
	f.clock.Add(5 * time.Minute)
	require.Equal(t, fsm.StateIdle, f.session.State())
	require.Equal(t, written, f.conn.written(), "a closed session sends nothing")
}

// TestBFDHoldDownHoldTimerExpiry lets the BGP hold timer end a wait that BFD in
// Init made longer, with no KEEPALIVE from the peer.
//
// RFC 4271 Section 8.2.2, OpenConfirm, Event 10: Ze "sends the NOTIFICATION
// message with the Error Code Hold Timer Expired" and "changes its state to
// Idle".
//
// VALIDATES: the session is still in OpenConfirm at 80 s, and the 90 s hold
// timer closes it with code 4. The hold-down does not establish it later.
// PREVENTS: a hold-down timer that outlives the hold timer's close.
func TestBFDHoldDownHoldTimerExpiry(t *testing.T) {
	sessionProblemLog(t)
	f := newHoldDownFixture(t, true, true)
	f.clock.Add(10 * time.Second)
	f.bfd, f.since = api.StateInit, f.clock.Now()
	f.clock.Add(70 * time.Second) // t=80.
	requireHeldInOpenConfirm(t, f, "BFD is in Init")

	f.clock.Add(10 * time.Second) // t=90.
	require.Equal(t, fsm.StateIdle, f.session.State())
	require.Equal(t, []byte{byte(message.NotifyHoldTimerExpired), 0}, lastNotification(t, f))
	written := f.conn.written()
	f.bfd, f.since = api.StateUp, f.clock.Now()
	f.clock.Add(5 * time.Minute)
	require.Equal(t, fsm.StateIdle, f.session.State())
	require.Equal(t, written, f.conn.written(), "a closed session sends nothing")
}

// TestBFDHoldDownCollisionLoser resolves a connection collision against a
// session in the interval.
//
// RFC 4271 Section 6.8: the local system "MUST examine all of its connections
// that are in the OpenConfirm state".
//
// VALIDATES: the comparison sees the session, the larger remote Identifier wins,
// and the loser gets Cease 6/7 and never establishes.
// PREVENTS: a session that waits for BFD escaping the comparison, or a hold-down
// that ends later on the loser.
func TestBFDHoldDownCollisionLoser(t *testing.T) {
	for _, tc := range holdDownPaths {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldDownFixture(t, tc.early, true)
			f.clock.Add(10 * time.Second)
			accept, closeExisting := f.session.detectCollision(0x01020302)
			require.True(t, accept)
			require.True(t, closeExisting)

			require.NoError(t, f.session.CloseWithNotification(message.NotifyCease, message.NotifyCeaseConnectionCollision))
			require.Equal(t, fsm.StateIdle, f.session.State())
			require.Equal(t, []byte{6, 7}, lastNotification(t, f))
			require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
			written := f.conn.written()
			f.clock.Add(5 * time.Minute)
			require.Equal(t, fsm.StateIdle, f.session.State())
			require.Equal(t, written, f.conn.written(), "a closed session sends nothing")
		})
	}
}

// TestPeerReasonNamesTheHoldDown reads what `show bgp peer` answers during the
// interval of a peer that already exchanged a NOTIFICATION.
//
// VALIDATES: state-reason is bfd-wait with the detail hold-down until the
// session establishes. A session that closed in the interval reports the
// NOTIFICATION again.
// PREVENTS: the previous Cease standing as the reason while Ze only waits, and
// a wait reported for a session that is over.
// MUTATION: drop the hold-down branch of stateReasonLocked.
func TestPeerReasonNamesTheHoldDown(t *testing.T) {
	for _, closed := range []bool{false, true} {
		name := "established"
		if closed {
			name = "closed"
		}
		t.Run(name, func(t *testing.T) {
			f := newHoldDownFixture(t, true, true)
			peer := NewPeer(f.session.settings)
			adapter := peerReasonAdapter(peer)
			peer.mu.Lock()
			peer.session = f.session
			peer.mu.Unlock()
			peer.setState(PeerStatePassive)
			peer.recordNotification(uint8(message.NotifyCease), message.NotifyCeaseBFDDown, plugin.NotifSent)

			info := onlyPeerReason(t, adapter)
			require.Equal(t, fsm.StateOpenConfirm, info.FSMState)
			require.Equal(t, plugin.PeerStateReasonBFDWait, info.StateReason)
			require.Equal(t, "hold-down", info.ReasonDetail)

			if closed {
				f.session.handleConnectionClose()
				require.Equal(t, plugin.PeerStateReasonNotificationSent, onlyPeerReason(t, adapter).StateReason)
				return
			}
			f.clock.Add(80 * time.Second)
			require.Equal(t, fsm.StateEstablished, f.session.State())
			require.Equal(t, plugin.PeerStateReasonNone, onlyPeerReason(t, adapter).StateReason)
		})
	}
}

// TestBFDReleaseKeepsTheUpdateUnreadUntilSetUp stops the callback of the
// transition to Established, which is where a Peer installs the receive context,
// and sends an UPDATE then.
//
// RFC 4271 Section 9: "An UPDATE message may be received only in the
// Established state."
//
// VALIDATES: the UPDATE stays unread although the FSM already reads Established,
// and is delivered once after the callback returned. That holds at the end of a
// hold-down and on a BFD Up that has none left.
// PREVENTS: an UPDATE parsed before the session knows how to read it.
// MUTATION: make bfdHoldsReader answer false in Established.
func TestBFDReleaseKeepsTheUpdateUnreadUntilSetUp(t *testing.T) {
	for _, served := range []bool{false, true} {
		name := "end-of-hold-down"
		if served {
			name = "no-hold-down-left"
		}
		t.Run(name, func(t *testing.T) {
			run, bfd := startHoldDownRunIn(t, api.StateDown)
			entered, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			t.Cleanup(unblock)
			run.session.fsm.SetCallback(func(_, to fsm.State, _ fsm.Event) {
				if to == fsm.StateEstablished {
					close(entered)
					<-release
				}
			})
			run.send(t, message.PackTo(message.NewKeepalive(), nil))
			delayOpenAwait(t, func() bool {
				return run.session.fsm.BfdSubState() == fsm.SubStateOpenSentConfirmedBfdUpPending
			})

			since := run.clock.Now()
			if served {
				since = since.Add(-holdDownInterval)
			}
			bfd.enteredAt(since)
			bfd.Store(int32(api.StateUp))
			released := make(chan error, 1)
			go func() {
				err := run.session.handleBFDEvent(fsm.EventBfdUp)
				if !served {
					run.clock.Add(holdDownInterval)
				}
				released <- err
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("the session did not reach Established")
			}
			require.Equal(t, fsm.StateEstablished, run.session.State())

			run.send(t, emptyUpdate())
			delayOpenAwait(t, func() bool {
				if len(run.delivered) > 2 {
					return true // The defect: the UPDATE was read.
				}
				run.session.pauseMu.Lock()
				defer run.session.pauseMu.Unlock()
				return run.session.resumeCh != nil
			})
			require.Len(t, run.delivered, 2, "only the OPEN and the KEEPALIVE are read")
			require.Equal(t, msgtype.TypeOPEN, <-run.delivered)
			require.Equal(t, msgtype.TypeKEEPALIVE, <-run.delivered)

			unblock()
			require.NoError(t, <-released)
			run.awaitUpdate(t)
			run.cancel()
			notifications, ended := run.end(t)
			require.ErrorIs(t, ended, context.Canceled)
			require.Empty(t, notifications, "the peer broke no rule")
			require.Empty(t, run.delivered, "the UPDATE is delivered once")
		})
	}
}

// TestBFDUpAfterKeepaliveKeepsTheFSMRule sends, in the interval that follows a
// KEEPALIVE received in OpenSent, two messages the hold must not cover.
//
// VALIDATES: a second OPEN draws FSM Error 5/2 with its message type (RFC 6608),
// and a NOTIFICATION ends the session with no answer. Neither is held.
// PREVENTS: a hold-down that leaves the session deaf to both.
func TestBFDUpAfterKeepaliveKeepsTheFSMRule(t *testing.T) {
	cease := message.PackTo(&message.Notification{
		ErrorCode: message.NotifyCease, ErrorSubcode: message.NotifyCeaseAdminShutdown,
	}, nil)
	for _, tc := range []struct {
		name string
		wire []byte
		want [][]byte
	}{
		{name: "second OPEN", wire: wellFormedOpen(), want: [][]byte{{5, 2, 1}}},
		{name: "NOTIFICATION", wire: cease},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run, bfd := startHoldDownRunIn(t, api.StateDown)
			run.send(t, message.PackTo(message.NewKeepalive(), nil))
			delayOpenAwait(t, func() bool {
				return run.session.fsm.BfdSubState() == fsm.SubStateOpenSentConfirmedBfdUpPending
			})
			bfd.enteredAt(run.clock.Now())
			bfd.Store(int32(api.StateUp))
			require.NoError(t, run.session.handleBFDEvent(fsm.EventBfdUp))
			require.Equal(t, fsm.StateOpenConfirm, run.session.State())

			run.send(t, tc.wire)
			notifications, ended := run.end(t)
			require.Error(t, ended)
			require.Equal(t, tc.want, notifications)
			require.Equal(t, fsm.StateIdle, run.session.State())
			require.False(t, run.session.timers.IsBfdHoldDownTimerRunning())
		})
	}
}

// TestBFDHoldDownPeekOwnsItsReadError fails the read of the header that the
// hold looks at. A socket reports a pending error once.
//
// VALIDATES: a network failure is counted once and returned as it is, an end
// inside the header is a read error, and an end between messages is an ordinary
// close that counts nothing.
// PREVENTS: the failure being dropped, so that the next read sees a plain close.
// MUTATION: return nil for the Peek error.
func TestBFDHoldDownPeekOwnsItsReadError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		wire  io.Reader
		want  error
		count float64
	}{
		{"network-failure", iotest.ErrReader(syscall.EHOSTUNREACH), syscall.EHOSTUNREACH, 1},
		{"end-inside-the-header", bytes.NewReader(emptyUpdate()[:10]), io.ErrUnexpectedEOF, 1},
		{"end-between-messages", bytes.NewReader(nil), ErrConnectionClosed, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldDownFixture(t, false, true)
			registry := newSpyRegistry()
			f.session.prefixMetrics = initReactorMetrics(registry, "test", "1.2.3.4", "65001")

			require.ErrorIs(t, f.session.awaitBFDHoldDownRelease(bufio.NewReader(tc.wire)), tc.want)

			var count float64
			if series := registry.counterVec("ze_wire_read_errors_total").get(f.session.addrLabel, "default"); series != nil {
				count = series.Value()
			}
			require.InDelta(t, tc.count, count, 0)
			closed := f.session.State() == fsm.StateIdle
			require.Equal(t, tc.count == 0, closed, "only an end between messages is a connection close here")
		})
	}
}
