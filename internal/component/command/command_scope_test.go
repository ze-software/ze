package command

import (
	"strings"
	"testing"
)

// emptyCommandScopeForTest empties the default-selector, retired-spelling and
// command-path records for one test and restores them when it ends.
func emptyCommandScopeForTest(t *testing.T) {
	t.Helper()
	t.Cleanup(defaultSelectorRegistry.emptyForTest())
	t.Cleanup(retiredSpellingRegistry.emptyForTest())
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

// digitsKind accepts a decimal number; evenKind accepts an even one. Both
// accept 42, so a pair of patterns bound to their two keys ties on it.
func digitsKind() ValueKind {
	return ValueKind{
		Name: "test-digits", Noun: "number", Plural: "numbers", Example: "7",
		Form: "A number is decimal digits",
		Check: func(value string) (string, ValueVerdict, string) {
			if value == "" || strings.Trim(value, "0123456789") != "" {
				return "", ValueMalformed, ""
			}
			return value, ValueAccepted, ""
		},
	}
}

func evenKind() ValueKind {
	kind := digitsKind()
	kind.Name, kind.Noun, kind.Plural, kind.Form = "test-even", "even number", "even numbers", "An even number ends in 0, 2, 4, 6 or 8"
	kind.Check = func(value string) (string, ValueVerdict, string) {
		if value == "" || strings.Trim(value, "0123456789") != "" || strings.IndexByte("02468", value[len(value)-1]) < 0 {
			return "", ValueMalformed, ""
		}
		return value, ValueAccepted, ""
	}
	return kind
}

// roaCommand declares `show roa-like` with typed prefix and num keys, an
// untyped tag key, and its retired spellings in an order that is not their
// specificity.
func roaCommand(t *testing.T) {
	t.Helper()
	emptyCommandScopeForTest(t)
	t.Cleanup(EmptyPipeFiltersForTest())
	registerValueKindForTest(t, digitsKind())
	registerValueKindForTest(t, evenKind())
	RegisterPipeFilters([]string{"show roa-like"},
		PipeFilter{Name: "roas", Argument: ArgNone},
		PipeFilter{Name: "limit", Argument: ArgText, Keys: []string{"prefix", "num", "even", "tag"},
			KeyKinds: map[string]string{"prefix": ValueKindPrefixOrAddress, "num": "test-digits", "even": "test-even"}})
	RegisterRetiredSpellings([]string{"show roa-like"},
		RetiredSpelling{Pattern: "roa *", Why: "roa is a view", Replacement: "show roa-like | roas | limit prefix <pfx>"},
		RetiredSpelling{Pattern: "roa <p>", Why: "roa is a view", Replacement: "show roa-like | roas | limit prefix <p>"},
		RetiredSpelling{Pattern: "roa special", Why: "special is gone", Replacement: "show roa-like | roas"},
		RetiredSpelling{Pattern: "roa", Why: "roa is a view", Replacement: "show roa-like | roas"},
		RetiredSpelling{Pattern: "tie <a>", Why: "tie", Replacement: "show roa-like | limit num <a>"},
		RetiredSpelling{Pattern: "tie <b>", Why: "tie", Replacement: "show roa-like | limit even <b>"},
		RetiredSpelling{Pattern: "tie *", Why: "tie", Replacement: "show roa-like | limit num <n>"},
		RetiredSpelling{Pattern: "tag <t>", Why: "tag", Replacement: "show roa-like | limit tag <t>"},
		RetiredSpelling{Pattern: "tag *", Why: "tag", Replacement: "show roa-like | limit tag <tag>"},
	)
}

// VALIDATES: a pattern matches the whole tail only; a literal beats a typed
// placeholder, which beats an any-word, whatever the declared order; a typed
// placeholder fills its kind's canonical answer; an any-word copies nothing
// (AC-11).
// PREVENTS: a leading-words match, or a word no check accepted reaching a fix.
func TestMatchRetiredSpellingSpecificity(t *testing.T) {
	roaCommand(t)
	cases := []struct {
		tail []string
		fix  string
		why  string
	}{
		{tail: []string{"roa"}, fix: "show roa-like | roas", why: "roa is a view"},
		{tail: []string{"ROA", "Special"}, fix: "show roa-like | roas", why: "special is gone"},
		{tail: []string{"roa", "192.0.2.1/24"}, fix: "show roa-like | roas | limit prefix 192.0.2.1/24", why: "roa is a view"},
		{tail: []string{"roa", "foo"}, fix: "show roa-like | roas | limit prefix <pfx>", why: "roa is a view"},
	}
	for _, tc := range cases {
		outcome := MatchRetiredSpelling("show roa-like", tc.tail)
		if !outcome.Matched || outcome.Fix != tc.fix || outcome.Why != tc.why {
			t.Errorf("tail %v: %+v; want fix %q why %q", tc.tail, outcome, tc.fix, tc.why)
		}
		if tc.tail[1:] != nil && strings.Contains(outcome.Fix, "foo") {
			t.Errorf("tail %v: the fix copies a word no kind accepted", tc.tail)
		}
	}
	if outcome := MatchRetiredSpelling("show roa-like", []string{"roa", "foo", "bar"}); outcome.Matched {
		t.Errorf("a tail longer than every pattern matched: %+v", outcome)
	}
	if outcome := MatchRetiredSpelling("show roa-like other", []string{"roa"}); outcome.Matched {
		t.Errorf("a child command matched its parent's list: %+v", outcome)
	}
}

// VALIDATES: when two equally specific typed patterns accept a tail, neither
// answers and the next less specific pattern does, copying nothing; when only
// one accepts, it answers (AC-11).
// PREVENTS: the declared order settling an ambiguous tail.
func TestMatchRetiredSpellingTie(t *testing.T) {
	roaCommand(t)
	tied := MatchRetiredSpelling("show roa-like", []string{"tie", "42"})
	if !tied.Matched || tied.Fix != "show roa-like | limit num <n>" {
		t.Fatalf("tie: %+v; want the any-word fix", tied)
	}
	single := MatchRetiredSpelling("show roa-like", []string{"tie", "7"})
	if !single.Matched || single.Fix != "show roa-like | limit num 7" {
		t.Fatalf("single: %+v; want the digits fix", single)
	}
}

// VALIDATES: a placeholder bound to a key with no kind matches no word, so its
// any-word sibling answers; a kind that refused a word is named for the
// leftover refusal (AC-10, AC-11).
// PREVENTS: an untyped placeholder copying any word into a fix.
func TestMatchRetiredSpellingUntypedKey(t *testing.T) {
	roaCommand(t)
	outcome := MatchRetiredSpelling("show roa-like", []string{"tag", "blue"})
	if !outcome.Matched || outcome.Fix != "show roa-like | limit tag <tag>" {
		t.Fatalf("untyped key: %+v", outcome)
	}
	refused := MatchRetiredSpelling("show roa-like", []string{"tie", "x"})
	if len(refused.Refused) != 2 || refused.Refused[0].Kind != "test-digits" || refused.Refused[1].Kind != "test-even" {
		t.Fatalf("Refused = %v, want test-digits and test-even", refused.Refused)
	}
	refusal := RetiredRefusal("show roa-like", []string{"roa"}, MatchRetiredSpelling("show roa-like", []string{"roa"}))
	if refusal.Fix() != "show roa-like | roas" || !strings.Contains(refusal.Problem(), "show roa-like roa") {
		t.Fatalf("refusal %q", refusal.Error())
	}
}

// VALIDATES: two patterns of one shape, a first word `*`, a placeholder not
// placed in a `| limit` value, and two different default selectors for one
// command are refused at registration; restating one selector is no change
// (AC-9, AC-11).
// PREVENTS: an ambiguous list or two selectors reaching the dispatcher.
func TestCommandScopeRegistrationRefusals(t *testing.T) {
	emptyCommandScopeForTest(t)
	mustPanic(t, "have one shape", func() {
		RegisterRetiredSpellings([]string{"show twin"},
			RetiredSpelling{Pattern: "x <a>", Why: "w", Replacement: "show twin | limit name <a>"},
			RetiredSpelling{Pattern: "X <b>", Why: "w", Replacement: "show twin | limit name <b>"})
	})
	mustPanic(t, "starts with *", func() {
		RegisterRetiredSpellings([]string{"show twin"}, RetiredSpelling{Pattern: "* x", Why: "w", Replacement: "show twin"})
	})
	mustPanic(t, "is not placed in the value of a | limit key", func() {
		RegisterRetiredSpellings([]string{"show twin"}, RetiredSpelling{Pattern: "x <a>", Why: "w", Replacement: "show twin <a>"})
	})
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

// VALIDATES: a plugin's command declarations record its command paths, its
// selector and its retired spellings, and withdrawing them restores what the
// registries held (AC-9, AC-11).
// PREVENTS: a stopped plugin leaving a selector that refuses its restart.
func TestPluginCommandDeclarationsWithdraw(t *testing.T) {
	emptyCommandScopeForTest(t)
	declared := []PluginCommandDeclaration{{
		Command:          "show plug",
		DefaultSelector:  SelectByKey("name"),
		RetiredSpellings: []RetiredSpelling{{Pattern: "old", Why: "old is gone", Replacement: "show plug | status"}},
	}}
	if err := RegisterPluginCommandDeclarations("plug", declared); err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, found := DefaultSelectorForCommand("show plug"); !found {
		t.Fatal("selector not recorded")
	}
	if !MatchRetiredSpelling("show plug", []string{"old"}).Matched {
		t.Fatal("retired spelling not recorded")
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
