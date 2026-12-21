// Design: docs/architecture/testing/qemu-integration.md -- what the guest's unit phase runs, and why only that
// Overview: alltests.go -- the whole-suite run this phase is part of
// Related: ../buildtag/buildtag.go -- the tree scan the population comes from

package testqemu

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/test/buildtag"
)

// unitTestTimeout bounds one package's test binary in the unit phase.
const unitTestTimeout = 20 * time.Minute

// unitBatchSize is the most packages one `go test` of the unit phase takes.
//
// The go command keeps every archive it compiles in its work directory until it
// exits, and a linked test binary until its test has run, which waits for every
// earlier package of the command to build. That directory is on the guest's
// /tmp, a tmpfs of half the guest's memory. In the 2026-12-21 nightly one
// command took all 40 packages, and with 8 GiB of guest memory the first 14
// finished before a link failed with "no space left on device". Seven is half of
// that. A later batch reads the archives an earlier one compiled from GOCACHE,
// so it writes only its own.
const unitBatchSize = 7

// linuxTag is the build constraint a Linux-only test file carries, by its name
// or by its //go:build line.
const linuxTag = "linux"

// installerPattern is the tree installerPhase runs whole.
const installerPattern = "./internal/install/..."

// hostTestPackages names the packages whose tests drive a build host, against
// what that host has that the guest does not. The guest never runs them.
//
// Every package of the tree, these included, runs in the verify workflow on
// GitHub's Linux runner: its `./le verify deps unit-cached` stage tests ./...
// (internal/le/verify/engine/stages.go). Leaving one out here therefore moves
// no test out of CI.
//
// TestGuestUnitPackagesAreTheOnesTheGuestAddsTo refuses an entry that hides no
// Linux-only test file, because such an entry excludes nothing.
var hostTestPackages = map[string]string{
	"./internal/le/...": "le is the development tooling that boots this guest: its tests start git, docker," +
		" QEMU and the go command of the host",
	"./cmd/ze": "its tests run the ./le launcher and link whole binaries, which needs git and a writable" +
		" checkout; the tests of cmd/ze/hub are in the integration pass",
	"./internal/appliance/...": "the appliance is built on a host: its tests run gok, docker and GNU tar and" +
		" xz, where the guest has BusyBox",
}

// guestUnitPackages answers, as go test patterns in sorted order, every
// package the unit phase runs.
//
// The rule is what the guest ADDS. Ze's own kernel and real root are what the
// verify workflow's runner lacks, and only a test file that builds on Linux
// alone can ask for either. So the phase runs a package that holds such a file,
// unless another phase of this run already runs it, or unless it is a build
// host's (hostTestPackages). Any other package would only repeat the verify
// workflow: until 2026-12-18 the phase ran ./..., filled the guest's /tmp, and
// reported about 800 packages as "build failed".
//
// tags are the build tags the phase compiles with. A file they do not select
// adds nothing.
func guestUnitPackages(root, tags string) ([]string, error) {
	files, err := buildtag.TestFiles(root)
	if err != nil {
		return nil, fmt.Errorf("qemu: list the Linux-only unit tests: %w", err)
	}
	set := append(strings.Fields(tags), linuxTag, "unix", runtime.GOARCH)
	selected := func(tag string) bool { return slices.Contains(set, tag) }
	elsewhere := slices.Concat(integrationPackages, optionalPackages, []string{installerPattern}, hostPatterns())

	var packages []string
	for _, file := range files {
		if !file.Needs(linuxTag) {
			continue
		}
		if !file.Constraint.Eval(selected) {
			continue
		}
		if covered(file.Dir, elsewhere) {
			continue
		}
		var tb textbuf.Buffer
		pattern := tb.Str("./").Str(file.Dir).String()
		if !slices.Contains(packages, pattern) {
			packages = append(packages, pattern)
		}
	}
	slices.Sort(packages)
	return packages, nil
}

// hostPatterns answers the go test patterns of hostTestPackages.
func hostPatterns() []string {
	patterns := make([]string, 0, len(hostTestPackages))
	for pattern := range hostTestPackages {
		patterns = append(patterns, pattern)
	}
	return patterns
}

// covered reports whether a package directory is reached by one of the go test
// patterns the run passes, honoring the `/...` suffix.
func covered(dir string, patterns []string) bool {
	for _, pattern := range patterns {
		p := strings.TrimPrefix(pattern, "./")
		prefix, tree := strings.CutSuffix(p, "/...")
		if dir == prefix {
			return true
		}
		if tree && strings.HasPrefix(dir, prefix+"/") {
			return true
		}
	}
	return false
}

// unitPhase runs the unit tests of guestUnitPackages without -race. The guest
// ships no C compiler, and the race detector needs CGO. Native host runs
// provide race coverage.
//
// It runs one `go test` per batch of unitBatchSize packages, so the guest gets
// each batch's work directory back before the next one starts. A red batch
// stops nothing: the later ones still run, and the phase is red.
func (a *allTestsRun) unitPhase(environ []string) (PhaseResult, error) {
	tags, err := a.integrationTags()
	if err != nil {
		return PhaseResult{}, err
	}
	tags = strings.Replace(tags, " "+IntegrationTag, "", 1)
	packages, err := guestUnitPackages(a.Workspace, tags)
	if err != nil {
		return PhaseResult{}, err
	}
	if len(packages) == 0 {
		return PhaseResult{Name: unitPhaseName, Skipped: true,
			Reason: "every Linux-only unit test of the workspace runs in another phase"}, nil
	}
	a.note(banner(unitPhaseName))
	phase := PhaseResult{Name: unitPhaseName}
	for batch := range slices.Chunk(packages, unitBatchSize) {
		argv := make([]string, 0, len(batch)+8)
		argv = append(argv, "env", "CGO_ENABLED=0", "go", goTestVerb,
			"-timeout", unitTestTimeout.String(),
			tagsFlag, tags)
		argv = append(argv, batch...)

		var verdicts packageVerdicts
		code := a.childTee(argv, environ, &verdicts)
		result := PhaseBatch{Command: argv, Code: code}
		if code != 0 {
			result.FailedPackages = verdicts.failed(batch)
		}
		if phase.Code == 0 {
			phase.Code = code
		}
		phase.Batches = append(phase.Batches, result)
	}
	return phase, nil
}

// packageVerdicts reads which packages passed out of a copy of the stdout of
// one `go test` over package patterns. The zero value is ready to use, as the
// tally of childTee. It is NOT safe for concurrent use.
type packageVerdicts struct {
	boundedLines
	// passed holds the import path of each package that answered `ok`, or that
	// holds no test file.
	passed []string
}

// Write assembles lines and reads the verdict out of each completed one.
func (v *packageVerdicts) Write(p []byte) (int, error) {
	v.feed(p, v.read)
	return len(p), nil
}

// read takes the package from a line `go test` prints for one that did not
// fail: `ok  <tab><import path><tab>...` or `?   <tab><import path><tab>...`.
func (v *packageVerdicts) read(line string) {
	verdict, rest, tabbed := strings.Cut(line, "\t")
	if !tabbed {
		return
	}
	word := strings.TrimSpace(verdict)
	if word != "ok" && word != "?" {
		return
	}
	pkg, _, _ := strings.Cut(rest, "\t")
	v.passed = append(v.passed, pkg)
}

// failed answers, of a batch whose `go test` answered non-zero, the packages
// that did not pass. A package with no verdict line is one of them: a go
// command that was killed or that refused its arguments never reached it. When
// every package passed, the go command itself failed and no line says over
// which package, so the answer is the whole batch.
//
// The caller MUST NOT ask it about a green batch.
func (v *packageVerdicts) failed(batch []string) []string {
	var failed []string
	for _, pattern := range batch {
		// A pattern is ./<directory>, and an import path is the module path
		// followed by /<directory>.
		directory := strings.TrimPrefix(pattern, ".")
		if !slices.ContainsFunc(v.passed, func(pkg string) bool { return strings.HasSuffix(pkg, directory) }) {
			failed = append(failed, pattern)
		}
	}
	if len(failed) == 0 {
		return batch
	}
	return failed
}
