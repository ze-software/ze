// Design: docs/architecture/diagnostics/crash-capture.md -- the command line in a report
// Related: crashlog.go -- appendCommand under test
// Related: crashout.go -- the header of the pending file, its second caller

//go:build unix

package crashlog

import (
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
)

// commandLeakWord is the secret in every command line below that holds one.
const commandLeakWord = "hunter2"

// commandLine answers the text after "Command: " in a report or a header.
func commandLine(t *testing.T, text string) string {
	t.Helper()
	for line := range strings.SplitSeq(text, "\n") {
		if command, found := strings.CutPrefix(line, "Command: "); found {
			return command
		}
	}
	t.Fatalf("no command line in:\n%s", text)
	return ""
}

// armedHeader arms a crash output file in a directory of its own and answers
// what the file on disk holds.
func armedHeader(t *testing.T) string {
	t.Helper()
	if err := armCrashOutput(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		crashOut.Close() //nolint:errcheck // test cleanup
		crashOut = nil
	})
	header, err := os.ReadFile(crashOut.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(header)
}

// TestReportedCommandHidesValues gives the process a command line that holds a
// secret, and reads the crash report and the pending file written at start.
//
// VALIDATES: both hold the program, the command word and the option names, and
// "<hidden>" for every other word: the value of an option after "=" or as a word
// of its own, before and after the command word, and each argument of a command.
// When an option before the first word can own it, that word and all after it
// are hidden. os.Args is unchanged.
// PREVENTS: a secret given on the command line written to disk at every start,
// then shown by show crashes and put in a support bundle.
//
// MUTATION: append arg in place of name in appendCommand, and the "=" cases show
// the secret. Keep commandAhead true after an option with no value, and the
// separate value before the command word shows it. Append arg in place of
// hiddenWord, and the cases after the command word do.
func TestReportedCommandHidesValues(t *testing.T) {
	const (
		option = "--mcp-secret"
		start  = "start"
	)
	cases := []struct {
		name  string
		words []string
		want  string
	}{
		{"no value", []string{start}, "ze start"},
		{"equals, before the command", []string{option + "=" + commandLeakWord, start}, "ze --mcp-secret start"},
		{"equals, after the command", []string{start, option + "=" + commandLeakWord}, "ze start --mcp-secret"},
		{"separate, before the command", []string{option, commandLeakWord, start}, "ze --mcp-secret <hidden> <hidden>"},
		{"separate, after the command", []string{start, option, commandLeakWord}, "ze start --mcp-secret <hidden>"},
		{"misspelled option", []string{"--mcp-secrt", commandLeakWord, start}, "ze --mcp-secrt <hidden> <hidden>"},
		{"empty after equals", []string{option + "=", commandLeakWord, start}, "ze --mcp-secret <hidden> <hidden>"},
		{"value with a leading dash", []string{start, option, "-" + commandLeakWord}, "ze start --mcp-secret <hidden>"},
		{"dashes forgotten", []string{"mcp-secret=" + commandLeakWord, start}, "ze <hidden> <hidden>"},
		{"option without a value, then a command", []string{"--debug", "passwd", commandLeakWord}, "ze --debug <hidden> <hidden>"},
		{"argument of a command", []string{"config", "set", "user", "bob", "password", commandLeakWord}, "ze config <hidden> <hidden> <hidden> <hidden> <hidden>"},
		{"command line as one word", []string{"config set user bob password " + commandLeakWord}, "ze <hidden>"},
		{"short option", []string{"cli", "-c", "config set user bob password " + commandLeakWord}, "ze cli -c <hidden>"},
		{"after the end of options", []string{"--", start, "--" + commandLeakWord}, "ze -- start <hidden>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			savedArgs := os.Args
			t.Cleanup(func() { os.Args = savedArgs })
			os.Args = append([]string{"ze"}, tc.words...)
			given := slices.Clone(os.Args)

			for source, text := range map[string]string{
				"report":       buildCrashReport("boom", nil),
				"pending file": armedHeader(t),
			} {
				if got := commandLine(t, text); got != tc.want {
					t.Errorf("%s: command = %q, want %q", source, got, tc.want)
				}
				if strings.Contains(text, commandLeakWord) {
					t.Errorf("%s holds the secret:\n%s", source, text)
				}
			}
			if !slices.Equal(os.Args, given) {
				t.Errorf("os.Args = %q, want it unchanged: %q", os.Args, given)
			}
		})
	}
}
