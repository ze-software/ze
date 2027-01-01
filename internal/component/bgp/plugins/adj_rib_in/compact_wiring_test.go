// Design: docs/architecture/plugin/rib-storage-design.md -- what ingest stores, and what replay and show give back
// RFC naming: untagged -- tests the store behind the plugin's entry points, not a requirement of one RFC
// Related: rib.go -- handleReceivedStructured and handleReceived, the two ways in
// Related: compact_store.go -- the store between them

package adj_rib_in

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	pluginapi "github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// wiredConnection is the physical connection of every source of these tests, the
// one that adjTransportStateUp names.
const wiredConnection uint64 = 41

// newWiredHost returns the host of a plugin with no engine. When the test has
// passed it empties every store, and looks for a reference that one kept.
func newWiredHost(t *testing.T) *adjRIBHost {
	t.Helper()
	host := newAdjRIBHost(nil)
	host.forInstance("").querySelectedDispatch = staticSelectionDispatch(func(ribinspect.SelectionQuery) bool { return false })
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		for _, r := range host.snapshotInstances() {
			r.releaseStore()
		}
		requireNothingShared(t, host.shared)
	})
	return host
}

// wiredSource is one neighbor whose events a test delivers to a host, as the
// engine delivers them.
type wiredSource struct {
	t         *testing.T
	host      *adjRIBHost // nil where the test delivers the events itself
	instance  string
	address   netip.Addr
	owner     uint64
	name      string
	group     string
	context   bgpctx.ContextID
	messageID uint64
}

// newWiredSource returns a source of the default instance. addPath names the
// families whose NLRI carries a Path Identifier.
func newWiredSource(t *testing.T, host *adjRIBHost, address string, owner uint64, addPath ...family.Family) *wiredSource {
	t.Helper()
	identified := make(map[family.Family]bool, len(addPath))
	for _, fam := range addPath {
		identified[fam] = true
	}
	contextID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, identified))
	require.NoError(t, err)
	return &wiredSource{t: t, host: host, address: netip.MustParseAddr(address), owner: owner, context: contextID}
}

func (s *wiredSource) deliver(event *rpc.StructuredEvent) {
	s.t.Helper()
	event.NetworkInstance = s.instance
	event.PeerAddress, event.PeerOwner, event.ConnectionID = s.address.String(), s.owner, wiredConnection
	event.PeerName, event.PeerGroup = s.name, s.group
	require.NoError(s.t, s.host.handleStructuredEvents([]any{event}))
}

func (s *wiredSource) state(state rpc.SessionState) {
	s.t.Helper()
	s.deliver(&rpc.StructuredEvent{EventType: rpc.EventKindState, State: state})
}

// message is the next UPDATE of the source, with body as its octets.
func (s *wiredSource) message(body []byte) *bgptypes.RawMessage {
	s.t.Helper()
	s.messageID++
	wire := wireu.NewWireUpdate(body, s.context)
	attributes, err := wire.Attrs()
	require.NoError(s.t, err)
	return &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: s.messageID, RawBytes: body, WireUpdate: wire,
		AttrsWire: attributes, SourceOwner: s.owner, SourcePolicyEpoch: 1, Direction: rpc.DirectionReceived}
}

func (s *wiredSource) receive(body []byte) {
	s.t.Helper()
	s.deliver(&rpc.StructuredEvent{EventType: rpc.EventKindUpdate, RawMessage: s.message(body)})
}

// jsonEvent is the event a forked plugin gets for the next UPDATE of the source.
func (s *wiredSource) jsonEvent(body []byte) string {
	s.t.Helper()
	peer := pluginapi.PeerInfo{Address: s.address, AddressStr: s.address.String(), PeerOwner: s.owner,
		ConnectionID: wiredConnection, PeerAS: rpc.RemoteASOf(65001), LocalAS: 65002}
	return string(format.AppendMessage(nil, &peer, s.message(body),
		bgptypes.ContentConfig{Encoding: pluginapi.EncodingJSON, Format: pluginapi.FormatFull}))
}

// wiredBody is an UPDATE that announces nlris in its body.
func wiredBody(attributes []byte, nlris ...[]byte) []byte {
	body := mpBody(attributes)
	for _, nlri := range nlris {
		body = append(body, nlri...)
	}
	return body
}

// wiredWithdrawal is an UPDATE that withdraws one IPv4 unicast route.
func wiredWithdrawal(nlri []byte) []byte {
	body := append([]byte{0, byte(len(nlri))}, nlri...)
	return append(body, 0, 0)
}

// wiredRoute is what a replay has to carry of one received route.
type wiredRoute struct {
	messageID  uint64
	family     family.Family
	attributes string
	nextHop    string
	nlri       string
	pathID     uint32
}

// wiredUpdates are three UPDATEs, and the routes a replay of them carries: three
// IPv4 routes with Path Identifiers, zero among them, an IPv6 route whose next hop
// is a global and a link-local address, and a VPN route. The source needs ADD-PATH
// for IPv4 unicast.
func wiredUpdates() (bodies [][]byte, routes []wiredRoute) {
	med := uint32(5)
	linkLocal := netip.MustParseAddr("fe80::1").AsSlice()
	bothAddresses := append(netip.MustParseAddr("2001:db8:ffff::1").AsSlice(), linkLocal...)
	vpnNextHop := []byte{0, 0, 0, 0, 0, 0, 0, 0, 192, 0, 2, 1}
	vpnRoute := vpnNLRI(labelOneBottom, rd(1), 10, 0, 3)
	bodies = [][]byte{
		wiredBody(wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", &med, nil),
			pathID(0, []byte{24, 10, 0, 1}), pathID(7, []byte{24, 10, 0, 1}), pathID(7, []byte{24, 10, 0, 2})),
		mpAnnounce(family.IPv6Unicast, bothAddresses, append([]byte{48}, prefix2001db8(1)...)),
		mpAnnounce(ipv4VPN, vpnNextHop, vpnRoute),
	}
	// NEXT_HOP stands where the relay puts it back, so the store leaves it out.
	withoutNextHop := hex.EncodeToString(wireAttrsSpec11(0, []uint32{65001}, "", &med, nil))
	const originAndEmptyPath = "40010100400200"
	routes = []wiredRoute{
		{1, family.IPv4Unicast, withoutNextHop, "c0000201", "180a0001", 0},
		{1, family.IPv4Unicast, withoutNextHop, "c0000201", "180a0001", 7},
		{1, family.IPv4Unicast, withoutNextHop, "c0000201", "180a0002", 7},
		{2, family.IPv6Unicast, originAndEmptyPath, hex.EncodeToString(bothAddresses), "3020010db80001", 0},
		{3, ipv4VPN, originAndEmptyPath, hex.EncodeToString(vpnNextHop), hex.EncodeToString(vpnRoute), 0},
	}
	return bodies, routes
}

// requireReplayed compares what a replay carries with want, in order.
func requireReplayed(t *testing.T, want []wiredRoute, source *wiredSource, routes []rpc.StoredRoute) {
	t.Helper()
	got := make([]wiredRoute, 0, len(routes))
	for i := range routes {
		route := &routes[i]
		fam, known := family.LookupFamily(route.Family)
		require.True(t, known, route.Family)
		got = append(got, wiredRoute{route.MsgID, fam, hex.EncodeToString(route.Attr),
			hex.EncodeToString(route.NextHop), hex.EncodeToString(route.NLRI), route.PathID})
		require.Equal(t, source.address.String(), route.SourcePeer)
		require.Equal(t, source.owner, route.SourceOwner)
		require.Equal(t, wiredConnection, route.SourceConnectionID)
		require.Equal(t, rpc.NLRIFramingPrefixOnly, route.NLRIFraming)
	}
	require.Equal(t, want, got)
}

// TestCompactStoreStructuredIngestAndBinaryRelay delivers three UPDATEs as the
// engine does inside the daemon, then brings a second neighbor up, and reads what
// the plugin hands to the relay for it.
//
// VALIDATES: AC-1, AC-2: every route comes back in the order it was stored, with
// its base attributes, its whole next-hop field, its own NLRI and its Path
// Identifier as octets, and the routes of one UPDATE share one copy of the
// attributes, which is what the relay puts into one UPDATE again.
// PREVENTS: a link-local next hop, a Route Distinguisher or Path Identifier 0 lost
// in the store.
//
// MUTATION: in handleReceivedStructured, cut update.nextHop of MP_REACH_NLRI to 16
// octets.
func TestCompactStoreStructuredIngestAndBinaryRelay(t *testing.T) {
	host := newWiredHost(t)
	source := newWiredSource(t, host, "10.0.0.1", 1, family.IPv4Unicast)
	source.state(rpc.SessionStateUp)
	bodies, want := wiredUpdates()
	for _, body := range bodies {
		source.receive(body)
	}

	var relayed []rpc.StoredRoute
	host.forInstance("").routeRelayer = func(destination string, routes []rpc.StoredRoute) error {
		require.Equal(t, "10.0.0.3", destination)
		relayed = append(relayed, routes...)
		return nil
	}
	newWiredSource(t, host, "10.0.0.3", 3).state(rpc.SessionStateUp)

	requireReplayed(t, want, source, relayed)
	for i := range relayed {
		require.True(t, relayed[i].InitialUpdate, "a peer-up replay passes the fence of the live forwards")
	}
	require.Same(t, &relayed[0].Attr[0], &relayed[1].Attr[0], "one UPDATE, one copy")
	require.Same(t, &relayed[0].Attr[0], &relayed[2].Attr[0], "one UPDATE, one copy")
}

// TestCompactStoreJSONIngestAndReplay delivers the same UPDATEs to the plugin as a
// process of its own gets them: JSON events over its connection. It then reads a
// replay page, and brings a second neighbor up.
//
// VALIDATES: AC-2: the page and the relay request carry the octets that the plugin
// inside the daemon relays, as base64 and with no hex text.
// PREVENTS: a forked store that loses a next hop, or a page in another encoding
// than bgp-rs and bgp-rr read.
//
// MUTATION: in handleReceived, leave out the assignment of mpNextHop to
// update.nextHop for the simple prefix families.
func TestCompactStoreJSONIngestAndReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	engine := pluginengine.Start(t, pluginengine.TransportWire, runAdjRIBInPlugin)
	var mu sync.Mutex
	var relayed []rpc.StoredRoute
	engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
		if method != rpc.MethodRelayStoredRoute {
			return nil, pluginengine.ErrUnhandledRPC
		}
		var input rpc.RelayStoredRouteInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		relayed = append(relayed, input.Routes...)
		return map[string]any{}, nil
	})

	source := newWiredSource(t, nil, adjTransportSource, 1, family.IPv4Unicast)
	require.NoError(t, engine.Deliver(ctx, adjTransportStateUp(adjTransportSource, 1)))
	bodies, want := wiredUpdates()
	for _, body := range bodies {
		require.NoError(t, engine.Deliver(ctx, source.jsonEvent(body)))
	}

	document, err := engine.Execute(ctx, ribevents.ReplayRoutesCommand, []string{adjTransportTarget, "0"})
	require.NoError(t, err)
	for _, route := range want {
		require.NotContains(t, string(document), route.nlri, "the page carries hex text")
	}
	var page ribevents.ReplayPage
	require.NoError(t, json.Unmarshal(document, &page), string(document))
	require.False(t, page.More)
	requireReplayed(t, want, source, page.Routes)

	// The engine refuses a relay that does not name the session it is for.
	up := strings.Replace(adjTransportStateUp(adjTransportTarget, 3), `"state":"up"`, `"state":"up","initial-replay":"9"`, 1)
	require.NoError(t, engine.Deliver(ctx, up))
	mu.Lock()
	defer mu.Unlock()
	requireReplayed(t, want, source, relayed)
}

// TestCompactStoreShowQueryAndBinaryFilter asks for the received routes with one
// community, then ends the session with its routes retained and has those dropped
// that carry NO_LLGR.
//
// VALIDATES: AC-4: the filter judges the stored octets of each route, a row shows
// them as hex text under the keys it always had, and NO_LLGR is read from the same
// octets.
// PREVENTS: a filter or a cleanup that reads the attributes of another UPDATE.
//
// MUTATION: in admitsAttributes, keep every verdict under the zero attributesRef;
// for NO_LLGR, have rawNoLLGR answer false.
func TestCompactStoreShowQueryAndBinaryFilter(t *testing.T) {
	const wanted, other, noLLGR uint32 = 65000<<16 | 100, 65000<<16 | 200, 0xffff0007
	host := newWiredHost(t)
	r := host.forInstance("")
	source := newWiredSource(t, host, "10.0.0.1", 1)
	source.state(rpc.SessionStateUp)
	attributes := func(communities ...uint32) []byte {
		return wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", nil, communities)
	}
	source.receive(wiredBody(attributes(other), []byte{24, 10, 1, 3}))
	source.receive(wiredBody(attributes(wanted), []byte{24, 10, 1, 1}, []byte{24, 10, 1, 2}))
	source.receive(wiredBody(attributes(wanted, noLLGR), []byte{24, 10, 1, 4}))

	document := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes, sdk.PipeOperation{Name: pipeOpLimit, Args: []string{"community", "65000:100"}})
	require.Equal(t, []string{"10.1.1.0/24", "10.1.2.0/24", "10.1.4.0/24"}, spec11RowPrefixes(t, document))
	rows, ok := document["routes"].([]any)
	require.True(t, ok)
	first, ok := rows[0].(map[string]any)
	require.True(t, ok)
	shown, ok := first[routeKeyAttributes].(map[string]any)
	require.True(t, ok)
	require.Equal(t, hex.EncodeToString(attributes(wanted)), shown[routeKeyAttrHex], "the received attributes")
	require.Equal(t, "c0000201", shown[routeKeyNHopHex])
	require.Equal(t, "180a0101", shown[routeKeyNLRIHex])

	payload, err := retention.Encode(1, wiredConnection, "10.0.0.1", []family.Family{family.IPv4Unicast})
	require.NoError(t, err)
	require.NoError(t, host.handleJSONEvent(retainedAdjEnvelope(t, retention.EventType, payload)))
	source.state(rpc.SessionStateDown)
	require.Len(t, spec11RowPrefixes(t, spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes)), 4, "the routes are retained")
	payload, err = retention.EncodeCleanup(1, wiredConnection, "10.0.0.1", []family.Family{family.IPv4Unicast}, true)
	require.NoError(t, err)
	require.NoError(t, host.handleJSONEvent(retainedAdjEnvelope(t, retention.CleanupEventType, payload)))
	require.Equal(t, []string{"10.1.1.0/24", "10.1.2.0/24", "10.1.3.0/24"},
		spec11RowPrefixes(t, spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes)), "only the route with NO_LLGR goes")
}

// TestCompactStoreSourcePolicyAbortNoABA denies the routes of a source, replaces
// one of them by a later UPDATE for the same prefix while the change is open, and
// aborts the change.
//
// VALIDATES: the abort brings back the route that is still the one it denied, and
// not the one that took the other's key and place, also when neither UPDATE of that
// route has a message ID.
// PREVENTS: a route that the applied change denies becoming eligible because the
// one before it under the same key was pinned.
//
// MUTATION: have routePin.matches answer true for every route.
func TestCompactStoreSourcePolicyAbortNoABA(t *testing.T) {
	for _, tc := range []struct {
		name             string
		json             bool
		pinned, replaced uint64
	}{
		{name: "typed", pinned: 71, replaced: 76},
		{name: "full-json", json: true, pinned: 71, replaced: 76},
		{name: "without a message ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newAdjOwnerProducer(t, tc.json)
			p.state(1701, 41, true)
			kept := p.receive(1701, 41, 72, 1)
			denied := p.receive(1701, 41, tc.pinned, 0)
			require.True(t, p.r.routeEligible(denied, tc.pinned))
			require.NoError(t, p.policy(1701, rpc.SourcePolicyPrepare, "change", 0))
			require.NoError(t, p.policy(1701, rpc.SourcePolicyApply, "change", 6))
			require.False(t, p.r.routeEligible(kept, 72))

			if tc.pinned != 0 {
				p.withdraw(41, 75)
				require.False(t, p.r.routePresent(denied))
			}
			p.receive(1701, 41, tc.replaced, 0)
			require.True(t, p.r.routePresent(denied), "the later UPDATE is stored under the same key")
			require.False(t, p.r.routeEligible(denied, 0), "it was admitted under the denied policy")

			require.NoError(t, p.policy(1701, rpc.SourcePolicyAbort, "change", 7))
			require.True(t, p.r.routeEligible(kept, 72), "the route that stayed comes back")
			require.False(t, p.r.routePresent(denied), "the route that took its place does not")
		})
	}
}
