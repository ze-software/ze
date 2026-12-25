---
spec: vrf-4g-isis-in-an-instance
topic: IS-IS
feature: is-is
pages: none: docs/guide/isis.md, docs/guide/network-instances.md, docs/guide/redistribution.md, docs/guide/configuration.md, docs/guide/command-reference.md, docs/guide/operations.md, docs/guide/plugins.md, docs/plugin-development/metrics.md, and website/use-cases/igp-edge/index.md were updated by ba5787859c and 15ad040814
compare: website/compare/igp.md
checked: website/compare/nos.md, website/compare/bgp.md
---

## Before

IS-IS ran in the default network instance only. Writing an `isis` block inside `network { instance <name> }` failed schema validation, `import isis` and `destination isis` were rejected inside a named instance's `redistribute` block, operational commands under `show network instance <name> isis` and `clear network instance <name> isis` were refused as unsupported, `show rib isis` always reported `table: default`, and none of the 31 `ze_isis_*` Prometheus metrics carried a `network_instance` label. In addition, an IS-IS interface whose link went down and later came back up reopened its raw socket without re-attaching the adjacency circuit and Hello worker.

## After

On Linux with the kernel data plane, IS-IS (Level 1 and Level 2, IPv4 and IPv6) now runs inside named network instances via `network { instance <name> { isis { ... } } }` within the single `isis` plugin process, alongside or without a top-level `isis` block. Each instance keeps its own LSDB, adjacencies, key chains, routing table (1000..1999 in-process and when forked), per-instance redistribution (`destination isis` and `import isis`), and per-instance `filter export` chain, and distinct instances can reuse the same System ID or overlapping prefixes without leaking routes. Ze refuses circuits naming an interface outside their instance or naming a VRF master device on top-level `isis`, keeps SRv6 locator-origin snapshots and BGP-LS export restricted to the default instance, recovers circuits automatically when a VRF device is deleted and recreated externally (and when a circuit link flaps down and back up), validates named-instance blocks in `ze doctor`, exposes `show`/`clear network instance <name> isis ...` and `show network instance <name> rib isis` (with bare `show rib isis` listing every instance), and stamps `network_instance` on all 31 `ze_isis_*` Prometheus series.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
