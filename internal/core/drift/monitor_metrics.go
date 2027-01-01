// Design: docs/architecture/diagnostics/production-diagnostics.md -- background dataplane drift metrics
// Related: monitor.go -- the sweep that publishes these series

package drift

import "github.com/ze-software/ze/internal/core/metrics"

// monitorMetrics holds the series of one registry. Every method accepts a nil
// receiver, which is the state without a registry, and then does nothing.
type monitorMetrics struct {
	findings metrics.GaugeVec   // labels: subsystem
	checks   metrics.CounterVec // labels: subsystem, status
}

// SetMetricsRegistry makes reg the registry of the background monitor, from
// the next sweep. A nil reg stops the publication. Safe for concurrent use.
func SetMetricsRegistry(reg metrics.Registry) { monitor.setMetricsRegistry(reg) }

func (m *monitorState) setMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
		m.metrics.Store(nil)
		return
	}
	m.metrics.Store(&monitorMetrics{
		findings: reg.GaugeVec(
			"ze_dataplane_drift_findings",
			"Divergences the last background sweep found in each dataplane subsystem. Absent when that sweep could not read the subsystem.",
			[]string{"subsystem"},
		),
		checks: reg.CounterVec(
			"ze_dataplane_drift_checks_total",
			"Background drift checks of each dataplane subsystem, by outcome.",
			[]string{"subsystem", "status"},
		),
	})
}

func (mm *monitorMetrics) countCheck(subsystem string, status Status) {
	if mm == nil {
		return
	}
	mm.checks.With(subsystem, string(status)).Inc()
}

func (mm *monitorMetrics) setFindings(subsystem string, count int) {
	if mm == nil {
		return
	}
	mm.findings.With(subsystem).Set(float64(count))
}

func (mm *monitorMetrics) deleteFindings(subsystem string) {
	if mm == nil {
		return
	}
	mm.findings.Delete(subsystem)
}
