// Design: docs/architecture/bgp/structural-forwarding.md -- a policy change joins the forward worker of its own peer
// Related: policy_reload.go -- reconcileExportFinalKinds
// Related: forward_pool_barrier.go -- settlePeerForKey
// Related: instance.go -- fwdKey, one forward worker per peer of one instance
// Related: vrf_relay_test.go -- TestForwardWorkerBelongsToOneInstance

package reactor

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	routepolicy "github.com/ze-software/ze/internal/component/policy"
)

// VALIDATES: when the export final of a VRF peer becomes reject, the step waits
// for that peer's own forward worker, and finishes once the worker is released.
// PREVENTS: the step joining the idle worker of the default peer at the same
// address, so a route the VRF worker accepted before the change is written
// after the withdrawals.
// Break: settlePeerForKey(ctx, fwdKey{peerAddr: p.Settings().PeerKey()}) in
// reconcileExportFinalKinds.
func TestFinalRejectJoinsTheWriterOfItsInstance(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	twinRan := make(chan struct{})
	var written atomic.Bool
	// The gate stands where the write would start, outside session.writeMu. The
	// step joins writeMu too, and a worker that held it would hide the break.
	r, _, red, _, _ := newSyncOrderRailWith(t, func(key fwdKey, items []fwdItem) {
		for i := range items {
			if items[i].peer == nil {
				continue // The barrier's own item.
			}
			if key.instance != vrfRelayRed {
				close(twinRan)
				continue
			}
			close(entered)
			<-release
			written.Store(true)
		}
	})
	t.Cleanup(unblock) // Runs before the fixture stops the pool.

	twin := makeRSPeer(t, red.Settings().Address.String(), 65078, red.sendCtx.Load(), red.sendCtxID)
	moveToRenewInstance(t, r, red)
	r.mu.Lock()
	twin.reactor = r
	r.peers[twin.Settings().PeerKey()] = twin
	r.mu.Unlock()
	require.Equal(t, red.Settings().PeerKey(), twin.Settings().PeerKey(), "the fixture needs one address twice")

	require.True(t, r.fwdPool.Dispatch(twin.fwdKey(), &fwdItem{peer: twin}))
	<-twinRan
	redKey := red.fwdKey()
	require.True(t, r.fwdPool.Dispatch(redKey, &fwdItem{peer: red}))
	<-entered

	red.mu.Lock()
	red.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
	red.mu.Unlock()
	red.refreshForwardFacts()
	reconciled := make(chan error, 1)
	go func() { reconciled <- red.reconcileExportFinal() }()

	// The red worker is inside its batch, so the only item its channel can hold
	// is the one the step waits for.
	lowEventually(t, func() bool {
		if len(reconciled) != 0 {
			return true
		}
		r.fwdPool.mu.RLock()
		defer r.fwdPool.mu.RUnlock()
		worker := r.fwdPool.workers[redKey]
		return worker != nil && len(worker.ch) != 0
	}, "the step to finish or to wait for the red worker")
	require.Empty(t, reconciled, "the step finished while the red worker was still writing")

	unblock()
	select {
	case err := <-reconciled:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the step did not finish after the red worker was released")
	}
	require.True(t, written.Load(), "the step finished before the red worker's write")
}
