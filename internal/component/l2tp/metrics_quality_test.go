// Design: docs/architecture/l2tp/l2tp-10-metrics.md -- echo quality added up over all logins
// Related: metrics_sessions_test.go -- the same promise for the session metrics

package l2tp

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
)

// qualityScrape returns the lines /metrics serves for the echo quality, comments
// left out.
func qualityScrape(t *testing.T, reg *metrics.PrometheusRegistry) []string {
	t.Helper()
	var lines []string
	for line := range strings.SplitSeq(cqmAPIScrape(t, reg), "\n") {
		for _, name := range []string{"ze_l2tp_lcp_echo_rtt_seconds", "ze_l2tp_lcp_echo_loss_ratio", "ze_l2tp_bucket_state"} {
			if strings.HasPrefix(line, name) {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

// requireBucketStates checks the whole of ze_l2tp_bucket_state: one series for
// each state, and no other.
func requireBucketStates(t *testing.T, reg *metrics.PrometheusRegistry, established, negotiating, down int) {
	t.Helper()
	var states []string
	for _, line := range qualityScrape(t, reg) {
		if strings.HasPrefix(line, "ze_l2tp_bucket_state") {
			states = append(states, line)
		}
	}
	require.ElementsMatch(t, []string{
		fmt.Sprintf(`ze_l2tp_bucket_state{state="established"} %d`, established),
		fmt.Sprintf(`ze_l2tp_bucket_state{state="negotiating"} %d`, negotiating),
		fmt.Sprintf(`ze_l2tp_bucket_state{state="down"} %d`, down),
	}, states)
}

// VALIDATES: the echo quality metrics name no login, and serve the same number
// of series after a bucket of one login as after a bucket of fifty.
// PREVENTS: a scrape that lists who is connected, and one set of series for each
// subscriber of a router.
func TestQualityMetricsNameNoLoginAndStayBounded(t *testing.T) {
	registry, binding := cqmAPIBinding(t)
	// One echo is due in a bucket, so a bucket with an answer lost nothing.
	observer, generation := newObserverFixture(t, observerConfig{
		Metrics: binding, MaxSessions: 50, EventRingSize: 4, MaxLogins: 50, BucketCount: 2,
		EchoInterval: BucketInterval,
	})
	at := time.Unix(1000, 0)
	finishBucket := func(login string) {
		birth := cqmAPIBirth(t)
		cqmAPIEstablished(t, observer, generation, birth, login, at)
		observer.observeEvent(generation, cqmAPIEvent(birth, ObserverEventEchoRTT, at.Add(BucketInterval), 13*time.Millisecond), login)
	}

	finishBucket("alice@isp.example")
	one := qualityScrape(t, registry)
	require.NotEmpty(t, one)
	for _, private := range []string{"alice", "isp.example", "username="} {
		require.NotContains(t, cqmAPIScrape(t, registry), private)
	}

	for i := range 49 {
		finishBucket(fmt.Sprintf("user%d@isp.example", i))
	}
	fifty := qualityScrape(t, registry)
	require.Len(t, fifty, len(one), "the number of series grew with the logins")
	require.NotContains(t, cqmAPIScrape(t, registry), "isp.example")
	require.Contains(t, fifty, "ze_l2tp_lcp_echo_rtt_seconds_count 50")
	require.Contains(t, fifty, "ze_l2tp_lcp_echo_loss_ratio_count 50")
	require.Contains(t, fifty, `ze_l2tp_lcp_echo_loss_ratio_bucket{le="0"} 50`)
	requireBucketStates(t, registry, 50, 0, 0)
}

// VALIDATES: the loss histogram keeps a line that lost nothing apart from one
// that lost some echoes and from one that lost most.
// PREVENTS: bounds that count a clean line and a bad one alike.
func TestLossHistogramSeparatesCleanFromBad(t *testing.T) {
	registry, binding := cqmAPIBinding(t)
	observer, generation := newObserverFixture(t, observerConfig{
		Metrics: binding, MaxSessions: 3, EventRingSize: 4, MaxLogins: 3, BucketCount: 2,
		EchoInterval: BucketInterval / 10,
	})
	at := time.Unix(1000, 0)
	for login, answered := range map[string]int{"clean": 10, "poor": 8, "bad": 1} {
		birth := cqmAPIBirth(t)
		for i := range answered {
			observer.observeEvent(generation, cqmAPIEvent(birth, ObserverEventEchoRTT, at.Add(time.Duration(i)*BucketInterval/10), time.Millisecond), login)
		}
		observer.observeEvent(generation, cqmAPIEvent(birth, ObserverEventEchoRTT, at.Add(BucketInterval), time.Millisecond), login)
	}
	lines := qualityScrape(t, registry)
	for _, bucket := range []struct {
		bound string
		count int
	}{{"0", 1}, {"0.01", 1}, {"0.05", 1}, {"0.1", 1}, {"0.25", 2}, {"0.5", 2}, {"1", 3}, {"+Inf", 3}} {
		require.Contains(t, lines, fmt.Sprintf(`ze_l2tp_lcp_echo_loss_ratio_bucket{le=%q} %d`, bucket.bound, bucket.count))
	}
}

// VALIDATES: a bucket counts as loss when a session was up and got no answer in
// it, and not when the login had no session.
// PREVENTS: a subscriber who switches the router off for a night being counted as
// hundreds of dead lines when it comes back.
func TestLossHistogramLeavesOutTheTimeWithoutASession(t *testing.T) {
	registry, binding := cqmAPIBinding(t)
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		rig.observer.attachMetrics(binding)

		birth := rig.up(rigLogin)
		for range 100 { // The answer of second 100 finishes a bucket of 99 answers.
			time.Sleep(time.Second)
			rig.event(birth, ObserverEventEchoRTT, rigLogin, rigRTT)
		}
		rig.event(birth, ObserverEventSessionDown, rigLogin, 0)
		time.Sleep(time.Hour)

		// The first answer finishes the bucket of the last one, and the hour.
		birth = rig.up(rigLogin)
		time.Sleep(time.Second)
		rig.event(birth, ObserverEventEchoRTT, rigLogin, rigRTT)

		// This session stays up in silence for a bucket and more.
		time.Sleep(250 * time.Second)
		rig.event(birth, ObserverEventEchoRTT, rigLogin, rigRTT)
	})
	lines := qualityScrape(t, registry)
	require.Contains(t, lines, `ze_l2tp_lcp_echo_loss_ratio_bucket{le="0.01"} 1`, "the first bucket lost one echo of 100")
	require.Contains(t, lines, `ze_l2tp_lcp_echo_loss_ratio_bucket{le="0.5"} 1`)
	require.Contains(t, lines, "ze_l2tp_lcp_echo_loss_ratio_count 4",
		"two buckets with one answer and the silent bucket, and none for the hour without a session")
	require.Contains(t, lines, "ze_l2tp_lcp_echo_rtt_seconds_count 3", "a bucket with no answer has no round-trip time")
}

// VALIDATES: the state gauge counts each tracked login once, in the state of its
// last finished bucket. A login that finished none is not counted, an evicted one
// no longer is, and Stop leaves zero.
// PREVENTS: a count that only grows, or that a second Stop takes below zero.
func TestBucketStateCountsTrackedLogins(t *testing.T) {
	registry, binding := cqmAPIBinding(t)
	requireBucketStates(t, registry, 0, 0, 0)
	generation := cqmAPIGeneration(t)
	observer := cqmAPIObserver(t, generation, binding, 4, 2)
	at := time.Unix(1000, 0)
	echo := func(login string, after time.Duration) {
		observer.observeEvent(generation, cqmAPIEvent(cqmAPIBirth(t), ObserverEventEchoRTT, at.Add(after), time.Millisecond), login)
	}

	alice := cqmAPIBirth(t)
	cqmAPIEstablished(t, observer, generation, alice, "alice", at)
	requireBucketStates(t, registry, 0, 0, 0)
	echo("alice", BucketInterval)
	requireBucketStates(t, registry, 1, 0, 0)

	// No address was assigned to bob, so his login is still negotiating.
	echo("bob", 0)
	echo("bob", BucketInterval)
	requireBucketStates(t, registry, 1, 1, 0)

	// Another session of alice finishes the bucket in which hers went down.
	observer.observeEvent(generation, cqmAPIEvent(alice, ObserverEventSessionDown, at.Add(BucketInterval), 0), "alice")
	requireBucketStates(t, registry, 1, 1, 0)
	echo("alice", 2*BucketInterval)
	requireBucketStates(t, registry, 0, 1, 1)

	// carol takes the slot of bob, and finished no bucket yet.
	echo("carol", 2*BucketInterval)
	require.Nil(t, observer.LoginSamples("bob"))
	requireBucketStates(t, registry, 0, 0, 1)

	observer.Stop()
	requireBucketStates(t, registry, 0, 0, 0)
	observer.Stop()
	requireBucketStates(t, registry, 0, 0, 0)
}

// VALIDATES: an observer that gets its registry late counts the logins that
// already finished a bucket, and never moves to a later registry.
// PREVENTS: a count that goes below zero when such a login is evicted.
func TestBucketStateCountsLoginsOfALateRegistry(t *testing.T) {
	registry, binding := cqmAPIBinding(t)
	generation := cqmAPIGeneration(t)
	observer := cqmAPIObserver(t, generation, nil, 4, 2)
	at := time.Unix(1000, 0)
	birth := cqmAPIBirth(t)
	cqmAPIEstablished(t, observer, generation, birth, "alice", at)
	observer.observeEvent(generation, cqmAPIEvent(birth, ObserverEventEchoRTT, at.Add(BucketInterval), time.Millisecond), "alice")
	cqmAPIEstablished(t, observer, generation, cqmAPIBirth(t), "bob", at)

	observer.attachMetrics(binding)
	requireBucketStates(t, registry, 1, 0, 0)
	laterRegistry, later := cqmAPIBinding(t)
	observer.attachMetrics(later)
	requireBucketStates(t, registry, 1, 0, 0)
	requireBucketStates(t, laterRegistry, 0, 0, 0)

	observer.Stop()
	requireBucketStates(t, registry, 0, 0, 0)
}

// VALIDATES: a login that is not UTF-8 is tracked like any other, and the scrape
// still answers.
// PREVENTS: a login that a peer chose reaching the metrics as a label again, which
// Prometheus refuses.
func TestLoginThatIsNotUTF8IsTracked(t *testing.T) {
	registry, binding := cqmAPIBinding(t)
	generation := cqmAPIGeneration(t)
	observer := cqmAPIObserver(t, generation, binding, 2, 1)
	at := time.Unix(1000, 0)
	birth := cqmAPIBirth(t)
	login := string([]byte{0xff})
	cqmAPIEstablished(t, observer, generation, birth, login, at)
	observer.observeEvent(generation, cqmAPIEvent(birth, ObserverEventEchoRTT, at.Add(BucketInterval), time.Millisecond), login)
	require.Len(t, observer.LoginSamples(login), 1)
	requireBucketStates(t, registry, 1, 0, 0)
}
