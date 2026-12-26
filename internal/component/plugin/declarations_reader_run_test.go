// Design: docs/architecture/api/commands.md -- where a command is served
// Overview: declarations.go -- the command these tests exercise
// Related: declarations_offline_test.go -- the rows no external program answers
//
// Goal: prove that `show plugin declarations config <path>` with no daemon
// reports what the config reader's own run of each external program answered,
// and starts no program a second time. The contract is the 2026-12-01 decision
// in docs/architecture/plugin/plugin-system.md: with no daemon, a command that
// parses a config starts each declared external program in query mode.
//
// Method: install a reader that queries each program, as the config
// component's reader does, and give it run strings that count their starts. The
// count is the proof that one command makes one start. A reader that ran
// nothing, as in a running daemon, is the control: the row builder then starts
// the program itself.

package plugin

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// countingRunString answers a run string whose program appends one line to
// starts each time it is started, in any mode, and then answers a declaration
// query with one command, as a conforming plugin does. The declaration line is
// the one the protocol's own writer produces, kept in a file the program
// prints.
func countingRunString(t *testing.T, starts string) string {
	t.Helper()

	declaration := queryCommandDeclaration("show counting answer")
	var line bytes.Buffer
	if err := rpc.WriteDeclaration(&line, &declaration); err != nil {
		t.Fatalf("cannot build the declaration the counting plugin writes: %v", err)
	}
	answer := filepath.Join(t.TempDir(), "declaration")
	if err := os.WriteFile(answer, line.Bytes(), 0o600); err != nil {
		t.Fatalf("cannot write the declaration the counting plugin prints: %v", err)
	}
	return "echo start >> " + starts + "; cat " + answer
}

// startCount answers how many times the program of a countingRunString was
// started.
func startCount(t *testing.T, starts string) int {
	t.Helper()

	held, err := os.ReadFile(starts) //nolint:gosec // a path this test built under t.TempDir
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatalf("cannot read the start count %s: %v", starts, err)
	}
	return strings.Count(string(held), "start\n")
}

// queryingReader answers plugins as the config reader of a command with no
// daemon does: each external program is run in query mode by the read, under
// budget, and its run is answered beside the plugin.
func queryingReader(budget time.Duration, plugins ...PluginConfig) ConfiguredPluginReader {
	return func(ctx context.Context, _ string) (ConfiguredPlugins, error) {
		queries := make(map[string]DeclarationQuery, len(plugins))
		for i := range plugins {
			configured := &plugins[i]
			if !configured.RunsExternalProgram() {
				continue
			}
			queries[configured.Name] = QueryDeclaration(ctx, *configured, budget)
		}
		return ConfiguredPlugins{Plugins: plugins, Queries: queries}, nil
	}
}

// rowsReadBy answers the rows of a config read by reader, by plugin name.
func rowsReadBy(t *testing.T, reader ConfiguredPluginReader) map[string]declarationRow {
	t.Helper()

	withPluginReader(t, reader)
	rows, err := declarationRows(context.Background(), "ze.conf")
	if err != nil {
		t.Fatalf("declarationRows failed: %v", err)
	}
	return rowsByName(rows)
}

// TestDeclarationRowsReadTheRunTheConfigReaderMade proves one command makes one
// start of an external program, and the row carries what that start declared.
//
// VALIDATES: the row is external and declared with the program's command, and
// the program was started once, by the reader.
// PREVENTS: a row that says a declaration is unavailable after ze read it; a
// second start of an operator's program by the same command.
func TestDeclarationRowsReadTheRunTheConfigReaderMade(t *testing.T) {
	withQueryBudget(t, "5s")

	starts := filepath.Join(t.TempDir(), "starts")
	acme := PluginConfig{Name: "acme-offline", Run: countingRunString(t, starts)}

	row, held := rowsReadBy(t, queryingReader(5*time.Second, acme))[acme.Name]
	if !held {
		t.Fatal("the external plugin the config declares has no row, and a configured plugin is never omitted")
	}
	if row.Kind != kindExternal || row.State != stateDeclared {
		t.Fatalf("the row reads kind %q state %q with reason %q, want %q %q", row.Kind, row.State, row.Reason, kindExternal, stateDeclared)
	}
	if len(row.Commands) != 1 || row.Commands[0].Name != "show counting answer" {
		t.Fatalf("the row carries commands %v, want the one the program declared", row.Commands)
	}
	if row.Reason != "" {
		t.Fatalf("a declared row carries the reason %q", row.Reason)
	}
	if count := startCount(t, starts); count != 1 {
		t.Fatalf("one command started the program %d times, want 1", count)
	}

	// Control: a reader that ran nothing leaves the start to the row builder,
	// so the count shows a second start when there is one.
	row = rowsReadBy(t, func(context.Context, string) (ConfiguredPlugins, error) {
		return ConfiguredPlugins{Plugins: []PluginConfig{acme}}, nil
	})[acme.Name]
	if row.State != stateDeclared {
		t.Fatalf("the row of a program the reader did not run reads %q with reason %q, want %q", row.State, row.Reason, stateDeclared)
	}
	if count := startCount(t, starts); count != 2 {
		t.Fatalf("the program was started %d times after a second command, want 2", count)
	}
}

// TestDeclarationRowsSayWhyAProgramGaveNoDeclaration proves a failure of the
// reader's run reaches the row with its cause and the command that checks the
// program.
//
// VALIDATES: a missing program is unstartable, a program that writes nothing
// and one that fails are no-answer, one that hangs is timeout; each reason
// says what happened and ends with the check command, which enters the
// directory the run string is read from.
// PREVENTS: a missing, silent or stuck program reported with one state for all
// three, or skipped with no cause.
func TestDeclarationRowsSayWhyAProgramGaveNoDeclaration(t *testing.T) {
	withQueryBudget(t, "1s")

	directory := t.TempDir()
	cases := []struct {
		name, run, state, reason string
	}{
		{"acme-missing", "./no-such-plugin", stateUnstartable, "exited 127: no such command"},
		{"acme-silent", "exit 0", stateNoAnswer, "wrote no declaration and exited 0"},
		{"acme-failing", "exit 7", stateNoAnswer, "wrote no declaration: exit status 7"},
		{"acme-stuck", "sleep 30", stateTimeout, "wrote no declaration within 1s"},
	}
	plugins := make([]PluginConfig, 0, len(cases))
	for _, tc := range cases {
		plugins = append(plugins, PluginConfig{Name: tc.name, Run: tc.run, WorkDir: directory})
	}

	rows := rowsReadBy(t, queryingReader(time.Second, plugins...))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row, held := rows[tc.name]
			if !held {
				t.Fatal("the plugin is configured and has no row")
			}
			if row.State != tc.state {
				t.Fatalf("the row reads state %q with reason %q, want %q", row.State, row.Reason, tc.state)
			}
			if !strings.Contains(row.Reason, tc.reason) {
				t.Fatalf("the reason does not hold %q:\n%s", tc.reason, row.Reason)
			}
			check := "(cd '" + directory + "' && ze show plugin conformance run '" + tc.run + "')"
			if !strings.HasSuffix(row.Reason, check) {
				t.Fatalf("the reason does not end with the command %q:\n%s", check, row.Reason)
			}
		})
	}
}

// TestDeclarationRowsHandTheReaderTheirContext proves the caller's end reaches
// the program the config reader runs.
//
// VALIDATES: the run the reader makes ends as canceled, not on its own budget,
// and the command answers the caller's error.
// PREVENTS: an interrupted command that leaves the operator's program running
// until the budget ends.
func TestDeclarationRowsHandTheReaderTheirContext(t *testing.T) {
	withQueryBudget(t, "20s")

	caller, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	var made DeclarationQuery
	acme := PluginConfig{Name: "acme-stuck", Run: "exec sleep 30"}
	withPluginReader(t, func(ctx context.Context, _ string) (ConfiguredPlugins, error) {
		made = QueryDeclaration(ctx, acme, 20*time.Second)
		return ConfiguredPlugins{Plugins: []PluginConfig{acme}, Queries: map[string]DeclarationQuery{acme.Name: made}}, nil
	})

	rows, err := declarationRows(caller, "ze.conf")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("declarationRows answered %d rows and error %v, want the caller's deadline", len(rows), err)
	}
	if made.Exit != QueryExitCanceled {
		t.Fatalf("the reader's run ended as %d with cause %q, want QueryExitCanceled", made.Exit, made.Cause)
	}
}

// TestConformanceFixIsSafeToPaste gives the command a row or a refusal prints
// to a real shell, as an operator who pastes it does. Method: the shell defines
// ze as a function that prints its working directory and the run string it was
// given, so what reaches the command is read back.
//
// VALIDATES: the run string reaches the command byte for byte, from the
// directory named, and the shell runs nothing the run string holds.
// PREVENTS: a run string holding `$(...)`, a backtick, a variable or a quote
// expanded, or cut short, in the operator's own shell.
func TestConformanceFixIsSafeToPaste(t *testing.T) {
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("cannot resolve the directory the test names: %v", err)
	}
	quoted := filepath.Join(directory, "it's $HOME")
	if err := os.Mkdir(quoted, 0o700); err != nil {
		t.Fatalf("cannot make the directory the test names: %v", err)
	}
	marker := filepath.Join(directory, "expanded")

	for name, run := range map[string]string{
		"plain":           "./acme --flag",
		"command":         "./acme $(touch " + marker + ")",
		"backtick":        "./acme `touch " + marker + "`",
		"variable":        "./acme $HOME ${PATH}",
		"double quote":    `./acme --name "a b"`,
		"single quote":    `./acme --name 'a b' it's`,
		"backslash":       `./acme \$HOME \\`,
		"shell separator": "./acme; touch " + marker,
	} {
		t.Run(name, func(t *testing.T) {
			pasted := `ze() { printf '%s\n%s' "$PWD" "$5"; }; ` + ConformanceFix(run, quoted)
			// #nosec G204 -- the command is built from this test's own strings.
			answer, err := exec.CommandContext(t.Context(), Shell, "-c", pasted).Output()
			if err != nil {
				t.Fatalf("the shell refused the printed command %q: %v", pasted, err)
			}
			if want := quoted + "\n" + run; string(answer) != want {
				t.Fatalf("the command received %q, want %q", answer, want)
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the operator's shell ran what the run string holds: %v", err)
			}
		})
	}
}

// TestConformanceFixInTheWorkingDirectoryIsThePlainCommand holds the two
// directories that need no `cd`: none known, and the one the command runs in.
//
// VALIDATES: both answer the plain command.
// PREVENTS: a longer command for a config in the operator's own directory.
func TestConformanceFixInTheWorkingDirectoryIsThePlainCommand(t *testing.T) {
	for _, directory := range []string{"", "."} {
		if got, want := ConformanceFix("./acme", directory), "ze show plugin conformance run './acme'"; got != want {
			t.Fatalf("with directory %q the fix is %q, want %q", directory, got, want)
		}
	}
}
