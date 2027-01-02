---
change: commit-risk-warning-session-route
topic: Config
feature: configuration
pages: docs/guide/config-editor.md, docs/guide/command-reference.md, docs/guide/operations.md, docs/plugin-development/protocol.md
compare: none: no comparison page describes the risk warnings of a commit
---

## Before

Ze warns before a remote `commit now` that can cut off your own session. For a change to the
route that carries your session, the warning never came. You could point that route at a next
hop that does not answer, and `commit now` applied it and cut you off. This was so for
static, OSPF, IS-IS and BGP routes.

## After

`commit now` is refused with a risk warning when the change can affect the static, OSPF,
IS-IS or BGP route that carries your session. That includes a default route, and a session in
a network instance. Use `commit confirmed <seconds>`, `commit monitored <seconds>`, or
`commit now force` when you are sure.

When Ze cannot tell which protocol the route came from, it warns about each change that could
affect it. When it cannot find the route at all, that is a change to any OSPF or IS-IS
interface or BGP peer that could carry your session.

For BGP, that covers the peer that gave the route, its group and the settings of the `bgp`
level. A session in a network instance can use a route that came from a VPN peer of the
default instance, and that peer is covered too. A new static route gives a warning when it
would take over from the route you use now.

Some changes can still cut you off with no warning:

- a change to an RSVP-TE route
- a change in another network instance, when the route to you is leaked from there
- a change to the route that leads to the next hop of your route
- a change inside a filter that the BGP peer names
- another value for the TCP MD5 password of the BGP peer
- a change to a `bgp healthcheck` that withdraws the prefix your answers go to
- a static route that did not work before and that you correct
- the first static route of a router that had none

When you are not sure, use `commit monitored` or `commit confirmed`.

`show route lookup` now answers the prefix, the protocol and the metric of the route that
matches, such as `0.0.0.0/0` for the default route.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
