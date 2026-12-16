// Detail: command_scope.go -- SelectByFirstAccepting, the default selector of several keys
// Detail: tail_judgment.go -- choiceStage, writeChoiceFix
// Detail: leftover_redirect.go -- the registered redirect the refusal's fix reads

package command

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// pairRedirect is the leftover-word redirect of the choices fixture: a pair of
// any first word, which the x pair choice refused, is the value of the `pair`
// key, judged by that key's own type (test-pair), and any other word of none.
var pairRedirect = []RedirectEntry{{Key: "pair", Why: "A pair of any first word is typed after | limit pair"}}

// testNarrowPairKind is a synthetic choice kind narrower than test-pair: a
// pair whose first word is x, answered lowercased.
func testNarrowPairKind() ValueKind {
	return ValueKind{
		Name: "test-narrow-pair", Noun: "x pair", Plural: "x pairs", Example: "x/b",
		Form: "An x pair is a pair whose first word is x",
		Check: func(value string) (string, ValueVerdict, string) {
			lowered := strings.ToLower(value)
			if !strings.HasPrefix(lowered, "x/") {
				return "", ValueMalformed, ""
			}
			return lowered, ValueAccepted, ""
		},
	}
}

// choicesFixture declares on `show tailtest` the selector of two choices: the
// color key by its own type, then the pair key judged by test-narrow-pair,
// and beside it the leftover-word redirect pairRedirect.
func choicesFixture(t *testing.T) {
	t.Helper()
	tailFixture(t)
	t.Cleanup(leftoverRedirectRegistry.emptyForTest())
	registerValueKindForTest(t, testNarrowPairKind())
	RegisterDefaultSelector([]string{tailCommand}, SelectByFirstAccepting(
		SelectorChoice{Key: "color"},
		SelectorChoice{Key: "pair", Kind: "test-narrow-pair"},
	))
	RegisterLeftoverRedirect([]string{tailCommand}, pairRedirect...)
}

// TestCanonicalLineFirstAcceptingChoice asks whether one word after a command
// with a selector of several choices becomes the value of the first choice
// whose kind accepts it, in its canonical spelling.
//
// VALIDATES: `show bgp rib 10.1.1.1` as `| limit covering` and `show bgp rib
// 10.0.` as `| limit prefix`, on synthetic keys: the first choice by the key's
// own type, the second by its own narrower kind, then the key's type.
// PREVENTS: a word taken by a later choice when an earlier one accepts it.
func TestCanonicalLineFirstAcceptingChoice(t *testing.T) {
	choicesFixture(t)
	if got := canonicalOf(t, "show tailtest RED"); got != "show tailtest | limit color red" {
		t.Errorf("color word = %q, want | limit color red", got)
	}
	if got := canonicalOf(t, "show tailtest X/Y | json"); got != "show tailtest | limit pair x/y | json" {
		t.Errorf("x pair word = %q, want | limit pair x/y", got)
	}
}

// TestCanonicalLineChoiceRefusalNamesTheMeantKey asks whether a word no choice
// accepts is refused with the key the command's registered redirect takes it
// as, typed with the word, and with the usage form of the first choice when no
// entry takes it.
//
// VALIDATES: `show bgp rib member-a` fixed by `| limit peer member-a`.
// PREVENTS: a refusal that names no key, or a fix that copies a word the named
// key's type refuses.
func TestCanonicalLineChoiceRefusalNamesTheMeantKey(t *testing.T) {
	choicesFixture(t)

	_, err := CanonicalLine("show tailtest a/b")
	refusal := operatorError(t, err)
	if refusal.Fix() != "show tailtest | limit pair a/b" {
		t.Errorf("fix = %q, want the word typed after the key its kind names", refusal.Fix())
	}
	if !strings.Contains(refusal.Why(), "A pair of any first word is typed after | limit pair") {
		t.Errorf("why = %q, want the redirect entry's sentence", refusal.Why())
	}
	if !strings.Contains(refusal.Why(), "Registered colors are green, red") {
		t.Errorf("why = %q, want what the color choice expected", refusal.Why())
	}
	if !strings.Contains(refusal.Why(), "An x pair is a pair whose first word is x") {
		t.Errorf("why = %q, want what the x pair choice expected", refusal.Why())
	}

	_, err = CanonicalLine("show tailtest zzz")
	refusal = operatorError(t, err)
	if refusal.Fix() != "show tailtest | limit color red" {
		t.Errorf("fix = %q, want the first choice's usage with its example", refusal.Fix())
	}
	if strings.Contains(refusal.Fix(), "zzz") {
		t.Errorf("fix %q copies a word no key accepted", refusal.Fix())
	}

	_, err = CanonicalLine("show tailtest red blue")
	refusal = operatorError(t, err)
	if !strings.Contains(refusal.Why(), "never two or more") {
		t.Errorf("why = %q, want the one-word rule", refusal.Why())
	}
}

// TestSelectByFirstAcceptingDeclaration asks whether a selector of choices
// refuses what no registry state can make right, and names its keys in order.
//
// VALIDATES: choicesRefusal, Keys, Choices and String.
// PREVENTS: a one-choice or a duplicated-key selector being declared.
func TestSelectByFirstAcceptingDeclaration(t *testing.T) {
	selector := SelectByFirstAccepting(SelectorChoice{Key: "Covering"}, SelectorChoice{Key: "exact"},
		SelectorChoice{Key: "prefix", Kind: "ip-prefix-fragment"})
	if refusal := selectorRefusal(selector); refusal != "" {
		t.Errorf("valid selector refused: %s", refusal)
	}
	if got := strings.Join(selector.Keys(), ","); got != "covering,exact,prefix" {
		t.Errorf("Keys = %q, want the keys lowered, in order", got)
	}
	if got := selector.String(); got != "| limit covering or exact or prefix" {
		t.Errorf("String = %q", got)
	}
	if _, keyed := selector.Key(); keyed {
		t.Error("a selector of choices answers no single Key")
	}
	if choices := selector.Choices(); len(choices) != 3 || choices[2].Kind != "ip-prefix-fragment" {
		t.Errorf("Choices = %v", choices)
	}
	if SelectByKey("name").Choices() != nil {
		t.Error("a one-key selector has no choices")
	}
	for _, bad := range []DefaultSelector{
		SelectByFirstAccepting(SelectorChoice{Key: "covering"}),
		SelectByFirstAccepting(SelectorChoice{Key: "covering"}, SelectorChoice{Key: "covering"}),
		SelectByFirstAccepting(SelectorChoice{Key: "covering"}, SelectorChoice{Key: "bad key"}),
		SelectByFirstAccepting(SelectorChoice{Key: "covering"}, SelectorChoice{Key: "prefix", Kind: "Bad Kind"}),
	} {
		if selectorRefusal(bad) == "" {
			t.Errorf("selector %v declared, want a refusal", bad)
		}
	}
}

// tailExternalCommand is the synthetic command an external plugin declares in
// TestExternalDeclaredChoicesSelector. Its path is recorded under the plugin's
// name and withdrawn with it.
const tailExternalCommand = "show tailext"

// TestExternalDeclaredChoicesSelector asks whether a command an external
// plugin declares with default-selector-choices dispatches as one an in-process
// owner declares with SelectByFirstAccepting: the Stage 1 entries are judged
// (rpc.ValidateCommandDeclarations), converted
// (PluginCommandDeclarationsFromDecls) and registered under the plugin's name,
// as plugin startup does, then one word typed after the command is judged.
//
// VALIDATES: the first choice whose kind accepts the word takes it, in the
// declared order and the canonical spelling; a word no choice takes is refused
// with the fix of the key its registered redirect takes it as, or the first choice's pipe
// form; the plugin's withdrawal takes the selector back.
// PREVENTS: an external plugin unable to declare what an in-process owner
// declares, or its choices reaching the dispatcher reordered or as one key.
func TestExternalDeclaredChoicesSelector(t *testing.T) {
	choicesFixture(t)
	const owner = "ext-choices"
	t.Cleanup(func() {
		UnregisterPluginCommandDeclarations(owner)
		UnregisterPluginPipeFilters(owner)
	})
	pipes := []rpc.PipeDecl{{
		Command: tailExternalCommand, Name: "limit", Argument: "text",
		Keys:      []string{"color", "pair"},
		KeyValues: []rpc.KeyValueDecl{{Key: "color", Kind: "test-color"}, {Key: "pair", Kind: "test-pair"}},
	}}
	commands := []rpc.CommandDecl{{
		Name: tailExternalCommand,
		DefaultSelectorChoices: []rpc.SelectorChoiceDecl{
			{Key: "color"},
			{Key: "pair", Kind: "test-narrow-pair"},
		},
	}}
	if err := rpc.ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("Stage 1 refused the declaration: %v", err)
	}
	err := RegisterPluginPipeFilters(owner, []string{tailExternalCommand}, []PluginPipeFilter{{
		Command: tailExternalCommand,
		Filter: PipeFilter{
			Name: "limit", Description: "narrow", Argument: ArgText,
			Keys:     []string{"color", "pair"},
			KeyKinds: map[string]string{"color": "test-color", "pair": "test-pair"},
		},
	}})
	if err != nil {
		t.Fatalf("register pipes: %v", err)
	}
	// The Stage 1 member that carries a command's redirect is child 2's
	// (spec-show-rib-2-plugin-declaration); the owner-keyed declaration it
	// fills is recorded here as plugin startup will record it.
	declared := PluginCommandDeclarationsFromDecls(commands)
	declared[0].LeftoverRedirect = pairRedirect
	if err := RegisterPluginCommandDeclarations(owner, declared); err != nil {
		t.Fatalf("register declarations: %v", err)
	}

	selector, found := DefaultSelectorForCommand(tailExternalCommand)
	if !found {
		t.Fatal("the declared selector was not recorded")
	}
	if got := selector.String(); got != "| limit color or pair" {
		t.Errorf("selector = %q, want the two choices in their declared order", got)
	}
	if choices := selector.Choices(); len(choices) != 2 || choices[1].Kind != "test-narrow-pair" {
		t.Errorf("choices = %v, want the second choice to keep its own kind", choices)
	}

	if got := canonicalOf(t, tailExternalCommand+" RED"); got != tailExternalCommand+" | limit color red" {
		t.Errorf("color word = %q, want | limit color red", got)
	}
	if got := canonicalOf(t, tailExternalCommand+" X/Y | json"); got != tailExternalCommand+" | limit pair x/y | json" {
		t.Errorf("x pair word = %q, want | limit pair x/y", got)
	}

	_, err = CanonicalLine(tailExternalCommand + " a/b")
	refusal := operatorError(t, err)
	if refusal.Fix() != tailExternalCommand+" | limit pair a/b" {
		t.Errorf("fix = %q, want the word typed after the key its kind names", refusal.Fix())
	}
	_, err = CanonicalLine(tailExternalCommand + " zzz")
	refusal = operatorError(t, err)
	if refusal.Fix() != tailExternalCommand+" | limit color red" {
		t.Errorf("fix = %q, want the first choice's usage with its example", refusal.Fix())
	}

	UnregisterPluginCommandDeclarations(owner)
	if _, found := DefaultSelectorForCommand(tailExternalCommand); found {
		t.Error("the selector survived the plugin's withdrawal")
	}
}
