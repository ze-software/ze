// Design: docs/architecture/api/process-protocol.md -- Stage 1 command example schema.
// Related: ze-plugin-engine.yang -- declare-registration command examples list.

package yang

import (
	"encoding/json"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPluginEngineSchemaModelsCommandExamples verifies ze-plugin-engine.yang
// models list examples under declare-registration input list command with exact
// key, ordering, cardinality, mandatory flags, length bounds, and wire DTO JSON
// key alignment.
//
// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- ze-plugin-engine.yang
// declare-registration list command list examples matches
// rpc.CommandDecl.Examples and rpc.CommandExampleDecl.
// PREVENTS: Stage 1 IPC YANG schema drifting from the Go wire contract.
func TestPluginEngineSchemaModelsCommandExamples(t *testing.T) {
	statements, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	if err != nil {
		t.Fatal(err)
	}
	module := identitySchemaChild(t, statements, "module", "ze-plugin-engine")
	registration := identitySchemaChild(t, module.SubStatements(), "rpc", "declare-registration")
	input := identitySchemaChild(t, registration.SubStatements(), "input", "")
	commandList := identitySchemaChild(t, input.SubStatements(), "list", "command")
	examplesList := identitySchemaChild(t, commandList.SubStatements(), "list", "examples")

	identitySchemaChild(t, examplesList.SubStatements(), "key", "command")
	identitySchemaChild(t, examplesList.SubStatements(), "ordered-by", "user")
	identitySchemaChild(t, examplesList.SubStatements(), "max-elements", "16")

	cmdLeaf := identitySchemaChild(t, examplesList.SubStatements(), "leaf", "command")
	cmdType := identitySchemaChild(t, cmdLeaf.SubStatements(), "type", "string")
	identitySchemaChild(t, cmdType.SubStatements(), "length", "1..512")
	identitySchemaChild(t, cmdLeaf.SubStatements(), "mandatory", "true")

	sumLeaf := identitySchemaChild(t, examplesList.SubStatements(), "leaf", "summary")
	sumType := identitySchemaChild(t, sumLeaf.SubStatements(), "type", "string")
	identitySchemaChild(t, sumType.SubStatements(), "length", "1..512")
	identitySchemaChild(t, sumLeaf.SubStatements(), "mandatory", "true")

	data, err := json.Marshal(rpc.CommandDecl{
		Name: "show test",
		Examples: []rpc.CommandExampleDecl{{
			Command: "show test | json",
			Summary: "Show test output as JSON.",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var cmdWire map[string]json.RawMessage
	if err := json.Unmarshal(data, &cmdWire); err != nil {
		t.Fatal(err)
	}
	rawExamples, ok := cmdWire[examplesList.Argument]
	if !ok {
		t.Fatalf("schema key %q absent from CommandDecl JSON %s", examplesList.Argument, data)
	}
	var examplesWire []map[string]json.RawMessage
	if err := json.Unmarshal(rawExamples, &examplesWire); err != nil {
		t.Fatal(err)
	}
	if len(examplesWire) != 1 {
		t.Fatalf("decoded %d examples, want 1", len(examplesWire))
	}
	for _, leaf := range []*goyang.Statement{cmdLeaf, sumLeaf} {
		if _, present := examplesWire[0][leaf.Argument]; !present {
			t.Fatalf("schema leaf %q absent from CommandExampleDecl JSON %s", leaf.Argument, rawExamples)
		}
	}

	// Verify omitempty: empty Examples omits the JSON key cleanly.
	omitted, err := json.Marshal(rpc.CommandDecl{Name: "show plain"})
	if err != nil {
		t.Fatal(err)
	}
	var omittedWire map[string]json.RawMessage
	if err := json.Unmarshal(omitted, &omittedWire); err != nil {
		t.Fatal(err)
	}
	if _, present := omittedWire[examplesList.Argument]; present {
		t.Fatalf("CommandDecl with no Examples must omit %q from JSON: %s", examplesList.Argument, omitted)
	}
}
