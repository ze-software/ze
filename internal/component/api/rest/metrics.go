// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- init registers bindRESTMetrics with the plugin registry
// Related: server.go -- counts source access refusals at TCP accept

package rest

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const restMetricsHookName = "api-rest"

type restMetrics struct {
	sourceRefusedTotal metrics.CounterVec
}

var restMetricsPtr atomic.Pointer[restMetrics]

// registerRESTMetrics registers the deferred metrics callback with the plugin
// registry so ze_rest_source_refused_total is published once a Prometheus
// registry exists.
func registerRESTMetrics() {
	registry.InjectPluginMetrics(restMetricsHookName, bindRESTMetrics)
}

// bindRESTMetrics publishes the REST source access refusal counter into reg.
func bindRESTMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	restMetricsPtr.Store(&restMetrics{
		sourceRefusedTotal: reg.CounterVec(
			"ze_rest_source_refused_total",
			"REST API source access refusals, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	})
}

// countRESTSourceRefusal increments ze_rest_source_refused_total for reason.
// No-op while no metrics registry is bound.
func countRESTSourceRefusal(reason string) {
	m := restMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefusedTotal.With(reason).Inc()
}

func normalizeRESTSourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("environment api-server rest", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: api-rest: default open source access policy failed: " + err.Error())
	}
	return open
}
