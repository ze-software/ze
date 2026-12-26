---
spec: vrf-4e-1-bgp-vrf-foundation
topic: BGP
feature: network-instance
pages: docs/architecture/api/commands.md, docs/guide/configuration.md, docs/guide/network-instances.md, docs/guide/plugins.md, docs/plugin-development/protocol.md
compare: none: website/compare/bgp.md and website/compare/nos.md remain accurate because live multi-VRF BGP sessions land in a follow-up change
checked: docs/guide/policy-routing.md, website/compare/bgp.md, website/compare/nos.md, website/developers/index.md, website/use-cases/fleet-management/index.md, website/use-cases/flowspec-injection/index.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md
---

## Before

BGP configuration existed only at top-level `bgp`, so operators could not configure or validate per-VRF BGP blocks under `network { instance <name> { bgp { ... } } }`. External plugins and ExaBGP scripts configured under `bus { endpoint <name> { external { ... } } }` had no way to pin themselves to a named network instance, and BGP's plugin wire protocol, event streams, capability injection, delivery graph, dissemination roles, commit manager, and operational report bus all assumed a single flat peer address space without network-instance scoping.

## After

Operators can now pin any external plugin or ExaBGP script to a named network instance using `bus { endpoint <name> { network-instance <vrf>; external { run ...; } } }`. Configuration validation refuses `network-instance` on built-in `internal` endpoints and refuses undeclared VRF names with the exact fix. At runtime, the daemon delivers only that VRF's events to the pinned endpoint in standard wire format (so unmodified external plugins and ExaBGP scripts work without code changes), stamps absent `network-instance` fields on inbound requests with the pinned VRF, accepts requests that explicitly name the pinned VRF, and refuses cross-VRF, explicit `default`, or empty `network-instance` requests fail-closed while surfacing `doctor-plugin-request-refused` in `show doctor`.

The BGP YANG configuration schema now shares its per-instance configuration grouping across top-level `bgp` and `network { instance <name> { bgp { ... } } }`, along with the per-VRF sub-plugin configuration blocks (`pre-policy-rib`, `community`, `irr`, `graceful-restart`, `hostname`, `llnh`, `rib-settings`, `role`, `rpki` peer policy, `route-server` peer policy, `software-version`, and NLRI payload choices), while router-global settings (`as-notation`, `drain-on-shutdown`, `bmp`, `ls-export`, `epe`, `healthcheck`, `rpki` cache servers, and `route-server` worker queue size) remain top-level only and are refused inside a VRF.

Built-in and third-party VRF-aware plugins gain an optional `network-instance` wire field across all BGP plugin RPCs, callbacks, JSON and text event streams, and in-process bridge slots while keeping default-instance wire frames byte-identical and zero-allocation on the in-process bridge. Operational warnings on the report bus carry `network-instance` and enforce bounded per-instance fairness quotas so a noisy VRF cannot starve or evict `default`-instance warnings (`doctor-report-quota-exceeded`). Live multi-VRF BGP sessions and VRF-aware built-in BGP plugins build on this foundation in subsequent work.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
