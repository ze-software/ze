// Design: docs/architecture/api/commands.md -- canonical command examples in ze help command
// Related: help_command.go -- commandEntry.Examples and verbose rendering
// Related: register.go -- init() example declarations on help command

package help_test

import (
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	pluginregistry "github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/plugins/help"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestHelpCommandIncludesDeclaredExamples verifies that `ze help command '|' json`
// and `--verbose` include declared canonical examples for real built-in and
// local commands (`help command`, `system command help`) as well as synthetic
// plugin commands, omit `"examples"` and `examples:` when a command declares
// none, and keep plugin commands whose node carries ze:hidden omitted from the
// operator listing. Each synthetic plugin command's summary and hidden flag are
// statements of its node in a -cmd fixture module, never of its declaration
// (spec cli-command-rationalization-families AC-99, AC-100).
//
// VALIDATES: spec-cli-catalog-and-pipe-gates AC-3 -- live catalog JSON and
// verbose example projection with hidden omission.
// PREVENTS: declared examples failing to surface in `ze help command` or
// hidden commands leaking into the operator listing.
func TestHelpCommandIncludesDeclaredExamples(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	t.Run("real init examples on help command and system command help", func(t *testing.T) {
		var jsonOut bytes.Buffer
		require.Equal(t, 0, help.RenderHelpCommandJSON(&jsonOut, nil))

		var entries []help.CommandEntry
		require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &entries))
		byPath := make(map[string]help.CommandEntry, len(entries))
		for _, entry := range entries {
			byPath[entry.Path] = entry
		}

		helpCmdEntry, found := byPath["help command"]
		require.True(t, found, "help command missing from JSON catalog")
		require.GreaterOrEqual(t, len(helpCmdEntry.Examples), 2)
		assert.Equal(t, "help command", helpCmdEntry.Examples[0].Command)
		assert.NotEmpty(t, helpCmdEntry.Examples[0].Summary)
		assert.Equal(t, "help command | json", helpCmdEntry.Examples[1].Command)
		assert.NotEmpty(t, helpCmdEntry.Examples[1].Summary)

		sysHelpEntry, found := byPath["system command help"]
		require.True(t, found, "system command help missing from JSON catalog")
		require.GreaterOrEqual(t, len(sysHelpEntry.Examples), 2)
		assert.Equal(t, `system command help name "system command list"`, sysHelpEntry.Examples[0].Command)
		assert.NotEmpty(t, sysHelpEntry.Examples[0].Summary)
	})

	t.Run("synthetic built-in plugin undeclared and hidden commands", func(t *testing.T) {
		t.Cleanup(command.EmptyExamplesForTest())
		snapshot := pluginregistry.Snapshot()
		t.Cleanup(func() { pluginregistry.Restore(snapshot) })

		const (
			builtinPath = "show env list"
			visiblePath = "show zz-help-example visible"
			plainPath   = "show zz-help-example plain"
			hiddenPath  = "request zz-help-example secret"
		)

		command.RegisterExamples(
			[]string{builtinPath},
			command.CommandExample{
				Command: builtinPath + " | json",
				Summary: "List environment keys as JSON.",
			},
		)

		t.Cleanup(yangtest.UseModule(t, "help-example-fixture-cmd.yang", `
module help-example-fixture-cmd {
 namespace "urn:test:help-example-fixture"; prefix hef;
 import ze-extensions { prefix ze; }
 container show { config false;
  container zz-help-example { config false;
   container visible { config false; ze:help "Visible command with declared examples."; }
   container plain { config false; ze:help "Visible command without examples."; }
  }
 }
 container request { config false;
  container zz-help-example { config false;
   container secret { config false; ze:hidden true; ze:help "Hidden command with declared examples."; }
  }
 }
}`))

		require.NoError(t, pluginregistry.Register(pluginregistry.Registration{
			Name:        "zz-help-example-fixture",
			Description: "Fixture for help command example declarations",
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
			Commands: []rpc.CommandDecl{
				{
					Name: visiblePath,
					Examples: []rpc.CommandExampleDecl{
						{
							Command: visiblePath,
							Summary: "Show visible fixture output.",
						},
						{
							Command: visiblePath + " | json",
							Summary: "Show visible fixture output as JSON.",
						},
					},
				},
				{
					Name: plainPath,
				},
				{
					Name: hiddenPath,
					Examples: []rpc.CommandExampleDecl{
						{
							Command: hiddenPath,
							Summary: "Run internal fixture command.",
						},
					},
				},
			},
		}))

		var jsonOut bytes.Buffer
		require.Equal(t, 0, help.RenderHelpCommandJSON(&jsonOut, nil))

		var rawRows []map[string]any
		require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &rawRows))
		rawByPath := make(map[string]map[string]any, len(rawRows))
		for _, row := range rawRows {
			if path, ok := row["path"].(string); ok {
				rawByPath[path] = row
			}
		}

		_, hiddenPresent := rawByPath[hiddenPath]
		assert.False(t, hiddenPresent, "a command whose node carries ze:hidden must stay omitted from ze help command '|' json")
		require.Len(t, command.DeclaredForCommand(hiddenPath).Examples, 1,
			"hidden command examples must remain readable via command.DeclaredForCommand")

		plainRow, found := rawByPath[plainPath]
		require.True(t, found, "visible undeclared command missing from JSON catalog")
		_, hasExamplesKey := plainRow["examples"]
		assert.False(t, hasExamplesKey, "undeclared command must omit examples key in JSON")

		var entries []help.CommandEntry
		require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &entries))
		byPath := make(map[string]help.CommandEntry, len(entries))
		for _, entry := range entries {
			byPath[entry.Path] = entry
		}

		builtinEntry, found := byPath[builtinPath]
		require.True(t, found)
		assert.Equal(t, []command.CommandExample{{
			Command: builtinPath + " | json",
			Summary: "List environment keys as JSON.",
		}}, builtinEntry.Examples)

		visibleEntry, found := byPath[visiblePath]
		require.True(t, found)
		assert.Equal(t, []command.CommandExample{
			{Command: visiblePath, Summary: "Show visible fixture output."},
			{Command: visiblePath + " | json", Summary: "Show visible fixture output as JSON."},
		}, visibleEntry.Examples)

		var verboseOut bytes.Buffer
		require.Equal(t, 0, help.RenderHelpCommand(&verboseOut, []string{"zz-help-example", "--verbose"}))
		verbose := verboseOut.String()
		assert.NotContains(t, verbose, hiddenPath)

		plainBlock, visibleBlock, splitOK := strings.Cut(verbose, visiblePath+"\n")
		require.True(t, splitOK, "verbose output missing %q:\n%s", visiblePath, verbose)
		assert.NotContains(t, plainBlock, "examples:", "undeclared command must omit examples: in verbose output")
		for _, want := range []string{
			"  examples:\n",
			"    " + visiblePath + "\n",
			"      Show visible fixture output.\n",
			"    " + visiblePath + " | json\n",
			"      Show visible fixture output as JSON.\n",
		} {
			assert.Contains(t, visibleBlock, want)
		}
	})
}
