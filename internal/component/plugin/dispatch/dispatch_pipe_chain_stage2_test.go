// Design: docs/architecture/cli/output-and-pipes.md -- lazy server propagation of get/depth/recursive/status/summary.
package dispatch

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestServerPropagatesDeclaredZoomAndDepthToHandlerAndRenderer proves that
// declared get, depth, recursive, status, and summary overrides reach both
// builtin handlers (ValidatedArgs.PipeOperations / CommandContext.PipeOperations)
// and plugin processes (rpc.ExecuteCommandInput.Pipe), that renderDepth and
// didGet survive partitionPipeChain into applyAnswerStep rendering, and that
// override answer shapes are enforced on both builtins and plugins.
//
// VALIDATES: AC-4, AC-5 plugin server lazy propagation and override contracts.
// PREVENTS: stripped depth/recursive overrides re-collapsing deeper payloads,
// declared get failing ShapeDoc validation on downstream row operators, or
// plugin summary overrides bypassing CheckOverrideAnswer.
func TestServerPropagatesDeclaredZoomAndDepthToHandlerAndRenderer(t *testing.T) {
	resetPipeOperationRegistries(t)

	const builtinCmd = "show stage2 tree"
	const shapeOwner = "stage2-shape-test"
	require.NoError(t, command.RegisterPluginShapes(shapeOwner, []command.PluginShape{
		{Command: builtinCmd, Shape: command.ShapeDoc},
	}))
	t.Cleanup(func() { command.UnregisterPluginShapes(shapeOwner) })

	command.RegisterPipeFilters([]string{builtinCmd},
		command.PipeFilter{Name: "get", Description: "Extract nested branch", Argument: command.ArgText},
		command.PipeFilter{Name: "depth", Description: "Expand to nesting depth", Argument: command.ArgCount},
		command.PipeFilter{Name: "recursive", Description: "Expand all nesting depths", Argument: command.ArgNone},
		command.PipeFilter{Name: "status", Description: "Show health status", Argument: command.ArgNone},
		command.PipeFilter{Name: "summary", Description: "Show compact summary", Argument: command.ArgNone},
	)

	deepDoc := plugin.Map{
		"router": "r1",
		"level1": map[string]any{
			"level2": map[string]any{
				"alpha":       1,
				"beta":        2,
				"gamma":       3,
				"leaf-marker": "deep-visible-value",
			},
		},
	}

	t.Run("builtin receives depth/recursive and renderer preserves requested depth", func(t *testing.T) {
		var sawOps []command.PipeOperation
		d := NewDispatcher()
		require.NoError(t, d.Register(builtinCmd, func(ctx *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
			assert.Equal(t, ctx.PipeOperations(), validated.PipeOperations())
			sawOps = validated.PipeOperations()
			return &plugin.Response{Status: plugin.StatusDone, Data: deepDoc}, nil
		}, "stage2 tree"))

		// Default depth (2 for single vertical record) summarizes level2 instead of showing leaf-marker.
		defaultResp, err := d.Dispatch(&CommandContext{Username: "alice"}, builtinCmd+" | text")
		require.NoError(t, err)
		var defaultText string
		require.NoError(t, json.Unmarshal([]byte(dataOf(t, defaultResp)), &defaultText))
		assert.NotContains(t, defaultText, "deep-visible-value", "default depth 2 collapses depth-2 nested object")

		// Declared | depth 3 reaches handler AND keeps depth 3 in renderer.
		depthResp, err := d.Dispatch(&CommandContext{Username: "alice"}, builtinCmd+" | depth 3 | text")
		require.NoError(t, err)
		depthVal, recursive := command.PipeDepth(sawOps)
		assert.Equal(t, 3, depthVal)
		assert.False(t, recursive)
		var depthText string
		require.NoError(t, json.Unmarshal([]byte(dataOf(t, depthResp)), &depthText))
		assert.Contains(t, depthText, "deep-visible-value", "renderDepth=3 must survive declared depth partition")

		// Declared | recursive reaches handler AND removes depth cap in renderer.
		recResp, err := d.Dispatch(&CommandContext{Username: "alice"}, builtinCmd+" | recursive | text")
		require.NoError(t, err)
		depthVal, recursive = command.PipeDepth(sawOps)
		assert.Equal(t, 0, depthVal)
		assert.True(t, recursive)
		var recText string
		require.NoError(t, json.Unmarshal([]byte(dataOf(t, recResp)), &recText))
		assert.Contains(t, recText, "deep-visible-value", "recursive renderDepth must survive declared partition")
	})

	t.Run("builtin declared get resets ShapeDoc so downstream row operators run", func(t *testing.T) {
		var sawPaths []string
		d := NewDispatcher()
		require.NoError(t, d.Register(builtinCmd, func(_ *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
			sawPaths = command.PipeGetPaths(validated.PipeOperations())
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data: plugin.Map{"items": []any{
					map[string]any{"name": "p1", "state": "up"},
					map[string]any{"name": "p2", "state": "down"},
				}},
			}, nil
		}, "stage2 tree"))

		resp, err := d.Dispatch(&CommandContext{Username: "alice"}, builtinCmd+" | get items | where state == up | count")
		require.NoError(t, err)
		assert.Equal(t, []string{"items"}, sawPaths)
		assert.Equal(t, float64(1), chainCountOf(t, resp))
	})

	t.Run("plugin process receives get/depth/recursive/summary/status and enforces override shape", func(t *testing.T) {
		const pluginCmd = "show stage2 plugin-tree"
		command.RegisterPipeFilters([]string{pluginCmd},
			command.PipeFilter{Name: "get", Description: "Extract nested branch", Argument: command.ArgText},
			command.PipeFilter{Name: "depth", Description: "Expand depth", Argument: command.ArgCount},
			command.PipeFilter{Name: "recursive", Description: "Expand all depths", Argument: command.ArgNone},
			command.PipeFilter{Name: "status", Description: "Show status", Argument: command.ArgNone},
			command.PipeFilter{Name: "summary", Description: "Show summary", Argument: command.ArgNone},
		)

		d := NewDispatcher()
		var requested [3]rpc.ExecuteCommandInput
		deepJSON, marshalErr := json.Marshal(deepDoc)
		require.NoError(t, marshalErr)
		done := registerExecuteCommandTarget(t, d, pluginCmd, 3, func(call int, input *rpc.ExecuteCommandInput) (*rpc.ExecuteCommandOutput, error) {
			requested[call] = *input
			switch call {
			case 0:
				return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: deepJSON}, nil
			case 1:
				return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: json.RawMessage(`{"healthy":true}`)}, nil
			default:
				// Deliberately return a JSON array for | summary (overrideDocument requires an object).
				return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: json.RawMessage(`[{"bad":"array"}]`)}, nil
			}
		})

		// Call 0: plugin receives get + depth 3 and renderer preserves depth 3.
		resp0, err := d.Dispatch(&CommandContext{Username: "alice"}, pluginCmd+" | get level1 | depth 3 | text")
		require.NoError(t, err)
		var text0 string
		require.NoError(t, json.Unmarshal([]byte(dataOf(t, resp0)), &text0))
		assert.Contains(t, text0, "deep-visible-value")

		// Call 1: plugin receives status and object answer succeeds.
		resp1, err := d.Dispatch(&CommandContext{Username: "alice"}, pluginCmd+" | status")
		require.NoError(t, err)
		assert.JSONEq(t, `{"healthy":true}`, dataOf(t, resp1))

		// Call 2: plugin summary returning an array is refused by CheckOverrideAnswer.
		_, err = d.Dispatch(&CommandContext{Username: "alice"}, pluginCmd+" | summary")
		require.Error(t, err)
		_, isOperErr := errors.AsType[*opererr.Error](err)
		assert.True(t, isOperErr, "plugin summary shape violation must return *opererr.Error, got %T: %v", err, err)

		require.NoError(t, <-done)
		assert.Equal(t, []rpc.PipeOperation{
			{Name: "get", Args: []string{"level1"}},
			{Name: "depth", Args: []string{"3"}},
		}, requested[0].Pipe)
		assert.Equal(t, []rpc.PipeOperation{{Name: "status"}}, requested[1].Pipe)
		assert.Equal(t, []rpc.PipeOperation{{Name: "summary"}}, requested[2].Pipe)
	})
}
