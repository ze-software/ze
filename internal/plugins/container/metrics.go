// Design: docs/architecture/container/runtime.md -- Prometheus metrics for container state and resource limits
// Related: register.go -- ConfigureMetrics binds the registry
// Related: supervise.go -- syncMetrics, incRestarts, deleteInstanceMetrics, and sampleContainerEvents update instruments

package container

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
)

// Metric names owned by the container runtime plugin (spec-container-4-operator-surface
// table M-1, resource-limit OOM kills, and spec-container-5-shell session metrics).
const (
	metricOOMKillsTotal             = "ze_container_instance_oom_kills_total"
	metricInstances                 = "ze_container_instances"
	metricInstanceRunning           = "ze_container_instance_running"
	metricInstanceRestartsTotal     = "ze_container_instance_restarts_total"
	metricInstanceLastExitStatus    = "ze_container_instance_last_exit_status"
	metricShellSessionsOpen         = "ze_container_shell_sessions_open"
	metricShellSessionsStartedTotal = "ze_container_shell_sessions_started_total"
	metricShellSessionsEndedTotal   = "ze_container_shell_sessions_ended_total"
	metricShellBytesInTotal         = "ze_container_shell_bytes_in_total"
	metricShellBytesOutTotal        = "ze_container_shell_bytes_out_total"
	labelReason                     = "reason"
)

// allContainerStates lists the six operator-visible states from table T-1 so
// ze_container_instances explicitly reports 0 for unused states on every sync.
var allContainerStates = [...]State{
	StateRunning,
	StateWaitingImage,
	StateRestarting,
	StateStopped,
	StateDisabled,
	StateFailed,
}

// instanceMetricSnapshot captures one configured instance's metric state
// under supervisor.mu so instruments are updated without holding the lock.
type instanceMetricSnapshot struct {
	name           string
	state          State
	hasExitStatus  bool
	lastExitStatus int
}

// containerMetrics holds the Prometheus instruments owned by the container
// runtime plugin.
type containerMetrics struct {
	oomKills           metrics.CounterVec
	instances          metrics.GaugeVec
	running            metrics.GaugeVec
	restartsTotal      metrics.CounterVec
	lastExitStatus     metrics.GaugeVec
	shellSessionsOpen  metrics.GaugeVec
	shellSessionsStart metrics.CounterVec
	shellSessionsEnded metrics.CounterVec
	shellBytesInTotal  metrics.CounterVec
	shellBytesOutTotal metrics.CounterVec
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
		instances: reg.GaugeVec(
			metricInstances,
			"Number of configured containers in each operator-visible state.",
			[]string{keyState},
		),
		running: reg.GaugeVec(
			metricInstanceRunning,
			"Whether each configured container is currently running (1 for running, 0 otherwise).",
			[]string{keyName},
		),
		restartsTotal: reg.CounterVec(
			metricInstanceRestartsTotal,
			"Total number of automatic restarts after the first start for each container, by instance name.",
			[]string{keyName},
		),
		lastExitStatus: reg.GaugeVec(
			metricInstanceLastExitStatus,
			"Last recorded exit code for each container, or 128 plus the signal number when ended by a signal.",
			[]string{keyName},
		),
		shellSessionsOpen: reg.GaugeVec(
			metricShellSessionsOpen,
			"Number of currently open shell sessions for each container.",
			[]string{keyName},
		),
		shellSessionsStart: reg.CounterVec(
			metricShellSessionsStartedTotal,
			"Total number of shell sessions started for each container.",
			[]string{keyName},
		),
		shellSessionsEnded: reg.CounterVec(
			metricShellSessionsEndedTotal,
			"Total number of shell sessions ended across containers, by end reason.",
			[]string{labelReason},
		),
		shellBytesInTotal: reg.CounterVec(
			metricShellBytesInTotal,
			"Total input bytes relayed into shell sessions for each container.",
			[]string{keyName},
		),
		shellBytesOutTotal: reg.CounterVec(
			metricShellBytesOutTotal,
			"Total output bytes relayed out of shell sessions for each container.",
			[]string{keyName},
		),
	})
}

// setShellSessionsOpen sets the open shell session gauge for container name.
// Safe to call before bindMetrics runs.
func setShellSessionsOpen(name string, open int) {
	if m := containerMetricsPtr.Load(); m != nil {
		m.shellSessionsOpen.With(name).Set(float64(open))
	}
}

// incShellSessionsStarted increments the started shell session counter for
// container name. Safe to call before bindMetrics runs.
func incShellSessionsStarted(name string) {
	if m := containerMetricsPtr.Load(); m != nil {
		m.shellSessionsStart.With(name).Inc()
	}
}

// incShellSessionsEnded increments the ended shell session counter for reason.
// Safe to call before bindMetrics runs.
func incShellSessionsEnded(reason string) {
	if m := containerMetricsPtr.Load(); m != nil {
		m.shellSessionsEnded.With(reason).Inc()
	}
}

// addShellBytesIn adds n input bytes for container name. Safe to call before
// bindMetrics runs.
func addShellBytesIn(name string, n int) {
	if n <= 0 {
		return
	}
	if m := containerMetricsPtr.Load(); m != nil {
		m.shellBytesInTotal.With(name).Add(float64(n))
	}
}

// addShellBytesOut adds n output bytes for container name. Safe to call before
// bindMetrics runs.
func addShellBytesOut(name string, n int) {
	if n <= 0 {
		return
	}
	if m := containerMetricsPtr.Load(); m != nil {
		m.shellBytesOutTotal.With(name).Add(float64(n))
	}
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

// incRestarts increments the automatic restart counter for instance name by 1.
// It is safe to call before bindMetrics runs.
func incRestarts(name string) {
	if m := containerMetricsPtr.Load(); m != nil {
		m.restartsTotal.With(name).Inc()
	}
}

// stateMetricIndex maps one operator-visible State onto its slot in
// allContainerStates. Unspecified maps to StateStopped to match containerRowLocked.
func stateMetricIndex(state State) int {
	switch state {
	case StateRunning:
		return 0
	case StateWaitingImage:
		return 1
	case StateRestarting:
		return 2
	case StateStopped, StateUnspecified:
		return 3
	case StateDisabled:
		return 4
	case StateFailed:
		return 5
	}
	panic("BUG: container: unhandled state in stateMetricIndex")
}

// syncStateMetrics updates ze_container_instances (explicitly setting all six
// state labels including 0), ze_container_instance_running, and
// ze_container_instance_last_exit_status. Safe to call before bindMetrics runs.
func syncStateMetrics(counts [len(allContainerStates)]int, snapshots []instanceMetricSnapshot) {
	m := containerMetricsPtr.Load()
	if m == nil {
		return
	}
	for i, state := range allContainerStates {
		m.instances.With(state.String()).Set(float64(counts[i]))
	}
	for _, snap := range snapshots {
		value := 0.0
		if snap.state == StateRunning {
			value = 1.0
		}
		m.running.With(snap.name).Set(value)
		if snap.hasExitStatus {
			m.lastExitStatus.With(snap.name).Set(float64(snap.lastExitStatus))
		} else {
			m.lastExitStatus.Delete(snap.name)
		}
	}
}

// deleteInstanceMetrics removes per-instance label series for containers that
// left the configuration. Safe to call before bindMetrics runs.
func deleteInstanceMetrics(names []string) {
	if len(names) == 0 {
		return
	}
	m := containerMetricsPtr.Load()
	if m == nil {
		return
	}
	for _, name := range names {
		m.running.Delete(name)
		m.restartsTotal.Delete(name)
		m.lastExitStatus.Delete(name)
		m.shellSessionsOpen.Delete(name)
		m.shellSessionsStart.Delete(name)
		m.shellBytesInTotal.Delete(name)
		m.shellBytesOutTotal.Delete(name)
	}
}
