// Design: docs/architecture/pool-architecture.md -- Design decisions: AS paths are a tree of nodes with two AS numbers each
// RFC: standards/rfc/short/rfc4271.md -- Section 4.3, the AS_PATH attribute
// Related: section.go -- the sections and the delayed free
// Related: values.go -- the cells of the paths that are no single AS_SEQUENCE

package attrtable

import (
	"encoding/binary"
	"math/bits"
	"math/rand/v2"
	"slices"

	"github.com/ze-software/ze/internal/core/memguard"
)

const (
	// segmentHeadOctets is the type and the count of a path segment.
	//
	//	+0 segment type (1)   +1 AS numbers (1)   +2 AS numbers of 4 octets each
	segmentHeadOctets = 2
	asOctets          = 4
	// segmentASMax is the most AS numbers one segment counts (RFC 4271 Section
	// 4.3).
	segmentASMax    = 255
	segmentSequence = 2 // AS_SEQUENCE
	// PathOctets is room for any path of the tree. Append allocates nothing for
	// one when its buffer has that much left.
	PathOctets = segmentHeadOctets + segmentASMax*asOctets
	// pathNodesMax is the most nodes one path has.
	pathNodesMax = (segmentASMax + 1) / 2
	nodeSlots    = slabSlotsMax
	nodeOctets   = 16
	// nodePositionBits is the width of a node in a reference to a path.
	nodePositionBits = 27
	// pathCellPositionBits is the width of a position in a reference to a path
	// that is kept in a cell.
	pathCellPositionBits = 22
	// nodeScramble is in both AS numbers of a node that a debug build freed.
	nodeScramble = 0xDEADBEEF
)

// node is two AS numbers of a path, one after the other. second is 0 when the
// path ends on first. A path that holds AS 0 is no path of the tree, so that 0
// means nothing else. parent is the position + 1 of the node before it, 0 for a
// first one: the numbers that a PathRef holds.
//
// A child counts as a reference to its parent, until the child is really freed.
type node struct{ first, second, parent, count uint32 }

// nodes is the tree. All nodes of a path are in one section, which the first
// one chooses: two AS numbers, because sessions with one neighbor AS would all
// wait for one lock if the first AS alone chose it.
type nodes struct {
	core
	seed  uint64
	slabs [sectionCount]slab[[nodeSlots]node]
}

func (n *nodes) init(g *Group, d *defects) {
	n.seed = rand.Uint64() //nolint:gosec // no secret: it differs in each process, so a neighbor cannot aim at one chain
	for i := range n.slabs {
		n.slabs[i].shift = uint8(bits.Len(nodeSlots) - 1) //nolint:gosec // 10
		n.slabs[i].limit = 1<<nodePositionBits - 1        // one value means no node
	}
	n.core.init(g, d, n)
}

// hash mixes what names a node.
func (n *nodes) hash(parent, first, second uint32) uint64 {
	hi, lo := bits.Mul64((uint64(first)<<32|uint64(second))^n.seed, 0x9E3779B97F4A7C15)
	hi, lo = bits.Mul64(hi^lo^uint64(parent)^n.seed, 0xD6E8FEB86659FD93)
	return hi ^ lo
}

// at is the node at a position that is stored.
func (n *nodes) at(i, at uint32) *node { return &n.slabs[i].chunk(at)[n.slabs[i].slot(at)] }

func (n *nodes) hashOf(i, at uint32) uint64 {
	held := n.at(i, at)
	return n.hash(held.parent, held.first, held.second)
}

// intern stores path, which isOneSequence accepts, or finds it, and takes one
// reference to its last node. It holds the lock of the section from the first
// node to the last.
func (n *nodes) intern(path []byte) (i, last uint32, err error) {
	i = sectionOf(n.hash(0, asAt(path, segmentHeadOctets), asAt(path, segmentHeadOctets+asOctets)))
	s := &n.sections[i]
	s.mu.Lock()
	made := 0
	for at := segmentHeadOctets; at < len(path); at += 2 * asOctets {
		wanted := node{first: asAt(path, at), second: asAt(path, at+asOctets), parent: last}
		h := n.hash(wanted.parent, wanted.first, wanted.second)
		if made == 0 { // a new node has no child yet
			found, known := s.index.Find(h, func(ref uint32) bool {
				held := n.at(i, ref-1)
				return held.first == wanted.first && held.second == wanted.second && held.parent == wanted.parent
			})
			if known {
				last = found
				continue
			}
		}
		next, err := n.add(s, i, h, wanted)
		if err != nil {
			n.giveUp(s, i, last, made)
			return 0, 0, err
		}
		last = next
		made++
	}
	defer s.mu.Unlock()
	if err := n.hold(s, n.item(i, last-1)); err != nil {
		return 0, 0, err // made is 0, because a new node has no reference
	}
	s.stored++
	if made == 0 {
		s.hits++
	}
	return i, last, nil
}

// add makes a node with no reference, which holds one to its parent.
func (n *nodes) add(s *section, i uint32, h uint64, wanted node) (uint32, error) {
	at, room := n.slabs[i].take(func() *[nodeSlots]node { return new([nodeSlots]node) })
	if !room {
		return 0, n.full
	}
	if wanted.parent != 0 {
		if err := n.hold(s, n.item(i, wanted.parent-1)); err != nil {
			n.slabs[i].free(at)
			return 0, err
		}
	}
	*n.at(i, at) = wanted
	s.index.Insert(h, at+1, func(ref uint32) uint64 { return n.hashOf(i, ref-1) })
	return at + 1, nil
}

// giveUp gives back the nodes made for a path that the table refused. The last
// of them has no reference, so it gets one and is released: it waits like any
// other node, and the ones before it follow. The lock is held, and let go.
func (n *nodes) giveUp(s *section, i, last uint32, made int) {
	if made == 0 {
		s.mu.Unlock()
		return
	}
	it := n.item(i, last-1)
	if err := n.hold(s, it); err != nil {
		panic("BUG: attrtable: a new node refused its first reference")
	}
	n.drop(s, last-1, it)
	n.settle(i)
}

func (n *nodes) item(i, at uint32) item {
	chunk := n.slabs[i].chunk(at)
	if chunk == nil {
		return item{}
	}
	return item{count: &chunk[n.slabs[i].slot(at)].count, octets: nodeOctets}
}

func (n *nodes) retire(i, at uint32) {
	n.sections[i].index.Remove(n.hashOf(i, at), at+1, func(ref uint32) uint64 { return n.hashOf(i, ref-1) })
	held := n.at(i, at)
	parent := held.parent
	if memguard.Enabled {
		*held = node{first: nodeScramble, second: nodeScramble}
	}
	n.slabs[i].free(at)
	if parent != 0 {
		// The same section, so the same hold of its lock. It waits in its own
		// right: a reader can have taken it from a route of its own.
		n.drop(&n.sections[i], parent-1, n.item(i, parent-1))
	}
}

func (n *nodes) unlock(i uint32) { n.sections[i].mu.Unlock() }

func (n *nodes) spare(i uint32) (slots int, octets int64) {
	return n.slabs[i].left, int64(n.slabs[i].left) * nodeOctets
}

// walk calls each with every node of the path that ends on last, from the last
// one to the first. It answers ErrNotHeld when the chain leads nowhere.
func (n *nodes) walk(i, last uint32, each func(*node)) error {
	if last == 0 {
		return ErrNotHeld
	}
	for range pathNodesMax {
		chunk := n.slabs[i].chunk(last - 1)
		if chunk == nil {
			return ErrNotHeld
		}
		held := &chunk[n.slabs[i].slot(last-1)]
		each(held)
		last = held.parent
		if last == 0 {
			return nil
		}
	}
	return ErrNotHeld // longer than any path that was stored
}

// asAt reads the AS number at an offset of path, 0 past its end.
func asAt(path []byte, at int) uint32 {
	if at >= len(path) {
		return 0
	}
	return binary.BigEndian.Uint32(path[at:])
}

// isOneSequence reports whether the tree can hold path: one AS_SEQUENCE that
// fills it, with at least one AS number and none that is 0.
func isOneSequence(path []byte) bool {
	if len(path) <= segmentHeadOctets {
		return false
	}
	if path[0] != segmentSequence {
		return false
	}
	if len(path) != segmentHeadOctets+asOctets*int(path[1]) {
		return false
	}
	for at := segmentHeadOctets; at < len(path); at += asOctets {
		if asAt(path, at) == 0 {
			return false
		}
	}
	return true
}

// PathRef names one AS path. The zero value names none, which is not the same as
// naming the empty path. It can be compared, as a ValueRef can.
//
//	31     30   27 26                            0
//	| zero | section |   last node, 0 for none   |   a path of the tree
//	31    30    29   26 25   22 21               0
//	| one | zero | section | class |  position   |   a path in a cell
type PathRef struct{ bits uint32 }

const (
	pathInCell           = 1 << 31
	pathCellSectionShift = pathCellPositionBits + 4
)

// IsNone reports whether the reference names no path.
func (r PathRef) IsNone() bool { return r.bits == 0 }

func (r PathRef) inCell() bool { return r.bits&pathInCell != 0 }

// cell is the section and the cell of a path in a cell.
func (r PathRef) cell() (i, cell uint32) {
	return r.bits >> pathCellSectionShift & sectionMask, r.bits & (1<<pathCellSectionShift - 1)
}

// node is the section and the last node of a path of the tree.
func (r PathRef) node() (i, last uint32) {
	return r.bits >> nodePositionBits & sectionMask, r.bits & (1<<nodePositionBits - 1)
}

// PathFacts is what best path asks of every candidate.
type PathFacts struct {
	Length  int    // as RFC 4271 Section 9.1.2.2 (a) counts it
	FirstAS uint32 // the AS of the neighbor, 0 when the path names none
}

// Paths is a table of AS_PATH values with AS numbers of four octets. Paths that
// begin alike share that part. Safe for concurrent use.
type Paths struct {
	nodes nodes
	cells cells // a path that isOneSequence refuses, the empty one included
	judge func(path []byte) PathFacts
}

// NewPaths makes a table in g. Operators read name in show metrics pool. judge
// answers for the octets of a path that is no single AS_SEQUENCE, so the rule
// for sets and confederations stays with the caller.
func NewPaths(g *Group, name string, judge func(path []byte) PathFacts) *Paths {
	p := &Paths{judge: judge}
	d := &defects{name: name}
	p.nodes.init(g, d)
	p.cells.init(g, d, pathCellPositionBits)
	g.addTable(p)
	return p
}

// Name is the name the table was made with.
func (p *Paths) Name() string { return p.nodes.defects.name }

// Figures counts what the table holds: nodes of the tree, and paths in a cell.
func (p *Paths) Figures() Figures {
	var f Figures
	p.nodes.addTo(&f)
	p.cells.addTo(&f)
	return f
}

// Store puts path into the table, or finds it there, and answers with one
// reference to it. The caller MUST give that back with Release. It answers
// ErrTooLong or ErrFull for a path it does not take.
func (p *Paths) Store(path []byte) (PathRef, error) {
	if isOneSequence(path) {
		i, last, err := p.nodes.intern(path)
		if err != nil {
			return PathRef{}, err
		}
		return PathRef{bits: i<<nodePositionBits | last}, nil
	}
	i, cell, err := p.cells.intern(path)
	if err != nil {
		return PathRef{}, err
	}
	return PathRef{bits: pathInCell | i<<pathCellSectionShift | cell}, nil
}

// Append writes the path behind dst and answers with the longer slice, which
// belongs to the caller. When the path fits behind dst, it allocates nothing and
// answers with a slice of the same array. It writes nothing behind the path, and
// nothing at all when it refuses ref. ref is good as for Values.Value.
func (p *Paths) Append(dst []byte, ref PathRef) ([]byte, error) {
	if ref.inCell() {
		path, err := p.cells.read(ref.cell())
		if err != nil {
			return dst, err
		}
		return append(dst, path...), nil
	}
	// The chain starts at the end of the path. So it is walked once for the
	// length, and once more to write each AS number where it belongs.
	facts, err := p.Facts(ref)
	if err != nil {
		return dst, err
	}
	octets := segmentHeadOctets + facts.Length*asOctets
	grown := slices.Grow(dst, octets)[:len(dst)+octets]
	path := grown[len(dst):]
	path[0], path[1] = segmentSequence, uint8(facts.Length) //nolint:gosec // at most segmentASMax
	start := octets
	front := func(as uint32) {
		if start < segmentHeadOctets+asOctets {
			return // longer than a moment ago, which the path of a good ref never is
		}
		start -= asOctets
		binary.BigEndian.PutUint32(path[start:], as)
	}
	i, last := ref.node()
	err = p.nodes.walk(i, last, func(n *node) {
		if n.second != 0 {
			front(n.second)
		}
		front(n.first)
	})
	if err != nil {
		return dst, err
	}
	return grown, nil
}

// Facts answers for a path without writing it out. ref is good as for
// Values.Value.
func (p *Paths) Facts(ref PathRef) (PathFacts, error) {
	if ref.inCell() {
		path, err := p.cells.read(ref.cell())
		if err != nil {
			return PathFacts{}, err
		}
		return p.judge(path), nil
	}
	var facts PathFacts
	i, last := ref.node()
	err := p.nodes.walk(i, last, func(n *node) {
		facts.Length++
		if n.second != 0 {
			facts.Length++
		}
		facts.FirstAS = n.first
	})
	if err != nil {
		return PathFacts{}, err
	}
	return facts, nil
}

// Retain takes one more reference to a path, without reading it.
func (p *Paths) Retain(ref PathRef) error {
	if ref.inCell() {
		return p.cells.keep(ref.cell())
	}
	i, last := ref.node()
	p.nodes.sections[i].mu.Lock() // node 0 is in no chunk, so PathRef{} is refused
	return p.nodes.retain(i, p.nodes.item(i, last-1))
}

// Release gives one reference back. A caller takes its route out of its store
// first. ErrNotHeld says that nothing references the path, and that nothing
// changed.
func (p *Paths) Release(ref PathRef) error {
	if ref.inCell() {
		return p.cells.giveBack(ref.cell())
	}
	i, last := ref.node()
	p.nodes.sections[i].mu.Lock() // node 0 is in no chunk, so PathRef{} is refused
	return p.nodes.release(i, last-1, p.nodes.item(i, last-1))
}
