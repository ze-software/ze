// Design: docs/architecture/behavior/fsm-open-confirm.md -- the KeepaliveTimer in OpenConfirm.
// Related: session_bfd_strict.go -- the two OpenSent exits that start it
package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/test/sim"
)

// openConfirmFixture is a session in OpenSent on a fake clock. Every timer
// callback runs inside clock.Add, so the count after an advance is exact.
type openConfirmFixture struct {
	session *Session
	conn    *recordingConn
	clock   *sim.FakeClock
	bfd     api.State
	since   time.Time // when BFD entered its state; zero when that is unknown
}

// newOpenConfirmFixture builds a session for hold time holdTime, with an
// accepted connection and Ze's OPEN sent. A nil bfd is a peer without BFD.
func newOpenConfirmFixture(t *testing.T, holdTime time.Duration, bfd *BFDSettings, state api.State) *openConfirmFixture {
	t.Helper()
	start := time.Now()
	f := &openConfirmFixture{conn: &recordingConn{}, clock: sim.NewFakeClock(start), bfd: state, since: start}

	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionPassive
	settings.ReceiveHoldTime = holdTime
	if bfd != nil {
		settings.BFD = bfd
		settings.Capabilities = []capability.Capability{&capability.BFDStrictMode{}}
	}
	f.session = NewSession(settings)
	f.session.SetClock(f.clock)
	f.session.setBFDStateReader(func() (api.State, time.Time, bool) { return f.bfd, f.since, bfd != nil })
	t.Cleanup(func() {
		f.session.timers.StopAll()
		f.session.stopSendHoldTimer()
		f.session.closeConn()
	})
	require.NoError(t, f.session.Start())
	require.NoError(t, f.session.Accept(f.conn))
	require.Equal(t, fsm.StateOpenSent, f.session.State())
	return f
}

// keepalives counts the KEEPALIVE messages written since the session started.
func (f *openConfirmFixture) keepalives(t *testing.T) int {
	t.Helper()
	count := 0
	for _, msg := range splitMessages(t, f.conn.written()) {
		if msgtype.MessageType(msg[message.HeaderLen-1]) == msgtype.TypeKEEPALIVE {
			count++
		}
	}
	return count
}

// requireOneKeepalivePerInterval advances the clock over two 30 s keepalive
// intervals. RFC 4271 Section 10 jitter puts each expiry 22.5 s to 30 s after
// the one before it, so the first falls in (22.5, 30] and the second in
// (45, 60]: the counts between those windows are exact.
func (f *openConfirmFixture) requireOneKeepalivePerInterval(t *testing.T) {
	t.Helper()
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.Equal(t, 1, f.keepalives(t), "the KEEPALIVE that answers the peer's OPEN")
	for _, step := range []struct {
		advance time.Duration
		want    int
	}{
		{22 * time.Second, 1}, // t=22
		{8 * time.Second, 2},  // t=30
		{14 * time.Second, 2}, // t=44
		{16 * time.Second, 3}, // t=60
	} {
		f.clock.Add(step.advance)
		require.Equal(t, fsm.StateOpenConfirm, f.session.State())
		require.Equal(t, step.want, f.keepalives(t), "KEEPALIVEs after another %s", step.advance)
	}
}

// TestOpenConfirmSendsKeepalivePerInterval holds a session in OpenConfirm by
// never delivering the peer's KEEPALIVE.
//
// RFC 4271 Section 8.2.2: Event 19 in OpenSent "sets a KeepaliveTimer", and
// Event 11 in OpenConfirm "sends a KEEPALIVE message" and "restarts the
// KeepaliveTimer".
//
// VALIDATES: One KEEPALIVE goes out per keepalive interval in OpenConfirm,
// after an ordinary OPEN and after a BFD strict-mode release.
// PREVENTS: A KeepaliveTimer that starts only when the peer's KEEPALIVE
// arrives, which leaves OpenConfirm silent after the first one.
func TestOpenConfirmSendsKeepalivePerInterval(t *testing.T) {
	t.Run("ordinary-open", func(t *testing.T) {
		f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
		require.NoError(t, f.session.handleOpen(validOpenBody()))
		f.requireOneKeepalivePerInterval(t)
	})
	t.Run("bfd-release", func(t *testing.T) {
		f := newOpenConfirmFixture(t, 90*time.Second, &BFDSettings{Enabled: true, Strict: true, HoldTime: 5}, api.StateDown)
		require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
		require.Equal(t, fsm.SubStateOpenSentBfdUpPending, f.session.fsm.BfdSubState())
		require.Zero(t, f.keepalives(t), "the KEEPALIVE is withheld until BFD is up")
		f.bfd = api.StateUp
		require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
		f.requireOneKeepalivePerInterval(t)
	})
}

// TestOpenConfirmSendsKeepaliveDuringBFDHoldDown is the case the defect hurt:
// the peer's KEEPALIVE has arrived and Ze holds it for the hold-down interval,
// so the peer is Established and its hold timer runs.
//
// VALIDATES: One KEEPALIVE goes out per keepalive interval while the hold-down
// keeps the session in OpenConfirm, and the session establishes when it ends.
// PREVENTS: A peer that hears nothing for the whole hold-down and closes the
// session on its own hold timer.
func TestOpenConfirmSendsKeepaliveDuringBFDHoldDown(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second,
		&BFDSettings{Enabled: true, Strict: true, HoldTime: 5, HoldDown: 80_000}, api.StateUp)
	require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
	require.NoError(t, f.session.handleKeepalive())
	require.True(t, f.session.timers.IsBfdHoldDownTimerRunning())

	f.requireOneKeepalivePerInterval(t)

	f.clock.Add(20 * time.Second) // t=80, the end of the hold-down.
	require.Equal(t, fsm.StateEstablished, f.session.State())
	require.True(t, f.session.timers.IsKeepaliveTimerRunning())
}

// newHoldDownFixture returns a session at the start of an 80 s hold-down, held
// in OpenConfirm. With early set, the peer's KEEPALIVE arrives in OpenSent and
// BFD comes Up after it. Otherwise BFD is Up first and the KEEPALIVE arrives in
// OpenConfirm. A zero since is a BFD session whose Up time is unknown.
func newHoldDownFixture(t *testing.T, early, knownSince bool) *openConfirmFixture {
	t.Helper()
	state := api.StateUp
	if early {
		state = api.StateDown
	}
	f := newOpenConfirmFixture(t, 90*time.Second,
		&BFDSettings{Enabled: true, Strict: true, HoldTime: 5, HoldDown: 80_000}, state)
	if !knownSince {
		f.since = time.Time{}
	}
	require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
	require.NoError(t, f.session.handleKeepalive())
	if early {
		require.Equal(t, fsm.SubStateOpenSentConfirmedBfdUpPending, f.session.fsm.BfdSubState())
		require.Zero(t, f.keepalives(t), "the KEEPALIVE is withheld until BFD is up")
		f.bfd = api.StateUp
		require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
	}
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.Equal(t, fsm.SubStateNone, f.session.fsm.BfdSubState())
	require.True(t, f.session.timers.IsBfdHoldDownTimerRunning())
	return f
}

// TestBFDUpAfterPeerKeepaliveSendsDuringHoldDown is the other order: the peer's
// KEEPALIVE arrives first, and BFD comes Up after it.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 8.5.1: on BfdUp in
// OpenSentConfirmedBfdUpPending the local system "sends a KEEPALIVE message,
// and" sets a KeepaliveTimer. Section 10 then holds the move from OpenConfirm to
// Established for the hold-down interval.
//
// VALIDATES: BFD Up sends the withheld KEEPALIVE at once, one more follows per
// keepalive interval, and the session establishes when the hold-down ends with
// no second KEEPALIVE from the peer. The Send Hold Timer starts only then.
// PREVENTS: A session that stays silent in OpenSent for the whole hold-down.
func TestBFDUpAfterPeerKeepaliveSendsDuringHoldDown(t *testing.T) {
	f := newHoldDownFixture(t, true, true)
	f.requireOneKeepalivePerInterval(t)

	f.clock.Add(19 * time.Second) // t=79.
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.False(t, sendHoldArmed(f.session), "the Send Hold Timer waits for Established")

	f.clock.Add(time.Second) // t=80, the end of the hold-down.
	require.Equal(t, fsm.StateEstablished, f.session.State())
	require.True(t, sendHoldArmed(f.session))
	require.True(t, f.session.timers.IsKeepaliveTimerRunning())
	require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
}

// TestBFDUpWithoutHoldDownLeftEstablishesAtOnce is the direct path, which the
// hold-down path must leave alone.
//
// VALIDATES: With no hold-down, or one already served, BFD Up after the peer's
// KEEPALIVE sends one KEEPALIVE and goes straight to Established.
// PREVENTS: A session parked in OpenConfirm with nothing left to wait for.
func TestBFDUpWithoutHoldDownLeftEstablishesAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name     string
		holdDown uint32
	}{
		{"no-hold-down", 0},
		{"already-served", 10_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOpenConfirmFixture(t, 90*time.Second,
				&BFDSettings{Enabled: true, Strict: true, HoldTime: 5, HoldDown: tc.holdDown}, api.StateDown)
			require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
			require.NoError(t, f.session.handleKeepalive())
			f.clock.Add(20 * time.Second)
			f.bfd = api.StateUp // Up since the start, 20 s ago.
			require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
			require.Equal(t, fsm.StateEstablished, f.session.State())
			require.Equal(t, 1, f.keepalives(t))
			require.True(t, sendHoldArmed(f.session))
			require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
		})
	}
}

// TestBFDHoldDownIsServedOnce sends the peer's periodic KEEPALIVEs while the
// interval runs.
//
// VALIDATES: The session establishes 80 s after the start, on both paths, when
// the BFD Up time is known and when it is not.
// PREVENTS: Each KEEPALIVE starting the interval again, which would hold the
// session in OpenConfirm for as long as the peer keeps sending.
func TestBFDHoldDownIsServedOnce(t *testing.T) {
	for _, tc := range []struct {
		name              string
		early, knownSince bool
	}{
		{"keepalive-before-up", true, true},
		{"keepalive-before-up-unknown-time", true, false},
		{"keepalive-after-up", false, true},
		{"keepalive-after-up-unknown-time", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldDownFixture(t, tc.early, tc.knownSince)
			for range 3 {
				f.clock.Add(20 * time.Second)
				require.NoError(t, f.session.handleKeepalive())
				require.Equal(t, fsm.StateOpenConfirm, f.session.State())
			}
			f.clock.Add(19 * time.Second) // t=79.
			require.Equal(t, fsm.StateOpenConfirm, f.session.State())
			f.clock.Add(time.Second) // t=80.
			require.Equal(t, fsm.StateEstablished, f.session.State())
			require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
		})
	}
}

// TestBFDUpRestartsHoldTimerForHoldDown lets 60 s of the 90 s hold time pass
// before BFD comes Up.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 8.5.1, from
// OpenSentConfirmedBfdUpPending: "resets the HoldTimer to the negotiated value".
//
// VALIDATES: The hold time counts again from BFD Up, so the hold-down fits.
// PREVENTS: The time spent waiting for BFD ending the session in the hold-down.
func TestBFDUpRestartsHoldTimerForHoldDown(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second,
		&BFDSettings{Enabled: true, Strict: true, HoldTime: 5, HoldDown: 80_000}, api.StateDown)
	require.NoError(t, f.session.handleOpen(openBodyWithBFDStrict(90)))
	require.NoError(t, f.session.handleKeepalive())
	f.clock.Add(60 * time.Second)
	f.bfd, f.since = api.StateUp, f.clock.Now()
	require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
	f.clock.Add(79 * time.Second)
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	f.clock.Add(time.Second)
	require.Equal(t, fsm.StateEstablished, f.session.State())
}

// TestBFDHoldDownIgnoresTheThreeUpEvents delivers them in the hold-down, with a
// KEEPALIVE from the peer behind each.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 8.6.1: "The BfdAdminDown,
// BfdDisabled, and BfdUp events are ignored in the OpenConfirm state."
//
// VALIDATES: None of the three shortens, restarts or ends the interval.
// PREVENTS: The next KEEPALIVE establishing the session early because BFD is no
// longer Up, with the hold-down timer still running.
func TestBFDHoldDownIgnoresTheThreeUpEvents(t *testing.T) {
	for _, tc := range []struct {
		event fsm.Event
		state api.State
	}{
		{fsm.EventBfdAdminDown, api.StateAdminDown},
		{fsm.EventBfdDisabled, api.StateAdminDown},
		{fsm.EventBfdUp, api.StateUp},
	} {
		t.Run(tc.event.String(), func(t *testing.T) {
			f := newHoldDownFixture(t, true, true)
			f.clock.Add(20 * time.Second)
			f.bfd = tc.state
			require.NoError(t, f.session.handleBFDEvent(tc.event))
			require.NoError(t, f.session.handleKeepalive())
			f.clock.Add(59 * time.Second) // t=79.
			require.Equal(t, fsm.StateOpenConfirm, f.session.State())
			f.clock.Add(time.Second) // t=80.
			require.Equal(t, fsm.StateEstablished, f.session.State())
		})
	}
}

// TestBFDHoldDownCloseCleansUp ends the session in the middle of the interval.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 8.6.2 closes on BfdDown with Cease
// (6), BFD Down (10). Section 8.6.3 closes on a configuration change with Cease
// (6), Other Configuration Change (6).
//
// VALIDATES: Each close stops the hold-down and the KeepaliveTimer, and nothing
// is sent or established afterwards. The two BFD closes carry their subcode.
// PREVENTS: A hold-down that ends later and acts on a closed session.
func TestBFDHoldDownCloseCleansUp(t *testing.T) {
	for _, tc := range []struct {
		name  string
		close func(s *Session) error
		want  []byte // NOTIFICATION code and subcode, nil when not checked here
	}{
		{"bfd-down", func(s *Session) error { return s.handleBFDEvent(fsm.EventBfdDown) },
			[]byte{byte(message.NotifyCease), message.NotifyCeaseBFDDown}},
		{"config-changed", func(s *Session) error { return s.handleBFDEvent(fsm.EventBfdStrictConfigChanged) },
			[]byte{byte(message.NotifyCease), message.NotifyCeaseOtherConfigChange}},
		{"stop", func(s *Session) error { return s.Stop() }, nil},
		{"connection-lost", func(s *Session) error { s.handleConnectionClose(); return nil }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldDownFixture(t, true, true)
			f.clock.Add(10 * time.Second)
			require.NoError(t, tc.close(f.session))
			require.Equal(t, fsm.StateIdle, f.session.State())
			require.False(t, f.session.timers.IsBfdHoldDownTimerRunning())
			require.False(t, f.session.timers.IsKeepaliveTimerRunning())
			written := f.conn.written()
			if tc.want != nil {
				messages := splitMessages(t, written)
				last := messages[len(messages)-1]
				require.Equal(t, byte(msgtype.TypeNOTIFICATION), last[message.HeaderLen-1])
				require.Equal(t, tc.want, last[message.HeaderLen:message.HeaderLen+2])
			}

			f.clock.Add(5 * time.Minute)
			require.Equal(t, fsm.StateIdle, f.session.State())
			require.Equal(t, written, f.conn.written(), "a closed session sends nothing")
		})
	}
}

// TestBFDHoldDownRefusalText pins what the operator reads.
//
// VALIDATES: The refusal names the peer, both values, the reason and the fix.
// PREVENTS: A refusal that says the far end times out, which is not the reason:
// Ze sends KEEPALIVEs during the interval, and its own hold timer is the limit.
func TestBFDHoldDownRefusalText(t *testing.T) {
	err := validateBFDHoldDown("edge1", &BFDSettings{Enabled: true, Strict: true, HoldDown: 120_000}, 90*time.Second)
	require.ErrorContains(t, err, "edge1")
	require.ErrorContains(t, err, "bfd hold-down 2m0s is not shorter than the hold time 1m30s, "+
		"so Ze's own hold timer can end the session before the interval does; "+
		"set hold-down below the hold time, or raise the hold time")
}

// TestPeerKeepaliveDoesNotDelayOurs delivers the peer's KEEPALIVE 20 s after
// its OPEN. Ze's first periodic KEEPALIVE is due 22.5 s to 30 s after that OPEN.
// A timer started again at 20 s would fire at 42.5 s at the earliest.
//
// VALIDATES: The peer's KEEPALIVE does not put off Ze's next one.
// PREVENTS: handleKeepalive starting the running KeepaliveTimer again.
func TestPeerKeepaliveDoesNotDelayOurs(t *testing.T) {
	f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
	require.NoError(t, f.session.handleOpen(validOpenBody()))
	f.clock.Add(20 * time.Second)
	require.NoError(t, f.session.handleKeepalive())
	require.Equal(t, fsm.StateEstablished, f.session.State())
	f.clock.Add(10 * time.Second)
	require.Equal(t, 2, f.keepalives(t))
}

// TestOpenConfirmZeroHoldTimeSendsNoPeriodicKeepalive is the zero hold time.
//
// RFC 4271 Section 8.2.2: "If the negotiated hold time value is zero, then the
// HoldTimer and KeepaliveTimer are not started."
//
// VALIDATES: With a negotiated hold time of zero, OpenConfirm sends the one
// KEEPALIVE that answers the OPEN and none in the ten minutes after it.
// PREVENTS: The OpenConfirm start arming a timer for a session that has none.
func TestOpenConfirmZeroHoldTimeSendsNoPeriodicKeepalive(t *testing.T) {
	f := newOpenConfirmFixture(t, 0, nil, api.StateDown)
	open := validOpenBody()
	open[3], open[4] = 0, 0 // Hold Time 0.
	require.NoError(t, f.session.handleOpen(open))
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.False(t, f.session.timers.IsKeepaliveTimerRunning())

	f.clock.Add(10 * time.Minute)
	require.Equal(t, fsm.StateOpenConfirm, f.session.State())
	require.Equal(t, 1, f.keepalives(t))
}

// TestOpenConfirmCloseStopsKeepalive closes a session that is in OpenConfirm.
//
// VALIDATES: After the operator stops the session, or the TCP connection is
// lost, the KeepaliveTimer is stopped and no KEEPALIVE follows.
// PREVENTS: The timer started on entry to OpenConfirm outliving its session.
func TestOpenConfirmCloseStopsKeepalive(t *testing.T) {
	for _, tc := range []struct {
		name  string
		close func(t *testing.T, s *Session)
	}{
		{"stop", func(t *testing.T, s *Session) {
			t.Helper()
			require.NoError(t, s.Stop())
		}},
		{"connection-lost", func(t *testing.T, s *Session) {
			t.Helper()
			s.handleConnectionClose()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOpenConfirmFixture(t, 90*time.Second, nil, api.StateDown)
			require.NoError(t, f.session.handleOpen(validOpenBody()))
			require.True(t, f.session.timers.IsKeepaliveTimerRunning(),
				"precondition: the timer runs in OpenConfirm")

			tc.close(t, f.session)
			require.False(t, f.session.timers.IsKeepaliveTimerRunning())
			before := f.keepalives(t)
			f.clock.Add(5 * time.Minute)
			require.Equal(t, before, f.keepalives(t), "a closed session sends no KEEPALIVE")
		})
	}
}
