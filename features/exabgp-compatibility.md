# ExaBGP Compatibility

## Meta

| Field | Value |
|-------|-------|
| Name | ExaBGP Compatibility |
| Page | docs/features/exabgp-compatibility.md |
| Kind | daemon |
| Subsystem | bgp |
| Scope | complete |
| Level | experimental |
| Components | internal/exabgp, internal/plugins/exabgp |
| Real-path tests | test/parse/cli-exabgp-migrate.ci, test/parse/cli-exabgp-migrate-env.ci, test/plugin/cli-exabgp-help.ci, test/plugin/exabgp-bridge-internal.ci, test/plugin/exabgp-bridge-sdk.ci, test/plugin/exabgp-bridge-bare-form-reaches-the-wire.ci, test/plugin/exabgp-bridge-show-neighbor.ci, test/plugin/exabgp-bridge-shutdown-external.ci |
| Docs | docs/features/exabgp-compatibility.md |
| Doc review | 2026-11-28: The dispatch build tag gates `ze exabgp`; its command handler exposes migration and the plugin bridge. The external shutdown fixture now checks both JSON and text shutdown notifications, including the retired internal fixture’s text case. |
| Defect review | 2026-10-07: journal check-cannot-see-the-change-it-looks-for, declared-format-contradicts-payload and announced-state-never-replayed rows naming the bridge taken as open |
| Extra criteria | supported: migrate round-trips real ExaBGP configurations against a live ExaBGP = test/plugin/exabgp-migrate-live-roundtrip.ci |

## Description

Automatic config migration and plugin bridge, including bus-endpoint peer inspection (`show neighbor` in ExaBGP 5.0.15 API 4 profile and `peer show` in ExaBGP 6.0 API 6 JSON, scoped by canonical per-peer bus authorization with a non-secret configuration allowlist; proven end-to-end by `test/plugin/exabgp-bridge-show-neighbor.ci`). The bridge plugin and the `ze exabgp` command, which carries `ze exabgp migrate`, are compile-out-able with the `ze_exabgp` build tag (default-on in `ZE_FEATURES`), which requires `ze_bgp`: a build with `ze_exabgp` and without `ze_bgp` carries no ExaBGP code. <!-- source: feature-gates.txt -- ze_exabgp -->
