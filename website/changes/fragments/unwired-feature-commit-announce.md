---
journal: unwired-feature 2026-09-05
topic: BGP
found-by: review
---

## Before

A named commit could hold withdrawals only. A route announced with `send bgp`
while a commit was open went to the peers at once, `request commit show`
reported 0 queued, and `request commit rollback` left the route advertised. The
FlowSpec injection page told operators to stage a mitigation that way.

## After

`request commit announce <name> peer <selector> text <update text>` holds an
announcement until `request commit end` or `eor`. The text is checked when it is
typed, `show` lists the held routes, and `rollback` discards them with nothing
sent. The command needs the same authorization as `send bgp`. `send bgp` still
sends at once.

`end` sends the routes one after another, not as one atomic update.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
