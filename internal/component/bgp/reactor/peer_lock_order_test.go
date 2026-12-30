// Design: docs/architecture/bgp/structural-forwarding.md -- original mapping ownership.
// Related: forward_path_origin.go -- the origin of a Path Identifier.
// Related: origin_runtime.go -- the withdrawal of an originated route.
// Related: origin_receipt.go -- the intake of an originated route.
package reactor

import (
	"bytes"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
)

// peerLockDeadline is how long a test of this file waits for a goroutine that a
// lock can stop for ever.
const peerLockDeadline = 20 * time.Second

// stackShows reports whether a goroutine that runs fn is, by its stack, in callee.
func stackShows(fn, callee string) bool {
	stacks := make([]byte, 8<<20)
	stacks = stacks[:runtime.Stack(stacks, true)]
	for stack := range bytes.SplitSeq(stacks, []byte("\n\n")) {
		if bytes.Contains(stack, []byte("reactor."+fn+"(")) && bytes.Contains(stack, []byte(")."+callee+"(")) {
			return true
		}
	}
	return false
}

// TestPathOriginLeavesTheReceiptStoreFree
// VALIDATES: a forward that waits for the lock of its source peer does not hold the
// receipt store meanwhile, so the lock order is the peer, then the store.
// PREVENTS: the stop of the whole engine after a neighbor flap: a plugin that acquired
// a source lease held the peer and waited for the store, the forward held the store and
// waited for the peer behind the initial sync, and no session of Ze moved again.
func TestPathOriginLeavesTheReceiptStoreFree(t *testing.T) {
	peer := newFwdPathIDFixturePeer(143)
	wire := wireu.NewWireUpdate(fwdShapeBody(nil, nil, nil), bgpctx.ContextID(73))
	wire.SetSourceID(peer.SourceID())
	update := fwdPathIDFixtureReceived(t, peer, wire)

	answered := make(chan error, 1)
	peer.mu.Lock()
	go func() {
		_, err := newFwdPathOrigin(update)
		answered <- err
	}()
	arrived := false
	for limit := time.Now().Add(peerLockDeadline); !arrived && time.Now().Before(limit); {
		arrived = stackShows("newFwdPathOrigin", "networkInstance")
	}
	free := sourceReceipts.mu.TryLock()
	if free {
		sourceReceipts.mu.Unlock()
	}
	peer.mu.Unlock()
	require.NoError(t, <-answered)
	require.True(t, arrived, "the forward never waited for its source peer")
	require.True(t, free, "the forward held the receipt store while it waited for its source peer")
}

// TestOriginGrantTakesThePeerLockOnce
// VALIDATES: the intake and the withdrawal of an originated route end while another
// goroutine keeps publishing on the same peer.
// PREVENTS: a second read lock of the peer inside the first. A writer that arrives
// between the two waits for the first, and the second waits for the writer.
func TestOriginGrantTakesThePeerLockOnce(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	producer, err := newProcessOriginProducer(f.owner)
	require.NoError(t, err)
	f.producer = producer
	value, err := newOriginBuildValue(selectedOriginBuildInput())
	require.NoError(t, err)

	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				f.peer.mu.Lock()
				runtime.Gosched()
				f.peer.mu.Unlock()
			}
		}
	}()
	ended := make(chan error, 1)
	go func() {
		for range 5000 {
			if _, err := f.store.issue(t.Context(), producer, f.source, value, f.peer, f.owner); err != nil {
				ended <- err
				return
			}
			if _, err := f.store.originWithdrawal(t.Context(), producer, f.source, value.originIdentity, f.peer, f.owner); err != nil {
				ended <- err
				return
			}
		}
		ended <- nil
	}()
	select {
	case err := <-ended:
		close(stop)
		<-stopped
		require.NoError(t, err)
	case <-time.After(peerLockDeadline):
		t.Fatal("the origin grant waits for a writer that waits for the origin grant")
	}
}
