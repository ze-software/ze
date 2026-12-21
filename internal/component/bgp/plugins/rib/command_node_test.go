// Design: docs/architecture/plugin/rib-storage-design.md -- the nodes of the bgp-rib commands
// Related: command_decl_test.go -- the declaration and the dispatch table hold one set of names

package rib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ribcmdyang "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib/yang"
	ribyang "github.com/ze-software/ze/internal/component/bgp/plugins/rib/yang"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
)

// ribCommandTree builds the command tree of the bgp-rib command modules
// (ze-rib-cmd.yang, ze-bgp-replay-cmd.yang). A bgp-rib command's summary and
// hidden flag are statements of its node there, and the command registry
// reads them from that node alone (command.FindNode, command.HiddenAtPath).
// The modules are loaded by name, so the tree is the one a reviewer can open
// rather than whatever the rest of the test binary happened to register.
func ribCommandTree(t *testing.T) *command.Node {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions, ribyang.ZeRibAPI), "load the embedded modules")
	require.NoError(t, loader.AddModuleFromText("ze-rib-cmd.yang", ribcmdyang.ZeRibCmd.SourceText()), "load ze-rib-cmd")
	require.NoError(t, loader.AddModuleFromText("ze-bgp-replay-cmd.yang", ribcmdyang.ZeBGPReplayCmd.SourceText()), "load ze-bgp-replay-cmd")
	schema, err := loader.Resolve()
	require.NoError(t, err, "resolve the bgp-rib command modules")
	return configyang.BuildCommandTree(schema)
}

// assertHiddenCommandNode asserts that a bgp-rib command has its node, that
// the node or an ancestor carries ze:hidden, which keeps the command off every
// surface, and that the node carries the ze:help summary the registry answers
// for it.
func assertHiddenCommandNode(t *testing.T, tree *command.Node, name string) {
	t.Helper()
	path := strings.Fields(name)
	node := command.FindNode(tree, path)
	require.NotNil(t, node, "%s has no node in the bgp-rib command modules", name)
	assert.True(t, command.HiddenAtPath(tree, path), "%s must be hidden by ze:hidden on its node or an ancestor", name)
	assert.NotEmpty(t, node.ShortHelp, "%s must carry its ze:help summary on its node", name)
}

// commandNodeSummary answers the ze:help summary of a bgp-rib command's node,
// the text the registry answers for the command.
func commandNodeSummary(t *testing.T, tree *command.Node, name string) string {
	t.Helper()
	node := command.FindNode(tree, strings.Fields(name))
	require.NotNil(t, node, "%s has no node in the bgp-rib command modules", name)
	require.NotEmpty(t, node.ShortHelp, "%s must carry its ze:help summary on its node", name)
	return node.ShortHelp
}
