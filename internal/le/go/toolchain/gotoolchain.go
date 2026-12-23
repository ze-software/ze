// Design: docs/architecture/core-design.md -- the Go toolchain environment le runs every build and test under
//
// Package gotoolchain provides the environment and argv for every le action
// that starts a Go command.
//
// The package DERIVES these values from the checkout instead of defining them
// here. A literal beside the source value in go.mod or feature-gates.txt would
// create two records of one fact. An unchecked copy can drift. The manifest read
// uses internal/le/repo/featuretags, which already reads this value for daemon builds.
//
// Five variables have behavior that their names do not show:
//
//   - GOCACHE resides inside the checkout, not under TMPDIR. A cache under
//     TMPDIR breaks the Unix-socket tests because socket paths exceed the kernel
//     limit. The cache resides at cache/, which is symlinked out of tree by
//     `./le scratch ensure`. Therefore, it survives a scratch wipe. A
//     detached verify worktree gets that link too, from EnsureCache at
//     extraction (internal/le/scratch, and internal/le/verify, sharedCacheLink),
//     so a worktree run shares this cache instead of building a private one from
//     cold. A tree that carries neither link resolves GOCACHE to a REAL
//     directory under itself, which costs a cold build and the disk to hold it.
//
//   - CGO_ENABLED defaults to 0. The race detector requires 1, and only a race
//     run requests it.
//
//   - GOROOT, GOTOOLCHAIN and the head of PATH are NOT set here. New calls
//     gen.Activate, which builds the patched GOROOT from the toolchain
//     go.mod pins and sets GOROOT to it, GOTOOLCHAIN to local and its bin
//     first on PATH in this process (docs/contributing/patching-the-standard-library.md).
//     Environment inherits the three with the rest of os.Environ(), so one
//     declaration decides the toolchain and no override can disagree with it.
//     Test children additionally prepend the launching native le's directory,
//     which carries le rather than a Go toolchain, for compiled tool fixtures.
//     The pin still matters: golangci-lint is a separate binary linked against
//     one version of go/types and decodes export data the toolchain writes, so
//     an ambient Go newer than the linter's build version fails every package
//     with "export data version N is greater than maximum supported version
//     M" (measured 2026-08-22, ambient 1.27.0 against a linter built with
//     1.26.6). The tree is built from the pinned toolchain, and local runs it.
//
//   - GOMAXPROCS limits each Go process or test run to a QUARTER of the cores.
//     Only a lint run and a vet over many packages can get more, where
//     ZE_LINT_JOBS or ZE_VET_JOBS names a count (the verify workflow does).
//
//   - GOTMPDIR, on every Go command le starts, is <cache home>/zt (TestTempDir),
//     where the cache home is $XDG_CACHE_HOME, else <home>/.cache: the root the
//     per-user cache hangs from, on the device that holds it. It is spelled
//     with every link resolved, because zefs refuses a store under a link and
//     tests open stores under t.TempDir(). The go command
//     writes its go-build work directory there, and Go 1.27's t.TempDir()
//     creates beneath it. It is never the system TMPDIR, which other programs share:
//     a go command removes its work directory only when it ends normally, so
//     a killed one leaves it (51.7G of them were measured under TMPDIR on
//     2026-12-07, most holding the vet.out files of killed `go vet` runs).
//     The store trim reaps this one (internal/le/scratch, trimTestTemp), and
//     in the GOTMPDIR a user set and in TMPDIR only the go-build directories
//     (trimFallbackTemp). The
//     owner ruled the cache device over the home device, which is too small
//     for the work directories (docs/contributing/running-commands.md,
//     "Design decisions"). TMPDIR itself is left alone: the socket helpers
//     that call os.MkdirTemp("") keep the directory they chose for path
//     length.
//
// PORT CORRECTION. The Python implementation returns an empty tag tuple when
// it cannot read feature-gates.txt. It also returns an empty tuple for a
// manifest that declares no ze_ tag. test_tags then renders `ze_core` alone.
// This output is byte-identical to core_tags. The core_tags docstring calls a
// reduced set "a defect everywhere else" because it excludes modules from
// compilation.
//
// All 156 gates build every argv from test_tags. Thus, all gates silently test
// a smaller product than the one that ships. New returns an error for both
// feature-list cases. It also returns an error for an unreadable go.mod.

package gotoolchain

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/hostload"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/internal/le/go/stdpatch/gen"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// DefaultTestTimeout is the per-test-binary timeout. The environment can
// override it.
const DefaultTestTimeout = "20m"

// coreTag is the build tag every flavor carries. The feature gates are added to
// it, never substituted for it.
const coreTag = "ze_core"

// The keys the three run-time knobs are read under. Two retain their established
// environment aliases so existing automation keeps reaching the same value.
const (
	// TagsKey specifies more build tags without a manifest change.
	TagsKey = "ze.tags"
	// TimeoutKey is the per-test-binary timeout.
	TimeoutKey = "ze.go.test.timeout"
	// MemLimitKey is the linter's soft heap ceiling.
	MemLimitKey = "ze.lint.memlimit"
	// LintJobsKey is the linter's worker count, its -j.
	LintJobsKey = "ze.lint.jobs"
)

// memLimitFloorGiB defines the minimum soft heap ceiling for a lint run. It
// protects systems where total memory cannot be determined. totalMemoryGiB
// returns 0 when the machine's memory reading fails. The floor then sets the
// ceiling to 4GiB instead of 0GiB. A 0GiB ceiling would make the linter thrash
// on every package.
const memLimitFloorGiB = 4

// memLimitDivisor allows a lint run to use one eighth of the RAM. Ze development
// uses machines with different RAM sizes. A fixed limit can equal one eighth of
// one machine's RAM and half of another machine's RAM.
const memLimitDivisor = 8

// procDivisor allows a Go test run to use one quarter of the cores.
const procDivisor = 4

// typeString is the env registry's word for a free-text value. It is a constant
// because three entries declare it and a typo in one of them would register a
// type nothing reads.
const typeString = "string"

var tagsEntry = env.MustRegister(env.EnvEntry{
	Key:         TagsKey,
	Type:        typeString,
	Default:     "",
	Description: "extra Go build tags every le-driven build and test carries, beyond the manifest",
	// Private keeps the key out of `ze env list`. It is a build-host knob and
	// an operator has nothing to do with it.
	Private: true,
})

var timeoutEntry = env.MustRegister(env.EnvEntry{
	Key:         TimeoutKey,
	Type:        typeString,
	Default:     DefaultTestTimeout,
	Description: "the per-test-binary timeout every le-driven `go test` carries",
	Aliases:     []string{"GO_TEST_TIMEOUT"},
	Private:     true,
})

var memLimitEntry = env.MustRegister(env.EnvEntry{
	Key:         MemLimitKey,
	Type:        typeString,
	Default:     "",
	Description: "the soft heap ceiling a golangci-lint run gets; derived from this machine's RAM when unset",
	Aliases:     []string{"ZE_LINT_MEMLIMIT"},
	Private:     true,
})

// lintJobsEntry overrides the one-job core share for golangci-lint alone.
// golangci-lint sets GOMAXPROCS to its -j, so on a 4-core GitHub runner the
// share (one core) ran the whole host pass single-threaded: 80 minutes, then
// "Timeout exceeded" (verify run 47314763648). A verify shard runs its stages
// one after another and shares the runner with nothing, so the workflow names
// the runner's cores here; a shared development machine leaves it unset.
var lintJobsEntry = env.MustRegister(env.EnvEntry{
	Key:         LintJobsKey,
	Type:        typeString,
	Default:     "",
	Description: "the worker count (-j) a golangci-lint run gets; one job's core share when unset",
	Aliases:     []string{"ZE_LINT_JOBS"},
	Private:     true,
})

// Toolchain is the environment and the command prefixes derived from one
// checkout. Every field is data a test can set, so a test drives the same code
// the command runs rather than a copy of it.
type Toolchain struct {
	// Root is the checkout every derived path is rooted at.
	Root string
	// Features is every ze_ gate tag the manifest declares, sorted.
	Features []string
	// GoToolchain is the pin from go.mod, or "" when go.mod declares none.
	GoToolchain string
	// Procs is the GOMAXPROCS cap a test run gets.
	Procs int
	// Timeout is the per-test-binary timeout.
	Timeout string
	// Version is the release or development identity every built binary carries.
	Version string
	// Commit is the 12-character VCS revision stamped into a release binary via
	// -X main.commit. Empty for non-release development builds.
	Commit string
	// BuildDate is when this invocation started (or the tagged commit's UTC
	// committer time for a release build), in UTC, to the second.
	BuildDate string
	// LintMemLimit is the soft heap ceiling a golangci-lint run gets.
	LintMemLimit string
	// LintJobs is the worker count, -j, a golangci-lint run gets. golangci-lint
	// also sets its own GOMAXPROCS to it.
	LintJobs int
	// ExtraTags is what ZE_TAGS added.
	ExtraTags []string
}

// New returns the toolchain for this checkout.
//
// New returns an error instead of a reduced tag set. An empty feature list
// builds a daemon with every feature excluded from compilation. The caller
// cannot distinguish that result from a defect in the subject under test.
func New(root string) (Toolchain, error) {
	features, err := repofeaturetags.DaemonTags(root)
	if err != nil {
		return Toolchain{}, err
	}

	pin, err := gen.Pin(root)
	if err != nil {
		return Toolchain{}, err
	}

	// Every caller is about to start a Go command, so a missing go is refused
	// here, once, rather than surfacing as exit 127 from whichever command runs
	// first.
	if _, err := exec.LookPath(goProgram); err != nil {
		return Toolchain{}, goMissing(pin)
	}

	// Every Go command compiles against the patched GOROOT. Under le the root
	// handler already activated it and this answers the same tree; in a test
	// binary this is the activation. The tree belongs to the checkout this
	// process runs in, which is root itself outside the fixtures of tests.
	// A refusal (a stale review stamp, a patch that no longer applies) is
	// New's error, because no command this toolchain starts could compile.
	checkout, err := lepath.Root()
	if err != nil {
		return Toolchain{}, err
	}
	if _, err := gen.Activate(checkout); err != nil {
		return Toolchain{}, err
	}

	lintJobs, err := jobsFrom(lintJobsVariable, env.Get(lintJobsEntry.Aliases[0]))
	if err != nil {
		return Toolchain{}, err
	}

	// A development build carries today's nightly name behind a dev- prefix
	// (dev-YY.WW.DR), which no release parser accepts, so it is never
	// mistaken for a release of the same day.
	now := time.Now()
	day, err := version.DayRelease(now, 0)
	if err != nil {
		return Toolchain{}, err
	}
	return Toolchain{
		Root:         root,
		Features:     features,
		GoToolchain:  pin,
		Procs:        testProcs(),
		Timeout:      timeoutFromEnv(),
		Version:      "dev-" + day.String(),
		BuildDate:    now.UTC().Format("2006-01-02T15:04:05Z"),
		LintMemLimit: lintMemLimit(),
		LintJobs:     lintJobs,
		ExtraTags:    extraTags(),
	}, nil
}

// jobsFrom answers a worker count: the value the variable holds, or one job's
// core share when it holds none. A value that is not a positive whole number is
// refused rather than replaced by the share, because the caller asked for a
// count and would not learn it was ignored.
func jobsFrom(variable, named string) (int, error) {
	trimmed := strings.TrimSpace(named)
	if trimmed == "" {
		return testProcs(), nil
	}
	jobs, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, jobsRefused(variable, named)
	}
	if jobs < 1 {
		return 0, jobsRefused(variable, named)
	}
	return jobs, nil
}

func jobsRefused(variable, named string) error {
	var what, fix textbuf.Buffer
	return opererr.New(
		what.Str(variable).Str(" is ").Quoted(named).Str(", which is not a worker count").String(),
		"a worker count is a positive whole number",
		fix.Str("unset ").Str(variable).Str(" to use one job's core share, or set it to a number such as ").
			Str(variable).Str("=4").String())
}

// NewRelease returns a Toolchain configured for a reproducible release build
// stamped from explicit tag metadata rather than the host clock.
//
// releaseVersion must parse as a strict YY.WW.DR release, commit
// must carry at least 12 hexadecimal characters (normalized to 12 lowercase
// characters), and buildDate must be an RFC3339 timestamp (normalized to UTC).
func NewRelease(root, releaseVersion, commit, buildDate string) (Toolchain, error) {
	parsed, err := version.ParseRelease(releaseVersion)
	if err != nil {
		return Toolchain{}, err
	}
	shortCommit, err := validateReleaseCommit(commit)
	if err != nil {
		return Toolchain{}, err
	}
	parsedDate, err := time.Parse(time.RFC3339, strings.TrimSpace(buildDate))
	if err != nil {
		return Toolchain{}, opererr.Wrap(
			err,
			"invalid release build date "+buildDate,
			"reproducible release builds require the tagged commit's RFC3339 UTC timestamp",
			"pass the commit timestamp in RFC3339 UTC format (for example 2026-11-28T12:00:00Z)",
		)
	}
	tc, err := New(root)
	if err != nil {
		return Toolchain{}, err
	}
	tc.Version = parsed.String()
	tc.Commit = shortCommit
	tc.BuildDate = parsedDate.UTC().Format("2006-01-02T15:04:05Z")
	return tc, nil
}

// releaseCommitLen is the 12-character short commit SHA length stamped into
// release binaries.
const releaseCommitLen = 12

func validateReleaseCommit(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < releaseCommitLen {
		return "", opererr.New(
			"invalid release commit "+raw+": must be at least 12 hexadecimal characters",
			"release binaries stamp the 12-character git commit SHA under -buildvcs=false",
			"pass the commit SHA from `git rev-parse --short=12 <tag>^{commit}`",
		)
	}
	for i := range len(trimmed) {
		if !isHexDigit(trimmed[i]) {
			return "", opererr.New(
				"invalid release commit "+raw+": contains non-hexadecimal character",
				"release binaries stamp a hexadecimal git commit SHA under -buildvcs=false",
				"pass the commit SHA from `git rev-parse --short=12 <tag>^{commit}`",
			)
		}
	}
	return strings.ToLower(trimmed[:releaseCommitLen]), nil
}

func isHexDigit(b byte) bool {
	if b >= '0' && b <= '9' {
		return true
	}
	if b >= 'a' && b <= 'f' {
		return true
	}
	return b >= 'A' && b <= 'F'
}

// goProgram is the program every argv this package builds starts with.
const goProgram = "go"

// goMissing answers the refusal New gives when no go is on PATH. It names the
// PATH it searched, the version go.mod pins, and the two fixes, because the
// usual cause is a non-interactive shell that never read the profile adding Go
// to PATH, and the exec error alone says none of that.
func goMissing(pin string) error {
	var tb textbuf.Buffer
	tb.Str("le needs the Go toolchain and finds no `go` program on PATH (")
	path := os.Getenv("PATH")
	if path == "" {
		tb.Str("PATH is empty")
	} else {
		tb.Str(path)
	}
	tb.Str("). ")
	if pin == "" {
		tb.Str("go.mod pins no toolchain, so the Go on PATH builds as it is. ")
	} else {
		tb.Str("This checkout builds with ").Str(pin).
			Str(", the version go.mod pins, and any Go 1.21 or newer on PATH downloads it on first use. ")
	}
	tb.Str("Install Go with `./le setup tools` or from https://go.dev/dl/, then put its bin directory on PATH," +
		" for example `export PATH=$PATH:/usr/local/go/bin`. A non-interactive shell such as `ssh host command`" +
		" does not read ~/.bashrc, so set PATH in ~/.profile or on the command line")
	return errors.New(tb.String())
}

// CoresPerJob answers how many cores one heavy job is allowed, which is the
// GOMAXPROCS a test run gets and the -j a lint run gets.
//
// Job admission divides the machine by this number to decide how many jobs run
// at once (internal/le/job, defaultSlots). The two have to agree: a share
// declared here and a slot count chosen there would let the machine be
// oversubscribed by whichever number was larger.
func CoresPerJob() int { return testProcs() }

// testProcs answers a quarter of the cores, and never fewer than one.
func testProcs() int {
	procs := runtime.NumCPU() / procDivisor
	if procs < 1 {
		return 1
	}
	return procs
}

// timeoutFromEnv answers the per-test-binary timeout, honoring the
// GO_TEST_TIMEOUT environment alias.
func timeoutFromEnv() string {
	if named := env.Get(timeoutEntry.Aliases[0]); named != "" {
		return named
	}
	return DefaultTestTimeout
}

// extraTags answers what ze.tags declared, split on commas and whitespace so
// both comma-separated and space-separated forms produce distinct tags.
func extraTags() []string {
	return strings.FieldsFunc(env.Get(tagsEntry.Key), func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
}

// lintMemLimit answers the soft heap ceiling a golangci-lint run gets: an
// eighth of this machine's RAM, floored.
//
// ZE_LINT_MEMLIMIT in the environment wins, so
// `ZE_LINT_MEMLIMIT=16GiB ./le go lint run` reaches this setting directly.
// The default is derived below when the caller names no value.
func lintMemLimit() string {
	if named := env.Get(memLimitEntry.Aliases[0]); named != "" {
		return named
	}
	share := max(totalMemoryGiB()/memLimitDivisor, memLimitFloorGiB)
	var tb textbuf.Buffer
	return tb.Int(int64(share)).Str("GiB").String()
}

// bytesPerGiB turns the byte count the machine reading answers into GiB.
const bytesPerGiB = 1073741824

// totalMemoryGiB answers this machine's RAM in whole GiB, or 0 when the
// reading fails. The reading is hostload.MemoryTotal, the one reader of the
// machine's memory. Truncating division, which is what the Makefile's printf
// and shell arithmetic did.
//
// A 0 here is not a fail-open: lintMemLimit floors it, so an unanswerable
// machine gets the floor rather than a ceiling of zero.
func totalMemoryGiB() int {
	return wholeGiB(hostload.MemoryTotal())
}

// wholeGiB turns one total-memory reading into whole GiB, truncating, and
// answers 0 for a reading that failed.
func wholeGiB(bytes uint64, err error) int {
	// refuse-by-default: guards lintMemLimit -- a zero is floored there to memLimitFloorGiB, so an unanswerable machine gets the floor
	if err != nil {
		return 0
	}
	return int(bytes / bytesPerGiB) //nolint:gosec // a GiB count: the largest uint64 is under 2^34 GiB
}

// GoCache answers the Go build cache every le-driven command writes for one
// checkout. It takes the root rather than a Toolchain, so a caller that only
// has to name or empty the cache needs no manifest read (internal/le/scratch,
// CleanCaches).
func GoCache(root string) string {
	return filepath.Join(root, "cache", "go-cache")
}

// LintCache answers the golangci-lint cache every le-driven lint run writes for
// one checkout. It takes the root for the same reason GoCache does: emptying
// the cache needs no manifest read (internal/le/scratch, CleanCaches).
//
// It sits under cache/ beside GoCache, so the checkout's cache/ link carries it
// to the per-user target (scratch.CacheTarget) and every checkout and verify
// worktree on the host lints into one cache. Under tmp/ it stayed on the
// checkout's own device, measured at 9.5G on 2026-09-13
// (plan/journal/full-disk-false-red.md).
func LintCache(root string) string {
	return filepath.Join(root, "cache", "golangci-lint-cache")
}

// BootstrapCache answers the Go build cache the `le` launcher falls back to
// when cache/ cannot be created: a QEMU guest that mounts the checkout without
// the target of its cache/ link sees that link dangle. It is that fallback and
// nothing else. Every other writer names GoCache, which the cache/ link
// carries to the one per-user cache.
//
// The `le` shell script holds the one copy that cannot ask this function,
// because it runs before any Go binary exists. `TestBootstrapCacheMatchesTheShellScript`
// compares the two so the pair cannot drift. The cache cleaner keeps a row
// for it because the launcher can still write it.
func BootstrapCache(root string) string {
	return filepath.Join(root, "tmp", "go-cache")
}

// The Unix socket budget a test temp base must fit. A socket test binds a
// leaf under t.TempDir(), which is the base plus "/", the test name cut to 64
// bytes, up to 10 random digits, and "/001": 79 bytes. sun_path holds 108
// bytes with its NUL, so 107 are usable, and a base of 23 leaves 5 for the
// socket leaf ("/a.sk"). <home>/.cache/zt fits a home of 13 bytes or
// fewer, which both development machines have.
const (
	sunPathMax       = 107
	tempDirSuffixMax = 79
	socketLeafMax    = 5
	testTempPathMax  = sunPathMax - tempDirSuffixMax - socketLeafMax
)

// testTempLeaf is the directory under the user's cache home that holds the
// temporary directories of every Go command le starts. It is short, and sits
// beside the per-user cache (<cache home>/ze) rather than inside it, because
// the base is part of every socket path a test builds under t.TempDir().
const testTempLeaf = "zt"

// UserCacheHome answers this user's cache home: $XDG_CACHE_HOME when it is
// set, else <home>/.cache. It is the directory the per-user cache hangs from
// (internal/le/scratch, cacheTarget, derives <cache home>/ze by the same
// rule, and TestTheTempBaseSitsBesideThePerUserCache holds the two together).
// It touches no filesystem.
func UserCacheHome() (string, error) {
	if named := os.Getenv("XDG_CACHE_HOME"); named != "" {
		return named, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New(err.Error() + "; set HOME to your home directory")
	}
	return filepath.Join(home, ".cache"), nil
}

// TestTempBase answers the temp base for one cache home: <cache home>/zt,
// spelled with every link of the cache home resolved. A test opens zefs
// stores under t.TempDir(), and zefs refuses a store with a link anywhere on
// its path (pkg/zefs, OpenDirectory), so a base spelled through a link (a
// ~/.cache that is a link, as on a Mac whose cache lives elsewhere) fails
// every such test. It refuses a cache home that is empty, relative or that
// cannot be followed, and a base whose resolved spelling is longer than
// testTempPathMax, rather than answering a path a socket test cannot use. It
// reads the links on the way and creates nothing, so internal/le/scratch can
// name the directory it trims, spelled as the go command sees it, without
// creating it.
func TestTempBase(cacheHome string) (string, error) {
	if cacheHome == "" {
		return "", errors.New("the cache home is not set; set HOME to your home directory")
	}
	if !filepath.IsAbs(cacheHome) {
		return "", errors.New("the cache home " + cacheHome +
			" is not an absolute path; set HOME to your home directory's absolute path, or XDG_CACHE_HOME to an absolute path")
	}
	resolved, err := resolveLinks(cacheHome)
	if err != nil {
		return "", errors.New(err.Error() + "; le cannot follow the cache home " + cacheHome +
			" to where its links lead. Run `ls -ld` on each directory of it, and make the one refused readable")
	}
	base := filepath.Join(resolved, testTempLeaf)
	if len(base) > testTempPathMax {
		var tb textbuf.Buffer
		tb.Str(base).Str(" is ").Int(int64(len(base))).Str(" bytes, longer than the ").
			Int(testTempPathMax).Str(" a Unix socket under t.TempDir() can afford")
		if resolved != filepath.Clean(cacheHome) {
			tb.Str(". It is where the links in ").Str(cacheHome).
				Str(" lead, because zefs refuses a store under a link, so the base is measured there")
		}
		tb.Str("; run le with XDG_CACHE_HOME set to an absolute path, with no link in it, of at most ").
			Int(testTempPathMax - int64(len(testTempLeaf)) - 1).Str(" bytes")
		return "", errors.New(tb.String())
	}
	return base, nil
}

// resolveLinks answers path, absolute, with every link on it resolved. A tail
// that does not exist yet is kept as written under its deepest existing
// ancestor, resolved, which is how it reads once created. The loop climbs one
// directory each turn, so the depth of path bounds it.
func resolveLinks(path string) (string, error) {
	missing := ""
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(resolved, missing), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		missing = filepath.Join(filepath.Base(path), missing)
		path = parent
	}
}

// makeTestTempDir creates base (0700) when it is missing and proves a test can
// create a directory in it (probeTempDir). Its error names the command that
// repairs the directory.
//
// os.MkdirAll answers "file exists" for a base that is there only when it can
// neither Stat nor Lstat it as a directory: a dangling link, or a directory
// this process is denied, which is how an agent session confined to its
// workspace sees a directory outside it. Creating it again cannot repair either, so that
// error names both causes instead of the mkdir the other failures get.
func makeTestTempDir(base string) error {
	err := os.MkdirAll(base, 0o700)
	if errors.Is(err, fs.ErrExist) {
		return errors.New(err.Error() + "; it exists and this process cannot read it as a directory. Run `ls -ld " + base +
			"`: when that shows a directory, this session is confined away from it, so give the session write access to " +
			base + "; when it shows a link to nowhere, remove it: rm " + base)
	}
	if err != nil {
		return errors.New(err.Error() + "; make the parent writable, or create it: mkdir -m 700 " + base)
	}
	return probeTempDir(base)
}

// probeTempDir proves a go command can create a directory in base, the one
// operation t.TempDir() and the go command's work directory perform there.
// Its error names the command that repairs the directory: chown and chmod
// when the probe is refused permission (root-owned after a `sudo -E` run),
// the device otherwise, because a full, read-only or failing disk is no
// ownership problem.
func probeTempDir(base string) error {
	probe, err := os.MkdirTemp(base, "probe-")
	if errors.Is(err, fs.ErrPermission) {
		return errors.New(err.Error() + "; give it back to yourself: sudo chown -R $USER " + base + " && chmod 700 " + base)
	}
	if err != nil {
		return errors.New(err.Error() + "; check the device that holds it: df -h " + base)
	}
	return os.Remove(probe)
}

// testTempOnce resolves the temp dir once for each le process, so the warning
// is written once however many commands the process starts.
var testTempOnce = sync.OnceValue(func() string {
	base, err := testTempDirFor(UserCacheHome)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("le: Go commands keep their temp dirs where Go puts them by default (your GOTMPDIR, else TMPDIR), ").
			Str("where the store trim removes only the go-build directories a killed one leaves, because the Go temp dir is unusable: ").
			Str(err.Error()).Byte('\n')
		_, _ = os.Stderr.WriteString(tb.String()) // A warning that cannot be written has nowhere else to go.
		return ""
	}
	return base
})

// testTempDir is the resolver Overrides calls; a test replaces it so it
// neither touches the user's real temp dir nor reads the answer it asserts
// from the function under test.
var testTempDir = TestTempDir

// SetTestTempDirForTest makes every later Overrides answer GOTMPDIR=dir, or
// no GOTMPDIR when dir is "", and returns the call that restores the previous
// resolver. Test use only: a package in another directory that pins a
// command's exact environment calls it from TestMain, so its answer depends
// neither on the developer's cache home nor on whether the temp dir is
// usable, and the run never creates the user's real one. Not safe for
// concurrent use with Overrides.
func SetTestTempDirForTest(dir string) (restore func()) {
	previous := testTempDir
	testTempDir = func() string { return dir }
	return func() { testTempDir = previous }
}

// testTempDirFor resolves, creates and probes the base under the directory
// cacheHome answers.
func testTempDirFor(cacheHome func() (string, error)) (string, error) {
	dir, err := cacheHome()
	if err != nil {
		return "", err
	}
	base, err := TestTempBase(dir)
	if err != nil {
		return "", err
	}
	if err := makeTestTempDir(base); err != nil {
		return "", err
	}
	// TestTempBase resolved the cache home; zt itself can still be a link.
	resolved, err := filepath.EvalSymlinks(base)
	if err != nil {
		return "", errors.New(err.Error() + "; run `ls -ld " + base + "` to see what is there")
	}
	if resolved != base {
		return "", errors.New(base + " is a link to " + resolved +
			", and a test cannot open a zefs store under a link; remove the link and le makes the directory: rm " + base)
	}
	return base, nil
}

// TestTempDir answers the GOTMPDIR every Go command le starts gets, a test
// run, a build, a vet, a list and a lint alike: <cache home>/zt, spelled with
// no link on it (TestTempBase), created 0700 on first use, on the device that
// holds the per-user cache. When that directory cannot be used (no home, a
// base too long for a socket path, a directory a go command cannot write) it
// writes the reason to stderr once and answers ""; a caller then sets no
// GOTMPDIR and the command keeps Go's default. Safe for concurrent
// use. The store trim removes what a killed run leaves in <cache home>/zt
// (internal/le/scratch, trimTestTemp).
func TestTempDir() string {
	return testTempOnce()
}

// namedLauncherPrefix starts the bin/ directory of every launcher the `le`
// script builds under a name: `./le --name <name>` builds bin/le-<name>/le from
// the working tree. The shared builds of HEAD live in bin/builds (BuildsDir),
// whose name never takes this prefix.
const namedLauncherPrefix = "le-"

// NamedLauncherDir answers bin/le-<name>, the directory `./le --name <name>`
// builds its own le into, rebuilt on every call.
//
// The `le` shell script holds the one copy that cannot ask this function,
// because it runs before any Go binary exists, and so does its check_name
// rule, which NamedLauncherName repeats.
// `TestNamedLauncherMatchesTheShellScript` compares them so they cannot drift.
func NamedLauncherDir(root, name string) string {
	return filepath.Join(root, "bin", namedLauncherPrefix+name)
}

// NamedLauncherName answers the build name of a bin/ entry when the entry is
// the directory of a launcher built under a name, and false otherwise. It
// answers false for any name the script's check_name would refuse, so a
// caller that removes what it answers never reaches a path the script could
// not have written.
//
// A leftover bin/le-<uname -s>-<uname -m> from the launcher before bin/builds
// (bin/le-Linux-aarch64, bin/le-Darwin-arm64) passes check_name, so it is
// answered like any named build: the launcher writes no such directory any
// more, and the store trim reclaims it only once idle and named in no live
// argv, the same proof it asks of a named build.
func NamedLauncherName(entry string) (string, bool) {
	name, found := strings.CutPrefix(entry, namedLauncherPrefix)
	if !found {
		return "", false
	}
	if !validLauncherName(name) {
		return "", false
	}
	return name, true
}

// validLauncherName is the `le` script's check_name: letters, digits, dot,
// underscore and hyphen, never empty, and never `..` anywhere in it.
func validLauncherName(name string) bool {
	if name == "" {
		return false
	}
	if strings.Contains(name, "..") {
		return false
	}
	for _, character := range name {
		if !launcherNameCharacter(character) {
			return false
		}
	}
	return true
}

// launcherNameCharacter answers whether check_name accepts one character:
// a letter, a digit, dot, underscore or hyphen.
func launcherNameCharacter(character rune) bool {
	return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
		character >= '0' && character <= '9' || character == '.' || character == '_' || character == '-'
}

// LDFlags answers the linker flags every built binary carries.
//
// One string, because that is how `go build -ldflags` takes it. A binary built
// without these reports an empty version, which is indistinguishable from a
// binary somebody built by hand. When Commit is set (release builds),
// -X main.commit is included so binaries built with -buildvcs=false carry
// their 12-character revision.
func (t Toolchain) LDFlags() string {
	var tb textbuf.Buffer
	tb.Str("-X main.version=").Str(t.Version)
	if t.Commit != "" {
		tb.Str(" -X main.commit=").Str(t.Commit)
	}
	return tb.Str(" -X main.buildDate=").Str(t.BuildDate).String()
}

// ReleaseBuildFlags answers the reproducible Go build flags every release
// binary carries: -trimpath so no host directory enters the binary,
// -buildvcs=false so Go stamps no host VCS metadata, and -ldflags carrying
// main.version, main.commit, and main.buildDate.
func (t Toolchain) ReleaseBuildFlags() []string {
	return []string{trimpathFlag, "-buildvcs=false", "-ldflags", t.LDFlags()}
}

// TestTags answers the tag set a normal build and test carries: core, every
// feature the manifest declares, then the extras.
func (t Toolchain) TestTags() string {
	return joinTags(t.Features, t.ExtraTags)
}

// coreTags returns the bare tag set for the compile-out checks.
//
// A reduced set excludes modules from compilation and reduces the surface that
// a gate can see. This reduction is required for those checks and is a defect
// everywhere else.
func (t Toolchain) coreTags() string {
	return joinTags(nil, t.ExtraTags)
}

// joinTags renders a tag list the one way `go build -tags` documents:
// space-separated. Commas work too, and using both spellings is how two builds
// of one tree come to carry different features.
func joinTags(features, extras []string) string {
	var tb textbuf.Buffer
	tb.Str(coreTag)
	for _, tag := range features {
		tb.Byte(' ').Str(tag)
	}
	for _, tag := range extras {
		tb.Byte(' ').Str(tag)
	}
	return tb.String()
}

// EnvOptions says which of the optional overrides a command needs.
type EnvOptions struct {
	// Test removes the launching le's checkout and build identity, and the
	// verify gate's change scope. Go tests discover their source checkout from
	// cwd and own their fixture overrides.
	// Every caller running Go tests MUST set this, including fuzz and benchmarks.
	// A native le also puts its own executable directory on the child's PATH,
	// so compiled tool fixtures exercise the same binary that launched the run.
	Test bool
	// CGO turns CGO_ENABLED on, which the race detector cannot run without.
	CGO bool
	// Procs adds the GOMAXPROCS cap, which belongs on a test run rather than
	// on a build.
	Procs bool
	// Packages is the -p a capped command (Procs) gets through GOFLAGS. Zero
	// derives it from the cap (PackagesPerJob). A vet names its own count,
	// because it starts no test binary.
	Packages int
	// MemLimit adds the linter's soft heap ceiling, which belongs on a
	// golangci-lint run and nowhere else.
	MemLimit bool
	// GOOS and GOARCH are for a cross build. A host build passes neither and
	// inherits the machine's.
	GOOS   string
	GOARCH string
	// GOAMD64, GOARM, GOARM64, and GO386 pin the target microarchitecture level
	// for reproducible cross-builds (spec-release-build AC-11). Each is emitted
	// in Overrides only when non-empty.
	GOAMD64 string
	GOARM   string
	GOARM64 string
	GO386   string
	// CacheRoot overrides Toolchain.Root when resolving GOCACHE and
	// GOLANGCI_LINT_CACHE, so a build running inside an extracted git archive
	// directory can share the main checkout's build cache.
	CacheRoot string
}

// Overrides returns the variables that this toolchain SETS: GOCACHE and
// GOLANGCI_LINT_CACHE always, each spelled where a link inside the cache root
// carries it, CGO_ENABLED always, GOTMPDIR when TestTempDir has one, on every
// command, a test run or not, and GOMAXPROCS, GOMEMLIMIT, GOOS, GOARCH,
// GOAMD64, GOARM, GOARM64 and GO386 when opts asks. Like GOCACHE, a GOTMPDIR
// the caller exported is overridden while le has its own base: that temp dir
// is the one place the store trim reaps. It returns KEY=VALUE entries in a fixed order. The temp dir is
// resolved here, on the first Go command, so a process that starts none never
// creates it. It sets no GOROOT and no GOTOOLCHAIN: the process environment
// holds both, set by gen.Activate, and a second declaration here could only
// disagree with it.
//
// Overrides is separate from Environment so that a test can verify
// toolchain-specific values. The inherited environment is machine-specific and
// does not describe the port.
func (t Toolchain) Overrides(opts EnvOptions) []string {
	var tb textbuf.Buffer
	over := make([]string, 0, 12)

	cacheRoot := t.Root
	if opts.CacheRoot != "" {
		cacheRoot = opts.CacheRoot
	}
	// Each cache is named where its link lands (gen.Landing), so two verify
	// worktrees of one commit (or an extracted archive using CacheRoot) hand
	// their children the same value.
	over = append(over, tb.Str("GOCACHE=").Str(gen.Landing(cacheRoot, GoCache(cacheRoot))).String())
	tb.Reset()
	over = append(over, tb.Str("GOLANGCI_LINT_CACHE=").Str(gen.Landing(cacheRoot, LintCache(cacheRoot))).String())

	if opts.CGO {
		over = append(over, "CGO_ENABLED=1")
	} else {
		over = append(over, "CGO_ENABLED=0")
	}
	if goTemp := testTempDir(); goTemp != "" {
		tb.Reset()
		over = append(over, tb.Str("GOTMPDIR=").Str(goTemp).String())
	}
	if opts.Procs {
		tb.Reset()
		over = append(over, tb.Str("GOMAXPROCS=").Int(int64(t.Procs)).String())
	}
	if opts.MemLimit {
		tb.Reset()
		over = append(over, tb.Str("GOMEMLIMIT=").Str(t.LintMemLimit).String())
	}
	if opts.GOOS != "" {
		tb.Reset()
		over = append(over, tb.Str("GOOS=").Str(opts.GOOS).String())
	}
	if opts.GOARCH != "" {
		tb.Reset()
		over = append(over, tb.Str("GOARCH=").Str(opts.GOARCH).String())
	}
	if opts.GOAMD64 != "" {
		tb.Reset()
		over = append(over, tb.Str("GOAMD64=").Str(opts.GOAMD64).String())
	}
	if opts.GOARM != "" {
		tb.Reset()
		over = append(over, tb.Str("GOARM=").Str(opts.GOARM).String())
	}
	if opts.GOARM64 != "" {
		tb.Reset()
		over = append(over, tb.Str("GOARM64=").Str(opts.GOARM64).String())
	}
	if opts.GO386 != "" {
		tb.Reset()
		over = append(over, tb.Str("GO386=").Str(opts.GO386).String())
	}
	return over
}

// Environment answers the whole environment a Go command runs under. Test
// children do not inherit the launching le's checkout or build identity, or
// the verify gate's change scope.
// Toolchain overrides follow inherited entries, so os/exec uses their values.
// It carries exactly one GOFLAGS entry, the effective value with -trimpath
// (TrimpathGoFlags), unless Go cannot answer what its effective value is.
//
// Environment holds no signal root, so the `go env GOFLAGS` query it may run
// cannot be stopped. A caller that holds one (a verb's root, a build under
// job admission) MUST call EnvironmentContext instead, or a SIGTERM that has
// already ended the verb still starts a go process.
func (t Toolchain) Environment(opts EnvOptions) []string {
	return t.EnvironmentContext(context.Background(), opts)
}

// EnvironmentContext is Environment under ctx: a done ctx starts no
// `go env GOFLAGS` query, and the answer then carries no -trimpath GOFLAGS
// entry of its own (an inherited GOFLAGS stays as it was). That environment
// does NOT build the same result: without -trimpath the binary embeds this
// machine's paths. It is returned with no warning only because the caller's
// own command is refused by the same done ctx, so nothing runs with it. A
// caller MUST NOT start a command with it once ctx is done.
func (t Toolchain) EnvironmentContext(ctx context.Context, opts EnvOptions) []string {
	inherited := os.Environ()
	if opts.Test {
		// The checkout root, the build name and the verify gate's change scope
		// (repochanged.ScopeFileKey, ScopeTagsKey: files under the run's own
		// worktree) describe the launching le, not the test. A test that
		// inherited the scope would also be narrowed by the gate's change set.
		// TestATestChildInheritsNoChangeScope (internal/le/repo/changed)
		// compares the two scope spellings with their declarations.
		inherited = env.Without(inherited, "ze.repo.root", "ze.le.build.name",
			"ze.verify.scope.packages", "ze.verify.scope.tags")
		if executable, err := os.Executable(); err == nil {
			inherited = nativeTestEnvironment(inherited, executable)
		}
	}
	overrides := t.Overrides(opts)
	full := make([]string, 0, len(inherited)+len(overrides)+1)
	full = append(full, inherited...)
	full = append(full, overrides...)
	flags, err := TrimpathGoFlags(ctx, full, t.Root)
	if err != nil {
		ReportTrimpathLoss(ctx, err)
		return full
	}
	if opts.Procs {
		flags = PackageShare(flags, opts.packages(t.Procs))
	}
	return append(withoutKey(full, goFlagsKey), flags)
}

// packages answers how many packages the go command builds or tests at once
// under a GOMAXPROCS of procs: the count the caller named, else
// PackagesPerJob.
func (o EnvOptions) packages(procs int) int {
	if o.Packages > 0 {
		return o.Packages
	}
	return PackagesPerJob(procs)
}

// packagesFlag is the go flag that bounds how many packages build or test at
// once.
const packagesFlag = "-p"

// PackagesPerJob answers the -p of a job whose GOMAXPROCS is procs: half of
// it, and never fewer than one. Go's default is -p equal to GOMAXPROCS, and
// every compile and every test binary it starts inherits GOMAXPROCS too, so a
// job capped at 8 could run 8 processes of 8 threads. Half the processes halves
// that ceiling. It is not lowered to the core share itself, because most test
// binaries use far fewer threads than they may.
func PackagesPerJob(procs int) int {
	return max(1, procs/2)
}

// PackageShare answers a GOFLAGS entry or value with -p set to packages,
// unless a field already sets it. A -p in the go command's own argv still
// wins, because Go reads GOFLAGS first.
func PackageShare(flags string, packages int) string {
	for field := range strings.FieldsSeq(strings.TrimPrefix(flags, goFlagsKey+"=")) {
		name, _, _ := strings.Cut(field, "=")
		if name == packagesFlag {
			return flags
		}
		if name == "-"+packagesFlag {
			return flags
		}
	}
	var tb textbuf.Buffer
	return tb.Str(flags).Byte(' ').Str(packagesFlag).Byte('=').Int(int64(packages)).String()
}

// ReportTrimpathLoss says, once per process, that Go could not answer its
// effective GOFLAGS (err, from TrimpathGoFlags or TrimpathGoFlagsFor), so the
// Go commands that follow run without -trimpath. A caller that met that error
// calls it and still runs its command, with the environment it had: the
// command runs correctly, because Go reads its own GOFLAGS as it would without
// le, and what it loses is cache reuse across checkout paths, so the loss is
// said and the command is not refused. One le process builds many Go
// environments, and Go's answer does not change between them, so the loss is
// said once. It says nothing when ctx is done: the root ended before Go
// answered, the caller's command will not start, and there is no loss.
func ReportTrimpathLoss(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	goFlagsWarning.Do(func() {
		var tb textbuf.Buffer
		_, _ = os.Stderr.WriteString(tb.Str("le: ").Err(err).
			Str("; Go commands run without -trimpath, so they reuse no compile from another checkout path. ").
			Str("Run `go env GOFLAGS` to see why Go cannot answer\n").String())
	})
}

// nativeTestEnvironment exposes this run's native le to test fixtures without
// routing through a checkout launcher or another build on the ambient PATH.
// A test binary calling Environment is not le and keeps its own fixture PATH.
func nativeTestEnvironment(inherited []string, executable string) []string {
	if !filepath.IsAbs(executable) {
		return inherited
	}
	if filepath.Base(executable) != "le" {
		return inherited
	}
	inheritedPath := ""
	for _, entry := range inherited {
		if value, ok := strings.CutPrefix(entry, "PATH="); ok {
			inheritedPath = value
		}
	}
	path := filepath.Dir(executable)
	if inheritedPath != "" {
		path += string(os.PathListSeparator) + inheritedPath
	}
	return append(withoutKey(inherited, "PATH"), "PATH="+path)
}

// goFlagsWarning makes ReportTrimpathLoss say once per process that Go could
// not answer its effective GOFLAGS. A pointer, so a test can start a fresh one.
var goFlagsWarning = new(sync.Once)

// goFlagsKey is the variable the go command reads for its default flags.
const goFlagsKey = "GOFLAGS"

// trimpathFlag is the go flag that drops the source directory from every
// compile action ID.
const trimpathFlag = "-trimpath"

// TrimpathGoFlags answers the GOFLAGS entry ("GOFLAGS=<value>") every
// le-driven Go command runs under: the effective value the go command on PATH
// started with environ in dir would read (EffectiveGoFlags), plus -trimpath
// unless a field already is it. TrimpathGoFlagsFor answers it for a named go
// command. Every route by which le starts a Go command applies it:
//
//   - Environment, for every native action, verify stage and tool shim.
//   - internal/le/job (commandEnvironment), through TrimpathGoFlagsFor, for a
//     direct `go build`, `go test`, `go vet`, `go run` or `go list` child of
//     `./le job run`, asking the go that argv names.
//   - The Staticcheck gate, for the environment it assembles for itself.
//   - The `le` and `launcher-lib` shell scripts (export_go_settings), which
//     build before any le exists and compose the same value in shell;
//     TestLauncherGoSettingsMatchTheToolchain (internal/le/scratch) holds
//     them to this rule.
//
// A build whose argv carries -trimpath of its own (ReleaseBuildFlags, the
// tracked-build gate in internal/le/repo/compiles/repositorytrackedbuild.go,
// which assembles its environment without this toolchain) does so to keep
// host paths out of the binary it ships, and gets the same compiles.
//
// -trimpath is what makes a fresh checkout reuse the shared Go cache. Go
// hashes the package directory into every compile action ID unless the flag
// is set ((*Builder).buildActionID, cmd/go/internal/work/exec.go), and each
// verify run extracts the tree into a new worktree path, so every run compiled
// the module cold. On 2026-10-16 the Staticcheck all-features row took 495.7s
// cold (2157s of CPU) against 11.3s warm. golangci-lint has no -trimpath flag
// of its own: its `go list -export` load sees only GOFLAGS, which is why the
// flag lives in the environment and not in each argv. The flag changes no
// diagnostic: a compile error names the same tree-relative file. It does
// change runtime.Caller, which answers a module-path-prefixed name, so a test
// MUST NOT find the repository from its own source path.
//
// An error means Go could not say what its effective GOFLAGS are, and the two
// callers answer it differently on purpose. Environment proceeds without the
// flag: the command it starts still reads Go's own GOFLAGS and builds the same
// result, only colder. The Staticcheck gate (judgeEnvironment) refuses: its
// matrix runs under a deadline measured with warm, path-independent compiles,
// so a cold run would time out and read as a red the tree never earned, and a
// verdict the gate cannot stand behind is refused rather than guessed.
//
// ctx bounds the `go env` query: a done ctx starts no go process and answers
// its error.
func TrimpathGoFlags(ctx context.Context, environ []string, dir string) (string, error) {
	return TrimpathGoFlagsFor(ctx, []string{goProgram}, environ, dir)
}

// TrimpathGoFlagsFor is TrimpathGoFlags for the go command goCommand (the
// argv prefix before the subcommand, as EffectiveGoFlags takes it), so a
// caller that starts a go named by path, or with -C, asks that go what its
// effective GOFLAGS are: another go reads another GOROOT's go.env.
func TrimpathGoFlagsFor(ctx context.Context, goCommand, environ []string, dir string) (string, error) {
	flags, err := EffectiveGoFlags(ctx, goCommand, dir, environ)
	if err != nil {
		return "", err
	}
	if !slices.Contains(strings.Fields(flags), trimpathFlag) {
		flags = strings.TrimSpace(flags + " " + trimpathFlag)
	}
	return goFlagsKey + "=" + flags, nil
}

// EffectiveGoFlags answers the GOFLAGS value a go command started from
// goCommand (the argv prefix before the subcommand) with environ in dir would
// use. A nonempty GOFLAGS variable already decides it: Go reads the variable
// before its persistent configuration, and the last entry is the one a child
// sees. An empty or absent one does not suppress the GOENV file or the
// GOROOT go.env, so the answer then comes from `go env GOFLAGS` itself,
// including its platform-specific default GOENV path. The query runs under
// ctx, the caller's signal root, so a done ctx starts no go process
// (exec.Cmd.Start refuses one), and it is bounded by a minute besides, so a
// wedged go command cannot hold the caller forever.
func EffectiveGoFlags(ctx context.Context, goCommand []string, dir string, environ []string) (string, error) {
	for _, entry := range slices.Backward(environ) {
		if value, found := strings.CutPrefix(entry, goFlagsKey+"="); found {
			if value != "" {
				return value, nil
			}
			break
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := make([]string, 0, len(goCommand)+1)
	args = append(args, goCommand[1:]...)
	args = append(args, "env", goFlagsKey)
	cmd := exec.CommandContext(ctx, goCommand[0], args...) //nolint:gosec // the caller's own Go executable
	cmd.Dir = dir
	cmd.Env = environ
	var output, diagnostic strings.Builder
	cmd.Stdout = &output
	cmd.Stderr = &diagnostic
	if err := cmd.Run(); err != nil {
		var tb textbuf.Buffer
		tb.Str("resolve the effective GOFLAGS: ").Err(err)
		if said := strings.TrimSpace(diagnostic.String()); said != "" {
			tb.Str(": ").Str(said)
		}
		return "", errors.New(tb.String())
	}
	return strings.TrimSpace(output.String()), nil
}

// withoutKey answers environ with every entry for key removed, so the entry
// appended after it is the only one and no reader can take an earlier one.
func withoutKey(environ []string, key string) []string {
	prefix := key + "="
	kept := make([]string, 0, len(environ))
	for _, entry := range environ {
		if !strings.HasPrefix(entry, prefix) {
			kept = append(kept, entry)
		}
	}
	return kept
}

// goRun returns the argv for `go run` on one script. The argv includes the full
// feature tag set.
//
// Gates that inspect the command surface require the full set. A reduced set
// excludes modules from compilation. The gate would then report on a smaller
// product than the one that ships.
func (t Toolchain) goRun(script string, args ...string) []string {
	argv := make([]string, 0, 5+len(args))
	argv = append(argv, "go", "run", "-tags", t.TestTags(), script)
	return append(argv, args...)
}

// TestOptions says which tag set and which detector a `go test` argv carries.
type TestOptions struct {
	// Core selects the bare tag set, for a compile-out check.
	Core bool
	// Race turns the race detector on. It needs EnvOptions.CGO as well.
	Race bool
	// Tags are build tags this one command needs on top of the set Core or the
	// feature manifest selects. A personality tag lives here rather than in
	// feature-gates.txt: the manifest declares features that register
	// themselves and that the linker can drop, and ze_installer selects the
	// initrd's own PID 1 instead.
	Tags []string
}

// tags answers the tag string these options ask for.
func (t Toolchain) tags(opts TestOptions) string {
	base := t.TestTags()
	if opts.Core {
		base = t.coreTags()
	}
	if len(opts.Tags) == 0 {
		return base
	}
	var tb textbuf.Buffer
	tb.Str(base)
	for _, tag := range opts.Tags {
		tb.Byte(' ').Str(tag)
	}
	return tb.String()
}

// GoTest answers the argv for `go test` with this checkout's tags, timeout and
// flags.
func (t Toolchain) GoTest(opts TestOptions, args ...string) []string {
	argv := make([]string, 0, 7+len(args))
	argv = append(argv, "go", "test", "-timeout", t.Timeout, "-tags", t.tags(opts))
	if opts.Race {
		argv = append(argv, "-race")
	}
	return append(argv, args...)
}

// GoList answers the argv for `go list -e` printing one import path per
// line, over the same tag set and race constraint GoTest builds with, so a
// caller that cuts a test population into pieces lists exactly the packages
// the test command would build. A package whose every file carries a feature
// tag, or the race build constraint, is invisible to a list without it. The -e
// keeps a package that fails to load in the answer, so the test command
// reports it as a normal FAIL rather than the list refusing every package.
func (t Toolchain) GoList(opts TestOptions, args ...string) []string {
	argv := make([]string, 0, 8+len(args))
	argv = append(argv, "go", "list", "-e", "-f", "{{.ImportPath}}", "-tags", t.tags(opts))
	if opts.Race {
		argv = append(argv, "-race")
	}
	return append(argv, args...)
}

// GoVet answers the argv for `go vet` over the same tag set.
//
// Vet type-checks a package's _test.go files without running them, and unlike
// `go test -c` it accepts a package pattern, so a second package under the same
// tree cannot silently drop out of the check.
func (t Toolchain) GoVet(opts TestOptions, args ...string) []string {
	argv := make([]string, 0, 5+len(args))
	argv = append(argv, "go", "vet", "-tags", t.tags(opts))
	return append(argv, args...)
}
