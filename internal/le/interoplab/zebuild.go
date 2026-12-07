// Design: docs/architecture/testing/interop.md -- the lab daemon every interop image copies in
// Related: lab.go -- Suite.Preflight, the hook this producer is wired to.
// Related: docker.go -- ServerArchitecture, the daemon question that decides GOARCH.
//
// zebuild.go is the one place an interop lab binary is cross-compiled.
//
// Five labs used to answer that question in four ways. Two Dockerfiles derived
// their tags with an inline awk over feature-gates.txt, one took them as a
// build argument, and two Go copies of one function disagreed about both the
// tags and the environment. That drift is measured rather than feared: the
// untagged-build defect was fixed in test/interop first, in test/interop-l2tp
// on 2026-08-03, and the audit that found the second missed the third
// (test/interop-pppoe/Dockerfile.ze records it in its own comment).
//
// The image copies the result in rather than compiling it. A Go compiler and
// linker running inside the container is what the kernel killed three times on
// 2026-09-06 on an idle 31 GiB workstation, and it is what took 40m39s on a
// small VM on 2026-09-04. The build runs on the host, against the checkout's
// own GOCACHE, so a second run compiles what changed.
package interoplab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// labBuildTimeout bounds one cross-compile.
//
// The slowest place it runs is the macOS docker-lab guest
// (`./le test qemu docker-lab`): the guest le compiles over the 9p share of
// the checkout and of cache/go-cache, and its compiler is a linux one, so the
// cache entries the darwin host wrote do not serve it. The old bound of five
// minutes overran there in 3 of 3 runs on 2026-10-21, and in 5 of 10 warm runs
// beside another QEMU run; on a workstation at load 35-39 it overran a build
// that took 18s an hour later (plan/journal/bound-too-small-for-its-own-burst.md).
// Owner decision, 2026-10-21: "Increase the deadline if the 5 min is too
// short." Measured on 2026-10-21 on the Mac, beside another session's
// `le verify worktree`: the guest staged ze and le in 5m59s together, so one
// compile there takes up to about six minutes. Fifteen minutes is two and a
// half times that, and three times the bound that was overrun.
const labBuildTimeout = 15 * time.Minute

// labBuildPackage is the default package for the daemon and le personalities.
// A standalone lab helper declares its own package in LabBinary.
const labBuildPackage = "./cmd/ze"

// labBuildGOOS is the operating system every lab image runs. Every lab base is
// a Linux image, so no lab declares this.
const labBuildGOOS = "linux"

// LabBinary declares one binary a lab stages into its Docker build context.
//
// A lab declares its binaries beside the images it builds, so adding a lab
// touches that lab alone: this producer holds no list of labs and no per-lab
// branch.
type LabBinary struct {
	// Name is what the binary is called in a message: `ze`, `le`.
	Name string
	// Package is the Go package compiled for this binary. Empty retains the
	// command-root package used by the daemon and le personalities.
	Package string
	// Base is the tag pair this personality carries before the feature gates,
	// such as repofeaturetags.DaemonBase for a daemon and linuxle.Base for le. The gates themselves are read from feature-gates.txt, so a
	// lab cannot declare a feature set that differs from the shipped one.
	Base string
	// Output is the staging path, relative to the checkout root. It sits under
	// bin/ inside the checkout Docker build context, .dockerignore admits it by
	// negation, and /bin/ in .gitignore ignores it because every run rewrites it.
	Output string
	// PrepareOverlay optionally stages a source overlay for this binary. Nil
	// means the inherited build inputs are used unchanged. A successful
	// callback MUST return a nonempty path and a cleanup function; staging MUST
	// call that cleanup after compilation, including a failed build.
	PrepareOverlay func(root string) (path string, cleanup func() error, err error)
	// StartProbe is the argv, after the binary's own path, that the staged
	// binary is started with once, after its build, to prove it starts
	// (zebuild_probe.go). It MUST reach every check the binary runs at start,
	// so a binary that panics at start fails the probe rather than every
	// container that runs it. Nil declares no probe and the binary is not
	// run: a staged daemon needs a config to start, and DockerKernel already
	// runs the staged ze.
	StartProbe []string
}

// StageBinaries answers the PreflightCheck that cross-compiles every declared
// binary into this lab's Docker build context.
//
// It is a PreflightCheck rather than a step inside Docker.Build because the
// binaries are an input to the build: Suite.Run calls Preflight before it
// builds the first image, so a cross-compile that fails costs no image build.
//
// noBuild is the suite's own NO_BUILD answer. A lab that reuses the images of a
// previous run reuses its binaries too, which is what makes NO_BUILD skip every
// build rather than only the Docker half.
func StageBinaries(root string, noBuild bool, binaries ...LabBinary) PreflightCheck {
	return func(ctx context.Context, docker *Docker) error {
		if noBuild {
			return nil
		}
		if docker == nil {
			return errors.New("staging a lab binary needs a Docker client to read the daemon architecture from")
		}
		if root == "" {
			return errors.New("staging a lab binary needs the checkout root")
		}
		if len(binaries) == 0 {
			return errors.New("a lab that stages no binary declares none, and an empty declaration is never a build")
		}

		architecture, err := docker.ServerArchitecture(ctx)
		if err != nil {
			return err
		}
		// os.Stderr is where Suite.progress writes when a lab sets no
		// Progress, which no lab does, so the probe's line sits among the
		// suite's own.
		return stageBinaries(ctx, docker, root, architecture, binaries, os.Stderr)
	}
}

// stageBinaries cross-compiles each declared binary in declaration order,
// runs the start probe of each binary that declares one right after its
// build, and stops at the first failure. Each probe writes its progress line
// to progress.
//
// The toolchain comes from gotoolchain rather than from os.Environ, because
// that is what puts GOCACHE inside the checkout and pins GOTOOLCHAIN to the one
// go.mod names. An ambient environment resolves GOCACHE to the machine's
// default, which nothing in this repository manages: `./le scratch clean`
// does not clear it, the full-disk discipline does not measure it, and another
// tool trimming it mid-build fails this cross-compile with a wave of "no such
// file or directory" against Go's own standard library
// (plan/journal/full-disk-false-red.md). Measured on 2026-09-04, twice.
// ensureLabYANGCacheFn prepares the checkout's compiled YANG cache before a
// lab cross-compile. A package var so unit tests can observe or refuse it.
var ensureLabYANGCacheFn = ensureLabYANGCache

func ensureLabYANGCache(ctx context.Context, root string) error {
	_, err := os.Stat(filepath.Join(root, yangglue.CompilerCacheMarker))
	// refuse-by-default: guards stageBinaries -- older source trees have no ensure command.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := yangglue.EnsureBuildCache(ctx, root); err != nil {
		return fmt.Errorf("lab build YANG cache: %w", err)
	}
	return nil
}

func stageBinaries(ctx context.Context, docker *Docker, root, architecture string, binaries []LabBinary, progress io.Writer) error {
	toolchain, err := gotoolchain.New(root)
	if err != nil {
		return err
	}
	if err := ensureLabYANGCacheFn(ctx, root); err != nil {
		return err
	}
	// CGO stays off, which gotoolchain answers by default. A static Go binary
	// references no libc, which is what lets a binary built on a glibc host run
	// on the musl alpine:3.24.3 base every lab image uses.
	environment := toolchain.Environment(gotoolchain.EnvOptions{
		GOOS:   labBuildGOOS,
		GOARCH: architecture,
	})

	for _, binary := range binaries {
		if err := stageBinary(ctx, docker.runner, root, environment, binary); err != nil {
			return err
		}
		if err := probeBinaryStart(ctx, docker, root, binary, progress); err != nil {
			return err
		}
	}
	return nil
}

// stageBinary cross-compiles one declared binary.
func stageBinary(ctx context.Context, runner ProcessRunner, root string, environment []string, binary LabBinary) (resultErr error) {
	if binary.Name == "" || binary.Output == "" || binary.Base == "" {
		var tb textbuf.Buffer
		return errors.New(tb.Str("a lab binary declares a name, a tag base and an output path; this one declares name ").
			Quoted(binary.Name).Str(", base ").Quoted(binary.Base).
			Str(" and output ").Quoted(binary.Output).String())
	}

	tags, err := repofeaturetags.DaemonBuildTags(root, binary.Base)
	if err != nil {
		return err
	}
	overlay, cleanup, err := prepareLabBinaryOverlay(root, environment, binary)
	if err != nil {
		return labBinaryOverlayError("Cannot prepare source inputs for lab binary "+binary.Name, err)
	}
	if cleanup != nil {
		defer func() {
			if cleanupErr := cleanup(); cleanupErr != nil {
				resultErr = labBinaryOverlayError("Cannot release source inputs for lab binary "+binary.Name,
					errors.Join(resultErr, cleanupErr))
			}
		}()
	}
	buildPackage := binary.Package
	if buildPackage == "" {
		// An empty declaration deliberately preserves the existing daemon build.
		buildPackage = labBuildPackage
	}
	arguments := []string{"go", "build", "-tags", tags, "-o", filepath.Join(root, binary.Output)}
	if overlay != "" {
		// A command-local flag wins over GOFLAGS without changing the caller's
		// environment. The file already includes every inherited replacement.
		arguments = append(arguments, "-overlay", overlay)
	}
	arguments = append(arguments, buildPackage)
	command := ProcessCommand{
		Arguments:   arguments,
		Timeout:     labBuildTimeout,
		Directory:   root,
		Environment: environment,
	}

	result, err := runner.Run(ctx, command)
	if callerDeadline, cutShort := errors.AsType[*callerDeadlineError](err); cutShort {
		return errors.New(buildCutShortMessage(binary, callerDeadline, result))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New(buildTimeoutMessage(binary, err, result))
	}
	if err != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("cross-compile ").Str(binary.Name).Str(" into ").
			Str(binary.Output).Str(": ").Err(err).Str(": ").Str(buildDiagnostic(result)).String())
	}
	if result.ExitCode != 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("cross-compile ").Str(binary.Name).Str(" into ").
			Str(binary.Output).Str(" exited ").Int(int64(result.ExitCode)).Str(": ").
			Str(buildDiagnostic(result)).String())
	}
	return nil
}

// buildTimeoutMessage answers the refusal for a cross-compile that labBuildTimeout
// ended: what was slow, the usual reasons it is slow, and the fix. Go keeps
// every package an attempt finished in cache/go-cache, so a rerun resumes the
// build rather than repeating it.
func buildTimeoutMessage(binary LabBinary, err error, result ProcessResult) string {
	var tb textbuf.Buffer
	return tb.Str("cross-compile ").Str(binary.Name).Str(" into ").Str(binary.Output).
		Str(" did not finish within ").Str(labBuildTimeout.String()).Str(": ").Err(err).
		Str(": ").Str(buildDiagnostic(result)).
		Str(".\nWhy: a cold Go build cache (cache/go-cache), a QEMU guest compiling over its 9p ").
		Str("workspace share, or other builds loading this machine make the compile this slow.").
		Str("\nFix: rerun the same command; the build cache keeps every package this attempt ").
		Str("compiled, so the next attempt starts warm. `./le scratch ensure` restores ").
		Str("the cache link if cache/go-cache is missing.").String()
}

// buildCutShortMessage answers the refusal for a cross-compile its caller's
// deadline ended before labBuildTimeout did: the compile did not hang, so the
// slow-build reasons buildTimeoutMessage gives do not apply.
func buildCutShortMessage(binary LabBinary, err *callerDeadlineError, result ProcessResult) string {
	var tb textbuf.Buffer
	return tb.Str("cross-compile ").Str(binary.Name).Str(" into ").Str(binary.Output).
		Str(" was cut short by its caller's deadline after ").Str(err.Elapsed.String()).
		Str(", before its own ").Str(labBuildTimeout.String()).Str(" bound: ").Err(err).
		Str(": ").Str(buildDiagnostic(result)).
		Str(".\nWhy: the step that started the compile ran out of time, so the compile itself did not hang.").
		Str("\nFix: rerun the same command; the build cache keeps every package this attempt ").
		Str("compiled, so the next attempt starts warm.").String()
}

// buildDiagnostic answers what the compiler said, preferring its diagnostics on
// stderr and falling back to stdout. An empty answer is named rather than left
// blank, so a failure never reads as a build that said nothing wrong.
func buildDiagnostic(result ProcessResult) string {
	if trimmed := strings.TrimSpace(result.Stderr); trimmed != "" {
		return trimmed
	}
	if trimmed := strings.TrimSpace(result.Stdout); trimmed != "" {
		return trimmed
	}
	return "the compiler printed nothing"
}
