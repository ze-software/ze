// Design: docs/architecture/api/architecture.md -- a structured selector reaches the command that requires it.
package grpc

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestGRPCSelectorParameterReachesTheCommand asks whether a selector given as a
// structured parameter runs a command that requires one. The API engine under
// the gRPC client is the one REST execute calls, so the answer holds for both.
//
// Method: the joined gRPC fixture over the real dispatcher. The engine writes
// the parameter in two ways: in the command's own form when the request names
// the bare path, and as a keyword suffix when the request already holds
// arguments. The second puts a selector declared above the command after it.
// The fixture commands are read-only because the client has no credential.
//
// VALIDATES: each request runs the handler on the selector it carried.
// PREVENTS: "requires a selector" answered to a client that sent one.
// MUTATION: return nil at the top of placeSelector (plugin/server).
func TestGRPCSelectorParameterReachesTheCommand(t *testing.T) {
	const trailing, anchored = "show api-trailing-fixture", "show api-anchored-fixture detail"
	selector := func(anchor string) command.ArgDef {
		return commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true, Anchor: anchor}))
	}
	family := commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{KeywordOnly: true}))
	level := commandtest.Must(command.NewUintArg("level", 8, nil, command.ArgOptions{Mandatory: true}))
	declared := map[string][]command.ArgDef{
		trailing: {selector(""), family},
		anchored: {selector("api-anchored-fixture"), level},
	}
	dispatcher := pluginserver.NewDispatcher()
	metas := make([]api.CommandMeta, 0, len(declared))
	for path, defs := range declared {
		require.NoError(t, dispatcher.RegisterWithOptions(path, func(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"peer": ctx.PeerSelector()}), nil
		}, "Read one peer", pluginserver.RegisterOptions{ReadOnly: true, RequiresSelector: true, ArgDefs: defs}))
		meta := api.CommandMeta{Name: path, ReadOnly: true, ArgDefs: defs}
		for _, arg := range command.InvocationArgs(defs) {
			meta.Params = append(meta.Params, api.ParamMeta{Name: arg.Name, Type: "string", Anchor: arg.Anchor})
		}
		metas = append(metas, meta)
	}
	engine := api.NewAPIEngine(func(_ context.Context, _ api.CallerIdentity, input string) (*plugin.Response, error) {
		return dispatcher.Dispatch(&pluginserver.CommandContext{}, input)
	}, func() ([]api.CommandMeta, error) { return metas, nil }, nil, nil)
	client, _ := startTestServerWithEngine(t, "", engine)

	for _, input := range []struct{ name, command string }{
		{"bare path", trailing},
		{"path with an argument", trailing + " family ipv4/unicast"},
		{"selector above the command, path with an argument", anchored + " 2"},
	} {
		t.Run(input.name, func(t *testing.T) {
			response, err := client.Execute(t.Context(), &zepb.CommandRequest{Command: input.command, Params: map[string]string{"selector": "192.0.2.7"}})
			require.NoError(t, err)
			require.Equal(t, api.StatusDone, response.Status, response.Error)
			require.JSONEq(t, `{"peer":"192.0.2.7"}`, string(response.Data))
		})
	}
}
