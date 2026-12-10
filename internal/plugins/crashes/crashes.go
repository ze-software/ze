// Design: docs/architecture/diagnostics/crash-capture.md -- offline crash file viewer
// Related: register.go -- the offline show crashes fallback that answers with ShowAnswer
// Related: cmd/show.go -- the daemon show crashes handler that answers with ShowAnswer
//
// Package crashes provides the in-process offline fallback for
// `show crashes [| latest] [| limit name <file>]`. It reads crash files directly
// from disk, so it works when no daemon is reachable -- the situation you are in
// when inspecting a crash, since the daemon has died.

package crashes

import (
	"github.com/ze-software/ze/internal/core/crashlog"
)

// noReportMessage is the answer to a selection that names no stored report.
const noReportMessage = "no crash report found"

// ShowAnswer is the answer of `show crashes` for selection (CrashSelection):
// the listing of every stored report with the readiness block for an empty
// selection, the newest report for "latest", and the named report for a file
// name. found is false when the selection names no stored report; the answer
// then carries only the message that says so.
//
// The daemon handler and the offline fallback both answer with it. The
// fallback runs when the daemon has died, which is exactly when an operator
// reads a crash report, so a different shape offline would mean the answer
// changes with the health of the box.
//
// The caller MUST have run crashlog.Init, which resolves the crash directory:
// the daemon runs it at start, the offline fallback before it calls this.
func ShowAnswer(selection string) (answer map[string]any, found bool) {
	if selection == "" {
		return listAnswer(), true
	}
	var content string
	if selection == PipeOpLatest {
		content = crashlog.LatestCrash()
	} else {
		content = crashlog.ReadCrash(selection)
	}
	if content == "" {
		return map[string]any{"message": noReportMessage}, false
	}
	return map[string]any{"content": content}, true
}

// listAnswer answers the stored artifacts of both kinds, plus the readiness
// block. Readiness travels with the listing rather than under a second noun: an
// operator who sees no kernel report needs to know whether that means no fault
// happened or that nothing was ever going to be captured.
func listAnswer() map[string]any {
	entries := crashlog.CrashListFields()
	answer := map[string]any{
		componentName: entries,
		"count":       len(entries),
		"dir":         crashlog.CrashDir(),
		"readiness":   Readiness("").Fields(),
	}
	if len(entries) == 0 {
		answer["message"] = "no crashes recorded"
	}
	return answer
}
