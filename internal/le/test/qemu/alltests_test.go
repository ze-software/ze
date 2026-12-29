package testqemu

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
	testfunctional "github.com/ze-software/ze/internal/le/test/functional"
)

// VALIDATES: the in-VM run covers EVERY functional suite this repository
// declares, refuses to start when it cannot, and names each phase it ran.
// PREVENTS: the defect measured in the former shell driver on 2026-08-26. It
// had 25 hand-written `fsuite` lines while the suite table declared 29. runner,
// flow-export, vpp and web appeared nowhere, so they never executed in the VM.
// Four of the driver's own comments said a suite left off that list "would
// execute NOWHERE". This run's completeness guard makes that silent failure
// impossible.

// recorder is a child runner that answers a fixed code and remembers every
// command line it receives. This lets a case assert the ABSOLUTE number of
// commands that a run emitted.
//
// It writes the runner's own summary line into the tally, because a suite that
// prints none is a failure the run reports (suite, alltests.go). A case that
// wants that branch drives it through failTally.
type recorder struct {
	code  map[string]int
	calls [][]string
	envs  [][]string
}

func (r *recorder) run(argv, environ []string, tally io.Writer) int {
	r.calls = append(r.calls, argv)
	r.envs = append(r.envs, environ)
	if tally != nil {
		if slices.Contains(argv, "go") && slices.Contains(argv, goTestVerb) {
			for _, word := range argv {
				if strings.HasPrefix(word, "./") {
					fmt.Fprintf(tally, "ok  \tgithub.com/ze-software/ze%s\t0.010s\n", strings.TrimPrefix(strings.TrimSuffix(word, "/..."), ".")) //nolint:errcheck // in-memory writer
				}
			}
		} else {
			fmt.Fprintf(tally, "pass  7/7  100.0%%  1.0s\n") //nolint:errcheck // in-memory writer
		}
	}
	return r.code[strings.Join(argv, " ")]
}

// linuxUnitPackage is the one package of vmFixture's workspace whose unit tests
// only Linux builds. The unit phase runs such packages and nothing else, so it
// is skipped in a workspace that holds none.
const linuxUnitPackage = "internal/core/added"

// vmFixture builds a workspace that passes every precondition: the three
// binaries, a feature-gates file, each integration package directory, and one
// Linux-only unit test.
func vmFixture(t *testing.T) *allTestsRun {
	t.Helper()
	workspace := t.TempDir()

	writeFile(t, workspace, "feature-gates.txt", "ze_bgp on\nze_ssh on\nnot_a_tag on\nze_bgp on\n")
	for _, bin := range []string{"bin/ze", "bin/ze-stripped", "bin/ze-stripped-flow"} {
		writeExecutable(t, workspace, bin)
	}
	for _, pkg := range integrationPackages {
		if err := os.MkdirAll(filepath.Join(workspace, strings.TrimSuffix(pkg, "/...")), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", pkg, err)
		}
	}
	writeFile(t, workspace, linuxUnitPackage+"/kernel_linux_test.go", "package added\n")

	return &allTestsRun{
		Workspace:       workspace,
		Look:            func(name string) (string, error) { return "/usr/sbin/" + name, nil },
		BinDir:          filepath.Join(t.TempDir(), "bin"),
		ZeBin:           "bin/ze",
		StrippedBin:     "bin/ze-stripped",
		StrippedFlowBin: "bin/ze-stripped-flow",
		Skip:            []string{functionalWeb},
		Parallel:        "4",
		Timeout:         "900s",
		BuildCache:      filepath.Join(workspace, "cache", "go-build"),
		ModuleCache:     filepath.Join(workspace, "cache", "go-mod"),
		Note:            func(string) {},
	}
}

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
	}
	if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// writeExecutable puts one of the run's daemon binaries in the workspace.
//
// It is a real static ELF, not a shell script: verify() reads the file's
// PT_INTERP header and refuses a binary the musl guest cannot exec, so a
// fixture that is not an ELF would fail every case in this package
// (runnableInGuest, alltests_binary_test.go).
func writeExecutable(t *testing.T, root, rel string) {
	t.Helper()
	path := writeBinary(t, root, rel, staticELF())

	// The fixture has to satisfy the run's own precondition, or every case in
	// this package would be measuring the refusal rather than the run.
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("the fixture binary %s is not executable: %v", rel, err)
	}
}

// EVERY suite this repository declares is either run in the VM or excluded with
// a reason. This is the guard the shell's hand-written list does not have.
func TestEveryDeclaredSuiteIsEitherRunOrExcluded(t *testing.T) {
	listed := make(map[string]bool, len(vmSuites))
	for _, suite := range vmSuites {
		if listed[suite.Name] {
			t.Errorf("suite %q is listed twice, so it would run twice", suite.Name)
		}
		listed[suite.Name] = true
	}

	// The accounting is asked of the producer the run itself calls, so a guard
	// weakened there goes red here. Restating the walk in the test would leave
	// the two free to disagree, which is the defect this gate is about.
	coverage, err := suiteCoverage()
	if err != nil {
		t.Fatalf("suite coverage: %v", err)
	}
	for _, name := range coverage.Unexcused {
		t.Errorf("suite %q runs in no VM phase and carries no exclusion reason,"+
			" so its tests execute nowhere", name)
	}
	for _, name := range coverage.Healed {
		t.Errorf("excludedSuites still names %q, which the VM runs or which is no"+
			" longer declared; delete the entry", name)
	}

	// Assess answers for the claimed population alone, so a suite the VM runs
	// and the repository never declared is invisible to it. That direction is
	// checked here.
	for name := range listed {
		if _, declared := testfunctional.SuiteNamed(name); !declared {
			t.Errorf("the VM runs %q, which is not a declared suite", name)
		}
	}
}

// phaseCount is the unit phase, the installer phase and one integration phase
// per cap. integrationCaps reads only declarations, so the count stays exact.
var phaseCount = 2 + len(integrationCaps())

// preparationCommands counts namespace and conntrack setup before the suites.
// Neither preparation is a test phase; both must succeed before a suite starts.
const preparationCommands = 2

// One command per suite that is not skipped, plus every phase. The count is
// ABSOLUTE: a run that stopped after five suites and a comparison against
// another run that stopped after five would agree.
func TestTheRunEmitsOneCommandPerSuitePlusEveryPhase(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run

	report, code := run.Execute()
	if code != 0 {
		t.Fatalf("a run whose every child answered 0 exited %d: %v", code, report.Failed)
	}

	// Both preparations, every suite but the skipped one, then the phases.
	wantCommands := preparationCommands + len(vmSuites) - 1 + phaseCount
	if len(rec.calls) != wantCommands {
		t.Fatalf("%d commands ran, want exactly %d", len(rec.calls), wantCommands)
	}
	if len(report.Phases) != len(vmSuites)+phaseCount {
		t.Fatalf("%d phases reported, want exactly %d", len(report.Phases), len(vmSuites)+phaseCount)
	}

	unit := slices.IndexFunc(report.Phases, func(phase PhaseResult) bool { return phase.Name == unitPhaseName })
	if unit < 0 {
		t.Fatalf("no phase is named %q: %v", unitPhaseName, report.Phases)
	}
	batches := report.Phases[unit].Batches
	if len(batches) != 1 {
		t.Fatalf("the unit phase reports %d batches, want exactly 1 for its one package", len(batches))
	}
	if !slices.Contains(batches[0].Command, "./"+linuxUnitPackage) {
		t.Errorf("the unit phase runs %v, which does not name ./%s", batches[0].Command, linuxUnitPackage)
	}
}

// VALIDATES: the VM run compiles and runs the installer initrd's tests under
// their own tag.
// PREVENTS: the tag-orphan class returning. ze_installer is a personality tag
// and not a feature the manifest declares, so integrationTags never names it
// and the unit phase's `go test ./...` excludes those files in silence. Five
// test files sit behind that tag. Off Linux a host can only type-check them, so
// a run that drops this phase leaves them executed by nothing anywhere.
func TestTheRunExecutesTheInstallerTestsUnderTheirOwnTag(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run

	report, code := run.Execute()
	if code != 0 {
		t.Fatalf("a run whose every child answered 0 exited %d: %v", code, report.Failed)
	}

	var found []string
	for _, call := range rec.calls {
		line := strings.Join(call, " ")
		if strings.Contains(line, "ze_installer") {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d commands carry ze_installer, want exactly 1: %q", len(found), found)
	}
	for _, want := range []string{"go test", "-tags ze_core ze_installer", "./internal/install/..."} {
		if !strings.Contains(found[0], want) {
			t.Errorf("the installer command does not carry %q: %s", want, found[0])
		}
	}
	if strings.Contains(found[0], "go vet") {
		t.Errorf("the VM must RUN the installer tests, not type-check them: %s", found[0])
	}
}

func TestASkippedSuiteEmitsNoCommandAndIsStillReported(t *testing.T) {
	run := vmFixture(t)
	run.Skip = []string{functionalWeb, "editor"}
	rec := &recorder{}
	run.Run = rec.run

	report, _ := run.Execute()

	for _, call := range rec.calls {
		if strings.Contains(strings.Join(call, " "), " editor") {
			t.Errorf("a skipped suite ran: %v", call)
		}
	}
	skipped := 0
	for _, phase := range report.Phases {
		if phase.Skipped {
			skipped++
		}
	}
	if skipped != 2 {
		t.Errorf("%d phases reported as skipped, want exactly 2", skipped)
	}
}

// VALIDATES: the native deadline consumer receives the exact suite command,
// retaining its executable, selectors and concurrency without an external
// timeout dependency. TestQEMUAllSuiteDeadlineUsesNativeOwnership separately
// drives group TERM, the 15-second KILL grace, 124/137 verdicts and child cleanup.
// PREVENTS: a minimal guest's incompatible timeout rejecting the wrapper before
// any test runs (plan/journal/gate-excludes-part-of-its-population.md).
func TestASuiteRunsUnderTheWallClockCap(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	report, code := run.Execute()

	// A run refused before its first suite emits fewer commands than the index
	// below reads. Report the refusal rather than panic on the index, which
	// kills the test binary and every case after this one.
	if len(rec.calls) <= preparationCommands {
		t.Fatalf("the run emitted %d commands, none of them a suite (exit %d, failed %v);"+
			" a run refused before it starts prints its refusal above",
			len(rec.calls), code, report.Failed)
	}
	first := strings.Join(rec.calls[preparationCommands], " ")
	want := filepath.Join(run.BinDir, leName) +
		" test bgp encode --all -p 4"
	if first != want {
		t.Errorf("the first suite command is\n  %s\nwant\n  %s", first, want)
	}
}

func TestAFailingSuiteIsNamedAndTheRunExitsNonZero(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{code: map[string]int{}}
	run.Run = rec.run

	// Fail the parse suite alone, so a run that stopped at the first failure
	// would emit fewer commands and this case would see it.
	run.Run = func(argv, environ []string, tally io.Writer) int {
		code := rec.run(argv, environ, tally)
		if strings.Contains(strings.Join(argv, " "), "bgp parse") {
			return 2
		}
		return code
	}

	report, code := run.Execute()
	if code == 0 {
		t.Fatal("a run with a failing suite exited 0")
	}
	if len(report.Failed) != 1 || report.Failed[0] != "functional/parse" {
		t.Errorf("failures are %v, want exactly [functional/parse]", report.Failed)
	}
	wantCommands := preparationCommands + len(vmSuites) - 1 + phaseCount
	if len(rec.calls) != wantCommands {
		t.Errorf("%d commands ran after a failure, want exactly %d: a failing suite"+
			" must not stop the run", len(rec.calls), wantCommands)
	}
}

func TestAnUnmountedWorkspaceIsRefusedBeforeAnythingRuns(t *testing.T) {
	run := vmFixture(t)
	run.Workspace = filepath.Join(t.TempDir(), "absent")
	rec := &recorder{}
	run.Run = rec.run

	if _, code := run.Execute(); code == 0 {
		t.Fatal("a run with no workspace exited 0")
	}
	if len(rec.calls) != 0 {
		t.Errorf("%d commands ran without a workspace", len(rec.calls))
	}
}

func TestAMissingBinaryIsRefusedBeforeAnythingRuns(t *testing.T) {
	run := vmFixture(t)
	if err := os.Remove(filepath.Join(run.Workspace, "bin", "ze-stripped")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	rec := &recorder{}
	run.Run = rec.run

	if _, code := run.Execute(); code == 0 {
		t.Fatal("a run missing ze-stripped exited 0")
	}
	if len(rec.calls) != 0 {
		t.Errorf("%d commands ran without the test binary", len(rec.calls))
	}
}

// The native host action passes both build caches explicitly. Unset, the unit
// phase could compile into a guest-local or dangling host path and make the
// evidence irreproducible.
func TestAnUnsetBuildCacheIsRefusedBeforeAnythingRuns(t *testing.T) {
	run := vmFixture(t)
	run.BuildCache = ""
	rec := &recorder{}
	run.Run = rec.run

	if _, code := run.Execute(); code == 0 {
		t.Fatal("a run with no build cache exited 0")
	}
	if len(rec.calls) != 0 {
		t.Errorf("%d commands ran without a build cache", len(rec.calls))
	}
}

// Without feature-gates.txt, the integration tags collapse to
// `ze_core integration`. Every feature-gated surface then vanishes from the
// build. The tests that assert on it fail for a reason that is not a regression.
func TestAMissingFeatureGatesFileIsRefusedBeforeAnythingRuns(t *testing.T) {
	run := vmFixture(t)
	if err := os.Remove(filepath.Join(run.Workspace, "feature-gates.txt")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	rec := &recorder{}
	run.Run = rec.run

	if _, code := run.Execute(); code == 0 {
		t.Fatal("a run with no feature-gates.txt exited 0")
	}
	if len(rec.calls) != 0 {
		t.Errorf("%d commands ran without the feature-gate manifest", len(rec.calls))
	}
}

func TestTheIntegrationTagsCarryEveryFeatureGateOnce(t *testing.T) {
	run := vmFixture(t)
	tags, err := run.integrationTags()
	if err != nil {
		t.Fatalf("integrationTags: %v", err)
	}
	if tags != "ze_core integration ze_bgp ze_ssh" {
		t.Errorf("tags are %q, want \"ze_core integration ze_bgp ze_ssh\"", tags)
	}
}

// A package path that is not there is a bug in the LIST, not a test failure.
// `go test` reports it as `FAIL <pkg> [setup failed]` among real results.
func TestAnIntegrationPathThatDoesNotExistIsRefusedBeforeAnythingRuns(t *testing.T) {
	run := vmFixture(t)
	if err := os.RemoveAll(filepath.Join(run.Workspace, "internal", "component", "doctor")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	rec := &recorder{}
	run.Run = rec.run

	if _, code := run.Execute(); code == 0 {
		t.Fatal("a run naming a package path that does not exist exited 0")
	}
	if len(rec.calls) != 0 {
		t.Errorf("%d commands ran with a broken package list", len(rec.calls))
	}
}

// The test creates the optional VRRP transport entry. No OTHER optional entry
// is one of its ancestors. If the test created
// ./internal/plugins/isis/transport, it would also create
// ./internal/plugins/isis, which is optional too. The count would move by two
// for one directory.
const optionalUnderTest = "./internal/plugins/vrrp/transport/..."

func TestAnOptionalTransportPackageIsAddedOnlyWhenItIsThere(t *testing.T) {
	run := vmFixture(t)

	withoutRuns, err := run.integrationArgs()
	if err != nil {
		t.Fatalf("integrationArgs: %v", err)
	}
	without := integrationArgv(withoutRuns)
	if strings.Contains(strings.Join(without, " "), optionalUnderTest) {
		t.Fatalf("an absent optional package is in the list: %v", without)
	}
	// Nine arguments of each command precede its packages.
	if want := len(integrationPackages) + 9*len(withoutRuns); len(without) != want {
		t.Fatalf("%d arguments with no optional package present, want exactly %d",
			len(without), want)
	}

	if err := os.MkdirAll(filepath.Join(run.Workspace,
		strings.TrimSuffix(optionalUnderTest, "/...")), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	withRuns, err := run.integrationArgs()
	if err != nil {
		t.Fatalf("integrationArgs: %v", err)
	}
	with := integrationArgv(withRuns)
	if len(with) != len(without)+1 {
		t.Fatalf("%d arguments with the optional package present, want %d",
			len(with), len(without)+1)
	}
	if !strings.Contains(strings.Join(with, " "), optionalUnderTest) {
		t.Errorf("the optional package is not in the list: %v", with)
	}
}

// integrationArgv answers every argument of every integration command, in
// run order.
func integrationArgv(runs []integrationRun) []string {
	var argv []string
	for _, run := range runs {
		argv = append(argv, run.Argv...)
	}
	return argv
}

// The PATH shim is what lets a test exec `ze-stripped` by name.
func TestTheBinaryShimIsBuiltBeforeTheSuitesRun(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	// Each daemon is a guest-local copy of the workspace binary the run names
	// (alltests_shim.go, shim), not a link into the 9p share.
	for name, source := range map[string]string{
		"ze":               run.ZeBin,
		"ze-stripped":      run.StrippedBin,
		"ze-stripped-flow": run.StrippedFlowBin,
	} {
		requireShimCopy(t, filepath.Join(run.BinDir, name), filepath.Join(run.Workspace, source))
	}
	// The harness is the run's own le: the suites run as `le test <suite>`.
	self, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(run.BinDir, leName)); err != nil || target != self {
		t.Errorf("the le link points at %q (%v), want the running executable %q", target, err, self)
	}
}

// Every child sees the workspace as the repository root. The repo-invariant
// tests derive the tree from the binary's own path, which the shim breaks.
func TestEveryChildIsToldWhereTheRepositoryIs(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	run.Execute()

	for i, environ := range rec.envs {
		if !hasEnv(environ, repoRootKey, run.Workspace) {
			t.Fatalf("command %d does not name the repository root: %v", i, rec.calls[i])
		}
		if !hasEnv(environ, noBuildKey, "1") {
			t.Fatalf("command %d does not carry the no-build flag: %v", i, rec.calls[i])
		}
	}
}

func hasEnv(environ []string, key, value string) bool {
	var tb textbuf.Buffer
	return slices.Contains(environ, tb.Str(key).Byte('=').Str(value).String())
}

func TestTheReportNamesEveryFailedPhase(t *testing.T) {
	report := AllTestsReport{
		Phases: []PhaseResult{
			{Name: "functional/parse", Code: 2},
			{Name: "unit tests", Code: 0},
		},
		Failed: []string{"functional/parse"},
	}
	text := report.Text()
	if !strings.Contains(text, "functional/parse") {
		t.Errorf("the report does not name the failed phase: %q", text)
	}
	if strings.Contains((AllTestsReport{}).Text(), "functional/parse") {
		t.Error("an empty report names a phase")
	}
}

// TestGoTestPhasesCarryTheirPackageCount proves AC-5: unitPhase, installerPhase,
// and integrationPhases all set Counted=true from runlog.PackageCounter and
// fail when exit 0 produces zero passed packages.
func TestGoTestPhasesCarryTheirPackageCount(t *testing.T) {
	run := vmFixture(t)
	rec := &recorder{}
	run.Run = rec.run
	report, code := run.Execute()
	if code != 0 {
		t.Fatalf("Execute exited %d: %v", code, report.Failed)
	}
	checked := 0
	for _, phase := range report.Phases {
		if phase.Name == unitPhaseName || phase.Name == installerPhaseName || strings.HasPrefix(phase.Name, "integration tests") {
			checked++
			if !phase.Counted || phase.Tests == 0 {
				t.Errorf("phase %q Counted=%v Tests=%d, want true and >0", phase.Name, phase.Counted, phase.Tests)
			}
		}
	}
	if checked < 2 {
		t.Fatalf("checked only %d go test phases", checked)
	}

	// Exit 0 with no passed package must fail go test phases.
	empty := vmFixture(t)
	empty.Run = func(argv, _ []string, tally io.Writer) int {
		if tally != nil && (!slices.Contains(argv, "go") || !slices.Contains(argv, goTestVerb)) {
			fmt.Fprintf(tally, "pass  7/7  100.0%%  1.0s\n") //nolint:errcheck // in-memory writer
		}
		return 0
	}
	failReport, failCode := empty.Execute()
	if failCode == 0 {
		t.Fatal("go test phases with 0 passed packages and exit 0 passed")
	}
	if !slices.Contains(failReport.Failed, installerPhaseName) {
		t.Errorf("installer phase missing from Failed: %v", failReport.Failed)
	}
}
