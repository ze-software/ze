// Design: docs/architecture/api/commands.md -- an API surface writes the dispatched line into the rest-of-line leaf.
package hub

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestSystemDispatchAPIParameterIsTheCommandLine proves REST, gRPC and MCP
// reach `system dispatch` through the one parameter its model declares, the
// rest-of-line leaf `command` (ze-system-cmd.yang), and that the invocation
// they write from it (command.WriteInvocation, as api.buildInvocation and the
// MCP tool builder write it) binds the whole line to that leaf: a pipe, a
// quoted word and the word `command` inside the line stay words of the
// dispatched line.
//
// VALIDATES: the published parameter is `command`, and `{"command": <line>}`
// reaches the handler as Value("command") == <line>.
// PREVENTS: the retired rpc input `args` published as the parameter, or a
// written line whose pipe runs on the outer command or whose keyword is read
// as the first word of the dispatched command.
func TestSystemDispatchAPIParameterIsTheCommandLine(t *testing.T) {
	const path = "system dispatch"
	schema, err := yangloader.DefaultLoader()
	require.NoError(t, err)
	byPath, err := buildParamMeta(schema)
	require.NoError(t, err)
	require.Len(t, byPath[path], 1, "system dispatch publishes one parameter")
	require.Equal(t, "command", byPath[path][0].Name)

	var received []string
	dispatcher := plugindispatch.NewDispatcher()
	require.NoError(t, dispatcher.RegisterWithOptions(path, func(_ *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
		line, found := args.Value("command")
		require.True(t, found, "the line is bound to the command leaf")
		received = append(received, line)
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Dispatch a text command", plugindispatch.RegisterOptions{ReadOnly: true, ArgDefs: yangloader.PathToArgDefs(schema)[path]}))

	metadata := buildCommandMeta(dispatcher.Commands(), nil, byPath, nil, nil)
	require.Len(t, metadata, 1)
	definitions := make([]command.InvocationArg, 0, len(metadata[0].Params))
	for _, parameter := range metadata[0].Params {
		definitions = append(definitions, command.InvocationArg{
			Name: parameter.Name, Anchor: parameter.Anchor, Flag: parameter.Flag, PositionalOnly: parameter.PositionalOnly,
		})
	}

	lines := []string{"show version | json", "command list", `show bgp | match "a b"`}
	for _, line := range lines {
		var output textbuf.Buffer
		command.WriteInvocation(&output, strings.Fields(path), definitions, map[string]string{"command": line})
		invocation := output.String()
		response, dispatchErr := dispatcher.Dispatch(&plugindispatch.CommandContext{}, invocation)
		require.NoError(t, dispatchErr, "invocation %q", invocation)
		require.Equal(t, plugin.StatusDone, response.Status, "invocation %q", invocation)
		require.NotEmpty(t, received, "invocation %q reached no handler", invocation)
		require.Equal(t, line, received[len(received)-1], "invocation %q", invocation)
	}
	require.Len(t, received, len(lines))
}
