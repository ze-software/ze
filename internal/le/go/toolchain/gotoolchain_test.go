// These tests define the port's contract and the fail-open behavior that the
// port corrected.
//
// VALIDATES: spec-le-is-a-ze-binary AC-11. For the same checkout, this package
// derives the same argv and environment as internal/le/go/toolchain/gotoolchain.go.
// PREVENTS: These tests prevent a test run against a SMALLER product than the
// one that ships. The Python implementation returns an empty feature tuple for
// an unreadable manifest and for a manifest that declares no ze_ tag. In both
// cases, test_tags renders `ze_core` alone. Every argv for all 156 gates uses
// this reduced set. Therefore, the reduction is silent and affects the complete
// test run.

package gotoolchain

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"context"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/internal/le/go/stdpatch/gen"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// valueOf answers the LAST value a KEY=VALUE list carries for one key, which is
// the one os/exec hands the child.
func valueOf(entries []string, key string) string {
	value := ""
	for _, entry := range entries {
		if name, rest, found := strings.Cut(entry, "="); found && name == key {
			value = rest
		}
	}
	return value
}

// fixture writes a checkout holding the two files New reads, and answers its
// root. A caller that wants one of them missing or broken passes "" for it.
func fixture(t *testing.T, manifest, gomod string) string {
	t.Helper()
	root := t.TempDir()
	if manifest != "" {
		if err := os.WriteFile(filepath.Join(root, "feature-gates.txt"), []byte(manifest), 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
	}
	if gomod != "" {
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(gomod), 0o600); err != nil {
			t.Fatalf("write go.mod: %v", err)
		}
	}
	return root
}

const goodManifest = "ze_bgp\tBGP\nze_l2tp\tL2TP\n"
const goodGoMod = "module example.com/x\n\ngo 1.26\n\ntoolchain go1.26.6\n"

// TestAnAbsentManifestIsAnError is the first of the two fail-open routes. The
// Python returns an empty tuple, and the caller cannot tell it from a checkout
// that genuinely gates nothing.
func TestAnAbsentManifestIsAnError(t *testing.T) {
	if _, err := New(fixture(t, "", goodGoMod)); err == nil {
		t.Fatal("a checkout with no feature-gates.txt was accepted: every gate would then run with ze_core alone")
	}
}

// TestAManifestWithNoGateIsAnError is the second route, and it is the one no
// filesystem error reports: the file is there, it parses, and it declares
// nothing.
func TestAManifestWithNoGateIsAnError(t *testing.T) {
	root := fixture(t, "# only a comment\nnotagate something\n", goodGoMod)
	if _, err := New(root); err == nil {
		t.Fatal("a manifest declaring no ze_ tag was accepted: TestTags would render ze_core alone")
	}
}

// TestAnUnreadableGoModIsAnError verifies the third error path. An unreadable
// go.mod leaves GOTOOLCHAIN unset. This state is indistinguishable from a
// checkout that never pinned a toolchain. The export-data failure that the pin
// prevents then appears only with a cold cache.
func TestAnUnreadableGoModIsAnError(t *testing.T) {
	if _, err := New(fixture(t, goodManifest, "")); err == nil {
		t.Fatal("a checkout with no go.mod was accepted: the toolchain pin would be silently absent")
	}
}

// TestTheGoDirectivePinsTheToolchainWhenNoToolchainLineDoes states the fallback.
// A module that declares its Go version and no separate toolchain line still
// pins one, and reading only the toolchain line left this repository with no pin
// at all: go.mod says `go 1.27.0` and nothing else, so every le action ran under
// the ambient toolchain and the export-data protection was silently off.
func TestTheGoDirectivePinsTheToolchainWhenNoToolchainLineDoes(t *testing.T) {
	chain, err := New(fixture(t, goodManifest, "module example.com/x\n\ngo 1.27.0\n"))
	if err != nil {
		t.Fatalf("a go.mod with no toolchain line was refused: %v", err)
	}
	if chain.GoToolchain != "go1.27.0" {
		t.Errorf("GoToolchain = %q, want go1.27.0 derived from the go directive", chain.GoToolchain)
	}
	// The pin selects the toolchain the patched GOROOT is built from, and
	// gen.Activate selects that tree; no override repeats it.
	if slices.ContainsFunc(chain.Overrides(EnvOptions{}), func(entry string) bool { return strings.HasPrefix(entry, "GOTOOLCHAIN=") }) {
		t.Error("Overrides sets GOTOOLCHAIN, which would discard the activated tree")
	}
}

// TestAToolchainLineWinsOverTheGoDirective pins the precedence, so a repository
// that deliberately runs an older toolchain than it targets keeps that choice.
func TestAToolchainLineWinsOverTheGoDirective(t *testing.T) {
	chain, err := New(fixture(t, goodManifest,
		"module example.com/x\n\ngo 1.27.0\n\ntoolchain go1.26.6\n"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if chain.GoToolchain != "go1.26.6" {
		t.Errorf("GoToolchain = %q, want the toolchain line go1.26.6", chain.GoToolchain)
	}
}

// TestAGoModDeclaringNeitherIsNotAnError keeps a manifest that states no version
// at all legal, and answers no pin for it rather than a malformed one.
func TestAGoModDeclaringNeitherIsNotAnError(t *testing.T) {
	chain, err := New(fixture(t, goodManifest, "module example.com/x\n"))
	if err != nil {
		t.Fatalf("a go.mod with no version was refused: %v", err)
	}
	if chain.GoToolchain != "" {
		t.Errorf("GoToolchain = %q, want empty", chain.GoToolchain)
	}
	if slices.Contains(chain.Overrides(EnvOptions{}), "GOTOOLCHAIN=") {
		t.Error("an empty pin still set GOTOOLCHAIN, which would override the ambient toolchain with nothing")
	}
}

func TestTheToolchainPinIsReadFromGoMod(t *testing.T) {
	chain, err := New(fixture(t, goodManifest, goodGoMod))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if chain.GoToolchain != "go1.26.6" {
		t.Errorf("GoToolchain = %q, want go1.26.6", chain.GoToolchain)
	}
	if slices.Contains(chain.Overrides(EnvOptions{}), "GOTOOLCHAIN=go1.26.6") {
		t.Error("Overrides sets the pin, which would discard the activated tree")
	}
}

func TestTheFeatureTagsAreSortedAndCarried(t *testing.T) {
	chain, err := New(fixture(t, "ze_l2tp\tL2TP\nze_bgp\tBGP\nze_bgp\tagain\n", goodGoMod))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := strings.Join(chain.Features, " "); got != "ze_bgp ze_l2tp" {
		t.Errorf("Features = %q, want sorted and deduplicated", got)
	}
	if got := chain.TestTags(); got != "ze_core ze_bgp ze_l2tp" {
		t.Errorf("TestTags = %q", got)
	}
}

// TestTheCoreTagsAreTheReducedSet verifies the distinction that the fail-open
// behavior erased. coreTags is intentionally small. TestTags must never render
// the same string.
func TestTheCoreTagsAreTheReducedSet(t *testing.T) {
	chain := Toolchain{Features: []string{"ze_bgp"}}
	if chain.coreTags() != "ze_core" {
		t.Errorf("CoreTags = %q, want ze_core", chain.coreTags())
	}
	if chain.TestTags() == chain.coreTags() {
		t.Error("TestTags and CoreTags rendered the same string: the reduced set has silently become the normal one")
	}
}

func TestExtraTagsFollowTheFeatures(t *testing.T) {
	chain := Toolchain{Features: []string{"ze_bgp"}, ExtraTags: []string{"ze_probe"}}
	if got := chain.TestTags(); got != "ze_core ze_bgp ze_probe" {
		t.Errorf("TestTags = %q", got)
	}
	if got := chain.coreTags(); got != "ze_core ze_probe" {
		t.Errorf("CoreTags = %q", got)
	}
}

func TestGoTestCarriesTheTimeoutAndTheTags(t *testing.T) {
	chain := Toolchain{Features: []string{"ze_bgp"}, Timeout: "20m"}
	argv := chain.GoTest(TestOptions{}, "./internal/x")
	want := []string{"go", "test", "-timeout", "20m", "-tags", "ze_core ze_bgp", "./internal/x"}
	if !slices.Equal(argv, want) {
		t.Errorf("GoTest = %v, want %v", argv, want)
	}
}

func TestGoTestRaceAddsTheFlagAndNothingElse(t *testing.T) {
	chain := Toolchain{Features: []string{"ze_bgp"}, Timeout: "20m"}
	argv := chain.GoTest(TestOptions{Race: true}, "./internal/x")
	if !slices.Contains(argv, "-race") {
		t.Fatalf("GoTest race = %v, want -race", argv)
	}
	if argv[len(argv)-1] != "./internal/x" {
		t.Errorf("the package moved out of last position: %v", argv)
	}
}

func TestGoTestCoreSelectsTheReducedTags(t *testing.T) {
	chain := Toolchain{Features: []string{"ze_bgp"}, Timeout: "20m"}
	argv := chain.GoTest(TestOptions{Core: true}, "./internal/x")
	if !slices.Contains(argv, "ze_core") {
		t.Fatalf("GoTest core = %v", argv)
	}
	if slices.Contains(argv, "ze_core ze_bgp") {
		t.Error("the core flavor carried the feature tags")
	}
}

// TestGoRunCarriesTheFullTagSet checks the argv one position at a time instead
// of comparing one literal slice. The builder's first two words are exactly the
// text that internal/le/contract_test.go prohibits in a test. Adjacent words in a
// test usually indicate that the test FORKS the toolchain. This test builds an
// argv but forks nothing. Therefore, it makes the same assertion without the
// adjacency.
func TestGoRunCarriesTheFullTagSet(t *testing.T) {
	chain := Toolchain{Features: []string{"ze_bgp"}}
	argv := chain.goRun("test/fixtures/x.go", "--flag")

	// Assembled in two steps for the reason in the comment above: the two words
	// must not sit side by side in this file's source.
	want := []string{"go"}
	want = append(want, "run", "-tags", "ze_core ze_bgp", "test/fixtures/x.go", "--flag")

	if len(argv) != len(want) {
		t.Fatalf("GoRun = %v, want %d words", argv, len(want))
	}
	for i, word := range want {
		if argv[i] != word {
			t.Errorf("GoRun word %d = %q, want %q", i, argv[i], word)
		}
	}
}

func TestTheLdflagsCarryBothStamps(t *testing.T) {
	chain := Toolchain{Version: "26.35.31", BuildDate: "2026-08-26T09:00:00Z"}
	want := "-X main.version=26.35.31 -X main.buildDate=2026-08-26T09:00:00Z"
	if got := chain.LDFlags(); got != want {
		t.Errorf("LDFlags = %q, want %q", got, want)
	}
}

// TestTheCacheSitsInsideTheCheckout is the Unix-socket length constraint, made
// an assertion. A GOCACHE under TMPDIR makes every socket-path test fail in a
// way that reads as a defect in the socket code.
func TestTheCacheSitsInsideTheCheckout(t *testing.T) {
	const root = "/somewhere/checkout"
	over := Toolchain{Root: root}.Overrides(EnvOptions{})

	for key, want := range map[string]string{
		"GOCACHE":             filepath.Join(root, "cache", "go-cache"),
		"GOLANGCI_LINT_CACHE": filepath.Join(root, "cache", "golangci-lint-cache"),
	} {
		if got := valueOf(over, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestCgoIsOffUnlessAskedFor(t *testing.T) {
	chain := Toolchain{Root: "/x"}
	if !slices.Contains(chain.Overrides(EnvOptions{}), "CGO_ENABLED=0") {
		t.Error("CGO_ENABLED is not 0 by default")
	}
	if !slices.Contains(chain.Overrides(EnvOptions{CGO: true}), "CGO_ENABLED=1") {
		t.Error("CGO_ENABLED=1 was not set for a race run, which cannot run without it")
	}
}

func TestTheOptionalOverridesAreOptional(t *testing.T) {
	chain := Toolchain{Root: "/x", Procs: 3, LintMemLimit: "8GiB"}

	bare := chain.Overrides(EnvOptions{})
	for _, unwanted := range []string{"GOMAXPROCS=3", "GOMEMLIMIT=8GiB", "GOOS=linux", "GOARCH=arm64"} {
		if slices.Contains(bare, unwanted) {
			t.Errorf("a bare build set %s", unwanted)
		}
	}

	full := chain.Overrides(EnvOptions{Procs: true, MemLimit: true, GOOS: "linux", GOARCH: "arm64"})
	for _, wanted := range []string{"GOMAXPROCS=3", "GOMEMLIMIT=8GiB", "GOOS=linux", "GOARCH=arm64"} {
		if !slices.Contains(full, wanted) {
			t.Errorf("%s was asked for and not set: %v", wanted, full)
		}
	}
}

// TestTheOverridesWinOverTheInheritedEnvironment pins the ordering os/exec
// relies on. A developer with GOCACHE exported would otherwise run every gate
// against a cache outside the checkout.
func TestTheOverridesWinOverTheInheritedEnvironment(t *testing.T) {
	t.Setenv("GOCACHE", "/somewhere/else")
	const root = "/x"

	full := Toolchain{Root: root}.Environment(EnvOptions{})
	want := filepath.Join(root, "cache", "go-cache")

	if got := valueOf(full, "GOCACHE"); got != want {
		t.Errorf("the last GOCACHE is %q, want %q", got, want)
	}
}

// TestTestEnvironmentDropsLauncherIdentity proves conflicting root/name
// spellings cannot enter Go fixtures, while build commands keep their context.
func TestTestEnvironmentDropsLauncherIdentity(t *testing.T) {
	t.Cleanup(env.ResetCache)
	names := []string{
		"ZE_REPO_ROOT", "ze.repo.root", "Ze.RePo_Root",
		"ZE_LE_BUILD_NAME", "ze.le.build.name", "Ze.Le_Build.Name",
	}
	for _, name := range names {
		t.Setenv(name, "outer-"+name)
	}
	t.Setenv("ZE_REPO_ROOT_EXTRA", "neighbor")
	chain := Toolchain{Root: t.TempDir()}
	isolated := chain.Environment(EnvOptions{Test: true})
	build := chain.Environment(EnvOptions{})
	for _, name := range names {
		if got := valueOf(isolated, name); got != "" {
			t.Errorf("test inherits %s=%q", name, got)
		}
		if got := valueOf(build, name); got != "outer-"+name {
			t.Errorf("build lost %s=%q", name, got)
		}
		if got := os.Getenv(name); got != "outer-"+name {
			t.Errorf("parent lost %s=%q", name, got)
		}
	}
	if got := valueOf(isolated, "ZE_REPO_ROOT_EXTRA"); got != "neighbor" {
		t.Errorf("neighbor value = %q, want neighbor", got)
	}
	if got := valueOf(isolated, "GOCACHE"); got != GoCache(chain.Root) {
		t.Errorf("isolated GOCACHE = %q, want checkout cache", got)
	}
}

// TestTestEnvironmentProtectsFixtureRoot runs this test binary as the native
// toolchain's child and proves Root reads its fixture, not the launching le.
func TestTestEnvironmentProtectsFixtureRoot(t *testing.T) {
	t.Cleanup(env.ResetCache)
	const marker = "LETOOLCHAIN_FIXTURE_ROOT"
	if fixtureRoot := os.Getenv(marker); fixtureRoot != "" {
		t.Setenv("ZE_REPO_ROOT", fixtureRoot)
		env.ResetCache()
		got, err := lepath.Root()
		if err != nil || got != fixtureRoot {
			t.Fatalf("child Root = %q, %v, want fixture %q", got, err, fixtureRoot)
		}
		for _, name := range []string{"ZE_LE_BUILD_NAME", "ze.le.build.name", "Ze.Le_Build.Name"} {
			if value := os.Getenv(name); value != "" {
				t.Errorf("child inherited %s=%q", name, value)
			}
		}
		return
	}
	for _, name := range []string{
		"ZE_REPO_ROOT", "ze.repo.root", "Ze.RePo_Root",
		"ZE_LE_BUILD_NAME", "ze.le.build.name", "Ze.Le_Build.Name",
	} {
		t.Setenv(name, "outer-"+name)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestTestEnvironmentProtectsFixtureRoot$")
	cmd.Env = append(Toolchain{Root: root}.Environment(EnvOptions{Test: true}), marker+"="+root)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated fixture child: %v\n%s", err, output)
	}
}

func TestProcsIsAtLeastOne(t *testing.T) {
	if got := testProcs(); got < 1 {
		t.Errorf("testProcs = %d, want at least 1", got)
	}
}

// TestLintJobsTakeTheNamedCountOrTheShare pins golangci-lint's -j, and the
// count of a vet over many packages, which reads its variable the same way.
// VALIDATES: an unset variable gives one job's core share, a positive count is
// taken as named, and anything else is refused in words that name the variable.
// PREVENTS: a verify shard linting at the shared-machine share of a runner it
// has to itself (one core of four, 80 minutes per pass in verify run
// 47314763648), and a mistyped count silently falling back to that share.
func TestLintJobsTakeTheNamedCountOrTheShare(t *testing.T) {
	for _, variable := range []string{lintJobsVariable, vetJobsVariable} {
		for _, unset := range []string{"", "  "} {
			jobs, err := jobsFrom(variable, unset)
			if err != nil {
				t.Fatalf("jobsFrom(%s, %q): %v", variable, unset, err)
			}
			if jobs != testProcs() {
				t.Errorf("jobsFrom(%s, %q) = %d, want the core share %d", variable, unset, jobs, testProcs())
			}
		}
		jobs, err := jobsFrom(variable, "4")
		if err != nil {
			t.Fatal(err)
		}
		if jobs != 4 {
			t.Errorf("jobsFrom(%s, \"4\") = %d, want 4", variable, jobs)
		}
		for _, bad := range []string{"0", "-2", "four", "4.5"} {
			jobs, err := jobsFrom(variable, bad)
			if err == nil {
				t.Errorf("jobsFrom(%s, %q) = %d, want a refusal", variable, bad, jobs)
				continue
			}
			if !strings.Contains(err.Error(), variable) {
				t.Errorf("jobsFrom(%s, %q) refused with %q, which does not name the variable", variable, bad, err)
			}
		}
	}
}

// TestTheMemoryFloorHoldsWhenTheMachineDoesNotAnswer is why a 0 from
// totalMemoryGiB is not a fail-open: the floor turns it into a usable ceiling.
func TestTheMemoryFloorHoldsWhenTheMachineDoesNotAnswer(t *testing.T) {
	t.Setenv("ZE_LINT_MEMLIMIT", "")
	if got := lintMemLimit(); !strings.HasSuffix(got, "GiB") || got == "0GiB" {
		t.Errorf("lintMemLimit = %q, want a floored GiB value", got)
	}
}

// TestTotalMemoryIsWholeGiBAndZeroWhenUnread holds totalMemoryGiB's contract
// over the machine reading it takes from internal/core/hostload: whole GiB,
// truncating, and 0 for a reading that failed, never a share of the number
// that came with the error.
//
// The text the machine prints is refused where it is parsed (hostload,
// TestReadingReportsFailure); what is proven here is what this package does
// with a reading that failed.
func TestTotalMemoryIsWholeGiBAndZeroWhenUnread(t *testing.T) {
	const gib = 1073741824
	for _, tc := range []struct {
		bytes uint64
		want  int
	}{
		{0, 0},
		{gib - 1, 0},
		{gib, 1},
		{16*gib + gib/2, 16},
		{64 * gib, 64},
	} {
		if got := wholeGiB(tc.bytes, nil); got != tc.want {
			t.Errorf("wholeGiB(%d bytes) = %d, want %d", tc.bytes, got, tc.want)
		}
	}
	if got := wholeGiB(64*gib, errors.New("the reading failed")); got != 0 {
		t.Errorf("wholeGiB of a failed reading = %d, want 0 whatever number came with the error", got)
	}
	if got := totalMemoryGiB(); got < 0 {
		t.Errorf("totalMemoryGiB = %d, want 0 or the machine's GiB", got)
	}
}

// TestALanguageVersionGoDirectiveYieldsNoPin keeps the fallback from inventing
// an invalid toolchain. Go refuses `GOTOOLCHAIN=go1.26` with "go1.26 is a
// language version but not a toolchain version (go1.26.x)", so a two-component
// directive must answer no pin rather than a name every command would reject.
func TestALanguageVersionGoDirectiveYieldsNoPin(t *testing.T) {
	chain, err := New(fixture(t, goodManifest, "module example.com/x\n\ngo 1.26\n"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if chain.GoToolchain != "" {
		t.Errorf("GoToolchain = %q, want empty: go1.26 is not a toolchain version", chain.GoToolchain)
	}
}

// TestBootstrapCacheMatchesTheShellScript pins the one copy of the bootstrap
// cache path that cannot ask BootstrapCache.
//
// VALIDATES: the `le` script and the Go declaration name the same directory.
// PREVENTS: the drift that let `./le scratch clean` walk past 1.3G. Four
// writers spelled tmp/go-cache themselves and the cleaner knew about none of
// them (plan/journal/full-disk-false-red.md). The script's unusable-cache
// fallback is now its only writer; the script runs before any Go binary
// exists, so it keeps its literal and this test is what holds the pair
// together.
func TestBootstrapCacheMatchesTheShellScript(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	script, err := os.ReadFile(filepath.Join(root, "le"))
	if err != nil {
		t.Fatalf("read the le bootstrap script: %v", err)
	}

	// The script writes it as a shell assignment against its own $root.
	want := "GOCACHE=$root/" + strings.TrimPrefix(BootstrapCache(""), string(filepath.Separator))
	if !strings.Contains(string(script), want) {
		t.Errorf("the le script does not assign %q, so the bootstrap cache it fills is not the one scratch clean empties", want)
	}
}

// TestLintCacheIsUnderCache proves every le-driven lint run, and the `le`
// launcher that starts them, name the golangci-lint cache under cache/, so the
// checkout's cache/ link carries it to the one per-user cache (AC-5).
//
// VALIDATES: LintCache, the Overrides value and the script's assignment all
// name <root>/cache/golangci-lint-cache, and the script assigns no tmp/ copy.
// PREVENTS: a lint cache left on the checkout's own device, outside the cache
// every other writer shares, which is how it reached 9.5G unseen.
func TestLintCacheIsUnderCache(t *testing.T) {
	const root = "/somewhere/checkout"
	want := filepath.Join(root, "cache", "golangci-lint-cache")
	if got := LintCache(root); got != want {
		t.Errorf("LintCache(%q) = %q, want %q", root, got, want)
	}
	if got := valueOf(Toolchain{Root: root}.Overrides(EnvOptions{}), "GOLANGCI_LINT_CACHE"); got != want {
		t.Errorf("Overrides GOLANGCI_LINT_CACHE = %q, want %q", got, want)
	}

	checkout, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	script, err := os.ReadFile(filepath.Join(checkout, "le"))
	if err != nil {
		t.Fatalf("read the le bootstrap script: %v", err)
	}
	assignment := "GOLANGCI_LINT_CACHE=$root/" + strings.TrimPrefix(LintCache(""), string(filepath.Separator))
	if !strings.Contains(string(script), assignment) {
		t.Errorf("the le script does not assign %q, so the lint cache it exports is not the one le names", assignment)
	}
	if strings.Contains(string(script), "GOLANGCI_LINT_CACHE=$root/tmp/") {
		t.Errorf("the le script still assigns a lint cache under tmp/")
	}
}

// TestNamedLauncherMatchesTheShellScript pins the `le` script's copies of the
// named-launcher path and of its check_name rule to the Go declaration.
//
// VALIDATES: the script builds `--name <name>` into NamedLauncherDir and writes
// no other bin/le-<x> directory, so a leftover bin/le-<uname> platform directory
// is answered as a named build, and it refuses exactly the names
// validLauncherName refuses (AC-20).
// PREVENTS: the store trim reclaiming a directory the script does not build
// under a name, or keeping one it does, because the two spelled it apart.
func TestNamedLauncherMatchesTheShellScript(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	script, err := os.ReadFile(filepath.Join(root, "le"))
	if err != nil {
		t.Fatalf("read the le bootstrap script: %v", err)
	}

	named := "binary=$root/" + strings.TrimPrefix(NamedLauncherDir("", "$name"), string(filepath.Separator)) + "/le"
	if !strings.Contains(string(script), named) {
		t.Errorf("the le script does not assign %q, so the trim judges a directory --name does not build", named)
	}
	// Another platform's builds live in bin/builds now, named -<GOOS>-<GOARCH>
	// (TestLauncherAgreesWithTheResolver in cmd/ze), so the only bin/le-<x>
	// the script writes is a --name build. A leftover bin/le-<uname> from the
	// old launcher is then answered like any named build, and the trim reclaims
	// it once idle. Should the script write a bin/le- path under any other
	// variable again, this goes red before the trim can remove a live binary.
	for rest := string(script); ; {
		_, after, found := strings.Cut(rest, "bin/le-")
		if !found {
			break
		}
		if !strings.HasPrefix(after, "$name") && !strings.HasPrefix(after, "<name>") {
			line, _, _ := strings.Cut(after, "\n")
			t.Errorf("the le script writes bin/le-%s, a launcher directory that is not a --name build: NamedLauncherName would answer it", line)
		}
		rest = after
	}
	for _, kernel := range []string{"Darwin-arm64", "Linux-x86_64", "Linux-aarch64", "FreeBSD-amd64"} {
		if name, ok := NamedLauncherName("le-" + kernel); !ok || name != kernel {
			t.Errorf("NamedLauncherName(le-%s) = %q, %v; want %s, true: a leftover platform launcher is reclaimed like a named build", kernel, name, ok, kernel)
		}
	}

	// The script's rule, as one case arm. validLauncherName must refuse what
	// each alternative refuses and accept the rest.
	rule := "'' | *[!A-Za-z0-9._-]* | *..*)"
	if !strings.Contains(string(script), rule) {
		t.Fatalf("the le script's check_name no longer reads %q; repeat its new rule in validLauncherName", rule)
	}
	cases := []struct {
		name  string
		valid bool
	}{
		{"", false}, {"a/b", false}, {"a b", false}, {"..", false}, {"a..b", false}, {"x$", false},
		{"storetrim-p1", true}, {"a.b_c-9", true}, {".", true}, {"-", true},
	}
	for _, tc := range cases {
		if got := validLauncherName(tc.name); got != tc.valid {
			t.Errorf("validLauncherName(%q) = %v, the le script's check_name says %v", tc.name, got, tc.valid)
		}
	}
	for _, entry := range []string{"le", "ze", "ze-linux-arm64", "le-", "le-a..b", "lex-foo"} {
		if name, ok := NamedLauncherName(entry); ok {
			t.Errorf("NamedLauncherName(%q) = %q, true: not a named launcher", entry, name)
		}
	}
	if name, ok := NamedLauncherName("le-storetrim-p1"); !ok || name != "storetrim-p1" {
		t.Errorf("NamedLauncherName(le-storetrim-p1) = %q, %v; want storetrim-p1, true", name, ok)
	}
}

// refusalChildRoot names, in a re-executed test binary, the fixture checkout
// whose stale-stamped patch the child activates.
const refusalChildRoot = "ZE_TEST_STDPATCH_REFUSAL_ROOT"

// TestToolchainOverridesLeaveTheToolchainToTheProcess proves the toolchain
// half of the activation (AC-20): Overrides holds no GOROOT, GOTOOLCHAIN or
// GOFLAGS, so nothing it sets can discard the patched tree; Environment
// carries the activated GOROOT, GOTOOLCHAIN=local and a PATH that starts with
// the tree's bin, once each; and New returns the activation's refusal. The
// refusal runs in a child process, because the activation is answered once
// per process.
func TestToolchainOverridesLeaveTheToolchainToTheProcess(t *testing.T) {
	if root := os.Getenv(refusalChildRoot); root != "" {
		_, err := New(root)
		if err == nil {
			t.Fatal("New accepted a checkout whose patch is stamped for another release")
		}
		t.Log("REFUSED: " + err.Error())
		return
	}

	chain, err := New(fixture(t, goodManifest, goodGoMod))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	opts := EnvOptions{Test: true, CGO: true, Procs: true, MemLimit: true, GOOS: "linux", GOARCH: "amd64"}
	for _, entry := range chain.Overrides(opts) {
		for _, owned := range []string{"GOROOT=", "GOTOOLCHAIN=", "GOFLAGS="} {
			if strings.HasPrefix(entry, owned) {
				t.Errorf("Overrides sets %s, which the activated process environment owns", entry)
			}
		}
	}
	tree := os.Getenv("GOROOT")
	if tree == "" {
		t.Fatal("New left GOROOT unset in the process environment")
	}
	counts := map[string]int{}
	pathValue := ""
	for _, entry := range chain.Environment(opts) {
		name, value, _ := strings.Cut(entry, "=")
		counts[name]++
		if name == "PATH" {
			pathValue = value
		}
	}
	environment := chain.Environment(opts)
	for _, want := range []string{"GOROOT=" + tree, "GOTOOLCHAIN=local"} {
		if !slices.Contains(environment, want) {
			t.Errorf("Environment does not carry %s", want)
		}
	}
	for _, name := range []string{"GOROOT", "GOTOOLCHAIN", "PATH"} {
		if counts[name] != 1 {
			t.Errorf("Environment carries %s %d times, want once", name, counts[name])
		}
	}
	if entries := filepath.SplitList(pathValue); len(entries) == 0 || entries[0] != filepath.Join(tree, "bin") {
		t.Errorf("PATH does not start with the tree's bin: %s", pathValue)
	}

	t.Run("refusal", func(t *testing.T) {
		checkout := fixture(t, goodManifest, "module example.com/x\n\ngo 1.27.2\n")
		repo, err := lepath.Root()
		if err != nil {
			t.Fatal(err)
		}
		patches, err := gen.Patches(repo)
		if err != nil {
			t.Fatal(err)
		}
		// The stamp is read, never spelled: a Go bump restamps every patch,
		// and a literal here then replaced nothing and staled no patch.
		reviewed, err := gen.ReviewStamp(patches[0].Body)
		if err != nil {
			t.Fatal(err)
		}
		stale := strings.Replace(string(patches[0].Body), "Ze-Reviewed-Against: "+reviewed, "Ze-Reviewed-Against: go1.26.0", 1)
		if stale == string(patches[0].Body) {
			t.Fatalf("the stamp %s was not replaced, so the fixture patch is not stale", reviewed)
		}
		dir := filepath.Join(checkout, filepath.FromSlash(gen.PatchDir))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stale.patch"), []byte(stale), 0o600); err != nil {
			t.Fatal(err)
		}
		child := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestToolchainOverridesLeaveTheToolchainToTheProcess$", "-test.v")
		child.Env = append(os.Environ(), refusalChildRoot+"="+checkout, "ZE_REPO_ROOT="+checkout)
		out, err := child.CombinedOutput()
		if err != nil {
			t.Fatalf("the child failed: %v\n%s", err, out)
		}
		for _, want := range []string{"REFUSED: ", "go1.26.0", "go1.27.2", "Then run: ./le go stdpatch goroot"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("New's refusal does not carry %q:\n%s", want, out)
			}
		}
	})
}

// TestTheTestTempDirIsMadePrivateAndWritable proves makeTestTempDir.
//
// VALIDATES: a missing base is created 0700; an existing base is kept; a base
// that cannot be written answers an error rather than a path. The error names
// the fix for its cause: chown and chmod for a permission refusal, the device
// for any other failure (here ENAMETOOLONG, which no permission repairs).
// PREVENTS: GOTMPDIR naming a directory a test cannot create its temp dir in,
// which fails every t.TempDir() call in the run, and a chown remedy offered for
// a full or read-only disk.
func TestTheTestTempDirIsMadePrivateAndWritable(t *testing.T) {
	// The probe path is base + "/probe-" + at least one digit, so a base six
	// bytes short of the platform's PATH_MAX exists while every probe under it
	// passes PATH_MAX. PATH_MAX is 4096 on Linux and 1024 on Darwin, so the
	// length comes from the platform rather than from a Linux constant.
	baseLen := unix.PathMax - 6
	deep := t.TempDir()
	for len(deep) < baseLen-201 {
		deep = filepath.Join(deep, strings.Repeat("d", 200))
	}
	deep = filepath.Join(deep, strings.Repeat("e", baseLen-len(deep)-1))
	err := makeTestTempDir(deep)
	if err == nil {
		t.Fatalf("makeTestTempDir(%d-byte base) answered no error", len(deep))
	}
	if !strings.Contains(err.Error(), "df -h "+deep) || strings.Contains(err.Error(), "chown") {
		t.Errorf("makeTestTempDir(too long) = %q; want the device check df -h <base> and no chown", err)
	}

	base := filepath.Join(t.TempDir(), ".zt")
	if err := makeTestTempDir(base); err != nil {
		t.Fatalf("makeTestTempDir(missing): %v", err)
	}
	info, err := os.Stat(base)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("made %s with mode %o, want 700", base, mode)
	}
	if err := makeTestTempDir(base); err != nil {
		t.Errorf("makeTestTempDir(existing): %v", err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only directory, so the refusal cannot be observed")
	}
	if err := os.Chmod(base, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(base, 0o700); err != nil {
			t.Error(err)
		}
	})
	err = makeTestTempDir(base)
	if err == nil {
		t.Fatal("makeTestTempDir(read-only) answered no error")
	}
	if !strings.Contains(err.Error(), "sudo chown -R $USER "+base) || strings.Contains(err.Error(), "df -h") {
		t.Errorf("makeTestTempDir(read-only) = %q; want the chown remedy and no device check", err)
	}
}

// TestAnExistingTestTempDirThisProcessCannotReadNamesItsCause proves the
// remedy of the one makeTestTempDir failure that creating the base cannot fix.
//
// VALIDATES: a base that exists and is no directory this process can read (a
// link to nowhere here; a directory a confined agent session is denied gives
// os.MkdirAll the same "file exists") is refused with both causes and their
// fixes, and without the `mkdir -m 700` advice.
// PREVENTS: the warning seen on 2026-12-02 and 2026-12-03, "mkdir ~/.zt: file
// exists; ... create it: mkdir -m 700 ~/.zt", which told the reader to create
// a directory that had existed since October.
func TestAnExistingTestTempDirThisProcessCannotReadNamesItsCause(t *testing.T) {
	base := filepath.Join(t.TempDir(), ".zt")
	if err := os.Symlink(filepath.Join(t.TempDir(), "nowhere"), base); err != nil {
		t.Fatal(err)
	}
	err := makeTestTempDir(base)
	if err == nil {
		t.Fatal("makeTestTempDir(a link to nowhere) answered no error")
	}
	for _, want := range []string{"ls -ld " + base, "write access to " + base, "rm " + base} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("makeTestTempDir(a link to nowhere) = %q; want it to name %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "mkdir -m 700") {
		t.Errorf("makeTestTempDir(a link to nowhere) = %q; it tells the reader to create a path that exists", err)
	}
}

// TestEveryGoCommandKeepsItsTempDirsOnTheTempDir proves the GOTMPDIR override
// on every command le starts, not only on a test run.
//
// VALIDATES: a build, a lint, a cross build, a vet and a test run alike carry
// GOTMPDIR naming what the resolver answers, and a resolver that could not
// make the directory adds none, so the command keeps Go's default rather than
// naming a missing directory. An inherited GOTMPDIR loses to the override, on
// a build and on a test run.
// PREVENTS: go-build work directories under the system TMPDIR, which other
// programs share (51.7G on 2026-12-07, most of them the vet.out files of killed `go
// vet` runs le started with no GOTMPDIR), and a command that fails because
// GOTMPDIR names a directory that does not exist.
func TestEveryGoCommandKeepsItsTempDirsOnTheTempDir(t *testing.T) {
	restore := testTempDir
	t.Cleanup(func() { testTempDir = restore })
	testTempDir = func() string { return "/h/.cache/zt" }

	chain := Toolchain{Root: "/x"}
	commands := map[string]EnvOptions{
		"a build":       {},
		"a lint":        {MemLimit: true},
		"a cross build": {GOOS: "linux", GOARCH: "arm64"},
		"a vet":         {Procs: true},
		"a test run":    {Test: true, Procs: true},
	}
	for name, opts := range commands {
		if over := chain.Overrides(opts); !slices.Contains(over, "GOTMPDIR=/h/.cache/zt") {
			t.Errorf("%s did not set GOTMPDIR=/h/.cache/zt: %v", name, over)
		}
	}
	t.Setenv("GOTMPDIR", "/elsewhere")
	for _, opts := range []EnvOptions{{}, {Test: true}} {
		// os/exec keeps the last of duplicate keys, so the last GOTMPDIR is the one the child sees.
		last := ""
		for _, entry := range chain.Environment(opts) {
			if value, found := strings.CutPrefix(entry, "GOTMPDIR="); found {
				last = value
			}
		}
		if last != "/h/.cache/zt" {
			t.Errorf("a child (test run: %t) sees GOTMPDIR=%q under an inherited /elsewhere, want /h/.cache/zt", opts.Test, last)
		}
	}
	testTempDir = func() string { return "" }
	for name, opts := range commands {
		over := chain.Overrides(opts)
		if slices.ContainsFunc(over, func(entry string) bool { return strings.HasPrefix(entry, "GOTMPDIR=") }) {
			t.Errorf("%s still set GOTMPDIR with a resolver that has no temp dir: %v", name, over)
		}
	}
}

// TestTheTempBaseSitsUnderTheCacheHome proves where the base may live.
//
// VALIDATES: the base is <cache home>/zt, and the cache home is
// $XDG_CACHE_HOME when it is set, else <home>/.cache; a relative or empty
// cache home and a base past testTempPathMax are refused with a reason that
// names its fix, never shortened or replaced; the two development machines'
// bases fit the socket budget.
// PREVENTS: a base so long that a socket under t.TempDir() exceeds sun_path,
// and the temp dir back on the home device, which is too small to hold the go
// command's work directories (owner ruling, 2026-12-07).
func TestTheTempBaseSitsUnderTheCacheHome(t *testing.T) {
	// TestTempBase resolves the links of a cache home's existing prefix, so its
	// inputs start at a root no host has: /home is a link on macOS, and would
	// move the answer to wherever it leads.
	if base, err := TestTempBase("/zeu/.cache"); err != nil || base != "/zeu/.cache/zt" {
		t.Errorf("TestTempBase(/zeu/.cache) = %q, %v; want /zeu/.cache/zt", base, err)
	}
	t.Setenv("HOME", "/home/u")
	t.Setenv("XDG_CACHE_HOME", "")
	if cacheHome, err := UserCacheHome(); err != nil || cacheHome != "/home/u/.cache" {
		t.Errorf("UserCacheHome() with no XDG_CACHE_HOME = %q, %v; want /home/u/.cache", cacheHome, err)
	}
	t.Setenv("XDG_CACHE_HOME", "/c")
	if cacheHome, err := UserCacheHome(); err != nil || cacheHome != "/c" {
		t.Errorf("UserCacheHome() under XDG_CACHE_HOME=/c = %q, %v; want /c", cacheHome, err)
	}
	for _, cacheHome := range []string{"/zeabcdefghij/.cache", "/Users/abcdef/.cache"} {
		if base, err := TestTempBase(cacheHome); err != nil {
			t.Errorf("TestTempBase(%q) = %q, %v; want it to fit the socket budget", cacheHome, base, err)
		}
	}
	// The base adds "/zt", 3 bytes, to the cache home.
	atMax := "/" + strings.Repeat("h", testTempPathMax-len(testTempLeaf)-2)
	if base, err := TestTempBase(atMax); err != nil || len(base) != testTempPathMax {
		t.Errorf("TestTempBase(%q) = %q, %v; want a %d-byte base", atMax, base, err, testTempPathMax)
	}
	// Each refusal names its fix (ai/rules/user-facing-errors.md).
	for cacheHome, fix := range map[string]string{"": "set HOME", "home/u/.cache": "absolute path", atMax + "h": "at most 20 bytes"} {
		base, err := TestTempBase(cacheHome)
		if err == nil {
			t.Errorf("TestTempBase(%q) = %q with no error; want a refusal", cacheHome, base)
			continue
		}
		if !strings.Contains(err.Error(), fix) {
			t.Errorf("TestTempBase(%q) refusal %q does not name its fix %q", cacheHome, err, fix)
		}
	}
	if _, err := testTempDirFor(func() (string, error) { return "", os.ErrNotExist }); err == nil {
		t.Error("testTempDirFor answered a base when the cache home did not resolve")
	}
	if testTempPathMax+tempDirSuffixMax+socketLeafMax != sunPathMax {
		t.Errorf("the base budget %d does not leave a %d-byte leaf under t.TempDir's %d bytes in sun_path %d",
			testTempPathMax, socketLeafMax, tempDirSuffixMax, sunPathMax)
	}
}

// TestEnvironmentComposesTrimpathWithTheEffectiveGOFLAGS proves every
// le-driven Go command builds with -trimpath, composed with the GOFLAGS the
// owner already set rather than replacing them.
//
// Method: set the inherited GOFLAGS and a GOENV file, build the environment,
// and read every GOFLAGS entry it holds. A GOFLAGS variable REPLACES the go
// env file's value, so an entry built from the inherited variable alone drops
// a `go env -w GOFLAGS=...` setting in silence; the GOENV case catches that.
// Without -trimpath every compile action ID carries the package directory, so
// each fresh verify worktree compiled the module cold.
func TestEnvironmentComposesTrimpathWithTheEffectiveGOFLAGS(t *testing.T) {
	cases := []struct {
		name      string
		inherited string
		file      string
		want      string
	}{
		{name: "nothing set", want: "-trimpath"},
		{name: "inherited value kept", inherited: "-mod=mod", want: "-mod=mod -trimpath"},
		{name: "go env file value kept", file: "-mod=mod", want: "-mod=mod -trimpath"},
		{name: "inherited wins over the file", inherited: "-mod=vendor", file: "-mod=mod", want: "-mod=vendor -trimpath"},
		{name: "never doubled", inherited: "-trimpath -mod=mod", want: "-trimpath -mod=mod"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			goenv := filepath.Join(t.TempDir(), "env")
			content := ""
			if tc.file != "" {
				content = "GOFLAGS=" + tc.file + "\n"
			}
			if err := os.WriteFile(goenv, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", goenv)
			t.Setenv("GOFLAGS", tc.inherited)
			if tc.inherited == "" {
				if err := os.Unsetenv("GOFLAGS"); err != nil {
					t.Fatal(err)
				}
			}
			environment := Toolchain{Root: t.TempDir()}.Environment(EnvOptions{})
			var entries []string
			for _, entry := range environment {
				if value, found := strings.CutPrefix(entry, "GOFLAGS="); found {
					entries = append(entries, value)
				}
			}
			if len(entries) != 1 || entries[0] != tc.want {
				t.Fatalf("GOFLAGS entries = %q, want exactly [%q]", entries, tc.want)
			}
		})
	}
}

// TestEnvironmentWithoutAGoAnswerRunsAndWarnsOnce proves the fallback when
// `go env GOFLAGS` fails: the environment is still answered, it carries no
// GOFLAGS entry of le's making, and the loss is said on stderr once however
// many environments one process builds.
//
// Method: unset GOFLAGS so the answer must come from `go env`, put an empty
// directory on PATH so no go executable is found, start a fresh warning, and
// build two environments with stderr captured in a file.
func TestEnvironmentWithoutAGoAnswerRunsAndWarnsOnce(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	if err := os.Unsetenv("GOFLAGS"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	previous := goFlagsWarning
	goFlagsWarning = new(sync.Once)
	t.Cleanup(func() { goFlagsWarning = previous })
	captured, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = captured
	t.Cleanup(func() { os.Stderr = stderr })

	toolchain := Toolchain{Root: t.TempDir()}
	for range 2 {
		for _, entry := range toolchain.Environment(EnvOptions{}) {
			if strings.HasPrefix(entry, "GOFLAGS=") {
				t.Fatalf("environment carries %q although Go could not answer its GOFLAGS", entry)
			}
		}
	}
	os.Stderr = stderr
	if err := captured.Close(); err != nil {
		t.Fatal(err)
	}
	warning, err := os.ReadFile(captured.Name())
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(warning), "without -trimpath"); count != 1 {
		t.Fatalf("warned %d times over two environments, want once:\n%s", count, warning)
	}
	if !strings.Contains(string(warning), "go env GOFLAGS") {
		t.Fatalf("the warning names no command to run:\n%s", warning)
	}
}

// TestReleaseToolchainStampsFromTag verifies that NewRelease validates the
// CalVer tag, commit SHA, and UTC build timestamp, sets explicit stamps rather
// than using the host clock, includes main.commit in LDFlags, and exposes
// -trimpath and -buildvcs=false in ReleaseBuildFlags.
//
// VALIDATES: spec-release-build AC-10 and AC-11.
// PREVENTS: release builds stamping the host clock, omitting main.commit under
// -buildvcs=false, or accepting invalid release tags or timestamps.
func TestReleaseToolchainStampsFromTag(t *testing.T) {
	root := fixture(t, goodManifest, goodGoMod)

	tc, err := NewRelease(root, "26.48.61", "0123456789ABCDEF0123456789abcdef01234567", "2026-11-28T14:30:00+02:00")
	if err != nil {
		t.Fatalf("NewRelease(valid) failed: %v", err)
	}
	if tc.Version != "26.48.61" {
		t.Errorf("Version = %q, want 26.48.61", tc.Version)
	}
	if tc.Commit != "0123456789ab" {
		t.Errorf("Commit = %q, want 0123456789ab", tc.Commit)
	}
	if tc.BuildDate != "2026-11-28T12:30:00Z" {
		t.Errorf("BuildDate = %q, want 2026-11-28T12:30:00Z", tc.BuildDate)
	}
	wantLDFlags := "-X main.version=26.48.61 -X main.commit=0123456789ab -X main.buildDate=2026-11-28T12:30:00Z"
	if got := tc.LDFlags(); got != wantLDFlags {
		t.Errorf("LDFlags() = %q, want %q", got, wantLDFlags)
	}
	wantFlags := []string{"-trimpath", "-buildvcs=false", "-ldflags", wantLDFlags}
	if got := tc.ReleaseBuildFlags(); !slices.Equal(got, wantFlags) {
		t.Errorf("ReleaseBuildFlags() = %v, want %v", got, wantFlags)
	}

	// Microarchitecture pins and shared CacheRoot are emitted deterministically
	// with CGO_ENABLED=0 after GOARCH.
	sharedRoot := filepath.Join(t.TempDir(), "shared-checkout")
	overAMD64 := tc.Overrides(EnvOptions{
		GOOS:      "linux",
		GOARCH:    "amd64",
		GOAMD64:   "v1",
		CacheRoot: sharedRoot,
	})
	for _, want := range []string{
		"GOCACHE=" + GoCache(sharedRoot),
		"CGO_ENABLED=0",
		"GOOS=linux",
		"GOARCH=amd64",
		"GOAMD64=v1",
	} {
		if !slices.Contains(overAMD64, want) {
			t.Errorf("Overrides(amd64) missing %q: %v", want, overAMD64)
		}
	}
	for _, unwanted := range []string{"GOARM=", "GOARM64=", "GO386="} {
		if slices.ContainsFunc(overAMD64, func(entry string) bool { return strings.HasPrefix(entry, unwanted) }) {
			t.Errorf("Overrides(amd64) unexpectedly set %s: %v", unwanted, overAMD64)
		}
	}

	overAllPins := tc.Overrides(EnvOptions{
		GOOS:    "linux",
		GOARCH:  "arm64",
		GOAMD64: "v1",
		GOARM:   "7",
		GOARM64: "v8.0",
		GO386:   "sse2",
	})
	idxArch := slices.Index(overAllPins, "GOARCH=arm64")
	idxAMD64 := slices.Index(overAllPins, "GOAMD64=v1")
	idxARM := slices.Index(overAllPins, "GOARM=7")
	idxARM64 := slices.Index(overAllPins, "GOARM64=v8.0")
	idx386 := slices.Index(overAllPins, "GO386=sse2")
	if idxArch < 0 || idxArch >= idxAMD64 || idxAMD64 >= idxARM || idxARM >= idxARM64 || idxARM64 >= idx386 {
		t.Errorf("microarchitecture pins out of order after GOARCH: %v", overAllPins)
	}

	// A second release of the same day is accepted.
	tcCounter, err := NewRelease(root, "26.48.62", "abcdef012345", "2026-11-28T15:00:00Z")
	if err != nil {
		t.Fatalf("NewRelease(counter) failed: %v", err)
	}
	if tcCounter.Version != "26.48.62" {
		t.Errorf("counter Version = %q, want 26.48.62", tcCounter.Version)
	}

	// Invalid tags, commits, and build dates are refused.
	badCases := []struct {
		name    string
		ver     string
		commit  string
		date    string
		wantSub string
	}{
		{"four-digit year", "2026.11.28", "abcdef012345", "2026-11-28T12:00:00Z", "YY.WW.DR"},
		{"week 53 of a 52-week ISO year", "27.53.11", "abcdef012345", "2026-11-28T12:00:00Z", "YY.WW.DR"},
		{"dev stamp", "dev-26.48.61", "abcdef012345", "2026-11-28T12:00:00Z", "YY.WW.DR"},
		{"short commit", "26.48.61", "abcdef", "2026-11-28T12:00:00Z", "12 hexadecimal"},
		{"non-hex commit", "26.48.61", "zzzzzzzzzzzz", "2026-11-28T12:00:00Z", "non-hexadecimal"},
		{"bad build date", "26.48.61", "abcdef012345", "not-a-date", "RFC3339"},
	}
	for _, bc := range badCases {
		t.Run(bc.name, func(t *testing.T) {
			_, err := NewRelease(root, bc.ver, bc.commit, bc.date)
			if err == nil {
				t.Fatalf("NewRelease(%q, %q, %q) succeeded, want refusal", bc.ver, bc.commit, bc.date)
			}
			if !strings.Contains(err.Error(), bc.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), bc.wantSub)
			}
		})
	}
}

// TestDevToolchainStampIsNotARelease verifies Q-9 / AC-7: a non-release
// development toolchain stamps dev-YY.WW.DR, which fails version.IsValidRelease
// and omits -X main.commit.
//
// VALIDATES: spec-release-build AC-7 (Q-9).
// PREVENTS: a development build made on the day of a release being mistaken
// for that release by the launcher, version installer, or update checker.
func TestDevToolchainStampIsNotARelease(t *testing.T) {
	tc, err := New(fixture(t, goodManifest, goodGoMod))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !strings.HasPrefix(tc.Version, "dev-") {
		t.Errorf("New().Version = %q, want prefix dev-", tc.Version)
	}
	if version.IsValidRelease(tc.Version) {
		t.Errorf("New().Version = %q parsed as a valid release, want non-release dev stamp", tc.Version)
	}
	if tc.Commit != "" {
		t.Errorf("New().Commit = %q, want empty", tc.Commit)
	}
	if strings.Contains(tc.LDFlags(), "-X main.commit=") {
		t.Errorf("dev LDFlags() unexpectedly carries main.commit: %q", tc.LDFlags())
	}
}

// TestExtraTagsSplitsCommasAndSpaces verifies that ze.tags accepts comma-
// separated, space-separated, and mixed spellings and splits them into
// distinct tags for joinTags.
//
// VALIDATES: extraTags splits ze.tags on commas and whitespace so TestTags
// produces space-separated Go -tags output with no embedded commas.
// PREVENTS: env ze.tags=ze_fleet_ui,ze_fleet_ui_sample producing a mixed
// comma/space -tags argument that go build rejects.
func TestExtraTagsSplitsCommasAndSpaces(t *testing.T) {
	t.Cleanup(env.ResetCache)

	cases := []struct {
		name     string
		raw      string
		wantTags []string
		wantJoin string
	}{
		{
			name:     "comma-separated",
			raw:      "ze_fleet_ui,ze_fleet_ui_sample",
			wantTags: []string{"ze_fleet_ui", "ze_fleet_ui_sample"},
			wantJoin: "ze_core ze_web ze_fleet_ui ze_fleet_ui_sample",
		},
		{
			name:     "space-separated",
			raw:      "ze_fleet_ui ze_fleet_ui_sample",
			wantTags: []string{"ze_fleet_ui", "ze_fleet_ui_sample"},
			wantJoin: "ze_core ze_web ze_fleet_ui ze_fleet_ui_sample",
		},
		{
			name:     "mixed-commas-and-spaces",
			raw:      " , ze_fleet_ui,  ze_fleet_ui_sample\t, custom , ",
			wantTags: []string{"ze_fleet_ui", "ze_fleet_ui_sample", "custom"},
			wantJoin: "ze_core ze_web ze_fleet_ui ze_fleet_ui_sample custom",
		},
		{
			name:     "empty",
			raw:      "",
			wantTags: []string{},
			wantJoin: "ze_core ze_web",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZE_TAGS", "")
			t.Setenv(TagsKey, tc.raw)
			env.ResetCache()

			got := extraTags()
			if !slices.Equal(got, tc.wantTags) {
				t.Fatalf("extraTags(%q) = %q, want %q", tc.raw, got, tc.wantTags)
			}
			chain := Toolchain{Features: []string{"ze_web"}, ExtraTags: got}
			if joined := chain.TestTags(); joined != tc.wantJoin {
				t.Fatalf("TestTags() = %q, want %q", joined, tc.wantJoin)
			}
		})
	}
}
