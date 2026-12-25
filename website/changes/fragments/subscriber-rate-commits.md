---
change: subscriber-rate-commits
topic: BNG
found-by: review
---

## Before

A commit that changed the rates of `l2tp shaper` succeeded, but new L2TP and PPPoE sessions kept the old rates until the plugin restarted. When traffic control refused a new rate for a session, the previous limit could be gone too, while the warning said that the session kept it. When that happened to a RADIUS CoA, there was no warning, `show l2tp shaper` still listed the rate, and the CoA of every other subscriber got a NAK. A `traffic control` interface entry with no `qdisc` block made the commit fail with `unsupported qdisc type`, and at a start no interface got its limits.

## After

A commit that changes `l2tp shaper` applies to the sessions that start after it. Sessions that are up keep their rate. After a refused rate, Ze puts the previous rate back, and `doctor-l2tp-shaper-not-applied` says when it could not. When the `traffic` plugin stops or fails to start, the same warning lists each session that lost its limit. A CoA that costs a session its limit gets the same warning, and other subscribers can still change their rate. `doctor-l2tp-shaper-not-restored` names the command that removes the shaping of an ended session when there is one, and it ends when traffic control loads a backend. An interface entry with no `qdisc` block changes nothing on its interface, and the other interfaces get their limits.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
