// Design: docs/architecture/testing/verify-freshness-scope.md -- native verifier dependency stages
// Overview: verifydeps.go -- plans, execution, and structured reports

package verifydeps

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"
)

const testModulePath = "github.com/ze-software/ze"

// VALIDATES: the verifier-only command exposes its five native actions.
// PREVENTS: losing an action during verification routing changes.
func TestTheActionTableIsComplete(t *testing.T) {
	listing := Actions()
	got := make([]string, 0, len(listing.Actions))
	for _, action := range listing.Actions {
		got = append(got, action.Verb)
	}
	want := []string{
		VerbEvidenceVet,
		VerbVulnerability,
		VerbUnitCached,
		VerbUnitChanged,
		VerbUnitRaceChanged,
		VerbAlloc,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("verbs are %v, want %v", got, want)
	}
}

// VALIDATES: evidence vet covers every native Linux evidence package under the
// pinned non-cgo toolchain environment.
// PREVENTS: deleting one migrated evidence area from the vet population.
func TestEvidenceVetPlanPreservesItsExactPopulation(t *testing.T) {
	root := t.TempDir()
	for _, directory := range []string{"internal/le/verify/evidence", "internal/le/test/deployment", "internal/le/test/qemu"} {
		mkdir(t, root, directory)
	}
	plan, _, code, err := planFor(context.Background(), root, VerbEvidenceVet, verifyengine.Uncut(), fakeDependencies(root))
	if err != nil || code != 0 {
		t.Fatalf("plan failed with code %d: %v", code, err)
	}
	want := []string{"go", "vet", "./internal/le/verify/evidence/...", "./internal/le/test/deployment/...", "./internal/le/test/qemu/..."}
	if !slices.Equal(plan.Commands[0].Command, want) {
		t.Fatalf("command is %v, want %v", plan.Commands[0].Command, want)
	}
	assertOverride(t, plan.Commands[0], "GOOS=linux")
	assertOverride(t, plan.Commands[0], "CGO_ENABLED=0")
	assertNoOverride(t, plan.Commands[0], "GOARCH=")
	if slices.Contains(plan.Commands[0].Command, "-tags") {
		t.Fatal("evidence vet unexpectedly carries feature tags")
	}
}

// VALIDATES: vulnerability scanning resolves and directly executes an installed
// host tool over ./..., while only the scanner receives Linux/amd64.
// PREVENTS: restoring go run, cross-compiling the tool, or scanning the host
// package graph.
func TestVulnerabilityPlanUsesTheInstalledToolDirectly(t *testing.T) {
	root := t.TempDir()
	deps := fakeDependencies(root)
	deps.lookPath = func(name string) (string, error) {
		if name != "govulncheck" {
			t.Fatalf("looked up %q, want govulncheck", name)
		}
		return "/tools/govulncheck", nil
	}
	plan, _, code, err := planFor(context.Background(), root, VerbVulnerability, verifyengine.Uncut(), deps)
	if err != nil || code != 0 {
		t.Fatalf("plan failed with code %d: %v", code, err)
	}
	want := []string{"/tools/govulncheck", "./..."}
	if !slices.Equal(plan.Commands[0].Command, want) {
		t.Fatalf("command is %v, want %v", plan.Commands[0].Command, want)
	}
	assertOverride(t, plan.Commands[0], "GOOS=linux")
	assertOverride(t, plan.Commands[0], "GOARCH=amd64")
	assertNoOverride(t, plan.Commands[0], "GOTOOLCHAIN=")
	if slices.Contains(plan.Commands[0].Command, "run") {
		t.Fatal("vulnerability command routes through go run")
	}
}

// VALIDATES: a missing govulncheck fails before a scan with the shell's
// cannot-start code.
// PREVENTS: a missing SCA tool becoming a successful no-op.
func TestVulnerabilityPlanFailsClosedWhenTheToolIsMissing(t *testing.T) {
	root := t.TempDir()
	deps := fakeDependencies(root)
	deps.lookPath = func(string) (string, error) { return "", errors.New("not installed") }
	_, children, code, err := planFor(context.Background(), root, VerbVulnerability, verifyengine.Uncut(), deps)
	if err == nil || code != gaterun.CannotStart {
		t.Fatalf("missing tool answered code %d and error %v", code, err)
	}
	if len(children) != 0 {
		t.Fatalf("missing tool started children: %v", children)
	}
}

// VALIDATES: the cacheable pass derives the go-list population, excludes the
// module root, then runs shipped tags before bare-core compile-out checks.
// PREVENTS: testing ./... with the root tooling package or omitting the second
// absent-feature check.
func TestUnitCachedPlanPreservesPackageAndTagPopulations(t *testing.T) {
	root := t.TempDir()
	deps := fakeDependencies(root)
	deps.execute = scriptedExecutor(map[string]scriptedResult{
		"go list ./...": {output: testModulePath + "\n" + testModulePath + "/cmd/ze\n" + testModulePath + "/internal/core/x\n"},
	})
	plan, children, code, err := planFor(context.Background(), root, VerbUnitCached, verifyengine.Uncut(), deps)
	if err != nil || code != 0 {
		t.Fatalf("plan failed with code %d: %v", code, err)
	}
	wantPackages := []string{testModulePath + "/cmd/ze", testModulePath + "/internal/core/x"}
	if !slices.Equal(plan.Packages, wantPackages) {
		t.Fatalf("packages are %v, want %v", plan.Packages, wantPackages)
	}
	if len(children) != 1 || !slices.Equal(children[0].Command, []string{"go", "list", "./..."}) {
		t.Fatalf("discovery children are %+v", children)
	}
	if len(plan.Commands) != 2 {
		t.Fatalf("planned %d commands, want 2", len(plan.Commands))
	}
	assertContainsSequence(t, plan.Commands[0].Command, "-tags", "ze_core ze_bgp ze_web", wantPackages[0], wantPackages[1])
	assertContainsSequence(t, plan.Commands[1].Command, "-tags", "ze_core", "./cmd/ze/hub")
	assertOverride(t, plan.Commands[0], "CGO_ENABLED=0")
	assertOverride(t, plan.Commands[0], "GOMAXPROCS=4")
}

// VALIDATES: a child failure preserves the first external exit code without
// omitting the compile-out population.
// PREVENTS: a later compile-out check hiding the full-pass failure.
func TestUnitCachedPreservesTheFirstFailureCode(t *testing.T) {
	root := t.TempDir()
	deps := fakeDependencies(root)
	calls := 0
	deps.execute = func(_ context.Context, plan CommandPlan, _ io.Writer) (string, ChildReport) {
		if out, ok := anchorAnswer(plan); ok {
			return out, childFrom(plan, 0)
		}
		calls++
		code := 0
		output := ""
		if plan.Name == "go-package-population" {
			output = testModulePath + "/internal/core/x\n"
		} else if strings.HasSuffix(plan.Name, ":full") {
			code = 23
		}
		return output, childFrom(plan, code)
	}
	report, code := run(context.Background(), root, VerbUnitCached, verifyengine.Uncut(), deps)
	if code != 23 || report.Code != 23 {
		t.Fatalf("stage answered %d / report %d, want 23", code, report.Code)
	}
	if calls != 3 {
		t.Fatalf("executed %d commands, want discovery and both test populations", calls)
	}
	if len(report.Children) != 3 {
		t.Fatalf("reported %d children, want 3", len(report.Children))
	}
}

// VALIDATES: changed-race selection includes mapped groups in native table order
// plus buildable unmapped packages, then enables both race and cgo.
// PREVENTS: silently dropping a changed package, changing group order, or
// confusing a race run with the non-cgo cached pass.
func TestRaceChangedDerivesTheExactPopulationAndEnvironment(t *testing.T) {
	root := t.TempDir()
	anchoredCheckout(t, root)
	deps := fakeDependencies(root)
	unmapped := filepath.Join(root, "internal", "le", "verify", "deps")
	deps.execute = scriptedExecutor(map[string]scriptedResult{
		"git diff --name-only -- *.go":                                             {output: "internal/core/x.go\ninternal/le/verify/deps/new.go\n"},
		"git diff --cached --name-only -- *.go":                                    {output: "internal/component/bgp/x.go\n"},
		"git ls-files --others --exclude-standard -- *.go":                         {},
		"go list -e -f {{if not .Error}}{{.Dir}}{{end}} ./internal/le/verify/deps": {output: unmapped + "\n"},
	})
	plan, _, code, err := planFor(context.Background(), root, VerbUnitRaceChanged, verifyengine.Uncut(), deps)
	if err != nil || code != 0 {
		t.Fatalf("plan failed with code %d: %v", code, err)
	}
	want := []string{"./internal/component/bgp/...", "./internal/core/...", "./internal/le/verify/deps"}
	if !slices.Equal(plan.Packages, want) {
		t.Fatalf("packages are %v, want %v", plan.Packages, want)
	}
	if len(plan.Commands) != 2 {
		t.Fatalf("planned %d test commands, want 2", len(plan.Commands))
	}
	if !slices.Contains(plan.Commands[0].Command, "-race") {
		t.Fatalf("race command has no -race: %v", plan.Commands[0].Command)
	}
	assertOverride(t, plan.Commands[0], "CGO_ENABLED=1")
	assertOverride(t, plan.Commands[0], "GOMAXPROCS=4")
	assertContainsSequence(t, plan.Commands[0].Command, want...)
}

// VALIDATES: every changed-scope query is required, and its exact failure code
// reaches the stage verdict.
// PREVENTS: a failed git query being read as no changed Go files.
func TestRaceChangedFailsClosedOnPopulationFailure(t *testing.T) {
	root := t.TempDir()
	anchoredCheckout(t, root)
	deps := fakeDependencies(root)
	deps.execute = func(_ context.Context, plan CommandPlan, _ io.Writer) (string, ChildReport) {
		if out, ok := anchorAnswer(plan); ok {
			return out, childFrom(plan, 0)
		}
		return "", childFrom(plan, 7)
	}
	report, code := run(context.Background(), root, VerbUnitRaceChanged, verifyengine.Uncut(), deps)
	if code != 7 || report.Error == "" {
		t.Fatalf("stage answered code %d and error %q", code, report.Error)
	}
	if len(report.Children) != 1 {
		t.Fatalf("reported %d children, want the first failed query", len(report.Children))
	}
}

// VALIDATES: a genuinely empty changed population runs no race command, reports
// baseline validation and four successful git queries, and says it executed no
// test.
// PREVENTS: treating fail-closed discovery as permission to skip, running broad
// race tests when nothing changed, or leaving the skip in a stderr note that no
// certificate holds.
func TestRaceChangedEmptyPopulationRunsNoTests(t *testing.T) {
	root := t.TempDir()
	anchoredCheckout(t, root)
	deps := fakeDependencies(root)
	deps.execute = scriptedExecutor(map[string]scriptedResult{
		"git diff --name-only -- *.go":                     {},
		"git diff --cached --name-only -- *.go":            {},
		"git ls-files --others --exclude-standard -- *.go": {},
	})
	report, code := run(context.Background(), root, VerbUnitRaceChanged, verifyengine.Uncut(), deps)
	if code != 0 || report.Code != 0 {
		t.Fatalf("empty population answered %d / %d", code, report.Code)
	}
	if len(report.Children) != 6 {
		t.Fatalf("reported %d children, want the anchor's two queries and four change queries", len(report.Children))
	}
	if !report.Skipped || report.Reason == "" {
		t.Fatalf("report says skipped=%v reason=%q, want a stated skip", report.Skipped, report.Reason)
	}
}

// VALIDATES: a skipped changed-group pass and a pass that raced its packages
// are two different answers on the report, not one exit code.
// PREVENTS: reading a stage that executed nothing as a pass over tests that
// ran, which is what the exit code alone says
// (plan/journal/gate-excludes-part-of-its-population.md).
func TestARaceChangedSkipIsNotReadableAsAPassOverTests(t *testing.T) {
	root := t.TempDir()
	anchoredCheckout(t, root)

	quiet := fakeDependencies(root)
	quiet.execute = scriptedExecutor(map[string]scriptedResult{
		"git diff --name-only -- *.go":                     {},
		"git diff --cached --name-only -- *.go":            {},
		"git ls-files --others --exclude-standard -- *.go": {},
	})
	skipped, skippedCode := run(context.Background(), root, VerbUnitRaceChanged, verifyengine.Uncut(), quiet)

	busy := fakeDependencies(root)
	busy.execute = scriptedExecutor(map[string]scriptedResult{
		"git diff --name-only -- *.go":                     {output: "internal/core/env/env.go\n"},
		"git diff --cached --name-only -- *.go":            {},
		"git ls-files --others --exclude-standard -- *.go": {},
	})
	executed, executedCode := run(context.Background(), root, VerbUnitRaceChanged, verifyengine.Uncut(), busy)

	if skippedCode != 0 || executedCode != 0 {
		t.Fatalf("codes are %d and %d, want both 0", skippedCode, executedCode)
	}
	if !skipped.Skipped {
		t.Error("the stage that ran no test does not say so")
	}
	if executed.Skipped {
		t.Errorf("the stage that raced %v reports itself skipped", executed.Packages)
	}
	if len(executed.Children) <= len(skipped.Children) {
		t.Errorf("both runs reported %d children, so the report cannot tell them apart",
			len(skipped.Children))
	}
	if skipped.Text() == executed.Text() {
		t.Errorf("both runs render %q", skipped.Text())
	}
}

// VALIDATES: changed Go files whose every directory resolves to no package
// answer non-zero and name those directories.
// PREVENTS: certifying a change the stage never tested. `go list` DROPS a
// directory it cannot load, so a deleted package, a build-ignored directory and
// a package the toolchain failed on all reach the selector as an empty answer.
func TestRaceChangedRefusesAChangeSetThatResolvedToNoPackage(t *testing.T) {
	root := t.TempDir()
	anchoredCheckout(t, root)
	deps := fakeDependencies(root)
	deps.execute = scriptedExecutor(map[string]scriptedResult{
		"git diff --name-only -- *.go":                                      {output: "internal/le/gone/gone.go\n"},
		"git diff --cached --name-only -- *.go":                             {},
		"git ls-files --others --exclude-standard -- *.go":                  {},
		"go list -e -f {{if not .Error}}{{.Dir}}{{end}} ./internal/le/gone": {},
	})
	report, code := run(context.Background(), root, VerbUnitRaceChanged, verifyengine.Uncut(), deps)
	if code == 0 || report.Code == 0 {
		t.Fatalf("a change set covering no package answered %d / %d, want non-zero", code, report.Code)
	}
	if report.Skipped {
		t.Error("a refusal reports itself as an entitled skip")
	}
	if !strings.Contains(report.Error, "./internal/le/gone") {
		t.Errorf("error is %q, want it to name the directory that resolved to no package", report.Error)
	}
}

// VALIDATES: a stage whose plan holds fewer commands than its runner executes
// refuses instead of answering 0.
// PREVENTS: an empty command list reading like a pass over the stage's whole
// population, and an index panic in the two runners that address their commands
// by position.
func TestAStageThatPlannedNoCommandRefusesInsteadOfPassing(t *testing.T) {
	root := t.TempDir()
	refuse := func(_ context.Context, plan CommandPlan, _ io.Writer) (string, ChildReport) {
		if out, ok := anchorAnswer(plan); ok {
			return out, childFrom(plan, 0)
		}
		t.Fatalf("executed %v for a stage that planned nothing", plan.Command)
		return "", ChildReport{}
	}
	deps := fakeDependencies(root)
	deps.execute = refuse

	cases := []struct {
		name string
		plan Plan
		run  func(Plan, Report) (Report, int)
	}{
		{
			name: VerbEvidenceVet,
			plan: Plan{Verb: VerbEvidenceVet, Action: actionEvidenceVet},
			run: func(plan Plan, report Report) (Report, int) {
				return runCommands(context.Background(), plan, report, refuse)
			},
		},
		{
			name: VerbUnitCached,
			plan: Plan{
				Verb:     VerbUnitCached,
				Action:   actionUnitCached,
				Commands: []CommandPlan{{Name: "only-one", Command: []string{"go", "test"}}},
			},
			run: func(plan Plan, report Report) (Report, int) {
				return runUnitCached(context.Background(), plan, report, refuse)
			},
		},
		{
			name: VerbAlloc,
			plan: Plan{Verb: VerbAlloc, Action: actionAlloc},
			run: func(plan Plan, report Report) (Report, int) {
				return runAlloc(context.Background(), plan, report, deps)
			},
		},
	}
	for _, testCase := range cases {
		report, code := testCase.run(testCase.plan, reportFromPlan(testCase.plan))
		if code != gaterun.CannotStart {
			t.Errorf("%s answered %d, want %d", testCase.name, code, gaterun.CannotStart)
		}
		if report.Error == "" {
			t.Errorf("%s refused with no stated reason", testCase.name)
		}
		if report.Skipped {
			t.Errorf("%s reports an unplanned stage as an entitled skip", testCase.name)
		}
	}
}

func mkdirAllocPackages(t *testing.T, root string) {
	t.Helper()
	for _, pkg := range allocPackages {
		relative := strings.TrimSuffix(strings.TrimPrefix(pkg, "./"), "/...")
		mkdir(t, root, relative)
	}
}

// VALIDATES: allocation planning preserves the exact package boundary,
// count-based benchtime, log path, benchmark flags, and non-cgo environment.
// PREVENTS: benchmarking plugin/server, inheriting time-based benchtime, or
// turning an allocation measurement into a race build.
func TestAllocPlanPreservesBenchmarkContract(t *testing.T) {
	root := t.TempDir()
	mkdirAllocPackages(t, root)
	deps := fakeDependencies(root)
	deps.getenv = func(key string) string {
		if key == "ALLOC_GATE_BENCHTIME" {
			return "450x"
		}
		return ""
	}
	plan, _, code, err := planFor(context.Background(), root, VerbAlloc, verifyengine.Uncut(), deps)
	if err != nil || code != 0 {
		t.Fatalf("plan failed with code %d: %v", code, err)
	}
	if plan.Benchtime != "450x" {
		t.Fatalf("benchtime is %q, want 450x", plan.Benchtime)
	}
	wantLog := filepath.Join(root, "tmp", "verify", "alloc-gate-bench.txt")
	if plan.BenchmarkLog != wantLog {
		t.Fatalf("log is %q, want %q", plan.BenchmarkLog, wantLog)
	}
	for _, pkg := range plan.Packages {
		if strings.Contains(pkg, "plugin/server") || pkg == "./internal/component/plugin/..." {
			t.Fatalf("allocation population must not include plugin/server: %v", plan.Packages)
		}
	}
	wantSeq := append([]string{"-run", "^$", "-bench", ".", "-benchmem", "-benchtime=450x"}, allocPackages...)
	assertContainsSequence(t, plan.Commands[0].Command, wantSeq...)
	assertOverride(t, plan.Commands[0], "CGO_ENABLED=0")
}

// VALIDATES: allocation parsing enforces B/op ceilings alongside allocs/op,
// failing when B/op exceeds its ceiling even if allocs/op stays within ceiling.
// PREVENTS: a silent buffer-size doubling passing the allocation gate.
func TestAllocationVerdictsEnforceBytesCeiling(t *testing.T) {
	output := "BenchmarkOK-4    300  10.0 ns/op   64 B/op  1 allocs/op\n" +
		"BenchmarkBloat-4 300  10.0 ns/op  256 B/op  1 allocs/op\n"
	verdicts, err := allocationVerdictsWithBytes(output,
		map[string]int{"BenchmarkOK": 1, "BenchmarkBloat": 1},
		map[string]int64{"BenchmarkOK": 64, "BenchmarkBloat": 128},
	)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]AllocationVerdict, len(verdicts))
	for _, verdict := range verdicts {
		byName[verdict.Name] = verdict
	}
	if !byName["BenchmarkOK"].Passed {
		t.Errorf("BenchmarkOK should pass: %+v", byName["BenchmarkOK"])
	}
	if byName["BenchmarkBloat"].Passed || byName["BenchmarkBloat"].BytesPerOp != 256 {
		t.Errorf("BenchmarkBloat should fail on B/op=256 > 128: %+v", byName["BenchmarkBloat"])
	}
}

// VALIDATES: allocation parsing strips the processor suffix, uses the worst
// repeated sample, accepts the ceiling boundary, and rejects both ceiling+1 and
// absent registered benchmarks.
// PREVENTS: a partial or repeated benchmark output passing the ceiling gate.
func TestAllocationVerdictsEnforceBoundaryWorstAndMissing(t *testing.T) {
	output := "BenchmarkBoundary-4 300 5 allocs/op\n" +
		"BenchmarkWorst-4 300 1 allocs/op\n" +
		"BenchmarkWorst-4 300 7 allocs/op\n"
	verdicts, err := allocationVerdicts(output, map[string]int{
		"BenchmarkBoundary": 5,
		"BenchmarkWorst":    6,
		"BenchmarkMissing":  0,
	})
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]AllocationVerdict, len(verdicts))
	for _, verdict := range verdicts {
		byName[verdict.Name] = verdict
	}
	if !byName["BenchmarkBoundary"].Passed {
		t.Errorf("ceiling boundary failed: %+v", byName["BenchmarkBoundary"])
	}
	if byName["BenchmarkWorst"].Passed || byName["BenchmarkWorst"].AllocsPerOp != 7 {
		t.Errorf("worst sample did not fail: %+v", byName["BenchmarkWorst"])
	}
	if !byName["BenchmarkMissing"].Missing || byName["BenchmarkMissing"].Passed {
		t.Errorf("missing benchmark did not fail closed: %+v", byName["BenchmarkMissing"])
	}
}

// VALIDATES: the allocation stage streams and logs the benchmark bytes before
// applying the native ceiling verdict.
// PREVENTS: parsing a different output than the operator saw or silently losing
// the permanent benchmark log.
func TestAllocRunLogsAndEnforcesTheSameOutput(t *testing.T) {
	root := t.TempDir()
	mkdirAllocPackages(t, root)
	deps := fakeDependencies(root)
	deps.ceilings = func() map[string]int { return map[string]int{"BenchmarkHot": 0} }
	const benchmark = "BenchmarkHot-4 300 1 allocs/op\n"
	deps.execute = func(_ context.Context, plan CommandPlan, writer io.Writer) (string, ChildReport) {
		if out, ok := anchorAnswer(plan); ok {
			return out, childFrom(plan, 0)
		}
		if writer != nil {
			if _, err := io.WriteString(writer, benchmark); err != nil {
				t.Fatalf("write benchmark output: %v", err)
			}
		}
		return benchmark, childFrom(plan, 0)
	}
	report, code := run(context.Background(), root, VerbAlloc, verifyengine.Uncut(), deps)
	if code != 1 || len(report.Allocations) != 1 || report.Allocations[0].Passed {
		t.Fatalf("allocation regression report is %+v, code %d", report, code)
	}
	logged, err := os.ReadFile(filepath.Join(root, "tmp", "verify", "alloc-gate-bench.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(logged) != benchmark {
		t.Fatalf("logged %q, want %q", logged, benchmark)
	}
}

// VALIDATES: action dispatch reaches each commissioned verb without deriving a
// Make target name.
// PREVENTS: a registered root whose action table cannot invoke its runners.
func TestEveryActionDispatches(t *testing.T) {
	seen := make(map[string]bool)
	area := actionTable(func(_ context.Context, _ string, verb string, _ verifyengine.Part) (Report, int) {
		seen[verb] = true
		return Report{Verb: verb}, 0
	})
	for _, verb := range []string{VerbEvidenceVet, VerbVulnerability, VerbUnitCached, VerbUnitRaceChanged, VerbAlloc} {
		if _, code := area.Answer([]string{verb}); code != 0 {
			t.Fatalf("%s answered %d", verb, code)
		}
		if !seen[verb] {
			t.Errorf("%s did not reach its runner", verb)
		}
	}
}

type scriptedResult struct {
	output string
	code   int
}

func scriptedExecutor(results map[string]scriptedResult) commandExecutor {
	return func(_ context.Context, plan CommandPlan, writer io.Writer) (string, ChildReport) {
		if out, ok := anchorAnswer(plan); ok {
			return out, childFrom(plan, 0)
		}
		key := strings.Join(plan.Command, " ")
		result, ok := results[key]
		if !ok {
			return "", childFrom(plan, 0)
		}
		if writer != nil && result.output != "" {
			_, _ = io.WriteString(writer, result.output)
		}
		return result.output, childFrom(plan, result.code)
	}
}

func fakeDependencies(root string) dependencies {
	chain := gotoolchain.Toolchain{
		Root:        root,
		Features:    []string{"ze_bgp", "ze_web"},
		GoToolchain: "go1.27.0",
		Procs:       4,
		Timeout:     "20m",
	}
	return dependencies{
		toolchain: func(string) (gotoolchain.Toolchain, error) { return chain, nil },
		module:    func(string) (string, error) { return testModulePath, nil },
		execute:   scriptedExecutor(nil),
		lookPath:  func(string) (string, error) { return "/tools/govulncheck", nil },
		getenv:    func(string) string { return "" },
		ceilings:  func() map[string]int { return map[string]int{} },
	}
}

func childFrom(plan CommandPlan, code int) ChildReport {
	return ChildReport{
		Name:      plan.Name,
		Command:   slices.Clone(plan.Command),
		Overrides: slices.Clone(plan.Overrides),
		Code:      code,
	}
}

func assertOverride(t *testing.T, plan CommandPlan, want string) {
	t.Helper()
	if !slices.Contains(plan.Overrides, want) {
		t.Errorf("overrides are %v, want %q", plan.Overrides, want)
	}
}

func assertNoOverride(t *testing.T, plan CommandPlan, prefix string) {
	t.Helper()
	for _, got := range plan.Overrides {
		if strings.HasPrefix(got, prefix) {
			t.Errorf("override %q unexpectedly has prefix %q", got, prefix)
		}
	}
}

func assertContainsSequence(t *testing.T, values []string, sequence ...string) {
	t.Helper()
	position := 0
	for _, value := range values {
		if position < len(sequence) && value == sequence[position] {
			position++
		}
	}
	if position != len(sequence) {
		t.Errorf("%v does not contain ordered sequence %v", values, sequence)
	}
}

func mkdir(t *testing.T, root, relative string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(relative)), 0o755); err != nil {
		t.Fatal(err)
	}
}

// anchoredCheckout isolates root from the real checkout's published scope, so
// the change set comes only from the fixture's git answers (anchorAnswer).
func anchoredCheckout(t *testing.T, root string) {
	t.Helper()
	t.Setenv("ZE_VERIFY_SCOPE_PACKAGES", "")
	t.Setenv(repochanged.ScopeFileKey, "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	mkdir(t, root, "tmp")
}

// The fixture's upstream and the merge base the change set is anchored on
// (repochanged.ResolveAnchor): the branch tracks "upstream", whose merge base
// with HEAD is "anchor". anchorBranchQuery is the query a no-upstream refusal
// asks to tell a branch from a detached HEAD.
const (
	anchorUpstreamQuery = "git rev-parse --verify -q @{u}^{commit}"
	anchorMergeQuery    = "git merge-base HEAD upstream"
	anchorBranchQuery   = "git rev-parse --abbrev-ref HEAD"
)

// anchorAnswer answers the two git queries ResolveAnchor asks, so a scripted
// executor stands for a checkout whose branch has an upstream.
func anchorAnswer(plan CommandPlan) (string, bool) {
	switch strings.Join(plan.Command, " ") {
	case anchorUpstreamQuery:
		return "upstream\n", true
	case anchorMergeQuery:
		return "anchor\n", true
	}
	return "", false
}

// publishWholeTree writes the change set a full verify run publishes, `./...`
// for this checkout, which is the only way a race population is the whole tree.
func publishWholeTree(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "tmp", "scope-packages.txt")
	if err := os.WriteFile(path, []byte("root "+root+"\n./...\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(repochanged.ScopeFileKey, path)
	env.ResetCache()
}

// VALIDATES: a red test stage says WHICH packages failed, in the answer the
// verify engine reads its groups out of.
// PREVENTS: the largest stage in the run staying unattributable. A group with
// no usable paths names no file to `./le verify reds`, so no session can tell
// whose failing test it is. When the commit gate charged reds, measured on 2026-09-21:
// a run with five unattributed red stages charged each commit three debt rows,
// and the same commit took one once four of them went green.
func TestARedTestStageNamesThePackagesThatFailed(t *testing.T) {
	report := Report{
		Action: "verify deps/unit-cached",
		Verb:   VerbUnitCached,
		Code:   1,
		Children: []ChildReport{{
			Name: "unit",
			Code: 1,
			Output: "ok  \tgithub.com/ze-software/ze/internal/le\t1.000s\n" +
				"FAIL\tgithub.com/ze-software/ze/internal/le/site\t145.360s\n",
		}},
	}
	report.FailedPackages = failingPackages("", report, func(string) (string, error) {
		return testModulePath, nil
	})

	text := report.Text()
	if !strings.Contains(text, `"kind":"package"`) {
		t.Errorf("the answer declares no package group:\n%s", text)
	}
	if !strings.Contains(text, `"related":["internal/le/site"]`) {
		t.Errorf("the group names no failing package:\n%s", text)
	}
	if !strings.Contains(text, `"rerun":"./le verify deps unit-cached"`) {
		t.Errorf("the group's rerun is not a command a reader can type:\n%s", text)
	}
	if !strings.Contains(text, "VERIFY FAILURE GROUPS COMPLETE: 1") {
		t.Errorf("the declaration is not closed, so the engine drops it:\n%s", text)
	}
}

// VALIDATES: a green stage and a red one that named nothing each declare no
// group.
// PREVENTS: a group on a pass, which would name a red nobody has, and an
// invented attribution for a failure the scanner could not place.
func TestOnlyARedStageThatNamedAPackageDeclaresAGroup(t *testing.T) {
	for name, report := range map[string]Report{
		"a stage that passed": {
			Action: "verify deps/unit-cached", Code: 0,
			FailedPackages: []string{"internal/le/site"},
		},
		"a red that named nothing": {
			Action: "verify deps/unit-cached", Code: 1,
			Children: []ChildReport{{Name: "unit", Code: 1, Output: "signal: killed\n"}},
		},
	} {
		if text := report.Text(); strings.Contains(text, "VERIFY FAILURE GROUP:") {
			t.Errorf("%s declared a group:\n%s", name, text)
		}
	}
}

// VALIDATES: a module path this checkout cannot answer attributes nothing.
// PREVENTS: a guessed directory. The unattributed answer is the behavior that
// already stood, and it is the honest one.
func TestAnUnreadableModulePathAttributesNothing(t *testing.T) {
	report := Report{Code: 1, Children: []ChildReport{{
		Output: "FAIL\tgithub.com/ze-software/ze/internal/le/site\t1.000s\n",
	}}}
	got := failingPackages("", report, func(string) (string, error) {
		return "", errors.New("no go.mod here")
	})
	if got != nil {
		t.Errorf("failingPackages = %v with no module path", got)
	}
}
