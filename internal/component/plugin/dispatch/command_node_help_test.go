// Design: docs/architecture/api/commands.md -- A command's two help texts, and Which surfaces offer a command.
package dispatch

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
// and checks the summary, explanation and visibility of their nodes in
// Lookup, Complete and the rows of system command list.
//
// VALIDATES: AC-99 and AC-100. A visible node without an explanation keeps
// its summary. A hidden node still dispatches but is absent from completion.
// PREVENTS: the registry and the attached console offering different commands.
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
					ShortHelp: "Visible on every surface.",
				},
				"concealed": {
					Name: "concealed", WireMethod: "ze-node-help:concealed",
					ShortHelp: "Hidden by its node.", Hidden: true,
				},
			}},
		}},
	}}
	dispatcher := NewDispatcher()
	dispatcher.Registry().SetCommandTree(tree)
	proc := process.NewProcess(plugin.PluginConfig{Name: "node-help"})
	for _, result := range dispatcher.Registry().Register(proc, []CommandDef{
		{Name: nodeHelpExplained},
		{Name: nodeHelpDeclaredHidden},
		{Name: nodeHelpConcealed},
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
			nodeHelpDeclaredHidden: "Visible on every surface.",
		}, offered)
	})
	t.Run("command-list-rows", func(t *testing.T) {
		// The rows the `ze cli` client grafts onto its tree, skipping a row
		// marked hidden: the two visible ones carry their node's texts alone.
		rows := commandListRows(t, dispatcher)
		require.Equal(t, Completion{Value: nodeHelpExplained, ShortHelp: "Node summary."}, rows[nodeHelpExplained])
		require.Equal(t, Completion{Value: nodeHelpDeclaredHidden, ShortHelp: "Visible on every surface."},
			rows[nodeHelpDeclaredHidden], "its node carries no ze:hidden")
		require.True(t, rows[nodeHelpConcealed].Hidden, "its node carries ze:hidden")
	})
}
