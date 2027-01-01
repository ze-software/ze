// Design: docs/architecture/pool-architecture.md -- Design decisions: routes share a list of their attributes other than the path
// Related: section.go -- the sections and the delayed free
// Related: values.go -- the tables whose references a list holds

package attrtable

import (
	"hash/maphash"
	"math/bits"
	"unsafe"

	"github.com/ze-software/ze/internal/core/memguard"
)

// listSlots is how many lists one chunk holds.
const listSlots = 256

type listChunk[L comparable] struct {
	lists  [listSlots]L
	counts [listSlots]uint32
}

// ListRef names one list of a Lists table of the same L. The zero value names
// none. It can be compared, as a ValueRef can.
//
//	31      30   27 26      23 22                  0
//	| names | section | zero |       position       |
type ListRef[L comparable] struct{ bits uint32 }

// IsNone reports whether the reference names no list.
func (r ListRef[L]) IsNone() bool { return r.bits == 0 }

func (r ListRef[L]) split() (i, at uint32) {
	return r.bits >> (valuePositionBits + 4) & sectionMask, r.bits & (1<<(valuePositionBits+4) - 1)
}

// Lists is a table of structs, each stored once. L MUST hold numbers and
// references only. A Go pointer or a bool in it would be wrong, because a debug
// build overwrites the octets of a freed list. A list keeps the references in it
// until it is really freed, also while it waits. Safe for concurrent use.
type Lists[L comparable] struct {
	core
	seed     maphash.Seed
	giveBack func(L)
	slabs    [sectionCount]slab[listChunk[L]]
	// freed holds a copy of each list freed under the current hold of the lock
	// of its section, until the lock is let go.
	freed [sectionCount][]L
}

// NewLists makes a table in g. Operators read name in show metrics pool.
// giveBack is called with a list whose references are to be given back: it calls
// GiveBack once for each of them, and nothing that takes turns or can wait.
func NewLists[L comparable](g *Group, name string, giveBack func(L)) *Lists[L] {
	l := &Lists[L]{seed: maphash.MakeSeed(), giveBack: giveBack}
	for i := range l.slabs {
		l.slabs[i].shift = uint8(bits.Len(listSlots) - 1) //nolint:gosec // 8
		l.slabs[i].limit = 1 << valuePositionBits
	}
	l.init(g, &defects{name: name}, l)
	g.addTable(l)
	return l
}

// Name is the name the table was made with.
func (l *Lists[L]) Name() string { return l.defects.name }

// Figures counts what the table holds.
func (l *Lists[L]) Figures() Figures {
	var f Figures
	l.addTo(&f)
	return f
}

// Store takes over the references in list, whatever it answers, and answers
// with one reference to the stored list. When an equal list is stored, in use or
// waiting, the references the caller brought are given back, and that list keeps
// its own. When the table refuses the list, they are given back too.
func (l *Lists[L]) Store(list L) (ListRef[L], error) {
	i, at, kept, err := l.intern(list)
	if !kept {
		l.giveBack(list)
	}
	if err != nil {
		return ListRef[L]{}, err
	}
	return ListRef[L]{bits: valueNamed | i<<(valuePositionBits+4) | at}, nil
}

// intern stores list, or finds it, and takes one reference. kept says that the
// table has the references in list now.
func (l *Lists[L]) intern(list L) (i, at uint32, kept bool, err error) {
	h := maphash.Comparable(l.seed, list)
	i = sectionOf(h)
	s := &l.sections[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	ref, known := s.index.Find(h, func(ref uint32) bool { return *l.list(i, ref-1) == list })
	if known {
		if err := l.hold(s, l.item(i, ref-1)); err != nil {
			return 0, 0, false, err
		}
		s.stored++
		s.hits++
		return i, ref - 1, false, nil
	}
	at, room := l.slabs[i].take(func() *listChunk[L] { return new(listChunk[L]) })
	if !room {
		return 0, 0, false, l.full
	}
	*l.list(i, at) = list
	if err := l.hold(s, l.item(i, at)); err != nil {
		panic("BUG: attrtable: a new list refused its first reference")
	}
	s.index.Insert(h, at+1, func(ref uint32) uint64 { return l.hash(i, ref-1) })
	s.stored++
	return i, at, true, nil
}

// list is the place of a list that is stored.
func (l *Lists[L]) list(i, at uint32) *L {
	return &l.slabs[i].chunk(at).lists[l.slabs[i].slot(at)]
}

func (l *Lists[L]) hash(i, at uint32) uint64 { return maphash.Comparable(l.seed, *l.list(i, at)) }

// List answers with a copy of the stored list. The references in the copy are
// the ones of the table: they are good for as long as the stored list is, under
// the caller's Mark, reference or lock, and the caller gives none of them back.
func (l *Lists[L]) List(ref ListRef[L]) (L, error) {
	var none L
	if ref.IsNone() {
		return none, ErrNotHeld
	}
	i, at := ref.split()
	chunk := l.slabs[i].chunk(at)
	if chunk == nil {
		return none, ErrNotHeld
	}
	return chunk.lists[l.slabs[i].slot(at)], nil
}

// Retain takes one more reference to a list.
func (l *Lists[L]) Retain(ref ListRef[L]) error {
	if ref.IsNone() {
		l.reportWrong(wrongNone)
		return ErrNotHeld
	}
	i, at := ref.split()
	l.sections[i].mu.Lock()
	return l.retain(i, l.item(i, at))
}

// Release gives one reference back. A caller takes its route out of its store
// first. The references in the list stay with it until it is really freed.
// ErrNotHeld says that nothing references the list, and that nothing changed.
func (l *Lists[L]) Release(ref ListRef[L]) error {
	if ref.IsNone() {
		l.reportWrong(wrongNone)
		return ErrNotHeld
	}
	i, at := ref.split()
	l.sections[i].mu.Lock()
	return l.release(i, at, l.item(i, at))
}

func (l *Lists[L]) item(i, at uint32) item {
	chunk := l.slabs[i].chunk(at)
	if chunk == nil {
		return item{}
	}
	slot := l.slabs[i].slot(at)
	return item{count: &chunk.counts[slot], octets: int(unsafe.Sizeof(chunk.lists[slot]))}
}

func (l *Lists[L]) retire(i, at uint32) {
	l.sections[i].index.Remove(l.hash(i, at), at+1, func(ref uint32) uint64 { return l.hash(i, ref-1) })
	held := l.list(i, at)
	l.freed[i] = append(l.freed[i], *held)
	if memguard.Enabled {
		// L holds no pointer, so its octets can be overwritten.
		memguard.Poison(unsafe.Slice((*byte)(unsafe.Pointer(held)), unsafe.Sizeof(*held))) //nolint:gosec // debug build, and inside *held
	}
	l.slabs[i].free(at)
}

// unlock lets the lock go and then gives back what the freed lists held. It
// reads that from the copies: another list can be in the position by now.
func (l *Lists[L]) unlock(i uint32) {
	if len(l.freed[i]) <= releaseTurns {
		var few [releaseTurns]L // a release allocates nothing
		n := copy(few[:], l.freed[i])
		l.freed[i] = l.freed[i][:0]
		l.sections[i].mu.Unlock()
		l.giveBackAll(few[:n])
		return
	}
	many := l.freed[i]
	l.freed[i] = nil
	l.sections[i].mu.Unlock()
	l.giveBackAll(many)
}

func (l *Lists[L]) giveBackAll(freed []L) {
	if len(freed) == 0 {
		return
	}
	l.group.stops.at(stepListFreed)
	for i := range freed {
		l.giveBack(freed[i])
	}
}

func (l *Lists[L]) spare(i uint32) (slots int, octets int64) {
	var one L
	left := l.slabs[i].left
	return left, int64(left) * int64(unsafe.Sizeof(one)) //nolint:gosec // a size
}
