// Design: docs/architecture/pool-architecture.md -- Design decisions: one table for each path attribute
// Related: reference.go -- the group that holds the tables

package pool

import "github.com/ze-software/ze/internal/component/bgp/attrtable"

// Each of these types only names the values of one table, so that the compiler
// refuses a reference to another one.
type (
	nextHopValue          struct{}
	communitiesValue      struct{}
	largeCommunitiesValue struct{}
	extCommunitiesValue   struct{}
	clusterListValue      struct{}
	aggregatorValue       struct{}
	otherAttrsValue       struct{}
)

// A reference to a value of each table. The zero value names none.
type (
	NextHopRef          = attrtable.ValueRef[nextHopValue]
	CommunitiesRef      = attrtable.ValueRef[communitiesValue]
	LargeCommunitiesRef = attrtable.ValueRef[largeCommunitiesValue]
	ExtCommunitiesRef   = attrtable.ValueRef[extCommunitiesValue]
	ClusterListRef      = attrtable.ValueRef[clusterListValue]
	AggregatorRef       = attrtable.ValueRef[aggregatorValue]
	OtherAttrsRef       = attrtable.ValueRef[otherAttrsValue]
)

// The tables of the attributes of a received route. ORIGIN, MULTI_EXIT_DISC,
// LOCAL_PREF, ORIGINATOR_ID and ATOMIC_AGGREGATE have none: they are in the
// attribute list itself. The package storage makes the tables of the lists and
// of the AS paths.
var (
	// NextHop holds NEXT_HOP (RFC 4271 Section 4.3 c).
	NextHop = attrtable.NewValues[nextHopValue](tables, "next-hop")
	// Communities holds COMMUNITIES (RFC 1997).
	Communities = attrtable.NewValues[communitiesValue](tables, "communities")
	// LargeCommunities holds LARGE_COMMUNITIES (RFC 8092).
	LargeCommunities = attrtable.NewValues[largeCommunitiesValue](tables, "large-communities")
	// ExtCommunities holds EXTENDED_COMMUNITIES (RFC 4360).
	ExtCommunities = attrtable.NewValues[extCommunitiesValue](tables, "ext-communities")
	// ClusterList holds CLUSTER_LIST (RFC 4456).
	ClusterList = attrtable.NewValues[clusterListValue](tables, "cluster-list")
	// Aggregator holds AGGREGATOR (RFC 4271 Section 5.1.7).
	Aggregator = attrtable.NewValues[aggregatorValue](tables, "aggregator")
	// OtherAttrs holds every other attribute of a route, as one value.
	OtherAttrs = attrtable.NewValues[otherAttrsValue](tables, "other-attrs")
)
