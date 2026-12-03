---
spec: bgp-refresh-reapplies-export-policy
topic: BGP
feature: bgp-protocol
found-by: review
---

## Before

When a BGP peer sent a ROUTE-REFRESH (or when a whole-chain Graceful Restart /
Long-Lived Graceful Restart stale re-advertisement ran after an export-policy
change), Ze fed each route's already-exported Adj-RIB-Out attributes back into
the export filter chain. Non-idempotent export actions such as
`as-path-prepend` applied an extra time on every refresh, doubling the prepend
on the wire. On plain RFC 2918 ROUTE-REFRESH sessions without RFC 7313 Enhanced
Route Refresh (BoRR/EoRR), tightening an export filter to deny a previously
advertised route suppressed the re-advertisement instead of withdrawing it,
leaving the peer holding the denied route indefinitely.

Reloading an unchanged peer configuration that used an in-process compiled
policy chain falsely flagged the policy as changed (because evaluator functions
and refusal counters were compared with `reflect.DeepEqual`) and raised the
peer's export watermark. Conversely, editing definitions inside an external or
in-tree `filter-update` plugin (`bgp-filter-community`, `bgp-filter-family`,
`bgp-filter-modify`, `bgp-filter-remove-private-as`, or `bgp-role`) left the
peer's export watermark unchanged, so stale routes were not re-evaluated under
the updated filter definitions. A stale re-advertisement decided concurrently
with a policy reload could also emit bytes from the old chain after the new
generation published, and explicit raw diagnostic UPDATE writes falsely raised
the export watermark once a peer's export generation was non-zero.

## After

Ze retains each advertised route's pre-policy export input (producing rail,
original AS-path width, non-MP path attributes, full original MP_REACH next-hop
octets, and registered export metadata) beside its sent Adj-RIB-Out view,
reusing the sent attribute pool reference whenever non-MP attributes match.
Every ROUTE-REFRESH and whole-chain stale re-advertisement evaluates the
current export policy chain once over that original input through the route's
producing rail (originated announce gate or general/route-server forwarding
transformation), keeping `as-path-prepend` and other export edits exact across
any number of refreshes.

When current export policy denies a held route on a plain RFC 2918 refresh or
whole-chain stale pass, Ze emits an ownership-fenced bare withdrawal for that
sent receipt and removes it from Adj-RIB-Out. If the route's source still
desires the advertisement, a later refresh after policy permits again restores
it once under a fresh receipt; source withdrawal, replacement, or session
retirement cancels the pending desire and prevents ghost revival. Session-bound
replay controls settle retired-session refusals deterministically without
leaving stale state or probing ended sessions.

No-op config reloads compare compiled policies semantically and leave peer
sessions and export watermarks untouched. Filter plugins whose export
definitions change emit `bgp:filter-definition-changed` before Apply or
rollback acknowledges, raising matching peers' export watermarks synchronously
without scanning tables or stalling concurrent traffic. Stale re-advertisements
re-check the peer's export generation under the write lock before emitting
bytes (re-deciding outside the lock up to a bounded retry limit), and explicit
raw diagnostic UPDATE writes leave the export policy watermark unchanged.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
