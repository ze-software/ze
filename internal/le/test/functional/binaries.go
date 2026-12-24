// Design: docs/architecture/testing/ci-format.md -- the binaries a suite runs against
// Detail: suites.go -- what each of those binaries is asked to run
//
// Each invocation builds an isolated throwaway binary set by default.
// The set contains ze, ze-test, ze-stripped, ze-stripped-flow, ze-upgrade and
// ze-containerprobe (the container test store's fixture program) under <scratch>/testbin-<suffix>/bin/.
// A suite runs against this frozen set while the developer continues other builds and edits.
//
// The binaries use canonical names because .ci tests execute `ze`, `ze-stripped`,
// `ze-stripped-flow` and `ze-upgrade` by name.
// The binaries live in a bin/ subdirectory because ze derives its directories from its location.
// Ze recognizes only a parent named bin or sbin (internal/core/paths/paths.go, isBinDir).
// Without that parent, `ze config archive` answers "cannot determine database location".
//
//	ZE_SUFFIX=<name>     selects a stable directory.
//	                     The runner KEEPS the directory on exit.
//	                     A name starting with pid- is refused: that
//	                     namespace is the throwaway sets' own.
//	                     Two runs with this name share the session's etc/ze
//	                     directory and corrupt each other's test database.
//	                     Use it for one serial run that you want to keep.
//	                     Use the default for concurrent runs.
//
//	ZE_TEST_CANONICAL=1  runs the session's own bin/ set in place.
//	                     Use this mode for release and CI reproducibility.
//
//	ZE_COVER=1           record which Go packages each suite EXECUTES. The DUT
//	                     binaries are built -cover and each suite gets its own
//	                     GOCOVERDIR. THE PATH MUST BE ABSOLUTE: a .ci that
//	                     declares tmpfs= runs with proc.Dir set to the per-test
//	                     directory, so a relative root resolves against THAT
//	                     directory and the emit fails silently.
//
// le itself is deliberately NOT instrumented: it is the harness, not the
// subject, and what it executed is not what the map is about.

package testfunctional

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
	"github.com/ze-software/ze/internal/test/runner"
)

const goBuild = "build"

var (
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.suffix",
		Type:        envString,
		Default:     "",
		Description: "a stable name for the throwaway binary set, which is then kept on exit",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.test.canonical",
		Type:        envBool,
		Default:     "false",
		Description: "run the session's own bin/ set in place instead of an isolated set",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.cover",
		Type:        envBool,
		Default:     "false",
		Description: "record which Go packages each suite executes, one GOCOVERDIR per suite",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.scratch.dir",
		Type:        envString,
		Default:     "",
		Description: "this session's scratch directory, when a caller has already resolved it",
		Private:     true,
	})
)

// BinarySet is where the binaries a run executes live, and whether they are
// throwaway.
type BinarySet struct {
	// Dir is the bin/ directory itself, which is what ze reads its own
	// location from.
	Dir string
	// Remove says this set is this invocation's own and is deleted on exit.
	Remove bool
	// Canonical says that this is the session's binary set, not a copy.
	// Thus, the runner rebuilds the set in place.
	Canonical bool
}

// leBuildNameCleared empties the variable the root launcher's --name option
// sets (cmd/ze/le_build_name.go) for every suite child.
const leBuildNameCleared = "ZE_LE_BUILD_NAME="

// lePath is the le a suite is run through, as `le test <suite>`.
func (b BinarySet) lePath() string { return filepath.Join(b.Dir, LE) }

// Environment is the Go environment plus what freezes the runner against this
// set. A canonical run adds nothing.
func (b BinarySet) Environment(tc gotoolchain.Toolchain) []string {
	// The suite runs as the set's own le, which is not the build a
	// `./le --name x` launcher named, so refuseWrongBuildName would refuse it.
	// Drop every spelling rather than masking only the shell spelling.
	base := env.Without(tc.Environment(gotoolchain.EnvOptions{}), "ze.le.build.name")
	base = append(base, leBuildNameCleared)
	if b.Canonical {
		return base
	}
	// Append instead of replace because os/exec uses the last duplicate key.
	// gotoolchain.Environment uses the same rule for its inherited environment overrides.
	var tb textbuf.Buffer
	return append(base, runner.EnvNoBuild+"=1",
		tb.Str("ZE_BIN=").Str(filepath.Join(b.Dir, "ze")).String())
}

// scratchDir answers this session's own directory, or tmp when ZE_SCRATCH_DIR
// explicitly names the off-session path.
//
// The native resolver looks up an existing dated directory before naming a new
// one. ZE_SCRATCH_DIR wins when a make recipe already resolved it. A malformed
// named path or an identity resolution failure is returned rather than silently
// routing the run to checkout-wide tmp.
func scratchDir(root string) (string, error) {
	if named := strings.TrimSpace(env.Get("ze.scratch.dir")); named != "" {
		cleaned := filepath.Clean(named)
		if filepath.IsAbs(cleaned) || cleaned == "." || cleaned == ".." ||
			strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("functional: unsafe ZE_SCRATCH_DIR %q", named)
		}
		return filepath.Join(root, cleaned), nil
	}
	printed, err := sessionScratch(root)
	if err != nil {
		return "", err
	}
	if printed == "" {
		return "", errors.New("functional: session scratch resolver returned an empty path")
	}
	return filepath.Dir(filepath.Join(root, printed)), nil
}

// canonicalBinDir is where the session's own binaries live: <session>/bin, or
// bin off-session.
func canonicalBinDir(root string) (string, error) {
	if env.Get("ze.session.id") == "" && os.Getenv("CLAUDE_CODE_SESSION_ID") == "" {
		return filepath.Join(root, "bin"), nil
	}
	scratch, err := scratchDir(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(scratch, "bin"), nil
}

// coverRoot answers the absolute coverage root, or the empty string when
// ZE_COVER is off.
//
// A .ci with tmpfs= runs its process from the per-test directory.
// Thus, a relative GOCOVERDIR resolves against that directory.
// The emit then fails and prints "coverage meta-data emit failed" on the child's stderr.
// That result loses coverage data and changes stderr that a .ci can assert on.
func coverRoot(root string) (string, error) {
	if !covering() {
		return "", nil
	}
	scratch, err := scratchDir(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(scratch, "scratch", "covdata"), nil
}

// covering reports whether this run records coverage.
func covering() bool { return env.Get("ze.cover") != "" }

// const allSecondaryBinaries names every optional secondary binary built for
// callers that do not enumerate a suite subset.
const allSecondaryBinaries = needStripped | needStrippedFlow | needUpgrade | needFakeFilter | needContainerProbe

// binaryNeedOf returns the union of BinaryNeed flags across suites. A non-empty
// slice sets needNoDaemon only when every suite declares it; an empty slice
// selects every binary for callers that do not enumerate suites.
func binaryNeedOf(suites []Suite) BinaryNeed {
	if len(suites) == 0 {
		return allSecondaryBinaries
	}
	var need BinaryNeed
	allNoDaemon := true
	for _, suite := range suites {
		need |= suite.Binaries &^ needNoDaemon
		if suite.Binaries&needNoDaemon == 0 {
			allNoDaemon = false
		}
	}
	if allNoDaemon {
		need |= needNoDaemon
	}
	return need
}

// buildCommandsFor answers the builds required by suites. It always includes
// le, includes ze unless every suite sets needNoDaemon, and includes each
// secondary binary declared by any suite in suites.
func buildCommandsFor(tc gotoolchain.Toolchain, binaries string, suites []Suite) [][]string {
	need := binaryNeedOf(suites)
	cover := []string{}
	if covering() {
		cover = []string{"-cover"}
	}
	build := func(extra []string, tags, name string) []string {
		argv := []string{"go", goBuild}
		argv = append(argv, extra...)
		return append(argv, "-tags", tags, "-o", filepath.Join(binaries, name), "./cmd/ze")
	}
	commands := daemonBuildCommandsFor(tc, binaries, cover, need)
	commands = append(commands, build(nil, tagString(tc, append([]string{repofeaturetags.LEBase}, tc.Features...)...), LE))
	if need&needFakeFilter != 0 {
		commands = append(commands, fakeFilterBuildCommand(binaries))
	}
	if need&needContainerProbe != 0 {
		commands = append(commands, containerProbeBuildCommand(binaries))
	}
	return commands
}

// buildCommands answers the full isolated binary set (every secondary binary).
//
// The DUT build mirrors runner.TestBuildTags (internal/test/runner/runner.go).
// It includes the zetest plugins, full command surface, and default feature gates.
// It omits version ldflags so `ze show version` prints "ze dev"
// (test/parse/cli-version-show.ci). The stripped build uses the native tag set
// declared here.
//
// The le build carries the personality tag and tc.Features, which is every
// gate repofeaturetags.DaemonTags read out of the manifest, so the binary a
// fixture drives holds the same feature set as the one ./le builds. Every set
// carries it: each suite runs as `le test <suite>` from it, a fixture execs it
// by bare name off the child PATH, and the harness's plugin-external looks up
// the engine's plugin registry in it, which a feature gate compiles out.
func buildCommands(tc gotoolchain.Toolchain, binaries string) [][]string {
	return buildCommandsFor(tc, binaries, nil)
}

// containerProbeBuildCommand answers the build of the container test store's
// fixture program (runner.ContainerProbeBinary, runner.ContainerProbePackage),
// which the test daemon copies from beside itself into its fixture image. It
// takes no feature tag, because it links no ze package. Built for suites whose
// Binaries mask sets needContainerProbe (and by buildCommands / guestBuildCommands).
func containerProbeBuildCommand(binaries string) []string {
	return []string{"go", goBuild, "-o", filepath.Join(binaries, runner.ContainerProbeBinary), runner.ContainerProbePackage}
}

// fakeFilterBuildCommand answers the build of the SDK-only test plugin a .ci
// forks as `run "ze-fakefilter"` off the child PATH (runner.FakeFilterBinary,
// runner.FakeFilterPackage, the names runner.Build reads too). It takes no
// feature tag, because it links no ze package that a tag gates. Built for suites
// whose Binaries mask sets needFakeFilter (and by buildCommands / guestBuildCommands).
func fakeFilterBuildCommand(binaries string) []string {
	return []string{"go", goBuild, "-o", filepath.Join(binaries, runner.FakeFilterBinary), runner.FakeFilterPackage}
}

// strippedFlowTags are the tags of ze-stripped-flow: the flow features (flow
// export, DDoS, anomaly detection) on the stripped base, with no ze_bgp. It is
// the one build where a present plugin's setting needs the absent BGP
// subsystem, so test/ui/ze-stripped-optional-provider.ci proves on it that
// `flow-export enrichment bgp true` and `ddos flowspec response-level enforce`
// are refused naming ze_bgp. ze-stripped cannot: flow export and DDoS are
// compiled out there, so their roots fail at parse.
var strippedFlowTags = []string{"ze_core", "ze_ssh", "ze_ddos", "ze_anomaly", "ze_flowexport"}

// upgradeBuildFlags stamp ze-upgrade (runner.UpgradeBinary): the DUT's exact
// tags under a fixed release of its own, so test/ui/native-install-upgrade.ci
// can upgrade an installed ze to a binary whose bytes and reported version
// both differ. The DUT ze itself stays unstamped and prints "ze dev".
var upgradeBuildFlags = []string{"-ldflags", runner.UpgradeLDFlags}

// daemonBuildCommands answers the builds of the four daemons a test runs
// against, ze, ze-stripped, ze-stripped-flow and ze-upgrade, into binaries.
func daemonBuildCommands(tc gotoolchain.Toolchain, binaries string, extra []string) [][]string {
	return daemonBuildCommandsFor(tc, binaries, extra, allSecondaryBinaries)
}

func daemonBuildCommandsFor(tc gotoolchain.Toolchain, binaries string, extra []string, need BinaryNeed) [][]string {
	build := func(stamp []string, tags, name string) []string {
		argv := []string{"go", goBuild}
		argv = append(argv, extra...)
		argv = append(argv, stamp...)
		return append(argv, "-tags", tags, "-o", filepath.Join(binaries, name), "./cmd/ze")
	}
	dutTags := append([]string{"ze_core", "ze_distro", "ze_setup", "zetest"}, tc.Features...)
	commands := make([][]string, 0, 4)
	if need&needNoDaemon == 0 {
		commands = append(commands, build(nil, tagString(tc, dutTags...), "ze"))
	}
	if need&needStripped != 0 {
		commands = append(commands, build(nil, tagString(tc, "ze_core", "ze_ssh"), "ze-stripped"))
	}
	if need&needStrippedFlow != 0 {
		commands = append(commands, build(nil, tagString(tc, strippedFlowTags...), "ze-stripped-flow"))
	}
	if need&needUpgrade != 0 {
		commands = append(commands, build(upgradeBuildFlags, tagString(tc, dutTags...), runner.UpgradeBinary))
	}
	return commands
}

// guestBuildCommands answers the builds of the set a QEMU guest runs a test
// against: the four daemons, the ze-fakefilter test plugin and the
// ze-containerprobe fixture program, which a guest run finds beside ze (the
// runner puts ze's directory on every child's PATH).
func guestBuildCommands(tc gotoolchain.Toolchain, binaries string) [][]string {
	return append(daemonBuildCommands(tc, binaries, nil), fakeFilterBuildCommand(binaries), containerProbeBuildCommand(binaries))
}

// PrepareGuest builds ze, ze-stripped, ze-stripped-flow, ze-upgrade, ze-fakefilter and ze-containerprobe for
// linux/goarch into binaries, the set a QEMU guest runs a test against; `le
// test qemu run` builds the guest le itself. The toolchain's environment turns
// CGO off, so the binaries carry no dynamic loader the musl guest lacks.
func PrepareGuest(tc gotoolchain.Toolchain, binaries, goarch string) error {
	if _, err := yangglue.EnsureBuildCache(context.Background(), tc.Root); err != nil {
		return err
	}
	if err := os.MkdirAll(binaries, 0o750); err != nil {
		return err
	}
	environ := tc.Environment(gotoolchain.EnvOptions{GOOS: "linux", GOARCH: goarch})
	for _, argv := range guestBuildCommands(tc, binaries) {
		if gaterun.Stream(argv, tc.Root, environ) != 0 {
			return ErrBuildFailed
		}
	}
	return nil
}

// tagString renders one -tags value: the parts asked for, then whatever ZE_TAGS
// added.
//
// gotoolchain.TestTags supplies the tags of a normal build.
// Each of these four builds has a different purpose, so each call names its tags.
// Only the extra tags are shared.
func tagString(tc gotoolchain.Toolchain, parts ...string) string {
	var tb textbuf.Buffer
	for i, tag := range parts {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str(tag)
	}
	for _, tag := range tc.ExtraTags {
		tb.Byte(' ').Str(tag)
	}
	return tb.String()
}

// throwawaySetPrefix starts the suffix of every throwaway set's directory,
// testbin-pid-<pid>-<label>, and is refused at the start of a ze.suffix.
const throwawaySetPrefix = "pid-"

// binaryRoot answers the throwaway root this invocation builds into, and
// whether to remove it.
//
// An explicit ZE_SUFFIX gives the run a stable name and keeps its directory;
// a suffix starting with throwawaySetPrefix is refused.
// Otherwise, the name contains the PID and run label.
// This prevents concurrent invocations and suites on one command line from deleting each other's binaries.
func binaryRoot(root, label string) (dir string, remove bool, err error) {
	scratch, err := scratchDir(root)
	if err != nil {
		return "", false, err
	}
	if suffix := env.Get("ze.suffix"); suffix != "" {
		// A kept set MUST NOT be named in the throwaway namespace: the store
		// trim reclaims a testbin-pid-<pid>-<label> whose pid is dead
		// (internal/le/scratch, testbinPID), so testbin-pid-9-x from a suffix
		// would lose the set the suffix asked to keep.
		if strings.HasPrefix(suffix, throwawaySetPrefix) {
			return "", false, fmt.Errorf("ze.suffix=%q starts with %q, which names a throwaway set the store trim removes; choose another name", suffix, throwawaySetPrefix)
		}
		var tb textbuf.Buffer
		return filepath.Join(scratch, tb.Str("testbin-").Str(suffix).String()), false, nil
	}
	var tb textbuf.Buffer
	name := tb.Str("testbin-").Str(throwawaySetPrefix).Str(strconv.Itoa(os.Getpid())).Byte('-').Str(label).String()
	return filepath.Join(scratch, name), true, nil
}

// ErrBuildFailed says one of the builds an isolated set needs did not succeed.
var ErrBuildFailed = errors.New("functional: the isolated test binaries could not be built")

// Prepare builds the full isolated binary set this invocation runs against.
//
// The directory name contains the PID and run label.
// Thus, concurrent invocations and suites on one command line cannot delete each other's binaries.
// The directory is inside the session directory.
// A set therefore survives a missed cleanup but leaves with its session.
func Prepare(tc gotoolchain.Toolchain, label string) (BinarySet, error) {
	return PrepareFor(tc, label, nil)
}

// PrepareFor builds only the binaries required by suites (or the full set when
// suites is empty).
func PrepareFor(tc gotoolchain.Toolchain, label string, suites []Suite) (BinarySet, error) {
	if env.Get("ze.test.canonical") != "" {
		dir, err := canonicalBinDir(tc.Root)
		if err != nil {
			return BinarySet{}, err
		}
		return BinarySet{Dir: dir, Canonical: true}, nil
	}

	root, remove, err := binaryRoot(tc.Root, label)
	if err != nil {
		return BinarySet{}, err
	}
	return prepareHostSet(tc, root, remove, suites)
}

// PrepareVariant builds the usual functional set with a case's selected tag
// set. Each variant owns a fresh directory even in canonical or named mode.
// A guest uses its existing le and runs the usual cross-built daemons.
func PrepareVariant(tc gotoolchain.Toolchain, guestParent, guestArch string) (BinarySet, error) {
	parent := guestParent
	if guestArch == "" {
		dir, err := scratchDir(tc.Root)
		if err != nil {
			return BinarySet{}, err
		}
		parent = dir
	}
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return BinarySet{}, err
	}
	root, err := os.MkdirTemp(parent, "feature-testbin-")
	if err != nil {
		return BinarySet{}, err
	}
	if guestArch == "" {
		return prepareHostSet(tc, root, true, nil)
	}
	binaries := filepath.Join(root, "bin")
	if err := PrepareGuest(tc, binaries, guestArch); err != nil {
		removeTree(root)
		return BinarySet{}, err
	}
	return BinarySet{Dir: binaries, Remove: true}, nil
}

func prepareHostSet(tc gotoolchain.Toolchain, root string, remove bool, suites []Suite) (BinarySet, error) {
	if _, err := yangglue.EnsureBuildCache(context.Background(), tc.Root); err != nil {
		if remove {
			removeTree(root)
		}
		return BinarySet{}, err
	}
	binaries := filepath.Join(root, "bin")
	if err := os.MkdirAll(binaries, 0o750); err != nil {
		if remove {
			removeTree(root)
		}
		return BinarySet{}, err
	}

	var tb textbuf.Buffer
	// The names are not written out here: each command prints itself as it
	// starts (gaterun.Stream).
	gaterun.Note(tb.Str("Building the isolated test binaries in ").Str(binaries).
		Str("/...").String())

	environ := tc.Environment(gotoolchain.EnvOptions{})
	for _, argv := range buildCommandsFor(tc, binaries, suites) {
		if gaterun.Stream(argv, tc.Root, environ) != 0 {
			if remove {
				removeTree(root)
			}
			return BinarySet{}, ErrBuildFailed
		}
	}
	return BinarySet{Dir: binaries, Remove: remove}, nil
}

// Release removes a throwaway set. A named or canonical one is left where it is.
func Release(set BinarySet) {
	if set.Remove {
		removeTree(filepath.Dir(set.Dir))
	}
}

// removeTree deletes a directory this run created, and says so when it cannot.
//
// A failure is reported because a leftover set makes the next run use a stale binary.
// The tree is inside the session scratch directory.
func removeTree(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		var tb textbuf.Buffer
		gaterun.Note(tb.Str("could not remove ").Str(dir).Str(": ").Err(err).String())
	}
}
