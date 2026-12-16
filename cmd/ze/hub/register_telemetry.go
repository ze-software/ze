// Design: ai/rules/plugins.md -- ze_telemetry compile-out seam
//
// Wires the gated Prometheus HTTP exporter into the always-on
// metrics.StartExporter seam. Compiled only under //go:build ze_telemetry;
// absent the tag this init() does not run, the seam stays nil, the exporter
// package is dropped from the binary, and the daemon serves no /metrics listener
// (metric collection stays always-on). ze / ze-appliance always link the hub,
// so both the standalone hub path and the bgp reactor path reach the wired seam.

//go:build ze_telemetry

package hub

import (
	"io"
	"log/slog"

	"github.com/ze-software/ze/internal/component/telemetry/exporter"
	"github.com/ze-software/ze/internal/core/metrics"
)

func activeTelemetryRegistration() (*metrics.PrometheusRegistry, io.Closer) {
	slot := activeTelemetryExporter.Load()
	if slot == nil {
		return nil, nil
	}
	if slot.reg == nil {
		return nil, nil
	}
	return slot.reg, slot.closer
}

func init() {
	metrics.StartExporter = func(tree map[string]any, logger *slog.Logger) (*metrics.PrometheusRegistry, io.Closer) {
		if reg, closer := activeTelemetryRegistration(); reg != nil {
			return reg, closer
		}
		reg, closer := exporter.Start(tree, logger)
		recordActiveTelemetryExporterWithRegistry(reg, closer)
		return reg, closer
	}
}
