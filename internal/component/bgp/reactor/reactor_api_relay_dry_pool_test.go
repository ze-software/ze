// Design: docs/architecture/forward-congestion-pool.md -- dry read-buffer pool backpressure on replay
// Related: reactor_api_relay.go -- relayRoutesToPeers, awaitRelayReadBuf, buildRelayUpdateWithScratch

package reactor

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// storedIPv4RouteWithMED builds a valid stored IPv4 unicast route carrying a
// distinct MULTI_EXIT_DISC value so consecutive routes do not coalesce into one
// UPDATE and each route must acquire its own pooled output buffer.
func storedIPv4RouteWithMED(sourcePeer string, idx int) rpc.StoredRoute {
	var attrs [27]byte
	// ORIGIN = IGP (flags 0x40, code 1, len 1, val 0)
	copy(attrs[0:4], []byte{0x40, 0x01, 0x01, 0x00})
	// AS_PATH = [65001] (flags 0x40, code 2, len 6, AS_SEQUENCE, count 1, 65001)
	copy(attrs[4:13], []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9})
	// NEXT_HOP = 1.1.1.1 (flags 0x40, code 3, len 4, 1.1.1.1)
	copy(attrs[13:20], []byte{0x40, 0x03, 0x04, 0x01, 0x01, 0x01, 0x01})
	// MULTI_EXIT_DISC = idx (flags 0x80, code 4, len 4, uint32(idx))
	attrs[20] = 0x80
	attrs[21] = 0x04
	attrs[22] = 0x04
	binary.BigEndian.PutUint32(attrs[23:27], uint32(idx)) //nolint:gosec // idx is 0..99 in test

	nlriBytes := [4]byte{24, 10, 0, byte(idx)}
	return rpc.StoredRoute{
		SourcePeer: sourcePeer,
		Family:     "ipv4/unicast",
		AttrHex:    hex.EncodeToString(attrs[:]),
		NextHopHex: "01010101",
		NLRIHex:    hex.EncodeToString(nlriBytes[:]),
	}
}

// TestRelayStoredRouteDryPoolDeliversAllRoutesWithPoolSizeOne proves AC-16:
// when peer-up replay meets a dry 1-slot read-buffer pool, it waits for the
// in-flight buffer to return and retries instead of failing fatally and
// dropping routes, delivering 100/100 distinct routes with zero buffer leaks.
func TestRelayStoredRouteDryPoolDeliversAllRoutesWithPoolSizeOne(t *testing.T) {
	bufMuxGlobalMu.Lock()
	oldStd := bufMuxStd
	pool := newProbedPool(message.MaxMsgLen, 1)
	pool.mux.setMaxBlocks(1)
	bufMuxStd = pool
	defer func() {
		_, used := pool.Stats()
		bufMuxStd = oldStd
		bufMuxGlobalMu.Unlock()
		assert.Equal(t, 0, used, "1-slot read pool must have zero leaked buffers after replay")
	}()

	ctx := bgpctx.EncodingContextForASN4(true)
	ctxID, _ := bgpctx.Registry.Register(ctx)

	src := makeRSPeer(t, "10.0.0.1", 65001, ctx, ctxID)
	src.recvCtxID = ctxID
	dst := makeRSPeer(t, "10.0.0.2", 65002, ctx, ctxID)
	dst.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
	dst.refreshForwardFacts()

	const totalRoutes = 100
	firstDispatched := make(chan struct{})
	releaseFirst := make(chan struct{})
	var firstOnce sync.Once

	var mu sync.Mutex
	seenPrefixes := make(map[byte]int, totalRoutes)
	done := make(chan struct{}, totalRoutes)

	fwd := newFwdPool(func(_ fwdKey, items []fwdItem) {
		for i := range items {
			item := items[i]
			firstOnce.Do(func() {
				close(firstDispatched)
				<-releaseFirst
			})
			mu.Lock()
			for _, body := range item.rawBodies {
				if len(body) >= 4 {
					wLen := int(binary.BigEndian.Uint16(body[0:2]))
					if 4+wLen <= len(body) {
						aLen := int(binary.BigEndian.Uint16(body[2+wLen : 4+wLen]))
						nlriOff := 4 + wLen + aLen
						if nlriOff+4 <= len(body) && body[nlriOff] == 24 && body[nlriOff+1] == 10 && body[nlriOff+2] == 0 {
							seenPrefixes[body[nlriOff+3]]++
						}
					}
				}
			}
			mu.Unlock()
			if item.done != nil {
				item.done()
			}
			done <- struct{}{}
		}
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	defer fwd.Stop()

	cache := newRecentUpdateCache(totalRoutes + 16)
	r := &Reactor{
		attrModHandlers: attrModHandlersWithDefaults(),
		recentUpdates:   cache,
		clock:           clock.RealClock{},
		peers: map[netip.AddrPort]*Peer{
			src.Settings().PeerKey(): src,
			dst.Settings().PeerKey(): dst,
		},
		fwdPool: fwd,
	}
	api := &reactorAPIAdapter{r: r}

	routes := make([]rpc.StoredRoute, totalRoutes)
	for i := range totalRoutes {
		routes[i] = storedIPv4RouteWithMED("10.0.0.1", i)
	}

	relayDone := make(chan error, 1)
	go func() {
		relayDone <- api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"), routes, plugin.OperatorSender())
	}()

	// Wait until route 0 holds the sole buffer in the worker and route 1 parks
	// on awaitRelayReadBuf, proving the dry-pool wait path was exercised.
	select {
	case <-firstDispatched:
	case <-time.After(5 * time.Second):
		t.Fatal("first relayed route never reached forward pool worker")
	}
	require.Eventually(t, func() bool {
		return pool.mux.freed.ch.Load() != nil
	}, 5*time.Second, 5*time.Millisecond, "second route must wait on dry 1-slot pool instead of dropping")

	// Release the first route; all 100 routes must drain through the 1-slot pool.
	close(releaseFirst)

	select {
	case err := <-relayDone:
		require.NoError(t, err, "replay must deliver all 100 routes through a 1-slot read pool")
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for RelayStoredRoute to finish")
	}

	for i := range totalRoutes {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for forward worker delivery %d/%d", i+1, totalRoutes)
		}
	}

	mu.Lock()
	delivered := len(seenPrefixes)
	for i := range totalRoutes {
		assert.Equal(t, 1, seenPrefixes[byte(i)], "prefix 10.0.%d.0/24 must be delivered exactly once", i)
	}
	mu.Unlock()
	assert.Equal(t, totalRoutes, delivered, "all 100/100 distinct routes must be delivered")
	require.Eventually(t, func() bool { return cache.Len() == 0 }, 5*time.Second, 5*time.Millisecond,
		"all relay cache entries must evict and return their buffers")
}

// TestRelayStoredRouteDryPoolRespectsCancellation proves that waiting on a dry
// read-buffer pool stops promptly on caller context cancellation and when the
// destination session leaves Established.
func TestRelayStoredRouteDryPoolRespectsCancellation(t *testing.T) {
	t.Run("context canceled", func(t *testing.T) {
		bufMuxGlobalMu.Lock()
		oldStd := bufMuxStd
		pool := newProbedPool(message.MaxMsgLen, 1)
		pool.mux.setMaxBlocks(1)
		bufMuxStd = pool
		held := pool.Get()
		require.NotNil(t, held.Buf)
		defer func() {
			pool.Return(held)
			_, used := pool.Stats()
			bufMuxStd = oldStd
			bufMuxGlobalMu.Unlock()
			assert.Equal(t, 0, used)
		}()

		api, _, _, _, _ := relayFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- api.relayStoredRoutes(ctx, netip.MustParseAddr("10.0.0.2"),
				[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender(), nil)
		}()

		require.Eventually(t, func() bool {
			return pool.mux.freed.ch.Load() != nil
		}, 5*time.Second, 5*time.Millisecond, "replay must park on dry pool")

		cancel()
		select {
		case err := <-errCh:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(5 * time.Second):
			t.Fatal("dry-pool wait did not exit after context cancellation")
		}
	})

	t.Run("destination session closed", func(t *testing.T) {
		bufMuxGlobalMu.Lock()
		oldStd := bufMuxStd
		pool := newProbedPool(message.MaxMsgLen, 1)
		pool.mux.setMaxBlocks(1)
		bufMuxStd = pool
		held := pool.Get()
		require.NotNil(t, held.Buf)
		defer func() {
			pool.Return(held)
			_, used := pool.Stats()
			bufMuxStd = oldStd
			bufMuxGlobalMu.Unlock()
			assert.Equal(t, 0, used)
		}()

		api, _, _, _, _ := relayFixture(t)
		api.r.mu.RLock()
		dst, ok := api.r.findPeerByAddr(netip.MustParseAddr("10.0.0.2"))
		api.r.mu.RUnlock()
		require.True(t, ok)

		errCh := make(chan error, 1)
		go func() {
			errCh <- api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
				[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
		}()

		require.Eventually(t, func() bool {
			return pool.mux.freed.ch.Load() != nil
		}, 5*time.Second, 5*time.Millisecond, "replay must park on dry pool")

		dst.state.Store(int32(PeerStateStopped))
		select {
		case err := <-errCh:
			require.ErrorIs(t, err, ErrNotConnected)
		case <-time.After(5 * time.Second):
			t.Fatal("dry-pool wait did not exit after destination session closed")
		}
	})
}
