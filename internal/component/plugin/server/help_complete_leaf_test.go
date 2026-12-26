package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

const (
	// leafFixturePluginPath is a plugin command of several words. Its first
	// word, show, is the first word of every other fixture command too, so a
	// handler that read only the first word would look up or complete show.
	leafFixturePluginPath = "show leaf fixture plugin"
	// leafFixturePluginOther is a second plugin command under show that the
	// whole partial excludes and the first word alone would include.
	leafFixturePluginOther = "show other fixture"
	// leafFixtureBuiltin is a builtin under the same first words.
	leafFixtureBuiltin = "show leaf visible"
)

// leafFixtureContext answers a command context whose dispatcher holds one
// builtin and two plugin commands that share their first word, so a handler
// that reads only that word answers a different set than one that reads the
// whole bound leaf.
func leafFixtureContext(t *testing.T) *dispatch.CommandContext {
	t.Helper()
	d := dispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(leafFixtureBuiltin, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Visible builtin", dispatch.RegisterOptions{ReadOnly: true}))

	pm := process.NewProcessManager(nil)
	proc := process.NewProcess(plugin.PluginConfig{Name: "leaf-fixture"})
	require.NoError(t, pm.Add("leaf-fixture", proc))
	for _, res := range d.Registry().Register(proc, []dispatch.CommandDef{
		{Name: leafFixturePluginPath},
		{Name: leafFixturePluginOther},
	}) {
		require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
	}

	s := &Server{dispatcher: d}
	s.procManager.Store(pm)
	return &dispatch.CommandContext{Server: s}
}

// bindModel binds tokens through the model of path, as a route does, so the
// handler reads the leaves the dispatcher hands it.
func bindModel(t *testing.T, path string, tokens ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs(path, tokens, nil)
	require.NoError(t, err)
	return validated
}

// completionValues answers the candidate names of a completion response.
func completionValues(t *testing.T, resp *plugin.Response) []string {
	t.Helper()
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map, got %T", resp.Data)
	completions, ok := data[fieldCompletions].([]dispatch.Completion)
	require.True(t, ok, "expected []Completion, got %T", data[fieldCompletions])
	names := make([]string, 0, len(completions))
	for _, c := range completions {
		names = append(names, c.Value)
	}
	return names
}

// VALIDATES: `plugin command help` given an unquoted command path of several
// words looks up the whole path its rest-of-line name leaf bound.
// PREVENTS: the handler reading only the first word (show), which no plugin
// registered, and answering unknown plugin command.
func TestPluginCommandHelpLooksUpTheWholeName(t *testing.T) {
	ctx := leafFixtureContext(t)
	resp, err := handlePluginCommandHelp(ctx, bindModel(t, "plugin command help", "show", "leaf", "fixture", "plugin"))
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map, got %T", resp.Data)
	assert.Equal(t, leafFixturePluginPath, data[fieldCommand])
	assert.Equal(t, "leaf-fixture", data[fieldSource])
}

// VALIDATES: `plugin command complete` given an unquoted partial of several
// words completes the whole text its rest-of-line partial leaf bound.
// PREVENTS: completing only the first word (show), which would offer every
// plugin command under show.
func TestPluginCommandCompleteCompletesTheWholePartial(t *testing.T) {
	ctx := leafFixtureContext(t)
	resp, err := handlePluginCommandComplete(ctx, bindModel(t, "plugin command complete", "show", "leaf", "f"))
	require.NoError(t, err)
	assert.Equal(t, []string{leafFixturePluginPath}, completionValues(t, resp))
}

// VALIDATES: `system command complete` given an unquoted partial of several
// words completes the whole text its rest-of-line partial leaf bound, over
// builtins and plugin commands alike.
// PREVENTS: completing only the first word (show), which would offer the
// plugin command the whole partial excludes.
func TestSystemCommandCompleteCompletesTheWholePartial(t *testing.T) {
	ctx := leafFixtureContext(t)
	resp, err := CommandCompleteResponse(ctx, bindModel(t, "system command complete", "show", "leaf"))
	require.NoError(t, err)
	names := completionValues(t, resp)
	assert.ElementsMatch(t, []string{leafFixtureBuiltin, leafFixturePluginPath}, names)
	assert.NotContains(t, names, leafFixturePluginOther)
}

// VALIDATES: `system command complete partial ""` binds an empty partial,
// which asks for every visible command, builtins and plugin commands alike.
// PREVENTS: the unbound-partial refusal below swallowing a bound empty one.
func TestSystemCommandCompleteAnswersEveryCommandForAnEmptyPartial(t *testing.T) {
	ctx := leafFixtureContext(t)
	resp, err := CommandCompleteResponse(ctx, bindModel(t, "system command complete", "partial", ""))
	require.NoError(t, err)
	names := completionValues(t, resp)
	assert.Contains(t, names, leafFixtureBuiltin)
	assert.Contains(t, names, leafFixturePluginPath)
	assert.Contains(t, names, leafFixturePluginOther)
}

// VALIDATES: `system command complete` refuses a line that bound no partial
// leaf with its usage line and errMissingPartialInput, as `plugin command
// complete` does.
// PREVENTS: an unbound partial read as an empty one, which answers every
// command as if the operator had asked for all of them.
func TestSystemCommandCompleteRefusesAnUnboundPartial(t *testing.T) {
	ctx := leafFixtureContext(t)
	resp, err := CommandCompleteResponse(ctx, commandtest.Args("show"))
	require.ErrorIs(t, err, errMissingPartialInput)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "usage: system command complete partial \"<partial>\"", resp.Error)
}
