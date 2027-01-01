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
	// stateNotChecked says that the checks are on and none has run yet.
	stateNotChecked dataplaneState = "not-checked"
	// stateClean says that the last check found no difference.
	stateClean dataplaneState = "clean"
	// stateDrifted says that the last check found differences.
	stateDrifted dataplaneState = "drifted"
	// stateUnavailable says that the dataplane cannot be checked now. It lasts
	// where Ze has no way to read the dataplane, such as the firewall on VPP, so
	// it is not the same as a read that failed.
	stateUnavailable dataplaneState = "unavailable"
	// stateUnreadable says that the last check failed, or got no answer.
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
	// absentSince is when the dataplane was first found undeclared. Zero while it
	// is declared.
	absentSince time.Time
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

// follow makes the set of series match the declared dataplanes. A new name gets
// all its series. A name that is no longer declared keeps them for absenceGrace,
// because a plugin that restarts is undeclared for a moment too. checking says
// whether the background checks are on: the numbers exist only while they are.
func (s *monitorSeries) follow(declared []string, checking bool, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.checking != checking {
		s.checking = checking
		for name, d := range s.dataplanes {
			d.state, d.differences = s.initialStateLocked(), 0
			s.showLocked(name, d)
		}
	}
	for _, name := range declared {
		if d, known := s.dataplanes[name]; known {
			d.absentSince = time.Time{}
			continue
		}
		d := &publishedDataplane{state: s.initialStateLocked()}
		s.dataplanes[name] = d
		s.showLocked(name, d)
	}
	for name, d := range s.dataplanes {
		if slices.Contains(declared, name) {
			continue
		}
		if d.absentSince.IsZero() {
			d.absentSince = now
			continue
		}
		if now.Sub(d.absentSince) >= absenceGrace {
			delete(s.dataplanes, name)
			s.vectors.deleteNumbers(name)
			s.vectors.deleteState(name)
		}
	}
}

// publish takes the outcomes of one sweep. A dataplane without an outcome is one
// whose plugin is away, so nobody read it and no check is counted.
func (s *monitorSeries) publish(outcomes map[string]checkOutcome) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, d := range s.dataplanes {
		outcome, answered := outcomes[name]
		if !answered {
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

// setState writes the state that holds first. A scrape in between can then see
// two states, and never a dataplane without one.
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
