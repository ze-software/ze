---
change: bgp-bfd-strict-hold-down-and-admin-down
topic: BFD
---

## Before

On a BGP peer with `strict true`, a `hold-down` and no `delay-open`, Ze sent no
KEEPALIVE while it served the hold-down interval. A neighbor whose hold time ended
in the interval closed the session. An UPDATE that the neighbor sent in the
interval made Ze end the session with a Finite State Machine Error. When the
neighbor switched BFD off and on again in the interval, the session could be
established before BFD had been up for the whole interval.

When the neighbor had BFD switched off (AdminDown), a new session of a strict peer
did not come up.

Switching BFD on again could close an established BGP session with Cease / BFD
Down. It happened when `shutdown true` was removed from a BFD session that the
BGP peer shared, and when a new BFD handshake did not complete.

A second OPEN on a connection reached the plugins before Ze refused it. Graceful
Restart then kept the capability of that OPEN in place of the one the session had
agreed.

With no `send-hold-time` set, Ze computed the send hold time from the configured
`receive-hold-time`, also when the neighbor had offered a shorter hold time.

When BGP, OSPF or static routes read BFD state changes too slowly, Ze dropped the
newest change and wrote only a debug log line. BGP could miss a path failure that
way.

## After

Ze serves the hold-down once the neighbor's KEEPALIVE has arrived, before the
session is established. The interval counts from the last time BFD
came up. Ze sends KEEPALIVEs while it waits, and `show bgp peer` gives the reason
`bfd-wait` with the detail `hold-down`. An UPDATE from the neighbor stays unread
until the interval ends, and so do the KEEPALIVEs behind it. Keep `hold-down` well
below the hold time, or Ze's own hold timer can end the session.

BFD switched off on either side no longer holds a new strict session back. Ze
knows that the neighbor switched it off once a BFD packet says so. As before, it
does not close an established session.

Switching BFD on again leaves an established BGP session up. Ze closes that session
for BFD only when BFD was up and went down.

Ze refuses an unexpected OPEN before any plugin sees it. The neighbor gets the same
NOTIFICATION as before.

The automatic send hold time is 8 minutes or twice the hold time agreed with the
neighbor, whichever is longer. The value changes only for a peer with a
`receive-hold-time` above 240 seconds whose neighbor offers less.

A protocol that falls behind on BFD state changes now loses the oldest one and
always gets the newest. BGP now closes an established session when the lost
change was a path failure. Ze reports it in the log and in `show errors` as
`doctor-bfd-client-behind`, at most once a minute for each BFD session.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
