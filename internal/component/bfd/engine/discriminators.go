// RFC: standards/rfc/short/rfc5880.md -- the local discriminator of a session (Section 6.3)
// Design: docs/architecture/bfd.md -- discriminator allocation
// Related: engine.go -- EnsureSession takes a number, removeEntryLocked and Stop give it back

package engine

import "sync"

// Discriminators gives each session of this router its local discriminator. All loops of a
// router MUST share one (Loop.SetDiscriminators): a number is then in use once, whatever
// instance and hop mode its session runs in.
//
// Its lock is a leaf. A loop takes it while it holds Loop.mu, and nothing is locked under it.
// Safe for concurrent use.
type Discriminators struct {
	mu   sync.Mutex
	next uint32
	// owners holds the loop of each number in use. A client can release its session after
	// its loop was stopped, when the number can belong to a session of another loop.
	owners map[uint32]*Loop
}

// NewDiscriminators answers an allocator with every number free.
func NewDiscriminators() *Discriminators {
	return &Discriminators{next: 1, owners: make(map[uint32]*Loop)}
}

// take gives owner the next free number, or answers ErrDiscriminatorSpaceExhausted when all
// 2^32-1 of them are in use.
//
// The counter starts again at 1 after the largest number, and the walk goes on until it finds
// a free one. The worst case is the number of live sessions, which the config bounds, and
// only the creation of a session pays it.
func (d *Discriminators) take(owner *Loop) (uint32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	// The bound is the size of the space: the walk ends when every number is in use.
	const maxAttempts = 1 << 32
	for range maxAttempts {
		number := d.next
		d.next++
		// RFC 5880 Section 6.8.1: "It MUST be unique across all BFD sessions on this
		// system, and nonzero."
		if number == 0 {
			continue
		}
		// RFC 5880 Section 6.3: "Each system MUST choose an opaque discriminator value
		// that identifies each session, and which MUST be unique among all BFD sessions
		// on the system."
		if _, taken := d.owners[number]; taken {
			continue
		}
		d.owners[number] = owner
		return number, nil
	}
	return 0, ErrDiscriminatorSpaceExhausted
}

// giveBack frees number when owner still has it. A session that its last client released
// keeps its number until it is removed, because its peer still sends to it.
func (d *Discriminators) giveBack(owner *Loop, number uint32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.owners[number] == owner {
		delete(d.owners, number)
	}
}
