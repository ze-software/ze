// Design: docs/architecture/behavior/fsm-established.md -- the received route set of every family
// Related: session_prefix_set.go -- the per-family sets that hold packed identities

package reactor

import (
	"encoding/binary"
	"hash/maphash"
)

// packedIdentitySetMinSlots is the number of slots a set's table starts at.
const packedIdentitySetMinSlots = 8

// packedIdentitySet is the set of one family's packed route identities
// (packShortPrefixKey): an open-addressed table of uint64 slots with linear
// probing. A Go map[uint64]struct{} pads each slot to 16 octets, because a
// struct that ends in a zero-size field gets a byte of padding, and its tables
// fall to 7/16 full when they split, so 1M IPv4 identities cost 37 heap octets
// each. Here a slot is 8 octets and the table stays between 3/8 and 3/4 full,
// so an identity costs at most 22 octets, and 17 at 1M.
//
// The zero value is an empty set, and every reader answers on a nil set as on
// an empty one. Slot value 0 marks an empty slot, so the identity 0 (an empty
// key) is held by hasZero. The hash is seeded per set (hash/maphash), so a peer
// cannot choose identities that share one probe chain.
//
// NOT safe for concurrent use: the session read goroutine owns it, as it owns
// prefixCounts.
type packedIdentitySet struct {
	slots   []uint64
	entries int
	hasZero bool
	seed    maphash.Seed
}

// len returns the number of identities the set holds.
func (p *packedIdentitySet) len() int {
	if p == nil {
		return 0
	}
	return p.entries
}

// has reports whether the set holds k.
func (p *packedIdentitySet) has(k uint64) bool {
	if p == nil {
		return false
	}
	if k == 0 {
		return p.hasZero
	}
	if len(p.slots) == 0 {
		return false
	}
	_, held := p.find(k)
	return held
}

// insert adds k and reports whether the set did not hold it. It allocates only
// when the table grows.
func (p *packedIdentitySet) insert(k uint64) bool {
	if k == 0 {
		if p.hasZero {
			return false
		}
		p.hasZero = true
		p.entries++
		return true
	}
	if len(p.slots) == 0 {
		p.grow()
	}
	slot, held := p.find(k)
	if held {
		return false
	}
	if (p.entries+1)*4 > len(p.slots)*3 {
		p.grow()
		slot, _ = p.find(k)
	}
	p.slots[slot] = k
	p.entries++
	return true
}

// remove deletes k and reports whether the set held it. The identities after k
// on its probe chain are shifted back into the hole (backward-shift deletion),
// so no tombstone is left and every chain stays unbroken.
func (p *packedIdentitySet) remove(k uint64) bool {
	if p == nil {
		return false
	}
	if k == 0 {
		if !p.hasZero {
			return false
		}
		p.hasZero = false
		p.entries--
		return true
	}
	if len(p.slots) == 0 {
		return false
	}
	hole, held := p.find(k)
	if !held {
		return false
	}
	mask := len(p.slots) - 1
	for next := (hole + 1) & mask; p.slots[next] != 0; next = (next + 1) & mask {
		// The identity at next may fill the hole when the hole lies on its
		// probe path, from its home slot to next.
		if (next-p.home(p.slots[next]))&mask >= (next-hole)&mask {
			p.slots[hole] = p.slots[next]
			hole = next
		}
	}
	p.slots[hole] = 0
	p.entries--
	return true
}

// each calls visit with every identity the set holds, in no order.
func (p *packedIdentitySet) each(visit func(uint64)) {
	if p == nil {
		return
	}
	if p.hasZero {
		visit(0)
	}
	for _, k := range p.slots {
		if k != 0 {
			visit(k)
		}
	}
}

// find returns the slot holding k, or the empty slot that ends k's probe
// chain. The table is at most 3/4 full, so the walk always ends. k MUST NOT be
// 0 and the table MUST be allocated.
func (p *packedIdentitySet) find(k uint64) (int, bool) {
	mask := len(p.slots) - 1
	for slot := p.home(k); ; slot = (slot + 1) & mask {
		switch p.slots[slot] {
		case k:
			return slot, true
		case 0:
			return slot, false
		}
	}
}

// home returns k's first probe slot.
func (p *packedIdentitySet) home(k uint64) int {
	var octets [8]byte
	binary.LittleEndian.PutUint64(octets[:], k)
	return int(maphash.Bytes(p.seed, octets[:]) & uint64(len(p.slots)-1))
}

// grow doubles the table and re-inserts every identity, seeding the hash on
// the first call.
func (p *packedIdentitySet) grow() {
	if len(p.slots) == 0 {
		p.seed = maphash.MakeSeed()
		p.slots = make([]uint64, packedIdentitySetMinSlots)
		return
	}
	old := p.slots
	p.slots = make([]uint64, 2*len(old))
	mask := len(p.slots) - 1
	for _, k := range old {
		if k == 0 {
			continue
		}
		slot := p.home(k)
		for p.slots[slot] != 0 {
			slot = (slot + 1) & mask
		}
		p.slots[slot] = k
	}
}
