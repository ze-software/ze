// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- panic containment in the receive and advertisement tasks
// Related: backend_linux.go -- linuxInstance.receive, the receive task's boundary

package transport

import (
	"sync"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// receiveGuard answers the panic boundary of every VRRP instance's socket
// reader, built on first use. A contained panic is logged, counted in
// ze_task_panics_total{component="vrrp",task="receive"} and crash-recorded. A
// test may replace it before opening an instance and restore it after closing
// it: linuxInstance.receive calls it each time the task is entered.
var receiveGuard = sync.OnceValue(newReceiveGuard)

// newReceiveGuard builds the socket readers' panic boundary over the
// transport's logger. The guard logs through slogutil.Follow(logger) and never
// through a logger of its own: each slogutil.Logger("vrrp") call registers a
// fresh level for the subsystem, so a guard holding the logger of an earlier
// call, or the discard logger the package starts with, sat on a level
// `request log level vrrp <level>` never reached. The plugin's
// ConfigureEngineLogger hook installs the plugin's logger with SetLogger each
// time the engine starts it, and the Follow logger reads the one installed
// last.
func newReceiveGuard() *taskguard.Guard {
	return taskguard.New("vrrp", slogutil.Follow(logger))
}

// SetPanicMetrics publishes the receive task's panic counter on reg. The VRRP
// plugin calls it from its ConfigureMetrics hook.
func SetPanicMetrics(reg metrics.Registry) { receiveGuard().SetMetricsRegistry(reg) }
