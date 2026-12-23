// Design: docs/architecture/update-building.md -- reactor-answered refresh for rib from disable peers.
// RFC: standards/rfc/short/rfc7313.md -- Section 4 BoRR and EoRR, and the peers the procedures apply to.
// RFC: standards/rfc/short/rfc2918.md -- Section 3, the Reserved octet a marker's subtype occupies.
// Related: reactor_rib_refresh.go -- ResendRIBFromDisabledPeers
// Related: selected_refresh.go -- sendEngineRefreshMarker

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
)

// TestLocalRefreshOmitsMarkersWhenOnlyThePeerAdvertised starts a refresh from
// Ze's side and reads everything it writes. The peer advertised Enhanced Route
// Refresh (code 70) in both cases, so only what Ze advertised differs.
//
// RFC 7313 Section 4: "The following procedures are applicable only if a BGP
// speaker has received the "Enhanced Route Refresh Capability" from a peer."
// A peer that did not receive it reads the subtype octet as the Reserved octet of
// RFC 2918 Section 3: "Should be set to 0 by the sender and ignored by the receiver."
//
// VALIDATES: a peer to which Ze did not advertise capability 70 gets the route and
// no marker; the control, where both advertised it, gets BoRR, the route, EoRR.
// PREVENTS: a BoRR or EoRR reaching a peer that would read each one as a plain
// ROUTE-REFRESH request and send its whole table again.
func TestLocalRefreshOmitsMarkersWhenOnlyThePeerAdvertised(t *testing.T) {
	for _, tc := range []struct {
		name         string
		zeAdvertised bool
		want         []string
	}{
		{name: "only the peer advertised", zeAdvertised: false, want: []string{"route"}},
		{name: "both advertised", zeAdvertised: true, want: []string{"borr", "route", "eorr"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
			require.NoError(t, err)
			peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.42", false, acceptAll)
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
			peer.session.negotiateWith(offer(65000, tc.zeAdvertised), offer(65001, true))
			require.True(t, peer.session.negotiated.PeerAdvertised(capability.CodeEnhancedRouteRefresh))
			peer.negotiated.Store(NewNegotiatedCapabilities(peer.session.negotiated))
			peer.setEncodingContexts(peer.session.negotiated)

			r := New(&Config{LocalAS: 65000})
			peer.reactor = r
			r.peers[peer.settings.PeerKey()] = peer
			r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))

			resent, refused, peers, err := r.ResendRIBFromDisabledPeers(t.Context(), "*")
			require.NoError(t, err)
			require.Equal(t, 1, peers)
			require.Equal(t, 1, resent)
			require.Zero(t, refused)
			require.Equal(t, tc.want, refreshWireLabels(t, conn.written()))
		})
	}
}
