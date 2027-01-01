// Design: docs/architecture/bgp/structural-forwarding.md -- "The limit of the fence"
// Related: replay_progress.go -- replayProgress, what the timer of the replay fence reads
// Related: peer.go -- expireReplayFence
// Related: relay_bound_writer_test.go -- boundRelayWireFixture, the rail of bgp-rs and bgp-rr

package reactor

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	policy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// timedFence is the replay fence of one session on a fake clock.
type timedFence struct {
	peer  *Peer
	clock *sim.FakeClock
}

// newTimedFence raises the fence of peer over owner with its timer armed, as
// raiseReplayFence does for an owner that declared it, and returns the peer-up
// notification, as startEstablishedSession does. Both happen at second zero.
func newTimedFence(t *testing.T, peer *Peer, owner string) *timedFence {
	t.Helper()
	clk := sim.NewFakeClock(time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC))
	peer.SetClock(clk)
	peer.resetAPISync([]string{owner})
	raiseTestReplayFence(peer, owner)
	peer.mu.Lock()
	peer.armReplayFenceTimerLocked()
	peer.mu.Unlock()
	delivery := &peerUpDelivery{returned: make(chan struct{}), gateWaiter: make(chan struct{}), replay: peer.replayProgress.Load()}
	delivery.finish()
	return &timedFence{peer: peer, clock: clk}
}

// falls advances the clock to one second before the fence is due to fall, and then
// to that second. wait is the time from now.
func (fence *timedFence) falls(t *testing.T, wait time.Duration) {
	t.Helper()
	fence.clock.Add(wait - time.Second)
	require.True(t, fence.peer.initialUpdateOwed.Load(), "the fence is up one second before its limit")
	fence.clock.Add(time.Second)
	require.False(t, fence.peer.initialUpdateOwed.Load(), "the fence falls at its limit")
}

// newProgressWireFixture is newBoundRelayWireFixture with a pool that takes the
// wake-up a falling fence gives the peer's worker. It carries no peer and no route.
// The rail's own writes never reach this handler, and any other work is a failure.
func newProgressWireFixture(t *testing.T) *boundRelayWireFixture {
	t.Helper()
	f := newBoundRelayWireFixture(t, false)
	pool := newFwdPool(func(_ fwdKey, items []fwdItem) {
		for i := range items {
			if items[i].peer != nil {
				t.Error("a route left through a detached forwarding worker")
			}
		}
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)
	pool.registerOutgoingPool(fwdKey{peerAddr: f.target.peer.Settings().PeerKey()}, 4096)
	f.target.api.r.fwdPool = pool
	return f
}

// numberedRoute is the fixture's route as an owner replays it, for another prefix
// and with the number of an UPDATE received now. Made after newTimedFence, it is a
// version that is newer than the peer-up notification.
func numberedRoute(f *boundRelayWireFixture, nlri []byte) rpc.StoredRoute {
	route := f.route
	route.InitialUpdate = true
	route.NLRI = nlri
	route.MsgID = nextMsgID()
	return route
}

var (
	progressRouteA = []byte{0x18, 0xc6, 0x12, 0x07} // 198.18.7.0/24
	progressRouteB = []byte{0x18, 0xc6, 0x12, 0x08} // 198.18.8.0/24
)

// TestReplayFenceCountsFromTheLastProgress proves what starts the 150 seconds of
// the replay fence again and what does not, on the rail of bgp-rs and bgp-rr.
//
// VALIDATES: AC-3 (d) and AC-4 (a), (b). The fence is up at second 149 without
// progress and down at second 150, with a warning that names the owner, the time,
// the End-of-RIB and a fix. A first route that was written, or that export policy
// kept from the peer, starts the time again, also in a version that is newer than
// the peer-up. A failed attempt and a route this session already answered do not, in
// whatever version it comes again.
// PREVENTS: a fence that cuts a replay which still works while its routes change, and
// one that one failing route keeps up for ever while a route flaps or a replay is
// repeated.
func TestReplayFenceCountsFromTheLastProgress(t *testing.T) {
	t.Run("nothing written", func(t *testing.T) {
		log := captureRoutesLog(t)
		f := newProgressWireFixture(t)
		require.Greater(t, defaultReplayFenceTimeout, ribevents.ReplayTimeBudget, "an owner gives up first")
		fence := newTimedFence(t, f.target.peer, selectedWriterProcess)
		fence.falls(t, 150*time.Second)
		for _, want := range []string{CodeDoctorBGPReplayFenceReleased, selectedWriterProcess, "without-progress=2m30s",
			"End-of-RIB", "ze request peer " + f.target.peer.addrString + " teardown 4"} {
			require.Contains(t, log.String(), want)
		}
	})

	t.Run("written", func(t *testing.T) {
		f := newProgressWireFixture(t)
		first, second := numberedRoute(f, progressRouteA), numberedRoute(f, progressRouteB)
		fence := newTimedFence(t, f.target.peer, selectedWriterProcess)
		fence.clock.Add(149 * time.Second)
		require.NoError(t, f.relay(t, first))
		fence.clock.Add(149 * time.Second)
		require.NoError(t, f.relay(t, second))
		require.Len(t, updateBodies(t, f.target.conn.written()), 2)
		fence.falls(t, 150*time.Second)
	})

	t.Run("every first route in a newer version", func(t *testing.T) {
		f := newProgressWireFixture(t)
		fence := newTimedFence(t, f.target.peer, selectedWriterProcess)
		for _, prefix := range [][]byte{progressRouteA, progressRouteB} {
			fence.clock.Add(149 * time.Second)
			require.NoError(t, f.relay(t, numberedRoute(f, prefix)))
		}
		require.Len(t, updateBodies(t, f.target.conn.written()), 2)
		fence.falls(t, 150*time.Second)
	})

	t.Run("decided against", func(t *testing.T) {
		f := newProgressWireFixture(t)
		var err error
		f.target.peer.settings.ExportPolicy, err = filterapi.NewPolicy(nil, policy.FinalReject)
		require.NoError(t, err)
		f.target.peer.refreshForwardFacts()
		route := numberedRoute(f, progressRouteA)
		fence := newTimedFence(t, f.target.peer, selectedWriterProcess)
		fence.clock.Add(100 * time.Second)
		require.NoError(t, f.relay(t, route))
		require.Empty(t, f.target.conn.written(), "export policy keeps the route from the peer")
		fence.falls(t, 150*time.Second)
	})

	t.Run("failed attempt", func(t *testing.T) {
		f := newProgressWireFixture(t)
		route := numberedRoute(f, progressRouteA)
		route.SourceReceipt++ // No session issued it.
		fence := newTimedFence(t, f.target.peer, selectedWriterProcess)
		fence.clock.Add(100 * time.Second)
		require.Error(t, f.relay(t, route))
		fence.falls(t, 50*time.Second)
	})

	t.Run("repeated route", func(t *testing.T) {
		f := newProgressWireFixture(t)
		route := numberedRoute(f, progressRouteA)
		fence := newTimedFence(t, f.target.peer, selectedWriterProcess)
		fence.clock.Add(10 * time.Second)
		require.NoError(t, f.relay(t, route))
		fence.clock.Add(90 * time.Second)
		require.NoError(t, f.relay(t, route))
		fence.falls(t, 60*time.Second)
	})

	t.Run("a route that flaps beside one that fails", func(t *testing.T) {
		f := newProgressWireFixture(t)
		failing := numberedRoute(f, progressRouteA)
		failing.SourceReceipt++
		fence := newTimedFence(t, f.target.peer, selectedWriterProcess)
		for range 4 {
			fence.clock.Add(30 * time.Second)
			require.Error(t, f.relay(t, failing))
			require.NoError(t, f.relay(t, numberedRoute(f, progressRouteB)))
		}
		require.Len(t, updateBodies(t, f.target.conn.written()), 4)
		// Only the first answer, at second 30, was progress.
		fence.falls(t, 60*time.Second)
	})

	t.Run("a process that owes nothing", func(t *testing.T) {
		f := newProgressWireFixture(t)
		route := numberedRoute(f, progressRouteA)
		fence := newTimedFence(t, f.target.peer, "another-owner")
		fence.clock.Add(100 * time.Second)
		require.NoError(t, f.relay(t, route))
		fence.falls(t, 50*time.Second)
	})
}

// TestReplayFenceFixNamesTheInstance lets the fence of a peer of network instance blue
// fall.
//
// VALIDATES: the warning gives the reset of that peer, with its instance. Only a new
// session has the owner send the first routes again.
// PREVENTS: a fix that only shows the peer, or that resets the peer of the same address
// in the default instance.
func TestReplayFenceFixNamesTheInstance(t *testing.T) {
	log := captureRoutesLog(t)
	settings := NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101)
	settings.NetworkInstance = "blue"
	fence := newTimedFence(t, NewPeer(settings), replayFenceOwner)
	fence.falls(t, 150*time.Second)
	require.Contains(t, log.String(), "ze request network instance blue peer 192.0.2.1 teardown 4")
}

// TestReplayFenceCountsSelectedOutput proves the same for the selected output of
// bgp-rib. It marks the keys that were current when the session came up, and the
// aggregates of the session start, as part of the initial update, and no other route.
//
// VALIDATES: AC-4 (b): the first answer to a key starts the 150 seconds again, and a
// change of that key does not.
// PREVENTS: a flapping route that keeps the fence of a session up for ever.
func TestReplayFenceCountsSelectedOutput(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	first := f.route(t, 1, "192.0.2.79", 0, false)
	first.Route.InitialUpdate = true
	first.Route.MsgID = nextMsgID()
	fence := newTimedFence(t, f.peer, selectedWriterProcess)

	fence.clock.Add(100 * time.Second)
	_, err := f.send(t, t.Context(), first)
	require.NoError(t, err)

	fence.clock.Add(100 * time.Second)
	change := first
	stored := *first.Route
	stored.MsgID = nextMsgID()
	change.Route, change.Revision = &stored, 2
	_, err = f.send(t, t.Context(), change)
	require.NoError(t, err)
	fence.falls(t, 50*time.Second)
}

// TestReplayFenceCountsTheAdjRIBOutReplay proves the same for the peer-up replay of
// the Adj-RIB-Out by bgp-rib.
//
// VALIDATES: AC-4 (b): a replayed route that was written starts the 150 seconds
// again.
// PREVENTS: a fence that cuts a long replay of bgp-rib at 150 seconds.
func TestReplayFenceCountsTheAdjRIBOutReplay(t *testing.T) {
	peer, _, _ := ownershipWriterPeer(t)
	update := ownershipWriterUpdate(t, syncOrderAnnounceBody)
	require.NoError(t, peer.session.SendUpdate(update))
	receipt := peer.session.sentReceipt.MessageID()
	replacement, conn := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
	peer.session = replacement.session
	peer.session.adjOut = &peer.adjOut
	peer.testInitialSync()
	fence := newTimedFence(t, peer, replayFenceOwner)

	target := announceTarget{peer: peer, session: peer.session}
	batch := bgptypes.NLRIBatch{Replay: bgptypes.ReplayRefresh, SentOwnerMessage: receipt,
		InitialReplay: peer.session.initialReplay.Load(), InitialLocal: true, Family: family.IPv4Unicast,
		NLRIs: []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(syncOrderPrefix), 0, false)}}
	fence.clock.Add(100 * time.Second)
	require.NoError(t, target.sendBatchUpdate(t.Context(), update, message.MaxMsgLen, false, &batch))
	require.Len(t, updateBodies(t, conn.written()), 1)
	fence.falls(t, 150*time.Second)
}

// TestReplayFenceCountsAReplayedRouteThatCannotBeSent offers a route of the Adj-RIB-Out
// replay that Ze cannot send: one that does not fit the message size of the peer, and
// one whose UPDATE cannot be built.
//
// VALIDATES: AC-4 (b): a route that Ze decided not to send starts the 150 seconds again,
// although its request failed.
// PREVENTS: a fence that cuts a replay whose routes are refused one after the other.
func TestReplayFenceCountsAReplayedRouteThatCannotBeSent(t *testing.T) {
	setup := func(t *testing.T) (*timedFence, *recordingConn, bgptypes.NLRIBatch) {
		t.Helper()
		peer, conn := newGroupUpdatesPeer(t, "10.0.0.2", "absent")
		peer.session.adjOut = &peer.adjOut
		peer.testInitialSync()
		require.NotZero(t, peer.session.initialReplay.Load(), "setup: the session has a receipt")
		fence := newTimedFence(t, peer, replayFenceOwner)
		fence.clock.Add(100 * time.Second)
		return fence, conn, bgptypes.NLRIBatch{InitialReplay: peer.session.initialReplay.Load(), InitialLocal: true, Family: family.IPv4Unicast,
			NLRIs: []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(syncOrderPrefix), 0, false)}}
	}

	t.Run("too large for the peer", func(t *testing.T) {
		fence, conn, batch := setup(t)
		target := announceTarget{peer: fence.peer, session: fence.peer.session}
		update := ownershipWriterUpdate(t, syncOrderAnnounceBody)
		err := target.sendBatchUpdate(t.Context(), update, message.HeaderLen+4, false, &batch)
		require.ErrorIs(t, err, message.ErrAttributesTooLarge)
		require.Empty(t, conn.written())
		fence.falls(t, 150*time.Second)
	})

	t.Run("not built", func(t *testing.T) {
		fence, conn, batch := setup(t)
		api := groupUpdatesReactor([]*Peer{fence.peer}, false)
		fence.peer.reactor = api.r
		// The unspecified IPv6 address has no form in an MP_REACH_NLRI.
		facts := announceFactsFor(fence.peer, batch.Family, netip.IPv6Unspecified(), fence.peer.IsIBGP(), fence.peer.negotiated.Load())
		targets := []announceTarget{{peer: fence.peer, session: fence.peer.session}}
		_, err := api.announceBatchToPeers(t.Context(), targets, &batch, facts, nil, nil)
		require.ErrorIs(t, err, errAnnounceNextHopUnencodable)
		require.Empty(t, conn.written())
		fence.falls(t, 150*time.Second)
	})
}

// TestReplayFenceIgnoresAnAnswerToAnotherSession notes one answer on each rail, for the
// session that holds the fence and for another one.
//
// VALIDATES: invariant 5: only a first route of this session is progress. An answer to a
// request that names another session, as a late one of the session before does, is none.
// PREVENTS: a late answer to an ended session that keeps the fence of the next one up.
func TestReplayFenceIgnoresAnAnswerToAnotherSession(t *testing.T) {
	for rail, note := range map[string]func(*testing.T, *selectedWriterFixture, uint64){
		"stored route": func(t *testing.T, f *selectedWriterFixture, session uint64) {
			t.Helper()
			sender, err := f.owner.Sender().WithDestination(f.peer.sourceOwner, session)
			require.NoError(t, err)
			f.peer.noteRelayed(sender, []rpc.StoredRoute{{Family: family.IPv4Unicast.String(), NLRI: progressRouteA, InitialUpdate: true}})
		},
		"selected output": func(t *testing.T, f *selectedWriterFixture, session uint64) {
			t.Helper()
			route := f.route(t, 1, "192.0.2.79", 0, false)
			route.Route.InitialUpdate = true
			f.peer.noteSelected(f.owner.Sender(), session, &route, rpc.SelectedWritten)
		},
		"Adj-RIB-Out replay": func(t *testing.T, f *selectedWriterFixture, session uint64) {
			t.Helper()
			batch := bgptypes.NLRIBatch{InitialReplay: session, Family: family.IPv4Unicast,
				NLRIs: []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(syncOrderPrefix), 0, false)}}
			target := announceTarget{peer: f.peer}
			target.noteAnnounced(&batch, batch.NLRIs)
		},
	} {
		for _, answer := range []struct {
			name    string
			another uint64 // added to the receipt of the session
			left    time.Duration
		}{{"this session", 0, 150 * time.Second}, {"another session", 1, 50 * time.Second}} {
			t.Run(rail+"/"+answer.name, func(t *testing.T) {
				f := newSelectedWriterFixture(t, false)
				session := f.peer.session.initialReplay.Load()
				require.NotZero(t, session, "setup: the session has a receipt")
				fence := newTimedFence(t, f.peer, selectedWriterProcess)
				fence.clock.Add(100 * time.Second)
				note(t, f, session+answer.another)
				fence.falls(t, answer.left)
			})
		}
	}
}

// TestEndedSessionLeavesNoFenceTimer closes the connection of an Established session
// while its replay fence is up.
//
// VALIDATES: the end of the session stops the timer of its fence.
// PREVENTS: a timer of an ended session that takes down the fence and warns about a
// replay that nobody waits for.
func TestEndedSessionLeavesNoFenceTimer(t *testing.T) {
	log := captureRoutesLog(t)
	peer, _, _ := newNegotiatedLifetimePeer(t, lowLiveSettings("192.0.2.1", 65000, 65002))
	clk := sim.NewFakeClock(time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC))
	connectThenClose(t, peer, func(v *lowLivePeer) {
		v.send(t, message.PackTo(&message.Keepalive{}, nil))
		lowEventually(t, func() bool { return peer.State() == PeerStateEstablished }, "Established session")
		raiseTestReplayFence(peer, replayFenceOwner)
		// armReplayFenceTimerLocked, on a clock that the test moves.
		peer.mu.Lock()
		defer peer.mu.Unlock()
		progress := newReplayProgress(peer, clk)
		peer.replayProgress.Store(progress)
		peer.scheduleReplayFenceLocked(progress, defaultReplayFenceTimeout)
	})
	clk.Add(time.Hour)
	require.True(t, peer.initialUpdateOwed.Load(), "the timer of an ended session took its fence down")
	require.NotContains(t, log.String(), CodeDoctorBGPReplayFenceReleased)
}

// TestReplayFenceStartsAfreshWhenTheOwnersAreTold proves that the 150 seconds count
// from the return of the peer-up notification.
//
// VALIDATES: invariant 6: a notification that returns at second 100 gives the owner
// 150 seconds from there.
// PREVENTS: a fence that falls while an owner still has budget, because a plugin
// that was told before it was slow.
func TestReplayFenceStartsAfreshWhenTheOwnersAreTold(t *testing.T) {
	registerSyncOwedFenceOwner(t)
	peer := NewPeer(NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	clk := sim.NewFakeClock(time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC))
	peer.SetClock(clk)
	setTestPeerBus(t, peer, testBusBoth(syncOwedFenceOwner, []string{bgpevents.EventState}, []string{bgpevents.SendUpdate}))
	session := peer.testInitialSync()
	delivery := session.openPeerUpDelivery()
	peer.enterEstablished(session)
	require.True(t, peer.initialUpdateOwed.Load(), "setup: the owner holds the fence")

	fence := &timedFence{peer: peer, clock: clk}
	clk.Add(100 * time.Second)
	delivery.finish()
	fence.falls(t, 150*time.Second)
}

// heldFence is a session that a startup hold keeps, with its replay fence up.
type heldFence struct {
	*timedFence
	r       *Reactor
	src     *Peer
	conn    *recordingConn
	ctxID   bgpctx.ContextID
	session *Session
}

// newHeldFence arms a hold of bound at second zero, for a client and for a neighbor
// that never comes up. The client comes up at second 5, through the production
// Established sequence, and an owner owes it first routes. Its cleanup joins the two
// goroutines that a release starts, because both can log: call captureRoutesLog before
// it, so that the logger goes back after them.
func newHeldFence(t *testing.T, bound time.Duration) *heldFence {
	t.Helper()
	r, src, dst, conn, ctxID := newSyncOrderRail(t)
	clk := sim.NewFakeClock(time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC))
	dst.SetClock(clk)
	require.True(t, r.updateDelay.arm(context.Background(), clk, UpdateDelay{MaxDelay: bound},
		[]*Peer{dst, updateDelayGRPeer(r, 1)}))

	clk.Add(5 * time.Second)
	session := oweFirstRoutes(dst, replayFenceOwner)
	dst.mu.Lock()
	dst.armReplayFenceTimerLocked()
	dst.mu.Unlock()
	delivery := session.openPeerUpDelivery()
	delivery.replay = dst.replayProgress.Load()
	dst.startEstablishedSession(session)
	require.True(t, updateDelayHolding(r), "setup: the hold keeps the session")
	t.Cleanup(func() {
		if updateDelayHolding(r) {
			return // Nothing was released, so neither goroutine started.
		}
		for what, ended := range map[string]<-chan struct{}{
			"initial sync": session.initialSyncDone, "peer-up notification": delivery.returned,
		} {
			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				t.Errorf("the %s that the release started never ended", what)
			}
		}
	})
	return &heldFence{timedFence: &timedFence{peer: dst, clock: clk}, r: r, src: src, conn: conn, ctxID: ctxID, session: session}
}

// TestReplayFenceOutlivesTheHold proves that the time of the replay fence does not
// run while a startup hold keeps the session, and starts afresh at its release.
//
// VALIDATES: AC-4 (e) and invariant 6: after a hold of 120 seconds, and after one that
// is longer than the limit of the fence, the client reads the announcement of the
// replay first and the withdrawal of a moment after the release behind it, with no
// warning. An owner that never reports has 150 seconds from the release.
// The hold of 120 seconds proves the order on the wire alone. The fence comes up at
// second 5, so a timer that ran during that hold would not fire before its release. The
// 600 seconds and the owner that never reports prove invariant 6.
// PREVENTS: a fence that falls during the hold with a false warning, so that the
// withdrawal overtakes the announcement and the client keeps a route that is gone.
func TestReplayFenceOutlivesTheHold(t *testing.T) {
	for _, bound := range []time.Duration{120 * time.Second, 600 * time.Second} {
		t.Run(bound.String(), func(t *testing.T) {
			log := captureRoutesLog(t)
			held := newHeldFence(t, bound)
			held.clock.Add(bound - 6*time.Second)
			require.True(t, updateDelayHolding(held.r), "one second before the release")
			require.True(t, held.peer.initialUpdateOwed.Load(), "the fence is up during the whole hold")
			require.Empty(t, held.conn.written())
			held.clock.Add(time.Second)
			require.False(t, updateDelayHolding(held.r))

			api := &reactorAPIAdapter{r: held.r}
			announced := syncOrderPublish(t, held.r, held.ctxID, 7930, syncOrderAnnounceBody)
			withdrawn := syncOrderPublish(t, held.r, held.ctxID, 7931, syncOrderWithdrawBody)
			require.NoError(t, api.forwardUpdateCore(withdrawn, 7931, []*Peer{held.peer}, replayFenceSource(held.src, false)))
			require.NoError(t, api.forwardUpdateCore(announced, 7930, []*Peer{held.peer}, replayFenceSource(held.src, true)))
			requireWire(t, held.conn, "announce")

			reportFirstRoutes(t, held.peer, replayFenceOwner)
			var kinds []string
			require.Eventually(t, func() bool {
				kinds = wireKinds(parseWireUpdates(t, held.conn.written()))
				return len(kinds) == 3
			}, 5*time.Second, time.Millisecond, "the announcement, the withdrawal and the End-of-RIB")
			require.Equal(t, "announce", kinds[0], "the withdrawal never overtakes the announcement: %v", kinds)
			require.Contains(t, kinds, "withdraw")
			require.Contains(t, kinds, "end-of-rib")
			require.NotContains(t, log.String(), CodeDoctorBGPReplayFenceReleased)
		})
	}

	t.Run("an owner that never reports", func(t *testing.T) {
		log := captureRoutesLog(t)
		held := newHeldFence(t, 120*time.Second)
		held.clock.Add(115 * time.Second)
		require.False(t, updateDelayHolding(held.r))
		// The clock stands still until the sync and the peer-up notification that the
		// release started have both started the time afresh.
		select {
		case <-held.session.peerUpDelivery.Load().returned:
		case <-time.After(5 * time.Second):
			t.Fatal("the release did not deliver the peer-up notification")
		}
		awaitMarkerWait(t, held.peer)
		held.falls(t, 150*time.Second)
		requireWire(t, held.conn, "end-of-rib")
		require.Contains(t, log.String(), "without-progress=2m30s")
	})
}

// TestQuiesceNamesTheOwedReplayFirst proves what `request quiesce` says of a peer
// whose End-of-RIB waits for a replay.
//
// VALIDATES: AC-11 (a): with the replay and the marker both owed, the answer names
// the replay and its owner. Once the owner reported, it names the marker.
// PREVENTS: "its End-of-RIB is still owed" as the whole answer, which hides the
// process that everything waits for.
func TestQuiesceNamesTheOwedReplayFirst(t *testing.T) {
	registerSyncOwedFenceOwner(t)
	peer, session := establishSettledPeer(t, "192.0.2.1", true)
	session.initialSyncEOROwed.Store(true)

	text := peerSyncOwedError([]*Peer{peer}, context.DeadlineExceeded).Error()
	require.Contains(t, text, peerSyncOwedReplay.String()+" (waiting for "+syncOwedFenceOwner+")")
	require.NotContains(t, text, peerSyncOwedEndOfRIB.String())

	reportFirstRoutes(t, peer, syncOwedFenceOwner)
	text = peerSyncOwedError([]*Peer{peer}, context.DeadlineExceeded).Error()
	require.Contains(t, text, peerSyncOwedEndOfRIB.String())
	require.NotContains(t, text, peerSyncOwedReplay.String())
}

// TestQuiesceNamesTheStartupDelay asks what two peers still owe while the startup hold
// of their network instance keeps their initial routes, and again after its release.
//
// VALIDATES: the answer says that the routes wait for the startup delay, and shows the
// command of that instance once. After the release it says what each peer owes itself.
// PREVENTS: "its initial routes are still being written" for routes that Ze holds on
// purpose, which sends an operator to look for a neighbor that does not read.
func TestQuiesceNamesTheStartupDelay(t *testing.T) {
	inEachInstance(t, func(t *testing.T, instance string) {
		lab := newHoldLab(t, instance, holdPeerA, holdPeerB, holdPeerC)
		lab.start()
		var peers []*Peer
		var sessions []*Session
		for _, address := range []string{holdPeerA, holdPeerB} {
			peer := peerInInstance(t, lab.r, instance, address)
			session := peer.setTestInitialSync(1, true)
			peer.startInitialRoutes(session)
			peers, sessions = append(peers, peer), append(sessions, session)
		}
		require.True(t, lab.status().Holding, "setup: the hold waits for the third neighbor")

		text := peerSyncOwedError(peers, context.DeadlineExceeded).Error()
		for _, address := range []string{holdPeerA, holdPeerB} {
			require.Contains(t, text, "peer "+bgp.PeerInInstance(instance, address)+": "+peerSyncOwedStartupHold.String())
		}
		require.Equal(t, 1, strings.Count(text, updateDelayFix(instance)), text)
		require.NotContains(t, text, peerSyncOwedInitialRoutes.String())

		lab.clk.Add(120 * time.Second)
		require.False(t, lab.status().Holding, "setup: the bound ends the hold")
		for _, session := range sessions {
			awaitInitialSyncDone(t, session)
			session.sendingInitialRoutes.Store(2) // As while the sync writes.
		}
		text = peerSyncOwedError(peers, context.DeadlineExceeded).Error()
		require.Equal(t, 2, strings.Count(text, peerSyncOwedInitialRoutes.String()), text)
		require.NotContains(t, text, peerSyncOwedStartupHold.String())
	})
}
