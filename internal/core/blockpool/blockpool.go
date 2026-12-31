// Design: docs/architecture/buffer-architecture.md -- Choosing a pool
// Overview: doc.go -- when to use this pool, and when another one

package blockpool

import "unsafe"

// blockBytes is how much slot memory a pool takes at once. One block serves
// many runs, so most calls to Get allocate no slots.
const blockBytes = 1 << 20

// Pool hands out runs of Slot, each of the same length, up to a limit. It keeps
// every block it took, so its memory follows the most runs ever out at once.
//
// NOT safe for concurrent use: the owner MUST serialize every call.
type Pool[Slot any] struct {
	free  [][]Slot
	out   map[*Slot]struct{} // first slot of each run a caller holds
	made  int                // runs in every block so far
	limit int                // most runs the pool makes
	slots int                // slots in one run
}

// New answers a pool of at most limit runs of slots slots. It takes no slot
// memory. A limit of zero is a pool that never has a run. With a positive
// limit, slots MUST be positive.
func New[Slot any](limit, slots int) *Pool[Slot] {
	if limit > 0 && slots <= 0 {
		panic("BUG: blockpool.New: a pool with runs needs at least one slot in each")
	}
	return &Pool[Slot]{out: make(map[*Slot]struct{}), limit: limit, slots: slots}
}

// Get answers a run of zero slots, or nil when limit runs are out. The caller
// owns the run until it calls Put. It MUST NOT append to the run: the capacity
// ends at the last slot, so an append moves the data out of the pool.
func (p *Pool[Slot]) Get() []Slot {
	if len(p.free) == 0 {
		p.grow()
	}
	last := len(p.free) - 1
	if last < 0 {
		return nil
	}
	run := p.free[last]
	p.free[last] = nil
	p.free = p.free[:last]
	p.out[&run[0]] = struct{}{}
	return run
}

// Put clears a run and keeps it for the next Get. The caller MUST give back the
// whole run that Get answered, once, and MUST NOT use it afterwards.
//
// Any other slice panics. Taking a run back twice would hand it to two owners,
// and one subscriber would then read the records of another.
func (p *Pool[Slot]) Put(run []Slot) {
	if len(run) != p.slots {
		panic("BUG: blockpool.Put: not a whole run of this pool")
	}
	first := &run[0]
	if _, held := p.out[first]; !held {
		panic("BUG: blockpool.Put: this run is not out of this pool")
	}
	delete(p.out, first)
	clear(run)
	p.free = append(p.free, run)
}

// grow adds one block of runs, and nothing once the pool made its limit.
func (p *Pool[Slot]) grow() {
	remaining := p.limit - p.made
	if remaining <= 0 {
		return
	}
	var slot Slot
	// A Slot of no size, such as struct{}, still counts one byte here.
	runBytes := max(p.slots*int(unsafe.Sizeof(slot)), 1)
	count := min(max(blockBytes/runBytes, 1), remaining)
	block := make([]Slot, count*p.slots)
	for i := range count {
		first := i * p.slots
		// The full slice expression ends each run at its own last slot.
		p.free = append(p.free, block[first:first+p.slots:first+p.slots])
	}
	p.made += count
}
