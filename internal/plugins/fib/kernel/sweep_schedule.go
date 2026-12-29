// Design: docs/architecture/fib/README.md -- one stale sweep for each network instance
// Overview: fibkernel.go -- waitAndSweepStale runs the sweeps this schedule plans

package fibkernel

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// instanceSweep is the stale sweep one network instance still owes.
type instanceSweep struct {
	instance string
	// stale holds the routes startup found in the tables this sweep covers. An
	// instance with none is kept too: the labels wait for every instance.
	stale    map[routeKey]string
	deadline time.Time
	// deferred records that a selection-deferred of this instance arrived. A
	// completion after it is the end of a wait for neighbors. A completion with
	// none before it ends the wait BGP noted before it knew whether any
	// neighbor of the instance restarts.
	deferred bool
	// signaled records that any event of this instance arrived, so the note
	// BGP left before this plugin listened is out of date.
	signaled bool
}

// sweepSchedule keeps one sweep deadline for each network instance.
//
// The event handlers move the deadlines themselves, in the order the events
// arrive, and only then wake the goroutine that sweeps. So no event is lost
// when several instances speak at once, and nothing queues: the state is one
// entry for each configured instance. Safe for concurrent use.
type sweepSchedule struct {
	clock      clock.Clock
	sweepDelay time.Duration
	// earliest is sweep-delay after this plugin started, the time a sweep runs
	// for an instance BGP waits for nothing in.
	earliest time.Time
	wake     chan struct{}

	mu   sync.Mutex
	owed map[string]*instanceSweep
}

// newSweepSchedule shares the stale routes out between the configured
// instances, each due at sweep-delay. A table of no configured instance goes
// with the default one: no protocol installs there again, so nothing else
// would ever remove its routes.
func newSweepSchedule(c clock.Clock, instances *networkinstance.Registry, stale map[routeKey]string, sweepDelay time.Duration) *sweepSchedule {
	s := &sweepSchedule{
		clock:      c,
		sweepDelay: sweepDelay,
		earliest:   c.Now().Add(sweepDelay),
		wake:       make(chan struct{}, 1),
		owed:       make(map[string]*instanceSweep),
	}
	owners := make(map[uint32]*instanceSweep)
	configured := instances.Instances()
	for i := range configured {
		sweep := &instanceSweep{
			instance: configured[i].Name,
			stale:    make(map[routeKey]string),
			deadline: s.earliest,
		}
		s.owed[sweep.instance] = sweep
		owners[configured[i].TableID] = sweep
	}
	for key, nextHop := range stale {
		owner, configuredTable := owners[key.table]
		if !configuredTable {
			owner = s.owed[networkinstance.DefaultName]
		}
		owner.stale[key] = nextHop
	}
	return s
}

// readNotes holds each instance BGP recorded as deferred before this plugin
// listened. The caller MUST have subscribed first: an event that arrived since
// says more than the note, and wins.
func (s *sweepSchedule) readNotes() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, sweep := range s.owed {
		if sweep.signaled {
			continue
		}
		if noted := ribevents.ActiveSelectionDeferralInInstance(name); noted > 0 {
			sweep.deadline = s.earliest.Add(noted)
		}
	}
}

// selectionDeferred holds the instance of ev for the bound it carries. The
// bound can be longer than the wait of the instance's own neighbors, because
// an instance that imports routes waits for the ones it imports from.
func (s *sweepSchedule) selectionDeferred(ev *ribevents.SelectionDeferredEvent) {
	if ev == nil {
		return
	}
	if ev.MaxDelay <= 0 {
		return
	}
	s.mu.Lock()
	if sweep := s.owedByLocked(ev.NetworkInstance); sweep != nil {
		sweep.deferred = true
		sweep.signaled = true
		sweep.deadline = s.clock.Now().Add(ev.MaxDelay + s.sweepDelay)
	}
	s.mu.Unlock()
	s.signal()
}

// selectionComplete makes the instance of ev due. An instance that waited for
// no neighbor is due no earlier than sweep-delay after the start: its other
// protocols have that long to announce their routes again, as on a router with
// no BGP.
func (s *sweepSchedule) selectionComplete(ev *ribevents.SelectionCompleteEvent) {
	if ev == nil {
		return
	}
	s.mu.Lock()
	if sweep := s.owedByLocked(ev.NetworkInstance); sweep != nil {
		sweep.signaled = true
		sweep.deadline = s.earliest
		if sweep.deferred {
			sweep.deadline = s.clock.Now()
		}
	}
	s.mu.Unlock()
	s.signal()
}

// owedByLocked answers the sweep an instance still owes, nil when it was swept
// or is not configured. An empty name is the default instance. Caller MUST hold
// s.mu.
func (s *sweepSchedule) owedByLocked(instance string) *instanceSweep {
	return s.owed[cmp.Or(instance, networkinstance.DefaultName)]
}

// signal wakes the goroutine that sweeps. It never blocks: one pending wake is
// enough, because the goroutine reads every deadline when it wakes.
func (s *sweepSchedule) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// takeDue hands out each sweep whose deadline has passed, sorted by instance
// name, and forgets it. It answers the next deadline too, and false when no
// instance owes a sweep any more.
func (s *sweepSchedule) takeDue() (due []*instanceSweep, next time.Time, waiting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	for name, sweep := range s.owed {
		if !sweep.deadline.After(now) {
			due = append(due, sweep)
			delete(s.owed, name)
			continue
		}
		if !waiting || sweep.deadline.Before(next) {
			next = sweep.deadline
		}
		waiting = true
	}
	slices.SortFunc(due, func(a, b *instanceSweep) int { return cmp.Compare(a.instance, b.instance) })
	return due, next, waiting
}
