package command

import (
	"slices"
	"testing"
)

// TestCompleteLimitValueFromTheKeyKind asks whether Tab in the value position
// of `| limit <key> ` offers the values the key's value kind enumerates,
// sorted and filtered by the typed prefix, and offers nothing for a key whose
// kind is judged by form, for a key that names no kind, and past the value.
//
// VALIDATES: AC-12 (spec-cli-command-rationalization-families): the key's
// declared kind is the one source of the values Tab offers, read through the
// pipe-filter registry that a compiled-in PipeFilter key and a plugin's
// rpc.PipeDecl.KeyValues both fill; the completer holds no value list.
// PREVENTS: a value list in the completer or a positional hint beside the
// kind (FamilyValueHints, deleted), and a form kind (an IP prefix) offering
// values its check never enumerated.
func TestCompleteLimitValueFromTheKeyKind(t *testing.T) {
	emptyStage2CompletionRegistries(t)
	registerValueKindForTest(t, testColorKind())
	registerValueKindForTest(t, ValueKind{
		Name: "test-form-pair", Noun: "pair", Plural: "pairs", Example: "a/b",
		Form:  "A pair is two words joined by a slash",
		Check: func(value string) (string, ValueVerdict, string) { return value, ValueAccepted, "" },
	})

	const cmdPath = "show stage2 kinds"
	RegisterPipeFilters([]string{cmdPath}, PipeFilter{
		Name: "limit", Description: "Narrow by key", Argument: ArgText,
		Keys:     []string{"color", "name", "pair"},
		KeyKinds: map[string]string{"color": "test-color", "pair": "test-form-pair"},
	})
	cc := NewTreeCompleter(nil)

	values := cc.Complete(cmdPath + " | limit color ")
	if got := suggestionTexts(values); !slices.Equal(got, []string{"green", "red"}) {
		t.Errorf("color values = %v, want the kind's enumeration sorted, [green red]", got)
	}
	for _, value := range values {
		if value.Type != SuggestionValue {
			t.Errorf("value %q has type %q, want %q", value.Text, value.Type, SuggestionValue)
		}
	}
	if got := suggestionTexts(cc.Complete(cmdPath + " | limit color r")); !slices.Equal(got, []string{"red"}) {
		t.Errorf("color values after r = %v, want [red]", got)
	}
	if got := cc.Complete(cmdPath + " | limit pair "); len(got) != 0 {
		t.Errorf("form kind offered %v, want nothing: its values are no set a registry holds", suggestionTexts(got))
	}
	if got := cc.Complete(cmdPath + " | limit name "); len(got) != 0 {
		t.Errorf("untyped key offered %v, want nothing", suggestionTexts(got))
	}
	if got := cc.Complete(cmdPath + " | limit color red "); len(got) != 0 {
		t.Errorf("past the value offered %v, want nothing", suggestionTexts(got))
	}
}
