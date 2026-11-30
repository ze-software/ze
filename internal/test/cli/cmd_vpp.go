// Design: docs/architecture/testing/ci-format.md -- le test vpp subcommand

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/test/commandflag"
	"github.com/ze-software/ze/internal/test/runner"
)

// CmdVpp is the harness command `le test vpp`, registered by
// internal/le/test/vpp. It answers the process exit code.
func CmdVpp(args []string) int {
	if err := zeTestVppMain(args); err != nil {
		if reported, ok := errors.AsType[*commandflag.ReportedError](err); ok {
			return reported.ExitCode()
		}
		if !errors.Is(err, ErrTestsFailed) {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		return 1
	}
	return 0
}

func zeTestVppMain(args []string) error {
	cli, err := zeTestParseVPPCLI(args)
	if err != nil {
		return err
	}
	if len(cli.testArgs) > 0 && isHelpArg(cli.testArgs[0]) {
		zeTestPrintVPPUsage()
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
	}()

	baseDir, err := FindBaseDir()
	if err != nil {
		return fmt.Errorf("find base dir: %w", err)
	}

	runner.ResetNickCounter()

	tests := runner.NewEncodingTests(baseDir)
	testDir := runner.SuiteDir(baseDir, "vpp", cli.draft)
	if err := tests.Discover(testDir); err != nil {
		return fmt.Errorf("discover tests: %w", err)
	}

	tests.Sort()

	if cli.list {
		return tests.List(cli.selection())
	}

	selected, err := tests.Select(cli.selection())
	if err != nil {
		return err
	}
	if selected == 0 {
		zeTestPrintVPPUsage()
		return nil
	}

	r, err := runner.NewRunner(tests, baseDir)
	if err != nil {
		return fmt.Errorf("create runner: %w", err)
	}
	defer r.Cleanup()

	r.Display().SetLabel("vpp")
	r.Report().SetLabel("vpp")
	r.Display().Header()

	// One test owns TestPortSpan ports ($PORT, $PORT2 and $PORT3), so the stride is that
	// span and not 1: a stride of 1 gave every test the NEXT test's port as its
	// $PORT2. --port only moves the preferred base; the port a test binds is
	// leased when that test runs (runner.LeaseTestPorts).
	pr := runner.PortRange{Start: cli.port, Count: tests.Count() * runner.TestPortSpan}
	basePort := pr.Start
	for _, rr := range tests.Registered() {
		rr.Port = basePort
		basePort += runner.TestPortSpan
	}
	r.Display().PortInfo(pr)

	if err := r.Build(ctx); err != nil {
		return err
	}

	opts := &runner.RunOptions{
		Timeout:  cli.timeout,
		Parallel: cli.parallel,
		Verbose:  cli.verbose,
		Quiet:    cli.quiet,
		SaveDir:  cli.saveDir,
	}

	success := r.Run(ctx, opts)

	if !success {
		return ErrTestsFailed
	}
	return nil
}

type vppCLIFlags struct {
	all      bool
	list     bool
	start    string
	pattern  string
	timeout  time.Duration
	parallel int
	verbose  bool
	quiet    bool
	saveDir  string
	port     int
	// draft discovers from test/draft/vpp instead of test/vpp (test/draft/README.md).
	draft    bool
	testArgs []string
}

// selection is the selection contract this command line asks for, handed to
// Select for a run and to List for `--list`, so a list shows what the same
// line would run.
func (cli *vppCLIFlags) selection() runner.Selection {
	return runner.Selection{
		All:     cli.all,
		Start:   cli.start,
		Pattern: cli.pattern,
		Args:    cli.testArgs,
	}
}

func zeTestParseVPPCLI(args []string) (*vppCLIFlags, error) {
	fs := flag.NewFlagSet("vpp", flag.ContinueOnError)
	cli := &vppCLIFlags{}
	fs.BoolVar(&cli.all, "a", false, "run all tests")
	fs.BoolVar(&cli.all, "all", false, "run all tests")
	fs.BoolVar(&cli.list, "l", false, listFlagUsage)
	fs.BoolVar(&cli.list, "list", false, listFlagUsage)
	fs.StringVar(&cli.start, "start", "", "start at test id/name and run through the end")
	fs.StringVar(&cli.pattern, "pattern", "", "run tests whose id or name contains pattern (as typed, not a regex or a glob)")
	fs.DurationVar(&cli.timeout, "t", 30*time.Second, "timeout per test")
	fs.DurationVar(&cli.timeout, "timeout", 30*time.Second, "timeout per test")
	fs.IntVar(&cli.parallel, "p", 1, "max concurrent tests (default 1)")
	fs.IntVar(&cli.parallel, "parallel", 1, "max concurrent tests")
	fs.BoolVar(&cli.verbose, "v", false, "verbose output")
	fs.BoolVar(&cli.verbose, "verbose", false, "verbose output")
	fs.BoolVar(&cli.quiet, "q", false, "minimal output")
	fs.BoolVar(&cli.quiet, "quiet", false, "minimal output")
	fs.StringVar(&cli.saveDir, "s", "", "save logs to directory")
	fs.StringVar(&cli.saveDir, "save", "", "save logs to directory")
	fs.IntVar(&cli.port, "port", 21790, "base port reservation (unused by stub, but runner needs one)")
	fs.BoolVar(&cli.draft, "draft", false, "discover from test/draft/vpp instead of test/vpp (tests under development)")

	if err := commandflag.Parse(fs, args); err != nil {
		return nil, err
	}
	cli.testArgs = fs.Args()
	return cli, nil
}

func zeTestPrintVPPUsage() {
	_, _ = os.Stderr.WriteString(`Usage: le test vpp [options] [tests...]

Run VPP stub-backed functional tests from test/vpp/.

Modes:
  -l, --list          List the tests the other selectors select (every test
                      without one), with N/TOTAL and one-based id
  -a, --all           Run all tests
  --start ID          Start at test id/name and run through the end
  --pattern TEXT      Run tests whose id or name contains TEXT (as typed, not a regex or a glob)
Options:
  -t, --timeout N     Timeout per test (default: 30s)
  -p, --parallel N    Max concurrent tests (default: 1)
  -v, --verbose       Show output for each test
  -q, --quiet         Minimal output
  -s, --save DIR      Save logs to directory
Subcommands:
  stub [options]      Run the GoVPP Unix-socket stub a VPP test starts
                      (le test vpp stub --help)

Examples:
  le test vpp -l
  le test vpp -a
  le test vpp 1 2         # by numeric id
  le test vpp --start 4
`)
}
