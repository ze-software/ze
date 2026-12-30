// Design: docs/guide/monitoring.md -- VPP failure lifecycle Prometheus metrics.
// Related: lifecycle.go -- state transitions, loss declarations, adoptions, withdrawals, and restarts.

package vpp

import (
	"sync"

	"github.com/ze-software/ze/internal/core/metrics"
)

const (
	vppStarterZe      = "ze"
	vppStarterSystemd = "systemd"

	metricLabelCause   = "cause"
	metricLabelMethod  = "method"
	metricLabelStarter = "starter"
	metricLabelState   = "state"
)

var allLifecycleStates = []LifecycleState{
	LifecycleStarting,
	LifecycleReady,
	LifecycleLost,
	LifecycleVerifying,
	LifecycleTerminating,
	LifecycleRestarting,
	LifecycleReconfiguring,
	LifecycleBackoff,
	LifecycleWithdrawn,
	LifecycleStabilizing,
}

type vppLifecycleMetrics struct {
	regPtr      *metrics.Registry
	losses      metrics.CounterVec
	restarts    metrics.CounterVec
	adoptions   metrics.Counter
	withdrawals metrics.CounterVec
	state       metrics.GaugeVec
}

var (
	lifecycleMetricsMu     sync.Mutex
	lifecycleMetricsHolder *vppLifecycleMetrics
)

func activeLifecycleMetrics() *vppLifecycleMetrics {
	ptr := metricsRegPtr.Load()
	if ptr == nil {
		return nil
	}
	if *ptr == nil {
		return nil
	}
	reg := *ptr

	lifecycleMetricsMu.Lock()
	defer lifecycleMetricsMu.Unlock()
	if lifecycleMetricsHolder != nil && lifecycleMetricsHolder.regPtr == ptr {
		return lifecycleMetricsHolder
	}
	m := &vppLifecycleMetrics{
		regPtr:      ptr,
		losses:      reg.CounterVec("ze_vpp_losses_total", "VPP dataplane losses declared by cause.", []string{metricLabelCause}),
		restarts:    reg.CounterVec("ze_vpp_restarts_total", "VPP process restarts by start method and starter.", []string{metricLabelMethod, metricLabelStarter}),
		adoptions:   reg.Counter("ze_vpp_adoptions_total", "VPP same-process form (1) adoptions completed."),
		withdrawals: reg.CounterVec("ze_vpp_withdrawals_total", "VPP dataplane withdrawals declared by reason.", []string{metricLabelReason}),
		state:       reg.GaugeVec("ze_vpp_lifecycle_state", "Current VPP failure lifecycle state (1 for active state, 0 otherwise).", []string{metricLabelState}),
	}
	for _, st := range allLifecycleStates {
		m.state.With(st.String()).Set(0)
	}
	lifecycleMetricsHolder = m
	return m
}

func recordVPPLifecycleState(to LifecycleState) {
	m := activeLifecycleMetrics()
	if m == nil {
		return
	}
	for _, st := range allLifecycleStates {
		if st == to {
			m.state.With(st.String()).Set(1)
		} else {
			m.state.With(st.String()).Set(0)
		}
	}
}

func clearVPPLifecycleState() {
	m := activeLifecycleMetrics()
	if m == nil {
		return
	}
	for _, st := range allLifecycleStates {
		m.state.With(st.String()).Set(0)
	}
}

func recordVPPLossMetric(cause string) {
	if cause == "" {
		return
	}
	if m := activeLifecycleMetrics(); m != nil {
		m.losses.With(cause).Inc()
	}
}

func recordVPPRestartMetric(method, starter string) {
	if method == "" {
		return
	}
	if starter == "" {
		return
	}
	if m := activeLifecycleMetrics(); m != nil {
		m.restarts.With(method, starter).Inc()
	}
}

func recordVPPAdoptionMetric() {
	if m := activeLifecycleMetrics(); m != nil {
		m.adoptions.Inc()
	}
}

func recordVPPWithdrawalMetric(reason string) {
	if reason == "" {
		return
	}
	if m := activeLifecycleMetrics(); m != nil {
		m.withdrawals.With(reason).Inc()
	}
}
