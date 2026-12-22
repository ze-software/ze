// Design: docs/architecture/api/commands.md -- where a command is served
// Overview: declarations.go -- the command these tests exercise
// Related: declarations_reader_run_test.go -- the rows an external program's run answers, and the reader used here
//
// Goal: prove which rows of `show plugin declarations config <path>` with no
// daemon come from the binary, and which do not. Method: install the reader of
// a command with no daemon (queryingReader), and read the rows of a compiled-in
// plugin, of an external block under a compiled-in name, and of the blocks that
// name no program.

package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDeclarationRowsWithNoDaemonKeepTheCompiledInDeclarations proves what the
// binary carries is still answered with no daemon, from the registration.
//
// VALIDATES: with an external block in the file and no daemon, a compiled-in
// plugin keeps its row as internal, declared, with its registration's
// commands.
// PREVENTS: the offline answer withholding a declaration the binary holds.
func TestDeclarationRowsWithNoDaemonKeepTheCompiledInDeclarations(t *testing.T) {
	declaring := declaringRegistration(t)
	withQueryBudget(t, "1s")

	rows := rowsReadBy(t, queryingReader(time.Second, PluginConfig{Name: "acme-offline", Run: "/no/such/plugin/binary"}))
	row, held := rows[declaring.Name]
	if !held {
		t.Fatalf("plugin %q is compiled in and has no row with no daemon", declaring.Name)
	}
	if row.Kind != kindInternal || row.State != stateDeclared {
		t.Fatalf("plugin %q reads kind %q state %q with no daemon, want %q %q from the registration",
			declaring.Name, row.Kind, row.State, kindInternal, stateDeclared)
	}
	if len(row.Commands) != len(declaring.Commands) {
		t.Fatalf("plugin %q answers %d commands with no daemon, and its registration declares %d",
			declaring.Name, len(row.Commands), len(declaring.Commands))
	}
}

// TestDeclarationRowsWithNoDaemonNeverAnswerAnExternalBlockFromTheBinary holds
// what an external block means with no daemon: it names another program, so
// Ze's own declaration under the same name is not its answer.
//
// VALIDATES: an external block that takes a compiled-in plugin's name reads
// kind external with the command its own program declared, and none of the
// registration's, from one start of that program.
// PREVENTS: the offline answer filling an external row from the compiled-in
// registration, which names commands the vendor's program does not serve.
func TestDeclarationRowsWithNoDaemonNeverAnswerAnExternalBlockFromTheBinary(t *testing.T) {
	declaring := declaringRegistration(t)
	withQueryBudget(t, "5s")

	starts := filepath.Join(t.TempDir(), "starts-under-a-compiled-in-name")
	vendor := PluginConfig{Name: declaring.Name, Run: countingRunString(t, starts)}
	row := rowsReadBy(t, queryingReader(5*time.Second, vendor))[declaring.Name]
	if row.Kind != kindExternal || row.State != stateDeclared {
		t.Fatalf("the external block named %q reads kind %q state %q with reason %q, want %q %q",
			declaring.Name, row.Kind, row.State, row.Reason, kindExternal, stateDeclared)
	}
	if len(row.Commands) != 1 || row.Commands[0].Name != "show counting answer" {
		t.Fatalf("the external block named %q carries commands %v, want the one its own program declared", declaring.Name, row.Commands)
	}
	if count := startCount(t, starts); count != 1 {
		t.Fatalf("one command started the vendor's program %d times, want 1", count)
	}
}

// TestDeclarationRowsWithNoDaemonKeepABlockWithNoProgram holds the rows that
// need no process: a block with nothing to start is answered the same with no
// daemon as inside one, because nothing about it waits on a program.
//
// VALIDATES: an internal block for a plugin this binary does not carry, and an
// external block with no run command, read unstartable with their own reason.
// PREVENTS: the run string of an internal block started to fill its row.
func TestDeclarationRowsWithNoDaemonKeepABlockWithNoProgram(t *testing.T) {
	withQueryBudget(t, "1s")

	marker := filepath.Join(t.TempDir(), "started-from-an-internal-block")
	byName := rowsReadBy(t, queryingReader(time.Second,
		PluginConfig{Name: "internal-with-no-code-here", Run: "touch " + marker, Internal: true},
		PluginConfig{Name: "external-with-no-run"},
	))
	want := map[string]string{
		"internal-with-no-code-here": "this binary does not carry it",
		"external-with-no-run":       "names no run command",
	}
	for name, reason := range want {
		row, held := byName[name]
		if !held {
			t.Fatalf("plugin %q is configured and has no row", name)
		}
		if row.State != stateUnstartable {
			t.Fatalf("plugin %q reads state %q with reason %q, want %q", name, row.State, row.Reason, stateUnstartable)
		}
		if !strings.Contains(row.Reason, reason) {
			t.Fatalf("plugin %q gives reason %q, want one that holds %q", name, row.Reason, reason)
		}
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the run string an internal block carries was started, or its marker cannot be looked for: %v", err)
	}
}
