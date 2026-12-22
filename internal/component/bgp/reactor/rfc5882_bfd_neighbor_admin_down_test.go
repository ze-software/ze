// Design: docs/architecture/behavior/fsm.md -- the BFD strict-mode sub-states and the BFD Hold-Down Timer.
// Related: peer_bfd.go -- runBFDSubscriber, bfdClientState, bfdSessionState
// Related: session_bfd_strict.go -- bfdStrictHolds, bfdHoldDownPending, releaseBFDHoldDown
// Related: openconfirm_keepalive_test.go -- the session fixture on a fake clock
// RFC: standards/rfc/short/rfc5882.md -- Sections 4.1 and 4.2
package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// subscribedFixture is a strict session that learns its BFD state from the
// peer's real subscriber (runBFDSubscriber), and not from a value the test
// sets. The hold-down is 80 s.
type subscribedFixture struct {
	*openConfirmFixture
	peer   *Peer
	handle *fakeBFDHandle
}

// neighborAdminDown is the Down the engine sends for a neighbor that switched
// its BFD session off.
var neighborAdminDown = api.StateChange{State: api.StateDown, RemoteAdminDown: true}

// newSubscribedFixture opens the peer's BFD client on a BFD session that is
// already in the state opening names, with the BGP session in OpenSent.
func newSubscribedFixture(t *testing.T, holdTime time.Duration, opening api.StateChange) *subscribedFixture {
	t.Helper()
	f := newOpenConfirmFixture(t, holdTime,
		&BFDSettings{Enabled: true, Strict: true, HoldTime: 5, HoldDown: 80_000}, api.StateDown)
	f.session.settings.LocalAddress = netip.MustParseAddr("192.0.2.2")

	handle := &fakeBFDHandle{ch: make(chan api.StateChange, 4)}
	opening.Initial, opening.When = true, f.clock.Now()
	handle.ch <- opening
	api.SetService(&fakeBFDService{handle: handle})
	t.Cleanup(func() { api.SetService(nil) })

	peer := NewPeer(f.session.settings)
	peer.SetClock(f.clock)
	peer.mu.Lock()
	peer.session = f.session
	peer.mu.Unlock()
	peer.startBFDClient()
	t.Cleanup(peer.stopBFDClient)
	f.session.setBFDStateReader(peer.bfdSessionState)
	return &subscribedFixture{openConfirmFixture: f, peer: peer, handle: handle}
}

// change sends one BFD state change, stamped with the current time, and waits
// until the subscriber recorded it.
func (f *subscribedFixture) change(t *testing.T, change api.StateChange) {
	t.Helper()
	change.When = f.clock.Now()
	f.handle.emitChange(t, change)
	delayOpenAwait(t, func() bool { return f.peer.bfd.reading.Load().reports(change) })
}

// requireNoNotification requires that Ze closed nothing.
func (f *subscribedFixture) requireNoNotification(t *testing.T) {
	t.Helper()
	for _, sent := range splitMessages(t, f.conn.written()) {
		require.NotEqual(t, byte(msgtype.TypeNOTIFICATION), sent[message.HeaderLen-1])
	}
}

// startInterval takes a session whose BFD is Up to the start of the hold-down.
func (f *subscribedFixture) startInterval(t *testing.T, offered uint16) {
	t.Helper()
	require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(offered)))
	require.NoError(t, f.session.handleKeepalive())
	requireHeldInOpenConfirm(t, f.openConfirmFixture, "the interval starts")
}

// TestNeighborAdminDownAtTheOpen receives the peer's OPEN after each of these
// BFD histories.
//
// RFC 5882 Section 4.1: "If the session state on either the local or remote
// system (if known) is AdminDown, BFD has been administratively disabled, and
// the establishment of a control protocol adjacency MUST be allowed."
//
// RFC requirement: RFC5882-4.1-1 positive -- the remote half, before the OPEN: with the neighbor's BFD state AdminDown when Ze handles the OPEN, a strict BGP session sends its KEEPALIVE and reaches Established, with no NOTIFICATION. The BFD handle is a fake.
//
// VALIDATES: a neighbor in AdminDown holds neither the KEEPALIVE nor the step to
// Established, whether the snapshot or a later change says so.
// PREVENTS: a neighbor without BFD that never gets a BGP session.
// MUTATION: return state unchanged from bfdClientState.
func TestNeighborAdminDownAtTheOpen(t *testing.T) {
	down, up := api.StateChange{State: api.StateDown}, api.StateChange{State: api.StateUp}
	for _, tc := range []struct {
		name    string
		opening api.StateChange
		changes []api.StateChange
	}{
		{name: "snapshot", opening: neighborAdminDown},
		{name: "change-while-down", opening: down, changes: []api.StateChange{neighborAdminDown}},
		{name: "change-from-up", opening: up, changes: []api.StateChange{neighborAdminDown}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSubscribedFixture(t, 90*time.Second, tc.opening)
			for _, change := range tc.changes {
				f.change(t, change)
			}
			require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
			require.Equal(t, fsm.StateOpenConfirm, f.session.State())
			require.Equal(t, 1, f.keepalives(t))
			require.NoError(t, f.session.handleKeepalive())
			require.Equal(t, fsm.StateEstablished, f.session.State(), "no hold-down is owed")
			f.requireNoNotification(t)
		})
	}
}

// TestRealDownAtTheOpenHolds receives the peer's OPEN while BFD is Down and
// neither end is in AdminDown.
//
// RFC requirement: RFC5882-4.1-1 negative -- with BFD Down and neither end in AdminDown, the strict session stays in OpenSent and sends no KEEPALIVE, also after an AdminDown of the neighbor that is over. The BFD handle is a fake.
//
// VALIDATES: the session stays in OpenSent and the KEEPALIVE is withheld, also
// after an AdminDown of the neighbor that is over.
// PREVENTS: an AdminDown that stays recorded and lets a dead path through, and a
// session that establishes whatever BFD says.
// MUTATION: return false from bfdStrictHolds, or never clear remoteAdminDown.
func TestRealDownAtTheOpenHolds(t *testing.T) {
	down, up := api.StateChange{State: api.StateDown}, api.StateChange{State: api.StateUp}
	for _, tc := range []struct {
		name    string
		opening api.StateChange
		changes []api.StateChange
	}{
		{name: "real-down", opening: down},
		{name: "real-down-after-it", opening: neighborAdminDown, changes: []api.StateChange{up, down}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSubscribedFixture(t, 90*time.Second, tc.opening)
			// OpenSent answers a real Down with a close, so the history must be
			// over before the peer has a session.
			f.peer.mu.Lock()
			f.peer.session = nil
			f.peer.mu.Unlock()
			for _, change := range tc.changes {
				f.change(t, change)
			}
			require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
			require.Equal(t, fsm.StateOpenSent, f.session.State())
			require.Equal(t, fsm.SubStateOpenSentBfdUpPending, f.session.fsm.BfdSubState())
			require.Zero(t, f.keepalives(t))
		})
	}
}

// TestNeighborAdminDownReleasesTheWait has the neighbor switch BFD off while the
// session waits in OpenSent.
//
// RFC requirement: RFC5882-4.1-1 positive -- the remote half, during the wait: when the neighbor goes to AdminDown while a strict BGP session waits in OpenSent, Ze sends the withheld KEEPALIVE and moves to OpenConfirm, or to Established when the peer's KEEPALIVE had already arrived. The BFD handle is a fake.
//
// VALIDATES: the withheld KEEPALIVE goes out and the session advances, from both
// sub-states (RFC 5882 Section 4.1).
// PREVENTS: a wait that only the BGP hold timer ends, at every attempt.
// MUTATION: deliver no FSM event for a Down with RemoteAdminDown.
func TestNeighborAdminDownReleasesTheWait(t *testing.T) {
	for _, tc := range []struct {
		name      string
		confirmed bool
		want      fsm.State
	}{
		{name: "before-the-keepalive", want: fsm.StateOpenConfirm},
		{name: "after-the-keepalive", confirmed: true, want: fsm.StateEstablished},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateDown})
			require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
			if tc.confirmed {
				require.NoError(t, f.session.handleKeepalive())
			}
			require.Equal(t, fsm.StateOpenSent, f.session.State())
			require.Zero(t, f.keepalives(t))

			f.change(t, neighborAdminDown)
			delayOpenAwait(t, func() bool { return f.session.State() == tc.want })
			require.Equal(t, 1, f.keepalives(t), "the KEEPALIVE goes out before the transition")
			f.requireNoNotification(t)
		})
	}
}

// TestNeighborAdminDownInTheHoldDown has the neighbor switch BFD off inside the
// interval and leave it off.
//
// VALIDATES: the session stays in OpenConfirm (RFC 5882 Section 4.2) and
// establishes when the running interval ends (Section 4.1), with no
// NOTIFICATION.
// PREVENTS: an interval that starts again for as long as the neighbor's BFD is
// off, so that the session never establishes.
// MUTATION: answer Down from bfdSessionState for the neighbor's AdminDown.
func TestNeighborAdminDownInTheHoldDown(t *testing.T) {
	f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateUp})
	f.startInterval(t, 90)
	f.clock.Add(10 * time.Second)
	f.change(t, neighborAdminDown)
	f.clock.Add(69 * time.Second) // t=79.
	requireHeldInOpenConfirm(t, f.openConfirmFixture, "the interval still runs")
	f.clock.Add(time.Second) // t=80.
	require.Equal(t, fsm.StateEstablished, f.session.State())
	require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
	f.requireNoNotification(t)
}

// TestNeighborAdminDownThenUpInTheHoldDown has the neighbor switch BFD off at
// 10 s and on again, with BFD Up at 50 s.
//
// VALIDATES: the interval counts from the last Up, so the session establishes at
// 130 s (draft-ietf-idr-bgp-bfd-strict-mode Section 10).
// PREVENTS: the AdminDown of before excusing a BFD session that is in use again.
// MUTATION: keep the first Up time when BFD comes back.
func TestNeighborAdminDownThenUpInTheHoldDown(t *testing.T) {
	f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateUp})
	f.startInterval(t, 90)
	f.clock.Add(10 * time.Second)
	f.change(t, neighborAdminDown)
	f.clock.Add(40 * time.Second) // t=50.
	f.change(t, api.StateChange{State: api.StateUp})
	require.NoError(t, f.session.handleKeepalive())
	f.clock.Add(30 * time.Second) // t=80.
	requireHeldInOpenConfirm(t, f.openConfirmFixture, "BFD has been Up for 30 s of the 80 s")
	require.NoError(t, f.session.handleKeepalive())
	f.clock.Add(49 * time.Second) // t=129.
	requireHeldInOpenConfirm(t, f.openConfirmFixture, "BFD has been Up for 79 s of the 80 s")
	f.clock.Add(time.Second) // t=130.
	require.Equal(t, fsm.StateEstablished, f.session.State())
	f.requireNoNotification(t)
}

// TestNeighborAdminDownThenDownInTheHoldDown follows the neighbor's AdminDown
// with a BFD session that comes back and then fails.
//
// VALIDATES: the real Down closes the session with Cease / BFD Down
// (draft-ietf-idr-bgp-bfd-strict-mode Section 8.6.2).
// PREVENTS: an AdminDown that stops Ze acting on a later path failure.
// MUTATION: never clear remoteAdminDown.
func TestNeighborAdminDownThenDownInTheHoldDown(t *testing.T) {
	f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateUp})
	f.startInterval(t, 90)
	f.clock.Add(10 * time.Second)
	f.change(t, neighborAdminDown)
	f.clock.Add(10 * time.Second)
	f.change(t, api.StateChange{State: api.StateUp})
	requireHeldInOpenConfirm(t, f.openConfirmFixture, "the AdminDown closes nothing")
	f.change(t, api.StateChange{State: api.StateDown})
	delayOpenAwait(t, func() bool { return f.session.State() == fsm.StateIdle })
	delayOpenAwait(t, func() bool { return len(splitMessages(t, f.conn.written())) == 3 })
	require.Equal(t, []byte{byte(message.NotifyCease), message.NotifyCeaseBFDDown}, lastNotification(t, f.openConfirmFixture))
}

// TestBFDHoldDownWithHoldTimeZero runs the interval with a negotiated BGP hold
// time of zero.
//
// VALIDATES: a negotiated hold time of zero starts no KeepaliveTimer, and the
// end of the interval establishes the session.
// PREVENTS: a hold-down that needs the hold timer to end.
func TestBFDHoldDownWithHoldTimeZero(t *testing.T) {
	f := newSubscribedFixture(t, 0, api.StateChange{State: api.StateUp})
	f.startInterval(t, 0)
	require.False(t, f.session.timers.IsKeepaliveTimerRunning())
	f.clock.Add(79 * time.Second)
	requireHeldInOpenConfirm(t, f.openConfirmFixture, "the interval still runs")
	f.clock.Add(time.Second)
	require.Equal(t, fsm.StateEstablished, f.session.State())
	f.requireNoNotification(t)
}

// TestBFDHoldDownLongerThanTheOfferedHoldTime negotiates a 30 s hold time with
// an 80 s interval. Ze is configured with 90 s, so it accepts the interval.
//
// VALIDATES: a peer that sends KEEPALIVEs gets its session at 80 s. A silent one
// loses it at 30 s with Hold Timer Expired (RFC 4271 Section 8.2.2, Event 10).
// PREVENTS: a hold-down that suspends the negotiated hold timer.
func TestBFDHoldDownLongerThanTheOfferedHoldTime(t *testing.T) {
	t.Run("keepalives", func(t *testing.T) {
		f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateUp})
		f.startInterval(t, 30)
		for range 3 {
			f.clock.Add(20 * time.Second)
			requireHeldInOpenConfirm(t, f.openConfirmFixture, "the interval still runs")
			require.NoError(t, f.session.handleKeepalive())
		}
		f.clock.Add(20 * time.Second) // t=80.
		require.Equal(t, fsm.StateEstablished, f.session.State())
		f.requireNoNotification(t)
	})
	t.Run("silent", func(t *testing.T) {
		sessionProblemLog(t)
		f := newSubscribedFixture(t, 90*time.Second, api.StateChange{State: api.StateUp})
		f.startInterval(t, 30)
		f.clock.Add(29 * time.Second)
		requireHeldInOpenConfirm(t, f.openConfirmFixture, "the hold timer still runs")
		f.clock.Add(time.Second)
		require.Equal(t, fsm.StateIdle, f.session.State())
		require.Equal(t, []byte{byte(message.NotifyHoldTimerExpired), 0}, lastNotification(t, f.openConfirmFixture))
	})
}
