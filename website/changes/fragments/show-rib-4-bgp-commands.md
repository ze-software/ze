---
spec: show-rib-4-bgp-commands
topic: BGP
feature: bgp-protocol
---

## Before

Operators inspected BGP routes through a separate `show bgp rib` command (with `| sent` alongside `| advertised`), ran reverse-path lookup through `show bgp rib rpf`, and had no `| limit` filters for BGP origin, RPKI validation state, or graceful-restart stale marks. `show bgp`, `show bgp peer`, and `show bgp | summary` fetched route counts via `show bgp rib | status`, and `ze help ai`, bundled skills, and documentation taught `show bgp rib`.

## After

BGP's routing table is now a protocol provider on the unified `show rib` command, reached with `show rib bgp` or `show rib | limit protocol bgp`. The old `show bgp rib`, `show bgp rib rpf` (replaced by `show rib rpf`), and `| sent` (use `| advertised`) spellings are removed and receive Ze's ordinary refusal naming no replacement. `show rib bgp` accepts BGP's `| limit` keys (`peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, plus validated `origin` taking `igp`/`egp`/`incomplete`, `rpki` taking `valid`/`invalid`/`not-found`, and `stale` taking `gr`/`llgr`), every shared `show rib` key (`family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`), and every BGP and shared view (`| received`, `| advertised`, `| sent-received`, `| candidates`, `| best`, `| reason`, `| adj-rib-in`, `| pre-policy`, `| status`, `| summary`, `| count`, `| totals`, `| histogram`, `| graph`, `| hidden`, `| ecmp`), whether `bgp-rib` and `bgp-adj-rib-in` run in-process or in separate processes. A leftover word typed after `show rib bgp` is refused with a `| limit` fix prioritizing IP forms before ASN, family, community, and peer names. `show bgp`, `show bgp peer`, and `show bgp | summary` read RIB counts through `show rib | limit protocol bgp | status` and omit them when the RIB is absent. Table rendering (`| table`, `| text`), address decoration (`| resolve`, `| origin`), and Tab completion on `show rib bgp` use BGP's own column order, attribute cells, and address fields. `ze help ai`, bundled skills, documentation, and vendor command equivalents now show `show rib bgp` and `show rib rpf`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
