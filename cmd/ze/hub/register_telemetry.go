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
	"context"
	"io"
	"log/slog"

	"github.com/ze-software/ze/internal/component/telemetry/exporter"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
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

type preparedExporterHandle struct {
	prepared *exporter.Prepared
}

func (h *preparedExporterHandle) Registry() *metrics.PrometheusRegistry {
	return h.prepared.Registry()
}

func (h *preparedExporterHandle) StartListeners(ctx context.Context, endpoints []vrfnet.Endpoint, follower *vrffollow.Follower) (io.Closer, error) {
	closer, err := h.prepared.StartListeners(ctx, exporter.StartOptions{
		Endpoints: endpoints,
		Follower:  follower,
	})
	if err != nil {
		return nil, err
	}
	recordActiveTelemetryExporterWithRegistry(h.prepared.Registry(), closer)
	if reconf, ok := closer.(Reconfigurable); ok {
		for _, ep := range reconf.Addresses() {
			var tb textbuf.Buffer
			tb.Str("Prometheus exporter listening on ").Str(ep.String()).Byte('\n').StdErr() //nolint:errcheck // startup status line
		}
	}
	return closer, nil
}

func init() {
	telemetryPrepare = func(tree map[string]any, logger *slog.Logger) (preparedTelemetryExporter, error) {
		prepared, err := exporter.Prepare(tree, logger)
		if err != nil {
			return nil, err
		}
		if prepared == nil {
			return nil, nil //nolint:nilnil // telemetry disabled is an intentional skip
		}
		recordActiveTelemetryExporterWithRegistry(prepared.Registry(), nil)
		return &preparedExporterHandle{prepared: prepared}, nil
	}
	metrics.StartExporter = func(tree map[string]any, logger *slog.Logger) (*metrics.PrometheusRegistry, io.Closer) {
		if reg, closer := activeTelemetryRegistration(); reg != nil {
			return reg, closer
		}
		reg, closer := exporter.Start(tree, logger)
		recordActiveTelemetryExporterWithRegistry(reg, closer)
		// A reload that adds both bgp and telemetry reaches the registry here
		// only, past prepareStandaloneTelemetry. A nil pointer would become a
		// non-nil interface, so it is stopped here.
		if reg != nil {
			drift.SetMetricsRegistry(reg)
		}
		return reg, closer
	}
}
