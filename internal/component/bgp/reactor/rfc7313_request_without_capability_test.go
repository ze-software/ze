// Design: docs/architecture/update-building.md -- reactor-answered ROUTE-REFRESH for rib from disable peers.
// RFC: standards/rfc/short/rfc7313.md -- Section 4 BoRR, and the peers the procedures apply to.
// Related: reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer
// Related: selected_refresh.go -- sendEngineRefreshMarker

package reactor

import (
	"net/netip"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// TestRFC7313RequestFromPeerWithoutCapabilityGetsNoBoRR sends a normal route
// refresh request from a `rib from disable` peer and reads the whole answer.
// Ze advertises Enhanced Route Refresh in both cases, so only what the peer sent
// differs between them.
//
// RFC 7313 Section 4: "The following procedures are applicable only if a BGP
// speaker has received the "Enhanced Route Refresh Capability" from a peer."
//
// VALIDATES: a peer that did not send capability 70 gets its routes and no marker.
// PREVENTS: a BoRR reaching a peer that would read it as a request for Ze's routes.
// MUTATION: remove the EnhancedRouteRefresh check in Session.sendEngineRefreshMarker:
// the peer without the capability gets a BoRR and an EoRR.
//
// RFC requirement: RFC7313-4-1 negative -- a normal ROUTE-REFRESH from a `rib from disable` peer that did not send the Enhanced Route Refresh Capability, on a session where Ze advertised it, is answered with the route alone and no BoRR.
func TestRFC7313RequestFromPeerWithoutCapabilityGetsNoBoRR(t *testing.T) {
	for _, tc := range []struct {
		peerSent bool
		want     []string
	}{
		{peerSent: false, want: []string{"route"}},
		{peerSent: true, want: []string{"borr", "route", "eorr"}},
	} {
		t.Run("peer-sent-capability-70="+strconv.FormatBool(tc.peerSent), func(t *testing.T) {
			acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
			require.NoError(t, err)
			peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.41", false, acceptAll)
			peer.settings.StaticRoutes = []StaticRoute{{
				Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
				NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
			}}

			offer := func(as uint32, enhanced bool) []capability.Capability {
				caps := []capability.Capability{
					&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
					&capability.ASN4{ASN: as},
					&capability.RouteRefresh{},
				}
				if enhanced {
					caps = append(caps, &capability.EnhancedRouteRefresh{})
				}
				return caps
			}
			peer.session.negotiateWith(offer(65000, true), offer(65001, tc.peerSent))
			peer.negotiated.Store(NewNegotiatedCapabilities(peer.session.negotiated))
			peer.setEncodingContexts(peer.session.negotiated)

			r := New(&Config{LocalAS: 65000})
			peer.reactor = r
			r.peers[peer.settings.PeerKey()] = peer
			r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))

			require.NoError(t, peer.session.handleRouteRefresh([]byte{0, 1, 0, 1}))
			require.Equal(t, tc.want, refreshWireLabels(t, conn.written()))
		})
	}
}
