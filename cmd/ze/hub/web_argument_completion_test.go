//go:build ze_web

// Design: docs/architecture/cli/command-completion.md -- live browser arguments.

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestWebCompletionUsesLiveArgumentProducer asks a real registered builtin
// completer through the browser overlay, preserving the shared tree and help.
// MUTATION: omit the argument-tree call in completer; live names disappear.
func TestWebCompletionUsesLiveArgumentProducer(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	live := "alpha"
	require.NoError(t, server.Dispatcher().RegisterWithOptions("request browser-completion probe", func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		t.Fatal("completion executed the command")
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "Inspect live completion values", plugindispatch.RegisterOptions{
		Complete: func(plugindispatch.Runtime, []string) []plugindispatch.Completion {
			return []plugindispatch.Completion{{Value: live, ShortHelp: "Configured plugin"}}
		},
	}))
	const explanation = "Inspect the selected live completion value."
	tree := &command.Node{Children: map[string]*command.Node{
		"request": {Children: map[string]*command.Node{
			"browser-completion": {Children: map[string]*command.Node{
				"probe": {Description: explanation},
			}},
		}},
	}}
	completer := webCompletionSource(tree, server.WithArgCompletion, serverDispatcher(server, "web"))(t.Context(), plugin.CallerIdentity{Username: "operator"})
	assert.True(t, hasCompletion(completer.Complete("request browser-completion probe "), "alpha"))
	live = "beta"
	assert.False(t, hasCompletion(completer.Complete("request browser-completion probe "), "alpha"))
	assert.True(t, hasCompletion(completer.Complete("request browser-completion probe b"), "beta"))
	text, found := completer.Explain("request browser-completion probe")
	assert.True(t, found)
	assert.Equal(t, explanation, text)
	assert.Nil(t, command.FindNode(tree, []string{"request", "browser-completion", "probe"}).ValueHints)
}

// TestWebExplanationReadsTheNode reads the web terminal's explanation of two
// plugin commands whose registrations complete their arguments, so the
// completer answers each from the per-request copy WithArgCompletion makes of
// its node. Each registration carries an explanation of its own: the node
// that declares a description answers that description, and the node that
// declares none answers no explanation, since the node is the one source of a
// command's help (spec cli-command-rationalization-families AC-99, AC-102).
// MUTATION: fill a blank explanation from the registry in WithArgCompletion.
// The registry's separate tree supplies a different description for both paths.
func TestWebExplanationReadsTheNode(t *testing.T) {
	const nodeExplanation = "Read the example plugin's state."
	const registeredExplanation = "An explanation the registration carries and the node does not."
	publishFixtureCommands(t, "zz-web-explanation-fixture", []rpc.CommandDecl{{Name: "show example"}, {Name: "show bare"}}, map[string]externalyang.FixtureNode{
		"show example": {Explanation: registeredExplanation},
		"show bare":    {Explanation: registeredExplanation},
	})
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	tree := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", Children: map[string]*command.Node{
			"example": {Name: "example", WireMethod: "ze-example:show", Description: nodeExplanation},
			"bare":    {Name: "bare", WireMethod: "ze-example:bare"},
		}},
	}}
	fixture := process.NewProcess(plugin.PluginConfig{Name: "zz-web-explanation-fixture"})
	for _, res := range server.Dispatcher().Registry().Register(fixture, []plugindispatch.CommandDef{
		{Name: "show example", Completable: true},
		{Name: "show bare", Completable: true},
	}) {
		require.True(t, res.OK, "fixture command %q: %s", res.Name, res.Error)
	}
	for _, path := range []string{"show example", "show bare"} {
		registered := server.Dispatcher().Registry().Lookup(path)
		require.NotNil(t, registered)
		require.Equal(t, registeredExplanation, registered.Description)
	}
	completer := webCompletionSource(tree, server.WithArgCompletion, serverDispatcher(server, "web"))(t.Context(), plugin.CallerIdentity{Username: "operator"})
	text, found := completer.Explain("show example")
	assert.True(t, found)
	assert.Equal(t, nodeExplanation, text)
	text, found = completer.Explain("show bare")
	assert.False(t, found, "a node that declares no description answered %q", text)
	assert.Empty(t, text)
	assert.Empty(t, tree.Children["show"].Children["bare"].Description, "the explanation must not be written into the shared tree")
}
