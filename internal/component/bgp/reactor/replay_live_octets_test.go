// Design: docs/architecture/plugin/rib-storage-design.md -- what a replay gives back of a received UPDATE
// RFC naming: untagged -- compares the two ways a received route leaves Ze, not a requirement of one RFC
// Related: relay_payload.go -- writeRelayPayload, which puts NEXT_HOP back
// Related: relay_nexthop_place_test.go -- the place of NEXT_HOP alone

package reactor

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// storedByAdjRIBIn delivers one received UPDATE to bgp-adj-rib-in, started by its
// registered entry point, and returns the page that a replay of it reads.
func storedByAdjRIBIn(t *testing.T, contextID bgpctx.ContextID, body []byte) []rpc.StoredRoute {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	registration := registry.Lookup("bgp-adj-rib-in")
	require.NotNil(t, registration)
	engine := pluginengine.Start(t, pluginengine.TransportBridge, registration.RunEngine)
	update := wireu.NewWireUpdate(body, contextID)
	attributes, err := update.Attrs()
	require.NoError(t, err)
	up := &rpc.StructuredEvent{EventType: rpc.EventKindState, State: rpc.SessionStateUp,
		PeerAddress: "10.0.0.1", PeerOwner: 1, ConnectionID: 41}
	received := &rpc.StructuredEvent{EventType: rpc.EventKindUpdate,
		PeerAddress: "10.0.0.1", PeerOwner: 1, ConnectionID: 41,
		RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: 7, RawBytes: body,
			WireUpdate: update, AttrsWire: attributes, Direction: rpc.DirectionReceived}}
	require.NoError(t, engine.DeliverStructured([]any{up, received}))
	document, err := engine.Execute(ctx, ribevents.ReplayRoutesCommand, []string{"10.0.0.2", "0"})
	require.NoError(t, err)
	var page ribevents.ReplayPage
	require.NoError(t, json.Unmarshal(document, &page), string(document))
	for i := range page.Routes {
		// The reactor of this test has no session that gave these out.
		page.Routes[i].SourceOwner, page.Routes[i].SourceConnectionID, page.Routes[i].MsgID = 0, 0, 0
	}
	return page.Routes
}

// sentToNeighbor runs send over a reactor with an established source and destination,
// whose sessions negotiated contextID. It returns the UPDATE bodies that the
// destination gets.
func sentToNeighbor(t *testing.T, contextID bgpctx.ContextID, send func(*reactorAPIAdapter, *RecentUpdateCache) error) [][]byte {
	t.Helper()
	api, cache, dispatched, mu, done := relayFixture(t)
	for _, peer := range api.r.peers {
		peer.recvCtxID, peer.sendCtxID = contextID, contextID
		peer.sendCtx.Store(bgpctx.Registry.Get(contextID))
		peer.refreshForwardFacts()
	}
	require.NoError(t, send(api, cache))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no UPDATE reached the forward pool")
	}
	mu.Lock()
	defer mu.Unlock()
	require.Len(t, *dispatched, 1)
	require.NotEmpty(t, (*dispatched)[0].rawBodies)
	return (*dispatched)[0].rawBodies
}

// carriedRoutes are the routes of one family in an UPDATE. multiprotocol says that
// they are in MP_REACH_NLRI, and not in the body.
type carriedRoutes struct {
	family        family.Family
	multiprotocol bool
}

// digest is readReceivedDigest for the one body of bodies that carries the routes.
func (c carriedRoutes) digest(t *testing.T, bodies [][]byte) []byte {
	t.Helper()
	for _, body := range bodies {
		sections, err := wire.ParseUpdateSections(body)
		require.NoError(t, err)
		attributes := sections.Attrs(body)
		octets := len(sections.NLRI(body))
		if c.multiprotocol {
			octets = 0
			_, _, reach, found := attribute.AttrFind(attributes, attribute.AttrMPReachNLRI)
			if found {
				require.Greater(t, len(reach), 4)
				octets = len(reach) - 5 - int(reach[3])
			}
		}
		if octets == 0 {
			continue
		}
		write := &adjOutWrite{session: &Session{sentMeta: map[string]any{metaStaleKey: uint8(0)}}}
		write.walk = adjOutSectionWalk{family: c.family, multiprotocol: c.multiprotocol, attrs: attributes, sectionOctets: octets}
		digest := write.receivedDigest()
		require.NotNil(t, digest, "the UPDATE cannot be judged: % x", body)
		return bytes.Clone(digest)
	}
	t.Fatalf("no UPDATE announces a route of %s: % x", c.family, bodies)
	return nil
}

// TestReplayBytesEqualLiveForwardByAttributeOrder forwards one received UPDATE to a
// neighbor, and gives the same UPDATE to bgp-adj-rib-in, whose replay page is then
// relayed to the same neighbor. The sources differ in where their NEXT_HOP stands
// and in the form of its header.
//
// VALIDATES: AC-1, R-1: for an IPv4 route, alone and beside an IPv6 one, and for an
// IPv4 route with an IPv6 next hop (RFC 8950), the session that records what it sent
// sees one route, whichever way it came. An UPDATE with IPv4 routes alone leaves
// with the same octets, and its routes in one UPDATE again.
// PREVENTS: a route sent a second time after a replay, and a neighbor that sees its
// attributes in two orders.
//
// MUTATION: in baseCopy.restores, answer true in place of the comparison with place.
func TestReplayBytesEqualLiveForwardByAttributeOrder(t *testing.T) {
	var (
		origin    = []byte{0x40, 1, 1, 0}
		path      = []byte{0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9}
		nextHop   = []byte{0x40, 3, 4, 1, 1, 1, 1}
		extended  = []byte{0x50, 3, 0, 4, 1, 1, 1, 1}
		atomic    = []byte{0x40, 6, 0}
		tagged    = []byte{0xc0, 8, 4, 0xfd, 0xe9, 0, 1}
		ipv6Hop   = append(netip.MustParseAddr("2001:db8::1").AsSlice(), 0) // and the reserved octet
		ipv6Reach = slices.Concat([]byte{0x80, 14, 28, 0, 2, 1, 16}, ipv6Hop, []byte{48, 0x20, 1, 0x0d, 0xb8, 0, 1})
		ipv4Reach = slices.Concat([]byte{0x80, 14, 25, 0, 1, 1, 16}, ipv6Hop, []byte{24, 10, 0, 3})
		bodyNLRI  = []byte{24, 10, 0, 1, 24, 10, 0, 2}
		inBody    = carriedRoutes{family: family.IPv4Unicast}
	)
	// RFC 8950: the source may send IPv4 routes with an IPv6 next hop.
	contextID, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(nil, &capability.EncodingCaps{
		ASN4:            true,
		ExtendedNextHop: map[capability.Family]capability.AFI{family.IPv4Unicast: family.AFIIPv6},
	}, bgpctx.DirectionRecv))
	require.NoError(t, err)

	for _, tc := range []struct {
		name       string
		attributes [][]byte
		nlri       []byte
		carries    []carriedRoutes
		sameOctets bool
	}{
		{"IPv4 alone/ascending", [][]byte{origin, path, nextHop, atomic, tagged}, bodyNLRI, []carriedRoutes{inBody}, true},
		{"IPv4 alone/NEXT_HOP last", [][]byte{origin, path, atomic, tagged, nextHop}, bodyNLRI, []carriedRoutes{inBody}, true},
		{"IPv4 alone/NEXT_HOP first", [][]byte{nextHop, origin, path, atomic, tagged}, bodyNLRI, []carriedRoutes{inBody}, true},
		{"IPv4 alone/NEXT_HOP with a long header", [][]byte{origin, path, extended, atomic, tagged}, bodyNLRI, []carriedRoutes{inBody}, true},
		{"IPv4 beside IPv6/ascending", [][]byte{origin, path, nextHop, atomic, tagged, ipv6Reach}, bodyNLRI,
			[]carriedRoutes{inBody, {family.IPv6Unicast, true}}, false},
		{"IPv4 beside IPv6/NEXT_HOP last", [][]byte{ipv6Reach, origin, path, atomic, tagged, nextHop}, bodyNLRI,
			[]carriedRoutes{inBody, {family.IPv6Unicast, true}}, false},
		{"IPv4 beside IPv6/NEXT_HOP first", [][]byte{nextHop, origin, path, atomic, tagged, ipv6Reach}, bodyNLRI,
			[]carriedRoutes{inBody, {family.IPv6Unicast, true}}, false},
		{"IPv4 beside IPv6/NEXT_HOP with a long header", [][]byte{origin, path, extended, atomic, tagged, ipv6Reach}, bodyNLRI,
			[]carriedRoutes{inBody, {family.IPv6Unicast, true}}, false},
		{"IPv4 with an IPv6 next hop", [][]byte{origin, path, atomic, tagged, ipv4Reach}, nil,
			[]carriedRoutes{{family.IPv4Unicast, true}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attributes := bytes.Join(tc.attributes, nil)
			body := slices.Concat([]byte{0, 0, 0, byte(len(attributes))}, attributes, tc.nlri)
			destination := netip.MustParseAddr("10.0.0.2")

			live := sentToNeighbor(t, contextID, func(api *reactorAPIAdapter, cache *RecentUpdateCache) error {
				const updateID = 7
				update := wireu.NewWireUpdate(bytes.Clone(body), contextID)
				update.SetMessageID(updateID)
				received := &ReceivedUpdate{WireUpdate: update, SourcePeerIP: netip.MustParseAddr("10.0.0.1"), ReceivedAt: time.Now()}
				source := api.r.peers[netip.AddrPortFrom(received.SourcePeerIP, 179)]
				require.NotNil(t, source)
				fixtureForwardOrigin(t, received, source, source.testInitialSync())
				cache.Add(received)
				cache.Activate(updateID, 1)
				return api.ForwardUpdate(selector.Addr(destination), updateID, "", plugin.OperatorSender())
			})

			stored := storedByAdjRIBIn(t, contextID, body)
			for _, carried := range tc.carries {
				var routes []rpc.StoredRoute
				for i := range stored {
					if stored[i].Family == carried.family.String() {
						routes = append(routes, stored[i])
					}
				}
				require.NotEmpty(t, routes, carried.family.String())
				replayed := sentToNeighbor(t, contextID, func(api *reactorAPIAdapter, _ *RecentUpdateCache) error {
					return api.RelayStoredRoute(destination, routes, plugin.OperatorSender())
				})
				require.Equal(t, carried.digest(t, live), carried.digest(t, replayed), "live % x, replayed % x", live, replayed)
				if tc.sameOctets {
					require.Equal(t, live, replayed)
				}
			}
		})
	}
}
