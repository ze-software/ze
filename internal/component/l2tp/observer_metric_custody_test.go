// Design: docs/architecture/l2tp/l2tp-10-metrics.md -- an observer publishes into its own registry only

package l2tp

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
)

func cqmAPIBinding(t *testing.T) (*metrics.PrometheusRegistry, *l2tpMetrics) {
	t.Helper()
	previous := l2tpMetricsPtr.Load()
	t.Cleanup(func() { l2tpMetricsPtr.Store(previous) })
	registry := metrics.NewPrometheusRegistry()
	return registry, bindL2TPMetrics(registry)
}

func cqmAPIScrape(t *testing.T, registry *metrics.PrometheusRegistry) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	registry.Handler().ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), "GET", "/metrics", http.NoBody))
	require.Equal(t, http.StatusOK, recorder.Code)
	return recorder.Body.String()
}

// MUTATION: looking up the replaceable metric pointer at bucket close writes
// to the replacement registry and loses the original observer's measurement.
func TestObserverMetricsStayWithOriginalPhysicalBinding(t *testing.T) {
	originalRegistry, original := cqmAPIBinding(t)
	generation := cqmAPIGeneration(t)
	observer := cqmAPIObserver(t, generation, original, 2, 1)
	birth := cqmAPIBirth(t)
	at := time.Unix(1000, 0)
	cqmAPIEstablished(t, observer, generation, birth, "alice", at)
	require.Contains(t, cqmAPIScrape(t, originalRegistry), "ze_l2tp_lcp_echo_rtt_seconds_count 0\n", "a bucket that is not finished publishes no guessed sample")
	require.Contains(t, cqmAPIScrape(t, originalRegistry), "ze_l2tp_lcp_echo_loss_ratio_count 0\n")
	requireBucketStates(t, originalRegistry, 0, 0, 0)
	replacementRegistry, _ := cqmAPIBinding(t)
	observer.observeEvent(generation, cqmAPIEvent(birth, ObserverEventEchoRTT, at.Add(BucketInterval), 13*time.Millisecond), "alice")
	require.Contains(t, cqmAPIScrape(t, originalRegistry), "ze_l2tp_lcp_echo_rtt_seconds_count 1\n")
	require.Contains(t, cqmAPIScrape(t, originalRegistry), "ze_l2tp_lcp_echo_loss_ratio_count 1\n")
	requireBucketStates(t, originalRegistry, 1, 0, 0)
	require.Contains(t, cqmAPIScrape(t, replacementRegistry), "ze_l2tp_lcp_echo_rtt_seconds_count 0\n")
	require.Contains(t, cqmAPIScrape(t, replacementRegistry), "ze_l2tp_lcp_echo_loss_ratio_count 0\n")
	requireBucketStates(t, replacementRegistry, 0, 0, 0)
	observer.Stop()
	requireBucketStates(t, originalRegistry, 0, 0, 0)
	require.Contains(t, cqmAPIScrape(t, originalRegistry), "ze_l2tp_lcp_echo_rtt_seconds_count 1\n", "Stop keeps what the histogram counted")
	require.Contains(t, cqmAPIScrape(t, originalRegistry), "ze_l2tp_lcp_echo_loss_ratio_count 1\n")
	requireBucketStates(t, replacementRegistry, 0, 0, 0)
	require.Contains(t, cqmAPIScrape(t, replacementRegistry), "ze_l2tp_lcp_echo_rtt_seconds_count 0\n")
	require.Contains(t, cqmAPIScrape(t, replacementRegistry), "ze_l2tp_lcp_echo_loss_ratio_count 0\n")
	require.Len(t, observer.LoginSamples("alice"), 1, "Stop keeps the readonly quality history")
}

// MUTATION: an eviction or a Stop that clears the state gauge, or that takes away
// a login its observer never counted, changes what another observer counted.
func TestObserverMetricEvictionReleasesOnlyItsOwnInterest(t *testing.T) {
	registry, binding := cqmAPIBinding(t)
	olderGeneration, newerGeneration := cqmAPIGeneration(t), cqmAPIGeneration(t)
	older := cqmAPIObserver(t, olderGeneration, binding, 2, 1)
	newer := cqmAPIObserver(t, newerGeneration, binding, 2, 1)
	olderBirth, newerBirth := cqmAPIBirth(t), cqmAPIBirth(t)
	at := time.Unix(1000, 0)
	cqmAPIEstablished(t, older, olderGeneration, olderBirth, "alice", at)
	cqmAPIEstablished(t, newer, newerGeneration, newerBirth, "alice", at)
	newer.observeEvent(newerGeneration, cqmAPIEvent(newerBirth, ObserverEventEchoRTT, at.Add(BucketInterval), 13*time.Millisecond), "alice")
	measured := cqmAPIScrape(t, registry)
	require.Contains(t, measured, "ze_l2tp_lcp_echo_rtt_seconds_count 1\n")
	requireBucketStates(t, registry, 1, 0, 0)
	cqmAPIEstablished(t, older, olderGeneration, cqmAPIBirth(t), "bob", at)
	require.Nil(t, older.LoginSamples("alice"))
	require.Equal(t, measured, cqmAPIScrape(t, registry), "evicting a login that was not counted changes no count")

	// Both observers now count a login. Each takes back its own and no more.
	older.observeEvent(olderGeneration, cqmAPIEvent(cqmAPIBirth(t), ObserverEventEchoRTT, at.Add(BucketInterval), 13*time.Millisecond), "bob")
	requireBucketStates(t, registry, 2, 0, 0)
	older.Stop()
	afterOlderStop := cqmAPIScrape(t, registry)
	require.Contains(t, afterOlderStop, "ze_l2tp_lcp_echo_rtt_seconds_count 2\n", "Stop keeps what the histogram counted")
	require.Contains(t, afterOlderStop, "ze_l2tp_lcp_echo_loss_ratio_count 2\n")
	requireBucketStates(t, registry, 1, 0, 0)
	newer.Stop()
	newer.Stop()
	requireBucketStates(t, registry, 0, 0, 0)
	require.Len(t, newer.LoginSamples("alice"), 1)
}
