// Design: docs/architecture/diagnostics/production-diagnostics.md -- background dataplane drift metrics
// Design: docs/plugin-development/metrics.md -- the form of these metrics, and when their series exist
// Related: monitor.go -- the worker that publishes these series

package drift

import (
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
)

// seriesAbout is the about label of each series: what the metric says of the
// dataplane. The state and the numbers it qualifies share it.
const seriesAbout = "drift"

// The labels that every metric of the monitor has.
const (
	labelDataplane = "dataplane"
	labelAbout     = "about"
)

// dataplaneState is what the background monitor knows about one dataplane. It is
// the state label, and an operator writes it in an alert.
type dataplaneState string

const (
	// stateNotConfigured says that the background checks are off.
	stateNotConfigured dataplaneState = "not-configured"
	// stateNotChecked says that the checks are on and none has run yet, since the
	// start of Ze or since the plugin of the dataplane came back.
	stateNotChecked dataplaneState = "not-checked"
	// stateClean says that the last check found no difference.
	stateClean dataplaneState = "clean"
	// stateDrifted says that the last check found differences.
	stateDrifted dataplaneState = "drifted"
	// stateUnavailable says that the dataplane cannot be checked now. It lasts
	// where Ze has no way to read the dataplane, such as the firewall on VPP, so
	// it is not the same as a read that failed.
	stateUnavailable dataplaneState = "unavailable"
	// stateUnreadable says that the last check failed or got no answer, or that
	// nobody runs who could answer one.
	stateUnreadable dataplaneState = "unreadable"
)

// dataplaneStates holds every state, because each one has a series.
var dataplaneStates = [...]dataplaneState{
	stateNotConfigured, stateNotChecked, stateClean, stateDrifted, stateUnavailable, stateUnreadable,
}

// checkResults holds the states a check can end in, which are the values of the
// result label.
var checkResults = [...]dataplaneState{stateClean, stateDrifted, stateUnavailable, stateUnreadable}

// checkOutcome is what one check says about its dataplane. differences counts
// only for stateClean and stateDrifted: the other two measured nothing.
type checkOutcome struct {
	state       dataplaneState
	differences int
}

// publishedDataplane is one dataplane that has series.
type publishedDataplane struct {
	state dataplaneState
	// differences is what the last check that could read found.
	differences int
	// answering says that a checker ran for it when the worker last looked.
	answering bool
	// configured says that a configured plugin declared it, now or before, so that
	// its absence from dataplaneNames.configured is a removal.
	configured bool
	// absentSince is when the dataplane was first found in neither set of
	// dataplaneNames. Zero while it is in one.
	absentSince time.Time
}

// dataplaneNames is what the worker reads at one moment. The two sets answer two
// questions: whom a check can ask now, and which dataplanes exist because the
// configuration holds their plugin. A dataplane that is in one of them has series.
type dataplaneNames struct {
	answering  []string
	configured []string
}

func readDataplaneNames() dataplaneNames {
	return dataplaneNames{answering: Subsystems(), configured: configuredSubsystems()}
}

func (n dataplaneNames) contains(name string) bool {
	if slices.Contains(n.answering, name) {
		return true
	}
	return slices.Contains(n.configured, name)
}

// monitorSeries holds what the monitor publishes, apart from the registry it
// publishes to, so that a registry set later gets the whole set. Safe for
// concurrent use. mu is a leaf: nothing under it calls out of this package
// except into the metrics registry.
type monitorSeries struct {
	mu         sync.Mutex
	vectors    *monitorVectors // nil without a registry
	checking   bool            // false while the interval is 0
	dataplanes map[string]*publishedDataplane
}

// SetMetricsRegistry makes reg the registry of the background monitor and
// publishes every series to it before it returns. The counts of a new registry
// start at 0. A nil reg stops the publication. Safe for concurrent use.
func SetMetricsRegistry(reg metrics.Registry) { monitor.setMetricsRegistry(reg) }

func (m *monitorState) setMetricsRegistry(reg metrics.Registry) { m.series.setRegistry(reg) }

func (s *monitorSeries) setRegistry(reg metrics.Registry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if reg == nil {
		s.vectors = nil
		return
	}
	s.vectors = newMonitorVectors(reg)
	for name, d := range s.dataplanes {
		s.showLocked(name, d)
	}
}

// follow makes the set of series match names. A new name gets all its series. A
// configured one keeps them while its plugin is down, and loses them at once when it
// is configured no more. Any other name that is gone keeps them for absenceGrace.
// checking says whether the background checks are on: the numbers exist only while
// they are.
func (s *monitorSeries) follow(names dataplaneNames, checking bool, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.checking != checking {
		s.checking = checking
		for name, d := range s.dataplanes {
			d.state, d.differences = s.initialStateLocked(), 0
			if checking && !d.answering {
				d.state = stateUnreadable
			}
			s.showLocked(name, d)
		}
	}
	for _, name := range names.answering {
		s.addLocked(name, true)
	}
	// A plugin that is starting declares its dataplane before it answers, so a new
	// name here is not-checked, and the first sweep without an answer corrects it.
	for _, name := range names.configured {
		s.addLocked(name, false)
		s.dataplanes[name].configured = true
	}
	for name, d := range s.dataplanes {
		if slices.Contains(names.answering, name) {
			s.setAnsweringLocked(name, d, true)
			d.absentSince = time.Time{}
			continue
		}
		if slices.Contains(names.configured, name) {
			s.setAnsweringLocked(name, d, false)
			d.absentSince = time.Time{}
			continue
		}
		if d.configured {
			s.removeLocked(name)
			continue
		}
		if d.absentSince.IsZero() {
			s.setAnsweringLocked(name, d, false)
			d.absentSince = now
			continue
		}
		if now.Sub(d.absentSince) >= absenceGrace {
			s.removeLocked(name)
			continue
		}
		s.setAnsweringLocked(name, d, false)
	}
}

// addLocked gives name all its series. It changes nothing for a name that has them.
func (s *monitorSeries) addLocked(name string, answering bool) {
	if _, known := s.dataplanes[name]; known {
		return
	}
	d := &publishedDataplane{state: s.initialStateLocked(), answering: answering}
	s.dataplanes[name] = d
	s.showLocked(name, d)
}

func (s *monitorSeries) removeLocked(name string) {
	delete(s.dataplanes, name)
	s.vectors.deleteNumbers(name)
	s.vectors.deleteState(name)
}

// setAnsweringLocked changes the state when the checker of d stops or comes back,
// because the result of the last check then says nothing of the present. One that
// comes back is not-checked and not unreadable: with a long interval an alert on a
// failed read would otherwise fire for a plugin that only restarted.
func (s *monitorSeries) setAnsweringLocked(name string, d *publishedDataplane, answering bool) {
	if d.answering == answering {
		return
	}
	d.answering = answering
	if !s.checking {
		return
	}
	if !answering {
		d.state = stateUnreadable
		s.showLocked(name, d)
		return
	}
	if d.state == stateUnreadable {
		d.state = stateNotChecked
		s.showLocked(name, d)
	}
}

// publish takes the outcomes of one sweep. A dataplane without an outcome is one
// whose plugin is away, so nobody read it and no check is counted; one that
// first appeared after the sweep started keeps not-checked until the next one.
func (s *monitorSeries) publish(outcomes map[string]checkOutcome, before dataplaneNames) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, d := range s.dataplanes {
		outcome, answered := outcomes[name]
		if !answered {
			if !before.contains(name) {
				continue
			}
			d.state = stateUnreadable
			s.showLocked(name, d)
			continue
		}
		d.state = outcome.state
		switch outcome.state {
		case stateClean, stateDrifted:
			d.differences = outcome.differences
		case stateUnavailable, stateUnreadable:
			// The number stays, and the state says that it is not to be trusted.
		case stateNotConfigured, stateNotChecked:
			panic("BUG: drift: a check ended in a state that no check gives")
		}
		s.vectors.countCheck(name, outcome.state)
		s.showLocked(name, d)
	}
}

// initialStateLocked answers the state of a dataplane that no check has read.
func (s *monitorSeries) initialStateLocked() dataplaneState {
	if s.checking {
		return stateNotChecked
	}
	return stateNotConfigured
}

// showLocked writes every series that d has now, and takes the numbers away while
// the checks are off. The state comes last, so it never says more than the number
// beside it.
func (s *monitorSeries) showLocked(name string, d *publishedDataplane) {
	if s.checking {
		s.vectors.setNumbers(name, d.differences)
	} else {
		s.vectors.deleteNumbers(name)
	}
	s.vectors.setState(name, d.state)
}

// monitorVectors holds the three metrics of one registry. Every method accepts a
// nil receiver, which is the state without a registry, and then does nothing.
type monitorVectors struct {
	state       metrics.GaugeVec   // labels: dataplane, about, state
	differences metrics.GaugeVec   // labels: dataplane, about
	checks      metrics.CounterVec // labels: dataplane, about, result
}

func newMonitorVectors(reg metrics.Registry) *monitorVectors {
	return &monitorVectors{
		state: reg.GaugeVec(
			"ze_dataplane_state",
			"State of each dataplane by subject: 1 for the state that holds, 0 for the others.",
			[]string{labelDataplane, labelAbout, "state"},
		),
		differences: reg.GaugeVec(
			"ze_dataplane_differences",
			"Differences the last background check that could read the dataplane found between it and what Ze programmed. Trust it only while ze_dataplane_state is clean or drifted.",
			[]string{labelDataplane, labelAbout},
		),
		checks: reg.CounterVec(
			"ze_dataplane_checks_total",
			"Background checks of each dataplane, by result.",
			[]string{labelDataplane, labelAbout, "result"},
		),
	}
}

// setState writes the states one after the other, so a scrape during a change can
// see two states that hold, or none: the registry collects the series first and
// reads their values later. The next scrape is right, so an alert that waits with
// for is safe from it.
func (v *monitorVectors) setState(name string, holds dataplaneState) {
	if v == nil {
		return
	}
	metrics.SeedGaugeSeries(v.state, 1, name, seriesAbout, string(holds))
	for _, state := range dataplaneStates {
		if state != holds {
			metrics.SeedGaugeSeries(v.state, 0, name, seriesAbout, string(state))
		}
	}
}

func (v *monitorVectors) deleteState(name string) {
	if v == nil {
		return
	}
	for _, state := range dataplaneStates {
		v.state.Delete(name, seriesAbout, string(state))
	}
}

// setNumbers writes the differences, and makes the count of each result present:
// a new one is 0, and one that exists keeps its value.
func (v *monitorVectors) setNumbers(name string, differences int) {
	if v == nil {
		return
	}
	metrics.SeedGaugeSeries(v.differences, float64(differences), name, seriesAbout)
	for _, result := range checkResults {
		v.checks.With(name, seriesAbout, string(result))
	}
}

func (v *monitorVectors) deleteNumbers(name string) {
	if v == nil {
		return
	}
	v.differences.Delete(name, seriesAbout)
	for _, result := range checkResults {
		v.checks.Delete(name, seriesAbout, string(result))
	}
}

func (v *monitorVectors) countCheck(name string, result dataplaneState) {
	if v == nil {
		return
	}
	v.checks.With(name, seriesAbout, string(result)).Inc()
}
