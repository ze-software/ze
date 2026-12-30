// Design: docs/architecture/behavior/peer-lifecycle.md -- what the End-of-RIB marker orders, and what it does not
// Related: initial_sync_marker.go -- awaitFirstRoutes, sendInitialMarkers, firstRoutesOwed
// Related: peer.go -- dropReplayFenceLocked, the end of the wait
// Related: forward_initial_sync_order_test.go -- newSyncOrderRail, the destination these tests sync

package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
)

// secondFenceOwner is a second process that owes the destination first routes.
const secondFenceOwner = "route-store"

// oweFirstRoutes leaves dst as enterEstablished leaves a session that owners
// still owe first routes: the queueing gate closed, the End-of-RIB owed and the
// replay fence up over owners. With no owner the fence stays down.
func oweFirstRoutes(dst *Peer, owners ...string) *Session {
	dst.resetAPISync(owners)
	if len(owners) > 0 {
		raiseTestReplayFence(dst, owners...)
	}
	return dst.setTestInitialSync(1, true)
}

// startInitialSync runs dst's initial sync on a goroutine of its own and answers
// a channel that is closed when it returned.
func startInitialSync(dst *Peer) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		dst.runInitialSyncNow()
	}()
	return done
}

// markerWaits reports whether dst's initial sync waits for the first routes: it
// is the one that makes the channel the fence closes (awaitFirstRoutes).
func markerWaits(dst *Peer) bool {
	dst.mu.RLock()
	defer dst.mu.RUnlock()
	return dst.replayFenceDown != nil
}

// awaitMarkerWait returns once dst's initial sync waits for the first routes.
func awaitMarkerWait(t *testing.T, dst *Peer) {
	t.Helper()
	require.Eventually(t, func() bool { return markerWaits(dst) }, 5*time.Second, time.Millisecond,
		"the initial sync never waited for the first routes of the fence owners")
}

// awaitSyncReturn returns once the initial sync startInitialSync started did.
func awaitSyncReturn(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the initial sync did not return")
	}
}

// reportFirstRoutes reports the first routes of owner as sent, as `plugin
// session ready` does.
func reportFirstRoutes(t *testing.T, dst *Peer, owner string) {
	t.Helper()
	require.NoError(t, dst.SignalAPIReady(plugin.SenderOf(owner), dst.session.initialReplay.Load()))
}

// requireWire waits until dst's connection holds as many UPDATEs as want and
// compares their kinds and order.
func requireWire(t *testing.T, conn *recordingConn, want ...string) {
	t.Helper()
	var seen []wireUpdate
	require.Eventually(t, func() bool {
		seen = parseWireUpdates(t, conn.written())
		return len(seen) >= len(want)
	}, 5*time.Second, time.Millisecond, "want %v on the wire", want)
	require.Equal(t, want, wireKinds(seen), "wire order")
}

// TestMarkerFollowsReplayReport proves that the End-of-RIB of a session leaves
// after every process that owes it first routes reported them, and at no other
// moment.
//
// RFC requirement: RFC4724-4-1 positive -- once the last replay-fence owner
// reported its first routes, one IPv4 unicast End-of-RIB is written, in the first
// session and in the session that replaces it.
// RFC requirement: RFC4724-4-1 negative -- while one of two owners has not
// reported, no End-of-RIB is written.
// RFC requirement: RFC4724-4.2-9 positive -- the same marker is written on the
// session of a neighbor that came back, once the owners reported again.
// RFC requirement: RFC4724-4.1-7 positive -- the marker is written once the
// initial update is complete, also for a session with no owner and no route.
//
// VALIDATES: AC-1 (a), (b), (e) and AC-11 (b): the queueing gate is open during
// the wait, the wait ends at the last report or with the session, and neither a
// session without an owner nor one with manual-eor waits.
// PREVENTS: the marker right after Ze's own table, which made a graceful-restart
// helper drop the routes that bgp-rib, bgp-rs or bgp-rr sent a moment later.
func TestMarkerFollowsReplayReport(t *testing.T) {
	t.Run("after the last report", func(t *testing.T) {
		_, _, dst, conn, ctxID := newSyncOrderRail(t)
		for i := range 2 {
			if i > 0 {
				// The next session of the same neighbor, on its own connection. The
				// marker claims ended with the first one (runOnce).
				var next *Peer
				next, conn = newSyncOrderDest(t, dst.sendCtx.Load(), ctxID)
				dst.mu.Lock()
				dst.session = next.session
				dst.mu.Unlock()
				dst.resetInitialSyncEOR()
			}
			session := oweFirstRoutes(dst, replayFenceOwner, secondFenceOwner)
			done := startInitialSync(dst)
			awaitMarkerWait(t, dst)

			require.False(t, dst.shouldQueue(), "only the marker waits: the queueing gate is open")
			require.False(t, dst.forwardOrderHold(true), "a first route passes while the marker waits")
			require.True(t, session.initialSyncEOROwed.Load(), "the marker is owed during the wait")

			reportFirstRoutes(t, dst, replayFenceOwner)
			require.True(t, markerWaits(dst), "one owner has not reported, so the marker still waits")
			require.Empty(t, conn.written(), "no End-of-RIB before the last report")

			reportFirstRoutes(t, dst, secondFenceOwner)
			awaitSyncReturn(t, done)
			requireWire(t, conn, "end-of-rib")
			require.False(t, session.initialSyncEOROwed.Load(), "the session owes no other marker")
			require.Eventually(t, func() bool { return !dst.pendingSync() }, 5*time.Second, time.Millisecond,
				"the peer settles once the marker is written")
		}
		require.Equal(t, uint32(2), dst.Stats().EORSent, "one marker for each session, counted when written")
	})

	t.Run("no owner", func(t *testing.T) {
		_, _, dst, conn, _ := newSyncOrderRail(t)
		oweFirstRoutes(dst)

		dst.runInitialSyncNow()

		require.Equal(t, eorWire(family.IPv4Unicast), conn.written(),
			"with no owner the marker is written before the sync returns")
	})

	t.Run("manual-eor", func(t *testing.T) {
		_, _, dst, conn, _ := newSyncOrderRail(t)
		dst.settings.ManualEOR = true
		session := oweFirstRoutes(dst, replayFenceOwner)

		awaitSyncReturn(t, startInitialSync(dst))

		require.True(t, dst.initialUpdateOwed.Load(), "the sync returned without the report")
		require.False(t, session.initialSyncEOROwed.Load())
		require.Empty(t, conn.written(), "no automatic marker")
	})

	t.Run("the session ends first", func(t *testing.T) {
		r, _, dst, conn, _ := newSyncOrderRail(t)
		session := oweFirstRoutes(dst, replayFenceOwner)
		done := startInitialSync(dst)
		awaitMarkerWait(t, dst)

		close(session.done) // What Session.Run does as it returns.
		awaitSyncReturn(t, done)

		require.True(t, dst.initialUpdateOwed.Load(), "the session ended the wait, not the fence")
		require.False(t, session.initialSyncEOROwed.Load(), "a session that ended owes no marker")
		require.False(t, dst.forwardQueuePending(), "no marker was queued for it")
		dst.releaseReplayFenceOwner(replayFenceOwner, "owner-exited")
		require.NoError(t, r.fwdPool.barrierPeer(t.Context(), dst.Settings().PeerKey()))
		require.Empty(t, conn.written(), "no marker for a session that ended")
	})
}

// TestMarkerFollowsQueuedReplayRoutes proves that the marker goes behind the
// first routes an owner left in the peer's forward queue when it reported.
//
// VALIDATES: AC-1 (c) and invariant 2: the marker joins the forward queue
// (queueInitialMarkers), whether the owner reports while the marker waits or
// before the sync looks at the fence.
// PREVENTS: a marker written straight to the session after the report, ahead of
// a replayed route that its worker has not written yet.
//
// Method: the destination's worker is stopped inside the batch that carries the
// route, so the route is provably unwritten when the sync returns. The write path
// is free then, so a marker written directly is on the wire already.
func TestMarkerFollowsQueuedReplayRoutes(t *testing.T) {
	t.Run("report during the wait", func(t *testing.T) {
		rail := newChannelOrderRail(t)
		oweFirstRoutes(rail.dst, replayFenceOwner)
		done := startInitialSync(rail.dst)
		awaitMarkerWait(t, rail.dst)

		adapter := &reactorAPIAdapter{r: rail.r}
		route := rail.publish(7810, syncOrderAnnounceBody)
		require.NoError(t, adapter.forwardUpdateCore(route, 7810, []*Peer{rail.dst}, replayFenceSource(rail.src, true)))
		awaitEntered(t, rail.entered)
		reportFirstRoutes(t, rail.dst, replayFenceOwner)
		awaitSyncReturn(t, done)

		require.Empty(t, rail.conn.written(), "the marker must wait behind the queued route")
		rail.release()
		requireWire(t, rail.conn, "announce", "end-of-rib")
	})

	t.Run("report before the sync looks", func(t *testing.T) {
		rail := newChannelOrderRail(t)
		oweFirstRoutes(rail.dst, replayFenceOwner)
		adapter := &reactorAPIAdapter{r: rail.r}
		route := rail.publish(7811, syncOrderAnnounceBody)
		require.NoError(t, adapter.forwardUpdateCore(route, 7811, []*Peer{rail.dst}, replayFenceSource(rail.src, true)))
		reportFirstRoutes(t, rail.dst, replayFenceOwner)
		require.False(t, rail.dst.initialUpdateOwed.Load(), "setup: the fence is down before the sync runs")

		awaitSyncReturn(t, startInitialSync(rail.dst))

		require.Empty(t, rail.conn.written(), "the marker must wait behind the queued route")
		rail.release()
		requireWire(t, rail.conn, "announce", "end-of-rib")
	})
}

// TestMarkerWaitWakesParkedReplay proves that the marker's wait does not hold up
// the replay it waits for.
//
// VALIDATES: AC-1: a first route that was parked behind the session's queueing
// gate reaches the wire while the marker waits, and the marker follows it after
// the report.
// PREVENTS: a circle. The forwards parked behind the gate used to be woken after
// the markers, so an owner that reports once its replay is written would wait for
// the marker, and the marker for its report.
//
// Method: the session opened no peer-up delivery, so only the fence can be the
// reason for the early wake.
func TestMarkerWaitWakesParkedReplay(t *testing.T) {
	r, src, dst, conn, ctxID := newSyncOrderRail(t)
	oweFirstRoutes(dst, replayFenceOwner)
	adapter := &reactorAPIAdapter{r: r}
	route := syncOrderPublish(t, r, ctxID, 7820, syncOrderAnnounceBody)
	require.NoError(t, adapter.forwardUpdateCore(route, 7820, []*Peer{dst}, replayFenceSource(src, true)))
	require.True(t, dst.forwardOverflowPending(), "setup: the replay is parked behind the gate")
	// The worker looked at the parked route and went back to sleep, so nothing but
	// the wake under test makes it look again.
	require.Eventually(t, func() bool { return len(fwdWorkerChannel(r, dst)) == 0 }, 5*time.Second, time.Millisecond)

	done := startInitialSync(dst)
	awaitMarkerWait(t, dst)
	requireWire(t, conn, "announce")
	require.True(t, markerWaits(dst), "the marker still waits for the report")

	reportFirstRoutes(t, dst, replayFenceOwner)
	awaitSyncReturn(t, done)
	requireWire(t, conn, "announce", "end-of-rib")
}

// fwdWorkerChannel answers the channel of dst's forward worker.
func fwdWorkerChannel(r *Reactor, dst *Peer) chan fwdItem {
	r.fwdPool.mu.RLock()
	defer r.fwdPool.mu.RUnlock()
	worker := r.fwdPool.workers[fwdKeyForSettings(dst.settings)]
	if worker == nil {
		return nil
	}
	return worker.ch
}

// TestDepartedOwnerReleasesTheMarker proves that an owner that can no longer
// report does not keep the marker back.
//
// VALIDATES: AC-4 (c), (d): the marker leaves when the process of the last owner
// that had not reported exits, and when a reload detaches it from the neighbor.
// PREVENTS: a marker that waits for the timer of the fence, on a process that is
// gone.
func TestDepartedOwnerReleasesTheMarker(t *testing.T) {
	for _, tt := range []struct {
		name   string
		depart func(t *testing.T, r *Reactor)
	}{
		{name: "its process exits", depart: func(t *testing.T, r *Reactor) {
			t.Helper()
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &reactorAPIAdapter{r: r})
			require.NoError(t, err)
			r.api = srv
			r.subscribeReplayFenceExit()
			t.Cleanup(r.releaseEventSubscriptions)
			_, err = srv.EmitEngineEvent(events.NamespaceBus, events.EventParticipantExit, events.ParticipantExitEvent{
				Type:        events.MessageParticipantExit,
				Endpoint:    replayFenceOwner,
				Participant: plugin.EndpointPath(replayFenceOwner),
			})
			require.NoError(t, err)
		}},
		{name: "a reload detaches it", depart: func(_ *testing.T, r *Reactor) {
			// The published graph attaches no process to the neighbor.
			r.mu.Lock()
			r.publishDeliveryGraphLocked()
			r.mu.Unlock()
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, _, dst, conn, _ := newSyncOrderRail(t)
			r.mu.Lock()
			r.putPeerLocked(dst.settings.PeerKey(), dst)
			r.mu.Unlock()

			oweFirstRoutes(dst, replayFenceOwner)
			done := startInitialSync(dst)
			awaitMarkerWait(t, dst)
			require.Empty(t, conn.written(), "no marker while the owner owes first routes")

			tt.depart(t, r)

			awaitSyncReturn(t, done)
			requireWire(t, conn, "end-of-rib")
		})
	}
}

// TestQueuedTeardownWithRoutesOwedSendsNoMarker proves that a teardown the sync
// takes from the peer's queue announces the end of the table only when the table
// was sent.
//
// VALIDATES: AC-9 and invariant 9: with an owner that has not reported, or whose
// route is still queued behind the gate, the neighbor reads the NOTIFICATION and
// no End-of-RIB; once nothing is owed, the End-of-RIB comes first, as before.
// PREVENTS: a marker that closes an update the owner never sent.
func TestQueuedTeardownWithRoutesOwedSendsNoMarker(t *testing.T) {
	const (
		update       = uint8(msgtype.TypeUPDATE)
		notification = uint8(msgtype.TypeNOTIFICATION)
	)
	for _, tt := range []struct {
		name string
		// reported says the owner reported before the teardown runs, queued that a
		// route of its replay is still parked behind the gate then.
		reported, queued bool
		want             []uint8
	}{
		{name: "an owner has not reported", want: []uint8{notification}},
		{name: "a reported route is not written", reported: true, queued: true, want: []uint8{notification}},
		{name: "nothing is owed", reported: true, want: []uint8{update, notification}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, src, dst, conn, ctxID := newSyncOrderRail(t)
			session := oweFirstRoutes(dst, replayFenceOwner)
			t.Cleanup(session.timers.StopAll)
			if tt.queued {
				adapter := &reactorAPIAdapter{r: r}
				route := syncOrderPublish(t, r, ctxID, 7830, syncOrderAnnounceBody)
				require.NoError(t, adapter.forwardUpdateCore(route, 7830, []*Peer{dst}, replayFenceSource(src, true)))
				require.True(t, dst.forwardOverflowPending(), "setup: the route is parked behind the gate")
			}
			if tt.reported {
				reportFirstRoutes(t, dst, replayFenceOwner)
			}
			dst.mu.Lock()
			dst.opQueue = append(dst.opQueue, peerOp{Type: PeerOpTeardown, Notice: ceaseNotice(message.NotifyCeaseAdminShutdown, "")})
			dst.mu.Unlock()

			awaitSyncReturn(t, startInitialSync(dst))

			var types []uint8
			for _, frame := range bgpFrames(t, conn.written()) {
				types = append(types, frame[18])
			}
			require.Equal(t, tt.want, types, "message types on the wire")
			require.False(t, session.initialSyncEOROwed.Load(), "the session owes no marker after its teardown")
		})
	}
}
