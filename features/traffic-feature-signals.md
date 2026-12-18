# Traffic Feature Signals

## Meta

| Field | Value |
|-------|-------|
| Name | Traffic Feature Signals |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | complete |
| Level | experimental |
| Components | internal/component/trafficfeature |
| Real-path tests | test/plugin/traffic-feature-show.ci |
| Docs | docs/guide/anomaly.md |
| Doc review | 2026-11-28: Compared snapshot in internal/component/trafficfeature/feature.go with snapshotToMap in cmd/traffic_feature.go. The detector receives source, destination and protocol/port series. The CLI exposes the source series. |
| Defect review | 2026-10-07: audit found no open immediate spec against trafficfeature; journal rows naming a Component, not each re-verified here: comment-describes-superseded-behaviour.md:36, unwired-feature.md:132 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

The observation feed supplies features for source addresses, destination addresses and protocol/port pairs. Source features include fan-out (distinct destinations), out/in byte ratio (exfiltration), destination-port entropy, new-peer, rare-port/proto, and coarse beaconing (interval regularity, bounded to periods of a few seconds by the 1s sampling tick). Computed via the shared `internal/core/stats` primitives (rolling window, Shannon entropy, interval regularity). `show traffic feature` lists the source series. Each aggregation axis has bounded state and idle eviction. The judgment layer (the `anomaly` detection family) consumes these facts. <!-- source: internal/component/trafficfeature/feature.go -- per-source feature aggregation --> <!-- source: internal/component/trafficfeature/service.go -- lazy refcounted feed consumer --> <!-- source: internal/core/stats/entropy.go -- Shannon entropy --> <!-- source: internal/core/stats/beacon.go -- interval regularity --> <!-- source: internal/component/trafficfeature/cmd/traffic_feature.go -- ze-trafficfeature:show-traffic-feature handler -->
