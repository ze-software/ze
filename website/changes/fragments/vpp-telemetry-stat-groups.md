---
spec: vpp-telemetry-stat-groups
topic: VPP
feature: none: VPP telemetry stat groups extend post-release VPP observability and have no first-release feature declaration under features/
pages: docs/guide/vpp.md, docs/guide/monitoring.md, docs/plugin-development/metrics.md, docs/research/vpp-deployment-reference.md, docs/architecture/command-ownership.md
compare: none: VPP is post-release and is not listed as a supported first-release data plane in comparison tables
checked: website/labs/index.html, website/labs/vpp-dataplane/index.html
---

## Before

With the VPP dataplane enabled, Ze exported only interface counters, graph-node counters, and two system rates to Prometheus. Error drop counters, buffer-pool occupancy, heap memory, and per-worker vector rates were missing; operators could not choose which stat-segment groups to poll or turn on `per-node-counters` in VPP's `startup.conf`; changing `vpp stats poll-interval` restarted managed VPP; any single stat group error aborted the entire poll cycle and dropped `ze_vpp_stats_up` to `0`; explicit `vpp stats` settings were silently accepted while `vpp enabled` was `false`; and there was no unified `show vpp` operational status command. Against VPP v26.06, GoVPP v0.13.0 also failed to decode `STAT_DIR_TYPE_GAUGE` buffer pools and system rates, left symlinked `/err/<node>/<reason>` counters frozen after the first poll, and dropped worker threads `1..N-1` from `/sys/vector_rate_per_worker`.

## After

Operators can configure `vpp stats groups` (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, and opt-in `workers`) and `vpp stats per-node-counters` (`true` writes `per-node-counters on` into `startup.conf`). By default Ze preserves all 13 existing `ze_vpp_*` series and exports the six default groups plus per-group `ze_vpp_stats_group_up{group}` while keeping `workers` opt-in. Changing `vpp stats groups` or `vpp stats poll-interval` hot-reloads the running telemetry poller in place without restarting managed VPP, clearing disabled or failed group series cleanly and isolating single-group read failures so all healthy groups keep updating. Explicitly selecting `nodes` while `per-node-counters` is `false` commits with a non-blocking `info` warning and a companion `ze doctor` finding (`doctor-vpp-stats-per-node-counters`), and configuring `vpp stats` while `vpp enabled` is `false` is refused with fix `set vpp enabled true`. `show vpp`, `show vpp | telemetry` (shorthand `show vpp telemetry`), and `show vpp | json` report VPP lifecycle state and per-group telemetry health identically across CLI, SSH, web, REST, gRPC, and MCP.

## Corrects

none

## Exposure

none

## Upstream

Three GoVPP v0.13.0 stats-segment incompatibilities against VPP v26.06 (`STAT_DIR_TYPE_GAUGE` enum value 9, symlink resolution in `StatsClient.UpdateDir`, and the `[1][n_threads]` layout of `/sys/vector_rate_per_worker`) are carried in Ze's Apache-2.0 vendor patch until an upstream GoVPP release includes them; no upstream pull request has been opened yet.

## Asked by

none
