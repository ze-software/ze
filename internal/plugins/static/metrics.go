// Design: docs/architecture/static-routes.md -- a data plane that does not answer
// Related: unanswered.go -- sendLocked, which counts each missing answer

package static

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
)

// staticMetrics holds the Prometheus metrics of the static plugin.
type staticMetrics struct {
	vppReplyTimeouts metrics.Counter
}

// staticMetricsPtr is nil while metrics are disabled.
var staticMetricsPtr atomic.Pointer[staticMetrics]

// SetMetricsRegistry creates the static metrics in reg. The engine calls it
// before it runs the plugin.
func SetMetricsRegistry(reg metrics.Registry) {
	staticMetricsPtr.Store(&staticMetrics{
		vppReplyTimeouts: reg.Counter("ze_static_vpp_reply_timeouts_total",
			"Requests for a static route in a named table that VPP did not answer in time."),
	})
}

// countReplyTimeout counts one request VPP did not answer.
func countReplyTimeout() {
	if m := staticMetricsPtr.Load(); m != nil {
		m.vppReplyTimeouts.Inc()
	}
}
