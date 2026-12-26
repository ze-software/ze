package commit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// newDispatchContext creates a CommandContext with all init()-registered RPCs,
// simulating the production dispatch chain.
func newDispatchContext(reactor plugin.ReactorLifecycle) *plugindispatch.CommandContext {
	server, _ := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	server.SetCommitManager(transaction.NewCommitManager())
	return &plugindispatch.CommandContext{Server: server}
}

// TestDispatchBGPCommitList verifies "request commit list" dispatches through init() registration.
//
// VALIDATES: Dispatch chain reaches handleCommit via injected init() registration.
// PREVENTS: Commit handler not registered in dispatcher.
func TestDispatchBGPCommitList(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{})

	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "request commit list")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, 0, data["count"])
}

// TestDispatchBGPCommitStartEnd verifies commit start/end dispatches through init() registration.
//
// VALIDATES: Full commit lifecycle works through dispatch chain.
// PREVENTS: Named commit operations broken by init() registration.
func TestDispatchBGPCommitStartEnd(t *testing.T) {
	ctx := newDispatchContext(&mockReactor{})

	// Start
	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "request commit start test-dispatch")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)

	// End
	resp, err = ctx.Server.Dispatcher().Dispatch(ctx, "request commit end test-dispatch")
	require.NoError(t, err)
	assert.Equal(t, "done", resp.Status)
}
