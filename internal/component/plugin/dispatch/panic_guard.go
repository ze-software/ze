// Design: docs/architecture/diagnostics/crash-capture.md -- panic containment per command handler call
// Related: command_timeout.go -- invokeHandlerBounded, whose handler calls stand under this boundary
// Related: plugin_call_watch.go -- the goroutine of a watched plugin call, which stands under it too
// Related: refusal_reporter.go -- the calls of a command's refusal observer, each under its own task

package dispatch

import (
	"errors"
	"log/slog"
	"sync"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The labels of a command handler call in
// ze_task_panics_total{component="command",task="handler"}, and the task label of
// a refusal observer.
const (
	panicComponent      = "command"
	taskHandler         = "handler"
	taskRefusalObserver = "refusal-observer"
)

// lockMayBeHeld is what a contained panic can leave behind. The boundary cannot
// know whether the handler left a lock held, so the text says that it may have,
// which command shows the work that waits for a lock, and what clears it.
const lockMayBeHeld = "This command may have left a lock held: " + hungHandlerFix +
	" shows what waits for a lock, and a restart of ze clears it"

// handlerRestart tells the operator what a contained panic does to the command
// it hit.
const handlerRestart = "only this command ended, with an error to its caller; Ze and every other command keep running. " +
	"Changes the command had begun can be partly made. " + lockMayBeHeld

// observerRestart tells the operator what a contained panic of a refusal
// observer does.
const observerRestart = "only the report of one refused command was lost, so an audit log that lists refused commands can miss it; " +
	"the command had already been refused, and Ze keeps running"

// commandPanicTask is the panic boundary of one command handler call, and of one
// call of a refusal observer.
type commandPanicTask struct {
	guard    *taskguard.Guard
	handler  taskguard.Task
	observer taskguard.Task
}

// commandPanics builds the command guard once, on the first handler call or
// when the metrics registry arrives. The guard follows the package logger, so
// it logs through the one SetLogger installed last.
var commandPanics = sync.OnceValue(func() *commandPanicTask {
	guard := taskguard.New(panicComponent, slogutil.Follow(func() *slog.Logger { return logger() }))
	return &commandPanicTask{
		guard:    guard,
		handler:  guard.Task(taskHandler, handlerRestart),
		observer: guard.Task(taskRefusalObserver, observerRestart),
	}
})

// SetPanicMetrics publishes the command handler boundary's count on reg. The
// plugin server calls it with the registry it publishes its own guards on.
// reg MUST be non-nil.
func SetPanicMetrics(reg metrics.Registry) {
	commandPanics().guard.SetMetricsRegistry(reg)
}

// commandUnit names one invocation for the guard's log line and crash record:
// the registered command name and the operation ID, and no argument the
// operator typed.
func commandUnit(cmdName, opID string) taskguard.Context {
	var tb textbuf.Buffer
	tb.Str(cmdName)
	if opID != "" {
		tb.Str(" (operation-id: ").Str(opID).Byte(')')
	}
	return taskguard.Context{Unit: tb.String()}
}

// handlerPanicRefusal is what the caller of a command whose handler panicked
// reads. It holds nothing of the panic's own text, which can hold data of the
// command: the crash record holds that.
func handlerPanicRefusal(cmdName, opID string, p *taskguard.Panic) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("command failed inside Ze: ").Str(cmdName)
	if opID != "" {
		problem.Str(" (operation-id: ").Str(opID).Byte(')')
	}
	fix := "ze show log recent | limit level err"
	if p.Report != "" {
		fix = "ze show crashes | limit name " + p.Report
	}
	return opererr.New(problem.String(),
		"an internal Ze defect ended the command, and changes it had begun can be partly made. "+
			"Ze keeps running. "+lockMayBeHeld,
		fix)
}

// errPluginCallDefect is what a watched plugin call ends with when Ze's own
// reading of it panicked. The crash record holds the panic.
var errPluginCallDefect = errors.New("an internal Ze defect ended the call to the plugin")

// errHandlerNoAnswer is the answer of a handler that ended its goroutine
// (runtime.Goexit) and returned nothing. It is an error, so that the caller
// never reads the missing answer as a success.
var errHandlerNoAnswer = opererr.New("the command ended without an answer",
	"its handler stopped before it returned, which is a defect in Ze, so ze does not know whether the command took effect",
	"report the command you typed to your Ze maintainer")
