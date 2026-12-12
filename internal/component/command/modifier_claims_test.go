package command

import (
	"testing"
)

// withModifierClaimSource installs source for one test and puts back the one
// it replaced when the test ends.
func withModifierClaimSource(t *testing.T, source ModifierClaimSource) {
	t.Helper()
	saved := modifierClaimSource
	modifierClaimSource = source
	t.Cleanup(func() { modifierClaimSource = saved })
}

// tailGroupCommand builds `show tailtest` as the model's command tree holds a
// command with modifier groups and no leaf of its own, shaped like
// `show policy test` and `send bgp flowspec`: a required group `update <hex>`
// whose leaf may also be typed by its keyword (`update hex <hex>`), a once
// group `filter <name>`, a once group `trace` with an optional flag `verbose`,
// a choice group whose words are `tcp` and `udp`, a one-of group whose members
// are `rate <bytes>` and `discard`, and a subcommand `history` that is no
// group.
func tailGroupCommand(t *testing.T) *Node {
	t.Helper()
	mandatory := ArgOptions{Mandatory: true}
	must := func(def ArgDef, err error) ArgDef {
		t.Helper()
		if err != nil {
			t.Fatalf("build a definition: %v", err)
		}
		return def
	}
	group := func(name string, modifier Modifier, order int, defs ...ArgDef) *Node {
		return &Node{Name: name, Modifier: modifier, ModifierOrder: order, ArgDefs: defs}
	}
	oneOf := group("action", ModifierOneOf, 5)
	oneOf.Children = map[string]*Node{
		"rate":    group("rate", ModifierOnce, 1, must(NewUintArg("bytes", 32, nil, mandatory))),
		"discard": group("discard", ModifierOnce, 2),
	}
	return &Node{
		Name:       "tailtest",
		WireMethod: "test:tailtest",
		Children: map[string]*Node{
			"update": group("update", ModifierRequired, 1, must(NewStringArg("hex", nil, nil, mandatory))),
			"filter": group("filter", ModifierOnce, 2, must(NewStringArg("name", nil, nil, mandatory))),
			"trace":  group("trace", ModifierOnce, 3, must(NewFlagArg("verbose", ArgOptions{}))),
			"proto":  group("proto", ModifierChoice, 4, must(NewEnumArg("protocol", []string{"tcp", "udp"}, mandatory))),
			"action": oneOf,
			"history": {
				Name: "history", WireMethod: "test:tailtest-history",
				ArgDefs: []ArgDef{must(NewStringArg("since", nil, nil, ArgOptions{}))},
			},
		},
	}
}

// TestCanonicalLineClaimsModifierGroupWords asks whether the words of a
// command's modifier groups, which the model declares on each group rather
// than on the command, are claimed before the leftover judgment, on a command
// that declares a default selector and no leaf of its own.
//
// VALIDATES: AC-9 order and AC-10 (spec-cli-command-rationalization-families):
// a modifier group's keyword and its leaves' words are declared grammar read
// from the model (ModifierClaimsOf), so they stay arguments; one word left
// after them is the default selector's value; a word outside the groups is
// still refused.
// PREVENTS: `show policy test import update <hex>` refused as two leftover
// words, and `update hex <hex> edge1` reading `hex` as update's value and the
// octets as the selector.
func TestCanonicalLineClaimsModifierGroupWords(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	claims := ModifierClaimsOf(tailGroupCommand(t))
	withModifierClaimSource(t, func(path string) (ModifierClaims, error) {
		if path != tailCommand {
			return ModifierClaims{}, nil
		}
		return claims, nil
	})

	t.Run("the groups' words stay arguments", func(t *testing.T) {
		for _, line := range []string{
			"show tailtest update 0xab",
			"show tailtest update hex 0xab",
			"show tailtest filter f1 update 0xab",
			"show tailtest update 0xab filter f1 trace verbose",
			"show tailtest trace update 0xab",
			"show tailtest tcp update 0xab",
			"show tailtest update 0xab rate 500",
			"show tailtest discard update 0xab",
		} {
			if got := canonicalOf(t, line); got != line {
				t.Errorf("CanonicalLine(%q) = %q, want it unchanged: every word is a group's", line, got)
			}
		}
	})

	t.Run("one word after the groups is the selector", func(t *testing.T) {
		for _, tc := range []struct{ input, want string }{
			{"show tailtest update 0xab edge1", "show tailtest update 0xab | limit name edge1"},
			{"show tailtest update hex 0xab edge1", "show tailtest update hex 0xab | limit name edge1"},
			{"show tailtest trace edge1", "show tailtest trace | limit name edge1"},
			{"show tailtest udp edge1", "show tailtest udp | limit name edge1"},
			{"show tailtest edge1", "show tailtest | limit name edge1"},
		} {
			got := canonicalOf(t, tc.input)
			if got != tc.want {
				t.Errorf("CanonicalLine(%q) = %q, want %q", tc.input, got, tc.want)
			}
			if again := canonicalOf(t, got); again != got {
				t.Errorf("CanonicalLine(%q) = %q, want the rewritten line unchanged", got, again)
			}
		}
	})

	// A group's value is the word after its keyword whatever it is, as the
	// handler reads it: `update filter` gives update the value `filter`, and
	// `f1` is left over for the selector.
	t.Run("a group's value is the next word whatever it is", func(t *testing.T) {
		want := "show tailtest update filter | limit name f1"
		if got := canonicalOf(t, "show tailtest update filter f1"); got != want {
			t.Errorf("CanonicalLine = %q, want %q", got, want)
		}
	})

	// The fix keeps every word the groups claimed, in the order typed, and
	// drops each refused word, then names the `| limit` usage (leftoverRefusal).
	t.Run("a word outside the groups is refused", func(t *testing.T) {
		for _, tc := range []struct{ input, fix string }{
			{"show tailtest update 0xab bogus edge1", "show tailtest update 0xab | limit name <name>"},
			{"show tailtest update 0xab trace verbose bogus edge1", "show tailtest update 0xab trace verbose | limit name <name>"},
			// The one-of wrapper and the choice group are never typed by name,
			// so their names are two leftover words beside the claimed ones,
			// and the fix keeps only the claimed `rate 500 tcp`.
			{"show tailtest action proto rate 500 tcp", "show tailtest rate 500 tcp | limit name <name>"},
		} {
			_, err := CanonicalLine(tc.input)
			refusal := operatorError(t, err)
			if refusal.Fix() != tc.fix {
				t.Errorf("%q: fix = %q, want %q", tc.input, refusal.Fix(), tc.fix)
			}
		}
	})

	t.Run("a subcommand is no group", func(t *testing.T) {
		if got := canonicalOf(t, "show tailtest history"); got != "show tailtest history" {
			t.Errorf("child line = %q, want it unchanged", got)
		}
		_, err := CanonicalLine("show tailtest update 0xab since yesterday")
		if refusal := operatorError(t, err); refusal.Fix() != "show tailtest update 0xab | limit name <name>" {
			t.Errorf("fix = %q, want the group's words and the | limit usage: since is history's leaf, no group's", refusal.Fix())
		}
	})

	// The model route (local, offline, `ze <verb>`) runs the same judgment.
	t.Run("the model route claims the same words", func(t *testing.T) {
		if _, err := ValidateModelArgs(tailCommand, []string{"update", "hex", "0xab", "filter", "f1"}, nil); err != nil {
			t.Errorf("model route refused the groups' words: %v", err)
		}
		_, err := ValidateModelArgs(tailCommand, []string{"update", "0xab", "bogus", "edge1"}, nil)
		if refusal := operatorError(t, err); refusal.Fix() != "show tailtest update 0xab | limit name <name>" {
			t.Errorf("model route fix = %q, want the fix the dispatcher route gives", refusal.Fix())
		}
	})
}

// TestCanonicalLineClaimsKeywordsWithoutRegardToCase asks whether a modifier
// group's keyword, a group leaf's keyword, a choice word and a command's own
// leaf keyword typed in upper case are claimed as the lowercase word, as the
// handlers that parse them read them, and whether the binder (ValidateArgs)
// binds an upper-case keyword to its leaf as the judgment claims it.
//
// VALIDATES: item 13 of the Phase C audit (AC-10's declared grammar): `show
// policy test export UPDATE <hex>` reaches its handler, which parses its groups
// without regard to case; the judgment and the binder fold the same way, as
// command words, pipe operations and the invocation matcher already do.
// PREVENTS: a correct line refused as leftover words because the keyword was
// typed in upper case, and the judgment claiming a keyword the binder then
// reads as two positional words.
func TestCanonicalLineClaimsKeywordsWithoutRegardToCase(t *testing.T) {
	tailFixture(t)
	RegisterDefaultSelector([]string{tailCommand}, SelectByKey("name"))
	claims := ModifierClaimsOf(tailGroupCommand(t))
	withModifierClaimSource(t, func(path string) (ModifierClaims, error) {
		if path != tailCommand {
			return ModifierClaims{}, nil
		}
		return claims, nil
	})
	for _, line := range []string{
		"show tailtest UPDATE 0xab",
		"show tailtest Update HEX 0xab",
		"show tailtest TCP update 0xab",
		"show tailtest update 0xab TRACE VERBOSE",
		"show tailtest DISCARD update 0xab",
	} {
		if got := canonicalOf(t, line); got != line {
			t.Errorf("CanonicalLine(%q) = %q, want it unchanged: every word is a group's", line, got)
		}
	}
	if got := canonicalOf(t, "show tailtest UPDATE 0xab edge1"); got != "show tailtest UPDATE 0xab | limit name edge1" {
		t.Errorf("CanonicalLine = %q, want the upper-case group claimed and edge1 the selector", got)
	}

	peer, err := NewStringArg("peer", nil, nil, ArgOptions{})
	if err != nil {
		t.Fatalf("build a definition: %v", err)
	}
	defs := []ArgDef{peer}
	withArgDefSource(t, func(string) ([]ArgDef, error) { return defs, nil })
	if got := canonicalOf(t, "show tailtest PEER edge1"); got != "show tailtest PEER edge1" {
		t.Errorf("CanonicalLine = %q, want PEER claimed as the peer keyword with its value", got)
	}
	validated, err := ValidateArgs([]string{"PEER", "edge1"}, defs, nil)
	if err != nil {
		t.Fatalf("ValidateArgs refused an upper-case keyword: %v", err)
	}
	if value, found := validated.Keyed("peer"); !found || value != "edge1" {
		t.Errorf("Keyed(peer) = %q, %v; want edge1 bound by its keyword", value, found)
	}
}

// TestModifierClaimsOfReadsTheModel asks whether the claims are read from the
// command's groups as the usage line reads them, and claim nothing for a
// command without groups.
//
// VALIDATES: one declaration of a group's words, the model's (ModifierClaimsOf
// reads modifierChildren); a subcommand child and a one-of or choice wrapper
// claim no keyword of their own.
func TestModifierClaimsOfReadsTheModel(t *testing.T) {
	claims := ModifierClaimsOf(tailGroupCommand(t))
	for _, keyword := range []string{"update", "filter", "trace", "rate", "discard"} {
		if _, held := claims.groups[keyword]; !held {
			t.Errorf("group keyword %q not claimed", keyword)
		}
	}
	for _, name := range []string{"action", "proto", "history"} {
		if _, held := claims.groups[name]; held {
			t.Errorf("%q claimed as a group keyword; it is never typed as one", name)
		}
	}
	for _, word := range []string{"tcp", "udp"} {
		if _, held := claims.words[word]; !held {
			t.Errorf("choice word %q not claimed", word)
		}
	}
	if !ModifierClaimsOf(&Node{Name: "plain", WireMethod: "test:plain"}).IsEmpty() {
		t.Error("a command with no group claims a word")
	}
	if !ModifierClaimsOf(nil).IsEmpty() {
		t.Error("no command claims a word")
	}
}
