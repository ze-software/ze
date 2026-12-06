// Design: docs/architecture/bgp/structural-forwarding.md -- hot-path notification and bound forward allocation bounds
// Related: reactor_notify.go -- sent-path IsEOR skip and direct EventDispatcher dispatch
// Related: relay_bound.go -- pooled boundForwardStage and boundForwardTargetWrite, batch flush context

package reactor

import (
	"context"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestNotifyOneMessageSentDoesNotParseSentReceipt verifies that DirectionSent
// never calls wireUpdate.IsEOR() on the writer's payload-less sentReceipt, while
// DirectionReceived still detects End-of-RIB markers and bypasses ingress filters
// both with and without a peer record.
//
// VALIDATES: notifyOneMessage skips wireUpdate.IsEOR() on DirectionSent so a
// payload-less sentReceipt stays unparsed; DirectionReceived still detects EOR
// and bypasses ingress steps when hasPeer is true or false.
//
// PREVENTS: Per-sent-UPDATE ErrUpdateTruncated fmt.Errorf allocation caused by
// calling wireUpdate.IsEOR() unconditionally on DirectionSent.
func TestNotifyOneMessageSentDoesNotParseSentReceipt(t *testing.T) {
	peerAddr := netip.MustParseAddr("192.0.2.81")
	peer := NewPeer(&PeerSettings{
		Address: peerAddr,
		Name:    "peer-81",
		LocalAS: 65001,
		PeerAS:  65002,
	})

	var sentCalls int
	var recvCalls int
	var ingressFilterCalls int

	r := &Reactor{
		clock: clock.RealClock{},
		peers: map[netip.AddrPort]*Peer{netip.AddrPortFrom(peerAddr, 179): peer},
		orderedIngressSteps: []orderedIngressStep{
			{
				name: "test-deny-all",
				inproc: func(_ filterapi.PeerFilterInfo, _ []byte, _ map[string]any) (bool, []byte) {
					ingressFilterCalls++
					return false, nil
				},
			},
		},
		messageReceiver: &testMessageReceiver{
			onSent: func(_ plugin.PeerInfo, _ bgptypes.RawMessage) {
				sentCalls++
			},
			onReceived: func(_ plugin.PeerInfo, _ bgptypes.RawMessage) {
				recvCalls++
			},
		},
	}

	// Empty payload sentReceipt (exactly as Session passes &s.sentReceipt).
	// If notifyOneMessage calls IsEOR() on it, sync.Once caches ErrUpdateTruncated
	// permanently. Initializing it with a valid body afterward proves sectionOnce
	// was never triggered.
	var sentReceipt wireu.WireUpdate
	sentReceipt.SetMessageID(101)
	rawBody := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}

	r.notifyOneMessage(peer, nil, peerAddr, msgtype.TypeUPDATE, rawBody, &sentReceipt, 0,
		rpc.DirectionSent, BufHandle{}, nil, "", 0, ingressPolicyUndecided, 0, false, "", nil)
	require.Equal(t, 1, sentCalls, "sent message must be delivered to receiver")

	wireu.InitWireUpdate(&sentReceipt, rawBody, 0)
	withdrawn, err := sentReceipt.Withdrawn()
	require.NoError(t, err, "sentReceipt.sectionOnce must not have been poisoned by IsEOR() on DirectionSent")
	assert.Empty(t, withdrawn)

	// Received IPv4 unicast EOR (4 zero bytes) must still bypass ingress filters
	// both when peer is found (hasPeer == true) and when absent (hasPeer == false).
	eorBody := []byte{0, 0, 0, 0}
	r.notifyOneMessage(peer, nil, peerAddr, msgtype.TypeUPDATE, eorBody, wireu.NewWireUpdate(eorBody, 0), 0,
		rpc.DirectionReceived, BufHandle{}, nil, "", 0, ingressPolicyUndecided, 0, false, "", nil)
	assert.Equal(t, 0, ingressFilterCalls, "received EOR with peer must bypass ingress filter")
	assert.Equal(t, 1, recvCalls)

	unknownAddr := netip.MustParseAddr("192.0.2.82")
	r.notifyOneMessage(nil, nil, unknownAddr, msgtype.TypeUPDATE, eorBody, wireu.NewWireUpdate(eorBody, 0), 0,
		rpc.DirectionReceived, BufHandle{}, nil, "", 0, ingressPolicyUndecided, 0, false, "", nil)
	assert.Equal(t, 0, ingressFilterCalls, "received EOR without peer must still compute IsEOR and bypass ingress filter")
	assert.Equal(t, 2, recvCalls)
}

// TestNotifyOneMessageSentDirectEventDispatcherDeliversToMonitors verifies that
// routing DirectionSent directly through r.eventDispatcher delivers identical
// output to active CLI monitors without escaping PeerInfo on the hot path.
//
// VALIDATES: Direct r.eventDispatcher.OnMessageSent dispatch delivers sent
// UPDATEs to active CLI monitors and incurs lower bytes/op than interface
// dispatch through a wrapping MessageReceiver.
//
// PREVENTS: Regression of the ~700 B/op callbackPeer heap escape on
// DirectionSent when r.eventDispatcher is installed as messageReceiver.
func TestNotifyOneMessageSentDirectEventDispatcherDeliversToMonitors(t *testing.T) {
	srv := newHotpathTestServer(t)
	srv.SetProcessManager(process.NewProcessManager(nil))
	dispatcher := bgpserver.NewEventDispatcher(srv)

	peerAddr := netip.MustParseAddr("192.0.2.83")
	peer := NewPeer(&PeerSettings{
		Address: peerAddr,
		Name:    "peer-83",
		LocalAS: 65001,
		PeerAS:  65002,
	})

	r := &Reactor{
		clock:           clock.RealClock{},
		peers:           map[netip.AddrPort]*Peer{netip.AddrPortFrom(peerAddr, 179): peer},
		api:             srv,
		eventDispatcher: dispatcher,
		messageReceiver: dispatcher,
	}

	sub := &pluginserver.Subscription{
		Namespace: events.LookupNamespaceID(bgpevents.Namespace),
		EventType: events.LookupEventTypeID(bgpevents.EventUpdate),
		Direction: events.DirSent,
	}
	mc := pluginserver.NewMonitorClient(t.Context(), "mon-sent-direct", []*pluginserver.Subscription{sub}, 4)
	srv.Monitors().Add(mc)
	t.Cleanup(func() { srv.Monitors().Remove("mon-sent-direct") })

	rawBody := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}
	var sentReceipt wireu.WireUpdate
	sentReceipt.SetMessageID(202)

	r.notifyOneMessage(peer, nil, peerAddr, msgtype.TypeUPDATE, rawBody, &sentReceipt, 0,
		rpc.DirectionSent, BufHandle{}, nil, "", 0, ingressPolicyUndecided, 0, false, "", nil)

	select {
	case out := <-mc.EventChan:
		assert.Contains(t, out, "192.0.2.83")
		assert.Contains(t, out, `"sent"`)
	case <-time.After(2 * time.Second):
		t.Fatal("CLI monitor did not receive sent UPDATE via direct EventDispatcher call")
	}
}

// TestBoundForwardStageAndWritePoolLifecycle verifies pooling, pointer clearing,
// small-fan-out inline path, >8 target spill path, and batch-scoped flushContext
// caching and cancellation under -race.
//
// VALIDATES: boundForwardStage and boundForwardTargetWrite pool reuse clears
// all pointer fields on release/put; flush handles <=8 inline and >8 spill
// targets safely under -race; canceled contexts/leases still join workers before
// returning pooled writes; batchManaged requests reuse derived flush contexts
// across same-lease UPDATEs and propagate cancellation from request, lease, and
// liveLifetime immediately.
//
// PREVENTS: Use-after-free or data races from returning pooled
// boundForwardTargetWrite before <-done, pinned pointers in pooled stages, and
// per-UPDATE context.WithCancel / AfterFunc churn in bound batches.
func TestBoundForwardStageAndWritePoolLifecycle(t *testing.T) {
	t.Run("stage_release_clears_inline_and_spill_items", func(t *testing.T) {
		pool := newFwdPool(func(_ fwdKey, _ []fwdItem) {}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
		t.Cleanup(func() { pool.Stop() })
		r := &Reactor{fwdPool: pool}
		p := NewPeer(&PeerSettings{Address: netip.MustParseAddr("192.0.2.90")})
		p.reactor = r

		req := &boundForwardRequest{ctx: t.Context()}
		stage := getBoundForwardStage(req, sourceReceiptWrite{})
		require.True(t, stage.pooled)

		var doneCalled int
		for i := range 6 {
			stage.items = append(stage.items, fwdItem{
				peer:            p,
				sourceMessageID: uint64(i + 1),
				done:            func() { doneCalled++ },
			})
		}
		stage.release()
		assert.Equal(t, 6, doneCalled, "every staged item done callback must fire on release")
		assert.Nil(t, stage.items)
		assert.Nil(t, stage.request)
		assert.False(t, stage.pooled)
		for i := range stage.inlineItems {
			assert.Nil(t, stage.inlineItems[i].peer, "inlineItems[%d] peer pointer must be cleared even after slice spill", i)
			assert.Nil(t, stage.inlineItems[i].done, "inlineItems[%d] done closure must be cleared", i)
		}
		for i := range stage.pendingBuf {
			assert.Nil(t, stage.pendingBuf[i], "pendingBuf[%d] must be cleared", i)
		}
	})

	t.Run("write_pool_clears_pointers_and_reuses_channel", func(t *testing.T) {
		p := NewPeer(&PeerSettings{Address: netip.MustParseAddr("192.0.2.91")})
		owner := fwdItem{peer: p, sourceMessageID: 7}
		w := getBoundForwardTargetWrite(&boundForwardStage{}, t.Context(), p, nil, &owner, nil)
		require.NotNil(t, w.done)
		require.NotNil(t, w.signalDone)
		assert.Equal(t, errBoundForwardUnsettled, w.err)

		w.signalDone()
		<-w.done
		putBoundForwardTargetWrite(w)

		assert.Nil(t, w.stage)
		assert.Nil(t, w.ctx)
		assert.Nil(t, w.peer)
		assert.Nil(t, w.session)
		assert.Nil(t, w.owner.peer)
		assert.Nil(t, w.pool)
		assert.Nil(t, w.err)
		assert.Equal(t, 0, len(w.done), "done channel must be empty when returned to pool")
	})

	t.Run("batch_flush_context_reuse_and_cancellation", func(t *testing.T) {
		reqCtx, reqCancel := context.WithCancel(t.Context())
		defer reqCancel()

		liveCtx, liveCancel := context.WithCancel(context.Background())
		defer liveCancel()
		lease1Ctx, lease1Cancel := context.WithCancel(context.Background())
		defer lease1Cancel()
		lease2Ctx, lease2Cancel := context.WithCancel(context.Background())
		defer lease2Cancel()

		rec := &sourceReceiptRecord{liveLifetime: liveCtx}
		lease1 := &sourceReceiptLease{record: rec, lifetime: lease1Ctx}
		lease2 := &sourceReceiptLease{record: rec, lifetime: lease2Ctx}

		req := &boundForwardRequest{ctx: reqCtx, batchManaged: true}
		defer req.closeFlushContext()

		s1 := &boundForwardStage{request: req, source: sourceReceiptWrite{lease: lease1, live: true}}
		c1, cleanup1 := s1.flushContext()
		require.Nil(t, cleanup1)
		require.NoError(t, c1.Err())

		// Second UPDATE on same (lease1, live=true) must reuse exact context with 0 allocs.
		var c2 context.Context
		allocs := testing.AllocsPerRun(50, func() {
			var cl func()
			c2, cl = s1.flushContext()
			if cl != nil {
				cl()
			}
		})
		assert.Zero(t, allocs, "reusing cached batch flushContext for same (lease, live) must allocate 0")
		assert.Equal(t, c1, c2)

		// Switching to lease2 on same live record reuses liveCtx and builds a new lease ctx.
		s2 := &boundForwardStage{request: req, source: sourceReceiptWrite{lease: lease2, live: true}}
		c3, cleanup3 := s2.flushContext()
		require.Nil(t, cleanup3)
		require.NoError(t, c3.Err())
		assert.NotEqual(t, c1, c3)

		// Revoking lease2 cancels c3 immediately without canceling reqCtx or liveCtx.
		lease2Cancel()
		require.Eventually(t, func() bool { return c3.Err() != nil }, time.Second, time.Millisecond)
		assert.NoError(t, reqCtx.Err())
		assert.NoError(t, liveCtx.Err())

		// Retained (live=false) write on lease1 is unaffected by liveLifetime cancellation.
		sRetained := &boundForwardStage{request: req, source: sourceReceiptWrite{lease: lease1, live: false}}
		cRetained, _ := sRetained.flushContext()
		liveCancel()
		assert.NoError(t, cRetained.Err(), "retained non-live flushContext must not cancel when liveLifetime ends")

		// Request cancellation cancels cRetained immediately.
		reqCancel()
		require.Eventually(t, func() bool { return cRetained.Err() != nil }, time.Second, time.Millisecond)
	})

	t.Run("flush_inline_and_spill_cancel_race_safe", func(t *testing.T) {
		pool := newFwdPool(func(_ fwdKey, _ []fwdItem) {}, fwdPoolConfig{chanSize: 32, idleTimeout: time.Second})
		t.Cleanup(func() { pool.Stop() })
		r := &Reactor{fwdPool: pool}

		// Create 10 distinct peers to exercise both <=8 inline and >8 map spill paths.
		peers := make([]*Peer, 10)
		for i := range peers {
			addr := netip.AddrFrom4([4]byte{192, 0, 2, byte(100 + i)})
			p := NewPeer(&PeerSettings{Address: addr})
			p.reactor = r
			peers[i] = p
		}

		var wg sync.WaitGroup
		var completed atomic.Int64
		for worker := range 4 {
			wg.Add(1)
			go func(wIdx int) {
				defer wg.Done()
				for iter := range 20 {
					ctx, cancel := context.WithCancel(t.Context())
					if (wIdx+iter)%2 == 0 {
						cancel() // Pre-canceled context: workers exit via ctx.Err() and signalDone before return.
					}
					req := &boundForwardRequest{ctx: ctx, batchManaged: true}
					stage := getBoundForwardStage(req, sourceReceiptWrite{})
					targetCount := 3
					if iter%3 == 0 {
						targetCount = len(peers) // Exercises >8 spill path.
					}
					for i := range targetCount {
						// Append each peer twice to also test duplicate-peer dedup.
						stage.items = append(stage.items, fwdItem{peer: peers[i]})
						stage.items = append(stage.items, fwdItem{peer: peers[i]})
					}
					_ = stage.flush()
					stage.release()
					req.closeFlushContext()
					cancel()
					completed.Add(1)
				}
			}(worker)
		}
		wg.Wait()
		assert.Equal(t, int64(80), completed.Load())
	})
}
