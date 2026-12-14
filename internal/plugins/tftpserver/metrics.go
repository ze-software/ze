// Design: docs/architecture/provisioning/tftp-server.md -- TFTP server Prometheus metrics
// Related: register.go -- ConfigureMetrics binds the registry
// Related: handler.go -- sourceaccess.Counters calls countSourceRefusal

package tftpserver

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
)

type tftpMetrics struct {
	sourceRefused metrics.CounterVec
}

var metricsPtr atomic.Pointer[tftpMetrics]

func buildMetrics(reg metrics.Registry) *tftpMetrics {
	return &tftpMetrics{
		sourceRefused: reg.CounterVec(
			"ze_tftp_server_source_refused_total",
			"TFTP requests refused by source access policy, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	}
}

func setMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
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
