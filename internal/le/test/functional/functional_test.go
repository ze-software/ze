// Related: suites.go, budget.go, run.go -- the derivations these tests drive
//
// VALIDATES: spec-le-is-a-ze-binary AC-8 (the first failing suite's own code),
// AC-7 (one payload the operators render) and AC-11 (the budget, the
// concurrency and the argv are the script's).
// PREVENTS: a budget the report reads and `timeout` does not, a suite in the
// gating list that runs nothing, and a killed suite reported as broken tests.

package testfunctional

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	"github.com/ze-software/ze/internal/test/runner"
)

// TestBinarySetDropsEveryInheritedBuildName proves isolated suite binaries own
// their identity while retaining the checkout selected for the functional run.
func TestBinarySetDropsEveryInheritedBuildName(t *testing.T) {
	t.Cleanup(env.ResetCache)
	for _, name := range []string{"ZE_LE_BUILD_NAME", "ze.le.build.name", "Ze.Le_Build.Name"} {
		t.Setenv(name, "outer-"+name)
	}
	root := t.TempDir()
	t.Setenv("ze.repo.root", root)
	for _, canonical := range []bool{false, true} {
		set := BinarySet{Dir: filepath.Join(root, "bin"), Canonical: canonical}
		environ := set.Environment(gotoolchain.Toolchain{Root: root})
		foundRoot := false
		for _, entry := range environ {
			name, value, _ := strings.Cut(entry, "=")
			if strings.EqualFold(strings.ReplaceAll(name, "_", "."), "ze.le.build.name") {
				if value != "" {
					t.Errorf("canonical=%v child inherits %s", canonical, entry)
				}
			}
			if entry == "ze.repo.root="+root {
				foundRoot = true
			}
		}
		if !foundRoot {
			t.Errorf("canonical=%v child lost selected checkout", canonical)
		}
	}
}

// TestEveryGatingNameIsASuite verifies that each run-list name has a recipe.
// `ipsec` was in the Makefile run list without a recipe.
// It increased the denominator, ran nothing, and still gave test/ipsec/*.ci a merge-gate tier.
func TestEveryGatingNameIsASuite(t *testing.T) {
	if _, err := GatingSuites(Gating, Suites); err != nil {
		t.Fatalf("the gating list names a suite this area does not hold: %v", err)
	}
	// 27 since 2026-09-05, when bfd, dhcp and vrrp joined the run list: until
	// then no suite booted those three subsystems, so a `.ci` written for one
	// resolved to `functional-unrun` and internal/le/rfc refused the tag on it
	// (plan/learned/006-rfc-evidence-oracle-selection-rule.md, "The owner's
	// answer on the unbootable subsystems").
	// 28 since 2026-12-07, when smoke joined the run list (spec-plugin-smoke-run.md).
	if got := len(Gating); got != 28 {
		t.Errorf("the native gating run declares %d suites, want 28", got)
	}
}

func TestCIGoTestPackagesAreDerivedFromTheFixtureCorpus(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "test", "nested"), 0o750); err != nil {
		t.Fatal(err)
	}
	fixture := "cmd=foreground:seq=1:exec=go test -v ./internal/z -run TestZ:timeout=20s\n" +
		"cmd=foreground:seq=2:exec=go test ./internal/a:timeout=20s\n" +
		"cmd=foreground:seq=3:exec=go test ./internal/z\n"
	if err := os.WriteFile(filepath.Join(root, "test", "nested", "warm.ci"), []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ciGoTestPackages(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"./internal/a", "./internal/z"}
	if !slices.Equal(got, want) {
		t.Fatalf("packages = %v, want %v", got, want)
	}
}

func TestCIGoTestWarmupRefusesAnEmptyPopulation(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "test"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := ciGoTestPackages(root); err == nil {
		t.Fatal("an empty .ci Go package population was accepted")
	}
}

func TestIndividualOSPFSuitesWarmTheirCIBuilds(t *testing.T) {
	for _, name := range []string{suiteOspf, suiteOspfv3} {
		suite, ok := SuiteNamed(name)
		if !ok {
			t.Fatalf("suite %s is not declared", name)
		}
		if !suite.Warm {
			t.Errorf("suite %s does not warm .ci Go packages", name)
		}
	}
}

// TestAnUnknownGatingNameIsRefused covers a former fail-open path.
// run_gating (internal/le/test/functional/actions.go) removes an unresolved name from its run list.
// A typo CAN therefore remove a suite and its denominator entry while the report still passed.
func TestAnUnknownGatingNameIsRefused(t *testing.T) {
	if _, err := GatingSuites([]string{"encode", "nope"}, Suites); err == nil {
		t.Fatal("a gating name with no suite behind it was dropped rather than refused")
	}
}

// TestBudgetAnswersOneNumberToThreeQuestions pins that the `timeout` argument,
// the runtime line and the warning arithmetic read the same value. A budget the
// report reads and `timeout` does not is worse than no budget.
func TestBudgetAnswersOneNumberToThreeQuestions(t *testing.T) {
	env.ResetCache()
	plugin, ok := SuiteNamed("plugin")
	if !ok {
		t.Fatal("the plugin suite is not declared")
	}
	if plugin.Budget() != "1500s" {
		t.Errorf("plugin budget = %q, want its own 1500s", plugin.Budget())
	}
	if plugin.BudgetVar() != "ZE_SUITE_TIMEOUT_PLUGIN" {
		t.Errorf("plugin budget variable = %q, want its own", plugin.BudgetVar())
	}

	ui, ok := SuiteNamed("ui")
	if !ok {
		t.Fatal("the ui suite is not declared")
	}
	if ui.Budget() != "1080s" {
		t.Errorf("ui budget = %q, want its own 1080s", ui.Budget())
	}
	if ui.BudgetVar() != "ZE_SUITE_TIMEOUT_UI" {
		t.Errorf("ui budget variable = %q, want its own", ui.BudgetVar())
	}

	appliance, ok := SuiteNamed("appliance")
	if !ok {
		t.Fatal("the appliance suite is not declared")
	}
	if appliance.Budget() != "840s" {
		t.Errorf("appliance budget = %q, want its own 840s", appliance.Budget())
	}
	if appliance.BudgetVar() != "ZE_SUITE_TIMEOUT_APPLIANCE" {
		t.Errorf("appliance budget variable = %q, want its own", appliance.BudgetVar())
	}

	encode, _ := SuiteNamed("encode")
	if encode.Budget() != DefaultBudget {
		t.Errorf("encode budget = %q, want the shared %q", encode.Budget(), DefaultBudget)
	}
	if encode.BudgetVar() != "ZE_SUITE_TIMEOUT" {
		t.Errorf("encode budget variable = %q, want the shared one", encode.BudgetVar())
	}
}

// TestAnOwnBudgetVariableTakesOverTheSuite verifies that a per-suite variable replaces the shared budget.
// The suggested variable therefore owns the reported number.
func TestAnOwnBudgetVariableTakesOverTheSuite(t *testing.T) {
	t.Setenv("ZE_SUITE_TIMEOUT_ENCODE", "900s")
	env.ResetCache()
	encode, _ := SuiteNamed("encode")
	if encode.BudgetVar() != "ZE_SUITE_TIMEOUT_ENCODE" {
		t.Errorf("budget variable = %q, want the one that was set", encode.BudgetVar())
	}
	if encode.Budget() != "900s" {
		t.Errorf("budget = %q, want the value that was set", encode.Budget())
	}
}

// TestDurationSecondsMeasuresWhatItCan is the boundary table for the one
// numeric input a report divides by.
func TestDurationSecondsMeasuresWhatItCan(t *testing.T) {
	for _, probe := range []struct {
		text string
		want int
	}{
		{"600s", 600}, {"600", 600}, {"10m", 600}, {"2h", 7200}, {"1d", 86400},
		{"0s", 0}, {"0", 0}, {"1s", 1},
		{"1.5s", 0}, {"abc", 0}, {"", 0}, {"s", 0}, {"-5s", 0},
	} {
		if got := DurationSeconds(probe.text); got != probe.want {
			t.Errorf("DurationSeconds(%q) = %d, want %d", probe.text, got, probe.want)
		}
	}
}

// TestWarnPercentBoundaries pins the one number that decides whether a green
// suite is warned about.
func TestWarnPercentBoundaries(t *testing.T) {
	env.ResetCache()
	if got := WarnPercent(); got != DefaultWarnPercent {
		t.Errorf("WarnPercent() = %d, want %d", got, DefaultWarnPercent)
	}
	for _, probe := range []struct {
		set  string
		want int
	}{{"0", 0}, {"1", 1}, {"100", 100}, {"101", 101}, {"", DefaultWarnPercent}, {"-1", DefaultWarnPercent}, {"eighty", DefaultWarnPercent}} {
		t.Setenv("ZE_SUITE_WARN_PERCENT", probe.set)
		env.ResetCache()
		if got := WarnPercent(); got != probe.want {
			t.Errorf("ZE_SUITE_WARN_PERCENT=%q gave %d, want %d", probe.set, got, probe.want)
		}
	}
}

// TestConcurrencyFloorIsTheRunnersOwn is the property functional_test.py held
// with a regex over internal/test/runner/parallel.go. A compiled package reads
// the constant instead, so the two cannot be different numbers.
func TestConcurrencyFloorIsTheRunnersOwn(t *testing.T) {
	if ParallelFloor != runner.SuiteConcurrencyFloor {
		t.Errorf("ParallelFloor = %d, want runner.SuiteConcurrencyFloor = %d",
			ParallelFloor, runner.SuiteConcurrencyFloor)
	}
}

// TestParallelIsFlooredAndOverridable pins the derivation: floor at what the
// smallest supported host runs, cap at the core count, and an operator's own
// value beats both.
func TestParallelIsFlooredAndOverridable(t *testing.T) {
	for _, probe := range []struct {
		cores string
		want  string
	}{{"1", "8"}, {"7", "8"}, {"8", "8"}, {"9", "9"}, {"32", "32"}, {"unknown", "8"}} {
		t.Setenv("ZE_SUITE_CORES", probe.cores)
		env.ResetCache()
		if got := Parallel("plugin"); got != probe.want {
			t.Errorf("ZE_SUITE_CORES=%q gave -p %s, want %s", probe.cores, got, probe.want)
		}
	}

	t.Setenv("ZE_SUITE_CORES", "32")
	t.Setenv("ZE_PLUGIN_PARALLEL", "3")
	env.ResetCache()
	if got := Parallel("plugin"); got != "3" {
		t.Errorf("an operator's own ZE_PLUGIN_PARALLEL gave %s, want 3", got)
	}
	if got := Parallel("encode"); got == "3" {
		t.Error("overriding one suite moved the other")
	}
}

// TestScaledSuitesCarryTheDerivedConcurrency pins which suites take the
// machine-derived figure. Suites with fixed concurrency keep their fixed value.
func TestScaledSuitesCarryTheDerivedConcurrency(t *testing.T) {
	t.Setenv("ZE_SUITE_CORES", "16")
	env.ResetCache()
	for _, suite := range Suites {
		command := suite.Command()
		carries := slices.Contains(command, "-p") && slices.Contains(command, "16")
		if suite.Scaled != carries {
			t.Errorf("suite %s: Scaled=%v but its command is %v", suite.Name, suite.Scaled, command)
		}
	}
}

// TestSerialSuitesStaySerial pins the suites the host derivation must never
// reach, on a host large enough for the derivation to answer 32.
//
// reload and managed share the kernel routing table, so each runs one test at a
// time and says so in its Why. vpp carries no -p at all: its serial default
// lives in the command (cmdVpp, internal/test/cli/cmd_vpp.go, which declares -p
// with a default of 1), so a -p here would be a second declaration of it.
//
// VALIDATES: AC-6 of spec-fixit-plugin-concurrency-is-pinned-to-a-ci-constant.
// PREVENTS: the derived -p reaching a suite that shares one routing table, which
// is two daemons writing the same table. This restores a property the retired
// Python functional suite held and the port to Go dropped, which is why it is
// asserted here rather than assumed. TestScaledSuitesCarryTheDerivedConcurrency
// does not cover it, because that test reads Suite.Scaled rather than the
// recorded serial value.
func TestSerialSuitesStaySerial(t *testing.T) {
	t.Setenv("ZE_SUITE_CORES", "32")
	env.ResetCache()
	for _, probe := range []struct {
		name string
		tail []string
	}{
		{suiteReload, []string{"-p", "1"}},
		{suiteManaged, []string{"-p", "1"}},
		{suiteVpp, nil},
	} {
		suite, found := SuiteNamed(probe.name)
		if !found {
			t.Errorf("suite %s is not in the table", probe.name)
			continue
		}
		if suite.Scaled {
			t.Errorf("suite %s is Scaled, so the derivation reaches a serial suite", probe.name)
		}
		command := suite.Command()
		if slices.Contains(command, "32") {
			t.Errorf("suite %s took the derived concurrency: %v", probe.name, command)
		}
		if probe.tail == nil {
			if slices.Contains(command, "-p") {
				t.Errorf("suite %s states a -p the command already defaults: %v", probe.name, command)
			}
			continue
		}
		if len(command) < len(probe.tail) {
			t.Errorf("suite %s command is %v, too short to end with %v", probe.name, command, probe.tail)
			continue
		}
		if got := command[len(command)-len(probe.tail):]; !slices.Equal(got, probe.tail) {
			t.Errorf("suite %s ends with %v, want %v", probe.name, got, probe.tail)
		}
	}
}

// TestUISuiteBoundsNativeToolBuilds keeps concurrent fixture compiles from
// starving the daemons whose startup deadlines the same suite checks.
func TestUISuiteBoundsNativeToolBuilds(t *testing.T) {
	for _, suite := range Suites {
		if suite.Name != suiteUi {
			continue
		}
		want := []string{LE, leTestWord, "ui", allTests, "-p", "8"}
		if got := suite.Command(); !slices.Equal(got, want) {
			t.Fatalf("UI suite command = %v, want %v", got, want)
		}
		return
	}
	t.Fatal("UI suite is missing")
}

// TestCommandLineWrapsEverySuiteInTimeout verifies that the runner can report a kill.
// Only `timeout` signals the whole process group, including a stuck grandchild that holds an output pipe.
func TestCommandLineWrapsEverySuiteInTimeout(t *testing.T) {
	env.ResetCache()
	set := BinarySet{Dir: filepath.Join("nowhere", "bin")}
	for _, suite := range Suites {
		argv := commandLine(suite, set)
		if argv[0] != "timeout" {
			t.Fatalf("suite %s runs %q first, want timeout", suite.Name, argv[0])
		}
		if want := "--kill-after=" + DefaultKillAfter; argv[1] != want {
			t.Errorf("suite %s: argv[1] = %q, want %q", suite.Name, argv[1], want)
		}
		if argv[2] != suite.Budget() {
			t.Errorf("suite %s: timeout was given %q while the report reads %q",
				suite.Name, argv[2], suite.Budget())
		}
		if argv[3] != set.lePath() || argv[4] != leTestWord {
			t.Errorf("suite %s runs %q %q, want the isolated %q test", suite.Name, argv[3], argv[4], set.lePath())
		}
	}
}

// TestCatalogDerivesGatingFromTheRunList pins the field two guards outside
// this program read. A suite cannot say it gates while the run does not run it.
func TestCatalogDerivesGatingFromTheRunList(t *testing.T) {
	env.ResetCache()
	rows := Catalog()
	if len(rows) != len(Suites) {
		t.Fatalf("the catalog holds %d rows for %d suites", len(rows), len(Suites))
	}
	gating := 0
	for _, row := range rows {
		if row.Gating != slices.Contains(Gating, row.Name) {
			t.Errorf("suite %s says gating=%v while the run list disagrees", row.Name, row.Gating)
		}
		if row.Gating {
			gating++
		}
		if row.Rerun != "./le test functional "+row.Action {
			t.Errorf("suite %s reruns with %q, which is not its own action", row.Name, row.Rerun)
		}
		if row.Why == "" {
			t.Errorf("suite %s states no reason, so --list renders it blank", row.Name)
		}
	}
	if gating != len(Gating) {
		t.Errorf("the catalog marks %d suites gating, want %d", gating, len(Gating))
	}
}

// TestRecordReportsAKillAsAKill covers the plugin suite's 599.7s run against a 600s budget.
// Before this change, a killed suite appeared to contain broken tests.
func TestRecordReportsAKillAsAKill(t *testing.T) {
	env.ResetCache()
	plugin, _ := SuiteNamed("plugin")

	run := NewRun(1)
	run.Record(plugin, 1500, 124)
	if len(run.Report().ExpiredNames) != 1 {
		t.Errorf("a 124 was not reported as a kill: %+v", run.Report())
	}
	if len(run.Report().WarnedNames) != 0 {
		t.Error("a killed suite was ALSO warned about, which buries the line naming the kill")
	}

	// A suite at its warning point, still green.
	warm := NewRun(1)
	warm.Record(plugin, 1200, 0)
	if len(warm.Report().WarnedNames) != 1 {
		t.Errorf("a suite at 80%% of its budget was not warned about: %+v", warm.Report())
	}
	if len(warm.Report().FailedNames) != 0 {
		t.Error("a green suite was counted as failed")
	}
}

// TestTheKillPublishesAFailureGroupWithARerun verifies that a kill includes a next step.
// This failure has already consumed the full run budget.
func TestTheKillPublishesAFailureGroupWithARerun(t *testing.T) {
	env.ResetCache()
	plugin, _ := SuiteNamed("plugin")
	line := failureGroupLine(plugin, "summary text")
	for _, want := range []string{
		`"group-id":"suite-budget:plugin"`, `"kind":"timeout"`,
		`"rerun":"./le test functional plugin"`, `"parallel":"stage"`,
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the declared failure group carries no %s: %s", want, line)
		}
	}
}

// TestBuildCommandsCarryTheTagsTheRunnerBuildsWith pins the DUT tag set. A
// reduced set compiles modules out, and the suite then proves a smaller product
// than the one that ships.
func TestBuildCommandsCarryTheTagsTheRunnerBuildsWith(t *testing.T) {
	env.ResetCache()
	tc, err := gotoolchain.New(repoRootForTest(t))
	if err != nil {
		t.Fatalf("load the toolchain: %v", err)
	}
	commands := buildCommands(tc, filepath.Join("out", "bin"))
	if len(commands) != 7 {
		t.Fatalf("a set builds ze, ze-stripped, ze-stripped-flow, ze-upgrade, le, ze-fakefilter and ze-containerprobe, got %d commands", len(commands))
	}
	// The container test store's fixture program is built from its own main
	// package, with no ze tag and no coverage: it links no ze package.
	probe := strings.Join(commands[6], " ")
	if !strings.HasSuffix(probe, filepath.Join("out", "bin", runner.ContainerProbeBinary)+" "+runner.ContainerProbePackage) {
		t.Errorf("the container probe build is not %s from %s: %s", runner.ContainerProbeBinary, runner.ContainerProbePackage, probe)
	}
	if strings.Contains(probe, "-tags") || strings.Contains(probe, "-cover") {
		t.Errorf("the container probe build carries ze tags or coverage: %s", probe)
	}

	dut := strings.Join(commands[0], " ")
	for _, want := range []string{"ze_core", "ze_distro", "ze_setup", "zetest"} {
		if !strings.Contains(dut, want) {
			t.Errorf("the DUT build carries no %s tag: %s", want, dut)
		}
	}
	if strings.Contains(dut, "-ldflags") {
		t.Error("the DUT build carries version ldflags, so `ze show version` stops printing `ze dev`")
	}
	if stripped := strings.Join(commands[1], " "); !strings.Contains(stripped, "ze_core ze_ssh") {
		t.Errorf("the stripped build's tags moved: %s", stripped)
	}
	// ze-stripped-flow carries the flow features and never BGP: its whole
	// purpose is a present plugin whose setting needs the absent BGP subsystem
	// (test/ui/ze-stripped-optional-provider.ci).
	flow := strings.Join(commands[2], " ")
	if !strings.Contains(flow, "ze_core ze_ssh ze_ddos ze_anomaly ze_flowexport") {
		t.Errorf("the stripped flow build's tags moved: %s", flow)
	}
	if strings.Contains(flow, "ze_bgp") {
		t.Errorf("the stripped flow build carries ze_bgp, so no refusal of a BGP-needing setting can be shown on it: %s", flow)
	}
	if !strings.HasSuffix(flow, "ze-stripped-flow ./cmd/ze") {
		t.Errorf("the stripped flow build is not named ze-stripped-flow: %s", flow)
	}
	if harness := strings.Join(commands[4], " "); strings.Contains(harness, "-cover") {
		t.Error("le was instrumented; it is the harness, not the subject")
	}
	// The third-party plugin binary is built from its own main package, with
	// no ze tag: it links the SDK alone, as an outside author's build does.
	fake := strings.Join(commands[5], " ")
	if !strings.HasSuffix(fake, filepath.Join("out", "bin", runner.FakeFilterBinary)+" "+runner.FakeFilterPackage) {
		t.Errorf("the fakefilter build is not %s from %s: %s", runner.FakeFilterBinary, runner.FakeFilterPackage, fake)
	}
	if strings.Contains(fake, "-tags") || strings.Contains(fake, "-cover") {
		t.Errorf("the fakefilter build carries ze tags or coverage: %s", fake)
	}
}

// TestTheGuestSetCarriesTheFakeFilterPlugin holds the QEMU guest set to the
// same binaries a host run builds for a forking .ci: a guest run is
// LE_TEST_NO_BUILD, so a binary PrepareGuest leaves out is never built, and
// test/plugin/filter-wire-thirdparty-compiled-in.ci then fails with
// "ze-fakefilter: not found". The names come from the runner's constants, the
// ones runner.Build reads.
func TestTheGuestSetCarriesTheFakeFilterPlugin(t *testing.T) {
	env.ResetCache()
	tc, err := gotoolchain.New(repoRootForTest(t))
	if err != nil {
		t.Fatalf("load the toolchain: %v", err)
	}
	binaries := filepath.Join("out", "guest")
	want := strings.Join(fakeFilterBuildCommand(binaries), " ")
	if !strings.HasSuffix(want, filepath.Join(binaries, runner.FakeFilterBinary)+" "+runner.FakeFilterPackage) {
		t.Fatalf("the fakefilter build is not %s from %s: %s", runner.FakeFilterBinary, runner.FakeFilterPackage, want)
	}
	found := false
	for _, argv := range guestBuildCommands(tc, binaries) {
		if strings.Join(argv, " ") == want {
			found = true
		}
	}
	if !found {
		t.Errorf("the guest set does not build %s: %v", runner.FakeFilterBinary, guestBuildCommands(tc, binaries))
	}
}

// TestTheGuestSetCarriesTheContainerProbe holds the QEMU guest set to the
// container probe a host run builds: a guest run is LE_TEST_NO_BUILD, so
// without it the container test store finds no fixture program and every
// test of the container suite fails to start its container.
func TestTheGuestSetCarriesTheContainerProbe(t *testing.T) {
	env.ResetCache()
	tc, err := gotoolchain.New(repoRootForTest(t))
	if err != nil {
		t.Fatalf("load the toolchain: %v", err)
	}
	binaries := filepath.Join("out", "guest")
	want := strings.Join(containerProbeBuildCommand(binaries), " ")
	if !strings.HasSuffix(want, filepath.Join(binaries, runner.ContainerProbeBinary)+" "+runner.ContainerProbePackage) {
		t.Fatalf("the container probe build is not %s from %s: %s", runner.ContainerProbeBinary, runner.ContainerProbePackage, want)
	}
	for _, argv := range guestBuildCommands(tc, binaries) {
		if strings.Join(argv, " ") == want {
			return
		}
	}
	t.Errorf("the guest set does not build %s: %v", runner.ContainerProbeBinary, guestBuildCommands(tc, binaries))
}

// TestTheUpgradeBuildIsTheDUTUnderItsOwnRelease holds ze-upgrade to what
// test/ui/native-install-upgrade.ci needs from it: the DUT's exact tags, so
// the upgrade is the same product, and the release stamp no other build
// carries, so the installed bytes and reported version can each be told from
// ze's. Both the isolated and the guest set must build it, because a guest run
// is LE_TEST_NO_BUILD and builds nothing PrepareGuest leaves out.
func TestTheUpgradeBuildIsTheDUTUnderItsOwnRelease(t *testing.T) {
	env.ResetCache()
	tc, err := gotoolchain.New(repoRootForTest(t))
	if err != nil {
		t.Fatalf("load the toolchain: %v", err)
	}
	for set, commands := range map[string][][]string{
		"isolated": buildCommands(tc, filepath.Join("out", "bin")),
		"guest":    guestBuildCommands(tc, filepath.Join("out", "guest")),
	} {
		var dut, upgrade []string
		for _, argv := range commands {
			last := argv[len(argv)-1]
			output := argv[len(argv)-2]
			if last != "./cmd/ze" {
				continue
			}
			switch filepath.Base(output) {
			case "ze":
				dut = argv
			case runner.UpgradeBinary:
				upgrade = argv
			}
		}
		if dut == nil {
			t.Fatalf("the %s set builds no ze: %v", set, commands)
		}
		if upgrade == nil {
			t.Fatalf("the %s set builds no %s: %v", set, runner.UpgradeBinary, commands)
		}
		dutTags, upgradeTags := argAfter(dut, "-tags"), argAfter(upgrade, "-tags")
		if upgradeTags == "" {
			t.Errorf("the %s set builds %s with no tags: %v", set, runner.UpgradeBinary, upgrade)
		}
		if upgradeTags != dutTags {
			t.Errorf("the %s set builds %s with tags %q, not the DUT's %q", set, runner.UpgradeBinary, upgradeTags, dutTags)
		}
		if got := argAfter(upgrade, "-ldflags"); got != runner.UpgradeLDFlags {
			t.Errorf("the %s set stamps %s with %q, want %q", set, runner.UpgradeBinary, got, runner.UpgradeLDFlags)
		}
		if argAfter(dut, "-ldflags") != "" {
			t.Errorf("the %s set stamps the DUT ze, so `ze show version` stops printing `ze dev`: %v", set, dut)
		}
	}
}

// argAfter answers the argument that follows flag in argv, or the empty
// string when argv carries no such flag.
func argAfter(argv []string, flag string) string {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == flag {
			return argv[i+1]
		}
	}
	return ""
}

// TestTheUISetCarriesTheLEPersonality holds the fix for the defect that made
// the ui suite's verdict depend on the machine: 20 ui fixtures read
// $ZE_REPO_ROOT/bin/le, which .gitignore excludes and no verification job
// writes, so they passed only where a developer had built one and failed in
// every fresh worktree (plan/journal/gate-verdict-depends-on-the-machine.md).
// The run now builds that binary itself.
//
// The tags are read off the manifest through tc.Features rather than written
// out here: a hand-written list is a second record of which features the le
// binary a fixture drives was compiled with (ai/rules/principles.md).
func TestTheUISetCarriesTheLEPersonality(t *testing.T) {
	env.ResetCache()
	root := repoRootForTest(t)
	tc, err := gotoolchain.New(root)
	if err != nil {
		t.Fatalf("load the toolchain: %v", err)
	}

	commands := buildCommands(tc, filepath.Join("out", "bin"))
	var build string
	for _, argv := range commands {
		if strings.HasSuffix(strings.Join(argv, " "), filepath.Join("out", "bin", LE)+" ./cmd/ze") {
			build = strings.Join(argv, " ")
		}
	}
	if build == "" {
		t.Fatalf("no command builds %s: %v", LE, commands)
	}

	gates, err := repofeaturetags.DaemonTags(root)
	if err != nil {
		t.Fatalf("read the feature manifest: %v", err)
	}
	for _, want := range append([]string{repofeaturetags.LEBase}, gates...) {
		if !strings.Contains(build, want) {
			t.Errorf("the le build carries no %s tag: %s", want, build)
		}
	}

}

// TestWebSessionBuildsLEForBareAndAliasVerbs pins that the web suite asks for
// the le personality, which serves its chaos dashboard as `le chaos run`.
func TestWebSessionBuildsLEForBareAndAliasVerbs(t *testing.T) {
	for _, verb := range []string{"web", "web-test"} {
		current := newSession([]string{verb})
		if current.label != suiteWeb {
			t.Errorf("%q label = %q, want %q", verb, current.label, suiteWeb)
		}
	}
}

// VALIDATES: newSession's build closure ASKS for the toolchain rather than
// reading the field, so the binary set lands under the checkout root.
// PREVENTS: the zero Toolchain this defect handed Prepare. s.tc is filled
// lazily behind s.probed, so a closure reading current.tc directly gave Prepare
// an empty Root whenever binaries() ran before toolchain() -- a value Prepare
// cannot tell from a real answer, and one only the statement order inside
// suiteRunner kept out of its way.
//
// ze.test.canonical makes this cost milliseconds: Prepare returns
// canonicalBinDir(tc.Root) before it builds anything (binaries.go), so the
// answer is the root and nothing compiles. Against the closure that read
// current.tc, the root is "" and the path is not under the checkout.
func TestTheBuildClosureProbesTheToolchainBeforeItBuilds(t *testing.T) {
	nameForTest(t, "ze.test.canonical", "1")

	set, err := newSession([]string{"parse"}).binaries()
	if err != nil {
		t.Fatalf("binaries with no prior toolchain probe: %v", err)
	}
	root := repoRootForTest(t)
	if !strings.HasPrefix(set.Dir, root) {
		t.Errorf("binary set at %q, want it under the checkout %q: the closure read a zero Toolchain", set.Dir, root)
	}
}

// repoRootForTest answers the checkout these tests run in.
func repoRootForTest(t *testing.T) string {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the checkout: %v", err)
	}
	return root
}

// VALIDATES: the functional runner consumes the same native session path as
// every other le area, without creating scratch during a lookup.
// PREVENTS: restoring the shell subprocess or silently routing one runner to
// the checkout-wide tmp directory.
func TestFunctionalScratchUsesTheNativeSessionPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "functional-fixture")
	t.Setenv("CLAUDE_CODE_SESSION_ACCESS_TOKEN", "")
	t.Setenv("ZE_SCRATCH_DIR", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	got, err := sessionScratch(root)
	if err != nil {
		t.Fatalf("resolve functional scratch: %v", err)
	}
	// The directory's name is its creation time (internal/core/sessiondir),
	// so the native answer for the same id is the oracle: the runner must use
	// that directory, not compute one of its own.
	native, err := lepath.SessionForID(root, "functional-fixture")
	if err != nil {
		t.Fatalf("resolve the native session path: %v", err)
	}
	wantDir := native.Dir
	wantScratch := filepath.Join(wantDir, "scratch")
	if got != wantScratch {
		t.Errorf("sessionScratch = %q, want %q", got, wantScratch)
	}
	gotDir, err := scratchDir(root)
	if err != nil {
		t.Fatalf("resolve functional session directory: %v", err)
	}
	if gotDir != filepath.Join(root, wantDir) {
		t.Errorf("scratchDir = %q, want %q", gotDir, filepath.Join(root, wantDir))
	}
	if _, err := os.Stat(filepath.Join(root, wantScratch)); !os.IsNotExist(err) {
		t.Errorf("functional lookup created scratch: %v", err)
	}
}

// VALIDATES: ZE_SCRATCH_DIR keeps its make-compatible whitespace semantics but
// cannot redirect functional artifacts outside the checkout.
// PREVENTS: a malformed inherited value bypassing the native resolver and
// turning cleanup into an arbitrary-path removal.
func TestScratchDirValidatesTheNamedEnvironmentPath(t *testing.T) {
	root := t.TempDir()
	cases := map[string]struct {
		named   string
		want    string
		wantErr bool
	}{
		"trimmed relative path": {
			named: "  tmp/session/named  ",
			want:  filepath.Join(root, "tmp", "session", "named"),
		},
		"absolute path": {
			named:   filepath.Join(root, "elsewhere"),
			wantErr: true,
		},
		"parent traversal": {
			named:   filepath.Join("..", "elsewhere"),
			wantErr: true,
		},
	}
	for name, one := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("ZE_SCRATCH_DIR", one.named)
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			got, err := scratchDir(root)
			if one.wantErr {
				if err == nil {
					t.Fatalf("scratchDir accepted unsafe ZE_SCRATCH_DIR %q as %q", one.named, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("scratchDir with ZE_SCRATCH_DIR %q: %v", one.named, err)
			}
			if got != one.want {
				t.Errorf("scratchDir = %q, want %q", got, one.want)
			}
		})
	}
}

// VALIDATES: a failure in the native session resolver reaches Prepare, the
// production caller that chooses and creates the isolated binary directory.
// PREVENTS: restoring the former root/tmp fallback after session ownership
// could not be established.
func TestPreparePropagatesSessionResolutionFailure(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "functional-broken-state")
	t.Setenv("CLAUDE_CODE_SESSION_ACCESS_TOKEN", "")
	t.Setenv("ZE_SCRATCH_DIR", "")
	t.Setenv("ZE_SUFFIX", "")
	t.Setenv("ZE_TEST_CANONICAL", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	if err := os.Mkdir(filepath.Join(root, "tmp"), 0o750); err != nil {
		t.Fatalf("create tmp fixture: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(root, "tmp", "session"), []byte("not a directory"), 0o600,
	); err != nil {
		t.Fatalf("create malformed session root: %v", err)
	}

	set, err := Prepare(gotoolchain.Toolchain{Root: root}, "fixture")
	if err == nil {
		t.Fatal("Prepare accepted a session resolver failure")
	}
	if set != (BinarySet{}) {
		t.Errorf("Prepare returned a binary set after resolver failure: %#v", set)
	}
}

// VALIDATES: a ze.suffix that starts with "pid-" is refused, and any other
// suffix still names the kept testbin-<suffix> directory.
// PREVENTS: a kept set named testbin-pid-<pid>-<label>, which the store trim
// (internal/le/scratch, testbinPID) reads as a throwaway set and removes once
// that pid is dead, although the suffix asked for the set to be kept.
func TestBinaryRootRefusesASuffixInTheThrowawayNamespace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ZE_SCRATCH_DIR", "tmp/session/named")
	for suffix, wantErr := range map[string]bool{"pid-9-x": true, "pid-": true, "keep": false, "rapid-1": false} {
		t.Run(suffix, func(t *testing.T) {
			t.Setenv("ZE_SUFFIX", suffix)
			env.ResetCache()
			t.Cleanup(env.ResetCache)
			dir, remove, err := binaryRoot(root, "label")
			if wantErr {
				if err == nil {
					t.Fatalf("binaryRoot accepted ZE_SUFFIX %q as %q", suffix, dir)
				}
				return
			}
			if err != nil {
				t.Fatalf("binaryRoot refused ZE_SUFFIX %q: %v", suffix, err)
			}
			if want := filepath.Join(root, "tmp", "session", "named", "testbin-"+suffix); dir != want || remove {
				t.Errorf("binaryRoot = %q, remove %v; want %q, kept", dir, remove, want)
			}
		})
	}
}

// TestARunListVerbRefusesToRunBesideASuite is the entry point half of
// leaction's TestSweepRefusesAnActionThatNamesTheWholeArea.
// VALIDATES: AC-9 -- `le test functional gating encode` is refused with code 2 and
// starts nothing, while `le test functional gating` and `le test functional list` each
// still answer on their own.
// PREVENTS: the regression that made `list`, `gating` and `select` rows of the
// sweep table without saying they name a population. `gating encode` then swept
// the 24 gating suites and one more, where the same line answered 2 and started
// nothing before. A two-word typo starts hours of work on a shared machine.
func TestARunListVerbRefusesToRunBesideASuite(t *testing.T) {
	// The fixture tree is what a sweep would reach if the refusal were absent,
	// so a regression fails in a temporary directory rather than running the
	// repository's own suites.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"),
		[]byte("module example.test/functional\n\ngo 1.26\ntoolchain go1.26.6\n"), 0o600); err != nil {
		t.Fatalf("write fixture go.mod: %v", err)
	}
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	// A run list naming no suite, so the gating action starts nothing even
	// while this test is red.
	saved := Gating
	Gating = []string{"no-such-suite"}
	defer func() { Gating = saved }()

	for _, line := range [][]string{
		{gatingVerb, "encode"},
		{"encode", gatingVerb},
		{listVerb, previewVerb},
	} {
		payload, code := Answer(line)
		if code != 2 {
			t.Errorf("`le test functional %s` answered %d, want 2: it ran a population instead of refusing the line",
				strings.Join(line, " "), code)
		}
		if payload != nil {
			t.Errorf("`le test functional %s` answered %v, want no payload at all",
				strings.Join(line, " "), payload)
		}
	}

	// A line naming two SUITES is still a sweep. The refusal is about a verb
	// that names the whole area, never about the number of words. In the
	// fixture tree the first suite fails on its missing feature manifest, which
	// is a sweep that ran rather than a line that was refused.
	swept, code := Answer([]string{"encode", "plugin"})
	if code == 2 {
		t.Error("`le test functional encode plugin` was refused; a multi-suite line is what a sweep is for")
	}
	if _, isSweep := swept.(leaction.Sweep); !isSweep {
		t.Errorf("`le test functional encode plugin` answered %T, want the sweep envelope", swept)
	}

	// Each of the three still answers as the whole line, which is the only
	// shape it was ever for.
	if listed, code := Answer([]string{listVerb}); code != 0 || !reflect.DeepEqual(listed, Catalog()) {
		t.Errorf("`%s` on its own answered (%d, %T), want the suite catalog", listVerb, code, listed)
	}
	if _, code := Answer([]string{gatingVerb}); code == 0 {
		t.Error("`gating` on its own accepted a run list naming no suite, so it reached no run")
	}
}

// TestBareCommandAnswersTheVerbsAndGatingRunsTheSuites pins both halves of the
// split the owner ordered on 2026-09-02.
// VALIDATES: `le test functional` answers the area's verbs with `gating` among them
// and builds nothing, `le test functional list` still answers the suite catalog,
// and `le test functional gating` reaches runGating.
// PREVENTS: a developer who typed the area name starting the 24-suite release
// run, and one who typed it to learn the run reading a table that never names
// the keyword that performs it.
func TestBareCommandAnswersTheVerbsAndGatingRunsTheSuites(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"),
		[]byte("module example.test/functional\n\ngo 1.26\ntoolchain go1.26.6\n"), 0o600); err != nil {
		t.Fatalf("write fixture go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "feature-gates.txt"),
		[]byte("ze_bgp internal/component/bgp\n"), 0o600); err != nil {
		t.Fatalf("write fixture feature manifest: %v", err)
	}
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	// The refusal path of runGating: a run list this area cannot resolve. It
	// answers no report at all, which nothing else in this command produces, so
	// reaching it is what proves `gating` runs the suites.
	saved := Gating
	Gating = []string{"no-such-suite"}
	defer func() { Gating = saved }()

	bare, code := Answer(nil)
	if code != 0 {
		t.Fatalf("the bare command answered %d, want 0", code)
	}
	listing, ok := bare.(leaction.List)
	if !ok {
		t.Fatalf("the bare command returned %T, want leaction.List", bare)
	}
	if !reflect.DeepEqual(listing, Actions()) {
		t.Error("the bare command answers something other than the area's verbs")
	}
	// A reader who typed the area name is looking for these two verbs, so they
	// lead the listing.
	if len(listing.Actions) < 2 ||
		listing.Actions[0].Verb != listVerb || listing.Actions[1].Verb != gatingVerb {
		t.Errorf("the listing opens with %v, want %q then %q",
			listing.Actions, listVerb, gatingVerb)
	}
	for _, suite := range Suites {
		if !slices.ContainsFunc(listing.Actions, func(row leaction.Row) bool {
			return row.Verb == suite.Name
		}) {
			t.Errorf("the listing omits the %q suite", suite.Name)
		}
	}

	// `list` answers a different question, what each suite costs, and keeps the
	// catalog it always answered.
	listed, listCode := Answer([]string{listVerb})
	if listCode != 0 || !reflect.DeepEqual(listed, Catalog()) {
		t.Errorf("`%s` answered (%d, %T), want the suite catalog", listVerb, listCode, listed)
	}

	report, gatingCode := Answer([]string{gatingVerb})
	if gatingCode == 0 {
		t.Error("`gating` accepted a run list naming no suite, so it never reached the run")
	}
	if report != nil {
		t.Errorf("`gating` answered %v for a run that never started, want no report at all", report)
	}

	// The listing and the help hint are two surfaces on one command. The reader
	// who typed `--help` never sees the listing, so the hint names the run too.
	if !strings.Contains(Subs(), gatingVerb) {
		t.Errorf("the help hint is %q, and it must name %q", Subs(), gatingVerb)
	}
}

// TestARunThatNeverStartedAnswersNoReport pins the difference between an empty
// run and no run. A zero GatingReport renders "PASS all 0 suites" in green, so
// answering one after a refused run list would report a pass for work that
// never happened.
func TestARunThatNeverStartedAnswersNoReport(t *testing.T) {
	if text := (GatingReport{}).Text(); !strings.Contains(text, "PASS") {
		t.Fatalf("a zero report no longer renders as a pass, so this test is testing nothing: %q", text)
	}
	// The refusal path: a run list this area cannot resolve.
	saved := Gating
	Gating = []string{"no-such-suite"}
	defer func() { Gating = saved }()

	answer, code := runGating(t.Context(), gotoolchain.Toolchain{})
	if code == 0 {
		t.Error("a run list naming no suite was accepted")
	}
	if answer != nil {
		t.Errorf("a run that never started answered %v, want no report at all", answer)
	}
}

// pluginMeasuredSeconds is what the plugin suite was measured at on 2026-08-19,
// under contention from five other sessions on the 32-core development box
// (spec verify-scope-4, A-1). It is an upper bound taken on a busy machine.
const pluginMeasuredSeconds = 855

// pluginContentionMarginPercent is the headroom the warning point keeps above
// that measurement. Below it a contended box warns on every run, and a warning
// that always fires names no creep.
const pluginContentionMarginPercent = 140

// VALIDATES: the plugin suite's own budget still puts its WARNING point above
// the runtime it was derived from.
// PREVENTS: the two halves of that derivation drifting apart in silence. The
// budget is one number and the warn percentage is another, each with its own
// test, and nothing said they had to hold together: halving the percentage
// leaves both of those tests green and makes the suite warn on every run, at
// which point the number stops meaning anything.
func TestThePluginBudgetKeepsItsWarningAboveTheMeasurement(t *testing.T) {
	env.ResetCache()
	plugin, ok := SuiteNamed("plugin")
	if !ok {
		t.Fatal("the plugin suite is not declared")
	}
	budget := DurationSeconds(plugin.Budget())
	if budget == 0 {
		t.Fatalf("the plugin budget %q is not a duration this can measure", plugin.Budget())
	}

	warnAt := budget * WarnPercent() / 100
	want := pluginMeasuredSeconds * pluginContentionMarginPercent / 100
	if warnAt < want {
		t.Errorf("the plugin suite warns at %ds, want at least %ds: %ds measured plus %d%% for a contended box."+
			" Raise the budget, raise the warn percentage, or make the suite faster",
			warnAt, want, pluginMeasuredSeconds, pluginContentionMarginPercent-100)
	}
	// The kill must stay above the measurement too, or the suite is killed on a
	// busy box for running at the speed it was measured at.
	if budget <= pluginMeasuredSeconds {
		t.Errorf("the plugin budget is %ds, at or below the %ds it was measured at", budget, pluginMeasuredSeconds)
	}
}

// VALIDATES: buildCommandsFor builds only the binaries each suite declares:
// ze+le by default, le alone for needNoDaemon, and the declared secondary
// binaries for ui, plugin, reload, container, and appliance.
// PREVENTS: rebuilding all 7 binaries (~700 MB across 5 tag sets) on every
// single-suite functional run.
func TestBuildCommandsForSelectsOnlyNeededBinaries(t *testing.T) {
	env.ResetCache()
	tc, err := gotoolchain.New(repoRootForTest(t))
	if err != nil {
		t.Fatalf("load the toolchain: %v", err)
	}
	namesOf := func(suiteName string) []string {
		suite, ok := SuiteNamed(suiteName)
		if !ok {
			t.Fatalf("unknown suite %q", suiteName)
		}
		cmds := buildCommandsFor(tc, filepath.Join("out", "bin"), []Suite{suite})
		names := make([]string, 0, len(cmds))
		for _, argv := range cmds {
			names = append(names, filepath.Base(argAfter(argv, "-o")))
		}
		return names
	}
	cases := map[string][]string{
		"ospf":      {"ze", LE},
		"runner":    {"ze", LE},
		"ui":        {"ze", "ze-stripped", "ze-stripped-flow", runner.UpgradeBinary, LE},
		"plugin":    {"ze", LE, runner.FakeFilterBinary, runner.ContainerProbeBinary},
		"reload":    {"ze", LE, runner.ContainerProbeBinary},
		"container": {"ze", LE, runner.ContainerProbeBinary},
		"appliance": {"ze", LE, runner.ContainerProbeBinary},
	}
	for suite, want := range cases {
		t.Run(suite, func(t *testing.T) {
			if got := namesOf(suite); !slices.Equal(got, want) {
				t.Errorf("suite %s builds %v, want %v", suite, got, want)
			}
		})
	}
}

// VALIDATES: every secondary binary referenced by a suite's .ci files is
// declared in that suite's Binaries bitmask.
// PREVENTS: a test failing with "binary not found" after lazy per-suite builds.
func TestEverySuiteDeclaresTheSecondaryBinariesItsCIFilesReference(t *testing.T) {
	root := repoRootForTest(t)
	needles := []struct {
		name string
		flag BinaryNeed
	}{
		{"ze-stripped-flow", needStrippedFlow},
		{"ze-stripped", needStripped},
		{runner.UpgradeBinary, needUpgrade},
		{runner.FakeFilterBinary, needFakeFilter},
		{runner.ContainerProbeBinary, needContainerProbe},
	}
	for _, suite := range Suites {
		dir := filepath.Join(root, "test", suite.Name)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || filepath.Ext(entry.Name()) != ".ci" {
				continue
			}
			body, err := os.ReadFile(filepath.Join(dir, entry.Name())) //nolint:gosec // test corpus under repo root
			if err != nil {
				t.Fatal(err)
			}
			text := string(body)
			for _, needle := range needles {
				if !strings.Contains(text, needle.name) {
					continue
				}
				// ze-stripped is a substring of ze-stripped-flow; only check
				// ze-stripped if it appears outside ze-stripped-flow.
				if needle.name == "ze-stripped" && !strings.Contains(strings.ReplaceAll(text, "ze-stripped-flow", ""), "ze-stripped") {
					continue
				}
				if suite.Binaries&needle.flag == 0 {
					t.Errorf("test/%s/%s references %s, but suite %q does not declare it in Binaries", suite.Name, entry.Name(), needle.name, suite.Name)
				}
			}
		}
	}
}

// VALIDATES: owner ruling 3c5ba4d6da (VPP is supported in the first release)
// keeps the vpp suite as release evidence alongside static and traffic without
// describing it as post-first-release.
func TestVPPSuiteIsFirstReleaseEvidence(t *testing.T) {
	suite, ok := SuiteNamed(suiteVpp)
	if !ok {
		t.Fatalf("suite %q is not declared", suiteVpp)
	}
	if !strings.Contains(suite.Why, "release evidence only") {
		t.Errorf("suite %q Why = %q, want release evidence only", suiteVpp, suite.Why)
	}
	if strings.Contains(suite.Why, "after the first release") {
		t.Errorf("suite %q Why still states post-first-release deferral: %q", suiteVpp, suite.Why)
	}
}
