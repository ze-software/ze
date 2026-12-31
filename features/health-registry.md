# Health Registry

## Meta

| Field | Value |
|-------|-------|
| Name | Health Registry |
| Kind | daemon |
| Subsystem | daemon |
| Scope | partial |
| Scope gaps | the registry does not enforce the 1 second limit of a check |
| Level | experimental |
| Components | internal/core/health, internal/component/l2tp/health.go, internal/plugins/flowexport/health.go |
| Real-path tests | test/plugin/health-components-show.ci, test/plugin/l2tp-health-show.ci |
| Docs | docs/guide/health-checks.md |
| Doc review | 2026-12-31: Read health-checks.md against `RegisterWhen`: the vpp, ipsec, l2tp and configuration rows exist only when they apply. The registry’s HTTP handler returns 503 for Down. `checkFlowExportHealth` distinguishes some from all failed collectors, and L2TP’s `dataPlaneHealth` reports kernel programming failure as degraded. |
| Defect review | 2026-12-31: plan/journal/green-that-could-not-have-been-red.md (2026-08-31) l2tp checkHealth healthy with a dead kernel data plane, fixed: the check answers degraded with the cause (`TestL2TPHealthReadsDataPlane`) |
| Extra criteria | supported: /health answers 503 when a component is down, driven through the telemetry listener = test/plugin/health-endpoint-503.ci |

## Description

Aggregated component health via `show health` and `/health` HTTP endpoint (503 when any component is down). Registered components: l2tp, report-bus, ipsec, pki, bgp (session-stuck/flap/EOR), fib (sync-failure/orphan/lag), firewall (stale-table/drift audit), iface (error counters), plugins (crash/disabled), vpp (API socket probe), flow-export, configuration (Ze runs an earlier configuration). A component with nothing to measure has no row: vpp needs its interface backend, ipsec a `vpn` block, l2tp its configuration or a running service, and configuration an earlier configuration in use. The l2tp check reports degraded when L2TP is configured and does not run, or when a listener does not program its sessions into the kernel data plane. Each check is expected to return within 1 second by contract; the registry recovers panics but does not enforce a timeout. <!-- source: internal/component/l2tp/health.go -- checkHealth, dataPlaneHealth --> <!-- source: internal/core/health/registry.go -- RegisterWhen --> <!-- source: internal/component/l2tp/health_applies.go -- healthApplies --> <!-- source: internal/component/ike/engine/health.go -- ipsecHealthApplies --> <!-- source: cmd/ze/hub/earlier_config_health.go -- runsEarlierConfig --> <!-- source: internal/plugins/flowexport/health.go -- checkFlowExportHealth -->
