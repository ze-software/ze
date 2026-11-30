// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- RADIUS Session-Timeout and Idle-Timeout
// Related: session_timeout_test.go -- the scripted idle clock, reader and fixtures these tests drive
// Related: session_timeout.go -- startSessionTimeouts, idleActivity.observe, watchIdleTimeout

package l2tp

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
)

// TestStartSessionTimeoutsPreservesDeadline proves AC-8 at the timer: a
// second start for the same network lifetime, as a renegotiation or a repeated
// session-up asks for, keeps the Session-Timeout and Idle-Timeout goroutines
// the first start armed, so the deadline still counts from the first
// activation and the session holds one timer of each kind.
// VALIDATES: startSessionTimeouts arms each timer once per lifetime.
// PREVENTS: D-7, a renegotiation restarting the full Session-Timeout and
// serving the subscriber past the RFC 2865 Section 5.27 limit.
// MUTATION: canceling and re-arming on every start (the old code) cancels
// the first contexts and installs new ones.
//
// RFC requirement: RFC2865-5.27-1 positive -- a second start of an L2TP
// session's timers for the same network lifetime keeps the Session-Timeout
// and Idle-Timeout timers the first start armed, still running, so the
// Session-Timeout counts from the first activation and is never restarted.
func TestStartSessionTimeoutsPreservesDeadline(t *testing.T) {
	r := newTestReactor(t)
	tunnel := &L2TPTunnel{localTID: 1, sessions: make(map[uint16]*L2TPSession)}
	sess := newFixtureL2TPSession(t, &L2TPSession{localSID: 1, timeoutLifetime: &sessionTimeoutLifetime{}})
	tunnel.sessions[1] = sess
	r.tunnelsByLocalID[1] = tunnel
	StoreSessionMetadata(sess.SubscriberID(), &AuthMetadata{SessionTimeout: 3600, IdleTimeout: 3600})
	t.Cleanup(func() {
		r.tunnelsMu.Lock()
		cancelSessionTimeouts(sess)
		r.tunnelsMu.Unlock()
		ClearSessionMetadata(sess.SubscriberID())
	})

	r.startSessionTimeouts(tunnel, sess, sess.timeoutLifetime)
	r.tunnelsMu.Lock()
	sessionTimer, idleTimer := sess.sessionTimeoutContext, sess.idleTimeoutContext
	r.tunnelsMu.Unlock()
	require.NotNil(t, sessionTimer, "the first start arms the Session-Timeout timer")
	require.NotNil(t, idleTimer, "the first start arms the Idle-Timeout timer")

	r.startSessionTimeouts(tunnel, sess, sess.timeoutLifetime)

	r.tunnelsMu.Lock()
	sessionTimerAfter, idleTimerAfter := sess.sessionTimeoutContext, sess.idleTimeoutContext
	r.tunnelsMu.Unlock()
	require.Same(t, sessionTimer, sessionTimerAfter, "a repeated start must keep the armed Session-Timeout timer")
	require.Same(t, idleTimer, idleTimerAfter, "a repeated start must keep the armed Idle-Timeout timer")
	require.NoError(t, sessionTimer.Err(), "the first Session-Timeout timer must still run toward its first deadline")
	require.NoError(t, idleTimer.Err(), "the first Idle-Timeout timer must still run")
}

// TestIdleTimeoutReadFailureIsNotIdle proves AC-21 at the timer: a receive
// counter that cannot be read is no evidence of idleness, so the session stays
// up, and the failure is reported under its doctor code with the session, the
// interface, the read error and the command to inspect it.
// VALIDATES: a failed read keeps the session, logs one warning naming
// doctor-l2tp-idle-counter-unread and raises it on the report bus with the
// session as subject.
// PREVENTS: D-12, ReadIfaceRXBytes answering 0 on a failed read and
// runIdleTimeout reading that 0 as "no traffic", which disconnected healthy
// subscribers as Idle-Timeout.
// MUTATION: reading a failed read as a zero counter (the old ReadIfaceRXBytes
// contract) tears the session down at the first failed read; dropping the
// warning or the raise leaves no line or no warning.
//
// RFC requirement: RFC2865-5.28-1 negative -- an L2TP session's idle timer
// whose receive counter fails four reads in a row after a good reading,
// spanning more than its Idle-Timeout, publishes no session-down and keeps the session
// installed: a read that observed nothing is not counted as idle time.
func TestIdleTimeoutReadFailureIsNotIdle(t *testing.T) {
	f := startIdleTimer(t)
	f.reader.answer(t, rxReading{rx: 100})
	for range 4 {
		f.reader.answer(t, rxReading{err: errIdleCounterTest})
	}
	held := f.reader.next(t)

	require.Empty(t, f.bus.downEvents(), "a counter that cannot be read must not end the session as idle")
	f.reactor.tunnelsMu.Lock()
	require.Same(t, f.session, f.tunnel.lookupSession(7), "the session stays installed")
	f.reactor.tunnelsMu.Unlock()

	warnings := raisedIdleCounterWarnings()
	require.Len(t, warnings, 1, "the failure is raised on the report bus")
	warning := warnings[0]
	require.Equal(t, SubsystemName, warning.Source)
	require.Equal(t, f.session.SubscriberID(), warning.Subject, "the warning names the session")
	require.Equal(t, idleCounterUnreadFix, warning.Fix)
	require.Contains(t, warning.Message, idleTimerFixtureInterface, "the warning names the interface")
	require.Contains(t, warning.Message, errIdleCounterTest.Error(), "the warning carries the read error")

	lines := f.lines(t, "")
	require.Len(t, lines, 1, "one warning line for the run of failures")
	line := lines[0]
	require.Equal(t, "WARN", line["level"])
	require.InDelta(t, 11, line[reportFieldTunnelID], 0)
	require.InDelta(t, 7, line[reportFieldSessionID], 0)
	require.Equal(t, f.session.SubscriberID(), line[reportFieldSubscriberID])
	require.Equal(t, idleTimerFixtureInterface, line["interface"])
	require.Equal(t, errIdleCounterTest.Error(), line["error"])
	require.Equal(t, idleCounterUnreadFix, line["fix"])

	f.end(t, held, rxReading{err: errIdleCounterTest})
	require.Empty(t, f.bus.downEvents(), "ending the timer publishes no session-down of its own")
}

// TestIdleTimeoutNeverExceedsLimit proves AC-20 at the timer: a receive
// counter that stops moving ends the session with cause Idle-Timeout at the
// first read at which it has not moved since the previous one and Idle-Timeout
// has passed since the start of the last read interval in which it moved. The
// last packet arrived somewhere inside that interval, so whatever its instant,
// the connection was idle no longer than Idle-Timeout and no less than
// Idle-Timeout less one interval. Each Idle-Timeout runs over three counters:
// one that never moves after the timer is armed, one that stops after three
// moving reads, and one that moves once more just before the limit.
// VALIDATES: the timer reads every half second for Idle-Timeout 1 and every
// second for 2 and 600, and ends the session at the read that keeps the idle
// time inside the limit and within one interval of it.
// PREVENTS: the once-per-Idle-Timeout read, which left a connection that fell
// idle just after a read idle for almost twice the limit (RFC 2865 Section
// 5.28 sets a maximum), and an end before the limit is nearly reached.
// MUTATION: reading once per Idle-Timeout fails the interval check; counting
// the idle time from the read that saw the last move ends one interval past
// the limit; ending at the first unmoved read ends a 600-second timer after
// two seconds.
//
// RFC requirement: RFC2865-5.28-1 positive -- for an Idle-Timeout of 1, 2 and
// 600 seconds, over a receive counter that never moves after arming, stops
// after three moving reads, or moves once more just before the limit, the
// idle timer ends the session with cause Idle-Timeout at a read where the
// connection has been idle no longer than the Idle-Timeout and no less than
// the Idle-Timeout less one read interval.
func TestIdleTimeoutNeverExceedsLimit(t *testing.T) {
	for _, limit := range []struct {
		name        string
		idleTimeout time.Duration
		interval    time.Duration
	}{
		{"idle-timeout 1", time.Second, 500 * time.Millisecond},
		{"idle-timeout 2", 2 * time.Second, time.Second},
		{"idle-timeout 600", 600 * time.Second, time.Second},
	} {
		readsPerLimit := int(limit.idleTimeout / limit.interval)
		for _, counter := range []struct {
			name  string
			moves []int
		}{
			{"never moves after arming", nil},
			{"stops after three moving reads", []int{1, 2, 3}},
			{"moves once more just before the limit", []int{1, readsPerLimit}},
		} {
			t.Run(limit.name+"/"+counter.name, func(t *testing.T) {
				lastMove := 0
				if len(counter.moves) > 0 {
					lastMove = counter.moves[len(counter.moves)-1]
				}
				outcome := runIdleScript(t, limit.idleTimeout, lastMove+2*readsPerLimit, countingMoves(counter.moves))
				require.Equal(t, limit.interval, outcome.interval, "the timer's read interval")
				require.Positive(t, outcome.endedAt, "a counter that stopped moving must end the session")
				require.Equal(t, l2tpevents.TerminateCauseIdleTimeout, outcome.cause)

				end := time.Duration(outcome.endedAt) * limit.interval
				// The last packet arrived after the read before the last moving
				// read and no later than that read; a counter that never moved
				// is idle from the instant the timer was armed.
				earliestPacket := time.Duration(max(lastMove-1, 0)) * limit.interval
				latestPacket := time.Duration(lastMove) * limit.interval
				require.LessOrEqual(t, end-earliestPacket, limit.idleTimeout,
					"read %d ends the session idle longer than Idle-Timeout", outcome.endedAt)
				require.GreaterOrEqual(t, end-latestPacket, limit.idleTimeout-limit.interval,
					"read %d ends the session more than one read interval before Idle-Timeout", outcome.endedAt)
			})
		}
	}
}

// TestIdleTimeoutTrafficWithinLimitKeepsSession proves AC-20's survivor: a
// receive counter that moves at least once in every Idle-Timeout's worth of
// reads keeps the session up across five such windows, Idle-Timeout 1 with a
// move at every half-second read included.
// VALIDATES: no read ends a session whose quiet stretches stay shorter than
// Idle-Timeout.
// PREVENTS: an idle timer ending a session that is still receiving.
// MUTATION: counting the idle time from the timer's first reading instead of
// from the last move ends the 600-second session at read 600; ending once
// Idle-Timeout less one interval has passed ends it at read 1197; reading once
// per Idle-Timeout ends it at its first read.
//
// RFC requirement: RFC2865-5.28-1 negative -- a receive counter that moves at
// every read for an Idle-Timeout of 1 and 2 seconds, and at every 599th
// one-second read for an Idle-Timeout of 600, never ends the session across
// five Idle-Timeouts of reads: a connection whose quiet stretches stay shorter
// than the Idle-Timeout is not idle for it.
func TestIdleTimeoutTrafficWithinLimitKeepsSession(t *testing.T) {
	for _, traffic := range []struct {
		name        string
		idleTimeout time.Duration
		movesEvery  int
		// reads spans five Idle-Timeouts at the interval the timer must read at.
		reads int
	}{
		{"idle-timeout 1, a move at every half-second read", time.Second, 1, 10},
		{"idle-timeout 2, a move at every read", 2 * time.Second, 1, 10},
		{"idle-timeout 600, a move at every 599th read", 600 * time.Second, 599, 3000},
	} {
		t.Run(traffic.name, func(t *testing.T) {
			outcome := runIdleScript(t, traffic.idleTimeout, traffic.reads, func(read int) uint64 {
				return uint64(read / traffic.movesEvery)
			})
			require.Zero(t, outcome.endedAt, "a counter that keeps moving must keep the session")
		})
	}
}

// TestSessionTimeoutsKeyedOnSubscriberSession proves AC-20's keying: an L2TP
// session on tunnel 41, session 9 and a PPPoE session on access ifindex 41,
// PPPoE session 9 carry equal numeric labels, and each arms the timers of its
// own Access-Accept, read under its canonical subscriber ID, and keeps them
// when the other's are stopped.
// VALIDATES: startSessionTimeouts and StartSubscriberTimeouts each read the
// profile stored under the session's own subscriber ID, and ending one
// transport's timers leaves the other's running.
// PREVENTS: a collision on equal labels arming one transport's timers from the
// other's profile, or one session's end stopping the other's timers.
// MUTATION: loading the PPPoE profile under the L2TP session's ID arms a
// Session-Timeout and no Idle-Timeout for the PPPoE session.
//
// RFC requirement: RFC2865-5.27-1 negative -- a PPPoE session whose own
// Access-Accept metadata carries no Session-Timeout arms no Session-Timeout
// timer, though an L2TP session with equal numeric labels arms one from its
// own; stopping either session's timers leaves the other's running.
func TestSessionTimeoutsKeyedOnSubscriberSession(t *testing.T) {
	const labelTunnel, labelSession = 41, 9
	r := newTestReactor(t)
	tunnel := &L2TPTunnel{localTID: labelTunnel, sessions: make(map[uint16]*L2TPSession)}
	sess := newFixtureL2TPSession(t, &L2TPSession{localSID: labelSession, timeoutLifetime: &sessionTimeoutLifetime{}})
	tunnel.sessions[labelSession] = sess
	r.tunnelsByLocalID[labelTunnel] = tunnel
	pppoeID := subscriber.SessionID(subscriber.AccessPPPoE, labelTunnel, labelSession)
	require.NotEqual(t, sess.SubscriberID(), pppoeID, "the two sessions need distinct subscriber IDs")
	StoreSessionMetadata(sess.SubscriberID(), &AuthMetadata{SessionTimeout: 3600})
	StoreSessionMetadata(pppoeID, &AuthMetadata{IdleTimeout: 3600})
	var pppoeLock sync.Mutex
	var pppoe SubscriberTimeouts
	t.Cleanup(func() {
		r.tunnelsMu.Lock()
		cancelSessionTimeouts(sess)
		r.tunnelsMu.Unlock()
		pppoeLock.Lock()
		pppoe.Stop()
		pppoeLock.Unlock()
		ClearSessionMetadata(sess.SubscriberID())
		ClearSessionMetadata(pppoeID)
	})
	keepSession := func(context.Context, l2tpevents.TerminateCause) bool { return false }
	armPPPoE := func() {
		pppoe = StartSubscriberTimeouts(pppoeID, "ppp-pppoe", steadyRXBytes, &pppoeLock,
			slog.New(slog.DiscardHandler), keepSession)
	}

	r.startSessionTimeouts(tunnel, sess, sess.timeoutLifetime)
	armPPPoE()
	r.tunnelsMu.Lock()
	l2tpSessionTimer, l2tpIdleTimer := sess.sessionTimeoutContext, sess.idleTimeoutContext
	r.tunnelsMu.Unlock()
	require.NotNil(t, l2tpSessionTimer, "the L2TP session arms the Session-Timeout of its own profile")
	require.Nil(t, l2tpIdleTimer, "the L2TP session arms no Idle-Timeout: only the PPPoE profile carries one")
	require.True(t, pppoe.IdleArmed(), "the PPPoE session arms the Idle-Timeout of its own profile")
	require.Nil(t, pppoe.sessionTimer, "the PPPoE session arms no Session-Timeout: only the L2TP profile carries one")

	pppoeIdleTimer := pppoe.idleTimer
	pppoeLock.Lock()
	pppoe.Stop()
	pppoeLock.Unlock()
	require.Error(t, pppoeIdleTimer.Err(), "Stop ends the PPPoE idle timer")
	require.NoError(t, l2tpSessionTimer.Err(), "stopping the PPPoE timers leaves the L2TP timer running")

	armPPPoE()
	pppoeIdleTimer = pppoe.idleTimer
	r.tunnelsMu.Lock()
	cancelSessionTimeouts(sess)
	r.tunnelsMu.Unlock()
	require.Error(t, l2tpSessionTimer.Err(), "cancelSessionTimeouts ends the L2TP session timer")
	require.NoError(t, pppoeIdleTimer.Err(), "ending the L2TP timers leaves the PPPoE timer running")
	require.True(t, pppoe.Holds(pppoeIdleTimer), "the PPPoE session still holds its idle timer")
}
