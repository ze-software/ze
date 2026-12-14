// Design: docs/architecture/provisioning/image-server.md -- image server Prometheus metrics
// Related: register.go -- ConfigureMetrics binds the registry and serveTarget wires Counters
// Related: config_tx.go -- imageServer holds sourceaccess.Counters across policy reloads

package imageserver

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
)

const metricImageServerSourceRefused = "ze_image_server_source_refused_total"

type imageMetrics struct {
	sourceRefused metrics.CounterVec
}

var metricsPtr atomic.Pointer[imageMetrics]

func buildMetrics(reg metrics.Registry) *imageMetrics {
	return &imageMetrics{
		sourceRefused: reg.CounterVec(
			metricImageServerSourceRefused,
			"Image server connections refused by source access policy, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	}
}

func setMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
		metricsPtr.Store(nil)
		return
	}
	metricsPtr.Store(buildMetrics(reg))
}

func countSourceRefusal(reason string) {
	m := metricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefused.With(reason).Inc()
}
