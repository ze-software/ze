// Design: docs/architecture/api/process-protocol.md -- Stage 1 command timeout declaration.
// Related: ze-plugin-engine.yang -- declare-registration command timeout leaf.
package yang

import (
	"encoding/json"
	"strconv"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestDeclareRegistrationCommandModelsTimeout verifies ze-plugin-engine.yang
// models leaf timeout under declare-registration input list command, with the
// range the engine enforces, its unit, no default and no mandatory flag, and
// the leaf name equal to the wire DTO key.
//
// VALIDATES: ze-plugin-engine.yang declare-registration list command leaf
// timeout matches rpc.CommandDecl.Timeout and rpc.CommandTimeoutCeilingSeconds.
// PREVENTS: the Stage 1 IPC YANG schema omitting the command timeout bound the
// Go wire contract carries, or declaring a range other than the one Stage 1
// enforces.
// MUTATION: deleting leaf timeout, renaming it, or changing its range upper
// bound away from 3600 turns this test red.
func TestDeclareRegistrationCommandModelsTimeout(t *testing.T) {
	statements, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	if err != nil {
		t.Fatal(err)
	}
	module := identitySchemaChild(t, statements, "module", "ze-plugin-engine")
	registration := identitySchemaChild(t, module.SubStatements(), "rpc", "declare-registration")
	input := identitySchemaChild(t, registration.SubStatements(), "input", "")
	commandList := identitySchemaChild(t, input.SubStatements(), "list", "command")
	timeoutLeaf := identitySchemaChild(t, commandList.SubStatements(), "leaf", "timeout")

	timeoutType := identitySchemaChild(t, timeoutLeaf.SubStatements(), "type", "uint16")
	identitySchemaChild(t, timeoutType.SubStatements(), "range",
		"0.."+strconv.Itoa(rpc.CommandTimeoutCeilingSeconds))
	identitySchemaChild(t, timeoutLeaf.SubStatements(), "units", "seconds")
	for _, stmt := range timeoutLeaf.SubStatements() {
		if stmt.Keyword == "mandatory" && stmt.Argument == "true" {
			t.Fatal("leaf timeout must be optional, not mandatory")
		}
		if stmt.Keyword == "default" {
			t.Fatalf("leaf timeout must declare no default, has default %q", stmt.Argument)
		}
	}

	data, err := json.Marshal(rpc.CommandDecl{Name: "show test", Timeout: 1})
	if err != nil {
		t.Fatal(err)
	}
	var cmdWire map[string]json.RawMessage
	if err := json.Unmarshal(data, &cmdWire); err != nil {
		t.Fatal(err)
	}
	rawTimeout, ok := cmdWire[timeoutLeaf.Argument]
	if !ok {
		t.Fatalf("schema leaf %q absent from CommandDecl JSON %s", timeoutLeaf.Argument, data)
	}
	if string(rawTimeout) != "1" {
		t.Fatalf("CommandDecl JSON key %q holds %s, want 1", timeoutLeaf.Argument, rawTimeout)
	}
}
