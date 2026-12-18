---
spec: show-rib-6-bmp
topic: BMP
feature: bmp-delivery
---

## Before

BMP-monitored routes were inspected only through BGP's RIB command (`show bgp rib | limit protocol bmp` and `show bmp | rib`, which relayed it). Shared RIB views such as `| totals`, `| best`, `| hidden`, and `| ecmp`, and shared filters such as `| limit longer`, `| limit next-hop`, and `| limit table`, were refused or unavailable on BMP routes, and `| limit asn` did not resolve monitored BMP peers.

## After

BMP now registers its own `bmp` provider on the unified `show rib` command. `show rib bmp` (shorthand for `show rib | limit protocol bmp`) and `show bmp | rib` (along with `show bmp | get rib` and `show bmp rib`) return the same unified `routes` envelope (`routes-total`, `prefixes-total`, `routes-selected: 0`) with `protocol: "bmp"`, `selected: false`, `table: null`, and BGP path attributes and peer keys under `attributes`. Every shared `show rib` filter (`prefix`, `longest-match`, `exact`, `covering`, `longer`, `next-hop`, `family`, `table`) and view (`| best`, `| hidden`, `| ecmp`, `| totals`, `| histogram`, `| count`, `| status`, `| summary`) plus BMP's `| limit peer`, `| limit asn`, `| limit path`, `| limit regexp`, `| limit community`, and `| graph` work identically whether BMP and the BGP RIB run in-process or in separate processes. `| limit asn` resolves monitored peers and their pre-policy and post-policy feeds, and `show rib bmp` continues to answer injected BMP routes even when no BMP receiver or sender block is configured. BGP-only scopes such as `| received` and `| advertised` are refused on `show rib bmp` naming `bgp` as the owner.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
