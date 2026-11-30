// Design: docs/architecture/l2tp/subscriber-session-model.md -- an established session's renegotiation is handled in place
// Related: reactor_kernel.go -- handlePPPEvent, handleSessionParamsChanged

package l2tp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

// TestSessionParamsChangedUpdatesSessionInPlace proves the L2TP half of AC-6
// and AC-8: the EventSessionParamsChanged PPP sends after an established
// session's LCP renegotiation records the renegotiated pppN MTU on the
// session, publishes nothing, and leaves the network lifetime and the
// Session-Timeout timer that session-up armed running.
//
// Method: a real PPP Driver brings the session up and handleSessionUp arms a
// one-hour Session-Timeout; the event is then built from that session-up, as
// PPP builds it for the same admitted worker, carrying a lower MTU.
// VALIDATES: handlePPPEvent routes EventSessionParamsChanged to
// handleSessionParamsChanged, which updates interfaceMTU under tunnelsMu.
// PREVENTS: the event reaching the "unknown ppp.Event" arm, a second L2TP
// session event, and a renegotiation restarting the RADIUS timers.
// MUTATION: removing the case leaves interfaceMTU at the session-up value and
// logs "unknown ppp.Event type ignored".
func TestSessionParamsChangedUpdatesSessionInPlace(t *testing.T) {
	r, logs, stop := newUnstartedReactorWithLogs(t)
	defer stop()
	bus := &recordingBus{}
	r.eventBus = bus

	tun := mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	sess := addEstablishedSession(t, tun, 1001, 2001, true)
	sess.pppInterface = "ppp0"
	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: 100, sessionID: 1001})
	StoreSessionMetadata(sess.SubscriberID(), &AuthMetadata{SessionTimeout: 3600})

	up := wire.up(t)
	r.handlePPPEvent(up)
	r.tunnelsMu.Lock()
	lifetime := sess.timeoutLifetime
	sessionTimer := sess.sessionTimeoutContext
	r.tunnelsMu.Unlock()
	require.NotNil(t, lifetime, "session-up opens the timers' network lifetime")
	require.NotNil(t, sessionTimer, "session-up arms the Session-Timeout timer")
	published := len(bus.events())

	renegotiatedMTU := up.MTU - 8
	require.NotEqual(t, up.MTU, renegotiatedMTU)
	r.handlePPPEvent(ppp.EventSessionParamsChanged{
		Birth: up.Birth, SubscriberID: up.SubscriberID, Control: up.Control,
		TunnelID: up.TunnelID, SessionID: up.SessionID, MTU: renegotiatedMTU,
	})

	r.tunnelsMu.Lock()
	require.Equal(t, renegotiatedMTU, sess.interfaceMTU, "the renegotiated pppN MTU is recorded on the session")
	require.Same(t, lifetime, sess.timeoutLifetime, "the network lifetime is kept")
	require.Equal(t, sessionTimer, sess.sessionTimeoutContext, "the Session-Timeout timer is not replaced")
	r.tunnelsMu.Unlock()
	require.NoError(t, sessionTimer.Err(), "the Session-Timeout timer still runs toward its first deadline")
	require.Len(t, bus.events(), published, "a renegotiation publishes no L2TP session event")
	require.NotContains(t, logs.String(), "unknown ppp.Event type")
	require.Contains(t, logs.String(), "l2tp: PPP session renegotiated")
}
