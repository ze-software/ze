package rpc

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// declarationRefusal decodes params for the plugin "acme" and answers the
// operator error the decoder refused it with, failing the test when it
// accepted it or refused it with another kind of error.
func declarationRefusal(t *testing.T, params string) *opererr.Error {
	t.Helper()
	_, err := DecodeDeclaration("acme", []byte(params))
	if err == nil {
		t.Fatalf("the declaration was accepted: %s", params)
	}
	refusal, operator := errors.AsType[*opererr.Error](err)
	if !operator {
		t.Fatalf("the refusal is no operator error: %v", err)
	}
	return refusal
}

// TestDecodeDeclarationRefusesAnUnknownKey: a key ze does not know, at the top
// of the declaration or inside an object it defines, is refused and named.
// Method: decode a versioned declaration with an unknown key at each depth.
//
// VALIDATES: the refusal names the plugin, carries the key the plugin sent as
// its evidence, and names where the keys are documented. A former key
// ("schema", the one module before the "schemas" list) gets this same
// refusal: no former key keeps a refusal of its own (the 2026-12-13 row of
// docs/architecture/api/commands.md).
// PREVENTS: a misspelled key, or one this ze does not have, dropped while the
// plugin starts without what it declared.
func TestDecodeDeclarationRefusesAnUnknownKey(t *testing.T) {
	cases := []struct {
		name   string
		params string
		key    string
	}{
		{"top level", `{"protocol-version":1,"shade":"blue"}`, `"shade"`},
		// A plugin that asks for one copy for each network instance is refused
		// until Ze can start one. MUTATION: a field of DeclareRegistrationInput
		// with the key per-instance turns this case red. The commit that adds
		// the field replaces the case.
		{"one copy for each network instance", `{"protocol-version":1,"per-instance":true}`, `"per-instance"`},
		{"former top-level key", `{"protocol-version":1,"schema":{"module":"acme-conf","yang-text":"module acme-conf {}"}}`, `"schema"`},
		{"inside a module entry", `{"protocol-version":1,"schemas":[{"module":"acme-conf","yang":"module acme-conf {}"}]}`, `"yang"`},
		{"inside a command", `{"protocol-version":1,"commands":[{"name":"show acme","shade":"blue"}]}`, `"shade"`},
		{"further roots of a config operation", `{"protocol-version":1,"config-operations":[{"root":"acme","decompose":true,"further":["network"]}]}`, `"further"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			refusal := declarationRefusal(t, tc.params)
			if want := `plugin "acme" sent a Stage 1 declaration that carries a key ze does not know`; refusal.Problem() != want {
				t.Fatalf("problem = %q, want %q", refusal.Problem(), want)
			}
			if !strings.Contains(refusal.Error(), "unknown field "+tc.key) {
				t.Fatalf("the refusal does not name the key %s:\n%s", tc.key, refusal.Error())
			}
			if !strings.Contains(refusal.Fix(), protocolPage) || !strings.Contains(refusal.Fix(), DeclarationSection) {
				t.Fatalf("fix does not name the page of the keys: %q", refusal.Fix())
			}
		})
	}
}

// VALIDATES: a command entry that carries a key the declaration no longer
// has (help, short-help, description, hidden, args), on a later command and
// with an empty, false or null value, gets the ordinary unknown-key refusal,
// which names the key and the page that lists the keys: no former key keeps a
// refusal of its own (the 2026-12-13 row of docs/architecture/api/commands.md).
// PREVENTS: an empty value or a second key letting an unknown key through.
func TestDecodeDeclarationRefusesFormerCommandKeys(t *testing.T) {
	for _, tc := range []struct {
		field, key string
	}{
		{`"short-help":"Show acme."`, "short-help"},
		{`"description":"One row per widget."`, "description"},
		{`"hidden":false`, "hidden"},
		{`"args":[]`, "args"},
		{`"help":"Show acme."`, "help"},
		{`"help":""`, "help"},
		{`"help":null`, "help"},
		{`"short-help":"Show acme.","help":""`, "short-help"},
	} {
		params := `{"protocol-version":1,"commands":[{"name":"show first"},{"name":"show acme",` + tc.field + `}]}`
		refusal := declarationRefusal(t, params)
		if want := `plugin "acme" sent a Stage 1 declaration that carries a key ze does not know`; refusal.Problem() != want {
			t.Errorf("%s: problem %q, want %q", tc.field, refusal.Problem(), want)
		}
		if want := `unknown field "` + tc.key + `"`; !strings.Contains(refusal.Error(), want) {
			t.Errorf("%s: the refusal does not name the key, want %q in:\n%s", tc.field, want, refusal.Error())
		}
		for _, want := range []string{protocolPage, DeclarationSection} {
			if !strings.Contains(refusal.Fix(), want) {
				t.Errorf("%s: fix %q omits %q", tc.field, refusal.Fix(), want)
			}
		}
	}
}

// TestDecodeDeclarationReadsWhatItKnows: the decoder accepts a declaration of
// known keys, places a decode error for its caller, and leaves a declaration
// with no protocol version to the version refusal. Method: decode one of each.
//
// VALIDATES: the permitted survivors of the strict read: every known key at
// every depth, and the text-era declaration whose one refusal is the version
// (D-2). JSON that is no declaration is a decode error, not an operator error.
// PREVENTS: the strict read refusing what the SDK writes, and a text-era
// plugin getting a key refusal in place of the version refusal.
func TestDecodeDeclarationReadsWhatItKnows(t *testing.T) {
	declaration, err := DecodeDeclaration("acme",
		[]byte(`{"protocol-version":1,"schemas":[{"module":"acme-conf","namespace":"urn:acme","yang-text":"module acme-conf {}"}],`+
			`"commands":[{"name":"show acme","completable":true}]}`))
	if err != nil {
		t.Fatalf("a declaration of known keys was refused: %v", err)
	}
	if len(declaration.Schemas) != 1 || declaration.Schemas[0].Module != "acme-conf" || len(declaration.Commands) != 1 || !declaration.Commands[0].Completable {
		t.Fatalf("decoded %+v", declaration)
	}

	textEra, err := DecodeDeclaration("acme", []byte(`{"filters":[{"name":"legacy","attributes":["as-path"]}]}`))
	if err != nil {
		t.Fatalf("a declaration with no protocol version was refused before the version check: %v", err)
	}
	if textEra.ProtocolVersion != 0 || len(textEra.Filters) != 1 {
		t.Fatalf("decoded %+v", textEra)
	}
	if _, versionErr := NegotiateProtocolVersion("acme", textEra.ProtocolVersion); versionErr == nil {
		t.Fatal("the version check accepted the declaration the decoder left to it")
	}

	for _, broken := range []string{`{"protocol-version":`, `{"protocol-version":1} {}`, `{"protocol-version":"one"}`} {
		_, err := DecodeDeclaration("acme", []byte(broken))
		if err == nil {
			t.Fatalf("JSON that is no declaration was accepted: %s", broken)
		}
		if _, operator := errors.AsType[*opererr.Error](err); operator {
			t.Fatalf("a decode error came back as an operator error for %s: %v", broken, err)
		}
	}
}
