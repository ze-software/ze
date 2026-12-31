// Design: docs/architecture/testing/ci-format.md -- what a gating run is
// Detail: budget.go -- the cap each suite runs under
// Overview: binaries.go -- the set every suite in one run executes
//
// run.go builds one isolated set and runs each gating suite under its budget.
// It then evaluates the results and returns one report.
//
// Progress goes to stderr as it happens, while the report payload goes to stdout.
// The child inherits this process's streams for its own output.
// A reader can therefore watch a 600s suite while it runs.

package testfunctional

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/job"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/test/runner"
)

// killedByBudget is what `timeout` answers when it killed the command.
const killedByBudget = 124

// sessionScratch resolves this session's root-relative scratch path without a
// subprocess. Path lookup creates nothing.
func sessionScratch(root string) (string, error) {
	paths, err := lepath.ResolveSession(root, false)
	if err != nil {
		return "", err
	}
	return paths.Scratch, nil
}

// commandLine is the full argv one suite runs: the cap, then the binary, then
// the suite.
//
// `timeout` heads the process group Execute starts it in (runner.StartServerProcess
// sets it up, and timeout's own setpgid keeps it) and signals the whole group on
// expiry, so leaked grandchildren (ze daemons, tacacs mocks) die with it.
func commandLine(suite Suite, set BinarySet) []string {
	argv := suite.Command()
	argv[0] = set.lePath()

	var tb textbuf.Buffer
	full := make([]string, 0, len(argv)+3)
	full = append(full, "timeout", tb.Str("--kill-after=").Str(KillAfter()).String(), suite.Budget())
	return append(full, argv...)
}

// suiteStopGrace is how long an interrupted suite is given after SIGTERM to
// reap children it started in their own process groups before Execute
// escalates to SIGKILL on the suite's group. It stays short enough that a
// TERM-ignoring runner still stops promptly on Ctrl-C.
const suiteStopGrace = 3 * time.Second

// interruptedCode is what a functional action answers when SIGINT or SIGTERM
// stopped it, the shell's number for an interrupt and the verify engine's too.
const interruptedCode = 130

// Execute runs one suite, tees its stdout into runner.SuiteTally, and answers
// its exit status, elapsed seconds, and parsed summary counts.
//
// The suite's `timeout` heads an owned process group (runner.StartServerProcess),
// and the runner it starts is in that group. A canceled ctx sends SIGTERM to the
// suite's group first so `le test bgp` can cancel its context and kill the
// separate process groups of its children (such as a foreground helper and its
// uv/python grandchild, where Linux Pdeathsig reaches only the direct child).
// After suiteStopGrace, StopGroup escalates to SIGKILL on the suite's group and
// joins the sole reaper, which waits for the group to empty before returning.
// The caller MUST read ctx after the call: a canceled run's code is the stop's,
// never a verdict of the suite.
func Execute(ctx context.Context, tc gotoolchain.Toolchain, suite Suite, set BinarySet, cover string) (code, seconds int, tally runner.SuiteTally) {
	if ctx.Err() != nil {
		return gaterun.CannotStart, 0, tally
	}
	argv := commandLine(suite, set)
	//nolint:gosec // argv comes from the suite table and isolated BinarySet built by le
	cmd := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	cmd.Dir = tc.Root
	cmd.Env = coverEnvironment(set.Environment(tc), cover)
	cmd.Stdout = io.MultiWriter(os.Stdout, &tally)
	cmd.Stderr = os.Stderr
	started := time.Now()
	owner, err := runner.StartServerProcess(cmd)
	if err != nil {
		var tb textbuf.Buffer
		gaterun.Note(tb.Str("  cannot run ").Str(argv[0]).Str(": ").Err(err).String())
		return gaterun.CannotStart, int(time.Since(started).Seconds()), tally
	}
	defer func() {
		_ = owner.Close() //nolint:errcheck // StopGroup already ran on cancel; Wait below reports the exit and any lifecycle error
	}()

	select {
	case <-ctx.Done():
		if stopErr := owner.StopGroup(syscall.SIGTERM, suiteStopGrace, interruptedCode); isSuiteCleanupError(stopErr) {
			var tb textbuf.Buffer
			gaterun.Note(tb.Str("      suite ").Str(suite.Name).Str(" was stopped, but its ").Err(stopErr).
				Str("; list them with `ps -A -o pid,pgid,command` and stop them by hand").String())
		}
	case <-owner.Done():
	}

	waitErr := owner.Wait()
	_ = tally.Close() //nolint:errcheck // bounded in-memory line flush after Wait drained stdout copy
	if isSuiteCleanupError(waitErr) {
		var tb textbuf.Buffer
		gaterun.Note(tb.Str("      suite ").Str(suite.Name).Str(" cleanup failed: ").Err(waitErr).String())
	}
	return gaterun.ExitCode(waitErr), int(time.Since(started).Seconds()), tally
}

// isSuiteCleanupError distinguishes process-group lifecycle or signaling
// failures from a bare *exec.ExitError produced by an ordinary non-zero exit.
func isSuiteCleanupError(err error) bool {
	if err == nil {
		return false
	}
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		return slices.ContainsFunc(joined.Unwrap(), isSuiteCleanupError)
	}
	var exit *exec.ExitError
	return !errors.As(err, &exit) || errors.Unwrap(err) != nil
}

// coverEnvironment answers the environment one suite runs under: the binary
// set's own, plus the suite's own GOCOVERDIR when this run records coverage.
//
// It creates the directory, because the Go runtime emits into an existing one
// and otherwise prints "coverage meta-data emit failed" on the child's stderr,
// which changes output a .ci can assert on. childEnv
// (internal/test/runner/runner_exec_util.go) passes this process's environment
// to every process a .ci starts, so one export here reaches every ze the suite
// runs.
func coverEnvironment(environ []string, cover string) []string {
	if cover == "" {
		return environ
	}
	if err := os.MkdirAll(cover, 0o750); err != nil {
		var tb textbuf.Buffer
		gaterun.Note(tb.Str("could not create ").Str(cover).Str(": ").Err(err).String())
	}
	var cov textbuf.Buffer
	return append(environ, cov.Str("GOCOVERDIR=").Str(cover).String())
}

// failureGroupLine is the declared failure group a cap expiry publishes.
//
// A budget expiry has already consumed the full run budget.
// Its failure group therefore includes the same rerun command as an ordinary suite failure.
// functionalSuiteRerun defines that command (internal/le/verify/engine/run.go).
// The failure kind is timeout rather than a failed test.
func failureGroupLine(suite Suite, summary string) string {
	group := map[string]any{
		"group-id": groupID(suite.Name),
		"kind":     "timeout",
		"related":  []string{suite.Name},
		"summary":  summary,
		"rerun":    suite.Rerun(),
		"parallel": "stage",
	}
	raw, err := json.Marshal(group)
	if err != nil {
		// Unreachable: every value above is a string or a []string. Reporting
		// it rather than dropping the line keeps a producer that declared a
		// group from silently declaring none.
		var tb textbuf.Buffer
		return tb.Str("{\"stage\":").Quoted(suite.Name).Str(",\"kind\":\"timeout\"}").String()
	}
	return string(raw)
}

// groupID names the failure group a budget expiry belongs to.
func groupID(suite string) string {
	var tb textbuf.Buffer
	return tb.Str("suite-budget:").Str(suite).String()
}

// Skipped answers the suites ZE_SKIP_SUITES asks the gating run to leave out.
func Skipped() map[string]bool {
	out := map[string]bool{}
	for name := range strings.SplitSeq(env.Get("ze.skip.suites"), ",") {
		if name != "" {
			out[name] = true
		}
	}
	return out
}

var _ = env.MustRegister(env.EnvEntry{
	Key:         "ze.skip.suites",
	Type:        envString,
	Default:     "",
	Description: "comma-separated suite names the gating run leaves out, for a host missing their tooling",
	Private:     true,
})

// Run is what a gating run has seen so far, and the report it prints as it
// goes.
//
// A test can supply a status and duration to this value, then inspect the resulting report.
type Run struct {
	report GatingReport
	index  int
}

// NewRun starts an accounting over total suites, which is the denominator every
// progress line reads.
func NewRun(total int) *Run {
	return &Run{report: GatingReport{
		SuiteTotal:    total,
		DefaultBudget: sharedBudget(),
		WarnPercent:   WarnPercent(),
		Runtimes:      []string{},
		FailedNames:   []string{},
		ExpiredNames:  []string{},
		WarnedNames:   []string{},
		SkippedNames:  []string{},
	}}
}

// sharedBudget is the cap the closing report names, which is the one that
// governs every suite with no budget of its own.
func sharedBudget() string {
	if set := env.Get(envKey(sharedBudgetVar)); set != "" {
		return set
	}
	return DefaultBudget
}

// Report answers what the run has judged so far.
func (r *Run) Report() GatingReport { return r.report }

// Skip records a suite ZE_SKIP_SUITES left out.
func (r *Run) Skip(suite Suite) {
	r.report.SkippedNames = append(r.report.SkippedNames, suite.Name)
}

// Announce prints the progress line, before the suite runs.
func (r *Run) Announce(suite Suite) {
	r.report.Ran++
	r.index++
	var tb textbuf.Buffer
	gaterun.Note("")
	gaterun.Note(tb.Byte('[').Int(int64(r.index)).Byte('/').Int(int64(r.report.SuiteTotal)).
		Str("] suite ").Str(suite.Name).String())
}

// suiteOutcome summarizes the judged population and failure state of one suite run.
type suiteOutcome struct {
	Failed          bool
	ExaminedNothing bool
	DeclaredReason  string
	Executed        int
	Skipped         int
	NativeReport    bool
}

func examinedNothingOutcome(suite Suite, tally runner.SuiteTally) suiteOutcome {
	out := suiteOutcome{
		ExaminedNothing: true,
		Skipped:         tally.SkippedCount,
		DeclaredReason:  suite.AllowAllSkipped,
	}
	if suite.AllowAllSkipped == "" {
		out.Failed = true
	}
	return out
}

func judgeSuiteOutcome(suite Suite, status int, tally runner.SuiteTally) suiteOutcome {
	if status == killedByBudget {
		return suiteOutcome{Failed: true, Executed: tally.Tests, Skipped: tally.SkippedCount}
	}
	if suite.NativeReport {
		return suiteOutcome{Failed: status != 0, NativeReport: true}
	}
	if status != 0 && status != runner.ExitExaminedNothing {
		return suiteOutcome{Failed: true, Executed: tally.Tests, Skipped: tally.SkippedCount}
	}
	if status == runner.ExitExaminedNothing {
		return examinedNothingOutcome(suite, tally)
	}
	if !tally.Seen {
		return examinedNothingOutcome(suite, tally)
	}
	if tally.Tests == 0 {
		return examinedNothingOutcome(suite, tally)
	}
	return suiteOutcome{
		Executed: tally.Tests,
		Skipped:  tally.SkippedCount,
	}
}

func (o suiteOutcome) noteSuffix() string {
	var tb textbuf.Buffer
	if o.NativeReport {
		return ", native report"
	}
	if o.ExaminedNothing {
		tb.Str(", ").Int(int64(o.Executed)).Str(" executed, ").Int(int64(o.Skipped)).Str(" skipped")
		if o.DeclaredReason != "" {
			tb.Str(", examined nothing (declared: ").Str(o.DeclaredReason).Byte(')')
			return tb.String()
		}
		tb.Str(", examined nothing")
		return tb.String()
	}
	tb.Str(", ").Int(int64(o.Executed)).Str(" executed, ").Int(int64(o.Skipped)).Str(" skipped")
	return tb.String()
}

// Record judges one finished suite without a runner summary tally (used when a
// caller evaluates exit code and runtime directly).
func (r *Run) Record(suite Suite, seconds, status int) {
	r.recordTally(suite, seconds, status, runner.SuiteTally{Seen: true, Tests: 1, Passed: 1})
}

// recordTally judges one finished suite from its exit status and parsed runner summary.
//
// A kill is reported only as a kill.
// Every killed suite consumes 100% of its budget, so a separate warning would hide the kill line.
func (r *Run) recordTally(suite Suite, seconds, status int, tally runner.SuiteTally) {
	budget := suite.Budget()
	allowed := DurationSeconds(budget)
	percent := 0
	outcome := judgeSuiteOutcome(suite, status, tally)
	suffix := outcome.noteSuffix()

	var tb textbuf.Buffer
	if allowed > 0 {
		percent = seconds * 100 / allowed
		gaterun.Note(tb.Str("      suite ").Str(suite.Name).Str(" took ").Int(int64(seconds)).
			Str("s of its ").Str(budget).Str(" budget (").Int(int64(percent)).Str("%)").Str(suffix).String())
		tb.Reset()
		r.report.Runtimes = append(r.report.Runtimes, tb.Str("  ").Str(suite.Name).Byte(' ').
			Int(int64(seconds)).Str("s of ").Str(budget).Str(" (").Int(int64(percent)).Str("%)").Str(suffix).String())
	} else {
		gaterun.Note(tb.Str("      suite ").Str(suite.Name).Str(" took ").Int(int64(seconds)).
			Str("s (budget ").Str(budget).
			Str(" is not a duration this report can measure against)").Str(suffix).String())
		tb.Reset()
		r.report.Runtimes = append(r.report.Runtimes, tb.Str("  ").Str(suite.Name).Byte(' ').
			Int(int64(seconds)).Str("s of ").Str(budget).Str(" (unmeasurable budget)").Str(suffix).String())
	}

	switch {
	case status == killedByBudget:
		summary := expirySummary(suite, budget)
		tb.Reset()
		tb.SetColor(true)
		gaterun.Note(tb.Colored(textbuf.C.BoldRed).Str("BUDGET EXPIRED  ").Str(summary).
			Str(". The test failures above are that kill, not the product.").
			Colored(textbuf.C.Reset).String())
		tb.Reset()
		gaterun.Note(tb.Str("VERIFY FAILURE GROUP: ").Str(failureGroupLine(suite, summary)).String())
		r.report.ExpiredNames = append(r.report.ExpiredNames, suite.Name)
	case allowed > 0 && percent >= r.report.WarnPercent:
		tb.Reset()
		tb.SetColor(true)
		gaterun.Note(tb.Colored(textbuf.C.BrightYellow).Str("BUDGET WARNING  suite ").Str(suite.Name).
			Str(" used ").Int(int64(percent)).Str("% of its ").Str(budget).
			Str(" budget, and the warning level is ").Int(int64(r.report.WarnPercent)).
			Str("%. Make the suite faster or raise ").Str(suite.BudgetVar()).
			Str(" before it becomes a kill.").Colored(textbuf.C.Reset).String())
		r.report.WarnedNames = append(r.report.WarnedNames, suite.Name)
	}

	if outcome.Failed {
		r.report.FailedNames = append(r.report.FailedNames, suite.Name)
	}
}

// expirySummary is the sentence a kill is reported with, in the report and in
// the declared failure group alike, so the two cannot disagree.
func expirySummary(suite Suite, budget string) string {
	var tb textbuf.Buffer
	return tb.Str("suite ").Str(suite.Name).Str(" reached its ").Str(budget).
		Str(" wall-clock budget (").Str(suite.BudgetVar()).Str(") and was killed").String()
}

// ciGoTestPackages derives every Go package that a .ci command compiles inside
// its own deadline. The retired Make prerequisite derived the same set from
// `cmd=...:exec=go test ...` lines. Keeping the derivation here prevents a new
// fixture from gaining a cold compile without joining the warmup.
func ciGoTestPackages(root string) ([]string, error) {
	packages := map[string]bool{}
	testRoot := filepath.Join(root, "test")
	err := filepath.WalkDir(testRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".ci" {
			return nil
		}
		raw, err := os.ReadFile(path) //nolint:gosec // the repository tool reads its own test corpus
		if err != nil {
			return err
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			command, found := strings.CutPrefix(strings.TrimSpace(line), "cmd=")
			if !found {
				continue
			}
			_, command, found = strings.Cut(command, "exec=go test ")
			if !found {
				continue
			}
			for token := range strings.FieldsSeq(command) {
				token, _, _ = strings.Cut(strings.Trim(token, `"'`), ":")
				if strings.HasPrefix(token, "./") {
					packages[token] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(packages) == 0 {
		return nil, errors.New("no .ci-invoked Go package was found")
	}
	out := make([]string, 0, len(packages))
	for name := range packages {
		out = append(out, name)
	}
	slices.Sort(out)
	return out, nil
}

// warmCITestPackages removes compilation from each fixture's behavioral
// deadline. It intentionally uses the bare tag set that the .ci commands use;
// a tagged build would populate a different Go cache entry.
func warmCITestPackages(tc gotoolchain.Toolchain) error {
	packages, err := ciGoTestPackages(tc.Root)
	if err != nil {
		return fmt.Errorf("derive .ci Go packages: %w", err)
	}
	var tb textbuf.Buffer
	gaterun.Note(tb.Str("Warming build cache for ").Int(int64(len(packages))).
		Str(" .ci-invoked package(s)...").String())
	argv := append([]string{"go", testWord, goTestRunFlag, "^$", "-count=1"}, packages...)
	if code := gaterun.Stream(argv, tc.Root, tc.Environment(gotoolchain.EnvOptions{Test: true, Procs: true})); code != 0 {
		return fmt.Errorf("warm .ci Go packages: exit %d", code)
	}
	return nil
}

// runGating runs every gating suite the operator and the suite map leave in,
// in order, under its own budget.
//
// The run list is the plan `le test functional preview` prints, so an operator who
// asked which suites would run reads the decision this loop then takes
// (planRun, suitemap.go).
//
// One isolated binary set serves the whole run, built once and removed however
// the run returns: a finished run, a red one, and one SIGINT or SIGTERM stopped
// (ctx, rooted by the action). A SIGKILL or the OOM killer runs no Go code, so
// the set outlives those.
//
// The run list is decided before anything is built, so the denominator every
// progress line reads and the suites the loop starts are one decision
// (gatingRunList, suitemap.go). A suite the operator skipped is recorded, which
// is what the closing report names.
//
// The payload is nil when the run never started.
// A zero GatingReport is not an empty run because its Text renders "PASS all 0 suites" in green.
// Returning it after a refused run list or failed build would falsely report a pass.
func runGating(ctx context.Context, tc gotoolchain.Toolchain) (any, int) {
	plan, err := planRun(tc.Root)
	if err != nil {
		gaterun.Note(reportLine(err))
		return nil, 1
	}

	// The commit is read before anything is built, so the map this run may
	// publish names the tree its binaries were compiled from. Several sessions
	// share this checkout and a full run takes an hour, so the commit can move
	// while the suites run (newSuiteRecording, suitemap.go).
	recording := newSuiteRecording(job.Head(tc.Root))

	gaterun.Note(plan.Report.Text())
	run := NewRun(len(plan.Running))
	for _, suite := range plan.Skipped {
		run.Skip(suite)
	}

	covers, err := coverRoot(tc.Root)
	if err != nil {
		gaterun.Note(reportLine(err))
		return nil, 1
	}
	if err := warmCITestPackages(tc); err != nil {
		gaterun.Note(reportLine(err))
		return nil, 1
	}
	if ctx.Err() != nil {
		return interrupted("before the binary set was built", len(plan.Running))
	}
	set, err := PrepareFor(tc, "functional", plan.Running)
	if err != nil {
		gaterun.Note(reportLine(err))
		return nil, 1
	}
	return runPrepared(ctx, tc, plan.Running, set, covers, run, recording)
}

// runPrepared runs suites on set, in order, and removes set however the loop
// ends.
//
// A canceled ctx stops the run where it is: the in-flight suite's process
// group is killed and awaited (Execute), its raw coverage directory is removed
// rather than reduced, and no later suite starts. Nothing is recorded or
// published for an interrupted run, because a suite map missing the suites it
// never ran would read as a map of the whole tree, and its payload is nil for
// the reason the zero GatingReport is (runGating).
func runPrepared(ctx context.Context, tc gotoolchain.Toolchain, suites []Suite, set BinarySet, covers string, run *Run, recording *suiteRecording) (any, int) {
	defer Release(set)

	for index, suite := range suites {
		if ctx.Err() != nil {
			return interrupted("between suites", len(suites)-index)
		}
		run.Announce(suite)
		cover, reduce := suiteCoverage(tc, suite, covers)
		code, seconds, tally := Execute(ctx, tc, suite, set, cover)
		if ctx.Err() != nil {
			if cover != "" {
				removeTree(cover)
			}
			var tb textbuf.Buffer
			return interrupted(tb.Str("during suite ").Str(suite.Name).String(), len(suites)-index-1)
		}
		run.recordTally(suite, seconds, code, tally)
		recording.record(suite.Name, reduce())
	}
	publishSuiteMap(tc.Root, covers, recording)

	report := run.Report()
	if len(report.FailedNames) > 0 {
		return report, 1
	}
	return report, 0
}

// interrupted says where a SIGINT or SIGTERM stopped a gating run and how many
// suites it never started, and answers the interrupt's code with no payload.
func interrupted(where string, notStarted int) (any, int) {
	var tb textbuf.Buffer
	gaterun.Note(tb.Str("functional: interrupted ").Str(where).Str("; ").Int(int64(notStarted)).
		Str(" suite(s) not started, and no suite map was published").String())
	return nil, interruptedCode
}

// reportLine spells one failure the way every ported le tool spells it.
func reportLine(err error) string {
	var tb textbuf.Buffer
	return tb.Str("error: ").Err(err).String()
}

// suiteCoverage answers the directory one suite records coverage into, and the
// reduction to run once that suite has finished. An empty directory and a
// reduction that does nothing are the answer when ZE_COVER is off.
//
// Both callers of Execute go through here because the alternative was measured:
// the gating loop set GOCOVERDIR and the single-suite action passed a literal
// empty string, so `ZE_COVER=1 ./le test functional <suite>` built instrumented
// binaries, collected nothing, printed "GOCOVERDIR not set, no coverage data
// emitted" from every ze it started, and exited 0
// (plan/journal/enabled-gate-discards-settings.md). One producer for the
// decision is what stops a second call site from answering it differently.
func suiteCoverage(tc gotoolchain.Toolchain, suite Suite, covers string) (cover string, reduce func() []string) {
	if covers == "" {
		return "", func() []string { return nil }
	}
	cover = filepath.Join(covers, suite.Name)
	removeTree(cover)
	return cover, func() []string { return reduceCoverage(tc, suite, cover) }
}

// reduceCoverage reduces one suite's raw coverage directory to the packages
// that suite reached, and removes the raw directory.
//
// A suite that recorded nothing answers an empty set, which the recording keeps
// and publish omits from the map. A reduction that FAILED answers the same
// empty set and says so on stderr: both leave the suite out of the map, which
// makes it unknown to the next reader and therefore always run, and the run log
// is where the two are told apart.
func reduceCoverage(tc gotoolchain.Toolchain, suite Suite, cover string) []string {
	defer removeTree(cover)

	files, bytes := treeSize(cover)
	reached, err := reachedPackages(tc, cover)
	if err != nil {
		var tb textbuf.Buffer
		gaterun.Note(tb.Str("      suite ").Str(suite.Name).
			Str(" recorded coverage this run could not reduce: ").Err(err).String())
		return nil
	}

	var tb textbuf.Buffer
	gaterun.Note(tb.Str("      suite ").Str(suite.Name).Str(" reached ").Int(int64(len(reached))).
		Str(" package(s), from ").Int(int64(files)).Str(" profile file(s) of ").
		Int(bytes / 1024).Str(" KiB").String())
	return reached
}

// publishSuiteMap writes the map a whole instrumented gating run recorded.
//
// A run with coverage off recorded nothing and writes nothing. A run that left
// a suite out publishes nothing either, and says why: the refusal lives in
// publish (suitemap.go), because the map's one meaning is what makes a partial
// one wrong.
func publishSuiteMap(root, covers string, recording *suiteRecording) {
	if covers == "" {
		return
	}
	omitted, err := recording.publish(root)
	var tb textbuf.Buffer
	if len(omitted) > 0 {
		gaterun.Note(tb.Str("functional: ").Int(int64(len(omitted))).
			Str(" suite(s) recorded no package and are left out of the suite map, so they always run: ").
			Str(strings.Join(omitted, ", ")).String())
		tb.Reset()
	}
	if err != nil {
		gaterun.Note(reportLine(err))
		return
	}
	gaterun.Note(tb.Str("functional: the suite map at ").Str(suiteMapPath).
		Str(" now records what this run reached").String())
}

// treeSize answers how many files a directory holds and how many bytes they
// take, which is the coverage run's own size record.
func treeSize(dir string) (files int, bytes int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	for _, entry := range entries {
		if entry.IsDir() {
			subFiles, subBytes := treeSize(filepath.Join(dir, entry.Name()))
			files += subFiles
			bytes += subBytes
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files++
		bytes += info.Size()
	}
	return files, bytes
}
