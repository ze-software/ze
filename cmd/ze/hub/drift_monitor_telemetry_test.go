// Design: docs/architecture/diagnostics/production-diagnostics.md -- background drift metrics
// Related: register_telemetry.go -- the metrics.StartExporter seam this test drives

//go:build ze_telemetry

package hub

import (
	"log/slog"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/metrics"
)

// TestStartExporterSeamBindsDriftMetrics starts the exporter as BGP does when a
// reload adds both blocks: through metrics.StartExporter, with no exporter that
// the hub prepared.
//
// VALIDATES: AC-1. The seam gives its registry to the drift monitor, and a config
// with no telemetry gives it none.
// PREVENTS: drift metrics absent until a restart after such a reload, and a panic
// on the nil registry of a config with no telemetry.
func TestStartExporterSeamBindsDriftMetrics(t *testing.T) {
	keepDriftMonitor(t)
	clearActiveTelemetryExporter(nil)
	t.Cleanup(func() { clearActiveTelemetryExporter(nil) })

	require.NotPanics(t, func() {
		reg, closer := metrics.StartExporter(map[string]any{}, slog.Default())
		require.Nil(t, reg)
		require.Nil(t, closer)
	})

	var lc net.ListenConfig
	free, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(free.Addr().String())
	require.NoError(t, err)
	require.NoError(t, free.Close())

	tree := zeconfig.NewTree()
	prometheus := tree.GetOrCreateContainer("telemetry").GetOrCreateContainer("prometheus")
	prometheus.Set("enabled", "true")
	server := zeconfig.NewTree()
	server.Set("ip", "127.0.0.1")
	server.Set("port", port)
	prometheus.AddListEntry("server", "main", server)

	reg, closer := metrics.StartExporter(tree.ToMap(), slog.Default())
	require.NotNil(t, reg)
	t.Cleanup(func() { require.NoError(t, closer.Close()) })
	requireDriftMetrics(t, reg)
}
