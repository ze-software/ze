// Design: docs/functional-tests.md -- smoke test report, verdict, and case types
// Related: actions.go -- command dispatch; discover.go -- plugin discovery and fixture checks
// Related: verdict.go -- failure classification and running-set verification
package testsmoke

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
)

// ProcessModeInternal and ProcessModeExternal match SystemSubsystemListResponse's
// process-mode values (`internal/component/plugin/server/runtime_inspect.go`).
const (
	ProcessModeInternal = "internal"
	ProcessModeExternal = "external"
)

// FailureClass classifies why a smoke case failed. Zero (`FailureNone`) means
// no failure was detected.
type FailureClass uint8

const (
	FailureNone FailureClass = iota
	FailureCrashRecord
	FailureCrashSignature
	FailureAbsentPlugin
	FailureStartupRefusal
	FailureMidHoldExit
	FailureUncleanStop
	FailureStopTimeout
	FailureWrongProcessMode
	FailureMissingPID
	FailureMissingFixture
)

// String renders a stable kebab-case identifier for human reports and JSON.
func (c FailureClass) String() string {
	switch c {
	case FailureNone:
		return ""
	case FailureCrashRecord:
		return "crash-record"
	case FailureCrashSignature:
		return "crash-signature"
	case FailureAbsentPlugin:
		return "absent-plugin"
	case FailureStartupRefusal:
		return "startup-refusal"
	case FailureMidHoldExit:
		return "mid-hold-exit"
	case FailureUncleanStop:
		return "unclean-stop"
	case FailureStopTimeout:
		return "stop-timeout"
	case FailureWrongProcessMode:
		return "wrong-process-mode"
	case FailureMissingPID:
		return "missing-pid"
	case FailureMissingFixture:
		return "missing-fixture"
	default:
		panic("BUG: testsmoke: unknown FailureClass")
	}
}

// MarshalJSON encodes FailureClass as its kebab-case string name.
func (c FailureClass) MarshalJSON() ([]byte, error) {
	return json.Marshal(c.String())
}

// CaseStatus records the execution outcome of one smoke case.
type CaseStatus uint8

const (
	CaseStatusUnspecified CaseStatus = iota
	CasePassed
	CaseFailed
	CaseSkipped
	// CaseNotRun is a case the run never started, because the run was stopped
	// first. It says nothing about the plugin, and the run did not pass.
	CaseNotRun
)

// String renders the human-readable status label for a smoke case.
func (s CaseStatus) String() string {
	switch s {
	case CaseStatusUnspecified:
		return "unspecified"
	case CasePassed:
		return "PASS"
	case CaseFailed:
		return "FAIL"
	case CaseSkipped:
		return "SKIP"
	case CaseNotRun:
		return "NOT RUN"
	default:
		panic("BUG: testsmoke: unknown CaseStatus")
	}
}

// MarshalJSON encodes CaseStatus as its string label.
func (s CaseStatus) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.String())
}

// PluginEntry describes one registered plugin's identity and package location
// for fixture discovery and smoke execution.
type PluginEntry struct {
	Name              string `json:"name"`
	PackagePath       string `json:"package-path"`
	PackageDir        string `json:"package-dir"`
	RunsInProcessOnly bool   `json:"runs-in-process-only"`
}

// FixtureDirectives holds parsed `# smoke-*:` comment directives from a
// fixture's smoke.ci file.
type FixtureDirectives struct {
	OptOut          bool
	OptOutReason    string
	HasHold         bool
	HoldRaw         string
	Hold            time.Duration
	NoCombine       bool
	NoCombineReason string
}

// MissingFixture names a registered plugin that has no testdata/smoke.ci file.
type MissingFixture struct {
	Plugin       string `json:"plugin"`
	PackagePath  string `json:"package-path"`
	ExpectedPath string `json:"expected-path"`
}

// InvalidOptOut names a fixture whose # smoke-opt-out: (or related smoke
// directive) lacks a valid reason or value.
type InvalidOptOut struct {
	Plugin      string `json:"plugin"`
	FixturePath string `json:"fixture-path"`
	Reason      string `json:"reason"`
}

// CheckReport is the structured result of `le test smoke check`.
type CheckReport struct {
	OK             bool             `json:"ok"`
	Checked        int              `json:"checked"`
	Missing        []MissingFixture `json:"missing,omitempty"`
	InvalidOptOuts []InvalidOptOut  `json:"invalid-opt-outs,omitempty"`
}

// ExitCode returns 0 when every plugin carries a valid smoke fixture or opt-out,
// and 1 otherwise.
func (r CheckReport) ExitCode() int {
	if r.OK {
		return 0
	}
	return 1
}

// Text renders a human-readable summary of the fixture check.
func (r CheckReport) Text() string {
	var tb textbuf.Buffer
	if r.OK {
		tb.Str("smoke check: ok (").Int(int64(r.Checked)).Str(" plugins checked)\n")
		return tb.String()
	}
	tb.Str("smoke check: FAILED (").Int(int64(len(r.Missing))).Str(" missing, ").
		Int(int64(len(r.InvalidOptOuts))).Str(" invalid opt-out)\n")
	for _, m := range r.Missing {
		tb.Str("  missing: ").Str(m.Plugin).Str(" (").Str(m.PackagePath).
			Str("): expected ").Str(m.ExpectedPath).Byte('\n')
	}
	for _, inv := range r.InvalidOptOuts {
		tb.Str("  invalid opt-out: ").Str(inv.Plugin).Str(" (").Str(inv.FixturePath).
			Str("): ").Str(inv.Reason).Byte('\n')
	}
	return tb.String()
}

// SubsystemRow mirrors one row returned by `show system subsystem list | json`.
type SubsystemRow struct {
	Name         string `json:"name"`
	Stage        string `json:"stage"`
	Running      bool   `json:"running"`
	CommandCount int    `json:"command-count"`
	ProcessMode  string `json:"process-mode"`
	PID          int    `json:"pid"`
}

// SubsystemListPayload mirrors the top-level JSON envelope returned by
// `show system subsystem list | json`.
type SubsystemListPayload struct {
	Subsystems []SubsystemRow `json:"subsystems"`
	Count      int            `json:"count"`
}

// CaseEvidence collects all runtime artifacts produced by one smoke case run
// for JudgeCase to classify.
type CaseEvidence struct {
	PluginName              string
	ProcessMode             string
	CrashDir                string
	Stderr                  string
	Stdout                  string
	StderrPath              string
	DaemonExitedBeforeReady bool
	StartedVerified         bool
	StartupCheckClass       FailureClass
	StartupCheckDetail      string
	PostHoldCheckClass      FailureClass
	PostHoldCheckDetail     string
	StopTimedOut            bool
	DaemonExitCode          int
}

// CaseVerdict is the structured pass/fail judgment produced by JudgeCase.
type CaseVerdict struct {
	Plugin       string       `json:"plugin"`
	ProcessMode  string       `json:"process-mode"`
	Passed       bool         `json:"passed"`
	Class        FailureClass `json:"class,omitempty"`
	Match        string       `json:"match,omitempty"`
	Detail       string       `json:"detail,omitempty"`
	EvidencePath string       `json:"evidence-path,omitempty"`
}

// CaseSpec describes one smoke case to execute.
type CaseSpec struct {
	Plugin      PluginEntry
	FixturePath string
	ProcessMode string
}

// CaseOptions configures live smoke case execution.
type CaseOptions struct {
	Root        string
	ZeBin       string
	LEBin       string
	ScratchDir  string
	HoldTime    time.Duration
	CaseBudget  time.Duration
	StopBound   time.Duration
	ExtraEnv    []string
	HostOS      string
	KeepScratch bool
	// Headroom multiplies the case budget and the stop bound when cases share
	// the host (caseHeadroom). Zero and one both leave them as authored.
	Headroom int
}

// CaseResult is the full outcome of executing one smoke case.
type CaseResult struct {
	Plugin      string        `json:"plugin"`
	ProcessMode string        `json:"process-mode"`
	Status      CaseStatus    `json:"status"`
	SkipReason  string        `json:"skip-reason,omitempty"`
	Duration    time.Duration `json:"duration,omitempty"`
	Verdict     CaseVerdict   `json:"verdict"`
}

// SelectionKind records why a smoke run chose its plugin population. Zero
// (`SelectionUnspecified`) is never a valid selection outcome.
type SelectionKind uint8

const (
	SelectionUnspecified SelectionKind = iota
	SelectionNamed
	SelectionAll
	SelectionFullScope
	SelectionPluginHost
	SelectionDependencyClosure
	SelectionEmpty
)

// String renders a stable kebab-case label for SelectionKind.
func (k SelectionKind) String() string {
	switch k {
	case SelectionUnspecified:
		return "unspecified"
	case SelectionNamed:
		return "named"
	case SelectionAll:
		return "all"
	case SelectionFullScope:
		return "full-scope"
	case SelectionPluginHost:
		return "plugin-host"
	case SelectionDependencyClosure:
		return "dependency-closure"
	case SelectionEmpty:
		return "empty"
	default:
		panic("BUG: testsmoke: unknown SelectionKind")
	}
}

// MarshalJSON encodes SelectionKind as its kebab-case string label.
func (k SelectionKind) MarshalJSON() ([]byte, error) {
	return json.Marshal(k.String())
}

// DepsFunc resolves the transitive Go dependency closure (`go list -deps`) for
// each requested plugin import path.
type DepsFunc func(pkgPaths []string) (map[string][]string, error)

// SelectOptions configures plugin selection for a smoke run.
type SelectOptions struct {
	NamedPlugins []string
	All          bool
	Scope        *repochanged.ScopeReport
	DepsFunc     DepsFunc
}

// Selection is the ordered plugin set chosen for a smoke run.
type Selection struct {
	Kind            SelectionKind `json:"kind"`
	Plugins         []PluginEntry `json:"plugins,omitempty"`
	IncludeCombined bool          `json:"include-combined"`
	Reason          string        `json:"reason,omitempty"`
}

// CombinedSkip records one plugin excluded from the combined smoke case and
// why it was excluded.
type CombinedSkip struct {
	Plugin string `json:"plugin"`
	Reason string `json:"reason"`
}

// RunOptions configures `RunSmoke` execution.
type RunOptions struct {
	NamedPlugins []string
	All          bool
	Scope        *repochanged.ScopeReport
	DepsFunc     DepsFunc
	Entries      []PluginEntry
	ZeBin        string
	LEBin        string
	HostOS       string
	HoldTime     time.Duration
	CaseBudget   time.Duration
	StopBound    time.Duration
	KeepScratch  bool
}

// RunReport is the structured result of `le test smoke run` and `le test smoke all`.
type RunReport struct {
	Passed          bool           `json:"passed"`
	SelectionKind   SelectionKind  `json:"selection-kind"`
	SelectionReason string         `json:"selection-reason,omitempty"`
	SelectedPlugins []string       `json:"selected-plugins,omitempty"`
	Message         string         `json:"message,omitempty"`
	Cases           []CaseResult   `json:"cases,omitempty"`
	Combined        *CaseResult    `json:"combined,omitempty"`
	CombinedSkipped []CombinedSkip `json:"combined-skipped,omitempty"`
	PassedCount     int            `json:"passed-count"`
	FailedCount     int            `json:"failed-count"`
	SkippedCount    int            `json:"skipped-count"`
	NotRunCount     int            `json:"not-run-count"`
}

// ExitCode returns 0 when the smoke run passed (including an empty change-set
// intersection), and 1 when any case failed or was never run.
func (r RunReport) ExitCode() int {
	if r.Passed {
		return 0
	}
	return 1
}

// Text renders a human-readable summary of the smoke run, including selected
// plugins, per-case verdicts, skipped cases, combined-case skips, and failure
// evidence paths.
func (r RunReport) Text() string {
	var tb textbuf.Buffer
	if len(r.SelectedPlugins) == 0 && r.Passed {
		if r.Message != "" {
			tb.Str(r.Message).Byte('\n')
			return tb.String()
		}
		tb.Str("smoke run: change set reaches no plugin; 0 cases ran\n")
		return tb.String()
	}

	status := "FAILED"
	if r.Passed {
		status = "PASSED"
	}
	tb.Str("smoke run: ").Str(status).Str(" (").
		Int(int64(r.PassedCount)).Str(" passed, ").
		Int(int64(r.FailedCount)).Str(" failed, ").
		Int(int64(r.SkippedCount)).Str(" skipped")
	if r.NotRunCount > 0 {
		tb.Str(", ").Int(int64(r.NotRunCount)).Str(" not run")
	}
	tb.Byte(')')
	if r.SelectionReason != "" {
		tb.Str(" — ").Str(r.SelectionReason)
	}
	tb.Byte('\n')

	if len(r.SelectedPlugins) > 0 {
		tb.Str("  selected (").Int(int64(len(r.SelectedPlugins))).Str("): ").
			Str(strings.Join(r.SelectedPlugins, ", ")).Byte('\n')
	}

	for _, c := range r.Cases {
		renderCaseLine(&tb, c)
	}

	if r.Combined != nil {
		renderCaseLine(&tb, *r.Combined)
		for _, skip := range r.CombinedSkipped {
			tb.Str("    combined skip: ").Str(skip.Plugin).Str(": ").Str(skip.Reason).Byte('\n')
		}
	}

	return tb.String()
}

func renderCaseLine(tb *textbuf.Buffer, c CaseResult) {
	tb.Str("  [").Str(c.Status.String()).Str("] ").Str(c.Plugin).
		Str(" (").Str(c.ProcessMode).Byte(')')
	switch c.Status {
	case CasePassed:
		if c.Duration > 0 {
			tb.Str(" (").Str(c.Duration.Round(time.Millisecond).String()).Byte(')')
		}
	case CaseSkipped, CaseNotRun:
		if c.SkipReason != "" {
			tb.Str(": ").Str(c.SkipReason)
		}
	case CaseFailed:
		if c.Verdict.Class != FailureNone {
			tb.Str(" [").Str(c.Verdict.Class.String()).Byte(']')
		}
		if c.Verdict.Detail != "" {
			tb.Str(": ").Str(c.Verdict.Detail)
		}
	case CaseStatusUnspecified:
	}
	tb.Byte('\n')
	if c.Status == CaseFailed {
		if c.Verdict.EvidencePath != "" {
			tb.Str("    evidence: ").Str(c.Verdict.EvidencePath).Byte('\n')
		}
	}
}

// SelftestCaseResult records the verdict of one fakecrash selftest case.
type SelftestCaseResult struct {
	Mode            string `json:"mode"`
	ProcessMode     string `json:"process-mode"`
	ExpectedFailure string `json:"expected-failure,omitempty"`
	ActualFailure   string `json:"actual-failure,omitempty"`
	Discriminated   bool   `json:"discriminated"`
	Passed          bool   `json:"passed"`
	Detail          string `json:"detail,omitempty"`
}

// SelftestReport is the structured result of `le test smoke selftest`.
type SelftestReport struct {
	Passed bool                 `json:"passed"`
	Cases  []SelftestCaseResult `json:"cases,omitempty"`
}

// ExitCode returns 0 when every selftest case matched its expected verdict,
// and 1 otherwise.
func (r SelftestReport) ExitCode() int {
	if r.Passed {
		return 0
	}
	return 1
}

// Text renders a human-readable summary of the selftest run.
func (r SelftestReport) Text() string {
	var tb textbuf.Buffer
	status := "FAILED"
	if r.Passed {
		status = "PASSED"
	}
	tb.Str("smoke selftest: ").Str(status).Str(" (").Int(int64(len(r.Cases))).Str(" cases)\n")
	for _, c := range r.Cases {
		verdict := "FAIL"
		if c.Passed {
			verdict = "PASS"
		}
		tb.Str("  [").Str(verdict).Str("] ").Str(c.Mode).Str(" (").Str(c.ProcessMode).Str(")")
		if c.Detail != "" {
			tb.Str(": ").Str(c.Detail)
		}
		tb.Byte('\n')
	}
	return tb.String()
}
