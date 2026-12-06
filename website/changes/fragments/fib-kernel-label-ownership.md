---
spec: fib-kernel-label-ownership
topic: MPLS
found-by: review
---

## Before

LDP, OSPF Segment Routing, and RSVP-TE programmed table-0 MPLS ingress label pushes directly into the kernel FIB alongside the system RIB, bypassing cross-protocol administrative-distance selection:

- A label push could overwrite a live BGP labeled-unicast or static route for the same prefix, a push withdrawal could delete the system RIB's route for that prefix even when no push had been installed, and a route replace or withdrawal without priority scoping could delete another owner's protocol-250 route in the same table.
- BGP labeled-unicast (SAFI 4) routes were mirrored into a separate Loc-RIB family from ordinary unicast (SAFI 1), preventing cross-protocol administrative-distance arbitration against OSPF, IS-IS, static, and RSVP-TE routes for the same prefix.
- Across a daemon restart with `flush-on-stop false`, the kernel FIB writer reconciled leftover IP routes only: leftover `AF_MPLS` transit swap and pop labels from the previous run were not reclaimed, causing `EEXIST` refusals on re-apply and leaving dropped labels forwarding indefinitely. With `flush-on-stop true`, stopping Ze left `AF_MPLS` swap/pop labels and label-source pushes behind in the kernel.

## After

- All table-0 MPLS ingress pushes flow through the unified Loc-RIB and system RIB under single-writer administrative-distance selection: OSPF Segment Routing attaches outgoing Prefix-SID labels to OSPF's own routes, RSVP-TE ingress LSPs compete under `rib { distance { rsvp-te } }` (default `100`, carrying path MTU to Linux `RTAX_MTU` and omitting Implicit NULL label 3 on the wire), and LDP publishes remote FEC-to-label bindings so the system RIB decorates unlabeled winning OSPF, IS-IS, and static unicast routes whose resolved next hop matches the advertising LDP peer (never overwriting connected, BGP, RSVP-TE, or already-labeled routes).
- BGP labeled-unicast (SAFI 4) routes arbitrate in the same unicast Loc-RIB table as SAFI 1 routes, so a better-ranked BGP labeled-unicast route wins cleanly against OSPF, IS-IS, RSVP-TE, and LDP bindings.
- The direct MPLS FIB bus carries only `AF_MPLS` transit swap/pop entries and RSVP-TE private-table facility-backup bypasses; table-0 pushes on that channel are refused.
- The kernel FIB writer persists `AF_MPLS` in-label ownership in Ze's state store, reclaims attributed leftover labels in place across a `flush-on-stop false` restart without `EEXIST`, sweeps dropped attributed labels after `sweep-delay` (surfacing any unattributed leftovers under `doctor-fib-sweep-incomplete` and requesting post-sweep replay if a late write collided), and flushes all Ze-owned `AF_MPLS` labels on stop when `flush-on-stop true`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
