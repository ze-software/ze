package fixture

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: daemon/await-metric scrapes until one answer has every line, and a
// line is a whole sample.
// PREVENTS: a functional test that passes on the first scrape, before the state
// it waits for, or on a sample whose value only starts with the wanted one.
//
// MUTATION: compare with strings.Contains over the body, and the first answer
// (value 10) passes, so the count of scrapes is 1.
func TestDaemonAwaitMetricWaitsForTheWholeSample(t *testing.T) {
	var scrapes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		value := "10"
		if scrapes.Add(1) > 1 {
			value = "1"
		}
		if _, err := w.Write([]byte("# TYPE up gauge\nup{state=\"up\"} " + value + "\nup{state=\"down\"} 0\n")); err != nil {
			t.Errorf("write the answer: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	require.NoError(t, daemonAwaitMetric(t.Context(), []string{server.URL, `up{state="up"} 1`, `up{state="down"} 0`}))
	require.EqualValues(t, 2, scrapes.Load())
}

// VALIDATES: daemon/await-metric refuses a call that would pass on any answer.
// PREVENTS: a functional test that proves nothing.
//
// MUTATION: drop the check of len(args) or the one of the empty line, and that
// call scrapes.
func TestDaemonAwaitMetricRefusesACallWithNoLine(t *testing.T) {
	require.ErrorContains(t, daemonAwaitMetric(t.Context(), []string{"http://127.0.0.1:1"}), "usage")
	require.ErrorContains(t, daemonAwaitMetric(t.Context(), []string{"http://127.0.0.1:1", ""}), "empty line")
}
