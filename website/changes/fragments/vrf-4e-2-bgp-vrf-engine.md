---
spec: vrf-4e-2-bgp-vrf-engine
topic: BGP
feature: network-instance
pages: docs/architecture/route-selection.md, docs/features/interfaces.md, docs/guide/bgp-peering.md, docs/guide/command-reference.md, docs/guide/config-reload.md, docs/guide/configuration.md, docs/guide/firewall.md, docs/guide/health-checks.md, docs/guide/irr-filtering.md, docs/guide/network-instances.md, docs/guide/operational-reports.md, docs/guide/plugins.md, docs/guide/redistribution.md, docs/guide/rpki.md, docs/plugin-development/metrics.md, docs/plugin-development/protocol.md
compare: website/compare/bgp.md, website/compare/nos.md, website/compare/nos/routing.md
checked: docs/guide/policy-routing.md, docs/guide/graceful-restart.md, docs/guide/monitoring.md, website/guides/index.md, website/use-cases/as112/index.md, website/use-cases/flowspec-injection/index.md, website/use-cases/igp-edge/index.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md, website/developers/index.md, website/project/first-release/index.html
---

## Before

BGP ran only in the `default` network instance against the main Linux routing table. Any BGP configuration placed inside `network { instance <name> { ... } }` was refused, per-VRF BGP sessions could not reuse identical neighbor addresses, local addresses, or prefixes across customers, and external/forked RIB calls (`route-metrics`, `inject-wire-route`) operated only on table 254.

## After

Named Linux network instances can now configure `network { instance <name> { bgp { ... } } }` to run isolated unicast BGP (`ipv4/unicast`, `ipv6/unicast`) sessions in their own VRF device and routing table (`1000..1999`), allowing identical neighbor IPs, local IPs, peer names, and prefixes across VRFs with zero route leakage. Every built-in BGP plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-filter-irr`, `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`, `bgp-filter-path-asn`, `bgp-filter-family`, `bgp-rpki-decorator`, `bgp-aigp`, and capability plugins) runs as one VRF-aware process sharing `attrpool`, netlink watches, RPKI `ROACache`/`aSPACache`, and IRR datasets across up to 50+ VRFs. VRF sessions support per-VRF TCP-MD5 keys (`TCP_MD5SIG` on dedicated per-VRF `SO_BINDTODEVICE` sockets), per-VRF GTSM nftables and host routes (including mark-free `prerouting` isolation for link-local peers), per-VRF CoPP rules, BFD clients, per-table `redistribute` (including auto-loaded `import connected`), local-address deletion refusals and runtime dormant recovery, per-`(owner, distance)` `rib distance` apply ordering, `ZGR2` per-table Graceful Restart markers, `network_instance` metric labels, mandatory `table-id` on `route-metrics`/`inject-wire-route`, and `<verb> network instance <name> bgp ...` CLI commands. Non-unicast families, default-only BGP plugins (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`), and `as-notation` remain in `default` and are refused by name inside named instances, while cross-VRF route leaking stays out of scope for Phase 6.

## Corrects

`features/network-instance.md`, `website/compare/bgp.md`, `website/data/comparisons/bgp.json`, and `website/data/comparisons/nos.json` were updated to reflect live unicast BGP support inside named network instances on Linux and link the promoted `.ci` functional tests.

## Exposure

none

## Upstream

none

## Asked by

none
