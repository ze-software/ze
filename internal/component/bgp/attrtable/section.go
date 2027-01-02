// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value waits in a queue, and is freed in its turn
// Overview: group.go -- the epoch and the worker that the sections share
// Detail: queue.go -- the queue of one section
// Detail: slab.go -- the positions of one section
// Related: index.go -- how a section finds a value
// Related: values.go -- cells
// Related: paths.go -- nodes
// Related: lists.go -- lists

package attrtable

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/report"
)

const (
	// sectionCount is how many sections a table has, each with a lock.
	sectionCount = 16
	sectionShift = 40 // the hash bits that an Index leaves free
	// queueRest is how many released items may wait in a section at rest. Memory
	// bounds it: they stay until more are released, whatever their size. With 16,
	// a table keeps at most about 22 MB of the longest values: 16 sections with 16
	// entries each, of ValueOctetsMax octets (16 * 16 * 87,380 = 22,369,280). It
	// can keep as much again in values that waiting lists hold. No reader depends
	// on it: the epochs protect a reader at any length of the queue.
	queueRest = 16
	// releaseTurns is the most turns one release takes.
	releaseTurns = 2
	// workerTurns is the most turns the worker takes each time it takes a lock.
	workerTurns = 1024
)

// The count of an item is its references in 30 bits, beside two bits for its
// entry in the queue. An item with count 0 and no entry is free.
const (
	itemQueued     uint32 = 1 << 31 // it has an entry in the queue
	itemAgain      uint32 = 1 << 30 // it was released again while it had one
	itemReferences uint32 = itemAgain - 1
)

var (
	// ErrFull is returned for a value that a table has no position for.
	ErrFull = errors.New("the table is full")
	// ErrReferences is returned for one reference more than an item can count.
	// It is an ErrFull too: the caller refuses the route in the same way.
	ErrReferences = fmt.Errorf("%w: a stored value has the most references it can count (1,073,741,823)", ErrFull)
	// ErrTooLong is returned for a value longer than ValueOctetsMax.
	ErrTooLong = errors.New("the value is longer than the attributes of an UPDATE can be (87,380 octets)")
	// ErrNotHeld is returned for a reference that names nothing in the table:
	// it was never given out, or its item was freed. Only a defect in Ze
	// produces one.
	ErrNotHeld = errors.New("the reference names nothing in the table")
)

// item is one value, node or list, as the delayed free sees it. The zero value
// stands for a position that no chunk has.
type item struct {
	count  *uint32
	octets int // what its position takes
}

// referenced reports whether anything holds a reference to the item.
func (it item) referenced() bool {
	if it.count == nil {
		return false
	}
	return *it.count&itemReferences != 0
}

// stored reports whether the table still has the item, in use or waiting.
func (it item) stored() bool {
	if it.count == nil {
		return false
	}
	return *it.count != 0
}

// section is one sixteenth of a table. mu guards all of it. No step of the
// delayed free holds the locks of two sections.
type section struct {
	mu    sync.Mutex
	index Index[uint32] // holds positions + 1, because 0 is an empty slot
	queue waitQueue

	live, waiting             int
	liveOctets, waitingOctets int64
	stored, hits              uint64
	_                         [cacheLineOctets / 2]byte // two locks share no line
}

// itemStore is what a kind of item adds to core. Each method is called with the
// lock of section i held.
type itemStore interface {
	// item answers for an item that has an entry in the queue.
	item(i, at uint32) item
	// retire takes an item out of the index and gives its position back. It
	// MUST copy what the item holds first: the position can belong to another
	// item as soon as the lock is let go.
	retire(i, at uint32)
	// unlock lets the lock of section i go, and then gives back what the items
	// freed under it held.
	unlock(i uint32)
	// spare answers how many positions of section i are free, and their octets.
	spare(i uint32) (slots int, octets int64)
}

// defects reports the first wrong reference a table is given.
type defects struct {
	name string
	seen atomic.Bool
}

// core is what every kind of table has: the sections, and the delayed free.
type core struct {
	group    *Group
	defects  *defects
	full     error // ErrFull and ErrReferences with the name of the table, made
	tooMany  error // once because a full table refuses route after route
	store    itemStore
	sections [sectionCount]section
}

func (c *core) init(g *Group, d *defects, store itemStore) {
	c.group, c.defects, c.store = g, d, store
	c.full = fmt.Errorf("attribute table %s: %w", d.name, ErrFull)
	c.tooMany = fmt.Errorf("attribute table %s: %w", d.name, ErrReferences)
	g.addCore(c)
}

// sectionOf is the section that hash h chooses.
func sectionOf(h uint64) uint32 { return uint32(h>>sectionShift) & (sectionCount - 1) } //nolint:gosec // four bits

// wrongNone is what reportWrong says of the zero value of a reference.
const wrongNone = "a reference that names nothing"

// reportWrong logs the first reference that names nothing. Its caller changes
// nothing in the table.
func (c *core) reportWrong(action string) {
	if c.defects.seen.CompareAndSwap(false, true) {
		c.group.logger().Error("an attribute table refused a wrong reference and changed nothing. "+
			"Routes stay correct, but some memory may not be freed. This is a defect in Ze: report it with this line",
			"table", c.defects.name, "action", action, "code", report.CodeInternalDefect)
	}
}

// hold adds one reference to an item, and takes it back when it waits.
func (c *core) hold(s *section, it item) error {
	references := *it.count & itemReferences
	if references == itemReferences {
		return c.tooMany
	}
	if references == 0 {
		if *it.count&itemQueued != 0 {
			s.waiting--
			s.waitingOctets -= int64(it.octets)
		}
		s.live++
		s.liveOctets += int64(it.octets)
	}
	*it.count++
	return nil
}

// drop takes one reference from an item that has one, and queues it at 0. It
// answers whether the queue has an entry more. An item that has an entry gets
// no second one: a reader can have seen it since, so it waits again in full
// when that entry has its turn.
func (c *core) drop(s *section, at uint32, it item) bool {
	c.group.stops.at(stepReleaseCounts)
	*it.count--
	if it.referenced() {
		return false
	}
	c.group.stops.at(stepReleaseAtZero)
	s.live--
	s.liveOctets -= int64(it.octets)
	s.waiting++
	s.waitingOctets += int64(it.octets)
	if *it.count&itemQueued != 0 {
		*it.count |= itemAgain
		return false
	}
	*it.count |= itemQueued
	// The epoch is read after the count reached 0. Read before, it could be
	// older than a reader that found the item in between.
	s.queue.push(waitEntry{at: at, epoch: c.epoch()})
	return true
}

// epoch is the current epoch in the 32 bits an entry keeps.
func (c *core) epoch() uint32 { return uint32(c.group.marks.epoch.Load()) } //nolint:gosec // compared by difference

// retain adds one reference to an item of section i. The lock is held, and let
// go.
func (c *core) retain(i uint32, it item) error {
	s := &c.sections[i]
	defer s.mu.Unlock()
	if it.stored() {
		return c.hold(s, it)
	}
	c.reportWrong("one more reference to a value that is not stored")
	return ErrNotHeld
}

// release gives back one reference, and takes the turns a release owes. The
// lock of section i is held, and let go.
func (c *core) release(i, at uint32, it item) error {
	s := &c.sections[i]
	if !it.referenced() {
		s.mu.Unlock()
		c.reportWrong("the release of a value that nothing references")
		return ErrNotHeld
	}
	if !c.drop(s, at, it) {
		s.mu.Unlock()
		return nil
	}
	c.settle(i)
	return nil
}

// releaseInTurn gives back a reference that a freed item held. It takes no
// turns, so one release never sets off a chain of others. The lock of section i
// is held, and let go.
func (c *core) releaseInTurn(i, at uint32, it item) {
	s := &c.sections[i]
	if !it.referenced() {
		s.mu.Unlock()
		c.reportWrong("a list gave back a value that nothing references")
		return
	}
	c.drop(s, at, it)
	long := s.queue.length > queueRest
	s.mu.Unlock()
	if long {
		c.group.tooLong()
	}
}

// settle takes the turns of a release that queued an item in section i, at most
// releaseTurns of them, and leaves the rest to the worker. The lock is held,
// and let go.
func (c *core) settle(i uint32) {
	s := &c.sections[i]
	taken, young := c.turns(i, queueRest, releaseTurns)
	long := s.queue.length > queueRest
	c.store.unlock(i)
	if !long {
		return
	}
	if young && c.group.advance() {
		s.mu.Lock()
		c.turns(i, queueRest, releaseTurns-taken)
		long = s.queue.length > queueRest
		c.store.unlock(i)
	}
	if long {
		c.group.tooLong()
	}
}

// turns takes the oldest entries of section i out of its queue while more than
// rest wait, at most most of them. It answers how many, and whether it stopped
// at an item that a reader can still see. The lock is held.
func (c *core) turns(i uint32, rest, most int) (taken int, young bool) {
	s := &c.sections[i]
	for taken < most && s.queue.length > rest {
		entry := s.queue.oldest()
		// Read for each turn: an entry made under this hold can be next, and
		// an epoch older than it would look like one that has wrapped.
		if c.epoch()-entry.epoch < epochsToWait {
			return taken, true
		}
		c.group.stops.at(stepTurn)
		taken++
		s.queue.pop()
		it := c.store.item(i, entry.at)
		switch {
		case it.referenced(): // taken back
			*it.count &= itemReferences
		case *it.count&itemAgain != 0: // it waits again in full
			*it.count = itemQueued
			s.queue.push(waitEntry{at: entry.at, epoch: c.epoch()})
		default:
			*it.count = 0
			s.waiting--
			s.waitingOctets -= int64(it.octets)
			c.store.retire(i, entry.at)
		}
	}
	return taken, false
}

// shorten is one step of the worker on section i. It answers how many turns it
// took and how many entries are left.
func (c *core) shorten(i uint32, rest int) (taken, left int) {
	s := &c.sections[i]
	s.mu.Lock()
	c.group.stops.at(stepWorkerHolds)
	taken, _ = c.turns(i, rest, workerTurns)
	left = s.queue.length
	c.store.unlock(i)
	return taken, left
}

// Figures is what one table holds. A slot is a cell, a node or a list. Octets
// are those of the positions, and not of the values in them.
type Figures struct {
	Live, Waiting, Free                   int // referenced, released and not yet freed, ready for the next value
	LiveOctets, WaitingOctets, FreeOctets int64
	Stored, Hits                          uint64 // values stored since the start, and those already there
}

// addTo adds what the sections hold to f, one section after the other.
func (c *core) addTo(f *Figures) {
	for i := range c.sections {
		s := &c.sections[i]
		s.mu.Lock()
		free, octets := c.store.spare(uint32(i)) //nolint:gosec // below sectionCount
		f.Live += s.live
		f.Waiting += s.waiting
		f.Free += free
		f.LiveOctets += s.liveOctets
		f.WaitingOctets += s.waitingOctets
		f.FreeOctets += octets
		f.Stored += s.stored
		f.Hits += s.hits
		s.mu.Unlock()
	}
}
