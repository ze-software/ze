# Traffic Control Lifecycle

## Meta

| Field | Value |
|-------|-------|
| Name | Traffic Control Lifecycle |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | complete |
| Level | experimental |
| Components | internal/component/traffic |
| Real-path tests | test/traffic/traffic-boot-apply.ci, test/traffic/traffic-reload-apply.ci, test/traffic/traffic-boot-qdisc-tc.ci, test/traffic/traffic-reload-qdisc-tc.ci, test/traffic/storage-tc-restart.ci, test/traffic/traffic-qdisc-stats.ci |
| Docs | docs/guide/traffic-control.md |
| Doc review | 2026-12-31: the description now names the registered `vpp` backend, and the backend calls and metric prefixes match the code. Earlier, 2026-11-29: The guide’s kernel class handle is the value `formatTCHandle` derives from `attrs.Handle`. `TestNetlinkListQdiscsStatsClassesAndKind` checks the fallback names `1:1` and `1:2`. The declaration still identifies the outstanding reactor-level boot and reload evidence. |
| Defect review | 2026-10-07: journal identity-default-hides-a-mapping.md and gate-excludes-part-of-its-population.md rows name the traffic component; journal rows naming a Component, not each re-verified here: bound-wraps-before-it-refuses.md:17, closure-deletes-a-cited-document.md:6, comment-describes-superseded-behaviour.md:36, helper-bypassed-by-an-open-coded-copy.md:36, registry-contamination.md:14, unwired-feature.md:39, unwired-feature.md:132 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

The `traffic/control` section of the config is now programmed at boot and on SIGHUP reload. The traffic component's reactor calls the selected backend's `Apply(map[string]InterfaceQoS)` in `OnConfigure` and `OnConfigApply`, with `sdk.Journal` rollback on apply failure. Linux default backend is `kernel`; it and the `vpp` backend register through `traffic.RegisterBackend`. Live kernel qdisc and class statistics (`bytes`, `packets`, `qlen`, `backlog`, `drops`, `overlimits`, `requeues`) are read via `QdiscReader` (`show traffic control`, including unconfigured Linux hosts). A 1-second push collector exports them on Prometheus `/metrics` as `ze_traffic_qdisc_*` and `ze_traffic_class_*` `GaugeVec`s via `metrics.RegisterPushCollector`, omitted on VPP. Local privileged integration covers kernel qdisc snapshot/restore after backend restart; target-runner and reactor-level boot/reload kernel-state evidence remain open. <!-- source: internal/component/traffic/register.go -- runEngine, OnConfigure, OnConfigVerify, OnConfigApply, OnConfigRollback --> <!-- source: internal/component/traffic/backend.go -- Backend interface, QdiscReader, DefaultBackendName, ReadQdiscs, ReadAllQdiscs --> <!-- source: internal/component/traffic/metrics.go -- newStatsGaugeSet, qdiscMetricsPoller --> <!-- source: internal/component/traffic/cmd/traffic.go -- handleShowTraffic -->
