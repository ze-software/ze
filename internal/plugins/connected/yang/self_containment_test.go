// Design: docs/architecture/command-ownership.md -- the owner presence half of the self-containment invariant
// Related: ze-connected-cmd.yang -- the command schema this test reads

package yang

import (
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// VALIDATES: the connected command YANG owns the hidden command the connected
// provider of show rib answers through, hidden from the operator: walking the
// compiled nodes show, connected, rib, the rib node is the command
// ze-connected:show-rib, and connected or rib is ze:hidden true.
// PREVENTS: the provider's RPC moving into the central show schema, which
// would leave a handler-less node behind when the connected plugin is removed,
// and a schema that only spells the right words somewhere (a comment, a
// description, another node) passing for one that declares them on the nodes.
func TestConnectedCmdSchemaOwnsShowRIBProvider(t *testing.T) {
	show := ZeConnectedCmd.Root("show")
	if show == nil {
		t.Fatal("ze-connected-cmd.yang must declare container show so removing connected removes the surface")
	}
	connected := show.Child("connected")
	if connected == nil {
		t.Fatal("ze-connected-cmd.yang must declare container show connected so removing connected removes the surface")
	}
	rib := connected.Child("rib")
	if rib == nil {
		t.Fatal("ze-connected-cmd.yang must declare container show connected rib so removing connected removes the surface")
	}
	if command := configyang.GetCommandExtension(rib); command != "ze-connected:show-rib" {
		t.Errorf("show connected rib declares ze:command %q, want %q", command, "ze-connected:show-rib")
	}
	hidden := hiddenNode(connected) || hiddenNode(rib)
	if !hidden {
		t.Error("show connected or show connected rib must declare ze:hidden true: the command is reached through show rib connected")
	}
}

// hiddenNode reports whether node declares ze:hidden true, the way the command
// tree reads it.
func hiddenNode(node *model.Node) bool {
	extension, found := node.Extension(model.QualifiedName{Module: "ze-extensions", Local: "hidden"})
	if !found {
		return false
	}
	return extension.Argument == "true"
}
