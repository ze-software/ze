package metrics

import (
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-10 and A-1: two subjects with two lists of labels stand under
// one name in one scrape, which answers 200. An empty label is in no line.
// PREVENTS: a design in which every owner has to know the labels of the others.
func TestTwoSubjectsUnderOneName(t *testing.T) {
	f := newSubjectFixture(t)
	traffic := featureDeclaration()
	traffic.About = "traffic"
	link := featureDeclaration()
	link.About = "link"
	link.Labels = []string{"interface"}
	link.States = []string{"up", "down", "unreadable"}
	link.Numbers = []NumberDeclaration{{Type: "events_total", Kind: NumberCounter}}
	f.declare(t, traffic).Reconcile([]ObjectUse{
		{Name: ObjectName{"wan0"}, Use: UseOn},
		{Name: ObjectName{"wan0", "100"}, Use: UseOn},
	})
	f.declare(t, link).Reconcile(used(UseOn, "wan0"))

	lines := f.scrape(t)
	for _, line := range []string{
		`ze_interface_state{about="traffic",interface="wan0",state="unreadable"}`,
		`ze_interface_state{about="traffic",interface="wan0",state="unreadable",unit="100"}`,
		`ze_interface_state{about="link",interface="wan0",state="unreadable"}`,
	} {
		assert.Equal(t, "1", lines[line], line)
	}
	assert.Equal(t, "0", lines[`ze_interface_events_total{about="link",interface="wan0"}`])
	assert.Equal(t, "0", lines[`ze_interface_events_total{about="traffic",interface="wan0",result="started",unit="100"}`])
	assert.Len(t, lines, 2*(5+featureNumbers)+3+1)
}

// VALIDATES: AC-9: the client reads each value after the collector handed the
// line over, and still sees one state at 1, because the value is a copy.
// PREVENTS: a set of states that shows two at 1, or none.
func TestScrapeCopiesTheStateOnce(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	subject.Reconcile(used(UseOn, "wan0"))
	lines := make(chan prometheus.Metric)
	go func() {
		defer close(lines)
		f.set.Collect(lines)
	}()
	held := []prometheus.Metric{<-lines}
	// The collector waits to hand over the second line. It holds no lock, so
	// the state can change now.
	require.True(t, subject.SetState(ObjectName{"wan0"}, featurePresent))
	for line := range lines {
		held = append(held, line)
	}
	atOne := 0
	for _, line := range held {
		var out dto.Metric
		require.NoError(t, line.Write(&out))
		if out.GetGauge().GetValue() == 1 {
			atOne++
		}
	}
	assert.Equal(t, 1, atOne)
}

// VALIDATES: AC-9: while states change and commits run, each of 1,000 scrapes
// has exactly one state at 1 for every object, and every line of an object that
// stays. The race detector runs over the same paths.
// PREVENTS: a scrape that shows an object between two states, or half of a
// commit.
func TestScrapeShowsOneStateAtOne(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	subject.Reconcile(used(UseOn, "wan0", "lan0"))
	stop := make(chan struct{})
	var writers sync.WaitGroup
	for _, write := range []func(){
		func() {
			subject.SetState(ObjectName{"wan0"}, featurePresent)
			subject.SetState(ObjectName{"wan0"}, featureMissing)
			subject.SetState(ObjectName{"lan0"}, featurePresent)
		},
		func() {
			subject.Extend(used(UseOn, "lan1"))
			subject.Reconcile(append(used(UseOn, "wan0"), used(UseDisabled, "lan0")...))
			subject.Reconcile(used(UseOn, "wan0", "lan0"))
		},
		func() {
			subject.StartListing().Reconcile(used(UseOn, "lo"))
			subject.StartListing().Reconcile(nil)
			subject.MarkUnreadable()
		},
		func() {
			if events, ok := subject.CounterOf(ObjectName{"wan0"}, "events_total", "started"); ok {
				events.Inc()
			}
			if total, ok := subject.RawTotalOf(ObjectName{"wan0"}, "bytes_total", "in"); ok {
				subject.SetDevice(ObjectName{"wan0"}, 1)
				total.Read(1)
			}
		},
	} {
		writers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					write()
					// On a small machine the scrape needs the processor too.
					runtime.Gosched()
				}
			}
		})
	}
	defer writers.Wait()
	defer close(stop)
	for range 1000 {
		lines := f.scrape(t)
		for _, name := range []string{"wan0", "lan0"} {
			require.NotEmpty(t, stateOf(t, lines, featureAbout, name), "%s has no state", name)
			require.Equal(t, featureNumbers, numberLines(lines, name))
		}
		for _, name := range []string{"lan1", "lo"} {
			if stateOf(t, lines, featureAbout, name) == "" {
				require.Zero(t, numberLines(lines, name))
				continue
			}
			require.Equal(t, featureNumbers, numberLines(lines, name))
		}
	}
}

// VALIDATES: a value from before the registry is in its first scrape, and a
// daemon without a registry, or with a NopRegistry, works.
// PREVENTS: a first scrape without the objects of the configuration, which Ze
// has before the telemetry starts.
func TestSubjectBeforeTheRegistry(t *testing.T) {
	set := newSubjectSet(&manualClock{})
	declaration := featureDeclaration()
	subject, err := set.declare(&declaration)
	require.NoError(t, err)
	subject.Reconcile(used(UseOn, "wan0"))
	subject.SetState(ObjectName{"wan0"}, featureMissing)
	startEvents(t, subject, "wan0", 4)

	f := &subjectFixture{set: set, reg: NewPrometheusRegistry()}
	f.reg.registerSubjects(set)
	lines := f.scrape(t)
	assert.Equal(t, "missing", stateOf(t, lines, featureAbout, "wan0"))
	assert.Equal(t, "4", lines[eventsStarted("wan0")])

	// A telemetry that starts again makes another registry.
	f.reg = NewPrometheusRegistry()
	f.reg.registerSubjects(set)
	assert.Equal(t, lines, f.scrape(t))
}

// VALIDATES: a registry that is asked to show the subjects twice shows each line
// once. The exported call shows those of the process.
// PREVENTS: a scrape that the client refuses because a line is there twice.
func TestSubjectsAreRegisteredOnce(t *testing.T) {
	f := newSubjectFixture(t)
	f.declare(t, featureDeclaration()).Reconcile(used(UseOn, "wan0"))
	f.reg.registerSubjects(f.set)
	assert.Len(t, f.scrape(t), 5+featureNumbers)

	reg := NewPrometheusRegistry()
	reg.RegisterSubjects()
	assert.Same(t, processSubjects, reg.subjects)
}

// VALIDATES: R-1: no raw metric can have the name of a subject, whichever comes
// first and through each method of Registry. Shape and Names know the name.
// PREVENTS: two collectors under one name, which fail the whole scrape.
func TestRawMetricUnderASubjectNameIsRefused(t *testing.T) {
	const name = "ze_interface_events_total"
	creations := map[string]func(reg *PrometheusRegistry, name string){
		"Counter":      func(reg *PrometheusRegistry, name string) { reg.Counter(name, "help") },
		"Gauge":        func(reg *PrometheusRegistry, name string) { reg.Gauge(name, "help") },
		"CounterVec":   func(reg *PrometheusRegistry, name string) { reg.CounterVec(name, "help", []string{"interface"}) },
		"GaugeVec":     func(reg *PrometheusRegistry, name string) { reg.GaugeVec(name, "help", []string{"interface"}) },
		"Histogram":    func(reg *PrometheusRegistry, name string) { reg.Histogram(name, "help", nil) },
		"HistogramVec": func(reg *PrometheusRegistry, name string) { reg.HistogramVec(name, "help", nil, []string{"interface"}) },
	}
	const refusal = "the name ze_interface_events_total belongs to a subject"
	for method, create := range creations {
		t.Run(method, func(t *testing.T) {
			f := newSubjectFixture(t)
			declaration := featureDeclaration()

			// The raw metric first, then the declaration.
			create(f.reg, name)
			_, err := f.set.declare(&declaration)
			require.ErrorContains(t, err, "the name "+name+" belongs to a metric outside the subjects")
			assert.Empty(t, f.set.list())

			// The subject first, then the raw metric.
			f = newSubjectFixture(t)
			f.declare(t, declaration)
			assert.Contains(t, panicText(t, func() { create(f.reg, name) }), refusal)
			create(f.reg, "ze_peer_events_total")

			// Both before the registry knows the subjects.
			reg := NewPrometheusRegistry()
			create(reg, name)
			assert.Contains(t, panicText(t, func() { reg.registerSubjects(f.set) }), refusal)
		})
	}

	f := newSubjectFixture(t)
	_, ok := f.reg.Shape(name)
	assert.False(t, ok)
	f.declare(t, featureDeclaration())
	shape, ok := f.reg.Shape(name)
	assert.True(t, ok)
	assert.Equal(t, Shape{Kind: KindSubject}, shape)
	assert.Equal(t, "Subject", shape.Kind.String())
	_, ok = f.reg.Shape("ze_interface_frames_total")
	assert.False(t, ok)

	// Names lists the names of a subject that has no object yet.
	names, err := f.reg.Names()
	require.NoError(t, err)
	assert.Equal(t, []string{"ze_interface_bytes_total", name, "ze_interface_members", "ze_interface_state"}, names)
}

// VALIDATES: the kinds of the scrape: a counter and a raw total are counters,
// and a gauge and a state are gauges. The labels are in the order of their
// names, as the client wants them.
// PREVENTS: a raw total that Prometheus reads as a gauge, and labels that the
// client has to sort in every scrape.
func TestScrapeHasTheKindOfEachNumber(t *testing.T) {
	f := newSubjectFixture(t)
	f.declare(t, featureDeclaration()).Reconcile([]ObjectUse{{Name: ObjectName{"wan0", "100"}, Use: UseOn}})
	families, err := f.reg.registry.Gather()
	require.NoError(t, err)
	kinds := make(map[string]dto.MetricType)
	for _, family := range families {
		kinds[family.GetName()] = family.GetType()
		assert.NotEmpty(t, family.GetHelp())
		for _, line := range family.GetMetric() {
			names := make([]string, 0, len(line.GetLabel()))
			for _, label := range line.GetLabel() {
				names = append(names, label.GetName())
			}
			assert.True(t, slices.IsSorted(names), "%v", names)
		}
	}
	assert.Equal(t, map[string]dto.MetricType{
		"ze_interface_state":        dto.MetricType_GAUGE,
		"ze_interface_bytes_total":  dto.MetricType_COUNTER,
		"ze_interface_events_total": dto.MetricType_COUNTER,
		"ze_interface_members":      dto.MetricType_GAUGE,
	}, kinds)
}

// VALIDATES: a target that exists once has one object and no label of its own.
// PREVENTS: an empty label in the metrics of Ze itself.
func TestTargetThatExistsOnce(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, SubjectDeclaration{
		Target:  "daemon",
		About:   "interfaces",
		States:  []string{"present", "unreadable"},
		Numbers: []NumberDeclaration{{Type: "applies_total", Kind: NumberCounter, Details: []DetailDeclaration{{Label: "result", Options: []string{"started"}}}}},
		Owner:   "interface",
	})
	subject.Reconcile([]ObjectUse{{Use: UseOn}})
	subject.SetState(ObjectName{}, 0)
	applies, ok := subject.CounterOf(ObjectName{}, "applies_total", "started")
	require.True(t, ok)
	applies.Inc()
	assert.Equal(t, map[string]string{
		`ze_daemon_state{about="interfaces",state="present"}`:          "1",
		`ze_daemon_state{about="interfaces",state="unreadable"}`:       "0",
		`ze_daemon_applies_total{about="interfaces",result="started"}`: "1",
	}, f.scrape(t))
}

// VALIDATES: a device whose name is not UTF-8 is shown, and the owner finds it
// by the name that the kernel gave.
// PREVENTS: one strange device that makes the client refuse the whole scrape.
func TestDeviceNameThatIsNotText(t *testing.T) {
	f := newSubjectFixture(t)
	subject := f.declare(t, featureDeclaration())
	// Two names that look the same when they are shown are one object.
	require.True(t, subject.StartListing().Reconcile(used(UseOn, "eth\xff", "eth\xfe")))
	assert.True(t, subject.SetState(ObjectName{"eth\xff"}, featurePresent))
	lines := f.scrape(t)
	assert.Equal(t, "present", stateOf(t, lines, featureAbout, "eth\uFFFD"))
	assert.Len(t, lines, 5+featureNumbers)
}
