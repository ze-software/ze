---
spec: cli-command-rationalization-show-bgp-peer
topic: BGP
---

## Before

BGP peers were inspected directly under `show bgp` (for example `show bgp edge1`, `show bgp | capabilities`, `show bgp | limit peer edge1`), where a peer name competed with BGP subcommands such as `rib` and `rpki`. Peer answers were wrapped inside an overview record whose configured peer name was keyed as `peer`, so `| select` and `| where` acted on the wrapper instead of the peer rows. `show bgp | summary` rendered state, peer state, state reason, and administrative shutdown in four separate columns, `routes-accepted` was duplicated under `routes-received` with no pre-policy received route count, and `show bgp | summary | match disabled` returned no rows because `disabled` did not appear in the raw JSON fields. Unmatched daemon commands returned a bare `unknown command` error and unknown pipe operations returned bare strings with no explanation or fix command. In the BGP session, withdraw-only bodies synthesized during RFC 7606 treat-as-withdraw and RFC 7313 enhanced route refresh BoRR/EoRR markers bypassed the received-prefix set, which could over-count received routes and trip maximum-prefix limits falsely.

## After

BGP peers have their own subject, `show bgp peer`, which returns the peer rows directly as a JSON list with each configured peer named in `name` (and `address` holding its IP), so `| select`, `| where`, `| limit name`, and `| limit family` act on the rows themselves and `show bgp peer rib` selects the peer named `rib`. If a peer shares its name with a view, use the explicit key, as in `show bgp peer | limit name history`. Bare `show bgp` returns the full BGP data and owns `show bgp | summary` (speaker header above a compact table of every configured peer, including configured peers with no live session, flap count, last error, and separate counting of administratively disabled peers) and `show bgp | status`, while `show bgp peer` owns `| capabilities`, `| statistics`, `| history` (naming the peer in `name`), and `| session-facts`. In `| text` and `| table`, `show bgp | summary` renders one Junos-style `State` cell (`-/Received/Accepted/0` when established, `disabled` when administratively down, or the lower-case FSM state with its reason), while structured formats keep every field separate and carry `routes-received` (counted pre-policy by each BGP peer session from an exact per-family route set, including across treat-as-withdraw bodies and RFC 7313 BoRR/EoRR purges) beside `routes-accepted` and `routes-sent`. The Looking Glass peers table displays the `Received` column from `routes-received` and the birdwatcher API maps `routes_received` from it. On human chains (`| text` and `| table`), `| match` and `| exclude` search the rendered cells so `show bgp | summary | match disabled` finds administratively down peers. Unknown commands and unknown pipe operations now return structured operator errors with a why and a runnable help fix (`show command help "<prefix>"`, `show command catalog`, or `ze pipe help`).

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
