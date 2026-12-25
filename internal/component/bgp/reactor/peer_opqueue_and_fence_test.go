// Design: docs/architecture/core-design.md -- op-queue-full warning lifecycle and replay fence liveness
// Related: peer.go -- raiseOpQueueFull, clearOpQueueFull, lowerReplayFence, expireReplayFence, releaseReplayFenceOwner
// Related: peer_initial_sync.go -- sendInitialRoutes, drainAndCloseQueueGate
// Related: peer_run.go -- Peer.cleanup
package reactor

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/sim"
)

// TestOpQueueFullWarningClearsOnDrain verifies AC-23 (`guard-added-to-one-half-of-a-pair`
// 2026-11-09): raising op-queue-full on a full operation queue publishes the
// warning in report.Warnings(), and draining the queue below its cap clears it.
func TestOpQueueFullWarningClearsOnDrain(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	_, _, dst, _, _ := newSyncOrderRail(t)
	dst.opQueueMax = 1
	dst.testInitialSync().sendingInitialRoutes.Store(1)

	require.NoError(t, dst.QueueAnnounce(testRoute("10.1.0.0/24"), bgptypes.NextHopExplicit, bgptypes.ReplayNone))
	require.Empty(t, report.Warnings())

	err := dst.QueueAnnounce(testRoute("10.2.0.0/24"), bgptypes.NextHopExplicit, bgptypes.ReplayNone)
	require.ErrorIs(t, err, ErrOpQueueFull)

	warnings := report.Warnings()
	require.Len(t, warnings, 1)
	require.Equal(t, codeDoctorBGPOpQueueFull, warnings[0].Code)
	require.Equal(t, dst.addrString, warnings[0].Subject)

	// Drain the operation queue through the production gate-closing drain.
	tornDown := dst.drainAndCloseQueueGate(dst.session, dst.addrString, message.MaxMsgLen)
	require.False(t, tornDown)

	assert.Empty(t, report.Warnings(), "draining opQueue below cap must clear op-queue-full warning")
}

// TestOpQueueFullWarningClearsOnCleanup verifies AC-23: when a peer stops and
// runs Peer.cleanup() without draining its queue, the op-queue-full warning is
// cleared from report.Warnings().
func TestOpQueueFullWarningClearsOnCleanup(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	ps := newTestPeerSettingsWithPrefix(10, 8)
	p := NewPeer(ps)
	p.opQueueMax = 1

	require.NoError(t, p.Teardown(4, ""))
	require.ErrorIs(t, p.Teardown(4, ""), ErrOpQueueFull)
	require.Len(t, report.Warnings(), 1)
	require.Equal(t, codeDoctorBGPOpQueueFull, report.Warnings()[0].Code)

	p.cleanup()
	assert.Empty(t, report.Warnings(), "Peer.cleanup must clear op-queue-full warning")
}

// TestReplayFenceLowersOnOwnerExit verifies AC-23 (`wait-outlives-the-process-it-waits-on`
// 2026-11-14): when a plugin owning a peer's replay fence exits before calling
// `plugin session ready`, the bus:participant-exit event lowers the fence and
// wakes live forwards parked behind it.
func TestReplayFenceLowersOnOwnerExit(t *testing.T) {
	r, src, dst, conn, ctxID := newSyncOrderRail(t)
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &reactorAPIAdapter{r: r})
	require.NoError(t, err)
	r.api = srv
	r.subscribeReplayFenceExit()
	t.Cleanup(r.releaseEventSubscriptions)

	r.mu.Lock()
	r.putPeerLocked(dst.settings.PeerKey(), dst)
	r.mu.Unlock()

	dst.testInitialSync().sendingInitialRoutes.Store(0)
	dst.resetAPISync([]string{replayFenceOwner})
	raiseTestReplayFence(dst, replayFenceOwner)
	require.True(t, dst.initialUpdateOwed.Load())

	api := &reactorAPIAdapter{r: r}
	live := syncOrderPublish(t, r, ctxID, 9100, syncOrderAnnounceBody)
	require.NoError(t, api.forwardUpdateCore(live, 9100, []*Peer{dst}, replayFenceSource(src, false)))

	// Simulate the owning plugin exiting without reporting ready.
	_, err = srv.EmitEngineEvent(events.NamespaceBus, events.EventParticipantExit, events.ParticipantExitEvent{
		Type:        events.MessageParticipantExit,
		Endpoint:    replayFenceOwner,
		Participant: plugin.EndpointPath(replayFenceOwner),
	})
	require.NoError(t, err)

	require.False(t, dst.initialUpdateOwed.Load(), "exited replay-fence owner must lower the fence")
	require.Eventually(t, func() bool {
		return len(conn.written()) > 0
	}, 5*time.Second, time.Millisecond, "live forward parked behind the fence must drain once owner exits")
}

// TestReplayFenceLowersOnReloadRemoval verifies AC-23: when a delivery graph
// reload removes the plugin owning a peer's replay fence, the fence lowers and
// parked live forwards drain.
func TestReplayFenceLowersOnReloadRemoval(t *testing.T) {
	r, src, dst, conn, ctxID := newSyncOrderRail(t)
	r.mu.Lock()
	r.putPeerLocked(dst.settings.PeerKey(), dst)
	r.mu.Unlock()

	dst.testInitialSync().sendingInitialRoutes.Store(0)
	dst.resetAPISync([]string{replayFenceOwner})
	raiseTestReplayFence(dst, replayFenceOwner)
	require.True(t, dst.initialUpdateOwed.Load())

	api := &reactorAPIAdapter{r: r}
	live := syncOrderPublish(t, r, ctxID, 9150, syncOrderAnnounceBody)
	require.NoError(t, api.forwardUpdateCore(live, 9150, []*Peer{dst}, replayFenceSource(src, false)))

	// Publish a delivery graph with no endpoints attached to dst.
	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()

	require.False(t, dst.initialUpdateOwed.Load(), "removing replay-fence owner from delivery graph must lower the fence")
	require.Eventually(t, func() bool {
		return len(conn.written()) > 0
	}, 5*time.Second, time.Millisecond, "live forward parked behind removed owner must drain")
}

// TestReplayFenceLowersOnTimeout verifies AC-23: an unresponsive replay-fence
// owner that neither reports ready nor exits cannot wedge live forwarding
// forever; the bounded replay-fence timer lowers the fence and wakes parked
// live forwards, while a normal report cancels the timer cleanly.
func TestReplayFenceLowersOnTimeout(t *testing.T) {
	r, src, dst, conn, ctxID := newSyncOrderRail(t)
	fakeClock := sim.NewFakeClock(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	dst.SetClock(fakeClock)

	dst.testInitialSync().sendingInitialRoutes.Store(0)
	dst.resetAPISync([]string{replayFenceOwner})

	dst.mu.Lock()
	dst.replayFenceTimeout = 5 * time.Second
	dst.replayFence = []string{replayFenceOwner}
	dst.initialUpdateOwed.Store(true)
	dst.armReplayFenceTimerLocked()
	dst.mu.Unlock()

	api := &reactorAPIAdapter{r: r}
	live := syncOrderPublish(t, r, ctxID, 9200, syncOrderAnnounceBody)
	require.NoError(t, api.forwardUpdateCore(live, 9200, []*Peer{dst}, replayFenceSource(src, false)))

	// Before timeout, the fence holds.
	fakeClock.Add(4 * time.Second)
	require.True(t, dst.initialUpdateOwed.Load(), "fence must stay up before timeout elapses")

	// Advancing past timeout lowers the fence and wakes the parked forward.
	fakeClock.Add(2 * time.Second)
	require.Eventually(t, func() bool {
		return !dst.initialUpdateOwed.Load()
	}, 5*time.Second, time.Millisecond, "replay fence must lower on timeout")
	require.Eventually(t, func() bool {
		return len(conn.written()) > 0
	}, 5*time.Second, time.Millisecond, "live forward parked behind timed-out fence must drain")

	// A normal SignalAPIReady cancels the timer so advancing the clock does not disturb a later fence.
	dst.resetAPISync([]string{replayFenceOwner})
	dst.mu.Lock()
	dst.replayFenceTimeout = 5 * time.Second
	dst.replayFence = []string{replayFenceOwner}
	dst.initialUpdateOwed.Store(true)
	dst.armReplayFenceTimerLocked()
	dst.mu.Unlock()
	token := dst.initialReplayToken()
	require.NoError(t, dst.signalAPIReadyContext(context.Background(), plugin.SenderOf(keytest.Default(replayFenceOwner)), token))
	require.False(t, dst.initialUpdateOwed.Load())
	dst.mu.Lock()
	assert.Nil(t, dst.replayFenceTimer, "normal completion must cancel and clear the replay fence timer")
	dst.mu.Unlock()
}
