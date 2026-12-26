---
spec: vrf-4f-ospf-in-an-instance
topic: OSPF
feature: ospf
pages: docs/guide/ospf.md, docs/guide/network-instances.md, docs/guide/redistribution.md, docs/guide/configuration.md, docs/guide/operations.md, docs/guide/plugins.md, docs/guide/command-reference.md, docs/features/interfaces.md, docs/plugin-development/metrics.md, website/use-cases/igp-edge/index.md
compare: website/compare/igp.md, website/compare/nos.md
checked: website/compare/bgp.md
---

## Before

OSPFv2 and OSPFv3 ran in the default network instance only. Writing an `ospf` block inside `network { instance <name> }` failed schema validation, `import ospf` and `destination ospf` were rejected inside a named instance's `redistribute` block, OSPF interfaces with `bfd { enabled true; }` could only open sessions in the default instance, operational commands under `show network instance <name> ospf`, `clear network instance <name> ospf`, and `request network instance <name> ospf graceful-restart` were refused as unsupported, `show rib ospf` always reported `table: default`, and `ze_ospf_*` Prometheus metrics carried no `network_instance` label.

## After

On Linux with the kernel data plane, OSPFv2 and OSPFv3 now run inside named network instances via `network { instance <name> { ospf { ... } } }` within the single `ospf` plugin process, alongside or without a top-level `ospf` block. Each instance isolates its OSPFv2 (including RFC 6549 multi-instance IDs) and OSPFv3 (RFC 5838 multi-AF) engines, LSDBs, derived Router IDs (drawn strictly from that instance's own interfaces), routing tables (1000..1999 in-process and when forked), per-instance redistribution (`destination ospf` and `import ospf`) with per-instance `filter export` chains, conditional `default-information originate`, single-hop BFD sessions (automatically scoped to the instance with no extra OSPF interface leaf), and Graceful Restart storage keys (`<instance>-v4-<id>` / `<instance>-v6-<af>` while keeping the RFC 7474 authentication boot counter global). Distinct instances can reuse overlapping subnets, prefixes, areas, and RFC 6549 Instance IDs without leaking routes or disturbing the default instance. Ze refuses default-only extensions (`segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`, `ldp-sync`, and OSPFv3 `ipsec`) as well as `filter import`, foreign interfaces, and VRF master devices inside named instances; recovers OSPF transports automatically when a VRF device is deleted and recreated externally without a commit; validates named-instance blocks in `ze doctor`; exposes `show`/`clear`/`request network instance <name> ospf ...` and `show network instance <name> rib ospf` (with bare `show rib ospf` listing every configured instance); and labels every `ze_ospf_*` Prometheus metric with `network_instance`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
