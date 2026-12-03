---
spec: bgp-peer-state-fsm-and-reason
topic: BGP
feature: bgp-protocol
---

## Before

BGP peer commands (`show bgp`, `show bgp family`, `show bgp peer list`, `show bgp peer detail`, `show bgp health`, `capabilities`, `statistics`) and `monitor bgp` reported Ze's outer lifecycle name under `state` instead of the RFC 4271 session FSM state. A peer sitting in Idle between failed outbound dial retries displayed `connecting`, a passive peer waiting for inbound connections displayed `active` (opposite to RFC 4271), and `idle-hold` could not distinguish operator shutdown from a prefix-limit hold. The Looking Glass and Web peers pages did not match non-established states consistently, and Prometheus exported lifecycle gauges without an RFC 4273 session FSM gauge.

## After

All native BGP peer answers report the lowercase RFC 4271 Section 8.2.2 FSM state under `state` (`idle`, `connect`, `active`, `opensent`, `openconfirm`, `established`), move Ze's outer lifecycle to `peer-state` (renaming `active` to `passive`), remove the redundant `fsm-state` key, and add structured reason fields (`state-reason`, `reason-detail`, `next-retry`) covering operator shutdown, prefix-limit holds and timers, BFD waits (including DelayOpen BFD-pending states), received/sent NOTIFICATIONs, classified outbound TCP dial failures (`connect-refused`, `connect-timeout`, `connect-unreachable`, `connect-failed`), and passive waits. `monitor bgp` renders State and Reason columns with live retry countdowns, Web and Looking Glass HTML colour all six FSM states, the Looking Glass birdwatcher API reports the FSM state and reason code in `info` without leaking OS dial text or operator messages, ExaBGP `status` preserves byte-identical uppercase FSM output, and Prometheus adds the push-model `ze_peer_fsm_state{peer}` gauge using RFC 4273 values 1 through 6 alongside the lifecycle metrics (now labeling passive peers `passive`).

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
