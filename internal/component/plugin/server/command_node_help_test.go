// Design: docs/architecture/api/commands.md -- A command's two help texts, and Which surfaces offer a command.
package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// The fixture paths of TestRegistryAnswersHelpAndHiddenFromTheNode.
const (
	nodeHelpExplained      = "show node-help explained"
	nodeHelpDeclaredHidden = "show node-help declared-hidden"
	nodeHelpConcealed      = "show node-help concealed"
)

// TestRegistryAnswersHelpAndHiddenFromTheNode registers three plugin commands
// whose Stage 1 definitions state texts and a hidden flag that differ from
// their nodes, and asks every reader of the registry what it answers: the
// entry Lookup finds, Complete and the rows of `system command list`.
//
// VALIDATES: spec cli-command-rationalization-families AC-99 (the registry
// answers a plugin command's summary, explanation and hidden flag from the
// node of its path in its bound tree, and holds no text the plugin declared)
// and AC-100 (HiddenAtPath over the node is the only hidden source: a command
// declared Hidden whose node lacks ze:hidden is offered, and a node carrying
// ze:hidden hides a command its declaration does not).
// PREVENTS: the OR of the Stage 1 Hidden with ze:hidden in Register, which hid
// a command from MCP, REST, gRPC and `plugin command help` while the SSH, web
// terminal and web admin trees offered it, and a Stage 1 explanation shown
// where the node declares none.
func TestRegistryAnswersHelpAndHiddenFromTheNode(t *testing.T) {
	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"node-help": {Name: "node-help", Children: map[string]*command.Node{
				"explained": {
					Name: "explained", WireMethod: "ze-node-help:explained",
					ShortHelp: "Node summary.",
				},
				"declared-hidden": {
					Name: "declared-hidden", WireMethod: "ze-node-help:declared-hidden",
					ShortHelp: "Hidden at Stage 1 only.",
				},
				"concealed": {
					Name: "concealed", WireMethod: "ze-node-help:concealed",
					ShortHelp: "Hidden by its node.", Hidden: true,
				},
			}},
		}},
	}}
	dispatcher := NewDispatcher()
	dispatcher.Registry().setCommandTree(tree)
	proc := process.NewProcess(plugin.PluginConfig{Name: "node-help"})
	for _, result := range dispatcher.Registry().Register(proc, []CommandDef{
		{Name: nodeHelpExplained, ShortHelp: "Stage 1 summary.", Description: "Stage 1 explanation."},
		{Name: nodeHelpDeclaredHidden, ShortHelp: "Stage 1 summary.", Hidden: true},
		{Name: nodeHelpConcealed, ShortHelp: "Stage 1 summary."},
	}) {
		require.True(t, result.OK, result.Error)
	}

	t.Run("lookup", func(t *testing.T) {
		explained := dispatcher.Registry().Lookup(nodeHelpExplained)
		require.NotNil(t, explained)
		require.Equal(t, "Node summary.", explained.ShortHelp)
		require.Empty(t, explained.Description, "the node declares no explanation")
		declared := dispatcher.Registry().Lookup(nodeHelpDeclaredHidden)
		require.NotNil(t, declared)
		require.False(t, declared.Hidden, "its node carries no ze:hidden")
		concealed := dispatcher.Registry().Lookup(nodeHelpConcealed)
		require.NotNil(t, concealed, "a hidden command still dispatches when typed in full")
		require.True(t, concealed.Hidden, "its node carries ze:hidden")
	})
	t.Run("complete", func(t *testing.T) {
		offered := make(map[string]string)
		for _, c := range dispatcher.Registry().Complete("show node-help ") {
			offered[c.Value] = c.ShortHelp
		}
		require.Equal(t, map[string]string{
			nodeHelpExplained:      "Node summary.",
			nodeHelpDeclaredHidden: "Hidden at Stage 1 only.",
		}, offered)
	})
	t.Run("command-list-rows", func(t *testing.T) {
		// The rows the `ze cli` client grafts onto its tree, skipping a row
		// marked hidden: the two visible ones carry their node's texts alone.
		rows := commandListRows(t, dispatcher)
		require.Equal(t, Completion{Value: nodeHelpExplained, ShortHelp: "Node summary."}, rows[nodeHelpExplained])
		require.Equal(t, Completion{Value: nodeHelpDeclaredHidden, ShortHelp: "Hidden at Stage 1 only."},
			rows[nodeHelpDeclaredHidden], "its node carries no ze:hidden")
		require.True(t, rows[nodeHelpConcealed].Hidden, "its node carries ze:hidden")
	})
}
