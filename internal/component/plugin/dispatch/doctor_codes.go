// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/plugin/dispatch.
// Related: register.go -- registers these codes and their report-bus event codes in init().

package dispatch

import (
	"log/slog"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// CodeDoctorPluginAnswerUndelivered is the doctor diagnostic code "doctor-plugin-answer-undelivered".
	CodeDoctorPluginAnswerUndelivered = "doctor-plugin-answer-undelivered"
	// CodeDoctorCommandEnsureRollbackFailed is the doctor diagnostic code "doctor-command-ensure-rollback-failed".
	CodeDoctorCommandEnsureRollbackFailed = "doctor-command-ensure-rollback-failed"
	// CodeDoctorCommandHandlerHung is the doctor diagnostic code "doctor-command-handler-hung".
	CodeDoctorCommandHandlerHung = "doctor-command-handler-hung"

	// dispatchEventSource preserves the plugin-server report-bus source name.
	dispatchEventSource     = "plugin-server"
	fixShowErrors           = "ze show errors"
	exampleShowDoctor       = "ze show doctor"
	exampleShowErrors       = "ze show errors"
	restartDaemonFix        = "restart ze"
	subjectCutMark          = "..."
	streamingHandlerSubject = "streaming-handler"
)

// logger emits command dispatch logs under the plugin.server log subsystem.
var logger = slogutil.LazyLogger("plugin.server")

// SetLogger replaces the package logger function and returns a restore hook.
func SetLogger(fn func() *slog.Logger) func() {
	orig := logger
	logger = fn
	return func() { logger = orig }
}

// dispatchDoctorDiagnosticCodes is the explanation metadata for the doctor
// codes owned by this package.
var dispatchDoctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  CodeDoctorPluginAnswerUndelivered,
		Title: "Answer to a plugin not delivered",
		Description: "The daemon could not deliver its answer to a plugin's request, so the plugin waits for it until its timeout or goes on without it. " +
			"The event names the plugin and the request. " +
			"The code also reports an answer a plugin gave to a command and ze could not read: the caller gets an error in its place, and the command may have taken effect. " +
			"In the log of a plugin it reports an answer to the daemon that the plugin dropped, because other messages held their connection until its time ran out.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, "ze show diagnostic doctor-plugin-answer-undelivered"},
	},
	{
		Code:  CodeDoctorCommandEnsureRollbackFailed,
		Title: "Config parent created for a command was not removed",
		Description: "A command created a missing config parent before it ran, the command failed, and removing that parent again failed, so an empty parent stays in the configuration. " +
			"The event names its path; delete it with the delete command for that path.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, "ze show diagnostic doctor-command-ensure-rollback-failed"},
	},
	{
		Code:  CodeDoctorCommandHandlerHung,
		Title: "Command handler timed out",
		Description: "A builtin command handler did not return before its execution deadline, so the dispatcher returned a timeout error to the caller instead of wedging the session. " +
			"The event names the command and operation ID. Inspect blocked goroutines and watchdog output to find what the handler is waiting on.",
		Examples: []string{exampleShowDoctor, exampleShowErrors, "ze show system goroutines | limit mode blocked", "ze show system watchdog", "ze show diagnostic doctor-command-handler-hung"},
	},
}

// dispatchEventCodes are the report-bus event codes this package raises.
var dispatchEventCodes = []diagnostic.EventCode{
	{Code: CodeDoctorPluginAnswerUndelivered},
	{Code: CodeDoctorCommandEnsureRollbackFailed},
	{Code: CodeDoctorCommandHandlerHung},
}

func registerDoctorCodes() {
	for _, meta := range dispatchDoctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: dispatch: doctor code registration refused: " + err.Error())
		}
	}
	for _, event := range dispatchEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: dispatch: event code registration refused: " + err.Error())
		}
	}
}

// raiseDispatchEvent raises code as an error event about subject, with
// fixShowErrors as its fix.
func raiseDispatchEvent(code, subject, message string) {
	report.RaiseErrorFix(dispatchEventSource, code, fitSubject(subject), report.FitMessage(message), fixShowErrors)
}

func refusePluginRequestWithFix(subject, message, fix string) {
	if fix == "" {
		fix = fixShowErrors
	}
	report.RaiseErrorFixOnce(dispatchEventSource, diagnostic.CodeDoctorPluginRequestRefused, subject,
		report.FitMessage(message+"; ze raises one such event per plugin in "+rpc.ReportRaiseWindow.String()),
		fix, rpc.ReportRaiseWindow)
}

// fitSubject answers subject cut to the longest subject the report bus accepts,
// at a UTF-8 rune boundary and ending in subjectCutMark when it was cut.
func fitSubject(subject string) string {
	if len(subject) <= report.SubjectMax {
		return subject
	}
	cut := report.SubjectMax - len(subjectCutMark)
	for cut > 0 && !utf8.RuneStart(subject[cut]) {
		cut--
	}
	return subject[:cut] + subjectCutMark
}

// busFix answers fix when the report bus can carry it, and fallback otherwise.
func busFix(fix, fallback string) string {
	if len(fix) <= report.FixMax {
		return fix
	}
	return fallback
}
