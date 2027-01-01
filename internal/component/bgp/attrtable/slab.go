// Design: docs/architecture/pool-architecture.md -- Design decisions: a freed position takes the next value, and nothing is moved
// Overview: section.go -- a section of a table, whose positions these are

package attrtable

import (
	"math/bits"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/memguard"
)

// slabSlotsMax is the most positions one chunk has.
const slabSlotsMax = 1024

// positionsReused is false in a debug build. There a freed position stays
// scrambled, so a reference that is used after its release meets the scramble
// and never another value. The price is that the table only grows.
const positionsReused = !memguard.Enabled

// slab gives out the positions of one kind of item in one section. They come in
// chunks of 1<<shift, which never move. A chunk whose last item is freed is
// given back, and its number goes to the next new chunk.
//
// The lock of the section guards everything but list, which readers load with
// no lock. NOT safe for concurrent use otherwise.
type slab[C any] struct {
	// list holds the chunks by number, nil for a number given back. It is
	// replaced whole when it changes, so a reader that loaded one can keep
	// looking into it. A new chunk is in the list before anybody can hold a
	// reference into it.
	list  atomic.Pointer[[]*C]
	heads []slabHead // by chunk number
	open  []uint32   // the numbers of the chunks with a free position
	left  int        // free positions in all chunks
	shift uint8
	limit uint32 // how many positions a reference can name
}

// slabHead is what the writers know of one chunk.
type slabHead struct {
	free   [slabSlotsMax / 64]uint64 // one bit for each free position
	left   int32
	used   int32 // positions that hold an item
	openAt int32 // its place in open, -1 when it has no free position
}

// chunk returns the chunk that holds position at, nil when no chunk has it.
// Safe for concurrent use.
func (s *slab[C]) chunk(at uint32) *C {
	list := s.list.Load()
	if list == nil {
		return nil
	}
	number := at >> s.shift
	if int(number) >= len(*list) {
		return nil
	}
	return (*list)[number]
}

// slot is the place of position at in its chunk.
func (s *slab[C]) slot(at uint32) int { return int(at & (1<<s.shift - 1)) }

// take gives out a position, and answers false when the slab is full. makeChunk
// makes a new chunk.
func (s *slab[C]) take(makeChunk func() *C) (uint32, bool) {
	if len(s.open) == 0 {
		if !s.grow(makeChunk) {
			return 0, false
		}
	}
	number := s.open[len(s.open)-1]
	head := &s.heads[number]
	word := 0
	for head.free[word] == 0 {
		word++
	}
	bit := bits.TrailingZeros64(head.free[word])
	head.free[word] &^= 1 << bit
	head.left--
	head.used++
	s.left--
	if head.left == 0 {
		s.close(number)
	}
	return number<<s.shift | uint32(word<<6|bit), true //nolint:gosec // below slabSlotsMax
}

// grow adds one chunk, under the lowest number that is free. It answers false
// when a reference can name no position in it.
func (s *slab[C]) grow(makeChunk func() *C) bool {
	var held []*C
	if list := s.list.Load(); list != nil {
		held = *list
	}
	number := len(held)
	for i, chunk := range held {
		if chunk == nil {
			number = i
			break
		}
	}
	first := uint64(number) << s.shift //nolint:gosec // a count
	if first >= uint64(s.limit) {
		return false
	}
	left := int(min(uint64(1)<<s.shift, uint64(s.limit)-first)) //nolint:gosec // at most slabSlotsMax
	grown := make([]*C, max(len(held), number+1))
	copy(grown, held)
	grown[number] = makeChunk()
	if number == len(s.heads) {
		s.heads = append(s.heads, slabHead{})
	}
	head := &s.heads[number]
	*head = slabHead{left: int32(left), openAt: int32(len(s.open))} //nolint:gosec // both below the chunk count or slabSlotsMax
	for i := range left {
		head.free[i>>6] |= 1 << (i & 63)
	}
	s.open = append(s.open, uint32(number)) //nolint:gosec // first is below limit
	s.left += left
	s.list.Store(&grown)
	return true
}

// close takes a chunk out of the ones with a free position.
func (s *slab[C]) close(number uint32) {
	at := s.heads[number].openAt
	last := s.open[len(s.open)-1]
	s.open[at] = last
	s.heads[last].openAt = at
	s.open = s.open[:len(s.open)-1]
	s.heads[number].openAt = -1
}

// free takes position at back. In a debug build nothing gets it again.
func (s *slab[C]) free(at uint32) {
	number, slot := at>>s.shift, s.slot(at)
	head := &s.heads[number]
	head.used--
	if !positionsReused {
		return
	}
	head.free[slot>>6] |= 1 << (slot & 63)
	head.left++
	s.left++
	if head.openAt < 0 {
		head.openAt = int32(len(s.open)) //nolint:gosec // at most one for each chunk
		s.open = append(s.open, number)
	}
	if head.used == 0 {
		s.drop(number)
	}
}

// drop gives a chunk with no item back.
func (s *slab[C]) drop(number uint32) {
	s.close(number)
	s.left -= int(s.heads[number].left)
	held := *s.list.Load()
	shrunk := make([]*C, len(held))
	copy(shrunk, held)
	shrunk[number] = nil
	for len(shrunk) > 0 && shrunk[len(shrunk)-1] == nil {
		shrunk = shrunk[:len(shrunk)-1]
	}
	s.heads = s.heads[:len(shrunk)]
	if len(shrunk) == 0 {
		s.heads, s.open = nil, nil
	}
	s.list.Store(&shrunk)
}
