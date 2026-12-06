package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/test/runner"
)

// VALIDATES: the supervised and manual Ze clients start in the directory of
// their migrated configuration. The shell observes the child's actual cwd.
// PREVENTS: the client's startup picking up host state in the runner's cwd.
func TestExaBGPZeClientStartsInConfigDirectory(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	fixtureDir := t.TempDir()
	ze := filepath.Join(fixtureDir, "ze")
	const probe = `#!/bin/sh
case "$1" in
    exabgp) printf 'bgp {}\n' ;;
    start)
        config_dir=$(CDPATH= cd "${2%/*}" && pwd -P) || exit 2
        actual=$(pwd -P) || exit 3
        if [ "$actual" != "$config_dir" ]; then
            printf 'client cwd is %s, want %s\n' "$actual" "$config_dir" >&2
            exit 4
        fi
        test -f "$2"
        ;;
    *) exit 5 ;;
esac
`
	if err := os.WriteFile(ze, []byte(probe), 0o700); err != nil { //nolint:gosec // the launch probe is executable test code.
		t.Fatal(err)
	}
	test := &exabgpTestEntry{configs: []string{filepath.Join(fixtureDir, "fixture.conf")}}
	t.Run("supervised", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		client, _, err := startExaBGPClient(ctx, test, 17900, ze, exabgpDUTZe)
		if err != nil {
			t.Fatal(err)
		}
		defer stopExaProcess(client)
		select {
		case <-client.done:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := client.Err(); err != nil {
			t.Fatalf("start Ze client: %v\n%s", err, client.stderr.String())
		}
	})
	t.Run("foreground", func(t *testing.T) {
		if err := runExaBGPClientForeground(test, 17900, ze); err != nil {
			t.Fatalf("start Ze client: %v", err)
		}
	})
}

// VALIDATES: exaBGPClientConfig resolves a relative TMPDIR into an absolute
// path inside that directory, and runExaBGPClientForeground removes the
// per-run ze-exabgp-native-* temporary directory once the client exits.
// PREVENTS: a relative TMPDIR breaking the child's config lookup after cmd.Dir
// changes, or leaking per-test temporary directories on disk.
func TestExaBGPClientConfigRelativeTMPDIRCleanup(t *testing.T) {
	base := t.TempDir()
	const relTmp = "reltmp"
	if err := os.Mkdir(filepath.Join(base, relTmp), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(base)
	t.Setenv("TMPDIR", relTmp)

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	wantRoot := filepath.Join(cwd, relTmp)

	fixtureDir := t.TempDir()
	ze := filepath.Join(fixtureDir, "ze")
	const probe = `#!/bin/sh
case "$1" in
    exabgp) printf 'bgp {}\n' ;;
    start)
        case "$2" in
            /*) ;;
            *)
                printf 'config path is not absolute: %s\n' "$2" >&2
                exit 2
                ;;
        esac
        config_dir=$(CDPATH= cd "${2%/*}" && pwd -P) || exit 3
        actual=$(pwd -P) || exit 4
        if [ "$actual" != "$config_dir" ]; then
            printf 'client cwd is %s, want %s\n' "$actual" "$config_dir" >&2
            exit 5
        fi
        test -f "$2"
        ;;
    *) exit 6 ;;
esac
`
	if err := os.WriteFile(ze, []byte(probe), 0o700); err != nil { //nolint:gosec // the launch probe is executable test code.
		t.Fatal(err)
	}
	test := &exabgpTestEntry{configs: []string{filepath.Join(fixtureDir, "fixture.conf")}}

	configs, err := exaBGPClientConfig(t.Context(), test, ze)
	if err != nil {
		t.Fatalf("exaBGPClientConfig: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(configs.tempDir) //nolint:errcheck // best-effort cleanup on test failure
	})
	if !filepath.IsAbs(configs.path) {
		t.Fatalf("configs.path = %q, want absolute path", configs.path)
	}
	if configs.tempDir != filepath.Dir(configs.path) {
		t.Fatalf("configs.tempDir = %q, want %q", configs.tempDir, filepath.Dir(configs.path))
	}
	if filepath.Dir(configs.tempDir) != wantRoot {
		t.Fatalf("temp dir parent = %q, want %q", filepath.Dir(configs.tempDir), wantRoot)
	}
	if !strings.HasPrefix(filepath.Base(configs.tempDir), "ze-exabgp-native-") {
		t.Fatalf("temp dir name = %q, want ze-exabgp-native-* prefix", filepath.Base(configs.tempDir))
	}
	if err := os.RemoveAll(configs.tempDir); err != nil {
		t.Fatal(err)
	}

	if err := runExaBGPClientForeground(test, 17900, ze); err != nil {
		t.Fatalf("runExaBGPClientForeground: %v", err)
	}
	entries, err := os.ReadDir(wantRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("leaked temporary directories in %s: %v", wantRoot, names)
	}
}

// VALIDATES: the draft switch selects draft cases with their release's configs.
// PREVENTS: a draft proving another fixture, or running the wrong helper
// because its release's etc directory was looked up under the draft tree.
func TestExaBGPDraftDiscoveryUsesReleaseConfig(t *testing.T) {
	base := t.TempDir()
	const suiteName = exabgpSuiteOld42
	release := filepath.Join(base, "test", predecessorTestDir, suiteName)
	if err := os.MkdirAll(filepath.Join(release, "etc"), 0o750); err != nil {
		t.Fatal(err)
	}
	draft := runner.SuiteDir(base, filepath.Join(predecessorTestDir, suiteName), true)
	if err := os.MkdirAll(draft, 0o750); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		filepath.Join(draft, "draft.ci"):     "option=file:release.conf\n",
		filepath.Join(release, "release.ci"): "option=file:other.conf\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cli, err := parseExaBGPCLI([]string{"--draft"})
	if err != nil {
		t.Fatal(err)
	}
	suite, err := discoverExaBGPSuite(base, suiteName, cli.draft)
	if err != nil {
		t.Fatal(err)
	}
	if suite.tests.Count() != 1 {
		t.Fatalf("discovered %d fixtures, want only the draft", suite.tests.Count())
	}
	entry := suite.byNick["1"]
	if entry.ciFile != filepath.Join(draft, "draft.ci") || !slices.Equal(entry.configs, []string{filepath.Join(release, "etc", "release.conf")}) {
		t.Errorf("draft case %s resolves configs %v", entry.ciFile, entry.configs)
	}
}

// VALIDATES: the foreground and suite runner's shared launcher passes the Ze
// comparison mode explicitly and preserves the release default for proof.
func TestExaBGPServerArgsSelectComparison(t *testing.T) {
	test := &exabgpTestEntry{ciFile: "case.ci"}
	for _, dut := range []exabgpDUT{exabgpDUTZe, exabgpDUTExaBGP} {
		args := exaBGPServerArgs("le", test, 0, "", dut)
		mode := slices.Index(args, "--dut")
		if dut == exabgpDUTZe {
			if mode < 0 || mode+1 >= len(args) || args[mode+1] != "ze" {
				t.Errorf("Ze comparison arguments %q omit --dut ze", args)
			}
		} else if mode >= 0 {
			t.Errorf("release proof overrides the default comparison: %q", args)
		}
	}
}

func TestDiscoverExaBGPSuiteAssignsNumericIDsInDisplayOrder(t *testing.T) {
	base := t.TempDir()
	writeExaBGPFixture(t, base, "zeta", "conf-zeta.conf", 1)
	writeExaBGPFixture(t, base, "alpha", "conf-alpha.conf", 3)

	suite, err := discoverExaBGPSuite(base, exabgpSuiteEncoding, false)
	if err != nil {
		t.Fatalf("discover ExaBGP suite: %v", err)
	}

	registered := suite.tests.Registered()
	if len(registered) != 2 {
		t.Fatalf("registered tests = %d, want 2", len(registered))
	}
	if registered[0].Nick != "1" || registered[0].Name != "alpha" {
		t.Fatalf("first test = %s %s, want 1 alpha", registered[0].Nick, registered[0].Name)
	}
	if registered[1].Nick != "2" || registered[1].Name != "zeta" {
		t.Fatalf("second test = %s %s, want 2 zeta", registered[1].Nick, registered[1].Name)
	}

	alpha := suite.byNick["1"]
	if alpha == nil {
		t.Fatal("missing metadata for nick 1")
	}
	if alpha.tcpConnections != 3 {
		t.Fatalf("tcpConnections = %d, want 3", alpha.tcpConnections)
	}
	wantConfig := filepath.Join(base, "test", "exabgp-compat", "etc", "conf-alpha.conf")
	if len(alpha.configs) != 1 || alpha.configs[0] != wantConfig {
		t.Fatalf("configs = %#v, want %s", alpha.configs, wantConfig)
	}
}

func TestDiscoverExaBGPSuiteParsesSerialOption(t *testing.T) {
	base := t.TempDir()
	writeExaBGPFixture(t, base, "watchdog", "conf-watchdog.conf", 1, "option=serial")

	suite, err := discoverExaBGPSuite(base, exabgpSuiteEncoding, false)
	if err != nil {
		t.Fatalf("discover ExaBGP suite: %v", err)
	}

	test := suite.byNick["1"]
	if test == nil {
		t.Fatal("missing metadata for nick 1")
	}
	if !test.serial {
		t.Fatal("serial option was not parsed")
	}
}

func TestParseExaBGPCIRejectsMissingConfig(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "test", "exabgp-compat")
	if err := os.MkdirAll(filepath.Join(root, "encoding"), 0o755); err != nil {
		t.Fatal(err)
	}
	ciFile := filepath.Join(root, "encoding", "bad.ci")
	if err := os.WriteFile(ciFile, []byte("1:raw:FFFF\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	suite, err := discoverExaBGPSuite(base, exabgpSuiteEncoding, false)
	if err == nil {
		t.Fatalf("discover suite unexpectedly succeeded: %#v", suite)
	}
}

// the three TestResolveZeDaemonBinary* cases here tested a private
// resolver this package should never have had. Their subject (honor ZE_BIN,
// find this session's binary, fail closed when there is none) is buildZe, which
// already carries that coverage in build_test.go -- TestBuildZeNoBuild,
// TestBuildZeNoBuildEnvOverride, TestBuildZeNoBuildRelativeOverride -- and is
// enforced package-wide by TestSuiteRunnersResolveDUTThroughBuildZe. The
// duplicate resolver was deleted, so the coverage moves rather than shrinks.
//
// VALIDATES: cmd_exabgp.go names buildZe, so that structural guard cannot be
// satisfied by dropping the DUT lookup altogether.
// PREVENTS: the ExaBGP wrapper being left to guess again. It has no way to know
// where this session's bin/ is or which build tags a binary carries, and the
// version that guessed reached a stale root-level ./ze with no ze_exabgp
// command -- all 42 encoding tests red on "unknown command: exabgp"
// (ai/rules/evidence.md).
func TestExaBGPSuiteCallsBuildZe(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(".", "cmd_exabgp.go"))
	if err != nil {
		t.Fatalf("read cmd_exabgp.go: %v", err)
	}
	if !strings.Contains(string(src), "buildZe(ctx, baseDir)") {
		t.Error("cmd_exabgp.go must resolve the ze binary with buildZe(ctx, baseDir)")
	}
}

// VALIDATES: the resolved path reaches the wrapper process as ZE_BIN, last, so
// it beats any value inherited from the parent shell.
// PREVENTS: the wrapper guessing again because the runner resolved a binary and
// then never told it (ai/rules/evidence.md, "make the miss explicit at
// the producer").
func TestExaBGPClientEnvExportsResolvedZeBin(t *testing.T) {
	t.Setenv("ZE_BIN", "/inherited/ze")
	test := &exabgpTestEntry{record: &runner.Record{Nick: "1"}, tcpConnections: 1}

	got := exaBGPClientEnv(test, 17900, "/resolved/ze", "/resolved/le-x/le", "/work/ze-exabgp-native-7/ze.conf")

	last := ""
	for _, entry := range got {
		if strings.HasPrefix(entry, "ZE_BIN=") {
			last = entry
		}
	}
	if last != "ZE_BIN=/resolved/ze" {
		t.Fatalf("effective ZE_BIN = %q, want the resolved path", last)
	}

	// The store is per test. ze derives its config directory from its own binary
	// unless this says otherwise, so without it every concurrent daemon in the
	// suite shares one database store and one certificate authority.
	want := "ze.config.dir=/work/ze-exabgp-native-7"
	if !slices.Contains(got, want) {
		t.Fatalf("environment does not carry %q: %v", want, got)
	}
}

// VALIDATES: a helper a config runs as `le` reaches the le running the suite,
// and that le accepts the call. Method: build the client environment for a
// named build whose le is not beside the ze under test, and read PATH and the
// build-name variable the daemon's children inherit.
// PREVENTS: a config's `le test interop-bgp exabgp-api <profile>` finding
// no le (buildZe puts ze alone in the session bin/), or finding the named
// build and being refused by it because ZE_LE_BUILD_NAME named a build a bare
// `le` invocation cannot match (cmd/ze/le_build_name.go, refuseWrongBuildName).
func TestExaBGPClientEnvReachesTheRunningLe(t *testing.T) {
	t.Setenv("ZE_LE_BUILD_NAME", "x")
	t.Setenv("ze.le.build.name", "x")
	t.Setenv("PATH", "/usr/bin")
	test := &exabgpTestEntry{record: &runner.Record{Nick: "1"}, tcpConnections: 1}

	got := exaBGPClientEnv(test, 17900, "/session/bin/ze", "/repo/bin/le-x/le", "/work/ze.conf")

	path := ""
	for _, entry := range got {
		name, value, _ := strings.Cut(entry, "=")
		if strings.EqualFold(strings.ReplaceAll(name, ".", "_"), "ZE_LE_BUILD_NAME") {
			t.Errorf("the client environment carries %q, which makes the child le refuse", entry)
		}
		if name == "PATH" {
			path = value
		}
	}
	sep := string(os.PathListSeparator)
	want := "/repo/bin/le-x" + sep + "/session/bin" + sep + "/usr/bin"
	if path != want {
		t.Fatalf("effective PATH = %q, want %q: the running le first, then the ze under test", path, want)
	}
}

func writeExaBGPFixture(t *testing.T, base, name, config string, tcpConnections int, options ...string) {
	t.Helper()
	root := filepath.Join(base, "test", "exabgp-compat")
	if err := os.MkdirAll(filepath.Join(root, "encoding"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc", config), []byte("neighbor 127.0.0.1 { }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	content := "option=file:" + config + "\noption=tcp_connections:" + strconv.Itoa(tcpConnections) + "\n" + strings.Join(options, "\n")
	if err := os.WriteFile(filepath.Join(root, "encoding", name+".ci"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// exabgpAbsentULA is a unique-local address no host carries. `./le setup` adds
// fd00::2 and nothing else in fc00::/7, so this one is absent on a configured
// machine as well as on a bare one, and a probe of it always fails.
const exabgpAbsentULA = "fd00:7e57:c0de::1"

// TestExaBGPFixturePreflightNamesMissingLoopback drives the guard from the
// suite's own entry point: a fixture on disk, through discoverExaBGPSuite, into
// runOneExaBGPTest.
//
// The table in the runner package proves the scanner. This proves the WIRING,
// which is where this defect actually lived: the scanner was correct, and the
// exabgp-compat suite never called it because that suite has a parser and a
// runner of its own.
//
// The entry point is affordable here for the same reason the fix is worth
// having: the preflight refuses before either process starts, so a run that
// reaches this assertion has spawned nothing and taken no port. It is run for
// the absent address only, because the present-address arm would go on to
// launch a real daemon and a real peer.
//
// VALIDATES: a fixture whose config binds an address this host lacks fails the
// test at once, with the address and `./le setup` in the error, and with the
// failure typed so the suite can report it as a host problem.
// PREVENTS: the 180-second `context deadline exceeded` conf-ipself6 and
// conf-llnh-update paid, whose only other output was `Ze running`
// (plan/journal/failing-gate-prints-no-cause.md).
func TestExaBGPFixturePreflightNamesMissingLoopback(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "test", "exabgp-compat")
	for _, dir := range []string{"encoding", "etc"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	conf := "neighbor ::1 {\n\tlocal-address " + exabgpAbsentULA + ";\n\tlocal-as 12345;\n}\n"
	if err := os.WriteFile(filepath.Join(root, "etc", "conf-probe.conf"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	ci := "option=file:conf-probe.conf\noption=tcp_connections:1\n"
	if err := os.WriteFile(filepath.Join(root, "encoding", "conf-probe.ci"), []byte(ci), 0o600); err != nil {
		t.Fatal(err)
	}

	suite, err := discoverExaBGPSuite(base, exabgpSuiteEncoding, false)
	if err != nil {
		t.Fatalf("discover ExaBGP suite: %v", err)
	}
	test := suite.byNick["1"]
	if test == nil {
		t.Fatal("missing metadata for nick 1")
	}

	// The timeout is what the fixture would have burned. A run that reaches it
	// has not refused, so the assertions below are also a statement about how
	// long this test may take.
	ok, _ := runOneExaBGPTest(t.Context(), test, exabgpCLI{timeout: 5 * time.Second})
	if ok {
		t.Fatal("the test passed on a host that does not carry the address its config binds")
	}
	if test.record.FailureType != runner.FailTypeLoopbackMissing {
		t.Errorf("failure type = %q, want %q", test.record.FailureType, runner.FailTypeLoopbackMissing)
	}
	if test.record.Error == nil {
		t.Fatal("a failed record carries no error")
	}
	if !strings.Contains(test.record.Error.Error(), exabgpAbsentULA) {
		t.Errorf("error = %q, want the failing address named", test.record.Error)
	}
	if !strings.Contains(test.record.Error.Error(), "./le setup") {
		t.Errorf("error = %q, want the supported route named", test.record.Error)
	}
}

// TestParseExaBGPCIEnvOption proves `option=env:<key>=<value>` lines reach the
// environment of the daemon under test, after the runner's own variables so a
// case can override one, and that a line naming no key or no `=` is refused.
//
// VALIDATES: AC-10, an `exabgp.api.version` set before the daemon starts holds
// every script, proved against ExaBGP and ze by the same case.
func TestParseExaBGPCIEnvOption(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	tests := runner.NewTests()
	configDir := filepath.Join(dir, "configs")

	good := write("good.ci", "option=file:a.conf\noption=env:exabgp.api.version=4\n"+
		"option=env:exabgp_tcp_connections=2=x\n1:raw:FF\n")
	entry, err := parseExaBGPCI(configDir, tests.Add("good"), good)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"exabgp.api.version=4", "exabgp_tcp_connections=2=x"}
	if !slices.Equal(entry.env, want) {
		t.Fatalf("env = %v, want %v", entry.env, want)
	}
	environ := exaBGPClientEnv(entry, 1790, filepath.Join(dir, "ze"), filepath.Join(dir, "le"), filepath.Join(dir, "a.conf"))
	if got := environ[len(environ)-2:]; !slices.Equal(got, want) {
		t.Errorf("client env ends %v, want the case's %v last", got, want)
	}

	for _, bad := range []string{"option=env:", "option=env:novalue", "option=env:=4"} {
		path := write("bad.ci", "option=file:a.conf\n"+bad+"\n")
		_, err := parseExaBGPCI(configDir, tests.Add("bad"), path)
		if err == nil {
			t.Errorf("%q was accepted", bad)
			continue
		}
		if !strings.Contains(err.Error(), "option=env:<key>=<value>") {
			t.Errorf("%q: error = %v, want it to show the form", bad, err)
		}
	}
}

// VALIDATES: P-4(a). runningLE answers this process's own executable, the le
// running the suite, even when PATH names another le first. Method: put an
// executable decoy `le` alone on PATH, then compare runningLE with
// os.Executable and with the decoy.
// PREVENTS: a helper a config runs as `le` reaching another build's le found on
// PATH, because exaBGPClientEnv puts runningLE's directory first on the PATH
// the daemon's children inherit.
func TestRunningLEIsThisExecutableNotPATH(t *testing.T) {
	decoyDir := t.TempDir()
	decoy := filepath.Join(decoyDir, "le")
	if err := os.WriteFile(decoy, []byte("#!/bin/sh\nexit 97\n"), 0o700); err != nil { //nolint:gosec // the decoy must be executable for a PATH lookup to find it
		t.Fatal(err)
	}
	t.Setenv("PATH", decoyDir)
	want, err := os.Executable()
	if err != nil {
		t.Fatalf("this test binary cannot name itself: %v", err)
	}

	got, err := runningLE()
	if err != nil {
		t.Fatalf("runningLE: %v", err)
	}
	if got == decoy {
		t.Fatalf("runningLE answered the decoy le found on PATH (%s), not this executable (%s)", got, want)
	}
	if got != want {
		t.Fatalf("runningLE = %q, want this executable %q", got, want)
	}
}

// VALIDATES: the startup and reload migrations see the fixture's API version.
// PREVENTS: migrating a historical helper under the host's default version or
// leaking its version to the next fixture.
func TestExaBGPFixtureEnvReachesMigration(t *testing.T) {
	t.Setenv("exabgp_api_version", "6")
	t.Setenv("exabgp.api.version", "6")
	program := filepath.Join(t.TempDir(), "ze")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nprintenv exabgp.api.version || printenv exabgp_api_version\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		env  []string
		want string
	}{
		{[]string{"exabgp_api_version=4"}, "4"},
		{nil, "6"},
	} {
		entry := &exabgpTestEntry{configs: []string{"initial.conf", "reload.conf"}, env: tc.env}
		daemonEnv := exaBGPClientEnv(entry, 1790, program, "/bin/le", "initial.conf")
		if tc.env != nil && slices.Contains(daemonEnv, "exabgp.api.version=6") {
			t.Fatal("the host's dotted API version overrides the fixture in the daemon")
		}
		configs, err := exaBGPClientConfig(t.Context(), entry, program)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(configs.path)) })
		initial, err := os.ReadFile(configs.path)
		if err != nil {
			t.Fatal(err)
		}
		if string(initial) != tc.want+"\n" || !slices.Equal(configs.reloads, []string{tc.want + "\n"}) {
			t.Errorf("initial = %q, reloads = %q, want %q in each", initial, configs.reloads, tc.want)
		}
	}
}

// VALIDATES: AC-9, parseExaBGPCI refuses any `option=` directive outside the
// union of runner-owned and mock-BGP-owned options, naming the file, line,
// option, and fix, while accepting every known runner and mock option and
// every tracked ExaBGP compatibility fixture.
// PREVENTS: an unread or misspelled `option=` line being silently dropped at
// discovery so a case runs as if the option were absent.
func TestParseExaBGPCIRefusesUnknownOption(t *testing.T) {
	dir := t.TempDir()
	configDir := filepath.Join(dir, "etc")
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	unknowns := []string{
		"option=bogus:1",
		"option=bogus",
		"option=serial:1",
		"option=update:send-other-route",
		"option=open:unknown",
		"option=bind:ipv4",
		"option=frames:all",
		"option=notification:other",
		"option=asn:",
		"option=timeout:",
	}
	for _, bad := range unknowns {
		t.Run("refuses/"+bad, func(t *testing.T) {
			tests := runner.NewTests()
			path := write("bad.ci", "option=file:a.conf\n"+bad+"\n1:raw:FF\n")
			_, err := parseExaBGPCI(configDir, tests.Add("bad"), path)
			if err == nil {
				t.Fatalf("parseExaBGPCI accepted unknown option %q", bad)
			}
			msg := err.Error()
			if !strings.Contains(msg, bad) {
				t.Errorf("error %q does not name option %q", msg, bad)
			}
			if !strings.Contains(msg, ":2:") {
				t.Errorf("error %q does not name line 2", msg)
			}
			if !strings.Contains(msg, "remove it") {
				t.Errorf("error %q does not name the fix", msg)
			}
		})
	}

	t.Run("accepts-known-runner-and-mock-options", func(t *testing.T) {
		tests := runner.NewTests()
		body := strings.Join([]string{
			"option=file:a.conf",
			"option=tcp_connections:1",
			"option=serial",
			"option=env:exabgp.api.version=4",
			"option=asn:65000",
			"option=bind:ipv6",
			"option=frames:none",
			"option=notification:send-notification",
			"option=open:inspect-open-message",
			"option=open:send-unknown-capability",
			"option=open:send-unknown-message",
			"option=timeout:5",
			"option=update:send-default-route",
			"1:raw:FF",
		}, "\n") + "\n"
		path := write("good.ci", body)
		if _, err := parseExaBGPCI(configDir, tests.Add("good"), path); err != nil {
			t.Fatalf("parseExaBGPCI refused known options: %v", err)
		}
	})

	t.Run("accepts-every-tracked-exabgp-compat-fixture", func(t *testing.T) {
		base := filepath.Join("..", "..", "..")
		for _, suiteName := range exabgpSuites {
			suite, err := discoverExaBGPSuite(base, suiteName, false)
			if err != nil {
				t.Fatalf("discoverExaBGPSuite(%q): %v", suiteName, err)
			}
			if suite.tests.Count() == 0 {
				t.Fatalf("discoverExaBGPSuite(%q) found 0 fixtures", suiteName)
			}
		}
	})
}

// VALIDATES: ensureExaBGPPythonModule detects scripts importing Python's
// `exabgp` package (including real api-healthcheck-module.conf), skips probing
// scripts that only import local helpers like `exabgp_api`, and fails up front
// naming the script and the uv/functional fix when `exabgp` is missing.
// PREVENTS: direct `./le test exabgp api api-healthcheck-module` hanging for
// 70s on repeated script crashes without naming the missing Python module.
func TestEnsureExaBGPPythonModule(t *testing.T) {
	dir := t.TempDir()
	runDir := filepath.Join(dir, "run")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) string {
		path := filepath.Join(dir, rel)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	write("run/uses-exabgp.run", "#!/usr/bin/env python3\nfrom exabgp.application.healthcheck import main\n")
	write("run/uses-local.run", "#!/usr/bin/env python3\nfrom exabgp_api import send\n")
	cfgNeeds := write("needs.conf", "process hc {\n\trun ./run/uses-exabgp.run;\n}\n")
	cfgLocal := write("local.conf", "process loc {\n\trun ./run/uses-local.run;\n}\n")

	t.Run("local-helper-script-does-not-probe", func(t *testing.T) {
		probed := false
		err := ensureExaBGPPythonModule(t.Context(), []string{cfgLocal}, func(context.Context) error {
			probed = true
			return os.ErrNotExist
		})
		if err != nil {
			t.Fatalf("unexpected error for local helper script: %v", err)
		}
		if probed {
			t.Error("probe should not run for a script that only imports exabgp_api")
		}
	})

	t.Run("missing-exabgp-module-refuses-with-fix", func(t *testing.T) {
		err := ensureExaBGPPythonModule(t.Context(), []string{cfgNeeds}, func(context.Context) error {
			return os.ErrNotExist
		})
		if err == nil {
			t.Fatal("expected refusal when python3 cannot import exabgp")
		}
		msg := err.Error()
		for _, want := range []string{"uses-exabgp.run", `Python module "exabgp"`, "./le test functional exabgp", "uv run"} {
			if !strings.Contains(msg, want) {
				t.Errorf("refusal %q missing %q", msg, want)
			}
		}
	})

	t.Run("present-exabgp-module-passes", func(t *testing.T) {
		probed := false
		err := ensureExaBGPPythonModule(t.Context(), []string{cfgNeeds}, func(context.Context) error {
			probed = true
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error when exabgp is importable: %v", err)
		}
		if !probed {
			t.Error("expected probe to run for script importing exabgp")
		}
	})

	t.Run("tracked-api-healthcheck-module-detected", func(t *testing.T) {
		tracked := filepath.Join("..", "..", "..", "test", "exabgp-compat", "etc", "api-healthcheck-module.conf")
		got, err := exabgpScriptsRequiringPythonModule([]string{tracked})
		if err != nil {
			t.Fatalf("exabgpScriptsRequiringPythonModule(%s): %v", tracked, err)
		}
		if len(got) != 1 || filepath.Base(got[0]) != "api-healthcheck-module.run" {
			t.Fatalf("exabgpScriptsRequiringPythonModule(%s) = %v, want [api-healthcheck-module.run]", tracked, got)
		}
	})
}
