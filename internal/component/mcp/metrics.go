// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- init registers bindMCPMetrics with the plugin registry

package mcp

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
)

const mcpMetricsHookName = "mcp"

type mcpMetrics struct {
	sourceRefusedTotal metrics.CounterVec
}

var mcpMetricsPtr atomic.Pointer[mcpMetrics]

// registerMCPMetrics registers the deferred metrics callback with the plugin
// registry so ze_mcp_source_refused_total is published once a Prometheus
// registry exists.
func registerMCPMetrics() {
	registry.InjectPluginMetrics(mcpMetricsHookName, bindMCPMetrics)
}

// bindMCPMetrics publishes the MCP source access refusal counter into reg.
func bindMCPMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	mcpMetricsPtr.Store(&mcpMetrics{
		sourceRefusedTotal: reg.CounterVec(
			"ze_mcp_source_refused_total",
			"MCP server source access refusals, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	})
}

// CountSourceRefusal increments ze_mcp_source_refused_total for reason
// ("denied" or "not-allowed"). Used as the sourceaccess.Counters.Report
// callback on the hub's MCP listener. No-op while no metrics registry is bound.
// Safe for concurrent use.
func CountSourceRefusal(reason string) {
	m := mcpMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefusedTotal.With(reason).Inc()
}
