// VALIDATES: the old-4.2 and old-5.0 populations: their own etc directory and
// the `option=allowed:` verdict.
// PREVENTS: a ported case reading the api population's config of the same
// name, and an allowance that outlives the difference it names.

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/test/runner"
)

// A later wire disagreement must remain a failure even if the server also
// printed the diagnostic from an expected migration refusal.
func TestExaBGPAllowedDiagnosticCannotExcuseLaterWireFailure(t *testing.T) {
	rec := runner.NewTests().Add("late-frame")
	rec.SetState(runner.StateFail)
	rec.Error = errors.New("connection 1: sequence 1: expected diagnostic followed by an unexpected fifth frame")
	entry := &exabgpTestEntry{
		record: rec, ciFile: "late-frame.ci",
		allowed: "historical migration difference", allowedError: "expected diagnostic",
	}
	if judgeExaBGPAllowed(entry, false, exabgpDUTZe) || rec.State != runner.StateFail {
		t.Fatalf("late wire failure became %v: %s", rec.State, rec.SkipReason)
	}
	if rec.Error == nil || !strings.Contains(rec.Error.Error(), "unexpected fifth frame") {
		t.Errorf("lost the late wire failure: %v", rec.Error)
	}
}

// TestExaBGPConfigDirPrefersThePopulationsOwn proves a population with an etc
// of its own names configs there, and one without uses the shared etc.
// Method: a temporary tree with one population of each kind, and a third whose
// etc is a file, which must be refused rather than read as absent.
func TestExaBGPConfigDirPrefersThePopulationsOwn(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "old-5.0", "etc"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "broken"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "broken", "etc"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	own, err := exabgpConfigDir(root, "old-5.0")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "old-5.0", "etc"); own != want {
		t.Errorf("old-5.0 config dir = %q, want %q", own, want)
	}
	shared, err := exabgpConfigDir(root, "api")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "etc"); shared != want {
		t.Errorf("api config dir = %q, want %q", shared, want)
	}
	if _, err := exabgpConfigDir(root, "broken"); err == nil {
		t.Error("an etc that is a file was accepted")
	}
}

// TestParseExaBGPCIAllowed proves `option=allowed:<reason>` and
// `option=allowed-error:<text>` are read as the case's allowance, configs
// resolve under the directory handed in, and an allowance with no reason, or
// either half of the pair without the other, is refused.
func TestParseExaBGPCIAllowed(t *testing.T) {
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

	good := write("good.ci", "option=file:a.conf\noption=allowed:RFC 4271 6.1 asks for the type\n"+
		"option=allowed-error:unexpected EOF\n1:raw:FF\n")
	entry, err := parseExaBGPCI(configDir, tests.Add("good"), good)
	if err != nil {
		t.Fatal(err)
	}
	if entry.allowed != "RFC 4271 6.1 asks for the type" {
		t.Errorf("allowed = %q", entry.allowed)
	}
	if entry.allowedError != "unexpected EOF" {
		t.Errorf("allowedError = %q", entry.allowedError)
	}
	if len(entry.configs) != 1 || entry.configs[0] != filepath.Join(configDir, "a.conf") {
		t.Errorf("configs = %v, want [%s/a.conf]", entry.configs, configDir)
	}

	empty := write("empty.ci", "option=file:a.conf\noption=allowed:\n")
	if _, err := parseExaBGPCI(configDir, tests.Add("empty"), empty); err == nil {
		t.Error("an allowance with no reason was accepted")
	} else if !strings.Contains(err.Error(), "names no reason") {
		t.Errorf("error = %v, want it to say the allowance names no reason", err)
	}

	for _, half := range []struct{ name, body, missing string }{
		{"reason-only", "option=file:a.conf\noption=allowed:a reason\n", exabgpAllowedErrorOption},
		{"text-only", "option=file:a.conf\noption=allowed-error:some text\n", exabgpAllowedOption},
	} {
		path := write(half.name+".ci", half.body)
		_, err := parseExaBGPCI(configDir, tests.Add(half.name), path)
		if err == nil {
			t.Errorf("%s: half an allowance was accepted", half.name)
			continue
		}
		if !strings.Contains(err.Error(), "but no "+half.missing) {
			t.Errorf("%s: error = %v, want it to name the missing %s", half.name, err, half.missing)
		}
	}
}

// VALIDATES: suite discovery binds every wire allowance to its release script.
// PREVENTS: listing or selecting cases from accepting an ambiguous allowance
// or discovering a malformed declaration only after launching a daemon.
func TestExaBGPDiscoveryRequiresBoundWireAllowances(t *testing.T) {
	const reason = "option=allowed:the prefix differs\n"
	const wire = "option=allowed-wire:1 1 announce:192.0.2.0/24 => announce:198.51.100.0/24\n"
	const route = "1:announce:192.0.2.0/24\n"
	for _, tc := range []struct {
		name    string
		options string
		wantErr string
	}{
		{"exact", reason + wire, ""},
		{"window outside historical population", reason + wire + "option=allowed-wire-window:ordered-prefix interleave 1,3\n", "historical release"},
		{"reason missing", wire, "but no option=allowed:"},
		{"mixed", reason + wire + "option=allowed-error:unexpected route\n", "mixes"},
		{"unbound", reason + strings.Replace(wire, "1 1 ", "1 2 ", 1), "occurrence"},
		{"reason repeated", reason + reason + wire, "repeats"},
		{"diagnostic repeated", reason + "option=allowed-error:first\noption=allowed-error:second\n", "repeats"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "case.ci")
			body := "option=file:old.conf\n" + tc.options + route
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			entry, err := parseExaBGPCI(dir, runner.NewTests().Add("case"), path)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				if !entry.wireAllowance {
					t.Error("the validated wire allowance was lost")
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), path) {
				t.Errorf("discovery error = %v, want the fixture path and %q", err, tc.wantErr)
			}
		})
	}
}

// TestJudgeExaBGPAllowed holds a wire allowance to successful completion and a
// migration allowance to its own refusal. Release proof keeps its own verdict.
func TestJudgeExaBGPAllowed(t *testing.T) {
	const reason = "a reason"
	const expected = "unexpected EOF in neighbor block"
	matching := &exabgpMigrationRefusal{
		failure:    errors.New("migrate conf-split.conf: exit status 1: line 22: " + expected),
		diagnostic: "line 22: " + expected,
	}
	cases := []struct {
		name      string
		allowed   string
		passed    bool
		failure   error
		wire      bool
		state     runner.State
		dut       exabgpDUT
		wantOK    bool
		wantState runner.State
	}{
		{"plain green", "", true, nil, false, runner.StateSuccess, exabgpDUTZe, true, runner.StateSuccess},
		{"plain red", "", false, matching, false, runner.StateFail, exabgpDUTZe, false, runner.StateFail},
		{"allowed red with text", reason, false, matching, false, runner.StateFail, exabgpDUTZe, true, runner.StateSkip},
		{"unrelated failure carries text", reason, false, errors.New("ze start: " + expected), false, runner.StateFail, exabgpDUTZe, false, runner.StateFail},
		{"wire fully checked", reason, true, nil, true, runner.StateSuccess, exabgpDUTZe, true, runner.StateSkip},
		{"wire mismatch", reason, false, errors.New("frame 5"), true, runner.StateFail, exabgpDUTZe, false, runner.StateFail},
		{"wire release proof", reason, true, nil, true, runner.StateSuccess, exabgpDUTExaBGP, true, runner.StateSuccess},
		{"allowed green", reason, true, nil, false, runner.StateSuccess, exabgpDUTZe, false, runner.StateFail},
		{"allowed timeout", reason, false, context.DeadlineExceeded, false, runner.StateTimeout, exabgpDUTZe, false, runner.StateTimeout},
		{"allowed crash", reason, false, errors.New("ze exited before the mock BGP server finished its script: signal: segmentation fault"),
			false, runner.StateFail, exabgpDUTZe, false, runner.StateFail},
		{"allowed green under exabgp", reason, true, nil, false, runner.StateSuccess, exabgpDUTExaBGP, true, runner.StateSuccess},
		{"allowed red under exabgp", reason, false, matching, false, runner.StateFail, exabgpDUTExaBGP, false, runner.StateFail},
	}
	tests := runner.NewTests()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := tests.Add(tc.name)
			rec.SetState(tc.state)
			rec.Error = tc.failure
			entry := &exabgpTestEntry{record: rec, ciFile: tc.name + ".ci", allowed: tc.allowed, wireAllowance: tc.wire}
			if tc.allowed != "" && !tc.wire {
				entry.allowedError = expected
			}
			if got := judgeExaBGPAllowed(entry, tc.passed, tc.dut); got != tc.wantOK {
				t.Errorf("judgeExaBGPAllowed = %v, want %v", got, tc.wantOK)
			}
			if rec.State != tc.wantState {
				t.Errorf("state = %v, want %v", rec.State, tc.wantState)
			}
			if tc.wantState == runner.StateSkip && rec.SkipReason != "allowed: "+reason {
				t.Errorf("skip reason = %q", rec.SkipReason)
			}
			if tc.allowed != "" && !tc.passed && !tc.wantOK && tc.dut == exabgpDUTZe && !tc.wire {
				if rec.Error == nil || !strings.Contains(rec.Error.Error(), "not with the allowed text") ||
					!strings.Contains(rec.Error.Error(), tc.failure.Error()) {
					t.Errorf("error = %v, want it to say the allowed text is missing and keep the cause", rec.Error)
				}
			}
		})
	}
}

// VALIDATES: only the normal migration-refusal exit can provide the diagnostic.
// PREVENTS: the same stderr printed by a panicking or killed subprocess giving
// a broken migration an allowed SKIP.
func TestExaBGPMigrationAllowanceRequiresRefusalExit(t *testing.T) {
	const diagnostic = "line 22: unexpected EOF in neighbor block"
	for _, tc := range []struct {
		name   string
		ending string
		allow  bool
	}{
		{"refused", "exit 1", true},
		{"panicked", "exit 2", false},
		{"killed", "kill -KILL $$", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := filepath.Join(t.TempDir(), "ze")
			script := "#!/bin/sh\necho '" + diagnostic + "' >&2\n" + tc.ending + "\n"
			if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			_, err := migrateExaBGPConfig(t.Context(), program, "source.conf", nil)
			if err == nil {
				t.Fatal("failed migration returned success")
			}
			entry := &exabgpTestEntry{
				ciFile: "migration.ci", record: runner.NewTests().Add(tc.name),
				allowed: "invalid historical syntax", allowedError: diagnostic,
			}
			entry.record.Error = err
			entry.record.SetState(runner.StateFail)
			if ok := judgeExaBGPAllowed(entry, false, exabgpDUTZe); ok != tc.allow {
				t.Errorf("allowed = %v, want %v for %s: %v", ok, tc.allow, tc.ending, err)
			}
		})
	}
}

// VALIDATES: a zero-exit mock completed a comparison only when its last
// stdout line is exactly the completion word.
// PREVENTS: logging the word in another sentence or before an error granting
// completion to an unfinished script.
func TestExaBGPServerCompleted(t *testing.T) {
	for _, tc := range []struct {
		output string
		err    error
		want   bool
	}{
		{"PORT 179\nsuccessful\n", nil, true},
		{"successful", nil, true},
		{"unsuccessful\n", nil, false},
		{"successful\nlater frame disagrees\n", nil, false},
		{"successful\n\n", nil, false},
		{"successful\n", errors.New("exit status 1"), false},
	} {
		err := exaBGPServerCompletionError(tc.err, tc.output)
		if (err == nil) != tc.want {
			t.Errorf("completion error for %q = %v, want success %v", tc.output, err, tc.want)
		}
		if tc.err != nil && !errors.Is(err, tc.err) {
			t.Errorf("completion error %v lost the server exit cause %v", err, tc.err)
		}
	}
}

// TestDiscoverExaBGPOldPopulations proves the two ported populations load
// from the real tree: every case parses, and every config it names exists
// under the population's own etc, not the shared one.
func TestDiscoverExaBGPOldPopulations(t *testing.T) {
	baseDir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, suiteName := range []string{exabgpSuiteOld42, exabgpSuiteOld50} {
		suite, err := discoverExaBGPSuite(baseDir, suiteName, false)
		if err != nil {
			t.Fatalf("%s: %v", suiteName, err)
		}
		if suite.tests.Count() == 0 {
			t.Fatalf("%s: no cases", suiteName)
		}
		ownEtc := filepath.Join(baseDir, "test", predecessorTestDir, suiteName, exabgpConfigDirName)
		for nick, entry := range suite.byNick {
			for _, config := range entry.configs {
				if filepath.Dir(config) != ownEtc {
					t.Errorf("%s %s: config %s is not under %s", suiteName, nick, config, ownEtc)
				}
				if _, err := os.Stat(config); err != nil {
					t.Errorf("%s %s: %v", suiteName, nick, err)
				}
			}
		}
	}
}
