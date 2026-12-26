// Design: docs/architecture/api/commands.md -- A command's two help texts, and Which surfaces offer a command.
// Related: command_registry.go -- Register, which reads a plugin command's texts and hidden flag from its node
// Related: system.go -- commandRows, the rows of `system command list`

package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// commandNodeFixture is one node a test binds to a registry's command tree:
// its path, the ze:help summary and description it declares, and whether it
// carries ze:hidden.
type commandNodeFixture struct {
	path        string
	summary     string
	explanation string
	hidden      bool
	argument    string
}

// bindCommandNodes binds to r a command tree holding a node at the path of
// each fixture, with the texts and the hidden flag the fixture states, and a
// bare container on the way to each. Register reads a plugin command's two
// texts and its hidden flag from the node of its path and from nothing else,
// so a test binds this before it registers, as NewServer binds the YANG tree.
func bindCommandNodes(r *dispatch.CommandRegistry, fixtures ...commandNodeFixture) {
	root := &command.Node{Children: map[string]*command.Node{}}
	for _, fixture := range fixtures {
		node := root
		for word := range strings.FieldsSeq(fixture.path) {
			child, ok := node.Children[word]
			if !ok {
				child = &command.Node{Name: word, Children: map[string]*command.Node{}}
				node.Children[word] = child
			}
			node = child
		}
		node.ShortHelp = fixture.summary
		node.Description = fixture.explanation
		node.Hidden = fixture.hidden
		node.WireMethod = "fixture:" + node.Name
		if fixture.argument != "" {
			node.ArgDefs = []command.ArgDef{
				commandtest.Must(command.NewStringArg(fixture.argument, nil, nil, command.ArgOptions{Mandatory: true})),
			}
		}
	}
	r.SetCommandTree(root)
}

// commandListRows answers the rows of `system command list` for d, keyed by
// command. They are what the `ze cli` client grafts onto its tree, skipping a
// row marked hidden (injectPluginCommands).
func commandListRows(t *testing.T, d *dispatch.Dispatcher) map[string]dispatch.Completion {
	t.Helper()
	rows := make(map[string]dispatch.Completion)
	for record := range rpc.HeldRecords(commandRows(d, false)) {
		require.Nil(t, record.Fault, "commandRows yielded a rejected row")
		var row dispatch.Completion
		require.NoError(t, json.Unmarshal(record.Item, &row))
		rows[row.Value] = row
	}
	return rows
}
