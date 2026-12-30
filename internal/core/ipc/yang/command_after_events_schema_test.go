// Design: docs/architecture/api/process-protocol.md -- Stage 1 declaration of a command that runs after queued events.
// Related: ze-plugin-engine.yang -- declare-registration command after-queued-events leaf.
package yang

import (
	"encoding/json"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestDeclareRegistrationCommandModelsAfterQueuedEvents compares the leaf of
// declare-registration list command with the key the Go declaration writes.
//
// VALIDATES: ze-plugin-engine.yang declares leaf after-queued-events as an optional
// boolean with no default, under the JSON key of rpc.CommandDecl.AfterQueuedEvents,
// and a declaration that does not set the field writes no key.
// PREVENTS: a plugin author reading a Stage 1 schema without the declaration, and a
// plugin that declares nothing sending a key an older engine refuses.
// MUTATION: delete or rename the leaf, or drop omitempty from the Go field.
func TestDeclareRegistrationCommandModelsAfterQueuedEvents(t *testing.T) {
	statements, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	if err != nil {
		t.Fatal(err)
	}
	module := identitySchemaChild(t, statements, "module", "ze-plugin-engine")
	registration := identitySchemaChild(t, module.SubStatements(), "rpc", "declare-registration")
	input := identitySchemaChild(t, registration.SubStatements(), "input", "")
	commandList := identitySchemaChild(t, input.SubStatements(), "list", "command")
	leaf := identitySchemaChild(t, commandList.SubStatements(), "leaf", "after-queued-events")
	identitySchemaChild(t, leaf.SubStatements(), "type", "boolean")
	for _, statement := range leaf.SubStatements() {
		if statement.Keyword == "mandatory" {
			t.Fatal("leaf after-queued-events must be optional")
		}
		if statement.Keyword == "default" {
			t.Fatalf("leaf after-queued-events must declare no default, has %q", statement.Argument)
		}
	}

	for _, declared := range []bool{true, false} {
		data, err := json.Marshal(rpc.CommandDecl{Name: "show test", AfterQueuedEvents: declared})
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		if _, written := wire[leaf.Argument]; written != declared {
			t.Fatalf("CommandDecl JSON %s: key %q written %t, want %t", data, leaf.Argument, written, declared)
		}
	}
}
