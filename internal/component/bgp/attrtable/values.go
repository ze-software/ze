// Design: docs/architecture/pool-architecture.md -- Design decisions: a table holds each value once, with the number of its references
// Design: docs/architecture/memory/lifetime-contracts.md -- how long a slice into a cell is good
// Related: section.go -- the sections and the delayed free
// Related: paths.go -- the AS paths that are kept as one value
// Related: lists.go -- the lists that hold references to these values

package attrtable

import (
	"bytes"
	"hash/maphash"
	"math/bits"

	"github.com/ze-software/ze/internal/core/memguard"
)

// ValueOctetsMax is the longest value a table takes. It is more than any UPDATE
// can hold, so that no peer can make a table refuse one. The longest value is the
// attributes that bgp-rib keeps as one: with four octets of header for each of
// them, where the shortest attribute on the wire has three in all, a section of
// 65,535 octets grows by a third at most.
const ValueOctetsMax = 65535 + 65535/3

// cellOctets is the size of a cell in each size class. A value goes into the
// smallest one that fits it. A value that fits none is in class cellWhole, with
// an allocation of its own.
var cellOctets = [...]int{8, 16, 24, 32, 48, 64, 96, 128, 192, 256, 512, 1024, 2048, 4096}

const (
	cellWhole   = len(cellOctets)
	cellClasses = cellWhole + 1
	// cellChunkOctets is about what one chunk of cells takes. Each section has
	// one chunk that is not full for each class in use, so a small table pays
	// for it.
	cellChunkOctets = 8 << 10
	cellSlotsMin    = 4
	cellWholeSlots  = 64
	// valuePositionBits is the width of a position in a reference to a value.
	// An AS path in a cell has one bit less.
	valuePositionBits = 23
	sectionMask       = sectionCount - 1
)

// cellClassOf is the size class of a value.
func cellClassOf(octets int) int {
	for class, size := range cellOctets {
		if octets <= size {
			return class
		}
	}
	return cellWhole
}

// cellChunk is a run of cells of one class. Once stored, octets and sizes of a
// cell are not written again until no reader can see it.
type cellChunk struct {
	octets []byte
	whole  [][]byte // class cellWhole, where octets is nil
	sizes  []uint16 // not used in class cellWhole, where a value has its own length
	counts []uint32
}

// value is the octets in a cell of width octets.
func (c *cellChunk) value(slot, width int) []byte {
	if c.whole != nil {
		return c.whole[slot]
	}
	end := slot*width + int(c.sizes[slot])
	return c.octets[slot*width : end : end]
}

// cells holds octets, each value once. A cell is named by its section and by a
// number with the class above positionBits.
type cells struct {
	core
	seed         maphash.Seed
	positionBits uint8
	classes      [sectionCount][cellClasses]slab[cellChunk]
}

func (v *cells) init(g *Group, d *defects, positionBits uint8) {
	v.seed, v.positionBits = maphash.MakeSeed(), positionBits
	for i := range v.classes {
		for class := range v.classes[i] {
			s := &v.classes[i][class]
			slots := cellWholeSlots
			if class != cellWhole {
				slots = min(max(cellChunkOctets/cellOctets[class], cellSlotsMin), slabSlotsMax)
			}
			s.shift = uint8(bits.Len(uint(slots)) - 1) //nolint:gosec // at most 10
			s.limit = 1 << positionBits
		}
	}
	v.core.init(g, d, v)
}

// split is the class and the position in cell.
func (v *cells) split(cell uint32) (class int, at uint32) {
	return int(cell >> v.positionBits), cell & (1<<v.positionBits - 1)
}

// find returns the chunk and the slot of cell, and a nil chunk when no chunk
// has it. Safe for concurrent use.
func (v *cells) find(i, cell uint32) (chunk *cellChunk, slot, width int) {
	class, at := v.split(cell)
	if class >= cellClasses {
		return nil, 0, 0
	}
	if class < cellWhole {
		width = cellOctets[class]
	}
	s := &v.classes[i][class]
	return s.chunk(at), s.slot(at), width
}

// octets reads a cell that is stored. Safe for concurrent use.
func (v *cells) octets(i, cell uint32) []byte {
	chunk, slot, width := v.find(i, cell)
	return chunk.value(slot, width)
}

// read is octets for a reference that a caller brought.
func (v *cells) read(i, cell uint32) ([]byte, error) {
	chunk, slot, width := v.find(i, cell)
	if chunk == nil {
		return nil, ErrNotHeld
	}
	value := chunk.value(slot, width)
	if value == nil {
		return nil, ErrNotHeld // a freed value of class cellWhole
	}
	return value, nil
}

func (v *cells) item(i, cell uint32) item {
	chunk, slot, width := v.find(i, cell)
	if chunk == nil {
		return item{}
	}
	if chunk.whole != nil {
		width = len(chunk.whole[slot])
	}
	return item{count: &chunk.counts[slot], octets: width}
}

// intern stores value, or finds it, and takes one reference.
func (v *cells) intern(value []byte) (i, cell uint32, err error) {
	if len(value) > ValueOctetsMax {
		return 0, 0, ErrTooLong
	}
	h := maphash.Bytes(v.seed, value)
	i = sectionOf(h)
	s := &v.sections[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	ref, known := s.index.Find(h, func(ref uint32) bool { return bytes.Equal(v.octets(i, ref-1), value) })
	if known {
		if err := v.hold(s, v.item(i, ref-1)); err != nil {
			return 0, 0, err
		}
		s.stored++
		s.hits++
		return i, ref - 1, nil
	}
	class := cellClassOf(len(value))
	store := &v.classes[i][class]
	at, room := store.take(func() *cellChunk { return newCellChunk(class, 1<<store.shift) })
	if !room {
		return 0, 0, v.full
	}
	chunk, slot := store.chunk(at), store.slot(at)
	if class == cellWhole {
		chunk.whole[slot] = bytes.Clone(value)
	} else {
		copy(chunk.octets[slot*cellOctets[class]:], value)
		chunk.sizes[slot] = uint16(len(value)) //nolint:gosec // at most the size of a cell
	}
	cell = uint32(class)<<v.positionBits | at          //nolint:gosec // below cellClasses
	if err := v.hold(s, v.item(i, cell)); err != nil { // a new cell has no reference
		panic("BUG: attrtable: a new cell refused its first reference")
	}
	s.index.Insert(h, cell+1, func(ref uint32) uint64 { return v.hash(i, ref-1) })
	s.stored++
	return i, cell, nil
}

func newCellChunk(class, slots int) *cellChunk {
	chunk := &cellChunk{sizes: make([]uint16, slots), counts: make([]uint32, slots)}
	if class == cellWhole {
		chunk.whole = make([][]byte, slots)
	} else {
		chunk.octets = make([]byte, slots*cellOctets[class])
	}
	return chunk
}

func (v *cells) hash(i, cell uint32) uint64 { return maphash.Bytes(v.seed, v.octets(i, cell)) }

func (v *cells) retire(i, cell uint32) {
	v.sections[i].index.Remove(v.hash(i, cell), cell+1, func(ref uint32) uint64 { return v.hash(i, ref-1) })
	chunk, slot, width := v.find(i, cell)
	if memguard.Enabled {
		if chunk.whole != nil {
			memguard.Poison(chunk.whole[slot])
		} else {
			memguard.Poison(chunk.octets[slot*width : (slot+1)*width])
		}
	} else if chunk.whole != nil {
		chunk.whole[slot] = nil
	}
	class, at := v.split(cell)
	v.classes[i][class].free(at)
}

func (v *cells) unlock(i uint32) { v.sections[i].mu.Unlock() }

func (v *cells) spare(i uint32) (slots int, octets int64) {
	for class := range v.classes[i] {
		left := v.classes[i][class].left
		slots += left
		if class < cellWhole {
			octets += int64(left) * int64(cellOctets[class])
		}
	}
	return slots, octets
}

// keep adds one reference to a cell.
func (v *cells) keep(i, cell uint32) error {
	v.sections[i].mu.Lock()
	return v.retain(i, v.item(i, cell))
}

// giveBack gives one reference to a cell back.
func (v *cells) giveBack(i, cell uint32) error {
	v.sections[i].mu.Lock()
	return v.release(i, cell, v.item(i, cell))
}

// ValueRef names one value of a Values table of the same K. The zero value
// names none, which is not the same as naming a value of no octets. It can be
// compared: as long as a value is held, every store of it gives the same one.
//
//	31      30   27 26   23 22                  0
//	| names | section | class |      position     |
type ValueRef[K any] struct{ bits uint32 }

const valueNamed = 1 << 31

func newValueRef[K any](i, cell uint32) ValueRef[K] {
	return ValueRef[K]{bits: valueNamed | i<<(valuePositionBits+4) | cell}
}

// IsNone reports whether the reference names no value.
func (r ValueRef[K]) IsNone() bool { return r.bits == 0 }

func (r ValueRef[K]) split() (i, cell uint32) {
	return r.bits >> (valuePositionBits + 4) & sectionMask, r.bits & (1<<(valuePositionBits+4) - 1)
}

// Values is a table of octets. K is a type that only names the table, so that
// the compiler refuses a reference given to another one. Safe for concurrent
// use.
type Values[K any] struct{ cells cells }

// NewValues makes a table in g. Operators read name in show metrics pool.
func NewValues[K any](g *Group, name string) *Values[K] {
	v := new(Values[K])
	v.cells.init(g, &defects{name: name}, valuePositionBits)
	g.addTable(v)
	return v
}

// Name is the name the table was made with.
func (v *Values[K]) Name() string { return v.cells.defects.name }

// Figures counts what the table holds.
func (v *Values[K]) Figures() Figures {
	var f Figures
	v.cells.addTo(&f)
	return f
}

// Store copies value into the table, or finds it there, and answers with one
// reference to it. The caller MUST give that back with Release. It answers
// ErrTooLong or ErrFull for a value it does not take.
func (v *Values[K]) Store(value []byte) (ValueRef[K], error) {
	i, cell, err := v.cells.intern(value)
	if err != nil {
		return ValueRef[K]{}, err
	}
	return newValueRef[K](i, cell), nil
}

// Value answers with the stored octets, in place. They are good while the
// caller's Mark lasts, while it holds a reference, or while it has the lock that
// keeps the route in its store. They MUST NOT be written.
func (v *Values[K]) Value(ref ValueRef[K]) ([]byte, error) {
	if ref.IsNone() {
		return nil, ErrNotHeld
	}
	return v.cells.read(ref.split())
}

// Retain takes one more reference to a value, without reading it.
func (v *Values[K]) Retain(ref ValueRef[K]) error {
	if ref.IsNone() {
		v.cells.reportWrong(wrongNone)
		return ErrNotHeld
	}
	return v.cells.keep(ref.split())
}

// Release gives one reference back. A caller takes its route out of its store
// first. ErrNotHeld says that nothing references the value, and that nothing
// changed.
func (v *Values[K]) Release(ref ValueRef[K]) error {
	if ref.IsNone() {
		v.cells.reportWrong(wrongNone)
		return ErrNotHeld
	}
	return v.cells.giveBack(ref.split())
}

// GiveBack is Release for a reference that a list held or was to hold. It frees
// nothing itself and leaves a long queue to the worker. The function that NewLists
// was given calls it, and so does the package rib/storage for a list that it could
// not store or that it changes. A reference that names none, which a list has for
// an attribute its routes lack, has nothing to give back. A wrong one changes
// nothing, and is in the log as it is for Release.
func (v *Values[K]) GiveBack(ref ValueRef[K]) {
	if ref.IsNone() {
		return
	}
	i, cell := ref.split()
	v.cells.sections[i].mu.Lock()
	v.cells.releaseInTurn(i, cell, v.cells.item(i, cell))
}
