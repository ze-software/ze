// Design: docs/architecture/diagnostics/crash-capture.md -- panic containment per command a hub sends
// Related: relay_pool.go -- RelayPool.serve, whose commands stand under this boundary
// Related: relay.go -- relaySession.control, which stands under it too

package managed

import (
	"log/slog"
	"sync"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// The labels of the relay in ze_task_panics_total{component="managed"}.
const (
	relayPanicComponent = "managed"
	taskRelayCommand    = "relay-command"
	taskRelayControl    = "relay-control"
)

// relayShowBlocked is the command that shows, on the device, the work that waits
// for a lock.
const relayShowBlocked = "show system goroutines | limit mode blocked"

const relayCommandRestart = "only this command of the hub ended, with an error to the hub; Ze, the connection to the hub and every other command keep running. " +
	"The command may have left a lock held: ze " + relayShowBlocked + " shows what waits for a lock, and a restart of ze clears it"

const relayControlRestart = "the connection to the hub closes, and the device connects again on its own schedule"

// relayPanicTask is the panic boundary of the two workers of the relay.
type relayPanicTask struct {
	guard   *taskguard.Guard
	command taskguard.Task
	control taskguard.Task
}

// relayPanics builds the guard once, on the first command or when the metrics
// registry arrives.
var relayPanics = sync.OnceValue(func() *relayPanicTask {
	guard := taskguard.New(relayPanicComponent, slogutil.Follow(func() *slog.Logger { return logger() }))
	return &relayPanicTask{
		guard:   guard,
		command: guard.Task(taskRelayCommand, relayCommandRestart),
		control: guard.Task(taskRelayControl, relayControlRestart),
	}
})

// SetRelayPanicMetrics publishes the count of the relay's boundary on reg, which
// MUST be non-nil. The daemon calls it where it makes the RelayPool.
func SetRelayPanicMetrics(reg metrics.Registry) {
	relayPanics().guard.SetMetricsRegistry(reg)
}
