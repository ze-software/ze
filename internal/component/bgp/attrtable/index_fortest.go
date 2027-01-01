// Design: docs/architecture/pool-architecture.md -- Design decisions: a table finds a value by its hash
// Related: index.go -- the index these look into

package attrtable

// SegmentForTest shows a test one segment of an index: what each slot holds,
// with 0 for an empty one, and its hash octet.
type SegmentForTest[R ~uint32] struct {
	Refs []R
	Tags []uint8
}

// HomeForTest is the slot probing starts at for h.
func (s SegmentForTest[R]) HomeForTest(h uint64) int { return indexHome(h, len(s.Refs)) }

// SegmentsForTest lists each segment of the index once.
func (x *Index[R]) SegmentsForTest() []SegmentForTest[R] {
	segments := make([]SegmentForTest[R], 0, len(x.directory))
	var last *indexSegment[R]
	// The directory entries of one segment are one run.
	for _, segment := range x.directory {
		if segment == last {
			continue
		}
		last = segment
		segments = append(segments, SegmentForTest[R]{Refs: segment.refs, Tags: segment.tags})
	}
	return segments
}

// DepthForTest is how many leading hash bits choose a segment.
func (x *Index[R]) DepthForTest() uint { return x.depth }

// RehashedForTest counts the entries that growth, shrinking and splits moved.
func (x *Index[R]) RehashedForTest() uint64 { return x.rehashed }
