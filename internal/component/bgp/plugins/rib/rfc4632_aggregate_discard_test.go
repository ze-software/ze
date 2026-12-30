// Design: docs/architecture/plugin/rib-storage-design.md -- the aggregate is a discard route on this router
// Related: aggregate.go -- publishAggregateRoute, aggregateBestChange, withdrawAggregateRoute, aggregateLocalAddresses
//
// VALIDATES: a BGP aggregate reaches the Loc-RIB and the best-change event as a
// discard route on its first install, on an update and in a replay, and leaves
// both when it is withdrawn. The NEXT_HOP peers are told does not change.
// PREVENTS: traffic for an address no contributor covers being sent to a
// contributor's next hop, which can send it back (RFC 9774 Section 6.3).

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

var (
	aggTestPrefix      = netip.MustParsePrefix("10.0.0.0/8")
	aggTestContributor = netip.MustParsePrefix("10.1.0.0/16")
	aggTestSecond      = netip.MustParsePrefix("10.2.0.0/16")
	aggTestPeer        = netip.MustParseAddr("192.0.2.1")
)

const aggTestPeerAS uint32 = 65010

// aggTestConfig configures one aggregate, aggTestPrefix, with every default.
func aggTestConfig() map[string]any {
	return map[string]any{
		"router-id": "198.51.100.1",
		"session":   map[string]any{"asn": map[string]any{"local": "65000"}},
		"aggregate": map[string]any{
			aggTestPrefix.String(): map[string]any{"prefix": aggTestPrefix.String()},
		},
	}
}

func aggTestRoute(asPath []uint32, med uint32) aggContributorSpec {
	return aggContributorSpec{
		origin: attribute.OriginIGP, asPath: asPath, nextHop: aggTestPeer, hasMED: true, med: med,
	}
}

// RFC requirement: RFC4632-5.1-1 positive -- while the aggregate stands, its Loc-RIB route and its best-change event are a blackhole, so a packet that matches it and no more specific route is discarded, and the contributor's own route does not discard.
// RFC requirement: RFC4632-5.1-1 negative -- when its last contributor is withdrawn Ze generates no aggregate, and the blackhole leaves the Loc-RIB with it.
func TestAggregateIsADiscardRouteOnThisRouter(t *testing.T) {
	r, loc, sent := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestContributor,
		aggTestRoute([]uint32{aggTestPeerAS}, 10))

	// requireDiscard reads both local outputs and the peers' one.
	requireDiscard := func(action string, med uint32) {
		t.Helper()
		path, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
		require.True(t, found, "%s: the aggregate is not in the Loc-RIB", action)
		require.Equal(t, routetype.Blackhole, path.RouteType, "%s: the Loc-RIB path forwards", action)
		require.Equal(t, aggTestPeer, path.NextHop, "%s: the path lost the NEXT_HOP peers are told", action)
		require.Equal(t, med, path.Metric, action)

		change, found := sent.lastChangeFor(aggTestPrefix)
		require.True(t, found, "%s: no best-change event", action)
		require.Equal(t, routetype.Blackhole, change.RouteType, "%s: the best-change event forwards", action)
		require.Equal(t, med, change.Metric, action)

		command, found := sent.lastCommandContaining(aggTestPrefix.String())
		require.True(t, found, "%s: no peer was sent the aggregate", action)
		require.Contains(t, command, " nhop "+aggTestPeer.String()+" ", action)
		require.NotContains(t, command, "blackhole", "%s: the discard is local and never announced", action)
	}

	requireDiscard("install", 10)
	change, _ := sent.lastChangeFor(aggTestPrefix)
	require.Equal(t, ribevents.BestChangeAdd, change.Action)

	// The more specific route keeps forwarding.
	specific, found := loc.Best(family.IPv4Unicast, aggTestContributor)
	require.True(t, found)
	require.False(t, specific.RouteType.Discards(), "the contributor became a discard")

	sent.reset()
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestContributor,
		aggTestRoute([]uint32{aggTestPeerAS}, 20))
	requireDiscard("update", 20)
	change, _ = sent.lastChangeFor(aggTestPrefix)
	require.Equal(t, ribevents.BestChangeUpdate, change.Action)

	// A consumer that asks for the table is handed the same action.
	replayed := false
	entries := r.collectBestPaths()[family.IPv4Unicast]
	for i := range entries {
		if entries[i].Prefix != aggTestPrefix {
			continue
		}
		replayed = true
		require.Equal(t, routetype.Blackhole, entries[i].RouteType, "the replayed entry forwards")
		require.Equal(t, aggTestPeer, entries[i].NextHop)
	}
	require.True(t, replayed, "the replay holds no aggregate")

	sent.reset()
	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)
	_, found = loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.False(t, found, "the discard outlived its last contributor")
	change, found = sent.lastChangeFor(aggTestPrefix)
	require.True(t, found)
	require.Equal(t, ribevents.BestChangeWithdraw, change.Action)
}

// VALIDATES: two session addresses give the same aggregate NEXT_HOP every time.
// PREVENTS: a map walk choosing another one, which announces the aggregate
// again with nothing changed.
func TestAggregateLocalAddressesAreInAStableOrder(t *testing.T) {
	r := newTestRIBManager(t)
	system := netip.MustParseAddr("192.0.2.1")
	r.localAddrsFn = func() []netip.Addr { return []netip.Addr{system} }

	want := make([]netip.Addr, 0, 17)
	addr := netip.MustParseAddr("198.51.100.1")
	for owner := range uint64(16) {
		r.peerMeta[owner+1] = &peerMetadata{LocalAddress: addr}
		want = append(want, addr)
		addr = addr.Next()
	}
	want = append(want, system)

	for range 8 {
		require.Equal(t, want, r.aggregateLocalAddresses())
	}
}
