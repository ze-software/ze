// Design: docs/architecture/web-interface.md -- looking glass login refusal metrics
// Related: auth.go -- counts credential and rate-limit refusals
// Related: register.go -- init registers bindLGMetrics with the plugin registry
// Related: server.go -- counts source access refusals at TCP accept

package lg

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	// lgMetricsHookName is the key registry.InjectPluginMetrics stores this
	// component's metrics callback under.
	lgMetricsHookName = "looking-glass"

	// lgRefusedReasonCredential labels a refused credential (wrong secret,
	// wrong password, unknown user, or login-service exclusion).
	lgRefusedReasonCredential = "credential"

	// lgRefusedReasonLimit labels a login rejected by the per-client refused-login
	// rate limiter before credential verification.
	lgRefusedReasonLimit = "limit"
)

// lgMetrics holds Prometheus counters published by internal/component/lg.
type lgMetrics struct {
	loginRefusedTotal  metrics.CounterVec
	sourceRefusedTotal metrics.CounterVec
}

// lgMetricsPtr holds the active Prometheus metric set for the looking glass.
// It is nil until a metrics registry is installed by telemetry startup.
var lgMetricsPtr atomic.Pointer[lgMetrics]

// registerLGMetrics registers the deferred metrics callback with the plugin
// registry so ze_lg_login_refused_total is published once a Prometheus registry
// exists.
func registerLGMetrics() {
	registry.InjectPluginMetrics(lgMetricsHookName, bindLGMetrics)
}

// bindLGMetrics publishes the looking-glass refusal counters into reg.
func bindLGMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	lgMetricsPtr.Store(&lgMetrics{
		loginRefusedTotal: reg.CounterVec(
			"ze_lg_login_refused_total",
			"Looking glass login attempts refused, by reason (credential or limit).",
			[]string{"reason"},
		),
		sourceRefusedTotal: reg.CounterVec(
			"ze_lg_source_refused_total",
			"Looking glass source access refusals, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	})
}

// countLGLoginRefused increments ze_lg_login_refused_total for reason. No-op
// while no metrics registry is bound.
func countLGLoginRefused(reason string) {
	m := lgMetricsPtr.Load()
	if m == nil {
		return
	}
	m.loginRefusedTotal.With(reason).Inc()
}

// countLGSourceRefusal increments ze_lg_source_refused_total for reason. No-op
// while no metrics registry is bound.
func countLGSourceRefusal(reason string) {
	m := lgMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefusedTotal.With(reason).Inc()
}

func normalizeLGSourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("environment looking-glass", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: lg: default open source access policy failed: " + err.Error())
	}
	return open
}
