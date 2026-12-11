// Design: docs/architecture/api/commands.md -- the dispatcher takes the line with its pipe chain
// Related: command.go -- Dispatcher.resolveLine, the resolver every daemon route reads a line with
// Related: handler.go -- Dispatcher.ReadStreamLine, the stream route's reading of the same line

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/report"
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

// TestDaemonReadersRespellADeprecatedAlias asks whether a line typed with a
// plugin's deprecated alias is read by the daemon's routes as the command the
// alias names: on the one-shot route (the resolver Dispatch reads with) and on
// the stream route (Dispatcher.ReadStreamLine), the line as read carries the
// command's own path, the view word typed after the alias is that command's
// pipe stage, and the deprecation is raised once.
//
// VALIDATES: the dispatcher's resolver answers the canonical path of a
// deprecated alias, respelled, and the stream route reads with it rather than
// with the process-wide resolver, which holds no alias.
// PREVENTS: the alias line judged under the alias, which holds no
// declaration, so its tail passes unjudged and is accounted, authorized and
// run under a spelling no authorization profile names; and the stream route
// judging a line by another resolver than the one-shot route.
// MUTATION: answer the typed path with Respelled false in resolveLine; the
// line keeps the alias and the view word stays an argument.
func TestDaemonReadersRespellADeprecatedAlias(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	t.Cleanup(command.EmptyPipeFiltersForTest())
	const canonical = "show test respell-state"
	const alias = "show test respell-old"
	d := NewDispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "respell-fixture"})
	results := d.Registry().Register(proc, []CommandDef{{Name: canonical, ShortHelp: "Show the respell fixture"}})
	require.Len(t, results, 1)
	require.Empty(t, results[0].Error)
	require.NoError(t, d.Registry().registerDeprecated(proc, alias, canonical))
	command.RegisterPipeFilters([]string{canonical},
		command.PipeFilter{Name: "brief-rows", Description: "Brief rows", Argument: command.ArgNone})

	line, err := command.ReadDispatchLineWith(alias+" brief-rows", d.lineCommand)
	require.NoError(t, err)
	assert.Equal(t, canonical+" | brief-rows", line.Text(), "the one-shot route did not read the alias as its command")
	declared := line.DeclaredOperations()
	require.Len(t, declared, 1, "one-shot declared operations = %+v", declared)
	assert.Equal(t, "brief-rows", declared[0].Name)

	streamed, err := d.ReadStreamLine(alias+" brief-rows", command.StreamRenderingEngine)
	require.NoError(t, err)
	assert.Equal(t, canonical+" | brief-rows", streamed.Text(), "the stream route did not read the alias as its command")
	assert.Equal(t, []string{"show", "test", "respell-state"}, streamed.Words())

	// The process-wide resolver holds no alias, so it is not the daemon's.
	processWide, err := command.ReadStreamLine(alias+" brief-rows", command.StreamRenderingEngine)
	require.NoError(t, err)
	assert.Equal(t, alias+" brief-rows", processWide.Text(),
		"the process-wide resolver now knows the alias: this test no longer tells the two readers apart")

	var raised int
	for _, issue := range report.Warnings() {
		if issue.Code == CodeDoctorCommandDeprecatedUsed {
			raised++
			assert.Equal(t, alias, issue.Subject)
		}
	}
	assert.Equal(t, 1, raised, "the deprecation was not raised once for the alias the line named")
}
