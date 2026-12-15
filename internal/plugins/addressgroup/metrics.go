// Design: docs/architecture/address-group-owner.md -- address-group owner Prometheus metrics
// Related: owner.go -- increments refresh outcomes and updates member/age gauges

package addressgroup

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
)

type ownerMetrics struct {
	refreshOutcomes metrics.CounterVec
	members         metrics.GaugeVec
	dataAge         metrics.GaugeVec
}

var ownerMetricsPtr atomic.Pointer[ownerMetrics]

// setMetricsRegistry registers the address-group owner's Prometheus metrics.
// Called once by the plugin registry via Registration.ConfigureMetrics.
func setMetricsRegistry(reg metrics.Registry) {
	ownerMetricsPtr.Store(&ownerMetrics{
		refreshOutcomes: reg.CounterVec(
			"ze_address_group_refresh_outcomes_total",
			"Sourced policy address-group refresh outcomes by source kind (url, dns, country) and outcome.",
			[]string{fieldSource, "outcome"},
		),
		members: reg.GaugeVec(
			"ze_address_group_members",
			"Stored raw member count per sourced policy address group and address family (ipv4, ipv6).",
			[]string{fieldGroup, "family"},
		),
		dataAge: reg.GaugeVec(
			"ze_address_group_data_age_seconds",
			"Age in seconds since the last successful validation of each sourced policy address group.",
			[]string{fieldGroup},
		),
	})
}

func countOutcome(source, outcome string) {
	if m := ownerMetricsPtr.Load(); m != nil {
		m.refreshOutcomes.With(source, outcome).Inc()
	}
}

func setGroupMembersMetric(group string, ipv4Count, ipv6Count int) {
	if m := ownerMetricsPtr.Load(); m != nil {
		m.members.With(group, "ipv4").Set(float64(ipv4Count))
		m.members.With(group, "ipv6").Set(float64(ipv6Count))
	}
}

func setGroupDataAgeMetric(group string, ageSeconds float64) {
	if m := ownerMetricsPtr.Load(); m != nil {
		m.dataAge.With(group).Set(ageSeconds)
	}
}
