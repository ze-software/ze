// Design: docs/architecture/pool-architecture.md -- Design decisions: a table finds a value by its hash
// Related: index_fortest.go -- what a test sees of an index
// Related: section.go -- a section of a table, which has an index of its own

package attrtable

const (
	// IndexSlotsMin is the slot count a segment starts at.
	IndexSlotsMin = 8
	// indexSlotsDouble is the slot count up to which a segment doubles. Above
	// it a segment grows by a quarter, so a full one wastes little.
	indexSlotsDouble = 256
	// indexEntriesMax is the entry count at which a segment splits. It bounds
	// what one insert can rehash, whatever the size of the table.
	indexEntriesMax = 1024
	// indexDepthMax bounds the directory at 2^20 segments. The hash bits that
	// choose a segment stay clear of the ones that place an entry inside it.
	indexDepthMax = 20
)

// Index finds a record by the hash of its key. It holds no key: a slot is the
// 4-octet reference of a record and one octet of its hash, and the caller
// compares the record itself. 0 marks an empty slot, so no reference is 0.
//
// It is a directory of small open-addressed segments rather than one table. One
// table would rehash every record inside the insert that fills it, with the
// store locked.
//
// The zero value is an empty index. NOT safe for concurrent mutation; Find MAY
// run beside other finds.
type Index[R ~uint32] struct {
	directory []*indexSegment[R] // 2^depth entries, nil while the index is empty
	depth     uint
	entries   int
	// rehashed counts the entries moved by growth, shrinking and splits: what
	// operations cost beyond the records they named.
	rehashed uint64
}

// indexSegment holds the entries whose hash begins with one bit prefix, with
// linear probing. refs holds 0 for an empty slot, and at least a fifth of the
// slots are empty, so every probe ends.
type indexSegment[R ~uint32] struct {
	refs    []R
	tags    []uint8
	entries int
	depth   uint // how many leading hash bits its entries share
}

// Len is how many records the index holds.
func (x *Index[R]) Len() int { return x.entries }

// segmentOf returns the segment that holds h, nil when the index is empty.
func (x *Index[R]) segmentOf(h uint64) *indexSegment[R] {
	if x.directory == nil {
		return nil
	}
	return x.directory[h>>(64-x.depth)]
}

// Find returns the record whose hash is h and that same accepts.
func (x *Index[R]) Find(h uint64, same func(R) bool) (R, bool) {
	segment := x.segmentOf(h)
	if segment == nil {
		return 0, false
	}
	if len(segment.refs) == 0 {
		return 0, false
	}
	tag := uint8(h)
	for i := segment.home(h); segment.refs[i] != 0; i = segment.next(i) {
		if segment.tags[i] != tag {
			continue
		}
		if same(segment.refs[i]) {
			return segment.refs[i], true
		}
	}
	return 0, false
}

// Insert adds ref under h. The caller MUST have checked with Find that no entry
// holds the same key. hashOf answers the hash of a record already inserted.
func (x *Index[R]) Insert(h uint64, ref R, hashOf func(R) uint64) {
	if x.directory == nil {
		x.directory = []*indexSegment[R]{{}}
	}
	segment := x.segmentOf(h)
	// Each turn adds one to the depth of the segment h falls in, up to
	// indexDepthMax. Past that depth a segment grows instead.
	for segment.entries >= indexEntriesMax && segment.depth < indexDepthMax {
		x.split(h, segment, hashOf)
		segment = x.segmentOf(h)
	}
	x.rehashed += uint64(segment.add(h, ref, hashOf))
	x.entries++
}

// split replaces segment, which holds h, by two that share one more hash bit.
func (x *Index[R]) split(h uint64, segment *indexSegment[R], hashOf func(R) uint64) {
	if segment.depth == x.depth {
		doubled := make([]*indexSegment[R], 2*len(x.directory))
		for i, held := range x.directory {
			doubled[2*i], doubled[2*i+1] = held, held
		}
		x.directory = doubled
		x.depth++
	}
	// Two thirds full when the entries divide evenly.
	const slots = indexEntriesMax * 3 / 4
	var halves [2]*indexSegment[R]
	for i := range halves {
		halves[i] = &indexSegment[R]{
			refs:  make([]R, slots),
			tags:  make([]uint8, slots),
			depth: segment.depth + 1,
		}
	}
	for _, ref := range segment.refs {
		if ref == 0 {
			continue
		}
		moved := hashOf(ref)
		half := moved >> (63 - segment.depth) & 1
		x.rehashed += uint64(1 + halves[half].add(moved, ref, hashOf))
	}
	// The directory entries of the old segment are one run, and its first half
	// has the new bit clear.
	span := 1 << (x.depth - segment.depth)
	first := int(h>>(64-segment.depth)) * span //nolint:gosec // at most indexDepthMax bits
	for i := range span {
		x.directory[first+i] = halves[i*2/span]
	}
}

// Replace makes the entry under h that holds old hold ref instead. Both name
// records of one key.
func (x *Index[R]) Replace(h uint64, old, ref R) {
	segment := x.segmentOf(h)
	segment.refs[segment.slotOf(h, old)] = ref
}

// Remove drops the entry under h that holds ref. hashOf MUST still answer for
// every other record.
func (x *Index[R]) Remove(h uint64, ref R, hashOf func(R) uint64) {
	segment := x.segmentOf(h)
	x.rehashed += uint64(segment.remove(segment.slotOf(h, ref), hashOf))
	x.entries--
	if x.entries == 0 {
		x.directory, x.depth = nil, 0
	}
}

// indexHome is the slot probing starts at for h in a segment of that many
// slots. It reads hash bits 8 to 39: the tag is the low 8, and the directory
// reads the top 20 at most. Bits 40 to 43 are free for the caller.
func indexHome(h uint64, slots int) int {
	return int(uint64(uint32(h>>8)) * uint64(slots) >> 32) //nolint:gosec // the product shifted is below slots
}

// home is the slot probing starts at for h.
func (s *indexSegment[R]) home(h uint64) int { return indexHome(h, len(s.refs)) }

// next is the slot after i, around the end.
func (s *indexSegment[R]) next(i int) int {
	if i+1 == len(s.refs) {
		return 0
	}
	return i + 1
}

// slotOf is the slot that holds ref under h. Every stored record has an entry,
// so an empty slot on the way means that the index and its store disagree.
func (s *indexSegment[R]) slotOf(h uint64, ref R) int {
	i := s.home(h)
	for s.refs[i] != ref {
		if s.refs[i] == 0 {
			panic("BUG: attrtable: a stored record has no index entry")
		}
		i = s.next(i)
	}
	return i
}

// add inserts ref and returns how many entries it rehashed to make room.
func (s *indexSegment[R]) add(h uint64, ref R, hashOf func(R) uint64) int {
	rehashed := 0
	if (s.entries+1)*5 > len(s.refs)*4 {
		slots := len(s.refs) * 2
		if len(s.refs) >= indexSlotsDouble {
			slots = len(s.refs) * 5 / 4
		}
		rehashed = s.resize(max(slots, IndexSlotsMin), hashOf)
	}
	s.place(h, ref)
	s.entries++
	return rehashed
}

// place puts ref in the first empty slot for h. An empty slot MUST exist.
func (s *indexSegment[R]) place(h uint64, ref R) {
	i := s.home(h)
	for s.refs[i] != 0 {
		i = s.next(i)
	}
	s.refs[i], s.tags[i] = ref, uint8(h)
}

// resize rehashes the segment into slots slots and returns how many entries
// that moved. slots MUST exceed the entry count.
func (s *indexSegment[R]) resize(slots int, hashOf func(R) uint64) int {
	held := s.refs
	s.refs, s.tags = make([]R, slots), make([]uint8, slots)
	for _, ref := range held {
		if ref != 0 {
			s.place(hashOf(ref), ref)
		}
	}
	return s.entries
}

// remove empties slot and closes the gap by moving back the entries probing
// would no longer reach, so no slot ever needs a deletion mark. It returns how
// many entries it rehashed to shrink.
func (s *indexSegment[R]) remove(slot int, hashOf func(R) uint64) int {
	gap := slot
	for i := s.next(slot); s.refs[i] != 0; i = s.next(i) {
		if s.reaches(s.home(hashOf(s.refs[i])), gap, i) {
			continue
		}
		s.refs[gap], s.tags[gap] = s.refs[i], s.tags[i]
		gap = i
	}
	s.refs[gap] = 0
	s.entries--
	if len(s.refs) <= 8*IndexSlotsMin {
		return 0
	}
	if s.entries*5 >= len(s.refs)*2 {
		return 0
	}
	return s.resize(max(s.entries*3/2, IndexSlotsMin), hashOf)
}

// reaches reports whether probing from home arrives at slot without crossing
// gap: home lies after gap and at or before slot, around the end.
func (s *indexSegment[R]) reaches(home, gap, slot int) bool {
	if gap < slot {
		return gap < home && home <= slot
	}
	return gap < home || home <= slot
}
