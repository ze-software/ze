// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- init registers bindGRPCMetrics with the plugin registry
// Related: server.go -- counts source access refusals at TCP accept

package grpc

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const grpcMetricsHookName = "api-grpc"

type grpcMetrics struct {
	sourceRefusedTotal metrics.CounterVec
}

var grpcMetricsPtr atomic.Pointer[grpcMetrics]

// registerGRPCMetrics registers the deferred metrics callback with the plugin
// registry so ze_grpc_source_refused_total is published once a Prometheus
// registry exists.
func registerGRPCMetrics() {
	registry.InjectPluginMetrics(grpcMetricsHookName, bindGRPCMetrics)
}

// bindGRPCMetrics publishes the gRPC source access refusal counter into reg.
func bindGRPCMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	grpcMetricsPtr.Store(&grpcMetrics{
		sourceRefusedTotal: reg.CounterVec(
			"ze_grpc_source_refused_total",
			"gRPC API source access refusals, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	})
}

// countGRPCSourceRefusal increments ze_grpc_source_refused_total for reason.
// No-op while no metrics registry is bound.
func countGRPCSourceRefusal(reason string) {
	m := grpcMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefusedTotal.With(reason).Inc()
}

func normalizeGRPCSourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("environment api-server grpc", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: api-grpc: default open source access policy failed: " + err.Error())
	}
	return open
}
