// Design: docs/architecture/appliance/kernel-profiles.md -- PPPIOCRELEASEUNITS
// Related: created_unit.go -- CreatedUnit.Close, the only caller
// Related: unit_release_linux.go -- the kernel request

package kernel

import "sync"

// maxUnitsPerRelease is how many units one request removes. The kernel accepts
// 256, and holds its network lock for the whole request. 64 units keep that near
// 20 ms, so a line that connects meanwhile does not wait long.
const maxUnitsPerRelease = 64

// unitReleaser removes the units of lines that end together in few kernel
// requests. Each request costs the kernel almost the same for 1 unit as for 64.
// A line that ends alone does not wait for others: its request starts at once,
// and the lines that end while it runs share the next one.
//
// It is an accelerator, not an owner. A unit it did not remove is removed when
// its file closes, so it reports nothing. Safe for concurrent use. The zero
// value has no request; construct it with newUnitReleaser.
type unitReleaser struct {
	// send removes the units of these creator descriptors. It returns false
	// when the kernel has no such request, and it is then never called again.
	send func(fds []int) bool

	turn    chan struct{} // Holds one token while a request runs.
	mu      sync.Mutex
	waiting []*waitingUnit // In the order they arrived. Protected by mu.
	absent  bool           // The kernel has no such request. Protected by mu.
}

type waitingUnit struct {
	fd   int
	done chan struct{}
}

func newUnitReleaser(send func(fds []int) bool) *unitReleaser {
	return &unitReleaser{send: send, turn: make(chan struct{}, 1)}
}

// release returns when a request that names fd has ended, or at once when the
// kernel has no such request. fd MUST stay open until release returns, and the
// caller MUST then close the file.
func (r *unitReleaser) release(fd int) {
	unit := &waitingUnit{fd: fd, done: make(chan struct{})}
	r.mu.Lock()
	if r.absent {
		r.mu.Unlock()
		return
	}
	r.waiting = append(r.waiting, unit)
	r.mu.Unlock()
	for {
		select {
		case <-unit.done:
			return
		case r.turn <- struct{}{}:
			r.releaseNext()
			<-r.turn
		}
	}
}

// releaseNext runs one request for the units that wait longest. Its caller holds
// the turn. Every unit it takes is answered, whatever the request does.
func (r *unitReleaser) releaseNext() {
	r.mu.Lock()
	count := min(len(r.waiting), maxUnitsPerRelease)
	if r.absent {
		count = len(r.waiting)
	}
	units := r.waiting[:count:count]
	r.waiting = r.waiting[count:]
	if len(r.waiting) == 0 {
		// Release the array a mass disconnect grew.
		r.waiting = nil
	}
	absent := r.absent
	r.mu.Unlock()
	defer func() {
		for _, unit := range units {
			close(unit.done)
		}
	}()
	if absent {
		return
	}
	if count == 0 {
		return
	}
	fds := make([]int, count)
	for i, unit := range units {
		fds[i] = unit.fd
	}
	if r.send(fds) {
		return
	}
	r.mu.Lock()
	r.absent = true
	r.mu.Unlock()
}
