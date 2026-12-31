// Design: docs/architecture/fleet-interface.md -- fleet stream and render failure metrics

package fleetui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
)

type failingTemplateComponent struct{}

func (failingTemplateComponent) Render(context.Context, io.Writer) error {
	return errors.New("render boom")
}

func readPrometheusMetric(t *testing.T, reg *metrics.PrometheusRegistry, name string) (float64, bool) {
	t.Helper()

	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code)

	for line := range strings.SplitSeq(rec.Body.String(), "\n") {
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		if after, ok := strings.CutPrefix(line, name+" "); ok {
			val, err := strconv.ParseFloat(strings.TrimSpace(after), 64)
			require.NoError(t, err, "metric line %q", line)
			return val, true
		}
	}
	return 0, false
}

// TestFleetPageMetrics validates ze_web_fleet_streams_open and
// ze_web_fleet_render_failures_total: open streams raise and decrement the same
// gauge instance on every exit path, refused streams never raise it, render
// errors increment the failure counter while normal/error-state pages do not,
// and nil metrics registry leaves counting as a safe no-op.
func TestFleetPageMetrics(t *testing.T) {
	t.Cleanup(func() { bindFleetMetrics(nil) })

	// With no metrics registry, counting does nothing and does not fail.
	bindFleetMetrics(nil)
	leaveUnbound := enterFleetStream()
	leaveUnbound()
	countFleetRenderFailure()

	reg := metrics.NewPrometheusRegistry()
	bindFleetMetrics(reg)

	streamsOpenValue := func() float64 {
		val, _ := readPrometheusMetric(t, reg, "ze_web_fleet_streams_open")
		return val
	}
	renderFailuresValue := func() float64 {
		val, _ := readPrometheusMetric(t, reg, "ze_web_fleet_render_failures_total")
		return val
	}

	assert.Equal(t, float64(0), streamsOpenValue())
	assert.Equal(t, float64(0), renderFailuresValue())

	// Render failure increments ze_web_fleet_render_failures_total once.
	rec := httptest.NewRecorder()
	renderAnswer(t.Context(), rec, http.StatusOK, failingTemplateComponent{})
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Equal(t, float64(1), renderFailuresValue())

	// Rendering an unavailable/error-state page normally does not count as a render failure.
	parts := partsOf(newDashboardSource())
	parts.ActivityPart = nil
	okRec := getFleet(t, newFleetHandler(parts), pathEstate)
	assert.Equal(t, http.StatusOK, okRec.Code)
	assert.Equal(t, float64(1), renderFailuresValue())

	// Refused stream never raises ze_web_fleet_streams_open.
	src := newTestSource()
	src.feed.SetMax(0)
	refusedStream := getFleet(t, newEventStream(partsOf(src)), EventsPath+"?scope="+pathEstate)
	assert.Equal(t, http.StatusServiceUnavailable, refusedStream.Code)
	assert.Equal(t, float64(0), streamsOpenValue())

	// Open stream raises gauge to 1, then returns to 0 when the feed closes the subscription.
	live := openStream(t, pathEstate)
	assert.Equal(t, float64(1), streamsOpenValue())
	live.source.feed.Close()
	_, _ = live.reader.ReadString('\n') // wait for finishStream frame
	require.Eventually(t, func() bool { return streamsOpenValue() == 0 }, 2*time.Second, 10*time.Millisecond)

	// Open stream via live browser close also returns gauge to 0.
	live2 := openStream(t, pathEstate)
	assert.Equal(t, float64(1), streamsOpenValue())
	live2.close()
	require.Eventually(t, func() bool { return streamsOpenValue() == 0 }, 2*time.Second, 10*time.Millisecond)

	// A stream entered before a registry swap drops its own prior gauge, never pushing a new registry below 0.
	leaveBeforeSwap := enterFleetStream()
	reg2 := metrics.NewPrometheusRegistry()
	bindFleetMetrics(reg2)
	leaveBeforeSwap()
	val2, found2 := readPrometheusMetric(t, reg2, "ze_web_fleet_streams_open")
	if found2 {
		assert.Equal(t, float64(0), val2)
	}
	var _ templ.Component = failingTemplateComponent{}
	_ = opererr.New("a", "b", "c")
}
