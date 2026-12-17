---
spec: show-rib-3-sysrib
topic: CLI
feature: cli-commands
---

## Before

Bare `show rib` answered one selected route per prefix, as a bare JSON list whose `route-type` was the forwarding action and whose `ecmp-paths` was a list of next hops. Every candidate path of a prefix, the hidden ones included, was a second command, `show rib candidates`, which nested a `paths` list under each prefix. The next-hop tracking table was `show nexthop-table`, which answered `[]` when the system RIB had not started, the equal-cost groups were `show ecmp-groups`, and the reverse-path lookup was `show bgp rib rpf`, which needed BGP. `show rib | limit exact` typed with no value was refused with a placeholder `<value>` and a fix naming another key, and a mistyped family was called a `BGP family` even on a command that is not BGP's.

## After

Bare `show rib` lists every candidate path the Loc-RIB holds, one flat row per path and per equal-cost next hop, under `routes`, with the counters `routes-total`, `prefixes-total` and `routes-selected` beside it. Every row carries the same fourteen keys (`prefix`, `family` written `ipv4/unicast`, `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths`), with JSON `null` where the path holds no value; `route-type` is the OSPF path type a `rib import` filter matches, and the forwarding action and the protocol-only fields sit under `attributes`. The old selected-only answer is `show rib | best` (or `show rib best`); `| hidden` lists the paths an import filter hid with the filter that hid them, `| ecmp` the selected equal-cost rows with their member count, and `| totals` and `| histogram` count routes per protocol and family and prefixes per length. One word after `show rib` narrows it: an address to its longest match, a prefix to that prefix, the start of a prefix (`show rib 10.0.`) to the prefixes it begins, and a protocol name (`show rib static`) to that protocol's rows; `| limit` also takes `covering`, `longer`, `next-hop`, `table` and `family`. `show rib rpf family ipv4/unicast address 192.0.2.1` answers the reverse-path lookup from the system RIB in every build, multicast families included, writing every key on a miss, and `show rib nexthop` answers the next-hop table, both refusing with the line to retry while the system RIB starts or rebuilds. `show rib candidates`, `show nexthop-table` and `show ecmp-groups` are gone and get the ordinary unknown-command refusal. A `| limit` key typed with no value is refused with a fix that types the key and an example value, and a wrong family is called an `address family`. The answers are the same when the system RIB runs as a separate process.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
