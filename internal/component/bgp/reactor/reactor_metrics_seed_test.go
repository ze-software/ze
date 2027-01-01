// Design: docs/architecture/core-design.md -- reactor-level Prometheus metrics

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
)

// VALIDATES: a scrape shows the counters that only the network instance labels
// from the start, at zero, for the default and for a named instance, and a
// removed instance takes them with it.
// PREVENTS: a dashboard that cannot tell "no peer was removed" from "not
// measured", because a labeled counter has no series before its first use.
func TestInstanceCountersAreScrapedBeforeTheyCount(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	r.SetMetricsRegistry(reg)
	require.NoError(t, r.StartWithContext(t.Context()))
	t.Cleanup(func() { stopAndWait(t, r) })
	require.NoError(t, r.ConfigureInstance("blue", 1001, "", nil, &Config{LocalAS: 65000, RouterID: 0x01020304}))

	counters := []string{
		"ze_peers_added_total",
		"ze_peers_removed_total",
		"ze_bgp_as_set_withdrawn_total",
		"ze_bgp_rs_prepend_applied_total",
		"ze_bgp_rs_large_control_community_stripped_total",
	}
	body := scrapePromMetrics(t, reg)
	for _, name := range counters {
		require.Contains(t, body, name+`{network_instance="default"} 0`+"\n")
		require.Contains(t, body, name+`{network_instance="blue"} 0`+"\n")
	}

	require.NoError(t, r.RemoveInstance("blue"))
	body = scrapePromMetrics(t, reg)
	for _, name := range counters {
		require.Contains(t, body, name+`{network_instance="default"} 0`+"\n")
		require.NotContains(t, body, name+`{network_instance="blue"}`)
	}
}
