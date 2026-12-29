// Design: docs/architecture/testing/ci-format.md — test runner CLI

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/cirunner"
	"github.com/ze-software/ze/internal/test/commandflag"
	"github.com/ze-software/ze/internal/test/layout"
	"github.com/ze-software/ze/internal/test/peer"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/sessionpath"
)

var errPeerCheckFailed = errors.New("peer check failed")

const (
	cmdPlugin    = "plugin"
	cmdReload    = "reload"
	cmdChaosWeb  = "chaos-web"
	cmdChaosIntg = "chaos"
	cmdEncode    = "encode"
	cmdDecode    = "decode"
	cmdParse     = "parse"
)

// packageZe is the Go package every binary this runner builds comes from.
const packageZe = "./cmd/ze"

// isBgpRunnerDir delegates to internal/test/layout so dev tooling can query
// the same set without importing internal/test/cli (and plugin/all).
func isBgpRunnerDir(dir string) bool { return layout.BgpRunnerDir(dir) }

// BigRunnerCIDirs answers the test/<dir> subdirectories the big runners walk
// as subcommands rather than as suites of their own: the `le test bgp <sub>`
// directories and the predecessor directory `le test exabgp` walks.
func BigRunnerCIDirs() []string { return layout.BigRunnerCIDirs() }

// BgpRunnerDir reports whether `le test bgp <dir>` walks test/<dir>.
func BgpRunnerDir(dir string) bool { return layout.BgpRunnerDir(dir) }

// CmdBgp is the harness command `le test bgp`, registered by
// internal/le/test/bgp. It answers the process exit code.
func CmdBgp(args []string) int {
	if err := zeTestBgpMain(args); err != nil {
		if errors.Is(err, runner.ErrExaminedNothing) {
			return runner.ExitExaminedNothing
		}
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

func zeTestBgpMain(args []string) error {
	cli, err := zeTestParseRunCLI(args)
	if err != nil {
		return err
	}
	if cli == nil {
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

	switch cli.command {
	case cmdEncode, cmdPlugin, cmdReload, cmdChaosWeb, cmdChaosIntg:
		return zeTestRunEncodingOrAPI(ctx, cli, baseDir)
	case cmdDecode:
		return zeTestRunSimpleTests(ctx, cli, baseDir, zeTestNewDecodingTestSuite)
	case cmdParse:
		return zeTestRunSimpleTests(ctx, cli, baseDir, zeTestNewParsingTestSuite)
	default:
		return fmt.Errorf("unknown command: %s", cli.command)
	}
}

type zeTestSuite interface {
	Discover(dir string) error
	List(runner.Selection) error
	Select(runner.Selection) (int, error)
	listedNicks(runner.Selection) ([]string, error)
	Run(ctx context.Context, zePath string, verbose, quiet bool) bool
	RunVerdict(ctx context.Context, zePath string, verbose, quiet bool) runner.RunVerdict
}

type zeTestDecodeTestSuite struct {
	*runner.DecodingTests
	baseDir string
}

func zeTestNewDecodingTestSuite(baseDir string) zeTestSuite {
	return &zeTestDecodeTestSuite{
		DecodingTests: runner.NewDecodingTests(baseDir),
		baseDir:       baseDir,
	}
}

// listedNicks answers the ids --short-list prints for sel: those of the tests
// Listed answers, in suite order.
func (d *zeTestDecodeTestSuite) listedNicks(sel runner.Selection) ([]string, error) {
	listed, err := d.Listed(sel)
	if err != nil {
		return nil, err
	}
	nicks := make([]string, 0, len(listed))
	for _, t := range listed {
		nicks = append(nicks, t.Nick)
	}
	return nicks, nil
}

func (d *zeTestDecodeTestSuite) Run(ctx context.Context, zePath string, verbose, quiet bool) bool {
	r := runner.NewDecodingRunner(d.DecodingTests, d.baseDir, zePath)
	return r.Run(ctx, verbose, quiet)
}

func (d *zeTestDecodeTestSuite) RunVerdict(ctx context.Context, zePath string, verbose, quiet bool) runner.RunVerdict {
	r := runner.NewDecodingRunner(d.DecodingTests, d.baseDir, zePath)
	return r.RunVerdict(ctx, verbose, quiet)
}

type zeTestParseTestSuite struct {
	*runner.ParsingTests
	baseDir string
}

func zeTestNewParsingTestSuite(baseDir string) zeTestSuite {
	return &zeTestParseTestSuite{
		ParsingTests: runner.NewParsingTests(baseDir),
		baseDir:      baseDir,
	}
}

// listedNicks answers the ids --short-list prints for sel, on the terms of
// zeTestDecodeTestSuite.listedNicks.
func (p *zeTestParseTestSuite) listedNicks(sel runner.Selection) ([]string, error) {
	listed, err := p.Listed(sel)
	if err != nil {
		return nil, err
	}
	nicks := make([]string, 0, len(listed))
	for _, t := range listed {
		nicks = append(nicks, t.Nick)
	}
	return nicks, nil
}

func (p *zeTestParseTestSuite) Run(ctx context.Context, zePath string, verbose, quiet bool) bool {
	r := runner.NewParsingRunner(p.ParsingTests, p.baseDir, zePath)
	return r.Run(ctx, verbose, quiet)
}

func (p *zeTestParseTestSuite) RunVerdict(ctx context.Context, zePath string, verbose, quiet bool) runner.RunVerdict {
	r := runner.NewParsingRunner(p.ParsingTests, p.baseDir, zePath)
	return r.RunVerdict(ctx, verbose, quiet)
}

func zeTestRunSimpleTests(ctx context.Context, cli *zeTestRunCLIFlags, baseDir string, newSuite func(string) zeTestSuite) error {
	runner.ResetNickCounter()

	tests := newSuite(baseDir)

	var testDir string
	switch cli.command {
	case cmdDecode:
		testDir = runner.SuiteDir(baseDir, cmdDecode, cli.draft)
	case cmdParse:
		testDir = runner.SuiteDir(baseDir, cmdParse, cli.draft)
	}

	if err := tests.Discover(testDir); err != nil {
		return fmt.Errorf("discover tests: %w", err)
	}

	if cli.list {
		return tests.List(cli.selection())
	}

	if cli.shortList {
		nicks, err := tests.listedNicks(cli.selection())
		if err != nil {
			return err
		}
		var line textbuf.Buffer
		for _, nick := range nicks {
			line.Str(nick).Byte(' ')
		}
		return line.Byte('\n').StdOut()
	}

	selected, err := tests.Select(cli.selection())
	if err != nil {
		if runner.IsNoPatternMatch(err) {
			cirunner.WriteExaminedNothing(os.Stderr, cli.command, cli.selection(), err)
			zeTestPrintRunUsage()
			return runner.ErrExaminedNothing
		}
		return err
	}
	if selected == 0 {
		cirunner.WriteExaminedNothing(os.Stderr, cli.command, cli.selection(), nil)
		zeTestPrintRunUsage()
		return runner.ErrExaminedNothing
	}

	if !cli.quiet {
		runner.PrintHeader(cli.command)
	}

	zePath, err := buildZe(ctx, baseDir)
	if err != nil {
		return err
	}

	switch tests.RunVerdict(ctx, zePath, cli.verbose, cli.quiet) {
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

func zeTestRunEncodingOrAPI(ctx context.Context, cli *zeTestRunCLIFlags, baseDir string) error {
	runner.ResetNickCounter()

	tests := runner.NewEncodingTests(baseDir)
	suite := cmdEncode
	switch cli.command {
	case cmdPlugin:
		suite = "plugin"
	case cmdReload:
		suite = cmdReload
	case cmdChaosWeb:
		suite = "chaos-web"
	case cmdChaosIntg:
		suite = "chaos"
	}
	testDir := runner.SuiteDir(baseDir, suite, cli.draft)

	if err := tests.Discover(testDir); err != nil {
		return fmt.Errorf("discover tests: %w", err)
	}

	if cli.server != "" {
		return zeTestRunServerOnly(ctx, cli, tests, baseDir)
	}
	if cli.client != "" {
		return zeTestRunClientOnly(ctx, cli, tests, baseDir)
	}

	if cli.list {
		return tests.List(cli.selection())
	}

	if cli.shortList {
		records, err := tests.Listed(cli.selection())
		if err != nil {
			return err
		}
		for _, r := range records {
			fmt.Fprintf(os.Stdout, "%s ", r.Nick) //nolint:errcheck // terminal output
		}
		fmt.Fprintln(os.Stdout) //nolint:errcheck // terminal output
		return nil
	}

	selected, err := tests.Select(cli.selection())
	if err != nil {
		if runner.IsNoPatternMatch(err) {
			cirunner.WriteExaminedNothing(os.Stderr, cli.command, cli.selection(), err)
			zeTestPrintRunUsage()
			return runner.ErrExaminedNothing
		}
		return err
	}
	if selected == 0 {
		cirunner.WriteExaminedNothing(os.Stderr, cli.command, cli.selection(), nil)
		zeTestPrintRunUsage()
		return runner.ErrExaminedNothing
	}

	r, err := runner.NewRunner(tests, baseDir)
	if err != nil {
		return fmt.Errorf("create runner: %w", err)
	}
	defer r.Cleanup()

	r.Display().SetLabel(cli.command)
	r.Report().SetLabel(cli.command)
	r.Display().Header()

	limitCheck, err := runner.CheckUlimit(cli.parallel)
	if err != nil {
		return fmt.Errorf("ulimit check: %w", err)
	}
	r.Display().UlimitInfo(limitCheck)

	// --port only moves where the suite PREFERS to start. The port a test binds
	// is leased when that test runs (runner.LeaseTestPorts), so this loop never
	// has to be right about what is free minutes later.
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

	if cli.count > 1 {
		result := r.RunWithCount(ctx, opts, cli.count)
		r.Display().StressSummary(result, cli.count)
		if !result.AllPassed {
			if r.Verdict() == runner.VerdictExaminedNothing {
				return runner.ErrExaminedNothing
			}
			return ErrTestsFailed
		}
		return nil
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

// recordOpenAS reads a record's `asn` value into the AS ze-peer opens with.
//
// Refused rather than dropped. A value this could not read used to leave the
// peer opening with ze's own AS, so a server-mode run of a test naming an AS ze
// does not hold could only ever answer NOTIFICATION 2/2 Bad Peer AS, and nothing
// said why (ai/rules/principles.md). A record that names no `asn` declares none,
// which is a different answer and returns no binding.
func recordOpenAS(nick, value string) ([]peer.OpenASBinding, error) {
	if value == "" {
		return nil, nil
	}
	as, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("test %s: asn %q is not a number, so ze-peer would open with an AS the test did not state", nick, value)
	}
	if as == 0 {
		return nil, fmt.Errorf("test %s: asn 0 is reserved by RFC 7607 Section 2, and ze refuses a peer that opens with it", nick)
	}
	return []peer.OpenASBinding{{AS: uint32(as)}}, nil //nolint:gosec // ParseUint bounds it at 32 bits
}

func zeTestRunServerOnly(ctx context.Context, cli *zeTestRunCLIFlags, tests *runner.EncodingTests, _ string) error {
	rec := tests.GetByNick(cli.server)
	if rec == nil {
		for _, r := range tests.Registered() {
			if r.Name == cli.server {
				rec = r
				break
			}
		}
	}
	if rec == nil {
		return fmt.Errorf("test not found: %s", cli.server)
	}

	expects := make([]string, 0, len(rec.Options)+len(rec.Expects))
	expects = append(expects, rec.Options...)
	expects = append(expects, rec.Expects...)

	port := cli.port
	if rec.Port != 0 {
		port = rec.Port
	}

	config := &peer.Config{
		Port:   port,
		Mode:   peer.ModeCheck,
		Expect: expects,
		Output: os.Stdout,
	}

	binding, asErr := recordOpenAS(rec.Nick, rec.Extra["asn"])
	if asErr != nil {
		return asErr
	}
	config.OpenAS = append(config.OpenAS, binding...)
	if rec.Extra["bind"] == "ipv6" {
		config.IPv6 = true
	}

	fmt.Fprintf(os.Stdout, "Server mode for test: %s (%s)\n", rec.Nick, rec.Name)                        //nolint:errcheck // terminal output
	fmt.Fprintf(os.Stdout, "Config: %s\n", rec.ConfigFile)                                               //nolint:errcheck // terminal output
	fmt.Fprintf(os.Stdout, "Port: %d\n", port)                                                           //nolint:errcheck // terminal output
	fmt.Fprintf(os.Stdout, "Waiting for client connection...\n")                                         //nolint:errcheck // terminal output
	fmt.Fprintf(os.Stdout, "\nRun client in another terminal:\n")                                        //nolint:errcheck // terminal output
	fmt.Fprintf(os.Stdout, "   le test bgp %s --client %s --port %d\n\n", cli.command, cli.server, port) //nolint:errcheck // terminal output

	p, err := peer.New(config)
	if err != nil {
		return fmt.Errorf("create peer: %w", err)
	}
	result := p.Run(ctx)

	fmt.Fprintln(os.Stdout) //nolint:errcheck // terminal output

	if result.Error != nil {
		return result.Error
	}
	if !result.Success {
		return errPeerCheckFailed
	}

	fmt.Fprintln(os.Stdout, "successful") //nolint:errcheck // terminal output
	return nil
}

func zeTestRunClientOnly(ctx context.Context, cli *zeTestRunCLIFlags, tests *runner.EncodingTests, baseDir string) error {
	rec := tests.GetByNick(cli.client)
	if rec == nil {
		for _, r := range tests.Registered() {
			if r.Name == cli.client {
				rec = r
				break
			}
		}
	}
	if rec == nil {
		return fmt.Errorf("test not found: %s", cli.client)
	}

	configPath, ok := rec.Conf["config"].(string)
	if !ok || configPath == "" {
		return fmt.Errorf("test %s has no config file", cli.client)
	}

	zePath, err := buildZe(ctx, baseDir)
	if err != nil {
		return err
	}

	port := cli.port
	if rec.Port != 0 {
		port = rec.Port
	}
	fmt.Fprintf(os.Stdout, "Client mode for test: %s (%s)\n", rec.Nick, rec.Name)                        //nolint:errcheck // terminal output
	fmt.Fprintf(os.Stdout, "Config: %s\n", configPath)                                                   //nolint:errcheck // terminal output
	fmt.Fprintf(os.Stdout, "Port: %d\n", port)                                                           //nolint:errcheck // output
	fmt.Fprintf(os.Stdout, "Starting ze bgp client...\n")                                                //nolint:errcheck // output
	fmt.Fprintf(os.Stdout, "\nServer should be running. If not:\n")                                      //nolint:errcheck // output
	fmt.Fprintf(os.Stdout, "   le test bgp %s --server %s --port %d\n\n", cli.command, cli.client, port) //nolint:errcheck // output

	zeDir := filepath.Dir(zePath)
	existingPath := os.Getenv("PATH")
	clientEnv := append(os.Environ(),
		"ze_test_bgp_port="+strconv.Itoa(port),
		"PATH="+zeDir+":"+existingPath,
	)

	clientCmd := exec.CommandContext(ctx, zePath, "server", configPath) //nolint:gosec // test runner, paths from temp dir
	clientCmd.Cancel = func() error {
		if clientCmd.Process == nil {
			return nil
		}
		return clientCmd.Process.Signal(syscall.SIGTERM)
	}
	clientCmd.WaitDelay = 5 * time.Second
	clientCmd.Env = clientEnv
	clientCmd.Stdout = os.Stdout
	clientCmd.Stderr = os.Stderr

	return clientCmd.Run()
}

func buildZe(ctx context.Context, baseDir string) (string, error) {
	// "ze.bin" and le.test.no.build are registered in internal/test/runner.
	// BinDir is <baseDir>/bin off-session and this session's private bin/ under
	// an AI session, so this build cannot overwrite a sibling session's ze while
	// that session is running tests against it (same reasoning as runner.NewRunner).
	zePath := filepath.Join(sessionpath.BinDir(baseDir), "ze")
	if v := env.Get("ze.bin"); v != "" {
		if !filepath.IsAbs(v) {
			v = filepath.Join(baseDir, v)
		}
		zePath = v
	}
	if runner.NoBuild() {
		_, err := os.Stat(zePath)
		if err == nil {
			return zePath, nil
		}
		// Fall back to a pre-built binary in the shared bin/ (same reasoning as
		// runner.verifyPrebuilt: reading someone's build clobbers nothing).
		// An explicit ze.bin is exempt -- it names one binary, so a miss is fatal.
		if env.Get("ze.bin") == "" {
			if dir := sessionpath.FindPrebuiltDir(baseDir, "ze"); dir != "" {
				return filepath.Join(dir, "ze"), nil
			}
		}
		return "", fmt.Errorf("LE_TEST_NO_BUILD set but %s is missing (cross-compile it first): %w", zePath, err)
	}
	tags, err := runner.TestBuildTags()
	if err != nil {
		return "", fmt.Errorf("derive the ze build tags: %w", err)
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-tags", tags, "-o", zePath, packageZe) //nolint:gosec // paths from internal runner
	cmd.Dir = baseDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build ze: %w: %s", err, output)
	}

	return zePath, nil
}

type zeTestRunCLIFlags struct {
	command   string
	all       bool
	list      bool
	start     string
	pattern   string
	shortList bool
	timeout   time.Duration
	parallel  int
	verbose   bool
	quiet     bool
	saveDir   string
	port      int
	server    string
	client    string
	count     int
	// draft discovers from test/draft/<suite> instead of test/<suite>, so a test
	// under development runs without being visible to any suite or gate
	// (test/draft/README.md).
	draft    bool
	testArgs []string
}

// selection is the selection contract this command line asks for. Both suite
// drivers hand it to Select for a run and to List or Listed for `--list` and
// `--short-list`, so `--all`, `--start`, `--pattern` and the positional ids
// reach the runner through this one mapping, and a list shows what the same
// line would run.
func (cli *zeTestRunCLIFlags) selection() runner.Selection {
	return runner.Selection{
		All:     cli.all,
		Start:   cli.start,
		Pattern: cli.pattern,
		Args:    cli.testArgs,
	}
}

func zeTestParseRunCLI(args []string) (*zeTestRunCLIFlags, error) {
	if len(args) < 1 {
		zeTestPrintRunUsage()
		return nil, nil //nolint:nilnil // Help was rendered successfully; zeTestBgpMain uses nil flags to stop without running a suite.
	}

	command := args[0]
	if isHelpArg(command) {
		zeTestPrintRunUsage()
		return nil, nil //nolint:nilnil // Help was rendered successfully; zeTestBgpMain uses nil flags to stop without running a suite.
	}

	if !isBgpRunnerDir(command) {
		zeTestPrintRunUsage()
		return nil, fmt.Errorf("unknown suite command %q; run ./le test bgp help to list supported suites", command)
	}

	cli := &zeTestRunCLIFlags{command: command}

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.BoolVar(&cli.all, "a", false, "run all tests")
	fs.BoolVar(&cli.all, "all", false, "run all tests")
	fs.BoolVar(&cli.list, "l", false, listFlagUsage)
	fs.BoolVar(&cli.list, "list", false, listFlagUsage)
	fs.StringVar(&cli.start, "start", "", "start at test id/name and run through the end")
	fs.StringVar(&cli.pattern, "pattern", "", "run tests whose id or name contains pattern (as typed, not a regex or a glob)")
	fs.BoolVar(&cli.shortList, "short-list", false, "list numeric test ids only, of the tests the selectors select (every test without one)")
	fs.DurationVar(&cli.timeout, "t", 15*time.Second, "timeout per test")
	fs.DurationVar(&cli.timeout, "timeout", 15*time.Second, "timeout per test")
	fs.IntVar(&cli.parallel, "p", runner.DefaultParallelConcurrent, "max concurrent tests (0 = all)")
	fs.IntVar(&cli.parallel, "parallel", runner.DefaultParallelConcurrent, "max concurrent tests (0 = all)")
	fs.BoolVar(&cli.verbose, "v", false, "verbose output")
	fs.BoolVar(&cli.verbose, "verbose", false, "verbose output")
	fs.BoolVar(&cli.quiet, "q", false, "minimal output")
	fs.BoolVar(&cli.quiet, "quiet", false, "minimal output")
	fs.StringVar(&cli.saveDir, "s", "", "save logs to directory")
	fs.StringVar(&cli.saveDir, "save", "", "save logs to directory")
	fs.IntVar(&cli.port, "port", 1790, "base port to use")
	fs.StringVar(&cli.server, "server", "", "run server only for test")
	fs.StringVar(&cli.client, "client", "", "run client only for test")
	fs.IntVar(&cli.count, "c", 1, "run each test N times")
	fs.IntVar(&cli.count, "count", 1, "run each test N times")
	fs.BoolVar(&cli.draft, "draft", false, "discover from test/draft/<suite> instead of test/<suite> (tests under development)")

	// A help word last asks for this type's help wherever it stands, so
	// `le test bgp plugin help` and `le test bgp encode 12 --help` print the
	// page `le test bgp plugin --help` prints, and a trailing help word is
	// never read as a test selector (asksForHelp).
	if asksForHelp(args[1:]) {
		if err := commandflag.Parse(fs, []string{"--help"}); err != nil {
			return nil, err
		}
		return nil, nil //nolint:nilnil // Help was rendered successfully; zeTestBgpMain uses nil flags to stop without running a suite.
	}

	if err := commandflag.Parse(fs, args[1:]); err != nil {
		return nil, err
	}

	cli.testArgs = fs.Args()

	return cli, nil
}

func zeTestPrintRunUsage() {
	_, _ = os.Stderr.WriteString(`Usage: le test bgp <type> [options] [tests...]

Types:
  encode    Run encode tests (static routes)
  plugin    Run plugin tests (dynamic routes via .run scripts)
  decode    Run decode tests (BGP message hex to JSON)
  parse     Run parse tests (config file validation)
  reload    Run reload tests (SIGHUP config reload)
  chaos     Run chaos integration tests (Ze + chaos peers end-to-end)
  chaos-web Run chaos web dashboard tests (HTTP endpoint checks)

Modes:
  -l, --list          List the tests the other selectors select (every test
                      without one), with N/TOTAL and one-based id
  --short-list        List numeric test ids only (space separated), selected
                      the same way
  -a, --all           Run all tests
  --start ID          Start at test id/name and run through the end
  --pattern TEXT      Run tests whose id or name contains TEXT (as typed, not a regex or a glob)
Options:
  -t, --timeout N     Timeout per test (default: 15s)
  -p, --parallel N    Max concurrent tests (0 = all, default: 20)
  -v, --verbose       Show output for each test
  -q, --quiet         Minimal output
  -s, --save DIR      Save logs to directory
  --port N            Base port to use (default: 1790)
  -c, --count N       Run each test N times (stress testing)

Debugging:
  --server ID         Run server only for test
  --client ID         Run client only for test

Examples:
  le test bgp encode -l
  le test bgp encode -a
  le test bgp encode 1 2 3
  le test bgp encode --start 42
  le test bgp plugin -a -q
  le test bgp decode -a
  le test bgp parse -a
  le test bgp encode -c 10 1 2    # stress test: run tests 1,2 ten times
`)
}
