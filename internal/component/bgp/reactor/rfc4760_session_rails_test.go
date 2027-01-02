// Design: docs/architecture/update-building.md -- the build path and the forward path of an UPDATE
// RFC: standards/rfc/short/rfc4760.md -- Section 3, what an UPDATE with MP_REACH_NLRI carries beside it
// Related: reactor_api_batch.go -- planBatchAttrs, the batch rail
// Related: peer_rib_routes.go -- buildQueuedRoutesUpdate, the queued rail
// Related: forward_local_pref.go -- applyFactsLocalPref, the LOCAL_PREF of the three relay rails
// Related: rfc7947_stale_offer_test.go -- heldRoute, a received route that is offered again
// Related: replay_live_octets_test.go -- storedByAdjRIBIn, a received route that is stored
// Related: ../plugins/adj_rib_in/compact_attributes.go -- copyBaseAttributes, what a stored route keeps

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// The IPv6 route of these tests: 2001:db8:7::/64, and its next hop.
const (
	railsPrefix  = "2001:db8:7::/64"
	railsNextHop = "2001:db8:1::1"
	// replayLocal is Ze's own address on the session that a stored route is replayed to.
	replayLocal = "2001:db8:2::1"
)

// railsNLRI is railsPrefix on the wire.
var railsNLRI = []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x07, 0x00, 0x00}

// railsReach answers the MP_REACH_NLRI value of the route, the one attribute that
// puts a message under RFC 4760 Section 3.
func railsReach(t *testing.T) []byte {
	t.Helper()
	return mpReachIPv6Attr(t, railsNLRI, railsNextHop)[3:]
}

// announceToBothPeers announces the route in one batch of the API to an external
// neighbor, AS 65001, and an internal one. Ze is AS 65000. With queued, the batch
// arrives while the sessions still hold announcements for their initial sync, and
// the drain writes it. attrs are the attributes the route states, nil for none. It
// answers the attributes of the one UPDATE each neighbor is sent.
func announceToBothPeers(t *testing.T, queued bool, attrs *attribute.Builder) (external, internal map[attribute.AttributeCode][]byte) {
	t.Helper()
	r := &Reactor{config: &Config{LocalAS: 65000}, attrModHandlers: attrModHandlersWithDefaults(),
		peers: map[netip.AddrPort]*Peer{}}
	conns := map[uint32]*recordingConn{}
	for peerAS, address := range map[uint32]string{65001: "10.0.0.2", 65000: "10.0.0.3"} {
		peer, conn := newInitialSyncPeer(t, true, family.IPv6Unicast)
		peer.settings.Address, peer.addrString = netip.MustParseAddr(address), address
		peer.settings.PeerAS = peerAS
		negotiateForwardTestFamilies(peer, family.IPv6Unicast)
		peer.setEncodingContexts(peer.session.negotiated)
		peer.refreshLinkScopeFrom(nil) // no interface of the test host is on link
		if !queued {
			peer.setTestInitialSync(0, false)
		}
		r.peers[peer.settings.PeerKey()] = peer
		conns[peerAS] = conn
	}
	require.NoError(t, (&reactorAPIAdapter{r: r}).AnnounceNLRIBatch(t.Context(), selector.All(), bgptypes.NLRIBatch{
		Family:  family.IPv6Unicast,
		NLRIs:   []nlri.NLRI{ipv6PrefixNLRI(t, railsPrefix)},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr(railsNextHop)),
		Attrs:   attrs,
	}, plugin.OperatorSender()))
	if queued {
		for _, peer := range r.peers {
			require.Len(t, peer.opQueue, 1, "precondition: the route waits for the initial sync")
			require.Empty(t, conns[peer.settings.PeerAS].written(), "precondition: nothing is written before the drain")
			peer.runInitialSyncNow()
		}
	}
	sent := func(peerAS uint32) map[attribute.AttributeCode][]byte {
		var announced [][]byte
		for _, body := range updateBodies(t, conns[peerAS].written()) {
			if bodyIsReachable(body) { // the drain also writes the End-of-RIB
				announced = append(announced, body)
			}
		}
		require.Len(t, announced, 1, "AS %d is sent the route once", peerAS)
		once := attributesOnce(t, announced[0])
		require.Equal(t, railsReach(t), once[attribute.AttrMPReachNLRI])
		return once
	}
	return sent(65001), sent(65000)
}

// statedRailsAttributes are attributes that differ from every default of Ze: ORIGIN
// INCOMPLETE, AS_PATH 64999 and LOCAL_PREF 250.
func statedRailsAttributes() *attribute.Builder {
	attrs := attribute.NewBuilder()
	attrs.SetOrigin(uint8(attribute.OriginIncomplete))
	attrs.SetASPath([]uint32{64999})
	attrs.SetLocalPref(250)
	return attrs
}

// TestRFC4760AnnounceRailsCarryOriginAndASPath announces an IPv6 route that states
// no attribute, in one batch to an external and an internal neighbor, on the two
// rails that announce a route Ze originates. A route that states its attributes is
// announced the same way.
//
// RFC 4760 Section 3: "An UPDATE message that carries the MP_REACH_NLRI MUST also
// carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP
// exchanges)."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the bare route leaves with
// ORIGIN IGP, and with AS_PATH 65000 to the external neighbor or an AS_PATH of no
// octet to the internal one. The stated route keeps its ORIGIN and its path, so the
// values of the bare one are defaults and not constants.
// PREVENTS: a rail sending only the attributes that the route states.
//
// RFC requirement: RFC4760-3-3 negative -- an IPv6 route that states no ORIGIN and no AS_PATH still leaves with each of them once beside its MP_REACH_NLRI on the batch and queued announce rails: ORIGIN IGP, and AS_PATH 65000 on eBGP or an empty AS_PATH on iBGP. A route that states ORIGIN INCOMPLETE and AS_PATH 64999 leaves with those.
func TestRFC4760AnnounceRailsCarryOriginAndASPath(t *testing.T) {
	for name, queued := range map[string]bool{"batch": false, "queued": true} {
		t.Run(name+"/bare", func(t *testing.T) {
			external, internal := announceToBothPeers(t, queued, nil)
			assert.Equal(t, asSequence4(65000), external[attribute.AttrASPath], "AS_PATH on eBGP")
			require.Contains(t, internal, attribute.AttrASPath, "AS_PATH is there on iBGP")
			assert.Empty(t, internal[attribute.AttrASPath], "AS_PATH holds no segment on iBGP")
			assert.Equal(t, []byte{byte(attribute.OriginIGP)}, external[attribute.AttrOrigin], "ORIGIN on eBGP")
			assert.Equal(t, []byte{byte(attribute.OriginIGP)}, internal[attribute.AttrOrigin], "ORIGIN on iBGP")
		})
		t.Run(name+"/stated", func(t *testing.T) {
			external, internal := announceToBothPeers(t, queued, statedRailsAttributes())
			assert.Equal(t, asSequence4(65000, 64999), external[attribute.AttrASPath], "AS_PATH on eBGP")
			assert.Equal(t, asSequence4(64999), internal[attribute.AttrASPath], "AS_PATH on iBGP")
			assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, external[attribute.AttrOrigin], "ORIGIN on eBGP")
			assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, internal[attribute.AttrOrigin], "ORIGIN on iBGP")
		})
	}
}

// TestRFC4760AnnounceRailsCarryLocalPrefTowardInternalPeer makes announcements of
// its own on the same two rails, and reads LOCAL_PREF.
//
// RFC 4760 Section 3: "Moreover, in IBGP exchanges such a message MUST also carry
// the LOCAL_PREF attribute."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the bare route leaves with
// LOCAL_PREF 100 to the internal neighbor, and the stated one with its own 250. The
// external neighbor of the same batch is sent none.
// PREVENTS: a rail sending LOCAL_PREF only when the route states it, or sending it
// on every session.
//
// RFC requirement: RFC4760-3-4 negative -- an IPv6 route that states no LOCAL_PREF still leaves with LOCAL_PREF 100 once beside its MP_REACH_NLRI toward an internal neighbor on the batch and queued announce rails, and a route that states 250 leaves with 250. An external neighbor in the same batch is sent no LOCAL_PREF.
func TestRFC4760AnnounceRailsCarryLocalPrefTowardInternalPeer(t *testing.T) {
	for name, queued := range map[string]bool{"batch": false, "queued": true} {
		t.Run(name+"/bare", func(t *testing.T) {
			external, internal := announceToBothPeers(t, queued, nil)
			assert.Equal(t, []byte{0, 0, 0, 100}, internal[attribute.AttrLocalPref], "LOCAL_PREF on iBGP")
			assert.NotContains(t, external, attribute.AttrLocalPref, "LOCAL_PREF on eBGP")
		})
		t.Run(name+"/stated", func(t *testing.T) {
			external, internal := announceToBothPeers(t, queued, statedRailsAttributes())
			assert.Equal(t, []byte{0, 0, 0, 250}, internal[attribute.AttrLocalPref], "LOCAL_PREF on iBGP")
			assert.NotContains(t, external, attribute.AttrLocalPref, "LOCAL_PREF on eBGP")
		})
	}
}

// railsReceived answers the UPDATE body in which the external peer AS 65001 sent the
// route, with ORIGIN INCOMPLETE and no LOCAL_PREF.
func railsReceived(t *testing.T) []byte {
	t.Helper()
	reach, _ := prePolicyRailMPReach(family.IPv6Unicast, netip.MustParseAddr(railsNextHop).AsSlice(), railsNLRI)
	received := prePolicyRailBody(nil, reach,
		makeAttr(0x40, byte(attribute.AttrOrigin), []byte{byte(attribute.OriginIncomplete)}), prePolicyRailPath)
	require.NotContains(t, attributesOnce(t, received), attribute.AttrLocalPref, "precondition: the source sent no LOCAL_PREF")
	return received
}

// relayedRoute relays the route of railsReceived to a neighbor of AS peerAS. It
// answers the attributes of the UPDATE that rail puts on the neighbor's connection.
//
// On the rail "stale" the first send is followed by a change of export policy and an
// offer of the route at stale level 2, and the answer is that second send. Ze's
// default withholds a long-lived stale route from a neighbor that did not advertise
// LLGR (RFC 9494 Section 4.3). Where the operator set advertise-llgr-stale, an
// internal one gets it with NO_EXPORT and LOCAL_PREF 0 (Section 4.6). Both are the
// answer of bgp-gr's llgr-egress, so here the filter answers as llgr-egress does for
// a neighbor that advertised LLGR (staleFilterAnswer).
func relayedRoute(t *testing.T, rail string, peerAS uint32) map[attribute.AttributeCode][]byte {
	t.Helper()
	received := railsReceived(t)
	neighbor := func(s *PeerSettings) { s.PeerAS = peerAS }
	if rail != "stale" {
		return attributesOnce(t, holdReceivedRoute(t, rail, family.IPv6Unicast, railsNLRI, received, neighbor, nil).sent)
	}
	held := holdReceivedRoute(t, "general", family.IPv6Unicast, railsNLRI, received, neighbor, nil)
	_, _, _, recorded := attribute.AttrFind(replayedInput(t, held.first).Attributes, attribute.AttrLocalPref)
	require.False(t, recorded, "the input of the offer holds no LOCAL_PREF, whatever the first send carried")
	next := answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "passes", "stale")
	again := held.offerAgain(t, 2, &next)
	require.False(t, holdsLLGRStale(t, held.sent))
	require.True(t, holdsLLGRStale(t, again), "the second send is the long-lived stale one")
	return attributesOnce(t, again)
}

// TestRFC4760RelayCarriesOriginAndASPath makes relays of its own on the same three
// rails, and reads ORIGIN and AS_PATH.
//
// RFC 4760 Section 3: "An UPDATE message that carries the MP_REACH_NLRI MUST also
// carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP
// exchanges)."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: each neighbor is sent the
// received ORIGIN INCOMPLETE. The external one is sent Ze's AS, then the received
// path, and the internal one the received path.
// PREVENTS: the stale rail, which writes the received UPDATE again from its recorded
// attributes, leaving one of them out.
//
// RFC requirement: RFC4760-3-3 positive -- an IPv6 route received with ORIGIN INCOMPLETE and AS_PATH 65001 is relayed in MP_REACH_NLRI with ORIGIN INCOMPLETE and with AS_PATH 65000 65001 on eBGP or 65001 on iBGP, each once, on the general forward rail, the route-server rail, and the stale readvertise rail after a change of export policy. In the stale case, at stale level 2, the export filter answers as llgr-egress does for a neighbor that advertised LLGR.
func TestRFC4760RelayCarriesOriginAndASPath(t *testing.T) {
	for _, rail := range []string{"general", "route-server", "stale"} {
		for name, neighbor := range map[string]struct {
			peerAS uint32
			path   []byte
		}{
			"internal": {65000, asSequence4(65001)},
			"external": {65003, asSequence4(65000, 65001)},
		} {
			t.Run(rail+"/"+name, func(t *testing.T) {
				sent := relayedRoute(t, rail, neighbor.peerAS)
				require.Equal(t, railsReach(t), sent[attribute.AttrMPReachNLRI], "the route")
				assert.Equal(t, neighbor.path, sent[attribute.AttrASPath], "AS_PATH")
				assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, sent[attribute.AttrOrigin], "ORIGIN as received")
			})
		}
	}
}

// replayedRoute gives the route of railsReceived to bgp-adj-rib-in, and then replays
// what it stored to a neighbor of AS peerAS that was sent nothing before, as Ze does
// for a neighbor that comes up later. It answers the attributes of the one UPDATE on
// the neighbor's connection. Ze's end of that session is replayLocal, which a policy
// with no next hop of its own puts into the route toward an external neighbor.
func replayedRoute(t *testing.T, peerAS uint32) map[attribute.AttributeCode][]byte {
	t.Helper()
	f := ownershipRailNew(t, nil)
	f.source.recvCtxID = f.ctxID
	f.source.settings.GlobalLocalAS = 65000
	f.source.refreshForwardFacts()
	peer := f.destination
	peer.settings.GlobalLocalAS, peer.settings.PeerAS = 65000, peerAS
	peer.settings.LocalAddress = netip.MustParseAddr(replayLocal)
	// RFC 8212 Section 3: an external neighbor is sent nothing without an export policy.
	peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer.negotiated.Load().families[family.IPv6Unicast] = true
	peer.session.negotiated = forwardFixtureNegotiation(peer)
	peer.refreshForwardFacts()

	routes := storedByAdjRIBIn(t, f.ctxID, railsReceived(t))
	require.Len(t, routes, 1, "precondition: the store holds the route")
	_, _, _, kept := attribute.AttrFind(routes[0].Attr, attribute.AttrMPReachNLRI)
	require.False(t, kept, "precondition: the store keeps its own copy, without MP_REACH_NLRI")
	routes[0].SourcePolicyEpoch = f.source.sourcePolicyEpoch.Load()
	require.Empty(t, f.conn.written(), "precondition: the neighbor was sent nothing")

	api := &reactorAPIAdapter{r: f.r}
	require.NoError(t, api.RelayStoredRoute(peer.Settings().Address, routes, plugin.OperatorSender()))
	forwardSocketBarrier(t, f.r)
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1, "the replay is one UPDATE")
	return attributesOnce(t, bodies[0])
}

// TestRFC4760StoredReplayCarriesOriginAndASPath replays a route that bgp-adj-rib-in
// stored. The store keeps a copy of the received attributes that leaves some out by
// their type code, and the UPDATE is built again from that copy.
//
// RFC 4760 Section 3: "An UPDATE message that carries the MP_REACH_NLRI MUST also
// carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP
// exchanges)."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: each neighbor is sent the
// received ORIGIN INCOMPLETE. The external one is sent Ze's AS, then the received
// path, and the internal one the received path.
// PREVENTS: the store leaving one of the two attributes out, so that only a neighbor
// that comes up later is sent the route without it.
//
// RFC requirement: RFC4760-3-3 positive -- an IPv6 route received with ORIGIN INCOMPLETE and AS_PATH 65001, stored by bgp-adj-rib-in and replayed from that store through RelayStoredRoute to a neighbor that was sent nothing before, leaves in MP_REACH_NLRI with ORIGIN INCOMPLETE and with AS_PATH 65000 65001 on eBGP or 65001 on iBGP, each once.
func TestRFC4760StoredReplayCarriesOriginAndASPath(t *testing.T) {
	for name, neighbor := range map[string]struct {
		peerAS  uint32
		path    []byte
		nextHop string
	}{
		"internal": {65000, asSequence4(65001), railsNextHop},
		"external": {65003, asSequence4(65000, 65001), replayLocal},
	} {
		t.Run(name, func(t *testing.T) {
			sent := replayedRoute(t, neighbor.peerAS)
			require.Equal(t, mpReachIPv6Attr(t, railsNLRI, neighbor.nextHop)[3:], sent[attribute.AttrMPReachNLRI], "the route")
			assert.Equal(t, neighbor.path, sent[attribute.AttrASPath], "AS_PATH")
			assert.Equal(t, []byte{byte(attribute.OriginIncomplete)}, sent[attribute.AttrOrigin], "ORIGIN as received")
		})
	}
}

// TestRFC4760RelayCarriesLocalPrefTowardInternalPeer relays an IPv6 route, learned
// from an external peer and so without LOCAL_PREF, on the general forward rail, on
// the route-server rail, and on the stale rail after a change of export policy.
//
// RFC 4760 Section 3: "Moreover, in IBGP exchanges such a message MUST also carry
// the LOCAL_PREF attribute."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: on each rail the internal
// neighbor is sent the route in MP_REACH_NLRI with LOCAL_PREF 100, and the external
// one is sent the same MP_REACH_NLRI with no LOCAL_PREF.
// PREVENTS: a relayed route reaching an internal neighbor without the attribute,
// which that neighbor must treat as an error. The stale rail starts from the route
// as it was received, so it cannot inherit the attribute from the first send.
//
// RFC requirement: RFC4760-3-4 positive -- an IPv6 route learned on eBGP without LOCAL_PREF is relayed in MP_REACH_NLRI with LOCAL_PREF 100 to an internal neighbor, and with no LOCAL_PREF to an external one, on the general forward rail, the route-server rail, and the stale readvertise rail after a change of export policy. In the stale case, at stale level 2, the export filter answers as llgr-egress does for a neighbor that advertised LLGR.
func TestRFC4760RelayCarriesLocalPrefTowardInternalPeer(t *testing.T) {
	for _, rail := range []string{"general", "route-server", "stale"} {
		t.Run(rail+"/internal", func(t *testing.T) {
			sent := relayedRoute(t, rail, 65000)
			require.Equal(t, railsReach(t), sent[attribute.AttrMPReachNLRI], "the route")
			require.Equal(t, []byte{0, 0, 0, 100}, sent[attribute.AttrLocalPref], "LOCAL_PREF 100 to an internal neighbor")
		})
		t.Run(rail+"/external", func(t *testing.T) {
			sent := relayedRoute(t, rail, 65003)
			require.Equal(t, railsReach(t), sent[attribute.AttrMPReachNLRI], "the route")
			require.NotContains(t, sent, attribute.AttrLocalPref, "no LOCAL_PREF to an external neighbor")
		})
	}
}
