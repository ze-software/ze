package rpc

import (
	"strings"
	"testing"
)

// limitPipe is a keyed `| limit` entry of show x typing prefix and asn.
func limitPipe() PipeDecl {
	return PipeDecl{
		Command: "show x", Name: "limit", Argument: "text",
		Keys:      []string{"prefix", "asn"},
		KeyValues: []KeyValueDecl{{Key: "prefix", Kind: "ip-prefix"}, {Key: "asn", Kind: "as-number"}},
	}
}

// VALIDATES: the Stage 1 per-command members are judged from the message
// alone, and each refusal names its member and the offending value (AC-9,
// AC-11).
// PREVENTS: a default selector, a retired spelling or a key kind that the
// dispatcher could never apply reaching the registries.
func TestValidateCommandDeclarationsRefusals(t *testing.T) {
	cases := []struct {
		name     string
		commands []CommandDecl
		pipes    []PipeDecl
		want     string
	}{
		{
			name:  "key-values without keys",
			pipes: []PipeDecl{{Command: "show x", Name: "limit", Argument: "text", KeyValues: []KeyValueDecl{{Key: "prefix", Kind: "ip-prefix"}}}},
			want:  "declares key-values but no keys",
		},
		{
			name: "key-values names an undeclared key",
			pipes: []PipeDecl{{Command: "show x", Name: "limit", Argument: "text", Keys: []string{"prefix"},
				KeyValues: []KeyValueDecl{{Key: "peer", Kind: "name"}}}},
			want: `names key "peer", which its keys do not declare`,
		},
		{
			name: "key-values leaves a key untyped",
			pipes: []PipeDecl{{Command: "show x", Name: "limit", Argument: "text", Keys: []string{"prefix", "asn"},
				KeyValues: []KeyValueDecl{{Key: "prefix", Kind: "ip-prefix"}}}},
			want: `leaves key "asn" without a kind`,
		},
		{
			name: "key-values names a malformed kind",
			pipes: []PipeDecl{{Command: "show x", Name: "limit", Argument: "text", Keys: []string{"prefix"},
				KeyValues: []KeyValueDecl{{Key: "prefix", Kind: "IP Prefix"}}}},
			want: "the kind",
		},
		{
			name:     "default-selector on a command with no limit keys",
			commands: []CommandDecl{{Name: "show y", DefaultSelector: "name"}},
			want:     "declares no keys",
		},
		{
			name:     "default-selector naming an undeclared key",
			commands: []CommandDecl{{Name: "show x", DefaultSelector: "peer"}},
			pipes:    []PipeDecl{limitPipe()},
			want:     `default-selector "peer" names neither a key`,
		},
		{
			name: "retired spelling starting with any-word",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "* roa", Why: "retired", Replacement: "show x"}}}},
			pipes: []PipeDecl{limitPipe()},
			want:  "starts with *",
		},
		{
			name: "retired spelling with a malformed placeholder",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "roa <prefix", Why: "retired", Replacement: "show x"}}}},
			pipes: []PipeDecl{limitPipe()},
			want:  "a placeholder is written <name>",
		},
		{
			name: "two patterns of one shape",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "roa <p>", Why: "retired", Replacement: "show x | limit prefix <p>"},
				{Pattern: "roa <q>", Why: "retired", Replacement: "show x | limit prefix <q>"}}}},
			pipes: []PipeDecl{limitPipe()},
			want:  `has the shape "roa <prefix>"`,
		},
		{
			name: "placeholder not placed in a limit value",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "roa <p>", Why: "retired", Replacement: "show x <p>"}}}},
			pipes: []PipeDecl{limitPipe()},
			want:  "is not placed in the value of a | limit key",
		},
		{
			name: "placeholder bound to an undeclared key",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "roa <p>", Why: "retired", Replacement: "show x | limit peer <p>"}}}},
			pipes: []PipeDecl{limitPipe()},
			want:  "which the command's | limit operation does not declare",
		},
		{
			name: "placeholder bound to a key with no kind",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "roa <p>", Why: "retired", Replacement: "show x | limit prefix <p>"}}}},
			pipes: []PipeDecl{{Command: "show x", Name: "limit", Argument: "text", Keys: []string{"prefix"}}},
			want:  "declares no value kind in key-values",
		},
		{
			name: "empty why",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "roa", Why: " ", Replacement: "show x"}}}},
			want: "why is empty",
		},
		{
			name: "replacement with a control character",
			commands: []CommandDecl{{Name: "show x", RetiredSpellings: []RetiredSpellingDecl{
				{Pattern: "roa", Why: "retired", Replacement: "show x\n| roas"}}}},
			want: "replacement holds a control character",
		},
		{
			name: "default-selector-choices beside default-selector",
			commands: []CommandDecl{{Name: "show x", DefaultSelector: "prefix",
				DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}, {Key: "asn"}}}},
			pipes: []PipeDecl{limitPipe()},
			want:  `default-selector-choices beside default-selector "prefix"`,
		},
		{
			name:     "default-selector-choices on a command with no limit keys",
			commands: []CommandDecl{{Name: "show y", DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}, {Key: "asn"}}}},
			want:     "declares no keys",
		},
		{
			name:     "default-selector-choices of one key",
			commands: []CommandDecl{{Name: "show x", DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}}}},
			pipes:    []PipeDecl{limitPipe()},
			want:     "names one key; a selector of one key is default-selector",
		},
		{
			name:     "default-selector-choices naming an undeclared key",
			commands: []CommandDecl{{Name: "show x", DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}, {Key: "peer"}}}},
			pipes:    []PipeDecl{limitPipe()},
			want:     `names key "peer", which the command's | limit operation does not declare`,
		},
		{
			name:     "default-selector-choices naming a key twice",
			commands: []CommandDecl{{Name: "show x", DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}, {Key: "PREFIX"}}}},
			pipes:    []PipeDecl{limitPipe()},
			want:     `names key "PREFIX" twice`,
		},
		{
			name:     "default-selector-choices naming an untyped key",
			commands: []CommandDecl{{Name: "show x", DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}, {Key: "asn"}}}},
			pipes:    []PipeDecl{{Command: "show x", Name: "limit", Argument: "text", Keys: []string{"prefix", "asn"}}},
			want:     "which declares no value kind in key-values",
		},
		{
			name: "default-selector-choices with a malformed kind",
			commands: []CommandDecl{{Name: "show x", DefaultSelectorChoices: []SelectorChoiceDecl{
				{Key: "prefix", Kind: "IP Fragment"}, {Key: "asn"}}}},
			pipes: []PipeDecl{limitPipe()},
			want:  `gives key prefix the kind "IP Fragment", which is not a lowercase token`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCommandDeclarations(tc.commands, tc.pipes)
			if err == nil {
				t.Fatalf("accepted; want a refusal holding %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("refusal %q does not hold %q", err.Error(), tc.want)
			}
		})
	}
}

// VALIDATES: a well-formed declaration passes, and a keyed `| limit` entry
// with no key-values and a command with no default selector stay accepted
// until every in-tree plugin types its keys.
// PREVENTS: the Stage 1 check refusing a declaration the dispatcher can apply.
func TestValidateCommandDeclarationsAccepts(t *testing.T) {
	commands := []CommandDecl{{
		Name:            "show x",
		DefaultSelector: "prefix",
		RetiredSpellings: []RetiredSpellingDecl{
			{Pattern: "roa", Why: "roa is a view now", Replacement: "show x | roas"},
			{Pattern: "roa <prefix>", Why: "roa is a view now", Replacement: "show x | roas | limit prefix <prefix>"},
			{Pattern: "roa <asn>", Why: "roa is a view now", Replacement: "show x | roas | limit asn <asn>"},
			{Pattern: "roa *", Why: "roa is a view now", Replacement: "show x | roas | limit prefix <pfx>"},
			{Pattern: "first", Why: "retired", Replacement: "show x | first 10"},
		},
	}, {Name: "show y"}}
	pipes := []PipeDecl{limitPipe(), {Command: "show y", Name: "limit", Argument: "text", Keys: []string{"name"}}}
	if err := ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("refused a valid declaration: %v", err)
	}
	commands[0].DefaultSelector = DefaultSelectorFirst
	if err := ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("refused default-selector first: %v", err)
	}
	commands[0].DefaultSelector = ""
	commands[0].DefaultSelectorChoices = []SelectorChoiceDecl{{Key: "asn"}, {Key: "prefix", Kind: "ip-prefix-fragment"}}
	if err := ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("refused default-selector-choices: %v", err)
	}
}

// VALIDATES: DeclaresDefaultSelector answers true for each form a default
// selector takes, a key, first and choices, and false for none.
// PREVENTS: a plugin that reads its own positional words for a command whose
// selector is declared as choices, because its predicate read one member.
func TestCommandDeclDeclaresDefaultSelector(t *testing.T) {
	cases := []struct {
		decl CommandDecl
		want bool
	}{
		{CommandDecl{Name: "show x"}, false},
		{CommandDecl{Name: "show x", DefaultSelector: "prefix"}, true},
		{CommandDecl{Name: "show x", DefaultSelector: DefaultSelectorFirst}, true},
		{CommandDecl{Name: "show x", DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}, {Key: "asn"}}}, true},
	}
	for _, tc := range cases {
		if got := tc.decl.DeclaresDefaultSelector(); got != tc.want {
			t.Errorf("%+v: DeclaresDefaultSelector = %v, want %v", tc.decl, got, tc.want)
		}
	}
}

// VALIDATES: a parsed pattern's shape names each typed placeholder by the key
// it binds, and Fill places the matched words in the bound value, judged and
// replaced by the canonical answer; angle text naming no placeholder is
// printed as written (AC-11).
// PREVENTS: `<afi> <safi>` filling anything but the joined `<afi>/<safi>`
// value, or a refused word reaching the fix.
func TestRetiredFormFill(t *testing.T) {
	form, err := ParseRetiredSpelling("family <afi> <safi>", "show bgp | limit family <afi>/<safi>")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if form.Shape != "family <family> <family>" {
		t.Fatalf("shape %q, want %q", form.Shape, "family <family> <family>")
	}
	tail := []string{"FAMILY", "IPv6", "Multicast"}
	if !form.LiteralsMatch(tail) {
		t.Fatalf("literal family did not match %v", tail)
	}
	if form.LiteralsMatch([]string{"family", "ipv6"}) {
		t.Fatal("a shorter tail matched")
	}
	var judged string
	fix, _, ok := form.Fill(tail, func(key, value string) (string, bool) {
		judged = key + "=" + value
		return strings.ToLower(value), true
	})
	if !ok || fix != "show bgp | limit family ipv6/multicast" {
		t.Fatalf("fill = %q, %v", fix, ok)
	}
	if judged != "family=IPv6/Multicast" {
		t.Fatalf("judged %q, want the joined value", judged)
	}
	_, refused, ok := form.Fill(tail, func(string, string) (string, bool) { return "", false })
	if ok || refused != "family" {
		t.Fatalf("refused fill = %q, %v", refused, ok)
	}

	usage, err := ParseRetiredSpelling("family * *", "show bgp | limit family <afi/safi>")
	if err != nil {
		t.Fatalf("parse usage: %v", err)
	}
	fix, _, ok = usage.Fill([]string{"family", "ipv4", "foo"}, func(string, string) (string, bool) {
		t.Fatal("usage text was judged")
		return "", false
	})
	if !ok || fix != "show bgp | limit family <afi/safi>" {
		t.Fatalf("usage fill = %q, %v", fix, ok)
	}
}
