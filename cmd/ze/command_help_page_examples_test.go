//go:build ze_core

// Design: docs/architecture/api/commands.md -- canonical command examples on ze <cmd> --help
// Related: command_help_page.go -- populates helpfmt.Page.Examples from DeclaredForCommand

package main

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// TestCommandHelpPageIncludesDeclaredExamples verifies that commandHelpPage
// populates Page.Examples from command.DeclaredForCommand for commands that
// declare canonical examples, omits Examples for undeclared commands, and
// never inherits examples onto child paths.
//
// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3, Choice C-2(a) -- offline
// CLI help renders exact-path declared canonical examples.
// PREVENTS: declared examples being dropped from ze <cmd> --help or inherited
// onto child commands.
func TestCommandHelpPageIncludesDeclaredExamples(t *testing.T) {
	t.Cleanup(command.EmptyExamplesForTest())

	command.RegisterExamples(
		[]string{"show demo example-page"},
		command.CommandExample{
			Command: "show demo example-page",
			Summary: "Show demo example-page summary.",
		},
		command.CommandExample{
			Command: "show demo example-page | json",
			Summary: "Show demo example-page output as JSON.",
		},
	)

	node := &command.Node{
		Name:       "example-page",
		WireMethod: "ze-demo:show-example-page",
		ShortHelp:  "Show demo example-page status.",
	}
	page := commandHelpPage([]string{"show", "demo", "example-page"}, node)
	if len(page.Examples) != 2 {
		t.Fatalf("expected 2 examples on page, got %d: %+v", len(page.Examples), page.Examples)
	}

	var rendered strings.Builder
	page.WriteTo(&rendered, false)
	out := rendered.String()
	for _, want := range []string{
		"\nExamples:\n",
		"  ze show demo example-page         Show demo example-page summary.\n",
		"  ze show demo example-page | json  Show demo example-page output as JSON.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered help page missing %q:\n%s", want, out)
		}
	}

	// Undeclared command omits Examples completely.
	undeclaredNode := &command.Node{
		Name:       "clean",
		WireMethod: "ze-demo:show-clean",
		ShortHelp:  "Show clean status.",
	}
	undeclaredPage := commandHelpPage([]string{"show", "demo", "clean"}, undeclaredNode)
	if undeclaredPage.Examples != nil {
		t.Errorf("undeclared command page.Examples = %+v, want nil", undeclaredPage.Examples)
	}
	var undeclaredOut strings.Builder
	undeclaredPage.WriteTo(&undeclaredOut, false)
	if strings.Contains(undeclaredOut.String(), "Examples:") {
		t.Errorf("undeclared command rendered Examples section:\n%s", undeclaredOut.String())
	}

	// Child command must never inherit parent's examples.
	childPage := commandHelpPage([]string{"show", "demo", "example-page", "child"}, undeclaredNode)
	if childPage.Examples != nil {
		t.Errorf("child command inherited parent examples: %+v", childPage.Examples)
	}
}
