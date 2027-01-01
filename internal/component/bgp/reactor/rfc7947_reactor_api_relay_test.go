package reactor

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// storedIPv4Route is the stored form of the source frame in
// test/plugin/remove-private-as-replace-peer.ci: ORIGIN, AS_PATH
// [64496 64512 64497], NEXT_HOP 1.1.1.1, NLRI 10.0.0.0/24.
func storedIPv4Route(sourcePeer string) rpc.StoredRoute {
	return rpc.StoredRoute{
		SourcePeer: sourcePeer,
		Family:     "ipv4/unicast",
		Attr: []byte{
			0x40, 0x01, 0x01, 0x00, // ORIGIN IGP
			0x40, 0x02, 0x0e, 0x02, 0x03, 0x00, 0x00, 0xfb, 0xf0, 0x00, 0x00, 0xfc, 0x00, 0x00, 0x00, 0xfb, 0xf1, // AS_PATH
			0x40, 0x03, 0x04, 0x01, 0x01, 0x01, 0x01, // NEXT_HOP
		},
		NextHop: []byte{0x01, 0x01, 0x01, 0x01},
		NLRI:    []byte{0x18, 0x0a, 0x00, 0x00},
	}
}

// relayFixture builds a reactor with an established source and destination peer
// plus a capturing forward pool, and returns the dispatch observation channel.
func relayFixture(t *testing.T) (*reactorAPIAdapter, *RecentUpdateCache, *[]fwdItem, *sync.Mutex, chan struct{}) {
	t.Helper()
	return relayFixtureAS(t, 65001, 65002)
}

// relayFixtureAS is relayFixture with the peer AS numbers chosen by the caller,
// so a test can build the IBGP-to-IBGP pair whose RFC 4456 reflection rules make
// forwardUpdateCore suppress the destination.
func relayFixtureAS(t *testing.T, srcAS, dstAS uint32) (*reactorAPIAdapter, *RecentUpdateCache, *[]fwdItem, *sync.Mutex, chan struct{}) {
	t.Helper()

	ctx := bgpctx.EncodingContextForASN4(true)
	ctxID, _ := bgpctx.Registry.Register(ctx)

	src := makeRSPeer(t, "10.0.0.1", srcAS, ctx, ctxID)
	src.recvCtxID = ctxID
	dst := makeRSPeer(t, "10.0.0.2", dstAS, ctx, ctxID)
	dst.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
	dst.refreshForwardFacts()

	var dispatched []fwdItem
	var mu sync.Mutex
	done := make(chan struct{}, 8)

	pool := newFwdPool(func(_ fwdKey, items []fwdItem) {
		// The bodies alias the read-pool buffer: forward_body.go appends
		// peerWire.Payload() zero-copy, and done() drops the last retain, so
		// evictLocked hands that buffer back (recent_cache.go). Copy before
		// releasing. Keeping the alias would let a later assertion read whatever
		// the pool handed out next, which fails a test whose code is correct.
		mu.Lock()
		for i := range items {
			item := items[i]
			bodies := make([][]byte, len(item.rawBodies))
			for j, body := range item.rawBodies {
				bodies[j] = append([]byte(nil), body...)
			}
			item.rawBodies = bodies
			dispatched = append(dispatched, item)
		}
		mu.Unlock()
		for i := range items {
			if items[i].done != nil {
				items[i].done()
			}
			done <- struct{}{}
		}
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)

	cache := newRecentUpdateCache(100)
	r := &Reactor{
		attrModHandlers: attrModHandlersWithDefaults(),
		recentUpdates:   cache,
		clock:           clock.RealClock{},
		peers: map[netip.AddrPort]*Peer{
			src.Settings().PeerKey(): src,
			dst.Settings().PeerKey(): dst,
		},
		fwdPool: pool,
	}
	return &reactorAPIAdapter{r: r}, cache, &dispatched, &mu, done
}

// TestRelayStoredRouteForwardsThroughForwardRail verifies a stored route is
// relayed through forwardUpdateCore and that its cache entry is fully released
// afterwards.
//
// VALIDATES: spec AC-1/C-3 -- the replay reaches the forward pool (the same rail
// a live forward uses), and the reconstruction buffer is returned exactly once
// via cache eviction rather than leaked or double-returned.
// PREVENTS: a relayed route pinning a read-pool buffer for the process lifetime,
// which under a large peer-up replay would exhaust the pool.
func TestRelayStoredRouteForwardsThroughForwardRail(t *testing.T) {
	api, cache, dispatched, mu, done := relayFixture(t)

	require.Equal(t, 0, cache.Len(), "cache starts empty")

	err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
	require.NoError(t, err, "relay of a well-formed stored route must succeed")

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("relayed route never reached the forward pool")
	}

	mu.Lock()
	require.Len(t, *dispatched, 1, "exactly one destination dispatch")
	item := (*dispatched)[0]
	mu.Unlock()

	assert.Equal(t, netip.MustParseAddr("10.0.0.2"), item.peer.Settings().Address)
	assert.NotEmpty(t, item.rawBodies, "the relay must produce wire bodies")

	// Eviction is what returns the pooled reconstruction buffer. Once the pool
	// worker's done() and the build-time release have both run, the entry must be
	// gone -- a lingering entry is a pinned buffer.
	require.Eventually(t, func() bool { return cache.Len() == 0 }, 2*time.Second, 10*time.Millisecond,
		"relay cache entry must be evicted, returning its pooled buffer")
}

// relayBodyASPath returns the AS_PATH ASNs carried by a forwarded UPDATE body.
// The body shape is RFC 4271 Section 4.3: withdrawn-routes length, withdrawn
// routes, total-path-attribute length, attributes, NLRI.
//
// It reads the AS_PATH the destination peer actually receives, which is the only
// thing that can distinguish "the route server left the path alone" from "the
// route server prepended its AS". Asserting a non-empty body cannot.
func relayBodyASPath(t *testing.T, body []byte) []uint32 {
	t.Helper()
	require.GreaterOrEqual(t, len(body), 4, "an UPDATE body carries both length fields")
	withdrawnLen := int(binary.BigEndian.Uint16(body[0:2]))
	attrLenOff := 2 + withdrawnLen
	require.LessOrEqual(t, attrLenOff+2, len(body), "attribute-length field is inside the body")
	attrLen := int(binary.BigEndian.Uint16(body[attrLenOff : attrLenOff+2]))
	attrOff := attrLenOff + 2
	require.LessOrEqual(t, attrOff+attrLen, len(body), "attribute block is inside the body")

	path := forwardBodyFindASPath(t, body[attrOff:attrOff+attrLen], true)
	require.NotNil(t, path, "the forwarded body must carry an AS_PATH")
	require.Len(t, path.Segments, 1, "the fixture route carries one AS_SEQUENCE")
	return path.Segments[0].ASNs
}

// storedRouteASPath returns the AS_PATH as it was RECEIVED, decoded from the
// stored attribute bytes. It is the "before" half of the transform assertions.
func storedRouteASPath(t *testing.T) []uint32 {
	t.Helper()
	attrs := storedIPv4Route("10.0.0.1").Attr
	path := forwardBodyFindASPath(t, attrs, true)
	require.NotNil(t, path, "the stored route must carry an AS_PATH")
	require.Len(t, path.Segments, 1)
	return path.Segments[0].ASNs
}

// relayDispatchedBody runs a one-route replay to 10.0.0.2 and returns the wire
// body the destination peer received.
func relayDispatchedBody(t *testing.T, api *reactorAPIAdapter, dispatched *[]fwdItem, mu *sync.Mutex, done chan struct{}) []byte {
	t.Helper()
	return relayDispatchedBodyFor(t, api, dispatched, mu, done, storedIPv4Route("10.0.0.1"))
}

// relayDispatchedBodyFor is relayDispatchedBody with the stored route chosen by
// the caller, so an ADD-PATH test can supply the RFC 7911 fields.
func relayDispatchedBodyFor(t *testing.T, api *reactorAPIAdapter, dispatched *[]fwdItem, mu *sync.Mutex, done chan struct{}, route rpc.StoredRoute) []byte {
	t.Helper()
	item := relayDispatchedItemFor(t, api, dispatched, mu, done, route)
	require.NotEmpty(t, item.rawBodies, "the relay must produce wire bodies")
	return item.rawBodies[0]
}

// relayDispatchedItemFor runs a one-route replay to 10.0.0.2 and returns the
// whole dispatched item, for a test that must read the re-encoded updates a
// cross-context destination gets rather than raw bodies.
func relayDispatchedItemFor(t *testing.T, api *reactorAPIAdapter, dispatched *[]fwdItem, mu *sync.Mutex, done chan struct{}, route rpc.StoredRoute) fwdItem {
	t.Helper()
	require.NoError(t, api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{route}, plugin.OperatorSender()))

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("relayed route never reached the forward pool")
	}

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, *dispatched, 1, "exactly one destination dispatch")
	item := (*dispatched)[0]
	require.Equal(t, netip.MustParseAddr("10.0.0.2"), item.peer.Settings().Address)
	return item
}

// TestRelayStoredRouteRSClientPreservesASPath proves a stored route replayed to
// an RS-client peer reaches it with the AS_PATH it arrived with: the route
// server does not insert itself.
//
// This pins the transform on the RELAY rail. The existing x-1 positive
// (TestReactorForwardRSTransparent) drives reactorForwardRS, whose prepend gate
// is a SEPARATE copy in forward_rs.go. The gate this test drives lives in
// forwardUpdateCore (reactor_api_forward.go), which is what BOTH
// RelayStoredRoute (peer-up replay) and ForwardUpdate reach. Before this test
// neither polarity of x-1 was asserted on that gate at all, so reverting it
// there broke a route server's peer-up replay with every test still green.
//
// RFC requirement: RFC7947-x-1 positive -- the route server SHOULD NOT prepend its own AS to
// AS_PATH for an RS client; a route replayed to an RS client through RelayStoredRoute carries
// the AS_PATH exactly as received, and the route server's own AS 65000 is absent from it.
// VALIDATES: RFC 7947 Section 2.2.2.1 through the stored-route replay entry point.
// PREVENTS: a peer-up replay silently prepending the route server's AS, which makes every
// client peering look like transit through the IXP rather than direct eBGP between clients.
func TestRelayStoredRouteRSClientPreservesASPath(t *testing.T) {
	api, _, dispatched, mu, done := relayFixture(t)

	// The RS-client leaf is the ONLY thing that selects the transparent path:
	// facts.rsClient comes from PeerSettings.RSClient alone
	// (peer_forward_facts.go), and its YANG default is false.
	dst := api.r.peers[netip.MustParseAddrPort("10.0.0.2:179")]
	require.NotNil(t, dst, "fixture must expose the destination peer")
	dst.settings.RSClient = true
	dst.refreshForwardFacts()
	require.True(t, dst.forwardFacts().rsClient, "precondition: destination is an RS client")
	require.True(t, dst.forwardFacts().isEBGP, "precondition: destination is eBGP, so the prepend gate is live")

	before := storedRouteASPath(t)
	after := relayBodyASPath(t, relayDispatchedBody(t, api, dispatched, mu, done))

	assert.Equal(t, before, after,
		"RFC 7947 S2.2.2.1: an RS client must receive the AS_PATH unchanged")
	assert.NotContains(t, after, uint32(65000),
		"the route server's own AS must not appear in the AS_PATH it relays")
}

// TestRelayStoredRoutePlainEBGPPrependsLocalAS is the confining half: the
// no-prepend behavior above is specific to RS clients, not a blanket disable of
// AS_PATH prepending on the relay rail.
//
// Without this, a mutation that never prepends (gate forced false) would leave
// the positive test above green and nothing else on this rail would notice --
// the relay would violate RFC 4271 Section 5.1.2 for every ordinary eBGP peer.
//
// RFC requirement: RFC7947-x-1 negative -- the "SHOULD NOT prepend own AS" transparency is
// confined to RS clients: a plain (non-RS-client) eBGP destination replayed through
// RelayStoredRoute DOES get the local AS 65000 prepended to the leading AS_SEQUENCE.
// VALIDATES: RFC 4271 Section 5.1.2 still governs the relay rail for ordinary eBGP peers.
// PREVENTS: suppressing the prepend for every peer instead of just RS clients, which would
// make Ze advertise routes it relays as though they were directly adjacent.
func TestRelayStoredRoutePlainEBGPPrependsLocalAS(t *testing.T) {
	api, _, dispatched, mu, done := relayFixture(t)

	// relayFixture leaves RSClient at its default (false), so this destination is
	// an ordinary eBGP peer.
	dst := api.r.peers[netip.MustParseAddrPort("10.0.0.2:179")]
	require.NotNil(t, dst, "fixture must expose the destination peer")
	require.False(t, dst.forwardFacts().rsClient, "precondition: destination is NOT an RS client")
	require.True(t, dst.forwardFacts().isEBGP, "precondition: destination is eBGP")

	before := storedRouteASPath(t)
	after := relayBodyASPath(t, relayDispatchedBody(t, api, dispatched, mu, done))

	assert.Equal(t, append([]uint32{65000}, before...), after,
		"RFC 4271 S5.1.2: an ordinary eBGP peer receives the local AS at the head of AS_PATH")
}

// TestRelayStoredRouteCountsDispatchFailureAsIncomplete verifies a route that
// reached no destination because dispatch FAILED is reported, not counted as a
// successful relay.
//
// VALIDATES: the completeness guard distinguishes "egress policy suppressed this
// route" from "we failed to send it". forwardUpdateCore reaches one zero-dispatch
// exit for both (reactor_api_forward.go:719-726), so counting that exit as
// handled would make a read-pool exhaustion or a wire-build failure
// indistinguishable from a policy decision.
// PREVENTS: a silently dropped route on a peer-up replay under load being
// reported as relayed, which is exactly the load-dependent class this spec exists
// to fix, and would leave `relayed < eligible` unable to ever fire.
func TestRelayStoredRouteCountsDispatchFailureAsIncomplete(t *testing.T) {
	api, cache, dispatched, mu, _ := relayFixture(t)

	// Drop the destination's forwarding facts. forwardUpdateCore skips a peer
	// whose facts are nil (reactor_api_forward.go:472-475) -- the state a peer is
	// in when its session tore down mid-forward (peer.go clearEncodingContexts
	// stores nil). Nothing is dispatched, and the failure must NOT read as a
	// suppression.
	//
	// This drives ONE of the failure branches. The pool-exhaustion and
	// body-build branches named in the spec are not reachable from a unit
	// fixture; that coverage gap is homed in
	// plan/spec-fixit-stored-route-relay-hardening.md.
	dst := api.r.peers[netip.MustParseAddrPort("10.0.0.2:179")]
	require.NotNil(t, dst, "fixture must expose the destination peer")
	dst.fwdFacts.Store(nil)

	err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
	require.Error(t, err, "a route that reached no destination through failure must not report success")
	assert.NotErrorIs(t, err, errAllDestinationsSuppressed,
		"a dispatch failure must not be classified as an egress-policy suppression")

	mu.Lock()
	assert.Empty(t, *dispatched, "nothing was dispatched")
	mu.Unlock()
	require.Eventually(t, func() bool { return cache.Len() == 0 }, 2*time.Second, 10*time.Millisecond,
		"the failed relay must still release its pooled buffer")
}

// TestRelayStoredRouteTreatsEgressSuppressionAsHandled verifies a route the
// destination's policy legitimately suppresses is NOT reported as a failure.
//
// VALIDATES: spec Review Gate R2-1 -- with a single destination, a correct
// suppression leaves nothing dispatched, and failing the whole replay for it
// would deliver strictly fewer routes than before the completeness guard existed.
// PREVENTS: one policy-suppressed route failing an entire peer-up replay and
// making bgp-rs skip its delta-convergence loop.
func TestRelayStoredRouteTreatsEgressSuppressionAsHandled(t *testing.T) {
	// Both peers in the local AS: RFC 4456 forbids reflecting an IBGP-learned
	// route to another IBGP peer when neither side is a route-reflector client
	// (reactor_api_forward.go:491-497), so the destination is suppressed.
	api, cache, dispatched, mu, _ := relayFixtureAS(t, 65000, 65000)

	err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
	require.NoError(t, err, "a correctly suppressed route is handled, not a failed relay")

	mu.Lock()
	assert.Empty(t, *dispatched, "a suppressed route reaches no peer")
	mu.Unlock()
	require.Eventually(t, func() bool { return cache.Len() == 0 }, 2*time.Second, 10*time.Millisecond,
		"the suppressed relay must release its pooled buffer")
}

// TestRelayStoredRouteCountsFailedEgressStepAsIncomplete verifies a route
// dropped because an egress STEP could not run is reported, not counted as a
// policy suppression.
//
// VALIDATES: `accept == false` out of the ordered egress pass is overloaded --
// a filter-plugin IPC error under the default fail-closed on-error policy
// (policychain Chain.failure), an unparseable filter response and a
// missing API server (filter_ordered.go) all produce it alongside a genuine
// policy reject. Only the genuine reject may count as suppression.
// PREVENTS: the exact fail-open this spec exists to close, re-entered through a
// different door -- a forked export-filter plugin timing out under load would
// drop every route of a peer-up replay while RelayStoredRoute reported the
// replay complete.
func TestRelayStoredRouteCountsFailedEgressStepAsIncomplete(t *testing.T) {
	api, cache, dispatched, mu, _ := relayFixture(t)

	// The destination's export filter could not answer: the chain's Failed
	// verdict, a step that COULD NOT RUN, not a step that decided.
	dst := api.r.peers[netip.MustParseAddrPort("10.0.0.2:179")]
	require.NotNil(t, dst, "fixture must expose the destination peer")
	failing := failingAnswerTransport(errors.New("the export filter timed out"))
	api.r.filterTransportSeam = failing
	api.r.orderedEgressSteps = buildOrderedEgressSteps()
	dst.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, "scrub")
	dst.refreshForwardFacts()
	t.Cleanup(func() {
		if failing.calls() == 0 {
			t.Error("the export filter was never asked, so its failure was not reached")
		}
	})

	err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
	require.Error(t, err, "a route dropped by a FAILED egress step must not report success")
	assert.NotErrorIs(t, err, errAllDestinationsSuppressed,
		"a step that could not run is not an egress-policy suppression")

	mu.Lock()
	assert.Empty(t, *dispatched, "nothing was dispatched")
	mu.Unlock()
	require.Eventually(t, func() bool { return cache.Len() == 0 }, 2*time.Second, 10*time.Millisecond,
		"the failed relay must still release its pooled buffer")
}

// TestRelayStoredRouteCountsFailedPolicyChainAsIncomplete verifies the OTHER
// half of the failed-step distinction: the export policy chain.
//
// The test above drives a filter whose call failed. This one drives the
// policy chain, whose "could not run" state is an export policy configured while the
// filter engine (the API server) is absent -- runEgressPolicyChainASN4 calls that
// a guard MISS, not an accept. Without it, three of the four producers the fix
// names had no test that would fail if their half were reverted.
//
// VALIDATES: a route dropped because the export chain could not be evaluated is
// reported as a drop, not as an egress-policy suppression.
// PREVENTS: reverting `failed: true` on the nil-API guard (filter_ordered.go) or
// the `failed` plumbing into the step result, either of which would let a replay
// whose policy engine was missing report itself complete having sent nothing.
func TestRelayStoredRouteCountsFailedPolicyChainAsIncomplete(t *testing.T) {
	api, cache, dispatched, mu, _ := relayFixture(t)

	// Export policy configured on the destination, but no API server: the chain
	// cannot be evaluated. r.api is nil in this fixture by construction.
	require.Nil(t, api.r.api, "fixture must have no API server for this case")
	dst := api.r.peers[netip.MustParseAddrPort("10.0.0.2:179")]
	require.NotNil(t, dst, "fixture must expose the destination peer")
	dst.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, "scrub")
	dst.refreshForwardFacts()

	api.r.orderedEgressSteps = buildOrderedEgressSteps()

	err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
	require.Error(t, err, "a route dropped by an unevaluatable export chain must not report success")
	assert.NotErrorIs(t, err, errAllDestinationsSuppressed,
		"a chain that could not run is not an egress-policy suppression")

	mu.Lock()
	assert.Empty(t, *dispatched, "nothing was dispatched")
	mu.Unlock()
	require.Eventually(t, func() bool { return cache.Len() == 0 }, 2*time.Second, 10*time.Millisecond,
		"the failed relay must still release its pooled buffer")
}

// TestRelayStoredRouteFailsClosedWithoutSource verifies a route whose source peer
// is gone is NOT relayed.
//
// VALIDATES: spec C-4 -- without the source peer the egress transform a live
// forward would apply cannot be reproduced, so the relay must refuse.
// PREVENTS: relaying under a zero-valued source, which would apply the wrong
// AS_PATH prepend and skip the RFC 9234 role step -- sending a WRONG route rather
// than none.
func TestRelayStoredRouteFailsClosedWithoutSource(t *testing.T) {
	api, cache, dispatched, mu, _ := relayFixture(t)

	err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{storedIPv4Route("10.9.9.9")}, plugin.OperatorSender()) // never an established peer
	require.ErrorIs(t, err, errRelayNoSource, "an unknown source must fail closed")

	mu.Lock()
	assert.Empty(t, *dispatched, "nothing may be dispatched for an unknown source")
	mu.Unlock()
	assert.Equal(t, 0, cache.Len(), "a refused relay must not leave a cache entry")
}

// TestRelayStoredRouteRejectsMalformedInput verifies each reconstruction failure
// mode is refused, named, and leaves no cache entry behind.
//
// VALIDATES: spec S-1/S-2/S-5 -- attacker-shaped or corrupt stored bytes are
// rejected whole.
// PREVENTS: a partially-decoded route reaching a peer session, and a failed build
// leaking the buffer it had already taken from the pool.
func TestRelayStoredRouteRejectsMalformedInput(t *testing.T) {
	cases := []struct {
		name string
		want error
		mut  func(*rpc.StoredRoute)
	}{
		{"unknown family", errRelayFamily, func(r *rpc.StoredRoute) { r.Family = "ipv9/unicast" }},
		{"attr block not attributes", errRelayAttrs, func(r *rpc.StoredRoute) { r.Attr = []byte("zzzz") }},
		{"nlri missing", errRelayIncompleteRoute, func(r *rpc.StoredRoute) { r.NLRI = nil }},
		{"next-hop missing", errRelayIncompleteRoute, func(r *rpc.StoredRoute) { r.NextHop = nil }},
		{"attr block truncated", errRelayAttrs, func(r *rpc.StoredRoute) { r.Attr = []byte{0x40, 0x01} }},
		// This source context negotiated no RFC 8950 IPv4/IPv6-next-hop pair.
		// A stored 16-byte next hop cannot invent that negotiation or become
		// a malformed legacy type-3 attribute.
		{"unnegotiated IPv6 next-hop", errRelayNextHopLen, func(r *rpc.StoredRoute) {
			r.Attr = []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfb, 0xf1} // ORIGIN + AS_PATH, no type-3
			r.NextHop = []byte{0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api, cache, dispatched, mu, _ := relayFixture(t)
			route := storedIPv4Route("10.0.0.1")
			tc.mut(&route)

			err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"), []rpc.StoredRoute{route}, plugin.OperatorSender())
			require.ErrorIs(t, err, tc.want)

			mu.Lock()
			assert.Empty(t, *dispatched, "a malformed route must not be dispatched")
			mu.Unlock()
			assert.Equal(t, 0, cache.Len(), "a failed build must leave no cache entry")
		})
	}
}

// TestRelayStoredRouteSkipsSourceEqualsDestination verifies the engine refuses to
// echo a route back to the peer that sent it, even when the caller asks.
//
// VALIDATES: RFC 4271 split-horizon expectations -- a route is never advertised
// back to its source.
// PREVENTS: trusting a plugin-supplied route list to have filtered the source,
// which would bounce a route straight back at the peer that announced it.
func TestRelayStoredRouteSkipsSourceEqualsDestination(t *testing.T) {
	api, cache, dispatched, mu, _ := relayFixture(t)

	err := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.1"),
		[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
	require.NoError(t, err, "skipping the source is not an error")

	mu.Lock()
	assert.Empty(t, *dispatched, "a route must never be relayed back to its source")
	mu.Unlock()
	assert.Equal(t, 0, cache.Len())
}

// TestRelayStoredRouteEmptyIsNoOp verifies an empty replay is a success.
//
// VALIDATES: a peer-up replay with nothing stored is normal, not an error.
// PREVENTS: adj-rib-in logging a failure on every peer-up before any route has
// been learned.
func TestRelayStoredRouteEmptyIsNoOp(t *testing.T) {
	api, cache, _, _, _ := relayFixture(t)
	require.NoError(t, api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"), nil, plugin.OperatorSender()))
	assert.Equal(t, 0, cache.Len())
}

// TestRelayPayloadSizeBoundary verifies the size guard at the exact UPDATE limit
// and one byte past it.
//
// VALIDATES: ai/rules/testing.md boundary testing -- last valid, first invalid.
// PREVENTS: a stored route one byte over the 16-bit attribute-length limit being
// silently truncated onto the wire instead of refused.
func TestRelayPayloadSizeBoundary(t *testing.T) {
	nextHop := mustHex(t, "01010101")
	nlri := mustHex(t, "180A0000")

	// An attribute block sized so the total body lands exactly on, then one past,
	// the maximum. Body = 4 (lengths) + attrLen + len(nlri).
	fixed := 4 + len(nlri)
	for _, tc := range []struct {
		name    string
		attrLen int
		wantOK  bool
	}{
		{"largest encodable", maxUpdateBodyLen - fixed, true},
		{"one byte over", maxUpdateBodyLen - fixed + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// One synthetic extended-length attribute of the required size.
			valueLen := tc.attrLen - attrHdrExtLen
			block := make([]byte, tc.attrLen)
			block[0] = byte(0x80 | 0x10) // optional + extended length
			block[1] = 0xFE              // an unknown-but-well-formed attribute code
			block[2] = byte(valueLen >> 8)
			block[3] = byte(valueLen)

			spans, ok := scanAttrBlock(nil, block)
			require.True(t, ok, "the synthetic block must be well formed")

			_, ok = relayPayloadLen(spans, nextHop, nlri, family.IPv4Unicast, false)
			assert.Equal(t, tc.wantOK, ok, "size guard verdict at the boundary")
		})
	}

	// Sanity: the fixture hex used across these tests really is the .ci frame.
	assert.Equal(t, "180a0000", hex.EncodeToString(nlri))
}

// relayBodyNLRI returns the body NLRI section of a forwarded IPv4-unicast
// UPDATE. RFC 4271 Section 4.3: withdrawn-routes length, withdrawn routes,
// total-path-attribute length, attributes, then NLRI to the end of the body.
func relayBodyNLRI(t *testing.T, body []byte) []byte {
	t.Helper()
	require.GreaterOrEqual(t, len(body), 4, "an UPDATE body carries both length fields")
	withdrawnLen := int(binary.BigEndian.Uint16(body[0:2]))
	attrLenOff := 2 + withdrawnLen
	require.LessOrEqual(t, attrLenOff+2, len(body), "attribute-length field is inside the body")
	attrLen := int(binary.BigEndian.Uint16(body[attrLenOff : attrLenOff+2]))
	nlriOff := attrLenOff + 2 + attrLen
	require.LessOrEqual(t, nlriOff, len(body), "attribute block is inside the body")
	return body[nlriOff:]
}

// relayDispatchedNLRI returns the IPv4-unicast NLRI section a dispatched item
// carries. buildFwdBody hands a SAME-context destination raw wire bodies and a
// cross-context one a re-encoded message.Update, so a test that asserts on NLRI
// framing must read whichever form its destination received.
func relayDispatchedNLRI(t *testing.T, item *fwdItem) []byte {
	t.Helper()
	if len(item.rawBodies) > 0 {
		return relayBodyNLRI(t, item.rawBodies[0])
	}
	require.NotEmpty(t, item.updates, "a dispatch carries raw bodies or re-encoded updates")
	return item.updates[0].NLRI
}

// relayAddPathContexts re-registers the fixture's source RECEIVE context and
// destination SEND context, each declaring ADD-PATH for IPv4 unicast or not, and
// returns the source peer. Both directions matter: the source context decides
// the framing the reconstruction is built in, and the destination context
// decides the framing fwdReencodeNLRIs converts it to.
func relayAddPathContexts(t *testing.T, api *reactorAPIAdapter, srcAddPath, destAddPath bool) *Peer {
	t.Helper()

	registerContext := func(addPath bool) (*bgpctx.EncodingContext, bgpctx.ContextID) {
		ctx := bgpctx.EncodingContextForASN4(true)
		if addPath {
			ctx = bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
		}
		id, err := bgpctx.Registry.Register(ctx)
		require.NoError(t, err)
		return ctx, id
	}

	peer := func(addr string) *Peer {
		api.r.mu.RLock()
		p, found := api.r.findPeerByAddr(netip.MustParseAddr(addr))
		api.r.mu.RUnlock()
		require.True(t, found, "fixture peer %s", addr)
		return p
	}

	src := peer("10.0.0.1")
	_, srcID := registerContext(srcAddPath)
	src.recvCtxID = srcID
	srcSession := src.testInitialSync()
	srcSession.setRecvCtxID(srcID)
	srcSession.SetSourceID(src.SourceID())
	captureRecoveryFixtureOrigin(t, src, srcSession, srcID)

	dst := peer("10.0.0.2")
	destCtx, destID := registerContext(destAddPath)
	dst.sendCtx.Store(destCtx)
	dst.sendCtxID = destID
	dst.refreshForwardFacts()

	return src
}

// storedAddPathRoute is storedIPv4Route from the fixture source with the RFC
// 7911 fields an ADD-PATH source records: the bare prefix in NLRI, the
// identifier beside it.
func storedAddPathRoute(src *Peer, pathID uint32) rpc.StoredRoute {
	route := storedIPv4Route("10.0.0.1")
	route.PathID = pathID
	route.NLRIFraming = rpc.NLRIFramingPrefixOnly
	route.SourceOwner = src.sourceOwner
	route.SourcePolicyEpoch = src.sourcePolicyEpoch.Load()
	if session := src.currentSession(); session != nil {
		route.SourceReceipt = session.sourceReceiptID()
		route.SourceConnectionID = session.connectionID
	}
	return route
}

// relayIngressPathID is the identifier ze assigns to the relayed path, read from
// the generator the way the relay reaches it. The source of these fixtures
// declares ADD-PATH, so the path is keyed on the NLRI the source framed as well
// as on the identifier it chose (forward_path_id.go): one key per path, freed
// when ze relays that path's withdraw.
func relayIngressPathID(t *testing.T, src *Peer, received uint32) uint32 {
	t.Helper()
	origin := fwdPathIDFixturePeerOrigin(src)
	if session := src.currentSession(); session != nil {
		origin.connectionID = session.connectionID
	}
	memo := fwdPathIDMemo{origin: origin}
	id, known, err := memo.framed(family.IPv4Unicast, received, relayStoredNLRIWire, false)
	require.NoError(t, err)
	require.True(t, known, "an announcement always answers with an identifier")
	return id
}

// relayStoredNLRIWire is the RFC 4271 encoding of the prefix every stored route
// in these tests carries: 10.0.0.0/24, one length octet then three significant
// octets.
var relayStoredNLRIWire = []byte{0x18, 0x0a, 0x00, 0x00}

// relayStoredNLRIHex is storedIPv4Route's prefix as it appears on the wire,
// lowercased the way hex.EncodeToString writes it.
const relayStoredNLRIHex = "180a0000"

// relayStoredAttrsAlternateHex is storedIPv4Route's attribute block with the
// AS_PATH's first ASN changed (64496 -> 64498), so two fixtures differ in the
// one field a single UPDATE can state only once.
const relayStoredAttrsAlternateHex = "4001010040020E02030000FBF20000FC000000FBF140030401010101"

// storedIPv4RouteNLRI is storedIPv4Route carrying a caller-chosen prefix, for
// the tests that need several prefixes under one attribute block. The source is
// the fixture's own established peer, because a run is defined by sharing one,
// so a caller that could vary it could only build routes that never coalesce.
func storedIPv4RouteNLRI(nlri []byte) rpc.StoredRoute {
	route := storedIPv4Route("10.0.0.1")
	route.NLRI = nlri
	return route
}

// relayBodyNLRIBytes is relayBodyNLRI without the *testing.T, for readers that
// run inside a polling loop where a require would call FailNow off the test
// goroutine. It answers nil for a body it cannot walk.
func relayBodyNLRIBytes(body []byte) []byte {
	if len(body) < 4 {
		return nil
	}
	withdrawnLen := int(binary.BigEndian.Uint16(body[0:2]))
	attrLenOff := 2 + withdrawnLen
	if attrLenOff+2 > len(body) {
		return nil
	}
	attrLen := int(binary.BigEndian.Uint16(body[attrLenOff : attrLenOff+2]))
	nlriOff := attrLenOff + 2 + attrLen
	if nlriOff > len(body) {
		return nil
	}
	return body[nlriOff:]
}

// TestRelayAddPathRoundTrip verifies a route stored from an ADD-PATH source is
// relayed, and reaches each destination in that destination's own framing.
//
// VALIDATES: AC-1 -- routes from an ADD-PATH source are relayed rather than
// refused, and the wire is well formed for an ADD-PATH destination and for one
// without. The reconstruction is built in the SOURCE context (RFC 7911 Section 3
// prepends four octets there) and fwdReencodeNLRIs converts per destination.
// PREVENTS: the regression the blanket refusal carried -- ONE ADD-PATH source
// killing peer-up replay of its routes to EVERY destination, which on a route
// server is the common case. It also prevents the opposite defect: emitting the
// bare prefix under an ADD-PATH context, where the destination reads the first
// four NLRI bytes as an identifier and resets the session.
func TestRelayAddPathRoundTrip(t *testing.T) {
	const sourcePathID = 7

	for _, tc := range []struct {
		name        string
		destAddPath bool
	}{
		{"destination reads path identifiers", true},
		{"destination reads none", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api, cache, dispatched, mu, done := relayFixture(t)
			src := relayAddPathContexts(t, api, true, tc.destAddPath)

			item := relayDispatchedItemFor(t, api, dispatched, mu, done,
				storedAddPathRoute(src, sourcePathID))
			nlri := relayDispatchedNLRI(t, &item)

			if !tc.destAddPath {
				assert.Equal(t, "180a0000", hex.EncodeToString(nlri),
					"a destination without ADD-PATH receives the bare RFC 4271 prefix")
				return
			}

			require.Len(t, nlri, relayPathIDLen+4,
				"RFC 7911 Section 3: the NLRI encoding is extended by prepending the four-octet Path Identifier")
			assert.Equal(t, "180a0000", hex.EncodeToString(nlri[relayPathIDLen:]),
				"the prefix reaches the destination unchanged")
			assert.Equal(t, relayIngressPathID(t, src, sourcePathID), binary.BigEndian.Uint32(nlri),
				"RFC 7911 Section 2: a re-advertised route carries ze's own identifier for this ingress path")

			require.Eventually(t, func() bool { return cache.Len() == 0 }, 2*time.Second, 10*time.Millisecond,
				"relay cache entry must be evicted, returning its pooled buffer")
		})
	}
}

// TestRelayMultiPathPreserved verifies two paths for ONE prefix both survive the
// replay, under two distinct identifiers at the destination.
//
// VALIDATES: AC-2 -- multi-path is representable across the relay. The stored
// path identifier travels on rpc.StoredRoute, so two stored paths stay two paths.
// PREVENTS: the failure that ruled out tagging the reconstruction with a
// non-ADD-PATH context -- N stored paths each emitted with no identifier, so the
// destination receives one prefix N times under RFC 7911 Section 5 replacement
// semantics and keeps exactly one. Silent route loss on a route server.
func TestRelayMultiPathPreserved(t *testing.T) {
	api, _, dispatched, mu, _ := relayFixture(t)
	src := relayAddPathContexts(t, api, true, true)

	routes := []rpc.StoredRoute{
		storedAddPathRoute(src, 1),
		storedAddPathRoute(src, 2),
	}
	require.NoError(t, api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"), routes, plugin.OperatorSender()))

	want := map[uint32]string{
		relayIngressPathID(t, src, 1): relayStoredNLRIHex,
		relayIngressPathID(t, src, 2): relayStoredNLRIHex,
	}

	// The assertion is on the PATHS the destination receives, not on how many
	// messages carry them. These two share every field a reconstruction states
	// once, so they coalesce into one UPDATE whose NLRI section holds both, and
	// RFC 7911 Section 3 gives each element its own identifier there. Counting
	// dispatches pinned the framing instead of the requirement, and the
	// requirement is that neither path is lost.
	got, ok := relayAwaitDispatchedPaths(dispatched, mu, len(want))
	require.True(t, ok, "both relayed paths never reached the forward pool, got %v", got)
	assert.Equal(t, want, got,
		"two paths for one prefix reach the destination under two identifiers, both carrying the prefix")
}

// TestRelayCoalescesARunIntoTheMessageTheSourceSent verifies the replay rebuilds
// the source's message framing instead of emitting one UPDATE per stored prefix.
//
// VALIDATES: stored routes sharing the source, family, attribute block, next hop
// and framing are relayed in ONE UPDATE carrying every prefix.
// PREVENTS: the two rails disagreeing about message SHAPE, which made an egress
// policy's outcome depend on scheduling. A live forward rebuilds the received
// UPDATE whole, so a modification that pushes it past the RFC 8654 ceiling is
// refused and the route suppressed; the replay used to hand the same prefixes to
// the same policy one at a time, where the modification always fit. A peer that
// established a moment late therefore got routes the policy had refused to the
// peer that established on time. It is also what made a 16373-prefix UPDATE
// replay as 16373 messages, exhausting the read-buffer pool
// (plan/journal/transient-failure-treated-as-fatal.md).
func TestRelayCoalescesARunIntoTheMessageTheSourceSent(t *testing.T) {
	api, _, dispatched, mu, done := relayFixture(t)
	relayAddPathContexts(t, api, false, false)

	routes := []rpc.StoredRoute{
		storedIPv4RouteNLRI([]byte{0x18, 0x0a, 0x00, 0x00}),
		storedIPv4RouteNLRI([]byte{0x18, 0x0a, 0x01, 0x00}),
		storedIPv4RouteNLRI([]byte{0x18, 0x0a, 0x02, 0x00}),
	}
	require.NoError(t, api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"), routes, plugin.OperatorSender()))

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the coalesced relay never reached the forward pool")
	}

	mu.Lock()
	items := append([]fwdItem(nil), (*dispatched)...)
	mu.Unlock()
	require.Len(t, items, 1, "three prefixes sharing one attribute block are ONE UPDATE, as the source sent them")
	assert.Equal(t, "180a0000180a0100180a0200",
		hex.EncodeToString(relayDispatchedNLRI(t, &items[0])),
		"the NLRI section carries every prefix of the run, in the order it was stored")
}

// TestRelaySplitsARunOnAChangeOfAttributes verifies coalescing stops where the
// source's own framing had to.
//
// VALIDATES: routes whose attribute blocks differ are relayed in separate
// UPDATEs.
// PREVENTS: the defect coalescing could introduce. One UPDATE states ONE
// attribute block for every prefix in it (RFC 4271 Section 4.3), so merging two
// blocks would silently advertise the first route's attributes for the second's
// prefix -- a route server handing a peer the wrong AS_PATH.
func TestRelaySplitsARunOnAChangeOfAttributes(t *testing.T) {
	api, _, dispatched, mu, done := relayFixture(t)
	relayAddPathContexts(t, api, false, false)

	first := storedIPv4RouteNLRI([]byte{0x18, 0x0a, 0x00, 0x00})
	second := storedIPv4RouteNLRI([]byte{0x18, 0x0a, 0x01, 0x00})
	second.Attr = mustHex(t, relayStoredAttrsAlternateHex)
	require.NotEqual(t, first.Attr, second.Attr, "the fixture must actually differ, or this proves nothing")

	require.NoError(t, api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
		[]rpc.StoredRoute{first, second}, plugin.OperatorSender()))

	for range 2 {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("a relayed route never reached the forward pool")
		}
	}

	mu.Lock()
	items := append([]fwdItem(nil), (*dispatched)...)
	mu.Unlock()
	require.Len(t, items, 2, "a change of attribute block ends the run")

	var carried []string
	for _, item := range items {
		carried = append(carried, hex.EncodeToString(relayDispatchedNLRI(t, &item)))
	}
	assert.ElementsMatch(t, []string{"180a0000", "180a0100"}, carried,
		"each attribute block carries only its own prefix")
}

// relayAwaitDispatchedPaths polls the dispatch record until it holds want
// distinct path identifiers, and returns what it found. It takes no *testing.T
// on purpose: it runs inside a polling loop, where a require would call FailNow
// off the test goroutine.
func relayAwaitDispatchedPaths(dispatched *[]fwdItem, mu *sync.Mutex, want int) (map[uint32]string, bool) {
	deadline := time.Now().Add(2 * time.Second)
	var paths map[uint32]string
	for {
		mu.Lock()
		items := append([]fwdItem(nil), (*dispatched)...)
		mu.Unlock()
		paths = relayDispatchedPaths(items)
		if len(paths) >= want || time.Now().After(deadline) {
			return paths, len(paths) == want
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// relayDispatchedPaths walks every dispatched body's NLRI section and returns
// each path identifier with the prefix it carries.
//
// It SPLITS the section rather than reading one element. A reconstruction now
// carries every path its run coalesced, and RFC 7911 Section 3 frames each NLRI
// with its own identifier, so the section is a sequence: a reader that took the
// first element would pass while the rest were silently dropped.
func relayDispatchedPaths(items []fwdItem) map[uint32]string {
	paths := make(map[uint32]string)
	for index := range items {
		nlri := relayDispatchedBytes(&items[index])
		for off := 0; off+relayPathIDLen < len(nlri); {
			id := binary.BigEndian.Uint32(nlri[off:])
			off += relayPathIDLen
			octets := (int(nlri[off]) + 7) / 8
			if off+1+octets > len(nlri) {
				return paths
			}
			paths[id] = hex.EncodeToString(nlri[off : off+1+octets])
			off += 1 + octets
		}
	}
	return paths
}

// relayDispatchedBytes is relayDispatchedNLRI without the *testing.T, for the
// polling reader above.
func relayDispatchedBytes(item *fwdItem) []byte {
	if len(item.rawBodies) > 0 {
		return relayBodyNLRIBytes(item.rawBodies[0])
	}
	if len(item.updates) == 0 {
		return nil
	}
	return item.updates[0].NLRI
}

// TestRelayAddPathZeroPathIDIsRelayed verifies a stored path identifier of 0 is
// a value rather than an absence.
//
// VALIDATES: AC-1 at the boundary. RFC 7911 Section 3 reserves no identifier, so
// 0 is legal and its route must reach the destination like any other.
// PREVENTS: the reason rpc.StoredRoute carries a framing marker beside the
// identifier. An encoder keyed on "path-id is non-zero" writes the bare prefix
// for identifier 0; the source context declares ADD-PATH, so the four octets the
// reader expects are the prefix, and the route is lost. That rule was live in
// prefixToWireHex, on the storage side of the same path.
func TestRelayAddPathZeroPathIDIsRelayed(t *testing.T) {
	api, _, dispatched, mu, done := relayFixture(t)
	src := relayAddPathContexts(t, api, true, true)

	item := relayDispatchedItemFor(t, api, dispatched, mu, done, storedAddPathRoute(src, 0))
	nlri := relayDispatchedNLRI(t, &item)

	require.Len(t, nlri, relayPathIDLen+4, "identifier 0 is encoded, not omitted")
	assert.Equal(t, "180a0000", hex.EncodeToString(nlri[relayPathIDLen:]),
		"the prefix survives an identifier of 0")
	assert.Equal(t, relayIngressPathID(t, src, 0), binary.BigEndian.Uint32(nlri),
		"the path arriving under identifier 0 gets ze's own identifier like any other")
}

// TestRelayStoredRouteRefusesUnrecordedFraming verifies the ONE case that stays
// unencodable: a producer that did not record its NLRI framing, under a source
// session that declares ADD-PATH.
//
// VALIDATES: the narrowed refusal. It keys on the ROUTE, not on the source peer,
// so it can only fire for a forked bgp-adj-rib-in built against the
// rpc.StoredRoute that had no framing field.
// PREVENTS: both halves of guessing. Emitting a bare prefix under an ADD-PATH
// context corrupts the destination's parse; inventing identifier 0 merges every
// path of the prefix into one.
func TestRelayStoredRouteRefusesUnrecordedFraming(t *testing.T) {
	t.Run("add-path source refuses", func(t *testing.T) {
		api, cache, dispatched, mu, _ := relayFixture(t)
		relayAddPathContexts(t, api, true, true)

		// storedIPv4Route carries no framing: the zero value is what an older
		// forked producer sends.
		relayErr := api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"),
			[]rpc.StoredRoute{storedIPv4Route("10.0.0.1")}, plugin.OperatorSender())
		require.ErrorIs(t, relayErr, errRelayNLRIFraming, "an unrecorded framing must be refused")

		mu.Lock()
		assert.Empty(t, *dispatched, "nothing may reach the wire for an unencodable route")
		mu.Unlock()
		assert.Equal(t, 0, cache.Len(), "a refused relay must leave no cache entry")
	})

	t.Run("source without add-path relays", func(t *testing.T) {
		api, _, dispatched, mu, done := relayFixture(t)
		relayAddPathContexts(t, api, false, false)

		item := relayDispatchedItemFor(t, api, dispatched, mu, done, storedIPv4Route("10.0.0.1"))
		assert.Equal(t, "180a0000", hex.EncodeToString(relayDispatchedNLRI(t, &item)),
			"a source that declares no ADD-PATH has one framing, so the marker is not consulted")
	})
}

// TestRelayStoredRouteIPv6RunStaysInStdPool verifies that replaying a full 4K
// IPv6 UPDATE run from a standard (non-Extended-Message) source compacts the
// stored MP_REACH_NLRI out of the scratch buffer and coalesces within the 4K
// UPDATE ceiling without touching bufMuxExt.
//
// VALIDATES: standard 4K peer replays never fail with errRelayBufferPool when
// the shared pool budget leaves no room for an 8 MB bufMuxExt block.
// PREVENTS: buildRelayUpdate requesting a 64K buffer because stored Attr
// still carries the source's full MP_REACH_NLRI alongside all run NLRIs.
func TestRelayStoredRouteIPv6RunStaysInStdPool(t *testing.T) {
	bufMuxGlobalMu.Lock()
	defer bufMuxGlobalMu.Unlock()

	oldStdBudget := bufMuxStd.mux.budget
	oldExtBudget := bufMuxExt.mux.budget
	defer func() {
		bufMuxStd.mux.mu.Lock()
		bufMuxStd.mux.budget = oldStdBudget
		bufMuxStd.mux.mu.Unlock()
		bufMuxExt.mux.mu.Lock()
		bufMuxExt.mux.budget = oldExtBudget
		bufMuxExt.mux.mu.Unlock()
	}()

	// Cap the shared budget so bufMuxStd can serve 4K buffers while bufMuxExt
	// cannot grow a new 64K block (mimics minPoolBudget after bufMuxStd grows
	// to >=2 blocks). Swap in a fresh empty bufMuxExt so any accidental 64K
	// Get() hits growLocked and fails immediately.
	oldExt := bufMuxExt
	bufMuxExt = newProbedPool(message.ExtMsgLen, bufMuxBlockSize)
	defer func() { bufMuxExt = oldExt }()

	stdBlockBytes := int64(bufMuxBlockSize * message.MaxMsgLen)
	cb := newCombinedBudget(stdBlockBytes * 4) // 2 MB: fits 4K blocks, never an 8 MB 64K block
	bufMuxStd.setBudget(cb)
	bufMuxExt.setBudget(cb)

	api, cache, dispatched, mu, done := relayFixture(t)

	// Build 500 distinct IPv6 /48 NLRIs (7 bytes each = 3500 bytes) and a
	// realistic stored Attr carrying ORIGIN + AS_PATH + a ~3525-byte
	// MP_REACH_NLRI (total Attr ~3555 bytes, so attrLen + runNLRILen > 7000).
	nextHop := mustHex(t, "20010db8000000000000000000000001")
	const routeCount = 500
	var allNLRIs []byte
	nlris := make([][]byte, routeCount)
	for i := range routeCount {
		var p [7]byte
		p[0] = 48
		p[1] = 0x20
		p[2] = 0x01
		p[3] = 0x0d
		p[4] = 0xb8
		p[5] = byte(i >> 8)
		p[6] = byte(i)
		allNLRIs = append(allNLRIs, p[:]...)
		nlris[i] = bytes.Clone(p[:])
	}

	var attrBuf [message.MaxMsgLen]byte
	off := 0
	off += copy(attrBuf[off:], mustHex(t, "4001010040020602010000FDE9")) // ORIGIN IGP + AS_PATH [65001]
	off += writeMPReach(attrBuf[:], off, family.IPv6Unicast, nextHop, allNLRIs)

	routes := make([]rpc.StoredRoute, routeCount)
	for i := range routeCount {
		routes[i] = rpc.StoredRoute{
			SourcePeer:  "10.0.0.1",
			Family:      "ipv6/unicast",
			Attr:        attrBuf[:off],
			NextHop:     nextHop,
			NLRI:        nlris[i],
			NLRIFraming: rpc.NLRIFramingPrefixOnly,
		}
	}

	require.NoError(t, api.RelayStoredRoute(netip.MustParseAddr("10.0.0.2"), routes, plugin.OperatorSender()))

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for relayed IPv6 UPDATE dispatch")
	}

	extAlloc, extInUse := bufMuxExt.Stats()
	assert.Equal(t, 0, extAlloc, "standard 4K IPv6 replay must not allocate from bufMuxExt")
	assert.Equal(t, 0, extInUse, "standard 4K IPv6 replay must leave bufMuxExt untouched")

	mu.Lock()
	totalBodies := 0
	for _, item := range *dispatched {
		for _, body := range item.rawBodies {
			assert.LessOrEqual(t, len(body), message.MaxMsgLen-message.HeaderLen,
				"replayed body for a 4K source must stay within the 4K UPDATE ceiling")
			totalBodies++
		}
	}
	mu.Unlock()
	assert.GreaterOrEqual(t, totalBodies, 1, "at least one IPv6 UPDATE body must be dispatched")
	assert.Equal(t, 0, cache.Len(), "relay cache entry must be fully released")
}
