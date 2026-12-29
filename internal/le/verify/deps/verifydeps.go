// Design: docs/architecture/testing/verify-freshness-scope.md -- native pre-commit stage execution
// Detail: ../gotoolchain/gotoolchain.go -- the Go command environment
// Related: ../changed/changed.go -- changed Go package population
//
// Package verifydeps runs the five Go-tool stages whose Make recipes used shell
// composition. Each stage is callable in-process, while its subject remains the
// Go toolchain, govulncheck, or the benchmark binaries it measures.
package verifydeps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repochanged "github.com/ze-software/ze/internal/le/repo/changed"
	verifyengine "github.com/ze-software/ze/internal/le/verify/engine"
	"github.com/ze-software/ze/internal/le/verify/failuregroup"
	"github.com/ze-software/ze/internal/perf"
)

const (
	// Area is the gateless root that owns the verifier-only actions.
	Area = "verify deps"

	VerbEvidenceVet     = "evidence-vet"
	VerbVulnerability   = "vulnerability"
	VerbUnitCached      = "unit-cached"
	VerbUnitChanged     = "unit-changed"
	VerbUnitRaceChanged = "unit-race-changed"
	VerbAlloc           = "alloc"

	defaultAllocBenchtime = "300x"
)

const (
	actionEvidenceVet     = Area + "/" + VerbEvidenceVet
	actionVulnerability   = Area + "/" + VerbVulnerability
	actionUnitCached      = Area + "/" + VerbUnitCached
	actionUnitChanged     = Area + "/" + VerbUnitChanged
	actionUnitRaceChanged = Area + "/" + VerbUnitRaceChanged
	actionAlloc           = Area + "/" + VerbAlloc
)

// allocPackages is the population `./le verify deps alloc` benchmarks,
// derived directly from perf.PerfSamples so the ceiling registry and the
// package list stay one single source of truth.
var allocPackages = perf.SamplePackages()

var allocBenchtimePattern = regexp.MustCompile(`^[1-9]\d*x$`)

// CommandPlan is one external command in a stage. Environment contains the
// complete child environment and is deliberately omitted from JSON because an
// inherited variable may contain a credential. Overrides records only the
// limits and target settings this package declares.
type CommandPlan struct {
	Name        string   `json:"name"`
	Directory   string   `json:"-"`
	Command     []string `json:"command"`
	Overrides   []string `json:"environment-overrides"`
	Environment []string `json:"-"`
}

// Plan is the complete command and population contract for one action.
type Plan struct {
	Verb     string                 `json:"verb"`
	Action   string                 `json:"action"`
	Packages []string               `json:"packages,omitempty"`
	Changed  *repochanged.Selection `json:"changed,omitempty"`
	// Part is the piece of the population this invocation runs. unit-cached
	// and unit-race-changed accept a cut; every other verb runs part 1 of 1.
	Part         verifyengine.Part `json:"part"`
	Benchtime    string            `json:"benchtime,omitempty"`
	BenchmarkLog string            `json:"benchmark-log,omitempty"`
	Commands     []CommandPlan     `json:"commands,omitempty"`
}

// ChildReport records one external process in execution order.
//
// Output is what the child printed, kept so the stage can say WHICH package a
// red is about. It is omitted from JSON: a test run's output is large, and the
// report is an artifact a reader scans rather than a log.
type ChildReport struct {
	Name      string   `json:"name"`
	Command   []string `json:"command"`
	Overrides []string `json:"environment-overrides"`
	Code      int      `json:"code"`
	Output    string   `json:"-"`
}

// AllocationVerdict records the worst observed sample for one registered
// benchmark and the ceilings that decided it.
type AllocationVerdict struct {
	Name         string `json:"name"`
	AllocsPerOp  int    `json:"allocs-per-op"`
	Ceiling      int    `json:"ceiling"`
	BytesPerOp   int64  `json:"bytes-per-op,omitempty"`
	BytesCeiling int64  `json:"bytes-ceiling,omitempty"`
	Missing      bool   `json:"missing,omitempty"`
	Passed       bool   `json:"passed"`
	Message      string `json:"message,omitempty"`
}

// Report is the structured answer for one stage. Children remain ordered, and
// Code is the first child failure or the native allocation verdict.
type Report struct {
	Verb     string                 `json:"verb"`
	Action   string                 `json:"action"`
	Packages []string               `json:"packages,omitempty"`
	Changed  *repochanged.Selection `json:"changed,omitempty"`
	// Part is the piece of the population this report judged. A cut piece
	// is never a pass over the whole population on its own.
	Part         verifyengine.Part   `json:"part"`
	Benchtime    string              `json:"benchtime,omitempty"`
	BenchmarkLog string              `json:"benchmark-log,omitempty"`
	Children     []ChildReport       `json:"children,omitempty"`
	Allocations  []AllocationVerdict `json:"allocations,omitempty"`
	// FailedPackages are the checkout-relative directories `go test` named as
	// failing. A stage that answers a red and names nothing leaves `./le
	// verify reds file <path>` undetermined for every path
	// (internal/le/verify/reds.go, readReds), and a test run is the largest
	// stage that used to name nothing.
	FailedPackages []string `json:"failed-packages,omitempty"`
	// Skipped says the stage executed no test, and Reason says why it was
	// entitled to. The pair exists because an exit code cannot tell a stage
	// that raced every changed group from one that ran nothing and answered 0,
	// and the children of a skipped stage are its discovery queries rather
	// than a test run (plan/journal/gate-excludes-part-of-its-population.md).
	Skipped          bool   `json:"skipped,omitempty"`
	Reason           string `json:"reason,omitempty"`
	PopulationSource string `json:"population-source,omitempty"`
	PackagesRaced    int    `json:"packages-raced,omitempty"`
	Code             int    `json:"code"`
	Error            string `json:"error,omitempty"`
}

// Text renders what this stage judged. A stage answer is a REPORT rather than a
// streamed child, so nothing else prints it and a red row reaches the operator
// as a name with no cause (plan/journal/failing-gate-prints-no-cause.md).
func (r Report) Text() string {
	var text textbuf.Buffer
	text.Str(r.Action).Str(": ")
	switch {
	case r.Error != "":
		text.Str(r.Error)
	case r.Skipped:
		text.Str("executed no test, ").Str(r.Reason)
	default:
		text.Int(int64(len(r.Children))).Str(" command(s) executed")
		if r.PopulationSource != "" {
			text.Str(" (").Str(r.PopulationSource).Str(", ").Int(int64(r.PackagesRaced)).Str(" package(s))")
		}
	}
	text.Str(", exit ").Int(int64(r.Code)).Byte('\n')
	if r.Code == 0 || len(r.FailedPackages) == 0 {
		return text.String()
	}

	// The group goes in the ANSWER rather than in a note. The verify engine
	// reads a stage's groups out of the stage log, and that log holds what the
	// action returned; a line written to stderr reaches the terminal and never
	// the log (internal/le/verify/failuregroup).
	var group strings.Builder
	if err := failuregroup.Declare(&group, "package:"+r.Action, "package",
		"the tests of the packages named here failed", "./le "+Area+" "+r.Verb,
		r.FailedPackages); err != nil {
		return text.String()
	}

	return text.Str(group.String()).String()
}

type commandExecutor func(context.Context, CommandPlan, io.Writer) (string, ChildReport)

type dependencies struct {
	toolchain     func(string) (gotoolchain.Toolchain, error)
	execute       commandExecutor
	module        func(string) (string, error)
	lookPath      func(string) (string, error)
	getenv        func(string) string
	ceilings      func() map[string]int
	bytesCeilings func() map[string]int64
}

func productionDependencies() dependencies {
	return dependencies{
		toolchain:     gotoolchain.New,
		module:        readModulePath,
		execute:       executeCommand,
		lookPath:      exec.LookPath,
		getenv:        os.Getenv,
		ceilings:      perf.SampleAllocCeilings,
		bytesCeilings: perf.SampleBytesCeilings,
	}
}

// Run executes one action and returns its structured report and exact verdict.
func Run(ctx context.Context, root, verb string, part verifyengine.Part) (Report, int) {
	return run(ctx, root, verb, part, productionDependencies())
}

func run(ctx context.Context, root, verb string, part verifyengine.Part, deps dependencies) (Report, int) {
	report, code := dispatch(ctx, root, verb, part, deps)
	if code != 0 {
		report.FailedPackages = failingPackages(root, report, deps.module)
	}

	return report, code
}

// failingPackages answers the packages this stage's children reported as
// failing, so the red is charged to the commits that touch them.
//
// A module path this checkout cannot answer leaves the list empty, which is the
// unattributed behavior that already stood rather than a new one.
func failingPackages(root string, report Report, module func(string) (string, error)) []string {
	path, err := module(root)
	if err != nil {
		return nil
	}
	var packages []string
	for _, child := range report.Children {
		packages = failuregroup.Merge(packages, failuregroup.Packages(child.Output, path))
	}

	return packages
}

func dispatch(ctx context.Context, root, verb string, part verifyengine.Part, deps dependencies) (Report, int) {
	plan, discovery, code, err := planFor(ctx, root, verb, part, deps)
	report := reportFromPlan(plan)
	report.Children = append(report.Children, discovery...)
	if err != nil {
		report.Code = code
		report.Error = err.Error()
		return report, report.Code
	}

	switch verb {
	case VerbEvidenceVet:
		gaterun.Note("Vetting evidence scripts (GOOS=linux)...")
	case VerbVulnerability:
		gaterun.Note("Running govulncheck (SCA: module deps vs vuln.go.dev)...")
	case VerbUnitCached:
		return runUnitCached(ctx, plan, report, deps.execute)
	case VerbUnitChanged:
		return runUnitChanged(ctx, plan, report, deps.execute)
	case VerbUnitRaceChanged:
		return runUnitRaceChanged(ctx, plan, report, deps.execute)
	case VerbAlloc:
		return runAlloc(ctx, plan, report, deps)
	}
	return runCommands(ctx, plan, report, deps.execute)
}

func runUnitCached(ctx context.Context, plan Plan, report Report, execute commandExecutor) (Report, int) {
	want := pieceCommandCount(plan.Part, len(plan.Packages))
	// Only a piece of several may hold less than the whole stage, because the
	// other pieces carry the rest. An uncut pass, or a plan that names no part
	// (Part.Cut answers true for that one), owes the full pass and the core
	// check, whatever it lists.
	if plan.Part.Of <= 1 {
		want = 2
	}
	if want == 0 {
		return skipEmptyPiece(plan, report)
	}
	report, ok := requireCommands(plan, report, want)
	if !ok {
		return report, report.Code
	}

	for _, command := range plan.Commands {
		if command.Name == planName(actionUnitCached, "core") {
			gaterun.Note("Unit tests: bare ze_core compile-out checks...")
		} else {
			var text textbuf.Buffer
			text.Str("Unit tests: full pass (cacheable, no -race)")
			if plan.Part.Cut() {
				text.Str(", part ").Int(int64(plan.Part.Index)).Str(" of ").Int(int64(plan.Part.Of))
			}
			gaterun.Note(text.Str("...").Slice())
		}
		_, child := execute(ctx, command, os.Stdout)
		report.Children = append(report.Children, child)
		if report.Code == 0 {
			report.Code = child.Code
		}
	}
	return report, report.Code
}

func runUnitRaceChanged(ctx context.Context, plan Plan, report Report, execute commandExecutor) (Report, int) {
	if plan.Changed == nil {
		// Planning attaches the selection on every path that reaches here, so
		// a missing one is this package's own defect. It must not take the
		// value of "nothing changed", which is what an absent selection would
		// otherwise mean to the branch below.
		report.Code = gaterun.CannotStart
		report.Error = "changed-group pass reached execution with no change selection"
		gaterun.Note(report.Error)
		return report, report.Code
	}
	if len(plan.Changed.Unresolved) > 0 {
		return skipUnitRaceChanged(plan, report)
	}
	if plan.Changed.Empty() {
		return skipUnitRaceChanged(plan, report)
	}
	want := pieceCommandCount(plan.Part, len(plan.Packages))
	if want == 0 {
		return skipEmptyPiece(plan, report)
	}
	report, ok := requireCommands(plan, report, want)
	if !ok {
		return report, report.Code
	}
	if plan.Changed != nil {
		report.PopulationSource = plan.Changed.Source
	}
	report.PackagesRaced = len(plan.Packages)

	for _, command := range plan.Commands {
		if command.Name == planName(actionUnitRaceChanged, "core") {
			gaterun.Note("Unit tests: bare ze_core compile-out checks (race-instrumented)...")
		} else {
			var text textbuf.Buffer
			text.Str("Unit tests: changed groups (race-instrumented)")
			if plan.Part.Cut() {
				text.Str(", part ").Int(int64(plan.Part.Index)).Str(" of ").Int(int64(plan.Part.Of))
			}
			if report.PopulationSource != "" {
				text.Str(" [").Str(report.PopulationSource).Str(", ").Int(int64(report.PackagesRaced)).Str(" pkg(s)]")
			}
			gaterun.Note(text.Str(": ").Join(plan.Packages, " ").Slice())
		}
		_, child := execute(ctx, command, os.Stdout)
		report.Children = append(report.Children, child)
		if report.Code == 0 {
			report.Code = child.Code
		}
	}
	return report, report.Code
}

// skipUnitRaceChanged answers a selection with no complete population to race.
// An empty Go change set since the anchor commit is a legitimate skip. Any
// unresolved directory is a refusal, including beside resolved groups: running
// only those groups would still certify a change this stage never tested.
func skipUnitRaceChanged(plan Plan, report Report) (Report, int) {
	if len(plan.Changed.Unresolved) > 0 {
		var text textbuf.Buffer
		report.Code = 1
		report.Error = text.Str("changed Go directories did not resolve to a test package: ").
			Join(plan.Changed.Unresolved, " ").String()
		gaterun.Note(report.Error)
		return report, report.Code
	}
	report.Skipped = true
	var text textbuf.Buffer
	switch {
	case plan.Changed != nil && plan.Changed.Anchor != "":
		report.PopulationSource = plan.Changed.Source
		report.Reason = text.Str("no .go file of Ze's own changed since ").Str(plan.Changed.Anchor).
			Str(", so no group carries a test to race").String()
	case plan.Changed != nil && plan.Changed.Source != "":
		report.PopulationSource = plan.Changed.Source
		report.Reason = text.Str("no .go file of Ze's own changed in ").Str(plan.Changed.Source).
			Str(", so no group carries a test to race").String()
	default:
		report.Reason = "no .go file of Ze's own changed, so no group carries a test to race"
	}
	var note textbuf.Buffer
	gaterun.Note(note.Str(report.Reason).Slice())
	return report, 0
}

// skipEmptyPiece answers a piece other than piece 1 that the hash deal
// left with no package, which any small population can produce. The piece
// ran nothing and says so: the other pieces over the same tree carry every
// package, and piece 1 always runs the core check even when its own share is
// empty, so an empty piece is never the only evidence for the population.
func skipEmptyPiece(plan Plan, report Report) (Report, int) {
	var text textbuf.Buffer
	report.Skipped = true
	report.Reason = text.Str("part ").Int(int64(plan.Part.Index)).Str(" of ").Int(int64(plan.Part.Of)).
		Str(" holds no package: the hash deal gave every package to another piece").String()
	gaterun.Note(report.Reason)
	return report, 0
}

// pieceCommandCount answers how many commands a piece of the cached or the race
// pass runs: one over its share of packages when the share holds any, plus the bare
// ze_core check in piece 1. That check is one command over one package, so it
// runs once, in piece 1, rather than once per piece, and it runs there even
// when the hash deal gave piece 1 no package, because no other piece owes it.
func pieceCommandCount(part verifyengine.Part, packages int) int {
	count := 0
	if packages > 0 {
		count++
	}
	if part.Index == 1 {
		count++
	}
	return count
}

func runAlloc(ctx context.Context, plan Plan, report Report, deps dependencies) (Report, int) {
	report, ok := requireCommands(plan, report, 1)
	if !ok {
		return report, report.Code
	}

	var text textbuf.Buffer
	if err := os.MkdirAll(filepath.Dir(plan.BenchmarkLog), 0o750); err != nil {
		report.Code = 1
		report.Error = text.Str("create allocation benchmark log directory: ").Err(err).String()
		return report, report.Code
	}
	logFile, err := os.Create(plan.BenchmarkLog)
	if err != nil {
		report.Code = 1
		report.Error = text.Str("create allocation benchmark log: ").Err(err).String()
		return report, report.Code
	}

	gaterun.Note("Running hot-path benchmarks (-benchmem) for the alloc-ceiling gate...")
	var captured bytes.Buffer
	writer := io.MultiWriter(os.Stdout, logFile, &captured)
	_, child := deps.execute(ctx, plan.Commands[0], writer)
	report.Children = append(report.Children, child)
	closeErr := logFile.Close()
	if child.Code != 0 {
		report.Code = child.Code
		return report, report.Code
	}
	if closeErr != nil {
		report.Code = 1
		report.Error = text.Str("close allocation benchmark log: ").Err(closeErr).String()
		return report, report.Code
	}

	gaterun.Note("Enforcing per-benchmark allocs/op and B/op ceilings (perf.PerfSamples)...")
	var bytesCeilings map[string]int64
	if deps.bytesCeilings != nil {
		bytesCeilings = deps.bytesCeilings()
	}
	verdicts, err := allocationVerdictsWithBytes(captured.String(), deps.ceilings(), bytesCeilings)
	if err != nil {
		report.Code = 1
		report.Error = err.Error()
		return report, report.Code
	}
	report.Allocations = verdicts
	for _, verdict := range verdicts {
		if verdict.Passed {
			continue
		}
		gaterun.Note(text.Reset().Str("alloc gate: ").Str(verdict.Message).Slice())
		report.Code = 1
	}
	return report, report.Code
}

func runCommands(ctx context.Context, plan Plan, report Report, execute commandExecutor) (Report, int) {
	report, ok := requireCommands(plan, report, 1)
	if !ok {
		return report, report.Code
	}

	for _, command := range plan.Commands {
		_, child := execute(ctx, command, os.Stdout)
		report.Children = append(report.Children, child)
		if child.Code != 0 {
			report.Code = child.Code
			return report, report.Code
		}
	}
	return report, 0
}

// requireCommands refuses a stage whose plan holds fewer commands than its
// runner executes. Such a stage runs nothing and answers 0, which reads exactly
// like a pass over its whole population
// (plan/journal/gate-excludes-part-of-its-population.md). The changed-group
// pass over an empty change set, and a piece of a cut pass the deal left empty,
// are the only stages entitled to execute nothing, and each says so on its
// report (skipUnitRaceChanged, skipEmptyPiece) rather than through this guard.
func requireCommands(plan Plan, report Report, want int) (Report, bool) {
	if len(plan.Commands) >= want {
		return report, true
	}
	var text textbuf.Buffer
	report.Code = gaterun.CannotStart
	report.Error = text.Str(plan.Action).Str(" planned ").Int(int64(len(plan.Commands))).
		Str(" of the ").Int(int64(want)).Str(" commands it runs, so it judged nothing").String()
	gaterun.Note(report.Error)
	return report, false
}

func reportFromPlan(plan Plan) Report {
	return Report{
		Verb:         plan.Verb,
		Action:       plan.Action,
		Packages:     slices.Clone(plan.Packages),
		Changed:      cloneSelection(plan.Changed),
		Part:         plan.Part,
		Benchtime:    plan.Benchtime,
		BenchmarkLog: plan.BenchmarkLog,
	}
}

func planFor(ctx context.Context, root, verb string, part verifyengine.Part, deps dependencies) (Plan, []ChildReport, int, error) {
	action, err := actionForVerb(verb)
	plan := Plan{Verb: verb, Action: action, Part: part}
	if err != nil {
		return plan, nil, 2, err
	}
	if err := part.Valid(); err != nil {
		return plan, nil, 2, err
	}
	// Only the two unit passes that list packages have a population a deal can
	// cut; a cut of any other verb would judge a subset while its report named
	// the whole stage.
	if part.Cut() && verb != VerbUnitCached && verb != VerbUnitRaceChanged {
		return plan, nil, 2, fmt.Errorf("%s %s runs whole and takes no part <index> of <count>", Area, verb)
	}
	if root == "" {
		return plan, nil, 1, errors.New("verify dependency checkout root is empty")
	}
	chain, err := deps.toolchain(root)
	if err != nil {
		return plan, nil, 1, fmt.Errorf("derive verifier Go toolchain: %w", err)
	}

	switch verb {
	case VerbEvidenceVet:
		return planEvidence(root, chain, plan)
	case VerbVulnerability:
		return planVulnerability(chain, plan, deps.lookPath)
	case VerbUnitCached:
		return planUnitCached(ctx, root, chain, plan, deps)
	case VerbUnitChanged:
		return planUnitChanged(root, chain, plan)
	case VerbUnitRaceChanged:
		return planUnitRaceChanged(ctx, root, chain, plan, deps)
	case VerbAlloc:
		return planAlloc(root, chain, plan, deps.getenv)
	default:
		return plan, nil, 2, fmt.Errorf("unknown %s action %q", Area, verb)
	}
}

func planEvidence(root string, chain gotoolchain.Toolchain, plan Plan) (Plan, []ChildReport, int, error) {
	directories := []string{"internal/le/verify/evidence", "internal/le/test/deployment", "internal/le/test/qemu"}
	packages := make([]string, 0, len(directories))
	for _, directory := range directories {
		if err := requireDirectory(root, directory); err != nil {
			return plan, nil, 1, err
		}
		packages = append(packages, "./"+directory+"/...")
	}
	plan.Packages = packages
	args := append([]string{"go", "vet"}, packages...)
	plan.Commands = []CommandPlan{commandPlan(
		actionEvidenceVet,
		args,
		chain,
		gotoolchain.EnvOptions{GOOS: "linux"},
	)}
	return plan, nil, 0, nil
}

func planVulnerability(chain gotoolchain.Toolchain, plan Plan, lookPath func(string) (string, error)) (Plan, []ChildReport, int, error) {
	tool, err := lookPath("govulncheck")
	if err != nil {
		return plan, nil, gaterun.CannotStart, fmt.Errorf("resolve installed govulncheck: %w", err)
	}
	plan.Packages = []string{packagePattern}
	plan.Commands = []CommandPlan{commandPlan(
		actionVulnerability,
		[]string{tool, packagePattern},
		chain,
		gotoolchain.EnvOptions{GOOS: "linux", GOARCH: "amd64"},
	)}
	return plan, nil, 0, nil
}

// planUnitChanged plans the unit pass of `./le verify changed`: the packages
// the change set reaches, tested and vetted under the manifest's test tags,
// and the bare ze_core compile-out. The packages are the scope the verify run
// published (repochanged.Packages), so the pass judges what the run's other
// stages judge. The test tags hold every tag the scope reaches, so each scope
// package builds under the tags it needs.
//
// A change set that reaches no Go package plans no command, and the pass says
// so: an empty package list handed to go test would test the current
// directory, which judges something nobody asked about.
func planUnitChanged(root string, chain gotoolchain.Toolchain, plan Plan) (Plan, []ChildReport, int, error) {
	answer, code := repochanged.Packages(root)
	if code != 0 {
		return plan, nil, code, fmt.Errorf("the change set could not be selected (exit %d); "+
			"le repo changed scope print packages names why", code)
	}
	plan.Packages = answer.Packages
	if len(answer.Packages) == 0 {
		return plan, nil, 0, nil
	}
	options := gotoolchain.EnvOptions{Test: true, Procs: true}
	plan.Commands = []CommandPlan{
		commandPlan(planName(actionUnitChanged, "test"), chain.GoTest(gotoolchain.TestOptions{}, answer.Packages...), chain, options),
		commandPlan(planName(actionUnitChanged, "vet"), chain.GoVet(gotoolchain.TestOptions{}, answer.Packages...), chain, options),
		commandPlan(planName(actionUnitChanged, "core"), chain.GoTest(gotoolchain.TestOptions{Core: true}, "./cmd/ze/hub"), chain, options),
	}
	return plan, nil, 0, nil
}

// runUnitChanged runs every command planUnitChanged planned, each one even
// after a red, and answers the first red's code.
func runUnitChanged(ctx context.Context, plan Plan, report Report, execute commandExecutor) (Report, int) {
	if len(plan.Commands) == 0 {
		gaterun.Note("Unit tests: the change set reaches no Go package, so there is nothing to test")
		report.Code = 0
		return report, 0
	}
	report.Code = 0
	for _, command := range plan.Commands {
		gaterun.Note("Unit tests over the change set: " + command.Name + "...")
		_, child := execute(ctx, command, os.Stdout)
		report.Children = append(report.Children, child)
		if report.Code == 0 {
			report.Code = child.Code
		}
	}
	return report, report.Code
}

func planUnitCached(ctx context.Context, root string, chain gotoolchain.Toolchain, plan Plan, deps dependencies) (Plan, []ChildReport, int, error) {
	packages, children, code, err := allPackages(ctx, root, chain, deps)
	if err != nil {
		return plan, children, code, err
	}
	// Each piece lists the packages itself and keeps its share by import path
	// alone, for the reason dealPackages gives.
	plan.Packages = shareOf(packages, plan.Part)
	options := gotoolchain.EnvOptions{Test: true, Procs: true}
	if len(plan.Packages) > 0 {
		plan.Commands = append(plan.Commands,
			commandPlan(planName(actionUnitCached, "full"), chain.GoTest(gotoolchain.TestOptions{}, plan.Packages...), chain, options))
	}
	if plan.Part.Index == 1 {
		plan.Commands = append(plan.Commands,
			commandPlan(planName(actionUnitCached, "core"), chain.GoTest(gotoolchain.TestOptions{Core: true}, "./cmd/ze/hub"), chain, options))
	}
	return plan, children, 0, nil
}

func planUnitRaceChanged(ctx context.Context, root string, chain gotoolchain.Toolchain, plan Plan, deps dependencies) (Plan, []ChildReport, int, error) {
	var children []ChildReport
	selection, code, err := changedSelection(ctx, root, chain, deps.execute, &children)
	if err != nil {
		return plan, children, code, fmt.Errorf("derive changed race-test packages: %w", err)
	}
	plan.Changed = &selection
	for _, group := range selection.Groups {
		plan.Packages = append(plan.Packages, group.Pattern)
	}
	plan.Packages = append(plan.Packages, selection.Rest...)
	if selection.Empty() {
		return plan, children, 0, nil
	}
	if plan.Part.Cut() {
		packages, code, err := dealPackages(ctx, chain, plan.Packages, plan.Part, deps.execute, &children)
		if err != nil {
			return plan, children, code, err
		}
		plan.Packages = packages
	}
	options := gotoolchain.EnvOptions{Test: true, CGO: true, Procs: true}
	if len(plan.Packages) > 0 {
		plan.Commands = append(plan.Commands,
			commandPlan(planName(actionUnitRaceChanged, "changed"), chain.GoTest(gotoolchain.TestOptions{Race: true}, plan.Packages...), chain, options))
	}
	if plan.Part.Index == 1 {
		plan.Commands = append(plan.Commands,
			commandPlan(planName(actionUnitRaceChanged, "core"), chain.GoTest(gotoolchain.TestOptions{Core: true, Race: true}, "./cmd/ze/hub"), chain, options))
	}
	return plan, children, 0, nil
}

// dealPackages answers the packages one piece of a cut race pass runs.
//
// The selection is a list of PATTERNS, and with no green baseline it is the
// single pattern ./..., so a deal over the patterns would hand the whole tree
// to piece 1. The patterns are therefore expanded by `go list -e` under the
// same tag set and race constraint the race command builds with.
//
// Each package is dealt by a hash of its import path (pieceOf), never by
// its position in the list. Each piece derives the selection itself, at its
// own moment, and another session can change the tree between two pieces: a
// positional deal then shifts every later package by one, so a package can be
// raced by no piece or by two. A hashed package lands in the same piece
// whatever else the list holds, so every package both pieces saw is raced
// exactly once. A list that cannot be read is a refusal, never an empty piece.
func dealPackages(ctx context.Context, chain gotoolchain.Toolchain, patterns []string, part verifyengine.Part, execute commandExecutor, children *[]ChildReport) ([]string, int, error) {
	listing := chain.GoList(gotoolchain.TestOptions{Race: true}, patterns...)
	step := commandPlan("race-package-population", listing, chain, gotoolchain.EnvOptions{Test: true, CGO: true})
	output, child := execute(ctx, step, nil)
	*children = append(*children, child)
	rerun := racePieceRerun(part)
	if child.Code != 0 {
		return nil, child.Code, fmt.Errorf("could not list the packages of the race population %s: `%s` exited %d, so this piece cannot know its share; "+
			"its stderr above names the cause. Fix it, then rerun: %s",
			strings.Join(patterns, " "), strings.Join(listing, " "), child.Code, rerun)
	}
	// An import path holds no space, so every field is one package.
	listed := strings.Fields(output)
	if len(listed) == 0 {
		return nil, 1, fmt.Errorf("the race population %s names no package: `%s` printed nothing, so a pattern matches no directory of this module; "+
			"check that the changed directories still exist, then rerun: %s",
			strings.Join(patterns, " "), strings.Join(listing, " "), rerun)
	}
	return shareOf(listed, part), 0, nil
}

// shareOf answers the packages one piece runs, in the order listed. An uncut
// pass, part 1 of 1, holds every one.
func shareOf(packages []string, part verifyengine.Part) []string {
	share := make([]string, 0, len(packages)/part.Of+1)
	for _, pkg := range packages {
		if pieceOf(pkg, part.Of) == part.Index {
			share = append(share, pkg)
		}
	}
	return share
}

// pieceOf answers the piece, counted from one, that runs pkg when the
// population is cut into count pieces: the FNV-1a hash of the import path
// modulo count. It depends on nothing but the path, so the answer cannot move
// when the rest of the list does.
func pieceOf(pkg string, count int) int {
	hash := fnv.New32a()
	//nolint:errcheck // hash.Hash.Write is documented never to return an error
	hash.Write([]byte(pkg))
	return int(hash.Sum32()%uint32(count)) + 1 //nolint:gosec // count is a validated piece count of 1 or more
}

// racePieceRerun answers the command that reruns this piece.
func racePieceRerun(part verifyengine.Part) string {
	var text textbuf.Buffer
	text.Str("./le verify deps unit-race-changed")
	if part.Cut() {
		text.Str(" part ").Int(int64(part.Index)).Str(" of ").Int(int64(part.Of))
	}
	return text.String()
}

func planAlloc(root string, chain gotoolchain.Toolchain, plan Plan, getenv func(string) string) (Plan, []ChildReport, int, error) {
	for _, pkg := range allocPackages {
		relative := strings.TrimSuffix(strings.TrimPrefix(pkg, "./"), "/...")
		if err := requireDirectory(root, relative); err != nil {
			return plan, nil, 1, err
		}
	}
	benchtime := strings.TrimSpace(getenv("ALLOC_GATE_BENCHTIME"))
	if benchtime == "" {
		benchtime = defaultAllocBenchtime
	}
	if !allocBenchtimePattern.MatchString(benchtime) {
		return plan, nil, 1, fmt.Errorf("allocation benchtime %q is not a positive count", benchtime)
	}
	plan.Packages = slices.Clone(allocPackages)
	plan.Benchtime = benchtime
	plan.BenchmarkLog = filepath.Join(root, "tmp", "verify", "alloc-gate-bench.txt")
	var text textbuf.Buffer
	args := make([]string, 0, 6+len(plan.Packages))
	args = append(args, "-run", "^$", "-bench", ".", "-benchmem",
		text.Str("-benchtime=").Str(benchtime).String())
	args = append(args, plan.Packages...)
	plan.Commands = []CommandPlan{commandPlan(
		planName(actionAlloc, "benchmarks"),
		chain.GoTest(gotoolchain.TestOptions{}, args...),
		chain,
		gotoolchain.EnvOptions{Test: true, Procs: true},
	)}
	return plan, nil, 0, nil
}

func allPackages(ctx context.Context, root string, chain gotoolchain.Toolchain, deps dependencies) ([]string, []ChildReport, int, error) {
	step := commandPlan("go-package-population", []string{"go", "list", packagePattern}, chain, gotoolchain.EnvOptions{})
	output, child := deps.execute(ctx, step, nil)
	children := []ChildReport{child}
	if child.Code != 0 {
		return nil, children, child.Code, fmt.Errorf("go list package population exited %d", child.Code)
	}

	var exclude *regexp.Regexp
	rawExclude := strings.TrimSpace(deps.getenv("ZE_PACKAGES_EXCLUDE"))
	if rawExclude != "" {
		var err error
		exclude, err = regexp.Compile(rawExclude)
		if err != nil {
			return nil, children, 1, fmt.Errorf("compile ZE_PACKAGES_EXCLUDE: %w", err)
		}
	}
	module, err := deps.module(root)
	if err != nil {
		return nil, children, 1, fmt.Errorf("read module path: %w", err)
	}
	packages := make([]string, 0, strings.Count(output, "\n")+1)
	for line := range strings.SplitSeq(output, "\n") {
		pkg := strings.TrimSpace(line)
		if pkg == "" || pkg == module {
			continue
		}
		if exclude != nil && exclude.MatchString(pkg) {
			continue
		}
		packages = append(packages, pkg)
	}
	if len(packages) == 0 {
		return nil, children, 1, errors.New("go list returned no testable package population")
	}
	return packages, children, 0, nil
}

func changedSelection(ctx context.Context, root string, chain gotoolchain.Toolchain, execute commandExecutor, children *[]ChildReport) (repochanged.Selection, int, error) {
	var firstCode int
	selector := repochanged.Selector{
		Root: root,
		Run: func(_ string, argv []string) (string, error) {
			step := commandPlan("changed-population", argv, chain, gotoolchain.EnvOptions{})
			output, child := execute(ctx, step, nil)
			*children = append(*children, child)
			if child.Code != 0 {
				if firstCode == 0 {
					firstCode = child.Code
				}
				return "", fmt.Errorf("%s exited %d", strings.Join(argv, " "), child.Code)
			}
			return output, nil
		},
	}
	selection, err := selector.Select()
	if err != nil {
		if firstCode == 0 {
			firstCode = 1
		}
		return repochanged.Selection{}, firstCode, err
	}
	return selection, 0, nil
}

func commandPlan(name string, argv []string, chain gotoolchain.Toolchain, options gotoolchain.EnvOptions) CommandPlan {
	return CommandPlan{
		Name:        name,
		Directory:   chain.Root,
		Command:     slices.Clone(argv),
		Overrides:   chain.Overrides(options),
		Environment: chain.Environment(options),
	}
}

func executeCommand(ctx context.Context, plan CommandPlan, stdout io.Writer) (string, ChildReport) {
	child := ChildReport{
		Name:      plan.Name,
		Command:   slices.Clone(plan.Command),
		Overrides: slices.Clone(plan.Overrides),
		Code:      gaterun.CannotStart,
	}
	if len(plan.Command) == 0 {
		gaterun.Note("error: a verifier stage declared no command to run")
		return "", child
	}

	// The child streams to the operator AND is captured, because a red owes
	// the name of the package it is about and the only place that name appears
	// is the child's own output.
	var captured bytes.Buffer
	if stdout == nil {
		stdout = &captured
	} else {
		stdout = io.MultiWriter(stdout, &captured)
	}
	command := exec.CommandContext(ctx, plan.Command[0], plan.Command[1:]...) // #nosec G204 -- plan commands come from this package's closed action table.
	command.Dir = plan.Directory
	command.Env = plan.Environment
	command.Stdin = os.Stdin
	command.Stdout = stdout
	command.Stderr = os.Stderr

	err := command.Run()
	child.Output = captured.String()
	if err == nil {
		child.Code = 0
		return child.Output, child
	}
	if command.ProcessState == nil {
		var text textbuf.Buffer
		gaterun.Note(text.Str("cannot run ").Str(plan.Command[0]).Str(": ").Err(err).Slice())
		return child.Output, child
	}
	child.Code = gaterun.ExitCode(err)

	return child.Output, child
}

func readModulePath(root string) (string, error) {
	checkout, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	raw, readErr := checkout.ReadFile("go.mod")
	if err := errors.Join(readErr, checkout.Close()); err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return fields[1], nil
		}
	}
	return "", errors.New("go.mod declares no module path")
}

func requireDirectory(root, relative string) error {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		return fmt.Errorf("read required package %s: %w", relative, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("required package %s is not a directory", relative)
	}
	return nil
}

func actionForVerb(verb string) (string, error) {
	switch verb {
	case VerbEvidenceVet:
		return actionEvidenceVet, nil
	case VerbVulnerability:
		return actionVulnerability, nil
	case VerbUnitCached:
		return actionUnitCached, nil
	case VerbUnitChanged:
		return actionUnitChanged, nil
	case VerbUnitRaceChanged:
		return actionUnitRaceChanged, nil
	case VerbAlloc:
		return actionAlloc, nil
	default:
		return "", fmt.Errorf("unknown %s action %q", Area, verb)
	}
}

func cloneSelection(selection *repochanged.Selection) *repochanged.Selection {
	if selection == nil {
		return nil
	}
	clone := &repochanged.Selection{Rest: slices.Clone(selection.Rest)}
	clone.Groups = slices.Clone(selection.Groups)
	clone.Unresolved = slices.Clone(selection.Unresolved)
	return clone
}

func allocationVerdicts(text string, ceilings map[string]int) ([]AllocationVerdict, error) {
	return allocationVerdictsWithBytes(text, ceilings, nil)
}

func allocationVerdictsWithBytes(text string, ceilings map[string]int, bytesCeilings map[string]int64) ([]AllocationVerdict, error) {
	if len(ceilings) == 0 {
		return nil, errors.New("allocation ceiling registry is empty")
	}
	worstAllocs := make(map[string]int, len(ceilings))
	seenAllocs := make(map[string]bool, len(ceilings))
	worstBytes := make(map[string]int64, len(ceilings))
	seenBytes := make(map[string]bool, len(ceilings))
	for _, parsed := range perf.ParseBenchmarkOutput(text) {
		if parsed.HasAllocs {
			if current, present := worstAllocs[parsed.Name]; !present || parsed.AllocsPerOp > current {
				worstAllocs[parsed.Name] = parsed.AllocsPerOp
			}
			seenAllocs[parsed.Name] = true
		}
		if parsed.HasBytes {
			if current, present := worstBytes[parsed.Name]; !present || parsed.BytesPerOp > current {
				worstBytes[parsed.Name] = parsed.BytesPerOp
			}
			seenBytes[parsed.Name] = true
		}
	}

	names := make([]string, 0, len(ceilings))
	for name := range ceilings {
		names = append(names, name)
	}
	slices.Sort(names)
	verdicts := make([]AllocationVerdict, 0, len(names))
	var message textbuf.Buffer
	for _, name := range names {
		ceiling := ceilings[name]
		bytesCeiling, checkBytes := bytesCeilings[name]
		verdict := AllocationVerdict{
			Name:         name,
			AllocsPerOp:  worstAllocs[name],
			Ceiling:      ceiling,
			BytesPerOp:   worstBytes[name],
			BytesCeiling: bytesCeiling,
		}
		switch {
		case !seenAllocs[name] || (checkBytes && !seenBytes[name]):
			verdict.Missing = true
			verdict.Message = message.Reset().Str(name).
				Str(": absent from benchmark output (expected allocs/op <= ").Int(int64(ceiling)).
				Str("; did the benchmark build and run?)").String()
		case worstAllocs[name] > ceiling && checkBytes && worstBytes[name] > bytesCeiling:
			verdict.Message = message.Reset().Str(name).Str(": ").Int(int64(worstAllocs[name])).
				Str(" allocs/op exceeds ceiling ").Int(int64(ceiling)).
				Str(" and ").Int(worstBytes[name]).Str(" B/op exceeds ceiling ").Int(bytesCeiling).String()
		case worstAllocs[name] > ceiling:
			verdict.Message = message.Reset().Str(name).Str(": ").Int(int64(worstAllocs[name])).
				Str(" allocs/op exceeds ceiling ").Int(int64(ceiling)).String()
		case checkBytes && worstBytes[name] > bytesCeiling:
			verdict.Message = message.Reset().Str(name).Str(": ").Int(worstBytes[name]).
				Str(" B/op exceeds ceiling ").Int(bytesCeiling).String()
		default:
			verdict.Passed = true
		}
		verdicts = append(verdicts, verdict)
	}
	return verdicts, nil
}

func planName(action, suffix string) string {
	var text textbuf.Buffer
	return text.Str(action).Byte(':').Str(suffix).String()
}

// packagePattern is the go-tool pattern for every package in the module.
const packagePattern = "./..."
