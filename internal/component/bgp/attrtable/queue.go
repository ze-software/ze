// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value is not freed at once
// Overview: section.go -- a section of a table, which has one of these

package attrtable

// waitBlockEntries makes a block 1024 octets. That is far more than a queue at
// rest needs, so that the releases during a long read seldom allocate one. At
// rest a queue has three blocks at most, the spare one included.
const waitBlockEntries = 127

// waitEntry is one released item and the epoch of its release. It keeps 32 bits
// of the epoch, and is compared by difference, so a number that wraps can delay
// a free and never hasten it.
type waitEntry struct{ at, epoch uint32 }

type waitBlock struct {
	entries [waitBlockEntries]waitEntry
	next    *waitBlock
}

// waitQueue holds the released items of one section, oldest first. It grows by
// one block at a time and never copies itself, so no release pays for its
// length. What bounds it is the readers: at rest queueRest entries.
//
// The zero value is an empty queue. NOT safe for concurrent use: the lock of
// the section guards it.
type waitQueue struct {
	head, tail  *waitBlock
	spare       *waitBlock // one block kept, so a queue at rest allocates nothing
	first, last int        // the oldest entry in head, and the free place in tail
	length      int
}

// push puts an entry at the end.
func (q *waitQueue) push(e waitEntry) {
	if q.tail == nil || q.last == waitBlockEntries {
		q.grow()
	}
	q.tail.entries[q.last] = e
	q.last++
	q.length++
}

// grow adds an empty block at the end.
func (q *waitQueue) grow() {
	block := q.spare
	q.spare = nil
	if block == nil {
		block = new(waitBlock)
	}
	if q.tail == nil {
		q.head, q.first = block, 0
	} else {
		q.tail.next = block
	}
	q.tail, q.last = block, 0
}

// oldest is the first entry. The queue MUST NOT be empty.
func (q *waitQueue) oldest() waitEntry { return q.head.entries[q.first] }

// pop drops the first entry. The queue MUST NOT be empty.
func (q *waitQueue) pop() {
	q.first++
	q.length--
	if q.length == 0 {
		*q = waitQueue{}
		return
	}
	if q.first < waitBlockEntries {
		return
	}
	block := q.head
	q.head, q.first = block.next, 0
	block.next = nil
	q.spare = block
}
