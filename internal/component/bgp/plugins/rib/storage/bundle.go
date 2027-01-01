// Design: docs/architecture/pool-architecture.md — Design decisions: a route holds its path and one shared list of its other attributes
// Related: attributes.go — reading a list
// Related: attrparse.go — making one

package storage

import (
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
)

// attributeList is what a route carries apart from its AS path: the numbers
// themselves, and one reference for each other attribute. Routes with equal
// attributes share one. It holds no pointer and no bool, which attrtable.Lists
// asks for.
type attributeList struct {
	nextHop          pool.NextHopRef
	communities      pool.CommunitiesRef
	largeCommunities pool.LargeCommunitiesRef
	extCommunities   pool.ExtCommunitiesRef
	clusterList      pool.ClusterListRef
	aggregator       pool.AggregatorRef
	otherAttrs       pool.OtherAttrsRef
	med              uint32
	localPref        uint32
	originatorID     uint32
	origin           uint8
	// present says which of the attributes below the route carries, because each
	// of their numbers can be 0 in a route that does.
	present uint8
}

// The bits of attributeList.present.
const (
	carriesOrigin uint8 = 1 << iota
	carriesMED
	carriesLocalPref
	carriesOriginatorID
	carriesAtomicAggregate
)

// carries reports whether the route carries the attribute of one bit.
func (l *attributeList) carries(bit uint8) bool { return l.present&bit != 0 }

// The two tables of this package. Both are in the group of the package pool.
var (
	paths = pool.MakePaths(JudgeASPath)
	lists = pool.MakeLists(giveBackList)
)

// giveBackList gives back each reference that a list holds. The table calls it
// for a list that it really frees (attrtable.NewLists).
func giveBackList(list attributeList) {
	pool.NextHop.GiveBack(list.nextHop)
	pool.Communities.GiveBack(list.communities)
	pool.LargeCommunities.GiveBack(list.largeCommunities)
	pool.ExtCommunities.GiveBack(list.extCommunities)
	pool.ClusterList.GiveBack(list.clusterList)
	pool.Aggregator.GiveBack(list.aggregator)
	pool.OtherAttrs.GiveBack(list.otherAttrs)
}

// retainList takes one more reference to each value of list, for a changed copy
// of it. On an error it took none.
func retainList(list *attributeList) error {
	var held attributeList
	err := retainValue(pool.NextHop, list.nextHop, &held.nextHop)
	if err == nil {
		err = retainValue(pool.Communities, list.communities, &held.communities)
	}
	if err == nil {
		err = retainValue(pool.LargeCommunities, list.largeCommunities, &held.largeCommunities)
	}
	if err == nil {
		err = retainValue(pool.ExtCommunities, list.extCommunities, &held.extCommunities)
	}
	if err == nil {
		err = retainValue(pool.ClusterList, list.clusterList, &held.clusterList)
	}
	if err == nil {
		err = retainValue(pool.Aggregator, list.aggregator, &held.aggregator)
	}
	if err == nil {
		err = retainValue(pool.OtherAttrs, list.otherAttrs, &held.otherAttrs)
	}
	if err != nil {
		giveBackList(held)
	}
	return err
}

// retainValue takes one more reference to a value, and writes down in held that
// it did. A reference that names none has nothing to take.
func retainValue[K any](table *attrtable.Values[K], ref attrtable.ValueRef[K], held *attrtable.ValueRef[K]) error {
	if ref.IsNone() {
		return nil
	}
	if err := table.Retain(ref); err != nil {
		return err
	}
	*held = ref
	return nil
}
