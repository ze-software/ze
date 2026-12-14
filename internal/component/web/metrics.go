// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- init registers bindWebMetrics with the plugin registry
// Related: server.go -- counts source access refusals at TCP accept

package web

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const webMetricsHookName = "web"

type webMetrics struct {
	sourceRefusedTotal metrics.CounterVec
}

var webMetricsPtr atomic.Pointer[webMetrics]

// registerWebMetrics registers the deferred metrics callback with the plugin
// registry so ze_web_source_refused_total is published once a Prometheus
// registry exists.
func registerWebMetrics() {
	registry.InjectPluginMetrics(webMetricsHookName, bindWebMetrics)
}

// bindWebMetrics publishes the web source access refusal counter into reg.
func bindWebMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	webMetricsPtr.Store(&webMetrics{
		sourceRefusedTotal: reg.CounterVec(
			"ze_web_source_refused_total",
			"Web interface source access refusals, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	})
}

// countWebSourceRefusal increments ze_web_source_refused_total for reason.
// No-op while no metrics registry is bound.
func countWebSourceRefusal(reason string) {
	m := webMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefusedTotal.With(reason).Inc()
}

func normalizeWebSourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("environment web", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: web: default open source access policy failed: " + err.Error())
	}
	return open
}
