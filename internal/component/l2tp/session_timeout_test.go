// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- session/idle timeout tests

package l2tp

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCancelSessionTimeoutsNilSafe(t *testing.T) {
	sess := &L2TPSession{}
	cancelSessionTimeouts(sess)
}

func TestCancelSessionTimeoutsCancelsContext(t *testing.T) {
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	sess := &L2TPSession{
		sessionTimeoutCancel: cancel1,
		idleTimeoutCancel:    cancel2,
	}
	cancelSessionTimeouts(sess)
	require.Error(t, ctx1.Err(), "session timeout context should be canceled")
	require.Error(t, ctx2.Err(), "idle timeout context should be canceled")
	require.Nil(t, sess.sessionTimeoutCancel, "cancel func should be cleared")
	require.Nil(t, sess.idleTimeoutCancel, "cancel func should be cleared")
}

func TestStartSessionTimeoutsNoMetadata(t *testing.T) {
	r := newTestReactor(t)
	tunnel := &L2TPTunnel{localTID: 1, sessions: make(map[uint16]*L2TPSession)}
	sess := &L2TPSession{localSID: 1, timeoutLifetime: &sessionTimeoutLifetime{}}
	tunnel.sessions[1] = sess
	r.tunnelsByLocalID[1] = tunnel
	r.startSessionTimeouts(tunnel, sess, sess.timeoutLifetime)
}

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
	require.Equal(t, sessionTimer, sess.sessionTimeoutContext, "a repeated start must keep the armed Session-Timeout timer")
	require.Equal(t, idleTimer, sess.idleTimeoutContext, "a repeated start must keep the armed Idle-Timeout timer")
	r.tunnelsMu.Unlock()
	require.NoError(t, sessionTimer.Err(), "the first Session-Timeout timer must still run toward its first deadline")
	require.NoError(t, idleTimer.Err(), "the first Idle-Timeout timer must still run")
}

func TestRunSessionTimeoutCanceled(t *testing.T) {
	r := newTestReactor(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.runSessionTimeout(&L2TPTunnel{localTID: 1}, &L2TPSession{localSID: 1}, time.Hour, ctx)
}

func TestRunIdleTimeoutCanceled(t *testing.T) {
	r := newTestReactor(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.runIdleTimeout(&L2TPTunnel{localTID: 1}, &L2TPSession{localSID: 1}, time.Hour, "ppp0", ctx)
}

func newTestReactor(t *testing.T) *l2tpReactor {
	t.Helper()
	addr := netip.MustParseAddrPort("127.0.0.1:0")
	listener := newUDPListener(addr, nil)
	t.Cleanup(func() { _ = listener.Stop() })
	return newL2TPReactor(listener, nil, reactorParams{})
}
