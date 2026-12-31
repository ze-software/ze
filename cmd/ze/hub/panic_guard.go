// Design: docs/architecture/diagnostics/crash-capture.md -- panic containment per stream handler
// Related: server_stream.go, ssh_monitor_session.go, api.go -- the three stream sites contained here

package hub

import (
	"sync"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// The labels of the hub stream handler boundaries in
// ze_task_panics_total{component="stream",task=...}.
const (
	streamPanicComponent     = "stream"
	taskWebStream            = "web"
	taskSSHInteractiveStream = "ssh-interactive"
	taskAPIStream            = "api"
)

const streamLockMayBeHeld = "This monitor may have left a lock held: " +
	"ze show system goroutines | limit mode blocked shows what waits for a lock, and a restart of ze clears it"

const (
	webStreamRestart = "only this stream ended, with an error to its caller; Ze and every other stream keep running. " +
		streamLockMayBeHeld
	sshInteractiveStreamRestart = "only this monitor ended, with an error line; the SSH session, Ze and every other monitor keep running. " +
		streamLockMayBeHeld
	apiStreamRestart = "only this API stream ended, with an error to its caller; Ze and every other stream keep running. " +
		streamLockMayBeHeld
)

type streamPanicTasks struct {
	guard *taskguard.Guard
	tasks map[string]taskguard.Task
}

// streamPanics builds the stream guard once, on the first stream call or when
// the metrics registry arrives.
var streamPanics = sync.OnceValue(func() *streamPanicTasks {
	guard := taskguard.New(streamPanicComponent, slogutil.Logger(streamPanicComponent))
	return &streamPanicTasks{
		guard: guard,
		tasks: map[string]taskguard.Task{
			taskWebStream:            guard.Task(taskWebStream, webStreamRestart),
			taskSSHInteractiveStream: guard.Task(taskSSHInteractiveStream, sshInteractiveStreamRestart),
			taskAPIStream:            guard.Task(taskAPIStream, apiStreamRestart),
		},
	}
})

// setStreamPanicMetrics publishes the stream handler boundary counters on reg.
// reg MUST be non-nil.
func setStreamPanicMetrics(reg metrics.Registry) {
	streamPanics().guard.SetMetricsRegistry(reg)
}

func streamUnit(cmdName string) taskguard.Context {
	return taskguard.Context{Unit: cmdName}
}

func streamPanicError(cmdName string, p *taskguard.Panic) *opererr.Error {
	problem := "monitor failed inside Ze"
	if cmdName != "" {
		problem += ": " + cmdName
	}
	fix := "ze show log recent | limit level err"
	if p != nil && p.Report != "" {
		fix = "ze show crashes | limit name " + p.Report
	}
	return opererr.New(problem,
		"an internal Ze defect ended this monitor. Ze keeps running. "+streamLockMayBeHeld,
		fix)
}

// containStream runs fn under the named stream panic boundary. A panic inside
// fn's own goroutine is recovered, recorded, counted on ze_task_panics_total,
// and returned as an operator error without exposing the panic text.
func containStream(taskName, cmdName string, run func() error) (err error) {
	task, ok := streamPanics().tasks[taskName]
	if !ok {
		panic("BUG: stream: unknown panic guard task " + taskName)
	}
	defer task.Contain(
		func() taskguard.Context { return streamUnit(cmdName) },
		func(p *taskguard.Panic) { err = streamPanicError(cmdName, p) },
	)
	return run()
}
