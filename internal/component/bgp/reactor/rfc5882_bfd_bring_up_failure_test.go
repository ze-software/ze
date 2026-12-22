// Design: docs/architecture/bfd.md -- when a Down closes an adjacency.
// Related: peer_bfd.go -- runBFDSubscriber
// Related: session_bfd_strict.go -- handleBFDBringUpFailure
// Related: rfc5882_bfd_neighbor_admin_down_test.go -- subscribedFixture
// RFC: standards/rfc/short/rfc5882.md -- Sections 3.3 and 4.2.1
package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
)

// bfdMove is the change the engine sends for a session that goes from one state
// to another.
func bfdMove(from, to api.State) api.StateChange {
	return api.StateChange{State: to, Previous: api.PreviousStateOf(from)}
}

// requireClosedByBFD waits for the close and requires Cease / BFD Down.
func (f *subscribedFixture) requireClosedByBFD(t *testing.T) {
	t.Helper()
	delayOpenAwait(t, func() bool { return f.session.State() == fsm.StateIdle })
	require.Equal(t, []byte{byte(message.NotifyCease), message.NotifyCeaseBFDDown}, lastNotification(t, f.openConfirmFixture))
}

// TestBFDBringUpFailureKeepsEstablished switches BFD on again under a session
// that established while BFD was off, and lets the handshake fail.
//
// RFC 5882 Section 3.3: "The BFD state machine transitions that occur in the
// process of bringing up a BFD session in such situations SHOULD NOT cause a
// connectivity failure notification to the clients."
//
// RFC requirement: RFC5882-3.3-1 positive -- an Established BGP session stays Established and sends no NOTIFICATION when its BFD session goes from AdminDown to Down, or from Init to Down. The BFD handle is a fake.
//
// VALIDATES: AdminDown to Down and Init to Down leave the Established session
// alone, with nothing on the wire. The Up to Down that follows closes it with
// Cease / BFD Down (Section 4.2.1).
// PREVENTS: an operator who lifts a BFD shutdown losing the BGP session, and a
// client that then ignores every Down.
// MUTATION: deliver every BfdDown through deliverBFDEvent.
func TestBFDBringUpFailureKeepsEstablished(t *testing.T) {
	for _, tc := range []struct {
		name    string
		opening api.StateChange
		failure []api.StateChange
	}{
		{
			name:    "own-shutdown-lifted",
			opening: api.StateChange{State: api.StateAdminDown},
			failure: []api.StateChange{bfdMove(api.StateAdminDown, api.StateDown)},
		},
		{
			name:    "neighbor-back-and-handshake-lost",
			opening: neighborAdminDown,
			failure: []api.StateChange{bfdMove(api.StateDown, api.StateInit), bfdMove(api.StateInit, api.StateDown)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSubscribedFixture(t, 90*time.Second, tc.opening)
			require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
			require.NoError(t, f.session.handleKeepalive())
			require.Equal(t, fsm.StateEstablished, f.session.State())

			for _, change := range tc.failure {
				f.change(t, change)
			}
			// The subscriber takes the changes in order, so once it recorded this
			// one it is done with the Down.
			f.change(t, bfdMove(api.StateDown, api.StateInit))
			require.Equal(t, fsm.StateEstablished, f.session.State())
			f.requireNoNotification(t)

			f.change(t, bfdMove(api.StateInit, api.StateUp))
			f.change(t, bfdMove(api.StateUp, api.StateDown))
			f.requireClosedByBFD(t)
		})
	}
}

// TestBFDBringUpFailureClosesAStrictWait gives the same Init to Down to a strict
// session that is not Established.
//
// draft-ietf-idr-bgp-bfd-strict-mode Sections 8.5.2 and 8.6.2 close it: the
// session depends on that handshake.
//
// VALIDATES: OpenSent and OpenConfirm close with Cease / BFD Down.
// PREVENTS: the Established exception reaching a session that waits for BFD.
// MUTATION: return nil from handleBFDBringUpFailure in every state.
func TestBFDBringUpFailureClosesAStrictWait(t *testing.T) {
	t.Run("open-sent", func(t *testing.T) {
		f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateDown})
		require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
		require.Equal(t, fsm.StateOpenSent, f.session.State())
		f.change(t, bfdMove(api.StateDown, api.StateInit))
		f.change(t, bfdMove(api.StateInit, api.StateDown))
		f.requireClosedByBFD(t)
	})
	t.Run("open-confirm", func(t *testing.T) {
		f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateUp})
		f.startInterval(t, 90)
		f.change(t, neighborAdminDown)
		f.change(t, bfdMove(api.StateDown, api.StateInit))
		requireHeldInOpenConfirm(t, f.openConfirmFixture, "Init closes nothing")
		f.change(t, bfdMove(api.StateInit, api.StateDown))
		f.requireClosedByBFD(t)
	})
}

// TestBFDDownAfterALostUpClosesEstablished loses the Up between two Downs, so the
// peer's own reading says Down when the path fails.
//
// VALIDATES: the Down that left Up closes the session.
// PREVENTS: a client that compares the change with its last reading and takes the
// real failure for a repeat.
// MUTATION: work out the previous state from bfdReading instead of the change.
func TestBFDDownAfterALostUpClosesEstablished(t *testing.T) {
	f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateAdminDown})
	require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
	require.NoError(t, f.session.handleKeepalive())
	f.change(t, bfdMove(api.StateAdminDown, api.StateDown))
	f.change(t, bfdMove(api.StateUp, api.StateDown))
	f.requireClosedByBFD(t)
}

// TestBFDUpAfterALostDownRestartsTheUpTime loses the Down between two Ups.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 10 measures how long "the BFD
// session has been Up".
//
// VALIDATES: the second Up moves the entry time although the reading already says
// Up.
// PREVENTS: the hold-down counting the time before a flap the peer did not hear of.
// MUTATION: drop change.Entered from the store condition of runBFDSubscriber.
func TestBFDUpAfterALostDownRestartsTheUpTime(t *testing.T) {
	f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateUp})
	f.clock.Add(50 * time.Second)
	f.change(t, bfdMove(api.StateInit, api.StateUp))
	delayOpenAwait(t, func() bool {
		_, since, _ := f.peer.bfdSessionState()
		return since.Equal(f.clock.Now())
	})
}

// TestHoldTimeZeroOutlivesTheOpenWait negotiates a hold time of zero and waits
// longer than the 120 s that guard the peer's OPEN.
//
// RFC 4271 Section 8.2.2: "If the negotiated hold time value is zero, then the
// HoldTimer and KeepaliveTimer are not started."
//
// VALIDATES: the session stays in OpenConfirm and in Established, after an
// ordinary OPEN and after a BFD strict-mode release.
// PREVENTS: a Hold Timer Expired NOTIFICATION on a session that has no hold time.
// MUTATION: return from ResetHoldTimer at hold time zero without stopping it.
func TestHoldTimeZeroOutlivesTheOpenWait(t *testing.T) {
	const pastTheOpenWait = 3 * time.Minute
	stays := func(t *testing.T, f *openConfirmFixture) {
		t.Helper()
		require.False(t, f.session.timers.IsHoldTimerRunning())
		require.Equal(t, fsm.StateOpenConfirm, f.session.State())
		f.clock.Add(pastTheOpenWait)
		require.Equal(t, fsm.StateOpenConfirm, f.session.State())
		require.NoError(t, f.session.handleKeepalive())
		f.clock.Add(pastTheOpenWait)
		require.Equal(t, fsm.StateEstablished, f.session.State())
	}
	t.Run("ordinary-open", func(t *testing.T) {
		f := newOpenConfirmFixture(t, 0, nil, api.StateDown)
		open := validOpenBody()
		open[3], open[4] = 0, 0 // Hold Time 0.
		require.NoError(t, f.session.handleOpen(open))
		stays(t, f)
	})
	t.Run("bfd-release", func(t *testing.T) {
		f := newOpenConfirmFixture(t, 0, &BFDSettings{Enabled: true, Strict: true, HoldTime: 5}, api.StateDown)
		require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(0)))
		require.Equal(t, fsm.SubStateOpenSentBfdUpPending, f.session.fsm.BfdSubState())
		require.False(t, f.session.timers.IsHoldTimerRunning(), "the BfdHoldTimer alone bounds this wait")
		f.bfd = api.StateUp
		require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
		stays(t, f)
	})
}
