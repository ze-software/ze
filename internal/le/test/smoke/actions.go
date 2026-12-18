// Design: docs/functional-tests.md -- le test smoke command grammar
// Related: register.go -- leroot registration; types.go -- report types and stubs
package testsmoke

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	pluginreg "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/sessionpath"
)

const area = "test smoke"

const (
	verbRun      = "run"
	verbAll      = "all"
	verbCheck    = "check"
	verbSelftest = "selftest"

	pluginKeyword = "plugin"
)

// run, all and selftest each compile a race-enabled daemon and start plugins, so
// each declares Heavy and the dispatcher takes one job slot before its body
// runs. A run inside the functional gating run holds that run's slot already.
// check reads fixture files and compiles nothing, so it is light.
var actions = leaction.New(area,
	leaction.Action{
		Verb:    verbRun,
		Heavy:   true,
		Summary: "run smoke tests for changed or named plugins",
		Why:     "start each selected registered plugin from its own smoke.ci fixture, hold it for a few seconds so background workers run, verify it stays running through the daemon dispatcher, stop it cleanly, and fail on any crash, race, startup refusal, or unclean exit",
		Parameters: []leaction.Parameter{
			{
				Keyword:     pluginKeyword,
				Kind:        leaction.KindString,
				Value:       "name",
				Requirement: leaction.Optional,
				Repeat:      true,
				Help:        "registered plugin name to run (repeatable)",
				Source:      pluginCandidates,
			},
		},
		AnswerArgs: answerRun,
	},
	leaction.Action{
		Verb:    verbAll,
		Heavy:   true,
		Summary: "run smoke tests for all shipped plugins and combined case",
		Why:     "start every registered shipped plugin individually in every applicable process mode and run one combined case merging all combinable fixtures (release and CI full population)",
		Answer:  answerAll,
	},
	leaction.Action{
		Verb:    verbCheck,
		Summary: "check that every shipped plugin has a valid smoke fixture",
		Why:     "verify that every registered shipped plugin has <package>/testdata/smoke.ci or a non-empty # smoke-opt-out: <reason> directive",
		Answer:  answerCheck,
	},
	leaction.Action{
		Verb:    verbSelftest,
		Heavy:   true,
		Summary: "prove smoke harness catches every fakecrash fault mode",
		Why:     "run the zetest-only fakecrash plugin through every failure class (goroutine panic, recovered panic, never started, data race, config refusal, unclean stop, mid-hold exit) and clean mode in both in-daemon and separate-process modes",
		Answer:  answerSelftest,
	},
)

// Actions answers the command surface as data for help, completion, and grammar checks.
func Actions() leaction.List { return actions.Actions() }

// Subs is the action hint rendered by command help.
func Subs() string { return actions.Subs() }

// Answer dispatches one `le test smoke` action.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// pluginCandidates returns registered plugins sorted by name for `plugin <name>` completion.
func pluginCandidates() []leaction.Candidate {
	regs := pluginreg.All()
	sorted := slices.Clone(regs)
	slices.SortFunc(sorted, func(a, b *pluginreg.Registration) int {
		return cmp.Compare(a.Name, b.Name)
	})
	candidates := make([]leaction.Candidate, 0, len(sorted))
	for _, reg := range sorted {
		candidates = append(candidates, leaction.Candidate{
			Value:   reg.Name,
			Summary: firstLine(reg.Description),
		})
	}
	return candidates
}

// firstLine extracts a single trimmed line so completion candidates never carry newlines.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(line)
}

func answerRun(args leaction.Arguments) (any, int) {
	return dispatchSmokeRun(RunOptions{
		NamedPlugins: args.Values(pluginKeyword),
	})
}

func answerAll() (any, int) {
	return dispatchSmokeRun(RunOptions{
		All: true,
	})
}

func dispatchSmokeRun(opts RunOptions) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"test smoke cannot locate the Ze repository root",
			"smoke runs need go.mod and feature-gates.txt to build the race-enabled ze binary",
			"cd into the Ze checkout and rerun ./le test smoke run"))
		return nil, 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)

	report, err := RunSmoke(ctx, root, opts)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"test smoke could not complete the requested run",
			"the run stopped before producing a case report because setup, selection, or compilation failed",
			"./le test smoke check"))
		return nil, 2
	}
	return report, report.ExitCode()
}

func answerCheck() (any, int) {
	report, err := CheckFixtures(nil)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"test smoke check could not inspect plugin smoke fixtures",
			"fixture discovery or reading failed before the coverage report could finish",
			"./le test smoke check"))
		return nil, 2
	}
	return report, report.ExitCode()
}

func answerSelftest() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"test smoke selftest cannot locate the Ze repository root",
			"selftest locates internal/test/plugins/fakecrash/testdata/smoke.ci relative to the repository root",
			"cd into the Ze checkout and rerun ./le test smoke selftest"))
		return nil, 2
	}
	report, err := RunSelftest(context.Background(), root)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"test smoke selftest could not run the fault matrix",
			"selftest failed during setup or race-binary compilation before judging fakecrash",
			"./le test smoke selftest"))
		return nil, 2
	}
	return report, report.ExitCode()
}

type precheckedPlugin struct {
	entry     PluginEntry
	preResult *CaseResult
	runnable  bool
}

// RunSmoke selects registered plugins from opts and validates their fixtures.
// When at least one runnable case exists, it builds one race-instrumented `ze`
// binary. It runs each selected plugin in-daemon and as a separate process,
// and skips separate-process mode for `RunsInProcessOnly` plugins (AC-11).
// When `Selection.IncludeCombined` is true, it also runs the combined case
// (AC-14).
func RunSmoke(ctx context.Context, root string, opts RunOptions) (RunReport, error) {
	if strings.TrimSpace(root) == "" {
		return RunReport{}, opererr.New(
			"cannot run plugin smoke suite with an empty checkout root",
			"smoke runs locate plugin fixtures and build ze relative to the repository root",
			"run ./le test smoke run from inside the Ze repository checkout",
		)
	}

	entries := opts.Entries
	if entries == nil {
		discovered, err := DiscoverPlugins(root)
		if err != nil {
			return RunReport{}, err
		}
		entries = discovered
	}

	sel, err := SelectPlugins(ctx, root, entries, SelectOptions{
		NamedPlugins: opts.NamedPlugins,
		All:          opts.All,
		Scope:        opts.Scope,
		DepsFunc:     opts.DepsFunc,
	})
	if err != nil {
		return RunReport{}, err
	}

	selectedNames := make([]string, len(sel.Plugins))
	for i, entry := range sel.Plugins {
		selectedNames[i] = entry.Name
	}

	report := RunReport{
		SelectionKind:   sel.Kind,
		SelectionReason: sel.Reason,
		SelectedPlugins: selectedNames,
	}

	if len(sel.Plugins) == 0 {
		report.Passed = true
		report.Message = "smoke run: " + sel.Reason
		return report, nil
	}

	hostOS := opts.HostOS
	if hostOS == "" {
		hostOS = runtime.GOOS
	}

	prechecked := make([]precheckedPlugin, len(sel.Plugins))
	runnableCount := 0
	for i, entry := range sel.Plugins {
		item := precheckPluginFixture(entry, hostOS)
		prechecked[i] = item
		if item.runnable {
			runnableCount++
		}
	}

	if runnableCount == 0 {
		for _, item := range prechecked {
			if item.preResult != nil {
				report.Cases = append(report.Cases, *item.preResult)
			}
		}
		if sel.IncludeCombined {
			assembly, combErr := AssembleCombined(sel.Plugins, hostOS)
			if combErr == nil {
				report.CombinedSkipped = assembly.Skipped
			}
			skippedCombined := CaseResult{
				Plugin:      combinedCaseName,
				ProcessMode: ProcessModeInternal,
				Status:      CaseSkipped,
				SkipReason:  "no combinable fixtures",
			}
			report.Combined = &skippedCombined
		}
		tallyRunReport(&report)
		return report, nil
	}

	scratchParent := sessionpath.EnsureScratchRoot(root)
	runDir, mkErr := os.MkdirTemp(scratchParent, "smoke-run-*")
	if mkErr != nil {
		return RunReport{}, opererr.Wrap(mkErr,
			"cannot create smoke run scratch directory",
			"smoke runs require an isolated scratch directory for the race-enabled ze binary and per-case crash dirs",
			"check free space and permissions under tmp/session/ and retry ./le test smoke run",
		)
	}

	dutDir := filepath.Join(runDir, "dut")
	keepRunDir := false
	defer func() {
		_ = os.RemoveAll(dutDir)
		if !keepRunDir {
			_ = os.RemoveAll(runDir)
		}
	}()

	zeBin := opts.ZeBin
	if zeBin == "" {
		built, buildErr := BuildRaceDUT(ctx, root, dutDir)
		if buildErr != nil {
			return RunReport{}, buildErr
		}
		zeBin = built
	}

	casesScratch := filepath.Join(runDir, "cases")
	if mkErr := os.MkdirAll(casesScratch, 0o750); mkErr != nil {
		return RunReport{}, opererr.Wrap(mkErr,
			"cannot create smoke cases scratch directory "+casesScratch,
			"each smoke case requires an isolated working and crash directory",
			"check free space and permissions under "+runDir,
		)
	}

	caseOpts := CaseOptions{
		Root:        root,
		ZeBin:       zeBin,
		LEBin:       opts.LEBin,
		ScratchDir:  casesScratch,
		HoldTime:    opts.HoldTime,
		CaseBudget:  opts.CaseBudget,
		StopBound:   opts.StopBound,
		HostOS:      hostOS,
		KeepScratch: opts.KeepScratch,
	}

	workers := caseWorkers(runnableCount)
	caseOpts.Headroom = caseHeadroom(workers)
	report.Cases = runPluginCases(ctx, prechecked, workers, func(caseCtx context.Context, spec CaseSpec) CaseResult {
		return RunCase(caseCtx, spec, caseOpts)
	})

	if sel.IncludeCombined {
		if stopped := context.Cause(ctx); stopped != nil {
			combined := notRunResult(CaseResult{Plugin: combinedCaseName, ProcessMode: ProcessModeInternal}, stopped)
			report.Combined = &combined
		} else {
			combRes, combSkipped := RunCombinedCase(ctx, sel.Plugins, caseOpts)
			blameStoppedRun(ctx, &combRes)
			report.Combined = &combRes
			report.CombinedSkipped = combSkipped
		}
	}

	tallyRunReport(&report)
	if !report.Passed {
		keepRunDir = true
	}
	if opts.KeepScratch {
		keepRunDir = true
	}
	return report, nil
}

func precheckPluginFixture(entry PluginEntry, hostOS string) precheckedPlugin {
	fixturePath := FixturePath(entry)
	rawFixture, err := os.ReadFile(fixturePath) //nolint:gosec // fixturePath comes from registry discovery
	if err != nil {
		var detail textbuf.Buffer
		if errors.Is(err, os.ErrNotExist) {
			detail.Str("missing smoke fixture for plugin ").Str(entry.Name).
				Str(" (").Str(entry.PackagePath).Str("): expected ").Str(fixturePath)
		} else {
			detail.Str("cannot read smoke fixture ").Str(fixturePath).Str(": ").Err(err)
		}
		res := CaseResult{
			Plugin:      entry.Name,
			ProcessMode: ProcessModeInternal,
			Status:      CaseFailed,
			Verdict: CaseVerdict{
				Plugin:       entry.Name,
				ProcessMode:  ProcessModeInternal,
				Class:        FailureMissingFixture,
				Detail:       detail.String(),
				EvidencePath: fixturePath,
			},
		}
		return precheckedPlugin{entry: entry, preResult: &res}
	}

	dirs, dirIssues := ParseFixtureDirectives(string(rawFixture))
	if len(dirIssues) > 0 {
		res := CaseResult{
			Plugin:      entry.Name,
			ProcessMode: ProcessModeInternal,
			Status:      CaseFailed,
			Verdict: CaseVerdict{
				Plugin:       entry.Name,
				ProcessMode:  ProcessModeInternal,
				Class:        FailureStartupRefusal,
				Detail:       "invalid smoke directive in " + fixturePath + ": " + strings.Join(dirIssues, "; "),
				EvidencePath: fixturePath,
			},
		}
		return precheckedPlugin{entry: entry, preResult: &res}
	}
	if dirs.OptOut {
		res := CaseResult{
			Plugin:      entry.Name,
			ProcessMode: ProcessModeInternal,
			Status:      CaseSkipped,
			SkipReason:  "smoke-opt-out: " + dirs.OptOutReason,
		}
		return precheckedPlugin{entry: entry, preResult: &res}
	}

	rec, parseErr := runner.ParseCIFile(fixturePath)
	if parseErr != nil {
		res := CaseResult{
			Plugin:      entry.Name,
			ProcessMode: ProcessModeInternal,
			Status:      CaseFailed,
			Verdict: CaseVerdict{
				Plugin:       entry.Name,
				ProcessMode:  ProcessModeInternal,
				Class:        FailureStartupRefusal,
				Detail:       "cannot parse smoke fixture " + fixturePath + ": " + parseErr.Error(),
				EvidencePath: fixturePath,
			},
		}
		return precheckedPlugin{entry: entry, preResult: &res}
	}

	if rec.NeedsLinux {
		if hostOS != linuxOS {
			res := CaseResult{
				Plugin:      entry.Name,
				ProcessMode: ProcessModeInternal,
				Status:      CaseSkipped,
				SkipReason:  skipReasonNeedsLinux,
			}
			return precheckedPlugin{entry: entry, preResult: &res}
		}
	}
	if rec.SkipReason != "" {
		res := CaseResult{
			Plugin:      entry.Name,
			ProcessMode: ProcessModeInternal,
			Status:      CaseSkipped,
			SkipReason:  rec.SkipReason,
		}
		return precheckedPlugin{entry: entry, preResult: &res}
	}

	return precheckedPlugin{entry: entry, runnable: true}
}

func tallyRunReport(report *RunReport) {
	report.PassedCount = 0
	report.FailedCount = 0
	report.SkippedCount = 0
	report.NotRunCount = 0
	countOne := func(c CaseResult) {
		switch c.Status {
		case CasePassed:
			report.PassedCount++
		case CaseFailed:
			report.FailedCount++
		case CaseSkipped:
			report.SkippedCount++
		case CaseNotRun:
			report.NotRunCount++
		case CaseStatusUnspecified:
			report.FailedCount++
		}
	}
	for _, c := range report.Cases {
		countOne(c)
	}
	if report.Combined != nil {
		countOne(*report.Combined)
	}
	// A stopped run judged only part of its selection, so it never passes.
	report.Passed = report.FailedCount+report.NotRunCount == 0
}
