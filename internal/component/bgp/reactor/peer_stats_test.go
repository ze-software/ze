package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"

	"github.com/ze-software/ze/internal/component/plugin"
)

// newPeerWithMetrics creates a Peer wired to a spy metrics registry.
// Returns the peer (addr "192.0.2.1") and the spy registry for assertions.
func newPeerWithMetrics() (*Peer, *spyRegistry) {
	reg := newSpyRegistry()
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	peer.reactor = &Reactor{
		rmetrics: initReactorMetrics(reg, "test", "1.2.3.4", "65000"),
	}
	return peer, reg
}

// TestPeerStatsInitialZero verifies counters start at zero.
//
// VALIDATES: New peers have zero update, keepalive, and EOR counters.
// PREVENTS: Counters starting with garbage values.
func TestPeerStatsInitialZero(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	stats := peer.Stats()
	assert.Equal(t, uint32(0), stats.UpdatesReceived)
	assert.Equal(t, uint32(0), stats.UpdatesSent)
	assert.Equal(t, uint32(0), stats.KeepalivesReceived)
	assert.Equal(t, uint32(0), stats.KeepalivesSent)
	assert.Equal(t, uint32(0), stats.EORReceived)
	assert.Equal(t, uint32(0), stats.EORSent)
}

// TestPeerStatsIncrement verifies counter increment methods.
//
// VALIDATES: incrUpdatesReceived/Sent, incrKeepalivesReceived/Sent, incrEORReceived/Sent update counters.
// PREVENTS: Counters not being updated or updating the wrong counter.
func TestPeerStatsIncrement(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	peer.incrUpdatesReceived()
	peer.incrUpdatesReceived()
	peer.incrUpdatesSent()
	peer.incrKeepalivesReceived()
	peer.incrKeepalivesReceived()
	peer.incrKeepalivesReceived()
	peer.incrKeepalivesSent()
	peer.incrKeepalivesSent()
	peer.incrEORReceived()
	peer.incrEORSent()

	stats := peer.Stats()
	assert.Equal(t, uint32(2), stats.UpdatesReceived)
	assert.Equal(t, uint32(1), stats.UpdatesSent)
	assert.Equal(t, uint32(3), stats.KeepalivesReceived)
	assert.Equal(t, uint32(2), stats.KeepalivesSent)
	assert.Equal(t, uint32(1), stats.EORReceived)
	assert.Equal(t, uint32(1), stats.EORSent)
}

// TestPeerEstablishedAt verifies per-peer uptime tracking.
//
// VALIDATES: setEstablishedNow records a timestamp, EstablishedAt returns it.
// PREVENTS: Uptime using reactor start time instead of per-peer session time.
func TestPeerEstablishedAt(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	require.True(t, peer.EstablishedAt().IsZero(), "should be zero before establishment")

	peer.setEstablishedNow()

	require.False(t, peer.EstablishedAt().IsZero(), "should be non-zero after establishment")
}

// TestPeerStatsClearOnReset verifies counters can be cleared.
//
// VALIDATES: ClearStats resets all counters and established timestamp.
// PREVENTS: Stale counters surviving session reset.
func TestPeerStatsClearOnReset(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	peer.incrUpdatesReceived()
	peer.incrUpdatesSent()
	peer.incrKeepalivesReceived()
	peer.incrKeepalivesSent()
	peer.incrEORReceived()
	peer.incrEORSent()
	peer.setEstablishedNow()

	peer.ClearStats()

	stats := peer.Stats()
	assert.Equal(t, uint32(0), stats.UpdatesReceived)
	assert.Equal(t, uint32(0), stats.UpdatesSent)
	assert.Equal(t, uint32(0), stats.KeepalivesReceived)
	assert.Equal(t, uint32(0), stats.KeepalivesSent)
	assert.Equal(t, uint32(0), stats.EORReceived)
	assert.Equal(t, uint32(0), stats.EORSent)
	assert.True(t, peer.EstablishedAt().IsZero())
}

// TestUpdatePeerStateMetric_EstablishedTransition verifies that transitioning
// to Established increments the sessionsEstablished counter and sets the
// peerState gauge.
//
// VALIDATES: updatePeerStateMetric increments sessionsEstablished on transition to Established.
// PREVENTS: Established transitions not being counted in Prometheus metrics.
func TestUpdatePeerStateMetric_EstablishedTransition(t *testing.T) {
	peer, reg := newPeerWithMetrics()
	addr := peer.peerAddrLabel()

	peer.updatePeerStateMetric(PeerStatePassive, PeerStateEstablished)

	// peerState gauge should reflect Established (3).
	peerStateVec := reg.gaugeVec("ze_peer_state")
	require.NotNil(t, peerStateVec)
	g := peerStateVec.get(addr, "default")
	require.NotNil(t, g, "peerState gauge should be set for peer")
	assert.Equal(t, float64(PeerStateEstablished), g.Value())

	// sessionsEstablished counter should be 1.
	estVec := reg.counterVecs["ze_peer_sessions_established_total"]
	require.NotNil(t, estVec)
	c := estVec.get(addr, "default")
	require.NotNil(t, c, "sessionsEstablished counter should exist for peer")
	assert.Equal(t, 1.0, c.Value())

	// stateTransitions counter should be 1 for Active->Established.
	transVec := reg.counterVecs["ze_peer_state_transitions_total"]
	require.NotNil(t, transVec)
	tc := transVec.get(addr, "passive", "established", "default")
	require.NotNil(t, tc, "stateTransitions counter should exist for passive->established")
	assert.Equal(t, 1.0, tc.Value())

	// sessionFlaps should NOT have been incremented.
	flapVec := reg.counterVecs["ze_peer_session_flaps_total"]
	require.NotNil(t, flapVec)
	fc := flapVec.get(addr, "default")
	assert.Nil(t, fc, "sessionFlaps should not be set on transition TO Established")
}

// TestUpdatePeerStateMetric_Flap verifies that transitioning FROM Established
// to a non-Established state increments sessionFlaps and resets sessionDuration.
//
// VALIDATES: updatePeerStateMetric increments sessionFlaps when leaving Established.
// PREVENTS: Session flaps not being tracked, stale duration gauge after flap.
func TestUpdatePeerStateMetric_Flap(t *testing.T) {
	peer, reg := newPeerWithMetrics()
	addr := peer.peerAddrLabel()

	// First reach Established so the counters are primed.
	peer.updatePeerStateMetric(PeerStatePassive, PeerStateEstablished)

	// Now flap: Established -> Stopped.
	peer.updatePeerStateMetric(PeerStateEstablished, PeerStateStopped)

	// sessionFlaps should be 1.
	flapVec := reg.counterVecs["ze_peer_session_flaps_total"]
	require.NotNil(t, flapVec)
	fc := flapVec.get(addr, "default")
	require.NotNil(t, fc, "sessionFlaps counter should exist after flap")
	assert.Equal(t, 1.0, fc.Value())

	// sessionDuration should be reset to 0.
	durVec := reg.gaugeVec("ze_peer_session_duration_seconds")
	require.NotNil(t, durVec)
	dg := durVec.get(addr, "default")
	require.NotNil(t, dg, "sessionDuration gauge should exist after flap")
	assert.Equal(t, 0.0, dg.Value())

	// peerState gauge should reflect Stopped (0).
	peerStateVec := reg.gaugeVec("ze_peer_state")
	require.NotNil(t, peerStateVec)
	g := peerStateVec.get(addr, "default")
	require.NotNil(t, g)
	assert.Equal(t, float64(PeerStateStopped), g.Value())
}

// TestUpdatePeerStateMetric_NonEstablished verifies that transitions between
// non-Established states do not increment sessionsEstablished or sessionFlaps.
//
// VALIDATES: updatePeerStateMetric only counts established/flap for relevant transitions.
// PREVENTS: False established or flap counts on non-Established state changes.
func TestUpdatePeerStateMetric_NonEstablished(t *testing.T) {
	peer, reg := newPeerWithMetrics()
	addr := peer.peerAddrLabel()

	peer.updatePeerStateMetric(PeerStateStopped, PeerStateConnecting)
	peer.updatePeerStateMetric(PeerStateConnecting, PeerStatePassive)
	peer.updatePeerStateMetric(PeerStatePassive, PeerStateStopped)

	// sessionsEstablished should not have been touched.
	estVec := reg.counterVecs["ze_peer_sessions_established_total"]
	require.NotNil(t, estVec)
	c := estVec.get(addr, "default")
	assert.Nil(t, c, "sessionsEstablished should not be set for non-Established transitions")

	// sessionFlaps should not have been touched.
	flapVec := reg.counterVecs["ze_peer_session_flaps_total"]
	require.NotNil(t, flapVec)
	fc := flapVec.get(addr, "default")
	assert.Nil(t, fc, "sessionFlaps should not be set when never reaching Established")

	// stateTransitions should have 3 entries.
	transVec := reg.counterVecs["ze_peer_state_transitions_total"]
	require.NotNil(t, transVec)
	assert.NotNil(t, transVec.get(addr, "stopped", "connecting", "default"))
	assert.NotNil(t, transVec.get(addr, "connecting", "passive", "default"))
	assert.NotNil(t, transVec.get(addr, "passive", "stopped", "default"))

	// peerState gauge should reflect last state: Stopped (0).
	peerStateVec := reg.gaugeVec("ze_peer_state")
	require.NotNil(t, peerStateVec)
	g := peerStateVec.get(addr, "default")
	require.NotNil(t, g)
	assert.Equal(t, float64(PeerStateStopped), g.Value())
}

// TestIncrNotificationSent verifies that incrNotificationSent increments
// both the notifSent counter (with code/subcode labels) and peerMsgSent.
//
// VALIDATES: incrNotificationSent records notification code, subcode, and message type.
// PREVENTS: Notification send events missing from metrics, wrong label mapping.
func TestIncrNotificationSent(t *testing.T) {
	peer, reg := newPeerWithMetrics()
	addr := peer.peerAddrLabel()

	// Send a "cease" notification (code=6, subcode=2).
	peer.incrNotificationSent(6, 2)

	// notifSent counter should be 1 with correct labels.
	notifVec := reg.counterVecs["ze_peer_notifications_sent_total"]
	require.NotNil(t, notifVec)
	nc := notifVec.get(addr, "cease", "2", "default")
	require.NotNil(t, nc, "notifSent counter should exist with cease/2 labels")
	assert.Equal(t, 1.0, nc.Value())

	// peerMsgSent counter should be 1 for "notification" type.
	msgVec := reg.counterVecs["ze_peer_messages_sent_total"]
	require.NotNil(t, msgVec)
	mc := msgVec.get(addr, "notification", "default")
	require.NotNil(t, mc, "peerMsgSent counter should exist for notification type")
	assert.Equal(t, 1.0, mc.Value())

	// Unknown code should map to "other".
	peer.incrNotificationSent(255, 0)
	oc := notifVec.get(addr, "other", "0", "default")
	require.NotNil(t, oc, "unknown code should map to 'other'")
	assert.Equal(t, 1.0, oc.Value())
}

// TestIncrNotificationReceived verifies that incrNotificationReceived increments
// both the notifRecv counter (with code/subcode labels) and peerMsgRecv.
//
// VALIDATES: incrNotificationReceived records notification code, subcode, and message type.
// PREVENTS: Notification receive events missing from metrics, wrong label mapping.
func TestIncrNotificationReceived(t *testing.T) {
	peer, reg := newPeerWithMetrics()
	addr := peer.peerAddrLabel()

	// Receive an "open" notification (code=2, subcode=4).
	peer.incrNotificationReceived(2, 4)

	// notifRecv counter should be 1 with correct labels.
	notifVec := reg.counterVecs["ze_peer_notifications_received_total"]
	require.NotNil(t, notifVec)
	nc := notifVec.get(addr, "open", "4", "default")
	require.NotNil(t, nc, "notifRecv counter should exist with open/4 labels")
	assert.Equal(t, 1.0, nc.Value())

	// peerMsgRecv counter should be 1 for "notification" type.
	msgVec := reg.counterVecs["ze_peer_messages_received_total"]
	require.NotNil(t, msgVec)
	mc := msgVec.get(addr, "notification", "default")
	require.NotNil(t, mc, "peerMsgRecv counter should exist for notification type")
	assert.Equal(t, 1.0, mc.Value())

	// Unknown code should map to "other".
	peer.incrNotificationReceived(99, 7)
	oc := notifVec.get(addr, "other", "7", "default")
	require.NotNil(t, oc, "unknown code should map to 'other'")
	assert.Equal(t, 1.0, oc.Value())
}

// TestIncrNotificationSentRaisesReport verifies that incrNotificationSent
// pushes a notification-sent error event onto the report bus and sets the
// notificationExchanged flag.
//
// VALIDATES: Phase 5 producer side. ze show errors will surface NOTIFICATIONs
// sent by ze without operators having to scrape Prometheus.
// PREVENTS: Notification events visible only as Prometheus counters.
func TestIncrNotificationSentRaisesReport(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	peer, _ := newPeerWithMetrics()
	require.False(t, peer.notificationExchanged.Load(), "flag should start false")

	peer.incrNotificationSent(6, 2) // Cease / Admin Shutdown

	assert.True(t, peer.notificationExchanged.Load(), "flag should be set after sent")

	errs := report.Errors(0)
	require.Len(t, errs, 1, "exactly one error should be raised")
	e := errs[0]
	assert.Equal(t, "bgp", e.Source)
	assert.Equal(t, codeDoctorBGPNotificationSent, e.Code)
	assert.Equal(t, peer.peerAddrLabel(), e.Subject)
	assert.Equal(t, "sent", e.Detail["direction"])
	// Note: Detail uint8 round-trips through Go's any type as uint8, but
	// after JSON encode/decode it would become float64. We assert on the
	// in-memory uint8 form here.
	assert.Equal(t, uint8(6), e.Detail["code"])
	assert.Equal(t, uint8(2), e.Detail["subcode"])
}

// TestIncrNotificationReceivedRaisesReport verifies the receive-side mirror
// of TestIncrNotificationSentRaisesReport.
func TestIncrNotificationReceivedRaisesReport(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	peer, _ := newPeerWithMetrics()

	peer.incrNotificationReceived(2, 4) // OPEN / Unsupported optional parameter

	assert.True(t, peer.notificationExchanged.Load(), "flag should be set after received")

	errs := report.Errors(0)
	require.Len(t, errs, 1)
	e := errs[0]
	assert.Equal(t, "bgp", e.Source)
	assert.Equal(t, codeDoctorBGPNotificationReceived, e.Code)
	assert.Equal(t, "received", e.Detail["direction"])
	assert.Equal(t, uint8(2), e.Detail["code"])
	assert.Equal(t, uint8(4), e.Detail["subcode"])
}

// TestPeerStatsOpens verifies open message counter increment methods.
func TestPeerStatsOpens(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	peer.incrOpensReceived()
	peer.incrOpensSent()
	peer.incrOpensSent()

	stats := peer.Stats()
	assert.Equal(t, uint32(1), stats.OpensReceived)
	assert.Equal(t, uint32(2), stats.OpensSent)
}

// TestPeerStatsRefresh verifies route-refresh counter increment methods.
func TestPeerStatsRefresh(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	peer.incrRefreshReceived()
	peer.incrRefreshReceived()
	peer.incrRefreshSent()

	stats := peer.Stats()
	assert.Equal(t, uint32(2), stats.RefreshReceived)
	assert.Equal(t, uint32(1), stats.RefreshSent)
}

// TestPeerStatsLastNotification verifies last notification details are stored.
func TestPeerStatsLastNotification(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	peer, _ := newPeerWithMetrics()

	peer.incrNotificationSent(6, 2)
	stats := peer.Stats()
	assert.Equal(t, uint8(6), stats.LastNotifCode)
	assert.Equal(t, uint8(2), stats.LastNotifSubcode)
	assert.Equal(t, plugin.NotifSent, stats.LastNotifDirection)
	assert.False(t, stats.LastNotifTime.IsZero())
	assert.Equal(t, uint32(1), stats.NotificationsSent)

	peer.incrNotificationReceived(3, 1)
	stats = peer.Stats()
	assert.Equal(t, uint8(3), stats.LastNotifCode)
	assert.Equal(t, uint8(1), stats.LastNotifSubcode)
	assert.Equal(t, plugin.NotifReceived, stats.LastNotifDirection)
	assert.Equal(t, uint32(1), stats.NotificationsReceived)
}

// TestPeerStatsConnectionCounts verifies lifetime connection counters.
func TestPeerStatsConnectionCounts(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	peer.setEstablishedNow()
	peer.setEstablishedNow()

	stats := peer.Stats()
	assert.Equal(t, uint32(2), stats.ConnectionsEstablished)
	assert.Equal(t, uint32(0), stats.ConnectionsDropped)

	peer.incrConnectionsDropped()
	stats = peer.Stats()
	assert.Equal(t, uint32(1), stats.ConnectionsDropped)
}

// TestPeerStatsLastReadWrite verifies last read/write timestamp tracking.
func TestPeerStatsLastReadWrite(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)

	stats := peer.Stats()
	assert.True(t, stats.LastReadTime.IsZero())
	assert.True(t, stats.LastWriteTime.IsZero())

	peer.touchLastRead()
	peer.touchLastWrite()

	stats = peer.Stats()
	assert.False(t, stats.LastReadTime.IsZero())
	assert.False(t, stats.LastWriteTime.IsZero())
}

// TestPeerStatsClearPreservesLifetime verifies ClearStats resets per-session
// counters but preserves lifetime counters.
func TestPeerStatsClearPreservesLifetime(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	peer, _ := newPeerWithMetrics()

	peer.incrOpensReceived()
	peer.incrRefreshSent()
	peer.incrNotificationSent(6, 2)
	peer.setEstablishedNow()
	peer.incrConnectionsDropped()
	peer.touchLastRead()

	peer.ClearStats()

	stats := peer.Stats()
	assert.Equal(t, uint32(0), stats.OpensReceived, "per-session counter should reset")
	assert.Equal(t, uint32(0), stats.RefreshSent, "per-session counter should reset")
	assert.True(t, stats.LastReadTime.IsZero(), "per-session timestamp should reset")
	assert.Equal(t, uint32(1), stats.ConnectionsEstablished, "lifetime counter should survive")
	assert.Equal(t, uint32(1), stats.ConnectionsDropped, "lifetime counter should survive")
	assert.Equal(t, uint8(6), stats.LastNotifCode, "last notification should survive")
	assert.False(t, stats.LastNotifTime.IsZero(), "last notification time should survive")
}

// TestRaiseSessionDropped verifies that raiseSessionDropped pushes a
// session-dropped error event with the given reason.
//
// VALIDATES: Phase 6 helper. The bus reports unexpected session teardown
// when no NOTIFICATION was exchanged (hold-timer, TCP loss, peer FIN).
func TestRaiseSessionDropped(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	raiseSessionDropped("10.0.0.1", "connection lost")

	errs := report.Errors(0)
	require.Len(t, errs, 1)
	e := errs[0]
	assert.Equal(t, "bgp", e.Source)
	assert.Equal(t, codeDoctorBGPSessionDropped, e.Code)
	assert.Equal(t, "10.0.0.1", e.Subject)
	assert.Equal(t, "connection lost", e.Detail["reason"])
	assert.Contains(t, e.Message, "connection lost")
}
