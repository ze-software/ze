// Design: docs/architecture/api/commands.md -- the words after the command the dispatcher runs are judged by that command's grammar
package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// TestHeadBoundSelectorLeavesExtraWordsOver proves a selector typed inside the
// command path fills its leaf, so a word typed after the command is no value
// of that leaf and is refused.
//
// VALIDATES: `request peer edge1 pause extra` (one extra word) and `request
// peer edge1 pause extra more` (two) are refused before the handler runs, the
// problem quoting the line and the fix keeping the selector where it was
// typed; `request peer edge1 pause` still runs with edge1 as the selector.
// PREVENTS: the selector bound in the head being counted as an open leaf, which
// let one stray word through to the handler as if it were the selector.
func TestHeadBoundSelectorLeavesExtraWordsOver(t *testing.T) {
	d := NewDispatcher()
	calls := 0
	var selector string
	require.NoError(t, d.RegisterWithOptions("request peer pause", func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		calls++
		selector = ctx.Selector(selectorLeaf)
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Pause one peer", RegisterOptions{ArgDefs: []command.ArgDef{
		commandtest.Must(command.NewStringArg(selectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "peer"})),
	}}))

	for _, tc := range []struct{ line, named string }{
		{"request peer edge1 pause extra", "the word extra"},
		{"request peer edge1 pause extra more", "the words extra more"},
	} {
		line := tc.line
		t.Run(line, func(t *testing.T) {
			resp, err := d.Dispatch(&CommandContext{}, line)
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, err.Error(), `"`+line+`" holds `+tc.named+`, which request peer pause does not take`)
			assert.Contains(t, err.Error(), "\nfix: request peer edge1 pause")
			assert.NotContains(t, err.Error(), "\nfix: request peer pause", "the fix keeps the selector the operator typed")
			assert.Zero(t, calls, "a word no leaf takes must not reach the handler")
		})
	}

	resp, err := d.Dispatch(&CommandContext{}, "request peer edge1 pause")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.Equal(t, 1, calls)
	assert.Equal(t, "edge1", selector)
}

// TestDaemonRestartRefusesAWordBeforeTheHandler moves the handler's own
// "does not take arguments" refusal to the dispatcher, which now owns it.
//
// VALIDATES: `request restart now` is refused by the tail judgment, naming the
// word and the fix `request restart`, and the handler never runs: an unwired
// restart action answers "not available" from the handler
// (TestDaemonRestartDispatchRefusalIsAccounted), and that answer is absent.
// PREVENTS: a word after request restart reaching the restart handler.
func TestDaemonRestartRefusesAWordBeforeTheHandler(t *testing.T) {
	d := restartLineDispatcher(t)
	s := &Server{dispatcher: d}
	ctx := &CommandContext{Server: s, RequestContext: context.Background()}
	resp, err := d.Dispatch(ctx, "request restart now")
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, `"request restart now" holds the word now, which request restart does not take`)
	assert.Contains(t, resp.Error, "\nfix: request restart")
	assert.NotContains(t, resp.Error, "not available", "the restart handler must not run on a refused line")
}

// prefixDeclaredDispatcher answers a dispatcher whose plugin registry holds
// `show acme-monitor`, the prefix an external plugin declares at Stage 1, while
// the model declares the deeper command node `show acme-monitor target` with
// one leaf, name.
func prefixDeclaredDispatcher(t *testing.T) *Dispatcher {
	t.Helper()
	d := NewDispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "acme"})
	results := d.Registry().Register(proc, []CommandDef{{Name: "show acme-monitor"}})
	require.Len(t, results, 1)
	require.Empty(t, results[0].Error)
	withModelCommandNodes(t, "show acme-monitor target")
	withModelArgDefs(t, []command.ArgDef{commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true}))}, "show acme-monitor target")
	return d
}

// TestResolveLineReachesADeeperDeclaredNode proves a plugin that registers a
// prefix still has the deeper command node its model declares judged as that
// node.
//
// VALIDATES: `show acme-monitor target probe-b` resolves to the path `show
// acme-monitor target` with three words consumed, so probe-b is the value of
// the node's name leaf; the plugin is sent every word after the name it
// registered, and a second value or a missing one is refused by the node's
// leaves. Control: with no deeper node declared, the line resolves to the
// registered prefix.
// PREVENTS: every word after a prefix-declared plugin command being refused as
// a word its registered prefix does not take.
func TestResolveLineReachesADeeperDeclaredNode(t *testing.T) {
	plain := NewDispatcher()
	proc := process.NewProcess(plugin.PluginConfig{Name: "acme"})
	require.Len(t, plain.Registry().Register(proc, []CommandDef{{Name: "show acme-monitor"}}), 1)
	control, err := plain.lineCommand([]string{"show", "acme-monitor", "target", "probe-b"})
	require.NoError(t, err)
	assert.Equal(t, "show acme-monitor", control.Path, "no deeper node is declared yet")
	assert.Equal(t, 2, control.Consumed)

	d := prefixDeclaredDispatcher(t)
	resolved, err := d.lineCommand([]string{"show", "acme-monitor", "target", "probe-b"})
	require.NoError(t, err)
	assert.True(t, resolved.Known)
	assert.Equal(t, "show acme-monitor target", resolved.Path)
	assert.Equal(t, 3, resolved.Consumed)
	assert.False(t, resolved.Respelled)

	sent, staged, err := modelJudgedArgs("show acme-monitor", []string{"target", "probe-b"}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"target", "probe-b"}, sent, "the plugin receives every word after its registered name")
	assert.Empty(t, staged, "the node's leaf took every word, so no word became a pipe stage")

	_, _, err = modelJudgedArgs("show acme-monitor", []string{"target"}, nil)
	require.Error(t, err, "the node's name leaf is mandatory")

	// The line reader the daemon's routes share judges the words by the node.
	_, err = command.ReadDispatchLineWith("show acme-monitor target probe-b", d.lineCommand)
	require.NoError(t, err, "the node's name leaf takes probe-b")
	_, err = command.ReadDispatchLineWith("show acme-monitor target probe-b probe-c", d.lineCommand)
	require.Error(t, err, "the node's one name leaf takes one value")
	assert.Contains(t, err.Error(), `"show acme-monitor target probe-b probe-c" holds the word probe-c, which show acme-monitor target does not take`)
}
