// Design: docs/architecture/pool-architecture.md -- Design decisions: one table for the attribute blocks, and one for the next hops
// Design: docs/architecture/memory/lifetime-contracts.md -- how long borrowed octets are good
// Overview: compact_store.go -- the stores that share these tables

package adj_rib_in

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// The two table types only name a table each, so that the compiler refuses a
// reference to a next hop where one to an attribute block belongs.
type (
	attributeBlockTable struct{}
	nextHopFieldTable   struct{}

	attributesRef = attrtable.ValueRef[attributeBlockTable]
	nextHopRef    = attrtable.ValueRef[nextHopFieldTable]
)

// sharedOctets holds the octets that received routes share: the base attributes
// of an UPDATE as one value, because a replay has to give back the received
// octets, and the whole next-hop field. Equal octets are stored once, across the
// peers and the network instances of one plugin process.
//
// The plugin process makes one and gives it to the store of every network
// instance. It MUST start the worker of group, and stop it after the last store
// is emptied: what a store releases waits in the tables, and the worker frees it.
//
// Safe for concurrent use.
type sharedOctets struct {
	group      *attrtable.Group
	attributes *attrtable.Values[attributeBlockTable]
	nextHops   *attrtable.Values[nextHopFieldTable]
}

// newSharedOctets makes the two tables, empty and without a worker.
func newSharedOctets() *sharedOctets {
	group := attrtable.NewGroup()
	return &sharedOctets{
		group:      group,
		attributes: attrtable.NewValues[attributeBlockTable](group, "received-attributes"),
		nextHops:   attrtable.NewValues[nextHopFieldTable](group, "received-next-hop"),
	}
}

// storeOctets stores octets in table and answers with one reference, which the
// caller MUST give back with releaseOctets. No octets need no entry, and get the
// reference that names none. The error is attrtable.ErrFull or ErrTooLong.
func storeOctets[K any](table *attrtable.Values[K], octets []byte) (attrtable.ValueRef[K], error) {
	if len(octets) == 0 {
		return attrtable.ValueRef[K]{}, nil
	}
	return table.Store(octets)
}

// shareOctets takes one more reference to what ref names, without reading it.
// The caller MUST give it back with releaseOctets.
func shareOctets[K any](table *attrtable.Values[K], ref attrtable.ValueRef[K]) error {
	if ref.IsNone() {
		return nil
	}
	if err := table.Retain(ref); err != nil {
		return fmt.Errorf("adj-rib-in: share stored octets: %w", err)
	}
	return nil
}

// releaseOctets gives one reference back. The caller MUST have taken what held
// it out of its store first.
func releaseOctets[K any](table *attrtable.Values[K], ref attrtable.ValueRef[K]) {
	if ref.IsNone() {
		return
	}
	if err := table.Release(ref); err != nil {
		logger().Error("adj-rib-in released octets that no route holds; this is a bgp-adj-rib-in defect, report it with this line",
			"code", diagnostic.CodeDoctorInternalDefect, "table", table.Name(), "error", err)
	}
}

// readOctets returns what ref names, borrowed from table. A caller that does not
// hold a reference itself MUST hold the lock of the store it took ref from, for
// as long as it looks: once the last reference is given back, the same place can
// hold the octets of another route.
func readOctets[K any](table *attrtable.Values[K], ref attrtable.ValueRef[K]) ([]byte, error) {
	if ref.IsNone() {
		return []byte{}, nil
	}
	octets, err := table.Value(ref)
	if err != nil {
		return nil, fmt.Errorf("adj-rib-in: read stored octets: %w", err)
	}
	return slices.Clip(octets), nil
}
