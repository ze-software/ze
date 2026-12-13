# Telemetry (internal/component/telemetry)

Owns Ze's Netdata-compatible Linux OS metric collectors (reading `/proc` and `/sys` into `metrics.Registry`) and the compile-out-able (`ze_telemetry`) Prometheus HTTP exporter server with its Linux procfs readiness doctor check. Does not own the always-on `metrics.Registry` abstraction or Prometheus backend (`internal/core/metrics`) or flow-export protocols (`internal/plugins/flowexport`).

## Primary design document (read first)

- `docs/architecture/decisions/001-pull-model-metrics.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and compile-tag boundary contracts |
| `ai/doors/api-surfaces.md` | External metrics contract, Netdata naming stability, and `ze_telemetry` gating |
| `docs/architecture/plugin/feature-gates.md` | Compile-out rules for the `ze_telemetry` feature gate |
| `docs/architecture/doctor-and-health-checks.md` | Procfs doctor check and diagnostic code registration |
| `docs/guide/monitoring.md` | Operator Prometheus exporter configuration and exported metric catalog |
| `docs/plugin-development/metrics.md` | Metric naming policy and `metrics.Registry` usage patterns |
| `features/netdata-compatible-os-telemetry.md` | Feature contract for Netdata-compatible OS metric families |
| `ai/digests/observation-telemetry.md` | Telemetry pipeline and exporter startup flow |
| `ai/rules/platform-linux.md` | Linux-only `/proc` collectors and build-tag pairing rules |

## Packages here

- `collector` -- Netdata-compatible Linux `/proc` and `/sys` OS metric collectors pushing gauges and counters into `metrics.Registry`
- `exporter` -- `ze_telemetry`-gated Prometheus HTTP exporter server, collector orchestration, and Linux `/proc/stat` doctor check
- `exporter/yang` -- Compiled `ze-telemetry-conf.yang` schema registration
