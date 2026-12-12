//go:build ze_web

// Design: docs/architecture/cli/command-completion.md -- live browser arguments.

package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestWebCompletionUsesLiveArgumentProducer asks a real registered builtin
// completer through the browser overlay, preserving the shared tree and help.
// MUTATION: omit the argument-tree call in completer; live names disappear.
func TestWebCompletionUsesLiveArgumentProducer(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)
	live := "alpha"
	require.NoError(t, server.Dispatcher().RegisterWithOptions("request browser-completion probe", func(*pluginserver.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		t.Fatal("completion executed the command")
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
	}, "Inspect live completion values", pluginserver.RegisterOptions{
		Complete: func(*pluginserver.Server, []string) []pluginserver.Completion {
			return []pluginserver.Completion{{Value: live, ShortHelp: "Configured plugin"}}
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
// MUTATION: have CommandRegistry.Register keep def.Description and restore
// the help fill AC-102 deleted, so the per-request copy takes the
// registration's explanation where its node declares none; "show bare" then
// answers the registration's text.
func TestWebExplanationReadsTheNode(t *testing.T) {
	const nodeExplanation = "Read the example plugin's state."
	const registeredExplanation = "An explanation the registration carries and the node does not."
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
	for _, res := range server.Dispatcher().Registry().Register(fixture, []pluginserver.CommandDef{
		{Name: "show example", Description: registeredExplanation, Completable: true},
		{Name: "show bare", Description: registeredExplanation, Completable: true},
	}) {
		require.True(t, res.OK, "fixture command %q: %s", res.Name, res.Error)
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
