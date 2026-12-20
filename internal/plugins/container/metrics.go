// Design: docs/architecture/container/runtime.md -- Prometheus metrics for container resource limits
// Related: register.go -- ConfigureMetrics binds the registry
// Related: supervise.go -- sampleContainerEvents increments OOM kills

package container

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
)

// metricOOMKillsTotal counts out-of-memory kills observed in each container's
// control group (memory.events oom_kill), labeled by instance name.
const metricOOMKillsTotal = "ze_container_instance_oom_kills_total"

// containerMetrics holds the Prometheus instruments owned by the container
// runtime plugin.
type containerMetrics struct {
	oomKills metrics.CounterVec
}

var containerMetricsPtr atomic.Pointer[containerMetrics]

// bindMetrics registers the plugin's metrics on reg through
// Registration.ConfigureMetrics. A nil registry leaves the previous binding
// untouched so callers before injection remain no-ops.
func bindMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	containerMetricsPtr.Store(&containerMetrics{
		oomKills: reg.CounterVec(
			metricOOMKillsTotal,
			"Total number of out-of-memory kills recorded in each container's control group, by instance name.",
			[]string{keyName},
		),
	})
}

// addOOMKills adds count newly observed OOM kills for instance name. It is safe
// to call before bindMetrics runs.
func addOOMKills(name string, count uint64) {
	if count == 0 {
		return
	}
	if m := containerMetricsPtr.Load(); m != nil {
		m.oomKills.With(name).Add(float64(count))
	}
}
