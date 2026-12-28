// Design: docs/architecture/testing/ci-format.md -- web browser test parser
// Related: runner.go -- .wb test execution and browser control
// Related: expect.go -- expectation checking
//
// Package webtesting provides a declarative test framework for the web interface.
// Tests are written as .wb files with action= and expect= directives, executed
// against a headless browser via agent-browser.
package webtesting

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/test/runner"
)

// WBStepType identifies the kind of step in a web browser test case.
type WBStepType int

const (
	// WBStepAction is a browser action (navigate, click, fill).
	WBStepAction WBStepType = iota
	// WBStepExpect is a browser state assertion.
	WBStepExpect
)

// WBStep is an ordered entry in the test execution sequence.
type WBStep struct {
	Type        WBStepType
	ActionIndex int
	ExpectIndex int
}

// WBAction represents a browser action (navigate, click, fill, press, wait).
type WBAction struct {
	Kind   string            // open, click, fill, press, hover, wait, screenshot
	Values map[string]string // key=value pairs (path, text, ref, value, file, ms, load)
	Line   int               // source line number for error reporting
}

// WBExpectation represents a browser state assertion.
type WBExpectation struct {
	Kind   string            // element, breadcrumb, url, title, count
	Values map[string]string // key=value pairs (text, not-text, contains, not-contains, min)
	Line   int
}

// WBViewport is a browser viewport size from option=viewport:width=..:height=..
// The zero value means "use the harness default" (no resize).
type WBViewport struct {
	Width  int
	Height int
}

// WBAuthUser is a user the harness must seed and that a login action can use,
// from option=auth:user=..:password=..:role=.. (repeatable). A test that
// declares any auth user needs the server started with authentication enabled
// (not --insecure-web).
type WBAuthUser struct {
	Name     string
	Password string //nolint:gosec // G117: test-harness login password for a seeded .wb user, not a real secret
	Role     string // "", "admin", or "read-only"
}

// WBServer names the server a test drives. Ze serves three htmx interfaces from
// three different programs, and a browser proof of one of them has to start
// that one: the web UI is `ze start --web --web-only`, the looking glass is a
// listener of the `ze` daemon, and the chaos dashboard is `le chaos run`.
type WBServer string

const (
	// WBServerWeb is the config and monitoring UI, and the default.
	WBServerWeb WBServer = "web"
	// WBServerLG is the looking glass. Its pages read `show bgp`, so
	// the harness gives it a daemon with a peer rather than a bare listener.
	WBServerLG WBServer = "lg"
	// WBServerChaos is the chaos dashboard, served by le chaos run.
	WBServerChaos WBServer = "chaos"
	// WBServerLGNoEngine is the looking glass with an engine that always
	// fails, served by `le mock lg`. A daemon cannot be asked for that state:
	// the looking glass dispatches in process, so a daemon with no BGP still
	// answers an empty peer list rather than an error.
	WBServerLGNoEngine WBServer = "lg-no-engine"
	// WBServerDaemon is the web UI served by a running daemon (`ze start
	// <config> --web`) rather than by `--web-only`. Only a daemon owns the
	// confirmed-commit window, so a test of `commit confirmed` drives this.
	WBServerDaemon WBServer = "daemon"
	// WBServerFleetHub is the web UI of a hub that manages one real second ze,
	// the device edge-01, connected to it over the managed listener. The fleet
	// pages need it: only a hub with a connected device has a real estate.
	WBServerFleetHub WBServer = "fleet-hub"
)

// wbServerKinds is every kind option=server accepts, in the order a refusal
// lists them. The parser and its error text both read this list.
var wbServerKinds = []string{
	string(WBServerWeb), string(WBServerLG), string(WBServerLGNoEngine),
	string(WBServerChaos), string(WBServerDaemon), string(WBServerFleetHub),
}

// WBEnvVar is one environment variable the harness sets on the server process,
// from option=env:var=..:value=.. (repeatable). Ze reads its settings through
// dotted names (`ze.web.ui`), so a test that needs a non-default mode names it
// here instead of being skipped for want of a way to ask.
type WBEnvVar struct {
	Var   string
	Value string
}

// WBTestCase holds a parsed .wb test file.
type WBTestCase struct {
	// Admission holds shared resource declarations. The scheduler MUST copy
	// these fields before execution; parsing continues even after a skip.
	Admission runner.Record
	Actions   []WBAction
	Expects   []WBExpectation
	Steps     []WBStep
	// Timeout is the wall-clock budget the file declares with
	// option=timeout:value=. `runWBTestCase` (runner.go) enforces it. Until
	// 2026-08-23 it was a string that nothing read. Every .wb that declared a
	// timeout therefore declared nothing, and a hung web test hung the suite.
	Timeout    time.Duration
	SkipReason string       // from option=skip:reason=...; non-empty means skip the test
	Viewport   WBViewport   // from option=viewport:width=..:height=..
	Locale     string       // from option=locale:lang=.. (sets Accept-Language)
	Auth       []WBAuthUser // from option=auth:.. (repeatable); non-empty => server needs auth
	Server     WBServer     // from option=server:kind=.. (wbServerKinds); empty means web
	Env        []WBEnvVar   // from option=env:var=..:value=.. (repeatable)
	// Plugins names the internal plugins the daemon kind's config loads, from
	// option=plugin:name=.. (repeatable). Only the daemon kind's config takes
	// them, so the harness refuses the option on every other kind.
	Plugins  []string
	Comments []string
}

// RequiresAuth reports whether the test declared any auth user, meaning the
// harness must start the server with authentication enabled and seed the users.
func (tc *WBTestCase) RequiresAuth() bool { return len(tc.Auth) > 0 }

// ServerKind returns the server this test drives, defaulting to the web UI.
func (tc *WBTestCase) ServerKind() WBServer {
	if tc.Server == "" {
		return WBServerWeb
	}

	return tc.Server
}

// ParseWBFile parses a .wb file content into a WBTestCase.
func ParseWBFile(content string) (*WBTestCase, error) {
	tc := &WBTestCase{
		Timeout: defaultWBTimeout,
	}

	lineNum := 0
	for line := range strings.SplitSeq(content, "\n") {
		lineNum++
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			if strings.HasPrefix(line, "# ") {
				tc.Comments = append(tc.Comments, line)
			}
			continue
		}

		directive, rest, found := strings.Cut(line, "=")
		if !found {
			return nil, fmt.Errorf("line %d: missing '=' in directive: %s", lineNum, line)
		}

		var err error
		switch directive {
		case "option":
			err = parseWBOption(tc, rest, lineNum)
		case "action":
			err = parseWBAction(tc, rest, lineNum)
		case "expect":
			err = parseWBExpect(tc, rest, lineNum)
		default: // unknown directive -- fail immediately
			return nil, fmt.Errorf("line %d: unknown directive %q", lineNum, directive)
		}
		if err != nil {
			return nil, err
		}
	}

	return tc, nil
}

func parseWBOption(tc *WBTestCase, rest string, line int) error {
	if handled, err := runner.ParseDUTOption(&tc.Admission, rest); handled {
		if err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		return nil
	}
	kv := parseWBKV(rest)
	kind := extractWBKind(rest)
	switch kind {
	case "timeout":
		// A malformed duration is a parse ERROR, not a fall back to the
		// default. The declaration exists to bound the run, so a value the
		// runner cannot read must not leave the file looking bounded.
		// A MISSING `value=` is an error for the same reason a malformed one
		// is. `option=timeout` alone, or a misspelled `vlaue=`, otherwise
		// parses clean and leaves the file looking bounded while the runner
		// applies the default. That is the shape this repo already paid for
		// once, where `expect=stdout:matches=` parsed silently and asserted
		// nothing.
		v, ok := kv["value"]
		if !ok {
			return fmt.Errorf("line %d: option=timeout needs value=<duration>, e.g. option=timeout:value=90s", line)
		}
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("line %d: timeout %q: %w", line, v, err)
		}
		if d <= 0 {
			return fmt.Errorf("line %d: timeout %q must be positive", line, v)
		}
		tc.Timeout = d
		return nil
	case "skip":
		// option=skip:reason=<text> marks the test as skipped by the
		// runner. Used for .wb tests that require an out-of-band
		// environment (e.g. an env var) the runner does not set.
		// Reason is surfaced in the runner output so the operator can
		// invoke the test manually when prerequisites are met.
		if v, ok := kv["reason"]; ok {
			tc.SkipReason = v
		} else {
			tc.SkipReason = "skipped"
		}
		return nil
	case "viewport":
		// option=viewport:width=390:height=844 resizes the browser before the
		// first navigation so mobile-layout assertions run at that size.
		if v, ok := kv["width"]; ok {
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("line %d: viewport width %q: %w", line, v, err)
			}
			tc.Viewport.Width = n
		}
		if v, ok := kv["height"]; ok {
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("line %d: viewport height %q: %w", line, v, err)
			}
			tc.Viewport.Height = n
		}
		return nil
	case "locale":
		// option=locale:lang=fr sets the browser Accept-Language so the UI
		// renders under the proving locale.
		if v, ok := kv["lang"]; ok {
			tc.Locale = v
		}
		return nil
	case "auth":
		// option=auth:user=noc:password=secret:role=read-only (repeatable)
		// declares a user to seed; its presence makes the harness start the
		// server with authentication enabled instead of --insecure-web.
		u := WBAuthUser{Name: kv["user"], Password: kv["password"], Role: kv["role"]}
		if u.Name == "" {
			return fmt.Errorf("line %d: auth option requires user=", line)
		}
		tc.Auth = append(tc.Auth, u)
		return nil
	case "server":
		// option=server:kind=lg starts the looking glass instead of the web UI.
		// An unknown kind is a PARSE error: the harness would otherwise start
		// the default server and the test would assert against the wrong one,
		// which is a pass that proves nothing.
		if !slices.Contains(wbServerKinds, kv["kind"]) {
			return fmt.Errorf("line %d: server kind %q is not one of %s", line, kv["kind"], strings.Join(wbServerKinds, ", "))
		}
		tc.Server = WBServer(kv["kind"])
		return nil
	case "env":
		// option=env:var=ze.web.ui:value=finder (repeatable) reaches the
		// server process, never this one.
		if kv["var"] == "" {
			return fmt.Errorf("line %d: env option requires var=", line)
		}
		tc.Env = append(tc.Env, WBEnvVar{Var: kv["var"], Value: kv["value"]})
		return nil
	case "plugin":
		// option=plugin:name=fakeenrich (repeatable) loads an internal plugin
		// in the daemon kind's config, so a test can drive a command only a
		// plugin serves.
		if kv["name"] == "" {
			return fmt.Errorf("line %d: plugin option requires name=", line)
		}
		tc.Plugins = append(tc.Plugins, kv["name"])
		return nil
	}
	return fmt.Errorf("line %d: unknown option %q", line, rest)
}

func parseWBAction(tc *WBTestCase, rest string, line int) error {
	kind := extractWBKind(rest)
	if kind == "" {
		return fmt.Errorf("line %d: action missing kind", line)
	}

	a := WBAction{Kind: kind, Values: parseWBKV(rest), Line: line}
	tc.Actions = append(tc.Actions, a)
	tc.Steps = append(tc.Steps, WBStep{Type: WBStepAction, ActionIndex: len(tc.Actions) - 1})
	return nil
}

func parseWBExpect(tc *WBTestCase, rest string, line int) error {
	kind := extractWBKind(rest)
	if kind == "" {
		return fmt.Errorf("line %d: expect missing kind", line)
	}

	e := WBExpectation{Kind: kind, Values: parseWBKV(rest), Line: line}
	tc.Expects = append(tc.Expects, e)
	tc.Steps = append(tc.Steps, WBStep{Type: WBStepExpect, ExpectIndex: len(tc.Expects) - 1})
	return nil
}

// extractWBKind returns the first segment before ':' (e.g., "click" from "click:text=BGP").
func extractWBKind(s string) string {
	kind, _, found := strings.Cut(s, ":")
	if !found {
		return s
	}
	return kind
}

// wbKeyBoundary matches the ':' that STARTS another key, spelled `:<key>=`.
// A key is lower-case with digits and hyphens, which is every key this format
// defines: text, value, id, path, ms, contains, not-contains, not-text, not-id.
var wbKeyBoundary = regexp.MustCompile(`:([a-z][a-z0-9-]*)=`)

// parseWBKV splits "kind:key1=val1:key2=val2" into a map (excluding the kind).
//
// A VALUE may itself contain ':'. A MAC address, an IPv6 literal, a clock time
// and a URL all do, so the separator cannot be every colon: it is a colon that
// starts another key. Splitting on every colon truncated
// `value=02:42:ac:11:00:02` to `02` and DROPPED the rest, because the trailing
// segments carry no '=' and the loop skipped them in silence. Nothing was red:
// the action set a shorter value and the assertion looked for a shorter string,
// so the test still ran and proved less than it says
// (plan/journal/gate-excludes-part-of-its-population.md).
//
// The ambiguity this cannot remove is a value that itself contains `:word=`.
// The format has no quoting, so such a value still splits, and a test that
// needs one needs the format to gain quoting first. Every value this repository
// writes today is unambiguous under the rule above.
func parseWBKV(s string) map[string]string {
	m := make(map[string]string)
	boundaries := wbKeyBoundary.FindAllStringSubmatchIndex(s, -1)
	for i, boundary := range boundaries {
		end := len(s)
		if i+1 < len(boundaries) {
			end = boundaries[i+1][0]
		}
		m[s[boundary[2]:boundary[3]]] = s[boundary[1]:end]
	}
	return m
}
