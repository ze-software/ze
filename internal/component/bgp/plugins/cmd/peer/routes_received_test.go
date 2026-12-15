package peer

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// routesReceivedPeers is a speaker with one established peer whose session
// holds 10 IPv4 unicast and 5 IPv6 unicast routes before import policy, and
// one live peer the reactor holds no session for.
func routesReceivedPeers() []plugin.PeerInfo {
	return []plugin.PeerInfo{
		{
			Name: "up1", Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001),
			State:                   plugin.PeerStateEstablished,
			NegotiatedFamilies:      []family.Family{family.IPv4Unicast, family.IPv6Unicast},
			SessionMessagesMeasured: true,
			SessionPrefixCounts: plugin.SessionPrefixCounts{
				Received: 21, Withdrawn: 6,
				RoutesReceived: []plugin.FamilyRouteCount{
					{Family: family.IPv4Unicast, Routes: 10},
					{Family: family.IPv6Unicast, Routes: 5},
				},
			},
		},
		{
			Name: "idle1", Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002),
			State:              plugin.PeerStateStopped,
			ConfiguredFamilies: []family.Family{family.IPv4Unicast, family.IPv6Unicast, family.IPv4Multicast},
		},
	}
}

// VALIDATES: AC-7, the count: every peer row of `show bgp peer` writes
// `routes-received` from the peer session's count before import policy, summed
// over the families the answer is scoped to (every family, or the one
// `| limit family` names), and a family the session received nothing in
// counts 0, because the session holds an empty set for it. A live peer with
// no session writes none: no session holds a set, so no count exists.
// PREVENTS: the pre-policy count missing from the row, the event total
// (`Received`, which a re-announcement moves) written in its place, an
// unscoped sum beside a family-scoped `routes-accepted`, and a peer with no
// session shown holding 0 routes.
// Red before AC-7: no row wrote `routes-received`.
func TestPeerRowsCarryRoutesReceivedFromTheSession(t *testing.T) {
	reactor := &mockReactor{peers: routesReceivedPeers()}
	reactor.peers[0].NegotiatedFamilies = append(reactor.peers[0].NegotiatedFamilies, family.IPv4Multicast)
	ctx := newTestContext(reactor)

	cases := []struct {
		name  string
		scope family.Family
		want  uint64
	}{
		{"every family", family.Family{}, 15},
		{"ipv4/unicast", family.IPv4Unicast, 10},
		{"ipv6/unicast", family.IPv6Unicast, 5},
		{"a family the session received nothing in", family.IPv4Multicast, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := commandtest.Args()
			if tc.scope != (family.Family{}) {
				args = familyLimitArgs(tc.scope)
			}
			resp, err := handleBgpPeers(ctx, args)
			require.NoError(t, err)
			rows := peerRowList(t, resp)
			require.Len(t, rows, 2)
			up, idle := rows[0], rows[1]
			assert.Equal(t, tc.want, up[fieldRoutesReceived], "the session's routes before import policy, in scope")
			assert.NotContains(t, idle, fieldRoutesReceived, "a peer with no session holds no set, so it has no count")
			for _, row := range rows {
				assert.NotContains(t, row, "routes-active", "Ze counts no active routes yet")
				assert.NotContains(t, row, "routes-offered", "the count before export policy is deferred")
				assert.NotContains(t, row, fieldRoutesAccepted, "no RIB answered, so no accepted count")
				assert.NotContains(t, row, fieldRoutesSent, "no RIB answered, so no sent count")
			}
		})
	}
}

// VALIDATES: AC-7, the count on the compact row: each row of
// `show bgp | summary` carries `routes-received` from the peer session beside
// `routes-accepted` and `routes-sent` from the RIB's `in` and `out`, each left
// out where its producer did not answer: the RIB's pair for a peer the RIB did
// not report, all three for a peer with no session.
// PREVENTS: the compact table dropping the counts its full row carries, and a
// missing count rendered as 0.
// Red before AC-7: the compact row projected none of the three counts.
func TestSummaryRowsCarryTheThreeRouteCounts(t *testing.T) {
	peers := routesReceivedPeers()
	rib := parseRIBSummary([]byte(`{"route-counts":[{"address":"192.0.2.1","in":8,"out":3}]}`))

	up := projectSummaryPeerRow(buildPeerRow(&peers[0], &rib, family.Family{}))
	assert.Equal(t, uint64(15), up[fieldRoutesReceived])
	assert.Equal(t, 8, up[fieldRoutesAccepted])
	assert.Equal(t, 3, up[fieldRoutesSent])
	assert.NotContains(t, up, "routes-active")
	assert.NotContains(t, up, "routes-offered")

	unanswered := projectSummaryPeerRow(buildPeerRow(&peers[0], &ribSummary{}, family.Family{}))
	assert.Equal(t, uint64(15), unanswered[fieldRoutesReceived], "the session answers whether or not the RIB does")
	assert.NotContains(t, unanswered, fieldRoutesAccepted, "a count the RIB did not answer is left out, never 0")
	assert.NotContains(t, unanswered, fieldRoutesSent, "a count the RIB did not answer is left out, never 0")

	noSession := projectSummaryPeerRow(buildPeerRow(&peers[1], &rib, family.Family{}))
	assert.NotContains(t, noSession, fieldRoutesReceived, "a live peer with no session has no count")

	configured := projectSummaryPeerRow(buildConfiguredOnlyPeerRow(&plugin.AppliedPeerInfo{
		Name: "cfg1", Address: netip.MustParseAddr("192.0.2.3"),
	}))
	for _, key := range []string{fieldRoutesReceived, fieldRoutesAccepted, fieldRoutesSent} {
		assert.NotContains(t, configured, key, "a configured peer with no session has no %s", key)
	}
}

// VALIDATES: AC-7 through the dispatcher: `show bgp | summary` carries
// `routes-received` on the established peer's compact row with no RIB loaded,
// and none on the peer with no session.
// PREVENTS: the projection of the compact row dropping the session's count.
func TestBgpSummaryCarriesRoutesReceived(t *testing.T) {
	ctx := newTestContext(&mockReactor{peers: routesReceivedPeers()})
	resp, err := handleBgpOverview(ctx, peerViewArgs(pipeOpSummary))
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	rows, ok := data[fieldPeers].(plugin.Slice[plugin.Map])
	require.True(t, ok)
	require.Len(t, rows, 2)
	assert.Equal(t, uint64(15), rows[0][fieldRoutesReceived])
	assert.NotContains(t, rows[1], fieldRoutesReceived)
}
