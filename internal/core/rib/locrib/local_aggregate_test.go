// Design: docs/architecture/rib/unified-locrib.md -- an aggregate supersedes its own source's routes
// Related: entry.go -- selectBest
// Related: prospective.go -- PreviewSelected, standingAggregate, supersedes
//
// VALIDATES: an aggregate this router made is selected over every other route of
// its source for the same prefix, whatever the order, distance or metric, and
// ranks against another source by distance alone.
// PREVENTS: a learned route for exactly the aggregate's prefix replacing the
// discard, which RFC 4632 Section 5.1 rule 2 requires.

package locrib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

var localAggregatePrefix = netip.MustParsePrefix("10.0.0.0/8")

func rankedPath(source redistevents.ProtocolID, instance uint32, distance uint8, metric uint32) Path {
	return Path{
		Source: source, Instance: instance, Metric: metric,
		NextHop:             netip.MustParseAddr("192.0.2.1"),
		HasDistanceOverride: true, DistanceOverride: distance,
	}
}

func localAggregatePaths() (aggregate, learned, other Path) {
	own := redistevents.RegisterProtocol("local-aggregate-test")
	aggregate = rankedPath(own, 1, 200, 500)
	aggregate.RouteType = routetype.Blackhole
	aggregate.LocalAggregate = true
	learned = rankedPath(own, 0, 20, 0)
	other = rankedPath(redistevents.RegisterProtocol("local-aggregate-igp-test"), 0, 110, 0)
	return aggregate, learned, other
}

// Fails when selectBest ranks a superseded path: the learned route's distance
// (20) and metric (0) are both better than the aggregate's.
func TestLocalAggregateIsSelectedOverItsSourcesRoutes(t *testing.T) {
	aggregate, learned, other := localAggregatePaths()
	orders := map[string][]Path{
		"learned first":   {learned, aggregate},
		"aggregate first": {aggregate, learned},
	}
	for name, order := range orders {
		t.Run(name, func(t *testing.T) {
			r := NewRIB()
			for _, path := range order {
				r.Insert(family.IPv4Unicast, localAggregatePrefix, path)
			}
			best, found := r.Best(family.IPv4Unicast, localAggregatePrefix)
			require.True(t, found)
			require.True(t, best.LocalAggregate, "the learned route is selected over the aggregate")

			// Another source still wins by its better distance, even though the
			// superseded learned route has a better one than both.
			r.Insert(family.IPv4Unicast, localAggregatePrefix, other)
			best, found = r.Best(family.IPv4Unicast, localAggregatePrefix)
			require.True(t, found)
			require.Equal(t, other.Source, best.Source, "a better configured distance no longer wins")
			r.Remove(family.IPv4Unicast, localAggregatePrefix, other.Source, other.Instance)

			// The learned route was set aside, not lost.
			r.Remove(family.IPv4Unicast, localAggregatePrefix, aggregate.Source, aggregate.Instance)
			best, found = r.Best(family.IPv4Unicast, localAggregatePrefix)
			require.True(t, found, "the learned route did not come back")
			require.Equal(t, learned.Instance, best.Instance)
			require.False(t, best.RouteType.Discards())
		})
	}
}

// Fails when PreviewSelected folds pairs without the group's aggregate: the
// learned route then eliminates the other source before the aggregate is
// compared, and the preview answers a path an insert would not select.
func TestPreviewSelectedAppliesTheAggregateToTheWholeGroup(t *testing.T) {
	aggregate, learned, other := localAggregatePaths()

	r := NewRIB()
	r.Insert(family.IPv4Unicast, localAggregatePrefix, learned)
	preview, found := r.PreviewSelected(family.IPv4Unicast, localAggregatePrefix, aggregate)
	require.True(t, found)
	require.True(t, preview.LocalAggregate, "the offered aggregate lost to the learned route")

	r.Insert(family.IPv4Unicast, localAggregatePrefix, other)
	preview, found = r.PreviewSelected(family.IPv4Unicast, localAggregatePrefix, aggregate)
	require.True(t, found)
	r.Insert(family.IPv4Unicast, localAggregatePrefix, aggregate)
	selected, _ := r.Best(family.IPv4Unicast, localAggregatePrefix)
	require.Equal(t, selected.Source, preview.Source, "the preview and the insert disagree")
	require.Equal(t, other.Source, preview.Source)

	r.Remove(family.IPv4Unicast, localAggregatePrefix, other.Source, other.Instance)
	preview, found = r.PreviewSelected(family.IPv4Unicast, localAggregatePrefix, learned)
	require.True(t, found)
	require.True(t, preview.LocalAggregate, "an offered learned route replaced the stored aggregate")
}

// Fails when forwardingMembers does not skip a superseded path: the learned
// route has the winner's distance and metric, so it would share the traffic.
func TestSupersededRouteIsNoForwardingMember(t *testing.T) {
	aggregate, learned, other := localAggregatePaths()
	other.DistanceOverride = learned.DistanceOverride
	other.NextHop = netip.MustParseAddr("192.0.2.2")

	r := NewRIB()
	for _, path := range []Path{other, learned, aggregate} {
		r.Insert(family.IPv4Unicast, localAggregatePrefix, path)
	}
	best, found := r.Best(family.IPv4Unicast, localAggregatePrefix)
	require.True(t, found)
	require.Equal(t, other.Source, best.Source)
	var members []ForwardingMember
	r.Inspect(family.IPv4Unicast, localAggregatePrefix, func(group PathGroup) {
		members = group.ForwardingMembers(best)
	})
	for i := range members {
		require.Equal(t, other.Source, members[i].Source, "a superseded route forwards")
	}
}

// Fails when Equal does not compare LocalAggregate: a learned route that turns
// into the aggregate with the same next hop then reads as no change.
func TestPathEqualComparesTheAggregateMark(t *testing.T) {
	aggregate, _, _ := localAggregatePaths()
	unmarked := aggregate
	require.True(t, aggregate.Equal(unmarked))
	unmarked.LocalAggregate = false
	require.False(t, aggregate.Equal(unmarked))
}
