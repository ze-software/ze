package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestShowRoute_RegisteredWireMethod verifies the object-rooted `ze-iface:show-route`
// RPC is installed and the pre-reorg `ze-show:ip-route` / `ze-show:kernel-routes`
// methods are gone (the kernel FIB read is now `show route`).
func TestShowRoute_RegisteredWireMethod(t *testing.T) {
	foundRoute := false
	for _, r := range pluginserver.AllBuiltinRPCs() {
		switch r.WireMethod {
		case "ze-iface:show-route":
			require.NotNil(t, r.Handler, "ze-iface:show-route handler must not be nil")
			foundRoute = true
		case "ze-show:ip-route", "ze-show:kernel-routes":
			t.Errorf("retired wire method %q is still registered after the object-rooting reorg", r.WireMethod)
		}
	}
	require.True(t, foundRoute, "ze-iface:show-route not registered via pluginserver.RegisterRPCs")
}

// TestHandleShowRoute_DispatchShape verifies the handler dispatches to the
// backend and wraps the result under the `routes` key.
func TestHandleShowRoute_DispatchShape(t *testing.T) {
	resp, err := handleShowRoute(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)

	if resp.Status == plugin.StatusError {
		msg := resp.Error
		assert.True(t,
			strings.Contains(msg, "no backend") ||
				strings.Contains(msg, "ListKernelRoutes") ||
				strings.Contains(msg, "route"),
			"error should name the missing capability: %q", msg,
		)
		return
	}

	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "Data should be map[string]any, got %T", resp.Data)
	_, hasRoutes := data["routes"]
	assert.True(t, hasRoutes, "response should carry the routes key")
}

// The prefix of `| limit prefix` is judged by its route-prefix kind before the
// handler runs, and a word typed after the command (the retired `limit <n>`
// included) by the dispatcher's CanonicalLine: tail_judgment_test.go proves
// both. A flag such as the retired `--limit` passes CanonicalLine unchanged
// and is refused by the daemon dispatcher before the handler runs:
// TestShowRouteDashLimitRefusedByTheDispatcher proves it.

// TestHandleShowRoute_LimitParsing verifies `| first <n>` rejects missing,
// non-positive, or non-numeric values.
func TestHandleShowRoute_LimitParsing(t *testing.T) {
	badPipe := [][]string{
		{},      // missing value
		{"0"},   // zero
		{"-5"},  // negative
		{"abc"}, // not a number
	}
	for _, args := range badPipe {
		resp, err := handleShowRoute(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpFirst, Args: args},
		}))
		require.NoError(t, err)
		require.NotNil(t, resp)
		assert.Equal(t, plugin.StatusError, resp.Status, "first args=%v should reject", args)
	}
}
