// Design: docs/architecture/testing/ci-format.md -- shared .ci test runner logic

// Package cirunner runs functional .ci test suites without pulling the full
// internal/test/cli command set or plugin/all into its dependency graph.
package cirunner

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/runner"
)

var (
	// ErrTestsFailed reports that one or more tests in a suite failed.
	ErrTestsFailed = errors.New("tests failed")
	// ErrCouldNotFindGoModIn reports that no parent directory contained go.mod.
	ErrCouldNotFindGoModIn = errors.New("could not find go.mod in parent directories")
)

// ListFlagUsage is the flag help of -l and --list in every runner. Each hands
// the selectors on its line to the runner's List, which lists what they
// select and every test when there is none (runner.Tests.Listed).
const ListFlagUsage = "list the tests the other selectors select (every test without one)"

// CIRunnerConfig describes one functional .ci suite executed by RunCISubcommand.
type CIRunnerConfig struct {
	Name            string
	TestSubdir      string
	Description     string
	Detail          string
	DefaultParallel int
}

// FindBaseDir walks upward from the working directory until it finds go.mod.
func FindBaseDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return "", ErrCouldNotFindGoModIn
}

// IsHelpArg reports whether s is a recognized help spelling.
func IsHelpArg(s string) bool {
	return s == "help" || s == "-h" || s == "-help" || s == "--help"
}

// AsksForHelp reports whether a runner's words ask for its usage: the first
// word or the last is a help word. le reads a line whose last word is one as
// a help question that starts no work (leroot.PassThroughAsksForHelp), so
// the pretool hook lets a subagent type it and the runner answers it without
// a job slot (harnesstool.RunnerAnswer). The runner MUST then print its
// usage and run nothing: read as a test selector, `./le test bgp plugin help`
// started the plugin suite.
func AsksForHelp(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if IsHelpArg(args[0]) {
		return true
	}
	return IsHelpArg(args[len(args)-1])
}

// selectorDescription formats the active selection flags/args as plain data.
func selectorDescription(sel runner.Selection) string {
	var parts []string
	if sel.All {
		parts = append(parts, "-a")
	}
	if sel.Pattern != "" {
		parts = append(parts, "--pattern "+sel.Pattern)
	}
	if sel.Start != "" {
		parts = append(parts, "--start "+sel.Start)
	}
	parts = append(parts, sel.Args...)
	if len(parts) == 0 {
		return "(no selector)"
	}
	return strings.Join(parts, " ")
}

// WriteExaminedNothing writes the empty-selection header (and any selector hint)
// as plain text to w before usage is printed.
func WriteExaminedNothing(w io.Writer, suite string, sel runner.Selection, detail error) {
	var b textbuf.Buffer
	b.Str("examined nothing: ").Str(selectorDescription(sel)).Str(" matched no test of ").Str(suite).Byte('\n')
	if detail != nil {
		b.Str(detail.Error()).Byte('\n')
	}
	_, _ = w.Write(b.Bytes()) //nolint:errcheck // best-effort diagnostic
}

// RunCISubcommand runs one .ci suite and returns its CLI exit code.
func RunCISubcommand(cfg CIRunnerConfig, args []string) int {
	if err := RunCISubcommandInner(cfg, args); err != nil {
		if errors.Is(err, runner.ErrExaminedNothing) {
			return runner.ExitExaminedNothing
		}
		var b textbuf.Buffer
		b.Str("Error: ").Str(err.Error()).Byte('\n')
		_ = b.StdErr()
		return 1
	}
	return 0
}

// RunCISubcommandInner runs one .ci suite and returns any failure error.
func RunCISubcommandInner(cfg CIRunnerConfig, args []string) error {
	fs := flag.NewFlagSet(cfg.Name, flag.ContinueOnError)
	all := fs.Bool("a", false, "run all tests")
	fs.BoolVar(all, "all", false, "run all tests")
	listOnly := fs.Bool("l", false, ListFlagUsage)
	fs.BoolVar(listOnly, "list", false, ListFlagUsage)
	start := fs.String("start", "", "start at test id/name and run through the end")
	pattern := fs.String("pattern", "", "run tests whose id or name contains pattern (as typed, not a regex or a glob)")
	verbose := fs.Bool("v", false, "verbose output")
	fs.BoolVar(verbose, "verbose", false, "verbose output")
	quiet := fs.Bool("q", false, "minimal output")
	fs.BoolVar(quiet, "quiet", false, "minimal output")
	parallel := fs.Int("p", cfg.DefaultParallel, "max concurrent tests (0 = all)")
	fs.IntVar(parallel, "parallel", cfg.DefaultParallel, "max concurrent tests (0 = all)")
	saveDir := fs.String("save", "", "save captured test output to directory")
	fs.StringVar(saveDir, "s", "", "save captured test output to directory")
	draft := fs.Bool("draft", false, "discover from test/draft/<suite> instead of test/<suite> (tests under development)")

	fs.Usage = func() {
		var b textbuf.Buffer
		b.Str("Usage: le test ").Str(cfg.Name).Str(" [options] [test-ids...]\n\n").Str(cfg.Detail).Str("\n\nOptions:\n")
		_ = b.StdErr()
		fs.PrintDefaults()
		b.Reset().Str("\nExamples:\n  le test ").Str(cfg.Name).Str(" -a              # Run all ").Str(cfg.Description).
			Str(" tests\n  le test ").Str(cfg.Name).Str(" -l              # List every test with N/TOTAL and one-based id\n  le test ").
			Str(cfg.Name).Str(" -l --pattern bgp # List only the tests --pattern bgp runs\n  le test ").
			Str(cfg.Name).Str(" 1 2 3           # Run specific tests by id\n  le test ").Str(cfg.Name).
			Str(" --start 42      # Resume at id 42 and run through the end\n  le test ").Str(cfg.Name).
			Str(" --pattern bgp   # Run tests whose id or name contains bgp (as typed, not a regex or a glob)\n  le test ").Str(cfg.Name).Str(" -a -v           # Verbose output\n")
		_ = b.StdErr()
	}

	if AsksForHelp(args) {
		fs.Usage()
		return nil
	}

	if err := fs.Parse(args); err != nil {
		return err
	}

	baseDir, err := FindBaseDir()
	if err != nil {
		return fmt.Errorf("find base dir: %w", err)
	}

	runner.ResetNickCounter()
	tests := runner.NewEncodingTests(baseDir)
	testDir := runner.SuiteDir(baseDir, cfg.TestSubdir, *draft)

	if err := tests.Discover(testDir); err != nil {
		return fmt.Errorf("discover tests: %w", err)
	}

	if tests.Count() == 0 {
		return fmt.Errorf("no .ci files found in %s", testDir)
	}

	tests.Sort()

	sel := runner.Selection{
		All:     *all,
		Start:   *start,
		Pattern: *pattern,
		Args:    fs.Args(),
	}
	if *listOnly {
		return tests.List(sel)
	}

	selected, err := tests.Select(sel)
	if err != nil {
		if runner.IsNoPatternMatch(err) {
			WriteExaminedNothing(os.Stderr, cfg.Name, sel, err)
			fs.Usage()
			return runner.ErrExaminedNothing
		}
		return err
	}
	if selected == 0 {
		WriteExaminedNothing(os.Stderr, cfg.Name, sel, nil)
		fs.Usage()
		return runner.ErrExaminedNothing
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	r, err := runner.NewRunner(tests, baseDir)
	if err != nil {
		return fmt.Errorf("create runner: %w", err)
	}
	defer r.Cleanup()

	if err := r.Build(ctx); err != nil {
		return err
	}

	ConfigureOutput(r, cfg.Name)

	opts := &runner.RunOptions{
		Timeout:  15 * time.Second,
		Verbose:  *verbose,
		Quiet:    *quiet,
		Parallel: *parallel,
		SaveDir:  *saveDir,
	}

	switch r.RunVerdict(ctx, opts) {
	case runner.VerdictPass:
		return nil
	case runner.VerdictFail:
		return ErrTestsFailed
	case runner.VerdictExaminedNothing:
		return runner.ErrExaminedNothing
	case runner.VerdictUnspecified:
		return ErrTestsFailed
	default:
		panic("BUG: unknown RunVerdict")
	}
}

// ConfigureOutput sets the runner's suite label and prints its header.
func ConfigureOutput(r *runner.Runner, suite string) {
	r.Display().SetLabel(suite)
	r.Report().SetLabel(suite)
	r.Display().Header()
}
