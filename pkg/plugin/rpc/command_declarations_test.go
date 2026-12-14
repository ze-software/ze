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
// PREVENTS: a default selector or a key kind that the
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
