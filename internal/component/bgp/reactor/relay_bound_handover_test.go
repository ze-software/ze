// Design: docs/architecture/forward-congestion-pool.md -- a live change outlives the call that forwards it
// Related: relay_bound_handover.go -- handOver, handOverKept, handOverCarrier
// Related: relay_bound_queue_test.go -- the order of live changes and a replay
// RFC: standards/rfc/short/rfc4271.md -- a changed route is advertised to the peers (Section 9.2)
package reactor

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// handoverHoldMarker is the message ID of the item that keeps a client's worker busy.
const handoverHoldMarker = 1

// handoverFixture is one client whose worker writes, and one source.
type handoverFixture struct {
	*boundRelayWireFixture
	pool     *fwdPool
	overflow *MixedBufMux
}

// newHandoverFixture gives f a pool whose worker writes what it is given. before runs
// ahead of each batch, and may be nil.
func newHandoverFixture(t *testing.T, f *boundRelayWireFixture, chanSize int, before func([]fwdItem)) *handoverFixture {
	t.Helper()
	pool := newFwdPool(func(key fwdKey, items []fwdItem) {
		if before != nil {
			before(items)
		}
		fwdBatchHandler(key, items)
	}, fwdPoolConfig{chanSize: chanSize, idleTimeout: time.Minute})
	overflow := newMixedBufMux()
	overflow.setByteBudget(1 << 20)
	pool.setOverflowMux(overflow)
	pool.registerOutgoingPool(fwdKeyForSettings(f.target.peer.settings), 4096)
	f.target.api.r.fwdPool.Stop()
	f.target.api.r.fwdPool = pool
	t.Cleanup(pool.Stop)
	return &handoverFixture{boundRelayWireFixture: f, pool: pool, overflow: overflow}
}

// change is a route of the source, 198.18.<third>.0/24, received as message id.
func (f *boundRelayWireFixture) change(nlri []byte, id uint64) rpc.StoredRoute {
	route := f.route
	route.NLRI = nlri
	route.MsgID = id
	return route
}

func (f *boundRelayWireFixture) raiseFence() { f.target.peer.initialUpdateOwed.Store(true) }

func (f *boundRelayWireFixture) lowerFence() {
	f.target.peer.initialUpdateOwed.Store(false)
	f.target.peer.wakeForwardOverflow()
}

// drain waits until the client's worker has written what was queued.
func (f *boundRelayWireFixture) drain(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, f.target.api.r.fwdPool.Barrier(ctx))
}

// wireRoutes reads what conn was sent, in order: "+" for an announced prefix and "-"
// for a withdrawn one.
func wireRoutes(t *testing.T, conn *recordingConn) []string {
	t.Helper()
	routes := []string{}
	for _, body := range updateBodies(t, conn.written()) {
		for _, prefix := range updatePrefixes(t, body, true) {
			routes = append(routes, "-"+prefix.String())
		}
		for _, prefix := range updatePrefixes(t, body, false) {
			routes = append(routes, "+"+prefix.String())
		}
	}
	return routes
}

func requireOverflowOwed(t *testing.T, peer *Peer, owed int64) {
	t.Helper()
	require.Eventually(t, func() bool {
		count := peer.fwdOverflowPending.Load()
		if count == nil {
			return false
		}
		return count.Load() == owed
	}, 5*time.Second, time.Millisecond, "the live change never reached the client's queue")
}

func handoverResult(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the forward did not return")
		return nil
	}
}

// TestLiveChangesOutliveTheirCallersBehindTheFence gives up both calls of a live
// announcement and a live withdrawal while the client is behind its replay fence.
//
// VALIDATES: the client reads both, in their order, after the replay.
// PREVENTS: a change dropped at the caller's deadline. It is above the cut of the
// replay, so no page carries it, and the client kept a withdrawn route or missed a
// new one for the life of its session.
func TestLiveChangesOutliveTheirCallersBehindTheFence(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	targets := boundWithdrawal(t, f) // The client has 198.18.7.0/24.
	f.raiseFence()
	work, giveUp := context.WithCancel(t.Context())
	defer giveUp()

	announced := runBoundForwardQueueRelay(work, f, f.change([]byte{0x18, 0xc6, 0x12, 0x08}, 20))
	requireOverflowOwed(t, f.target.peer, 1)
	withdrawn := make(chan error, 1)
	go func() {
		withdrawn <- f.target.api.ForwardUpdatesBound(work, []uint64{endedWithdrawalNewer}, targets, "",
			f.target.owner.Sender(), f.target.owner)
	}()
	requireOverflowOwed(t, f.target.peer, 2)
	giveUp()
	announceErr := handoverResult(t, announced)
	withdrawErr := handoverResult(t, withdrawn)

	page := f.change([]byte{0x18, 0xc6, 0x12, 0x09}, 18)
	page.InitialUpdate = true
	require.NoError(t, f.relay(t, page), "the replay passes the changes that wait")
	require.Equal(t, []string{"+198.18.7.0/24", "+198.18.9.0/24"}, wireRoutes(t, f.target.conn))

	f.lowerFence()
	f.drain(t)
	require.Equal(t, []string{"+198.18.7.0/24", "+198.18.9.0/24", "+198.18.8.0/24", "-198.18.7.0/24"},
		wireRoutes(t, f.target.conn))
	require.NoError(t, announceErr)
	require.NoError(t, withdrawErr)
}

// TestFencedClientHoldsNoOtherClient forwards two UPDATEs of one source to two
// clients, the first of which is behind its replay fence.
//
// VALIDATES: each forward returns while the fence is up, with the other client's
// write done, and the fenced client reads both UPDATEs afterwards.
// PREVENTS: one client's replay delaying every change of a source to all clients.
func TestFencedClientHoldsNoOtherClient(t *testing.T) {
	f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 8, nil)
	other, otherConn := boundRelaySecondTarget(t, f.boundRelayWireFixture, "192.0.2.188", 4179)
	f.raiseFence()
	work, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	want := []string{}
	for i, nlri := range [][]byte{{0x18, 0xc6, 0x12, 0x07}, {0x18, 0xc6, 0x12, 0x08}} {
		f.route = f.change(nlri, uint64(20+i))
		id, targets := f.cachedForward(t, f.target.peer, other)
		require.NoError(t, f.target.api.ForwardUpdatesBound(work, []uint64{id}, targets, "", f.target.owner.Sender(), f.target.owner))
		want = append(want, []string{"+198.18.7.0/24", "+198.18.8.0/24"}[i])
		require.Equal(t, want, wireRoutes(t, otherConn), "the return follows the write to the other client")
	}
	require.True(t, f.target.peer.forwardOrderHold(false))
	require.Empty(t, f.target.conn.written())
	f.lowerFence()
	f.drain(t)
	require.Equal(t, want, wireRoutes(t, f.target.conn))
}

// TestParkedChangesOfAnEndedSource ends the session of the source while an
// announcement and a withdrawal wait for a client.
//
// VALIDATES: the client is sent the withdrawal and not the announcement.
// PREVENTS: a route of an ended session sent after the purge of that session, and a
// withdrawal lost with it: a forwarder does not name a withdrawn route again.
func TestParkedChangesOfAnEndedSource(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	targets := boundWithdrawal(t, f) // The client has 198.18.7.0/24.
	f.raiseFence()
	require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(t.Context(), f, f.change([]byte{0x18, 0xc6, 0x12, 0x08}, 20))))
	work, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, f.target.api.ForwardUpdatesBound(work, []uint64{endedWithdrawalNewer}, targets, "",
		f.target.owner.Sender(), f.target.owner))
	f.source.state.Store(int32(PeerStateStopped))
	f.lowerFence()
	f.drain(t)
	require.Equal(t, []string{"+198.18.7.0/24", "-198.18.7.0/24"}, wireRoutes(t, f.target.conn))
}

// TestParkedChangeDiesWithTheClientSession replaces the client's session while a live
// change waits for the old one.
//
// VALIDATES: the new session is sent nothing of it, and the change gives up its hold
// on the cached UPDATE.
// PREVENTS: a change of an old session sent ahead of the replay of the new one.
func TestParkedChangeDiesWithTheClientSession(t *testing.T) {
	f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 8, nil)
	client := f.target.peer
	original := client.currentSession()
	f.raiseFence()
	require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(t.Context(), f.boundRelayWireFixture, f.change([]byte{0x18, 0xc6, 0x12, 0x08}, 20))))
	require.Equal(t, 1, f.target.api.r.recentUpdates.Len())

	replacement, conn := newGroupUpdatesPeer(t, client.settings.Address.String(), "absent")
	successor := replacement.session
	successor.initialReplay.Store(original.initialReplay.Load() + 1)
	successor.sendCtxID = original.sendCtxID
	successor.egressFinalAccepts = original.egressFinalAccepts
	client.mu.Lock()
	client.session = successor
	client.mu.Unlock()
	client.establishedSession.Store(successor)
	client.refreshForwardFacts()

	f.lowerFence()
	f.drain(t)
	require.Empty(t, conn.written(), "the new session is sent nothing of the old one")
	require.Empty(t, f.target.conn.written())
	require.Zero(t, f.target.api.r.recentUpdates.Len())
}

// TestRetainedSourceBehindTheFence relays validation changes of a source whose
// session ended and whose routes the calling process retains.
//
// VALIDATES: the withdrawal of a route goes to the client's queue at once and is
// written when the fence falls. An announcement, which only the source lease of the
// caller allows, waits with the call and ends with it.
// PREVENTS: a settlement that waits for a withdrawal, and an announcement of an ended
// source queued where the purge of its routes does not see it.
func TestRetainedSourceBehindTheFence(t *testing.T) {
	order := newRelayOrderFixture(t, true)
	f := newHandoverFixture(t, order.boundRelayWireFixture, 8, nil)
	bounded, end := context.WithTimeout(t.Context(), time.Minute)
	defer end()
	require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(bounded, f.boundRelayWireFixture, f.route)))
	lease, err := sourceReceipts.acquire(f.route.SourceReceipt, f.target.owner)
	require.NoError(t, err)
	require.NoError(t, lease.retain())
	t.Cleanup(func() {
		require.NoError(t, sourceReceipts.releaseOwned(context.Background(), f.route.SourceReceipt, f.target.owner))
	})
	f.session.closeSourceReceipt()
	next := sourceSessionFixture(t, f.source)
	next.setRecvCtxID(f.session.recvCtxID)
	require.NoError(t, next.captureSourceReceipt(f.source, &sourceReceipts))
	t.Cleanup(next.closeSourceReceipt)
	f.raiseFence()

	work, giveUp := context.WithCancel(bounded)
	defer giveUp()
	valid := f.change([]byte{0x18, 0xc6, 0x12, 0x08}, 20)
	valid.ValidationChange = true
	announced := runBoundForwardQueueRelay(work, f.boundRelayWireFixture, valid)
	requireOverflowOwed(t, f.target.peer, 1)
	select {
	case err := <-announced:
		t.Fatalf("the announcement of an ended source left the call that may write it: %v", err)
	default:
	}
	giveUp()
	require.ErrorIs(t, handoverResult(t, announced), context.Canceled)

	order.eligible.Store(false)
	invalid := f.route
	invalid.ValidationChange = true
	require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(bounded, f.boundRelayWireFixture, invalid)))
	require.Equal(t, []string{"+198.18.7.0/24"}, wireRoutes(t, f.target.conn))
	f.lowerFence()
	f.drain(t)
	require.Equal(t, []string{"+198.18.7.0/24", "-198.18.7.0/24"}, wireRoutes(t, f.target.conn))
}

// TestParkedChangeGivesBackWhatItHolds follows the memory of a change that waits.
//
// VALIDATES: while it waits, the change holds the cached UPDATE, its rebuilt body and
// an overflow buffer after the call returned. Each is given back once, whether the
// change is written, refused for its source, or dropped by a stopped pool.
// PREVENTS: a leak for each change behind a fence, and a buffer that the call returned
// while the change still reads it.
func TestParkedChangeGivesBackWhatItHolds(t *testing.T) {
	ends := map[string]func(*testing.T, *handoverFixture){
		"written": func(t *testing.T, f *handoverFixture) {
			f.lowerFence()
			f.drain(t)
			require.Equal(t, []string{"+198.18.8.0/24"}, wireRoutes(t, f.target.conn))
		},
		"source ended": func(t *testing.T, f *handoverFixture) {
			f.source.state.Store(int32(PeerStateStopped))
			f.lowerFence()
			f.drain(t)
			require.Empty(t, f.target.conn.written())
		},
		"pool stopped": func(_ *testing.T, f *handoverFixture) { f.pool.Stop() },
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 8, nil)
			outgoing := f.pool.outgoingPool(fwdKeyForSettings(f.target.peer.settings))
			f.raiseFence()
			require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(t.Context(), f.boundRelayWireFixture, f.change([]byte{0x18, 0xc6, 0x12, 0x08}, 20))))
			_, used := f.overflow.Stats()
			require.Positive(t, used, "the change waits in an overflow buffer")
			require.Equal(t, peerPoolSize-1, outgoing.available(), "the rebuilt body is still lent")
			require.Equal(t, 1, f.target.api.r.recentUpdates.Len(), "the cached UPDATE is still held")
			end(t, f)
			_, used = f.overflow.Stats()
			require.Zero(t, used)
			require.Equal(t, peerPoolSize, outgoing.available())
			require.Zero(t, f.target.api.r.recentUpdates.Len())
		})
	}
}

// TestAdmittedChangeOutlivesItsCaller admits a live change to the client's worker,
// which is busy, and then raises the fence, or gives up the call, or both.
//
// VALIDATES: the call returns without waiting for the fence, and the client reads the
// change ahead of the next one.
// PREVENTS: a change that was admitted in time and is dropped because the client was
// slow, or fell behind a hold, for longer than its caller waits.
func TestAdmittedChangeOutlivesItsCaller(t *testing.T) {
	for _, tc := range []struct {
		name           string
		overflow       bool
		fence, givesUp bool
	}{
		{name: "fence, on the channel", fence: true},
		{name: "fence, in the overflow", overflow: true, fence: true},
		{name: "deadline, on the channel", givesUp: true},
		{name: "deadline, in the overflow", overflow: true, givesUp: true},
		{name: "fence and deadline, on the channel", fence: true, givesUp: true},
		{name: "fence and deadline, in the overflow", overflow: true, fence: true, givesUp: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			client := f.target.peer
			key := fwdKeyForSettings(client.settings)
			require.True(t, f.pool.TryDispatch(key, &fwdItem{sourceMessageID: handoverHoldMarker}))
			<-busy
			if tc.overflow {
				require.True(t, f.pool.dispatchOverflow(key, &fwdItem{}))
			}

			work, giveUp := context.WithCancel(t.Context())
			defer giveUp()
			first := runBoundForwardQueueRelay(work, f.boundRelayWireFixture, f.change([]byte{0x18, 0xc6, 0x12, 0x07}, 20))
			if tc.overflow {
				requireOverflowOwed(t, client, 2)
			} else {
				require.Eventually(t, func() bool { return client.fwdChannelPending.Load() == 1 },
					5*time.Second, time.Millisecond, "the change was not admitted to the channel")
			}
			if tc.fence {
				f.raiseFence()
			}
			next := runBoundForwardQueueRelay(t.Context(), f.boundRelayWireFixture, f.change([]byte{0x18, 0xc6, 0x12, 0x08}, 21))
			switch {
			case tc.overflow:
				requireOverflowOwed(t, client, 3)
			case tc.fence:
				requireOverflowOwed(t, client, 1)
			default:
				require.Eventually(t, func() bool { return client.fwdChannelPending.Load() == 2 },
					5*time.Second, time.Millisecond, "the next change was not admitted to the channel")
			}
			if tc.givesUp {
				giveUp()
			}
			release()
			require.NoError(t, handoverResult(t, first))
			require.NoError(t, handoverResult(t, next))
			if tc.fence {
				require.Empty(t, f.target.conn.written(), "both wait behind the fence")
				f.lowerFence()
			}
			f.drain(t)
			require.Equal(t, []string{"+198.18.7.0/24", "+198.18.8.0/24"}, wireRoutes(t, f.target.conn))
		})
	}
}

// TestFullChannelLosesNoLiveChange relays a live change to a client whose worker is
// busy and whose channel is full.
//
// VALIDATES: the call returns at once, and the client reads the change once its worker
// goes on.
// PREVENTS: a change refused because a client is slow, with an error that no forwarder
// answers with a second attempt.
func TestFullChannelLosesNoLiveChange(t *testing.T) {
	busy, free := make(chan struct{}), make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(free) }) }
	f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 1, func(items []fwdItem) {
		if items[0].sourceMessageID == handoverHoldMarker {
			close(busy)
			<-free
		}
	})
	t.Cleanup(release)
	key := fwdKeyForSettings(f.target.peer.settings)
	require.True(t, f.pool.TryDispatch(key, &fwdItem{sourceMessageID: handoverHoldMarker}))
	<-busy
	require.True(t, f.pool.TryDispatch(key, &fwdItem{}), "this item fills the channel")

	require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(t.Context(), f.boundRelayWireFixture, f.change([]byte{0x18, 0xc6, 0x12, 0x07}, 20))))
	require.Empty(t, f.target.conn.written())
	release()
	f.drain(t)
	require.Equal(t, []string{"+198.18.7.0/24"}, wireRoutes(t, f.target.conn))
}
