---
spec: show-rib-8-isis
topic: IS-IS
feature: is-is
---

## Before

IS-IS's computed routes were listed by `show isis route` (`show isis route ipv6`, or `show isis route | limit family ipv6`). Each route was one row whose equal-cost next hops sat in a nested `next-hops` list, families were written `ipv4` and `ipv6`, and an Up adjacency that could not forward the family printed its next hop as `invalid IP`. Running IS-IS as an explicit bus endpoint (`bus { endpoint isis { internal isis; } }`, in-process or `process separate`) with no `fib { }` block started IS-IS without the kernel FIB writer and without the system RIB, so its routes reached no kernel table.

## After

IS-IS routes are part of the one route command: `show rib isis`, the short form of `show rib | limit protocol isis`, answers IS-IS's own computed routes in the same row form as bare `show rib`. Each equal-cost next hop is its own row with `protocol` `isis`, the family written `ipv4/unicast` or `ipv6/unicast`, `prefix`, `next-hop`, `interface` and `metric` at top level, `ecmp-paths` on the rows of an equal-cost route, and the IS-IS fields (`level`, `up-down`, `external`, `external-metric`, `internal-metric`, `unsupported`) under `attributes`. A hop that cannot forward the family has a null `next-hop` and `interface`. `| limit family ipv6/unicast` narrows to one family (`ipv6` and `ipv6-unicast` are refused with the fix, and Tab offers the two families), and the other `show rib` keys (`longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`) and the generic pipes (`| where attributes.level == l2`, `| sort metric`, `| count`) work on the IS-IS rows. `| status` and `| summary` carry `routes-total`, `prefixes-total` and `routes-selected` beside the IS-IS counts `routes-ipv4`, `routes-ipv6`, `routes-l1` and `routes-l2`. The answer is the same when IS-IS runs as a separate process. `show isis route` is gone and is refused as an unknown word under `show isis`; `show isis` and its other commands are unchanged. An explicit IS-IS bus endpoint with no `fib { }` block now starts the kernel FIB writer and the system RIB before IS-IS, as an `isis { }` block does, and `ze doctor` judges the same set.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
