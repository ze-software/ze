package metrics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/metrics"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	registry "github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestMetricsShowWithRegistry verifies handler returns Prometheus text when registry available.
//
// VALIDATES: AC-1 — bgp metrics values returns Prometheus text format output.
// PREVENTS: Handler returning empty or wrong format when metrics are available.
func TestMetricsShowWithRegistry(t *testing.T) {
	// Set up a Prometheus registry with a test metric
	reg := metrics.NewPrometheusRegistry()
	reg.Counter("test_counter_total", "A test counter").Inc()

	old := registry.GetMetricsRegistry()
	registry.SetMetricsRegistry(reg)
	defer registry.SetMetricsRegistry(old)

	ctx := &plugindispatch.CommandContext{}
	resp, err := handleMetricsValues(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected map[string]any data")
	output, ok := data["metrics"].(string)
	require.True(t, ok, "expected string in metrics field")
	assert.Contains(t, output, "test_counter_total")
}

// TestMetricsShowNoRegistry verifies handler returns error when no registry.
//
// VALIDATES: AC-3 — bgp metrics values with no metrics registry returns error.
// PREVENTS: Panic when telemetry is disabled and registry is nil.
func TestMetricsShowNoRegistry(t *testing.T) {
	old := registry.GetMetricsRegistry()
	registry.SetMetricsRegistry(nil)
	defer registry.SetMetricsRegistry(old)

	ctx := &plugindispatch.CommandContext{}
	resp, err := handleMetricsValues(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "metrics not available")
}

// TestMetricsListWithRegistry verifies handler returns metric names only.
//
// VALIDATES: AC-2 — bgp metrics list returns metric name strings only.
// PREVENTS: Handler returning values or help text instead of just names.
func TestMetricsListWithRegistry(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	reg.Counter("test_list_total", "A test counter").Inc()
	reg.Gauge("test_gauge_value", "A test gauge").Set(42)
	reg.CounterVec("test_empty_vector_total", "A registered vector with no samples", []string{"label"})

	old := registry.GetMetricsRegistry()
	registry.SetMetricsRegistry(reg)
	defer registry.SetMetricsRegistry(old)

	ctx := &plugindispatch.CommandContext{}
	resp, err := handleMetricsList(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected map[string]any data")
	names, ok := data["names"].([]string)
	require.True(t, ok, "expected []string in names field")
	assert.Contains(t, names, "test_list_total")
	assert.Contains(t, names, "test_gauge_value")
	assert.Contains(t, names, "test_empty_vector_total")
}

// TestMetricsListNoRegistry verifies handler returns error when no registry.
//
// VALIDATES: AC-4 — bgp metrics list with no metrics registry returns error.
// PREVENTS: Panic when telemetry is disabled and registry is nil.
func TestMetricsListNoRegistry(t *testing.T) {
	old := registry.GetMetricsRegistry()
	registry.SetMetricsRegistry(nil)
	defer registry.SetMetricsRegistry(old)

	ctx := &plugindispatch.CommandContext{}
	resp, err := handleMetricsList(ctx, commandtest.Args())
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "metrics not available")
}
