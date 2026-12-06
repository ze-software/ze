---
spec: exabgp-origin-intake-compatibility
topic: ExaBGP Migration
---

## Before

Migrated ExaBGP scripts sent route announcements and withdrawals through Ze's
BGP RIB origin intake whenever a destination peer participated in ordinary RIB
selection. That stripped path attributes from non-unicast withdrawals, split
grouped multi-NLRI batches across separate UPDATE messages, withdrew routes
when a script exited with respawn disabled, reordered rapid bursts, and failed
bus delivery for peers created at run time through ExaBGP API commands.

## After

Bus participants and endpoints now carry an explicit `rib { to enable | disable; from enable | disable; }`
switch (both `enable` by default), and external endpoints carry an explicit
`on-exit keep | withdraw;` disposition (`withdraw` by default, or `keep` when
`respawn` is `false` and `on-exit` is omitted). `ze exabgp migrate` writes
`rib { to disable; from enable; }` on each migrated script endpoint and each
converted peer's `bus { participant }` entry so migrated scripts bypass the RIB
and deliver grouped announcements, attribute-bearing withdrawals, repeat
announcements, and exit-kept routes directly to the peer. Peers with
`rib { from disable; }` receive nothing from the BGP RIB or Adj-RIB-In and have
their route refreshes answered directly by the BGP engine from their configured
and standing direct routes. Direct routes and RIB-selected routes arbitrate
shared outbound slots cleanly, handing prefixes back to the RIB when the last
direct route is withdrawn. Run-time peer creation grants send access to the
creating endpoint and any endpoints named at creation, and reloads refuse a
live `rib to` flip on a running endpoint while re-establishing peers whose
`rib` lines changed.

## Corrects

Routing local API announcements unconditionally through the BGP RIB origin
intake broke 17 ExaBGP 5.0.15 API compatibility cases covering non-unicast
withdrawal attributes, multi-NLRI grouping, exit-kept routes, burst ordering,
and API-created peer delivery.

## Exposure

Any operator running migrated ExaBGP scripts or direct BGP API producers
alongside `bgp-rib`, or isolating a BGP peer from the RIB via bus policy.

## Upstream

none

## Asked by

none
