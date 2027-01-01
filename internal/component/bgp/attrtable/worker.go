// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value is not freed at once
// Overview: group.go -- the tables that the worker serves

package attrtable

import (
	"errors"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
)

// longReadAfter is how long one read may keep the epoch from moving, while a
// queue is too long, before the worker reports it.
const longReadAfter = 30 * time.Second

// ErrWorkerRunning is returned for a second worker of one group.
var ErrWorkerRunning = errors.New("the attribute tables of this process have a worker already")

// LongRead describes readers that keep released values from being freed.
type LongRead struct {
	Kinds   []ReaderKind
	Waiting int // entries in all queues
}

// WorkerConfig is what a plugin gives its worker. Each field MUST be set. The
// worker calls both functions from its own goroutine. They MUST NOT stop it, and
// they MUST NOT wait without a limit: until they return, the worker shortens no
// queue, and Stop does not return.
type WorkerConfig struct {
	Clock clock.Clock
	// LongRead is called once for a read that is marked for longReadAfter while
	// a queue is too long.
	LongRead func(LongRead)
	// LongReadEnded is called when what LongRead reported is over, and when the
	// worker stops.
	LongReadEnded func()
}

// Worker shortens the queues of one group that are longer than queueRest. It
// sleeps until a release makes one so, or until a read ends that it waits for.
type Worker struct {
	group *Group
	conf  WorkerConfig
	stop  chan struct{}
	// wake holds one wake, for a worker that is busy. The worker makes it, because a
	// group lasts as long as the process: a goroutine that waits on a channel from
	// outside a testing/synctest bubble never counts as waiting in it.
	wake chan struct{}
	done sync.WaitGroup
	once sync.Once

	// The rest belongs to the goroutine.
	watching  bool
	held      uint64    // the epoch that could not move
	heldSince time.Time // when the worker found it so
	timer     clock.Timer
	reported  bool
}

// StartWorker starts the one worker of the group. It looks at every queue once
// before it sleeps. The caller MUST call Stop on the result, after the last
// release it wants the worker to see.
func (g *Group) StartWorker(conf WorkerConfig) (*Worker, error) {
	if !g.working.CompareAndSwap(false, true) {
		return nil, ErrWorkerRunning
	}
	w := &Worker{group: g, conf: conf, stop: make(chan struct{}), wake: make(chan struct{}, 1)}
	g.worker.Store(w) // before the first look at the queues
	w.done.Go(w.run)
	return w, nil
}

// Stop ends the worker and waits for it. What waits in the queues stays there.
// Safe to call more than once.
func (w *Worker) Stop() {
	w.once.Do(func() {
		close(w.stop)
		w.done.Wait()
		w.group.worker.Store(nil)
		w.group.working.Store(false)
	})
}

// run is the worker. It ends when Stop is called.
func (w *Worker) run() {
	defer w.restOver()
	for {
		w.work()
		select {
		case <-w.stop:
			return
		case <-w.wake:
		}
	}
}

// work goes round the queues until each is at its length, or until a reader
// keeps every item that is left.
func (w *Worker) work() {
	g := w.group
	if g.resting.Load() {
		// Nothing to do for the releases until the epoch can move.
		if came, epoch := g.move(); came == epochHeld {
			w.watch(epoch)
			return
		}
		w.restOver()
	}
	// Each round but the last takes a turn or moves the epoch.
	for !w.stopped() {
		g.stops.at(stepWorkerRound)
		// Cleared before the scan: a release that comes after it says so again,
		// and one that came before it is found.
		g.long.Store(false)
		taken, _, long := g.round(queueRest)
		if !long {
			return
		}
		// Said again before the look at the counters: a read that ends after
		// that look finds it, and wakes the worker.
		g.long.Store(true)
		came, epoch := g.move()
		if came != epochHeld {
			w.watchOver()
			continue
		}
		if taken > 0 {
			continue
		}
		g.stops.at(stepWorkerFoundRead)
		g.resting.Store(true)
		w.watch(epoch)
		g.stops.at(stepWorkerRests)
		return
	}
}

func (w *Worker) stopped() bool {
	select {
	case <-w.stop:
		return true
	default:
		return false
	}
}

// restOver ends the wait for a read.
func (w *Worker) restOver() {
	w.group.resting.Store(false)
	w.watchOver()
}

// watch remembers since when epoch could not move, and reports the readers once
// that is too long. One epoch that stands still for that time means that one
// reader was marked for all of it, because a later one counts in a later epoch.
func (w *Worker) watch(epoch uint64) {
	now := w.conf.Clock.Now()
	if w.watching && w.held != epoch {
		w.watchOver()
	}
	if !w.watching {
		w.watching, w.held, w.heldSince = true, epoch, now
		w.timer = w.conf.Clock.AfterFunc(longReadAfter, w.group.poke)
		return
	}
	if w.reported {
		return
	}
	if now.Sub(w.heldSince) < longReadAfter {
		return
	}
	kinds := w.group.holders()
	if len(kinds) == 0 {
		return // it ended just now, and its end woke the worker again
	}
	w.reported = true
	w.conf.LongRead(LongRead{Kinds: kinds, Waiting: w.group.entries()})
}

// watchOver forgets the epoch that could not move, and takes the report back.
func (w *Worker) watchOver() {
	if !w.watching {
		return
	}
	w.timer.Stop()
	w.watching = false
	if w.reported {
		w.reported = false
		w.conf.LongReadEnded()
	}
}

// entries counts what waits in every queue.
func (g *Group) entries() int {
	g.mu.Lock()
	cores := g.cores
	g.mu.Unlock()
	total := 0
	for _, c := range cores {
		for i := range c.sections {
			s := &c.sections[i]
			s.mu.Lock()
			total += s.queue.length
			s.mu.Unlock()
		}
	}
	return total
}
