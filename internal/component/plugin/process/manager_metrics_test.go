package process

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// scrapeMetrics returns the Prometheus text exposition from the given registry.
func scrapeMetrics(t *testing.T, reg *metrics.PrometheusRegistry) string {
	t.Helper()
	ts := httptest.NewServer(reg.Handler())
	defer ts.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL, http.NoBody)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // test-only URL
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(body)
}

// TestPluginMetricsRegistered verifies that all 3 plugin metrics are created
// from the registry when SetMetricsRegistry is called on ProcessManager.
//
// VALIDATES: AC-1/AC-2/AC-3 prerequisite -- metrics are registered with Prometheus.
// PREVENTS: Metrics not appearing in scrape output.
func TestPluginMetricsRegistered(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	pm := NewProcessManager(nil)
	pm.SetMetricsRegistry(reg)

	// Create a process and trigger all three metric types.
	proc := NewProcess(plugin.PluginConfig{Name: "test-plugin"})
	require.NoError(t, pm.Add(keytest.Default("test-plugin"), proc))

	// Trigger status gauge via stage change.
	proc.SetStage(plugin.StageRunning)

	// Trigger restart and delivery counters directly.
	// Vec metrics only appear in scrape output after first label use.
	pm.pmetrics.restarts.With("test-plugin").Inc()
	pm.pmetrics.delivered.With("test-plugin").Inc()

	body := scrapeMetrics(t, reg)
	assert.Contains(t, body, "ze_plugin_status", "status gauge should be registered")
	assert.Contains(t, body, "ze_plugin_restarts_total", "restart counter should be registered")
	assert.Contains(t, body, "ze_plugin_events_delivered_total", "delivery counter should be registered")
}

// TestPluginStatusMetric verifies that the status gauge updates on stage transitions.
//
// VALIDATES: AC-1 -- ze_plugin_status{plugin=X} reflects running state.
// VALIDATES: AC-4 -- ze_plugin_status{plugin=X} reflects stopped state (stage 0).
// PREVENTS: Stale gauge values after stage transitions.
func TestPluginStatusMetric(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	pm := NewProcessManager(nil)
	pm.SetMetricsRegistry(reg)

	proc := NewProcess(plugin.PluginConfig{Name: "test-status"})
	require.NoError(t, pm.Add(keytest.Default("test-status"), proc))

	// Stage transitions: Init (0) -> Registration (1) -> Running (6)
	proc.SetStage(plugin.StageRegistration)
	body := scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_status{plugin="test-status"} 1`,
		"status gauge should show stage 1 (Registration)")

	proc.SetStage(plugin.StageRunning)
	body = scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_status{plugin="test-status"} 6`,
		"status gauge should show stage 6 (Running)")

	// Back to Init (simulates restart/stopped)
	proc.SetStage(plugin.StageInit)
	body = scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_status{plugin="test-status"} 0`,
		"status gauge should show stage 0 (Init) after reset")
}

// TestPluginRestartMetric verifies that the restart counter increments on respawn.
//
// VALIDATES: AC-2 -- ze_plugin_restarts_total{plugin=X} increments by 1.
// PREVENTS: Restart counter not incrementing or wrong label.
func TestPluginRestartMetric(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()

	configs := []plugin.PluginConfig{{
		Name:     "cycle",
		Internal: true,
	}}
	pm := NewProcessManager(configs)
	pm.SetMetricsRegistry(reg)

	pm.ctx, pm.cancel = context.WithCancel(t.Context())
	defer pm.cancel()
	// Every Respawn starts an engine goroutine, and only Stop joins them. Without
	// this the last respawn's goroutine outlives the test and races whatever a later
	// test does to a package var it reads, the plugin logger among them.
	defer pm.Stop()

	// First respawn should increment counter.
	_, err := pm.Restart(keytest.Default("cycle"))
	require.NoError(t, err)

	body := scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_restarts_total{plugin="cycle"} 1`,
		"restart counter should be 1 after first respawn")

	// Second respawn should increment to 2.
	_, err = pm.Restart(keytest.Default("cycle"))
	require.NoError(t, err)

	body = scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_restarts_total{plugin="cycle"} 2`,
		"restart counter should be 2 after second respawn")
}

// TestPluginEventDeliveryMetric verifies that the delivery counter increments
// when events are successfully enqueued via Deliver().
//
// VALIDATES: AC-3 -- ze_plugin_events_delivered_total{plugin=X} increments.
// PREVENTS: Delivery counter not wired into Deliver() path.
func TestPluginEventDeliveryMetric(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	pm := NewProcessManager(nil)
	pm.SetMetricsRegistry(reg)

	proc := NewProcess(plugin.PluginConfig{Name: "deliver-test"})
	require.NoError(t, pm.Add(keytest.Default("deliver-test"), proc))

	// Start delivery goroutine so Deliver() can enqueue.
	proc.StartDelivery(t.Context())
	defer proc.Stop()

	// Deliver 3 events.
	for range 3 {
		ok := proc.Deliver(EventDelivery{Output: "test-event"})
		require.True(t, ok, "Deliver should succeed")
	}

	body := scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_events_delivered_total{plugin="deliver-test"} 3`,
		"delivery counter should be 3 after 3 deliveries")
}

// TestPluginMetricsNilRegistry verifies that ProcessManager handles nil
// registry gracefully -- no panics, no metrics.
//
// VALIDATES: AC-6 -- no panic when metrics registry not set.
// PREVENTS: Nil pointer dereference when metrics disabled.
func TestPluginMetricsNilRegistry(t *testing.T) {
	pm := NewProcessManager(nil)
	// No SetMetricsRegistry call -- registry stays nil.

	proc := NewProcess(plugin.PluginConfig{Name: "test-plugin"})
	require.NoError(t, pm.Add(keytest.Default("test-plugin"), proc))

	// Must not panic on stage change.
	assert.NotPanics(t, func() {
		proc.SetStage(plugin.StageRunning)
	})
}

// TestPluginMetricsDeletedOnDisable verifies that the status gauge label is
// deleted when a plugin is disabled due to respawn limit exceeded.
//
// VALIDATES: AC-5 -- ze_plugin_status{plugin=X} label deleted (metric absent).
// PREVENTS: Stale gauge values for disabled plugins.
func TestPluginMetricsDeletedOnDisable(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()

	configs := []plugin.PluginConfig{{
		Name:     "crash-metrics",
		Internal: true,
		Run:      "crash",
	}}
	pm := NewProcessManager(configs)
	pm.SetMetricsRegistry(reg)

	// Seed delivery counter before disable to verify it survives.
	pm.pmetrics.delivered.With("crash-metrics").Inc()

	// Exhaust respawn limit to trigger disable.
	// Each successful Respawn() increments the restart counter (manager.go:412).
	// RespawnLimit=5: first 5 calls succeed (counter=5), 6th hits limit and disables.
	pm.ctx, pm.cancel = context.WithCancel(t.Context())
	defer pm.cancel()
	// See TestPluginRestartMetric: Stop is what joins the engine goroutines these
	// respawns start.
	defer pm.Stop()
	for range RespawnLimit + 1 {
		_, _ = pm.Restart(keytest.Default("crash-metrics"))
	}

	// Plugin should be disabled.
	require.True(t, pm.IsDisabled(keytest.Default("crash-metrics")))

	body := scrapeMetrics(t, reg)

	// Status gauge should NOT contain the disabled plugin.
	assert.NotContains(t, body, `ze_plugin_status{plugin="crash-metrics"}`,
		"disabled plugin should have its status label deleted")

	// Restart and delivery counters should be preserved for post-mortem monitoring.
	// Counters must not be deleted mid-lifetime (breaks rate() queries).
	assert.Contains(t, body, `ze_plugin_restarts_total{plugin="crash-metrics"} 5`,
		"restart counter should be preserved after disable for post-mortem")
	assert.Contains(t, body, `ze_plugin_events_delivered_total{plugin="crash-metrics"} 1`,
		"delivery counter should be preserved after disable for post-mortem")
}

// TestRespawnLimitDeleteStatusLabelSurvivesConcurrentSetStage verifies that
// hitting the respawn limit deletes ze_plugin_status{plugin=name} cleanly even
// while concurrent goroutines hammer SetStage on the live process, while all
// counters survive.
//
// VALIDATES: spec-plugin-restart-bounded-and-configuration-true AC-5 --
// leaf statusMu serializes deletePluginStatusLabel against wireMetrics's
// stageChange re-checking proc.metricHooks, so ze_plugin_status stays absent
// after disable while restarts, delivered, failed, and slow counters survive.
// PREVENTS: an in-flight SetStage re-creating ze_plugin_status after
// clearMetricHooks and deletePluginStatusLabel ran on a live disabled process.
func TestRespawnLimitDeleteStatusLabelSurvivesConcurrentSetStage(t *testing.T) {
	const name = "test-metrics-concurrent-disable"
	const label = `plugin="` + name + `"`

	registerRunEngine(t, name, func(conn net.Conn) int {
		drainUntilClosed(conn)
		return 0
	})

	for range 8 {
		reg := metrics.NewPrometheusRegistry()
		pm := NewProcessManager([]plugin.PluginConfig{{
			Name:     name,
			Internal: true,
			Encoder:  "json",
		}})
		pm.SetMetricsRegistry(reg)
		require.NoError(t, pm.Start())

		pm.pmetrics.delivered.With(name).Inc()
		pm.pmetrics.failed.With(name).Inc()
		pm.pmetrics.slow.With(name).Inc()

		for range RespawnLimit {
			_, err := pm.Restart(keytest.Default(name))
			require.NoError(t, err)
		}

		live := pm.Get(keytest.Default(name))
		require.NotNil(t, live)
		live.SetStage(plugin.StageRunning)

		const workerCount = 4
		started := make(chan struct{}, workerCount)
		stopWorkers := make(chan struct{})
		afterDone := make(chan struct{})
		var disabled atomic.Bool
		var afterCount atomic.Int64
		var afterOnce sync.Once
		var workers sync.WaitGroup

		for range workerCount {
			workers.Go(func() {
				signaled := false
				stage := plugin.StageRunning
				for {
					select {
					case <-stopWorkers:
						return
					default:
					}
					live.SetStage(stage)
					if stage == plugin.StageRunning {
						stage = plugin.StageConfig
					} else {
						stage = plugin.StageRunning
					}
					if !signaled {
						signaled = true
						started <- struct{}{}
					}
					if disabled.Load() && afterCount.Add(1) >= 64 {
						afterOnce.Do(func() { close(afterDone) })
					}
				}
			})
		}

		for range workerCount {
			<-started
		}

		_, err := pm.Restart(keytest.Default(name))
		require.ErrorIs(t, err, ErrRespawnLimitExceeded)
		require.True(t, pm.IsDisabled(keytest.Default(name)))

		disabled.Store(true)
		<-afterDone
		close(stopWorkers)
		workers.Wait()

		body := scrapeMetrics(t, reg)
		assert.NotContains(t, body, "ze_plugin_status{"+label+"}",
			"ze_plugin_status was re-created by concurrent SetStage after disable")
		assert.Contains(t, body, "ze_plugin_restarts_total{"+label+"} 5",
			"restart counter must survive disable")
		assert.Contains(t, body, "ze_plugin_events_delivered_total{"+label+"} 1",
			"delivered counter must survive disable")
		assert.Contains(t, body, "ze_plugin_delivery_failures_total{"+label+"} 1",
			"delivery failure counter must survive disable")
		assert.Contains(t, body, "ze_plugin_delivery_slow_batches_total{"+label+"} 1",
			"delivery slow counter must survive disable")

		pm.Stop()
	}
}

// TestDeliveryQueueDepthAndBackpressureMetrics verifies that
// ze_plugin_delivery_queue_depth tracks queued events while a consumer is
// paused, returns to 0 once drained, and that
// ze_plugin_delivery_backpressure_waits_total stays 0 below the queue ceiling
// and increments when a producer blocks at the ceiling.
//
// VALIDATES: spec-bus-observer-delivery-decoupling AC-4, AC-6 -- queue depth
// gauge rises/falls with queue occupancy, backpressure counter counts only
// ceiling waits, and unconfiguring deletes the depth gauge while retaining
// the backpressure counter.
// PREVENTS: missing queue-depth or backpressure-wait Prometheus series or
// stale depth gauges after plugin removal.
func TestDeliveryQueueDepthAndBackpressureMetrics(t *testing.T) {
	const name = "queue-metrics-plugin"

	reg := metrics.NewPrometheusRegistry()
	pm := NewProcessManager([]plugin.PluginConfig{{
		Name:             name,
		Internal:         true,
		DeliveryQueueMax: plugin.MinDeliveryQueueMax,
	}})
	pm.SetMetricsRegistry(reg)

	entered := make(chan struct{})
	release := make(chan struct{})
	var enterOnce sync.Once
	var released atomic.Bool
	releaseBridge := func() {
		if released.CompareAndSwap(false, true) {
			close(release)
		}
	}
	defer releaseBridge()

	proc := NewProcess(plugin.PluginConfig{
		Name:             name,
		DeliveryQueueMax: plugin.MinDeliveryQueueMax,
	})
	proc.bridge = rpc.NewDirectBridge()
	proc.bridge.SetDeliverEvents(func([]string) error {
		enterOnce.Do(func() { close(entered) })
		<-release
		return nil
	})
	proc.bridge.SetReady()

	require.NoError(t, pm.Add(keytest.Default(name), proc))
	proc.StartDelivery(t.Context())
	defer func() {
		releaseBridge()
		proc.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = proc.Wait(waitCtx)
	}()

	// Park deliveryLoop inside the first DirectBridge delivery.
	require.True(t, proc.Deliver(EventDelivery{Output: "ev-0"}))
	<-entered

	// Enqueue 10 items below ceiling: depth must reflect 10, backpressure waits 0.
	const partialBurst = 10
	for range partialBurst {
		require.True(t, proc.Deliver(EventDelivery{Output: "ev-below"}))
	}
	body := scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_delivery_queue_depth{plugin="`+name+`"} 10`)
	assert.NotContains(t, body, `ze_plugin_delivery_backpressure_waits_total{plugin="`+name+`"}`)

	// Fill the remaining slots up to MinDeliveryQueueMax: still 0 backpressure waits.
	for range plugin.MinDeliveryQueueMax - partialBurst {
		require.True(t, proc.Deliver(EventDelivery{Output: "ev-fill"}))
	}
	body = scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_delivery_queue_depth{plugin="`+name+`"} 64`)
	assert.NotContains(t, body, `ze_plugin_delivery_backpressure_waits_total{plugin="`+name+`"}`)

	// One more DeliverContext hits the ceiling, increments the backpressure
	// counter, and returns false promptly once canceled.
	waitCtx, cancelWait := context.WithCancel(t.Context())
	done := make(chan bool, 1)
	go func() {
		done <- proc.DeliverContext(waitCtx, EventDelivery{Output: "ev-blocked"})
	}()
	require.Eventually(t, func() bool {
		return proc.DoctorRecord(time.Now()).Delivery.BackpressureWaits == 1
	}, 5*time.Second, time.Millisecond)
	cancelWait()
	require.False(t, <-done)

	body = scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_delivery_backpressure_waits_total{plugin="`+name+`"} 1`)

	// Release the consumer, wait for deliveryLoop to begin draining the full
	// queue so DrainEvents's own barrier does not hit the ceiling, then drain
	// completely: depth must return to 0 with backpressure waits still at 1.
	releaseBridge()
	require.Eventually(t, func() bool {
		return proc.eventQueue.Len() < plugin.MinDeliveryQueueMax
	}, 5*time.Second, time.Millisecond)
	require.NoError(t, proc.DrainEvents(t.Context()))

	body = scrapeMetrics(t, reg)
	assert.Contains(t, body, `ze_plugin_delivery_queue_depth{plugin="`+name+`"} 0`)
	assert.Contains(t, body, `ze_plugin_delivery_backpressure_waits_total{plugin="`+name+`"} 1`)

	// Stopping and unconfiguring deletes the depth gauge while preserving the counter.
	proc.clearMetricHooks()
	proc.Stop()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	require.NoError(t, proc.Wait(stopCtx))
	if err := pm.Remove(keytest.Default(name)); err != nil {
		t.Error(err)
	}
	if err := pm.Unconfigure(keytest.Default(name)); err != nil {
		t.Error(err)
	}

	body = scrapeMetrics(t, reg)
	assert.NotContains(t, body, `ze_plugin_delivery_queue_depth{plugin="`+name+`"}`)
	assert.Contains(t, body, `ze_plugin_delivery_backpressure_waits_total{plugin="`+name+`"} 1`)
}
