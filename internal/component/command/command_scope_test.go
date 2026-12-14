package command

import (
	"strings"
	"testing"
)

// emptyCommandScopeForTest empties the default-selector and command-path
// records for one test and restores them when it ends.
func emptyCommandScopeForTest(t *testing.T) {
	t.Helper()
	t.Cleanup(defaultSelectorRegistry.emptyForTest())
	commandPaths.mu.Lock()
	byPath, byOwner := commandPaths.byPath, commandPaths.byOwner
	commandPaths.byPath = make(map[string]string)
	commandPaths.byOwner = make(map[string][]string)
	commandPaths.mu.Unlock()
	t.Cleanup(func() {
		commandPaths.mu.Lock()
		defer commandPaths.mu.Unlock()
		commandPaths.byPath, commandPaths.byOwner = byPath, byOwner
	})
}

// VALIDATES: two different default selectors for one command are refused at
// registration; restating one selector is no change (AC-9).
// PREVENTS: two selectors reaching the dispatcher.
func TestCommandScopeRegistrationRefusals(t *testing.T) {
	emptyCommandScopeForTest(t)
	RegisterDefaultSelector([]string{"show twin"}, SelectByKey("name"))
	RegisterDefaultSelector([]string{"show twin"}, SelectByKey("name"))
	mustPanic(t, "different default selector", func() {
		RegisterDefaultSelector([]string{"show twin"}, SelectFirst())
	})
	selector, found := DefaultSelectorForCommand("show twin")
	if key, isKey := selector.Key(); !found || !isKey || key != "name" {
		t.Fatalf("DefaultSelectorForCommand = %v, %v", selector, found)
	}
	if _, inherited := DefaultSelectorForCommand("show twin child"); inherited {
		t.Fatal("a child command inherited its parent's default selector")
	}
	mustPanic(t, "never the zero value", func() { RegisterDefaultSelector([]string{"show twin"}, DefaultSelector{}) })
}

// VALIDATES: a view named like a child command of the same command is refused
// whichever is registered second: a pipe operation then the child, the child
// then a pipe operation, a pipe alias then the child, the child then a pipe
// alias, and a plugin's operation against a recorded child; a grandchild is
// not compared, and a one-word root command, which has no parent, is recorded
// even when another command carries a view of its name (AC-9).
// PREVENTS: a view reachable only through the pipe.
func TestViewNamedLikeChildRefused(t *testing.T) {
	emptyCommandScopeForTest(t)
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(EmptyAliasesForTest())

	RegisterPipeFilters([]string{"show gadget"}, PipeFilter{Name: "history", Argument: ArgNone})
	err := RegisterCommandPath("show gadget history")
	if err == nil || !strings.Contains(err.Error(), "is named like the child command") {
		t.Fatalf("child after operation: %v", err)
	}
	if err := RegisterCommandPath("show gadget other history"); err != nil {
		t.Fatalf("a grandchild was compared with the view: %v", err)
	}

	RegisterPipeFilters([]string{"show"}, PipeFilter{Name: "gauge", Argument: ArgNone})
	if err := RegisterCommandPath("gauge"); err != nil {
		t.Fatalf("a root command has no parent, so no view can clash with it: %v", err)
	}
	if !commandPathRecorded("gauge") {
		t.Fatal("the root command gauge was not recorded")
	}

	if err := RegisterCommandPath("show gizmo stats"); err != nil {
		t.Fatalf("record child: %v", err)
	}
	mustPanic(t, "the pipe operation stats", func() {
		RegisterPipeFilters([]string{"show gizmo"}, PipeFilter{Name: "stats", Argument: ArgNone})
	})
	mustPanic(t, "the pipe alias stats", func() {
		RegisterAliases([]string{"show gizmo"}, Alias{Name: "stats", Expansion: "table"})
	})

	RegisterAliases([]string{"show thing"}, Alias{Name: "brief", Expansion: "table"})
	if err := RegisterCommandPath("show thing brief"); err == nil || !strings.Contains(err.Error(), "pipe alias") {
		t.Fatalf("child after alias: %v", err)
	}

	err = RegisterPluginPipeFilters("plug", []string{"show gizmo"},
		[]PluginPipeFilter{{Command: "show gizmo", Filter: PipeFilter{Name: "stats", Argument: ArgNone}}})
	if err == nil || !strings.Contains(err.Error(), "fix: rename the pipe operation stats") {
		t.Fatalf("plugin operation after child: %v", err)
	}
}

// VALIDATES: a plugin's command declarations record its command paths and its
// selector, and withdrawing them restores what the registries held (AC-9).
// PREVENTS: a stopped plugin leaving a selector that refuses its restart.
func TestPluginCommandDeclarationsWithdraw(t *testing.T) {
	emptyCommandScopeForTest(t)
	declared := []PluginCommandDeclaration{{
		Command:         "show plug",
		DefaultSelector: SelectByKey("name"),
	}}
	if err := RegisterPluginCommandDeclarations("plug", declared); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, found := DefaultSelectorForCommand("show plug"); !found {
		t.Fatal("selector not recorded")
	}
	other := []PluginCommandDeclaration{{Command: "show plug", DefaultSelector: SelectFirst()}}
	if err := RegisterPluginCommandDeclarations("other", other); err == nil {
		t.Fatal("a second, different selector for one command was accepted")
	}
	UnregisterPluginCommandDeclarations("plug")
	if _, found := DefaultSelectorForCommand("show plug"); found {
		t.Fatal("selector survived the withdrawal")
	}
	if commandPathRecorded("show plug") {
		t.Fatal("command path survived the withdrawal")
	}
	if err := RegisterPluginCommandDeclarations("plug", declared); err != nil {
		t.Fatalf("restart refused: %v", err)
	}
	UnregisterPluginCommandDeclarations("plug")
}
