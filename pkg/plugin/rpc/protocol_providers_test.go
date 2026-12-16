// Design: docs/architecture/api/process-protocol.md — Stage 1 per-command declarations (protocol providers, leftover-word redirect)
// Related: protocol_providers.go — ValidateRedirectBounds and the bounds it checks
// Related: command_declarations.go — validateLeftoverRedirect

package rpc

import (
	"encoding/json"
	"strings"
	"testing"
)

// redirectCommand is show x with choices over its typed `| limit` keys and a
// redirect of three entries: a key and a kind, a key alone, and a kind alone
// naming no key.
func redirectCommand(redirect ...RedirectEntryDecl) []CommandDecl {
	return []CommandDecl{{
		Name:                   "show x",
		DefaultSelectorChoices: []SelectorChoiceDecl{{Key: "prefix"}, {Key: "asn"}},
		LeftoverRedirect:       redirect,
	}}
}

// validRedirect is the three entry shapes a redirect may hold, each with a why.
func validRedirect() []RedirectEntryDecl {
	return []RedirectEntryDecl{
		{Key: "asn", Kind: "as-number", Why: "an AS number selects the routes of the peers in that AS"},
		{Key: "prefix", Why: "a prefix is narrowed by | limit prefix"},
		{Kind: "ip-address", Why: "an address is typed as the command's own selector"},
	}
}

// VALIDATES: spec-show-rib-2-plugin-declaration AC-1 and AC-2 (the
// message-only part): a command's leftover-redirect of the three entry shapes,
// at the 16-entry and 512-byte bounds, passes ValidateCommandDeclarations; 17
// entries, an empty or 513-byte why, a why holding a control character, and a
// key the command's `| limit` operation does not declare are each refused,
// naming the command, the member and the entry.
// PREVENTS: an unbounded or terminal-corrupting why reaching the registry
// from a connection, or a redirect naming a key no operator can type.
func TestValidateCommandDeclarationsLeftoverRedirect(t *testing.T) {
	pipes := []PipeDecl{limitPipe()}
	if err := ValidateCommandDeclarations(redirectCommand(validRedirect()...), pipes); err != nil {
		t.Fatalf("refused a well-formed redirect: %v", err)
	}

	atBounds := make([]RedirectEntryDecl, 0, RedirectEntriesMax)
	atBounds = append(atBounds, RedirectEntryDecl{Key: "asn", Why: strings.Repeat("w", RedirectWhyLenMax)})
	for range RedirectEntriesMax - 1 {
		atBounds = append(atBounds, RedirectEntryDecl{Kind: "ip-address", Why: "a kind alone"})
	}
	if err := ValidateCommandDeclarations(redirectCommand(atBounds...), pipes); err != nil {
		t.Fatalf("refused a redirect of 16 entries with a 512-byte why: %v", err)
	}

	tooMany := append(append([]RedirectEntryDecl(nil), atBounds...), RedirectEntryDecl{Kind: "ip-address", Why: "one too many"})
	cases := []struct {
		name     string
		redirect []RedirectEntryDecl
		want     string
	}{
		{name: "17 entries", redirect: tooMany, want: "holds 17 entries, above the bound of 16"},
		{name: "empty why", redirect: []RedirectEntryDecl{{Key: "asn"}}, want: "entry 1 gives no why"},
		{
			name:     "513-byte why",
			redirect: []RedirectEntryDecl{{Key: "asn", Why: "ok"}, {Key: "prefix", Why: strings.Repeat("w", RedirectWhyLenMax+1)}},
			want:     "entry 2 gives a why of 513 bytes, above the bound of 512",
		},
		{
			name:     "control character in why",
			redirect: []RedirectEntryDecl{{Key: "asn", Why: "line one\nline two"}},
			want:     "entry 1 gives a why holding a control character at byte 8",
		},
		{
			name:     "delete character in why",
			redirect: []RedirectEntryDecl{{Key: "asn", Why: "bell\x7f"}},
			want:     "entry 1 gives a why holding a control character at byte 4",
		},
		{
			name:     "key the limit operation does not declare",
			redirect: []RedirectEntryDecl{{Key: "asn", Why: "ok"}, {Key: "peer", Why: "a peer is named"}},
			want:     `entry 2 names key "peer", which the command's | limit operation does not declare`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCommandDeclarations(redirectCommand(tc.redirect...), pipes)
			if err == nil {
				t.Fatal("accepted the redirect")
			}
			for _, want := range []string{`command "show x" leftover-redirect `, tc.want} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q does not hold %q", err.Error(), want)
				}
			}
		})
	}

	t.Run("a key on a command with no limit operation", func(t *testing.T) {
		commands := []CommandDecl{{Name: "show y", LeftoverRedirect: []RedirectEntryDecl{{Key: "asn", Why: "ok"}}}}
		err := ValidateCommandDeclarations(commands, nil)
		if err == nil {
			t.Fatal("accepted a redirect key on a command whose | limit declares no keys")
		}
		if !strings.Contains(err.Error(), `names key "asn", which the command's | limit operation does not declare`) {
			t.Errorf("refusal %q does not name the key", err.Error())
		}
	})
}

// VALIDATES: spec-show-rib-2-plugin-declaration AC-1: the Stage 1 provider and
// redirect members cross the wire under their kebab-case keys, an entry with a
// kind alone keeps no key, and a decoded declaration holds every entry in its
// declared order.
// PREVENTS: a member the engine module declares under one key and the Go
// contract sends under another, or a redirect reordered on the wire.
func TestProtocolProviderDeclarationWire(t *testing.T) {
	input := DeclareRegistrationInput{
		ProtocolVersion: ProtocolVersion,
		Commands:        redirectCommand(validRedirect()...),
		ProtocolProviders: []ProtocolProviderDecl{{
			Command: "show rib", Protocol: "acme", HiddenCommand: "request acme rib",
			Keys:     []KeyValueDecl{{Key: "peer-id", Kind: "unsigned-id"}},
			Views:    []ProviderViewDecl{{Name: "received", Description: "Routes as received.", Argument: "none"}},
			Families: []string{"ipv4/unicast"},
			Redirect: validRedirect(),
		}},
	}
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"protocol-providers":[{"command":"show rib","protocol":"acme","hidden-command":"request acme rib"`,
		`"keys":[{"key":"peer-id","kind":"unsigned-id"}]`,
		`"views":[{"name":"received","description":"Routes as received.","argument":"none"}]`,
		`"families":["ipv4/unicast"]`,
		`"redirect":[{"key":"asn","kind":"as-number","why":`,
		`"leftover-redirect":[{"key":"asn","kind":"as-number","why":`,
		`{"kind":"ip-address","why":"an address is typed as the command's own selector"}`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("wire %s does not hold %s", data, want)
		}
	}

	var decoded DeclareRegistrationInput
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.ProtocolProviders) != 1 {
		t.Fatalf("decoded %d providers, want 1", len(decoded.ProtocolProviders))
	}
	for name, got := range map[string][]RedirectEntryDecl{
		"provider redirect":         decoded.ProtocolProviders[0].Redirect,
		"command leftover-redirect": decoded.Commands[0].LeftoverRedirect,
	} {
		want := validRedirect()
		if len(got) != len(want) {
			t.Fatalf("%s decoded %d entries, want %d", name, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s entry %d = %+v, want %+v", name, i+1, got[i], want[i])
			}
		}
	}
}
