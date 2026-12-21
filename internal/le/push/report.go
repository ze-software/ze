// Design: docs/contributing/committing.md -- the push check's answer
// Overview: check.go -- the run this answer reports

package push

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	pushrecord "github.com/ze-software/ze/internal/le/push/record"
	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"
)

// The verdict words a stage row carries.
const (
	verdictPass     = "pass"
	verdictRed      = "red"
	verdictNotRun   = "could not run"
	verdictNotReach = "not reached"
)

// Report is the answer of `./le push check`.
type Report struct {
	// Commit is the HEAD the check started on. Its stages read the working tree
	// as it was when each ran, and Record says so when HEAD moved meanwhile. It
	// is empty, as WorkingTree, Anchor and Upstream are, when the check shared
	// another one (Attached), whose own record names the commit.
	Commit string `json:"commit,omitempty"`
	// WorkingTree is what the working tree held as the check started: clean,
	// uncommitted changes, or unknown with the reason.
	WorkingTree string `json:"working-tree,omitempty"`
	// Anchor is where the change set starts, and Upstream the ref it was
	// computed against.
	Anchor   string `json:"anchor,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	// Code is the exit code: 0 clean, 1 red, 3 could not run.
	Code   int        `json:"code"`
	Stages []StageRow `json:"stages"`
	// LogDir holds every stage's whole log.
	LogDir string `json:"log-dir,omitempty"`
	// Problem says why the check reached no verdict at all, and how to fix it:
	// failure rendered.
	Problem string `json:"problem,omitempty"`
	// failure is the operator error Problem renders.
	failure *opererr.Error
	// Stopped says why the run ended before its last stage.
	Stopped string `json:"stopped,omitempty"`
	// Attached names the log of the check this one shared, when another
	// session was already checking the same tree.
	Attached string `json:"attached,omitempty"`
	// Record says what was written to the push check record, or why nothing.
	Record string `json:"record,omitempty"`
}

// StageRow is one stage of the population and what it answered.
type StageRow struct {
	Name    string  `json:"name"`
	Verdict string  `json:"verdict"`
	Code    int     `json:"code"`
	Seconds float64 `json:"seconds"`
	// Log is the stage's whole output.
	Log string `json:"log,omitempty"`
	// Rerun is the line that runs this stage alone.
	Rerun string `json:"rerun"`
	// Reason says why a stage could not run or was not reached.
	Reason string `json:"reason,omitempty"`
	// Lines are the last lines a red stage or one that could not run printed,
	// where a gate names what it found and its fix.
	Lines []string `json:"failure-lines,omitempty"`
}

// fillStages turns a finished run into the report's rows and exit code.
func fillStages(report *Report, run verifyengine.CheckRun) {
	report.LogDir = run.LogDir
	for _, stage := range run.Stages {
		row := StageRow{
			Name: stage.Identity.Name, Code: stage.Code, Seconds: stage.Seconds, Log: stage.Log,
			Rerun: verifyengine.Invocation(stage.Identity), Reason: stage.Reason,
		}
		switch stage.Verdict {
		case verifyengine.VerdictPass:
			row.Verdict = verdictPass
		case verifyengine.VerdictRed:
			row.Verdict = verdictRed
			row.Lines = stage.Tail
		case verifyengine.VerdictNotRun, verifyengine.VerdictUnspecified:
			row.Verdict = verdictNotRun
			row.Lines = stage.Tail
		}
		report.Stages = append(report.Stages, row)
	}
	for _, identity := range run.Unreached {
		report.Stages = append(report.Stages, StageRow{
			Name: identity.Name, Verdict: verdictNotReach, Rerun: verifyengine.Invocation(identity),
			Reason: "the check stopped before it",
		})
	}
	switch {
	case run.Interrupted:
		report.Stopped = "an interrupt stopped the check"
	case run.Broken != "":
		report.Stopped = run.Broken
	}
	report.Code = codeOf(report, run)
}

// codeOf answers the exit code: red outranks everything, because a red stage
// did judge the change; then any stage that could not run, was not reached,
// or a run that broke, because the check did not judge everything; then
// clean. A run that held no stage judged nothing, so it is not clean.
func codeOf(report *Report, run verifyengine.CheckRun) int {
	reds, notRun := report.counts()
	if reds != 0 {
		return codeRed
	}
	if notRun != 0 {
		return codeNotRun
	}
	if run.Interrupted {
		return codeNotRun
	}
	if run.Broken != "" {
		return codeNotRun
	}
	if len(report.Stages) == 0 {
		return codeNotRun
	}
	return codeClean
}

// counts answers how many stages were red and how many did not reach a verdict.
func (r *Report) counts() (int, int) {
	reds, notRun := 0, 0
	for _, row := range r.Stages {
		switch row.Verdict {
		case verdictRed:
			reds++
		case verdictPass:
		default:
			notRun++
		}
	}
	return reds, notRun
}

// Text prints one line per stage, then every red and every stage that could
// not run with its own last lines and the line that reruns it, then what was
// recorded.
func (r *Report) Text() string {
	var text textbuf.Buffer
	if r.Problem != "" {
		return text.Str(r.Problem).Byte('\n').String()
	}
	if r.Attached != "" {
		return text.Str("push check: shared the check already running over this tree, which exited ").
			Int(int64(r.Code)).Str("; its log is ").Str(r.Attached).Byte('\n').String()
	}
	text.Str("push check of ").Str(r.Commit).Str(" (working tree: ").Str(r.WorkingTree).
		Str("), change set since ").Str(r.Anchor).Str(" (").Str(r.Upstream).Str(")\n")
	width := 0
	for _, row := range r.Stages {
		width = max(width, len(row.Name))
	}
	for _, row := range r.Stages {
		text.Str(padded(verdictLabel(row.Verdict), len(verdictNotReach))).Str("  ").Str(padded(row.Name, width))
		if row.Verdict != verdictNotReach {
			text.Str("  ").Str(strconv.FormatFloat(row.Seconds, 'f', 1, 64)).Byte('s')
		}
		text.Byte('\n')
	}
	reds, notRun := r.counts()
	text.Str("result: ").Int(int64(reds)).Str(" red, ").Int(int64(notRun)).Str(" could not run or not reached, ").
		Int(int64(len(r.Stages) - reds - notRun)).Str(" passed, of ").Int(int64(len(r.Stages))).Str(" stage(s)\n")
	if r.Stopped != "" {
		text.Str("stopped: ").Str(r.Stopped).Byte('\n')
	}
	for _, row := range r.Stages {
		if row.Verdict == verdictPass {
			continue
		}
		if row.Verdict == verdictNotReach {
			continue
		}
		text.Byte('\n').Str(verdictLabel(row.Verdict)).Str(": ").Str(row.Name).Str(" (exit ").Int(int64(row.Code)).Byte(')')
		if row.Reason != "" {
			text.Str(": ").Str(row.Reason)
		}
		text.Byte('\n')
		for _, line := range row.Lines {
			text.Str("  | ").Str(line).Byte('\n')
		}
		if row.Log != "" {
			text.Str("  log: ").Str(row.Log).Byte('\n')
		}
		text.Str("  fix what it names, then rerun it with:\n  ").Str(row.Rerun).Byte('\n')
	}
	if r.Record != "" {
		text.Byte('\n').Str("record: ").Str(r.Record).Byte('\n')
	}
	if r.Code != codeClean {
		text.Str("when every stage is fixed, run the whole check again: ").Str(pushrecord.Command).Byte('\n')
	}
	return text.String()
}

// verdictLabel is a verdict as a row prints it: a red in capitals, so it is
// found on a long list without color.
func verdictLabel(verdict string) string {
	if verdict == verdictRed {
		return "RED"
	}
	return verdict
}

// padded answers value followed by spaces up to width.
func padded(value string, width int) string {
	if len(value) >= width {
		return value
	}
	var text textbuf.Buffer
	text.Str(value)
	for range width - len(value) {
		text.Byte(' ')
	}
	return text.String()
}
