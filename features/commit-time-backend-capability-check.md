# Commit-Time Backend Capability Check

## Meta

| Field | Value |
|-------|-------|
| Name | Commit-Time Backend Capability Check |
| Kind | daemon |
| Subsystem | config-cli |
| Scope | complete |
| Level | experimental |
| Components | internal/component/config/backend_gate.go, internal/component/l2tp/pppoe/backend_gate.go |
| Real-path tests | test/parse/iface-vpp-rejects-bridge.ci, test/parse/iface-vpp-rejects-tunnel.ci, test/parse/iface-vpp-accepts-wireguard.ci, test/parse/iface-vpp-rejects-veth.ci, test/traffic/traffic-vpp-reject-hfsc.ci, test/parse/pppoe-vpp-backend-refused.ci, test/parse/pppoe-netlink-backend-accepted.ci, test/parse/pppoe-vpp-no-access-accepted.ci, test/reload/pppoe-vpp-backend-reload-refused.ci |
| Docs | docs/guide/configuration.md, docs/guide/pppoe.md |
| Doc review | 2026-11-29: The level is experimental under the first-release ruling that only BGP and BMP are Supported (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"). The 2026-11-28 review stands: `walkBackendNode` checks configured subtrees against their selector. PPPoE’s `validateBackendGate` queries `LookupSessionDataplane` for configured access interfaces. The configuration and PPPoE guides describe these checks. |
| Defect review | 2026-10-07: audit found no open immediate spec and no journal row against backend_gate.go |

## Description

YANG nodes that correspond to backend-specific features carry a `ze:backend "<names>"` annotation. The config component runs one whole-tree walk over the tree as written (before any schema default is materialized) at both config doors (`LoadConfig` and `verifyTree`) and in `ze doctor` (`doctor-dataplane-mismatch`), judging each subtree against the declared `DataPlaneSelector` that governs it and any node outside every declared selector root (such as `container network`) against the primary data-plane selector (`interface backend`). Whenever the active backend does not implement the feature, the walk rejects the config with the YANG path, the supporting backends, and the fix command -- instead of letting an Apply-time "not supported" error fire inside the backend. The gate covers `pppoe` access interfaces (refused when the build holds no session provider for the backend `interface backend` selects, so VPP access interfaces need a `ze_vpp` build; global settings without access interfaces remain valid on any backend), `interface` (kernel-only `bridge`, `tunnel`, `veth`, and `vrrp` under the `vpp` backend), `traffic/control` (judged against `traffic control backend`), `firewall` (`ze:backend "kernel"` annotations on `connection-mark`, `notrack`, `connection-mark-set`, `tcp-mss-clamp-to-pmtu`, and the `flowtable` list), and `container` (`container network` judged against `interface backend`). <!-- source: internal/component/l2tp/pppoe/backend_gate.go -- validateBackendGate, registered original-tree validation --> <!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension backend --> <!-- source: internal/component/config/backend_gate.go -- walkBackendFeaturesTree, validateBackendFeatures, walkBackendNode --> <!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict, evaluateBackendFeatureWalk --> <!-- source: internal/component/config/loader.go -- loadConfig, refuseDataPlaneMismatches --> <!-- source: internal/component/config/plugin_verify.go -- verifyTree, refuseDataPlaneMismatches -->
