// Design: docs/architecture/bgp/structural-forwarding.md -- the two forwarding rails
// RFC: standards/rfc/short/rfc4456.md -- RFC4456-x-2, who a non-client's route is reflected to
// Related: forward_rr_test.go -- the same rule on the route server's fast path
// Related: reactor_api_forward.go -- forwardUpdateSection, the cached rail under test

package reactor

import (
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// rrFanOut offers one route of a non-client internal peer to the client 10.0.0.2
// and the non-client 10.0.0.3 in one reactorForwardRS call. dispatched is the
// number of peers that call handed a message. It is final when the call returns,
// because the rail decides and queues every destination before it answers.
// reached names the peers whose worker then took the message: rrFanOut waits for
// exactly dispatched of them and stops the pool, so no late one is missed.
func rrFanOut(t *testing.T) (dispatched int, reached []netip.Addr) {
	t.Helper()
	const messageID = 201
	sourceAddr := netip.MustParseAddr("10.0.0.1")
	ctx := bgpctx.EncodingContextForASN4(true)
	ctxID, err := bgpctx.Registry.Register(ctx)
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(rrBodyBase(), ctxID)
	wu.SetMessageID(messageID)
	update := &ReceivedUpdate{WireUpdate: wu, SourcePeerIP: sourceAddr, ReceivedAt: time.Now()}
	cache := newRecentUpdateCache(100)
	cache.Add(update)
	cache.Activate(messageID, 1)

	source := rrPeer("10.0.0.1", 0x01020301, 0, 0x0A000001, false, ctx, ctxID)
	client := rrPeer("10.0.0.2", 0x01020302, 0x01020302, 0, true, ctx, ctxID)
	nonClient := rrPeer("10.0.0.3", 0x01020302, 0x01020302, 0, false, ctx, ctxID)

	var mu sync.Mutex
	taken := make(chan struct{}, 8)
	pool := newFwdPool(func(_ fwdKey, items []fwdItem) {
		for i := range items {
			mu.Lock()
			reached = append(reached, items[i].peer.Settings().Address)
			mu.Unlock()
			taken <- struct{}{}
		}
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			pool.Stop()
		}
	}
	defer stop()

	r := &Reactor{
		recentUpdates:   cache,
		attrModHandlers: attrModHandlersWithDefaults(),
		peers:           map[netip.AddrPort]*Peer{},
		fwdPool:         pool,
	}
	peers := []*Peer{source, client, nonClient}
	for _, peer := range peers {
		r.peers[peer.Settings().PeerKey()] = peer
		peer.SetReactor(r)
	}
	publishTestBusGraph(t, r)
	for _, peer := range peers {
		peer.refreshForwardFacts()
	}

	skipped, dispatched := reactorForwardRS(r, update, messageID, sourceAddr, source)
	require.Empty(t, skipped, "the fast path decides both destinations itself")
	for range dispatched {
		select {
		case <-taken:
		case <-time.After(5 * time.Second):
			t.Fatal("a dispatched message never reached its worker")
		}
	}
	stop()
	return dispatched, reached
}

// TestRFC4456CachedRailReflectsNonClientRouteToClientsOnly forwards one route of
// an internal peer, on the cached rail bgp-rr uses, to a route-reflector client
// and to a non-client in one call, and reads both connections.
//
// RFC 4456 Section 6: "A route from a Non-Client IBGP peer: Reflect to all the
// Clients." "A route from a Client peer: Reflect to all the Non-Client peers and
// also to the Client peers."
//
// VALIDATES: the cached rail keeps the non-client out whatever destinations the
// caller names. The second case is the control: with a client as the source, the
// same non-client connection is sent the route.
// PREVENTS: the rule holding on the fast path only. The two rails test it in two
// places.
//
// RFC requirement: RFC4456-x-2 positive -- on the cached forward rail, a route learned from a
// non-client internal peer is sent to the route-reflector client, and a route learned from a
// client is sent to the non-client too.
// RFC requirement: RFC4456-x-2 negative -- in the same call that sends the non-client's route to
// the client, another non-client internal peer is not sent it: its connection carries no message
// once the forward workers are idle.
func TestRFC4456CachedRailReflectsNonClientRouteToClientsOnly(t *testing.T) {
	nlri := []byte{24, 203, 0, 113}
	attrs := makeAttr(0x40, byte(attribute.AttrOrigin), []byte{0})
	attrs = append(attrs, makeAttr(0x40, byte(attribute.AttrASPath), asSequence4(65001))...)
	attrs = append(attrs, makeAttr(0x40, byte(attribute.AttrNextHop), []byte{192, 0, 2, 254})...)
	attrs = append(attrs, makeAttr(0x40, byte(attribute.AttrLocalPref), []byte{0, 0, 0, 100})...)
	body := makeUpdateBody(nil, attrs, nlri)

	for _, tc := range []struct {
		name          string
		sourceClient  bool
		wantNonClient int
	}{
		{"non-client source", false, 0},
		{"client source", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ipv4 := []family.Family{family.IPv4Unicast}
			f := newFanOutFixture(t,
				fanOutPeer{peerAS: 65000, rrClient: tc.sourceClient, families: ipv4},
				fanOutPeer{peerAS: 65000, rrClient: true, families: ipv4},
				fanOutPeer{peerAS: 65000, families: ipv4})
			f.source.remoteRouterID.Store(0x0A000001)

			forwardErr := f.forwardCached(t, body)

			toClient := bgpFrames(t, f.conn.written())
			require.Len(t, toClient, 1, "the client is sent the route")
			assert.Equal(t, nlri, toClient[0][len(toClient[0])-len(nlri):], "the client is sent this route")
			toNonClient := bgpFrames(t, f.secondConn.written())
			require.Len(t, toNonClient, tc.wantNonClient, "messages sent to the non-client")
			for _, frame := range toNonClient {
				assert.Equal(t, nlri, frame[len(frame)-len(nlri):], "the non-client is sent this route")
			}
			require.NoError(t, forwardErr, "one destination took the route, so the forward is no failure")
		})
	}
}
