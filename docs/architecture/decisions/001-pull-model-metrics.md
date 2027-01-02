# Decision: Defer Pull-Model Metrics Collector

| Field | Value |
|-------|-------|
| Status | deferred |
| Updated | 2026-05-24 |
| Scope | Decision record. Not an implementation spec. |
| Supersedes | `plan/decision-pull-model-metrics.md` |

## The Question

Should Ze switch from its current push-model metrics to a pull-model `prometheus.Collector` pattern?

- **Push model:** each component or plugin receives a `metrics.Registry`, registers counters and gauges, and updates metric handles from the code path that owns the state.
- **Pull model:** each component or plugin exposes a `Snapshot() *Metrics` method returning a plain Go struct. A separate adapter imports the Prometheus client library and converts snapshots to Prometheus metrics on scrape.

<!-- source: internal/core/metrics/metrics.go - Registry interface -->
<!-- source: internal/core/metrics/prometheus.go - PrometheusRegistry -->

Three sub-questions were asked before any refactor:

1. Is it worth doing now, or should it wait until the metrics surface is larger?
2. What would the cost be?
3. How would external-plugin metrics work in the pull model, since external plugins run over RPC?

## Current Ze State

`internal/core/metrics/metrics.go` defines an abstract `Registry` interface with `Counter`, `Gauge`, `CounterVec`, `GaugeVec`, `Histogram`, and `HistogramVec`. The method names and shapes deliberately match Prometheus `client_golang` types where practical, but the interface itself does not import Prometheus.

<!-- source: internal/core/metrics/metrics.go - Registry interface -->

`internal/core/metrics/prometheus.go` implements that interface with a private per-instance Prometheus registry, and `internal/core/metrics/nop.go` provides a no-op backend for tests and disabled telemetry.

<!-- source: internal/core/metrics/prometheus.go - PrometheusRegistry -->
<!-- source: internal/core/metrics/nop.go - NopRegistry -->

Direct Prometheus client imports in Ze-owned code are restricted to the Prometheus backend and chaos report metrics. OS collectors may import `prometheus/procfs`, but plugins and most components use the abstract registry rather than Prometheus metric types.

<!-- source: internal/core/metrics/prometheus.go - Prometheus backend imports -->
<!-- source: internal/chaos/report/metrics.go - chaos report Prometheus imports -->
<!-- source: internal/component/telemetry/collector/collector.go - collector Registry usage -->

`ConfigureMetrics func(reg any)` remains on `plugin.Registration`. The internal plugin runner reads the global metrics registry and calls the callback before `RunEngine`, so internal plugins can register their own metrics without the core importing them directly.

<!-- source: internal/component/plugin/registry/registry.go - Registration.ConfigureMetrics -->
<!-- source: internal/component/plugin/inprocess.go - GetInternalPluginRunner metrics callback -->

The metrics surface is now larger than when this decision was first written. Ze uses the registry model for BGP reactor metrics, BGP plugins, sysrib, FIB backends, BFD, subscriber and L2TP state, IPsec, host inventory, the traffic, links and bonds of interfaces, OS collectors, and plugin-process health.

<!-- source: internal/component/bgp/reactor/reactor_metrics.go - reactorMetrics -->
<!-- source: internal/component/bgp/plugins/rib/rib.go - SetMetricsRegistry -->
<!-- source: internal/component/sysrib/sysrib.go - SetMetricsRegistry -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go - SetMetricsRegistry -->
<!-- source: internal/component/bfd/metrics.go - bindMetricsRegistry -->
<!-- source: internal/component/l2tp/subscriber/metrics.go - BindMetrics -->
<!-- source: internal/component/ike/engine/metrics.go - RegisterMetrics -->
<!-- source: internal/component/host/metrics.go - RegisterMetrics -->
<!-- source: internal/component/iface/rate.go - bindMetricsRegistry -->
<!-- source: internal/component/iface/metric_objects.go - interfaceSubjects -->
<!-- source: internal/component/telemetry/collector/collector.go - Collector interface -->
<!-- source: internal/component/plugin/process/manager.go - pluginMetrics -->

External subprocess plugins publish their own metrics through the plugin protocol (decided by the owner on 2026-11-03: "the plugin decides how often to inform ze of changes"). The forked runner hands `ConfigureMetrics` an `sdk.MetricsPublisher`, a `metrics.Registry` that accumulates updates in the plugin and sends declarations at once and updates at the plugin's chosen interval over `ze-plugin-engine:metrics-publish`; the daemon creates each metric in its registry under the in-process name and shape. This is the push model carried across the process boundary, so it keeps this decision as it is. Ze also publishes process-health metrics for them from the parent process: `ze_plugin_status`, `ze_plugin_restarts_total`, and `ze_plugin_events_delivered_total`.

<!-- source: pkg/plugin/sdk/metrics.go - MetricsPublisher -->
<!-- source: internal/component/plugin/server/dispatch_metrics.go - pluginMetricSet -->
<!-- source: internal/component/plugin/process/manager.go - pluginMetrics and SetMetricsRegistry -->

## What The Pull Model Would Buy

The pull-model benefits are still real:

1. Metric names can be centralized in one adapter package.
2. Snapshot-on-scrape can remove some metric updates from hot paths.
3. Tests can read a struct field directly instead of scraping or spying on a registry.
4. A second exporter for the same metric surface, such as OpenTelemetry, can be added as another adapter.

## Decision

Defer the pull-model refactor.

The Prometheus implementation should continue to use the existing push-model `metrics.Registry` path. Ze already has type-level Prometheus isolation, and the current registry model fits the component and plugin registration pattern.

<!-- source: internal/core/metrics/metrics.go - Registry interface -->
<!-- source: internal/component/plugin/registry/registry.go - ConfigureMetrics -->

Do not introduce a half pull-model beside the registry model. A future pull-model refactor should replace the registry update path for the affected metric surface in one sitting, after the external-plugin metrics shape is known.

## Why Not Now

The original motivator, Prometheus leaking into business logic, does not apply strongly to Ze. Prometheus is already isolated behind `metrics.Registry` for normal component and plugin metrics.

<!-- source: internal/core/metrics/metrics.go - Registry interface -->
<!-- source: internal/core/metrics/prometheus.go - Prometheus backend imports -->

External-plugin metrics now have a protocol: `sdk.MetricsPublisher` sends
declarations and updates at the plugin's chosen cadence, and the daemon keeps
the published values in its registry. A future pull adapter must use that
existing push cache across the process boundary rather than assume it can
call a subprocess's Go method or add a separate snapshot protocol.

<!-- source: pkg/plugin/sdk/metrics.go - MetricsPublisher -->
<!-- source: internal/component/plugin/server/dispatch_metrics.go - pluginMetricSet -->

## External-Plugin Metrics Options

If the pull model is adopted later, external-plugin metrics need one of these choices:

| Option | Shape | Tradeoff |
|--------|-------|----------|
| Snapshot RPC | Add a plugin RPC returning structured metrics on scrape | Uniform, but scrape fans out over subprocess RPC and every external plugin needs the method |
| Streaming metrics | Plugins periodically push snapshots to the parent, parent caches them | No scrape fan-out, but exported values are stale by up to the push interval |
| In-process only | Pull model for internal components only | Simple, but external plugin-authored metrics remain absent |

The plugin protocol has now decided it, for the push model: a cached push, where the plugin accumulates and publishes at its own cadence (`metrics-publish`, `docs/architecture/api/process-protocol.md`, "Plugin metrics"). A pull-model refactor would start from that cache rather than add a snapshot RPC beside it.

## Flow Export Relationship

Flow export does not reopen this decision. sFlow, NetFlow v9, and IPFIX are protocol export paths for interface counters, packet samples, and flow records. They are not alternate exporters for the same Ze Prometheus metric surface.

<!-- source: docs/architecture/flowexport/flow-export-0-umbrella.md - Task and Data Flow -->
<!-- source: docs/architecture/flowexport/flow-export-1-counter-export.md - Data Flow -->

The flow-export component should use raw interface snapshots from `iface.rateTracker` or another explicit data path, and it should use `metrics.Registry` only for its own health counters such as datagrams, bytes, and errors.

<!-- source: internal/component/iface/rate.go - rateTracker.collect -->
<!-- source: docs/architecture/flowexport/flow-export-1-counter-export.md - Acceptance Criteria AC-11 -->

## Revisit Triggers

Reopen this decision when one of these happens:

| Trigger | Why it matters |
|---------|----------------|
| External-plugin metrics need to expose plugin-authored values | The protocol decision determines whether snapshots are local calls, RPC calls, or cached pushes |
| A second exporter for the same Ze metric surface is required | An adapter split pays for itself when Prometheus is no longer the only consumer |
| Hot-path profiles show metric updates as significant | Snapshot-on-scrape could remove that cost from UPDATE or packet paths |
| Metric-name drift becomes operationally painful | Centralized names become more valuable as dashboards and alerts grow |

## Consequences

New Ze Prometheus metrics should follow the registry-backed push model unless this decision is explicitly reopened.

<!-- source: docs/plugin-development/metrics.md - Implementation Pattern -->

Metric names remain local to the owning component or plugin for now. New names take the one form of the naming policy of `docs/plugin-development/metrics.md`, and a series is present for as long as its object.

<!-- source: docs/plugin-development/metrics.md - Naming Policy -->

Tests may use a Prometheus registry, `NopRegistry`, or a spy registry depending on what they need to prove. A test-only snapshot struct should not be treated as the start of a production pull-model adapter.

<!-- source: internal/core/metrics/nop.go - NopRegistry -->
<!-- source: internal/core/metrics/prometheus_test.go - PrometheusRegistry tests -->

## Additive series custody

A metric vector may implement SeriesRetainer when multiple local owners share
its labeled series. RetainSeries returns a copy-safe lease; the holder must
Release it after its final update. Delete refuses while a lease remains, and
the final release removes the original series under the acquisition lock.
Prometheus vectors own this state, so repeated name registration shares it and
different registries stay independent. NopRegistry provides a no-effect lease.
This is series cleanup in the existing push model, not a new collection model.
Existing Registry, GaugeVec and HistogramVec interfaces remain unchanged.
<!-- source: internal/core/metrics/series_custody.go -- SeriesRetainer, SeriesCustody, SeriesLease -->

Prometheus retention refuses an incorrect label count or invalid UTF-8 before
the caller can update the native vector. A refusal returns a zero lease and
its actual cause without logging or formatting label values. Validation does
not create or export a zero-valued series: under `RetainSeries`, only a
measurement publishes one. A subject does the opposite (below).
Generic SeriesCustody keys remain arbitrary strings, and NopRegistry keeps its
no-effect retention behavior.
<!-- source: internal/core/metrics/prometheus.go -- promGaugeVec.RetainSeries, promHistogramVec.RetainSeries, validatePrometheusSeriesLabels -->
<!-- source: internal/core/metrics/series_custody.go -- SeriesCustody.Retain, seriesLabelsKey -->
<!-- source: internal/core/metrics/nop.go -- nopGaugeVec.RetainSeries, nopHistogramVec.RetainSeries -->

`SeedGaugeSeries` sets the first value of a gauge series before the Prometheus
collector can include it in a scrape. The producer keeps the returned handle
and pushes later values through `Set`.
<!-- source: internal/core/metrics/prometheus.go -- SeedGaugeSeries, promGaugeVec.Collect -->

## Subjects

A subject holds one `about` of one target, such as the traffic of an interface, with every
state and number of each of its objects. It is still the push model: the code that knows a
value writes it into the subject when it learns it, and a scrape prints what was written and
calls no feature. An object has all its lines from the moment that the configuration or the
system has it, before anything was measured.

`PrometheusRegistry.RegisterSubjects` adds all subjects of the process to a registry as one
collector, and `registry.SetMetricsRegistry` calls it when the daemon makes its registry. It
is no method of `Registry`, so another implementation shows no subject and stays valid.
<!-- source: internal/core/metrics/subject_scrape.go -- PrometheusRegistry.RegisterSubjects, subjectSet.Collect -->
<!-- source: internal/component/plugin/registry/registry.go -- SetMetricsRegistry -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| RFC 4273 Section 4 defines the BGP4-MIB `bgpPeerState` values as `idle(1)`, `connect(2)`, `active(3)`, `opensent(4)`, `openconfirm(5)` and `established(6)`. | https://www.rfc-editor.org/rfc/rfc4273.html#section-4 RFC4273 bgpPeerState | verified: read the BGP4-MIB definition in Section 4 | 2026-12-03 |
