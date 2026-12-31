// Design: docs/architecture/testing/ci-format.md -- web browser test CLI

package cli

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/config/storage"
	webtesting "github.com/ze-software/ze/internal/component/web/testing"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/commandflag"
	"github.com/ze-software/ze/internal/test/labconfig"
	"github.com/ze-software/ze/internal/test/runner"
	"github.com/ze-software/ze/internal/test/sessionpath"
	"github.com/ze-software/ze/internal/test/trace"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	webConcurrency = 4
	webPortBase    = 10200 // above .ci runner range (1790-based) to avoid collisions

	webDaemonStartCommand = "start"
	webDaemonPortFlag     = "--web"
	webAdminUsername      = "admin"
	webAdminRole          = "admin"

	// Only the web UI serves TLS. The looking glass and the chaos dashboard
	// listen in plain HTTP under test, because these tests read CONTENT.
	schemeHTTP  = "http://"
	schemeHTTPS = "https://"
)

const webUsageHeader = `Usage: le test web [options] [test-ids...]

Run web browser functional tests in parallel.
Requires: agent-browser CLI. The ze binary is resolved like every other suite
(ZE_BIN, else this session's bin/, else built here).

Options:
`

const webUsageExamples = `
Examples:
  le test web --all          Run all tests in test/web/
  le test web -p nav         Run tests matching "nav"
  le test web --start 4      Resume at id 4 and run through the end
  le test web 1 2            Run specific tests by id
  le test web -v             Verbose output
  le test web -l             List every test with N/TOTAL and one-based id
  le test web -l -p nav      List only the tests -p nav runs
`

// webBrowserMissing decides what happens when agent-browser is not in PATH:
// hard failure under the verify gate (a silent skip would record a full PASS
// that never ran the .wb suite), silent skip for casual local runs.
func webBrowserMissing(verifyMode bool) error {
	if verifyMode {
		return errors.New("agent-browser not found in PATH: the web suite is part of the verify gate and cannot be skipped silently; install agent-browser or skip explicitly with ZE_SKIP_SUITES=web")
	}
	return nil
}

// CmdWeb is the harness command `le test web`, registered by
// internal/le/test/web. It answers the process exit code.
func CmdWeb(args []string) int {
	if err := cmdWebMain(args); err != nil {
		if reported, ok := errors.AsType[*commandflag.ReportedError](err); ok {
			return reported.ExitCode()
		}
		if !errors.Is(err, ErrTestsFailed) {
			os.Stderr.WriteString(err.Error()) //nolint:errcheck // terminal output
			os.Stderr.WriteString("\n")        //nolint:errcheck // terminal output
		}
		return 1
	}
	return 0
}

func cmdWebMain(args []string) error {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	all := fs.Bool("a", false, "run all tests")
	fs.BoolVar(all, "all", false, "run all tests")
	pattern := fs.String("p", "", "run tests whose id or name contains pattern (as typed, not a regex or a glob)")
	fs.StringVar(pattern, "pattern", "", "run tests whose id or name contains pattern (as typed, not a regex or a glob)")
	verbose := fs.Bool("v", false, "verbose output")
	fs.BoolVar(verbose, "verbose", false, "verbose output")
	quiet := fs.Bool("q", false, "minimal output")
	fs.BoolVar(quiet, "quiet", false, "minimal output")
	listOnly := fs.Bool("l", false, listFlagUsage)
	fs.BoolVar(listOnly, "list", false, listFlagUsage)
	start := fs.String("start", "", "start at test id/name and run through the end")
	draft := fs.Bool("draft", false, "discover from test/draft/web instead of test/web (tests under development)")

	fs.Usage = func() {
		os.Stderr.WriteString(webUsageHeader) //nolint:errcheck // terminal output
		fs.PrintDefaults()
		os.Stderr.WriteString(webUsageExamples) //nolint:errcheck // terminal output
	}

	if asksForHelp(args) {
		fs.Usage()
		return nil
	}

	if err := commandflag.Parse(fs, args); err != nil {
		return err
	}

	baseDir, err := FindBaseDir()
	if err != nil {
		return fmt.Errorf("find base dir: %w", err)
	}

	testDir := runner.SuiteDir(baseDir, "web", *draft)
	runner.ResetNickCounter()
	tests := runner.NewTestSet[*zeTestWebTest]()
	if walkErr := discoverWebTests(tests, testDir, baseDir, webConcurrency); walkErr != nil {
		return walkErr
	}

	if tests.Count() == 0 {
		return fmt.Errorf("no .wb files found in %s", testDir)
	}

	// selection reads the flags when it is called: --list takes the line as
	// typed, and a run takes it after the no-selector default below.
	selection := func() runner.Selection {
		return runner.Selection{
			All:     *all,
			Start:   *start,
			Pattern: *pattern,
			Args:    fs.Args(),
		}
	}
	if *listOnly {
		return tests.List(selection())
	}

	if !*all && *pattern == "" && *start == "" && fs.NArg() == 0 {
		*all = true
	}
	selected, err := tests.Select(selection())
	if err != nil {
		return err
	}
	if selected == 0 {
		fs.Usage()
		return nil
	}
	if err := webDiscoveryErrors(tests.Selected()); err != nil {
		return err
	}

	runnable := webRunnableTests(tests.Selected())
	if len(runnable) > 0 {
		// refuse-by-default: guards CmdWeb -- outside verification mode, a reported missing-browser skip exits successfully; webBrowserMissing refuses it in verification mode.
		if _, lookErr := exec.LookPath("agent-browser"); lookErr != nil {
			if err := webBrowserMissing(runner.VerifyModeEnabled()); err != nil {
				return err
			}
			fmt.Fprintf(os.Stdout, "agent-browser not found in PATH, skipping web tests\n") //nolint:errcheck // terminal output
			return nil
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// Resolve (and, off LE_TEST_NO_BUILD, build) the DUT through the same helper
	// every other suite uses, so ZE_BIN is honored. Hardcoding <baseDir>/bin/ze
	// was wrong in BOTH directions: the functional flow builds its isolated set
	// into tmp/testbin-*/bin and exports ZE_BIN there, never populating
	// <baseDir>/bin, so on a fresh checkout all 87 tests died instantly on
	// "fork/exec bin/ze: no such file or directory" (every CI run), while on a
	// developer host a leftover bin/ze made the suite silently test a stale
	// binary that was not the one under test.
	var bins zeTestWebBinaries
	if len(runnable) > 0 {
		bins, err = zeTestResolveWebBinaries(ctx, baseDir, runnable)
		if err != nil {
			return err
		}
	}

	return runWebTests(ctx, tests.Selected(), bins, baseDir, *verbose, *quiet)
}

// runWebTests owns scheduler admission through the callback's completed cleanup.
// Its caller MUST discover every selected case before resolving dependencies.
func runWebTests(ctx context.Context, selected []*zeTestWebTest, bins zeTestWebBinaries, baseDir string, verbose, quiet bool) error {
	colors := runner.NewColors()
	pr := runner.NewParallelRunner[*zeTestWebTest](colors)
	pr.SetLabel("web")
	pr.SetConcurrency(webConcurrency)
	pr.SetQuiet(quiet)
	pr.SetVerbose(verbose)
	pr.SetBaseDir(baseDir)
	// A case that needs a build tag the built ze lacks is skipped, naming
	// the tag and how to build with it, before it takes a port or a browser.
	admission := runner.NewDUTAdmission(bins.ze)
	pr.SetAdmission(func(test *zeTestWebTest) (string, error) {
		if test.parsed == nil {
			return "", nil // zeTestRunWebTest refuses an undiscovered case.
		}
		return admission.Admit(&test.parsed.Admission)
	})

	records := make([]*runner.Record, len(selected))
	for i, t := range selected {
		record := pr.AddTestWithNick(t.Name, t.Nick, t, func(runCtx context.Context, test *zeTestWebTest) (bool, error) {
			return zeTestRunWebTest(runCtx, test, bins, webConcurrency)
		})
		webAdmissionRecord(record, t)
		records[i] = record
	}

	pr.SetOnFail(func(t *zeTestWebTest, err error) {
		if err != nil {
			t.SetError(err)
		}
		fmt.Fprintf(os.Stdout, "  %s\n", t.GetError()) //nolint:errcheck // terminal output
		// Under -v the whole step trace shows what ran; otherwise only the
		// failed step, so a normal run stays concise.
		if verbose {
			trace.PrintTrace(os.Stdout, t.Name, t.Steps, colors.Enabled())
			return
		}
		trace.PrintFailedSteps(os.Stdout, t.Name, t.Steps, colors.Enabled())
	})

	success := pr.Run(ctx)
	// Quiet output suppresses onFail. Scheduler admission errors must still
	// reach the case result when its execution callback never ran, and so
	// must a skip, which a caller could not otherwise tell from a pass.
	for i, record := range records {
		if record.Error != nil {
			selected[i].SetError(record.Error)
		}
		selected[i].skipped = record.SkipReason
	}

	if verbose {
		for _, t := range selected {
			if t.GetError() == nil && len(t.Steps) > 0 {
				trace.PrintTrace(os.Stdout, t.Name, t.Steps, colors.Enabled())
			}
		}
	}

	if !success {
		return ErrTestsFailed
	}
	return nil
}

func zeTestRunWebTest(ctx context.Context, test *zeTestWebTest, bins zeTestWebBinaries, concurrency int) (passed bool, runErr error) {
	if test.admission.ParseFailed {
		test.SetError(test.admission.Error)
		return false, test.GetError()
	}
	if test.admission.SkipReason != "" {
		return true, nil
	}
	tc := test.parsed
	if tc == nil {
		err := fmt.Errorf("web case %s was not discovered; parse it before execution", test.Path)
		test.SetError(err)
		return false, err
	}
	ctx, cancel, err := webtesting.CaseContext(ctx, tc.Timeout, concurrency)
	if err != nil {
		test.SetError(err)
		return false, err
	}
	defer cancel()
	kind := tc.ServerKind()

	reservation, _, err := runner.ReservePorts(webPortBase, webServerPorts(kind))
	if err != nil {
		test.SetError(fmt.Errorf("reserve port: %w", err))
		return false, test.GetError()
	}
	defer reservation.Release()

	port := reservation.Start
	var tb textbuf.Buffer
	listenAddr := tb.Str("127.0.0.1:").Int(int64(port)).String()

	var (
		srv    *zeTestWebServer
		scheme string
	)

	if err := webPluginRefusal(tc); err != nil {
		test.SetError(err)
		return false, err
	}

	switch kind {
	case webtesting.WBServerLG:
		scheme = schemeHTTP
		srv, err = zeTestStartLGServer(ctx, bins, listenAddr, reservation.Start+1, tc.Env)
	case webtesting.WBServerLGNoEngine:
		scheme = schemeHTTP
		srv, err = zeTestStartLGNoEngineServer(ctx, bins, listenAddr, tc.Env)
	case webtesting.WBServerChaos:
		scheme = schemeHTTP
		srv, err = zeTestStartChaosServer(ctx, bins, listenAddr, tc.Env)
	case webtesting.WBServerWeb:
		scheme = schemeHTTPS
		srv, err = zeTestStartWebServer(ctx, bins.ze, listenAddr, !tc.RequiresAuth(), tc.Auth, tc.Env)
	case webtesting.WBServerDaemon:
		scheme = schemeHTTPS
		srv, err = zeTestStartDaemonWebServer(ctx, bins.ze, listenAddr, tc.Env, tc.Plugins, tc.Auth)
	case webtesting.WBServerFleetHub:
		scheme = schemeHTTPS
		srv, err = zeTestStartFleetHubServer(ctx, bins.ze, listenAddr, labconfig.FleetHubPorts{
			SSH: reservation.Start + 1, Plugin: reservation.Start + 2, Managed: reservation.Start + 3,
		}, tc.Env, tc.Auth)
	default:
		panic("BUG: unknown normalized web test server")
	}

	if err != nil {
		test.SetError(fmt.Errorf("start %s server: %w", kind, err))
		return false, test.GetError()
	}
	defer func() {
		if err := srv.stop(); err != nil {
			passed = false
			runErr = errors.Join(runErr, err)
			test.SetError(runErr)
		}
	}()

	baseURL := tb.Reset().Str(scheme).Str(listenAddr).String()
	runCtx := ctx
	if srv.control != nil {
		runCtx = webtesting.WithServerControl(runCtx, srv.control)
	}
	result := webtesting.RunWBCase(runCtx, tc, baseURL, zeTestBrowserSession(test.Nick))
	test.Steps = result.Steps

	if result.Skipped {
		return true, nil
	}
	if !result.Passed {
		test.SetError(fmt.Errorf("%s", result.Error))
		return false, test.GetError()
	}
	return true, nil
}

// webServerPorts answers how many consecutive ports a case of kind leases. The
// first one is always the port the browser opens.
func webServerPorts(kind webtesting.WBServer) int {
	if kind == webtesting.WBServerLG {
		return 2 // The second is the BGP peer its pages report on.
	}
	if kind == webtesting.WBServerFleetHub {
		return fleetHubPorts
	}
	return 1
}

type zeTestWebTest struct {
	runner.BaseTest
	Path  string
	Steps []trace.StepResult
	// Discovery owns this snapshot; execution MUST NOT mutate it or reread Path.
	parsed    *webtesting.WBTestCase
	admission runner.Record
	// skipped is the reason the run skipped the case, as the scheduler
	// recorded it (a discovery skip or a needs-build-tag mismatch with the
	// DUT); empty for a case that ran. runWebTests sets it after Run.
	skipped string
}

type zeTestWebServer struct {
	mu      sync.Mutex
	cmd     *runner.ServerProcess
	aux     *runner.ServerProcess // the looking glass's BGP peer, or the fleet hub's managed device
	tempDir string
	control webtesting.ServerControlFunc
}

// zeTestWebBinaries are the programs this suite can start. Ze serves its three
// htmx interfaces from three binaries, so a suite that proves all three in a
// browser needs all three.
type zeTestWebBinaries struct {
	// ze serves the web UI, and the looking glass as one of its listeners.
	ze string
	// zeTest is THIS program, which supplies the BGP sink peer the looking
	// glass reports on. os.Executable is what names it: the suite is already
	// running from the binary the run was built against, so resolving it any
	// other way could pick up a different build.
	zeTest string
	// chaos is the le personality, which serves the chaos dashboard as
	// `le chaos run`. Empty when no selected test asks for it, because building
	// it costs a minute that a web-only run should not pay.
	// zeTestStartChaosServer refuses rather than starting nothing.
	chaos string
}

// zeTestResolveWebBinaries resolves the programs the selected tests need.
//
// The chaos build is CONDITIONAL and the looking glass one is not: `ze` is
// needed by every test, while `le` is a second full compile of cmd/ze under
// different tags. It is built only when a selected test names the chaos
// server, so the common run is unchanged.
func zeTestResolveWebBinaries(ctx context.Context, baseDir string, tests []*zeTestWebTest) (zeTestWebBinaries, error) {
	var bins zeTestWebBinaries

	ze, err := buildZe(ctx, baseDir)
	if err != nil {
		return bins, err
	}

	bins.ze = ze

	self, err := os.Executable()
	if err != nil {
		return bins, fmt.Errorf("resolve this test binary: %w", err)
	}

	bins.zeTest = self

	// The chaos dashboard is `le chaos run`, and this process IS that le:
	// every harness command runs as `le test <name>` (D-8), so the web suite
	// serves the dashboard from its own executable and builds nothing.
	if zeTestWantsChaos(tests) {
		bins.chaos = self
	}

	return bins, nil
}

// zeTestWantsChaos reports whether any selected test drives the chaos dashboard.
func zeTestWantsChaos(tests []*zeTestWebTest) bool {
	for _, t := range tests {
		if t.parsed.ServerKind() == webtesting.WBServerChaos {
			return true
		}
	}

	return false
}

// zeTestEnv returns the server process environment: this process's, plus the
// pairs the test declared with option=env.
func zeTestEnv(vars []webtesting.WBEnvVar, extra ...string) []string {
	out := append(os.Environ(), extra...)

	var tb textbuf.Buffer
	for _, v := range vars {
		out = append(out, tb.Reset().Str(v.Var).Byte('=').Str(v.Value).String())
	}

	return out
}

// lgConfigTemplate is the daemon configuration the looking-glass suite runs.
//
// It states three things the pages need and nothing else. The looking glass
// listens on its own port with TLS off, because these tests read CONTENT over
// a plain URL. One peer dials the sink on the second reserved port, so the
// session reaches Established and `show bgp` reports a real row rather
// than an empty table. `accept false` keeps the daemon off port 179, which a
// test host does not grant an unprivileged process.
//
// The two ends carry DIFFERENT addresses. 127.0.0.0/8 is one loopback, so both
// ends can sit on it, and a session whose local and remote address are the same
// string is a state no operator has: a next-hop rule that compares a route's
// next hop against the peer's address cannot be tested by a config where the
// two are one. The sink listens on 127.0.0.1, so the daemon takes 127.0.0.2.
const lgConfigTemplate = `environment {
	looking-glass {
		enabled true
		auth-mode open
		server main {
			ip 127.0.0.1
			port $LG_PORT
			tls false
		}
	}
}

bgp {
	peer sink {
		connection {
			remote {
				ip 127.0.0.1
				port $BGP_PORT
			}
			local {
				ip 127.0.0.2
				accept false
			}
		}
		session {
			asn {
				local 65000
				remote 65000
			}
			router-id 10.0.0.1
			family {
				ipv4/unicast { prefix { maximum 1000; } }
			}
			capability {
				graceful-restart disable
			}
		}
	}
}
`

// zeTestStartLGServer starts the looking glass: a BGP sink peer, then a daemon
// that dials it and serves /lg/ on listenAddr.
//
// The sink comes FIRST on purpose. The daemon's connect-retry timer is measured
// in tens of seconds, so a peer that is not listening when the daemon starts
// costs the test that whole timer before the table shows anything.
func zeTestStartLGServer(ctx context.Context, bins zeTestWebBinaries, listenAddr string, bgpPort int, envVars []webtesting.WBEnvVar) (*zeTestWebServer, error) {
	_, lgPort, _ := net.SplitHostPort(listenAddr)
	bgpPortText := textbuf.StringInt(int64(bgpPort))

	tempDir, tempErr := os.MkdirTemp(sessionpath.DefaultScratchRoot(), "ze-lg-test-*")
	if tempErr != nil {
		return nil, fmt.Errorf("create temp config dir: %w", tempErr)
	}

	peer := exec.CommandContext(ctx, bins.zeTest, "test", "peer", "--mode", "sink", "--port", bgpPortText) //nolint:gosec // test binary path
	peer.Env = zeTestEnv(envVars)

	peerProcess, err := runner.StartServerProcess(peer)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("start bgp sink peer: %w", err), os.RemoveAll(tempDir))
	}

	config := strings.NewReplacer("$LG_PORT", lgPort, "$BGP_PORT", bgpPortText).Replace(lgConfigTemplate)

	var tb textbuf.Buffer

	cmd := exec.CommandContext(ctx, bins.ze, "-") //nolint:gosec // test binary path
	cmd.Stdin = strings.NewReader(config)
	cmd.Env = zeTestEnv(envVars, tb.Str("ze.config.dir=").Str(tempDir).String())

	process, err := runner.StartServerProcess(cmd)
	if err != nil {
		return nil, errors.Join(err, peerProcess.Close(), os.RemoveAll(tempDir))
	}

	srv := &zeTestWebServer{cmd: process, aux: peerProcess, tempDir: tempDir}

	// Probe the peers PAGE, not the root: /lg/ redirects, and a redirect proves
	// the mux is mounted without proving the page renders.
	if err := zeTestProbeReady(ctx, schemeHTTP, listenAddr, "/lg/peers", zeTestReadyTimeout(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("looking glass not ready: %w", err), srv.stop())
	}

	return srv, nil
}

// zeTestStartLGNoEngineServer starts the looking glass with an engine that
// always fails, so its pages and its stream take the engine-unavailable path.
//
// It runs `le mock lg`, not the daemon: the looking glass dispatches in
// process, so a daemon with no BGP configured still answers an empty peer list,
// and the engine-error path cannot be reached through configuration.
func zeTestStartLGNoEngineServer(ctx context.Context, bins zeTestWebBinaries, listenAddr string, envVars []webtesting.WBEnvVar) (*zeTestWebServer, error) {
	cmd := exec.CommandContext(ctx, bins.zeTest, "mock", "lg", "--listen", listenAddr) //nolint:gosec // test binary path
	cmd.Env = zeTestEnv(envVars)

	process, err := runner.StartServerProcess(cmd)
	if err != nil {
		return nil, err
	}

	srv := &zeTestWebServer{cmd: process}

	if err := zeTestProbeReady(ctx, schemeHTTP, listenAddr, "/lg/peers", zeTestReadyTimeout(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("looking glass not ready: %w", err), srv.stop())
	}

	return srv, nil
}

// zeTestStartChaosServer starts the chaos dashboard.
//
// The dashboard is `le chaos run --in-process`. In-process mode forks no ze
// daemon, so the orchestrator never resolves one through --binary or PATH
// (internal/chaos/orchestrator/cli.go): the le build carries the daemon itself.
//
// The run duration outlives any .wb budget on purpose: the chaos run stops itself
// when its run ends, and a dashboard that exited mid-test would fail the
// assertions with an empty page instead of a verdict. srv.stop() ends this one.
func zeTestStartChaosServer(ctx context.Context, bins zeTestWebBinaries, listenAddr string, envVars []webtesting.WBEnvVar) (*zeTestWebServer, error) {
	if bins.chaos == "" {
		return nil, errors.New("no le binary was built for this run's chaos dashboard")
	}

	_, portStr, _ := net.SplitHostPort(listenAddr)

	var tb textbuf.Buffer

	cmd := exec.CommandContext(ctx, bins.chaos, //nolint:gosec // test binary path
		"chaos", "run", "--in-process", webDaemonPortFlag, tb.Byte(':').Str(portStr).String(),
		"--duration", "10m", "--peers", "6", "--seed", "42", "--routes", "20", "--quiet")
	cmd.Env = zeTestEnv(envVars)

	process, err := runner.StartServerProcess(cmd)
	if err != nil {
		return nil, err
	}

	srv := &zeTestWebServer{cmd: process}

	if err := zeTestProbeReady(ctx, schemeHTTP, listenAddr, "/", zeTestReadyTimeout(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("chaos dashboard not ready: %w", err), srv.stop())
	}

	return srv, nil
}

// zeTestReadyTimeout uses the scheduler's concurrency policy. ProbeReady also
// inherits the absolute case deadline, so startup cannot get a fresh case budget.
func zeTestReadyTimeout(ctx context.Context) time.Duration {
	return webtesting.Bound(ctx, 30*time.Second)
}

// zeTestStartDaemonWebServer starts the web UI on a running daemon: `ze start
// <config> --web <port>`. Auth declarations install real config users/profiles
// and omit --insecure-web. Unlike --web-only, the daemon owns the confirmed-
// commit window, so a web `commit confirmed` opens one.
func zeTestStartDaemonWebServer(ctx context.Context, zeBin, listenAddr string, envVars []webtesting.WBEnvVar, plugins []string, authUsers []webtesting.WBAuthUser) (*zeTestWebServer, error) {
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	configBody, err := labconfig.WebDaemonWithAuth(ctx, plugins, authUsers)
	if err != nil {
		return nil, err
	}
	_, portStr, _ := net.SplitHostPort(listenAddr)
	tempDir, tempErr := os.MkdirTemp(sessionpath.DefaultScratchRoot(), "ze-web-daemon-test-*")
	if tempErr != nil {
		return nil, fmt.Errorf("create temp config dir: %w", tempErr)
	}
	if err := zeTestSeedWebUsers(ctx, tempDir, len(authUsers) == 0, authUsers); err != nil {
		return nil, errors.Join(fmt.Errorf("seed web users: %w", err), os.RemoveAll(tempDir))
	}
	configPath := filepath.Join(tempDir, "web-daemon.conf")
	if err := os.WriteFile(configPath, configBody, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("write daemon config: %w", err), os.RemoveAll(tempDir))
	}
	args := []string{webDaemonStartCommand, configPath, webDaemonPortFlag, portStr}
	if len(authUsers) == 0 {
		args = append(args, "--insecure-web")
	}
	binPath, binErr := resolveWebBinaryPath(zeBin)
	if binErr != nil {
		return nil, errors.Join(binErr, os.RemoveAll(tempDir))
	}
	cmd := exec.CommandContext(ctx, binPath, args...) //nolint:gosec // test binary path
	cmd.Dir = tempDir
	var tb textbuf.Buffer
	cmd.Env = zeTestEnv(envVars, tb.Str("ze.config.dir=").Str(tempDir).String())

	process, err := runner.StartServerProcess(cmd)
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(tempDir))
	}

	srv := &zeTestWebServer{cmd: process, tempDir: tempDir}
	if err := zeTestProbeReady(ctx, schemeHTTPS, listenAddr, "/", zeTestReadyTimeout(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("daemon not ready: %w", err), srv.stop())
	}

	return srv, nil
}

func zeTestStartWebServer(ctx context.Context, zeBin, listenAddr string, insecure bool, authUsers []webtesting.WBAuthUser, envVars []webtesting.WBEnvVar) (*zeTestWebServer, error) {
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	if labconfig.WebAuthNeedsDaemon(authUsers) {
		return zeTestStartDaemonWebServer(ctx, zeBin, listenAddr, envVars, nil, authUsers)
	}
	_, portStr, _ := net.SplitHostPort(listenAddr)
	tempDir, tempErr := os.MkdirTemp(sessionpath.DefaultScratchRoot(), "ze-web-test-*")
	if tempErr != nil {
		return nil, fmt.Errorf("create temp config dir: %w", tempErr)
	}
	if err := zeTestSeedWebUsers(ctx, tempDir, insecure, authUsers); err != nil {
		return nil, errors.Join(fmt.Errorf("seed web users: %w", err), os.RemoveAll(tempDir))
	}
	// --web-only starts the standalone web UI (no BGP engine, no config
	// required). The .wb suite exercises the UI surface -- config editor,
	// navigation, fragments, SSE log stream -- which RunWebOnly serves in full;
	// it never needs live peer data. Plain "start --web" would demand a loaded
	// config and exit before binding the port (ze_core_start.go:219), so every
	// test timed out at the readiness probe.
	//
	// --insecure-web is dropped for tests that declare option=auth so the login
	// flow and role gating are exercised against real authentication.
	args := []string{webDaemonStartCommand, webDaemonPortFlag, portStr, "--web-only"}
	if insecure {
		args = append(args, "--insecure-web")
	}
	binPath, binErr := resolveWebBinaryPath(zeBin)
	if binErr != nil {
		return nil, errors.Join(binErr, os.RemoveAll(tempDir))
	}
	cmd := exec.CommandContext(ctx, binPath, args...) //nolint:gosec // test binary path
	cmd.Dir = tempDir
	var tb textbuf.Buffer
	cmd.Env = zeTestEnv(envVars, tb.Str("ze.config.dir=").Str(tempDir).String())

	process, err := runner.StartServerProcess(cmd)
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(tempDir))
	}

	srv := &zeTestWebServer{cmd: process, tempDir: tempDir}
	if err := zeTestProbeReady(ctx, schemeHTTPS, listenAddr, "/", zeTestReadyTimeout(ctx)); err != nil {
		return nil, errors.Join(fmt.Errorf("daemon not ready: %w", err), srv.stop())
	}

	return srv, nil
}

// resolveWebBinaryPath makes a relative binary path absolute before setting
// cmd.Dir to the isolated tempDir; bare executable names are left for PATH.
func resolveWebBinaryPath(zeBin string) (string, error) {
	if filepath.IsAbs(zeBin) {
		return zeBin, nil
	}
	if !strings.ContainsRune(zeBin, filepath.Separator) {
		return zeBin, nil
	}
	abs, err := filepath.Abs(zeBin)
	if err != nil {
		return "", fmt.Errorf("resolve ze binary path %q: %w", zeBin, err)
	}
	return abs, nil
}

// zeTestSeedWebUsers writes a zefs local-admin credential into the temp config
// store (pre-creating the database/ tree, which ze then opens rather than recreates)
// so the Users page lists the always-on "(system)" power user, matching a real
// appliance provisioned by `ze init`.
//
// Under --insecure-web the hash is never used to log in; it only needs to be
// non-empty for the power-user loader to surface the account
// (cmd/ze/hub/main_servers.go usersFromZefsDB). For an auth test (insecure ==
// false) a declared admin user is seeded with a real bcrypt hash. If every
// declared identity is a reader, a separate synthetic power admin is seeded;
// the daemon's config authenticates the readers with their declared profiles.
// A reader is never promoted into the unconditional zefs power identity.
// Cancellation checks surround synchronous bcrypt and store calls. They cannot
// interrupt a blocked file operation or lock; this is not a hard elapsed bound.
func zeTestSeedWebUsers(ctx context.Context, configDir string, insecure bool, authUsers []webtesting.WBAuthUser) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	username := webAdminUsername
	passwordHash := "$2y$10$ze.web.test.placeholder.admin.hash.value.unused" //nolint:gosec // G101: placeholder test hash, replaced with a real bcrypt hash for auth tests
	if !insecure && len(authUsers) > 0 {
		admin := zeTestPickAdmin(authUsers)
		username = admin.Name
		hash, hashErr := bcrypt.GenerateFromPassword([]byte(admin.Password), bcrypt.DefaultCost)
		if hashErr != nil {
			return hashErr
		}
		passwordHash = string(hash)
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	// The daemon opens the tree store under configDir; a blob seeded here would
	// be refused by storage.Open and no web daemon would start.
	store, err := storage.CreatePopulated(configDir, func(seed storage.Storage) error {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		if err := seed.WriteFile(zefs.KeyLocalAdminUsername.Pattern, []byte(username), 0); err != nil {
			return err
		}
		return seed.WriteFile(zefs.KeyLocalAdminPassword.Pattern, []byte(passwordHash), 0)
	})
	if err != nil {
		return err
	}
	return errors.Join(store.Close(), context.Cause(ctx))
}

// zeTestPickAdmin selects a declared admin or a distinct synthetic power user.
// The synthetic name search is bounded by the number of authored identities:
// at least one of len(users)+1 candidates cannot already be declared.
func zeTestPickAdmin(users []webtesting.WBAuthUser) webtesting.WBAuthUser {
	for _, u := range users {
		if u.Role == webAdminRole {
			return u
		}
		if u.Role == "" {
			return u
		}
	}
	for index := range len(users) + 1 {
		var name textbuf.Buffer
		candidate := name.Str("wb-seeded-admin-").Int(int64(index)).String()
		used := false
		for _, user := range users {
			if user.Name == candidate {
				used = true
				break
			}
		}
		if !used {
			return webtesting.WBAuthUser{Name: candidate, Password: "ze-web-fixture-admin", Role: webAdminRole} //nolint:gosec // G101: synthetic credential for the runner-created test tree, never production credentials
		}
	}
	panic("BUG: synthetic browser power-user name search exhausted")
}

func zeTestProbeReady(ctx context.Context, scheme, addr, path string, timeout time.Duration) error {
	// A bare TCP connect succeeds the instant the listener binds, which can be
	// before the HTTP routes are mounted: a browser hitting the server in that
	// window gets an empty page. Require a real HTTP response (any status proves
	// the mux is serving) so the readiness signal matches what the browser needs.
	// This closes the flaky "(empty page)" failures seen under parallel load.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := &http.Client{
		Timeout: 500 * time.Millisecond,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // local self-signed cert under --insecure-web
		},
	}
	defer client.CloseIdleConnections()
	var tb textbuf.Buffer
	url := tb.Str(scheme).Str(addr).Str(path).String()
	var lastErr error
	for {
		if ctx.Err() != nil {
			return errors.Join(context.Cause(ctx), lastErr)
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
		if reqErr != nil {
			return reqErr
		}
		resp, doErr := client.Do(req)
		if doErr == nil {
			resp.Body.Close() //nolint:errcheck // readiness probe, body unused
			return context.Cause(ctx)
		}
		lastErr = doErr
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(context.Cause(ctx), lastErr)
		case <-timer.C:
		}
	}
}

// stop MUST finish before the callback releases ports or returns its scheduler
// lease. Each child has one Wait owner; all cleanup errors affect the verdict.
func (s *zeTestWebServer) stop() error {
	s.mu.Lock()
	cmd := s.cmd
	aux := s.aux
	s.aux = nil
	s.mu.Unlock()

	var err error
	if cmd != nil {
		err = errors.Join(err, cmd.Close())
	}
	if aux != nil {
		err = errors.Join(err, aux.Close())
	}
	if s.tempDir != "" {
		if removeErr := os.RemoveAll(s.tempDir); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remove server directory %s: %w", s.tempDir, removeErr))
		}
	}
	return err
}

// zeTestBrowserSession names the agent-browser session one test drives. The
// agent-browser daemon is per user, not per process, so several le test web
// runs on one host (sessions share the machine) see each other's sessions. A
// name built from the test nick alone made two concurrent runs drive the SAME
// browser for the same test number, and a run that closed its sessions killed
// the other run's pages mid-step ("signal: killed" on open, or a page that
// shows the other run's URL). The process id makes the name unique among the
// runs alive at one time. Each test closes its own session when it finishes
// (runWBTestCase), and AGENT_BROWSER_IDLE_TIMEOUT_MS reaps a daemon whose run
// died, so no run ever closes a session it does not own.
func zeTestBrowserSession(nick string) string {
	var tb textbuf.Buffer
	return tb.Str("le-web-").Int(int64(os.Getpid())).Byte('-').Str(nick).String()
}
