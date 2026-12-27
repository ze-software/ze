// Design: docs/guide/monitoring.md -- selected-output resource bounds.
// Related: rib.go -- the existing ten-second metrics worker owns gauge updates.
package rib

import ni "github.com/ze-software/ze/internal/core/networkinstance"

const (
	selectedBatchCompleted = "completed"
	selectedBatchFailed    = "failed"
)

func (d *selectedDispatch) metricInstance() string {
	if d == nil {
		return ni.DefaultName
	}
	if d.networkInstance == "" {
		return ni.DefaultName
	}
	return d.networkInstance
}

func (r *RIBManager) updateSelectedMetrics(m *ribMetrics) {
	var current, destinations, pending, inFlight, failed int
	if d := r.selectedDispatch; d != nil {
		d.mu.Lock()
		current, destinations = len(d.current), len(d.destinations)
		for key := range d.origins {
			if d.current[key] == nil {
				current++
			}
		}
		for _, destination := range d.destinations {
			pending += len(destination.pending)
			inFlight += len(destination.inFlight)
			if destination.failure != nil {
				failed++
			}
		}
		d.mu.Unlock()
	}
	inst := r.metricInstance()
	m.selectedCurrent.With(inst).Set(float64(current))
	m.selectedDestinations.With(inst).Set(float64(destinations))
	m.selectedPending.With(inst).Set(float64(pending))
	m.selectedInFlight.With(inst).Set(float64(inFlight))
	m.selectedFailures.With(inst).Set(float64(failed))
}

func (d *selectedDispatch) recordSelectedBatch(err error) {
	m := metricsPtr.Load()
	if m == nil {
		return
	}
	outcome := selectedBatchCompleted
	if err != nil {
		outcome = selectedBatchFailed
	}
	m.selectedBatches.With(outcome, d.metricInstance()).Inc()
}
