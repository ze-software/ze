// Design: docs/architecture/api/architecture.md -- gNMI observability
// Related: server.go -- gNMI server lifecycle

package gnmi

import (
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	loginRefusedReasonCredential = "credential"
	loginRefusedReasonLimit      = "limit"
)

type gnmiMetrics struct {
	requestsTotal      metrics.CounterVec
	errorsTotal        metrics.CounterVec
	subscribeActive    metrics.Gauge
	loginRefusedTotal  metrics.CounterVec
	sourceRefusedTotal metrics.CounterVec
}

func initGNMIMetrics(reg metrics.Registry) *gnmiMetrics {
	return &gnmiMetrics{
		requestsTotal:      reg.CounterVec("ze_gnmi_requests_total", "Total gNMI RPC requests.", []string{"rpc"}),
		errorsTotal:        reg.CounterVec("ze_gnmi_errors_total", "Total gNMI RPC errors.", []string{"rpc", "code"}),
		subscribeActive:    reg.Gauge("ze_gnmi_subscribe_active", "Active gNMI Subscribe streams."),
		loginRefusedTotal:  reg.CounterVec("ze_gnmi_login_refused_total", "Total gNMI login attempts refused.", []string{"reason"}),
		sourceRefusedTotal: reg.CounterVec("ze_gnmi_source_refused_total", "gNMI source access refusals, by reason (denied or not-allowed).", []string{"reason"}),
	}
}

func normalizeGNMISourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("environment gnmi", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: gnmi: default open source access policy failed: " + err.Error())
	}
	return open
}
