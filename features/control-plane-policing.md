# Control-Plane Policing (CoPP)

## Meta

| Field | Value |
|-------|-------|
| Name | Control-Plane Policing (CoPP) |
| Kind | daemon |
| Subsystem | forwarding |
| Scope | complete |
| Level | experimental |
| Components | internal/plugins/copp |
| Real-path tests | test/firewall/copp-bgp.ci, test/firewall/copp-over-limit-drop.ci, test/firewall/copp-trusted.ci, test/firewall/copp-withdraw.ci |
| Docs | docs/guide/flowspec-protected-router.md |
| Doc review | 2026-12-31: `translatePolicy` and the CoPP YANG match this page and the control-plane lines of the FlowSpec guide, with the per-instance neighbor sets included. The FlowSpec part of that guide was not read. |
| Defect review | 2026-10-07: audit found no open immediate spec against internal/plugins/copp; journal rows naming a Component, not each re-verified here: component-rebuilt-during-reload.md:8, declared-format-contradicts-payload.md:16, gate-excludes-part-of-its-population.md:71, zero-value-as-valid-answer.md:32 |
| Extra criteria | supported: each journal row naming a Component re-verified as fixed or not a defect = none yet |

## Description

CoPP protects configured BGP TCP ports (default 179) with an nftables input chain. Established or related connections pass. Trusted sources bypass the limiter. New connections from configured BGP neighbors share an optional rate and burst limit, with excess traffic dropped by default or accepted when configured. Other sources are dropped on protected TCP ports. The chain accepts traffic to other ports. Doctor check verifies the CoPP input chain is active when configured. <!-- source: internal/plugins/copp/register.go -- copp plugin registration --> <!-- source: internal/plugins/copp/translate.go -- coppPolicy to firewall.Table translation --> <!-- source: internal/plugins/copp/config.go -- YANG config parsing --> Compile-out-able with the `ze_copp` build tag: default-on in `ZE_FEATURES`, dropped from `ze-stripped` / bare `ze_core` builds, with its config block rejected as unknown. <!-- source: feature-gates.txt -- ze_copp -->
