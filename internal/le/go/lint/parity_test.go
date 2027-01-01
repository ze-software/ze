// Related: verifylint.go -- exact argv, environment, output order, and first-failure behavior
// Related: matrix.go -- every build flavor the former producer selected
//
// VALIDATES: verify-lint run directly executes every non-empty golangci-lint pass with
// the current config, derived package scope, and resource ceilings.
// PREVENTS: a native verifier silently dropping a tagged build, linting an empty
// scope, inheriting the ambient toolchain, or replacing a child's status with 1.
package golint

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/go/toolchain/toolchaintest"
	"github.com/ze-software/ze/internal/le/job"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/population"
)

// fixtureConfig mirrors the shape of the checkout .golangci.yml that the
// derivation has to preserve: a build-tags block to drop, and a rules path
// stated relative to the directory holding the configuration.
const fixtureConfig = `version: "2"
run:
  timeout: 10m
  build-tags:
    - ze_core
    - ze_a
    - ze_b
linters:
  enable:
    - errcheck
  settings:
    gocritic:
      settings:
        ruleguard:
          rules: '${config-path}/.golangci/ruleguard/modern.go'
`

// fixtureChain gives lint a worker count apart from the test core share, so
// the "-j 8" every expected pass carries proves the pass reads LintJobs.
func fixtureChain(root string) gotoolchain.Toolchain {
	return gotoolchain.Toolchain{
		Root: root, GoToolchain: "go1.26.6", Procs: 2, LintJobs: 8, LintMemLimit: "9GiB",
	}
}

func lintFixture(t *testing.T) (string, []string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, configName), []byte(fixtureConfig), 0o600); err != nil {
		t.Fatalf("write lint config: %v", err)
	}
	files := make([]string, 0, len(basePasses())+len(flavorMatrix(nil))+4)
	for index := range len(basePasses()) + len(flavorMatrix(nil)) {
		path := filepath.ToSlash(filepath.Join("pkg", "p"+twoDigits(index), "file.go"))
		files = append(files, path)
		writeLintFile(t, root, path, "package fixture\n")
	}
	// The four RESIDUE paths are in the fixture on purpose. An excuse for a
	// member that has left the population is the same finding as an excuse for
	// a member that is no longer blind (population.Claim.Assess), so a residue
	// entry whose file the fixture lacks reports as Healed and fails this test.
	files = append(files, "examples/plugin/go/main.go", "tools.go", ".golangci/ruleguard/modern.go", "internal/component/vpp/bundle_embed.go")
	writeLintFile(t, root, "examples/plugin/go/main.go", "package main\n")
	writeLintFile(t, root, "tools.go", "//go:build tools\n\npackage tools\n")
	writeLintFile(t, root, ".golangci/ruleguard/modern.go", "//go:build ruleguard\n\npackage ruleguard\n")
	writeLintFile(t, root, "internal/component/vpp/bundle_embed.go", "//go:build linux && (amd64 || arm64) && ze_vpp_runtime\n\npackage vpp\n")
	// The input guard asks git which selected inputs it ignores, so the
	// fixture is its own work tree, never one an enclosing directory holds.
	lintGuardGit(t, root, "init", "--quiet")
	return root, files
}

func writeLintFile(t *testing.T, root, relative, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("write fixture %s: %v", relative, err)
	}
}

func twoDigits(value int) string {
	if value < 10 {
		return "0" + strconv.Itoa(value)
	}
	return strconv.Itoa(value)
}

type captureCall struct {
	argv        []string
	environment []string
}

func fixtureOps(root string, tracked []string) (runnerOps, *[]captureCall) {
	goListIndex := 0
	calls := make([]captureCall, 0)
	capture := func(_ context.Context, argv []string, _ string, environment []string) commandResult {
		calls = append(calls, captureCall{
			argv:        slices.Clone(argv),
			environment: slices.Clone(environment),
		})
		switch argv[0] {
		case listProgram:
			path := filepath.Join(root, "pkg", "p"+twoDigits(goListIndex), "file.go")
			goListIndex++
			return commandResult{stdout: []byte(fmt.Sprintf(`{"Dir":%q,"Name":"fixture","ImportPath":%q,"GoFiles":["file.go"]}`+"\n", filepath.Dir(path), "lintfixture/pkg/p"+twoDigits(goListIndex-1)))}
		case trackedProgram:
			return commandResult{stdout: append([]byte(strings.Join(tracked, "\x00")), 0)}
		default:
			return commandResult{code: 127, err: errors.New("unexpected capture command")}
		}
	}
	return runnerOps{
		lookPath:      func(name string) (string, error) { return "/bin/" + name, nil },
		capture:       capture,
		stream:        func(context.Context, []string, string, []string, io.Writer) (int, error) { return 0, nil },
		release:       pinnedLinter,
		inputSnapshot: unchangedSnapshot,
		inputChanges:  unchangedInputs,
	}, &calls
}

// pinnedLinter is the release seam of a fixture whose linter is the pinned
// release: it refuses nothing.
func pinnedLinter(context.Context, string) error { return nil }

// unchangedSnapshot and unchangedInputs are the input seam of a fixture in
// which no input moves.
func unchangedSnapshot(string) (job.InputSnapshot, error) { return job.InputSnapshot{}, nil }

func unchangedInputs(string, job.InputSnapshot, func(string) bool) ([]job.InputChange, error) {
	return nil, nil
}

// generationChanges is the input seam of a fixture that moves one input: once
// generation reads "after", pkg/p00/file.go has changed. It is reported only
// when the plan's population reaches it, exactly as job.ChangedInputs asks
// reaches.
func generationChanges(generation *string) func(string, job.InputSnapshot, func(string) bool) ([]job.InputChange, error) {
	const edited = "pkg/p00/file.go"
	return func(_ string, _ job.InputSnapshot, reaches func(string) bool) ([]job.InputChange, error) {
		if *generation == "after" && reaches(edited) {
			return []job.InputChange{{Path: edited, Kind: job.ChangedContent}}, nil
		}
		return nil, nil
	}
}

// realInputs installs the real snapshot and change seam on ops.
func realInputs(ops *runnerOps) {
	measured := realRunnerOps()
	ops.inputSnapshot = measured.inputSnapshot
	ops.inputChanges = measured.inputChanges
}

func TestVerifyLintRunActionIsNativeAndGateless(t *testing.T) {
	listing := Actions()
	if listing.Area != "go lint" || len(listing.Actions) != 1 {
		t.Fatalf("verify-lint actions = %#v, want one verify-lint action", listing)
	}
	row := listing.Actions[0]
	if row.Verb != "run" || row.Writes {
		t.Fatalf("verify-lint run is not a native gateless action: %#v", row)
	}
}

func TestVerifyLintRunActionGrammarRefusesMalformedScope(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "missing package value",
			args: []string{"run", "scope"},
			want: "error: argument keyword \"scope\" requires <packages>\n",
		},
		{
			name: "repeated scope",
			args: []string{"run", "scope", "./cmd/ze", "scope", "./internal/le"},
			want: "error: argument keyword \"scope\" was provided more than once\n",
		},
		{
			name: "unquoted package list",
			args: []string{"run", "scope", "./cmd/ze", "./internal/le"},
			want: "error: le go lint run takes no argument keyword \"./internal/le\"; use one of: le go lint run scope <packages>, le go lint run changed\n",
		},
		{
			name: "undeclared positional",
			args: []string{"run", "./cmd/ze"},
			want: "error: le go lint run takes no argument keyword \"./cmd/ze\"; use one of: le go lint run scope <packages>, le go lint run changed\n",
		},
	}
	// A refusal prints its error line, then the one-action usage, so the
	// operator sees the grammar that would have been accepted.
	const usage = "usage: le go lint run [scope <packages>] [changed] ['|' json|yaml|table]\n\n" +
		"Keywords:\n" +
		"  scope <packages> string, optional: package patterns to lint instead of the whole tree\n" +
		"  changed          switch, optional: lint only the packages the change set reaches\n\n"
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var answer any
			var code int
			stdout, stderr := captureLintOutput(t, func() {
				answer, code = Answer(test.args)
			})
			if answer != nil || code != 2 {
				t.Fatalf("Answer(%q) = (%#v, %d), want (nil, 2)", test.args, answer, code)
			}
			if stdout != "" || stderr != test.want+usage {
				t.Fatalf("Answer(%q) output = stdout %q stderr %q, want stdout empty stderr %q", test.args, stdout, stderr, test.want+usage)
			}
		})
	}
}

func TestFlavorMatrixPinsEveryCurrentBuildInOrder(t *testing.T) {
	want := []Flavor{
		{Name: "linux-amd64", GOOS: "linux", GOARCH: "amd64", Why: "the amd64 filename-selected netlink socket implementations, which the base Linux pass covers only on an amd64 host"},
		{Name: "linux-arm64", GOOS: "linux", GOARCH: "arm64", Why: "the arm64 filename-selected netlink socket implementations shipped by the appliance"},
		{Name: "linux-other-arch", GOOS: "linux", GOARCH: "riscv64", Why: "the linux && !amd64 && !arm64 netlink socket fallback"},
		{Name: "capability", GOOS: "linux", Tags: []string{"debug", "race", "live", "stress", "maprib", "fleetperf", "zetest", "gokrazy", "ze_le", "ze_fleet_ui", "ze_fleet_ui_sample", "integration", "docker", "routerlab"}, Why: "every additive capability tag that is not a mutually exclusive personality"},
		{Name: "distro", GOOS: "linux", Tags: []string{"ze_distro"}, Why: "the distro daemon build"},
		{Name: "appliance", GOOS: "linux", Tags: []string{"ze_appliance"}, Why: "the daemon packed into the appliance image"},
		{Name: "setup", GOOS: "linux", Tags: []string{"ze_setup"}, Why: "the appliance setup build driver"},
		{Name: "personalities", GOOS: "linux", Tags: []string{"ze_distro", "ze_appliance", "ze_setup"}, Why: "files that assert the behavior of combined personality tags"},
		{Name: "installer", GOOS: "linux", Tags: []string{"ze_installer", "ze_installer_fault"}, Why: "the installer initrd and its fault-injection files"},
		{Name: "installer-nofault", GOOS: "linux", Tags: []string{"ze_installer"}, Why: "the installer files selected when fault injection is off"},
		{Name: "fleet-ui", GOOS: "linux", Tags: []string{"ze_fleet_ui", "fleetperf"}, Why: "the fleet interface and fleetperf files selected when ze_fleet_ui is on and ze_fleet_ui_sample is off"},
		{Name: "tinygo", GOOS: "linux", Tags: []string{"tinygo"}, Why: "the TinyGo pprof stub"},
		{Name: "setup-standalone", GOOS: "linux", Tags: []string{"ze_setup"}, Without: []string{"ze_core"}, Why: "the standalone ze_setup && !ze_core program"},
		{Name: "without-bfd-ldp", GOOS: "linux", Without: []string{"ze_bfd", "ze_ldp"}, Why: "client-absent build-tag tests selected when ze_bfd and ze_ldp are compiled out while ze_bgp and ze_ospf stay on"},
		{Name: "without-bgp", GOOS: "linux", Without: []string{"ze_bgp"}, Why: "compound build-tag tests selected when ze_bgp is compiled out while ze_bfd stays on"},
		{Name: "compile-out", GOOS: "linux", Without: []string{"ze_a", "ze_b"}, Why: "every !ze_<feature> stub selected with ze_core and no feature gate"},
	}
	if got := flavorMatrix([]string{"ze_a", "ze_b"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("flavor matrix differs:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestPlanPinsEveryArgvEnvironmentScopeAndOrder(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, captureCalls := fixtureOps(root, tracked)
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan, err := runner.Plan()
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	wantNames := []string{
		"host", "linux-integration",
		"linux-amd64", "linux-arm64", "linux-other-arch", "capability", "distro", "appliance", "setup",
		"personalities", "installer", "installer-nofault", "fleet-ui", "tinygo", "setup-standalone", "without-bfd-ldp", "without-bgp", "compile-out",
	}
	if len(plan.Passes) != len(wantNames) {
		t.Fatalf("Plan produced %d passes, want %d", len(plan.Passes), len(wantNames))
	}
	for index := range plan.Passes {
		pass := &plan.Passes[index]
		if pass.Name != wantNames[index] || pass.Skipped {
			t.Errorf("pass %d = name %q skipped=%v, want %q runnable", index, pass.Name, pass.Skipped, wantNames[index])
		}
	}

	wantCommands := [][]string{
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "./..."},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "integration", "./..."},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "./pkg/p02"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "./pkg/p03"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "./pkg/p04"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "debug,race,live,stress,maprib,fleetperf,zetest,gokrazy,ze_le,ze_fleet_ui,ze_fleet_ui_sample,integration,docker,routerlab", "./pkg/p05"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "ze_distro", "./pkg/p06"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "ze_appliance", "./pkg/p07"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "ze_setup", "./pkg/p08"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "ze_distro,ze_appliance,ze_setup", "./pkg/p09"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "ze_installer,ze_installer_fault", "./pkg/p10"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "ze_installer", "./pkg/p11"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "ze_fleet_ui,fleetperf", "./pkg/p12"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "--build-tags", "tinygo", "./pkg/p13"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "-c", plan.TaglessConfig, "--build-tags", "ze_a,ze_b,ze_setup", "./pkg/p14"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "-c", plan.TaglessConfig, "--build-tags", "ze_core,ze_a,ze_b", "./pkg/p15"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "-c", plan.TaglessConfig, "--build-tags", "ze_core,ze_a,ze_b", "./pkg/p16"},
		{"golangci-lint", "run", "-j", "8", "--allow-parallel-runners", "-c", plan.TaglessConfig, "--build-tags", "ze_core", "./pkg/p17"},
	}
	for index := range plan.Passes {
		pass := &plan.Passes[index]
		if !reflect.DeepEqual(pass.Command, wantCommands[index]) {
			t.Errorf("%s argv differs:\n got: %q\nwant: %q", pass.Name, pass.Command, wantCommands[index])
		}
		wantOverrides := []string{
			"GOCACHE=" + filepath.Join(root, "cache", "go-cache"),
			"GOLANGCI_LINT_CACHE=" + filepath.Join(root, "cache", "golangci-lint-cache"),
			"CGO_ENABLED=0", "GOMEMLIMIT=9GiB",
		}
		if pass.GOOS != "" {
			wantOverrides = append(wantOverrides, "GOOS="+pass.GOOS)
		}
		if pass.GOARCH != "" {
			wantOverrides = append(wantOverrides, "GOARCH="+pass.GOARCH)
		}
		toolchaintest.CheckEnvironmentTail(t, pass.Name+" environment", pass.Environment, wantOverrides, root)
	}
	if len(*captureCalls) != len(wantNames)+1 {
		t.Fatalf("planning ran %d capture commands, want 18 go list plus git", len(*captureCalls))
	}
	wantListCalls := map[int][]string{
		0:  {"go", "list", "-e", "-deps", "-test", "-tags", "ze_core ze_a ze_b", listFormat, "./..."},
		1:  {"go", "list", "-e", "-deps", "-test", "-tags", "ze_core ze_a ze_b integration", listFormat, "./..."},
		17: {"go", "list", "-e", "-deps", "-test", "-tags", "ze_core", listFormat, "./..."},
	}
	for index, want := range wantListCalls {
		call := (*captureCalls)[index]
		if !reflect.DeepEqual(call.argv, want) {
			t.Errorf("go-list call %d differs:\n got: %q\nwant: %q", index, call.argv, want)
		}
		wantOverrides := []string{
			"GOCACHE=" + filepath.Join(root, "cache", "go-cache"),
			"GOLANGCI_LINT_CACHE=" + filepath.Join(root, "cache", "golangci-lint-cache"),
			"CGO_ENABLED=0", "GOMEMLIMIT=9GiB",
		}
		switch index {
		case 1, 17:
			wantOverrides = append(wantOverrides, "GOOS=linux")
		}
		toolchaintest.CheckEnvironmentTail(t, "go-list call "+strconv.Itoa(index)+" environment", call.environment, wantOverrides, root)
	}
	trackedCall := (*captureCalls)[len(*captureCalls)-1]
	if !reflect.DeepEqual(trackedCall.argv, []string{"git", "ls-files", "-z", "--", "*.go"}) {
		t.Errorf("tracked population argv = %q", trackedCall.argv)
	}
	wantTrackedOverrides := []string{
		"GOCACHE=" + filepath.Join(root, "cache", "go-cache"),
		"GOLANGCI_LINT_CACHE=" + filepath.Join(root, "cache", "golangci-lint-cache"),
		"CGO_ENABLED=0", "GOMEMLIMIT=9GiB",
	}
	toolchaintest.CheckEnvironmentTail(t, "tracked population environment", trackedCall.environment, wantTrackedOverrides, root)
	if plan.Coverage.Code != 0 {
		t.Fatalf("coverage differs: %#v", plan.Coverage)
	}
	if plan.Coverage.Population != 22 {
		t.Fatalf("coverage differs: %#v", plan.Coverage)
	}
	if plan.Coverage.Walked != 18 {
		t.Fatalf("coverage differs: %#v", plan.Coverage)
	}
	if len(plan.Coverage.Blind) != 4 {
		t.Fatalf("coverage differs: %#v", plan.Coverage)
	}
}

// TestPlanRefusesInputChangesBetweenFlavors changes the measured generation
// after a live flavor query. Both full and scoped plans must refuse before
// executing any child, rather than credit later files to an earlier build.
func TestPlanRefusesInputChangesBetweenFlavors(t *testing.T) {
	for _, scoped := range []bool{false, true} {
		for _, changeAfter := range []int{1, 3, len(basePasses()) + len(flavorMatrix(nil))} {
			name := "full"
			if scoped {
				name = "scoped"
			}
			t.Run(name+"-query-"+strconv.Itoa(changeAfter), func(t *testing.T) {
				root, tracked := lintFixture(t)
				ops, calls := fixtureOps(root, tracked)
				generation := "before"
				ops.inputChanges = generationChanges(&generation)
				capture := ops.capture
				queries := 0
				ops.capture = func(ctx context.Context, argv []string, dir string, environment []string) commandResult {
					result := capture(ctx, argv, dir, environment)
					if argv[0] == listProgram {
						queries++
						if queries == changeAfter {
							generation = "after"
						}
					}
					return result
				}
				ops.stream = func(context.Context, []string, string, []string, io.Writer) (int, error) {
					t.Fatal("input drift started a lint child")
					return 0, nil
				}
				runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
				if err != nil {
					t.Fatalf("newRunner: %v", err)
				}
				arguments := leaction.Arguments{}
				if scoped {
					arguments["scope"] = []string{"./pkg/p00"}
				}
				answer, code := runRunner(runner, arguments)
				report, ok := answer.(Report)
				if !ok {
					t.Fatalf("answer = %T, want Report", answer)
				}
				if code != cannotPlan || report.Code != cannotPlan || len(report.Passes) != 0 {
					t.Fatalf("mixed-generation result = %#v, code %d", report, code)
				}
				for _, detail := range []string{"inputs changed", "planning", "rerun"} {
					if !strings.Contains(report.Error, detail) {
						t.Errorf("refusal %q does not explain %q", report.Error, detail)
					}
				}
				if len(*calls) == 0 {
					t.Fatal("fixture never reached a flavor query")
				}
			})
		}
	}
}

// TestPlanRefusesUnmeasuredInputs proves that a failed fingerprint cannot
// become an empty matching generation, at either end of planning.
func TestPlanRefusesUnmeasuredInputs(t *testing.T) {
	for _, failAt := range []int{1, 2} {
		t.Run(strconv.Itoa(failAt), func(t *testing.T) {
			root, tracked := lintFixture(t)
			ops, _ := fixtureOps(root, tracked)
			measured := 0
			want := errors.New("fixture input read failed")
			ops.inputSnapshot = func(string) (job.InputSnapshot, error) {
				measured++
				if measured == failAt {
					return job.InputSnapshot{}, want
				}
				return job.InputSnapshot{}, nil
			}
			ops.inputChanges = func(string, job.InputSnapshot, func(string) bool) ([]job.InputChange, error) {
				measured++
				if measured == failAt {
					return nil, want
				}
				return nil, nil
			}
			runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
			if err != nil {
				t.Fatalf("newRunner: %v", err)
			}
			if _, err := runner.Plan(); !errors.Is(err, want) {
				t.Fatalf("Plan error = %v, want input read cause %v", err, want)
			}
		})
	}
}

// TestPlanInputDriftPreservesQueryErrors makes both observations fail, so the
// refusal must retain the go-list cause as well as the changed-input diagnosis.
func TestPlanInputDriftPreservesQueryErrors(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, _ := fixtureOps(root, tracked)
	generation := "before"
	ops.inputChanges = generationChanges(&generation)
	want := errors.New("fixture go-list failure")
	ops.capture = func(context.Context, []string, string, []string) commandResult {
		generation = "after"
		return commandResult{err: want}
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	_, err = runner.Plan()
	if !errors.Is(err, want) {
		t.Fatalf("Plan lost the query failure: %v", err)
	}
	if !strings.Contains(err.Error(), "inputs changed during planning after host") {
		t.Fatalf("Plan lost the input-change refusal: %v", err)
	}
}

// TestPlanRefusesCoverageInputDrift changes inputs during the final tracked
// population query, after every flavor has completed without a change.
func TestPlanRefusesCoverageInputDrift(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, _ := fixtureOps(root, tracked)
	generation := "before"
	ops.inputChanges = generationChanges(&generation)
	capture := ops.capture
	ops.capture = func(ctx context.Context, argv []string, dir string, environment []string) commandResult {
		result := capture(ctx, argv, dir, environment)
		if argv[0] == trackedProgram {
			generation = "after"
		}
		return result
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan, err := runner.Plan()
	if err == nil {
		t.Fatalf("coverage drift produced a plan: %#v", plan)
	}
	if !strings.Contains(err.Error(), "inputs changed during planning after tracked-file coverage") {
		t.Fatalf("uninformative coverage refusal: %v", err)
	}
}

// TestPlanRefusesChangedLoadedTags covers the gap between construction and
// planning: live linter configuration must still agree with the cached tags.
func TestPlanRefusesChangedLoadedTags(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, calls := fixtureOps(root, tracked)
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	writeLintFile(t, root, configName, strings.ReplaceAll(fixtureConfig, "ze_a", "ze_changed"))
	plan, err := runner.Plan()
	if err == nil {
		t.Fatalf("changed loaded tags produced a plan: %#v", plan)
	}
	if !strings.Contains(err.Error(), "configuration differs from the loaded tags") {
		t.Fatalf("uninformative loaded-tag refusal: %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("stale tags reached %d population queries", len(*calls))
	}
}

// TestPlanRefusesLiveInputChanges drives the real shared fingerprint against
// a Git fixture. A command seam edits an input after the second flavor reads
// its population; the planner must refuse instead of returning a mixed plan.
func TestPlanRefusesLiveInputChanges(t *testing.T) {
	changes := []struct {
		name   string
		change func(*testing.T, string)
	}{
		{"build-tags", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p00/file.go", "//go:build freebsd\n\npackage fixture\n")
		}},
		{"new-file", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p00/new.go", "package fixture\n")
		}},
		{"deleted-file", func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "pkg", "p00", "file.go")); err != nil {
				t.Fatalf("delete source input: %v", err)
			}
		}},
		{"renamed-file", func(t *testing.T, root string) {
			if err := os.Rename(filepath.Join(root, "pkg", "p00", "file.go"), filepath.Join(root, "pkg", "p00", "file_freebsd.go")); err != nil {
				t.Fatalf("rename source input: %v", err)
			}
		}},
		{"module", func(t *testing.T, root string) {
			writeLintFile(t, root, "go.mod", "module fixture\n\ngo 1.27.0\n")
		}},
		{"checksums", func(t *testing.T, root string) {
			writeLintFile(t, root, "go.sum", "example.com/changed v1.0.0 h1:changed\n")
		}},
		{"vendor-manifest", func(t *testing.T, root string) {
			writeLintFile(t, root, "vendor/modules.txt", "# example.com/changed v1.0.0\n")
		}},
		{"feature-manifest", func(t *testing.T, root string) {
			writeLintFile(t, root, "feature-gates.txt", "ze_changed pkg/changed\n")
		}},
		{"lint-tags", func(t *testing.T, root string) {
			writeLintFile(t, root, configName, strings.ReplaceAll(fixtureConfig, "ze_a", "ze_changed"))
		}},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			root, tracked := lintInputRepository(t)
			ops, _ := fixtureOps(root, tracked)
			realInputs(&ops)
			capture := ops.capture
			queries := 0
			ops.capture = func(ctx context.Context, argv []string, dir string, environment []string) commandResult {
				result := capture(ctx, argv, dir, environment)
				if argv[0] == listProgram {
					queries++
					if queries == 2 {
						change.change(t, root)
					}
				}
				return result
			}
			runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
			if err != nil {
				t.Fatalf("newRunner: %v", err)
			}
			plan, err := runner.Plan()
			if err == nil {
				t.Fatalf("changed %s produced a plan: %#v", change.name, plan)
			}
			if !strings.Contains(err.Error(), "inputs changed during planning after linux-integration") {
				t.Fatalf("uninformative %s refusal: %v", change.name, err)
			}
			if !reflect.DeepEqual(plan, LintPlan{}) {
				t.Fatalf("input refusal exposed a partial plan: %#v", plan)
			}
			if queries != 2 {
				t.Fatalf("input refusal ran %d queries, want exactly 2", queries)
			}
		})
	}
}

// planAfterEdit plans patterns (the whole tree when patterns is nil) over the
// real input seam and a Git fixture, running edit once the second flavor query
// has read its population. prepare runs before planning starts, so it shapes
// the starting snapshot. listing, when set, replaces every go list answer.
func planAfterEdit(t *testing.T, patterns []string, listing func(root string) []byte, prepare, edit func(*testing.T, string)) (LintPlan, error) {
	t.Helper()
	root, tracked := lintInputRepository(t)
	if prepare != nil {
		prepare(t, root)
	}
	ops, _ := fixtureOps(root, tracked)
	realInputs(&ops)
	capture := ops.capture
	queries := 0
	ops.capture = func(ctx context.Context, argv []string, dir string, environment []string) commandResult {
		result := capture(ctx, argv, dir, environment)
		if argv[0] == listProgram {
			queries++
			if listing != nil {
				result = commandResult{stdout: listing(root)}
			}
			if queries == 2 {
				edit(t, root)
			}
		}
		return result
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	if patterns == nil {
		return runner.Plan()
	}
	return runner.planScope(patterns)
}

// commitFixture commits the named paths in a lint Git fixture, the way another
// session's commit lands in the shared checkout during a plan.
func commitFixture(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, argv := range [][]string{
		append([]string{"add", "--"}, paths...),
		{"-c", "user.name=fixture", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "another session"},
	} {
		command := exec.CommandContext(t.Context(), "git", argv...)
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", argv, err, output)
		}
	}
}

// TestScopedPlanIgnoresEditsOutsideItsPopulation is AC-12 of
// spec-test-verdicts-independent-of-load: other sessions edit and commit
// files a scoped plan never reads while it plans, and the plan is produced.
// The whole-tree fingerprint refused every one of these.
func TestScopedPlanIgnoresEditsOutsideItsPopulation(t *testing.T) {
	edits := []struct {
		name    string
		prepare func(*testing.T, string)
		edit    func(*testing.T, string)
	}{
		{"unrelated-tracked-file", nil, func(t *testing.T, root string) {
			writeLintFile(t, root, "examples/plugin/go/main.go", "package main\n\nfunc main() {}\n")
		}},
		{"unrelated-new-package", nil, func(t *testing.T, root string) {
			writeLintFile(t, root, "internal/other/other.go", "package other\n")
		}},
		{"unrelated-commit", nil, func(t *testing.T, root string) {
			writeLintFile(t, root, "internal/other/other.go", "package other\n")
			commitFixture(t, root, "internal/other/other.go")
		}},
		{"commit-absorbing-a-linted-file-unchanged", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p00/file.go", "package fixture\n\n// Dirty before planning.\n")
		}, func(t *testing.T, root string) {
			commitFixture(t, root, "pkg/p00/file.go")
		}},
	}
	for _, edit := range edits {
		t.Run(edit.name, func(t *testing.T) {
			plan, err := planAfterEdit(t, []string{"./pkg/p00"}, nil, edit.prepare, edit.edit)
			if err != nil {
				t.Fatalf("an edit outside the scoped population refused the plan: %v", err)
			}
			if len(plan.Passes) == 0 || plan.Passes[0].Skipped {
				t.Fatalf("scoped plan lost its first pass: %#v", plan.Passes)
			}
		})
	}
}

// TestScopedPlanRefusesEditsToItsOwnInputs keeps the guard for the paths a
// scoped run does read: a linted file, a file added to a linted package, a
// file a flavor query listed, a file a later flavor lists, the module and lint
// configuration, and a linted file changed and committed.
func TestScopedPlanRefusesEditsToItsOwnInputs(t *testing.T) {
	edits := []struct {
		name  string
		path  string
		after string
		edit  func(*testing.T, string)
	}{
		{"linted-file", "pkg/p00/file.go", "linux-integration", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p00/file.go", "//go:build freebsd\n\npackage fixture\n")
		}},
		{"new-file-in-linted-package", "pkg/p00/new.go", "linux-integration", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p00/new.go", "package fixture\n")
		}},
		{"file-a-flavor-listed", "pkg/p01/file.go", "linux-integration", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p01/file.go", "package changed\n")
		}},
		{"file-a-later-flavor-lists", "pkg/p05/file.go", "", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p05/file.go", "package changed\n")
		}},
		{"module", "go.mod", "linux-integration", func(t *testing.T, root string) {
			writeLintFile(t, root, "go.mod", "module fixture\n\ngo 1.27.0\n")
		}},
		{"ruleguard", ".golangci/ruleguard/modern.go", "linux-integration", func(t *testing.T, root string) {
			writeLintFile(t, root, ".golangci/ruleguard/modern.go", "//go:build ruleguard\n\npackage changed\n")
		}},
		{"linted-file-committed", "pkg/p00/file.go", "linux-integration", func(t *testing.T, root string) {
			writeLintFile(t, root, "pkg/p00/file.go", "package fixture\n\n// Changed and committed.\n")
			commitFixture(t, root, "pkg/p00/file.go")
		}},
	}
	for _, edit := range edits {
		t.Run(edit.name, func(t *testing.T) {
			plan, err := planAfterEdit(t, []string{"./pkg/p00"}, nil, nil, edit.edit)
			if err == nil {
				t.Fatalf("an edit to %s produced a plan: %#v", edit.path, plan)
			}
			want := "inputs changed during planning after " + edit.after
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("refusal %q does not say %q", err, want)
			}
			if !strings.Contains(err.Error(), edit.path) {
				t.Fatalf("refusal %q does not name the changed input %s", err, edit.path)
			}
			if !reflect.DeepEqual(plan, LintPlan{}) {
				t.Fatalf("input refusal exposed a partial plan: %#v", plan)
			}
		})
	}
}

// TestFullPlanRefusesAnyNonExcludedEdit proves ./... still reaches every path
// the lint label reads: a new file no query listed refuses the plan.
func TestFullPlanRefusesAnyNonExcludedEdit(t *testing.T) {
	plan, err := planAfterEdit(t, nil, nil, nil, func(t *testing.T, root string) {
		writeLintFile(t, root, "internal/other/other.go", "package other\n")
	})
	if err == nil {
		t.Fatalf("a full plan accepted an edit outside every query: %#v", plan)
	}
	if !strings.Contains(err.Error(), "internal/other/other.go") {
		t.Fatalf("refusal %q does not name the new file", err)
	}
}

// TestTreePlanJudgesSourcesUnderItsTree plans ./pkg/...: a package created under
// the tree refuses, because go list would now select it, while a page created
// there does not.
func TestTreePlanJudgesSourcesUnderItsTree(t *testing.T) {
	plan, err := planAfterEdit(t, []string{"./pkg/..."}, nil, nil, func(t *testing.T, root string) {
		writeLintFile(t, root, "pkg/zz/new.go", "package zz\n")
	})
	if err == nil || !strings.Contains(err.Error(), "pkg/zz/new.go") {
		t.Fatalf("a new package under the tree = plan %#v, error %v; want a refusal naming it", plan, err)
	}
	if _, err := planAfterEdit(t, []string{"./pkg/..."}, nil, nil, func(t *testing.T, root string) {
		writeLintFile(t, root, "pkg/zz/README.md", "A page is not package source.\n")
	}); err != nil {
		t.Fatalf("a page under the tree refused the plan: %v", err)
	}
}

// TestNewLintPopulationClassifiesPatterns pins what each pattern shape reaches
// before any query runs.
func TestNewLintPopulationClassifiesPatterns(t *testing.T) {
	tests := []struct {
		pattern    string
		everything bool
		trees      []string
		linted     []string
	}{
		{".", false, nil, []string{"."}},
		{"./x", false, nil, []string{"x"}},
		{"./x/", false, nil, []string{"x"}},
		{"./x/...", false, []string{"x/"}, nil},
		{"./...", true, nil, nil},
		{"./internal/le/go...", true, nil, nil},
		{"github.com/ze-software/ze/internal/...", true, nil, nil},
		{"github.com/ze-software/ze/internal/x", false, nil, nil},
	}
	for _, test := range tests {
		t.Run(test.pattern, func(t *testing.T) {
			population := newLintPopulation([]string{test.pattern})
			if population.everything != test.everything {
				t.Fatalf("everything = %v, want %v", population.everything, test.everything)
			}
			if !slices.Equal(population.trees, test.trees) {
				t.Fatalf("trees = %q, want %q", population.trees, test.trees)
			}
			linted := make([]string, 0, len(population.queried.linted))
			for dir := range population.queried.linted {
				linted = append(linted, dir)
			}
			slices.Sort(linted)
			if !slices.Equal(linted, test.linted) {
				t.Fatalf("linted = %q, want %q", linted, test.linted)
			}
		})
	}
}

// dependencyListing answers a go list that lints pkg/p00 and compiles one
// dependency, dep, whose embed pattern selects schema/*.yang.
func dependencyListing(root string) []byte {
	return []byte(fmt.Sprintf(`{"Dir":%q,"Name":"fixture","ImportPath":"lintfixture/pkg/p00","GoFiles":["file.go"]}`+"\n"+
		`{"Dir":%q,"Name":"dep","ImportPath":"lintfixture/dep","DepOnly":true,"GoFiles":["dep.go"],"EmbedFiles":["schema/a.yang"],"EmbedPatterns":["schema/*.yang"]}`+"\n",
		filepath.Join(root, "pkg", "p00"), filepath.Join(root, "dep")))
}

// TestScopedPlanJudgesDependencyDirectoriesBySource lints pkg/p00 with one
// dependency. A dependency's source file, a new source file beside it and its
// embedded tree are the run's inputs; the dependency's _test.go (go list
// -deps -test never compiles it), an editor's temporary copy and a page are not.
func TestScopedPlanJudgesDependencyDirectoriesBySource(t *testing.T) {
	prepare := func(t *testing.T, root string) {
		writeLintFile(t, root, "dep/dep.go", "package dep\n")
		writeLintFile(t, root, "dep/dep_test.go", "package dep\n")
		writeLintFile(t, root, "dep/schema/a.yang", "module a {}\n")
	}
	edits := []struct {
		path    string
		refused bool
	}{
		{"dep/dep.go", true},
		{"dep/extra.go", true},
		{"dep/schema/a.yang", true},
		{"dep/schema/b.yang", true},
		{"dep/dep_test.go", false},
		{"dep/dep.go.tmp.2080310.6be011754479", false},
		{"dep/README.md", false},
	}
	for _, edit := range edits {
		t.Run(edit.path, func(t *testing.T) {
			plan, err := planAfterEdit(t, []string{"./pkg/p00"}, dependencyListing, prepare, func(t *testing.T, root string) {
				writeLintFile(t, root, edit.path, "changed during planning\n")
			})
			if !edit.refused {
				if err != nil {
					t.Fatalf("an edit to %s refused the plan: %v", edit.path, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), edit.path) {
				t.Fatalf("an edit to %s = plan %#v, error %v; want a refusal naming it", edit.path, plan, err)
			}
		})
	}
}

// TestPlanStableInputsRetainExactMatrix compares the real fingerprint route
// with the pinned planner fixture, including a concurrent documentation edit
// that the shared lint input declaration excludes.
func TestPlanStableInputsRetainExactMatrix(t *testing.T) {
	root, tracked := lintInputRepository(t)
	initialInputs, err := realRunnerOps().inputSnapshot(root)
	if err != nil {
		t.Fatalf("measure initial lint inputs: %v", err)
	}
	ops, _ := fixtureOps(root, tracked)
	ops.inputSnapshot = func(string) (job.InputSnapshot, error) { return initialInputs, nil }
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	want, err := runner.Plan()
	if err != nil {
		t.Fatalf("reference Plan: %v", err)
	}
	ops, _ = fixtureOps(root, tracked)
	realInputs(&ops)
	capture := ops.capture
	queries := 0
	ops.capture = func(ctx context.Context, argv []string, dir string, environment []string) commandResult {
		result := capture(ctx, argv, dir, environment)
		if argv[0] == listProgram {
			queries++
			if queries == 2 {
				writeLintFile(t, root, "docs/concurrent.md", "Documentation is not a lint input.\n")
			}
		}
		return result
	}
	runner, err = newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner with real fingerprint: %v", err)
	}
	got, err := runner.Plan()
	if err != nil {
		t.Fatalf("stable Plan: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fingerprint guard changed the native plan:\n got: %#v\nwant: %#v", got, want)
	}
}

func lintInputRepository(t *testing.T) (string, []string) {
	t.Helper()
	root, tracked := lintFixture(t)
	writeLintFile(t, root, ".gitignore", "tmp/\n")
	writeLintFile(t, root, "go.mod", "module fixture\n\ngo 1.26.0\n")
	writeLintFile(t, root, "go.sum", "")
	writeLintFile(t, root, "vendor/modules.txt", "")
	writeLintFile(t, root, "feature-gates.txt", "ze_a pkg/a\n")
	for _, argv := range [][]string{
		{"init", "--quiet"},
		{"add", "."},
		{"-c", "user.name=fixture", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "lint input fixture"},
	} {
		command := exec.CommandContext(t.Context(), "git", argv...)
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", argv, err, output)
		}
	}
	return root, tracked
}

func TestScopedRunParsesPackagesAndNeverBroadensToTheTree(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, captureCalls := fixtureOps(root, tracked)
	var streamed [][]string
	ops.stream = func(_ context.Context, argv []string, _ string, _ []string, _ io.Writer) (int, error) {
		streamed = append(streamed, slices.Clone(argv))
		return 0, nil
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}

	var answer any
	var code int
	stdout, stderr := captureLintOutput(t, func() {
		answer, code = runRunner(runner, leaction.Arguments{
			"scope": {" \t./pkg/alpha\n./pkg/beta  "},
		})
	})
	if code != 0 {
		t.Fatalf("scoped run code = %d, report = %#v, stderr = %q", code, answer, stderr)
	}
	report, ok := answer.(Report)
	if !ok {
		t.Fatalf("scoped run answer type = %T, want Report", answer)
	}
	if !reflect.DeepEqual(report.Coverage, population.Coverage{}) {
		t.Fatalf("scoped run reported full-tree coverage: %#v", report.Coverage)
	}
	if strings.Contains(stdout, "every tracked Go file is linted") || strings.Contains(stderr, "tracked Go file") {
		t.Fatalf("scoped run emitted a full-tree coverage verdict: stdout=%q stderr=%q", stdout, stderr)
	}

	patterns := []string{"./pkg/alpha", "./pkg/beta"}
	if len(*captureCalls) != len(basePasses())+len(flavorMatrix(nil)) {
		t.Fatalf("scoped planning ran %d capture commands, want only the 18 go-list calls", len(*captureCalls))
	}
	for index, call := range *captureCalls {
		if call.argv[0] != listProgram || !reflect.DeepEqual(call.argv[len(call.argv)-len(patterns):], patterns) {
			t.Errorf("scoped go-list call %d = %q, want exact package suffix %q", index, call.argv, patterns)
		}
	}
	if len(streamed) != len(basePasses())+len(flavorMatrix(nil)) {
		t.Fatalf("scoped run started %d children, want the complete 18-pass matrix", len(streamed))
	}
	for index, command := range streamed[:len(basePasses())] {
		if !reflect.DeepEqual(command[len(command)-len(patterns):], patterns) {
			t.Errorf("base lint command %d = %q, want exact scoped suffix %q", index, command, patterns)
		}
		if slices.Contains(command, packageRoot) {
			t.Errorf("base lint command %d broadened the scope to %q: %q", index, packageRoot, command)
		}
	}
	for _, pass := range report.Passes {
		if pass.Skipped {
			continue
		}
		if len(pass.Command) < 5 || !reflect.DeepEqual(pass.Command[:5], []string{lintProgram, "run", "-j", "8", allowParallel}) {
			t.Errorf("%s lost the native concurrency argv: %q", pass.Name, pass.Command)
		}
		if !slices.Contains(pass.Environment, "GOMEMLIMIT=9GiB") ||
			slices.Contains(pass.Environment, "GOTOOLCHAIN=go1.26.6") ||
			!slices.Contains(pass.Environment, "CGO_ENABLED=0") {
			t.Errorf("%s lost the scoped lint environment: %q", pass.Name, pass.Environment)
		}
	}
}

func TestExplicitFullTreeScopeKeepsTheCoverageProof(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, captureCalls := fixtureOps(root, tracked)
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan, err := runner.planScope([]string{packageRoot})
	if err != nil {
		t.Fatalf("PlanScope: %v", err)
	}
	if !plan.reportCoverage || plan.Coverage.Population != len(tracked) {
		t.Fatalf("explicit ./... scope lost full-tree coverage: %#v", plan.Coverage)
	}
	last := (*captureCalls)[len(*captureCalls)-1]
	if !reflect.DeepEqual(last.argv, []string{"git", "ls-files", "-z", "--", "*.go"}) {
		t.Fatalf("explicit ./... scope ended with %q, want the tracked-file population query", last.argv)
	}
}

// TestPopulationSkipsTestdataFixtures proves that a tracked Go file under a
// testdata directory never enters the coverage population. The method builds
// the fixture tree, adds one such file, and reads the population count, because
// go list cannot reach a testdata directory and no flavor could ever select it.
// A fixture that is deliberately unparseable is included, because that is the
// shape the old population counted and no pass could have loaded.
func TestPopulationSkipsTestdataFixtures(t *testing.T) {
	root, tracked := lintFixture(t)
	buried := []string{
		"internal/le/mig/testdata/schema/success/model.go",
		"internal/le/mig/testdata/schema/malformed-go/broken.go",
	}
	writeLintFile(t, root, buried[0], "package model\n")
	writeLintFile(t, root, buried[1], "package broken\n\nfunc broken( {\n")
	ops, _ := fixtureOps(root, append(append([]string{}, tracked...), buried...))
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	population, err := runner.population()
	if err != nil {
		t.Fatalf("population: %v", err)
	}
	for _, path := range buried {
		if population[path] {
			t.Errorf("testdata fixture %s entered the coverage population", path)
		}
	}
	if len(population) != len(tracked) {
		t.Fatalf("population = %d, want %d: only the testdata files should be skipped",
			len(population), len(tracked))
	}
}

func TestEmptyScopeRunsNoCommandsAndPrintsNothing(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, captureCalls := fixtureOps(root, tracked)
	ops.inputSnapshot = func(string) (job.InputSnapshot, error) {
		t.Fatal("empty scope measured inputs despite selecting no packages")
		return job.InputSnapshot{}, nil
	}
	streamed := 0
	ops.stream = func(context.Context, []string, string, []string, io.Writer) (int, error) {
		streamed++
		return 0, nil
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}

	var answer any
	var code int
	stdout, stderr := captureLintOutput(t, func() {
		answer, code = runRunner(runner, leaction.Arguments{"scope": {""}})
	})
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("empty scope = report %#v code %d stdout %q stderr %q, want a silent success", answer, code, stdout, stderr)
	}
	report, ok := answer.(Report)
	if !ok || len(report.Passes) != len(basePasses())+len(flavorMatrix(nil)) {
		t.Fatalf("empty scope report = %#v, want every matrix row recorded", answer)
	}
	for _, pass := range report.Passes {
		if !pass.Skipped {
			t.Errorf("empty scope left %s runnable: %#v", pass.Name, pass)
		}
	}
	if len(*captureCalls) != 0 || streamed != 0 {
		t.Fatalf("empty scope ran %d planning and %d lint commands", len(*captureCalls), streamed)
	}
}

func TestMalformedScopeStopsBeforeAnyLintCommand(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, _ := fixtureOps(root, tracked)
	var planned [][]string
	ops.capture = func(_ context.Context, argv []string, _ string, _ []string) commandResult {
		planned = append(planned, slices.Clone(argv))
		return commandResult{stderr: []byte("malformed package pattern\n"), code: 1}
	}
	streamed := 0
	ops.stream = func(context.Context, []string, string, []string, io.Writer) (int, error) {
		streamed++
		return 0, nil
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}

	var report Report
	var code int
	stdout, stderr := captureLintOutput(t, func() {
		report, code = runner.runScope([]string{"./bad["})
	})
	wantArgv := []string{
		"go", "list", "-e", "-deps", "-test", "-tags", "ze_core ze_a ze_b", listFormat, "./bad[",
	}
	if len(planned) != 1 || !reflect.DeepEqual(planned[0], wantArgv) {
		t.Fatalf("malformed scope planning argv = %q, want exactly %q", planned, wantArgv)
	}
	if code != cannotPlan || report.Code != cannotPlan ||
		report.Error != "go list for lint flavor host returned code 1 with malformed package pattern" {
		t.Fatalf("malformed scope report = %#v code %d", report, code)
	}
	wantStderr := "lint: go list for lint flavor host returned code 1 with malformed package pattern\n"
	if stdout != "" || stderr != wantStderr || streamed != 0 {
		t.Fatalf("malformed scope output = stdout %q stderr %q streamed %d, want stdout empty stderr %q and no lint", stdout, stderr, streamed, wantStderr)
	}
}

func TestExecuteRunsAllChildrenAndReturnsTheFirstFailureCode(t *testing.T) {
	root, _ := lintFixture(t)
	var ran []string
	ops := runnerOps{
		lookPath: func(name string) (string, error) { return name, nil },
		capture:  func(context.Context, []string, string, []string) commandResult { return commandResult{} },
		stream: func(_ context.Context, argv []string, _ string, _ []string, _ io.Writer) (int, error) {
			ran = append(ran, argv[len(argv)-1])
			switch argv[len(argv)-1] {
			case "second":
				return 7, nil
			case "fourth":
				return 3, nil
			default:
				return 0, nil
			}
		},
		release:       pinnedLinter,
		inputSnapshot: unchangedSnapshot,
		inputChanges:  unchangedInputs,
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan := LintPlan{
		Passes: []PassPlan{
			{Name: "host", Command: []string{lintProgram, "run", "first"}, Packages: []string{"first"}},
			{Name: "linux-integration", Command: []string{lintProgram, "run", "second"}, Packages: []string{"second"}},
			{Name: "empty-on-host", Skipped: true},
			{Name: "darwin", Command: []string{lintProgram, "run", "fourth"}, Packages: []string{"fourth"}},
		},
		Coverage: population.Coverage{Population: 3, Walked: 3},
	}
	report, code := runner.execute(plan)
	if code != 7 || report.Code != 7 {
		t.Fatalf("execute code=%d report.code=%d, want first failure 7", code, report.Code)
	}
	if want := []string{"first", "second", "fourth"}; !reflect.DeepEqual(ran, want) {
		t.Fatalf("children ran in order %q, want %q", ran, want)
	}
	if len(report.Passes) != 4 || !report.Passes[2].Skipped || report.Passes[1].Code != 7 || report.Passes[3].Code != 3 {
		t.Fatalf("structured child results differ: %#v", report.Passes)
	}
}

func TestRunnerRefusesMissingToolAndEmptyPopulationOutput(t *testing.T) {
	root, tracked := lintFixture(t)
	chain := fixtureChain(root)
	ops, _ := fixtureOps(root, tracked)
	ops.lookPath = func(name string) (string, error) {
		if name == lintProgram {
			return "", errors.New("not found")
		}
		return name, nil
	}
	if _, err := newRunner(t.Context(), root, chain, ops); err == nil || !strings.Contains(err.Error(), lintProgram) {
		t.Fatalf("missing linter error = %v", err)
	}

	ops, _ = fixtureOps(root, tracked)
	ops.capture = func(_ context.Context, argv []string, _ string, _ []string) commandResult {
		if argv[0] == listProgram {
			return commandResult{}
		}
		return commandResult{stdout: []byte(strings.Join(tracked, "\x00") + "\x00")}
	}
	runner, err := newRunner(t.Context(), root, chain, ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	if _, err := runner.Plan(); err == nil || !strings.Contains(err.Error(), "no output") {
		t.Fatalf("empty go-list output error = %v", err)
	}

	ops, _ = fixtureOps(root, nil)
	runner, err = newRunner(t.Context(), root, chain, ops)
	if err != nil {
		t.Fatalf("newRunner for empty tracked population: %v", err)
	}
	if _, err := runner.Plan(); err == nil || !strings.Contains(err.Error(), "tracked Go population is empty") {
		t.Fatalf("empty tracked population error = %v", err)
	}
}

func TestTaglessConfigurationKeepsCurrentLintersAndDropsOnlyBuildTags(t *testing.T) {
	derived, err := deriveTaglessConfig([]byte(fixtureConfig), "/checkout")
	if err != nil {
		t.Fatalf("deriveTaglessConfig: %v", err)
	}
	text := string(derived)
	if strings.Contains(text, "build-tags:") || strings.Contains(text, "- ze_core") {
		t.Fatalf("tagless config retained build tags:\n%s", text)
	}
	for _, preserved := range []string{"version: \"2\"", "timeout: 10m", "relative-path-mode: gitroot", "linters:", "- errcheck"} {
		if !strings.Contains(text, preserved) {
			t.Errorf("tagless config dropped %q:\n%s", preserved, text)
		}
	}
}

// TestTaglessConfigurationStatesItsRulesPathAbsolutely proves the derived copy
// still names the file the checkout configuration named. The copy is written
// under taglessDir, where golangci-lint would expand ${config-path} to that
// directory instead, load no ruleguard rules, fail to initialize gocritic, and
// take the whole metalinter pass down with it.
func TestTaglessConfigurationStatesItsRulesPathAbsolutely(t *testing.T) {
	derived, err := deriveTaglessConfig([]byte(fixtureConfig), "/checkout")
	if err != nil {
		t.Fatalf("deriveTaglessConfig: %v", err)
	}
	text := string(derived)
	if strings.Contains(text, configPathPlaceholder) {
		t.Fatalf("tagless config left %s unexpanded:\n%s", configPathPlaceholder, text)
	}
	if !strings.Contains(text, "rules: '/checkout/.golangci/ruleguard/modern.go'") {
		t.Fatalf("tagless config does not name the checkout rules file:\n%s", text)
	}
}

func TestProducerHeadingsAndCoverageOutputArePinned(t *testing.T) {
	var outputErr error
	stdout, stderr := captureLintOutput(t, func() {
		host := PassPlan{Name: "host"}
		outputErr = errors.Join(outputErr, announcePass(&host))
		integration := PassPlan{Name: "linux-integration"}
		outputErr = errors.Join(outputErr, announcePass(&integration))
		installer := PassPlan{
			Name: "installer", GOOS: "linux", TagsAdded: []string{"ze_installer"},
			Packages: []string{"./cmd/ze-installer", "./internal/install/disk"},
		}
		outputErr = errors.Join(outputErr, announcePass(&installer))
		outputErr = errors.Join(outputErr, renderCoverage(population.Coverage{Population: 42, Walked: 42}))
	})
	if outputErr != nil {
		t.Fatalf("write producer output: %v", outputErr)
	}
	wantStdout := "" +
		"Running ze linter...\n" +
		"Running ze linter (GOOS=linux, integration tag)...\n" +
		"Running ze linter (installer: GOOS=linux, tags add ze_installer drop none, 2 packages)...\n" +
		"lint_flavors: every tracked Go file is linted, except the 0 stated above.\n"
	if stdout != wantStdout || stderr != "" {
		t.Fatalf("producer output differs:\nstdout got: %q\nstdout want: %q\nstderr: %q", stdout, wantStdout, stderr)
	}
}

func TestExecuteRemovesDerivedTaglessConfiguration(t *testing.T) {
	root, _ := lintFixture(t)
	path := filepath.Join(root, taglessDir, "notags-test.yml")
	seen := false
	ops := runnerOps{
		lookPath: func(name string) (string, error) { return name, nil },
		capture:  func(context.Context, []string, string, []string) commandResult { return commandResult{} },
		stream: func(_ context.Context, _ []string, _ string, _ []string, _ io.Writer) (int, error) {
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read derived config during lint: %v", err)
			}
			seen = !strings.Contains(string(content), "build-tags:")
			return 0, nil
		},
		release:       pinnedLinter,
		inputSnapshot: unchangedSnapshot,
		inputChanges:  unchangedInputs,
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan := LintPlan{
		Passes: []PassPlan{{
			Name: "compile-out", Packages: []string{"./pkg/p00"},
			Command: []string{lintProgram, "run", "-c", path, "./pkg/p00"},
		}},
		Coverage:       population.Coverage{Population: 1, Walked: 1},
		TaglessConfig:  path,
		NeedsTagless:   true,
		configContents: []byte(fixtureConfig),
	}
	report, code := runner.execute(plan)
	if code != 0 || report.Code != 0 || !seen {
		t.Fatalf("tagless execution report=%#v code=%d seen=%v", report, code, seen)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("derived config remains after lint: %v", err)
	}
}

func captureLintOutput(t *testing.T, action func()) (string, string) {
	t.Helper()
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		t.Fatalf("open stdout pipe: %v", err)
	}
	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		t.Fatalf("open stderr pipe: %v", err)
	}
	oldStdout, oldStderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdoutWriter, stderrWriter
	action()
	os.Stdout, os.Stderr = oldStdout, oldStderr
	if err := stdoutWriter.Close(); err != nil {
		t.Fatalf("close stdout writer: %v", err)
	}
	if err := stderrWriter.Close(); err != nil {
		t.Fatalf("close stderr writer: %v", err)
	}
	stdout, err := io.ReadAll(stdoutReader)
	if err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	stderr, err := io.ReadAll(stderrReader)
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	if err := stdoutReader.Close(); err != nil {
		t.Fatalf("close stdout reader: %v", err)
	}
	if err := stderrReader.Close(); err != nil {
		t.Fatalf("close stderr reader: %v", err)
	}
	return string(stdout), string(stderr)
}

func TestRepositoryConfigurationDefinesCompileOutDrops(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout: %v", err)
	}
	config, err := os.ReadFile(filepath.Join(root, configName))
	if err != nil {
		t.Fatalf("read repository lint config: %v", err)
	}
	tags, err := parseConfigTags(config)
	if err != nil {
		t.Fatalf("parse repository lint config: %v", err)
	}
	features := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag != "ze_core" {
			features = append(features, tag)
		}
	}
	matrix := flavorMatrix(features)
	compileOut := matrix[len(matrix)-1]
	if compileOut.Name != "compile-out" || !reflect.DeepEqual(compileOut.Without, features) {
		t.Fatalf("compile-out drops %q, want current config features %q", compileOut.Without, features)
	}
}

// A run that holds a job slot owes the registry a log. The breaker reads its
// growth as liveness, and a session that attaches replays it instead of linting
// the tree a second time, so the child output has to reach it byte for byte.
func TestExecuteCopiesChildOutputToTheSlotLog(t *testing.T) {
	root, _ := lintFixture(t)
	const finding = "internal/le/go/lint/verifylint.go:12:3: something (errcheck)\n"
	ops := runnerOps{
		lookPath: func(name string) (string, error) { return name, nil },
		capture:  func(context.Context, []string, string, []string) commandResult { return commandResult{} },
		stream: func(_ context.Context, _ []string, _ string, _ []string, watch io.Writer) (int, error) {
			if _, err := io.WriteString(watch, finding); err != nil {
				return 2, err
			}
			return 1, nil
		},
		release:       pinnedLinter,
		inputSnapshot: unchangedSnapshot,
		inputChanges:  unchangedInputs,
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	var slotLog strings.Builder
	runner.Progress(&slotLog)
	plan := LintPlan{
		Passes:   []PassPlan{{Name: "host", Command: []string{lintProgram, "run", "first"}, Packages: []string{"first"}}},
		Coverage: population.Coverage{Population: 1, Walked: 1},
	}
	report, code := runner.execute(plan)
	if code != 1 {
		t.Fatalf("execute code = %d, want the child's 1", code)
	}
	if slotLog.String() != finding {
		t.Fatalf("slot log = %q, want the child output %q", slotLog.String(), finding)
	}
	want := []string{"internal/le/go/lint/verifylint.go"}
	if !reflect.DeepEqual(report.FailingPaths, want) {
		t.Fatalf("failing paths = %q, want %q: the log must not cost the collector its copy", report.FailingPaths, want)
	}
}

// A scoped lint and a full lint do different work. The registry shares a verdict
// between two jobs whose work keys match, so the two must not fingerprint alike:
// a scoped run borrowing a full run's green would report packages nobody linted.
func TestJobArgvSeparatesAFullRunFromAScopedRun(t *testing.T) {
	full := jobArgv(leaction.Arguments{})
	scoped := jobArgv(leaction.Arguments{"scope": {"./internal/le ./cmd/ze"}})
	if reflect.DeepEqual(full, scoped) {
		t.Fatalf("full and scoped runs share one work identity %q", full)
	}
	if want := []string{"le", "go", "lint", "run"}; !reflect.DeepEqual(full, want) {
		t.Fatalf("full run identity = %q, want %q", full, want)
	}
	if want := []string{"le", "go", "lint", "run", "./internal/le", "./cmd/ze"}; !reflect.DeepEqual(scoped, want) {
		t.Fatalf("scoped run identity = %q, want %q", scoped, want)
	}
}

// TestAPassThatDidNotCompleteIsNamedApartFromFindings proves a lint child that
// stopped before linting (golangci-lint's failure code, as when `go` is missing
// from PATH, or a child that never started) is reported as incomplete, never
// folded into the findings line, while a pass with real findings is still named
// as findings. Method: stream answers per pass, then read the report and stderr.
func TestAPassThatDidNotCompleteIsNamedApartFromFindings(t *testing.T) {
	root, _ := lintFixture(t)
	ops := runnerOps{
		lookPath: func(name string) (string, error) { return name, nil },
		capture:  func(context.Context, []string, string, []string) commandResult { return commandResult{} },
		stream: func(_ context.Context, argv []string, _ string, _ []string, _ io.Writer) (int, error) {
			switch argv[len(argv)-1] {
			case "findings":
				return lintFindings, nil
			case "stopped":
				return 3, nil
			case "absent":
				return 127, errors.New(`exec: "golangci-lint": executable file not found in $PATH`)
			default:
				return 0, nil
			}
		},
		release:       pinnedLinter,
		inputSnapshot: unchangedSnapshot,
		inputChanges:  unchangedInputs,
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan := LintPlan{Passes: []PassPlan{
		{Name: "host", Command: []string{lintProgram, "run", "clean"}, Packages: []string{"clean"}},
		{Name: "darwin", Command: []string{lintProgram, "run", "findings"}, Packages: []string{"findings"}},
		{Name: "freebsd", Command: []string{lintProgram, "run", "stopped"}, Packages: []string{"stopped"}},
		{Name: "openbsd", Command: []string{lintProgram, "run", "absent"}, Packages: []string{"absent"}},
	}}

	var report Report
	var code int
	_, stderr := captureLintOutput(t, func() { report, code = runner.execute(plan) })
	if code != lintFindings || report.Code != lintFindings {
		t.Fatalf("code=%d report.code=%d, want the first failure %d", code, report.Code, lintFindings)
	}
	if report.Passes[1].Error != "" {
		t.Errorf("a pass with findings is marked incomplete: %q", report.Passes[1].Error)
	}
	if !strings.Contains(report.Passes[2].Error, "exited 3") {
		t.Errorf("stopped pass error = %q, want the exit code named", report.Passes[2].Error)
	}
	if !strings.Contains(report.Passes[3].Error, "could not start") {
		t.Errorf("absent pass error = %q, want could not start", report.Passes[3].Error)
	}
	if !strings.Contains(stderr, "lint_flavors: findings in: darwin\n") {
		t.Errorf("stderr does not name the findings pass alone:\n%s", stderr)
	}
	if !strings.Contains(stderr, "did not complete and linted nothing: freebsd, openbsd.") {
		t.Errorf("stderr does not name the incomplete passes apart:\n%s", stderr)
	}
}

// TestScopedPlanNormalizesBareCheckoutPaths proves that a checkout-relative
// package directory supplied without a leading "./" (e.g. "pkg/p00" or
// "pkg/p00/...") is normalized to "./pkg/p00" before go list runs, while
// already-prefixed paths and module import paths are preserved verbatim.
func TestScopedPlanNormalizesBareCheckoutPaths(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, captureCalls := fixtureOps(root, tracked)
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err != nil {
		t.Fatalf("newRunner: %v", err)
	}
	plan, err := runner.planScope([]string{"pkg/p00", "pkg/p01/...", "./pkg/p02", "github.com/ze-software/ze/pkg/p03"})
	if err != nil {
		t.Fatalf("planScope: %v", err)
	}
	want := []string{"./pkg/p00", "./pkg/p01/...", "./pkg/p02", "github.com/ze-software/ze/pkg/p03"}
	if len(*captureCalls) == 0 {
		t.Fatal("planScope made no go-list calls")
	}
	for index, call := range *captureCalls {
		got := call.argv[len(call.argv)-len(want):]
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("go-list call %d patterns = %q, want %q", index, got, want)
		}
	}
	if !reflect.DeepEqual(plan.Passes[0].Packages, want) {
		t.Fatalf("host pass packages = %q, want %q", plan.Passes[0].Packages, want)
	}
}

// TestGoListResolvesSymlinkedCheckoutParent verifies that goList matches
// checkout packages and sources when the checkout root is reached through a
// symlinked parent directory (such as macOS /var/folders -> /private/var/folders)
// and go list reports pkg.Dir under the resolved path.
//
// VALIDATES: goList falls back to filepath.EvalSymlinks(root) when pkg.Dir is
// reported under the symlink-resolved parent of r.root, recording checkout
// packages and relative source paths while still ignoring sibling directories
// whose name shares the resolved root prefix.
// PREVENTS: goList returning "no files inside the checkout" under a symlinked
// TMPDIR or checkout parent while preserving lexical matching for in-checkout
// file symlinks.
func TestGoListResolvesSymlinkedCheckoutParent(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "real")
	linkRoot := filepath.Join(base, "link")
	writeLintFile(t, realRoot, "go.mod", "module symlinkparent\n\ngo 1.26.0\n")
	writeLintFile(t, realRoot, "pkg/sample/sample.go", "package sample\n\n// Value is exported for go list.\nconst Value = 1\n")
	for _, argv := range [][]string{
		{"init", "--quiet"},
		{"add", "."},
		{"-c", "user.name=fixture", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "symlink parent fixture"},
	} {
		command := exec.CommandContext(t.Context(), "git", argv...)
		command.Dir = realRoot
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", argv, err, output)
		}
	}
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatalf("symlink checkout root: %v", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(realRoot)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", realRoot, err)
	}
	pkgDir := filepath.Join(resolvedRoot, "pkg", "sample")
	outsideDir := filepath.Join(filepath.Dir(resolvedRoot), filepath.Base(resolvedRoot)+"-other")
	listJSON := fmt.Appendf(
		nil,
		`{"Dir":%q,"Name":"sample","ImportPath":"symlinkparent/pkg/sample","GoFiles":["sample.go"]}`+"\n"+
			`{"Dir":%q,"Name":"other","ImportPath":"other/outside","DepOnly":true,"GoFiles":["outside.go"]}`+"\n",
		pkgDir, outsideDir,
	)
	ops := runnerOps{
		capture: func(_ context.Context, _ []string, _ string, _ []string) commandResult {
			return commandResult{stdout: listJSON}
		},
	}
	runner := &Runner{
		ctx:       t.Context(),
		root:      linkRoot,
		toolchain: fixtureChain(linkRoot),
		ops:       ops,
	}
	packages, files, read, err := runner.goList(Flavor{Name: "host"}, []string{"./..."})
	if err != nil {
		t.Fatalf("goList under symlinked parent root: %v", err)
	}
	if !files["pkg/sample/sample.go"] {
		t.Fatalf("goList files = %v, want pkg/sample/sample.go", files)
	}
	if !packages["pkg/sample"]["pkg/sample/sample.go"] {
		t.Fatalf("goList packages = %v, want pkg/sample -> pkg/sample/sample.go", packages)
	}
	if !read.linted["pkg/sample"] {
		t.Fatalf("goList read.linted = %v, want pkg/sample", read.linted)
	}
	if len(read.deps) != 0 {
		t.Fatalf("goList read.deps = %v, want empty for sibling outside directory", read.deps)
	}
	if len(read.files) != 1 {
		t.Fatalf("goList read.files = %v, want 1 file", read.files)
	}
	if !read.files["pkg/sample/sample.go"] {
		t.Fatalf("goList read.files = %v, want pkg/sample/sample.go", read.files)
	}
}
