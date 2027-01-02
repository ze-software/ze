// Design: docs/plugin-development/metrics.md -- subjects of a plugin that runs in its own process
// Overview: metrics.go -- the publisher whose flush carries them
// Related: metrics_subject_types.go -- how a plugin outside Ze declares one
// Related: ../../../internal/core/metrics/subject_publish.go -- what is read of a subject
// Related: ../../../internal/component/plugin/server/dispatch_metrics_subjects.go -- the engine side

package sdk

import (
	"log/slog"
	"math"
	"slices"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// publishedSubject is a subject of this process with what the engine has of it.
// Each flush reads the subject and sends what differs, so the code that writes
// the subject does nothing for it. What the engine has changes only when it
// answers, so a flush that it did not take is sent again by itself. Guarded by
// MetricsPublisher.mu.
type publishedSubject struct {
	subject *metrics.Subject
	target  rpc.MetricSubject
	names   []*publishedName // the states first
	lines   []publishedLine  // by the place in ObjectReading.Numbers
	objects map[metrics.ObjectName]*publishedObject
	// complete says that the engine knows that this process has sent every
	// object. It is sent once in the life of the process.
	complete bool
	warned   bool   // the one WARN line for what cannot be sent
	round    uint64 // the flush that runs now
}

// publishedName is one name of a subject in the scrape.
type publishedName struct {
	decl     rpc.MetricDeclaration
	counter  bool
	declared bool
	refused  bool
}

// publishedLine is what the lines of a number have in common for all objects.
type publishedLine struct {
	name    *publishedName
	options []string
}

// lineProgress says what the engine has of one series.
type lineProgress uint8

const (
	lineUnsent  lineProgress = iota
	lineHeld                 // it has a place in the limits of the plugin
	lineSent                 // the engine has it, and it has a place
	lineRefused              // the engine refused it, and it is not sent again
)

// counts reports whether the series has a place in the limits of the plugin.
func (p lineProgress) counts() bool { return p == lineHeld || p == lineSent }

// publishedObject is one object as the engine has it.
type publishedObject struct {
	values      []string
	octets      int
	life        uint64
	round       uint64
	state       lineProgress
	stateValue  metrics.State
	numbersLife uint64
	numbers     []publishedNumber
	// left says that the object is gone here, and still there in the engine.
	left bool
	// deleteOwed says that the engine still has the object that had the name
	// before this one.
	deleteOwed bool
}

type publishedNumber struct {
	progress lineProgress
	octets   int
	value    float64
}

// statePlace is the place of the states in a sentItem. The numbers start at 0.
const statePlace = -1

// PublishSubjects makes the publisher send the subjects that owner declares in
// this process, those that come later included. It reports whether there is one
// now.
func (m *MetricsPublisher) PublishSubjects(owner string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.subjectOwners, owner) {
		m.subjectOwners = append(m.subjectOwners, owner)
	}
	wakeMetrics(m.declared)
	return len(metrics.SubjectsOwnedBy(owner)) > 0
}

// followSubjects MUST be called with m.mu held. It takes up each subject that is
// new. One that the message cannot carry is reported once and never sent.
func (m *MetricsPublisher) followSubjects() {
	for _, owner := range m.subjectOwners {
		for _, subject := range metrics.SubjectsOwnedBy(owner) {
			if slices.ContainsFunc(m.subjects, func(s *publishedSubject) bool { return s.subject == subject }) {
				continue
			}
			published := newPublishedSubject(subject)
			m.subjects = append(m.subjects, published)
			if reason := m.subjectRefusal(published); reason != "" {
				published.names[0].refused = true
				slog.Warn("plugin metrics: subject not forwarded to the engine",
					"target", published.target.Target, "about", published.target.About, "reason", reason)
				continue
			}
			m.subjectNames += len(published.names)
		}
	}
}

func newPublishedSubject(subject *metrics.Subject) *publishedSubject {
	form := subject.Form()
	published := &publishedSubject{
		subject: subject,
		target:  rpc.MetricSubject{Target: form.Target, About: form.About},
		objects: make(map[metrics.ObjectName]*publishedObject),
	}
	published.names = append(published.names, &publishedName{decl: rpc.MetricDeclaration{
		Name: form.StateName, About: form.About, Help: form.StateHelp,
		Kind: rpc.MetricStateVec, Labels: form.Labels, States: form.States,
	}})
	for i := range form.Numbers {
		number := &form.Numbers[i]
		labels := append(slices.Clone(form.Labels), number.Details...)
		name := &publishedName{counter: number.Counter, decl: rpc.MetricDeclaration{
			Name: number.Name, About: form.About, Help: number.Help,
			Kind: numberMetricKind(number.Counter, len(labels) > 0), Labels: labels,
		}}
		published.names = append(published.names, name)
		for _, options := range number.Lines {
			published.lines = append(published.lines, publishedLine{name: name, options: options})
		}
	}
	return published
}

func numberMetricKind(counter, labeled bool) rpc.MetricKind {
	if counter {
		if labeled {
			return rpc.MetricCounterVec
		}
		return rpc.MetricCounter
	}
	if labeled {
		return rpc.MetricGaugeVec
	}
	return rpc.MetricGauge
}

// subjectRefusal MUST be called with m.mu held. It answers why a subject cannot
// be sent, or empty when it can.
func (m *MetricsPublisher) subjectRefusal(s *publishedSubject) string {
	for _, name := range s.names {
		if err := rpc.ValidateMetricDeclaration(&name.decl); err != nil {
			return err.Error()
		}
		if err := metricDeclarationTransportError(&name.decl); err != nil {
			return err.Error()
		}
	}
	if len(m.families)+m.subjectNames+len(s.names) > rpc.MetricsDeclaredMax {
		return "the plugin declares more metrics than one plugin may"
	}
	return ""
}

// collectSubjects MUST be called with m.mu held. It adds to a flush what the
// engine does not have of the subjects.
func (m *MetricsPublisher) collectSubjects(in *rpc.MetricsPublishInput, sent *sentPublish, withUpdates bool) {
	m.followSubjects()
	for _, s := range m.subjects {
		if s.names[0].refused {
			continue // No number stands without the states of its subject.
		}
		for _, name := range s.names {
			if name.declared {
				continue
			}
			if name.refused {
				continue
			}
			in.Declare = append(in.Declare, name.decl)
			sent.declared = append(sent.declared, sentDeclaration{subject: s, name: name})
		}
		if !withUpdates {
			continue
		}
		reading := s.subject.Read()
		m.collectLeft(s, &reading, in, sent)
		for i := range reading.Objects {
			m.collectObject(s, &reading.Objects[i], in, sent)
		}
		if !reading.Complete {
			continue
		}
		if !s.complete {
			in.Complete = append(in.Complete, s.target)
			sent.complete = append(sent.complete, s)
		}
	}
}

// collectLeft MUST be called with m.mu held, before collectObject: what leaves
// makes room in the limits. An object that has the name of one that left is
// another one, and the engine drops the old one first.
func (m *MetricsPublisher) collectLeft(s *publishedSubject, reading *metrics.SubjectReading, in *rpc.MetricsPublishInput, sent *sentPublish) {
	s.round++
	for i := range reading.Objects {
		if o := s.objects[reading.Objects[i].Name]; o != nil {
			if o.life == reading.Objects[i].Life {
				o.round = s.round
			}
		}
	}
	for name, o := range s.objects {
		if o.round == s.round {
			if o.deleteOwed {
				sendDelete(s, name, o, in, sent)
			}
			continue
		}
		if !o.left {
			if o.state == lineSent {
				o.deleteOwed = true
			}
			m.releaseObject(o)
			o.left = true
		}
		if !o.deleteOwed {
			delete(s.objects, name)
			continue
		}
		sendDelete(s, name, o, in, sent)
	}
}

func sendDelete(s *publishedSubject, name metrics.ObjectName, o *publishedObject, in *rpc.MetricsPublishInput, sent *sentPublish) {
	in.Delete = append(in.Delete, rpc.MetricSeries{Name: s.names[0].decl.Name, About: s.target.About, Values: o.values})
	sent.deletes = append(sent.deletes, sentDeletion{subject: s, object: name})
}

// collectObject MUST be called with m.mu held, after collectLeft.
func (m *MetricsPublisher) collectObject(s *publishedSubject, r *metrics.ObjectReading, in *rpc.MetricsPublishInput, sent *sentPublish) {
	o := s.objects[r.Name]
	if o == nil {
		o = newPublishedObject(s, r)
		s.objects[r.Name] = o
	} else if o.left {
		o = newPublishedObject(s, r)
		o.deleteOwed = true // The flush has that of the old one already.
		s.objects[r.Name] = o
	}
	if o.state == lineRefused {
		return
	}
	if o.state == lineUnsent {
		if reason := m.admitObject(o); reason != "" {
			s.warnOnce(reason)
			return
		}
		o.state = lineHeld
	}
	if o.state != lineSent || o.stateValue != r.State {
		in.Update = append(in.Update, rpc.MetricUpdate{
			Name: s.names[0].decl.Name, About: s.target.About, Values: o.values, Value: float64(r.State),
		})
		sent.updates = append(sent.updates, sentItem{
			subject: s, object: o, place: statePlace, update: in.Update[len(in.Update)-1],
		})
	}
	if len(r.Numbers) == 0 {
		m.releaseNumbers(o)
		return
	}
	if o.numbers == nil {
		o.numbers = make([]publishedNumber, len(r.Numbers))
	}
	if o.numbersLife != r.NumbersLife {
		// They began again at 0. A counter of the engine goes on from what it has.
		for place := range o.numbers {
			if s.lines[place].name.counter {
				o.numbers[place].value = 0
			}
		}
		o.numbersLife = r.NumbersLife
	}
	for place, value := range r.Numbers {
		m.collectNumber(s, o, place, value, in, sent)
	}
}

func newPublishedObject(s *publishedSubject, r *metrics.ObjectReading) *publishedObject {
	values := slices.Clone(r.Name[:len(s.names[0].decl.Labels)])
	return &publishedObject{values: values, octets: valueOctets(values), life: r.Life, round: s.round}
}

// admitObject MUST be called with m.mu held. It gives an object its place in the
// limits of the plugin, or answers why it gets none.
func (m *MetricsPublisher) admitObject(o *publishedObject) string {
	for _, value := range o.values {
		if len(value) > rpc.MetricLabelValueMax {
			return "a label value is longer than the limit"
		}
	}
	return m.takeSeries(o.octets)
}

// collectNumber MUST be called with m.mu held.
func (m *MetricsPublisher) collectNumber(
	s *publishedSubject, o *publishedObject, place int, value float64, in *rpc.MetricsPublishInput, sent *sentPublish,
) {
	line, number := &s.lines[place], &o.numbers[place]
	if line.name.refused {
		return
	}
	if number.progress == lineRefused {
		return
	}
	if !isFinite(value) { // JSON cannot carry it.
		s.warnOnce("a value that is not finite cannot be published")
		return
	}
	if number.progress == lineUnsent {
		number.octets = o.octets + valueOctets(line.options)
		if reason := m.takeSeries(number.octets); reason != "" {
			s.warnOnce(reason)
			return
		}
		number.progress = lineHeld
	}
	if number.progress == lineSent {
		if value == number.value {
			return
		}
	}
	change := value
	if line.name.counter {
		change = value - number.value
	}
	in.Update = append(in.Update, rpc.MetricUpdate{
		Name: line.name.decl.Name, About: s.target.About, Values: append(slices.Clone(o.values), line.options...), Value: change,
	})
	sent.updates = append(sent.updates, sentItem{
		subject: s, object: o, place: place, value: value, update: in.Update[len(in.Update)-1],
	})
}

// takeSeries MUST be called with m.mu held. It counts one more labeled series,
// or answers which limit refuses it.
func (m *MetricsPublisher) takeSeries(octets int) string {
	if m.series >= rpc.MetricsSeriesMax {
		return "the plugin holds the most labeled series that one plugin may hold"
	}
	if m.octets+octets > rpc.MetricsOctetsMax {
		return "the label values of the plugin would be longer than those of one plugin may be"
	}
	m.series++
	m.octets += octets
	return ""
}

// releaseObject MUST be called with m.mu held.
func (m *MetricsPublisher) releaseObject(o *publishedObject) {
	m.releaseNumbers(o)
	if o.state.counts() {
		m.series--
		m.octets -= o.octets
	}
	o.state = lineUnsent
}

// releaseNumbers MUST be called with m.mu held. The engine drops the numbers
// with the state or the object that they go with.
func (m *MetricsPublisher) releaseNumbers(o *publishedObject) {
	for i := range o.numbers {
		if o.numbers[i].progress.counts() {
			m.series--
			m.octets -= o.numbers[i].octets
		}
	}
	o.numbers = nil
}

// warnOnce MUST be called with the lock of the publisher held.
func (s *publishedSubject) warnOnce(reason string) {
	if s.warned {
		return
	}
	s.warned = true
	slog.Warn("plugin metrics: not everything of a subject is forwarded to the engine",
		"target", s.target.Target, "about", s.target.About, "reason", reason)
}

// settleSubjectName MUST be called with m.mu held.
func (m *MetricsPublisher) settleSubjectName(declared *sentDeclaration, refused bool) {
	if !refused {
		declared.name.declared = true
		return
	}
	declared.name.refused = true
	if declared.name != declared.subject.names[0] {
		return
	}
	for name, o := range declared.subject.objects {
		m.releaseObject(o)
		delete(declared.subject.objects, name)
	}
}

// settleSubject MUST be called with the lock of the publisher held, for an
// object that the engine no longer has.
func (deletion *sentDeletion) settleSubject() {
	if o := deletion.subject.objects[deletion.object]; o != nil {
		o.deleteOwed = false
		if o.left {
			delete(deletion.subject.objects, deletion.object)
		}
	}
}

// settleSubjectUpdate MUST be called with m.mu held. What the engine refused is
// not sent again.
func (m *MetricsPublisher) settleSubjectUpdate(item *sentItem, refused bool) {
	o := item.object
	if item.place == statePlace {
		if refused {
			m.releaseObject(o)
			o.state = lineRefused
			return
		}
		if o.state == lineHeld {
			o.state = lineSent
		}
		o.stateValue = metrics.State(item.update.Value)
		return
	}
	if item.place >= len(o.numbers) {
		return // The states were refused, and the numbers went with them.
	}
	number := &o.numbers[item.place]
	if refused {
		m.series--
		m.octets -= number.octets
		number.progress = lineRefused
		return
	}
	number.progress = lineSent
	number.value = item.value
}

func isFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func valueOctets(values []string) int {
	octets := 0
	for _, value := range values {
		octets += len(value)
	}
	return octets
}
