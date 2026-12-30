// Design: docs/architecture/behavior/peer-lifecycle.md -- what the End-of-RIB marker orders, and what it does not
// Related: replay_progress.go -- the time without progress that the marker waits at most
// Related: rfc4724_marker_first_routes_test.go -- oweFirstRoutes and the other helpers of the marker's wait
// Related: replay_progress_test.go -- timedFence

package reactor

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMarkerWaitsForAnOwnerThatWaitsForItsSources proves that the End-of-RIB waits
// for an owner that needs most of its two minutes before its first route, and that
// it does not wait for ever for one that never sends any.
//
// RFC requirement: RFC4724-4.1-7 positive -- once an owner that wrote its first route
// at second 110 reported, one IPv4 unicast End-of-RIB is written, after that route.
// RFC requirement: RFC4724-4.1-7 negative -- before that route and before the report,
// no End-of-RIB is written.
//
// VALIDATES: AC-12 (a): the route of second 110 is before the marker, with no
// warning. AC-12 (b): with nothing written, the marker leaves at second 150.
// PREVENTS: the limit of 60 seconds, which sent the marker while bgp-rs or bgp-rr
// still waited for its sources, so a graceful-restart helper dropped the routes.
func TestMarkerWaitsForAnOwnerThatWaitsForItsSources(t *testing.T) {
	t.Run("first route at second 110", func(t *testing.T) {
		log := captureRoutesLog(t)
		r, src, dst, conn, ctxID := newSyncOrderRail(t)
		fence := newTimedFence(t, dst, replayFenceOwner)
		dst.setTestInitialSync(1, true)
		done := startInitialSync(dst)
		awaitMarkerWait(t, dst)

		fence.clock.Add(110 * time.Second)
		require.True(t, dst.initialUpdateOwed.Load(), "the owner still has budget")
		require.Empty(t, conn.written(), "no marker before the first route")

		api := &reactorAPIAdapter{r: r}
		route := syncOrderPublish(t, r, ctxID, 7910, syncOrderAnnounceBody)
		require.NoError(t, api.forwardUpdateCore(route, 7910, []*Peer{dst}, replayFenceSource(src, true)))
		requireWire(t, conn, "announce")

		fence.clock.Add(30 * time.Second)
		require.True(t, dst.initialUpdateOwed.Load(), "the owner has not reported")
		requireWire(t, conn, "announce")

		reportFirstRoutes(t, dst, replayFenceOwner)
		awaitSyncReturn(t, done)
		requireWire(t, conn, "announce", "end-of-rib")
		require.NotContains(t, log.String(), CodeDoctorBGPReplayFenceReleased)
	})

	t.Run("no route at all", func(t *testing.T) {
		log := captureRoutesLog(t)
		_, _, dst, conn, _ := newSyncOrderRail(t)
		fence := newTimedFence(t, dst, replayFenceOwner)
		dst.setTestInitialSync(1, true)
		done := startInitialSync(dst)
		awaitMarkerWait(t, dst)

		fence.clock.Add(149 * time.Second)
		require.Empty(t, conn.written(), "no marker while the owner can still write")
		fence.clock.Add(time.Second)
		awaitSyncReturn(t, done)
		requireWire(t, conn, "end-of-rib")
		require.Contains(t, log.String(), CodeDoctorBGPReplayFenceReleased)
	})
}
