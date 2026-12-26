// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP FIB route batching and lock-free reload
// Related: batcher.go -- routeBatcher, coalesceChange, atomicBatchConfig
// Related: fibvpp.go -- fibVPP.enqueueEvent, fibVPP.runBatchLoop

package fibvpp

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/mplsfib"
)

// TestFibVPPBatcherCoalescesPreservingOrder verifies per-(routeTable, prefix)
// coalescing, first-seen slot order, verb-merge semantics, and table isolation.
//
// VALIDATES: AC-4 -- repeated updates for the same (routeTable, prefix) merge
// in place without moving a covering route behind a dependent route,
// Install+Replace stays Install, Install+Remove stays Remove, Remove+Install
// becomes Install, Skip never clobbers a queued mutation, and distinct route
// tables never collide.
// PREVENTS: out-of-order dependent routes, dropped withdrawals that strand
// routes in VPP, or cross-table route collisions.
func TestFibVPPBatcherCoalescesPreservingOrder(t *testing.T) {
	cfg := newAtomicBatchConfig(batchConfig{size: 64, intervalMs: 50})
	b := newRouteBatcher(cfg)

	cover := netip.MustParsePrefix("10.0.0.0/24")
	dep := netip.MustParsePrefix("10.1.0.0/24")
	churnDel := netip.MustParsePrefix("10.2.0.0/24")
	readd := netip.MustParsePrefix("10.3.0.0/24")
	repRep := netip.MustParsePrefix("10.4.0.0/24")
	repInst := netip.MustParsePrefix("10.5.0.0/24")
	remRep := netip.MustParsePrefix("10.6.0.0/24")

	nh1 := netip.MustParseAddr("192.0.2.1")
	nh2 := netip.MustParseAddr("192.0.2.2")
	nh3 := netip.MustParseAddr("192.0.2.3")

	// Emission 1: cover before dependent, plus initial verbs for each transition.
	direct := b.enqueueOrDirect([]incomingChange{
		{Action: routeaction.Add, TableID: testMainTable, Prefix: cover, NextHop: nh1},
		{Action: routeaction.Add, TableID: testMainTable, Prefix: dep, NextHop: nh1},
		{Action: routeaction.Add, TableID: testMainTable, Prefix: churnDel, NextHop: nh1},
		{Action: routeaction.Withdraw, TableID: testMainTable, Prefix: readd},
		{Action: routeaction.Update, TableID: testMainTable, Prefix: repRep, NextHop: nh1},
		{Action: routeaction.Update, TableID: testMainTable, Prefix: repInst, NextHop: nh1},
		{Action: routeaction.Withdraw, TableID: testMainTable, Prefix: remRep},
		// Same prefix as cover in a distinct instance table (1001).
		{Action: routeaction.Add, TableID: 1001, Prefix: cover, NextHop: nh3},
		// Invalid prefix passes through unkeyed so acceptChangeLocked logs it.
		{Action: routeaction.Add, TableID: testMainTable},
	})
	require.False(t, direct)

	// Emission 2: coalesce each slot in place without changing first-seen order.
	direct = b.enqueueOrDirect([]incomingChange{
		// Install + Replace -> Install with latest next-hop, still at slot 0.
		{Action: routeaction.Update, TableID: testMainTable, Prefix: cover, NextHop: nh2},
		// Install + Skip -> keeps Install and nh2.
		{Action: routeaction.Unspecified, TableID: testMainTable, Prefix: cover},
		// Install + Remove -> Remove (never dropped).
		{Action: routeaction.Withdraw, TableID: testMainTable, Prefix: churnDel},
		// Remove + Install -> Install.
		{Action: routeaction.Add, TableID: testMainTable, Prefix: readd, NextHop: nh2},
		// Replace + Replace -> Replace.
		{Action: routeaction.Update, TableID: testMainTable, Prefix: repRep, NextHop: nh2},
		// Replace + Install -> Install.
		{Action: routeaction.Add, TableID: testMainTable, Prefix: repInst, NextHop: nh2},
		// Remove + Replace -> Replace.
		{Action: routeaction.Update, TableID: testMainTable, Prefix: remRep, NextHop: nh2},
	})
	require.False(t, direct)

	chunk := b.drainChunk(64)
	b.finishChunk()
	require.Len(t, chunk, 9)

	// Slot 0: cover stays ahead of dep (slot 1) with VerbInstall and nh2.
	assert.Equal(t, cover, chunk[0].Prefix)
	assert.Equal(t, uint32(testMainTable), chunk[0].TableID)
	assert.Equal(t, routeaction.VerbInstall, chunk[0].Action.Verb())
	assert.Equal(t, nh2, chunk[0].NextHop)

	// Slot 1: dependent route follows cover.
	assert.Equal(t, dep, chunk[1].Prefix)
	assert.Equal(t, routeaction.VerbInstall, chunk[1].Action.Verb())

	// Slot 2: Install + Remove -> Remove.
	assert.Equal(t, churnDel, chunk[2].Prefix)
	assert.Equal(t, routeaction.VerbRemove, chunk[2].Action.Verb())

	// Slot 3: Remove + Install -> Install.
	assert.Equal(t, readd, chunk[3].Prefix)
	assert.Equal(t, routeaction.VerbInstall, chunk[3].Action.Verb())
	assert.Equal(t, nh2, chunk[3].NextHop)

	// Slot 4: Replace + Replace -> Replace.
	assert.Equal(t, repRep, chunk[4].Prefix)
	assert.Equal(t, routeaction.VerbReplace, chunk[4].Action.Verb())
	assert.Equal(t, nh2, chunk[4].NextHop)

	// Slot 5: Replace + Install -> Install.
	assert.Equal(t, repInst, chunk[5].Prefix)
	assert.Equal(t, routeaction.VerbInstall, chunk[5].Action.Verb())
	assert.Equal(t, nh2, chunk[5].NextHop)

	// Slot 6: Remove + Replace -> Replace.
	assert.Equal(t, remRep, chunk[6].Prefix)
	assert.Equal(t, routeaction.VerbReplace, chunk[6].Action.Verb())
	assert.Equal(t, nh2, chunk[6].NextHop)

	// Slot 7: distinct route table (1001) did not collide with table 254.
	assert.Equal(t, cover, chunk[7].Prefix)
	assert.Equal(t, uint32(1001), chunk[7].TableID)
	assert.Equal(t, nh3, chunk[7].NextHop)

	// Slot 8: invalid prefix passed through unkeyed.
	assert.False(t, chunk[8].Prefix.IsValid())
}

// chunkGateBackend wraps mockBackend and records when each add runs, pausing on
// a chosen call count so a test can observe f.mu being released between chunks.
type chunkGateBackend struct {
	mu    sync.Mutex
	adds  []routeOp
	onAdd func(count int, prefix netip.Prefix)
}

func (b *chunkGateBackend) addRoute(prefix netip.Prefix, nextHop netip.Addr) error {
	b.mu.Lock()
	b.adds = append(b.adds, routeOp{prefix: prefix, nextHop: nextHop})
	n := len(b.adds)
	cb := b.onAdd
	b.mu.Unlock()
	if cb != nil {
		cb(n, prefix)
	}
	return nil
}

func (b *chunkGateBackend) delRoute(netip.Prefix) error                 { return nil }
func (b *chunkGateBackend) replaceRoute(netip.Prefix, netip.Addr) error { return nil }
func (b *chunkGateBackend) addRichRoute(vppRichRoute) error             { return nil }
func (b *chunkGateBackend) delRichRoute(netip.Prefix, uint32) error     { return nil }
func (b *chunkGateBackend) replaceRichRoute(vppRichRoute) error         { return nil }
func (b *chunkGateBackend) close() error                                { return nil }

func (b *chunkGateBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.adds)
}

// TestFibVPPBatcherBoundedChunkAndLockRelease proves that a burst larger than
// batch-size dispatches in chunks of at most batch-size, releasing f.mu between
// chunks so showInstalled and synchronous handleMPLSEntry interleave mid-burst,
// and that batch-size 1 dispatches immediately without waiting on the timer.
//
// VALIDATES: AC-4 -- bounded chunk lock release and batch-size 1 immediate
// dispatch.
// PREVENTS: a large route burst starving show fib vpp or synchronous MPLS label
// updates for the duration of the entire burst.
func TestFibVPPBatcherBoundedChunkAndLockRelease(t *testing.T) {
	previous := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	setFibVPPEventBus(&syncBus{})

	t.Run("bounded chunk releases lock between chunks", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			backend := &chunkGateBackend{}
			mplsBack := &mockMPLSBackend{}
			f := newFibVPPWithMPLS(backend, mplsBack)
			f.labelTableReady = true
			f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 4, intervalMs: 50}))

			// Pause inside entry 4 (end of chunk 1) so a concurrent showInstalled
			// and synchronous handleMPLSEntry wait on f.mu and interleave right
			// between chunk 1 (entries 1..4) and chunk 2 (entries 5..8).
			entry4Entered := make(chan struct{})
			releaseEntry4 := make(chan struct{})
			backend.onAdd = func(n int, _ netip.Prefix) {
				if n == 4 {
					close(entry4Entered)
					<-releaseEntry4
				}
			}

			ctx, cancel := context.WithCancel(t.Context())
			go f.run(ctx, false)
			synctest.Wait()

			changes := make([]incomingChange, 10)
			for i := range changes {
				changes[i] = incomingChange{
					Action:  routeaction.Add,
					TableID: testMainTable,
					Prefix:  netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 1, byte(i), 0}), 24),
					NextHop: netip.MustParseAddr("192.0.2.1"),
				}
			}
			f.enqueueEvent(&incomingBatch{Changes: changes})

			<-entry4Entered
			synctest.Wait()
			// Release entry 4: chunk 1 (4 entries) and chunk 2 (4 entries) drain
			// immediately while the tail chunk (2 entries) waits 50ms.
			close(releaseEntry4)
			synctest.Wait()

			assert.Equal(t, 8, backend.count(), "two full chunks of 4 must dispatch before the tail chunk timer")
			pending, _ := f.batcher.state()
			assert.Equal(t, 2, pending, "remaining 2 entries must wait for batch-interval-ms")

			// With f.mu released between chunks, showInstalled and synchronous
			// handleMPLSEntry execute cleanly while the tail chunk is still queued.
			require.NotNil(t, f.showInstalled())
			var ackErr error
			f.handleMPLSEntry(&mplsfib.EntryBatch{
				Entries: []mplsfib.Entry{{
					Action:    mplsfib.ActionAdd,
					Op:        mplsfib.OpSwap,
					InLabel:   300,
					OutLabels: []uint32{400},
					NextHop:   netip.MustParseAddr("192.0.2.1"),
					Source:    1,
				}},
				Acknowledge: func(err error) { ackErr = err },
			})
			require.NoError(t, ackErr)
			assert.Len(t, mplsBack.labelAdds, 1)

			// Advancing 50ms flushes the final 2-entry tail chunk.
			time.Sleep(50 * time.Millisecond)
			synctest.Wait()
			assert.Equal(t, 10, backend.count())

			cancel()
			synctest.Wait()
		})
	})

	t.Run("batch-size 1 dispatches immediately without waiting on interval", func(t *testing.T) {
		backend := &chunkGateBackend{}
		f := newFibVPP(backend)
		// 60-second interval proves batch-size 1 does not wait on the timer.
		f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 1, intervalMs: 60000}))

		f.enqueueEvent(makeBatch(
			mainRoute(routeaction.Add, "10.9.1.0/24"),
			mainRoute(routeaction.Add, "10.9.2.0/24"),
		))
		assert.Equal(t, 2, backend.count())
	})
}

// TestFibVPPBatcherTimerDoesNotResetOnTrickle proves that continuous single-
// route updates arriving faster than batch-interval-ms still flush when the
// first entry's interval expires rather than starving indefinitely.
//
// VALIDATES: AC-4 -- non-resetting batch timer under trickle traffic.
// PREVENTS: trickle starvation where steady updates reset the batch timer
// forever so routes never reach VPP.
func TestFibVPPBatcherTimerDoesNotResetOnTrickle(t *testing.T) {
	previous := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	setFibVPPEventBus(&syncBus{})

	synctest.Test(t, func(t *testing.T) {
		backend := &chunkGateBackend{}
		f := newFibVPP(backend)
		f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 10, intervalMs: 50}))

		ctx, cancel := context.WithCancel(t.Context())
		go f.run(ctx, false)
		synctest.Wait()

		// Enqueue 1 route every 15ms (at t=0, 15, 30, 45ms).
		f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, "10.50.0.0/24")))
		synctest.Wait()
		assert.Equal(t, 0, backend.count())

		time.Sleep(15 * time.Millisecond)
		f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, "10.50.1.0/24")))
		synctest.Wait()
		assert.Equal(t, 0, backend.count())

		time.Sleep(15 * time.Millisecond)
		f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, "10.50.2.0/24")))
		synctest.Wait()
		assert.Equal(t, 0, backend.count())

		time.Sleep(15 * time.Millisecond)
		f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, "10.50.3.0/24")))
		synctest.Wait()
		assert.Equal(t, 0, backend.count(), "45ms elapsed < 50ms interval")

		// Advancing 5ms reaches t=50ms from the first entry: all 4 flush!
		time.Sleep(5 * time.Millisecond)
		synctest.Wait()
		assert.Equal(t, 4, backend.count(), "trickle must flush at 50ms without resetting timer")

		cancel()
		synctest.Wait()
	})
}

// TestFibVPPBatcherDrainsBeforeStaleSweep proves that routes sitting in the
// batcher when labelSweepDelay expires are drained and claimed before
// sweepStaleRoutes executes.
//
// VALIDATES: AC-6 -- flush barrier ahead of stale-route sweep.
// PREVENTS: a replayed route buffered in the batcher being deleted as stale by
// sweepStaleRoutes when labelSweepDelay fires.
func TestFibVPPBatcherDrainsBeforeStaleSweep(t *testing.T) {
	previous := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	setFibVPPEventBus(&syncBus{})

	synctest.Test(t, func(t *testing.T) {
		const kept = "10.60.1.0/24"
		const stale = "10.60.2.0/24"
		ch := &testChannel{
			ipTables: bothFamilies(),
			ipDump: []ip.IPRouteV2{
				vppRoute(0, kept, testRouteSourceID),
				vppRoute(0, stale, testRouteSourceID),
			},
		}
		f := openBoundWriter(t, ch, stillConnected)
		// 60s interval exceeds labelSweepDelay (30s) so the queued route would
		// still be waiting on the timer when sweep fires unless the barrier
		// drains it first.
		f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 256, intervalMs: 60000}))

		ctx, cancel := context.WithCancel(t.Context())
		go f.run(ctx, false)
		synctest.Wait()

		// Replay arrives 1s before labelSweepDelay.
		time.Sleep(labelSweepDelay - time.Second)
		f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, kept)))
		synctest.Wait()

		// Advance past labelSweepDelay: barrier drains kept, then sweeps stale.
		time.Sleep(2 * time.Second)
		synctest.Wait()

		var addedKept, deletedKept, deletedStale bool
		for _, m := range ch.requests {
			req, ok := m.(*ip.IPRouteAddDelV2)
			if !ok {
				continue
			}
			pfx, err := fromVPPPrefix(req.Route.Prefix)
			if err != nil {
				continue
			}
			if pfx == netip.MustParsePrefix(kept) {
				if req.IsAdd {
					addedKept = true
				} else {
					deletedKept = true
				}
			}
			if pfx == netip.MustParsePrefix(stale) && !req.IsAdd {
				deletedStale = true
			}
		}
		assert.True(t, addedKept, "queued replayed route must be drained before stale sweep")
		assert.False(t, deletedKept, "claimed route must not be swept as stale")
		assert.True(t, deletedStale, "unclaimed leftover route must still be swept")

		cancel()
		synctest.Wait()
	})
}

// TestFibVPPBatcherDiscardsOnRetireOrCancel proves that canceling ctx or
// retiring the writer discards pending queued entries without sending them to
// the backend.
//
// VALIDATES: AC-6 -- discard barrier on writer cancellation and retirement.
// PREVENTS: queued routes being sent to a retired or closed VPP backend.
func TestFibVPPBatcherDiscardsOnRetireOrCancel(t *testing.T) {
	previous := eventBusPtr.Load()
	t.Cleanup(func() { eventBusPtr.Store(previous) })
	setFibVPPEventBus(&syncBus{})

	t.Run("cancel discards queued entries", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			backend := &chunkGateBackend{}
			f := newFibVPP(backend)
			f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 64, intervalMs: 5000}))

			ctx, cancel := context.WithCancel(t.Context())
			go f.run(ctx, false)
			synctest.Wait()

			f.enqueueEvent(makeBatch(
				mainRoute(routeaction.Add, "10.70.1.0/24"),
				mainRoute(routeaction.Add, "10.70.2.0/24"),
			))
			synctest.Wait()

			cancel()
			synctest.Wait()

			assert.Equal(t, 0, backend.count(), "canceled writer must discard pending entries")
			pending, _ := f.batcher.state()
			assert.Equal(t, 0, pending)
		})
	})

	t.Run("cancel with flushOnStop flushes installed and discards pending", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			backend := &mockBackend{}
			f := newFibVPP(backend)
			f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 64, intervalMs: 5000}))

			// Install one route synchronously before starting the batcher loop.
			f.processEvent(makeBatch(mainRoute(routeaction.Add, "10.70.0.0/24")))
			require.Len(t, backend.adds, 1)

			ctx, cancel := context.WithCancel(t.Context())
			go f.run(ctx, true)
			synctest.Wait()

			f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, "10.70.9.0/24")))
			synctest.Wait()

			cancel()
			synctest.Wait()

			assert.Len(t, backend.adds, 1, "pending queued route must be discarded on cancel")
			assert.Len(t, backend.dels, 1, "flushOnStop=true must flush already-installed route")
			pending, _ := f.batcher.state()
			assert.Equal(t, 0, pending)
		})
	})

	t.Run("retire discards queued entries", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			backend := &chunkGateBackend{}
			f := newFibVPP(backend)
			f.batcher = newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 64, intervalMs: 50}))

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go f.run(ctx, false)
			synctest.Wait()

			f.enqueueEvent(makeBatch(mainRoute(routeaction.Add, "10.71.1.0/24")))
			synctest.Wait()

			f.mu.Lock()
			f.retired = true
			f.mu.Unlock()

			// Advancing past the batch interval wakes the loop, which exits
			// and discards pending entries without touching the backend.
			time.Sleep(60 * time.Millisecond)
			synctest.Wait()

			assert.Equal(t, 0, backend.count(), "retired writer must discard pending entries")
			pending, _ := f.batcher.state()
			assert.Equal(t, 0, pending)
		})
	})
}
