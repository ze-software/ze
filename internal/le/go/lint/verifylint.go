// Design: docs/contributing/testing.md -- lint coverage spans every selected Go build
// Detail: matrix.go -- the ordered host, integration, platform, capability, and personality builds
// Related: ../gotoolchain/gotoolchain.go -- the derived toolchain and resource ceilings
// Related: release.go -- pinnedRelease, the release check newRunner asks before planning
package golint

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	"github.com/ze-software/ze/internal/le/job"
	"github.com/ze-software/ze/internal/le/population"
)

const (
	configName  = ".golangci.yml"
	lintProgram = "golangci-lint"
	// configPathPlaceholder is what golangci-lint expands to the directory holding the
	// configuration it loaded. A derived copy loads from somewhere else, so
	// deriveTaglessConfig expands it before the copy is written.
	configPathPlaceholder = "${config-path}"
	// allowParallel lets golangci-lint skip its machine-wide flock. Without it,
	// admitted lint jobs hold every internal/le/job slot while queuing behind
	// one $TMPDIR/golangci-lint.lock, starving tests, site builds, and hooks.
	// internal/le/job bounds concurrent runs and gotoolchain caps each run's
	// -j workers and GOMEMLIMIT; GOLANGCI_LINT_CACHE uses Go's atomic
	// content-addressed cache format, which is safe for concurrent processes.
	allowParallel  = "--allow-parallel-runners"
	listProgram    = "go"
	trackedProgram = "git"
	taglessDir     = "tmp/lint-flavors"
	taglessName    = "notags-"
	cannotPlan     = 2
	// lintFindings is golangci-lint's exitcodes.IssuesFound: the run completed
	// and reported findings. Any other non-zero exit is a run that stopped.
	lintFindings = 1
	// Request only the metadata the planner consumes, not every package's
	// transitive dependency list for every build in the matrix.
	listFormat = "-json=Dir,ImportPath,Name,ForTest,DepOnly,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,InvalidGoFiles,EmbedFiles,EmbedPatterns"
)

var ignoreConstraint = regexp.MustCompile(`(^|[^A-Za-z0-9_])ignore([^A-Za-z0-9_]|$)`)

var residue = map[string]string{
	"examples/plugin/go/main.go":             "a separate Go module (`module example/acme-monitor`), so `./...` cannot reach it and golangci-lint would need its own run in that directory. It has no tracked go.sum, so the module does not resolve without `go mod tidy`, and this repository vendors its dependencies rather than fetching them. Needs an owner decision on how the example module joins the build",
	".golangci/ruleguard/modern.go":          "gocritic's ruleguard rules, which are DATA rather than a package any build compiles. No pass reaches it because every pass lints `./...`, and the Go toolchain skips a dot-directory: `go list ./.golangci/...` matches no packages. The dot is deliberate and is what keeps the rules out of every Ze build. It is not unchecked: .golangci.yml points gocritic's ruleguard checker at this exact path with `failOn: all`, so the file is parsed on EVERY pass and a malformed rule stops the run rather than silently dropping every rule in it. What no pass does is run the analyzers OVER it. It stops being blind when a pass can name a package explicitly -- `go list -tags ruleguard ./.golangci/ruleguard` resolves, and the dsl is vendored -- which needs a package selector on Flavor (matrix.go), a field the type does not have because every other flavor is a GOOS, GOARCH and tag set over one fixed pattern",
	"tools.go":                               "the tools.go idiom: a `//go:build tools` file whose imports are PROGRAMS, kept so `go mod tidy` pins the build tools. golangci-lint reports 'is a program, not an importable package' for each one, and so would any type checker. It stops being blind when the pins move to go.mod's `tool` directives, which is its own change",
	"internal/component/vpp/bundle_embed.go": "carries `//go:embed embedded/manifest.json` and `//go:embed embedded/vpp-bundle.tar.zst` under `ze_vpp_runtime`; those release payload files are staged only inside temporary release build directories (`internal/appliance/vppbundle.go`) and do not exist in the git checkout, so no in-tree golangci-lint pass can compile it",
}

// PassPlan is one direct golangci-lint invocation, or one deliberately skipped
// flavor whose files an earlier pass already selected.
type PassPlan struct {
	Name        string   `json:"name"`
	GOOS        string   `json:"goos,omitempty"`
	GOARCH      string   `json:"goarch,omitempty"`
	TagsAdded   []string `json:"tags-add,omitempty"`
	TagsDropped []string `json:"tags-drop,omitempty"`
	Packages    []string `json:"packages,omitempty"`
	Command     []string `json:"command,omitempty"`
	Environment []string `json:"-"`
	Skipped     bool     `json:"skipped,omitempty"`
}

// LintPlan is the complete ordered stage derived before any linter starts.
type LintPlan struct {
	Passes         []PassPlan          `json:"passes"`
	Coverage       population.Coverage `json:"coverage"`
	TaglessConfig  string              `json:"tagless-config,omitempty"`
	NeedsTagless   bool                `json:"-"`
	reportCoverage bool
	configContents []byte

	// inputs is nil only for a plan that ran no query, which reads nothing.
	inputs *planInputs
}

// PassResult records one planned child and the code it returned.
type PassResult struct {
	PassPlan
	Code  int    `json:"code"`
	Error string `json:"error,omitempty"`
}

// Report is the structured result of the lint stage. Code is the first non-zero
// child status in execution order, with coverage last.
type Report struct {
	Passes   []PassResult        `json:"passes"`
	Coverage population.Coverage `json:"coverage"`
	Code     int                 `json:"code"`
	Error    string              `json:"error,omitempty"`
	// FailingPaths names the files this run's findings were about, so a red can
	// be charged to the commits that touch them (see failuregroup.go).
	FailingPaths []string `json:"failing-paths,omitempty"`
}

// Text returns the failure-group declaration for a red run, and nothing for a
// green one, because every child and the coverage proof have already streamed
// in producer order. Pipe renderers still receive Report.
//
// The declaration belongs HERE rather than on os.Stderr. The verify engine reads
// a stage's groups back out of the stage log, and that log holds what the action
// RETURNED (internal/le/verify/dispatch/dispatch.go, dispatch, which hands
// leroot.Run a capturing writer). A line written straight to the process's own
// stderr goes to the operator's terminal and never reaches the log, so the stage
// reads as declaring nothing.
func (r Report) Text() string {
	if r.Code == 0 {
		return ""
	}
	var out textbuf.Buffer
	out.Reset()
	if err := declareLintFailureGroup(&out, r.FailingPaths); err != nil {
		return ""
	}

	return out.String()
}

type commandResult struct {
	stdout []byte
	stderr []byte
	code   int
	err    error
}

type runnerOps struct {
	lookPath func(string) (string, error)
	capture  func(context.Context, []string, string, []string) commandResult
	stream   func(context.Context, []string, string, []string, io.Writer) (int, error)
	// release answers nil when the golangci-lint the passes start in the
	// checkout is the release it pins, and the refusal that names the fix
	// otherwise (pinnedRelease, release.go). newRunner asks it once, so a run
	// whose findings would differ from CI's lints nothing.
	release func(context.Context, string) error

	// inputSnapshot records the lint inputs before the first query, and
	// inputChanges names the paths among those the population reaches that
	// changed since (job.SnapshotInputs, job.ChangedInputs).
	inputSnapshot func(string) (job.InputSnapshot, error)
	inputChanges  func(string, job.InputSnapshot, func(string) bool) ([]job.InputChange, error)
	// listWorkers bounds concurrent `go list` flavor queries during planning.
	// Zero or one runs sequentially (preserving single-threaded test fixtures).
	listWorkers int
	// pruneScopedFlavors skips additional matrix flavors during scoped planning
	// when no unclaimed source file on disk under the scoped patterns can match.
	pruneScopedFlavors bool
}

// listedPackage is the public go-list metadata used to distinguish authored
// packages, test variants, and generated test binaries without inspecting cache
// paths. File names may be absolute for Go-generated sources.
type listedPackage struct {
	Dir            string
	ImportPath     string
	Name           string
	ForTest        string
	DepOnly        bool
	GoFiles        []string
	CgoFiles       []string
	TestGoFiles    []string
	XTestGoFiles   []string
	InvalidGoFiles []string
	EmbedFiles     []string
	EmbedPatterns  []string
}

// Runner owns the checkout, current lint configuration, toolchain, and process
// seams for one complete run. It is not safe for concurrent use.
type Runner struct {
	ctx        context.Context
	root       string
	toolchain  gotoolchain.Toolchain
	configTags []string
	config     []byte
	ops        runnerOps
	generated  job.LintYANGInputs
	// progress is the second place every child's output goes, on top of the
	// operator's terminal. It is the log a job.Ticket holder owes the admission
	// registry: the breaker reads its growth as liveness, and a session that
	// attaches to this run replays it instead of linting the tree twice. A run
	// that holds no slot leaves it nil.
	progress io.Writer
}

// Progress names the file this run copies every child's output to. Actions
// hands it the log of the job slot the run holds, and leaves it unset for a run
// that holds none.
func (r *Runner) Progress(writer io.Writer) { r.progress = writer }

// NewRunner loads the current toolchain and lint configuration and refuses a
// missing required executable, or a golangci-lint of another release than the
// one the repository pins, before any population query starts.
func NewRunner(ctx context.Context, root string) (*Runner, error) {
	if ctx == nil {
		return nil, errors.New("lint context is missing")
	}
	if root == "" {
		return nil, errors.New("lint checkout root is empty")
	}
	chain, err := gotoolchain.New(root)
	if err != nil {
		return nil, fmt.Errorf("derive lint toolchain: %w", err)
	}
	runner, err := newRunner(ctx, root, chain, realRunnerOps())
	if err != nil {
		return nil, err
	}
	runner.generated, err = job.PrepareLintYANGInputs(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("prepare built-in YANG for lint: %w", err)
	}
	return runner, nil
}

func newRunner(ctx context.Context, root string, chain gotoolchain.Toolchain, ops runnerOps) (*Runner, error) {
	if ctx == nil {
		return nil, errors.New("lint context is missing")
	}
	if root == "" {
		return nil, errors.New("lint checkout root is empty")
	}
	if ops.lookPath == nil || ops.capture == nil || ops.stream == nil {
		return nil, errors.New("lint process operations are incomplete")
	}
	if ops.inputSnapshot == nil {
		return nil, errors.New("lint input snapshot operation is missing")
	}
	if ops.inputChanges == nil {
		return nil, errors.New("lint input change operation is missing")
	}
	if ops.release == nil {
		return nil, errors.New("lint release check operation is missing")
	}
	for _, program := range []string{lintProgram, listProgram, trackedProgram} {
		if _, err := ops.lookPath(program); err != nil {
			return nil, fmt.Errorf("required lint tool %s is unavailable: %w", program, err)
		}
	}
	// A linter of another release than the one the repository pins answers,
	// and its answer differs from CI's, so the run refuses it here, before any
	// query, as it refuses a missing one. The refusal is returned whole: it
	// ends with the install line that fixes it.
	if err := ops.release(ctx, root); err != nil {
		return nil, err
	}
	config, err := os.ReadFile(filepath.Join(root, configName)) //nolint:gosec // the verifier reads its checkout configuration
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", configName, err)
	}
	tags, err := parseConfigTags(config)
	if err != nil {
		return nil, err
	}
	return &Runner{ctx: ctx, root: root, toolchain: chain, configTags: tags, config: config, ops: ops}, nil
}

func realRunnerOps() runnerOps {
	return runnerOps{
		lookPath:           exec.LookPath,
		capture:            captureCommand,
		stream:             streamCommand,
		release:            pinnedRelease,
		inputSnapshot:      snapshotLintInputs,
		inputChanges:       job.ChangedInputs,
		listWorkers:        lintPlanWorkers(),
		pruneScopedFlavors: true,
	}
}

// lintPlanWorkers chooses a bounded concurrency for the 20 independent
// `go list` planning queries: a quarter of the machine's cores, clamped to
// [2, 8], matching the lint runner's own quarter-machine CPU budget.
func lintPlanWorkers() int {
	return min(max(runtime.NumCPU()/4, 2), 8)
}

// snapshotLintInputs records what the lint label reads, before planning.
func snapshotLintInputs(root string) (job.InputSnapshot, error) {
	return job.SnapshotInputs(root, job.LintLabel)
}

func captureCommand(ctx context.Context, argv []string, dir string, environment []string) commandResult {
	if len(argv) == 0 {
		return commandResult{code: gaterun.CannotStart, err: errors.New("no command to capture")}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv is derived from the closed lint matrix
	cmd.Dir = dir
	cmd.Env = environment
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return commandResult{
		stdout: stdout.Bytes(),
		stderr: stderr.Bytes(),
		code:   processCode(err),
		err:    commandStartError(err),
	}
}

// streamCommand runs one lint child, streaming its output to the operator
// unchanged. watch, when non-nil, additionally receives that output so the stage
// can learn which files its findings name; it never alters what is printed.
func streamCommand(ctx context.Context, argv []string, dir string, environment []string, watch io.Writer) (int, error) {
	if len(argv) == 0 {
		return gaterun.CannotStart, errors.New("no lint command to run")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv is derived from the closed lint matrix
	cmd.Dir = dir
	cmd.Env = environment
	cmd.Stdin = os.Stdin
	cmd.Stdout = io.MultiWriter(os.Stdout, discardNil(watch))
	cmd.Stderr = io.MultiWriter(os.Stderr, discardNil(watch))
	err := cmd.Run()
	return processCode(err), commandStartError(err)
}

func processCode(err error) int {
	if err == nil {
		return 0
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return gaterun.ExitCode(exit)
	}
	return gaterun.CannotStart
}

func commandStartError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil
	}
	return err
}

// Plan derives the full-tree flavor package scope and tracked-file coverage
// answer.
func (r *Runner) Plan() (LintPlan, error) {
	return r.plan([]string{packageRoot}, true)
}

// planScope derives the same ordered matrix over the package patterns supplied
// by a scoped verify run. Coverage is meaningful only when that scope is
// exactly ./..., matching the former producer's explicit --scope ./... route.
// Checkout-relative directory patterns given without a leading "./" (such as
// "internal/le/spec/design" or "internal/le/spec/design/...") are normalized
// with "./" so go list treats them as checkout packages rather than stdlib
// import paths.
func (r *Runner) planScope(patterns []string) (LintPlan, error) {
	normalized := normalizeScopePatterns(r.root, patterns)
	reportCoverage := len(normalized) == 1 && normalized[0] == packageRoot
	return r.plan(normalized, reportCoverage)
}

func normalizeScopePatterns(root string, patterns []string) []string {
	if len(patterns) == 0 {
		return patterns
	}
	out := make([]string, len(patterns))
	for i, p := range patterns {
		out[i] = normalizeScopePattern(root, p)
	}
	return out
}

func normalizeScopePattern(root, p string) string {
	switch p {
	case "", ".", "...":
		return p
	}
	if strings.HasPrefix(p, "./") {
		return p
	}
	if strings.HasPrefix(p, "../") {
		return p
	}
	if strings.HasPrefix(p, "/") {
		return p
	}
	base := strings.TrimSuffix(p, "/...")
	if base == "" {
		return p
	}
	if strings.Contains(base, "...") {
		return p
	}
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(base)))
	if err != nil {
		return p
	}
	if !info.IsDir() {
		return p
	}
	var b textbuf.Buffer
	return b.Str("./").Str(p).String()
}

func (r *Runner) plan(patterns []string, reportCoverage bool) (LintPlan, error) {
	features := make([]string, 0, len(r.configTags))
	for _, tag := range r.configTags {
		if tag != tagZeCore {
			features = append(features, tag)
		}
	}
	flavors := flavorMatrix(features)
	passes := make([]PassPlan, 0, len(basePasses())+len(flavors))
	if len(patterns) == 0 {
		for _, flavor := range basePasses() {
			passes = append(passes, r.passPlan(flavor, nil, true))
		}
		for _, flavor := range flavors {
			passes = append(passes, r.passPlan(flavor, nil, true))
		}
		return LintPlan{Passes: passes}, nil
	}

	// A flavor can claim a package only because an earlier flavor did not
	// select its files. Check the run's own inputs at each observation
	// boundary so live edits cannot silently change that premise. The check
	// judges the population the queries so far have read, never the whole
	// checkout: another session's edit or commit outside it cannot change
	// this verdict, and refusing for it made a scoped lint unfinishable on a
	// shared checkout.
	start, err := r.ops.inputSnapshot(r.root)
	if err != nil {
		return LintPlan{}, fmt.Errorf("measure lint inputs before planning: %w", err)
	}
	if err := r.generated.CheckSnapshot(start); err != nil {
		return LintPlan{}, err
	}
	config, err := os.ReadFile(filepath.Join(r.root, configName)) //nolint:gosec // the planner rereads its checkout configuration
	if err != nil {
		return LintPlan{}, fmt.Errorf("read lint configuration before planning: %w", err)
	}
	if !bytes.Equal(config, r.config) {
		return LintPlan{}, errors.New("lint inputs changed before planning: configuration differs from the loaded tags; rerun with a new runner")
	}
	inputs := &planInputs{start: start, population: newLintPopulation(patterns)}
	seen := make(map[string]bool)
	base := basePasses()
	switch {
	case r.shouldPruneScoped(reportCoverage, inputs):
		scopedPasses, err := r.planScopedPasses(base, flavors, patterns, inputs, seen)
		if err != nil {
			return LintPlan{}, err
		}
		passes = append(passes, scopedPasses...)
	case r.ops.listWorkers > 1:
		allFlavors := make([]Flavor, 0, len(base)+len(flavors))
		allFlavors = append(allFlavors, base...)
		allFlavors = append(allFlavors, flavors...)
		results := r.queryFlavorsParallel(allFlavors, patterns)
		for index, flavor := range allFlavors {
			res := results[index]
			inputs.population.add(res.read)
			if inputErr := r.checkPlanningInputs(inputs, flavor.Name); inputErr != nil {
				return LintPlan{}, errors.Join(res.err, inputErr)
			}
			if res.err != nil {
				return LintPlan{}, res.err
			}
			if len(res.packages) == 0 {
				return LintPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
			}
			if len(res.files) == 0 {
				return LintPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
			}
			if index < len(base) {
				for path := range res.files {
					seen[path] = true
				}
				passes = append(passes, r.passPlan(flavor, patterns, false))
				continue
			}
			scope := unclaimedPackages(res.packages, seen)
			for path := range res.files {
				seen[path] = true
			}
			passes = append(passes, r.passPlan(flavor, scope, len(scope) == 0))
		}
	default:
		for _, flavor := range base {
			packages, files, read, err := r.goList(flavor, patterns)
			inputs.population.add(read)
			if inputErr := r.checkPlanningInputs(inputs, flavor.Name); inputErr != nil {
				return LintPlan{}, errors.Join(err, inputErr)
			}
			if err != nil {
				return LintPlan{}, err
			}
			if len(packages) == 0 || len(files) == 0 {
				return LintPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
			}
			for path := range files {
				seen[path] = true
			}
			passes = append(passes, r.passPlan(flavor, patterns, false))
		}

		for _, flavor := range flavors {
			packages, files, read, err := r.goList(flavor, patterns)
			inputs.population.add(read)
			if inputErr := r.checkPlanningInputs(inputs, flavor.Name); inputErr != nil {
				return LintPlan{}, errors.Join(err, inputErr)
			}
			if err != nil {
				return LintPlan{}, err
			}
			if len(packages) == 0 || len(files) == 0 {
				return LintPlan{}, fmt.Errorf("lint flavor %s selected an empty package population", flavor.Name)
			}
			scope := unclaimedPackages(packages, seen)
			for path := range files {
				seen[path] = true
			}
			passes = append(passes, r.passPlan(flavor, scope, len(scope) == 0))
		}
	}

	var coverage population.Coverage
	if reportCoverage {
		var err error
		coverage, err = r.coverage(seen, linuxArches(slices.Concat(base, flavors)))
		if inputErr := r.checkPlanningInputs(inputs, "tracked-file coverage"); inputErr != nil {
			return LintPlan{}, errors.Join(err, inputErr)
		}
		if err != nil {
			return LintPlan{}, err
		}
	}
	plan := LintPlan{
		Passes:         passes,
		Coverage:       coverage,
		TaglessConfig:  filepath.Join(r.root, filepath.FromSlash(taglessDir), taglessName+taglessSuffix()+".yml"),
		reportCoverage: reportCoverage,
		configContents: slices.Clone(r.config),
		inputs:         inputs,
	}
	for index := range plan.Passes {
		if len(plan.Passes[index].TagsDropped) == 0 || plan.Passes[index].Skipped {
			continue
		}
		plan.NeedsTagless = true
		plan.Passes[index].Command = replaceConfigPath(plan.Passes[index].Command, plan.TaglessConfig)
	}
	return plan, nil
}

// taglessSuffix returns a per-process suffix for derived tagless config paths.
// It is computed once so repeated plans inside one process stay identical, and
// carries random bytes so two sandboxed processes sharing a PID do not collide.
var (
	taglessSuffixOnce sync.Once
	taglessSuffixVal  string
)

func taglessSuffix() string {
	taglessSuffixOnce.Do(func() {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			panic("BUG: golint: read random bytes for tagless config suffix: " + err.Error())
		}
		taglessSuffixVal = strconv.Itoa(os.Getpid()) + "-" + hex.EncodeToString(b[:])
	})
	return taglessSuffixVal
}

// checkPlanningInputs refuses when a path the plan's population reaches has
// changed since the snapshot taken before its first query, naming the path so
// the operator can see whose edit it was.
func (r *Runner) checkPlanningInputs(inputs *planInputs, after string) error {
	changed, err := r.ops.inputChanges(r.root, inputs.start, inputs.population.reaches)
	if err != nil {
		return fmt.Errorf("measure lint inputs after %s during planning: %w", after, err)
	}
	if len(changed) == 0 {
		return nil
	}
	var text textbuf.Buffer
	text.Reset().Str("lint inputs changed during planning after ").Str(after).Str(": ").Str(changed[0].Path)
	if len(changed) > 1 {
		text.Str(" and ").Int(int64(len(changed) - 1)).Str(" more")
	}
	text.Str(" changed, and this run lints or depends on it; no plan was produced;" +
		" rerun when edits to the linted packages and their dependencies have stopped")
	return errors.New(text.String())
}

// flavorQueryResult holds one flavor's goList output so parallel workers write
// disjoint slice slots and reduction stays in deterministic flavor order.
type flavorQueryResult struct {
	packages map[string]map[string]bool
	files    map[string]bool
	read     queryInputs
	err      error
}

// queryFlavorsParallel runs goList across flavors with up to r.ops.listWorkers
// concurrent workers. Each worker writes only its own result slot.
func (r *Runner) queryFlavorsParallel(flavors []Flavor, patterns []string) []flavorQueryResult {
	results := make([]flavorQueryResult, len(flavors))
	workers := min(r.ops.listWorkers, len(flavors))
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go r.runFlavorWorker(flavors, patterns, &next, results, &wg)
	}
	wg.Wait()
	return results
}

// runFlavorWorker claims flavor indices from next until exhausted and stores
// each goList result in its disjoint results slot before signaling wg.
func (r *Runner) runFlavorWorker(flavors []Flavor, patterns []string, next *atomic.Int64, results []flavorQueryResult, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		index := int(next.Add(1) - 1)
		if index >= len(flavors) {
			return
		}
		packages, files, read, err := r.goList(flavors[index], patterns)
		results[index] = flavorQueryResult{packages: packages, files: files, read: read, err: err}
	}
}

// unclaimedPackages returns the sorted package directories holding at least one
// file no earlier flavor already selected. A flavor lints only unclaimed files
// rather than type-checking every shared file under each GOOS (./le go
// vet-platforms checks cross-platform compilation).
func unclaimedPackages(packages map[string]map[string]bool, seen map[string]bool) []string {
	scope := make([]string, 0, len(packages))
	for name, selected := range packages {
		for path := range selected {
			if !seen[path] {
				scope = append(scope, name)
				break
			}
		}
	}
	slices.Sort(scope)
	return scope
}

// goList answers one flavor's population: the authored files of each listed
// package by directory, the same files as one set, and what the query read
// inside the checkout (queryInputs: every compiler input, the dependency
// closure included, the linted and dependency directories, the embed trees).
func (r *Runner) goList(flavor Flavor, patterns []string) (map[string]map[string]bool, map[string]bool, queryInputs, error) {
	tags := r.effectiveTags(flavor)
	argv := make([]string, 0, 8+len(patterns))
	argv = append(argv, "go", "list", "-e", "-deps", "-test", "-tags", strings.Join(tags, " "), listFormat)
	argv = append(argv, patterns...)
	environment := r.toolchain.Environment(gotoolchain.EnvOptions{
		MemLimit: true,
		GOOS:     flavor.GOOS,
		GOARCH:   flavor.GOARCH,
	})
	result := r.ops.capture(r.ctx, argv, r.root, environment)
	if result.err != nil {
		return nil, nil, queryInputs{}, fmt.Errorf("run go list for lint flavor %s: %w", flavor.Name, result.err)
	}
	if len(bytes.TrimSpace(result.stdout)) == 0 {
		detail := strings.TrimSpace(string(result.stderr))
		if detail == "" {
			detail = "no output"
		}
		return nil, nil, queryInputs{}, fmt.Errorf("go list for lint flavor %s returned code %d with %s", flavor.Name, result.code, detail)
	}

	var listed []listedPackage
	decoder := json.NewDecoder(bytes.NewReader(result.stdout))
	for {
		var pkg listedPackage
		if err := decoder.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, nil, queryInputs{}, fmt.Errorf("decode go list for lint flavor %s: %w", flavor.Name, err)
		}
		listed = append(listed, pkg)
	}
	// Go names a generated test binary <tested import path>.test and gives it
	// the tested package's directory. Match the actual selected test owner,
	// not a path suffix or cache location that an authored package can share.
	testMainDirs := make(map[string]string)
	for index := range listed {
		pkg := &listed[index]
		if !pkg.DepOnly && pkg.ForTest == "" && len(pkg.TestGoFiles)+len(pkg.XTestGoFiles) > 0 {
			testMainDirs[pkg.ImportPath+".test"] = pkg.Dir
		}
	}

	root, err := filepath.Abs(r.root)
	if err != nil {
		return nil, nil, queryInputs{}, fmt.Errorf("resolve lint root: %w", err)
	}
	root = filepath.Clean(root)
	// When root sits under a symlinked parent (such as macOS /var/folders ->
	// /private/var/folders), go list reports pkg.Dir under the resolved path.
	// If EvalSymlinks fails, resolvedRoot stays empty and job.CheckLintInputs
	// below still fails closed on the unresolvable checkout root.
	var resolvedRoot string
	if evaluated, evalErr := filepath.EvalSymlinks(root); evalErr == nil {
		resolvedRoot = filepath.Clean(evaluated)
	}
	packages := make(map[string]map[string]bool)
	files := make(map[string]bool)
	read := newQueryInputs()
	for index := range listed {
		pkg := &listed[index]
		if directory, ok := testMainDirs[pkg.ImportPath]; ok && pkg.Name == "main" && pkg.ForTest == "" && !pkg.DepOnly && pkg.Dir == directory {
			// This compiler-generated harness is not an authored checkout input.
			// Its real dependency packages remain in listed and are checked below.
			continue
		}
		direct := !pkg.DepOnly && pkg.ForTest == ""
		if dir, inside := canonicalRootMatch(root, resolvedRoot, pkg.Dir); inside {
			read.addPackage(dir, direct, pkg.EmbedPatterns)
		}
		addSources := func(names []string, authored bool) {
			for _, name := range names {
				path := name
				if !filepath.IsAbs(path) {
					path = filepath.Join(pkg.Dir, path)
				}
				path = filepath.Clean(path)
				relative, inside := canonicalRootMatch(root, resolvedRoot, path)
				if !inside {
					continue
				}
				if relative == "." {
					continue
				}
				read.files[relative] = true
				if !authored {
					continue
				}
				directory := filepath.ToSlash(filepath.Dir(relative))
				if directory == "." {
					directory = ""
				}
				if packages[directory] == nil {
					packages[directory] = make(map[string]bool)
				}
				packages[directory][relative] = true
				files[relative] = true
			}
		}
		addSources(pkg.GoFiles, direct)
		addSources(pkg.CgoFiles, direct)
		addSources(pkg.InvalidGoFiles, false)
		addSources(pkg.EmbedFiles, false)
		if direct {
			addSources(pkg.TestGoFiles, true)
			addSources(pkg.XTestGoFiles, true)
		}
	}
	if err := job.CheckLintInputs(root, read.files, r.generated); err != nil {
		return nil, nil, read, fmt.Errorf("lint flavor %s: %w", flavor.Name, err)
	}
	if len(packages) == 0 {
		return nil, nil, read, fmt.Errorf("go list for lint flavor %s returned no files inside the checkout", flavor.Name)
	}
	return packages, files, read, nil
}

// canonicalRootMatch returns the slash-form path of absPath relative to root
// when absPath lies inside the checkout. It checks root lexically first so
// paths already under root preserve their lexical form, and falls back to
// resolvedRoot only when root sits under a symlinked parent directory (such as
// macOS /var/folders -> /private/var/folders) and go list reported pkg.Dir
// under the resolved path.
func canonicalRootMatch(root, resolvedRoot, absPath string) (string, bool) {
	if !filepath.IsAbs(absPath) {
		return "", false
	}
	if relative, inside := checkoutDir(root, absPath); inside {
		return relative, true
	}
	if resolvedRoot == "" {
		return "", false
	}
	if resolvedRoot == root {
		return "", false
	}
	return checkoutDir(resolvedRoot, absPath)
}

func (r *Runner) effectiveTags(flavor Flavor) []string {
	dropped := make(map[string]bool, len(flavor.Without))
	for _, tag := range flavor.Without {
		dropped[tag] = true
	}
	tags := make([]string, 0, len(r.configTags)+len(flavor.Tags))
	for _, tag := range r.configTags {
		if !dropped[tag] {
			tags = append(tags, tag)
		}
	}
	return append(tags, flavor.Tags...)
}

func (r *Runner) passPlan(flavor Flavor, scope []string, skipped bool) PassPlan {
	plan := PassPlan{
		Name:        flavor.Name,
		GOOS:        flavor.GOOS,
		GOARCH:      flavor.GOARCH,
		TagsAdded:   slices.Clone(flavor.Tags),
		TagsDropped: slices.Clone(flavor.Without),
		Skipped:     skipped,
		Environment: r.toolchain.Environment(gotoolchain.EnvOptions{
			MemLimit: true,
			GOOS:     flavor.GOOS,
			GOARCH:   flavor.GOARCH,
		}),
	}
	if skipped {
		return plan
	}
	plan.Packages = make([]string, len(scope))
	var packageText textbuf.Buffer
	for index, name := range scope {
		first, _, _ := strings.Cut(name, "/")
		if strings.HasPrefix(name, "./") || name == "." || strings.Contains(first, ".") {
			plan.Packages[index] = name
		} else {
			plan.Packages[index] = packageText.Reset().Str("./").Str(name).String()
		}
	}
	plan.Command = []string{lintProgram, "run", "-j", strconv.Itoa(r.toolchain.LintJobs), allowParallel}
	if len(flavor.Without) != 0 {
		plan.Command = append(plan.Command, "-c", "")
	}
	tags := flavor.Tags
	if len(flavor.Without) != 0 {
		tags = r.effectiveTags(flavor)
	}
	if len(tags) != 0 {
		plan.Command = append(plan.Command, "--build-tags", strings.Join(tags, ","))
	}
	plan.Command = append(plan.Command, plan.Packages...)
	return plan
}

func replaceConfigPath(argv []string, path string) []string {
	answer := slices.Clone(argv)
	for index := 0; index+1 < len(answer); index++ {
		if answer[index] == "-c" {
			answer[index+1] = path
			break
		}
	}
	return answer
}

// coverage judges the tracked files a Linux build of the matrix can select
// against the files the passes walked. arches is every architecture a Linux
// pass builds for (linuxArches).
func (r *Runner) coverage(seen map[string]bool, arches []string) (population.Coverage, error) {
	tracked, err := r.population()
	if err != nil {
		return population.Coverage{}, err
	}
	err = r.dropNonLinux(tracked, seen, arches)
	if err != nil {
		return population.Coverage{}, err
	}
	claim := population.Claim{
		Subject:         "lint tracked Go",
		Population:      tracked,
		Walked:          seen,
		Excused:         residue,
		UnexcusedReason: "NOT COVERED BY ANY PASS",
	}
	return claim.Assess()
}

// dropNonLinux removes from tracked every file no pass walked that no Linux
// build for arches could select. Production is Linux and no other system is a
// release target, so the lint owes no pass for such a file. A file a Linux
// build could select stays, and the claim names it when nothing linted it.
func (r *Runner) dropNonLinux(tracked, seen map[string]bool, arches []string) error {
	for path := range tracked {
		if seen[path] {
			continue
		}
		text, err := buildConstraint(filepath.Join(r.root, filepath.FromSlash(path)))
		if err != nil {
			return fmt.Errorf("read build constraint for %s: %w", path, err)
		}
		selectable, err := linuxSelectable(path, text, arches)
		if err != nil {
			return err
		}
		if !selectable {
			delete(tracked, path)
		}
	}
	return nil
}

func (r *Runner) population() (map[string]bool, error) {
	argv := []string{"git", "ls-files", "-z", "--", "*.go"}
	result := r.ops.capture(r.ctx, argv, r.root, r.toolchain.Environment(gotoolchain.EnvOptions{MemLimit: true}))
	if result.err != nil {
		return nil, fmt.Errorf("enumerate tracked Go files: %w", result.err)
	}
	if result.code != 0 {
		return nil, fmt.Errorf("enumerate tracked Go files: git exited %d: %s", result.code, strings.TrimSpace(string(result.stderr)))
	}
	paths := bytes.Split(result.stdout, []byte{0})
	tracked := make(map[string]bool, len(paths))
	for _, raw := range paths {
		path := filepath.ToSlash(string(raw))
		if path == "" {
			continue
		}
		if strings.HasPrefix(path, "vendor/") {
			continue
		}
		if strings.HasPrefix(path, "third_party/gokrazy/modcache/") {
			continue
		}
		// A testdata directory is invisible to the Go tool by convention, so
		// `go list` never reaches it and no flavor can ever select it. It also
		// holds files that are deliberately unparseable, which a pass that did
		// load them would die on. Counting it as blind asks for a flavor that
		// cannot exist. Every other tree walker in internal/le skips the same
		// segment by the same name.
		if testdataSegment(path) {
			continue
		}
		full := filepath.Join(r.root, filepath.FromSlash(path))
		if _, err := os.Stat(full); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read tracked Go file %s: %w", path, err)
		}
		constraint, err := buildConstraint(full)
		if err != nil {
			return nil, fmt.Errorf("read build constraint for %s: %w", path, err)
		}
		if ignoreConstraint.MatchString(constraint) {
			continue
		}
		tracked[path] = true
	}
	return tracked, nil
}

// testdataSegment reports whether a slash-separated repository path has a
// testdata directory anywhere along it. The path is tracked-file relative, so
// the walk is bounded by the depth git reported.
func testdataSegment(path string) bool {
	return slices.Contains(strings.Split(path, "/"), "testdata")
}

func buildConstraint(path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // path belongs to the tracked checkout population
	if err != nil {
		return "", err
	}
	defer file.Close() //nolint:errcheck // a read-only file has no buffered writes to lose
	head, err := io.ReadAll(io.LimitReader(file, 4096))
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(head), "\n") {
		if constraint, ok := strings.CutPrefix(line, "//go:build "); ok {
			return strings.TrimSpace(constraint), nil
		}
	}
	return "", nil
}

func parseConfigTags(config []byte) ([]string, error) {
	tags := make([]string, 0)
	inside := false
	hasCore := false
	scanner := bufio.NewScanner(bytes.NewReader(config))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "  build-tags:" {
			inside = true
			continue
		}
		if !inside {
			continue
		}
		if !strings.HasPrefix(line, "    - ") {
			break
		}
		tag := strings.TrimSpace(strings.TrimPrefix(line, "    - "))
		if tag == "" {
			return nil, errors.New(".golangci.yml contains an empty build tag")
		}
		if tag == tagZeCore {
			hasCore = true
		}
		tags = append(tags, tag)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("parse .golangci.yml build tags: %w", err)
	}
	if len(tags) == 0 {
		return nil, errors.New(".golangci.yml declares no build tags")
	}
	if !hasCore {
		return nil, errors.New(".golangci.yml build tags omit ze_core")
	}
	return tags, nil
}

// deriveTaglessConfig rewrites the checkout configuration for the flavors that
// drop build tags. The derived copy is written under taglessDir rather than
// beside the original, so every location the configuration states about itself
// has to be restated absolutely. Two do. `relative-path-mode: gitroot` fixes
// the paths golangci-lint reports, and configDir fixes the paths it reads:
// golangci-lint expands `${config-path}` to the directory holding the config it
// loaded, which for the copy is taglessDir. Left alone, the ruleguard rules
// file resolves under taglessDir, is not there, and gocritic fails to
// initialize. `failOn: all` then takes the whole goanalysis_metalinter pass
// down, so those flavors lint with no gocritic at all.
func deriveTaglessConfig(config []byte, configDir string) ([]byte, error) {
	var output textbuf.Buffer
	output.Reset()
	dropping := false
	foundRun := false
	scanner := bufio.NewScanner(bytes.NewReader(config))
	for scanner.Scan() {
		line := strings.ReplaceAll(scanner.Text(), configPathPlaceholder, configDir)
		if line == "  build-tags:" {
			dropping = true
			continue
		}
		if dropping && strings.HasPrefix(line, "    - ") {
			continue
		}
		dropping = false
		output.Str(line).Byte('\n')
		if line == "run:" {
			foundRun = true
			output.Str("  relative-path-mode: gitroot\n")
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("derive tagless lint config: %w", err)
	}
	if !foundRun {
		return nil, errors.New(".golangci.yml has no run section for relative-path-mode")
	}
	return []byte(output.String()), nil
}

// Run executes the full-tree matrix and returns the first failure code. Empty
// flavor scopes are recorded as skipped and never handed to golangci-lint.
func (r *Runner) Run() (Report, int) {
	return r.runPlan(r.Plan())
}

// runScope executes the matrix over exactly the supplied package patterns.
func (r *Runner) runScope(patterns []string) (Report, int) {
	return r.runPlan(r.planScope(patterns))
}

func (r *Runner) runPlan(plan LintPlan, err error) (Report, int) {
	if err != nil {
		report := Report{Code: cannotPlan, Error: err.Error()}
		if writeErr := writeLintf(os.Stderr, "lint: %v\n", err); writeErr != nil {
			recordLintOutputError(&report, "write planning diagnostic", writeErr)
		}
		return report, report.Code
	}
	return r.execute(plan)
}

func (r *Runner) execute(plan LintPlan) (Report, int) {

	// Collects the files the children's findings name, so a red can be charged
	// to the commits that touch them rather than to every commit in the checkout.
	collector := newPathCollector()
	// The collector reads the file names out of the child output. When this run
	// holds a job slot, that same output is also the record the slot owes:
	// its arrival is the liveness the breaker reads, and its findings are what
	// an attaching session replays in place of a second lint.
	watch := io.Writer(collector)
	if r.progress != nil {
		watch = io.MultiWriter(collector, r.progress)
	}
	report := Report{Passes: make([]PassResult, 0, len(plan.Passes)), Coverage: plan.Coverage}
	reportCoverage := plan.reportCoverage ||
		plan.Coverage.Population != 0 ||
		plan.Coverage.Walked != 0 ||
		len(plan.Coverage.Blind) != 0 ||
		len(plan.Coverage.Unexcused) != 0 ||
		len(plan.Coverage.Healed) != 0 ||
		plan.Coverage.Code != 0
	var errorText textbuf.Buffer
	if plan.NeedsTagless {
		derived, err := deriveTaglessConfig(plan.configContents, r.root)
		if err != nil {
			report.Code, report.Error = cannotPlan, err.Error()
			if writeErr := writeLintf(os.Stderr, "lint: %v\n", err); writeErr != nil {
				recordLintOutputError(&report, "write tagless-config diagnostic", writeErr)
			}
			return report, report.Code
		}
		if err := os.MkdirAll(filepath.Dir(plan.TaglessConfig), 0o750); err != nil {
			report.Code, report.Error = cannotPlan, errorText.Reset().Str("create lint config directory: ").Err(err).String()
			if writeErr := writeLintf(os.Stderr, "lint: %s\n", report.Error); writeErr != nil {
				recordLintOutputError(&report, "write tagless-directory diagnostic", writeErr)
			}
			return report, report.Code
		}
		if err := os.WriteFile(plan.TaglessConfig, derived, 0o600); err != nil {
			report.Code, report.Error = cannotPlan, errorText.Reset().Str("write tagless lint config: ").Err(err).String()
			if writeErr := writeLintf(os.Stderr, "lint: %s\n", report.Error); writeErr != nil {
				recordLintOutputError(&report, "write tagless-config diagnostic", writeErr)
			}
			return report, report.Code
		}
	}

	var flavorFailures []string
	var incompletePasses []string
	outputReady := true
	for index := range plan.Passes {
		pass := &plan.Passes[index]
		result := PassResult{PassPlan: *pass}
		if pass.Skipped {
			report.Passes = append(report.Passes, result)
			continue
		}
		if err := announcePass(pass); err != nil {
			result.Code = cannotPlan
			result.Error = errorText.Reset().Str("write lint progress: ").Err(err).String()
			report.Passes = append(report.Passes, result)
			recordLintOutputError(&report, "write lint progress", err)
			outputReady = false
			break
		}
		code, runErr := r.ops.stream(r.ctx, pass.Command, r.root, pass.Environment, watch)
		result.Code = code
		if code != 0 && report.Code == 0 {
			report.Code = code
		}
		incomplete := passIncomplete(code, runErr)
		if incomplete != "" {
			// A pass that did not complete collected no findings, so its silence
			// is not a clean result. It is named apart from findings, and it is
			// named for the host passes too, because nothing else would say it.
			result.Error = incomplete
			incompletePasses = append(incompletePasses, pass.Name)
			if writeErr := writeLintf(os.Stderr, "lint: %s did not complete: %s\n", pass.Name, incomplete); writeErr != nil {
				recordLintOutputError(&report, "write child-start diagnostic", writeErr)
				outputReady = false
			}
		}
		if code == lintFindings && incomplete == "" && pass.Name != passHost && pass.Name != passLinuxIntegration {
			flavorFailures = append(flavorFailures, pass.Name)
		}
		report.Passes = append(report.Passes, result)
		if !outputReady {
			break
		}
	}

	if outputReady && reportCoverage {
		if err := renderCoverage(plan.Coverage); err != nil {
			recordLintOutputError(&report, "write lint coverage", err)
			outputReady = false
		}
	}
	if reportCoverage && plan.Coverage.Code != 0 && report.Code == 0 {
		report.Code = plan.Coverage.Code
	}
	if outputReady && len(flavorFailures) != 0 {
		if err := writeLintf(os.Stderr, "lint_flavors: findings in: %s\n", strings.Join(flavorFailures, ", ")); err != nil {
			recordLintOutputError(&report, "write flavor-failure diagnostic", err)
			outputReady = false
		}
	}
	if outputReady && len(incompletePasses) != 0 {
		if err := writeLintf(os.Stderr, "lint: %d pass(es) did not complete and linted nothing: %s. Fix the cause printed above and rerun ./le go lint run.\n", len(incompletePasses), strings.Join(incompletePasses, ", ")); err != nil {
			recordLintOutputError(&report, "write incomplete-pass diagnostic", err)
			outputReady = false
		}
	}
	report.FailingPaths = collector.paths()
	if plan.NeedsTagless {
		if err := os.Remove(plan.TaglessConfig); err != nil {
			report.Error = errorText.Reset().Str("remove tagless lint config: ").Err(err).String()
			if report.Code == 0 {
				report.Code = cannotPlan
			}
			if outputReady {
				if writeErr := writeLintf(os.Stderr, "lint: %s\n", report.Error); writeErr != nil {
					recordLintOutputError(&report, "write tagless-cleanup diagnostic", writeErr)
				}
			}
		}
	}
	return report, report.Code
}

// passIncomplete names why a lint child produced no verdict, and answers ""
// when it ran to the end. golangci-lint exits lintFindings when it reported
// findings; every other non-zero code (a failed package load, such as `go`
// missing from PATH, a timeout, a bad configuration) means it stopped before
// linting, as does a child that never started.
func passIncomplete(code int, runErr error) string {
	if runErr != nil {
		var text textbuf.Buffer
		return text.Str("could not start: ").Err(runErr).String()
	}
	if code == 0 {
		return ""
	}
	if code == lintFindings {
		return ""
	}
	var text textbuf.Buffer
	return text.Str("golangci-lint exited ").Int(int64(code)).Str(" without reporting findings").String()
}

func announcePass(pass *PassPlan) error {
	switch pass.Name {
	case passHost:
		return writeLintf(os.Stdout, "Running ze linter...\n")
	case passLinuxIntegration:
		return writeLintf(os.Stdout, "Running ze linter (GOOS=linux, integration tag)...\n")
	default:
		goos := pass.GOOS
		if goos == "" {
			goos = goosHost
		}
		var targetText textbuf.Buffer
		targetText.Str("GOOS=").Str(goos)
		if pass.GOARCH != "" {
			targetText.Str(" GOARCH=").Str(pass.GOARCH)
		}
		target := targetText.String()
		added := strings.Join(pass.TagsAdded, ",")
		if added == "" {
			added = "none"
		}
		removed := strings.Join(pass.TagsDropped, ",")
		if removed == "" {
			removed = "none"
		}
		return writeLintf(
			os.Stdout,
			"Running ze linter (%s: %s, tags add %s drop %s, %d packages)...\n",
			pass.Name, target, added, removed, len(pass.Packages),
		)
	}
}

func renderCoverage(coverage population.Coverage) error {
	for _, blind := range coverage.Blind {
		if err := writeLintf(os.Stdout, "  %s: %s\n", blind.Member, blind.Reason); err != nil {
			return err
		}
	}
	if len(coverage.Unexcused) != 0 {
		return writeLintf(os.Stderr, "lint_flavors: %d tracked Go file(s) are linted by nothing. Add the flavor that selects them, or state the reason in RESIDUE (internal/le/go/lint/verifylint.go).\n", len(coverage.Unexcused))
	}
	if len(coverage.Healed) != 0 {
		return writeLintf(os.Stderr, "lint_flavors: %d RESIDUE entr(y|ies) are now linted: %s. Delete the entry -- a stated remainder that is no longer a remainder hides the next one.\n", len(coverage.Healed), strings.Join(coverage.Healed, ", "))
	}
	return writeLintf(os.Stdout, "lint_flavors: every tracked Go file is linted, except the %d stated above.\n", len(coverage.Blind))
}

func writeLintf(writer io.Writer, format string, arguments ...any) error {
	output := fmt.Appendf(nil, format, arguments...)
	_, err := writer.Write(output)
	return err
}

func recordLintOutputError(report *Report, operation string, err error) {
	outputErr := fmt.Errorf("%s: %w", operation, err)
	if report.Error == "" {
		report.Error = outputErr.Error()
	} else {
		report.Error = errors.Join(errors.New(report.Error), outputErr).Error()
	}
	if report.Code == 0 {
		report.Code = cannotPlan
	}
}
