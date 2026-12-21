// Design: docs/contributing/testing.md -- the linter is the pinned release
//
// Package lintversion holds the one declaration of the golangci-lint release
// this repository runs, and the one check that a binary is that release.
//
// Every le path that runs golangci-lint asks the binary it resolved, once per
// run, which release it is: `./le go lint run` (internal/le/go/lint, Linter),
// the `lint=` report of `./le commit create` and `./le commit push` (LintAdded,
// read by internal/le/commit), and the post-edit hook
// (internal/le/hookruntime, postLintRelease). `./le setup` asks the same
// question and reinstalls a binary of another release (internal/le/setup,
// probeGolangCI). A linter of another release runs and answers, and its
// answer differs from GitHub CI's: v2.15's errcheck reports a discarded receive
// from an error channel and v2.14's does not, so a v2.14.0 binary printed
// "0 issues" on code CI's lint stage refused, for seven weeks. A run that
// cannot trust its linter does not lint, and says so as loudly as a finding.
//
// The package imports the standard library, golang.org/x/mod/semver and
// internal/core/opererr only, so setup and lint both import it without a cycle.
package lintversion

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/ze-software/ze/internal/core/opererr"
)

// Pinned is the one release of golangci-lint this repository runs. go.mod
// requires the same release of Module, so the vendor tree builds it
// (TestGoModRequiresThePinnedGolangCI, internal/le/setup, keeps the two
// together).
//
// The linter type-checks with its own copy of go/types, so a release older
// than the Go directive in go.mod cannot read the export data the ambient
// toolchain writes and reports every package as a typecheck failure. The
// pinned release also includes exhaustive's type-alias support; older
// analyzers can silently miss an incomplete switch through an alias.
const Pinned = "v2.15.0"

// Module is the module golangci-lint is released as.
const Module = "github.com/golangci/golangci-lint/v2"

// Package is the linter's main package: the target GitHub CI builds, and the
// one `./le setup` builds.
const Package = Module + "/cmd/golangci-lint"

// InstallLine is the install GitHub CI runs (.github/workflows/verify.yml):
// the release go.mod requires, built from vendor/, so a local build and CI's
// are the same binary. It runs in the checkout, where vendor/ is.
const InstallLine = "CGO_ENABLED=0 go install -mod=vendor " + Package

// Subcommand and BuildFlag are what the linter is asked: `version --debug`
// prints the binary's own build information (vendored
// pkg/commands/version.go, versionCommand.execute). `version --short` does not
// answer the question: a build from vendor/ is a build of the Ze module, so the
// version it prints is Ze's, never the linter's.
const (
	Subcommand = "version"
	BuildFlag  = "--debug"
)

// askBound bounds one version question. The linter prints a few lines and
// exits, so ten seconds means it is stuck rather than slow.
const askBound = 10 * time.Second

// Ask runs the golangci-lint at path with Subcommand and BuildFlag, in
// environ, and answers its standard output. Run is the production Ask; a test
// answers without a binary.
type Ask func(ctx context.Context, path string, environ []string) (string, error)

// Run asks the binary at path for its build information. environ is the
// environment the caller would lint in; nil inherits this process's.
func Run(ctx context.Context, path string, environ []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askBound)
	defer cancel()
	command := exec.CommandContext(ctx, path, Subcommand, BuildFlag) //nolint:gosec // the golangci-lint the caller resolved, asked only for its version
	command.Env = environ
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err == nil {
		return stdout.String(), nil
	}
	said := firstLine(stderr.String())
	if said == "" {
		return "", err
	}
	return "", errors.New(err.Error() + ": " + said)
}

// moduleWords are the build-information words that name a linked module:
// `mod` for the main module (an `@version` install), `dep` for a dependency
// (a build from Ze's vendor tree).
var moduleWords = []string{"mod", "dep"}

// replacedWord opens the line that replaces the module named on the line
// before it.
const replacedWord = "=>"

// Installed reads the release of Module from the build information a binary
// prints for `version --debug` (debug.BuildInfo.String: one tab-separated
// line per module, a replacement on the `=>` line after it). It refuses
// output that names no release: no Module line, a version that is not a
// release (`(devel)`), or a replacement by a directory.
func Installed(output string) (string, error) {
	lines := strings.Split(output, "\n")
	for index, line := range lines {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		if len(fields) < 3 {
			continue
		}
		if !slices.Contains(moduleWords, fields[0]) {
			continue
		}
		if fields[1] != Module {
			continue
		}
		version := fields[2]
		if index+1 < len(lines) {
			next := strings.Split(strings.TrimSpace(lines[index+1]), "\t")
			if next[0] == replacedWord {
				version = replacement(next)
			}
		}
		if !semver.IsValid(version) {
			return "", errors.New("its build information names " + Module + " at " + shown(version) + ", which is not a release")
		}
		return version, nil
	}
	return "", errors.New("its build information names no " + Module + " module")
}

// replacement answers the version a `=>` line replaces the module with, or ""
// when it names none (a directory replacement).
func replacement(fields []string) string {
	if len(fields) < 3 {
		return ""
	}
	return fields[2]
}

// Check asks the golangci-lint at path which release it is, through ask in
// environ, and answers nil when it is Pinned. Any other answer is a refusal
// in the operator-error form: the release it is (or that it could not say),
// why its findings cannot be trusted, and InstallLine run in root, the
// checkout whose vendor tree builds the pinned release.
func Check(ctx context.Context, ask Ask, path string, environ []string, root string) *opererr.Error {
	fix := "cd " + root + " && " + InstallLine
	output, err := ask(ctx, path, environ)
	if err != nil {
		return opererr.Wrap(err, "the installed golangci-lint ("+path+") did not say which release it is",
			unknownWhy, fix)
	}
	installed, err := Installed(output)
	if err != nil {
		return opererr.Wrap(err, "the installed golangci-lint ("+path+") did not say which release it is",
			unknownWhy, fix)
	}
	if installed == Pinned {
		return nil
	}
	return opererr.New("the installed golangci-lint ("+path+") is "+installed+", but this repository pins "+Pinned,
		"its findings would differ from those of GitHub CI's lint stage, which builds "+Pinned+
			" from vendor/, so le does not lint with it", fix)
}

// unknownWhy is why a linter whose release is unknown is not run.
const unknownWhy = "a linter of an unknown release may report other findings than GitHub CI's lint stage, which builds " +
	Pinned + " from vendor/, so le does not lint with it"

// Line renders a refusal on one line, for a report that holds one: the
// problem, why, then the first line of its cause when it has one. The fix is
// the caller's to place, after everything else the report says.
func Line(refusal *opererr.Error) string {
	line := refusal.Problem() + "; " + refusal.Why()
	cause := refusal.Unwrap()
	if cause == nil {
		return line
	}
	return line + ": " + firstLine(cause.Error())
}

// firstLine answers the first non-empty line of text, trimmed.
func firstLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// shown answers version as the report shows it, naming an empty one.
func shown(version string) string {
	if version == "" {
		return "no version"
	}
	return version
}
