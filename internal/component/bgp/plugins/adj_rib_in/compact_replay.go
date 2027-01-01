// Design: docs/architecture/bgp/replay-cursor.md -- a page is relayed after the store is unlocked
// Overview: compact_store.go -- storedRoute, whose bytes this copies

package adj_rib_in

import (
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// replayOctetsBlock is the size of one block of a replayOctets.
const replayOctetsBlock = 32 << 10

// replayOctets owns the bytes of the routes one replay carries. What a
// storedRoute returns is borrowed from the store and MUST NOT outlive its lock,
// while a replay is relayed after the lock is released. Nothing has to be
// released: the bytes live as long as a slice of them does.
//
// Consecutive routes with the same attributes or the same next hop get the same
// slice, so a run costs one copy and the relay still sees equal attributes. A
// caller that keeps only some of the routes it walks MUST choose them first and
// copy after, or the copies of the others stay in memory with the page.
//
// The zero value is ready. NOT safe for concurrent use, and for one hold of the
// store's lock only: it recognizes a repeat by a reference it does not hold, which
// can name other octets after the lock.
type replayOctets struct {
	block      []byte // filled in order and never moved
	attributes replayRun[attributeBlockTable]
	nextHop    replayRun[nextHopFieldTable]
}

// replayRun is the last value copied from one table.
type replayRun[K any] struct {
	ref    attrtable.ValueRef[K]
	octets []byte
}

// copyRoute copies what a replay sends of route. The caller MUST NOT modify the
// slices, because routes share them.
func (o *replayOctets) copyRoute(route storedRoute) (attributes, nextHop, nlri []byte, err error) {
	shared := route.table.store.shared
	attributesHeld, nextHopHeld := route.table.updateShared(route.header().receivedRef())
	attributes, err = copyRepeated(o, &o.attributes, shared.attributes, attributesHeld)
	if err != nil {
		return nil, nil, nil, err
	}
	nextHop, err = copyRepeated(o, &o.nextHop, shared.nextHops, nextHopHeld)
	if err != nil {
		return nil, nil, nil, err
	}
	var small [64]byte
	return attributes, nextHop, o.copyOctets(route.appendNLRI(small[:0])), nil
}

// copyRepeated returns what ref names in table, copied into o unless run already
// holds it.
func copyRepeated[K any](o *replayOctets, run *replayRun[K], table *attrtable.Values[K], ref attrtable.ValueRef[K]) ([]byte, error) {
	if run.octets != nil {
		if run.ref == ref {
			return run.octets, nil
		}
	}
	borrowed, err := readOctets(table, ref)
	if err != nil {
		return nil, err
	}
	*run = replayRun[K]{ref: ref, octets: o.copyOctets(borrowed)}
	return run.octets, nil
}

// copyOctets returns a copy of octets that an append cannot grow into another.
func (o *replayOctets) copyOctets(octets []byte) []byte {
	if len(octets) == 0 {
		return nil
	}
	if cap(o.block)-len(o.block) < len(octets) {
		o.block = make([]byte, 0, max(replayOctetsBlock, len(octets)))
	}
	start := len(o.block)
	o.block = append(o.block, octets...)
	return o.block[start:len(o.block):len(o.block)]
}
