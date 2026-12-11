// Design: docs/architecture/diagnostics/crash-capture.md -- which stored report show crashes reads
// Related: register.go -- offline show crashes fallback
// Related: cmd/show.go -- daemon show crashes handler

package crashes

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Pipe operations `show crashes` owns: `| latest` reads the newest report and
// `| limit name <file>` one stored report.
const (
	PipeOpLatest  = "latest"
	PipeOpLimit   = "limit"
	LimitKeyName  = "name"
	SelectExample = "ze show crashes | limit name <file>"
)

// storedReportsListed bounds the stored reports an unknown-name refusal lists.
const storedReportsListed = 16

// CrashSelection names the report `show crashes` reads from its pipe chain:
// "latest" for `| latest`, a file name for `| limit name <file>`, and empty
// for the listing. Both selectors at once are refused with the reason, never
// answered as the listing.
//
// It reads no positional word: one word typed after `show crashes` reaches it
// as `| limit name <word>`, rewritten by the dispatcher from the default
// selector cmd/register.go declares, and any other word is refused there. The
// `name` kind the key declares refuses an empty word, so the value needs no
// second judgment here.
func CrashSelection(validated command.ValidatedArgs) (selection, refusal string) {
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
		return names[0], ""
	}
	if latest {
		return PipeOpLatest, ""
	}
	return "", ""
}

// RefuseUnknownReport refuses a selection naming no stored report, listing
// the stored reports (newest first, at most storedReportsListed), so an
// unknown name is never answered as a completed "no crash report found". It
// answers nil for the listing, for `| latest` and for a stored report.
// crashlog MUST be initialized before it is called.
func RefuseUnknownReport(selection string) *opererr.Error {
	if selection == "" {
		return nil
	}
	if selection == PipeOpLatest {
		return nil
	}
	summaries := crashlog.ListCrashes()
	for i := range summaries {
		if summaries[i].Name == selection {
			return nil
		}
	}
	var problem textbuf.Buffer
	problem.Str("show crashes: no stored crash report named ").Quoted(selection)
	var why textbuf.Buffer
	if len(summaries) == 0 {
		why.Str("no crash report is stored")
	} else {
		why.Str("the stored crash reports are ")
		for i := range summaries[:min(len(summaries), storedReportsListed)] {
			if i > 0 {
				why.Str(", ")
			}
			why.Str(summaries[i].Name)
		}
		if len(summaries) > storedReportsListed {
			why.Str(" and ").Int(int64(len(summaries) - storedReportsListed)).Str(" more")
		}
	}
	return opererr.New(problem.String(), why.String(), "ze show crashes")
}
