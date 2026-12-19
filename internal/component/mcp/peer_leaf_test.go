// Design: docs/architecture/api/commands.md -- one matcher for typed command declarations
// Related: tools_test.go -- TestPeerPropertyOnlyWhereUsable, which commands offer the argument

package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestPeerArgumentFillsALeafNamedPeer asks whether a tool call gives a value to a
// leaf named `peer` that the command's own `peer` keyword introduces.
//
// Method: build the line of `request bgp rib withdraw peer` from its tool
// arguments and read it with the matcher the dispatcher uses. The leaves are
// written here, not read from the model.
//
// VALIDATES: the matcher binds the value to the leaf `peer`, and the prefix stays
// among the arguments.
// PREVENTS: the call refused as a command that takes no peer. `peer` is reserved,
// so no other argument can give the value.
// MUTATION: answer takesSelector alone from actionAcceptsPeer.
func TestPeerArgumentFillsALeafNamedPeer(t *testing.T) {
	const path = "request bgp rib withdraw peer"
	const prefix = "request bgp rib withdraw"
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("peer", nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("prefix", nil, nil, command.ArgOptions{Mandatory: true})),
	}
	info := CommandInfo{
		Name:   path,
		Params: []ParamInfo{{Name: "peer", Required: true}, {Name: "prefix", Required: true}},
		// The predicate pluginserver.Command.TakesInlineSelector answers with.
		TakesSelector: command.ImplicitInvocationArg(strings.Fields(path), defs, nil) != nil,
	}
	built := newAction(info, prefix)
	s := &server{commands: func() ([]CommandInfo, error) { return []CommandInfo{info}, nil }}

	line, refusal := s.generatedCommand(prefix, map[string]bool{built.name: actionAcceptsPeer(built)},
		json.RawMessage(`{"action": "peer", "peer": "192.0.2.1", "prefix": "198.51.100.0/24"}`))
	if refusal != nil {
		t.Fatalf("the call was refused: %v", refusal)
	}
	tail, bound, matched := command.MatchInvocationPath(strings.Fields(line), path, defs)
	if !matched {
		t.Fatalf("%q does not name %q", line, path)
	}
	if bound["peer"] != "192.0.2.1" {
		t.Errorf("%q gives the peer %q, want 192.0.2.1", line, bound["peer"])
	}
	if got := strings.Join(tail, " "); got != "prefix 198.51.100.0/24" {
		t.Errorf("%q leaves the arguments %q, want the prefix alone", line, got)
	}
}
