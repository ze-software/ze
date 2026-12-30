// Design: docs/architecture/bgp/structural-forwarding.md -- receive validation and cache changes
// Related: forward_validation.go -- forwardUpdateCore, which takes the queue positions
// Related: relay_bound.go -- boundForwardStage.admit, boundForwardStage.join
package reactor

import (
	"bufio"
	"context"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// admissionHookContext runs hook each time a caller asks for its Done channel.
// boundForwardStage.flushContext asks for it on the relaying goroutine, after the
// route is judged and just before its carriers are queued.
type admissionHookContext struct {
	context.Context
	hook func()
}

func (c *admissionHookContext) Done() <-chan struct{} {
	c.hook()
	return c.Context.Done()
}

// relayOrderFixture is one client, one source and a receive gate whose verdict
// the test sets.
type relayOrderFixture struct {
	*boundRelayWireFixture
	eligible atomic.Bool
	asked    atomic.Bool
}

func newRelayOrderFixture(t *testing.T, eligible bool) *relayOrderFixture {
	t.Helper()
	f := &relayOrderFixture{boundRelayWireFixture: newBoundRelayWireFixture(t, false)}
	f.eligible.Store(eligible)
	ribevents.RegisterValidationLookup(func(ribevents.ValidationRoute, uint64) bool {
		f.asked.Store(true)
		return f.eligible.Load()
	}, nil, func(ribevents.ValidationRoute, uint64) (bool, error) { return true, nil })
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	return f
}

// changeVerdictBeforeAdmission returns the context of a forward and the result
// of the ValidationChange relay that meets it. Once the gate has judged the
// forward, and before the forward has a place in the client's queue, the verdict
// flips and the relay of that change starts.
//
// No timing decides the outcome. When the dispatch lock is free at that point,
// the relay runs to its end there, which is the overtaking the lock must prevent.
// When the forward still holds it, the relay waits for it on its own goroutine.
func (f *relayOrderFixture) changeVerdictBeforeAdmission(ctx context.Context) (context.Context, <-chan error) {
	f.asked.Store(false)
	changed := make(chan error, 1)
	var fired atomic.Bool
	relay := func() {
		route := f.route
		route.ValidationChange = true
		changed <- f.target.api.RelayStoredRouteBound(ctx, f.target.peer.settings.Address, []rpc.StoredRoute{route}, f.sender, f.target.owner)
	}
	hook := func() {
		if !f.asked.Load() {
			return
		}
		if !fired.CompareAndSwap(false, true) {
			return
		}
		f.eligible.Store(!f.eligible.Load())
		dispatch := &f.target.api.r.aigp.dispatch
		if dispatch.TryLock() {
			dispatch.Unlock()
			relay()
			return
		}
		go relay()
	}
	return &admissionHookContext{Context: ctx, hook: hook}, changed
}

func requireRelayResult(ctx context.Context, t *testing.T, result <-chan error) {
	t.Helper()
	select {
	case err := <-result:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("the relay did not finish")
	}
}

// cachedForward publishes the fixture's route as a cached UPDATE, and answers
// its ID and the bound target of each peer.
func (f *boundRelayWireFixture) cachedForward(t *testing.T, peers ...*Peer) (uint64, []rpc.ForwardTarget) {
	t.Helper()
	source, err := f.target.api.originalRelayFacts(f.source.settings.Address, &f.route, f.sender)
	require.NoError(t, err)
	var spans []relayAttrSpan
	_, id, _, err := f.target.api.buildRelayUpdate([]rpc.StoredRoute{f.route}, &source, &spans)
	require.NoError(t, err)
	t.Cleanup(func() { f.target.api.r.recentUpdates.Release(id) })
	targets := make([]rpc.ForwardTarget, 0, len(peers))
	for _, peer := range peers {
		targets = append(targets, rpc.ForwardTarget{Destination: peer.settings.PeerKey().String(),
			DestinationOwner: peer.sourceOwner, DestinationSession: peer.currentSession().initialReplay.Load()})
	}
	return id, targets
}

// TestBoundWithdrawalFollowsPageJudgedBefore flips the verdict of a route from
// eligible to ineligible while a replay page that carries it is between its
// verdict and the client's queue.
//
// VALIDATES: a bound relay takes its place in the client's queue under the lock
// it was judged under, so the withdrawal of a later verdict is written after the
// announcement, and the client ends without the route.
// PREVENTS: the withdrawal queued first, which finds no route to withdraw, and
// the page written after it: the client then kept an ineligible route until the
// route changed again or the session ended.
func TestBoundWithdrawalFollowsPageJudgedBefore(t *testing.T) {
	f := newRelayOrderFixture(t, true)
	work, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	page, changed := f.changeVerdictBeforeAdmission(work)

	route := f.route
	route.InitialUpdate = true
	require.NoError(t, f.target.api.RelayStoredRouteBound(page, f.target.peer.settings.Address, []rpc.StoredRoute{route}, f.sender, f.target.owner))
	requireRelayResult(work, t, changed)

	prefix := []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}
	bodies := updateBodies(t, f.target.conn.written())
	require.Len(t, bodies, 2, "the page, then the withdrawal of the later verdict")
	require.Equal(t, prefix, updatePrefixes(t, bodies[0], false))
	require.Equal(t, prefix, updatePrefixes(t, bodies[1], true))
	require.Empty(t, f.target.peer.adjOut.routes, "the client must not keep an ineligible route")
}

// TestBoundAnnouncementFollowsLiveForwardJudgedBefore is the opposite order on
// the live rail: the route is pending when its UPDATE is judged, and turns
// eligible before that forward is queued.
//
// VALIDATES: a bound live forward takes its place under the same lock, so the
// withdrawal that stands for the pending route goes ahead of the announcement of
// the later verdict, and the client keeps the route.
// PREVENTS: that withdrawal written after the announcement, which took a valid
// route from the client.
func TestBoundAnnouncementFollowsLiveForwardJudgedBefore(t *testing.T) {
	f := newRelayOrderFixture(t, false)
	work, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	id, targets := f.cachedForward(t, f.target.peer)
	live, changed := f.changeVerdictBeforeAdmission(work)

	require.NoError(t, f.target.api.ForwardUpdatesBound(live, []uint64{id}, targets, "", f.target.owner.Sender(), f.target.owner))
	requireRelayResult(work, t, changed)

	bodies := updateBodies(t, f.target.conn.written())
	require.Len(t, bodies, 1, "the client held no route when the pending verdict was written")
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}, updatePrefixes(t, bodies[0], false))
	require.Len(t, f.target.peer.adjOut.routes, 1, "the client must keep the eligible route")
}

// stallClient replaces peer's socket with one that takes no byte until letGo.
func stallClient(t *testing.T, peer *Peer) *stalledConn {
	t.Helper()
	conn := &stalledConn{entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(conn.letGo)
	peer.session.conn = conn
	peer.session.bufWriter = bufio.NewWriterSize(conn, message.MaxMsgLen)
	return conn
}

// requireDispatchFree waits until the dispatch lock can be taken.
func requireDispatchFree(t *testing.T, r *Reactor) {
	t.Helper()
	require.Eventually(t, func() bool {
		if !r.aigp.dispatch.TryLock() {
			return false
		}
		r.aigp.dispatch.Unlock()
		return true
	}, 5*time.Second, time.Millisecond, "a client that does not read must not hold the forwards of every source")
}

// TestBoundForwardWaitsForSlowClientWithoutTheDispatchLock relays a route to a
// client that does not read.
//
// VALIDATES: the relay waits for the client's write after it released the
// dispatch lock, and it does wait.
// PREVENTS: the join moved under the lock together with the queueing, where one
// slow client stops the forwards, elections and metric replays of all sources.
func TestBoundForwardWaitsForSlowClientWithoutTheDispatchLock(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	conn := stallClient(t, f.target.peer)
	work, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	result := runBoundForwardQueueRelay(work, f, f.route)
	select {
	case <-conn.entered:
	case <-work.Done():
		t.Fatal("the client's write never started")
	}
	requireDispatchFree(t, f.target.api.r)
	select {
	case err := <-result:
		t.Fatalf("the relay returned before the client's write ended: %v", err)
	default:
	}
	conn.letGo()
	requireRelayResult(work, t, result)
	require.Len(t, updateBodies(t, conn.written()), 1)
}

// TestBoundAdmissionPanicReleasesTheLockAndJoins panics while the second client
// of a forward is queued, after the first client's write was admitted.
//
// VALIDATES: a panic during admission releases the dispatch lock, and still
// waits for the write already admitted before it reaches the caller.
// PREVENTS: a stage returned to its pool while a worker writes from it, and a
// dispatch lock no later forward can take.
func TestBoundAdmissionPanicReleasesTheLockAndJoins(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	r := f.target.api.r
	firstPeer, _ := boundRelaySecondTarget(t, f, "192.0.2.188", 4179)
	secondPeer := f.target.peer

	// The second client's worker is held with a full channel, so queueing to it
	// reports congestion, and that report panics.
	r.fwdPool.Stop()
	held, release := make(chan struct{}), make(chan struct{})
	const holdMarker = 1
	pool := newFwdPool(func(_ fwdKey, items []fwdItem) {
		for i := range items {
			if items[i].sourceMessageID == holdMarker {
				close(held)
				<-release
			}
		}
	}, fwdPoolConfig{chanSize: 1, idleTimeout: time.Minute})
	pool.onCongested = func(netip.AddrPort) { panic("injected admission panic") }
	r.fwdPool = pool
	t.Cleanup(pool.Stop)
	t.Cleanup(func() { close(release) })
	conn := stallClient(t, firstPeer)
	secondKey := fwdKeyForSettings(secondPeer.settings)
	require.True(t, pool.TryDispatch(secondKey, &fwdItem{sourceMessageID: holdMarker}))
	select {
	case <-held:
	case <-time.After(5 * time.Second):
		t.Fatal("the second client's worker never reached its hold")
	}
	require.True(t, pool.TryDispatch(secondKey, &fwdItem{}), "this item fills the channel")

	work, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	id, targets := f.cachedForward(t, firstPeer, secondPeer)
	recovered := make(chan any, 1)
	var returned atomic.Bool
	go func() {
		defer func() {
			cause := recover()
			returned.Store(true)
			recovered <- cause
		}()
		_ = f.target.api.ForwardUpdatesBound(work, []uint64{id}, targets, "", f.target.owner.Sender(), f.target.owner)
	}()
	select {
	case <-conn.entered:
	case <-work.Done():
		t.Fatal("the first client's write never started")
	}
	requireDispatchFree(t, r)
	require.Never(t, returned.Load, 100*time.Millisecond, 5*time.Millisecond, "the panic left an admitted write behind")
	conn.letGo()
	select {
	case cause := <-recovered:
		require.Equal(t, "injected admission panic", cause)
	case <-work.Done():
		t.Fatal("the forward did not end after the admitted write")
	}
	require.Len(t, updateBodies(t, conn.written()), 1, "the admitted write reached its client whole")
}
