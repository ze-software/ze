package testqemu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/test/runner"
)

// VALIDATES: the run reads its knobs from the environment the native host
// action exports, defaults every one of them, and refuses to start outside the
// guest.
// PREVENTS: host and guest actions reading different variables or defaulting to
// different concurrency.

func TestTheRunReadsEveryKnobFromTheEnvironment(t *testing.T) {
	t.Setenv("ZE_BIN", "bin/ze-linux-arm64")
	t.Setenv("ZE_STRIPPED_BIN", "bin/ze-stripped-linux-arm64")
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_QEMU_SKIP_SUITES", "web, editor ,,")
	t.Setenv("ZE_QEMU_PARALLEL", "8")
	t.Setenv("ZE_QEMU_SUITE_TIMEOUT", "1200s")
	t.Setenv("GOCACHE", "/cache/build")
	t.Setenv("GOMODCACHE", "/cache/mod")

	run := newAllTests()
	if run.ZeBin != "bin/ze-linux-arm64" || run.StrippedBin != "bin/ze-stripped-linux-arm64" {
		t.Errorf("the binaries are %q and %q", run.ZeBin, run.StrippedBin)
	}
	if run.Parallel != "8" || run.Timeout != "1200s" {
		t.Errorf("concurrency is %q and the cap is %q", run.Parallel, run.Timeout)
	}
	if run.BuildCache != "/cache/build" || run.ModuleCache != "/cache/mod" {
		t.Errorf("the caches are %q and %q", run.BuildCache, run.ModuleCache)
	}
	// The blank and empty members are dropped: a trailing comma in the make
	// variable must not become a suite named "".
	if len(run.Skip) != 2 || run.Skip[0] != "web" || run.Skip[1] != "editor" {
		t.Errorf("the skip list is %v, want exactly [web editor]", run.Skip)
	}
}

// Every knob has one native default. A different silent default would change
// the nightly run even though no action that names the knob changed.
func TestEveryKnobHasTheNativeDefault(t *testing.T) {
	for _, key := range []string{
		"ZE_BIN", "ZE_STRIPPED_BIN", "ZE_TEST_BIN", "LE_TEST_BIN",
		"ZE_QEMU_SKIP_SUITES", "ZE_QEMU_PARALLEL", "ZE_QEMU_SUITE_TIMEOUT",
		"GOCACHE", "GOMODCACHE",
	} {
		t.Setenv(key, "")
	}
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	run := newAllTests()
	if run.Workspace != GuestWorkspace || run.BinDir != guestBinDir {
		t.Errorf("the guest paths are %q and %q", run.Workspace, run.BinDir)
	}
	// No operator cap: each suite then takes its own derived cap
	// (TestEachSuiteCapDerivesFromItsFunctionalBudget).
	if run.Parallel != defaultParallel || run.Timeout != "" {
		t.Errorf("the defaults are %q and %q, want %q and no operator cap",
			run.Parallel, run.Timeout, defaultParallel)
	}
	if len(run.Skip) != 1 || run.Skip[0] != defaultSkip {
		t.Errorf("the default skip list is %v, want exactly [%s]", run.Skip, defaultSkip)
	}
	if run.ZeBin != "bin/ze" || run.StrippedBin != "bin/ze-stripped" {
		t.Errorf("the default binaries are %q and %q", run.ZeBin, run.StrippedBin)
	}
	// The caches have NO default: they are the one pair the host action must
	// supply and the guest action refuses to guess.
	if run.BuildCache != "" || run.ModuleCache != "" {
		t.Errorf("the caches defaulted to %q and %q, and a default here would hide the refusal",
			run.BuildCache, run.ModuleCache)
	}
}

// When typed on a build host, the command refuses to run. The repository is not
// mounted where the guest expects it. This command must never run the guest's
// plan against a developer tree.
func TestTheVerbRefusesToRunOutsideTheGuest(t *testing.T) {
	if _, err := os.Stat(GuestWorkspace); err == nil {
		t.Skip("this machine has a /workspace, so the refusal cannot be observed here")
	}

	payload, code := Answer([]string{"all"})
	if code == 0 {
		t.Errorf("the run answered code 0 outside the guest, with payload %v", payload)
	}
	// A run that never started answers NO payload. An empty report beside a
	// non-zero code renders "ALL PHASES PASSED", which is a verdict over
	// nothing (plan/journal/declared-format-contradicts-payload.md).
	if payload != nil {
		t.Errorf("a run that never started answered the payload %v", payload)
	}
}

// The same guard at the rendering, for any caller that holds a report rather
// than the command's answer.
func TestAReportOfNoPhasesDoesNotRenderAsSuccess(t *testing.T) {
	text := (AllTestsReport{}).Text()
	if strings.Contains(text, "PASSED") {
		t.Errorf("a report of no phases renders %q, which claims a verdict over nothing", text)
	}
	if text != "no phase ran\n" {
		t.Errorf("a report of no phases renders %q", text)
	}
}

// A binary path named by the host is resolved as follows. An ABSOLUTE path is
// used as it is. A relative path is relative to the workspace. The native host
// action passes relative paths. An operator who debugs by hand passes absolute paths.
func TestABinaryPathIsResolvedAgainstTheWorkspaceOnlyWhenItIsRelative(t *testing.T) {
	run := &allTestsRun{Workspace: "/workspace"}

	if got := run.workspacePath("bin/ze"); got != "/workspace/bin/ze" {
		t.Errorf("a relative path resolved to %q", got)
	}
	if got := run.workspacePath("/elsewhere/ze"); got != "/elsewhere/ze" {
		t.Errorf("an absolute path resolved to %q", got)
	}
}

// The shim is rebuilt over whatever was there. A VM that ran once already holds
// the last run's links, and a shim that refused to replace them would exec the
// previous run's binaries. The shim now holds a copy of this run's binary
// (alltests_shim.go, shim), so the check is that copy's bytes.
func TestTheShimReplacesTheLinksAPreviousRunLeft(t *testing.T) {
	run := vmFixture(t)
	if err := os.MkdirAll(run.BinDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	stale := filepath.Join(run.BinDir, "ze")
	if err := os.Symlink("/nowhere/ze", stale); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if err := run.shim(); err != nil {
		t.Fatalf("shim: %v", err)
	}
	requireShimCopy(t, stale, filepath.Join(run.Workspace, run.ZeBin))
}

// The shim links ze-fakefilter from beside ZE_BIN. A guest run is
// LE_TEST_NO_BUILD and the runner finds the forked test plugin only on the
// child PATH, which is the shim directory, so a missing link leaves
// test/plugin/filter-wire-thirdparty-compiled-in.ci with "not found". The
// container probe is linked the same way when absent, so
// test/container/container-start.ci names the path it should have been built at.
func TestTheShimLinksTheFakeFilterPluginBesideZe(t *testing.T) {
	run := vmFixture(t)
	run.ZeBin = filepath.Join("tmp", "guest", "ze")
	// The shim copies the daemon it names, so that daemon has to exist, as
	// verify already requires before any run reaches the shim.
	writeExecutable(t, run.Workspace, run.ZeBin)

	if err := run.shim(); err != nil {
		t.Fatalf("shim: %v", err)
	}
	for _, name := range []string{runner.FakeFilterBinary, runner.ContainerProbeBinary} {
		target, err := os.Readlink(filepath.Join(run.BinDir, name))
		if err != nil {
			t.Errorf("the shim holds no %s: %v", name, err)
			continue
		}
		if want := filepath.Join(run.Workspace, "tmp", "guest", name); target != want {
			t.Errorf("%s links %q, want %q beside ZE_BIN", name, target, want)
		}
	}
}

// The summary counts what ran and what was skipped. An hour-long run's phases
// scrolled past long ago, so this line is what a reader acts on.
func TestTheSummaryCountsWhatRanAndWhatWasSkipped(t *testing.T) {
	report := AllTestsReport{
		Planned: []string{"functional/encode", "functional/web", "unit tests"},
		Phases: []PhaseResult{
			{Name: "functional/encode", Code: 0},
			{Name: "functional/web", Skipped: true, Reason: "ZE_QEMU_SKIP_SUITES"},
			{Name: "unit tests", Code: 0},
		},
	}

	text := report.Text()
	if !strings.Contains(text, "2 ran, 1 skipped") {
		t.Errorf("the summary is %q, want it to count 2 ran and 1 skipped", text)
	}
	if !strings.Contains(text, "ALL PHASES PASSED") {
		t.Errorf("a run with no failure does not say so: %q", text)
	}

	report.Failed = []string{"functional/encode"}
	if text := report.Text(); !strings.Contains(text, "FAILED: functional/encode") {
		t.Errorf("a run with a failure does not name it: %q", text)
	}
}

// A skipped phase is not a failure. Counting one would turn the default skip
// list into a red run on every night.
func TestASkippedPhaseIsNeverCountedAsAFailure(t *testing.T) {
	var report AllTestsReport
	report.add(PhaseResult{Name: "functional/web", Skipped: true, Code: 1})

	if len(report.Failed) != 0 {
		t.Errorf("a skipped phase was counted as a failure: %v", report.Failed)
	}
}

// VALIDATES: a run that stopped before its last phase never renders as passed,
// and names what it did not reach.
// PREVENTS: the 2026-09-05 run's answer. It died inside functional/firewall and
// reported the drop, so a reader learned that the run failed and not that two
// thirds of its population never started. A report that carries only the phases
// it reached cannot tell a whole run from a third of one.
func TestARunThatStoppedEarlyNamesWhatItDidNotReach(t *testing.T) {
	report := AllTestsReport{
		Planned: []string{"functional/firewall", "functional/policy", "unit tests"},
		Phases:  []PhaseResult{{Name: "functional/firewall", Code: 0, Counted: true, Tests: 25}},
	}

	unreached := report.Unreached()
	if len(unreached) != 2 || unreached[0] != "functional/policy" || unreached[1] != "unit tests" {
		t.Fatalf("the unreached phases are %v, want [functional/policy unit tests]", unreached)
	}

	text := report.Text()
	if strings.Contains(text, "ALL PHASES PASSED") {
		t.Errorf("a run that reached one of three phases renders as a pass:\n%s", text)
	}
	for _, want := range []string{"NOT REACHED", "functional/policy", "unit tests"} {
		if !strings.Contains(text, want) {
			t.Errorf("the summary does not carry %q:\n%s", want, text)
		}
	}
}

// A phase that was SKIPPED was reached: the run decided about it and said so.
// Counting one as unreached would make every default run render as stopped.
func TestASkippedPhaseCountsAsReached(t *testing.T) {
	report := AllTestsReport{
		Planned: []string{"functional/web"},
		Phases:  []PhaseResult{{Name: "functional/web", Skipped: true, Reason: "ZE_QEMU_SKIP_SUITES"}},
	}
	if unreached := report.Unreached(); len(unreached) != 0 {
		t.Errorf("a skipped phase is reported as unreached: %v", unreached)
	}
	if !strings.Contains(report.Text(), "ALL PHASES PASSED") {
		t.Errorf("a run whose only phase was skipped does not pass:\n%s", report.Text())
	}
}

// The population is stated before the first child, so it is in the report even
// when the run answers for none of it.
func TestTheRunStatesItsWholePopulationBeforeItStarts(t *testing.T) {
	planned := plannedPhases()
	if len(planned) != len(vmSuites)+phaseCount {
		t.Fatalf("%d phases planned, want one per suite plus %d", len(planned), phaseCount)
	}
	for i, suite := range vmSuites {
		if planned[i] != "functional/"+suite.Name {
			t.Errorf("planned phase %d is %q, want %q", i, planned[i], "functional/"+suite.Name)
		}
	}

	// The planned name and the reported name are the same string. A phase whose
	// two names disagree would read as one that never ran.
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	report, _ := run.Execute()
	if unreached := report.Unreached(); len(unreached) != 0 {
		t.Errorf("a whole run reports unreached phases: %v", unreached)
	}
}
