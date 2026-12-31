// Design: docs/architecture/fleet-interface.md -- fleet web metrics (ze_web_fleet_streams_open, ze_web_fleet_render_failures_total)
// Related: register.go -- registers bindFleetMetrics during init()

package fleetui

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/metrics"
)

const fleetMetricsHookName = "web-fleet"

type fleetMetrics struct {
	streamsOpen         metrics.Gauge
	renderFailuresTotal metrics.Counter
}

var fleetMetricsPtr atomic.Pointer[fleetMetrics]

func registerFleetMetrics() {
	registry.InjectPluginMetrics(fleetMetricsHookName, bindFleetMetrics)
}

func bindFleetMetrics(reg metrics.Registry) {
	if reg == nil {
		fleetMetricsPtr.Store(nil)
		return
	}
	fleetMetricsPtr.Store(&fleetMetrics{
		streamsOpen: reg.Gauge(
			"ze_web_fleet_streams_open",
			"How many fleet event streams the hub serves now.",
		),
		renderFailuresTotal: reg.Counter(
			"ze_web_fleet_render_failures_total",
			"How many fleet answers failed to render, so the browser got an error instead of a page or fragment.",
		),
	})
}

// enterFleetStream increments ze_web_fleet_streams_open on the currently bound
// metrics registry and returns a callback that decrements that exact same
// gauge instance once, so late binding can never push a new gauge below zero.
func enterFleetStream() func() {
	m := fleetMetricsPtr.Load()
	if m == nil {
		return func() {}
	}
	m.streamsOpen.Inc()
	var left atomic.Bool
	return func() {
		if left.CompareAndSwap(false, true) {
			m.streamsOpen.Dec()
		}
	}
}

// countFleetRenderFailure increments ze_web_fleet_render_failures_total when a
// metrics registry is bound.
func countFleetRenderFailure() {
	m := fleetMetricsPtr.Load()
	if m == nil {
		return
	}
	m.renderFailuresTotal.Inc()
}
