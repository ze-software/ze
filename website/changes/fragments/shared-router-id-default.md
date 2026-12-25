---
change: shared-router-id-default
topic: BGP
found-by: interop
---

## Before

A router that peered with Ze over both IPv4 and IPv6 got only one session. It presents one router-id on both, and Ze refused the second session with Bad BGP Identifier unless `bgp session allow-shared-router-id` was `true`.

## After

Ze accepts both sessions by default and raises the warning `doctor-bgp-router-id-shared`, which names both neighbors and says what to do. When both sessions reach one router, set `bgp session allow-shared-router-id true` and the warning goes away. When they reach two different routers, change the router-id of one of them. Set the leaf to `false` to refuse the second session, as Ze did before. A change to the leaf applies to the next session that opens, and leaves running sessions up.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
