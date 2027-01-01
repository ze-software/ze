// Design: docs/architecture/vpp-direct-start.md -- the library that answers a program's file calls from memory files
// Detail: compile.go -- the one way the library is compiled
// Detail: record.go -- the record beside the committed libraries
// Detail: imports.go -- the C library calls the library answers, and those it leaves alone
//
// Package buildmemorylibrary is the `le build memory-library` command. It
// compiles the interception library (internal/core/programbundle/memlib) for
// both architectures with the pinned zig. The two files are committed, so a
// build of ze compiles no C, and `check` proves that they come from the source.
package buildmemorylibrary

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/zig"
)

const (
	name        = "build memory-library"
	updateVerb  = "update"
	checkVerb   = "check"
	updateFix   = "./le " + name + " " + updateVerb
	hostRunsOS  = "linux"
	exitRefused = 2
)

// findZig answers the pinned zig, or an operator error that names the command
// which installs it.
type findZig func(ctx context.Context) (string, error)

// Report is the answer of both actions.
type Report struct {
	Libraries []Library `json:"libraries"`
	// Tests holds one line for each C test that ran, and TestsSkipped why none
	// did. One of the two is empty.
	Tests        []string `json:"tests"`
	TestsSkipped string   `json:"tests-skipped,omitempty"`
	Findings     []string `json:"findings"`
}

// Library is one built file.
type Library struct {
	File   string `json:"file"`
	Target string `json:"target"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Text renders the report for a person. It ends in a newline.
func (r Report) Text() string {
	var tb textbuf.Buffer
	for _, library := range r.Libraries {
		tb.Str(library.File).Str("  ").Int(int64(library.Bytes)).Str(" bytes  ").Str(library.SHA256).Byte('\n')
	}
	for _, line := range r.Tests {
		tb.Str(line).Byte('\n')
	}
	if r.TestsSkipped != "" {
		tb.Str("The C tests did not run: ").Str(r.TestsSkipped).Byte('\n')
	}
	if len(r.Findings) == 0 {
		return tb.String()
	}
	tb.Str("error: the memory library failed its check\n")
	for _, finding := range r.Findings {
		tb.Str("  ").Str(finding).Byte('\n')
	}
	return tb.Str("ze embeds these files, so they have to come from the source beside them and pass its tests\n").
		Str("fix: correct the source when a test failed, then run ").Str(updateFix).Byte('\n').String()
}

func answerUpdate() (any, int) { return answer(update) }

func answerCheck() (any, int) { return answer(check) }

// answer runs one action over the checkout with the zig of this host.
func answer(action func(ctx context.Context, dir string, find findZig) (Report, error)) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the memory library cannot find the Ze checkout",
			"the command reads its source from the checkout and found none above the current folder",
			"run ./le "+name+" "+checkVerb+" from the root of a Ze checkout"))
		return nil, exitRefused
	}
	store, err := zig.Host()
	if err != nil {
		leaction.ReportError(asOperatorError(err))
		return nil, exitRefused
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	report, err := action(ctx, filepath.Join(root, sourceRel), store.Find)
	if err != nil {
		leaction.ReportError(asOperatorError(err))
		return nil, exitRefused
	}
	if len(report.Findings) > 0 {
		return report, 1
	}
	return report, 0
}

// asOperatorError keeps an error that already names its fix, such as an absent
// zig, and names the source as the thing to correct for every other one.
func asOperatorError(err error) *opererr.Error {
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return refusal
	}
	return opererr.Wrap(err, "the memory library could not be built",
		"zig did not compile the source, or a file could not be read or written",
		"correct what the cause names in "+sourceRel+", then run "+updateFix)
}

// build compiles the library of dir for each target, in the order of targets.
// use gets the compiler while its work folder exists.
func build(ctx context.Context, dir string, find findZig, use func(c compiler, libraries [][]byte) error) error {
	path, err := find(ctx)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "ze-memory-library-")
	if err != nil {
		return fmt.Errorf("create a work folder: %w", err)
	}
	defer os.RemoveAll(work) //nolint:errcheck // a leftover holds nothing of value
	c := compiler{zig: path, dir: dir, work: work}
	libraries := make([][]byte, 0, len(targets))
	for _, t := range targets {
		library, err := c.library(ctx, t)
		if err != nil {
			return err
		}
		libraries = append(libraries, library)
	}
	return use(c, libraries)
}

func reportOf(libraries [][]byte) Report {
	report := Report{Tests: []string{}, Findings: []string{}}
	for i, t := range targets {
		report.Libraries = append(report.Libraries, Library{
			File: t.library(), Target: t.triple, Bytes: len(libraries[i]), SHA256: digest(libraries[i]),
		})
	}
	return report
}

// update compiles the library and writes both files and their record.
func update(ctx context.Context, dir string, find findZig) (Report, error) {
	var report Report
	err := build(ctx, dir, find, func(_ compiler, libraries [][]byte) error {
		report = reportOf(libraries)
		report.TestsSkipped = "`./le " + name + " " + checkVerb + "` runs them"
		described, err := describe(dir, libraries)
		if err != nil {
			return err
		}
		encoded, err := described.encode()
		if err != nil {
			return err
		}
		for i, t := range targets {
			if err := derived.WriteAtomic(filepath.Join(dir, t.library()), libraries[i]); err != nil {
				return err
			}
		}
		// The record goes last: a run that stops before it leaves a record that
		// does not match, which `check` and the unit test both report.
		return derived.WriteAtomic(filepath.Join(dir, recordName), encoded)
	})
	return report, err
}

// check compiles the library again and compares it with the committed files. On
// Linux it also runs the C tests of the library on this host's architecture.
func check(ctx context.Context, dir string, find findZig) (Report, error) {
	var report Report
	err := build(ctx, dir, find, func(c compiler, libraries [][]byte) error {
		report = reportOf(libraries)
		findings, err := judgeRecord(dir)
		if err != nil {
			return err
		}
		report.Findings = append(report.Findings, findings...)
		for i, t := range targets {
			committed, err := os.ReadFile(filepath.Join(dir, t.library())) //nolint:gosec // G304: a file of the checkout
			if err != nil {
				return fmt.Errorf("read a committed library: %w", err)
			}
			if !bytes.Equal(committed, libraries[i]) {
				report.Findings = append(report.Findings, t.library()+" differs from what "+sourceName+" compiles to")
			}
		}
		return runChecks(ctx, c, &report)
	})
	return report, err
}

// runChecks compiles the test programs for each target, so a source that does
// not compile is found on any host, and runs those this host can run.
func runChecks(ctx context.Context, c compiler, report *Report) error {
	ran := false
	for _, t := range targets {
		programs, err := c.checkPrograms(ctx, t)
		if err != nil {
			return err
		}
		if runtime.GOOS != hostRunsOS {
			continue
		}
		if runtime.GOARCH != t.arch {
			continue
		}
		ran = true
		if err := c.runCheck(ctx, t, programs, report); err != nil {
			return err
		}
	}
	if !ran {
		report.TestsSkipped = "they need Linux on amd64 or arm64, and this host is " + runtime.GOOS + "/" + runtime.GOARCH
	}
	return nil
}

// checkTests names the tests of check.c, so a program that leaves one out
// cannot pass.
var checkTests = []string{
	"TestLibraryAnswersEachCall",
	"TestLibraryPassesOnUnchanged",
	"TestLibraryFoldersInThreads",
	"TestLibraryNamesItsFrames",
	"TestLibraryOpensNeedsWithTheFile",
	"TestLibraryRefusesMissingTable",
}

// runCheck runs the test program on the library just compiled.
func (c compiler) runCheck(ctx context.Context, t target, programs checkPrograms, report *Report) error {
	folder := filepath.Join(c.work, "files")
	if err := os.Mkdir(folder, 0o750); err != nil {
		return fmt.Errorf("create the folder of the C tests: %w", err)
	}
	command := exec.CommandContext(ctx, programs.program, filepath.Join(c.work, t.library()), programs.parts, folder) //nolint:gosec // G204: compiled by this run
	output, err := command.CombinedOutput()
	lines := strings.Split(strings.TrimRight(string(output), "\n"), "\n")
	report.Tests = append(report.Tests, lines...)
	report.Findings = append(report.Findings, judgeCheck(t.library(), lines, err)...)
	return nil
}

// judgeCheck answers one line for each test that did not pass, and one for a
// program that failed for another reason.
func judgeCheck(library string, lines []string, failure error) []string {
	passed := make(map[string]bool, len(checkTests))
	for _, line := range lines {
		if test, ok := strings.CutPrefix(line, "ok "); ok {
			passed[test] = true
		}
	}
	var findings []string
	for _, test := range checkTests {
		if !passed[test] {
			findings = append(findings, test+" did not pass on "+library)
		}
	}
	if len(findings) == 0 && failure != nil {
		findings = append(findings, "the C tests of "+library+" ended with: "+failure.Error())
	}
	return findings
}
