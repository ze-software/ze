// Design: docs/plugin-development/metrics.md — one collector for all subjects, with two label lists under one name
// Overview: subject.go — the subject and its objects
// Related: prometheus.go — the registry that the collector is registered with

package metrics

import (
	"slices"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// scrapedLine is one line of a scrape. It holds the value that Collect copied:
// the client calls Write later, when the state can have changed.
type scrapedLine struct {
	desc    *prometheus.Desc
	labels  []*dto.LabelPair
	value   float64
	counter bool
}

// Desc gives the client the name and the help text.
func (l *scrapedLine) Desc() *prometheus.Desc { return l.desc }

// Write gives the client the labels and the value.
func (l *scrapedLine) Write(out *dto.Metric) error {
	out.Label = l.labels
	if l.counter {
		out.Counter = &dto.Counter{Value: &l.value}
		return nil
	}
	out.Gauge = &dto.Gauge{Value: &l.value}
	return nil
}

// RegisterSubjects shows the subjects of this process in the scrapes of this
// registry, with the values that they have by now. It is no method of Registry,
// so a registry without it, such as NopRegistry, shows no subject, and the
// owners write as before. A second call does nothing.
//
// It panics when a metric outside the subjects has a name that belongs to them.
// That is a defect of Ze.
func (r *PrometheusRegistry) RegisterSubjects() {
	r.registerSubjects(processSubjects)
}

func (r *PrometheusRegistry) registerSubjects(set *subjectSet) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.subjects != nil {
		// The client takes a collector that describes nothing a second time,
		// and would then show each line twice and fail every scrape.
		return
	}
	for name := range r.shapes {
		if err := set.takeRawName(name); err != nil {
			panic("BUG: " + err.Error())
		}
	}
	r.subjects = set
	r.registry.MustRegister(set)
}

// takeRawName MUST be called with r.mu held, before a metric outside the
// subjects is registered under name. It panics when the name belongs to a
// subject: two metrics under one name would fail every scrape. What a forked
// plugin asks for does not come this far, because the daemon compares its shape
// with Shape first.
func (r *PrometheusRegistry) takeRawName(name string) {
	if r.subjects == nil {
		return
	}
	if err := r.subjects.takeRawName(name); err != nil {
		panic("BUG: " + err.Error())
	}
}

// Describe describes nothing. Only from such a collector does the client accept
// two lists of labels under one name. What it then no longer checks, declare
// checks.
func (set *subjectSet) Describe(chan<- *prometheus.Desc) {}

// Collect hands the client every line of every subject. Each subject is copied
// in one step, and no lock is held while the client takes the lines.
func (set *subjectSet) Collect(ch chan<- prometheus.Metric) {
	for _, subject := range set.list() {
		// No message of another process is shown half applied.
		set.sentMu.RLock()
		lines := subject.scrape()
		set.sentMu.RUnlock()
		for i := range lines {
			ch <- &lines[i]
		}
	}
}

// scrape copies the subject as it is now.
func (s *Subject) scrape() []scrapedLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	stale := s.stale(s.clock.Now())
	lines := make([]scrapedLine, 0, len(s.objects)*(len(s.states)+len(s.cellForms)))
	for _, o := range s.objects {
		holds := o.state
		if stale && o.use() == UseOn {
			holds = s.unreadable
		}
		for place, labels := range o.stateLabels {
			line := scrapedLine{desc: s.stateDesc, labels: labels}
			if State(place) == holds {
				line.value = 1
			}
			lines = append(lines, line)
		}
		for place := range o.cells {
			form := &s.cellForms[place]
			lines = append(lines, scrapedLine{
				desc:    form.desc,
				labels:  o.cellLabels[place],
				value:   o.cells[place].load(),
				counter: form.counter,
			})
		}
	}
	return s.scrapeSent(lines)
}

// objectLabels returns what every line of an object has: the about, and each
// label of its name that is not empty.
func (s *Subject) objectLabels(name ObjectName) []*dto.LabelPair {
	labels := make([]*dto.LabelPair, 0, 1+len(s.labels))
	labels = append(labels, s.aboutLabel)
	for i, label := range s.labels {
		if name[i] != "" {
			labels = append(labels, labelPair(label, name[i]))
		}
	}
	return labels
}

// lineLabels builds the labels of each line of an object, once for the life of
// the object: what all its lines have, and the details of each. They are in the
// order of their names, because the client copies and sorts any that are not, in
// every scrape.
func lineLabels(shared []*dto.LabelPair, details [][]*dto.LabelPair) [][]*dto.LabelPair {
	total := 0
	for _, detail := range details {
		total += len(shared) + len(detail)
	}
	all := make([]*dto.LabelPair, 0, total)
	lines := make([][]*dto.LabelPair, len(details))
	for i, detail := range details {
		first := len(all)
		all = append(all, shared...)
		all = append(all, detail...)
		line := all[first:len(all):len(all)]
		slices.SortFunc(line, func(a, b *dto.LabelPair) int {
			return strings.Compare(a.GetName(), b.GetName())
		})
		lines[i] = line
	}
	return lines
}

func labelPair(name, value string) *dto.LabelPair {
	return &dto.LabelPair{Name: &name, Value: &value}
}
