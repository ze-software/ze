// Design: docs/architecture/fib/README.md -- one stale sweep for each network instance

// Package stalesweep plans when a FIB writer removes the routes that a previous
// run left in its data plane. BGP finishes its route selection in one network
// instance before another (RFC 4724 Section 4.1), so each instance has a
// deadline of its own.
//
// The package holds the plan and nothing of a data plane. A writer gives it one
// callback for each thing the plan asks for (Config), and drives it from the one
// goroutine that programs its routes:
//
//	schedule := stalesweep.New(&config)
//	defer schedule.Close()
//	for ctx.Err() == nil && schedule.Step() {
//		select {
//		case <-ctx.Done():
//		case <-schedule.Wake():
//		}
//	}
package stalesweep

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
	"github.com/ze-software/ze/pkg/ze"
)

const (
	// ReplayRetry is how long a replay request stays unanswered before it is
	// sent again. The system RIB refuses one when its queue is full, and one that
	// restarts forgets it. A request sent again while the first is being answered
	// costs one more replay.
	ReplayRetry = 30 * time.Second
	// ReplayWait bounds the wait for the answer. The system RIB can pass a
	// whole table on twice before it answers, once as changes and once as the
	// replay, and each pass takes as long as the data plane needs for it.
	ReplayWait = 5 * time.Minute
)

// Due is one sweep to carry out now.
type Due struct {
	// Instance names the network instance whose stale routes go.
	Instance string
	// Unanswered says that the system RIB did not answer within ReplayWait, so
	// a selected route may not have reached the writer yet.
	Unanswered bool
}

// Opening is the replay request a writer sends as it starts, whatever BGP does.
// The zero value sends none. An instance BGP says nothing of is not swept before
// the answer, or before ReplayWait without one: until then nothing says that the
// routes selected before this writer started have reached it.
type Opening struct {
	// Token is the token of the request, from sysribevents.NewReplayToken.
	Token uint64
	// Answered is called once, when the answer came and Settle returned true.
	Answered func()
}

// Config is what a writer gives New. Every callback runs in Step, on the
// goroutine that calls it.
type Config struct {
	Clock clock.Clock
	// Bus carries the events of BGP and of the system RIB. Without one, the
	// sweep delay alone times each sweep.
	Bus       ze.EventBus
	Instances *networkinstance.Registry
	// SweepDelay is how long after the start an instance is swept when BGP says
	// nothing of it. An Opening can make it later.
	SweepDelay time.Duration
	Opening    Opening

	// Ask sends one replay request to the system RIB. One that fails is asked
	// again after ReplayRetry.
	Ask func(token uint64)
	// Sweep removes the stale routes of one instance.
	Sweep func(due Due)
	// SweepShared removes what belongs to no single instance. It is called
	// once, after the last Sweep.
	SweepShared func()
	// Settle, when not nil, programs every route that has reached the writer.
	// It is called before Answered and before each round of sweeps, so that no
	// route still queued is swept. False ends the schedule: nothing is swept.
	Settle func() bool
	// Arriving, when not nil, says whether a part of a replay came since it was
	// last called. A request is not sent again while its answer arrives.
	Arriving func() bool
}

// instanceSweep is the stale sweep one network instance still owes.
type instanceSweep struct {
	instance string
	deadline time.Time
	// deferred records that a selection-deferred of this instance arrived. A
	// completion after it is the end of a wait for neighbors. A completion with
	// none before it ends a wait BGP noted. Either BGP then had nothing to wait
	// for, or this writer started during the wait and missed the event.
	deferred bool
	// signaled records that any event of this instance arrived, so the note
	// BGP left before this writer listened is out of date.
	signaled bool
	// awaiting records that BGP finished its selection here, and that the
	// system RIB has not said yet that it passed the selected routes on. token
	// is the replay request whose answer says so, zero until it is sent.
	awaiting bool
	token    uint64
	// held records that BGP said nothing here, and that the sweep waits for the
	// answer to the opening request (Opening).
	held bool
}

// Schedule keeps one sweep deadline for each network instance.
//
// The event handlers move the deadlines themselves, in the order the events
// arrive, and only then wake the goroutine that sweeps. So no event is lost
// when several instances speak at once, and nothing queues: the state is one
// entry for each configured instance.
//
// Step and Close MUST be called from one goroutine. The events may arrive on
// any other.
type Schedule struct {
	config Config
	// earliest is SweepDelay after the start. An instance no selection-deferred
	// arrived for is never swept before it.
	earliest time.Time
	// owners names the configured instance of each route table.
	owners map[uint32]string
	wake   chan struct{}

	// timer, unsubscribe and sharedSwept belong to the goroutine of Step.
	timer       clock.Timer
	unsubscribe []func()
	sharedSwept bool

	mu   sync.Mutex
	owed map[string]*instanceSweep
	// request is the token of the one replay request that runs, zero when none
	// does, and asked is when it was last sent.
	request uint64
	asked   time.Time
	// opening records that the opening request is not answered yet, and
	// answered that its answer came and Step has not acted on it.
	opening  bool
	answered bool
}

// New starts a schedule: each configured instance is due at SweepDelay, unless
// BGP noted a wait for it or the writer has an Opening. The instances are read
// once, here. Every event that arrives after New returned is heard. The caller
// MUST call Close after.
func New(config *Config) *Schedule {
	now := config.Clock.Now()
	s := &Schedule{
		config:   *config,
		earliest: now.Add(config.SweepDelay),
		owners:   make(map[uint32]string),
		wake:     make(chan struct{}, 1),
		owed:     make(map[string]*instanceSweep),
		opening:  config.Opening.Token != 0,
	}
	configured := config.Instances.Instances()
	for i := range configured {
		sweep := &instanceSweep{instance: configured[i].Name, deadline: s.earliest}
		if s.opening {
			sweep.held = true
			sweep.deadline = s.dueLocked(sweep, now.Add(ReplayWait))
		}
		s.owed[sweep.instance] = sweep
		s.owners[configured[i].TableID] = sweep.instance
	}
	if bus := config.Bus; bus != nil {
		s.unsubscribe = []func(){
			ribevents.SelectionDeferred.Subscribe(bus, s.selectionDeferred),
			ribevents.SelectionComplete.Subscribe(bus, s.selectionComplete),
			sysribevents.ReplayComplete.Subscribe(bus, s.replayComplete),
		}
	}
	// BGP can note a wait before this writer listens: its start hook does so before
	// any plugin starts, and bgp-rib does so when bgp:deferral-bound arms its hold,
	// which can be before a restart of this writer. Reading the notes after
	// Subscribe guarantees that a wait is seen in its note or in its event.
	s.readNotes()
	return s
}

// Close stops listening. It MUST be called after New, by the goroutine of Step.
func (s *Schedule) Close() {
	if s.timer != nil {
		s.timer.Stop()
	}
	for _, unsubscribe := range s.unsubscribe {
		unsubscribe()
	}
}

// Wake receives when Step has to be called again.
func (s *Schedule) Wake() <-chan struct{} { return s.wake }

// InstanceOf names the network instance whose sweep covers a route table. A
// table of no configured instance goes with the default one: no protocol
// installs there again, so nothing else would ever remove its routes. Safe for
// concurrent use.
func (s *Schedule) InstanceOf(table uint32) string {
	if instance, configured := s.owners[table]; configured {
		return instance
	}
	return networkinstance.DefaultName
}

// Step carries out everything that is due now, and plans the next wake. It
// answers whether anything is left: after false it need not be called again.
func (s *Schedule) Step() bool {
	if s.timer != nil {
		s.timer.Stop()
	}
	answered := s.takeAnswered()
	due, next, waiting := s.takeDue()
	if !s.settle(answered, due) {
		return false
	}
	if answered && s.config.Opening.Answered != nil {
		s.config.Opening.Answered()
	}
	for i := range due {
		s.config.Sweep(Due{Instance: due[i].instance, Unanswered: due[i].awaiting || due[i].held})
	}
	if !waiting && !s.sharedSwept {
		s.sharedSwept = true
		s.config.SweepShared()
	}

	token, again := s.replayDue()
	if token != 0 {
		s.config.Ask(token)
	}
	if !waiting {
		if again.IsZero() {
			return false
		}
		next = again
	}
	if !again.IsZero() && again.Before(next) {
		next = again
	}
	s.timer = s.config.Clock.AfterFunc(next.Sub(s.config.Clock.Now()), s.signal)
	return true
}

// settle lets the writer program what has reached it, when this step acts on
// what the writer holds. It MUST run after the step took what is due: a route
// that came before an answer is then never swept by it.
func (s *Schedule) settle(answered bool, due []*instanceSweep) bool {
	if s.config.Settle == nil {
		return true
	}
	if !answered && len(due) == 0 {
		return true
	}
	return s.config.Settle()
}

// readNotes holds each instance BGP recorded as deferred before this writer
// listened. The caller MUST have subscribed first: an event that arrived since
// says more than the note, and wins.
func (s *Schedule) readNotes() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, sweep := range s.owed {
		if sweep.signaled {
			continue
		}
		if noted := ribevents.ActiveSelectionDeferralInInstance(name); noted > 0 {
			sweep.held = false
			sweep.deadline = s.earliest.Add(noted)
		}
	}
}

// selectionDeferred holds the instance of ev for the bound it carries. The
// bound can be longer than the wait of the instance's own neighbors, because
// an instance that imports routes waits for the ones it imports from.
func (s *Schedule) selectionDeferred(ev *ribevents.SelectionDeferredEvent) {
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
		sweep.held = false
		sweep.awaiting = false
		sweep.token = 0
		sweep.deadline = s.config.Clock.Now().Add(ev.MaxDelay + s.config.SweepDelay)
	}
	s.mu.Unlock()
	s.signal()
}

// selectionComplete makes the instance of ev wait for the routes BGP selected
// in it. They reach the writer through the system RIB, on another goroutine or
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
// writer can have started during the wait, after a restart or a respawn, and then
// nothing says that the selected routes were passed on. Such an instance is due no
// earlier than SweepDelay after the start (dueLocked).
func (s *Schedule) selectionComplete(ev *ribevents.SelectionCompleteEvent) {
	if ev == nil {
		return
	}
	s.mu.Lock()
	if sweep := s.owedByLocked(ev.NetworkInstance); sweep != nil {
		sweep.signaled = true
		sweep.held = false
		if !sweep.awaiting {
			sweep.awaiting = true
			sweep.deadline = s.dueLocked(sweep, s.config.Clock.Now().Add(ReplayWait))
		}
	}
	s.mu.Unlock()
	s.signal()
}

// dueLocked answers when sweep is due if nothing but the time at holds it. An
// instance no selection-deferred arrived for is due no earlier than SweepDelay
// after the start: its other protocols have that long to announce their routes
// again, as on a router with no BGP. Caller MUST hold s.mu, except in New.
func (s *Schedule) dueLocked(sweep *instanceSweep, at time.Time) time.Time {
	if sweep.deferred {
		return at
	}
	if at.Before(s.earliest) {
		return s.earliest
	}
	return at
}

// replayDue answers the token of the replay request to send now, zero when none
// is due, and when to look again, the zero time when nothing waits for an
// answer.
//
// One request runs at a time and serves every instance that waits when it is
// first sent. An instance that completes later needs the next request, because
// the replay can have started before. So the queue of the system RIB holds one
// entry of this writer, however many instances there are. The opening request is
// the first of them.
func (s *Schedule) replayDue() (token uint64, next time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var waiting []*instanceSweep
	for _, sweep := range s.owed {
		if sweep.awaiting {
			waiting = append(waiting, sweep)
		}
	}
	if len(waiting) == 0 && !s.opening {
		s.request = 0
		return 0, time.Time{}
	}
	now := s.config.Clock.Now()
	if s.request == 0 {
		if s.opening {
			s.request = s.config.Opening.Token
		} else {
			s.request = sysribevents.NewReplayToken()
		}
		for _, sweep := range waiting {
			sweep.token = s.request
		}
		s.asked = now
		return s.request, now.Add(ReplayRetry)
	}
	if again := s.asked.Add(ReplayRetry); again.After(now) {
		return 0, again
	}
	s.asked = now
	if s.config.Arriving != nil && s.config.Arriving() {
		return 0, now.Add(ReplayRetry)
	}
	return s.request, now.Add(ReplayRetry)
}

// replayComplete makes the instances due that the answered request served. An
// answer to another writer, or to an earlier request, changes nothing.
func (s *Schedule) replayComplete(answer *replay.Request) {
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
	if s.opening {
		s.opening = false
		s.answered = true
	}
	for _, sweep := range s.owed {
		if sweep.token == answer.ReplayID {
			sweep.awaiting = false
			sweep.deadline = s.dueLocked(sweep, s.config.Clock.Now())
			continue
		}
		if sweep.held {
			sweep.held = false
			sweep.deadline = s.dueLocked(sweep, s.config.Clock.Now())
		}
	}
	s.mu.Unlock()
	s.signal()
}

// takeAnswered answers once that the opening request was answered.
func (s *Schedule) takeAnswered() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	answered := s.answered
	s.answered = false
	return answered
}

// owedByLocked answers the sweep an instance still owes, nil when it was swept
// or is not configured. An empty name is the default instance. Caller MUST hold
// s.mu.
func (s *Schedule) owedByLocked(instance string) *instanceSweep {
	return s.owed[cmp.Or(instance, networkinstance.DefaultName)]
}

// signal wakes the goroutine that sweeps. It never blocks: one pending wake is
// enough, because the goroutine reads every deadline when it wakes.
func (s *Schedule) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// takeDue hands out each sweep whose deadline has passed, sorted by instance
// name, and forgets it. It answers the next deadline too, and false when no
// instance owes a sweep any more.
func (s *Schedule) takeDue() (due []*instanceSweep, next time.Time, waiting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.config.Clock.Now()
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
