// Design: docs/architecture/api/commands.md -- a typed selector parameter reaches the command that requires it
package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestGeneratedToolSelectorParameterReachesTheCommand asks whether a tools/call
// that gives the selector parameter the tool declares runs the command on it,
// when the command itself declares the leaf, as `clear bgp rib in` does.
//
// Method: the generated call is written by the MCP server and dispatched by the
// real dispatcher, because a stub cannot give the selector guard's refusal.
//
// VALIDATES: the handler sees the selector the client sent.
// PREVENTS: "clear demo rib in requires a selector" answered to a client that
// sent one.
// MUTATION: return nil at the top of placeSelector (plugin/server).
func TestGeneratedToolSelectorParameterReachesTheCommand(t *testing.T) {
	const name = "clear demo rib in"
	d := plugindispatch.NewDispatcher()
	var peers []string
	require.NoError(t, d.RegisterWithOptions(name, func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		peers = append(peers, ctx.PeerSelector())
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{"cleared": true}), nil
	}, "Clear one table", plugindispatch.RegisterOptions{
		RequiresSelector: true,
		ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true})),
		},
	}))
	s := &server{
		dispatch: func(_ context.Context, _ plugin.CallerIdentity, input string) (*plugin.Response, error) {
			return d.Dispatch(&plugindispatch.CommandContext{}, input)
		},
		commands: func() ([]CommandInfo, error) {
			return []CommandInfo{{Name: name, Params: []ParamInfo{{Name: "selector", Type: "string", Required: true}}}}, nil
		},
	}
	for _, selector := range []string{"*", "192.0.2.7"} {
		t.Run(selector, func(t *testing.T) {
			peers = nil
			args, err := json.Marshal(map[string]string{"action": "rib in", "selector": selector})
			require.NoError(t, err)
			result := s.dispatchGenerated("clear demo", map[string]bool{"rib in": false}, args)
			assert.NotContains(t, result, "isError", "the call was refused: %v", result)
			assert.Equal(t, []string{selector}, peers)
		})
	}
}
