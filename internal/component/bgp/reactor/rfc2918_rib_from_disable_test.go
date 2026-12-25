// Design: docs/architecture/update-building.md -- reactor-answered ROUTE-REFRESH and local refresh for rib from disable peers.
// RFC: standards/rfc/short/rfc2918.md -- Section 4 re-advertisement of Adj-RIB-Out on ROUTE-REFRESH.
// RFC: standards/rfc/short/rfc7313.md -- Section 4 BoRR/EoRR bracketing for peer-requested and local refreshes.
// Related: reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer, ResendRIBFromDisabledPeers.
// Related: session_handlers.go -- handleRouteRefresh.
package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer proves
// RFC 2918 Section 4 when bgp-rib does not feed a peer (`rib from disable`):
// receiving a valid normal ROUTE-REFRESH for a negotiated family re-advertises
// the peer's Adj-RIB-Out (configured + standing direct routes) subject to its
// outbound policy, while a ROUTE-REFRESH for a non-negotiated family produces
// no re-advertisement.
//
// VALIDATES: RFC 2918 Section 4 re-advertisement of Adj-RIB-Out for a peer
// with `rib from disable` answered directly by the reactor.
// PREVENTS: a peer with `rib from disable` receiving no re-advertisement on
// ROUTE-REFRESH after bgp-rib skips it.
//
// RFC requirement: RFC2918-4-3 positive -- a normal ROUTE-REFRESH for negotiated ipv4/unicast from a `rib from disable` peer is answered with announcements of its configured route and its direct route, neither sent before, under an export policy that has no rules and accepts everything.
func TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer(t *testing.T) {
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)

	peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.30", false, acceptAll)
	staticPfx := netip.MustParsePrefix("203.0.113.0/24")
	directPfx := netip.MustParsePrefix("203.0.114.0/24")
	peer.settings.StaticRoutes = []StaticRoute{
		{Prefix: staticPfx, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
	}

	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	r.peers[peer.settings.PeerKey()] = peer
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))

	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("rfc2918-script")), t.Context().Done(), nil)
	require.NoError(t, err)
	directNLRI := nlri.NewINET(family.IPv4Unicast, directPfx, 0, false)
	batch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{directNLRI},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.9")),
	}
	builds := captureDirectOriginBuilds(&batch)
	r.directOrigins.record(owner, peer, directNLRI, builds[0])

	// Positive: negotiated ipv4/unicast normal ROUTE-REFRESH re-advertises Adj-RIB-Out.
	require.NoError(t, peer.session.handleRouteRefresh([]byte{0, 1, 0, 1}))
	bodies := updateBodies(t, conn.written())
	var announced []netip.Prefix
	for _, b := range bodies {
		announced = append(announced, updatePrefixes(t, b, false)...)
	}
	assert.Contains(t, announced, staticPfx)
	assert.Contains(t, announced, directPfx)

	// Negative: unnegotiated ipv6/unicast ROUTE-REFRESH is ignored with zero wire output.
	before := len(conn.written())
	require.NoError(t, peer.session.handleRouteRefresh([]byte{0, 2, 0, 1}))
	assert.Equal(t, before, len(conn.written()))
}

// TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer proves
// RFC 7313 Section 4 for both peer-requested ROUTE-REFRESH and locally
// initiated `clear bgp rib out` (`ResendRIBFromDisabledPeers`) on a `rib from
// disable` peer: when Enhanced Route Refresh is negotiated, BoRR precedes all
// re-advertised routes and EoRR follows them; when Enhanced Route Refresh is
// not negotiated, no BoRR or EoRR is emitted.
//
// VALIDATES: RFC 7313 Section 4 BoRR before and EoRR after re-advertisement
// for peer-requested and locally initiated refreshes on `rib from disable` peers.
// PREVENTS: missing BoRR/EoRR brackets on Enhanced Route Refresh sessions or
// emitting BoRR/EoRR when capability 70 was not negotiated.
//
// RFC requirement: RFC7313-4-1 positive -- answering a normal ROUTE-REFRESH on an Enhanced Route Refresh `rib from disable` peer emits a BoRR before the re-advertised routes.
// RFC requirement: RFC7313-4-2 positive -- answering a normal ROUTE-REFRESH on an Enhanced Route Refresh `rib from disable` peer emits an EoRR after all re-advertised routes complete.
// RFC requirement: RFC7313-4-13 positive -- locally initiated `clear bgp rib out` via ResendRIBFromDisabledPeers brackets re-advertised routes with BoRR before and EoRR after on an Enhanced Route Refresh peer.
// RFC requirement: RFC7313-4-13 negative -- locally initiated `clear bgp rib out` via ResendRIBFromDisabledPeers emits the route without BoRR or EoRR to a peer that did not send the Enhanced Route Refresh Capability, on a session where ze did not advertise it either.
func TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer(t *testing.T) {
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)

	peerEnhanced, connEnhanced := setupRIBFromDisableRefreshPeer(t, "192.0.2.31", true, acceptAll)
	peerBasic, connBasic := setupRIBFromDisableRefreshPeer(t, "192.0.2.32", false, acceptAll)

	pfx := netip.MustParsePrefix("198.51.100.0/24")
	for _, p := range []*Peer{peerEnhanced, peerBasic} {
		p.settings.StaticRoutes = []StaticRoute{
			{Prefix: pfx, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
		}
	}

	r := New(&Config{LocalAS: 65000})
	for _, p := range []*Peer{peerEnhanced, peerBasic} {
		p.reactor = r
		r.peers[p.settings.PeerKey()] = p
	}
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peerEnhanced, peerBasic}, map[string]bool{
		peerEnhanced.addrString: true,
		peerBasic.addrString:    true,
	}))

	// Peer-requested normal ROUTE-REFRESH: BoRR -> route -> EoRR (RFC 7313 4-1 & 4-2).
	require.NoError(t, peerEnhanced.session.handleRouteRefresh([]byte{0, 1, 0, 1}))
	labels := refreshWireLabels(t, connEnhanced.written())
	assert.Equal(t, []string{"borr", "route", "eorr"}, labels)

	// Locally initiated clear bgp rib out (RFC 7313 4-13 positive & negative).
	enhBefore := len(connEnhanced.written())
	basicBefore := len(connBasic.written())
	resent, refused, peers, err := r.ResendRIBFromDisabledPeers(t.Context(), "*")
	require.NoError(t, err)
	assert.Equal(t, 2, peers)
	assert.Equal(t, 0, refused)
	assert.Equal(t, 2, resent)

	enhLabels := refreshWireLabels(t, connEnhanced.written()[enhBefore:])
	assert.Equal(t, []string{"borr", "route", "eorr"}, enhLabels, "Enhanced RR peer must receive BoRR -> route -> EoRR on local refresh")

	basicLabels := refreshWireLabels(t, connBasic.written()[basicBefore:])
	assert.Equal(t, []string{"route"}, basicLabels, "non-Enhanced RR peer must receive route with no BoRR/EoRR")

	// Received BoRR (subtype 1) must NOT trigger a second reactor refresh answer.
	afterLocal := len(connEnhanced.written())
	require.NoError(t, peerEnhanced.session.handleRouteRefresh([]byte{0, 1, byte(message.RouteRefreshBoRR), 1}))
	assert.Equal(t, afterLocal, len(connEnhanced.written()))
}
