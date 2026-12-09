// Design: docs/architecture/api/process-protocol.md -- Stage 1 pipe declaration schema.
// Related: ze-plugin-engine.yang -- declare-registration pipe argument and keys.

package yang

import (
	"encoding/json"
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
