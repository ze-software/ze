// Design: docs/architecture/api/process-protocol.md -- Stage 1 pipe, protocol provider and leftover-word redirect declaration schema.
// Related: ze-plugin-engine.yang -- declare-registration pipe argument and keys, protocol-provider, command default-selector-choices and leftover-redirect.

package yang

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPluginEngineSchemaModelsPipeArgumentAndKeys verifies ze-plugin-engine.yang
// models leaf argument and leaf-list keys under declare-registration input list
// pipe with exact enum vocabulary, length, pattern, cardinality, ordering, and
// wire DTO JSON key alignment, and confirms list command does not carry the
// removed identity-key leaf.
//
// VALIDATES: spec-show-bgp-structured-tree AC-11, AC-K5 -- ze-plugin-engine.yang
// declare-registration list pipe models rpc.PipeDecl.Argument and rpc.PipeDecl.Keys,
// and list command carries no identity-key leaf.
// PREVENTS: Stage 1 IPC YANG schema drifting from rpc.PipeDecl or reintroducing
// identity-key on list command.
func TestPluginEngineSchemaModelsPipeArgumentAndKeys(t *testing.T) {
	statements, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	if err != nil {
		t.Fatal(err)
	}
	module := identitySchemaChild(t, statements, "module", "ze-plugin-engine")
	registration := identitySchemaChild(t, module.SubStatements(), "rpc", "declare-registration")
	input := identitySchemaChild(t, registration.SubStatements(), "input", "")

	pipeList := identitySchemaChild(t, input.SubStatements(), "list", "pipe")
	argLeaf := identitySchemaChild(t, pipeList.SubStatements(), "leaf", "argument")
	argType := identitySchemaChild(t, argLeaf.SubStatements(), "type", "enumeration")
	for _, wantEnum := range []string{"none", "optional", "text", "count", "fields", "path"} {
		identitySchemaChild(t, argType.SubStatements(), "enum", wantEnum)
	}

	keysList := identitySchemaChild(t, pipeList.SubStatements(), "leaf-list", "keys")
	keysType := identitySchemaChild(t, keysList.SubStatements(), "type", "string")
	identitySchemaChild(t, keysType.SubStatements(), "length", "1..64")
	identitySchemaChild(t, keysType.SubStatements(), "pattern", "[a-z][a-z0-9-]*")
	identitySchemaChild(t, keysList.SubStatements(), "max-elements", "16")
	identitySchemaChild(t, keysList.SubStatements(), "ordered-by", "user")

	// Confirm list command does not declare identity-key (AC-K5).
	commandList := identitySchemaChild(t, input.SubStatements(), "list", "command")
	for _, stmt := range commandList.SubStatements() {
		if stmt.Keyword == "leaf" && stmt.Argument == "identity-key" {
			t.Fatalf("list command must not declare leaf %q", stmt.Argument)
		}
	}

	// Verify wire JSON key alignment with rpc.PipeDecl.
	data, err := json.Marshal(rpc.PipeDecl{
		Command:     "show test",
		Name:        "limit",
		Description: "Narrow rows by key.",
		Argument:    "text",
		Keys:        []string{"peer", "prefix"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if _, present := wire[argLeaf.Argument]; !present {
		t.Fatalf("schema leaf %q absent from PipeDecl JSON %s", argLeaf.Argument, data)
	}
	rawKeys, present := wire[keysList.Argument]
	if !present {
		t.Fatalf("schema leaf-list %q absent from PipeDecl JSON %s", keysList.Argument, data)
	}
	var decodedKeys []string
	if err := json.Unmarshal(rawKeys, &decodedKeys); err != nil {
		t.Fatal(err)
	}
	if len(decodedKeys) != 2 || decodedKeys[0] != "peer" || decodedKeys[1] != "prefix" {
		t.Fatalf("decoded keys = %v, want [peer prefix]", decodedKeys)
	}

	// Verify omitempty: a plain alias omits both argument and keys.
	omitted, err := json.Marshal(rpc.PipeDecl{
		Command:   "show test",
		Name:      "brief",
		Expansion: "table",
	})
	if err != nil {
		t.Fatal(err)
	}
	var omittedWire map[string]json.RawMessage
	if err := json.Unmarshal(omitted, &omittedWire); err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{argLeaf.Argument, keysList.Argument} {
		if _, exists := omittedWire[absent]; exists {
			t.Fatalf("PipeDecl alias must omit %q from JSON: %s", absent, omitted)
		}
	}
}

// declaredTokenPattern is the pattern of every declared lowercase token.
const declaredTokenPattern = "[a-z][a-z0-9-]*"

// requireDeclaredToken asserts the leaf named name under parent is a string of
// 1 to 64 bytes matching declaredTokenPattern.
func requireDeclaredToken(t *testing.T, parent *goyang.Statement, name string) *goyang.Statement {
	t.Helper()
	leaf := identitySchemaChild(t, parent.SubStatements(), "leaf", name)
	typ := identitySchemaChild(t, leaf.SubStatements(), "type", "string")
	identitySchemaChild(t, typ.SubStatements(), "length", "1..64")
	identitySchemaChild(t, typ.SubStatements(), "pattern", declaredTokenPattern)
	return leaf
}

// requireRegisteredUnderPlugin asserts the description of node says, as list
// pipe's does, that the engine registers the member under the plugin's name
// and removes it when the plugin stops.
func requireRegisteredUnderPlugin(t *testing.T, node *goyang.Statement) {
	t.Helper()
	description := ""
	for _, statement := range node.SubStatements() {
		if statement.Keyword == "description" {
			description = strings.Join(strings.Fields(statement.Argument), " ")
		}
	}
	for _, want := range []string{"under this plugin's name", "removes it when the plugin stops"} {
		if !strings.Contains(description, want) {
			t.Errorf("%s %q description %q does not say %q", node.Keyword, node.Argument, description, want)
		}
	}
}

// requireRedirectList asserts a redirect list: user-ordered, at most
// rpc.RedirectEntriesMax entries, key and kind lowercase tokens, why mandatory
// and 1 to rpc.RedirectWhyLenMax bytes.
func requireRedirectList(t *testing.T, list *goyang.Statement) {
	t.Helper()
	identitySchemaChild(t, list.SubStatements(), "ordered-by", "user")
	identitySchemaChild(t, list.SubStatements(), "max-elements", strconv.Itoa(rpc.RedirectEntriesMax))
	requireDeclaredToken(t, list, "key")
	requireDeclaredToken(t, list, "kind")
	why := identitySchemaChild(t, list.SubStatements(), "leaf", "why")
	whyType := identitySchemaChild(t, why.SubStatements(), "type", "string")
	identitySchemaChild(t, whyType.SubStatements(), "length", "1.."+strconv.Itoa(rpc.RedirectWhyLenMax))
	identitySchemaChild(t, why.SubStatements(), "mandatory", "true")
}

// schemaDataNodeNames answers the sorted names of the data nodes directly
// under node.
func schemaDataNodeNames(node *goyang.Statement) []string {
	var names []string
	for _, statement := range node.SubStatements() {
		switch statement.Keyword {
		case "leaf", "leaf-list", "list", "container":
			names = append(names, statement.Argument)
		}
	}
	slices.Sort(names)
	return names
}

// wireMemberNames answers the sorted JSON keys of value, which MUST be a fully
// populated struct so no omitempty member is left out.
func wireMemberNames(t *testing.T, value any) []string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(wire))
	for name := range wire {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// requireSameMembers asserts the YANG node declares exactly the JSON keys the
// Go value sends.
func requireSameMembers(t *testing.T, node *goyang.Statement, value any) {
	t.Helper()
	if got, want := schemaDataNodeNames(node), wireMemberNames(t, value); !slices.Equal(got, want) {
		t.Errorf("%s %q declares %v, the Go contract sends %v", node.Keyword, node.Argument, got, want)
	}
}

// TestEngineModuleDeclaresProviderAndRedirect verifies ze-plugin-engine.yang
// declares, under rpc declare-registration, list protocol-provider beside list
// pipe with its keys, views, families and redirect, and under list command the
// default-selector-choices and leftover-redirect lists, each node carrying the
// bound its Go contract states and each list the members the Go type sends.
//
// VALIDATES: spec-show-rib-2-plugin-declaration AC-9.
// PREVENTS: the engine module drifting from rpc.ProtocolProviderDecl,
// rpc.RedirectEntryDecl or rpc.CommandDecl, or a Stage 1 member the engine
// reads that the module never declares (default-selector-choices was one).
func TestEngineModuleDeclaresProviderAndRedirect(t *testing.T) {
	statements, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	if err != nil {
		t.Fatal(err)
	}
	module := identitySchemaChild(t, statements, "module", "ze-plugin-engine")
	registration := identitySchemaChild(t, module.SubStatements(), "rpc", "declare-registration")
	input := identitySchemaChild(t, registration.SubStatements(), "input", "")
	pipeList := identitySchemaChild(t, input.SubStatements(), "list", "pipe")

	t.Run("protocol-provider", func(t *testing.T) {
		provider := identitySchemaChild(t, input.SubStatements(), "list", "protocol-provider")
		identitySchemaChild(t, provider.SubStatements(), "key", "command protocol")
		identitySchemaChild(t, provider.SubStatements(), "max-elements", strconv.Itoa(rpc.ProtocolProvidersMax))
		requireRegisteredUnderPlugin(t, provider)
		requireDeclaredToken(t, provider, "protocol")
		identitySchemaChild(t, provider.SubStatements(), "leaf", "command")
		hidden := identitySchemaChild(t, provider.SubStatements(), "leaf", "hidden-command")
		identitySchemaChild(t, hidden.SubStatements(), "mandatory", "true")

		keys := identitySchemaChild(t, provider.SubStatements(), "list", "keys")
		identitySchemaChild(t, keys.SubStatements(), "max-elements", strconv.Itoa(rpc.ProviderKeysMax))
		requireDeclaredToken(t, keys, "key")
		kind := requireDeclaredToken(t, keys, "kind")
		identitySchemaChild(t, kind.SubStatements(), "mandatory", "true")

		views := identitySchemaChild(t, provider.SubStatements(), "list", "views")
		identitySchemaChild(t, views.SubStatements(), "max-elements", strconv.Itoa(rpc.ProviderViewsMax))
		requireDeclaredToken(t, views, "name")
		argument := identitySchemaChild(t, views.SubStatements(), "leaf", "argument")
		argumentType := identitySchemaChild(t, argument.SubStatements(), "type", "enumeration")
		for _, argumentKind := range []string{"none", "optional", "text", "count", "fields", "path"} {
			identitySchemaChild(t, argumentType.SubStatements(), "enum", argumentKind)
		}

		families := identitySchemaChild(t, provider.SubStatements(), "leaf-list", "families")
		identitySchemaChild(t, families.SubStatements(), "max-elements", strconv.Itoa(rpc.ProviderFamiliesMax))
		familyType := identitySchemaChild(t, families.SubStatements(), "type", "string")
		identitySchemaChild(t, familyType.SubStatements(), "length", "1..64")

		redirect := identitySchemaChild(t, provider.SubStatements(), "list", "redirect")
		requireRedirectList(t, redirect)

		full := rpc.ProtocolProviderDecl{
			Command: "show rib", Protocol: "acme", HiddenCommand: "request acme rib",
			Keys:     []rpc.KeyValueDecl{{Key: "peer-id", Kind: "unsigned-id"}},
			Views:    []rpc.ProviderViewDecl{{Name: "received", Description: "Routes as received.", Argument: "none", ReplacesAnswer: true}},
			Families: []string{"ipv4/unicast"},
			Redirect: []rpc.RedirectEntryDecl{{Key: "peer-id", Kind: "unsigned-id", Why: "a peer is named by its id"}},
		}
		requireSameMembers(t, provider, full)
		requireSameMembers(t, keys, full.Keys[0])
		requireSameMembers(t, views, full.Views[0])
		requireSameMembers(t, redirect, full.Redirect[0])

		// The module names a top-level declaration list by one entry and the
		// wire by the member, its plural: list pipe is the member pipes,
		// list command is commands. The provider list follows the same rule,
		// and the pipe pair proves the rule this check relies on.
		pipeMembers := wireMemberNames(t, rpc.DeclareRegistrationInput{Pipes: []rpc.PipeDecl{{Command: "show x", Name: "brief", Expansion: "table"}}})
		if want := []string{pipeList.Argument + "s"}; !slices.Equal(pipeMembers, want) {
			t.Fatalf("list %q is sent as %v, want %v: the singular-list, plural-member rule no longer holds", pipeList.Argument, pipeMembers, want)
		}
		inputMembers := wireMemberNames(t, rpc.DeclareRegistrationInput{ProtocolProviders: []rpc.ProtocolProviderDecl{full}})
		if want := []string{provider.Argument + "s"}; !slices.Equal(inputMembers, want) {
			t.Errorf("list %q is sent as %v, want %v", provider.Argument, inputMembers, want)
		}
	})

	t.Run("command", func(t *testing.T) {
		command := identitySchemaChild(t, input.SubStatements(), "list", "command")

		choices := identitySchemaChild(t, command.SubStatements(), "list", "default-selector-choices")
		identitySchemaChild(t, choices.SubStatements(), "key", "key")
		identitySchemaChild(t, choices.SubStatements(), "ordered-by", "user")
		identitySchemaChild(t, choices.SubStatements(), "max-elements", "16")
		requireRegisteredUnderPlugin(t, choices)
		requireDeclaredToken(t, choices, "key")
		requireDeclaredToken(t, choices, "kind")
		requireSameMembers(t, choices, rpc.SelectorChoiceDecl{Key: "prefix", Kind: "ip-prefix-fragment"})

		leftover := identitySchemaChild(t, command.SubStatements(), "list", "leftover-redirect")
		requireRegisteredUnderPlugin(t, leftover)
		requireRedirectList(t, leftover)
		requireSameMembers(t, leftover, rpc.RedirectEntryDecl{Key: "prefix", Kind: "ip-prefix", Why: "a prefix is narrowed"})

		commandMembers := wireMemberNames(t, rpc.CommandDecl{
			Name:                   "show x",
			DefaultSelectorChoices: []rpc.SelectorChoiceDecl{{Key: "prefix"}},
			LeftoverRedirect:       []rpc.RedirectEntryDecl{{Key: "prefix", Why: "a prefix is narrowed"}},
		})
		for _, member := range []string{choices.Argument, leftover.Argument} {
			if !slices.Contains(commandMembers, member) {
				t.Errorf("CommandDecl sends %v, without the member %q the module declares", commandMembers, member)
			}
		}
	})
}
