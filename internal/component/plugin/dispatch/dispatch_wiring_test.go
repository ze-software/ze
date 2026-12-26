// Design: docs/architecture/api/commands.md -- Dispatcher routes builtin and plugin commands.
// Related: command.go -- Dispatcher.Dispatch, Register, and CommandRegistry.

package dispatch

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestDispatcherRoutesBuiltinAndPluginCommands is the Phase 4 wiring test
// required by spec-plugin-server-split: it proves Dispatcher routes both a
// registered builtin handler and a registered plugin command through Dispatch
// with zero dependency on internal/component/plugin/server.
//
// VALIDATES: AC-4 wiring test across builtin and plugin-process command paths.
// PREVENTS: broken routing between Dispatcher, CommandRegistry, and plugin IPC
// after extracting package dispatch from plugin/server.
func TestDispatcherRoutesBuiltinAndPluginCommands(t *testing.T) {
	t.Parallel()

	d := NewDispatcher()

	// 1. Register and dispatch a builtin command.
	require.NoError(t, d.Register("show dispatch-wiring builtin", func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{"source": "builtin"},
		}, nil
	}, "Dispatch wiring builtin probe"))

	builtinCtx := &CommandContext{
		RequestContext: t.Context(),
		Sender:         plugin.OperatorSender(),
	}
	builtinResp, err := d.Dispatch(builtinCtx, "show dispatch-wiring builtin")
	require.NoError(t, err)
	require.NotNil(t, builtinResp)
	require.Equal(t, plugin.StatusDone, builtinResp.Status)
	builtinData, ok := builtinResp.Data.(plugin.Map)
	require.True(t, ok)
	require.Equal(t, "builtin", builtinData["source"])

	// 2. Register and dispatch a plugin command over a real IPC pipe.
	const pluginCmd = "show dispatch-wiring plugin"
	done := registerExecuteCommandTarget(t, d, pluginCmd, 1, func(_ int, in *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
		payload, marshalErr := json.Marshal(map[string]string{
			"source":  "plugin",
			"command": in.Command,
		})
		if marshalErr != nil {
			return nil, marshalErr
		}
		return &rpc.ExecuteCommandOutput{
			Status: "done",
			Data:   payload,
		}, nil
	})

	pluginCtx := &CommandContext{
		RequestContext: context.Background(),
		Sender:         plugin.OperatorSender(),
	}
	pluginResp, err := d.Dispatch(pluginCtx, pluginCmd)
	require.NoError(t, err)
	require.NotNil(t, pluginResp)
	require.Equal(t, plugin.StatusDone, pluginResp.Status)
	require.NoError(t, <-done)

	raw, isRaw := pluginResp.Data.(plugin.RawJSON)
	require.True(t, isRaw, "expected RawJSON from plugin document response, got %T", pluginResp.Data)
	var decoded map[string]string
	require.NoError(t, json.Unmarshal([]byte(raw), &decoded))
	require.Equal(t, "plugin", decoded["source"])
	require.Equal(t, pluginCmd, decoded["command"])
}
