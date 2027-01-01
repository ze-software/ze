// Related: delayed_test.go -- the delayed free, driven from one goroutine
// Related: step_test.go -- the delayed free, stopped at its steps

package attrtable

import (
	"bytes"
	"encoding/binary"
	"hash/maphash"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// The tables of these tests: a list holds a value of each of the first two.
type (
	nextHopTable     struct{}
	communitiesTable struct{}
)

type testList struct {
	MED         uint32
	NextHop     ValueRef[nextHopTable]
	Communities ValueRef[communitiesTable]
}

type testTables struct {
	group       *Group
	nextHops    *Values[nextHopTable]
	communities *Values[communitiesTable]
	lists       *Lists[testList]
	paths       *Paths
}

// judgedLength marks facts that come from the caller's rule.
const judgedLength = 1000

func newTestTables() *testTables {
	g := NewGroup()
	tt := &testTables{
		group:       g,
		nextHops:    NewValues[nextHopTable](g, "next-hop"),
		communities: NewValues[communitiesTable](g, "communities"),
	}
	tt.lists = NewLists(g, "attribute-list", func(l testList) {
		tt.nextHops.GiveBack(l.NextHop)
		tt.communities.GiveBack(l.Communities)
	})
	tt.paths = NewPaths(g, "as-path", func(path []byte) PathFacts {
		return PathFacts{Length: judgedLength + len(path)}
	})
	return tt
}

// list stores a list with the values it names, as the ingest of a route does.
func (tt *testTables) list(t *testing.T, med uint32, nextHop, communities string) ListRef[testList] {
	t.Helper()
	hop, err := tt.nextHops.Store([]byte(nextHop))
	require.NoError(t, err)
	held, err := tt.communities.Store([]byte(communities))
	require.NoError(t, err)
	ref, err := tt.lists.Store(testList{MED: med, NextHop: hop, Communities: held})
	require.NoError(t, err)
	return ref
}

// requireList reads a list and both its values.
func (tt *testTables) requireList(t *testing.T, ref ListRef[testList], med uint32, nextHop, communities string) {
	t.Helper()
	list, err := tt.lists.List(ref)
	require.NoError(t, err)
	require.Equal(t, med, list.MED)
	hop, err := tt.nextHops.Value(list.NextHop)
	require.NoError(t, err)
	require.Equal(t, nextHop, string(hop))
	held, err := tt.communities.Value(list.Communities)
	require.NoError(t, err)
	require.Equal(t, communities, string(held))
}

// sequence is an AS_PATH value of one AS_SEQUENCE.
func sequence(ases ...uint32) []byte { return segment(segmentSequence, ases...) }

func segment(kind uint8, ases ...uint32) []byte {
	path := []byte{kind, uint8(len(ases))}
	for _, as := range ases {
		path = binary.BigEndian.AppendUint32(path, as)
	}
	return path
}

// countingPath is a path of count AS numbers from first on.
func countingPath(first uint32, count int) []byte {
	ases := make([]uint32, count)
	for i := range ases {
		ases[i] = first + uint32(i)
	}
	return sequence(ases...)
}

// storePath stores a path that the table has room for.
func (tt *testTables) storePath(t *testing.T, path []byte) PathRef {
	t.Helper()
	ref, err := tt.paths.Store(path)
	require.NoError(t, err)
	return ref
}

func (tt *testTables) requirePath(t *testing.T, ref PathRef, want []byte) {
	t.Helper()
	got, err := tt.paths.Append(nil, ref)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

// settleQueues does what the worker does until it would sleep.
func settleQueues(g *Group) {
	for {
		taken, _, long := g.round(queueRest)
		if !long {
			return
		}
		if !g.advance() && taken == 0 {
			return
		}
	}
}

func requireQueuesAtRest(t *testing.T, g *Group) {
	t.Helper()
	for _, c := range g.cores {
		for i := range c.sections {
			require.LessOrEqual(t, c.sections[i].queue.length, queueRest, "%s, section %d", c.defects.name, i)
		}
	}
}

// requireNothingLeft empties the queues, and looks for anything that is left.
func requireNothingLeft(t *testing.T, g *Group) {
	t.Helper()
	require.Zero(t, g.DrainForTest(), "a released item is still held by a reader")
	for _, c := range g.cores {
		for i := range c.sections {
			require.Zero(t, c.sections[i].index.Len(), "%s, section %d", c.defects.name, i)
			require.Zero(t, c.sections[i].queue.length)
		}
	}
	for _, table := range g.Tables() {
		f := table.Figures()
		require.Zero(t, f.Live, table.Name())
		require.Zero(t, f.Waiting, table.Name())
		require.Zero(t, f.LiveOctets, table.Name())
		require.Zero(t, f.WaitingOctets, table.Name())
		if positionsReused {
			require.Zero(t, f.Free, "%s keeps a chunk", table.Name())
			require.Zero(t, f.FreeOctets, table.Name())
		}
	}
}

// octetTable is what the churn test needs of a table of octets.
type octetTable[R comparable] struct {
	store   func([]byte) (R, error)
	read    func(R) ([]byte, error)
	retain  func(R) error
	release func(R) error
}

// churn stores and releases random values beside a Go map.
func churn[R comparable](t *testing.T, g *Group, table octetTable[R], next func() []byte, rng *rand.Rand, operations int) {
	t.Helper()
	type held struct {
		ref   R
		count int
	}
	model := make(map[string]*held)
	var keys []string // one for each reference
	check := func(key string) {
		got, err := table.read(model[key].ref)
		require.NoError(t, err)
		require.True(t, bytes.Equal([]byte(key), got), "a value of %d octets reads as one of %d", len(key), len(got))
	}
	drop := func(at int) {
		key := keys[at]
		keys[at] = keys[len(keys)-1]
		keys = keys[:len(keys)-1]
		require.NoError(t, table.release(model[key].ref))
		model[key].count--
		if model[key].count == 0 {
			delete(model, key)
		}
	}
	for n := range operations {
		if len(keys) > 400 || (len(keys) > 0 && rng.IntN(5) < 2) {
			at := rng.IntN(len(keys))
			check(keys[at])
			drop(at)
			continue
		}
		value := next()
		key := string(value)
		ref, err := table.store(value)
		require.NoError(t, err)
		clear(value) // the table has a copy
		if known, stored := model[key]; stored {
			require.Equal(t, known.ref, ref, "a held value got a second reference")
			known.count++
		} else {
			model[key] = &held{ref: ref, count: 1}
		}
		keys = append(keys, key)
		if rng.IntN(8) == 0 {
			require.NoError(t, table.retain(ref))
			model[key].count++
			keys = append(keys, key)
		}
		if n%997 == 0 {
			for key := range model {
				check(key)
			}
		}
	}
	for key := range model {
		check(key)
	}
	for len(keys) > 0 {
		drop(len(keys) - 1)
	}
	settleQueues(g)
	requireQueuesAtRest(t, g)
	requireNothingLeft(t, g)
}

// TestAttributeTableRandomizedEquivalence stores and releases random values,
// paths and lists beside a Go map.
//
// VALIDATES: AC-8: each held reference reads the octets that were stored, a
// held value has one reference, and nothing is left at the end.
// PREVENTS: a value read from another one's position, a count that drifts, and
// memory that stays after the last release.
func TestAttributeTableRandomizedEquivalence(t *testing.T) {
	const seed = 20270101
	operations := 30000
	if testing.Short() {
		operations = 5000
	}
	t.Run("values", func(t *testing.T) {
		tt := newTestTables()
		rng := rand.New(rand.NewPCG(seed, 1))
		edges := []int{0, 1, 8, 9, 48, 49, 4096, 4097, ValueOctetsMax}
		churn(t, tt.group, octetTable[ValueRef[nextHopTable]]{
			store: tt.nextHops.Store, read: tt.nextHops.Value, retain: tt.nextHops.Retain, release: tt.nextHops.Release,
		}, func() []byte {
			length := rng.IntN(64)
			if rng.IntN(20) == 0 {
				length = edges[rng.IntN(len(edges))]
			}
			// Few distinct contents, so that values are shared.
			return bytes.Repeat([]byte{uint8(rng.IntN(12))}, length)
		}, rng, operations)
	})
	t.Run("paths", func(t *testing.T) {
		tt := newTestTables()
		rng := rand.New(rand.NewPCG(seed, 2))
		churn(t, tt.group, octetTable[PathRef]{
			store: tt.paths.Store, retain: tt.paths.Retain, release: tt.paths.Release,
			read: func(ref PathRef) ([]byte, error) { return tt.paths.Append(nil, ref) },
		}, func() []byte { return randomPath(rng) }, rng, operations)
	})
	t.Run("lists", func(t *testing.T) { churnLists(t, rand.New(rand.NewPCG(seed, 3)), operations) })
}

// randomPath makes paths that share their beginning, and some of each form that
// is no single AS_SEQUENCE.
func randomPath(rng *rand.Rand) []byte {
	ases := make([]uint32, 1+rng.IntN(7))
	if rng.IntN(50) == 0 {
		ases = make([]uint32, segmentASMax-rng.IntN(3))
	}
	for i := range ases {
		ases[i] = 1 + uint32(rng.IntN(3))
	}
	switch rng.IntN(12) {
	case 0:
		return []byte{}
	case 1:
		return segment(1, ases...)
	case 2:
		return append(sequence(ases...), segment(1, 7, 8)...)
	case 3:
		return segment(3, ases...)
	case 4:
		ases[rng.IntN(len(ases))] = 0
	}
	return sequence(ases...)
}

func churnLists(t *testing.T, rng *rand.Rand, operations int) {
	t.Helper()
	tt := newTestTables()
	type route struct {
		ref              ListRef[testList]
		med              uint32
		hop, communities string
	}
	refs := make(map[route]int) // by content, with its one reference
	var routes []route
	for range operations {
		if len(routes) > 300 || (len(routes) > 0 && rng.IntN(5) < 2) {
			at := rng.IntN(len(routes))
			gone := routes[at]
			routes[at] = routes[len(routes)-1]
			routes = routes[:len(routes)-1]
			tt.requireList(t, gone.ref, gone.med, gone.hop, gone.communities)
			require.NoError(t, tt.lists.Release(gone.ref))
			refs[gone]--
			if refs[gone] == 0 {
				delete(refs, gone)
			}
			continue
		}
		r := route{
			med: uint32(rng.IntN(4)),
			hop: string(rune('a' + rng.IntN(9))), communities: string(rune('A' + rng.IntN(9))),
		}
		r.ref = tt.list(t, r.med, r.hop, r.communities)
		for held := range refs {
			if held.med == r.med && held.hop == r.hop && held.communities == r.communities {
				require.Equal(t, held.ref, r.ref, "a held list got a second reference")
			}
		}
		refs[r]++
		routes = append(routes, r)
	}
	for _, r := range routes {
		tt.requireList(t, r.ref, r.med, r.hop, r.communities)
		require.NoError(t, tt.lists.Release(r.ref))
	}
	settleQueues(tt.group)
	requireQueuesAtRest(t, tt.group)
	requireNothingLeft(t, tt.group)
}

// TestASPathTreeSharesItsBeginning counts the nodes of paths that begin alike.
//
// VALIDATES: AC-8: a shared beginning is stored once, a release frees only what
// no other path uses, and all nodes of a path are in one section.
// PREVENTS: a parent freed while another path still ends on it or passes it.
func TestASPathTreeSharesItsBeginning(t *testing.T) {
	tt := newTestTables()
	toGoogle, toDNS := sequence(65001, 3356, 15169), sequence(65001, 3356, 13335)
	transit := sequence(65001, 3356)
	a, b, c := tt.storePath(t, toGoogle), tt.storePath(t, toGoogle), tt.storePath(t, toDNS)
	require.Equal(t, a, b)
	require.NotEqual(t, a, c)
	require.Equal(t, 3, tt.paths.Figures().Live)
	d := tt.storePath(t, transit)
	require.Equal(t, 3, tt.paths.Figures().Live, "a path that is the beginning of another adds no node")
	require.Equal(t, Figures{
		Live: 3, LiveOctets: 3 * nodeOctets,
		Free: nodeSlots - 3, FreeOctets: (nodeSlots - 3) * nodeOctets,
		Stored: 4, Hits: 2,
	}, tt.paths.Figures())

	require.NoError(t, tt.paths.Release(c))
	require.Zero(t, tt.group.DrainForTest())
	require.Equal(t, 2, tt.paths.Figures().Live)
	tt.requirePath(t, a, toGoogle)
	require.NoError(t, tt.paths.Release(a))
	require.NoError(t, tt.paths.Release(b))
	require.Zero(t, tt.group.DrainForTest())
	require.Equal(t, 1, tt.paths.Figures().Live)
	tt.requirePath(t, d, transit)
	require.NoError(t, tt.paths.Release(d))

	long := tt.storePath(t, countingPath(1, segmentASMax))
	require.Zero(t, tt.group.DrainForTest())
	used := 0
	for i := range tt.paths.nodes.sections {
		if live := tt.paths.nodes.sections[i].live; live != 0 {
			used++
			require.Equal(t, pathNodesMax, live)
		}
	}
	require.Equal(t, 1, used, "the nodes of one path are in several sections")
	require.NoError(t, tt.paths.Release(long))
	requireNothingLeft(t, tt.group)
}

// TestASPathThatIsNotOneSequence reads back each form of a path, and its facts.
//
// VALIDATES: AC-8: every form comes back octet for octet, behind what the
// caller's buffer already held, and only one AS_SEQUENCE is in the tree.
// PREVENTS: a set, a confederation segment or a second segment read back as a
// sequence, and a 256th AS number that wraps the count of a segment.
func TestASPathThatIsNotOneSequence(t *testing.T) {
	for name, test := range map[string]struct {
		path   []byte
		inTree bool
		facts  PathFacts
	}{
		"one AS":             {path: sequence(65001), inTree: true, facts: PathFacts{Length: 1, FirstAS: 65001}},
		"two ASes":           {path: sequence(65001, 2), inTree: true, facts: PathFacts{Length: 2, FirstAS: 65001}},
		"largest AS":         {path: sequence(1<<32-1, 1, 1<<32-1), inTree: true, facts: PathFacts{Length: 3, FirstAS: 1<<32 - 1}},
		"254 ASes":           {path: countingPath(9, 254), inTree: true, facts: PathFacts{Length: 254, FirstAS: 9}},
		"255 ASes":           {path: countingPath(9, 255), inTree: true, facts: PathFacts{Length: 255, FirstAS: 9}},
		"256 ASes":           {path: append(countingPath(9, 255), sequence(264)...)},
		"empty":              {path: []byte{}},
		"a sequence of none": {path: []byte{segmentSequence, 0}},
		"AS_SET":             {path: segment(1, 1, 2, 3)},
		"sequence and set":   {path: append(sequence(1, 2), segment(1, 3, 4)...)},
		"confederation":      {path: append(segment(3, 64512), sequence(1, 2)...)},
		"confederation set":  {path: segment(4, 64512, 64513)},
		"cut short":          {path: sequence(1, 2)[:8]},
		"octets behind":      {path: append(sequence(1, 2), 0)},
	} {
		t.Run(name, func(t *testing.T) {
			tt := newTestTables()
			ref := tt.storePath(t, test.path)
			require.Equal(t, ref, tt.storePath(t, test.path))
			require.False(t, ref.IsNone())
			require.Equal(t, test.inTree, !ref.inCell())

			room := append(make([]byte, 0, 4+PathOctets), "kept"...)
			got, err := tt.paths.Append(room, ref)
			require.NoError(t, err)
			require.Equal(t, append([]byte("kept"), test.path...), got)

			if !test.inTree {
				test.facts = PathFacts{Length: judgedLength + len(test.path)}
			}
			facts, err := tt.paths.Facts(ref)
			require.NoError(t, err)
			require.Equal(t, test.facts, facts)

			require.NoError(t, tt.paths.Release(ref))
			require.NoError(t, tt.paths.Release(ref))
			requireNothingLeft(t, tt.group)
		})
	}
}

// TestAppendWritesThePathAlone appends paths to the front of a larger buffer, and
// then references that name no path.
//
// VALIDATES: AC-8: a path that just fits stays in the buffer and allocates
// nothing, and no octet outside the path changes, also for a refused reference.
// PREVENTS: a path that moves to a new array while it fits, so that a caller who
// uses the length alone sends old octets, and the caller's octets behind the
// path overwritten.
func TestAppendWritesThePathAlone(t *testing.T) {
	const front = 4
	tt := newTestTables()
	// Room for the longest path, and as much again behind it.
	untouched := bytes.Repeat([]byte{0xA5}, front+2*PathOctets)
	for name, path := range map[string][]byte{
		"one AS": sequence(65001), "two ASes": sequence(65001, 2), "three ASes": sequence(65001, 2, 3),
		"255 ASes": countingPath(9, segmentASMax), "AS_SET": segment(1, 1, 2, 3),
	} {
		t.Run(name, func(t *testing.T) {
			ref, end := tt.storePath(t, path), front+len(path)
			for room, limit := range map[string]int{"just enough room": end, "more room": len(untouched)} {
				buf := bytes.Clone(untouched)
				got, err := tt.paths.Append(buf[:front:limit], ref)
				require.NoError(t, err, room)
				require.Same(t, &buf[0], &got[0], "%s: the path is in another array", room)
				require.Equal(t, path, got[front:], room)
				require.Equal(t, untouched[:front], buf[:front], room)
				require.Equal(t, untouched[end:], buf[end:], "%s: octets behind the path changed", room)
				require.Zero(t, testing.AllocsPerRun(10, func() {
					if _, err := tt.paths.Append(buf[:front:limit], ref); err != nil {
						t.Error(err)
					}
				}), room)
			}
			buf := bytes.Clone(untouched)
			got, err := tt.paths.Append(buf[:front:end-1], ref)
			require.NoError(t, err)
			require.Equal(t, untouched[:front], got[:front])
			require.Equal(t, path, got[front:])
			require.Equal(t, untouched, buf, "a path that does not fit changed the buffer")
		})
	}

	broken := tt.storePath(t, countingPath(5000, 3))
	i, last := broken.node()
	end := tt.paths.nodes.at(i, last-1)
	parent := end.parent
	end.parent = 1 << 20 // in no chunk: the walk finds that out after one node
	for name, ref := range map[string]PathRef{
		"no path":                    {},
		"a node in no chunk":         {bits: broken.bits + 1<<20},
		"a cell in no chunk":         {bits: pathInCell},
		"a chain that leads nowhere": broken,
	} {
		buf := bytes.Clone(untouched)
		got, err := tt.paths.Append(buf[:front], ref)
		require.ErrorIs(t, err, ErrNotHeld, name)
		require.Len(t, got, front, name)
		require.Equal(t, untouched, buf, name)
	}
	end.parent = parent
	tt.requirePath(t, broken, countingPath(5000, 3))
}

// TestPathHoldingASZeroIsACellValue stores paths that hold AS 0 beside the same
// paths without it.
//
// VALIDATES: spec item 4: AS 0 in any place comes back octet for octet.
// PREVENTS: a node whose empty second place reads as AS 0, or the reverse.
func TestPathHoldingASZeroIsACellValue(t *testing.T) {
	tt := newTestTables()
	shorter := tt.storePath(t, sequence(1, 2, 3))
	for _, path := range [][]byte{sequence(1, 2, 3, 0), sequence(0, 1, 2, 3), sequence(1, 0, 2, 3), sequence(0)} {
		ref := tt.storePath(t, path)
		require.True(t, ref.inCell())
		require.NotEqual(t, shorter, ref)
		tt.requirePath(t, ref, path)
		require.NoError(t, tt.paths.Release(ref))
	}
	tt.requirePath(t, shorter, sequence(1, 2, 3))
	require.NoError(t, tt.paths.Release(shorter))
	requireNothingLeft(t, tt.group)
}

// TestReferencesHoldTheirFields packs the largest of each field.
//
// VALIDATES: the boundary rows of positions and nodes: 23, 22 and 27 bits, and
// a value of 65,536 octets that is refused.
// PREVENTS: a full field that runs into the next one, and a length that wraps.
func TestReferencesHoldTheirFields(t *testing.T) {
	const section = sectionCount - 1
	const value = uint32(cellWhole)<<valuePositionBits | (1<<valuePositionBits - 1)
	i, cell := newValueRef[nextHopTable](section, value).split()
	require.Equal(t, []uint32{section, value}, []uint32{i, cell})

	const last = 1<<nodePositionBits - 1
	inTree := PathRef{bits: section<<nodePositionBits | last}
	require.False(t, inTree.inCell())
	i, node := inTree.node()
	require.Equal(t, []uint32{section, last}, []uint32{i, node})

	const path = uint32(cellWhole)<<pathCellPositionBits | (1<<pathCellPositionBits - 1)
	inCell := PathRef{bits: pathInCell | section<<pathCellSectionShift | path}
	require.True(t, inCell.inCell())
	i, cell = inCell.cell()
	require.Equal(t, []uint32{section, path}, []uint32{i, cell})

	tt := newTestTables()
	require.Equal(t, uint32(8_388_608), tt.nextHops.cells.classes[0][0].limit)
	require.Equal(t, uint32(4_194_304), tt.paths.cells.classes[0][0].limit)
	require.Equal(t, uint32(134_217_727), tt.paths.nodes.slabs[0].limit)
	_, err := tt.nextHops.Store(make([]byte, ValueOctetsMax+1))
	require.ErrorIs(t, err, ErrTooLong)
	_, err = tt.paths.Store(make([]byte, ValueOctetsMax+1))
	require.ErrorIs(t, err, ErrTooLong)
	requireNothingLeft(t, tt.group)
}

// TestSlabEndsAtItsLimit takes every position of a small slab.
//
// VALIDATES: the last position a reference can name is given out, and the next
// one is refused until one is free.
// PREVENTS: a position past the limit, which would be another one's number.
func TestSlabEndsAtItsLimit(t *testing.T) {
	type chunk [4]uint8
	s := slab[chunk]{shift: 2, limit: 7}
	makeChunk := func() *chunk { return new(chunk) }
	var taken []uint32
	for range 7 {
		at, room := s.take(makeChunk)
		require.True(t, room)
		require.NotNil(t, s.chunk(at))
		taken = append(taken, at)
	}
	slices.Sort(taken)
	require.Equal(t, []uint32{0, 1, 2, 3, 4, 5, 6}, taken)
	_, room := s.take(makeChunk)
	require.False(t, room)
	require.Nil(t, s.chunk(8))
	if !positionsReused {
		return
	}
	s.free(5)
	at, room := s.take(makeChunk)
	require.True(t, room)
	require.Equal(t, uint32(5), at)
	for _, at := range taken[:4] {
		s.free(at)
	}
	require.Nil(t, s.chunk(0), "the chunk was not given back")
	at, room = s.take(makeChunk)
	require.True(t, room)
	require.Less(t, at, uint32(4), "the number of the chunk was not used again")
	s.free(at)
	for _, at := range taken[4:] {
		s.free(at)
	}
	require.Empty(t, *s.list.Load())
	require.Zero(t, s.left)
}

// TestRefusedStoreLeavesNoReference fills a table under a store.
//
// VALIDATES: AC-5, AC-8: a table that refuses the third node of a path, a list
// or a value holds what it held before, once its queues are empty.
// PREVENTS: nodes, or values of a refused list, that nobody gives back.
func TestRefusedStoreLeavesNoReference(t *testing.T) {
	t.Run("a node", func(t *testing.T) {
		tt := newTestTables()
		for i := range tt.paths.nodes.slabs {
			tt.paths.nodes.slabs[i].limit = 2
		}
		_, err := tt.paths.Store(countingPath(1, 5))
		require.ErrorIs(t, err, ErrFull)
		requireNothingLeft(t, tt.group)
		if !positionsReused {
			return // its two positions are used up
		}
		held := tt.storePath(t, countingPath(1, 2))
		_, err = tt.paths.Store(countingPath(1, 5))
		require.ErrorIs(t, err, ErrFull)
		require.Zero(t, tt.group.DrainForTest())
		require.Equal(t, 1, tt.paths.Figures().Live)
		tt.requirePath(t, held, countingPath(1, 2))
		require.NoError(t, tt.paths.Release(held))
		requireNothingLeft(t, tt.group)
	})
	t.Run("a list", func(t *testing.T) {
		tt := newTestTables()
		for i := range tt.lists.slabs {
			tt.lists.slabs[i].limit = 0
		}
		hop, err := tt.nextHops.Store([]byte("hop"))
		require.NoError(t, err)
		_, err = tt.lists.Store(testList{NextHop: hop})
		require.ErrorIs(t, err, ErrFull)
		require.Zero(t, tt.nextHops.Figures().Live)
		requireNothingLeft(t, tt.group)
	})
	t.Run("a value", func(t *testing.T) {
		tt := newTestTables()
		for i := range tt.communities.cells.classes {
			tt.communities.cells.classes[i][0].limit = 0
		}
		_, err := tt.communities.Store([]byte("65000:1"))
		require.ErrorIs(t, err, ErrFull)
		require.ErrorContains(t, err, "communities")
		require.Equal(t, Figures{}, tt.communities.Figures())
		ref, err := tt.communities.Store([]byte("65000:1 65000:2"))
		require.NoError(t, err, "another size class has room")
		require.NoError(t, tt.communities.Release(ref))
		requireNothingLeft(t, tt.group)
	})
}

// TestReplacedValueReusesItsPosition replaces the value of one route again and
// again.
//
// VALIDATES: AC-8: the table grows by the length of its queues, and no more.
// PREVENTS: replaced values that pile up, as they did in attrpool.
func TestReplacedValueReusesItsPosition(t *testing.T) {
	if !positionsReused {
		t.Skip("a debug build uses no position again")
	}
	tt := newTestTables()
	var held ValueRef[nextHopTable]
	for n := range uint32(50000) {
		value := binary.BigEndian.AppendUint32(make([]byte, 20), n)
		ref, err := tt.nextHops.Store(value)
		require.NoError(t, err)
		if n > 0 {
			require.NoError(t, tt.nextHops.Release(held))
		}
		held = ref
	}
	requireSlotsBounded(t, tt.nextHops, 1)
	require.NoError(t, tt.nextHops.Release(held))
	requireNothingLeft(t, tt.group)
}

// requireSlotsBounded checks a table of 24-octet cells: in each section a full
// queue, its one value of slack, and one chunk that is not full.
func requireSlotsBounded(t *testing.T, table Table, live int) {
	t.Helper()
	const chunk = 256 // cells of 24 octets
	f := table.Figures()
	require.Equal(t, live, f.Live)
	require.LessOrEqual(t, f.Waiting, sectionCount*(queueRest+1))
	require.LessOrEqual(t, f.Live+f.Waiting+f.Free, live+sectionCount*(queueRest+1+chunk))
}

// wholeOctets counts the octets that the chunks of a table reach in allocations
// of their own.
func wholeOctets(c *cells) int {
	total := 0
	for i := range c.classes {
		list := c.classes[i][cellWhole].list.Load()
		if list == nil {
			continue
		}
		for _, chunk := range *list {
			if chunk == nil {
				continue
			}
			for _, value := range chunk.whole {
				total += len(value)
			}
		}
	}
	return total
}

// TestTableAtRestHoldsFewLongValues changes one route again and again, each time
// to another of the longest values.
//
// VALIDATES: AC-8, AC-12: at rest a table keeps at most 16 released values in
// each of its 16 sections, and waiting lists keep the values of 16 more in each.
// PREVENTS: one neighbor that pins hundreds of megabytes with the long
// attributes of one route (RFC 8654).
func TestTableAtRestHoldsFewLongValues(t *testing.T) {
	const most = 16 * 16 // in numbers, because they are what is tested
	const count = 1000
	longest := func(n int) []byte {
		value := make([]byte, ValueOctetsMax)
		binary.BigEndian.PutUint32(value, uint32(n))
		return value
	}
	t.Run("values", func(t *testing.T) {
		tt := newTestTables()
		for n := range count {
			ref, err := tt.communities.Store(longest(n))
			require.NoError(t, err)
			require.NoError(t, tt.communities.Release(ref))
		}
		f := tt.communities.Figures()
		require.Equal(t, most, f.Waiting)
		require.Equal(t, int64(most*ValueOctetsMax), f.WaitingOctets)
		if positionsReused {
			require.Equal(t, most*ValueOctetsMax, wholeOctets(&tt.communities.cells))
		}
		requireNothingLeft(t, tt.group)
	})
	t.Run("lists", func(t *testing.T) {
		tt := newTestTables()
		for n := range count {
			ref := tt.list(t, 1, "192.0.2.1", string(longest(n)))
			require.NoError(t, tt.lists.Release(ref))
		}
		settleQueues(tt.group)
		require.Equal(t, most, tt.lists.Figures().Waiting)
		f := tt.communities.Figures()
		require.Equal(t, most, f.Live, "the values that the waiting lists hold")
		require.LessOrEqual(t, f.Waiting, most)
		if positionsReused {
			require.LessOrEqual(t, wholeOctets(&tt.communities.cells), 2*most*ValueOctetsMax)
		}
		requireNothingLeft(t, tt.group)
	})
}

// TestFreedLongValueIsNotKept frees a value with an allocation of its own, beside
// one in the same chunk that stays.
//
// VALIDATES: AC-8: the chunk lets go of the octets of the freed value. In a debug
// build it keeps them, scrambled.
// PREVENTS: up to 65 KB for each freed value, kept for as long as one value of
// its chunk is held.
func TestFreedLongValueIsNotKept(t *testing.T) {
	const octets = 5000
	tt := newTestTables()
	value := func(n uint32) []byte { return binary.BigEndian.AppendUint32(make([]byte, octets-4), n) }
	held := storeAll(t, tt.nextHops, [][]byte{value(0)})
	section, _ := held[0].split()
	gone, kept := held[0], 0
	for n := uint32(1); gone == held[0]; n++ {
		ref := storeAll(t, tt.nextHops, [][]byte{value(n)})[0]
		if i, _ := ref.split(); i == section {
			gone = ref
		}
		kept += octets // every value but the one that goes
	}
	require.Equal(t, kept+octets, wholeOctets(&tt.nextHops.cells))
	require.NoError(t, tt.nextHops.Release(gone))
	require.Zero(t, tt.group.DrainForTest())
	if positionsReused {
		require.Equal(t, kept, wholeOctets(&tt.nextHops.cells), "the freed value is still reachable")
		_, err := tt.nextHops.Value(gone)
		require.ErrorIs(t, err, ErrNotHeld)
	} else {
		require.Equal(t, kept+octets, wholeOctets(&tt.nextHops.cells))
	}
	requireValues(t, tt.nextHops, held, [][]byte{value(0)})
}

// TestHeldValuesDoNotKeepFreedOnes churns beside values that are held.
//
// VALIDATES: AC-8: held values keep no released one, and read as they did.
// PREVENTS: one held route that stops a part of the table from giving memory
// back, as it did in attrpool.
func TestHeldValuesDoNotKeepFreedOnes(t *testing.T) {
	if !positionsReused {
		t.Skip("a debug build uses no position again")
	}
	tt := newTestTables()
	value := func(n uint32) []byte { return binary.BigEndian.AppendUint32(make([]byte, 20), n) }
	held := make([]ValueRef[nextHopTable], 1000)
	for n := range held {
		ref, err := tt.nextHops.Store(value(uint32(n)))
		require.NoError(t, err)
		held[n] = ref
	}
	for n := range uint32(50000) {
		ref, err := tt.nextHops.Store(value(1000 + n))
		require.NoError(t, err)
		require.NoError(t, tt.nextHops.Release(ref))
	}
	requireSlotsBounded(t, tt.nextHops, len(held))
	for n, ref := range held {
		got, err := tt.nextHops.Value(ref)
		require.NoError(t, err)
		require.Equal(t, value(uint32(n)), got)
		require.NoError(t, tt.nextHops.Release(ref))
	}
	requireNothingLeft(t, tt.group)
}

// TestIndexGrowsOnePartAtATime counts what each store and release rehashes.
//
// VALIDATES: AC-8: no operation rehashes more than one part of 1024 entries: its
// entries once to split it, and some of them again to grow a half.
// PREVENTS: a store that rebuilds the index of a whole section under its lock.
func TestIndexGrowsOnePartAtATime(t *testing.T) {
	const count = 60000
	tt := newTestTables()
	rehashed := func() uint64 {
		total := uint64(0)
		for i := range tt.nextHops.cells.sections {
			total += tt.nextHops.cells.sections[i].index.RehashedForTest()
		}
		return total
	}
	refs := make([]ValueRef[nextHopTable], count)
	before := rehashed()
	step := func(n, most int) {
		now := rehashed()
		require.LessOrEqual(t, now-before, uint64(most), "operation %d", n)
		before = now
	}
	for n := range refs {
		ref, err := tt.nextHops.Store(binary.BigEndian.AppendUint32(nil, uint32(n)))
		require.NoError(t, err)
		refs[n] = ref
		step(n, 2*indexEntriesMax)
	}
	require.Greater(t, tt.nextHops.cells.sections[0].index.DepthForTest(), uint(0), "no part was ever split")
	for n, ref := range refs {
		require.NoError(t, tt.nextHops.Release(ref))
		step(n, indexEntriesMax) // for the two turns together
	}
	requireNothingLeft(t, tt.group)
}

// valuesInSection makes count different values of four octets that the table
// keeps in one section.
func valuesInSection(c *cells, section uint32, count int) [][]byte {
	values := make([][]byte, 0, count)
	for n := uint32(0); len(values) < count; n++ {
		value := binary.BigEndian.AppendUint32(nil, n)
		if sectionOf(maphash.Bytes(c.seed, value)) == section {
			values = append(values, value)
		}
	}
	return values
}
