// Design: docs/architecture/plugin/rib-storage-design.md -- Aggregates, the AS_PATH of an aggregate
// Related: aggregate.go -- aggregateBriefASPath, the common leading AS_SEQUENCE
// Related: rfc4271_aggregate_test.go -- newAggregateTestRIB and the wire helpers
// RFC: standards/rfc/short/rfc4271.md -- Section 9.2.2.2, the AS_PATH conditions

package rib

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// aggregateASPathOf aggregates two routes with the given AS_PATHs, keeping the path
// up to the right-most AS 65010, and returns the AS_PATH that both consumers see:
// the wire attribute of the best-change event and the command sent to the peers.
func aggregateASPathOf(t *testing.T, first, second []uint32) []uint32 {
	t.Helper()
	r, _, sent := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, map[string]any{
		"router-id": "198.51.100.1",
		"session":   map[string]any{"asn": map[string]any{"local": "65000"}},
		"aggregate": map[string]any{
			aggTestPrefix.String(): map[string]any{"prefix": aggTestPrefix.String(), "brief-origin-as": "65010"},
		},
	})
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestContributor, aggTestRoute(first, 10))
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestSecond, aggTestRoute(second, 10))

	agg, active := r.ActiveAggregate(aggTestPrefix)
	require.True(t, active, "the two routes are aggregated")
	change, found := sent.lastChangeFor(aggTestPrefix)
	require.True(t, found, "no best-change event")
	path := decodeWireASPath4(t, change.Attributes)
	command, found := sent.lastCommandContaining(aggTestPrefix.String())
	require.True(t, found, "no peer was sent the aggregate")
	require.Equal(t, formatAggregateAnnounceCommand(agg), command, "the peers get the current aggregate")
	require.Equal(t, agg.ASPath, path, "the peers and the consumers get one AS_PATH")
	_, atomics := countAttrs(change.Attributes, attribute.AttrAtomicAggregate)
	require.Equal(t, 1, atomics, "AS numbers were left out")
	return path
}

// TestRFC4271AggregateASPathKeepsSharedTuples aggregates two routes whose AS_PATHs
// share the AS_SEQUENCE 65010 65020 65010 and then differ.
//
// VALIDATES: the shared sequence is kept whole. Each of its AS numbers is in both
// AS_PATHs, and each pair is in the same order there.
// PREVENTS: an aggregate that satisfies both conditions by carrying no AS_PATH.
//
// RFC requirement: RFC4271-9.2.2.2-7 positive -- the aggregate of routes with AS_PATHs 65010 65020 65010 65041 and 65010 65020 65010 65042 65043 carries AS_SEQUENCE 65010 65020 65010, and each AS number in it is in both AS_PATHs.
// RFC requirement: RFC4271-9.2.2.2-8 positive -- the aggregate of routes with AS_PATHs 65010 65020 65010 65041 and 65010 65020 65010 65042 65043 carries AS_SEQUENCE 65010 65020 65010, and for each pair X before Y in it, X is before Y in both AS_PATHs.
func TestRFC4271AggregateASPathKeepsSharedTuples(t *testing.T) {
	routes := [][]uint32{{65010, 65020, 65010, 65041}, {65010, 65020, 65010, 65042, 65043}}
	aggregate := aggregateASPathOf(t, routes[0], routes[1])
	require.Equal(t, []uint32{65010, 65020, 65010}, aggregate)

	t.Run("RFC4271-9.2.2.2-7", func(t *testing.T) {
		for _, route := range routes {
			for _, asn := range aggregate {
				require.Contains(t, route, asn)
			}
		}
	})
	t.Run("RFC4271-9.2.2.2-8", func(t *testing.T) {
		for _, route := range routes {
			for y := range aggregate {
				for x := range y {
					first := slices.Index(route, aggregate[x])
					require.GreaterOrEqual(t, first, 0)
					require.Contains(t, route[first+1:], aggregate[y], "%d before %d in %v", aggregate[x], aggregate[y], route)
				}
			}
		}
	})
}

// TestRFC4271AggregateASPathDropsUnsharedTuples aggregates routes whose AS_PATHs
// break one condition each: an AS number that only one route has, and two AS
// numbers that both routes have in opposite orders. Each time 65010 follows them, so
// the AS_PATH of either route alone would keep them.
//
// VALIDATES: the aggregate carries 65010 alone.
// PREVENTS: an AS_PATH copied from one contributor.
//
// RFC requirement: RFC4271-9.2.2.2-7 negative -- when 65030 is in the AS_PATH of only one route (65010 65030 65010 against 65010 65020 65010), the aggregate carries AS_SEQUENCE 65010 alone, with neither 65030 nor 65020.
// RFC requirement: RFC4271-9.2.2.2-8 negative -- when two routes hold 65020 and 65030 in opposite orders (65010 65020 65030 65010 against 65010 65030 65020 65010), the aggregate carries AS_SEQUENCE 65010 alone, with neither 65020 nor 65030.
func TestRFC4271AggregateASPathDropsUnsharedTuples(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second []uint32
	}{
		{"RFC4271-9.2.2.2-7", []uint32{65010, 65030, 65010}, []uint32{65010, 65020, 65010}},
		{"RFC4271-9.2.2.2-8", []uint32{65010, 65020, 65030, 65010}, []uint32{65010, 65030, 65020, 65010}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, []uint32{65010}, aggregateASPathOf(t, tc.first, tc.second))
		})
	}
}
