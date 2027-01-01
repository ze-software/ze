// Design: docs/guide/config-editor.md -- Commit Confirmed: the daemon owns the window
// Related: confirm.go -- Window.do, the one place a request reaches the worker
// Related: watch.go -- exchangeHeartbeats, the one caller of exchange

package confirm

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/taskguard"
)

// taskWrite is the task label of one config write the worker runs (a commit,
// an accept, an abort, a write from outside an editor) in
// ze_task_panics_total{component="config-confirm"}.
const taskWrite = "write"

// writeRestart is what follows a contained write panic, in the words the
// guard's log line gives the operator.
const writeRestart = "only this config write ended, and its caller got an error; the " +
	"configuration may be partly applied, except that a monitored commit is rolled back at " +
	"once, and the commit-confirm worker keeps serving the next write and the open window's deadline"

// writeGuard is the panic boundary of every request the window's worker runs.
// The request comes from a gNMI Set, an SSH or web editor commit, an API config
// session or a managed push, whose own boundary sits on another goroutine and
// cannot see a panic here. Safe for concurrent use.
var writeGuard = taskguard.New("config-confirm", confirmLog)

// writeTask is the write task, declared once so its count exists before the
// first panic.
var writeTask = writeGuard.Task(taskWrite, writeRestart)

// taskHeartbeat is the task label of one heartbeat of a monitored commit.
const taskHeartbeat = "heartbeat"

// heartbeatRestart is what follows a contained heartbeat panic.
const heartbeatRestart = "the monitored commit is rolled back, as after a closed connection, and the " +
	"commit-confirm worker keeps serving config writes"

// heartbeatTask is the boundary of one Heartbeat.Exchange, which runs code of the
// session on the watch's goroutine, where no other boundary sees a panic.
var heartbeatTask = writeGuard.Task(taskHeartbeat, heartbeatRestart)

// exchange sends one heartbeat and answers how it ended. A Ze defect in it reads as
// a closed connection: no later heartbeat can be trusted to prove anything, so the
// change goes back.
func (w *watch) exchange(ctx context.Context) (answer HeartbeatAnswer, err error) {
	defer heartbeatTask.Contain(describeHeartbeat, func(*taskguard.Panic) {
		answer = HeartbeatAnswer{}
		err = fmt.Errorf("an internal Ze defect ended the heartbeat: %w", net.ErrClosed)
	})
	return w.monitor.Heartbeat.Exchange(ctx, w.apply)
}

func describeHeartbeat() taskguard.Context {
	return taskguard.Context{Unit: "heartbeat of a monitored commit"}
}

// SetPanicMetrics publishes ze_task_panics_total{component="config-confirm"} on
// reg. The daemon calls it once its metrics registry exists; counts recovered
// before are carried over.
func SetPanicMetrics(reg metrics.Registry) {
	writeGuard.SetMetricsRegistry(reg)
}

// write runs fn, one request, on the worker and answers its error. A Ze defect
// fn meets ends that request only: the caller gets an error that says so, and
// the worker goes on to the next request. The worker state fn may have changed
// before it panicked is left as it was, since the request is the unit; a
// confirmed commit whose apply panicked has its window armed (applyArmed), so
// what it applied still has a revert behind it. A monitored one has a boundary of
// its own, which reverts it (tryMonitored).
func (w *Window) write(fn func() error) (err error) {
	defer writeTask.Contain(describeWrite, func(p *taskguard.Panic) { err = writeEndedByPanic(p) })
	return fn()
}

// describeWrite names the unit for the guard's log line and crash record. The
// worker serves one request at a time, so the request is the unit.
func describeWrite() taskguard.Context {
	return taskguard.Context{Unit: "config write on the commit-confirm worker"}
}

// writeEndedByPanic answers the caller in plain words: what ended, what state
// it may have left, and what to run next. The panic value stays in the log and
// the crash record, never in an answer a remote client reads.
func writeEndedByPanic(p *taskguard.Panic) error {
	command, record := crashRecord(p)
	return errors.New("an internal Ze defect ended this config write, which may be " +
		"partly applied: compare the running configuration with what you wrote before writing " +
		"again, and run '" + command + "' on the router and attach " + record + " to a bug report")
}

// crashRecord is the command that prints the crash record of p, and what to call that
// record in the sentence that follows the command.
func crashRecord(p *taskguard.Panic) (command, record string) {
	command = "ze show crashes"
	if p.Report == "" {
		return command, "the newest record"
	}
	return command + " | limit name " + p.Report, "it"
}
