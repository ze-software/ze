// Design: docs/architecture/pool-architecture.md -- Design decisions: one table for each path attribute
// Related: bundle.go -- attributeList, whose fields are such references
// Related: attributes.go -- ASPathRef

package storage

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
)

// TestReferencesOfTwoTablesDoNotMix compares the types of the references to every
// attribute table of bgp-rib.
//
// VALIDATES: the compiler refuses a reference to one table where a reference to
// another one is asked for: AS paths, attribute lists, and each table of values.
// PREVENTS: a route read, held or given back in the wrong table, where its number
// names the value of another route.
//
// MUTATION: in pool/attributes.go, make communitiesValue an alias of nextHopValue.
func TestReferencesOfTwoTablesDoNotMix(t *testing.T) {
	references := []struct {
		table string
		ref   reflect.Type
	}{
		{"as-path", reflect.TypeFor[ASPathRef]()},
		{"attribute-list", reflect.TypeFor[attrtable.ListRef[attributeList]]()},
		{"next-hop", reflect.TypeFor[pool.NextHopRef]()},
		{"communities", reflect.TypeFor[pool.CommunitiesRef]()},
		{"large-communities", reflect.TypeFor[pool.LargeCommunitiesRef]()},
		{"ext-communities", reflect.TypeFor[pool.ExtCommunitiesRef]()},
		{"cluster-list", reflect.TypeFor[pool.ClusterListRef]()},
		{"aggregator", reflect.TypeFor[pool.AggregatorRef]()},
		{"other-attrs", reflect.TypeFor[pool.OtherAttrsRef]()},
		{"labels", reflect.TypeFor[pool.LabelsRef]()},
		{"sent", reflect.TypeFor[pool.SentRef]()},
	}
	require.Len(t, references, len(pool.AllNamedPools()), "every table must be compared")
	for i, from := range references {
		for j, to := range references {
			if i == j {
				continue
			}
			require.False(t, from.ref.AssignableTo(to.ref), "a reference to %s is taken for one to %s", from.table, to.table)
		}
	}
}
