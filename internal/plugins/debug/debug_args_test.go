// Design: docs/architecture/diagnostics/debug-filtering.md -- set and delete debug module read the leaves ze-debug-cmd declares
// Related: debug.go -- moduleArgsOf, which reads them

package debug

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/core/slogutil"
	_ "github.com/ze-software/ze/internal/plugins/debug/yang" // Registers ze-debug-cmd.
)

// The two commands whose leaves moduleArgsOf reads.
const (
	cmdSetDebugModule    = "set debug module"
	cmdDeleteDebugModule = "delete debug module"
)

// moduleArgs binds words to the leaves of the command at path, as every route
// does before it calls the handler. The test fails when the model refuses them.
func moduleArgs(t *testing.T, path string, words ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs(path, words, nil)
	if err != nil {
		t.Fatalf("the model refused %s %q: %v", path, words, err)
	}
	return validated
}

// TestDebugModuleReadsTheDeclaredLeaves proves each spelling the grammar
// allows reaches the profile through the leaves: the module name bare or
// after its keyword, and the scope group before or after the name.
//
// VALIDATES: module-name, level and flag are read from the leaves the model
// bound, and the scope group's kind and value from the group's own words.
// PREVENTS: the handler reading the first word as the module whatever the
// model bound, so `set debug module scope peer x bgp` named a module "scope".
func TestDebugModuleReadsTheDeclaredLeaves(t *testing.T) {
	slogutil.ResetLevelRegistry()
	_ = slogutil.Logger("test.debug.leaves")
	cleanup := setupTestDebugStore(t)
	defer cleanup()

	for _, words := range [][]string{
		{"module-name", "test.debug.leaves", "level", "info"},
		{"scope", "peer", "192.0.2.1", "test.debug.leaves"},
		{"test.debug.leaves", "scope", "peer", "192.0.2.2"},
		{"flag", "update", "test.debug.leaves"},
	} {
		if answer := runSetModule(moduleArgs(t, cmdSetDebugModule, words...)); answer.Code != 0 {
			t.Fatalf("set debug module %q answered %d: %s", words, answer.Code, answer.Diagnostic)
		}
	}
	if level := slogutil.ListLevels()["test.debug.leaves"]; level != "info" {
		t.Errorf("level = %q, want info from the level leaf", level)
	}
	p := loadOrNewProfile(debugStorePath())
	if !p.HasScope("test.debug.leaves", "peer", "192.0.2.1") || !p.HasScope("test.debug.leaves", "peer", "192.0.2.2") {
		t.Errorf("the scope group before and after the module name must both reach the module")
	}
	if !p.HasFlag("test.debug.leaves", "update") {
		t.Errorf("the flag leaf typed before the module name must reach the module")
	}
	if p.HasModule("scope") {
		t.Errorf("the scope keyword was read as a module name")
	}
}

// TestDebugModuleRefusesWordsItDoesNotDeclare proves a word the grammar does
// not declare is refused, naming it, and changes nothing.
//
// VALIDATES: a bare word after the module (a level typed without its keyword
// included, since level and flag are keyword-only) and a scope group missing
// its value are refused, on set and delete alike.
// PREVENTS: `set debug module bgp debug` enabling bgp at its default level
// while the operator asked for the debug level, because the bare word was
// dropped.
func TestDebugModuleRefusesWordsItDoesNotDeclare(t *testing.T) {
	slogutil.ResetLevelRegistry()
	_ = slogutil.Logger("test.debug.stray")
	cleanup := setupTestDebugStore(t)
	defer cleanup()

	for _, tc := range []struct {
		path  string
		run   func(command.ValidatedArgs) command.LocalAnswer
		words []string
		named string
	}{
		{cmdSetDebugModule, runSetModule, []string{"test.debug.stray", "debug"}, `"debug"`},
		{cmdDeleteDebugModule, runDeleteModule, []string{"test.debug.stray", "extra"}, `"extra"`},
		{cmdSetDebugModule, runSetModule, []string{"test.debug.stray", "scope", "peer"}, "scope <kind> <value>"},
	} {
		validated, err := command.ValidateModelArgs(tc.path, tc.words, nil)
		if err != nil {
			// The dispatcher's leftover judgment met the word first.
			continue
		}
		answer := tc.run(validated)
		if answer.Code != 1 {
			t.Errorf("%s %q answered %d, want a refusal", tc.path, tc.words, answer.Code)
			continue
		}
		if !strings.Contains(answer.Diagnostic, tc.named) {
			t.Errorf("%s %q: diagnostic %q does not name %s", tc.path, tc.words, answer.Diagnostic, tc.named)
		}
	}
	if p := loadOrNewProfile(debugStorePath()); p.HasModule("test.debug.stray") {
		t.Errorf("a refused command enabled the module")
	}
}
