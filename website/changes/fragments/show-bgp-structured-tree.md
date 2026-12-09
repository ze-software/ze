---
spec: show-bgp-structured-tree
topic: BGP
---

## Before

BGP operational inspection was split across 35 separate `show bgp*` commands with mixed argument styles, inconsistent single-key pipe filters (`| family`, `| prefix`, `| aspath`, `| detail`), untyped positional arguments (`show bgp rpki roa <prefix>`, `show bgp rpki aspa <asn>`, `show bgp healthcheck <name>`), bare JSON arrays on `show bgp healthcheck`, and four identity-keyed JSON maps (`show bgp peer`, `show bgp adj-rib-in`, `show bgp rib status`, `show bgp adj-rib-in status`) that broke uniform row pipe operators.

## After

All BGP operational inspection commands are consolidated onto 13 structured-tree subjects (`show bgp`, `show bgp update-delay`, `show bgp rib`, `show bgp rib rpf`, `show bgp rpki`, `show bgp rs`, `show bgp irr`, `show bgp irr check`, `show bgp healthcheck`, `show bgp reject-asn`, `show bgp reject-asn known transit-free`, `show bgp decode`, and `show bgp encode`). Bare commands render bounded depth-limited overviews while heavy collections (`history`, `session-facts`, `roas`, `aspas`, `prefixes`, and RIB route provenance) evaluate lazily via `| get <branch>`, short view pipes (`| capabilities`, `| statistics`, `| history`, `| roas`, `| aspas`, `| prefixes`, `| adj-rib-in`, `| pre-policy`), `| depth <n>`, and `| recursive`. Server-side narrowing uses uniform `| limit <key> <value>` pipes across both built-in commands and plugins (backed by plugin-declared `keys` on pipe operations), `| status` and `| summary` work consistently across every subject, every previously identity-keyed map now returns a named JSON array of rows holding `address` / `peer` / `owner` fields, and retired command paths return clear errors naming the replacement command.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
