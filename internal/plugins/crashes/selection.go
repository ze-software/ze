// Design: docs/architecture/diagnostics/crash-capture.md -- which stored report show crashes reads
// Related: register.go -- offline show crashes fallback
// Related: cmd/show.go -- daemon show crashes handler

package crashes

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
)

// Pipe operations `show crashes` owns: `| latest` reads the newest report and
// `| limit name <file>` one stored report.
const (
	PipeOpLatest  = "latest"
	PipeOpLimit   = "limit"
	LimitKeyName  = "name"
	SelectExample = "ze show crashes | limit name <file>"
)

// CrashSelection names the report `show crashes` reads from its pipe chain:
// "latest" for `| latest`, a file name for `| limit name <file>`, and empty
// for the listing. A typed argument, or both selectors at once, is refused
// with the reason, never answered as the listing.
func CrashSelection(validated command.ValidatedArgs) (selection, refusal string) {
	if args := validated.Tokens(); len(args) > 0 {
		return "", "show crashes takes no argument: select a report with | latest or | limit name <file>"
	}
	ops := validated.PipeOperations()
	latest := command.HasPipeOperation(ops, PipeOpLatest)
	names := command.PipeKeyValues(ops, PipeOpLimit, LimitKeyName)
	if len(names) > 1 {
		return "", "show crashes reads one report: give | limit name once"
	}
	if len(names) == 1 {
		if latest {
			return "", "show crashes reads one report: give | latest or | limit name, not both"
		}
		name := strings.TrimSpace(names[0])
		if name == "" {
			return "", "| limit name requires the file name of a stored report"
		}
		return name, ""
	}
	if latest {
		return PipeOpLatest, ""
	}
	return "", ""
}
