package webtesting

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestParseHarnessDirectives verifies the new .wb option/action directives
// (viewport, locale, auth, login) parse into the WBTestCase fields.
//
// VALIDATES: option=viewport/locale/auth populate Viewport/Locale/Auth and
// RequiresAuth; action=login parses as an action step.
// PREVENTS: a silent regression where a new directive is ignored (the parser
// fails closed on unknown directives, but the field plumbing needs its own
// guard).
func TestParseHarnessDirectives(t *testing.T) {
	content := strings.Join([]string{
		"option=viewport:width=390:height=844",
		"option=locale:lang=fr",
		"option=auth:user=noc:password=secret:role=read-only",
		"option=auth:user=root:password=admin-pw:role=admin",
		"action=login:user=noc:password=secret",
		"action=open:path=/admin/",
		"expect=element:text=Forbidden",
	}, "\n")

	tc, err := ParseWBFile(content)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if tc.Viewport.Width != 390 || tc.Viewport.Height != 844 {
		t.Errorf("viewport = %dx%d, want 390x844", tc.Viewport.Width, tc.Viewport.Height)
	}
	if tc.Locale != "fr" {
		t.Errorf("locale = %q, want fr", tc.Locale)
	}
	if !tc.RequiresAuth() || len(tc.Auth) != 2 {
		t.Fatalf("auth users = %+v, want 2 and RequiresAuth", tc.Auth)
	}
	if tc.Auth[0] != (WBAuthUser{Name: "noc", Password: "secret", Role: "read-only"}) {
		t.Errorf("auth[0] = %+v", tc.Auth[0])
	}
	if tc.Auth[1].Role != "admin" {
		t.Errorf("auth[1].Role = %q, want admin", tc.Auth[1].Role)
	}
	// The login action is the first action step.
	if len(tc.Actions) == 0 || tc.Actions[0].Kind != "login" || tc.Actions[0].Values["user"] != "noc" {
		t.Errorf("first action = %+v, want login user=noc", tc.Actions)
	}
}

// TestParseAuthRequiresUser verifies auth without a user= is a parse error.
func TestParseAuthRequiresUser(t *testing.T) {
	if _, err := ParseWBFile("option=auth:password=x"); err == nil {
		t.Fatal("expected error for auth without user=")
	}
}

// TestParseViewportRejectsNonNumeric verifies a bad viewport width errors.
func TestParseViewportRejectsNonNumeric(t *testing.T) {
	if _, err := ParseWBFile("option=viewport:width=wide"); err == nil {
		t.Fatal("expected error for non-numeric viewport width")
	}
}

// TestSetViewportEmitsCommand verifies the viewport directive drives the real
// agent-browser "set viewport <w> <h>" command. As the first command on a fresh
// browser it also starts the daemon, so it must carry --ignore-https-errors.
func TestSetViewportEmitsCommand(t *testing.T) {
	logPath := installFakeAgentBrowser(t)
	b := newBrowser("https://127.0.0.1:1234")
	if err := b.setViewport(390, 844); err != nil {
		t.Fatalf("SetViewport: %v", err)
	}
	cmds := readAgentLog(t, logPath)
	if !slices.Contains(cmds, "--ignore-https-errors set viewport 390 844") {
		t.Errorf("commands = %v, want '--ignore-https-errors set viewport 390 844'", cmds)
	}
}

// TestSetLocaleEmitsAcceptLanguageHeader verifies the locale directive drives
// the agent-browser "set headers" command with an Accept-Language override. As
// the first command on a fresh browser it also starts the daemon, so it must
// carry --ignore-https-errors.
func TestSetLocaleEmitsAcceptLanguageHeader(t *testing.T) {
	logPath := installFakeAgentBrowser(t)
	b := newBrowser("https://127.0.0.1:1234")
	if err := b.setLocale("fr"); err != nil {
		t.Fatalf("SetLocale: %v", err)
	}
	cmds := readAgentLog(t, logPath)
	if !slices.Contains(cmds, `--ignore-https-errors set headers {"Accept-Language":"fr"}`) {
		t.Errorf("commands = %v, want the Accept-Language header set with cert-ignore", cmds)
	}
}

// TestLoginActionDrivesLoginForm verifies the login action fills both credentials,
// submits once, and waits for authenticated-page readiness before another open.
func TestLoginActionDrivesLoginForm(t *testing.T) {
	logPath := installFakeAgentBrowser(t)
	t.Setenv("AGENT_BROWSER_TEST_LOGIN_PENDING", "2")
	b := newBrowser("https://127.0.0.1:1234")
	if err := b.Login("noc", "secret"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := b.Open("/admin/peer/"); err != nil {
		t.Fatalf("open admin page: %v", err)
	}
	assertAgentCommands(t, logPath, []string{
		"--ignore-https-errors open about:blank",
		"sdk evaluate",
		"sdk addinitscript",
		"open https://127.0.0.1:1234/",
		"eval " + inflightIdleExpr,
		"fill #username noc",
		"get value #username",
		"fill #password secret",
		"get value #password",
		`click form[action="/login"] button[type="submit"]`,
		"eval " + loginReadyExpr,
		"eval " + loginReadyExpr,
		"eval " + loginReadyExpr,
		"open https://127.0.0.1:1234/admin/peer/",
		"eval " + inflightIdleExpr,
	})
}

// TestLoginRejectsIdleWithoutAuthentication keeps a rejected or never-completed
// native POST from passing merely because fetch/XHR traffic is idle.
func TestLoginRejectsIdleWithoutAuthentication(t *testing.T) {
	verifyMode(t, false)
	logPath := installFakeAgentBrowser(t)
	t.Setenv("AGENT_BROWSER_TEST_LOGIN_PENDING", "-1")
	b := newBrowser("https://127.0.0.1:1234")
	err := b.Login("noc", "secret")
	if err == nil {
		t.Fatal("login succeeded without an authenticated page")
	}
	if !strings.Contains(err.Error(), "login did not reach an authenticated page") {
		t.Errorf("login failure lost its completion condition: %v", err)
	}
	if !strings.Contains(err.Error(), `heading "Login"`) {
		t.Errorf("login failure lost the final snapshot: %v", err)
	}
	submits, polls := 0, 0
	for _, command := range readAgentLog(t, logPath) {
		if command == `click form[action="/login"] button[type="submit"]` {
			submits++
		}
		if command == "eval "+loginReadyExpr {
			polls++
		}
	}
	if submits != 1 {
		t.Errorf("submitted %d times, want exactly one", submits)
	}
	if polls < 2 {
		t.Errorf("observed readiness %d times, want bounded polling", polls)
	}
}

// TestFillIsBelievedOnlyWhenTheElementHoldsTheValue verifies a fill that reached
// no input is refused, and refused where it happened.
//
// VALIDATES: fillID returns an error naming the selector when the element does
// not hold the value afterwards, and returns nil when it does.
// PREVENTS: a .wb step that types into an element holding no value, reports
// success, and posts nothing. agent-browser fills a div, a span and a label the
// same way it fills an input. The run then fails wherever the missing value is
// finally asserted, which reads as the product losing the edit:
// test/web/interface-mac-override.wb spent months red that way on
// `fill:id=field-address`, the leaf editor's wrapper DIV, while
// test/web/scenario-interface-setup.wb PASSED on the same mistake because the
// assertion after it was already true.
func TestFillIsBelievedOnlyWhenTheElementHoldsTheValue(t *testing.T) {
	t.Run("input", func(t *testing.T) {
		installFakeAgentBrowser(t)
		b := newBrowser("https://127.0.0.1:1234")
		if err := b.fillID("field-address", "02:42:ac:11:00:02"); err != nil {
			t.Fatalf("fill an element that took the value: %v", err)
		}
	})

	t.Run("wrapper", func(t *testing.T) {
		installFakeAgentBrowser(t)
		t.Setenv("AGENT_BROWSER_TEST_UNFILLABLE", "#field-address")
		b := newBrowser("https://127.0.0.1:1234")
		err := b.fillID("field-address", "02:42:ac:11:00:02")
		if err == nil {
			t.Fatal("fill reported success on an element that holds no value")
		}
		// The selector, because the repair is to name a different element and
		// the operator of this message is the test author reading a suite log.
		if !strings.Contains(err.Error(), "#field-address") {
			t.Errorf("the refusal does not name the selector: %v", err)
		}
	})
}

// TestParseWaitUntilDirective verifies the state-based wait parses into an action
// carrying both of its keys.
//
// VALIDATES: action=wait-until:path=..:contains=.. becomes a wait-until action
// step with path and contains.
// PREVENTS: the directive parsing as a bare kind with its keys dropped, which
// would make waitUntil return its missing-parameter error at run time instead of
// waiting on anything.
func TestParseWaitUntilDirective(t *testing.T) {
	tc, err := ParseWBFile("action=wait-until:path=/config/diff:contains=Review changes (0)")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(tc.Actions) != 1 || tc.Actions[0].Kind != "wait-until" {
		t.Fatalf("actions = %+v, want one wait-until action", tc.Actions)
	}
	if got := tc.Actions[0].Values["path"]; got != "/config/diff" {
		t.Errorf("path = %q, want /config/diff", got)
	}
	if got := tc.Actions[0].Values["contains"]; got != "Review changes (0)" {
		t.Errorf("contains = %q, want %q", got, "Review changes (0)")
	}
}

// TestWaitUntilRefetchesUntilTheServerReportsTheState is the reason the directive
// exists: the state it waits for lives on the SERVER, so each round must fetch the
// page again. A wait that sampled the DOM once could only ever report the state
// that was true before the action it follows.
//
// VALIDATES: waitUntil re-opens the path until the served HTML contains the wanted
// text, then returns nil.
// PREVENTS: a single-sample wait passing on a stale readback, and a wait that
// re-reads the same loaded page forever.
func TestWaitUntilRefetchesUntilTheServerReportsTheState(t *testing.T) {
	logPath := installFlippingAgentBrowser(t, 3)
	b := newBrowser("https://127.0.0.1:1234")

	if err := b.waitUntil("/config/diff", "ready"); err != nil {
		t.Fatalf("waitUntil: %v", err)
	}

	opens := 0
	for _, c := range readAgentLog(t, logPath) {
		if strings.HasPrefix(c, "open ") {
			opens++
		}
	}
	if opens != 3 {
		t.Errorf("opened %d times, want 3 (one per poll until the server flipped)", opens)
	}
}

// TestWaitUntilRejectsMissingParameters keeps a mistyped directive loud. Both keys
// are required, and the run-time error names them; the deadline for a condition
// that never holds is retryCommand's, covered by TestRetryPositiveReturnsLastError.
//
// VALIDATES: an empty path or an empty contains fails immediately.
// PREVENTS: a wait-until with a dropped key silently waiting on nothing and
// passing.
func TestWaitUntilRejectsMissingParameters(t *testing.T) {
	installFlippingAgentBrowser(t, 1)
	b := newBrowser("https://127.0.0.1:1234")

	if err := b.waitUntil("", "ready"); err == nil {
		t.Error("waitUntil with no path returned nil, want an error")
	}
	if err := b.waitUntil("/config/diff", ""); err == nil {
		t.Error("waitUntil with no contains returned nil, want an error")
	}
}

// installFlippingAgentBrowser installs a fake agent-browser that serves
// "<html>pending</html>" until the flip-th `open`, then "<html>ready</html>". It
// models the only thing waitUntil is for: a server state that changes between two
// fetches of the same path.
func installFlippingAgentBrowser(t *testing.T, flip int) string {
	t.Helper()

	dir := t.TempDir()
	logPath := filepath.Join(dir, "agent-browser.log")
	bootstrap := installFakeObserver(t, logPath)
	opensPath := filepath.Join(dir, "opens")
	scriptPath := filepath.Join(dir, "agent-browser")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"$AGENT_BROWSER_TEST_LOG\"\n" +
		bootstrap +
		"case \"$1\" in\n" +
		"  eval) echo true ;;\n" +
		"  open) echo x >> \"" + opensPath + "\" ;;\n" +
		"  get)\n" +
		"    n=$(wc -l < \"" + opensPath + "\")\n" +
		"    if [ \"$n\" -ge " + strconv.Itoa(flip) + " ]; then echo '<html>ready</html>'; else echo '<html>pending</html>'; fi ;;\n" +
		"esac\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agent-browser: %v", err)
	}
	if err := os.WriteFile(opensPath, nil, 0o600); err != nil {
		t.Fatalf("write opens counter: %v", err)
	}

	t.Setenv("AGENT_BROWSER_TEST_LOG", logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

// TestRunWBTestCaseAppliesViewportAndLocaleFirst verifies the runner applies the
// viewport and locale session options before the first navigation.
func TestRunWBTestCaseAppliesViewportAndLocaleFirst(t *testing.T) {
	logPath := installFakeAgentBrowser(t)
	tc := &WBTestCase{
		Viewport: WBViewport{Width: 390, Height: 844},
		Locale:   "fr",
		Actions:  []WBAction{{Kind: "open", Values: map[string]string{"path": "/login"}, Line: 1}},
		Steps:    []WBStep{{Type: WBStepAction, ActionIndex: 0}},
	}
	res := runWBTestCase(tc, "https://127.0.0.1:1234", "sess-x")
	if !res.Passed {
		t.Fatalf("run failed: %s", res.Error)
	}
	cmds := readAgentLog(t, logPath)
	// Contains (not HasPrefix): the daemon-starting command carries a leading
	// --ignore-https-errors global flag, so the "set viewport"/"set headers"
	// text is not necessarily at the start of the logged line.
	viewportIdx := slices.IndexFunc(cmds, func(c string) bool { return strings.Contains(c, "set viewport") })
	localeIdx := slices.IndexFunc(cmds, func(c string) bool { return strings.Contains(c, "set headers") })
	openIdx := slices.IndexFunc(cmds, func(c string) bool { return strings.Contains(c, "open https://") })
	if viewportIdx < 0 || localeIdx < 0 || openIdx < 0 {
		t.Fatalf("missing commands: viewport=%d locale=%d open=%d in %v", viewportIdx, localeIdx, openIdx, cmds)
	}
	if viewportIdx > openIdx || localeIdx > openIdx {
		t.Errorf("viewport(%d)/locale(%d) must precede open(%d)", viewportIdx, localeIdx, openIdx)
	}
}

// TestParseServerAndEnvDirectives verifies the directives that decide WHICH
// server the harness starts and what environment it gets.
//
// VALIDATES: option=server populates Server, option=env is repeatable and
// ordered, and ServerKind defaults to the web UI.
// PREVENTS: an lg or chaos test running against the web UI, which would assert
// against a server that serves none of the routes it names.
func TestParseServerAndEnvDirectives(t *testing.T) {
	content := strings.Join([]string{
		"option=server:kind=lg",
		"option=env:var=ze.web.ui-mode:value=finder",
		"option=env:var=ze.log.level:value=debug",
		"action=open:path=/lg/peers",
	}, "\n")

	tc, err := ParseWBFile(content)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if tc.Server != WBServerLG || tc.ServerKind() != WBServerLG {
		t.Errorf("server = %q, want lg", tc.Server)
	}
	if len(tc.Env) != 2 {
		t.Fatalf("env = %+v, want 2 entries", tc.Env)
	}
	if tc.Env[0] != (WBEnvVar{Var: "ze.web.ui-mode", Value: "finder"}) {
		t.Errorf("env[0] = %+v", tc.Env[0])
	}
	if tc.Env[1].Var != "ze.log.level" {
		t.Errorf("env[1].Var = %q, want ze.log.level", tc.Env[1].Var)
	}
}

// TestServerKindDefaultsToWeb verifies a file that names no server drives the
// web UI, which is what the other 89 .wb tests rely on.
func TestServerKindDefaultsToWeb(t *testing.T) {
	tc, err := ParseWBFile("action=open:path=/\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if tc.ServerKind() != WBServerWeb {
		t.Errorf("default server = %q, want web", tc.ServerKind())
	}
}

// TestParseServerDaemonKind verifies option=server:kind=daemon selects the web
// UI served by a running daemon, the one kind whose commits reach the
// daemon's confirmed-commit window.
func TestParseServerDaemonKind(t *testing.T) {
	tc, err := ParseWBFile("option=server:kind=daemon\naction=open:path=/cli\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if tc.ServerKind() != WBServerDaemon {
		t.Errorf("server = %q, want daemon", tc.ServerKind())
	}
}

// TestParseServerFleetHubKind verifies option=server:kind=fleet-hub selects the
// hub with a managed device, with its users and environment kept.
//
// VALIDATES: the kind parses, and option=auth and option=env stay with it.
// PREVENTS: a fleet test that falls back to a server holding no device.
func TestParseServerFleetHubKind(t *testing.T) {
	tc, err := ParseWBFile("option=server:kind=fleet-hub\n" +
		"option=auth:user=noc:password=reader-fixture:role=read-only\n" +
		"option=env:var=ze.web.ui:value=finder\n" +
		"action=open:path=/\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if tc.ServerKind() != WBServerFleetHub {
		t.Errorf("server = %q, want fleet-hub", tc.ServerKind())
	}
	if !tc.RequiresAuth() {
		t.Error("the declared user was lost")
	}
	if len(tc.Env) != 1 {
		t.Errorf("env = %+v, want 1 entry", tc.Env)
	}
}

// TestParseServerRefusalListsEveryKind verifies the refusal of an unknown or a
// missing kind names each kind the parser accepts, and that each one parses.
//
// VALIDATES: the refusal and the accepted set are one list.
// PREVENTS: a kind the parser takes that its error text does not offer.
func TestParseServerRefusalListsEveryKind(t *testing.T) {
	for _, option := range []string{"option=server:kind=fleet", "option=server"} {
		_, err := ParseWBFile(option)
		if err == nil {
			t.Fatalf("%s: expected a refusal", option)
		}
		if want := "is not one of web, lg, lg-no-engine, chaos, daemon, fleet-hub"; !strings.Contains(err.Error(), want) {
			t.Errorf("%s: refusal %q does not say %q", option, err, want)
		}
	}
	for _, kind := range wbServerKinds {
		tc, err := ParseWBFile("option=server:kind=" + kind)
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if string(tc.ServerKind()) != kind {
			t.Errorf("%s parsed as %q", kind, tc.ServerKind())
		}
	}
}

// TestParseServerRejectsUnknownKind verifies an unknown kind fails PARSING.
//
// Failing closed is the whole point: the alternative is starting the default
// server and asserting against it, which is a green run that proves nothing
// about the interface the test names.
func TestParseServerRejectsUnknownKind(t *testing.T) {
	if _, err := ParseWBFile("option=server:kind=looking-glass"); err == nil {
		t.Fatal("expected error for an unknown server kind")
	}
}

// TestParseEnvRequiresVar verifies env without a var= is a parse error.
func TestParseEnvRequiresVar(t *testing.T) {
	if _, err := ParseWBFile("option=env:value=finder"); err == nil {
		t.Fatal("expected error for env without var=")
	}
}

// TestBackActionDrivesTheBrowserBackButton verifies action=back reaches
// agent-browser's own navigation command.
//
// VALIDATES: the back action is dispatched, not silently ignored.
// PREVENTS: a history test that navigates nowhere and then asserts it is on the
// page it never left.
func TestBackActionDrivesTheBrowserBackButton(t *testing.T) {
	logPath := installFakeAgentBrowser(t)
	b := newBrowser("https://127.0.0.1:1234")

	if err := executeAction(b, &WBAction{Kind: "back"}); err != nil {
		t.Fatalf("back: %v", err)
	}

	cmds := readAgentLog(t, logPath)
	if !slices.Contains(cmds, "back") {
		t.Errorf("commands = %v, want a back command", cmds)
	}
}

// TestForwardActionDrivesTheBrowserForwardButton verifies action=forward reaches
// agent-browser's own navigation command.
//
// VALIDATES: the forward action is dispatched, not silently ignored.
// PREVENTS: a history test that proves back alone. htmx 4 traverses the
// Navigation API in both directions, and an entry ahead of the current one is
// restored by a traversal nothing else in the .wb vocabulary can ask for.
func TestForwardActionDrivesTheBrowserForwardButton(t *testing.T) {
	logPath := installFakeAgentBrowser(t)
	b := newBrowser("https://127.0.0.1:1234")

	if err := executeAction(b, &WBAction{Kind: "forward"}); err != nil {
		t.Fatalf("forward: %v", err)
	}

	cmds := readAgentLog(t, logPath)
	if !slices.Contains(cmds, "forward") {
		t.Errorf("commands = %v, want a forward command", cmds)
	}
}

// TestURLExpectationReadsTheAddressBar verifies expect=url asks the browser for
// its address rather than for its accessibility snapshot.
//
// VALIDATES: checkURL issues `get url`.
// PREVENTS: the defect this replaced. checkURL read the snapshot, which never
// carries the address, so `expect=url:contains=` could only ever fail -- and no
// .wb used it, so nothing was red and nothing was proven.
func TestURLExpectationReadsTheAddressBar(t *testing.T) {
	logPath := installFakeAgentBrowser(t)
	b := newBrowser("https://127.0.0.1:1234")

	// The NEGATIVE form is what this drives: it reads one answer and judges it,
	// where the positive form would poll a fake that never returns an address
	// for the whole retry deadline. Both go through the same producer.
	if err := checkExpectation(b, &WBExpectation{
		Kind:   "url",
		Values: map[string]string{"not-contains": "/show/bgp"},
	}); err != nil {
		t.Fatalf("url expectation: %v", err)
	}

	cmds := readAgentLog(t, logPath)
	if !slices.Contains(cmds, "get url") {
		t.Errorf("commands = %v, want a `get url` command", cmds)
	}
}

// TestParseWBKVKeepsAColonBearingValue pins the separator rule.
//
// VALIDATES: a value carrying ':' arrives whole, and two keys on one line are
// still split from each other.
// PREVENTS: the silent truncation this parser shipped with. Splitting on every
// colon cut `value=02:42:ac:11:00:02` down to `02` and dropped the remaining
// segments, because they carry no '=' and the loop skipped them without a word.
// The .wb file still ran: it typed a shorter value and asserted a shorter
// string, so the MAC override test proved nothing about a MAC and no gate could
// see it.
func TestParseWBKVKeepsAColonBearingValue(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want map[string]string
	}{
		{
			name: "a MAC value survives whole",
			in:   "fill:id=field-address:value=02:42:ac:11:00:02",
			want: map[string]string{"id": "field-address", "value": "02:42:ac:11:00:02"},
		},
		{
			name: "so does one at the end of an expectation",
			in:   "html:contains=02:42:ac:11:00:02",
			want: map[string]string{"contains": "02:42:ac:11:00:02"},
		},
		{
			name: "a hyphenated key is a key",
			in:   "html:not-contains=error-panel collapsed",
			want: map[string]string{"not-contains": "error-panel collapsed"},
		},
		{
			name: "a path keeps its slashes and takes no key from them",
			in:   "open:path=/show/interface/ethernet/web-mac0/mac/",
			want: map[string]string{"path": "/show/interface/ethernet/web-mac0/mac/"},
		},
		{
			name: "a kind with no pairs answers nothing",
			in:   "wait",
			want: map[string]string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseWBKV(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("parseWBKV(%q) = %v, want %v", tc.in, got, tc.want)
			}
			for key, want := range tc.want {
				if got[key] != want {
					t.Errorf("parseWBKV(%q)[%q] = %q, want %q", tc.in, key, got[key], want)
				}
			}
		})
	}
}

// TestParsePluginDirective verifies option=plugin is repeatable and ordered,
// and that a plugin with no name is a parse error.
//
// VALIDATES: the daemon kind's config can load the internal plugins a test
// names, so a command only a plugin serves is reachable from a .wb test.
// PREVENTS: a nameless plugin entry reaching the config, where the daemon
// would refuse to start and the test would fail far from its cause.
func TestParsePluginDirective(t *testing.T) {
	tc, err := ParseWBFile("option=server:kind=daemon\noption=plugin:name=fakeenrich\noption=plugin:name=fakefib\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(tc.Plugins) != 2 || tc.Plugins[0] != "fakeenrich" || tc.Plugins[1] != "fakefib" {
		t.Errorf("plugins = %v, want [fakeenrich fakefib]", tc.Plugins)
	}
	if _, err := ParseWBFile("option=plugin:name="); err == nil {
		t.Fatal("expected error for plugin without name=")
	}
}
