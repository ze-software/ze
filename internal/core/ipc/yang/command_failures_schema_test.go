// Design: docs/architecture/api/process-protocol.md -- Stage 1 command failure schema.
// Related: ze-plugin-engine.yang -- declare-registration command failures list.
package yang

import (
	"encoding/json"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestDeclareRegistrationCommandModelsFailuresList verifies ze-plugin-engine.yang
// models list failures under declare-registration input list command with exact
// cardinality, ordering, mandatory flags, and wire DTO key alignment.
//
// VALIDATES: ze-plugin-engine.yang declare-registration list command list failures
// matches rpc.CommandDecl.Failures and rpc.CommandFailureDecl.
// PREVENTS: Stage 1 IPC YANG schema drifting from the Go wire contract.
func TestDeclareRegistrationCommandModelsFailuresList(t *testing.T) {
	statements, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	if err != nil {
		t.Fatal(err)
	}
	module := identitySchemaChild(t, statements, "module", "ze-plugin-engine")
	registration := identitySchemaChild(t, module.SubStatements(), "rpc", "declare-registration")
	input := identitySchemaChild(t, registration.SubStatements(), "input", "")
	commandList := identitySchemaChild(t, input.SubStatements(), "list", "command")
	failuresList := identitySchemaChild(t, commandList.SubStatements(), "list", "failures")

	identitySchemaChild(t, failuresList.SubStatements(), "ordered-by", "user")
	identitySchemaChild(t, failuresList.SubStatements(), "max-elements", "64")

	msgLeaf := identitySchemaChild(t, failuresList.SubStatements(), "leaf", "message")
	msgType := identitySchemaChild(t, msgLeaf.SubStatements(), "type", "string")
	identitySchemaChild(t, msgType.SubStatements(), "length", "1..512")
	identitySchemaChild(t, msgLeaf.SubStatements(), "mandatory", "true")

	whyLeaf := identitySchemaChild(t, failuresList.SubStatements(), "leaf", "why")
	whyType := identitySchemaChild(t, whyLeaf.SubStatements(), "type", "string")
	identitySchemaChild(t, whyType.SubStatements(), "length", "1..512")
	for _, stmt := range whyLeaf.SubStatements() {
		if stmt.Keyword == "mandatory" && stmt.Argument == "true" {
			t.Fatal("leaf why must be optional, not mandatory")
		}
	}

	fixLeaf := identitySchemaChild(t, failuresList.SubStatements(), "leaf", "fix")
	fixType := identitySchemaChild(t, fixLeaf.SubStatements(), "type", "string")
	identitySchemaChild(t, fixType.SubStatements(), "length", "1..512")
	identitySchemaChild(t, fixLeaf.SubStatements(), "mandatory", "true")

	data, err := json.Marshal(rpc.CommandDecl{
		Name: "show test",
		Failures: []rpc.CommandFailureDecl{{
			Message: "test failed",
			Why:     "because test",
			Fix:     "ze show test",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var cmdWire map[string]json.RawMessage
	if err := json.Unmarshal(data, &cmdWire); err != nil {
		t.Fatal(err)
	}
	rawFailures, ok := cmdWire[failuresList.Argument]
	if !ok {
		t.Fatalf("schema key %q absent from CommandDecl JSON %s", failuresList.Argument, data)
	}
	var failuresWire []map[string]json.RawMessage
	if err := json.Unmarshal(rawFailures, &failuresWire); err != nil {
		t.Fatal(err)
	}
	if len(failuresWire) != 1 {
		t.Fatalf("decoded %d failures, want 1", len(failuresWire))
	}
	for _, leaf := range []*goyang.Statement{msgLeaf, whyLeaf, fixLeaf} {
		if _, present := failuresWire[0][leaf.Argument]; !present {
			t.Fatalf("schema leaf %q absent from CommandFailureDecl JSON %s", leaf.Argument, rawFailures)
		}
	}
}
