// Design: docs/plugin-development/metrics.md — subjects: every metric of an object, for as long as the object exists
// Overview: metrics.go — metric collection interfaces
// Detail: subject_declare.go — what an owner declares, and each refusal
// Detail: subject_objects.go — when an object comes and when it goes
// Detail: subject_number.go — handles of numbers, and how a raw total is counted
// Detail: subject_scrape.go — the one collector of all subjects
// Detail: subject_owner.go — what happens to the objects when their owner dies or is removed
// Detail: subject_sent.go — the objects that a plugin in its own process sends
// Detail: subject_publish.go — what such a process reads to send its objects

package metrics

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/ze-software/ze/internal/core/clock"
)

// objectLabelsMax is how many labels can name one object. It keeps ObjectName
// a value of fixed size, so finding an object allocates nothing.
const objectLabelsMax = 6

// ObjectName names one object of a subject: the values of the labels that the
// subject declares, in their order. An empty value is a label that the object
// does not have, and no line shows it. The first value MUST NOT be empty, and a
// place after the declared labels MUST be empty. The zero name is the one
// object of a target that exists once, such as Ze itself.
type ObjectName [objectLabelsMax]string

// printable returns the name as the scrape can show it. A device of the kernel
// can have any octets as its name, and one label that is not UTF-8 makes the
// Prometheus client refuse the whole scrape.
func (name ObjectName) printable() ObjectName {
	for i := range name {
		name[i] = strings.ToValidUTF8(name[i], "\uFFFD")
	}
	return name
}

// Use says how the configuration uses a subject on one object. The order is
// from low to high. The zero value is Unspecified: no caller may give it, and
// inside this package it says that a part does not have the object.
type Use uint8

const (
	UseUnspecified Use = iota
	// UseOff is an optional feature that the object does not use. It has the
	// state "not-configured" and no numbers.
	UseOff
	// UseDisabled is a feature that the configuration has and turns off.
	UseDisabled
	// UseOn is a feature that the configuration asks for, whether it runs or not.
	UseOn
)

// ObjectUse is one object of a list that an owner gives to a subject.
type ObjectUse struct {
	Name ObjectName
	Use  Use
}

// State is the place of a state in SubjectDeclaration.States, from 0. An owner
// names its places with constants and uses them as the keys of that list, so a
// place and its word cannot part.
type State int

// stateAbsent is the place of a state that the subject does not declare.
const stateAbsent State = -1

// objectPart says who knows that an object exists. The configuration writes
// only the first part. The listing of the system and its link events write only
// the second.
type objectPart uint8

const (
	partConfigured objectPart = iota
	partDevice
	objectParts
)

// Subject is one "about" of one target, such as the DHCP of an interface. Its
// objects have every state and every number from the moment that they exist.
// Only MustDeclareSubject makes one. Safe for concurrent use.
type Subject struct {
	// What the owner declared. Nothing changes it.
	target   string
	about    string
	owner    string
	labels   []string
	states   []string
	freshFor time.Duration
	numbers  []numberForm

	// declaredBy is the plugin whose own process declared the subject, and empty
	// for a subject that this program declares.
	declaredBy string

	// The places of the three states that this package sets itself.
	notConfigured State
	disabled      State
	unreadable    State

	// What the lines of all objects share.
	clock        clock.Clock
	aboutLabel   *dto.LabelPair
	stateDesc    *prometheus.Desc
	stateDetails [][]*dto.LabelPair // one for each state
	cellForms    []cellForm         // one for each number and option
	cellDetails  [][]*dto.LabelPair // the same places as cellForms
	cellPlaces   map[string]int     // by sentNumberKey

	// names are the names of the scrape that the subject uses. Guarded by
	// subjectSet.mu.
	names map[string]subjectName
	// evicted says that Ze itself took a name of the subject, which shows
	// nothing since then.
	evicted atomic.Bool

	mu       sync.Mutex
	objects  map[ObjectName]*object
	changes  uint64    // raised by each change that makes a running listing old
	lives    uint64    // the last value of object.life and object.numbersLife
	polledAt time.Time // when the last listing that worked ended
	complete bool
	replaced uint64 // see Replaced

	// What plugins in their own process sent, apart from objects.
	sent         map[ObjectName]*sentObject
	sentComplete map[string]struct{} // the plugins that said "complete"
}

// object is one object of a subject. Its fields are guarded by Subject.mu,
// apart from what a cell and start hold.
type object struct {
	name        ObjectName
	uses        [objectParts]Use // UseUnspecified: this part does not have it
	given       Use              // only inside Subject.reconcile
	state       State
	stateLabels [][]*dto.LabelPair
	cells       []cell // nil while the use is off
	cellLabels  [][]*dto.LabelPair
	device      Device
	life        uint64        // tells the object from one that had the name before
	numbersLife uint64        // tells its numbers from those that it had before
	start       atomic.Uint64 // raised when the readings come from another device
}

// use is how the subject is used on the object: the higher of its two parts.
func (o *object) use() Use {
	return max(o.uses[partConfigured], o.uses[partDevice])
}

// subjectSet holds the subjects of one process, and decides which names are
// theirs. Its lock is taken under the lock of a PrometheusRegistry, so nothing
// that holds it may call a registry.
type subjectSet struct {
	clock clock.Clock

	// sentMu is held for the whole of a message of a plugin in its own process,
	// and for each step on what it sent. It is taken before mu and before the
	// lock of a Subject. Nothing that holds it may call a registry.
	sentMu sync.RWMutex
	blocks map[string]*sentBlock // by the name of the plugin in the configuration

	mu       sync.Mutex
	subjects []*Subject
	names    map[string]subjectName
	rawNames map[string]struct{} // taken by a metric outside the subjects
}

func newSubjectSet(source clock.Clock) *subjectSet {
	return &subjectSet{
		clock:    source,
		names:    make(map[string]subjectName),
		rawNames: make(map[string]struct{}),
		blocks:   make(map[string]*sentBlock),
	}
}

// processSubjects holds every subject that this process declares. It is filled
// when the program starts, before any registry exists.
var processSubjects = newSubjectSet(clock.RealClock{})

// list returns the subjects declared so far.
func (set *subjectSet) list() []*Subject {
	set.mu.Lock()
	defer set.mu.Unlock()
	// What joins is appended, and what leaves makes a new slice, so the elements
	// of this one do not change.
	return set.subjects
}

// SetState says which state holds for the object. It answers false when the
// object is not there, and then nothing changed: a late answer about an object
// that left does not bring it back.
//
// The state of an object that is off or disabled comes from the configuration,
// so SetState leaves it as it is and answers true. For the same reason the
// states "not-configured" and "disabled" cannot be set here: an owner gives the
// use instead. Setting one of them, or a place outside the list, is a defect of
// Ze and panics. It allocates nothing.
func (s *Subject) SetState(name ObjectName, state State) bool {
	s.checkState(state)
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.objects[name.printable()]
	if o == nil {
		return false
	}
	if o.use() == UseOn {
		o.state = state
	}
	return true
}

func (s *Subject) checkState(state State) {
	if state < 0 {
		panic("BUG: metrics: the place of a state is below 0: " + s.title())
	}
	if int(state) >= len(s.states) {
		panic("BUG: metrics: the place of a state is after the last state: " + s.title())
	}
	if state == s.notConfigured {
		panic("BUG: metrics: the state not-configured is set, and only the use of an object gives it: " + s.title())
	}
	if state == s.disabled {
		panic("BUG: metrics: the state disabled is set, and only the use of an object gives it: " + s.title())
	}
}

// MarkUnreadable says that nobody can tell the state of any object now: each
// one that is on becomes unreadable. The numbers keep their last value. An
// owner calls it when a listing failed.
func (s *Subject) MarkUnreadable() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.markUnreadable()
}

// markUnreadable MUST be called with s.mu held.
func (s *Subject) markUnreadable() {
	for _, o := range s.objects {
		if o.use() == UseOn {
			o.state = s.unreadable
		}
	}
}

// Complete reports whether the owner has given every object that its
// configuration names, by a first Reconcile. Before that, a subject without an
// object can be one whose owner has not spoken yet. A plugin in its own process
// says it with its message. It stays true when the owner dies, and goes with
// RemoveSubjectObjects or RemoveSentObjects.
func (s *Subject) Complete() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.complete {
		return true
	}
	return len(s.sentComplete) > 0
}

// Replaced counts how often the process manager took the objects away or put
// back those of before. Every handle from before another value does nothing, so
// an owner that keeps handles for long compares it and takes them again.
func (s *Subject) Replaced() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.replaced
}

// title names the subject in the text of a panic.
func (s *Subject) title() string {
	return "subject \"" + s.about + "\" of target \"" + s.target + "\""
}
