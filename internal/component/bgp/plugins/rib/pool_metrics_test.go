// Design: docs/plugin-development/metrics.md -- ze_attr_pool_* gauges
// Related: rib.go -- updatePoolMetrics
// Related: pool/scheduled_pools_test.go -- every pool is in pool.AllNamedPools

package rib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/metrics"
)

// TestEveryRIBPoolHasGauges scrapes the attribute pool gauges and looks for one
// series per pool. TestEveryRIBPoolIsScheduledForCompaction proves that the
// list read here holds every pool the plugin creates.
//
// VALIDATES: each ze_attr_pool_* gauge has one series per pool, labels and
// rib-out included, under the name `show metrics pool` uses.
// PREVENTS: a pool that operators cannot graph because a second list omits it.
func TestEveryRIBPoolHasGauges(t *testing.T) {
	old := metricsPtr.Load()
	defer metricsPtr.Store(old)
	reg := metrics.NewPrometheusRegistry()
	SetMetricsRegistry(reg)

	updatePoolMetrics(metricsPtr.Load())

	body := scrapeRIBMetrics(t, reg)
	require.Contains(t, body, `ze_attr_pool_slots_used{pool="labels"} `)
	require.Contains(t, body, `ze_attr_pool_slots_used{pool="rib-out"} `)
	named := pool.AllNamedPools()
	for _, gauge := range []string{
		"ze_attr_pool_intern_total", "ze_attr_pool_dedup_hits_total", "ze_attr_pool_slots_used",
	} {
		for _, p := range named {
			require.Contains(t, body, gauge+`{pool="`+p.Name()+`"} `)
		}
		require.Equal(t, len(named), strings.Count(body, "\n"+gauge+"{"), "%s: one series per pool", gauge)
	}
}
