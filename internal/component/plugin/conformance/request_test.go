package conformance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// VALIDATES: request plugin conformance completes accepted external plugin
// names in sorted order, withdraws them on server stop, and refuses empty or
// unconfigured names without fabricating a conformance report.
// PREVENTS: tab completion offering stale names after stop or admission
// refusals returning a non-nil checks payload.
func TestRequestConformanceCompletionAndAdmissionGuards(t *testing.T) {
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(srv.Stop)

	srv.SetAcceptedExternalPlugins([]plugin.PluginConfig{
		{Name: "zeta", Run: "sh ./zeta.sh", WorkDir: t.TempDir()},
		{Name: "alpha", Run: "sh ./alpha.sh", WorkDir: t.TempDir()},
		{Name: "no-run", Run: "   "},
	})

	got := completeAcceptedExternalPlugins(srv, nil)
	require.Len(t, got, 2)
	assert.Equal(t, "alpha", got[0].Value)
	assert.Equal(t, "zeta", got[1].Value)

	ctx := &plugindispatch.CommandContext{Server: srv}
	resp, err := handleRequestConformance(ctx, commandtest.Args())
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Nil(t, resp.Data)

	resp, err = handleRequestConformance(ctx, commandtest.Args("unknown-endpoint"))
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Nil(t, resp.Data)
	assert.Contains(t, err.Error(), "unknown-endpoint")

	srv.Stop()
	assert.Empty(t, completeAcceptedExternalPlugins(srv, nil))
}
