// Design: docs/architecture/testing/ci-format.md — test runner framework
// Detail: runner_exec.go — test execution and process orchestration
// Detail: runner_validate.go — result validation (JSON, logging, HTTP)
// Detail: runner_output.go — output capture, saving, and parsing
// Related: timing.go — timing baseline persistence and slow detection

package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	"github.com/ze-software/ze/internal/test/sessionpath"
)

var logger = slogutil.LazyLogger("test.runner")

// envTypeString is the env registry's name for a free-text value.
const envTypeString = "string"

// envTypeBool is the env registry's name for a true/false value.
const envTypeBool = "bool"

// Test-runner env vars (also read by internal/test/cli, which imports this package).
var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.tags", Type: envTypeString, Description: "Extra Go build tags for test builds (comma or space separated)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bin", Type: envTypeString, Description: "Pre-built ze binary path for the test runner (absolute or repo-relative)"})
)

// The variable that skips the runner's `ze` build. It has one spelling:
// nothing registers or reads the `ze.` spelling that Phase 3 of
// spec-le-subject-first-command-tree retired.
const (
	KeyNoBuild = "le.test.no.build"
	// EnvNoBuild is the spelling a parent process writes for a child.
	EnvNoBuild = "LE_TEST_NO_BUILD"
)

var _ = env.MustRegister(env.EnvEntry{Key: KeyNoBuild, Type: envTypeBool, Description: "Skip the in-process go build of ze and require a pre-built ze"})

// NoBuild answers whether the runner skips its `ze` build and uses a pre-built
// ze (le.test.no.build).
func NoBuild() bool {
	return env.IsEnabled(KeyNoBuild)
}

// binNameZe is the daemon under test, the one binary the runner builds.
const binNameZe = "ze"

// TestPluginBuildTag enables internal/test/plugins for functional-test DUTs.
const TestPluginBuildTag = "zetest"

// featureGatesFile is the feature-gate manifest (repo-relative): the single
// source of truth for compile-out-able features, written by
// `./le repo feature-tags update`. See ai/rules/plugins.md.
const featureGatesFile = "feature-gates.txt"

// TestBuildTags returns ZE_TAGS plus the tags for functional test builds.
// ze_core + ze_distro provide the full ze command surface. ze_setup adds
// the provision plugin (install remote) and appliance tooling. zetest adds
// test-only plugins on top. The default-on per-feature compile-out tags
// (ze_lg, ze_ssh, ze_web, ...) are read from feature-gates.txt so the
// functional-test ze binary exercises the same feature set as the native Go
// builders without a hand-maintained list. See plan/spec-feature-gate-0-umbrella.md.
func TestBuildTags() (string, error) {
	gates, err := featureGateTags()
	if err != nil {
		return "", err
	}

	tags := zeTagsFromEnv()
	tags = append(tags, TestPluginBuildTag, "ze_core", "ze_distro", "ze_setup")
	tags = append(tags, gates...)
	return textbuf.Join(tags, ","), nil
}

// zeTagsFromEnv splits the ze.tags knob (comma or whitespace separated) into
// individual build tags.
func zeTagsFromEnv() []string {
	return strings.FieldsFunc(env.Get("ze.tags"), func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
}

// featureGateTags answers the default-on feature tags, through the one reader of
// feature-gates.txt.
//
// An unreadable manifest is an ERROR rather than an empty list. The empty list
// builds a DUT with every gated feature compiled out. That binary answers a
// test about ze_web or ze_bgp with "unknown top-level keyword", which reads as
// a defect in the feature rather than in the build.
func featureGateTags() ([]string, error) {
	root, ok := findRepoRoot()
	if !ok {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("no checkout found above the working directory, so ").
			Str(featureGatesFile).Str(" cannot be read").String())
	}
	return repofeaturetags.DaemonTags(root)
}

// findRepoRoot walks up from the working directory to the module root (the dir
// holding go.mod). Test binaries run inside the module, so this resolves the
// repo root regardless of which package the calling test lives in.
func findRepoRoot() (string, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// RunOptions configures test execution.
type RunOptions struct {
	Timeout     time.Duration
	Parallel    int
	Verbose     bool
	DebugNicks  []string
	Quiet       bool
	SaveDir     string
	SkipTimings bool // skip timing recording (set during stress mode)
}

// Runner executes encoding tests.
type Runner struct {
	tests   *EncodingTests
	baseDir string
	tmpDir  string
	zePath  string
	// readDUTBuildInfo is set only by metadata-boundary tests. Nil selects
	// debug/buildinfo.ReadFile on this run's final zePath.
	readDUTBuildInfo func(string) (*debug.BuildInfo, error)
	lePath           string // this process's own le, which answers every harness command
	display          *Display
	report           *Report
	colors           *Colors
	timings          Timings // rolling timing baseline

	// observeProcessExit replaces the kernel observation in lifecycle fault tests.
	// Nil uses beforeReap. Set before running tests; never changed during a run.
	observeProcessExit func(*ownedProcess) error

	// concurrency is the resolved number of tests run in parallel for the
	// current Run. Set at the top of Run; read by runTest to decide whether to
	// apply ParallelTimeoutHeadroom. Zero outside a Run.
	concurrency int

	// binShimDir holds the bare names a child resolves on PATH: symlinks for
	// ze and le, and shell shims for the retired harness names. It is what goes on a test child's PATH; see
	// setupBinShims for why the binaries' own directory must not.
	binShimDir string

	// staleSource answers the stale-build check from the checkout (stale.go);
	// a test replaces it. stale is what Build found to say, nil for nothing,
	// and Run prints it. invocation is the words le was given, which the
	// notice repeats after `./le --name session`.
	staleSource staleSource
	stale       *staleCheck
	invocation  []string
	verdict     RunVerdict
}

// NewRunner creates a test runner.
func NewRunner(tests *EncodingTests, baseDir string) (*Runner, error) {
	// Root this run's scratch in the session's own directory when an AI session
	// is active, so the working dirs, configs and sockets a suite leaves behind
	// are attributable and go with that session's directory when the operator
	// removes it, instead of accumulating as unowned $TMPDIR/ze-functional-*
	// dirs. They do not "die with the session": nothing under tmp/session/ is
	// removed automatically, and `./le session clean` removes directories whose
	// owners are provably gone. EnsureScratchRoot returns "" when no
	// session is active, which is exactly what MkdirTemp reads as "use the
	// system temp dir" -- so a human or CI run is unchanged.
	tmpDir, err := os.MkdirTemp(sessionpath.EnsureScratchRoot(baseDir), "ze-functional-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}

	colors := NewColors()
	// Off-session this is <baseDir>/bin, as before. Under a session it is that
	// session's private bin/, so a direct `le test <suite>` run (the chaos
	// targets, ad-hoc runs, ZE_TEST_CANONICAL=1) can no longer rebuild the
	// shared bin/ze out from under a sibling session mid-test. Build here is
	// unlocked by design; isolation, not locking, is what makes it safe.
	binDir := sessionpath.BinDir(baseDir)

	zePath := filepath.Join(binDir, binNameZe)
	if v := env.Get("ze.bin"); v != "" {
		if !filepath.IsAbs(v) {
			v = filepath.Join(baseDir, v)
		}
		zePath = v
	}
	lePath, err := ownExecutable()
	if err != nil {
		return nil, err
	}

	return &Runner{
		tests:   tests,
		baseDir: baseDir,
		tmpDir:  tmpDir,
		zePath:  zePath,
		lePath:  lePath,
		colors:  colors,
		display: NewDisplay(tests.Tests, colors),
		report:  newReport(colors),
		timings: LoadTimings(baseDir),

		staleSource: checkoutStaleSource{},
		invocation:  os.Args[1:],
	}, nil
}

// Display returns the runner's display for summary output.
func (r *Runner) Display() *Display {
	return r.display
}

// Report returns the runner's report generator.
func (r *Runner) Report() *Report {
	return r.report
}

// Cleanup removes temporary files.
func (r *Runner) Cleanup() {
	if r.tmpDir != "" {
		_ = os.RemoveAll(r.tmpDir)
	}
}

// setupBinShims creates a directory of the bare names a test child resolves:
// symlinks to the ze this run resolved and to the runner's own le. It is the
// ONLY directory the runner prepends to
// a test child's PATH.
//
// Putting filepath.Dir(r.zePath) there instead -- which is what the runner did
// until this existed -- is wrong twice over:
//
//   - A cross-compiled binary carries its target in the name
//     (for example ze-linux-arm64 from the native QEMU builder), and ZE_BIN
//     points at it directly, so there is no bare `ze` in that directory at all.
//     A test doing subprocess(["ze", ...]) then resolves whatever unrelated `ze` is
//     left in bin/ from some earlier build.
//   - Driving the QEMU VM from a darwin host, one directory holds BOTH
//     architectures (ze is darwin, ze-linux-arm64 is the VM's). The VM picked
//     up the darwin one and died with "OSError: [Errno 8] Exec format error:
//     'ze'" (test/static/static-table-interface.ci). The same hazard is called out
//     at internal/component/plugin/process/process.go:540.
//
// Symlinks rather than copies so this stays cheap on a slow 9p mount, and
// because they are transparent to ze's own path resolution: DefaultConfigDir
// runs filepath.EvalSymlinks before ConfigDirFromBinary
// (internal/core/paths/paths.go:83), so a shimmed ze resolves the same
// <prefix>/etc/ze as an unshimmed one.
func (r *Runner) setupBinShims() error {
	dir := filepath.Join(r.tmpDir, "binshim")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create bin shim dir: %w", err)
	}
	if err := linkTestBinaries(dir, r.zePath, r.lePath); err != nil {
		return err
	}
	r.binShimDir = dir
	return nil
}

// linkTestBinaries makes nested fixture and plugin commands resolve the same
// ze and le as the command the runner launched.
func linkTestBinaries(dir, zePath, lePath string) error {
	for name, target := range map[string]string{binNameZe: zePath, binNameLE: lePath} {
		if target == "" {
			return fmt.Errorf("the runner does not know the executable for %s", name)
		}
		abs, err := filepath.Abs(target)
		if err != nil {
			return fmt.Errorf("resolve %s binary %q: %w", name, target, err)
		}
		link := filepath.Join(dir, name)
		if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("replace stale shim %s: %w", link, err)
		}
		if err := os.Symlink(abs, link); err != nil {
			return fmt.Errorf("link %s -> %s: %w", link, abs, err)
		}
	}
	return nil
}

// childPathEnv returns the ready-to-append PATH= entry a test child process
// gets: the bare-name shim dir first, then the real binary directory (so a
// suite that reaches for another binary sitting beside ze still finds it), then
// the inherited PATH.
func (r *Runner) childPathEnv() string {
	return testBinaryPathEnv(r.binShimDir, r.zePath)
}

func testBinaryPathEnv(shimDir, zePath string) string {
	parts := make([]string, 0, 3)
	if shimDir != "" {
		parts = append(parts, shimDir)
	}
	parts = append(parts, filepath.Dir(zePath))
	if existing := os.Getenv("PATH"); existing != "" {
		parts = append(parts, existing)
	}
	var tb textbuf.Buffer
	return tb.Str("PATH=").Join(parts, string(os.PathListSeparator)).String()
}

// childLookPath answers the absolute path of the program a step names bare,
// looked up on the PATH childPathEnv gives the step, in its order: the shims,
// the directory beside ze, then the inherited PATH.
//
// exec.Command resolves a bare name on the RUNNER's own PATH, never on the
// PATH in Cmd.Env, so a program the harness builds beside ze (the container
// probe) was "not found in $PATH" although the child's PATH held it. A name
// with a separator is a path and is answered unchanged. On a miss it answers
// name unchanged with an error naming the directories it searched, which the
// caller hands to Cmd.Err so the step fails at Start with that reason.
func (r *Runner) childLookPath(name string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		return name, nil
	}
	searched := strings.TrimPrefix(r.childPathEnv(), "PATH=")
	for _, dir := range filepath.SplitList(searched) {
		// An empty entry names no directory.
		if dir == "" {
			continue
		}
		// Absolute, because the step runs in its own working directory and a
		// relative program path would resolve against that one.
		candidate, err := filepath.Abs(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		// A directory the program is not in, or cannot be read, is passed
		// over, as a shell's lookup passes over it.
		info, err := os.Stat(candidate)
		if err != nil {
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return candidate, nil
	}
	var tb textbuf.Buffer
	return name, errors.New(tb.Str("exec: \"").Str(name).
		Str("\": no executable of that name in the test's PATH ").Str(searched).String())
}

// workDirPrefix names every per-test working directory under the session
// scratch root, so a directory left behind by a killed run says what made it.
const workDirPrefix = "ze-work-"

// repositoryAnchoredBinary answers whether a .ci step's binary resolves its
// arguments against the repository rather than against the test. `go test`
// takes ./... package patterns that mean nothing outside the module, and `./le`
// IS a relative path to the script in the repository root. An `le` head is
// anchored too, except for a harness command (`le test <name>`), which runs in
// the test's directory as the harness binary did (leHarnessArea), and a stand-in
// server (`le mock <name>`), whose file arguments the test's observer writes
// beside the test (leMockArea). Every other binary a .ci step names is given the
// test's own directory, so its runtime files land beside the test.
func repositoryAnchoredBinary(binName string, args []string) bool {
	switch binName {
	case "go", "./le":
		return true
	case binNameLE:
		if leMockArea(args) {
			return false
		}
		return !leHarnessArea(args)
	}
	return false
}

// childWorkingDirectory answers the directory one .ci step's child runs in.
//
// A child given no directory inherits the runner's, which is the repository
// root, and a ze daemon started there writes its runtime state into the
// checkout (see Record.WorkDir).
func (r *Runner) childWorkingDirectory(binName string, args []string, rec *Record) string {
	if repositoryAnchoredBinary(binName, args) {
		return r.baseDir
	}
	return rec.WorkDir
}

// Build compiles ze and the ze-fakefilter test plugin, the binaries a run
// builds: every harness command is the runner's own le (lePath).
//
// LE_TEST_NO_BUILD=1 skips the in-process `go build` and uses a pre-built ze
// already present at r.zePath. This lets a slow target (e.g. a QEMU
// VM whose only writable storage is a slow 9p mount) reuse binaries cross-compiled
// on a fast host, instead of compiling the whole tree inside the VM.
//
// Only this direct route checks whether the runner's own le is a launcher
// build whose linked fixture code differs from the working tree (stale.go);
// Run prints what it found. LE_TEST_NO_BUILD is how `./le test functional`
// runs a suite, with an le it built from the working tree.
func (r *Runner) Build(ctx context.Context) error {
	if NoBuild() {
		return r.verifyPrebuilt()
	}

	r.stale = findStaleBuild(ctx, r.lePath, r.baseDir, r.staleSource)

	r.display.buildStatus(true, nil)

	// Build ze with a non-release development stamp (dev-YY.WW.DR, today's
	// nightly name behind a dev- prefix) so a test build is never mistaken for
	// a release of the same day.
	now := time.Now()
	day, err := version.DayRelease(now, 0)
	if err != nil {
		r.display.buildStatus(false, err)
		return fmt.Errorf("build ze: %w", err)
	}
	var tb textbuf.Buffer
	ldflags := tb.Str("-X main.version=dev-").Str(day.String()).Str(" -X main.buildDate=").Str(now.UTC().Format("2006-01-02T15:04:05Z")).String()
	zeTags, err := TestBuildTags()
	if err != nil {
		r.display.buildStatus(false, err)
		return fmt.Errorf("build ze: %w", err)
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-tags", zeTags, "-ldflags", ldflags, "-o", r.zePath, "./cmd/ze") //nolint:gosec // paths from internal runner
	cmd.Dir = r.baseDir
	cmd.Env = childEnv("CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		r.display.buildStatus(false, fmt.Errorf("%w: %s", err, output))
		return fmt.Errorf("build ze: %w", err)
	}

	// The upgrade target goes beside ze too: the same tags under a release
	// stamp of its own, so a native-install fixture can upgrade ze to a binary
	// that differs in bytes and reported version (UpgradeBinary).
	upgrade := exec.CommandContext(ctx, "go", "build", "-tags", zeTags, "-ldflags", UpgradeLDFlags, "-o", filepath.Join(filepath.Dir(r.zePath), UpgradeBinary), "./cmd/ze") //nolint:gosec // paths from internal runner
	upgrade.Dir = r.baseDir
	upgrade.Env = childEnv("CGO_ENABLED=0")
	if output, err := upgrade.CombinedOutput(); err != nil {
		r.display.buildStatus(false, fmt.Errorf("%w: %s", err, output))
		return fmt.Errorf("build %s: %w", UpgradeBinary, err)
	}

	// The third-party plugin binary goes beside ze, on every child's PATH
	// (childPathEnv), so a .ci forks it as `run "ze-fakefilter"`. It links
	// the SDK alone and takes no tag.
	fake := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(filepath.Dir(r.zePath), FakeFilterBinary), FakeFilterPackage) //nolint:gosec // paths from internal runner
	fake.Dir = r.baseDir
	fake.Env = childEnv("CGO_ENABLED=0")
	if output, err := fake.CombinedOutput(); err != nil {
		r.display.buildStatus(false, fmt.Errorf("%w: %s", err, output))
		return fmt.Errorf("build %s: %w", FakeFilterBinary, err)
	}

	// The container probe goes beside ze too: the test daemon copies it into
	// its fixture image from there, and a .ci runs its verify mode off PATH.
	probe := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(filepath.Dir(r.zePath), ContainerProbeBinary), ContainerProbePackage) //nolint:gosec // paths from internal runner
	probe.Dir = r.baseDir
	probe.Env = childEnv("CGO_ENABLED=0")
	if output, err := probe.CombinedOutput(); err != nil {
		r.display.buildStatus(false, fmt.Errorf("%w: %s", err, output))
		return fmt.Errorf("build %s: %w", ContainerProbeBinary, err)
	}

	if err := r.setupBinShims(); err != nil {
		r.display.buildStatus(false, err)
		return err
	}

	r.display.buildStatus(false, nil)
	return nil
}

// FakeFilterBinary is the fakefilter test plugin built as its own binary, the
// way a third party builds a Go filter plugin (spec-filter-wire-0-umbrella
// AC-35, test/plugin/filter-wire-thirdparty-compiled-in.ci). Build puts it
// beside ze, and every binary set the functional harness prepares carries it.
const FakeFilterBinary = "ze-fakefilter"

// FakeFilterPackage is the main package of FakeFilterBinary.
const FakeFilterPackage = "./internal/test/plugins/fakefilter/cmd/ze-fakefilter"

// ContainerProbeBinary is the program of the container test store's fixture
// image (internal/plugins/container/storeseam_zetest.go), which the test
// daemon copies from beside itself into the image, and which a .ci of the
// container suite runs as `ze-containerprobe verify` to judge what the
// container saw. Build puts it beside ze, and every binary set the functional
// harness prepares carries it. It is static: it links no ze package and is
// built with cgo off.
const ContainerProbeBinary = "ze-containerprobe"

// ContainerProbePackage is the main package of ContainerProbeBinary.
const ContainerProbePackage = "./internal/test/containerprobe"

// verifyPrebuilt is the LE_TEST_NO_BUILD path: it checks that the ze the
// runner would otherwise build already exists, rather than building it. Every
// `le` head runs the runner's own executable, the chaos suites' `le chaos run`
// included. FakeFilterBinary is not checked: only the .ci that forks it needs
// it, and that test then fails naming the missing command.
func (r *Runner) verifyPrebuilt() error {
	r.display.buildStatus(true, nil)

	// Session scoping exists to stop one session's BUILD overwriting another's
	// binary; reading a binary someone already built clobbers nothing. So when
	// the session's own bin/ holds nothing, accept a pre-built set from the
	// shared bin/, where manual and cross-compiles place it. Reporting it
	// "missing" would break LE_TEST_NO_BUILD for anyone
	// who did exactly what the flag asks.
	//
	// An explicit ZE_BIN is exempt: it names ONE binary, so a miss there must
	// fail loudly rather than silently run a different build.
	if env.Get("ze.bin") == "" {
		if _, zeErr := os.Stat(r.zePath); zeErr != nil {
			if dir := sessionpath.FindPrebuiltDir(r.baseDir, binNameZe); dir != "" {
				r.zePath = filepath.Join(dir, binNameZe)
			}
		}
	}

	if _, err := os.Stat(r.zePath); err != nil {
		buildErr := fmt.Errorf("LE_TEST_NO_BUILD set but %s is missing (cross-compile it first): %w", r.zePath, err)
		r.display.buildStatus(false, buildErr)
		return buildErr
	}
	// After the paths above are final: this is the branch where they most often
	// are NOT <repo>/bin/ze (ZE_BIN names a cross-compiled ze-linux-<arch>), so
	// it is the branch that most needs the bare-name shims.
	if err := r.setupBinShims(); err != nil {
		r.display.buildStatus(false, err)
		return err
	}
	r.display.buildStatus(false, nil)
	return nil
}

// Verdict returns the three-way outcome of the most recent Run / RunVerdict call.
func (r *Runner) Verdict() RunVerdict {
	return r.verdict
}

// Run executes selected tests by delegating to ParallelRunner[*Record].
// It returns true only when at least one test executed and none failed or timed out.
func (r *Runner) Run(ctx context.Context, opts *RunOptions) bool {
	return r.RunVerdict(ctx, opts) == VerdictPass
}

// RunVerdict executes selected tests and returns the three-way RunVerdict
// (VerdictPass, VerdictFail, or VerdictExaminedNothing).
//
// A stale-build notice Build found prints before the first test and again
// after a failing summary, where the reader of a red looks. It changes no
// verdict.
func (r *Runner) RunVerdict(ctx context.Context, opts *RunOptions) RunVerdict {
	r.printStaleNotice()
	verdict := r.runSelectedVerdict(ctx, opts)
	r.verdict = verdict
	if verdict == VerdictFail {
		r.printStaleNotice()
	}
	return verdict
}

// printStaleNotice prints the notice Build found, and nothing when it found
// none. It prints in quiet mode too: the notice says the run is not judging
// the working tree's fixture code.
func (r *Runner) printStaleNotice() {
	if r.stale == nil {
		return
	}
	r.display.println(staleNotice(r.stale, r.colors, r.display.label, r.invocation))
}

// runSelected runs the selected tests once and returns whether they passed.
func (r *Runner) runSelected(ctx context.Context, opts *RunOptions) bool {
	verdict := r.runSelectedVerdict(ctx, opts)
	r.verdict = verdict
	return verdict == VerdictPass
}

// runSelectedVerdict runs the selected tests once; RunVerdict and every
// RunWithCount iteration call it.
func (r *Runner) runSelectedVerdict(ctx context.Context, opts *RunOptions) RunVerdict {
	// Set on the RUNNER, so every child inherits it -- childEnv covers only the
	// sites that build an explicit env, and a site that leaves Cmd.Env nil hands
	// the child this process's environment instead. Measured before this line
	// existed: 72 ze samples in one ze-functional-ospf-test run, 7 with the variable.
	// A caller's own value wins; see childEnv for what the variable does and,
	// more importantly, does not buy.
	if os.Getenv("GOTRACEBACK") == "" { //nolint:forbidigo // Go runtime var, not a ze.* setting
		os.Setenv("GOTRACEBACK", "all") //nolint:errcheck,gosec // best-effort diagnostic
	}
	r.display.SetQuiet(opts.Quiet)
	r.display.SetTimeout(opts.Timeout)

	selected := r.tests.Selected()
	if len(selected) == 0 {
		r.display.ExaminedNothing(0, 0, nil)
		return VerdictExaminedNothing
	}

	parallel := opts.Parallel
	if parallel <= 0 {
		parallel = len(selected)
	}
	// Record the EFFECTIVE concurrency, not the requested cap. parallelFactor
	// (runner_exec_util.go) keys the 3x ParallelTimeoutHeadroom on
	// `concurrency > 1`. A single selected test outside an enclosing concurrent
	// run keeps the authored timeout so a real slowdown surfaces immediately.
	// Once suites
	// carry a bounded DEFAULT (DefaultSuiteConcurrency) instead of 0, the
	// requested cap is 8/32/128 even for `le test <suite> <one-id>` -- so
	// storing the cap silently tripled every budget in exactly the single-test
	// debug loop ai/rules/testing.md tells people to use.
	r.concurrency = min(parallel, len(selected))

	load := snapshotHostLoad()

	pr := NewParallelRunner[*Record](r.colors)
	pr.setDisplay(r.display)
	pr.SetConcurrency(parallel)
	pr.setStatusInterval(500 * time.Millisecond)
	pr.SetQuiet(opts.Quiet)
	pr.SetLabel(r.display.label)
	pr.setNoHeader(true)
	pr.setHostLoad(&load)

	for _, rec := range selected {
		if rec.buildTagResult {
			rec.SkipReason = ""
			rec.Error = nil
			rec.SetState(StateNone)
			rec.buildTagResult = false
		}
	}
	for _, rec := range selected {
		if rec.ParseFailed {
			continue
		}
		if rec.SkipReason != "" {
			continue
		}
		if len(rec.buildTags) == 0 {
			continue
		}
		dut := newDUTBuildTags(r.zePath, r.readDUTBuildInfo)
		pr.SetAdmission(func(record *Record) (string, error) {
			reason, err := dut.admit(record.buildTags)
			if err != nil {
				record.buildTagResult = true
			}
			if reason != "" {
				record.buildTagResult = true
			}
			return reason, err
		})
		break
	}

	if !opts.SkipTimings {
		pr.SetBaseDir(r.baseDir)
	}
	if opts.SkipTimings {
		pr.setNoSummary(true)
	}

	for _, rec := range selected {
		pr.addRecord(rec, rec, func(runCtx context.Context, rec *Record) (bool, error) {
			success := r.runTest(runCtx, rec, opts)
			if !success {
				return false, rec.Error
			}
			return true, nil
		})
	}

	pr.setOnReport(func(tests *Tests) {
		r.report.printAllFailures(tests)
	})

	// -v prints what the runner RAN for every test, passing ones included. The
	// option was carried from the command line into RunOptions and read by
	// nothing, so `le test <suite> -v` over a green suite printed no more than a
	// bare run (AC-8, spec-fixit-ci-runner-cannot-test-stdin).
	pr.SetVerbose(opts.Verbose)
	pr.setOnVerbose(func(tests *Tests) {
		r.report.printStepTraces(tests)
	})

	_ = pr.Run(ctx)
	return pr.Verdict()
}

// RunWithCount runs each test count times for stress testing.
// Returns StressResult with stats, iteration timings, and overall success.
func (r *Runner) RunWithCount(ctx context.Context, opts *RunOptions, count int) *StressResult {
	stats := NewStressStats(r.tests.Tests)
	result := &StressResult{
		Stats:              stats,
		IterationDurations: make([]time.Duration, 0, count),
		AllPassed:          true,
	}

	totalStart := time.Now()

	// Create stress-mode options (suppress per-iteration output and timing recording)
	stressOpts := *opts
	stressOpts.Quiet = true       // Suppress verbose output per iteration
	stressOpts.SkipTimings = true // Don't pollute baseline with stress-load timings

	// Once for the whole stress run, not once per iteration: each iteration
	// runs through runSelected, which prints no notice.
	r.printStaleNotice()

	for i := 1; i <= count; i++ {
		// Check for cancellation before each iteration
		select {
		case <-ctx.Done():
			result.TotalDuration = time.Since(totalStart)
			result.AllPassed = false
			return result
		default:
		}

		iterStart := time.Now()

		if !opts.Quiet {
			fmt.Printf("\n%s Iteration %d/%d\n", r.colors.Cyan("==>"), i, count)
		}

		// Reset test states for this iteration
		for _, rec := range r.tests.Selected() {
			rec.SetState(StateNone)
			rec.Error = nil
			rec.Duration = 0
			rec.StepTrace = rec.StepTrace[:0]
		}

		// Run iteration (with quiet mode to suppress failure reports)
		success := r.runSelected(ctx, &stressOpts)

		iterDuration := time.Since(iterStart)
		result.IterationDurations = append(result.IterationDurations, iterDuration)

		if !opts.Quiet {
			fmt.Printf("%s Iteration %d: %s\n", r.colors.Cyan("==>"), i, formatDuration(iterDuration))
		}

		if !success {
			result.AllPassed = false
		}

		// Collect stats from this iteration (only terminal states)
		for _, rec := range r.tests.Selected() {
			if s, ok := stats[rec.Nick]; ok {
				// Only record terminal states
				if rec.State == StateSuccess || rec.State == StateFail || rec.State == StateTimeout {
					s.Add(rec.State, rec.Duration)
				}
			}
		}
	}

	result.TotalDuration = time.Since(totalStart)
	if !result.AllPassed {
		r.printStaleNotice()
	}
	return result
}
