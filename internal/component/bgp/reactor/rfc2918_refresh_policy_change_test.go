// Design: docs/architecture/update-building.md -- a refresh the reactor answers, after a change of export policy
// RFC: standards/rfc/short/rfc2918.md -- Section 4, the answer follows the outbound route filtering policy
// Related: session_write.go -- writeUpdateGated, which runs the export policy on each route a refresh sends again
// Related: rfc2918_refresh_scope_test.go -- newOneSidedRefreshPeer, receiveRefresh
// Related: rfc2918_replay_feedback_test.go -- the same policy question for the routes that bgp-rib offers

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refreshAfterPolicyChange sends the configured route 203.0.113.0/24 to a peer under an
// export policy that changes nothing, replaces that policy with a filter that answers
// verdict, and lets the peer ask for its routes with a ROUTE-REFRESH. It answers the
// UPDATE bodies that the request brought.
func refreshAfterPolicyChange(t *testing.T, verdict rpc.FilterUpdateOutput) [][]byte {
	t.Helper()
	peer, conn, prefix := newOneSidedRefreshPeer(t, true, true)
	peer.refreshForwardFacts()
	installed := peer.sendStaticRoutes(peer.session, peer.settings.StaticRoutes, false, 4096)
	require.Len(t, installed, 1)
	peer.staticWire = staticWireSet{session: peer.session, routes: installed}
	first := updateBodies(t, conn.written())
	require.Len(t, first, 1)
	require.Equal(t, []netip.Prefix{prefix}, updatePrefixes(t, first[0], false))
	_, hasMED := bodyPathAttr(t, first[0], 4)
	require.False(t, hasMED, "setup: the first policy sets no MED")

	peer.reactor.filterTransportSeam = &answerTransport{reads: []string{"prefix"}, sets: []string{"med"},
		answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput { return verdict }}
	peer.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, "changed-policy")
	peer.refreshForwardFacts()
	conn.reset()

	receiveRefresh(t, peer.session)
	return updateBodies(t, conn.written())
}

// Goal: the answer to a ROUTE-REFRESH has the attributes that the policy of now gives.
// Method: the filter of the new policy sets a MED that the first announcement lacks.
//
// VALIDATES: RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound
// route filtering policy."
// PREVENTS: a refresh that repeats the route as it was first sent.
//
// RFC requirement: RFC2918-4-3 positive -- a `rib from disable` peer holds a configured route that was sent without a MED, the export policy then changes to one that sets MED 77, and the ROUTE-REFRESH of the peer is answered with one UPDATE that announces the route with MED 77.
func TestRFC2918RefreshAnswerHasTheChangedAttributes(t *testing.T) {
	bodies := refreshAfterPolicyChange(t, answerSet("med", "77"))

	require.Len(t, bodies, 1)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}, updatePrefixes(t, bodies[0], false))
	med, found := bodyPathAttr(t, bodies[0], 4)
	require.True(t, found, "the answer has the MED of the current policy")
	require.Equal(t, []byte{0, 0, 0, 77}, med)
}

// Goal: a ROUTE-REFRESH does not bring back a route that the policy of now denies.
// Method: the filter of the new policy rejects the route that the peer holds.
//
// VALIDATES: RFC 2918 Section 4, as above, for a route that the policy takes out of the
// Adj-RIB-Out.
// PREVENTS: a refresh that announces a denied route again, and one that says nothing and
// leaves the peer with it.
//
// RFC requirement: RFC2918-4-3 negative -- a `rib from disable` peer holds a configured route, the export policy then changes to one that rejects it, and the ROUTE-REFRESH of the peer is answered with one UPDATE that withdraws the route and announces nothing.
func TestRFC2918RefreshAnswerWithdrawsADeniedRoute(t *testing.T) {
	bodies := refreshAfterPolicyChange(t, rpc.FilterUpdateOutput{Action: rpc.FilterReject})

	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, []byte{24, 203, 0, 113}, bodies[0])
}
