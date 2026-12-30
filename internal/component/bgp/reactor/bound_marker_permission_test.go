// Design: docs/architecture/plugin/rib-storage-design.md -- a neighbor that is owed no refresh marker.
// Related: destination_marker.go -- SendBoundRefreshInInstance
// Related: bound_legacy_wire_test.go -- the process, the neighbors and their wires
package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBoundMarkerAsksPermissionOnlyWhenItIsSent asks for a BoRR and then for the
// route, as a refresh does. The next frame after the request for the marker is the
// route in both cases.
//
// VALIDATES: a process that may send UPDATEs and no ROUTE-REFRESH to a neighbor can
// refresh the neighbor's routes when it did not negotiate Enhanced Route Refresh,
// because no marker is sent. Toward one that did, the marker is refused.
// PREVENTS: a refresh that ends before its first route over a marker nobody is owed.
// MUTATION: ask filterPermittedPeers before the test of EnhancedRouteRefresh.
func TestBoundMarkerAsksPermissionOnlyWhenItIsSent(t *testing.T) {
	for _, tc := range []struct {
		name     string
		enhanced bool
	}{
		{"neighbor without Enhanced Route Refresh", false},
		{"neighbor with Enhanced Route Refresh", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newBoundLegacyWireFixture(t, false, false)
			peer := fixture.peers[1]
			peer.settings.Bus = testBusBlockForGrants(testPeerEndpointGrant{
				Name:    boundLegacyProcess,
				Receive: []string{"state", "refresh", "update-sent"},
				Send:    []string{"update"},
			})
			fixture.host.UpdateDeliveryGraph("bgp", deliveryPeersFromSettings([]*PeerSettings{
				fixture.rail.source.settings, fixture.peers[0].settings, peer.settings}))
			peer.negotiated.Load().EnhancedRouteRefresh = tc.enhanced
			peer.session.negotiated.EnhancedRouteRefresh = tc.enhanced

			route := fixture.requests[1]
			output, err := fixture.client.UpdateRouteRequestResult(fixture.work, rpc.UpdateRouteInput{PeerSelector: route.PeerSelector,
				DestinationOwner: route.DestinationOwner, DestinationSession: route.DestinationSession, PeerMarker: "borr", MarkerFamily: "ipv4/unicast"})
			if tc.enhanced {
				require.ErrorContains(t, err, "may not send refresh messages")
			} else {
				require.NoError(t, err)
				require.NotNil(t, output)
				require.Empty(t, output.Failure)
			}

			_, err = fixture.client.UpdateRouteRequestResult(fixture.work, route)
			require.NoError(t, err)
			frame := fixture.wires[1].next(t, fixture.work)
			require.NoError(t, frame.err)
			require.Equal(t, fixture.first[1], frame.data, "the first frame is the route, so no marker was sent")
		})
	}
}
