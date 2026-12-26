// Design: docs/architecture/api/commands.md -- the dispatcher takes the line with its pipe chain
// Related: command.go -- Dispatcher.resolveLine, the resolver every daemon route reads a line with
// Related: handler.go -- Dispatcher.ReadStreamLine, the stream route's reading of the same line

package dispatch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// TestDispatchRunsTheBuiltinItsReaderMatched asks whether Dispatch runs the
// builtin its line reader matched, with the arguments of the line as read: a
// view word typed after the builtin reaches its handler as a declared
// operation and never as an argument.
//
// VALIDATES: the builtin is matched once, on the words as typed (resolveLine),
// and dispatchLine takes its arguments from the line as read after the words
// that name it.
// PREVENTS: the arguments of the first match, taken from the typed line,
// handed to the handler after the reader moved a word into a pipe stage.
// MUTATION: take the arguments from the match on the typed words in
// dispatchLine; the view word comes back as an argument.
func TestDispatchRunsTheBuiltinItsReaderMatched(t *testing.T) {
	t.Cleanup(command.EmptyPipeFiltersForTest())
	const path = "show test resolver-state"
	d := NewDispatcher()
	var handed command.ValidatedArgs
	calls := 0
	require.NoError(t, d.Register(path, func(_ *CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		calls++
		handed = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show the resolver test state"))
	command.RegisterPipeFilters([]string{path},
		command.PipeFilter{Name: "brief-rows", Description: "Brief rows", Argument: command.ArgNone})

	resp, err := d.Dispatch(&CommandContext{Username: "alice", RendersResidualChain: true}, path+" brief-rows")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, 1, calls, "the builtin's handler did not run once")
	assert.Empty(t, handed.Tokens(), "the view word reached the handler as an argument")
	operations := handed.PipeOperations()
	require.Len(t, operations, 1, "declared operations = %+v", operations)
	assert.Equal(t, "brief-rows", operations[0].Name)
}

// TestDaemonReadersResolveAPluginCommand asks whether a line naming a command
// a plugin registered with the daemon is read by the daemon's routes as that
// command: on the one-shot route (the resolver Dispatch reads with) and on the
// stream route (Dispatcher.ReadStreamLine), the view word typed after the
// command is that command's pipe stage, and a word the command does not take
// is refused.
//
// VALIDATES: the stream route reads with the dispatcher's resolver, which
// holds the plugin's command, rather than with the process-wide resolver,
// which does not: only the former refuses the stray word.
// PREVENTS: the stream route judging a line by another resolver than the
// one-shot route, so a plugin command's tail passes unjudged on one of them.
// MUTATION: read the stream line with command.ReadStreamLine in
// Dispatcher.ReadStreamLine; the stray word passes the stream route.
func TestDaemonReadersResolveAPluginCommand(t *testing.T) {
	t.Cleanup(command.EmptyPipeFiltersForTest())
	// A path no other test registers: a builtin registered by another test
	// in this package (TestDispatchRunsTheBuiltinItsReaderMatched) is marked
	// in the process-wide registry, and the process-wide resolver would then
	// hold it and judge the stray word whatever the order the tests run in.
	const path = "show test plugin-resolver-state"
	d := NewDispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "resolver-fixture"})
	results := d.Registry().Register(proc, []CommandDef{{Name: path}})
	require.Len(t, results, 1)
	require.Empty(t, results[0].Error)
	command.RegisterPipeFilters([]string{path},
		command.PipeFilter{Name: "brief-rows", Description: "Brief rows", Argument: command.ArgNone})

	line, err := command.ReadDispatchLineWith(path+" brief-rows", d.LineCommand)
	require.NoError(t, err)
	assert.Equal(t, path+" | brief-rows", line.Text(), "the one-shot route did not read the view word as a pipe stage")
	declared := line.DeclaredOperations()
	require.Len(t, declared, 1, "one-shot declared operations = %+v", declared)
	assert.Equal(t, "brief-rows", declared[0].Name)

	streamed, err := d.ReadStreamLine(path+" brief-rows", command.StreamRenderingEngine)
	require.NoError(t, err)
	assert.Equal(t, path+" | brief-rows", streamed.Text(), "the stream route did not read the view word as a pipe stage")
	assert.Equal(t, []string{"show", "test", "plugin-resolver-state"}, streamed.Words())

	// A word the plugin command does not take is judged only by a resolver
	// that holds the command: both daemon routes refuse it, while the
	// process-wide resolver, which holds no plugin command, reads it as typed.
	const stray = path + " stray"
	_, err = command.ReadDispatchLineWith(stray, d.LineCommand)
	require.Error(t, err, "the one-shot route did not judge a word the command does not take")
	_, err = d.ReadStreamLine(stray, command.StreamRenderingEngine)
	require.Error(t, err, "the stream route did not judge a word the command does not take")
	processWide, err := command.ReadStreamLine(stray, command.StreamRenderingEngine)
	require.NoError(t, err,
		"the process-wide resolver judged a plugin command's tail: this test no longer tells the two readers apart")
	assert.Equal(t, stray, processWide.Text())
}
