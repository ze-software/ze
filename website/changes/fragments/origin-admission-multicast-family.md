---
spec: origin-admission-multicast-family
topic: Redistribution
found-by: review
---

## Before

Redistributing an IPv4 or IPv6 multicast prefix into BGP failed admission before
reaching any peer because the redistribution admission lookup accepted only
`ipv4/unicast` and `ipv6/unicast`.

## After

BGP redistribution admission accepts `ipv4/multicast` and `ipv6/multicast`
alongside `ipv4/unicast` and `ipv6/unicast`, delivers multicast prefixes in
`MP_REACH_NLRI` with per-session next hops, and keeps unicast and multicast
records for the same prefix separate across announcements and withdrawals.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
