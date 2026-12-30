// Design: docs/architecture/forward-congestion-pool.md -- a live change outlives the call that forwards it
// Related: relay_bound_handover.go -- takeItem, under test
// Related: forward_pool.go -- takeOverflowReleased and livePrefix, under test
package reactor

import (
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestParkedChangeReadsNoQueue moves a change out of its stage.
//
// VALIDATES: the change has no supersede key, so the client's queue takes it without a
// search for an older change with the same body.
// PREVENTS: a search through the whole queue for each change that waits behind a replay
// fence, under the lock that every forward needs.
func TestParkedChangeReadsNoQueue(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	id, _ := f.cachedForward(t, f.target.peer)
	stage := &boundForwardStage{updates: f.target.api.r.recentUpdates, updateID: id}
	item := fwdItem{peer: f.target.peer, bound: stage, supersedeKey: 7}
	taken, moved := stage.takeItem(&item)
	require.True(t, moved)
	defer taken.done()
	require.Zero(t, taken.supersedeKey)
}

// TestDrainPassesOverWhatTheFenceKeeps drains the queue of a client behind its replay
// fence twice. Between the two, one of the changes that wait is swapped for a sentinel
// that a drain releases as soon as it looks at it.
//
// VALIDATES: the second drain does not look at the changes that the first one kept. It
// releases the item of the initial update that came after them. Once the fence is down,
// everything leaves in its order.
// PREVENTS: a drain that reads the whole queue for each change that arrives.
func TestDrainPassesOverWhatTheFenceKeeps(t *testing.T) {
	client := &Peer{}
	client.state.Store(int32(PeerStateEstablished))
	client.initialUpdateOwed.Store(true)
	live := func(id uint64) fwdItem { return fwdItem{peer: client, sourceMessageID: id} }
	w := &fwdWorker{overflowPending: new(atomic.Int64), overflow: []fwdItem{live(1), live(2), live(3)}}
	require.Empty(t, takeOverflowReleased(w))
	w.handOverKept()

	kept := w.overflow[1]
	w.overflow[1] = fwdItem{passesHeld: true}
	w.overflow = append(w.overflow, live(4), fwdItem{peer: client, sourceMessageID: 5, initialUpdate: true})
	released := takeOverflowReleased(w)
	require.Len(t, released, 1)
	require.Equal(t, uint64(5), released[0].sourceMessageID)
	require.Len(t, w.overflow, 4)

	w.overflow[1] = kept
	client.initialUpdateOwed.Store(false)
	var order []uint64
	for _, item := range takeOverflowReleased(w) {
		order = append(order, item.sourceMessageID)
	}
	require.Equal(t, []uint64{1, 2, 3, 4}, order)
	require.Empty(t, w.overflow)
	require.Zero(t, w.livePrefix)
}

// BenchmarkParkBehindFence parks live changes of one client behind its replay fence.
// ns/change has to stay level as the queue grows.
func BenchmarkParkBehindFence(b *testing.B) {
	for _, parked := range []int{1_000, 10_000, 100_000} {
		b.Run(strconv.Itoa(parked), func(b *testing.B) {
			client := &Peer{}
			client.state.Store(int32(PeerStateEstablished))
			client.initialUpdateOwed.Store(true)
			key := fwdKey{peerAddr: netip.MustParseAddrPort("192.0.2.1:179")}
			body := []byte{0, 0, 0, 0}
			for b.Loop() {
				pool := newFwdPool(func(fwdKey, []fwdItem) {}, fwdPoolConfig{chanSize: 64, idleTimeout: time.Minute})
				for range parked {
					if !pool.dispatchOverflow(key, &fwdItem{peer: client, rawBodies: [][]byte{body}}) {
						b.Fatal("the pool refused a change")
					}
				}
				pool.Stop()
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*parked), "ns/change")
		})
	}
}
