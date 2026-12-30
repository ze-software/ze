// Design: docs/architecture/fib/README.md -- one stale sweep for each network instance
// Overview: fibkernel.go -- waitAndSweepStale runs the sweeps this schedule plans

package fibkernel

import (
	"cmp"
	"slices"
	"sync"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
)

const (
	// sweepReplayRetry is how long a replay request stays unanswered before it is
	// sent again. The system RIB refuses one when its queue is full, and one that
	// restarts forgets it. A request sent again while the first is being answered
	// costs one more replay.
	sweepReplayRetry = 30 * time.Second
	// sweepReplayWait bounds the wait for the answer. The system RIB can pass a
	// whole table on twice before it answers, once as changes and once as the
	// replay, and each pass takes as long as the kernel needs for it.
	sweepReplayWait = 5 * time.Minute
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
	// none before it ends a wait BGP noted. Either BGP then had nothing to wait
	// for, or this plugin started during the wait and missed the event.
	deferred bool
	// signaled records that any event of this instance arrived, so the note
	// BGP left before this plugin listened is out of date.
	signaled bool
	// awaiting records that BGP finished its selection here, and that the
	// system RIB has not said yet that it passed the selected routes on. token
	// is the replay request whose answer says so, zero until it is sent.
	awaiting bool
	token    uint64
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
	// earliest is sweep-delay after this plugin started. An instance no
	// selection-deferred arrived for is never swept before it.
	earliest time.Time
	wake     chan struct{}

	mu   sync.Mutex
	owed map[string]*instanceSweep
	// request is the token of the one replay request that runs, zero when none
	// does, and asked is when it was last sent.
	request uint64
	asked   time.Time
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
		sweep.awaiting = false
		sweep.token = 0
		sweep.deadline = s.clock.Now().Add(ev.MaxDelay + s.sweepDelay)
	}
	s.mu.Unlock()
	s.signal()
}

// selectionComplete makes the instance of ev wait for the routes BGP selected
// in it. They reach this plugin through the system RIB, on another goroutine or
// from another process, so they can come after ev. The answer to a replay
// request that is sent after ev says that they were passed on (replayDue,
// replayComplete).
//
// BGP's start hook hears ev first, because it subscribed first, and it has taken
// the stale routes out of the Loc-RIB when this runs (retainedroutes, wait.release).
// So the answer also covers the route of another protocol that takes the place of
// one BGP did not select again.
//
// RFC 4724 Section 4.1: "After the BGP speaker performs route selection, the
// forwarding state of the speaker MUST be updated and any previously marked
// stale information MUST be removed."
//
// An ev with no selection-deferred before it waits for that answer too. This
// plugin can have started during the wait, after a restart or a respawn, and then
// nothing says that the selected routes were passed on. Such an instance is due no
// earlier than sweep-delay after the start (dueLocked).
func (s *sweepSchedule) selectionComplete(ev *ribevents.SelectionCompleteEvent) {
	if ev == nil {
		return
	}
	s.mu.Lock()
	if sweep := s.owedByLocked(ev.NetworkInstance); sweep != nil {
		sweep.signaled = true
		if !sweep.awaiting {
			sweep.awaiting = true
			sweep.deadline = s.dueLocked(sweep, s.clock.Now().Add(sweepReplayWait))
		}
	}
	s.mu.Unlock()
	s.signal()
}

// dueLocked answers when sweep is due if nothing but the time at holds it. An
// instance no selection-deferred arrived for is due no earlier than sweep-delay
// after the start: its other protocols have that long to announce their routes
// again, as on a router with no BGP. Caller MUST hold s.mu.
func (s *sweepSchedule) dueLocked(sweep *instanceSweep, at time.Time) time.Time {
	if sweep.deferred {
		return at
	}
	if at.Before(s.earliest) {
		return s.earliest
	}
	return at
}

// replayDue answers the token of the replay request to send now, zero when none
// is due, and when to look again, the zero time when no instance waits for an
// answer.
//
// One request runs at a time and serves every instance that waits when it is
// first sent. An instance that completes later needs the next request, because
// the replay can have started before. So the queue of the system RIB holds one
// entry of this plugin, however many instances there are.
func (s *sweepSchedule) replayDue() (token uint64, next time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var waiting []*instanceSweep
	for _, sweep := range s.owed {
		if sweep.awaiting {
			waiting = append(waiting, sweep)
		}
	}
	if len(waiting) == 0 {
		s.request = 0
		return 0, time.Time{}
	}
	now := s.clock.Now()
	if s.request == 0 {
		s.request = sysribevents.NewReplayToken()
		for _, sweep := range waiting {
			sweep.token = s.request
		}
		s.asked = now
		return s.request, now.Add(sweepReplayRetry)
	}
	if again := s.asked.Add(sweepReplayRetry); again.After(now) {
		return 0, again
	}
	s.asked = now
	return s.request, now.Add(sweepReplayRetry)
}

// replayComplete makes the instances due that the answered request served. An
// answer to another writer, or to an earlier request, changes nothing.
func (s *sweepSchedule) replayComplete(answer *replay.Request) {
	if answer == nil {
		return
	}
	if !replay.IsReplay(answer.ReplayID) {
		return
	}
	s.mu.Lock()
	if answer.ReplayID != s.request {
		s.mu.Unlock()
		return
	}
	s.request = 0
	for _, sweep := range s.owed {
		if sweep.token == answer.ReplayID {
			sweep.awaiting = false
			sweep.deadline = s.dueLocked(sweep, s.clock.Now())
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
