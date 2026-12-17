---
spec: show-rib-7-ospf
topic: OSPF
feature: ospf
---

## Before

OSPF's computed routes were listed by three commands: `show ospf route` for OSPFv2, `show ospf ipv6 route` for the routes of every OSPFv3 address family (narrowed with `| limit address-family ipv6-unicast`), and `show ospf route fast-reroute` for the LFA and TI-LFA backups. Each route was one row whose equal-cost next hops sat in a nested `next-hops` list, the path type was written `external-type-1` or `external-type-2`, and an NSSA route or a route tag was not shown. Only the base OSPFv2 instance was listed.

## After

`show ospf route`, `show ospf ipv6 route` and `show ospf route fast-reroute` are gone: each is refused as a word `show ospf` or `show ospf ipv6` does not take. OSPF routes are now part of the one route command: `show rib ospf`, the short form of `show rib | limit protocol ospf`, answers the routes every OSPFv2 instance and every OSPFv3 address family computed, together, in the same row form as bare `show rib`. Each equal-cost next hop is its own row with `protocol` `ospf`, the family written `ipv4/unicast`, `ipv4/multicast`, `ipv6/unicast` or `ipv6/multicast`, `prefix`, `next-hop`, `interface`, `metric`, `route-type` (`intra-area`, `inter-area`, `external-1`, `external-2`, `nssa-1`, `nssa-2`, the words the `rib import` filter uses) and `ecmp-paths` at top level, and the OSPF fields `area`, `origin`, `version` (2 or 3), `instance-id` and, on a tagged external route, `tag` under `attributes`. `| limit family ipv6/unicast` narrows to one family (`ipv6` is refused with the fix, and Tab offers the four families), and the other `show rib` keys and the generic pipes (`| where attributes.area == 0.0.0.0`, `| sort metric`, `| count`, `| summary`, `| status`) work on the OSPF rows. `show rib ospf | fast-reroute` replaces `show ospf route fast-reroute`: every primary next hop's row carries `protected`, and a protected one its `backup`, `backup-class` and TI-LFA `repair-labels`. The answer is the same when OSPF runs as a separate process.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
