// Design: docs/architecture/api/process-protocol.md — Stage 1 per-command declarations (default selector, key values)
// Related: startup.go — validateCommandDeclarations

package server

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// choicesDeclaration is a Stage 1 command with a default selector of two
// choices over two keys typed by kinds the command package registers, the
// second choice judged by its own kind.
func choicesDeclaration(ownKind string) ([]rpc.CommandDecl, []rpc.PipeDecl) {
	const path = "show widget"
	pipes := []rpc.PipeDecl{{
		Command: path, Name: "limit", Argument: "text",
		Keys: []string{"id", "address"},
		KeyValues: []rpc.KeyValueDecl{
			{Key: "id", Kind: command.ValueKindUnsignedID},
			{Key: "address", Kind: command.ValueKindIPAddress},
		},
	}}
	commands := []rpc.CommandDecl{{
		Name: path,
		DefaultSelectorChoices: []rpc.SelectorChoiceDecl{
			{Key: "id"},
			{Key: "address", Kind: ownKind},
		},
	}}
	return commands, pipes
}

// VALIDATES: the engine accepts a default selector of choices whose own kinds
// this build registers, and refuses one naming a kind no package registered,
// naming the command, the key and the kind.
// PREVENTS: an external plugin starting with a choice that takes no word, so a
// word meant for it is refused with no reason the plugin's author can find.
func TestValidateCommandDeclarationsChoiceKinds(t *testing.T) {
	commands, pipes := choicesDeclaration(command.ValueKindIPAddressNoZone)
	if err := stage1.ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("refused choices whose kinds are registered: %v", err)
	}

	commands, pipes = choicesDeclaration("no-such-kind")
	err := stage1.ValidateCommandDeclarations(commands, pipes)
	if err == nil {
		t.Fatal("accepted a choice whose kind no package registers")
	}
	for _, want := range []string{`command "show widget" default-selector-choices`, "key address", `"no-such-kind"`, "no package in this build registers"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not hold %q", err.Error(), want)
		}
	}
}
