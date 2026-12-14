// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register.go -- init registers bindSSHMetrics with the plugin registry
// Related: ssh.go -- counts source access refusals at TCP accept

package ssh

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const sshMetricsHookName = "ssh"

type sshMetrics struct {
	sourceRefusedTotal metrics.CounterVec
}

var sshMetricsPtr atomic.Pointer[sshMetrics]

// registerSSHMetrics registers the deferred metrics callback with the plugin
// registry so ze_ssh_source_refused_total is published once a Prometheus
// registry exists.
func registerSSHMetrics() {
	registry.InjectPluginMetrics(sshMetricsHookName, bindSSHMetrics)
}

// bindSSHMetrics publishes the SSH source access refusal counter into reg.
func bindSSHMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	sshMetricsPtr.Store(&sshMetrics{
		sourceRefusedTotal: reg.CounterVec(
			"ze_ssh_source_refused_total",
			"SSH source access refusals, by reason (denied or not-allowed).",
			[]string{"reason"},
		),
	})
}

// countSSHSourceRefusal increments ze_ssh_source_refused_total for reason.
// No-op while no metrics registry is bound.
func countSSHSourceRefusal(reason string) {
	m := sshMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefusedTotal.With(reason).Inc()
}

func normalizeSourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("environment ssh", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: ssh: default open source access policy failed: " + err.Error())
	}
	return open
}
