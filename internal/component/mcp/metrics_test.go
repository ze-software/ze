package mcp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
)

// TestCountSourceRefusalPublishesPrometheusCounter verifies that
// CountSourceRefusal publishes ze_mcp_source_refused_total labeled by reason
// once a Prometheus registry is bound, and is a safe no-op before binding.
//
// VALIDATES: AC-24 (MCP source access refusal counter by reason).
// PREVENTS: Nil-pointer panic before telemetry startup or dropped refusal metrics.
func TestCountSourceRefusalPublishesPrometheusCounter(t *testing.T) {
	prev := mcpMetricsPtr.Load()
	t.Cleanup(func() { mcpMetricsPtr.Store(prev) })

	// No-op when no registry is bound yet.
	mcpMetricsPtr.Store(nil)
	CountSourceRefusal("denied")

	reg := metrics.NewPrometheusRegistry()
	bindMCPMetrics(reg)
	CountSourceRefusal("denied")
	CountSourceRefusal("not-allowed")
	CountSourceRefusal("not-allowed")

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
	reg.Handler().ServeHTTP(rec, req)
	body, err := io.ReadAll(rec.Body)
	require.NoError(t, err)
	text := string(body)
	require.Contains(t, text, `ze_mcp_source_refused_total{reason="denied"} 1`)
	require.Contains(t, text, `ze_mcp_source_refused_total{reason="not-allowed"} 2`)
}
