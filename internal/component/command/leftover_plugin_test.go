// Design: docs/architecture/api/commands.md -- the leftover-word refusal of a command with no definitions
// Related: tail_judgment.go -- judgeResolvedTail, tailArgDefs, leftoverWords, leftoverRefusal
// Related: command_scope.go -- RegisterPluginCommandDeclarations, which records a plugin's command paths

package command

import (
	"strings"
	"testing"
)

// TestPluginCommandWithNoDefinitionsRefusesAStrayWord asks whether a command a
// plugin declares at Stage 1, with no model node (so the model answers no
// definition for it), no view, no default selector and no retired spelling,
// refuses a word typed after it, once the line names it.
//
// VALIDATES: AC-10, a word left over after a command's declared grammar is
// refused with a problem, a why and a fix, on a path whose model declares no
// definition as on any other: `show tailplugin zzstray` is refused, quoting
// the line, with the bare command as its fix.
// PREVENTS: a command with no definitions passing its words through to its
// handler, as the plugin commands with no model node did before AC-10.
// MUTATION: answer the tail kept in judgeResolvedTail when tailArgDefs answers
// no definition; the line is accepted.
func TestPluginCommandWithNoDefinitionsRefusesAStrayWord(t *testing.T) {
	tailFixture(t)
	const (
		owner   = "test-tailplugin"
		plugged = "show tailplugin"
	)
	if err := RegisterPluginCommandDeclarations(owner, []PluginCommandDeclaration{{Command: plugged}}); err != nil {
		t.Fatalf("record %s: %v", plugged, err)
	}
	t.Cleanup(func() { UnregisterPluginCommandDeclarations(owner) })

	for _, input := range []string{plugged + " zzstray", plugged + " zzstray0 zzstray1"} {
		_, err := CanonicalLine(input)
		refusal := operatorError(t, err)
		if !strings.Contains(refusal.Problem(), `"`+input+`"`) {
			t.Errorf("CanonicalLine(%q) problem = %q, want it to quote the line", input, refusal.Problem())
		}
		if !strings.Contains(refusal.Problem(), "does not take") {
			t.Errorf("CanonicalLine(%q) problem = %q, want the leftover-word refusal", input, refusal.Problem())
		}
		if refusal.Fix() != plugged {
			t.Errorf("CanonicalLine(%q) fix = %q, want %q", input, refusal.Fix(), plugged)
		}
	}

	if got := canonicalOf(t, plugged); got != plugged {
		t.Errorf("bare command = %q, want it unchanged", got)
	}
}
