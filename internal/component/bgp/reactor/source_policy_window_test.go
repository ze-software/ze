// Design: docs/architecture/forward-congestion-pool.md -- a change of the import policy and the changes that wait
// RFC naming: untagged -- tests machinery RFC 8212 default reject relies on, not the Section 3 verdict itself, which rfc8212_default_reject_test.go and the test/plugin/rfc8212-* carriers prove.
// Related: source_policy_window.go -- judgeSourcePolicy, judgeWaited, judgedEpoch, decidesReceipt
// Related: relay_bound_handover_test.go -- the fixture of a client whose live changes wait
package reactor

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// policyWindow drives the steps of the coordinator around the owners' calls.
type policyWindow struct {
	*boundRelayWireFixture
	inv *sourceInvalidation
}

func openPolicyWindow(f *boundRelayWireFixture) *policyWindow {
	return &policyWindow{boundRelayWireFixture: f, inv: &sourceInvalidation{r: f.target.api.r,
		peer: f.source, txID: "window", window: f.source.openSourcePolicyWindow()}}
}

func (w *policyWindow) join(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	require.NoError(t, w.inv.r.joinSourceWriters(ctx, w.source))
	w.source.settleSourcePolicyWindow(w.inv.window)
}

func (w *policyWindow) abort(t *testing.T) {
	t.Helper()
	w.source.abortSourcePolicyWindow(w.inv.window)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	require.NoError(t, w.inv.r.joinSourceWriters(ctx, w.source))
	require.Empty(t, w.target.conn.written(), "the owners have not answered the abort")
	w.source.answerSourcePolicyWindow(w.inv.window)
	w.inv.r.wakeSourceDestinations(w.source)
	require.NoError(t, w.inv.r.joinSourceWriters(ctx, w.source))
}

// parkChange relays 198.18.8.0/24 to the fenced client, whose queue keeps it.
func parkChange(t *testing.T, f *boundRelayWireFixture) {
	t.Helper()
	require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(t.Context(), f, f.change("18c61208", 20))))
	requireOverflowOwed(t, f.target.peer, 1)
}

// TestImportPolicyJoinPassesParkedChanges joins the destination writers while a client
// is behind its replay fence with a live change in its queue.
//
// VALIDATES: the join ends while the fence is up, and nothing was written.
// PREVENTS: a commit that is refused because one client has not had its first routes.
func TestImportPolicyJoinPassesParkedChanges(t *testing.T) {
	f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 8, nil)
	f.raiseFence()
	parkChange(t, f.boundRelayWireFixture)

	openPolicyWindow(f.boundRelayWireFixture).join(t)
	require.True(t, f.target.peer.forwardOrderHold(false))
	require.Empty(t, f.target.conn.written())
}

// TestImportPolicyJoinWaitsForRunningWrite joins while the client's worker is busy.
//
// VALIDATES: the join ends after the batch that was running.
// PREVENTS: the owners asked while a write of the old policy is on its way.
func TestImportPolicyJoinWaitsForRunningWrite(t *testing.T) {
	busy, free := make(chan struct{}), make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(free) }) }
	f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 8, func(items []fwdItem) {
		if items[0].sourceMessageID == handoverHoldMarker {
			close(busy)
			<-free
		}
	})
	t.Cleanup(release)
	require.True(t, f.pool.TryDispatch(fwdKeyForSettings(f.target.peer.settings), &fwdItem{sourceMessageID: handoverHoldMarker}))
	<-busy

	joined := make(chan error, 1)
	go func() { joined <- f.target.api.r.joinSourceWriters(t.Context(), f.source) }()
	select {
	case err := <-joined:
		t.Fatalf("the join did not wait for the batch in hand: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release()
	require.NoError(t, handoverResult(t, joined))
}

// TestParkedAnnouncementFollowsTheOutcome keeps a live announcement in the queue of a
// fenced client while the import policy of its source changes. The fence falls during
// the change, or after it.
//
// VALIDATES: nothing is written while the outcome is open. An aborted change leaves the
// announcement to the client, also after two of them, and an accepted one drops it.
// Each way, the queue empties by itself.
// PREVENTS: a current route that the client never gets, because its item was dropped
// under a policy that was then taken back, and a route of the old policy that is sent
// after the commit.
func TestParkedAnnouncementFollowsTheOutcome(t *testing.T) {
	announced := []string{"+198.18.8.0/24"}
	for _, tc := range []struct {
		name   string
		aborts []bool // One change of the policy each, in order: aborted, or accepted.
		during bool   // The fence falls while the first change is open.
		want   []string
	}{
		{name: "accepted, fence falls after", aborts: []bool{false}, want: []string{}},
		{name: "accepted, fence falls during", aborts: []bool{false}, during: true, want: []string{}},
		{name: "aborted, fence falls after", aborts: []bool{true}, want: announced},
		{name: "aborted, fence falls during", aborts: []bool{true}, during: true, want: announced},
		{name: "aborted twice", aborts: []bool{true, true}, want: announced},
		{name: "aborted, then accepted", aborts: []bool{true, false}, want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 8, nil)
			f.raiseFence()
			parkChange(t, f.boundRelayWireFixture)

			for i, aborts := range tc.aborts {
				window := openPolicyWindow(f.boundRelayWireFixture)
				if tc.during && i == 0 {
					f.lowerFence()
				}
				window.join(t)
				require.Empty(t, f.target.conn.written(), "the outcome is open")
				if aborts {
					window.abort(t)
				}
				window.inv.release()
			}
			if !tc.during {
				f.lowerFence()
			}
			requireOverflowOwed(t, f.target.peer, 0)
			f.drain(t)
			require.Equal(t, tc.want, wireRoutes(t, f.target.conn))
			for _, entry := range f.target.peer.adjOut.routes {
				require.Equal(t, f.source.sourcePolicyEpoch.Load(), entry.owner.policyEpoch,
					"the client's table records the route as current")
			}
		})
	}
}

// TestAnnouncementJudgedBeforeTheChange opens a change of the import policy after the
// client's worker judged an item and before the final writer admits its routes.
//
// VALIDATES: the route is written until the coordinator asks the owners, and refused
// after that.
// PREVENTS: a route lost to a change that is then aborted, and one that follows the
// withdrawals of the owners.
func TestAnnouncementJudgedBeforeTheChange(t *testing.T) {
	f := ownershipRailNew(t, nil)
	items := []fwdItem{{peer: f.destination, session: f.destination.currentSession(), authority: adjOutForwarded,
		receivedPeer: f.source, receivedGeneration: f.source.forwardGeneration.Load(),
		sourcePolicyEpoch: f.source.sourcePolicyEpoch.Load()}}
	require.False(t, judgeWaited(items), "the policy in force admitted the item")
	window := f.source.openSourcePolicyWindow()
	rfc8212ReleasedWrite(t, &items[0], ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 1))
	rfc8212AbortHistory(t, f, "1")

	f.source.settleSourcePolicyWindow(window)
	rfc8212ReleasedWrite(t, &items[0], ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 2))
	rfc8212AbortHistory(t, f, "1")
}

// TestWriteInHandOutlivesAFailedJoin aborts a change of the import policy whose join
// gave up on a client, so no owner was asked. The client's worker had judged the item
// before the change, and writes it during the abort.
//
// VALIDATES: the route is written, and the client's table records it under the epoch of
// the abort.
// PREVENTS: a route lost because its write lasted longer than the join.
func TestWriteInHandOutlivesAFailedJoin(t *testing.T) {
	f := ownershipRailNew(t, nil)
	items := []fwdItem{{peer: f.destination, session: f.destination.currentSession(), authority: adjOutForwarded,
		receivedPeer: f.source, receivedGeneration: f.source.forwardGeneration.Load(),
		sourcePolicyEpoch: f.source.sourcePolicyEpoch.Load()}}
	require.False(t, judgeWaited(items), "the policy in force admitted the item")
	restored := f.source.abortSourcePolicyWindow(f.source.openSourcePolicyWindow())
	rfc8212ReleasedWrite(t, &items[0], ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 1))
	rfc8212AbortHistory(t, f, "1")
	_, epoch, _ := rfc8212AbortEntry(t, f)
	require.Equal(t, restored, epoch)
}

// parkForwarded raises the replay fence of client and queues an announcement of
// syncOrderPrefix that source sent under its live import policy.
func parkForwarded(t *testing.T, r *Reactor, source, client *Peer) {
	t.Helper()
	client.testInitialSync().sendingInitialRoutes.Store(0)
	client.initialUpdateOwed.Store(true)
	require.True(t, r.fwdPool.dispatchOverflow(client.fwdKey(), &fwdItem{peer: client, session: client.currentSession(),
		authority: adjOutForwarded, receivedPeer: source, receivedGeneration: source.forwardGeneration.Load(),
		sourcePolicyEpoch: source.sourcePolicyEpoch.Load(),
		rawBodies:         [][]byte{ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 1)}}))
	requireOverflowOwed(t, client, 1)
}

// TestParkedAnnouncementWaitsForTheOwnersOfAnAbort takes a change of the import policy
// back through the coordinator, with an owner that runs as a plugin. An announcement of
// the source waits for a client, whose fence falls while the change is open.
//
// VALIDATES: the client is sent nothing before the owner answered the abort, and has the
// route when the undo returns, also when the owner failed.
// PREVENTS: an announcement that is judged while bgp-rib still denies its source. The
// election then answers without that source, and nobody sends the route again.
func TestParkedAnnouncementWaitsForTheOwnersOfAnAbort(t *testing.T) {
	for name, fails := range map[string]bool{"owner restores": false, "owner fails": true} {
		t.Run(name, func(t *testing.T) {
			fx := newRFC8212ImportFixture(t, false)
			t.Cleanup(fx.r.fwdPool.Stop)
			encoding := bgpctx.EncodingContextForASN4(true)
			contextID, err := bgpctx.Registry.Register(encoding)
			require.NoError(t, err)
			client, conn := newSyncOrderDest(t, encoding, contextID)
			client.SetReactor(fx.r)
			fx.r.mu.Lock()
			fx.r.peers[client.Settings().PeerKey()] = client
			fx.r.mu.Unlock()
			parkForwarded(t, fx.r, fx.peer, client)

			var early []string
			fx.owner.onAbort = func() {
				early = wireRoutes(t, conn)
				if fails {
					fx.owner.mu.Lock()
					fx.owner.pinned = false // The owner then refuses the abort.
					fx.owner.mu.Unlock()
				}
			}
			j := &rfc8212TxJournal{Journal: sdk.NewJournal(), txID: "tx-parked", deadline: fx.f.clock.Now().Add(30 * time.Second)}
			require.NoError(t, fx.swap(j))
			client.initialUpdateOwed.Store(false)
			client.wakeForwardOverflow()
			undone := j.Rollback()
			if fails {
				require.Len(t, undone, 1)
				require.ErrorContains(t, undone[0], "abort without prepare")
			} else {
				require.Empty(t, undone)
			}
			require.Empty(t, early, "written before the owner answered")
			require.Equal(t, []string{"+" + syncOrderPrefix}, wireRoutes(t, conn))
			require.NoError(t, fx.r.CompleteSourcePolicyTx(t.Context(), j.txID, false))
			fx.settled(t, true)
		})
	}
}

// TestImportPolicyChangeReachesTheClientsOfItsInstance changes the import policy of a
// source in a named network instance. A peer of the default instance stands beside it.
//
// VALIDATES: the clients of the source are the peers of its instance alone. An
// announcement that waited for one of them ends its wait with the change, by itself, and
// the join waits for the write that is running to it.
// PREVENTS: an announcement that stays in the queue after the commit, with the live
// changes behind it, and owners asked while a write of the old policy is on its way.
func TestImportPolicyChangeReachesTheClientsOfItsInstance(t *testing.T) {
	busy, free := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(free) })
	r, source, client, conn, _ := newSyncOrderRailWith(t, func(key fwdKey, items []fwdItem) {
		if items[0].sourceMessageID == handoverHoldMarker {
			close(busy)
			<-free
		}
		fwdBatchHandler(key, items)
	})
	t.Cleanup(release) // Runs before the fixture stops the pool.
	moveToRenewInstance(t, r, source, client)
	beside := adjOutTestOtherSource(r, source)

	found := r.destinationsOf(source)
	require.Len(t, found, 1)
	require.Same(t, client, found[0])
	found = r.destinationsOf(nil)
	require.Len(t, found, 1)
	require.Same(t, beside, found[0])

	parkForwarded(t, r, source, client)
	inv := &sourceInvalidation{r: r, peer: source, txID: "instance", window: source.openSourcePolicyWindow()}
	client.initialUpdateOwed.Store(false)
	client.wakeForwardOverflow()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, r.fwdPool.settlePeerForKey(ctx, client.fwdKey()))
	requireOverflowOwed(t, client, 1)
	require.Empty(t, conn.written(), "the outcome is open")

	source.abortSourcePolicyWindow(inv.window)
	inv.release()
	requireOverflowOwed(t, client, 0)
	require.Equal(t, []string{"+" + syncOrderPrefix}, wireRoutes(t, conn))

	require.True(t, r.fwdPool.TryDispatch(client.fwdKey(), &fwdItem{sourceMessageID: handoverHoldMarker}))
	<-busy
	joined := make(chan error, 1)
	go func() { joined <- r.joinSourceWriters(t.Context(), source) }()
	select {
	case err := <-joined:
		t.Fatalf("the join did not wait for the batch in hand: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release()
	require.NoError(t, handoverResult(t, joined))
}

// TestHeldClientKeepsItsRouteAcrossAnAbort withdraws the copy that a client was sent,
// and restores it, as bgp-rib does for a change that is aborted. The client is behind
// its replay fence all the time.
//
// VALIDATES: both writes reach the client while the change is open.
// PREVENTS: a restore that waits behind the fence until the change has closed. Its
// receipt is forgotten by then, and the client was left without the route.
func TestHeldClientKeepsItsRouteAcrossAnAbort(t *testing.T) {
	f, _, restore := rfc8212SentOwnerFixture(t)
	f.destination.initialUpdateOwed.Store(true)
	require.True(t, f.destination.withdrawBehindForwards(), "setup: an ordinary withdrawal waits")
	require.NoError(t, f.r.sourcePolicy.claim(f.source, "held"))
	inv := &sourceInvalidation{r: f.r, peer: f.source, txID: "held", window: f.source.openSourcePolicyWindow()}

	removal := restore
	removal.SourcePolicyEpoch = 0
	rfc8212AbortWithdraw(t, f, &removal)
	rfc8212AbortHistory(t, f, "1 -")
	restore.SourcePolicyEpoch = f.source.abortSourcePolicyWindow(inv.window)
	rfc8212SentOwnerAnnounce(t, f, &restore)
	inv.release()
	f.destination.initialUpdateOwed.Store(false)
	f.destination.wakeForwardOverflow()
	rfc8212EpochMarker(t, f, "direct", 90)
	rfc8212AbortHistory(t, f, "1 - 1")
}
