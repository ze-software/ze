// Design: docs/architecture/testing/ci-format.md — predecessor encoding test runner

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/textbuf"
	interopbgp "github.com/ze-software/ze/internal/le/interoplab/bgp"
	"github.com/ze-software/ze/internal/test/commandflag"
	"github.com/ze-software/ze/internal/test/runner"
)

const exabgpSuiteEncoding = "encoding"
const exabgpSuiteAPI = "api"
const exabgpSuiteOld42 = "old-4.2"
const exabgpSuiteOld50 = "old-5.0"

// exabgpSuites are the predecessor test populations, each a subdirectory of
// test/exabgp-compat holding .ci fixtures. encoding drives ze from a migrated
// config alone; api drives it through the ExaBGP bridge, which runs the script
// the config's process block names. old-4.2 and old-5.0 are ExaBGP's copies of
// the 4.2 and 5.0 branches' encoding tests (ExaBGP qa/old), and they carry the
// configurations and helpers those releases shipped in an etc directory of
// their own (exabgpConfigDir).
var exabgpSuites = []string{exabgpSuiteEncoding, exabgpSuiteAPI, exabgpSuiteOld42, exabgpSuiteOld50}

// exabgpConfigDirName is the directory an `option=file:` line names a config in.
const exabgpConfigDirName = "etc"

// exabgpAllowedOption marks a case whose difference from the release is
// deliberate; its value is the reason. ExaBGP keeps the same list as ALLOWED
// in qa/bin/test_old_scripts.
const exabgpAllowedOption = "option=allowed:"

// exabgpAllowedErrorOption names the diagnostic from a refused migration.
const exabgpAllowedErrorOption = "option=allowed-error:"

// exabgpEnvOption sets one variable, `<key>=<value>`, in the environment of
// migration and the daemon under test, Ze or `--dut exabgp` alike. It is
// how a case states an ExaBGP environment setting such as exabgp.api.version
// that holds from the daemon's start.
const exabgpEnvOption = "option=env:"

const predecessorPrefix = "exabgp-"
const predecessorTestDir = predecessorPrefix + "compat"

var (
	errExaBGPPortTimeout = errors.New("timed out waiting for mock BGP port")
	errExaBGPMissingPort = errors.New("mock BGP server did not report a port")
	// errExaBGPServerExited is the mock ending before it listens, which is
	// where it refuses a case it cannot judge: one whose script names no frame,
	// a session gap, an option or a step of no known kind. Its stderr says
	// which, naming the line when one line is the cause.
	errExaBGPServerExited = errors.New("the mock BGP server exited before listening, most often because it refused the case file: its stderr below says why")
)

type exabgpCLI struct {
	all       bool
	draft     bool
	list      bool
	start     string
	pattern   string
	shortList bool
	timeout   time.Duration
	parallel  int
	verbose   bool
	quiet     bool
	saveDir   string
	server    string
	client    string
	port      int
	testArgs  []string
	zeBinary  string
	dut       exabgpDUT
}

// exabgpDUT is the daemon a case drives. Ze is what the suite tests. ExaBGP is
// the proof mode: the same case run against the ExaBGP the shell's PATH
// carries, which the stage puts there through `uv run --with <pin>`, shows the
// case expects what that ExaBGP does before ze is held to it.
type exabgpDUT uint8

const (
	exabgpDUTUnspecified exabgpDUT = iota
	exabgpDUTZe
	exabgpDUTExaBGP
)

// exabgpDUTNames are the `--dut` spellings, ze first because it is the default.
var exabgpDUTNames = []struct {
	name string
	dut  exabgpDUT
}{
	{name: "ze", dut: exabgpDUTZe},
	{name: "exabgp", dut: exabgpDUTExaBGP},
}

// parseExaBGPDUT reads a `--dut` value, and refuses any other naming the ones
// it takes.
func parseExaBGPDUT(name string) (exabgpDUT, error) {
	for _, known := range exabgpDUTNames {
		if known.name == name {
			return known.dut, nil
		}
	}
	var tb textbuf.Buffer
	tb.Str("--dut ").Str(name).Str(" is not a daemon this runner drives: use ")
	for index, known := range exabgpDUTNames {
		if index > 0 {
			tb.Str(" or ")
		}
		tb.Str(known.name)
	}
	return exabgpDUTUnspecified, errors.New(tb.String())
}

type exabgpTestEntry struct {
	record         *runner.Record
	configs        []string
	ciFile         string
	tcpConnections int
	serial         bool
	// allowed is the reason this case is held to differ from the release, or
	// empty when it is held to pass (judgeExaBGPAllowed).
	allowed string
	// allowedError is a diagnostic from migration. A wire allowance instead
	// requires the mock to finish its script with all declared differences.
	allowedError  string
	wireAllowance bool
	// env is the case's `option=env:` lines, `<key>=<value>` each, in file
	// order, appended last to the migration and daemon environments.
	env []string
}

type exabgpSuite struct {
	baseDir string
	rootDir string
	tests   *runner.Tests
	byNick  map[string]*exabgpTestEntry
}

// CmdExabgp is the harness command `le test exabgp`, registered by
// internal/le/test/exabgp. It answers the process exit code.
func CmdExabgp(args []string) int {
	if err := zeTestExabgpMain(args); err != nil {
		if reported, ok := errors.AsType[*commandflag.ReportedError](err); ok {
			return reported.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func zeTestExabgpMain(args []string) error {
	suiteName := exabgpSuiteEncoding
	if len(args) > 0 && args[0] == exabgpSuiteEncoding {
		args = args[1:]
	}
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' && isKnownExaBGPSuite(args[0]) {
		suiteName = args[0]
		args = args[1:]
	}
	if len(args) > 0 && isHelpArg(args[0]) {
		printExaBGPUsage()
		return nil
	}

	cli, err := parseExaBGPCLI(args)
	if err != nil {
		return err
	}

	baseDir, err := FindBaseDir()
	if err != nil {
		return fmt.Errorf("find base dir: %w", err)
	}

	suite, err := discoverExaBGPSuite(baseDir, suiteName, cli.draft)
	if err != nil {
		return err
	}
	if suite.tests.Count() == 0 {
		return errors.New("no predecessor encoding tests found")
	}
	suite.tests.Sort()

	if cli.list {
		return suite.tests.List(cli.selection())
	}
	if cli.shortList {
		listed, err := suite.tests.Listed(cli.selection())
		if err != nil {
			return err
		}
		printShortExaBGPList(listed)
		return nil
	}

	if cli.server != "" {
		test, ok := suite.byNick[cli.server]
		if !ok {
			var tb textbuf.Buffer
			return errors.New(tb.Str("no such ExaBGP test: ").Str(cli.server).String())
		}
		return runExaBGPServerForeground(test, cli.port, cli.saveDir, cli.dut)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// A defer reaps a case's processes; nothing reaps them if this runner never
	// returns. Go ends a process on an unhandled SIGINT where it stands, so no
	// defer runs, and each case's daemon sits in a process group of its own
	// where the Ctrl-C that stopped the runner never reached it. Canceling
	// instead lets every case return through its timeout arm and run its
	// defers. The bgp suite has done this since it was written
	// (zeTestBgpMain); this one did not.
	//
	// Whether this is what left five daemons behind on 2026-09-20 was NOT
	// established: neither an interrupted nor a terminated runner would
	// reproduce it (plan/journal/parallel-copies-collide-on-a-deterministic-port.md).
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go cancelExaBGPOnSignal(ctx, sigCh, cancel)

	// Every path below spawns the compiled ExaBGP wrapper, which drives a ze
	// daemon. The wrapper receives the DUT explicitly: it must not guess whether
	// ZE_BIN is set, where this session's bin/ is, or which build tags a binary
	// carries. Resolve it HERE through the same resolver as every other suite
	// (TestSuiteRunnersResolveDUTThroughBuildZe), then pass it down.
	//
	// It matters more here than elsewhere: `ze exabgp migrate` exists only under
	// the ze_exabgp tag (cmd/ze/dispatch_exabgp.go, feature-gates.txt), which
	// runner.TestBuildTags supplies, so a wrapper left to guess does not degrade
	// -- it fails all 42 tests with "unknown command: exabgp" and names no cause.
	zeBinary, err := buildZe(ctx, baseDir)
	if err != nil {
		return err
	}
	cli.zeBinary = zeBinary

	if cli.client != "" {
		test, ok := suite.byNick[cli.client]
		if !ok {
			var tb textbuf.Buffer
			return errors.New(tb.Str("no such ExaBGP test: ").Str(cli.client).String())
		}
		if cli.port <= 0 {
			return errors.New("--client requires --port")
		}
		if cli.dut == exabgpDUTExaBGP {
			return errors.New("--client starts ze alone, so it cannot prove a case against ExaBGP: drop --client to run the whole case with --dut exabgp")
		}
		return runExaBGPClientForeground(test, cli.port, cli.zeBinary)
	}

	selected, err := suite.tests.Select(cli.selection())
	if err != nil {
		return err
	}
	if selected == 0 {
		printExaBGPUsage()
		return nil
	}

	success := runExaBGPSelected(ctx, suite, cli)
	if !success {
		return ErrTestsFailed
	}
	return nil
}

func isKnownExaBGPSuite(name string) bool {
	return slices.Contains(exabgpSuites, name)
}

// selection is the selection contract this command line asks for, handed to
// Select for a run and to List or Listed for `--list` and `--short-list`, so
// a list shows what the same line would run.
func (cli exabgpCLI) selection() runner.Selection {
	return runner.Selection{
		All:     cli.all,
		Start:   cli.start,
		Pattern: cli.pattern,
		Args:    cli.testArgs,
	}
}

func parseExaBGPCLI(args []string) (exabgpCLI, error) {
	var cli exabgpCLI
	fs := flag.NewFlagSet("le test exabgp", flag.ContinueOnError)
	fs.BoolVar(&cli.all, "a", false, "run all tests")
	fs.BoolVar(&cli.all, "all", false, "run all tests")
	fs.BoolVar(&cli.list, "l", false, listFlagUsage)
	fs.BoolVar(&cli.list, "list", false, listFlagUsage)
	fs.StringVar(&cli.start, "start", "", "start at test id/name and run through the end")
	fs.StringVar(&cli.pattern, "pattern", "", "run tests whose id or name contains pattern (as typed, not a regex or a glob)")
	fs.BoolVar(&cli.draft, "draft", false, "discover draft fixtures for this population")
	fs.BoolVar(&cli.shortList, "short-list", false, "list numeric test ids only, of the tests the selectors select (every test without one)")
	fs.DurationVar(&cli.timeout, "t", 180*time.Second, "timeout per test")
	fs.DurationVar(&cli.timeout, "timeout", 180*time.Second, "timeout per test")
	fs.IntVar(&cli.parallel, "p", runner.DefaultParallelConcurrent, "max concurrent tests (0 = all)")
	fs.IntVar(&cli.parallel, "parallel", runner.DefaultParallelConcurrent, "max concurrent tests (0 = all)")
	fs.BoolVar(&cli.verbose, "v", false, "verbose output")
	fs.BoolVar(&cli.verbose, "verbose", false, "verbose output")
	fs.BoolVar(&cli.quiet, "q", false, "minimal output")
	fs.BoolVar(&cli.quiet, "quiet", false, "minimal output")
	fs.StringVar(&cli.saveDir, "s", "", "save BGP mock logs under directory")
	fs.StringVar(&cli.saveDir, "save", "", "save BGP mock logs under directory")
	fs.StringVar(&cli.server, "server", "", "start the mock BGP server for one test id")
	fs.StringVar(&cli.client, "client", "", "start the ExaBGP wrapper client for one test id")
	fs.IntVar(&cli.port, "port", 0, "port for --server or --client")
	dutName := fs.String("dut", "ze", "daemon each case drives: ze, or exabgp to prove the case against ExaBGP")
	fs.Usage = printExaBGPUsage

	if err := commandflag.Parse(fs, args); err != nil {
		return cli, err
	}
	dut, err := parseExaBGPDUT(*dutName)
	if err != nil {
		return cli, err
	}
	cli.dut = dut
	cli.testArgs = fs.Args()
	return cli, nil
}

func printExaBGPUsage() {
	_, _ = os.Stderr.WriteString("Usage: le test exabgp [" + strings.Join(exabgpSuites, "|") + "] [options] [test-ids...]\n")
	_, _ = os.Stderr.WriteString(`
Run predecessor encoding tests using Ze's standard test selection and progress output.
The suite defaults to encoding.

Modes:
  -l, --list          List the tests the other selectors select (every test
                      without one), with N/TOTAL and one-based id
  --short-list        List numeric test ids only (space separated), selected
                      the same way
  -a, --all           Run all tests
  --start ID          Start at test id/name and run through the end
  --pattern TEXT      Run tests whose id or name contains TEXT (as typed, not a regex or a glob)

Options:
  -t, --timeout N     Timeout per test (default: 180s)
  -p, --parallel N    Max concurrent tests (0 = all, default: 20)
  -v, --verbose       Show process output for each test
  -q, --quiet         Minimal output
  -s, --save DIR      Save BGP mock logs under DIR
  --draft             Discover cases in test/draft/exabgp-compat/<suite>
  --server ID         Start mock BGP server for one test id
  --client ID         Start ExaBGP wrapper client for one test id
  --port N            Port for --server or --client
  --dut ze|exabgp     Daemon each case drives (default ze). exabgp runs the
                      ExaBGP on PATH, to prove a case expects what it does

Examples:
  le test exabgp --list
  le test exabgp --all
  le test exabgp --start 20
  le test exabgp 1 2 3
  le test exabgp --server 1 --port 17900
  le test exabgp --client 1 --port 17900
  uv run --with exabgp==5.0.15 le test exabgp api --dut exabgp api-fast
`)
}

func discoverExaBGPSuite(baseDir, suiteName string, draft bool) (*exabgpSuite, error) {
	root := runner.SuiteDir(baseDir, predecessorTestDir, draft)
	pattern := filepath.Join(root, suiteName, "*.ci")
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool {
		left := strings.TrimSuffix(filepath.Base(files[i]), filepath.Ext(files[i]))
		right := strings.TrimSuffix(filepath.Base(files[j]), filepath.Ext(files[j]))
		return left < right
	})
	configDir, err := exabgpConfigDir(runner.SuiteDir(baseDir, predecessorTestDir, false), suiteName)
	if err != nil {
		return nil, err
	}

	runner.ResetNickCounter()
	tests := runner.NewTests()
	suite := &exabgpSuite{
		baseDir: baseDir,
		rootDir: root,
		tests:   tests,
		byNick:  make(map[string]*exabgpTestEntry, len(files)),
	}

	for _, ciFile := range files {
		name := strings.TrimSuffix(filepath.Base(ciFile), filepath.Ext(ciFile))
		rec := tests.Add(name)
		rec.CIFile = ciFile
		rec.Files = append(rec.Files, ciFile)

		compat, err := parseExaBGPCI(configDir, rec, ciFile)
		if err != nil {
			return nil, err
		}
		suite.byNick[rec.Nick] = compat
	}
	return suite, nil
}

// parseExaBGPCI reads one case. configDir is where its `option=file:` lines
// name configs (exabgpConfigDir).
func parseExaBGPCI(configDir string, rec *runner.Record, ciFile string) (*exabgpTestEntry, error) {
	file, err := os.Open(ciFile) //nolint:gosec // ciFile comes from the discovered test predecessor fixture set.
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	test := &exabgpTestEntry{
		record:         rec,
		ciFile:         ciFile,
		tcpConnections: 1,
	}

	signals := 0
	lineNo := 0
	scanner := interopbgp.NewExaBGPCaseScanner(file)
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// A `<prefix>:signal:<NAME>` step asks this runner to reload ze, and a
		// reload loads the NEXT config the fixture named. Counting them here is
		// what lets the pairing be checked before a daemon starts, rather than
		// leaving a fixture that names too few configs to fail 180 seconds later
		// on a timeout that names no cause.
		if parts := strings.Split(line, ":"); len(parts) >= 3 && parts[1] == "signal" {
			signals++
			continue
		}
		if after, ok := strings.CutPrefix(line, "option=file:"); ok {
			configPath := filepath.Join(configDir, after)
			test.configs = append(test.configs, configPath)
			rec.Files = append(rec.Files, configPath)
			continue
		}
		if after, ok := strings.CutPrefix(line, "option=tcp_connections:"); ok {
			// Zero is a real answer, not an absent one: api-peer-lifecycle
			// expects NO connection from ze, because its peer is created from
			// the API rather than declared in the config.
			count, err := strconv.Atoi(after)
			if err != nil || count < 0 {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str("invalid tcp_connections in ").Str(ciFile).String())
			}
			test.tcpConnections = count
			continue
		}
		if line == "option=serial" {
			test.serial = true
			continue
		}
		if setting, ok := strings.CutPrefix(line, exabgpEnvOption); ok {
			key, _, found := strings.Cut(setting, "=")
			if !found {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str(ciFile).Str(": ").Str(line).
					Str(" has no `=`, so it sets nothing: write option=env:<key>=<value>, or delete the line").String())
			}
			if key == "" {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str(ciFile).Str(": ").Str(line).
					Str(" names no variable before `=`: write option=env:<key>=<value>, or delete the line").String())
			}
			test.env = append(test.env, setting)
			continue
		}
		if strings.HasPrefix(line, interopbgp.ExaBGPAllowedWireWindowOption) {
			suite := filepath.Base(filepath.Dir(ciFile))
			if suite != exabgpSuiteOld42 && suite != exabgpSuiteOld50 {
				return nil, fmt.Errorf("%s: %s is only for a historical release fixture", ciFile, line)
			}
			test.wireAllowance = true
			continue
		}
		if strings.HasPrefix(line, interopbgp.ExaBGPAllowedWireOption) {
			test.wireAllowance = true
			continue
		}
		if reason, ok := strings.CutPrefix(line, exabgpAllowedOption); ok {
			if reason == "" {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str(ciFile).Str(": ").Str(exabgpAllowedOption).
					Str(" names no reason: write why this case differs from the release, or delete the line").String())
			}
			if test.allowed != "" {
				return nil, fmt.Errorf("%s repeats %s: keep one reason for the case", ciFile, exabgpAllowedOption)
			}
			test.allowed = reason
			continue
		}
		if text, ok := strings.CutPrefix(line, exabgpAllowedErrorOption); ok {
			if text == "" {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str(ciFile).Str(": ").Str(exabgpAllowedErrorOption).
					Str(" names no text: write the words the allowed failure prints, or delete the line").String())
			}
			if test.allowedError != "" {
				return nil, fmt.Errorf("%s repeats %s: keep one migration diagnostic", ciFile, exabgpAllowedErrorOption)
			}
			test.allowedError = text
			continue
		}
		if option, ok := strings.CutPrefix(line, "option="); ok {
			if !isKnownExaBGPMockOption(option) {
				var tb textbuf.Buffer
				return nil, errors.New(tb.Str(ciFile).Byte(':').Int(int64(lineNo)).Str(": unknown option ").
					Quoted(line).Str(" is read by neither this runner nor the mock BGP server: ").
					Str("remove it, or teach parseExaBGPCI (internal/test/cli/cmd_exabgp.go) and readExaBGPOption (internal/le/interoplab/bgp/exabgp_case.go) what it means").String())
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading ExaBGP fixture %s: %w", ciFile, err)
	}
	if err := checkExaBGPAllowedPair(ciFile, test); err != nil {
		return nil, err
	}
	if test.wireAllowance {
		if err := interopbgp.ValidateExaBGPWireAllowances(ciFile); err != nil {
			return nil, fmt.Errorf("%s: %w", ciFile, err)
		}
	}
	if len(test.configs) == 0 {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str("predecessor encoding test has no option=file: ").Str(ciFile).String())
	}
	if len(test.configs) != signals+1 {
		var tb textbuf.Buffer
		return nil, errors.New(tb.Str(ciFile).
			Str(" names ").Int(int64(len(test.configs))).Str(" configs and ").
			Int(int64(signals)).Str(" signal steps: the first config is the one ze starts on, ").
			Str("and each signal reloads the next one, so a case owes one config more than it has signals").String())
	}
	return test, nil
}

// isKnownExaBGPMockOption reports whether option (the text after `option=`) is
// a directive read by the mock BGP server (readExaBGPOption in
// internal/le/interoplab/bgp/exabgp_case.go).
func isKnownExaBGPMockOption(option string) bool {
	switch option {
	case "bind:ipv6",
		"frames:none",
		"notification:send-notification",
		"open:inspect-open-message",
		"open:send-unknown-capability",
		"open:send-unknown-message",
		"update:send-default-route":
		return true
	}
	if value, ok := strings.CutPrefix(option, "asn:"); ok {
		return value != ""
	}
	if value, ok := strings.CutPrefix(option, "timeout:"); ok {
		return value != ""
	}
	return false
}

// printShortExaBGPList prints the ids of listed, the tests Listed answered for
// the line, space separated.
func printShortExaBGPList(listed []*runner.Record) {
	for i, rec := range listed {
		if i > 0 {
			fmt.Print(" ") //nolint:forbidigo // CLI output
		}
		fmt.Print(rec.Nick) //nolint:forbidigo // CLI output
	}
	fmt.Println() //nolint:forbidigo // CLI output
}

func runExaBGPSelected(ctx context.Context, suite *exabgpSuite, cli exabgpCLI) bool {
	selected := suite.tests.Selected()
	if len(selected) == 0 {
		return true
	}

	parallel := cli.parallel
	if parallel <= 0 || parallel > len(selected) {
		parallel = len(selected)
	}

	display := runner.NewDisplay(suite.tests, runner.NewColors())
	display.SetLabel("exabgp encoding")
	display.SetQuiet(cli.quiet)
	display.SetTimeout(cli.timeout)
	display.SetParallel(parallel, len(selected))
	display.Header()
	display.Start()

	statusDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-statusDone:
				return
			case <-ticker.C:
				display.Status()
			}
		}
	}()

	var parallelTests []*exabgpTestEntry
	var serialTests []*exabgpTestEntry
	allOK := true
	for _, rec := range selected {
		test := suite.byNick[rec.Nick]
		if test == nil {
			rec.SetState(runner.StateFail)
			rec.Error = errors.New("missing ExaBGP test metadata")
			allOK = false
			continue
		}
		if test.serial {
			serialTests = append(serialTests, test)
			continue
		}
		parallelTests = append(parallelTests, test)
	}

	var okMu sync.Mutex
	runBatch := func(tests []*exabgpTestEntry, limit int) {
		if len(tests) == 0 {
			return
		}
		if limit <= 0 || limit > len(tests) {
			limit = len(tests)
		}
		sem := make(chan struct{}, limit)
		var wg sync.WaitGroup
		for _, test := range tests {
			wg.Add(1)
			go func(t *exabgpTestEntry) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				passed, detail := runOneExaBGPTest(ctx, t, cli)
				if !judgeExaBGPAllowed(t, passed, cli.dut) {
					okMu.Lock()
					allOK = false
					okMu.Unlock()
					if !cli.quiet {
						printExaBGPFailure(t, detail)
					}
				} else if cli.verbose && !cli.quiet {
					printExaBGPOutput(t, detail)
				}
				display.TestFinished(t.record.Nick, t.record.State, t.record.Duration)
			}(test)
		}
		wg.Wait()
	}

	runBatch(parallelTests, parallel)
	runBatch(serialTests, 1)

	close(statusDone)
	display.Newline()
	display.Summary()
	okMu.Lock()
	success := allOK
	okMu.Unlock()
	return success
}

type exabgpRunDetail struct {
	port         int
	serverStdout string
	serverStderr string
	clientStdout string
	clientStderr string
}

func runOneExaBGPTest(ctx context.Context, test *exabgpTestEntry, cli exabgpCLI) (bool, exabgpRunDetail) {
	rec := test.record
	rec.Begin(runner.StateRunning)

	// Make the addresses this fixture's config binds usable before either
	// process starts. A host missing one used to learn it only from the test's
	// own deadline: ze wrote `Ze running`, never reached its local-address, and
	// the runner reported `context deadline exceeded` 180 seconds later with no
	// cause and no fix in the output.
	if err := runner.EnsureConfigFileBindAddresses(test.configs); err != nil {
		rec.SetState(runner.StateFail)
		rec.Duration = time.Since(rec.StartTime)
		rec.Error = err
		rec.FailureType = runner.FailTypeLoopbackMissing
		return false, exabgpRunDetail{}
	}

	// Refuse up front when a fixture script imports Python's `exabgp` package
	// (such as api-healthcheck-module) and the python3 on PATH does not have it
	// installed. Without this check the script dies repeatedly and the case
	// times out 70s later with no cause (gate-verdict-depends-on-the-machine.md,
	// 2026-10-20).
	if err := ensureExaBGPPythonModule(ctx, test.configs, probePythonExaBGPModule); err != nil {
		rec.SetState(runner.StateFail)
		rec.Duration = time.Since(rec.StartTime)
		rec.Error = err
		return false, exabgpRunDetail{}
	}

	testCtx, cancel := context.WithTimeout(ctx, cli.timeout)
	defer cancel()

	server, events, err := startExaBGPServer(testCtx, test, 0, cli.saveDir, cli.dut)
	if err != nil {
		rec.SetState(runner.StateFail)
		rec.Duration = time.Since(rec.StartTime)
		rec.Error = err
		return false, exabgpRunDetail{}
	}

	// The lifetime of both processes is owned here and nowhere else. Every
	// stopExaProcess below is an ORDERING barrier rather than a stop: a buffer
	// must not be read while its writer still runs, and an exit status does not
	// exist until the process has one.
	//
	// The distinction is what this defer buys. The stops used to carry both
	// jobs, spread over six branch arms, so a branch that returned without one
	// left a ze daemon holding the loopback address and the next run met
	// `address already in use` on a port no allocator handed out twice
	// (plan/journal/parallel-copies-collide-on-a-deterministic-port.md). A
	// panic left the same daemon. Neither can now: the only way out of this
	// function runs both defers, client first.
	defer stopExaProcess(server)

	var detail exabgpRunDetail
	port, err := waitExaBGPPort(testCtx, events.port, server)
	if err != nil {
		stopExaProcess(server)
		detail.serverStdout = server.stdout.String()
		detail.serverStderr = server.stderr.String()
		rec.SetState(runner.StateFail)
		rec.Duration = time.Since(rec.StartTime)
		rec.Error = err
		return false, detail
	}
	detail.port = port

	client, configs, err := startExaBGPClient(testCtx, test, port, cli.zeBinary, cli.dut)
	if err != nil {
		stopExaProcess(server)
		detail.serverStdout = server.stdout.String()
		detail.serverStderr = server.stderr.String()
		rec.SetState(runner.StateFail)
		rec.Duration = time.Since(rec.StartTime)
		rec.Error = err
		return false, detail
	}
	if configs.tempDir != "" {
		defer func() {
			_ = os.RemoveAll(configs.tempDir) //nolint:errcheck // best-effort cleanup of per-test temporary config directory after client exits
		}()
	}
	defer stopExaProcess(client)
	if cli.dut == exabgpDUTExaBGP {
		go deliverExaBGPDaemonSignals(events.signal, client)
	} else {
		go deliverExaBGPReloads(events.signal, client, configs)
	}

	serverDone := false
	var serverErr error
	serverDoneCh := server.done
	clientDoneCh := client.done
	for !serverDone {
		select {
		case <-testCtx.Done():
			stopExaProcess(client)
			stopExaProcess(server)
			detail = collectExaBGPDetail(server, client, port)
			rec.SetState(runner.StateTimeout)
			rec.Duration = time.Since(rec.StartTime)
			rec.Error = testCtx.Err()
			return false, detail
		case <-serverDoneCh:
			serverDone = true
			serverDoneCh = nil
			serverErr = server.Err()
		case <-clientDoneCh:
			clientDoneCh = nil
			clientErr := client.Err()
			if clientErr != nil {
				stopExaProcess(server)
				serverDone = true
				serverDoneCh = nil
				serverErr = server.Err()
			}
		}
	}

	// Both exits may already be available when select handles the server. Read
	// the client's own outcome before the runner deliberately stops it.
	clientErr := client.Err()
	timeout := testCtx.Err()
	stopExaProcess(client)
	detail = collectExaBGPDetail(server, client, port)

	rec.Duration = time.Since(rec.StartTime)
	if timeout != nil {
		rec.SetState(runner.StateTimeout)
		rec.Error = timeout
		return false, detail
	}
	serverErr = exaBGPServerCompletionError(serverErr, detail.serverStdout)
	if serverErr == nil && clientErr == nil {
		rec.SetState(runner.StateSuccess)
		rec.Error = nil
		return true, detail
	}
	rec.SetState(runner.StateFail)
	rec.Error = exaBGPFailure(clientErr, serverErr)
	return false, detail
}

// exaBGPServerCompletionError checks the terminal record after the server's pipes
// have drained. Earlier lines may quote a verdict as part of a diagnostic.
func exaBGPServerCompletionError(err error, output string) error {
	if err != nil {
		return err
	}
	output = strings.TrimSuffix(output, "\n")
	if output[strings.LastIndexByte(output, '\n')+1:] != "successful" {
		return errors.New("script ended without the final successful record")
	}
	return nil
}

// exaBGPFailure names the process that ended the case and what it exited with.
//
// The verdict used to be the bare error of whichever process failed, so a case
// where ze exited early and a case where the mock refused a frame both printed
// `exit status N` with nothing saying which of the two produced it. The two
// need different reading: one is a daemon defect and the other is a wire or
// document disagreement (plan/journal/failing-gate-prints-no-cause.md).
func exaBGPFailure(clientErr, serverErr error) error {
	if clientErr != nil {
		return fmt.Errorf("ze exited before the mock BGP server finished its script: %w", clientErr)
	}
	if serverErr != nil {
		return fmt.Errorf("the mock BGP server failed: %w", serverErr)
	}
	return errors.New("the mock BGP server ended without reporting success, so its script did not complete")
}

func waitExaBGPPort(ctx context.Context, portCh <-chan int, server *exaProcess) (int, error) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case port, ok := <-portCh:
		if !ok || port <= 0 {
			return 0, errExaBGPMissingPort
		}
		return port, nil
	case <-server.done:
		return 0, errExaBGPServerExited
	case <-timer.C:
		return 0, errExaBGPPortTimeout
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// cancelExaBGPOnSignal turns an operator's interrupt into a cancellation, so
// the suite unwinds through the defers that reap each case's processes rather
// than dying where it stands and orphaning them.
//
// It ends with the suite: the ctx arm is what keeps a completed run from
// leaving a worker parked on a signal that will never come.
func cancelExaBGPOnSignal(ctx context.Context, signals <-chan os.Signal, cancel context.CancelFunc) {
	select {
	case <-signals:
		cancel()
	case <-ctx.Done():
	}
}

func collectExaBGPDetail(server, client *exaProcess, port int) exabgpRunDetail {
	detail := exabgpRunDetail{port: port}
	if server != nil {
		detail.serverStdout = server.stdout.String()
		detail.serverStderr = server.stderr.String()
	}
	if client != nil {
		detail.clientStdout = client.stdout.String()
		detail.clientStderr = client.stderr.String()
	}
	return detail
}

func printExaBGPFailure(test *exabgpTestEntry, detail exabgpRunDetail) {
	_, _ = fmt.Fprintln(os.Stdout)                                                      //nolint:errcheck // output
	_, _ = fmt.Fprintln(os.Stdout, "TEST FAILURE:", test.record.Nick, test.record.Name) //nolint:errcheck // output
	if test.record.Error != nil {
		_, _ = fmt.Fprintln(os.Stdout, "  error:", test.record.Error) //nolint:errcheck // output
	}
	printExaBGPOutput(test, detail)
	_, _ = fmt.Fprintln(os.Stdout, "  rerun: le test exabgp", test.record.Nick) //nolint:errcheck // output
}

func printExaBGPOutput(_ *exabgpTestEntry, detail exabgpRunDetail) {
	if detail.port > 0 {
		_, _ = fmt.Fprintln(os.Stdout, "  port:", detail.port) //nolint:errcheck // output
	}
	printNamedOutput("server stdout", detail.serverStdout)
	printNamedOutput("server stderr", detail.serverStderr)
	printNamedOutput("client stdout", detail.clientStdout)
	printNamedOutput("client stderr", detail.clientStderr)
}

func printNamedOutput(name, output string) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return
	}
	_, _ = fmt.Fprintln(os.Stdout, "  "+name+":") //nolint:errcheck // output
	for line := range strings.SplitSeq(trimmed, "\n") {
		_, _ = fmt.Fprintln(os.Stdout, "    "+line) //nolint:errcheck // output
	}
}

func runExaBGPServerForeground(test *exabgpTestEntry, port int, saveDir string, dut exabgpDUT) error {
	if port < 0 {
		return errors.New("--port must be >= 0")
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(context.Background(), binary, exaBGPServerArgs(binary, test, port, saveDir, dut)...) //nolint:gosec // binary is os.Executable(), this test runner re-executing itself
	cmd.Env = exaBGPServerEnv(test, port)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func runExaBGPClientForeground(test *exabgpTestEntry, port int, zeBinary string) error {
	config, err := exaBGPClientConfig(context.Background(), test, zeBinary)
	if err != nil {
		return err
	}
	if config.tempDir != "" {
		defer func() {
			_ = os.RemoveAll(config.tempDir) //nolint:errcheck // best-effort cleanup of foreground temporary config directory after client exits
		}()
	}
	cmd := exec.CommandContext(context.Background(), zeBinary, "start", config.path) //nolint:gosec // zeBinary is the ze under test, named on this runner's own command line
	cmd.Dir = filepath.Dir(config.path)
	leBinary, err := runningLE()
	if err != nil {
		return err
	}
	cmd.Env = exaBGPClientEnv(test, port, zeBinary, leBinary, config.path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func startExaBGPServer(ctx context.Context, test *exabgpTestEntry, port int, saveDir string, dut exabgpDUT) (*exaProcess, *exaEvents, error) {
	binary, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	// One signal slot for each config the fixture names, which is a slot more
	// than the signals it can ask for (parseExaBGPCI checks that pairing). The
	// send must never block: the sender is the goroutine draining the server's
	// stdout pipe, and a blocked drain stops reap from ever calling Wait, which
	// hangs stopExaProcess and with it the whole run.
	events := &exaEvents{port: make(chan int, 1), signal: make(chan string, len(test.configs))}
	proc, err := startExaProcess(ctx, "server", binary, "", exaBGPServerArgs(binary, test, port, saveDir, dut), exaBGPServerEnv(test, port), events)
	return proc, events, err
}

func startExaBGPClient(
	ctx context.Context,
	test *exabgpTestEntry,
	port int,
	zeBinary string,
	dut exabgpDUT,
) (*exaProcess, exabgpClientConfigs, error) {
	if dut == exabgpDUTExaBGP {
		return startExaBGPDaemon(ctx, test, port, zeBinary)
	}
	config, err := exaBGPClientConfig(ctx, test, zeBinary)
	if err != nil {
		return nil, exabgpClientConfigs{}, err
	}
	leBinary, err := runningLE()
	if err != nil {
		_ = os.RemoveAll(config.tempDir) //nolint:errcheck // best-effort cleanup of temporary config directory on startup failure
		return nil, exabgpClientConfigs{}, err
	}
	client, err := startExaProcess(ctx, "client", zeBinary, filepath.Dir(config.path),
		[]string{"start", config.path}, exaBGPClientEnv(test, port, zeBinary, leBinary, config.path), nil)
	if err != nil {
		_ = os.RemoveAll(config.tempDir) //nolint:errcheck // best-effort cleanup of temporary config directory on startup failure
		return nil, exabgpClientConfigs{}, err
	}
	return client, config, nil
}

// startExaBGPDaemon runs the case's ExaBGP configs, unmigrated, under the
// ExaBGP on PATH, the way ExaBGP's own functional runner starts it
// (`exabgp server <conf>...`, with the same exabgp_* environment). The helper
// the config names is resolved by ExaBGP from the config's own directory, so
// the config is run where it lies rather than copied.
//
// A case that names several configs tests a reload. ExaBGP is handed every
// config, in fixture order, as its runner hands them (`-d -p {confs}` in
// qa/bin/functional): it starts on the first, and each reload takes the next
// one from the list (Configuration.reload rotates them), so the runner only
// passes on the signal (deliverExaBGPDaemonSignals). No config is rewritten.
func startExaBGPDaemon(
	ctx context.Context,
	test *exabgpTestEntry,
	port int,
	zeBinary string,
) (*exaProcess, exabgpClientConfigs, error) {
	program, err := exec.LookPath("exabgp")
	if err != nil {
		return nil, exabgpClientConfigs{}, fmt.Errorf(
			"--dut exabgp runs the exabgp on PATH and found none (%w): run the suite under uv run --with <exabgp pin>", err)
	}
	leBinary, err := runningLE()
	if err != nil {
		return nil, exabgpClientConfigs{}, err
	}
	config := test.configs[0]
	args := append([]string{"server"}, test.configs...)
	client, err := startExaProcess(ctx, "client", program, "", args,
		exaBGPClientEnv(test, port, zeBinary, leBinary, config), nil)
	if err != nil {
		return nil, exabgpClientConfigs{}, err
	}
	return client, exabgpClientConfigs{path: config}, nil
}

func exaBGPServerArgs(binary string, test *exabgpTestEntry, port int, saveDir string, dut exabgpDUT) []string {
	// cmd/ze projects argv through the le root only when the executable's
	// basename selects it. A differently named build needs that root word
	// explicitly, in foreground debug mode as well as ordinary suite runs.
	name := strings.TrimSuffix(filepath.Base(binary), ".exe")
	name = strings.TrimSuffix(name, ".test")
	args := make([]string, 0, 10)
	if name != "le" {
		args = append(args, "le")
	}
	args = append(args, "test", "interop-bgp", "exabgp-server", "--port", strconv.Itoa(port), "--terse")
	if dut == exabgpDUTZe {
		args = append(args, "--dut", "ze")
	}
	if saveDir != "" {
		args = append(args, "--save", saveDir)
	}
	return append(args, test.ciFile)
}

func exaBGPServerEnv(test *exabgpTestEntry, port int) []string {
	env := os.Environ()
	env = append(env,
		"exabgp_tcp_port="+strconv.Itoa(port),
		"EXABGP_TEST_CONFIG="+test.configs[0],
		"EXABGP_TEST_NAME="+test.record.Nick,
	)
	return env
}

// runningLE answers the le that runs this suite, which is the le a config's
// process block reaches when it runs `le ...` (exaBGPClientEnv). It never falls
// back to a PATH lookup, because the le on PATH can be another build.
func runningLE() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("the exabgp runner cannot name its own le, so a helper a config runs as `le` would not be found; rerun through ./le test exabgp: %w", err)
	}
	return path, nil
}

// exaBGPClientEnv is the environment of the daemon under test. leBinary is the
// le running this suite (runningLE), zeBinary the ze under test.
func exaBGPClientEnv(test *exabgpTestEntry, port int, zeBinary, leBinary, configPath string) []string {
	// The le a helper reaches through PATH is not the file a `./le --name x`
	// launcher named when it is invoked as a bare `le`, so refuseWrongBuildName
	// (cmd/ze/le_build_name.go) would refuse it. Every spelling is dropped; PATH
	// below already selects the build.
	environ := env.Without(os.Environ(), "ze.le.build.name")
	portText := strconv.Itoa(port)
	var tb textbuf.Buffer
	environ = append(environ,
		"ze_test_bgp_port="+portText,
		"exabgp_tcp_port="+portText,
		"exabgp_tcp_connections="+strconv.Itoa(test.tcpConnections),
		"exabgp_api_cli=false",
		"exabgp_debug_rotate=true",
		"exabgp_debug_configuration=true",
		"exabgp_api_socketname=exabgp-test-"+portText,
		// Each daemon gets its own store. Without it they share the one derived
		// from the binary's location and corrupt each other's zefs and CA.
		tb.Reset().Str("ze.config.dir=").Str(filepath.Dir(configPath)).String(),
		// The daemon FORKS the helper a config's process block names, and a
		// config may name `le` there, as `le test interop-bgp exabgp-api
		// <profile>`. That le is the one running this suite, and it does not
		// always sit beside the ze under test: buildZe puts ze alone in the
		// session bin/, and a named build's le is bin/le-<name>/le. So the
		// running le's directory comes first, then ze's, then the inherited
		// PATH.
		tb.Reset().Str("PATH=").Str(filepath.Dir(leBinary)).Byte(os.PathListSeparator).
			Str(filepath.Dir(zeBinary)).Byte(os.PathListSeparator).Str(os.Getenv("PATH")).String(),
		// Appended AFTER os.Environ() so the verified binary wins over any
		// inherited ZE_BIN value.
		tb.Str("ZE_BIN=").Str(zeBinary).String(),
	)
	// The case's own settings come last, so one can override a value above.
	return exaBGPFixtureEnv(environ, test.env)
}

// ExaBGP gives a dotted variable priority over the same key with underscores.
// Strip inherited spellings before adding each fixture setting so the fixture's
// value reaches both the migrating process and the daemon it configures.
func exaBGPFixtureEnv(environ, settings []string) []string {
	for _, setting := range settings {
		key, _, _ := strings.Cut(setting, "=")
		environ = append(env.Without(environ, key), setting)
	}
	return environ
}

// exabgpClientConfigs is what a case's `option=file:` configs become: the path
// ze starts on, and the native text of every config the fixture named after the
// first, in fixture order.
//
// A case that names several configs is testing a RELOAD. The later ones are
// held as TEXT rather than written beside the active path, because a reload
// writes one of them OVER that path and nothing else ever reads them from disk.
//
// Concatenating them into one file was the old approximation and it was
// silently wrong: a second `neighbor` block for the same address overrides the
// first, so api-reload.1.conf's two static routes became one and the withdrawal
// its fixture expects on reload could never happen (ai/rules/principles.md).
type exabgpClientConfigs struct {
	path string
	// tempDir is set only when the runner created a temporary directory for
	// this test's migrated config; empty for unmigrated ExaBGP DUT configs.
	tempDir string
	reloads []string
}

func exaBGPClientConfig(ctx context.Context, test *exabgpTestEntry, zeBinary string) (exabgpClientConfigs, error) {
	native := make([]string, 0, len(test.configs))
	for _, source := range test.configs {
		migrated, err := migrateExaBGPConfig(ctx, zeBinary, source, test.env)
		if err != nil {
			return exabgpClientConfigs{}, err
		}
		native = append(native, strings.ReplaceAll(migrated, "local {", "local {\n\t\t\t\t\taccept false;"))
	}
	// A DIRECTORY per test, not just a file. ze derives its config directory
	// from its own binary unless ze.config.dir says otherwise
	// (internal/core/paths.DefaultConfigDir), so every concurrent daemon in this
	// suite shared one database store and one certificate authority. That is what
	// made the suite answer between 9 and 13 passes for an unchanged tree:
	// api-rib and api-rr-rib pass alone and deliver nothing under load.
	//
	// The migrated config lives in it and exaBGPClientEnv points ze at it, so
	// each daemon reads and writes its own store. Ze also starts in this
	// directory, so the config argument must be absolute even with a relative
	// TMPDIR.
	tempRoot, err := filepath.Abs(os.TempDir())
	if err != nil {
		return exabgpClientConfigs{}, fmt.Errorf("resolve ExaBGP test temporary directory: %w", err)
	}
	directory, err := os.MkdirTemp(tempRoot, "ze-exabgp-native-*")
	if err != nil {
		return exabgpClientConfigs{}, err
	}
	// Seeded from the run's own config directory, not left empty. The store
	// holds the local username and the plugin CA, and a daemon handed an empty
	// one spends its startup minting them: conf-watchdog, which runs a plugin
	// over that CA, timed out waiting for a daemon busy doing it.
	if err := copyConfigDir(paths.ConfigDirFromBinary(zeBinary), directory); err != nil {
		_ = os.RemoveAll(directory) //nolint:errcheck // best-effort cleanup of temporary config directory on setup failure
		return exabgpClientConfigs{}, err
	}
	// NOT ze.conf. That is the name the blob store adopts as its active config
	// (internal/core/resolve.DefaultConfig), so a file called that in the config
	// directory is migrated into the store at startup, and conf-watchdog timed
	// out waiting for a daemon busy doing it.
	path := filepath.Join(directory, "migrated.conf")
	if err := os.WriteFile(path, []byte(native[0]), 0o600); err != nil {
		_ = os.RemoveAll(directory) //nolint:errcheck // best-effort cleanup of temporary config directory on setup failure
		return exabgpClientConfigs{}, err
	}
	return exabgpClientConfigs{path: path, tempDir: directory, reloads: native[1:]}, nil
}

// absoluteBridgeRun rewrites the ExaBGP bridge's run command to an absolute
// path rooted at the directory the ExaBGP config came from.
//
// An ExaBGP config names its process script relative to itself, as
// `run ./run/api-announce.run`, and the migrated config is written to a
// temporary file somewhere else entirely. The relative path would then resolve
// against the daemon's working directory, where the script does not exist, and
// the bridge would start nothing.
//
// Only a run line under the bridge is rewritten, and only when its value is
// relative. An absolute path is already unambiguous and is left alone.
func absoluteBridgeRun(migrated, configDir string) string {
	const runKeyword = "run "
	lines := strings.Split(migrated, "\n")
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		command, ok := strings.CutPrefix(trimmed, runKeyword)
		if !ok {
			continue
		}
		command = strings.TrimSuffix(command, ";")
		command = strings.Trim(command, `"`)
		// Only an EXPLICITLY relative command is rooted at the config. A bare
		// name is resolved through PATH: a run line such as `le test
		// interop-bgp exabgp-api <profile>`, written as unquoted argv words,
		// would have its first word absolutised into a path under the config
		// directory, so the bridge would fork a file that does not exist.
		if isRelativeRunToken(command) {
			indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			var tb textbuf.Buffer
			lines[index] = tb.Str(indent).Str(runKeyword).Quoted(filepath.Join(configDir, command)).String()
			continue
		}
		if !strings.HasPrefix(command, "ze exabgp plugin ") {
			continue
		}
		fields := strings.Fields(command)
		changed := false
		for i := 3; i < len(fields); i++ {
			if isRelativeRunToken(fields[i]) {
				joined := filepath.Join(configDir, fields[i])
				if strings.ContainsAny(joined, " \t'\"") {
					joined = "'" + strings.ReplaceAll(joined, "'", `'\''`) + "'"
				}
				fields[i] = joined
				changed = true
			}
		}
		if !changed {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		var tb textbuf.Buffer
		lines[index] = tb.Str(indent).Str(runKeyword).Quoted(strings.Join(fields, " ")).String()
	}
	return strings.Join(lines, "\n")
}

func isRelativeRunToken(token string) bool {
	if strings.HasPrefix(token, "./") {
		return true
	}
	return strings.HasPrefix(token, "../")
}

// copyConfigDir seeds a per-test config directory from the one the run shares,
// so a daemon starts from the state every other test starts from and cannot
// corrupt a peer's store while it runs.
//
// The live store is the `database` tree, so directories are copied with their
// modes (the store refuses a node that is not 0600 or 0700), and a symlink is
// an error rather than a silent skip. A `database.zefs`
// blob is never copied: since the storage cutover a daemon refuses to open a
// directory that holds one ("run ze init --from"), so a stale blob left beside
// the run's store would stop every seeded daemon.
//
// A missing or unnamed source is not an error: ze mints what it needs, and the
// only cost is startup time.
func copyConfigDir(source, destination string) error {
	if source == "" {
		return nil
	}
	if _, err := os.ReadDir(source); err != nil {
		return nil //nolint:nilerr // an absent shared store is a state ze can start from
	}
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			// The source is LIVE: other tests' daemons write into it while this
			// walk runs, and one of them removes a file between the readdir that
			// listed it and the stat that reads it. That is the directory
			// behaving correctly, not a copy failure, so the entry is skipped.
			// Treating it as fatal failed one case at random per exabgp run,
			// always a different one, on the writability probe crashlog creates
			// and deletes in the shared crash directory.
			return nil
		}
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if strings.HasPrefix(entry.Name(), blobArtifactName) {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			// Same race, one step later: the entry was listed and is gone by
			// the time its mode is read.
			return nil
		}
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.Mkdir(target, info.Mode().Perm())
		}
		// A symlink is refused, never dereferenced and never dropped: the
		// store refuses one on open ("remove unsafe node"), and a seed copy
		// that silently lost a node would fail later, far from its cause.
		if !info.Mode().IsRegular() {
			return fmt.Errorf("copy config dir: %s is not a regular file (mode %s): remove it from %s", relative, info.Mode(), source)
		}
		data, err := os.ReadFile(path) //nolint:gosec // the run's own config directory
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// blobArtifactName is the blob store artifact and the prefix of its
// `.replaced-<stamp>` backups (internal/component/config/storage, blobName).
const blobArtifactName = "database.zefs"

// migrateExaBGPConfig converts one ExaBGP config into ze's syntax, with the
// bridge's `run` line rooted at the config's own directory.
func migrateExaBGPConfig(ctx context.Context, zeBinary, source string, fixtureEnv []string) (string, error) {
	command := exec.CommandContext(ctx, zeBinary, "exabgp", "migrate", source) //nolint:gosec // zeBinary is the ze under test, named on this runner's own command line
	command.Env = exaBGPFixtureEnv(os.Environ(), fixtureEnv)
	output, err := command.Output()
	if err != nil {
		// Output keeps the child's stderr on the exit error, and it is the only
		// place the migration says WHICH statement it refused: without it the
		// case failed on a bare `exit status 1`.
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && len(exitErr.Stderr) > 0 {
			diagnostic := strings.TrimSpace(string(exitErr.Stderr))
			failure := fmt.Errorf("migrate %s: %w: %s", source, err, diagnostic)
			if exitErr.ExitCode() == 1 && ctx.Err() == nil {
				return "", &exabgpMigrationRefusal{failure: failure, diagnostic: diagnostic}
			}
			return "", failure
		}
		return "", fmt.Errorf("migrate %s: %w", source, err)
	}
	return absoluteBridgeRun(string(output), filepath.Dir(source)), nil
}

const exabgpPythonModuleTimeout = 5 * time.Second

// ensureExaBGPPythonModule verifies that python3 can import `exabgp` before
// launching a case whose helper script imports it (for example,
// api-healthcheck-module). Cases whose scripts do not import `exabgp` skip the
// probe entirely.
func ensureExaBGPPythonModule(ctx context.Context, configs []string, probe func(context.Context) error) error {
	scripts, err := exabgpScriptsRequiringPythonModule(configs)
	if err != nil {
		return err
	}
	if len(scripts) == 0 {
		return nil
	}
	if err := probe(ctx); err != nil {
		return fmt.Errorf(
			"helper script %s imports Python module \"exabgp\", which is unavailable to python3 on PATH (%w); "+
				"fix: run ./le test functional exabgp (which supplies the pinned ExaBGP distribution via uv), "+
				"or run directly under uv: uv run --python 3.12 --with exabgp==5.0.15 ./le test exabgp api <case>",
			strings.Join(scripts, ", "), err,
		)
	}
	return nil
}

// probePythonExaBGPModule checks whether python3 on PATH can import `exabgp`.
func probePythonExaBGPModule(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, exabgpPythonModuleTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, "python3", "-c", "import exabgp")
	output, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return fmt.Errorf("%w: %s", err, detail)
		}
		return err
	}
	return nil
}

// exabgpScriptsRequiringPythonModule inspects every `run` script declared by
// configs and returns those whose source imports Python's `exabgp` package
// (not local helper modules such as `exabgp_api`).
func exabgpScriptsRequiringPythonModule(configs []string) ([]string, error) {
	var need []string
	seen := make(map[string]bool)
	for _, cfgPath := range configs {
		data, err := os.ReadFile(cfgPath) //nolint:gosec // cfgPath comes from the discovered ExaBGP fixture set.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read ExaBGP config %s: %w", cfgPath, err)
		}
		cfgDir := filepath.Dir(cfgPath)
		for _, scriptPath := range extractExaBGPRunScripts(string(data), cfgDir) {
			if seen[scriptPath] {
				continue
			}
			seen[scriptPath] = true
			imports, err := scriptImportsPythonExaBGP(scriptPath)
			if err != nil {
				return nil, err
			}
			if imports {
				need = append(need, scriptPath)
			}
		}
	}
	return need, nil
}

// extractExaBGPRunScripts returns resolved file paths referenced by `run ...;`
// directives in an ExaBGP config body.
func extractExaBGPRunScripts(configText, configDir string) []string {
	var paths []string
	for line := range strings.SplitSeq(configText, "\n") {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		trimmed := strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(trimmed, "run ")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), ";"))
		rest = strings.Trim(rest, `"'`)
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		target := fields[0]
		base := filepath.Base(target)
		if (base == "python" || base == "python3") && len(fields) >= 2 {
			target = fields[1]
		}
		target = strings.Trim(target, `"'`)
		if target == "" {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(configDir, target)
		}
		paths = append(paths, target)
	}
	return paths
}

// scriptImportsPythonExaBGP reports whether scriptPath is an existing regular
// file containing a Python import of `exabgp` (e.g. `import exabgp` or
// `from exabgp.application.healthcheck import main`).
func scriptImportsPythonExaBGP(scriptPath string) (bool, error) {
	info, err := os.Stat(scriptPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat ExaBGP helper script %s: %w", scriptPath, err)
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	data, err := os.ReadFile(scriptPath) //nolint:gosec // scriptPath is resolved from the fixture's own run directive.
	if err != nil {
		return false, fmt.Errorf("read ExaBGP helper script %s: %w", scriptPath, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if pythonLineImportsExaBGP(line) {
			return true, nil
		}
	}
	return false, nil
}

// isPythonExaBGPModule reports whether a Python module token refers to the
// `exabgp` package (and not a distinct module like `exabgp_api`).
func isPythonExaBGPModule(mod string) bool {
	if mod == "exabgp" {
		return true
	}
	return strings.HasPrefix(mod, "exabgp.")
}

// pythonLineImportsExaBGP reports whether one Python source line imports the
// `exabgp` package (excluding distinct top-level modules like `exabgp_api`).
func pythonLineImportsExaBGP(line string) bool {
	if idx := strings.IndexByte(line, '#'); idx >= 0 {
		line = line[:idx]
	}
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 {
		return false
	}
	switch fields[0] {
	case "from":
		return isPythonExaBGPModule(fields[1])
	case "import":
		rest := strings.Join(fields[1:], " ")
		for item := range strings.SplitSeq(rest, ",") {
			itemFields := strings.Fields(strings.TrimSpace(item))
			if len(itemFields) == 0 {
				continue
			}
			if isPythonExaBGPModule(itemFields[0]) {
				return true
			}
		}
	}
	return false
}
