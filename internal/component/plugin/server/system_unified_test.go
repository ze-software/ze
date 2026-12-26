package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// VALIDATES: the unified command help, list, complete, help, subsystem list,
// and version producers in plugin/server deliver the full superset of fields
// (builtins + plugin commands, answer shape/columns/address fields/pipe
// operations, plugin timeout, and API version) so system, show, and plugin
// help routes stay in lockstep with zero handler duplication.
// PREVENTS: show command help/list/complete drifting behind system command
// help/list/complete, or system command help omitting answer shape and pipe
// operations.
func TestUnifiedSystemAndMetaProducers(t *testing.T) {
	const pluginCmdPath = "show unified producer fixture"
	command.RegisterShape([]string{pluginCmdPath}, command.ShapeTab)
	command.RegisterColumns([]string{pluginCmdPath}, command.ColumnOrder{"name", "state"})
	command.RegisterAddressFields([]string{pluginCmdPath}, "name")

	d := dispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions("show unified visible", func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Visible builtin", dispatch.RegisterOptions{ReadOnly: true, Description: "Long builtin explanation"}))
	require.NoError(t, d.RegisterWithOptions("show unified hidden", func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Hidden builtin", dispatch.RegisterOptions{ReadOnly: true, Hidden: true}))

	pm := process.NewProcessManager(nil)
	proc := process.NewProcess(plugin.PluginConfig{Name: "unified-fixture"})
	require.NoError(t, pm.Add("unified-fixture", proc))
	// The plugin command's two texts are those of its node (AC-99).
	bindCommandNodes(d.Registry(),
		commandNodeFixture{path: pluginCmdPath, summary: "Fixture summary", explanation: "Fixture detail", argument: "target"},
		commandNodeFixture{path: "show unified visible", summary: "Visible builtin"},
		commandNodeFixture{path: "show unified hidden", hidden: true, argument: "probe"},
	)
	results := d.Registry().Register(proc, []dispatch.CommandDef{{
		Name:    pluginCmdPath,
		Timeout: 7 * time.Second,
	}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, "plugin fixture command must register: %s", results[0].Error)

	s := &Server{dispatcher: d}
	s.procManager.Store(pm)
	ctx := &dispatch.CommandContext{Server: s}

	t.Run("CommandHelpResponse carries superset fields for plugin command", func(t *testing.T) {
		resp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, pluginCmdPath), leafName)
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, pluginCmdPath, data[fieldCommand])
		assert.Equal(t, "Fixture summary", data[fieldShortHelp])
		assert.Equal(t, "Fixture detail", data[fieldDescription])
		assert.Equal(t, "unified-fixture", data[fieldSource])
		assert.Equal(t, pluginCmdPath+" <target>", data[fieldUsage])
		assert.NotContains(t, data, fieldArgs)
		assert.Equal(t, "7s", data[fieldTimeout])
		assert.Equal(t, "tab", data[fieldAnswerShape])
		assert.Equal(t, [][]string{{"name", "state"}}, data[fieldColumnOrders])
		assert.Equal(t, []string{"name"}, data[fieldAddressFields])
		assert.NotEmpty(t, data[fieldPipeOperations])
	})

	t.Run("builtin command help renders its node argument", func(t *testing.T) {
		resp, err := CommandHelpResponse(ctx, systemCommandHelpArgs(t, "show unified hidden"), leafName)
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, "show unified hidden <probe>", data[fieldUsage])
		assert.NotContains(t, data, fieldArgs)
	})

	t.Run("plugin command help renders its node argument", func(t *testing.T) {
		resp, err := handlePluginCommandHelp(ctx, systemCommandHelpArgs(t, pluginCmdPath))
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, pluginCmdPath+" <target>", data[fieldUsage])
		assert.NotContains(t, data, fieldArgs)
	})

	t.Run("HelpResponse lists visible builtin and plugin commands and skips hidden", func(t *testing.T) {
		resp, err := HelpResponse(ctx)
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		cmds, ok := data[fieldCommands].([]string)
		require.True(t, ok)
		assert.Contains(t, cmds, "show unified visible - Visible builtin")
		assert.Contains(t, cmds, pluginCmdPath+" <target> - Fixture summary")
		for _, line := range cmds {
			assert.NotContains(t, line, "show unified hidden")
		}
	})

	t.Run("commandListResponse streams builtins and plugin commands", func(t *testing.T) {
		resp, err := commandListResponse(ctx, bindModel(t, cmdSystemCommandList, argVerbose))
		require.NoError(t, err)
		records, ok := resp.Data.(plugin.Records)
		require.True(t, ok)
		assert.Equal(t, fieldCommands, records.Key)
		var joined string
		for row := range records.Rows {
			require.Nil(t, row.Fault)
			joined += string(row.Item.AppendTo(nil)) + "\n"
		}
		assert.Contains(t, joined, "show unified visible")
		assert.Contains(t, joined, pluginCmdPath)
		assert.Contains(t, joined, "unified-fixture")
	})

	t.Run("CommandCompleteResponse skips hidden builtins and includes plugin commands", func(t *testing.T) {
		validated, bindErr := command.ValidateModelArgs("system command complete", []string{"show unified"}, nil)
		require.NoError(t, bindErr)
		resp, err := CommandCompleteResponse(ctx, validated)
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		completions, ok := data[fieldCompletions].([]dispatch.Completion)
		require.True(t, ok)
		var names []string
		for _, c := range completions {
			names = append(names, c.Value)
		}
		assert.Contains(t, names, "show unified visible")
		assert.Contains(t, names, pluginCmdPath)
		assert.NotContains(t, names, "show unified hidden")
	})

	t.Run("SystemSubsystemListResponse lists subsystems and registered command counts", func(t *testing.T) {
		resp := SystemSubsystemListResponse(ctx)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, 1, data[fieldCount])
		subs, ok := data[fieldSubsystems].([]map[string]any)
		require.True(t, ok)
		require.Len(t, subs, 1)
		assert.Equal(t, "unified-fixture", subs[0]["name"])
		assert.Equal(t, 1, subs[0]["command-count"])
	})

	t.Run("handleSystemVersionSoftware includes api-version", func(t *testing.T) {
		resp, err := handleSystemVersionSoftware(ctx, commandtest.Args())
		require.NoError(t, err)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok)
		assert.Equal(t, dispatch.APIVersion, data["api-version"])
		assert.Contains(t, data, "version")
		assert.Contains(t, data, "build-date")
	})
}
