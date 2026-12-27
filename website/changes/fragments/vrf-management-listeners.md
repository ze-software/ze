---
spec: vrf-management-listeners
topic: Interfaces
feature: network-instance
pages: docs/guide/network-instances.md, docs/guide/configuration.md, docs/guide/config-reload.md, docs/guide/authentication.md, docs/guide/gnmi.md, docs/guide/mcp/overview.md, docs/guide/migrating-from-vyos.md, docs/guide/monitoring.md, docs/guide/source-access-lists.md, docs/features/interfaces.md
compare: website/compare/nos.md
checked: docs/guide/policy-routing.md, docs/guide/command-reference.md, website/compare/bgp.md, website/compare/bgp/api.md, website/compare/bgp/management.md, website/compare/bgp/monitoring.md, website/compare/bgp/projects.md, website/developers/index.md, website/faq/faq.md, website/project/index.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/as-path-topology/index.md, website/use-cases/fleet-management/index.md, website/use-cases/route-server/index.md
---

## Before

All management listeners (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus) answered only in the `default` network instance. Moving a management interface into a VRF cut off every management service on that interface. Reloads compared listen addresses without network-instance identity, left removed or disabled listeners open until daemon restart, refused live `enabled` toggles for MCP and gNMI, opened only the first gNMI `server` entry without live reload, did not detect port conflicts against empty-list default addresses at commit time, and allowed plain commits that deleted or moved away the committing session's own listener.

## After

Operators can add `network-instance <name>` to any `server` entry of SSH, web, looking glass, gRPC, gNMI, MCP, or Prometheus to bind that listener strictly to the instance's Linux VRF device with no fallback to `default`, including the same address and port in multiple instances simultaneously. Default-only services (REST, `bus hub`, `as112`, `geodns`, `dns-resolver`, `l2tp`, BMP receiver), loopback-bound listeners in a named instance, cross-instance interface addresses, and named-instance listeners under VPP are refused with exact fixes (and excluded per entry at startup rather than refusing the whole router). Wildcard web and looking-glass listeners in a named instance serve isolated per-instance self-signed certificates containing only that instance's addresses. Listeners in a named instance follow their VRF device across external deletion and recreation without a commit and report waiting sockets under `doctor-listener-instance-device`; routers with SSH only in a named instance warn under `doctor-ssh-no-default-listener`. Live commits move listeners across instances, close removed or disabled listeners immediately (including toggling `enabled` on MCP and gNMI), open and reload all gNMI and Prometheus entries (`show gnmi` now reports a `listeners` list with `name`, `address`, `network-instance`, and `state`), detect port conflicts against empty-list defaults, preserve single-instance bindings for `ze.*.listen` overrides (warning under `doctor-listen-variable-ignored` across multiple instances and supporting path-level `ze.environment.<svc>.server` overrides), and require `commit confirmed` whenever a remote session would remove or move away its own listener.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
