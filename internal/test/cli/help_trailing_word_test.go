// Design: docs/architecture/testing/ci-format.md -- a runner answers a trailing help word with its usage

package cli

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/test/commandflag"
)

// TestBgpTrailingHelpWordPrintsUsage parses `le test bgp` lines whose first
// or last word asks for help.
// VALIDATES: each such line answers the usage and no suite to run, a help
// word after the suite type and after its options included; a line with no
// help word still parses into a run (the control).
// PREVENTS: `./le test bgp plugin help` read as a run of the plugin suite
// with `help` as its test selector, while the pretool hook reads the line as
// a help question that starts no work (leroot.PassThroughAsksForHelp).
func TestBgpTrailingHelpWordPrintsUsage(t *testing.T) {
	for _, words := range [][]string{
		{"help"},
		{"plugin", "help"},
		{"plugin", "-a", "help"},
		{"encode", "12", "--help"},
		{"decode", "-h"},
	} {
		parsed, err := zeTestParseRunCLI(words)
		// The type's page is printed by its flag parser, which reports the
		// page it printed as an error that exits 0.
		if err != nil {
			reported, ok := errors.AsType[*commandflag.ReportedError](err)
			if !ok || reported.ExitCode() != 0 {
				t.Errorf("le test bgp %v: %v, want the usage", words, err)
				continue
			}
		}
		if parsed != nil {
			t.Errorf("le test bgp %v parsed into a %s run with selectors %q, want the usage and no run", words, parsed.command, parsed.testArgs)
		}
	}

	parsed, err := zeTestParseRunCLI([]string{"plugin", "12"})
	if err != nil {
		t.Fatalf("le test bgp plugin 12: %v", err)
	}
	if parsed == nil {
		t.Fatal("le test bgp plugin 12 answered the usage, want a run of test 12")
	}
	if len(parsed.testArgs) != 1 || parsed.testArgs[0] != "12" {
		t.Errorf("le test bgp plugin 12 selected %q, want [12]", parsed.testArgs)
	}
}

// TestSuiteTrailingHelpWordRunsNothing hands a functional suite runner lines
// whose last word asks for help, over a suite directory that does not exist.
// VALIDATES: the runner answers the usage and returns no error, so it never
// reached discovery; with no help word the same suite directory is an error,
// which shows the line would have run (the control).
// PREVENTS: `./le test ospf -a help` running the whole suite.
func TestSuiteTrailingHelpWordRunsNothing(t *testing.T) {
	suite := CIRunnerConfig{
		Name:        "zzhelp",
		TestSubdir:  filepath.Join("zz-no-such-suite", t.Name()),
		Description: "probe",
		Detail:      "a suite whose directory does not exist",
	}
	for _, words := range [][]string{{"help"}, {"-a", "help"}, {"3", "--help"}, {"-l", "-h"}} {
		if err := runCISubcommandInner(suite, words); err != nil {
			t.Errorf("le test zzhelp %v: %v, want the usage and no run", words, err)
		}
	}
	if err := runCISubcommandInner(suite, []string{"-a"}); err == nil {
		t.Error("le test zzhelp -a over a missing suite directory answered no error, so the control proves nothing")
	}
}
