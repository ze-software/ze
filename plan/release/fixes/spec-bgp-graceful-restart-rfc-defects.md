# Spec: bgp-graceful-restart-rfc-defects

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Implemented GR and LLGR must not claim preserved forwarding state that Ze did not verify, answer an early refresh without its BoRR or not at all, keep a neighbor's stale routes for the wrong time, or ship without interop proof. |
| RFC gaps | - |
| Depends | `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding` (closed), for AC-11 and AC-12 (D11 and D16): its start hook hands the reactor the record-valid fact and the missing prefixes (its AC-9), it writes a record at every stop that opens a retention window and preserves forwarding (its AC-10), and it builds the question to the forwarding plane (its AC-16). Every other phase is independent of it. `spec-bgp-graceful-restart-rfc-defects-2-llgr-egress`, for AC-27 and AC-28 (D22 and D23): they change code that it writes. D24, D25 and D26 (AC-30 to AC-32) depend on neither child |
| Phase | All the code, the scenarios and every functional test are on `main` (AC-14 (l) to (p) in `816a3c21ba`, reviewed twice on 2026-12-31). Child 2 and child 1 are closed. The closing review is done. Left: the owed commands of the closure and its two commits |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The strict RFC re-read of `spec-rfc-requirement-quote-hand-backfill` (2026-09-27)
identified six control-plane Graceful Restart (RFC 4724) and Long-Lived Graceful
Restart (RFC 9494) defects (D1 through D6), five `weak` RFC audit verdicts (AC-4),
and one `RFC9494-4.3-2` gap, followed by a Restarting Speaker forwarding-deferral
defect (D7, 2026-11-24) and six control-plane journal rows.

A full HEAD verification on 2026-11-26 confirmed that D1, D2, D3, D4, and D6,
three of the five AC-4 verdicts (`RFC9494-4.2-8`, `RFC9494-4.3-1`,
`RFC9494-4.3-3`), the `RFC9494-4.3-2` `{gap}` removal, and four of the six
control-plane journal rows have ALREADY landed in HEAD (retired below into
`## Existing Mechanisms` with exact symbol and audit proof).

`RFC4724-4-2`, the requirement behind D1, was judged again on 2026-12-28 and stayed
`weak`. The auditor found no code that breaks it, but two proofs were missing, and
this spec owns them (V2, AC-26). Later that day both proofs existed with their
discrimination records, and a second independent audit gave `enforced`. The tests,
the records and the verdict landed in `d8c8a93e4c`.

D7 (RFC 4724 Section 4.1 Restarting Speaker forwarding-state retention against a
competing IGP route during `selectionDeferral`, touching the daemon unified
Loc-RIB, `sysrib`, `zefs`, and Linux/QEMU kernel verification) has been split
into its own child spec in this set,
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`
(see `## Work Not Done`).

Ownership in the set (split again on 2026-12-27, because this spec had grown too
large). Every item has one owner:

| Spec | Owns |
|------|------|
| This spec | D11, D12, D16 to D19 and D22 to D26; V2; AC-8 (a), AC-11 to AC-16, AC-26 to AC-28 and AC-30 to AC-33; the NOTIFICATION phase of `bgp-graceful-restart-frr` and the four `bgp-gr-*` interop scenarios; the rows of its `## Owned journal rows` |
| "The child": `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` | D7, D13 (deferral by default), D14 and D15 (when the Restart State bit is owed), D27 to D30 (the default bound, and BGP in named network instances), its own AC-1 to AC-27 and the journal rows it lists |
| "Child 2": `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-2-restart-marker.md` | D31 (when Ze's own End-of-RIB leaves after a restart), with its own acceptance criteria |
| "The LLGR egress child": `spec-bgp-graceful-restart-rfc-defects-2-llgr-egress`, closed | D5a, D5b, D8, D9, D10, D20, D21 and V1; AC-1 to AC-7, AC-8 (b), AC-9, AC-10, AC-17 to AC-25 and AC-29; the interop scenario `bgp-llgr-stale-received-frr`; the audits of `RFC9494-4.2-6`, `RFC9494-4.3-2`, `RFC9494-4.3-3`, `RFC9494-4.6-1`, `RFC9494-4.6-2` and `RFC9494-4.6-3`; the audits of `RFC4724-4-2` and `RFC4724-4.2-4` made on 2026-12-28; its journal rows |

Identifiers did not change at the split, so they have gaps here. In this spec
"the child" alone always means the first one. The LLGR egress child does not
depend on this spec. Only D22 and D23 here depend on that child: both change code
that it writes, so they land after it. The two specs also meet in one command: D18
sends the source `mark-stale` once more when a peer returns, and D9 there makes
that command also reach pending-desired rows.

The two bits a restarted Ze sends are split between this spec and the child:

- **The Restart State bit (R)** is the child's. It follows the restart, not a
  time window.
- **The Forwarding State bit (F)** is this spec's: D11 says what evidence it
  needs, D16 decides it per family. The evidence comes from the child: the
  record-valid fact and the recorded prefixes that the kernel lost (its AC-9),
  and a record at every stop that opens a retention window and preserves
  forwarding (its AC-10). The child also builds the question that finds the lost
  prefixes, `registry.ForwardingStateHeld`, with its tests (its AC-16). This spec
  reads the answer and asks nothing itself.

The two items below, and D12, D16 to D19, V2 and D22 to D26 in their own sections,
are the work of this spec:

| ID | RFC section | Verbatim quote | Producer | What Ze still does wrong at HEAD (2026-11-26) |
|----|-------------|----------------|----------|----------------------------------------------|
| I1 (interop), its NOTIFICATION half | RFC 4724 Section 4 | Real-daemon proof of NOTIFICATION flush (D1) | `test/interop/scenarios/bgp-graceful-restart-frr/`, `internal/le/interoplab/bgp/`, `docs/architecture/testing/interop.md` | `bgp-graceful-restart-frr` still excludes NOTIFICATION teardown |
| D11 (handed here by the child, 2026-12-08) | RFC 4724 Section 4.1 | "Unless allowed via configuration, the "Forwarding State" bit for an address family in the capability can be set only if the forwarding state has indeed been preserved for that address family during the restart." | `internal/component/bgp/config/loader.go::consumeGRMarker`, `readGRMarker`; `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor`; `internal/component/plugin/registry/registry.go::ForwardingStatePreserved` | `consumeGRMarker` sets `ForwardingPreserved` from `registry.ForwardingStatePreserved` over THIS start's configuration alone. After a `request reboot` (the kernel boots again and holds none of Ze's routes) or after a stop whose running configuration flushed the kernel (`flush-on-stop` true, then a full-store restore or an edited configuration that sets it false), Ze comes back with the marker's Restart State bit and advertises the Forwarding State bit over an empty kernel table, so every helper keeps forwarding on routes Ze no longer has |

Related: `plan/post-release/features/spec-gr-advanced.md` designs RFC 8538 N-bit
retention on top of the landed D1 `ReasonForbidsRetention` path.

### Scope added on 2026-12-22 (D12)

This spec also owns D12, found by the review of
`standards/rfc/short/rfc7313.md`. It was read in the code and not run. It exists
only on a session where Ze advertised Graceful Restart. Two parts of it were added on
2026-12-30 and can meet a session without it: "Before the peer-up event", which an interop
run found, and "The end of a refresh at the start of a session".

RFC 7313 Section 4 (`RFC7313-4-6`): "For a BGP speaker that supports the BGP
Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before
it sends the EoR for the <AFI, SAFI> to the neighbor." The engine obeys this: it
refuses the BoRR (`Session.checkBoRRAllowedHeld`). Every caller but the ordinary
refresh mishandles the refusal when a refresh comes before that End-of-RIB. The
first four are in `internal/component/bgp/plugins/rib` and serve a destination
for which `bgp-rib` is not the selecting owner:

| Who asks | Function | What it does with the refusal today | What the peer gets |
|----------|----------|-------------------------------------|--------------------|
| The peer | `RIBManager.replayLegacyRefresh` | Stops only when the session has ended (`isReplaySessionEnded`). It drops this refusal with no log line and goes on | The routes, then an EoRR with no BoRR before them (`RFC7313-4-1`). The peer marked nothing stale, so it purges nothing |
| `clear bgp rib out` | `RIBManager.resendFamiliesBracketed` | The same | The same (`RFC7313-4-13`) |
| `request bgp reset peer-group soft out` | `RIBManager.replayBound`, through `resendFamiliesBracketed` | The same, and the operator reads `replayed` | The same (`RFC7313-4-13`) |
| `clear bgp rib out-excluding-owner`, which asks for every destination but one | `RIBManager.resendExcludedSent` | Stops, and reports the destination as failed. Nothing asks again | Nothing |
| A peer with `rib from disable` | `Reactor.ResendDirectAndConfiguredForPeer`, in the engine | Returns the error. `Session.handleRouteRefresh` logs a warning, and nothing asks again | No answer to its request (RFC 2918 Section 4, `RFC2918-4-3`) |

The window is normally the short initial update. With `manual-eor` it lasts until
an End-of-RIB is requested. Ze's ordinary refresh handles this refusal:
`selectedDispatch.refreshStep` returns it and keeps the refresh for a
later attempt. Until 2026-12-30 every answer of `bgp-rib` to a neighbor, the ordinary refresh
too, had two more defects at the start of a session ("Before the peer-up event" and "The end
of a refresh at the start of a session" below). FRR 10.7.1 postpones the answer to a neighbor with enhanced route
refresh too. BIRD 3.4.1 drops the request (both are Facts in
`docs/architecture/testing/interop.md`). `RFC2918-4-3` asks for an answer, so Ze
postpones.

**Design.** This is the drafting agent's choice, to be judged with the rest of
the spec. Ze has the right behavior in one place already: when the ordinary
refresh is refused, it keeps the refresh and tries again, at the latest once a
second, until the session ends (`selectedDispatchRetry`). Every other answerer
also keeps a refused refresh for the session, except `clear bgp rib
out-excluding-owner` (point 6). Points 2 and 3 say when each one tries again. The main
session decided those two points on 2026-12-29, and they say what the code does:

1. The refusal becomes an answer of its own, "End-of-RIB not sent yet". It
   crosses the plugin RPC, so an internal and a forked `bgp-rib` can tell it
   from an ended session and from "no BoRR is owed here".
2. On that answer `bgp-rib` sends neither routes nor EoRR for that family. It
   keeps the family for that session. When the sent End-of-RIB event reaches it, it
   sends the whole answer (BoRR, routes, EoRR) at once. If the engine still refuses the
   BoRR then, `bgp-rib` tries again after one second. Without that event it asks
   the engine for a BoRR every 10 seconds, because an End-of-RIB written as a raw
   packet publishes no such event. When one is accepted, no route follows it:
   `bgp-rib` may not have recorded every route sent before the End-of-RIB. It waits
   one second, or until the event if that comes first, and sends a new BoRR with
   the whole answer. This refusal never ends the wait while the session lives. Any
   other failure is logged and drops the kept family. Other families are answered at
   once.
3. The engine also keeps a refused refresh, for a peer with `rib from disable`. It
   keeps the family on the connection and has no timer. The write that completes the
   End-of-RIB, a raw one too, wakes the peer's own worker, which sends the whole
   answer. The goroutine that reads the session never sends a postponed answer. A
   refresh that is not postponed is still answered synchronously, from
   `handleRouteRefresh`.
4. A family is kept once, however often the peer or the operator asks. When the
   session ends, everything kept for it is dropped.
5. A postponed family is neither a success nor a failure, and both commands say
   so. `clear bgp rib out` names the peer and the family it postponed, why, and
   what ends the wait. In the answer of `request bgp reset peer-group soft out`
   the row of that peer gets the result `postponed`, beside today's `replayed`,
   `queued`, `skipped` and `failed`, with the same reason. Neither command waits
   for the End-of-RIB or for its sent event. Ze logs a postponed answer once per
   family, at Info.
6. `clear bgp rib out-excluding-owner` keeps what its pages say today. A refused
   BoRR fails that family at once. So does an End-of-RIB that was sent and whose
   sent event `bgp-rib` has not applied: the command then asks for no BoRR. The
   command names the peer and the family, says why, and names `clear bgp rib out`
   for them as the repair. It sends that family nothing and keeps nothing for
   later. No request of a neighbor is lost, because no neighbor asked. The repair
   is then postponed by points 2 and 5, and it ends the wait for the sent event.
7. The same gap exists later in a session. `bgp-rib` applies sent events and answers a
   ROUTE-REFRESH on one goroutine. A new prefix that leaves after the ROUTE-REFRESH was
   queued and before the BoRR has its sent event behind the ROUTE-REFRESH. The answer
   would leave it out, and the peer would remove it at the EoRR. So the engine's answer to
   a BoRR names the last UPDATE with a sent event that left on that connection before it
   (`last-update-id`). `bgp-rib` reads the routes only when it has applied that event or a
   later one of the session. Until then the refresh is a kept family whose BoRR left, and
   no event handler waits. Its event wakes the worker, which sends the routes and the EoRR
   between the same markers. When the event does not come within 10 seconds of the BoRR,
   the recorded routes leave and no EoRR follows, because Ze knows that a route is missing.
   Ze logs the failed family with its repair, and the family stays owed: when that event or a
   later one of the session is applied, `bgp-rib` sends one whole new refresh. A session that
   ran before `bgp-rib` joined it, when no UPDATE left since, ends the same way, but nothing
   stays owed there, because `bgp-rib` does not know the routes sent before.
   `clear bgp rib out-excluding-owner` keeps nothing: it looks for the event each second
   within its own 30 seconds, and then fails the family with no EoRR. When it runs
   while a refresh of the family waits, that refresh starts again with a new BoRR. A peer
   without enhanced route refresh gets no BoRR, so nothing waits.
   The worker of an ordinary neighbor, for which `bgp-rib` is the selecting owner, waits in
   the same way for the configured routes, because a reload can write one just before the
   BoRR. The answer to its BoRR request (`SelectRefresh`) names the UPDATE too. The worker
   looks each second and holds back no other route. Without the event the refresh ends in the
   same way 10 seconds after the BoRR and stays owed, and the command that waits for it fails
   with the reason.
   The answer to a bound BoRR names the last UPDATE of any kind. The answer to
   `SelectRefresh` leaves out the UPDATEs written for `select-routes`, because the selecting
   owner has their receipts. An applied event says that `bgp-rib` handled each earlier event,
   not that it stored each route: a refused or lost event still counts.

The main session decided point 6 on 2026-12-29. The command promises its operator
one definite result: refreshed, or failed with the destination named. The pages say
so: "Owner-excluded operational replay" in
`docs/architecture/plugin/rib-storage-design.md`, "Readvertising a Stale Route" in
`docs/guide/graceful-restart.md`, the command reference and the command catalogue.

With `manual-eor` the wait lasts until the End-of-RIB is requested, which is what
the RFC sentence asks for. A session without enhanced route refresh, or where Ze
did not advertise graceful restart, owes no such order. D12 changes something for it only at
the start of a session, as the next two parts say. The two exceptions are point 7, on a
session with enhanced route refresh, and a first refresh later in a session whose End-of-RIB
event never came (second part, without a selecting owner).

**Before the peer-up event.** A request can also come before the peer-up event of its
session. The startup hold (`bgp update-delay`) keeps that event back, and the engine passes
a ROUTE-REFRESH on at once. `bgp-rib` had no destination to answer it on and lost the
request, as the selecting owner too. The FRR run of `bgp-gr-restart-bits-frr` found this on
2026-12-30. Now `bgp-rib` keeps the family until that event, which decides who answers
(`keepEarlyRefresh`, `answerEarlyRefreshes`):

| What the peer-up event says of the session | Who answers |
|--------------------------------------------|-------------|
| `bgp-rib` is the selecting owner | The worker of that neighbor. It sends the first routes, then the refresh |
| `bgp-rib` is not the selecting owner | The kept family of point 2 |
| `rib from disable` | The engine, which had the request itself. `bgp-rib` drops its copy |

Point 4 holds here too: a family is kept once, and the end of the session drops it, also
when no peer-up event came. A bus filter can keep every state event from `bgp-rib`, so a
request on a new session also drops what an earlier session of that neighbor asked for.

A neighbor without enhanced route refresh gets the first table and then the routes once
more, without markers. The first table already answers its request, so RFC 2918 does not
owe the second.

A session with `rib from disable` and without graceful restart or enhanced route refresh
stays as it is. The engine answers its request at once, although its configured routes then
leave during the hold (`handleRouteRefresh`, `ResendDirectAndConfiguredForPeer`;
`sendEngineRefreshMarker` refuses a BoRR only when Ze advertised graceful restart).
`clear bgp rib out` does the same. Two pages said that nothing leaves during the hold, or
left this case out. They now state it ("Documents departed from").

**The end of a refresh at the start of a session.** The reactor writes the configured and
the direct routes, and `bgp-rib` learns of them only from their sent events. An EoRR before
those events are applied would make the neighbor drop these routes. So a refresh toward a
neighbor with enhanced route refresh waits for the sent event of the End-of-RIB, which
follows them:

| | `bgp-rib` is the selecting owner (`sentEventOwed`) | `bgp-rib` is not the selecting owner (`postponeForSentEvent`) |
|---|---|---|
| What waits | The routes and the EoRR. The BoRR has left, and the neighbor gets only that one | The whole answer. `bgp-rib` keeps the family as in point 2, without asking for a BoRR |
| Without that event | The answer goes on 10 seconds after the BoRR | The answer leaves after about 11 seconds, after one more BoRR that no route follows. On a session with graceful restart it never starts before Ze has sent its End-of-RIB |
| Which refresh waits | One that begins until 10 seconds after `bgp-rib` reported the session as ready, and one whose BoRR was refused before, because the End-of-RIB has then just left | Each one until that event is applied or one wait for it ran out (`endSentEventWait`). So a family waits once in a session. Where the event never comes, that can be long after the start |
| How `bgp-rib` knows of enhanced route refresh | From the engine's answer to the BoRR request | From `bgp:negotiated` (`noteRouteRefresh`) |

- A raw End-of-RIB publishes no sent event, and without graceful restart `manual-eor` can
  withhold the End-of-RIB.
- The refresh holds back no other route meanwhile.
- A neighbor without enhanced route refresh does not wait, because it removes nothing. Nor
  does a session that was up before `bgp-rib` joined it: that event can have passed. With
  enhanced route refresh, the second one still waits for the last UPDATE before its BoRR
  (point 7).
- A prefix-restricted `request bgp rib refresh-selected` does not wait for a postponed
  refresh (`barrierKeys`). The form without a prefix does.
- Without a selecting owner, `clear bgp rib out` and `request bgp reset peer-group soft out`
  postpone the family for the sent event too. Ze applies the queued events once before the
  command, but serves the neighbors one after another, so a route sent to a later neighbor
  after that can be missing. The reason is one of its own: Ze has not recorded all the
  routes that it sent on this session yet. The first answer gives it also when
  the End-of-RIB is not sent. Once the engine refused the BoRR, the reason is that the
  End-of-RIB is not sent. With a selecting owner the commands queue the refresh on the
  worker and return.
- For the selecting owner the wait for the sent event is no fault. `show rib bgp | status`
  names it, but no warning, doctor finding or failed-destination metric comes from it
  (`faultLocked`), and it does not make the release of a source fail (`failsOutput`). A real
  failure beside it stays reported.

D22 gives the kept family a second reason, from phase 5h: the BoRR was sent, and an
election still owes a prefix ("So the EoRR waits for the election"). It is still one
entry for each family and session. In that case a new request starts the answer again
with a new BoRR, and what ends the wait is the election. The reason holds also where Ze
did not advertise graceful restart. A session without enhanced route refresh has no
markers: Ze offers the owed prefixes again, and no EoRR follows.

### Scope added on 2026-12-22 (D16, D17, D18)

Found by reviews of the graceful restart code against RFC 4724 and RFC 9494.
Each was read in the source and none was run.

**D16: the F bit is one answer for every family, and a constant in the
long-lived capability.** D11 and D16 together are one rule for F, stated below
under "The rule for F".

What the RFCs say:

- RFC 4724 Section 4.1: "Unless allowed via configuration, the "Forwarding
  State" bit for an address family in the capability can be set only if the
  forwarding state has indeed been preserved for that address family during the
  restart."
- RFC 9494 Section 3.1, on the F bit of code 71: "When set (value 1), the bit
  indicates that the state has been preserved."
- RFC 9494 Section 5: "If the LLGR F bit is set, the corresponding GR F bit
  should also be set, since to do otherwise would cause the state to be cleared
  on the Receiving Router per the normal rules of GR". The same section calls
  the setting "implementation dependent", and says the bit "should be set
  scrupulously according to whether state has been retained" where lost state
  can cause a loop or lasting packet loss.

None of these uses a capitalized keyword, so no requirement row is broken. The
bit states a fact all the same, and Ze states it when it is false.

What Ze does today:

| Fact | Source |
|------|--------|
| Code 64: `SetFBit` sets F on every family tuple. Its comment gives the reason: "Ze installs the routes of every family it carries through one forwarding plane" | `internal/component/bgp/grmarker/grmarker.go`, called by `restartFlagsFor` |
| That reason is false. Only IPv4 and IPv6 unicast, multicast and labeled unicast reach the Loc-RIB that `sysrib` and `fib-kernel` program from. For VPN, EVPN and every other family `mirrorToLocRIB` returns early ("NOT MIRRORED for a non-CIDR family") | `internal/component/bgp/plugins/rib/rib_bestchange.go`; `IsCIDRFamily`, `internal/component/bgp/plugins/rib/storage/familyrib.go` |
| FlowSpec is programmed, and never survives. A clean stop flushes the firewall tables by default, and in every case `flowspec-firewall` removes the previous process's table when it starts (`clearStaleRules`), before any route is learned. It does not claim to preserve forwarding state | `internal/plugins/flowspec-firewall/engine.go` |
| EVPN routes are decoded, stored and re-sent. No Ze code that programs a bridge or VXLAN table from them was found, so there is no forwarding state to preserve | search of `internal/` for such code |
| Code 64 names every family of the session by default, so F is claimed for all of these after a `request restart` | `parseGRCapValueWithOmissions`, `internal/component/bgp/plugins/gr/` |
| Code 71 carries F as the constant `0x80` on every family, written when the configuration is loaded. A first start therefore sends F clear in code 64 and F set in code 71 | `parseLLGRCapValueWithOmissions`, `internal/component/bgp/plugins/gr/gr_llgr.go` |

**The rule for F (D11 and D16).** Ze sets F for a family when all of these hold:

1. The grant of the restart marker has not expired, and the child's record is
   valid for this start: it came back, decoded whole, and carries the boot
   identity of the running kernel. A stop writes the record only when a FIB writer that
   runs at that moment keeps its routes ("The writer that runs" below). It also writes none while the route selection of a
   restarting start still runs in any network instance (`Reactor.SelectsAfterRestart`).
   The routes that the restart before kept or lost are not among the selected ones then,
   so a record would hide them. The window and R stay.
2. A FIB writer that will run for this start's configuration preserves forwarding state
   under it (`registry.ForwardingStatePreserved`). The writer that runs decides, and not
   a written `fib` block. "The writer that runs" below gives the rule.
3. A forwarding plane that preserves state declares the forwarding table of the family.
   Labeled unicast goes to the table of unicast (`ribevents.LocRIBTarget`), so a plane that
   declares unicast answers for both. Ze binds no label of its own to a labeled route
   (`docs/guide/mpls.md`, "Ze as the next hop"), so the route in that table, with the label
   to push, is the whole forwarding state of the family. A route that is lost from the table
   counts for both families (condition 4). A plane
   declares its tables, as the families they are named after, in its own registration, so
   BGP names no plane and no plane's families. A family whose table no plane declares has no
   preserved state. The declaration alone says
   nothing of a restart: `fib-vpp` declares the families it programs, for the check of
   `ze doctor`, and does not claim to preserve them, so F stays clear there. When several
   writers that will run declare that table, each of them has to claim it. With
   `fib { kernel { } vpp { } }` F is therefore clear: the traffic of the peers goes through
   VPP, and Ze does not check which routes VPP kept ("Why F stays clear with VPP" below).
4. The kernel still holds every recorded prefix of the forwarding table of that family.
   The child hands over the prefixes that are missing. One missing prefix clears F for each
   family that uses the forwarding table it is missing from, in that network instance:
   unicast and labeled unicast of one address family together. The record holds only the
   winner of a prefix, so Ze cannot tell whether the other family had a route for it too.
   The other tables, and the other instances, are left alone. A recorded route that redirects into
   another instance's table counts as held only when that table still holds the
   prefix; the child owns the details. In a named network instance F also needs that the
   VRF device was not made again since the stop, by the start or by a later commit. A commit
   that was undone or that failed counts too, because the new device has an empty table.
   Ze asks this for each OPEN.
5. The route selection of this family still waits in this network instance. When
   the wait ends, the routes that nothing refreshed are removed, so nothing is left
   to claim. `bgp-rib` releases each family on its own. When the end of one family
   removed a route of the last run from the forwarding table, F is clear from then on for
   the other family that uses this table too. A stale BGP route that had already lost its
   prefix to a better route counts as removed too, although the forwarding table had moved
   on before: F is then clear where it could be set, which is the safe direction. An instance with `max-delay 0`
   waits for nothing: Ze puts none of its recorded routes back, so it never sets F
   there, unless `forwarding-state-always` names the family.

Ze judges F for each network instance, and a session gets the answer of its own
instance. The grant of condition 1 and the wait of condition 5 are those of that
instance. A reload that gives an instance another table drops its grant, and a reload that
is refused or undone keeps it. The record is one file for all of them. The child says what else a named
instance needs. The main session decided this on 2026-12-29, because RFC 4724 Section 3
defines the bit for "routes that were advertised with the given AFI and SAFI", and a
session advertises the routes of its own instance.

Code 64 and code 71 take the same answer for the same family. A cold start and a
start after a cut-off run (child D15) have no grant, so F is clear in both. The
configured code 71 value carries F clear, and the reactor sets the bit when it
builds the OPEN, where code 64 gets its own.

FlowSpec, EVPN and VPN families then carry R with F clear after a restart. The
cost is that a helper drops its stale routes of those families when the session
comes back (RFC 4724 Section 4.2) and relearns them from Ze. While the session
is down it keeps them as before.

**The writer that runs (D16).** Today the bit needs a written `fib { kernel { } }` block
(`preservesForwardingState`, `internal/plugins/fib/kernel/register.go`). A router with
static routes, OSPF or IS-IS and no `fib` block does not need that block to forward: Ze
loads `fib-kernel` itself. That writer keeps its routes over a planned restart, and Ze
still sends F clear. So the peers drop good routes, and nothing tells the operator why.
With this rule such a router sends F as one with the block does. The table is about a start
on that configuration:

| The configuration | The writer that runs | Condition 2 |
|-------------------|----------------------|-------------|
| `fib { kernel { } }` | `fib-kernel` | Holds, unless `flush-on-stop` is true |
| No `fib` block, and `static`, OSPF, IS-IS, LDP, RSVP-TE or `bgp-epe` | `fib-kernel`, loaded by Ze | Holds |
| The same, with `interface { backend vpp; }` | `fib-vpp`, loaded by Ze | Does not hold: that writer declares its families and does not claim to preserve them |
| `fib { kernel { } vpp { } }` | `fib-kernel` and `fib-vpp` | Holds for `fib-kernel` alone. F stays clear by condition 3, because `fib-vpp` declares the same families and does not claim to preserve them |
| `fib { dummy { } }` as the only `fib` block, and one of the protocols above | `fib-dummy` alone | Does not hold |
| No `fib` block, and BGP as the only protocol | None. Ze installs no route in the kernel | Does not hold |
| An endpoint named `fib-kernel` that runs a program of another party | None of Ze, and Ze adds none | Does not hold |

- **One judgement at the start.** The writers come from the shared answer that the warning of
  `ze doctor` also uses (below). It reads the configuration and the `--plugin` of its own
  process, so it can answer before any plugin runs. The start, the doctor of the daemon and
  this rule then agree on the writers that a start on that configuration loads.
- **The stop asks the running plugins.** A reload can disagree with that answer. When Ze
  loaded the writer itself, the reload keeps it, also when it changes `interface { backend }`
  (`judgeReloadWriters`). So the stop asks the plugin server which FIB writers run
  (`registry.LoadedPlugins`). A program of another party that has the name of a FIB writer
  does not count. When nobody can say which plugins run, Ze writes no record and reports
  `doctor-bgp-gr-marker`.
- **What changes in the question.** `ForwardingStatePreserved` asks only the writers that its
  caller names. `fib-kernel` reads its own section, and without a section it answers for its
  defaults. The registry cannot read a configuration, so each caller hands it the writers.
- **`flush-on-stop` cannot be set for a writer that Ze loaded.** It is a leaf of
  `fib { kernel { } }` and is false by default, so a loaded writer always keeps its routes
  at a stop (`parseFIBConfig`). An operator who wants the flush writes the block. The
  writer is then a written one, and its leaf decides.
- **The record must cover it too.** The child writes the record only when a writer that runs
  at the stop keeps its routes under the running configuration. The stop and the start ask the
  same function (`ForwardingStatePreserved`), and each takes the writers from its own source
  (above). `ForwardingStateHeld` asks the planes that preserve state.
  Today both would leave a loaded writer out, so there would be no record and condition 1
  would fail. This spec lands after the child and changes the question for all of its
  callers at once: the stop, the start, and each named network instance. The record then
  covers a loaded writer. Its format does not change.
- **What stays clear.** When a commit removed the last protocol that needs a writer, the
  reload stopped the writer that Ze had loaded. None runs at the stop, and no record is
  written.
- **A writer on the command line.** At the start, a writer given with `--plugin` counts as a
  written one. At the stop it counts when it runs. An offline command counts only the `--plugin` of its own
  command line.

**Why F stays clear with VPP (D16).** VPP can keep its routes over a restart of Ze. What
happens depends on who runs it:

| VPP runs | When Ze stops and starts again | Source |
|----------|--------------------------------|--------|
| In its systemd unit | Ze closes its connection and leaves the process alone. `fib-vpp` flushes nothing. The next Ze connects to the same process, and VPP forwards meanwhile. A new Ze release that ships another VPP is the exception: it replaces the old one | `stopAndCleanupActive` and `startSystemdVPPInstance`, `internal/component/vpp/lifecycle.go`; `runFibVPPWithOpeners`, `internal/plugins/fib/vpp/register.go` |
| As a child of Ze: on the appliance, in a container, on a host without systemd | Ze kills the process, and its table is gone | `stopAndCleanupActive` |

Ze does not check what VPP kept: `fib-vpp` answers neither `PreservesForwardingState` nor
`HoldsForwardingState`. RFC 4724 Section 4.1 allows F only "if the forwarding state has
indeed been preserved", and Ze does not know that. So F stays clear in both cases. The cost
is in the first one: the peers drop routes that VPP may still forward.
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` owns the
check that would let Ze set F there.

**An operator can order the claim (D16, C-2).** A route reflector that forwards no
traffic has no forwarding state to lose, and its peers must keep its routes over a
restart. A new setting names the families for which Ze always sets F. It is off by
default, and without it the rule above decides alone.

| Point | Design |
|-------|--------|
| Name and place | The leaf-list `forwarding-state-always` in `graceful-restart`, beside `short-lived` and `long-lived`: `forwarding-state-always [ ipv4/unicast ipv6/unicast ];`. Each member is an address family, with the type and the validator of the two family lists |
| Why not `forwarding-state always` in the family entry | There are two family lists. A family written in `short-lived` narrows code 64 to the families written there, so a claim would change what Ze offers. A claim in both lists could also differ for one family. An enumeration with one value is no shape the configuration rules have either |
| What it does | F is 1 for that family in every OPEN, in code 64 and in code 71, wherever that capability lists the family. A first start and the return after a crash or a lost connection are included. The Restart State bit does not change |
| Who sets it | `bgp-gr`, when it builds the two configured values. It is a fact of the configuration, not of a restart. The reactor only adds bits, so it needs no change for this, and an internal and a forked `bgp-gr` do the same. The log line of the reactor on a cleared F skips a bit that the configured value already sets (phase 5b), so it names no such family |
| Refused | A family the session does not carry, as in the two lists. A family that neither capability lists, because the setting would then do nothing. Ze names the peer and the family at a commit, at the start and in `ze config validate`. Both stand in `refuseUncarriedGRSections`, which refuses a family of the two lists today at the same three places. At a start, `bgp-gr` then refuses its configuration: Ze prints the refusal and exits 1, as for the two lists |
| Group and peer | As the rest of `graceful-restart`: the block of a peer replaces the block of its group |

The RFCs allow it. RFC 4724 Section 4.1 opens its rule with "Unless allowed via
configuration". RFC 9494 Section 5: "for control-plane-only entities, such as dedicated
route reflectors that do not participate in the forwarding plane, it makes sense to always
set the F bit". The same section says that the bit of code 64 "should also be set" when
that of code 71 is, so one setting drives both. It also says that the bit "should be set
scrupulously" where lost state can cause a loop or lasting packet loss. On a router that
forwards, the setting breaks that advice, so the guide and `ze doctor` warn.

What the setting does not do by itself:

- The peers keep the routes until Ze's End-of-RIB. After a planned restart Ze waits for
  its own peers first (child D13). After a crash it waits too, because RFC 4724 binds every
  Restarting Speaker (child D15). `bgp update-delay max-delay 0` turns that wait off: Ze can then
  send its End-of-RIB too early, and the peers drop the routes. The guide says so.
- With `long-lived` alone, code 64 lists no family, whatever code 71 says. FRR then keeps no
  route from the loss of the session on. BIRD and Ze keep the routes while the session is
  down and drop them at the return. The guide shows `short-lived` beside it.

**The warning of `ze doctor`.** The check reads the configuration, as `bgp-gr`'s check of
the capabilities does. It warns when a family is under `forwarding-state-always` and a FIB
writer that will run for this configuration programs the forwarding table of that family.
The writer declares the families of its tables in its registration (point 3 of the rule).
Labeled unicast shares the table of unicast (`ribevents.LocRIBTarget`), so it counts.

The check asks which writer will run, not which `fib` block is written. With no `fib` block,
Ze itself loads the writer of the data plane for `static`, OSPF, IS-IS, LDP, RSVP-TE and
`bgp-epe`. One function answers for a configuration: the writers it chooses, or else the
one that `registry.JudgeDataPlaneWriter` adds, which is the judgement of the start. A reload
uses it too, but only when no writer that Ze loaded runs already. `kernelcap.kernelFIBLoads` holds this logic today. It moves to
`internal/component/config/`, and `kernelcap` then only asks whether the kernel's writer is
among the answers. "The rule for F" needs it first, so it moves in phase 5b, and the check
uses it in phase 5m. The registry says whether one of those writers declares the forwarding
table of the family. BGP names no plane and no writer. `ForwardingStatePreserved` cannot answer the question: it says
no for `flush-on-stop true`, where the claim does the most harm.

A router that runs BGP alone, with no `fib` block and none of those protocols, has no writer
and gets no warning. The check is also silent when `rib { fib-withhold [ bgp ] }` keeps the
routes of BGP out of every writer, because Ze then forwards none of them. It reads that
leaf-list from the same configuration and looks for the name `bgp`.

The warning has its own code, `doctor-bgp-gr-forwarding-state-always`, and names the peer and
the family. Its fix depends on the router, and the text gives the three forms:

| The router | Fix |
|------------|-----|
| Forwards traffic for the family | Remove the family from `forwarding-state-always` |
| Forwards nothing, and needs no route of Ze in its kernel or in VPP | Write `fib { dummy { } }` in place of every other `fib` block. Ze then loads no other writer. To remove the `fib kernel` or `fib vpp` block is not enough: Ze loads that writer again for the protocols above |
| Forwards nothing for BGP, and needs other routes in its kernel or in VPP, for example OSPF routes to reach its peers | Write `rib { fib-withhold [ bgp ] }` |

`fib-kernel` and `fib-vpp` declare IPv4 and IPv6 unicast, so the check sees a router that
forwards through VPP. No other writer declares a family, and R-51 lists the routers that
forward and get no warning.

**The retention window gets longer (D16).** The grant lasts for the longest
Restart Time today. A helper with long-lived graceful restart keeps Ze's routes
for longer: "The interval for which they are retained is limited by the sum of
the Restart Time [...] and the Long-Lived Stale Time" (RFC 9494 Section 4.2). A
Ze that comes back in that second period has lost its grant and sends F clear,
so the helper drops routes that the kernel still forwards. The window becomes
the largest sum of the Restart Time and the Long-Lived Stale Time that Ze
advertised to one peer for one family. A family that is only in code 71 counts
with a Restart Time of zero.

This changes nothing about R. It lands in the same phase as the rule for F, and
never before it: today's F reads the configuration alone, so a longer window by
itself would claim preserved forwarding for up to 194 days. With the rule, F
rests on evidence and ends with the route selection of the family, whatever the window is.

**A peer with `long-lived` alone keeps code 64 without families.** The three
known helpers do not agree on what they keep of Ze's long-lived routes then:

| Helper | While the session is down | When Ze is back |
|--------|---------------------------|-----------------|
| FRR 10.7.1 (interop.md Facts, 2026-12-30) | Keeps nothing from the loss on | Has nothing left to drop |
| BIRD 3.4.1 (the same row) | Keeps the routes, marked LLGR_STALE at once | Drops them |
| Ze, when it lists the family under `long-lived` too and the session ended without a NOTIFICATION | Keeps the routes for the received stale time, `max-stale-time` at most. `onSessionDownPlan` retains a family of `exchangedLLGRLocked` that code 64 does not list, and `enterLLGRLocked` starts its long-lived period at the loss | Drops them: `reconnectKeepsFamily` keeps no family that the new code 64 does not list |

RFC 4724 Section 4.2 requires the drop at the return. Ze does not list those
families in code 64 by itself. The decision of 2026-11-22 in
`docs/guide/graceful-restart.md` rests on "omitting `short-lived` already sends
`0000`", RFC 9494 Section 4.1 allows it, and the operator can already ask for the
other form:

| Written | Code 64 | While Ze is down | After Ze is back |
|---------|---------|------------------|------------------|
| `graceful-restart { long-lived { family ipv4/unicast { stale-time 3600; } } }` | Restart Time 0, no family | FRR keeps nothing. BIRD and Ze keep the routes | BIRD and Ze drop Ze's stale routes. Every helper relearns them |
| `graceful-restart { short-lived { restart-time 0; } long-lived { family ipv4/unicast { stale-time 3600; } } }` | Restart Time 0, every family of the session, with F as the rule says | The helper keeps the routes. FRR does so only when its own configuration has `bgp long-lived-graceful-restart stale-time`: the default of 0 removes them at once | With F set, a helper that kept them keeps them until Ze's End-of-RIB, or until its own limit for stale routes ends first |

Both skip the conventional period. The guide does not say what the first form
costs. This spec adds that, with the second form as the example to use.

**D17: a peer alone decides how long Ze keeps its long-lived stale routes.** RFC
9494 Section 4.2 (`RFC9494-4.2-11`, SHOULD): "The timers received in the
Long-Lived Graceful Restart Capability SHOULD be modifiable by local
configuration, which may impose an upper bound, a lower bound, or both on their
respective values." And (`RFC9494-4.2-12`, MAY): "The value of a Long-Lived
Stale Time in the capability received from a neighbor MAY be reduced by local
configuration." Ze has no such setting. `enterLLGRLocked`
(`internal/component/bgp/plugins/gr/gr_state.go`) arms the timer with the value
the peer sent, so a peer that sends 16777215 makes Ze keep its stale routes for
about 194 days after it is gone. The operator's `stale-time` is the value Ze
asks its peers for, not a limit on theirs.

What must change: the family entry under `graceful-restart long-lived` gains
`max-stale-time`, in seconds, `0..16777215`, beside `stale-time`. Ze keeps a
peer's stale routes of that family for the smaller of the two values, the one
the peer sent and this one. The limit is applied once, where the state machine
reads the peer's value at the moment the session goes down, and the capability
Ze reports as received stays as the peer sent it. `0` keeps no long-lived stale
routes of that family from that peer. Its default is 86400 seconds, one day (C-1
under `### Choices for Thomas`). Ze logs a value it lowered, with the peer, the family
and both numbers. A changed limit applies from the next time the session goes
down: Section 4.2 forbids changing a running timer "other than by manual
operator intervention". A lower bound is not offered: an upper bound alone
meets the RFC, which asks for "an upper bound, a lower bound, or both".

**D18: Ze drops a neighbor's old routes too early once that neighbor is back.**
Here Ze is the helper. RFC 4724 Section 4.2 sets one limit before the return:
"If the session does not get re-established within the "Restart Time" that the
peer advertised previously, the Receiving Speaker MUST delete all the stale
routes". After the return the stale routes stay until End-of-RIB, and a second
timer is optional: "To put an upper bound on the amount of time a router retains
the stale routes, an implementation MAY support a (configurable) timer".

Ze has that second timer by accident. `bgp-rib` arms a safety timer for the
Restart Time plus 5 seconds (`grTimerMargin`), counted from the loss, and a
return does not stop it. Example: the neighbor announces 120 seconds, restarts,
and is back after 20 seconds. It then waits up to 120 seconds for its other
peers before it advertises, as RFC 4724 Section 4.1 requires. Ze drops its
routes 125 seconds after the loss, 15 seconds before that wait can end. The
neighbor's kernel forwarded for them the whole time. The child makes that wait
the default for Ze itself, so two Ze routers would meet this at every restart in
which one peer stays down.

No RFC sentence is broken. It is a defect all the same: the timer defeats the
retention it belongs to.

What must change:

1. Before the return nothing changes: the Restart Time, then the long-lived
   period if both sides have it.
2. When the session is back in time, `bgp-gr` starts one timer for the peer. It
   covers the families kept in their Restart Time period, that is, those with no
   running long-lived timer. By default it runs 360 seconds from the return (C-3
   under `### Choices for Thomas`).
3. End-of-RIB for a family ends the wait for that family, as today. When the
   timer ends first, Ze treats each family still waiting as if its End-of-RIB
   had arrived: it removes the routes that are still stale and releases the
   state it held. It logs the peer and the families.
4. When the session is lost again first, the timer stops, and the rule for
   consecutive restarts applies as today.
5. A family in its long-lived period keeps its own deadline, which the return
   does not change (RFC 9494 Section 4.2).
6. `bgp-rib` keeps its safety timer for a `bgp-gr` that stopped working. At the
   return `bgp-gr` gives it the new deadline through the source `mark-stale`
   command it already uses, with the family named. The margin of 5 seconds
   stays, and the recorded time of the loss does not change.

The operator sets the length with a new leaf, `end-of-rib-wait`, in seconds,
`1..4095`, the range FRR has. It stands in `graceful-restart` beside the two
containers and not in `short-lived`. `short-lived` says what Ze asks of the
neighbor, and a peer that omits it is still helped by Ze. A changed value
applies from the next return.

RFC 8538 Section 4.1 makes this timer mandatory for a speaker that implements
it, and forbids turning it off by default. Ze does not implement RFC 8538. The
leaf has no value for "off", so nothing here has to change when it does.

`plan/post-release/features/spec-gr-advanced.md` holds the neighboring question
(its AC-7 and Q-1): when does a family count as synchronized without an
End-of-RIB? D18 answers it for a family in its Restart Time period. What stays
there is a family whose long-lived timer ran out after the return: Ze removed its
routes and still waits for its End-of-RIB. That spec was reduced to this case on
2026-12-22, and its recommended answer reuses the timer of D18.

### Scope added on 2026-12-22 (D19)

**D19: a purge by hand makes Ze report a failure that did not happen.** The
2026-12-19 row of `plan/journal/normal-state-logged-at-error.md` recorded it. It
was read in the code and not run.

An operator removes the stale routes of a peer that is down with
`request bgp rib purge-stale <peer>`. When no stale route is left,
`purgeStaleCommand` in `bgp-rib` also deletes the restart cycle of the peer
(`grState`), even when `bgp-gr` opened that cycle. Nobody tells `bgp-gr`, which
keeps its own state and its timers. Its next command for the lost connection can
then name a connection that `bgp-rib` no longer knows. `bgp-rib` refuses it, and
`bgp-gr` raises `doctor-bgp-gr-rib-command-failed`. The routes are gone, as the
operator asked, so the error names no fault. It appears in these cases:

- The peer comes back and sends its End-of-RIB. `bgp-gr` sends the source
  `purge-stale` and `release-routes`, and both are refused, because `bgp-rib`
  now knows the peer by its new connection.
- The peer has a long-lived period. At the end of the Restart Time `bgp-gr` sends
  the source `mark-stale`, which is refused because the cycle is gone.
- The purge removed routes of an earlier connection of a peer that restarted
  twice. Its release is refused even while the peer is down.

When the peer stays down with no long-lived period, the release at the end of the
Restart Time is answered: `bgp-rib` still knows the peer by its old connection.

What must change:

1. The operator's `purge-stale` removes the stale routes, as today. It deletes
   the cycle only when an operator opened it with `mark-stale`. A cycle that
   `bgp-gr` opened stays, empty, with its safety timer, until `bgp-gr` releases
   it. The source `purge-stale` already works this way. The later commands of
   `bgp-gr` then find the cycle and remove zero routes.
2. A purge of one family leaves the other families stale, as today.
3. The engine uses the same command to end a retention (`runRetainedPurge`), after
   it told `bgp-gr` to drop its cycle. Nobody would release a kept cycle then, and
   `show rib bgp | received | status` would list the peer under `gr-state` until
   the safety timer ends. So the engine gets a hidden command beside `query-retained`,
   `request bgp rib purge-retained <peer> [<family> [<level>]]`: the same removal, then the cycle
   is deleted. With a family, the cycle goes on while its Restart Time or another family needs it.
4. `bgp-gr` does not change. It still reports every command that `bgp-rib`
   refuses, so a real failure stays visible.

D19 lands before D18. D18 sends the source `mark-stale` at the return, and after
a purge by hand that command would be refused in the same way.

### Scope added on 2026-12-28 (V2, D22, D23)

The LLGR egress child handed these three items here. D22 and D23 are the two open
journal rows it found.

**V2: the two proofs that `RFC4724-4-2` lacked.** RFC 4724 Section 4: "It is noted
that the normal BGP procedures MUST be followed when the TCP session terminates due
to the sending or receiving of a BGP NOTIFICATION message." The audit file is
`standards/rfc/audit/rfc4724/RFC4724-4-2.json`. V2 adds tests and records, and is
expected to change no code. This was missing when V2 was written:

- **A NOTIFICATION that Ze sends.** The tagged tests covered a received NOTIFICATION
  only. `TestCloseCauseReachesTheStateEvent` already ended a session with a
  NOTIFICATION that Ze sends, and read `rpc.ReasonNotification` in the `down`
  event. That is the reason that makes `bgp-gr` retain nothing. The test had no
  `RFC4724-4-2` tag and no discrimination record.
- **Routes of an earlier restart.** No test ended a reconnected session with a
  NOTIFICATION while Ze still retained routes from the restart before it. Every
  tagged test stayed green when `purgeAllPrevious` was dropped from the NOTIFICATION
  branch of `onSessionDownPlan`.

Since later on 2026-12-28 both proofs exist and are recorded, and a second
independent audit gave `enforced`. All of it landed in `d8c8a93e4c`.
`TestCloseCauseReachesTheStateEvent` carries a positive and a negative tag, each
with a record. `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart` is the
new test for the routes of an earlier restart, and its record drops
`purgeAllPrevious`. The audit names a limit: no single test goes from a NOTIFICATION
that Ze sends to deleted routes. The two tests meet at `rpc.ReasonNotification`: the
first reads it in the `down` event, and the second hands it to `bgp-gr`.

**D22: an election does not count a retained route.** RFC 4724 Section 4.2 tells a
helper to keep the routes of a restarting neighbor. Two neighbors offer one prefix
to a client of `bgp-rr` or `bgp-rs`. One of them is restarting and Ze retains its
route. The other one withdraws the prefix. The client then gets a withdrawal,
although Ze still holds a usable route. The election refuses a route whose source
is down (`recoveryEligibleLocked` in `internal/component/bgp/plugins/rib`,
`queueRecovery` in `internal/component/bgp/reactor`), while a replay and a reload
accept it under its retained lease. This was read in the code first. Draft tests
reproduced it on 2026-12-28, as the list below says. The direction is to rank retained routes too, and to send the winner under its lease.
The design is under "D22: the design" below. No code is written before an
independent judge has judged it.

Two facts behind that design, both of 2026-12-28:

- **What others do.** A separate clean-room research agent read the source of FRR
  10.7.1 and BIRD 3.4.1. In this case both send the client the retained route of the
  restarting source. Both also elect again when the routes of a source become
  long-lived stale.
- **Draft tests.** The eleven `gr-election-*` tests of the Functional Tests table
  exist in `test/draft/plugin/`. All eleven ran on 2026-12-28 on the code of that day,
  and each was red at the line it predicts. So the fault is reproduced. Three of them
  (`gr-election-held-route`, `gr-election-long-lived` and
  `gr-election-moves-off-long-lived`) needed `option=repeats` on source B, because Ze
  sends B a route again (D23).

**D23: the start of the long-lived period sends routes twice.** RFC 4271 Section
9.2 says that a speaker should not advertise a route again when nothing in it
changed. The stale mark sends the changed routes. Then `readvertiseLLGR`
(`internal/component/bgp/plugins/gr/gr_consecutive.go`) asks `bgp-rib` for the whole
family again. Every neighbor gets every route of the other sources once more. A
neighbor for which `bgp-rib` itself chooses the routes (an *ordinary* one) also gets
each stale route twice. The mark does not reach a client of `bgp-rr` or `bgp-rs`, so
such a client gets each stale route once. The functional test
`llgr-stale-withheld-from-internal-peer` showed the fault on the wire.

**A worse fault of the same command is repaired already, outside the phases of this spec
(2026-12-29).** `clear bgp rib out-excluding-owner` and `clear bgp rib out` asked for a
family that an ordinary neighbor had not negotiated. The engine refused that in the same
form as a refusal that can pass, so `bgp-rib` tried again each second, ahead of that
neighbor's routes. The neighbor got no more routes until its session ended, and the
command waited 30 seconds. The engine now answers `rpc.SelectedRefreshFamilyNotNegotiated`
(`pkg/plugin/rpc/selected_refresh.go`), and `bgp-rib` drops the refresh and leaves that
neighbor out of the result. So the start of a long-lived period no longer stops a
neighbor. The design of D23 does not change. It still ends two things: the unchanged
routes that every neighbor gets once more, and the second copy of each stale route at an
ordinary neighbor.

An example: a transit neighbor with 100 routes stays down past its Restart Time.
Another transit neighbor has 900,000 routes in the same family. When the long-lived
period of the first one starts, every remaining neighbor gets up to 900,000 routes that
did not change. An ordinary one also gets the 100 stale ones twice. The design is
under "D23: the design" below.

### Scope added on 2026-12-28 (D24)

**D24: the cleanup after an End-of-RIB and an election can wait for each other.**
This was found while D22 was designed. The child did not hand it over. It was found
by reading the code and was not reproduced. RFC 4724 Section 4.2 asks a helper to
remove the routes that are still stale as soon as the End-of-RIB arrives. Four waits
can form a circle:

1. A is back and sends its End-of-RIB for a family that Ze retained. The worker that
   delivers A's events waits until every plugin has handled that event
   (`onEORReceived` in `internal/component/bgp/server/events.go`).
2. `bgp-gr` handles it (`handleEOREvent`). Its cleanup waits for `bgp-rs` to settle
   the departures of all sources, before it sends `purge-stale`.
3. The departure of another source is settled only when an election has decided each
   of its prefixes at each client.
4. Each round of an election waits until everything that Ze received from every
   source, A included, has been delivered. A's worker is still in step 1.

Four facts make the circle wide:

- **One undecided prefix is enough.** A round takes at most 500 prefixes, and each
  round waits again. The End-of-RIB only has to arrive before a round starts, and
  `bgp-gr` must still be at work on it then. More prefixes or more clients widen the
  window.
- **The End-of-RIB of any neighbor can close it.** `bgp-gr` handles its events one
  after another. While it cleans up for one neighbor, the End-of-RIB of any other
  neighbor waits behind it, and that neighbor's worker waits too.
- **It crosses network instances.** A round waits for the sources of all instances.
- **Everything behind the marker is held.** The worker reports a whole batch at once,
  while Ze goes on reading from the neighbor.

`bgp-rs` can meet this with any source, and `bgp-rr` rarely. An UPDATE does not cause
it: Ze queues an UPDATE to each plugin and does not wait for the answer.

A time limit ends the circle. The cleanup gives up after 30 seconds, and
`purge-stale` is then never sent. `release-routes` can add another 30 seconds. With
a forked `bgp-gr` the delivery times out after 5 seconds. A client keeps the routes
of the departed source for 30 to 60 seconds, or longer with several families. The
routes that A did not send again stay until `bgp-rib`'s safety timer ends. A's session
usually stays up. It can reset: when 256 messages wait for the stuck worker, Ze stops
reading from A, and A's hold timer can end. The circle is likely when several members
with large tables go down and return together, and rare otherwise. That is a judgment,
not a measurement.

This describes the code before D24 and before commit `fcc2f80911` (2026-12-30). Since that
commit, step 3 no longer holds: the engine ends the wait of a departure after 5 seconds at
most for each client, and a client still owes its prefixes then ("What stays" in "D24: the
design"). `bgp-gr` also asks again now for a purge that was not done.

D22 adds no wait to this circle. Until D24 lands, its additional elections make the
circle somewhat more likely (R-41). The design is under "D24: the design" below.

### Scope added on 2026-12-28 (D25)

**D25: a command of `bgp-gr` overtakes the UPDATEs that wait for `bgp-rib`.** Ze gives
each plugin a queue of events. The commands of `bgp-gr` do not go through that queue.
So `bgp-rib` can run a command before it applied UPDATEs that arrived earlier. Two
cases harm a neighbor:

- **At End-of-RIB.** A is back and sends 203.0.113.0/24 again, then its End-of-RIB. The
  UPDATE still waits in the queue when `purge-stale` runs. `bgp-rib` sees only the old,
  stale route and removes it. The client gets a withdrawal, and then the route again.
- **When the session of A ends.** A announces 203.0.113.0/24, and its TCP session is
  lost at once. `retain-routes` and `mark-stale` run before the UPDATE is applied. The
  route is stored fresh. When `bgp-rib` then handles the end of the session, it removes
  every route that is still fresh. The client gets a withdrawal. RFC 4724 Section 4.2
  requires the route to be retained. When the UPDATE changed a route that Ze already
  held, the client loses that prefix too.

Both cases were reproduced on 2026-12-28, in `internal/component/bgp/reactor`:

| Case | Test, red on the code of that day | What it saw |
|------|-----------------------------------|-------------|
| End-of-RIB, ordinary client | `TestEndOfRIBPurgeKeepsAQueuedResentRoute` | "the client received a withdrawal of a route its neighbor re-sent before End-of-RIB" |
| End of the session, ordinary client | `TestDownRetainsAQueuedRouteForAnOrdinaryClient` | "the client received a withdrawal of a route Graceful Restart must retain" |
| End of the session, client of `bgp-rs` | `TestDownRetainsAQueuedRouteForARouteServerClient` | The same |
| End of the session, client of `bgp-rr` | `TestDownRetainsAQueuedRouteForAReflectorClient` | The same |

An *ordinary* client is a neighbor for which `bgp-rib` itself chooses the routes. The
tests hold the queue of `bgp-rib` on purpose. They prove that the order is not kept.
They do not say how often it happens under load. At End-of-RIB the clients of `bgp-rs`
and `bgp-rr` are protected, by reading: these two finish forwarding the new route
before `bgp-gr` purges, and the final writer refuses a withdrawal of an older copy.

The design is under "D25: the design" below.

### Scope added on 2026-12-28 (D26)

**D26: a plugin in its own process cannot answer a filter question while it handles an
event.** The independent judge of D22 to D25 found this on 2026-12-28 by reading. It was
reproduced on 2026-12-29 by the draft `gr-election-during-cleanup-forked`, with
`long-lived` configured. The part of the Go SDK that serves such a plugin reads one
request at a time and runs its handler to the end (`eventLoop` in
`pkg/plugin/sdk/sdk_dispatch.go`). A filter question (`filter-update`) waits there
behind an event.

`bgp-gr` has a filter, `llgr-egress`. When any peer configures `long-lived`, that filter
stands in the export list of every peer (`grInsertions`), and it refuses a route when it
gives no answer. So Ze asks `bgp-gr` about every route it sends, an election's routes
included. With `bgp-gr` in its own process this closes a circle:

1. `bgp-gr` handles an End-of-RIB or the end of a session. Its handler waits for a
   departure, for a command of `bgp-rib`, or for a resend.
2. That work sends routes, or waits for an election that sends routes.
3. Each route waits for the answer of `llgr-egress`.
4. The answer waits for the handler of step 1.

After 5 seconds (`FilterUpdateTimeout`) the question fails, and Ze refuses the route. An
election does not go on to the next route then. It takes a filter that gave no answer as
a failure and not as a refusal (`failed` in `egressStepResult`,
`internal/component/bgp/reactor/filter_ordered.go`). It ends, and Ze resets the client's
session (`recoveryWorker.run`). Phase 5h ends that reset: the election goes on to the next
route ("After such a `bgp-gr` was stopped" in "D26: the design"). The delivery of the event
can pass its own 5 seconds, and at the end of a session Ze then stops `bgp-gr`.

The run of 2026-12-29 went red where the draft predicts it, and showed each step:

- `bgp-gr` passed its 5 seconds in the handler of the end of A's session, and Ze stopped
  it (`doctor-bgp-plugin-events-undelivered`).
- `llgr-egress` failed for two neighbors at that moment. For B the question reached its 5
  seconds. For the client of `bgp-rs` it failed when Ze stopped `bgp-gr`, 5 milliseconds
  later. Both routes were dropped.
- Every later question failed too. Ze reset the sessions of both clients
  (`doctor-bgp-recovery-reset`, Cease with "Out of Resources").
- The client of `bgp-rs` never got the route of the third source C, which was up and
  offered the prefix.

Four waits of this spec go through this circle:

| Wait inside a handler of `bgp-gr` | Decision | How sure |
|-----------------------------------|----------|----------|
| The cleanup at an End-of-RIB, for a departure that waits for its election | D24 | Certain when an election decides at that moment |
| The cleanup at a second loss, for the same | D22, part 4 | The same |
| The resend at the start of the long-lived period, when the loss itself starts it | D23, and `clear bgp rib out-excluding-owner` today | Reproduced on 2026-12-29: the draft starts the long-lived period of one family at the loss itself. Certain for every loss that marks a route sent to another neighbor. The resend waits until each route passed the export list. The repair for a family that was not negotiated does not change this wait |
| A command that waits for the queued events of `bgp-rib` | D25 | Possible, when `bgp-rib` is sending routes to a neighbor inside one of its handlers |

A resend that starts from a timer of `bgp-gr` is not in the circle, because the loop is
then free. An internal `bgp-gr` is not in it either: Ze calls its filter directly, beside
its handlers. The design is under "D26: the design" below.

### D22: the design

This design rests on reading the code on 2026-12-28. The eleven drafts ran red that
day and reproduce the fault. Nothing of the design has been built or run. In this
section A is the neighbor that restarts, B is another source of the same prefix,
and the client is a neighbor that `bgp-rr` or `bgp-rs` serves.

**In one paragraph.** An election ranks every route Ze still holds, the retained
ones included, in the order Ze already uses to choose a best route. A retained
winner leaves under the lease that `bgp-rib` already holds for it. The export chain
judges it as it judges any other route. When the retention ends, the purge that
exists today takes the route back and starts the next election. An election never
waits to learn whether a source is retained. No setting and no command is added. The
resend at the start of the long-lived period (D23) gains one named outcome in its answer
(part 2).

**1. Which routes take part, and in what order**

What FRR and BIRD do is in the Facts of `docs/architecture/testing/interop.md`, the
five rows of 2026-12-28 on retained routes.

| Route | Takes part | Rank |
|-------|------------|------|
| From a source whose session is up | Yes, as today | Best-path order |
| Retained in the Restart Time (stale level 1) | Yes, new | Best-path order, as an equal of a fresh route. BIRD does not test staleness here. FRR tests it only at its last tie-break, where the stale route loses. Ze follows `RFC4724-4.2-5`, which forbids telling them apart, and does not test it |
| Retained in the long-lived period, or carrying LLGR_STALE (stale level 2 and above) | Yes, new when its source is down | After every route below level 2 (`RFC9494-4.3-1`, `RFC9494-4.4-1`) |
| Source down, nothing retained | No, as today | - |
| The client's own route, or a source the request excludes | No, as today | - |

`compareBeforeMED` in `bgp-rib` already gives this order: it compares the stale
level only from `storage.DepreferenceThreshold` (2) up. The one change in `bgp-rib`'s
choice of candidates is that a source that is down stays eligible while
`retainedPeers` names it.

**2. When an election runs**

| Event | Today | With this design |
|-------|-------|------------------|
| B withdraws, or B's session ends, and the client holds B's route | An election runs and skips A: withdrawal | The same election can choose A |
| B announces a worse route, and the client holds A's retained route | An election runs and moves the client to B | The better route stays or wins, whichever it is |
| A is back and has not sent the prefix again, then B withdraws | An election runs. A counts as up, but its old route belongs to the ended session and cannot be sent: withdrawal | A's old route is sent under its lease until A's End-of-RIB, or until the retention ends in another way |
| The retention of the route the client holds ends | The purge removes the client's copy. That removal starts an election | The same |
| The long-lived period starts for the route the client holds, and the client has no LLGR | **No election.** The withdrawal is written at once, and the client stays without the prefix although B offers it, until B sends the prefix again | An election runs. The client gets B's route, or the withdrawal when no route is left |
| The same, and the client has LLGR | **No election.** The client gets A's route again with LLGR_STALE and stays on it, although B is fresh | An election runs, and the client moves to B. Without another route it keeps A's, marked |

The last two rows are the new triggers. The last one breaks `RFC9494-4.4-1` today. In
the row before it, the final writer treats the refusal by the export chain as a
decision of policy (`owesWithdrawal` answers no for it). It then writes the withdrawal
and starts no election.

One resend reaches these clients at that moment: the command `readvertise` of D23. It is
no refresh and has no markers. Its offer carries the stale level and one named value,
which says that the final writer may leave the route to an election. No other resend
carries that value. The final writer can meet such a resend at level 2 or above,
without ADD-PATH, for a key that an election can decide: Ze relayed the route from a
source that an electing process receives. It then leaves the key to an election and
writes nothing. In this part, "the resend" is this one. The writer decides at the offer,
under the lock that orders the writes of the client's session, and not at the commit. No
export filter is asked about a route that is left there, so the rule holds whether the
export chain would announce the route or withdraw it. In two cases the export chain
judges the offer, the commit writes the resend, and the same commit then owes the
prefix:

- **A client with a PATHS-LIMIT.** The client may keep that path, and the limited
  election can still give the slot to a fresh route.
- **A source whose ended session still has an open receipt (part 4).** `bgp-gr` sends
  this resend from inside its handler at a first loss of a family that has only a
  long-lived period, and at a second loss during that period. An election at that
  moment passes over A, so a resend left to it would be lost with its mark. Today's
  resend is kept because the client then holds the mark whatever happens next. The
  cost is at most one more UPDATE, for a client that then moves to B.

"Writes the resend" means the announcement. For a client that may not hold a
long-lived stale route, the export chain makes a withdrawal in its place. Without
ADD-PATH that withdrawal is left to the election at the offer, also while the receipt is
open, and there is no commit. This changes the code before phase 5i, which wrote it at once. The client then keeps A's route until
the receipt closes, and the election after the close gives it the next route or the
withdrawal. With ADD-PATH the withdrawal is written at once, as today, and at a client
with a PATHS-LIMIT the prefix is also owed.

**Why the withdrawal is left to the election.** The invariant has two halves. A client
never ends without a route while another source or a retained route could serve it. And
a client without LLGR loses a long-lived stale route that it may not hold.

| Choice | First half | Second half | Cost |
|--------|------------|-------------|------|
| Write the withdrawal at once (today) | Broken: the client stays without the prefix although B offers it | Kept, at once | One UPDATE |
| **Leave it to the election** | Kept: the client gets B's route | Kept: the export chain refuses A's route again, and the election gives the next route or the withdrawal | One UPDATE, no gap. The stale route stays, unmarked, until the election has run. No single limit bounds that time |
| Write it at once and owe the prefix | Kept, after a gap | Kept, at once | Two UPDATEs whenever B offers the prefix. The writer must owe a key whose record is already gone |

**How long the client keeps the stale route.** Until the election has run, a client
without LLGR keeps A's route, and it keeps it without LLGR_STALE. RFC 9494 Section 4.3
says that such a route SHOULD NOT be advertised to this client, and that it should be
withdrawn. The delay is normally short, but no single limit bounds it. Two waits add
up:

| Wait | When | What limits it |
|------|------|----------------|
| Until the receipt of A's session closes | Only when `bgp-gr` sends the resend while it handles the end of A's session | Each cleanup and each command of `bgp-gr` gives up after 30 seconds, and one delivery to a forked `bgp-gr` after 5 seconds. The number of steps has no limit: `bgp-gr` handles the ends of sessions one after another. Nothing limits an internal plugin whose handler never returns |
| The election round | Always | No time limit of its own. The round waits until the UPDATEs received from every source are handed over, and until `bgp-rib` has applied the events in its queue. One handler of `bgp-rib` can wait up to 30 seconds for a slow client. Until D24 lands, an End-of-RIB can hold the round for 30 to 60 seconds. A forked `bgp-gr` that does not answer costs 5 seconds: today at the first route, which ends in the reset, and after phase 5h once for each round. After D26 a `bgp-gr` that is busy with an event answers |

The wait ends in one of three ways, and the client loses A's route in each:

- The round decides, and the client gets the next route or the withdrawal.
- The round fails, and Ze resets the client's session.
- The client's session ends for another reason.

The end of the long-lived period does not shorten the wait, because the withdrawal
after its purge needs the same election.

**A cost of this choice.** `bgp-rib`'s queue remembers its first failed event for the
life of the plugin, and every later election round is then refused. Ze resets the
session of a client whose round is refused. Today this happens at every withdrawal that
needs an election. The start of the long-lived period needs none today and needs one
with D22. After such a failure it therefore resets the session of each client that
holds a route of A and whose resend is left to an election (R-48).

**Why the delay is accepted.** The RFC says SHOULD NOT and gives no time for the
withdrawal. Writing the withdrawal at once leaves the client without a route that
another source offers. This is a choice of the agent that wrote the design. Thomas has
not ruled on it.

When no process answers elections, the withdrawal is written at once, as today, because
nothing else would remove the route. When `bgp-rib` ends, its cleanup withdraws the
route (part 4).

Two things follow:

- Below stale level 2 a refusal by the export chain is written at once, as today. It
  is then a decision of policy about a route that is not long-lived stale.
- A route that is left to the election makes no receipt of a denial. `bgp-rib`
  therefore keeps no pending row for it, and a later reload cannot offer the route
  from such a row. `bgp-rr` and `bgp-rs` offer it at a reload instead (A-19).

**The resend gets a definite answer.** Today a resend that writes nothing counts as
not done. `bgp-rib` tries it again up to eight times and then reports a failure, and
the first failure stops the resend of every later route. The writer therefore answers
`readvertise` with a named outcome: *left to an election*. On the wire it is
`left-to-election` in the `replay-result` of an offer that ends in the phase
`cancelled`. It is no `failure-cause`, so nothing reads it as a refusal. `bgp-rib` reads
it as done and goes on with the next route. It does not wait for the election: such a
wait would join the circle of D24. The writer gives the same answer when an election
already owes the key of a client without ADD-PATH at that moment, at any stale level and
also while the receipt is open. A resend that is written and also owed gets the answer of
an ordinary write.

**How the writer knows this resend.** It sees the offer of one route and never the
command behind it. The offer therefore carries the permission as a named value,
`replay-leave-to-election`, beside the stale level that it carries today. `bgp-rib` sets
it for `readvertise` alone. The engine uses it at the offer and does not keep it. Beside
the level, the transaction keeps only whether its commit also owes the prefix. Both the
value and the outcome cross the plugin RPC by name, so an internal and a forked
`bgp-rib` behave the same. An offer without the value gets today's rule. The missing
markers cannot serve as the sign: a refresh on a session without enhanced route refresh
has none either.

**A refresh is never left to an election.** This covers a ROUTE-REFRESH from a
neighbor, `clear bgp rib out`, `clear bgp rib out-excluding-owner`,
`request bgp reset peer-group soft out` and the Configured phase. A route that the
export policy permits is announced between the markers, and a denied one is withdrawn.
The neighbor removes at the EoRR each route it did not receive again (RFC 7313 Section
4). An election whose answer equals what Ze recorded for the client writes nothing. So
a route left to an election inside the markers would be lost at the client.

**A refresh while an election owes the prefix.** The final writer refuses to announce an
owed prefix, today and after this change, and leaves its record as it is. Read in the
code on 2026-12-29, and not run, that goes wrong at a client of `bgp-rr` or `bgp-rs`:

| Who asks | Today | What the client is left with |
|----------|-------|------------------------------|
| The client, with a ROUTE-REFRESH | `bgp-rib` stops after eight tries. It sends neither the other routes nor the EoRR, and nothing asks again | Its old copies, until its own limit for stale routes removes them |
| `clear bgp rib out`, or the peer-group soft reset | The route is skipped with a warning that nobody reads. The EoRR follows | It removes the route. The route comes back only if the election writes something |

So the EoRR waits for the election:

- A route is not settled while an election owes it, when a newer write overtook it, or
  when its source can no longer send it. The answer goes on with the other routes.
- `bgp-rib` keeps the prefixes that are not settled with the family entry of D12, for
  that session. It offers them again once a second between the same markers, each with the
  row that it holds then. A prefix without a row is settled: the client was sent its
  withdrawal.
- The EoRR leaves when none is left. The client ends with the election's answer, or with
  the same route sent again.
- No event handler of `bgp-rib` waits for this, and neither do `clear bgp rib out` and
  the peer-group soft reset, because an election round waits until `bgp-rib` applied its
  queued events. The two commands answer *postponed* for the family and say why, as in
  D12.
- A new request for the family starts the answer again with a new BoRR. The end of the
  session drops what was kept. An election that fails resets the session (R-48), so it
  leaves no refresh open.

*How `bgp-rib` knows that a route is not settled.* The answer to an offer that is bound to one
session gets a named cause in `UpdateRouteFailureCause` (`pkg/plugin/rpc`). D12 gave it 2,
*End-of-RIB not sent yet*, beside 1 for an ended session. D22 adds three:

| Cause | Meaning | What a refresh does |
|-------|---------|---------------------|
| 3, `UpdateRouteFailureFilterUnanswered` | An export filter with `on-error reject` gave no answer | The family fails ("A refresh and a filter that gives no answer" below) |
| 4, `UpdateRouteFailureUnsettled` | An election owes the route, or a newer write overtook it | The route is not settled. `bgp-rib` offers it again each second |
| 5, `UpdateRouteFailureSourceEnded` | The source can no longer send the route: its session ended and nobody retains it, or its import policy changed. For a route that Ze originates: the version offered was withdrawn or replaced | The same as 4. The row is then replaced or removed |

- For an offer in a replay transaction, the reactor answers 4 before it asks any export filter
  (`handleReplayOffer`, `errReplayKeyOwed`). So the offer of each second costs no filter
  question. Without a transaction, and at a commit, the answer follows the final writer.
- One cause answers for the whole request. When a request named several routes, `bgp-rib`
  offers each of them again. When several causes apply, the lowest number wins
  (`classifyBoundUpdateRouteFailure`).
- `bgp-rib` reads 4 and 5 in one place (`isRouteHeldBack`), for every offer of a held route.

**`clear bgp rib out-excluding-owner` does not postpone.** The main session decided this
on 2026-12-29. The command keeps the rule that its pages give for an overtaken route: it
offers the route again each second, for at most 30 seconds, inside its own open markers.
Then the family fails, the command names the destination, and no EoRR leaves. From phase
5i it counts an owed prefix as an overtaken one. A prefix that the election decides within
that time is announced, or is settled when it has no row, and the EoRR follows.

- *Until phase 5i* an owed prefix fails the family at once, as today: the offer ends after
  eight tries, which is not the answer that the command tries again. `bgp-gr` still sends
  this command from its handler until 5i, and a wait of 30 seconds there could join the
  circle of D24. `bgp-gr` raises `doctor-bgp-gr-rib-command-failed`, as today.
- *After a failure* no EoRR leaves, so the neighbor removes nothing at that moment. Its
  routes stay marked stale until its own limit, the end of the session, or a later answer
  with its own BoRR and EoRR. The error names that repair, `clear bgp rib out` for the
  peer and the family, or this command again when several destinations failed.
- *One pair of markers at a time.* A BoRR of this command marks again what a kept answer
  already sent. So once the command has sent its BoRR for a family, a kept answer for that
  family starts again as a whole, with its own BoRR, after the command ends, whatever its
  result. A refresh that arrives meanwhile is kept and starts then too (phase 5h).
- *A forked `bgp-rib`* applies no event while it runs a command, and an election round
  waits for those events. A round that still waits for one cannot decide before the
  command ends. The command then fails at its limit, and the election decides afterwards.
  The cost to other events is the one of R-43. The internal `bgp-rib` runs its commands
  beside its events, so the election decides while the command waits.

**A refresh and a filter that gives no answer.** This is a route that no election owes.
The filter's `on-error` decides, as for every route:

| `on-error` | What a refresh does |
|------------|---------------------|
| `accept` | The route is announced, without that filter's changes |
| `reject` | The route is not announced and not withdrawn. The neighbor keeps the copy it holds, and Ze keeps its record of it. A filter that did not answer has not denied the route. The refresh of that family fails |

Today, read in the code on 2026-12-29 and not run, the end depends on who asked:

| Who asks | Today, with `reject` |
|----------|----------------------|
| The client, with a ROUTE-REFRESH | `bgp-rib` stops at that route. The later routes and the EoRR do not leave |
| `clear bgp rib out`, or the peer-group soft reset | The route is counted as refused, and the EoRR follows. A neighbor with enhanced route refresh then removes a route that Ze records as sent |
| `clear bgp rib out-excluding-owner` | The family fails at that route, with no EoRR |

The main session decided the rule on 2026-12-29: **the refresh of that family fails**.

- Ze sends the other routes and no EoRR.
- The error names the destination, the family and the filter. `clear bgp rib out` answers
  with it after it served every destination. The peer-group soft reset gives that peer the
  result `failed` with that reason. A ROUTE-REFRESH has nobody to tell, so Ze logs it under
  `doctor-bgp-selected-output`.
- Ze does not offer the route again by itself. The engine holds a reactor-wide lock while
  export filters run, so a filter that hangs would block it again and again.
- The neighbor keeps the route until its own limit for stale routes, the end of the session
  or the next refresh. The operator repairs the filter, then runs `clear bgp rib out` for
  that peer and family.

`clear bgp rib out-excluding-owner` keeps its failure, and from phase 5i it goes on past the
route, as D23 says. From then on it too waits once for a filter that hangs, as below. A peer
with `rib from disable` has the rule of the failed family already (`errRefreshUnanswered`).
That rule follows "Withheld routes are withdrawn" in
`docs/architecture/bgp/structural-forwarding.md`: a filter that could not run is a drop, not
a reject. A filter that answers with a rejection is different: the route is withdrawn, and
the EoRR follows. Only an election turns a missing answer into a refusal ("Why an election
differs from the other senders" in "D26: the design").

*When the EoRR leaves.* Only when each route of the family was sent, withdrawn or settled.
So no EoRR leaves while the neighbor may hold a route that Ze did not send again.

| What happened to a route | The other routes | The family |
|--------------------------|------------------|------------|
| Its filter gave no answer | Sent, but for a route whose filter is no longer asked ("A filter that hangs" below) and has `reject` | Failed |
| An election owes it, or a newer write overtook it | Sent | Kept, as above |
| Both, for two routes of one family | Sent | Failed. Nothing is kept. The election still sends its answer when that differs from what the client holds |
| Any other refusal of the engine | As today: a ROUTE-REFRESH stops, the two commands go on | Failed, with the engine's reason in the error |
| The session ended | Not sent | Ended, as today |

When the filter fails while a kept family is offered again, the command has already
answered *postponed*. Ze then logs the failure and drops the kept family.

*How `bgp-rib` knows it.* Today the answer to an offer tells a rejection (`denied`) from a
failure. It does not tell this failure from another one, and it names no filter. So the
failure gets a name of its own in `UpdateRouteFailureCause`, *export filter did not answer*,
beside the one for an ended session. The export chain knows the filter that failed
(`Outcome.Member`), and the engine puts its name in the text of the failure. When the chain
failed with no filter to name, the text says so. The cause crosses the plugin RPC, so an
internal and a forked `bgp-rib` behave the same. `clear bgp rib out` puts prefixes with the
same attributes in one command, and one question then covers them all. They share its
outcome.

*A filter that hangs.* Each route would cost its own 5 seconds under the lock. The main
session therefore decided on 2026-12-29 that Ze waits once for a filter that does not answer
in time, 5 seconds (`FilterUpdateTimeout`), in one refresh of one family:

- The first question that reaches its time limit ends the waiting, whichever filter or route
  it was for, and also with `on-error accept`. A question that fails at once (a stopped
  plugin) does not end it. A filter that is slow but answers does not end it either.
- After that Ze asks no plugin's filter again for that family. Each further question fails at
  once, and the filter's own `on-error` applies. With `accept` the route is sent without that
  filter's changes. With `reject` it is neither sent nor withdrawn.
- `bgp-rib` still offers every route. One that needs no plugin's filter is judged and sent
  as before.
- The family fails, with no EoRR, when any route stayed neither sent nor withdrawn. When all
  the filters without an answer have `accept`, every route was sent and the EoRR follows.
- The error of a route whose filter was not asked says so: an earlier filter did not answer
  in time. `doctor-bgp-filter-failing` names the filters that failed.
- A question normally ends within 5 seconds. When other senders filled the queue of the same
  plugin, it also waits for the batches before it, as in an election.
- The neighbor keeps the routes that were not sent. They stay marked stale, and a neighbor
  with a limit of its own removes them at that limit. FRR does so after 360 seconds by
  default, on a session with graceful restart.

*Where this is kept.* A refresh is a series of offers from `bgp-rib`. So `bgp-rib` keeps one
yes or no for each family of one refresh, and a kept family takes it along. Two optional
values carry it:

- The answer to an offer says *a filter did not answer in time*, also when the route was sent.
- Each later offer of that family says *do not wait for filter plugins*. The check is in
  `libraryCaller.CallFilter`, as for an election.

One offer can ask several questions, so inside an offer the engine also stops asking after the
first one that reaches its limit. An offer without the value asks the filters as today. Both
values travel the same way for the offers with a replay transaction and for those of
`resendRoutesWithCursor` and `sendRoutes`, and for an internal and a forked `bgp-rib`. When the
answer itself is lost, after the 10 seconds of the request, `bgp-rib` takes it as a filter that
did not answer in time. It may offer the route again, and none of those tries asks a filter.
With a replay transaction there are at most eight tries in all, as today. Without one, there is
one more try (`offerReplay`).

*The same rule as in an election.* There too, one question that reaches its limit uses the
whole 5 seconds ("A filter that hangs" in "D26: the design"). An election round lives in the
engine, so it can also add up questions that fail sooner. A refresh does not need that.

*The open markers.* They do not harm the next refresh. The engine records the open BoRR of a
family for the `bgp-rib` process that sent it (`recordSelectedRefresh`). It accepts another
BoRR from that same process, and the next EoRR removes the record. That refresh sends each
route again. Until then the open BoRR has two costs, both in the code today:

- When that `bgp-rib` process ends, the engine closes the session of the neighbor
  (`Session.retireSelectedOwnerKind`). Today only a refresh that was cut short leaves such a
  record. With this rule it stays until a refresh succeeds or the session ends.
- The engine refuses a BoRR of any other sender for that family on that session
  (`selectedRefreshHolderAllowed`).

FRR runs one timer for each peer and
ignores a second BoRR while it runs, for another family too ("Facts" in
`docs/architecture/bgp/interface-event-reactions.md`). That is harmless: a route that is
sent again loses its mark, and an ignored BoRR marks nothing.

*Ordinary neighbors are not covered.* `selectedDispatch` answers their refresh, and D22 does
not change it. It offers a failed route again each second until the session ends, and sends
no EoRR before. So the neighbor loses nothing at an EoRR, but a filter that hangs is asked
again and again. This is so today for every route that `selectedDispatch` sends (Known
Limitations).

**What ends the wait.** The election decides, a failed election resets the session, or
the session ends. Ze sets no time limit of its own. RFC 7313 Section 4 asks for the EoRR
"After the speaker completes the re-advertisement of the entire Adj-RIB-Out", and gives
no time for that. It gives the limit to the receiver: "An implementation MAY impose a
locally configurable upper bound on how long it would retain any stale routes."

An election can also never answer, for example when a plugin inside the daemon never
returns from a handler. Its requests have no deadline today, and this change adds none.
The neighbor then has every other route again and gets no EoRR. At its own limit it can
remove only what it did not receive again, which is the owed prefix. The offer of each
second brings that prefix back once the election has decided. A neighbor without a limit
keeps its old copy. An EoRR without the prefix would be worse: the neighbor would remove
at once a route that Ze records as sent. The Info line and the answer *postponed* name
the family and the election.

What the final writer lets through does not change for this. It now also counts the routes it
left alone, so that the answer can name cause 4 or 5 (`keysLeftAlone`). The ordinary refresh
keeps a refused refresh and tries again already (`selectedDispatch.refreshStep`).

**The start of the long-lived period before D23 lands.** `bgp-gr` sends
`clear bgp rib out-excluding-owner` at that moment today, which is a refresh with markers.
The permission, the outcome and the election at that moment therefore come with
`readvertise` in phase 5i. Until then phase 5h leaves the moment as it is today: the
marked route is announced or withdrawn between the markers, and no election starts.

After the receipt closed, a client with LLGR
holds A's route marked, or B's. A client that may not hold a long-lived stale route
holds B's, or none. When a delivery of the end of A's session did not complete, an
election sends A's route to nobody, and every client it decides for holds B's or none
(part 4).

An election whose answer the client already holds writes nothing. The writer compares
the bytes for that, so the same route with LLGR_STALE added is sent. A copy whose
bytes were not recorded is judged by its revision alone today (`holdsRecovered`).
At stale level 2 and above such a copy is sent again, or the mark would be lost.

**3. Who may receive a long-lived stale winner.** The election sends the winner's
stale level with the route, and the export chain of the client decides, as the
second child spec orders:

- A client that advertised LLGR gets the route with LLGR_STALE.
- An internal client without LLGR, with `advertise-llgr-stale enable`, gets it with
  NO_EXPORT and LOCAL_PREF 0.
- Every other client is refused the route. The election then tries the next
  eligible route, and sends the withdrawal when none is left.

This spec adds no rule here.

**4. How a retained winner is sent, and what takes it back**

- **The right to send.** When the client's writer admits the round, under the
  client's write lock, the round takes one write token for each ended session whose
  route it is about to write. The token is of the lease that the electing `bgp-rib`
  holds on that session. It is refused when the lease is gone or not retained, when
  the peer is being removed, or when the import policy that admitted the route was
  replaced. The round gives its tokens back in the one place where every round
  ends: written, refused, canceled or stopped. A round that waits behind a slow
  client holds no token, so a purge never waits for the queue, only for a write
  that has started. The purge's own withdrawal to that client waits for the same
  write today.
- **Whose facts.** The route is judged and encoded with the facts of the session
  that received it, which the receipt keeps, never with those of A's next session.
- **All the checks agree.** Three places refuse a route whose session ended. The
  lookup of the source (`queueRecovery`) then accepts an ended session whose lease
  is retained, and makes every other test that the token makes. The admission of the
  staged round (`recoveryAdmission.admit`) takes the token. The forward worker (`sourceCurrent`) accepts a section that a token of
  its round covers.
- **A purge before the write.** When the purge ended the lease, no token is given,
  the key stays owed, and the next round finds the next route or none. A purge of
  one family leaves the lease in place. The route is then written, and the next
  rule removes it.
- **A purge between the write and its record in `bgp-rib`.** Covered today:
  `projectRecoveryWriteLocked` sees that the candidate is gone and queues the
  removal that the purge could not send.
- **A purge after both.** The purge removes the client's copy, as for any copy.
- **A announces the prefix again during the election.** Covered today: the key is
  owed again, and the client ends on A's new route.
- **The long-lived period starts during the election.** `llgr-egress` already marks
  or refuses a route it judges after the period started (the LLGR egress child's D21). For a
  route judged just before, `projectRecoveryWriteLocked` compares the levels: when
  the stored route has crossed level 2 and the sent copy has not, it queues the
  same removal as for a purged route, and that starts an election.
- **A's session has just ended, and Ze does not know yet whether its routes are
  retained.** The election does not wait. It leaves A out, as today, and sends the
  next route or the withdrawal. In the same step it notes the client and the prefix
  on the receipt of A's session. The notes are acted on when that receipt closes,
  once the delivery of that session's end to every plugin is over. The engine then
  takes the notes, marks each noted prefix owed again and wakes the client's worker.
  It does so whatever became of A's routes: the next round finds that out, by the rule
  for a closed receipt below. The notes are dropped in two cases only. When no process
  answers elections, a prefix owed then would reset the client's session, and the end
  of `bgp-rib` takes the retained routes back itself. When the whole daemon stops,
  nothing is sent. Where this section says that the decision to retain arrives, it
  means this moment.

  This is not a wait. No election waits for the receipt to close: it decides without
  A at once, and the close only makes the prefix owed again.

  **One rule says when a note is made.** A round notes a prefix on the receipt of
  every source it passes over because the session has ended and its receipt is still
  open. What the round writes does not matter. The rule covers three outcomes:
  - The round excludes A and sends the next route or the withdrawal.
  - The client already holds A's route. The round then writes nothing and excludes
    nobody, and today it also forgets the prefix (`recoveryKeyHeld`).
  - A limited election leaves A's path out and plans again without it
    (`pathsLimitSurvivorSkipped`). Today it also forgets the prefix.

  The second outcome is common. `bgp-gr` handles the end of a session before
  `bgp-rib` does, so `bgp-rib` still counts A as up and still offers A's route while
  `bgp-gr` marks it. A route left out because A departed is not passed over, and
  gets no note.

  A note belongs to one session. At a second loss, A's routes from the earlier
  session have a closed receipt and can be elected at once. Only the routes of the
  session that has just ended are noted.

  An election may choose the route of an ended session only when three facts hold: its
  lease is retained, its receipt is closed, and every delivery of its end completed.
  The lease alone is not enough. `bgp-gr` retains the routes first. Then it sets stale
  level 1, records the long-lived period, removes the routes with NO_LLGR, and marks
  the others LLGR_STALE at level 2. An election between those steps could send a route
  unmarked, send it to a client without LLGR, send a route with NO_LLGR, or rank A's
  route as an equal of a fresh one. The receipt closes after all of them.

  **The rule for a closed receipt.** A route of an ended session whose receipt is
  closed is either sent under a token or passed over. The round then tries the next
  route of the same answer, as it does for a route whose import policy was replaced,
  and the withdrawal follows when none is left. This holds also when the client
  already holds that route: no round settles a prefix as held on it. Nothing is
  excluded, so the routes of A's next session stay eligible.

  A client with a PATHS-LIMIT needs one more step. The answer names at most as many
  routes as the limit, so the next best route can be missing from it. The round
  therefore excludes that ended session on the owed prefix and asks again, by the path
  that exists (`recoveryKeyReowed`). The exclusion covers that session and earlier
  ones only, and an announcement of A's next session lifts it, as today.

  **Why this ends.** While a receipt is open, a client and a prefix have one note on
  it, and a receipt closes once. After the close, a client without a PATHS-LIMIT gets
  its decision in that same round. A round excludes one session at most once for one
  owed prefix, with a receipt open or closed. When a later answer names that session
  again, the round passes over the route and excludes nothing. The lookup makes the
  tests of the token, so a route that was refused a token is not chosen again.

  Three rules make the notes safe. The test of the receipt, the exclusion of A if
  there is one, and the note are one step under the lock that the closing takes. A
  round that finds the receipt closed by then excludes nobody and makes no note: the
  prefix stays owed, and the next round applies the rule for a closed receipt. The
  notes are acted on after that lock is released, and acting on one also moves the
  epoch of a record that still exists, so a round in progress cannot remove it. Only
  the exclusion an election made for that session is lifted, never one that a
  departure of A made.

  Two limits remain. When the removal of the routes with NO_LLGR fails, such a route
  stays retained and is marked, so an election can choose it after the close. This lasts
  until a repeat succeeds: `bgp-gr` asks for the removal again after 1 second, with a pause
  that doubles up to 30 seconds (`owed_removals.go`). A family with both times enters the long-lived period from its timer, long
  after the close, and the record of that period comes before every command. The
  election of part 2 corrects a choice made just before.

  **When a delivery of the end does not complete.** A forked `bgp-gr` that exceeds the
  delivery timeout (5 seconds by default) is stopped, and the receipt closes with the
  marks unfinished. The lease is that of `bgp-rib`, the retain step set it retained,
  and nothing read here takes that back when `bgp-gr` stops: `liveSourceReceipt.close`
  runs on every path and does not look at how the delivery ended. So the receipt
  records success: every process that the end was sent to has handled it without an
  error. A refused, failed or timed-out delivery leaves no record, and neither does a
  panic or an announcement that was skipped. Without the record, that session counts as
  not retained for elections, and the rule for a closed receipt passes over its routes.
  The rule names no plugin.

  The reactor does not learn how the deliveries ended today. `deliverPeerState` passes
  over a process that refuses the event without a word, and it stops a process whose
  delivery failed or timed out. `OnPeerStateChange` returns nothing. The record
  therefore travels as `PeerUpReceipt` does at a session's start: the `down` event's
  `plugin.PeerInfo` carries a recorder that belongs to the ended session.
  `OnPeerClosed` sets it, it stays in the engine, and no plugin sees it.
  `deliverPeerState` calls it once, after the last delivery, and only when all of them
  completed. The session announces its end and then closes its receipt in one
  goroutine, and the announcement returns only when every delivery has ended, so the
  record always comes first. The end that is announced to one plugin alone, when it is
  unbound from a peer, carries no recorder: that session did not end.

  Until the receipt closes, a route the client already holds is treated as today: a
  path keeps its slot at a client with a PATHS-LIMIT, and a policy reload keeps the
  route away from an election. A replay uses the lease as today in every case.

  **What a client that holds A's route gets after such a failure.** The close owes each
  noted prefix again, and the election passes over A. The client gets the next route or
  the withdrawal, whether or not `bgp-gr` had published its verdict. One case has only the
  withdrawal: `bgp-gr` is the process that was stopped, and a peer configures
  `long-lived`. `llgr-egress` then gives no answer. An election takes that as a refusal, so
  it passes over the next route too. The client gets the withdrawal, and its session stays
  up. Today Ze resets the session there and sends no withdrawal. Phase 5h changes that
  ("After such a `bgp-gr` was stopped" in "D26: the design", R-50). Where `bgp-gr` published
  none, `bgp-rr` and `bgp-rs` also read that as "nothing is retained" (`Ledger.Take` in
  `internal/component/bgp/retention`) and treat the end as an ordinary departure. A
  prefix that no election touches keeps A's route during the Restart Time, as today. If
  the Restart Time then ends into the long-lived period, part 2 leaves each client
  without ADD-PATH to an election, which passes over A. A client with ADD-PATH that may
  not hold the route is sent the withdrawal at once. So no client without LLGR keeps a
  long-lived stale route of that session. The cost: after a failure, any client, with or
  without LLGR, can also lose a route that `bgp-rib` still retains, because Ze cannot
  know whether its marks are complete. For a client without LLGR this concerns the
  Restart Time, when it may still hold the route.
- **`bgp-rib` stops.** Its leases are revoked, and no election can choose A any more.
  Only `bgp-rib` could take back a retained route a client holds, and a restarted
  `bgp-rib` cannot: it is told only of sessions that are up, it has neither A's old
  route nor a lease on it, and a new lease on an ended session is refused. The
  cleanup that already runs when the process ends therefore also withdraws, from
  every client, each route of an ended session that was retained under that
  process's lease. This covers a copy an election sent and one the client held since
  the loss. It runs after the revocation, so no write under a token can follow it.
  Nothing is sent when the whole daemon stops, as for the other outputs. If
  `bgp-rib` runs again, it asks the live sources for their routes again, and a
  client gets another source's route when that route arrives.

  The revocation deletes each lease, and the fact that it was retained goes with it.
  The set of retained sessions is therefore taken in the same step under the same
  lock, and the cleanup works from that set. It does not ask whether the receipt of
  a session has closed.

  The cleanup serves the clients that hold such a route one after another, and gives each
  one 35 seconds (`slotWithdrawalLimit`). It closes the session of a client whose writer
  needs longer, because nothing could take the route back there later. No other client loses
  its session for that. A new `bgp-rib` starts after the last client.

  `bgp-gr` keeps running. Its hard dependency on `bgp-rib` orders the starts and the
  stops, and nothing read here stops a plugin because one it depends on ended.
  `bgp-rib` declares no failure policy, so the engine carries on without it. A's
  session can therefore end while `bgp-rib` ends, or later. The step that retains a
  lease takes the lock of the revocation, so there are two cases:
  - The retain step came first. A's session is in the set, and the cleanup withdraws
    its routes, also while `bgp-gr` still handles the end of the session.
  - The revocation came first, or `bgp-rib` is gone, or a new one runs that holds no
    lease on that session. `retain-routes` is refused. Today `bgp-gr` still
    publishes the families it meant to retain, `bgp-rr` and `bgp-rs` keep them at
    the client, and nothing ever removes them. The rule: when `retain-routes` was
    not applied, `bgp-gr` drops its cycle and its timers for that session, sends no
    marks, and publishes an empty verdict. `bgp-rr` and `bgp-rs` then treat the end as
    an ordinary departure. With a new `bgp-rib` running, an election gives each client
    the next route or the withdrawal. With no `bgp-rib` to ask, the departure resets
    the session of every Established client that has the family, also one that holds no
    route of A (`recoverNLRIBatch`). Today this happens for a neighbor without graceful
    restart, and D22 extends it to one with it.

**What the client sees.** When B goes in the short time between the end of A's
session and the decision to retain, the client can receive a withdrawal, or a worse
route, and then A's route. This happens at most once per client, prefix and ended
session. When the decision came first, the client receives A's route alone. The time
lasts until every plugin has handled the end of A's session. It is normally short. It
grows by up to 30 seconds for each cleanup that does not finish, and nothing limits the
sum. When many sessions end at once, their ends are handled one after another, so the
last one waits for the others.

RFC 4271 Section 9.2 asks for the withdrawal while no replacement can be sent and for
the route once it can, and RFC 4724 Section 4.2 asks Ze to retain the route, which it
does. RFC 4271 Section 9.2.1.1 asks for a minimum time between two UPDATEs for one
destination. Ze has no such timer today for any change of route, and the withdrawal
followed by the route is one more pair it does not space. So this design departs from that
sentence ("Documents departed from"). FRR and BIRD send no
withdrawal in this case. Today the client stays without the prefix until A is back.

**A client with a PATHS-LIMIT.** Today a held path of an ended source keeps its slot
whatever comes, because no election could rank it. It can be ranked now. While the
electing `bgp-rib` holds the retained lease, such a path is ranked with the others:
it keeps its slot while it is among the best, and loses it otherwise. Without this a
long-lived stale path would hold a slot against a fresh one. A path with no such
lease keeps its slot, as today. So does a path of A until the receipt of A's session
closes. The round notes the prefix, and the election after the close ranks the path.
When a delivery of the end of A's session did not complete, that election treats the
path as one of a departed source and withdraws it. An ADD-PATH client without a limit
gets every path and needs no election.

**A policy reload.** `offersRetained` and `leavesRetained` keep a retained route
away from an election during a reload, because an election could not choose it. They
stay for a source that no electing process receives, and for a source whose receipt is
still open. Every other retained route goes to the election, as a live one does.
The rule also covers the re-advertisement after an interface or neighbor change,
which uses the same function (`offersRetained`).

**5. Network instances.** Nothing is added. A request names the client's instance,
and `bgp-rib` keeps one store per instance, so only the sources of that instance
are ranked. The child's AC-23 made this true for live routes, and AC-27 (i) proves
it for retained ones.

**6. Cost.** `retainedPeers` is read only for a source that is down, and a token is
taken only for a session that has ended. An election among live sources does the work
it does today. No withdrawal waits for a decision on another source, with or without
graceful restart.

When a route server loses many sources at once, an election that passes over an ended
source runs as today, and makes a note by the one rule of part 4: at most one per
client, prefix and ended session, also when the client already holds that source's
route. A note makes its prefix owed again once, when the receipt of that session
closes, also when nothing was retained. It costs one more ranked prefix and at most
one more UPDATE, and an answer equal to what the client holds writes nothing. `bgp-gr`
handles the ends one after another, so the decision for the last source waits for the
others, and a client can be without a prefix for that long. A cleanup that does not
finish adds up to 30 seconds.

**7. Internal and forked.** The request and the answer of an election do not change.
The answer already names the receipt and the stale level of each route. The token is
taken in the engine, on the lease of the process that answered, so a forked `bgp-rib`
needs nothing more there. The offer of the resend `readvertise` gains one named value,
and its answer one named outcome, *left to an election* (part 2). For a refresh, the answer
gains three failure causes: *export filter did not answer* (3), *not settled yet* (4) and
*source ended* (5) ("How `bgp-rib` knows that a route is not settled"). The offer and the
answer each gain one optional value ("A refresh and a filter that gives no answer"). All are
new on the plugin RPC, the same for an internal and a forked `bgp-rib`.

An election also asks `bgp-gr`, through `llgr-egress`, when a peer configures
`long-lived`. A forked `bgp-gr` that is inside a handler answers only after D26, so
**D26 lands before D22.** D12 does too, because the wait of the EoRR uses its kept family.

**What an approval covers.** D22, D23, D24, D25 and D26 are judged together, as this one
text. The public contracts in D24, D25 and D26 are C-5, C-4 and C-6. The main session
decided them by the criterion Thomas gave (see "Choices for Thomas"). He did not rule on
any of the five designs himself.

### D25: the design

**The rule.** The plugin that owns a command declares whether the command must run
after the events that already wait for that plugin. The engine keeps that order for a
command that declares it. For every other command nothing changes.

**A new field in a command's declaration.** A plugin lists its commands when it
starts. Each entry gains one optional yes-or-no field with the meaning "run this
command after my queued events". Absent means no. This is a public contract: a plugin
that another party writes can use the field. An engine built before this change refuses
a declaration that carries it, because the engine refuses a key it does not know.
Plugins and engine of one build agree, internal and forked. The registered command
keeps the field as it keeps the declared time limit.

**Which commands declare it.** A command of `bgp-rib` waits when it removes routes,
begins their retention, or reads the record of the routes that were sent:

| Command under `request bgp rib source` | Waits | Reason |
|----------------------------------------|-------|--------|
| `retain-routes` | Yes | It begins the retention. A route applied after it is not retained |
| `purge-stale`, `release-routes`, `delete-with-community` | Yes | They remove routes that a waiting UPDATE can replace |
| `readvertise` (D23) | Yes | It reads the sent rows, and waiting events add rows |
| `mark-stale`, `attach-community` | No | They remove nothing. At the end of a session they follow a command that waited. At a return (D18), a waiting UPDATE replaces the marked route anyway |

**What the engine does.** `routeToProcessWithEvents` in
`internal/component/plugin/dispatch` can already wait for the queue: `clear bgp rib
out` asks it to. It now also waits when the command declares it. It puts a marker at
the end of the plugin's queue and waits until the plugin has handled everything before
it. Then it sends the command. The wait uses the time limit of the command, 30 seconds
for the wait and the answer together.

**An event that failed earlier does not block the command.** The queue remembers its
first failed event for the life of the plugin. `clear bgp rib out` refuses to run after
one. A declared command goes on: the order is kept, and the failure was already
reported (`doctor-plugin-delivery-failed`). Refusing would mean that one failed event
ends every later retention and purge. Two things refuse the command: the time limit, and
a plugin that stopped. When the queue is full, the marker waits for a free place within
the same time limit.

**What a neighbor sees**

| Moment | Before | After |
|--------|--------|-------|
| End-of-RIB of A, and an UPDATE of A still waits | A withdrawal, then the route again | Nothing, or the UPDATE when it changed the route |
| End of A's session, and an UPDATE of A still waits | A withdrawal. The prefix is gone until A returns or another source offers it | The client keeps the route. Ze retains it, with the attributes of the last UPDATE |
| No UPDATE waits | - | The same as before |

**What becomes worse, and how it is limited**

- **The wait can reach its limit.** Two neighbors go down together, and a slow client
  holds the handler of `bgp-rib` for up to 30 seconds. A purge is then refused, and the
  stale routes stay for the moment. `bgp-gr` asks for the purge again after 1 second, and
  the pause doubles up to 30 seconds while it is refused, until `bgp-rib` removed the
  routes (`owed_removals.go`). The safety timer of `bgp-rib` stays for the case that
  `bgp-gr` stops meanwhile. Without another
  rule a refused `retain-routes` would be worse: `bgp-rr` and `bgp-rs` would keep
  routes that nothing removes. D22 has that rule in part 4: `bgp-gr` drops its cycle and
  publishes an empty verdict. **It lands before D25 or in the same commit.** The end of
  the session is then an ordinary departure, and the retention is lost.
- **`bgp-gr` waits for the UPDATEs of all neighbors**, because `bgp-rib` has one queue.
  Its work for other neighbors waits as long.
- **A forked `bgp-gr` has 5 seconds for one delivery.** When the queue of `bgp-rib`
  needs longer at the end of a session, the engine stops `bgp-gr`, and the retention is
  lost (R-38).
- **A forked `bgp-rib` is not held by this wait.** The engine waits before it sends the
  command, and `bgp-rib` handles its events meanwhile. The purge itself can still be long
  (R-43).

**One circle, and D26 ends it.** `bgp-rib` can send routes to a neighbor inside one of its
handlers, for example when it answers a ROUTE-REFRESH. It then waits until they passed the
neighbor's export list. When a peer configures `long-lived`, `llgr-egress` of `bgp-gr` is
in that list. A `bgp-gr` in its own process that waits here for the queue of `bgp-rib`
cannot answer. After D26 it can, so **D26 lands before D25.** No other wait of `bgp-rib`
for `bgp-gr` was found. That is a reading of the code (A-21).

**What it does not cover**

- The timers that `bgp-rib` runs itself: the safety timer, and the end of the time of a
  family or of a source.
- The purge that the engine starts at a policy reload, and the commands an operator
  types.
- A forked `bgp-rib` that let an earlier batch pass its 5 seconds. The engine then no
  longer knows whether that batch was applied.

**Set aside**

| Alternative | Why not |
|-------------|---------|
| Wait before every plugin command, as `clear bgp rib out` waits | One old failed event would refuse every later purge and retention. Commands that need no order would also pay for the wait |
| Use the soft wait that exists (`DrainEvents`) | The caller's time limit does not bound it when the queue is full, and it does not report a stopped plugin |
| `bgp-gr` asks for the wait in each call | Each sender can forget it, and it needs a public field too |
| An engine command in front of each command, as `clear bgp rib out` has | Five more command declarations for one fact |
| `bgp-rib` marks an UPDATE that arrives late as retained | It would repeat the rules on the stale level, NO_LLGR and LLGR_STALE in a second place |
| The engine empties the queue of every recipient before it announces the end of a session | It does not cover the purges, and one slow plugin delays `bgp-gr`. It stays the fallback if the 5 seconds of a forked `bgp-gr` are refused |

### D23: the design

**The command.** `bgp-rib` gets a seventh hidden source command, `request bgp rib
source readvertise`. It names the owner, the connection and the family, as the other
six do. It resends the routes of that one connection, and only those.
`readvertiseLLGR` sends it in place of `clear bgp rib out-excluding-owner`: once per
family, for each connection whose routes were marked, after `delete-with-community`,
`attach-community` and `mark-stale`.

**Whom it reaches.** Every neighbor that is up when the command starts, except A and
the ordinary neighbors. The stale mark already reaches the ordinary ones. The others
are the clients of `bgp-rr` and `bgp-rs` and every other neighbor whose routes
`bgp-rib` does not choose. The command is bound to the session of each client at that
moment, and it stays in the network instance of A.

**What it sends.** The copies recorded as sent to that client that the marks of that
connection reach (`sentForSourceLocked`). There are two kinds:

- A copy whose recorded source is that owner and connection.
- A copy that is *behind the source*: an earlier connection of A delivered it, and the
  named connection holds the same path in a later version. A client keeps such a copy
  when A's session ended before Ze had sent it the later version. The mark raises this
  copy too (`TestLongLivedStartMarksCopyOfEarlierConnection`), and nothing else would
  send its mark. A copy whose path the earlier connection still holds is not sent: it
  belongs to the command for that connection.

It sends no route of another source and no route that Ze originates. It does not skip a row because of its level: a row that was
recorded just after the mark still reads level 0. It states the highest of three
levels: the one in the row, the one of A's stored route, and level 2 when the received
route carried LLGR_STALE. Each route goes out in a transaction of its own, as in
today's resend. No BoRR and no EoRR surround them, because this is not a refresh of the
whole family. Each offer also carries the named value of D22 that lets the final writer
leave the route to an election. `readvertise` is the only resend that sets it.

**The place of LLGR_STALE.** When the mark adds a COMMUNITIES attribute to a sent copy that
has none, the attribute goes before the first one with a higher type code
(`blockWithCommunity`). MP_REACH_NLRI and MP_UNREACH_NLRI are no such place, because the
forward path moves them to the front. RFC 4271 Section 5 asks for ascending order of type
codes. The stored route has that order too, so the resend and the election of one route
have the same bytes, and the final writer does not send that route twice.

**It runs after the queued events of `bgp-rib` (D25).** A route that was sent just
before would otherwise have no row yet, and the client would keep it unmarked. That is
why D25 comes first.

**How each route ends**

| Outcome | What the command does |
|---------|-----------------------|
| Written, or withdrawn because the client may not hold it | Done |
| Left to an election (D22) | Done |
| The row is gone | Done |
| Overtaken by a newer route, or changed too often | Goes on, and tries it again after every other route had its turn |
| Any other refusal | Goes on, and counts the route as failed |
| The client's session ended | Stops for that client. Not a failure |
| The time limit, 30 seconds for all clients together | Stops. Every route not settled counts as failed |

One answer names the clients that failed and the number of routes. `bgp-gr` then raises
`doctor-bgp-gr-rib-command-failed` and does not try again.

**The operator's command keeps its wide meaning.** `clear bgp rib out-excluding-owner`
still sends the whole family. D23 changes it in one point: it goes on past a route or a
family that failed. A family with a failed route gets no EoRR. RFC 7313 Section 4 lets
the neighbor remove what it did not receive again when the EoRR arrives. The command never
leaves a route to an election. From this phase it treats a prefix that an election owes as
an overtaken route: it offers it again each second within its 30 seconds, and then the
family fails (D22). It never answers *postponed*. A family that the neighbor did not
negotiate is no failure: since 2026-12-29 the command passes over it.

Its error names the first route of a family that did not settle, counts the others, and
counts those never offered apart. When one neighbor failed, the fix names that neighbor
alone. A neighbor whose session ended needs no repair, whatever failed before.

**What a neighbor sees when the long-lived period of A starts**

| Neighbor | Before | After |
|----------|--------|-------|
| Ordinary, with LLGR | Each marked route twice, and every other route once more | Each marked route once, or B's route once when B wins |
| Client of `bgp-rr` or `bgp-rs`, with LLGR | Each marked route once, and every other route once more | Each marked route once, or B's route once (D22) |
| Without LLGR | A withdrawal, and every other route once more | The withdrawal, or the route that replaces A's. Nothing else |
| Internal, with `advertise-llgr-stale enable` | The marked route, twice for an ordinary neighbor, and every other route once more | The marked route once, with LLGR_STALE, NO_EXPORT and LOCAL_PREF 0 |
| B, the other source | The whole family except its own routes, the routes that Ze originates included | A's route once, when B may hold it. Nothing else |
| Client with ADD-PATH | Every path once more | Only the paths of A, each once. A path it may not hold is withdrawn at once |
| Client with a FlowSpec family | Every rule once more | Only the rules of A |

An operator with a neighbor that logs every UPDATE sees the difference at once. In the
example of the scope section, more than 900,000 routes become 100.

**Failure cases**

- **A client connects during the mark.** It can receive a stale route twice, once in its
  initial replay and once from this command. Each copy it ends with is marked. RFC 4271
  Section 9.2 discourages the second copy, and RFC 9494 asks for the mark. The mark is
  worth more.
- **A replay is in progress.** It is not stopped, and no route is missing after it.
- **A route was judged just before the period was recorded.** An election round that was
  judged then settles nothing once the resend owes the prefix: the next round decides. A
  route that another path judged can stay unmarked until the next refresh or reload.
- **A second loss.** The routes of an earlier connection can be sent again.
- **One slow client.** It can use 10 of the 30 seconds. When the limit is reached, the
  operator's command repairs the rest.
- **`bgp-rib` has stopped.** The command is refused, as the six others are.
- **A forked `bgp-gr`.** The time of this command counts in its 5 seconds when the loss
  itself starts the long-lived period. The command returns only when each route passed the
  export list, where `llgr-egress` of the same `bgp-gr` judges it. Without D26 that
  question waits for the handler that waits for the command: the routes are refused and
  the delivery times out, each time. The same is true today of
  `clear bgp rib out-excluding-owner`. **D26 lands before D23.**
- **A forked `bgp-rib`.** It takes no event while it runs this command. When the command
  needs more than 5 seconds and any session starts or ends meanwhile, Ze stops `bgp-rib`.
  This is a stated limit ("What it ends, and what stays" in "D26: the design", R-43).

Two things were not checked: a client under `rib from disable`, and the time that a
large table needs.

**Set aside**

| Alternative | Why not |
|-------------|---------|
| Keep the wide resend and skip only the ordinary neighbors | The clients of `bgp-rr` and `bgp-rs` still get every unchanged route |
| Remove the resend | Nothing else sends the mark to those clients, and D22 loses its trigger |
| Send only the rows at level 2 | A row recorded after the mark reads level 0 and would stay unmarked |
| BoRR and EoRR around A's routes | The neighbor would remove every route of the family that was not in between |
| A source filter on the operator's command | It names no connection, so two connections of one neighbor cannot be told apart. It also changes what a public command means |
| `mark-stale` also sends to these clients | It is one of three commands. RFC 9494 asks for the removal of the NO_LLGR routes and for LLGR_STALE first |
| The final writer drops a route identical to the last one | Ze still builds each unchanged route. A copy whose bytes were not recorded cannot be compared. It could also hide the resend that starts an election (D22) |

### D24: the design

**The rule.** The engine still hands an End-of-RIB to each plugin in the same order, but
it no longer waits until each plugin has finished with it.

`onEORReceived` (`internal/component/bgp/server/events.go`) keeps its recipients, its
formatting and its order. It puts the event in the queue of each plugin and returns, as
Ze already does for an UPDATE. A failed delivery is reported by a callback, as
`doctor-bgp-plugin-events-undelivered`. A plugin that is being removed, or a daemon
that stops, reports nothing. No new goroutine, queue or state is added.

**Why this ends the circle.** The election waits until A's earlier events are handed
over. A's worker no longer stops at the End-of-RIB, so they are. `bgp-gr` can still
wait inside its cleanup. The election needs one more thing from `bgp-gr`: when a peer
configures `long-lived`, `llgr-egress` judges each route the election offers. An internal
`bgp-gr` answers beside its handler. One in its own process answers only after D26, so
**D26 lands before D24.** Without it the election would get its events and then lose
every route to an unanswered question (A-25).

**What is given up, and what stays.** The order in which plugins are handed the
End-of-RIB stays: `bgp-gr` before `bgp-rib`. What goes is that `bgp-gr` has finished
with it before `bgp-rib` is handed it. The guide for plugins promises that dependents
come first. After this change that is a promise about the order of handing over, and no
longer about finishing. **An operator or an author of a plugin can see this change.**
No plugin of Ze relies on the lost half, by reading (A-20).

**The end of a session stays in order.** The worker of the session ends before the
session's end is announced. Every End-of-RIB is by then in the queue of every plugin, in
front of the end of the session. That announcement still waits for each plugin, as
today. The decision of 2026-11-25, that the queue drops nothing, is not touched.

**What a neighbor sees**

| Moment | Before | After |
|--------|--------|-------|
| B goes while A returns: B's routes at a client | Stay for 30 to 60 seconds | Replaced or withdrawn as each round decides |
| A's routes that A did not send again | Stay until the safety timer | Removed at A's End-of-RIB, after `bgp-rs` has settled B's departure ("What stays" below) |
| A's own session | Can reset once 256 messages wait | Stays up |
| No departure at that moment | - | The same as before |

**What stays.** A cleanup still waits until `bgp-rr` and `bgp-rs` have settled their
departures and the output they already sent to the engine. It gives up after 30 seconds
(`CancellableRequestTimeout`), and `bgp-gr` then asks again. A client that is slow to take a
departure no longer uses that whole time (`joinDeparture`, commit `fcc2f80911`):

| The client | When the engine answers the departure |
|------------|---------------------------------------|
| Takes its withdrawals | When they are written |
| Is behind its replay fence, or in its initial sync | At once |
| Reads slowly | After 5 seconds at most (`departureJoinLimit`), or half of the time that the request has left. Then at once for each later request, until nothing is owed to that client |

- In the last two cases the answer is the warning `ErrWithdrawStillOwed`. The departure
  counts as settled for the plugin. The prefixes stay owed until the worker of the client's
  session has decided them.
- The plugin asks the clients one after another, so the waits for several slow clients add
  up.
- The 5 seconds start when the engine has the table of the client. A write that blocks in the
  client's socket can hold that table until the write deadline of the session, 30 seconds by
  default (`ze.fwd.write.deadline`).

The circle could open again when the queue of one plugin is full, because the queue then
makes its writer wait. That is at 65,536 events by default, and at 256 for `bgp-rs` and
`bgp-rr` (`delivery-queue-max`).

**What is new.** An End-of-RIB and the end of the session can now reach a forked plugin
in one batch, and a batch has one limit of 5 seconds. A slow End-of-RIB can then make
the end of the session fail, and the engine stops `bgp-gr` (R-38). With a forked
`bgp-rib` that receives text, `bgp-rib` can count the End-of-RIB before the purge
arrives. No harm was found in that, by reading.

D24 works with and without D22, and it can land at any point after D26.

**Set aside**

| Alternative | Why not |
|-------------|---------|
| A queue of its own for the End-of-RIB events of each session, joined before the end of the session | It adds a queue and a goroutine per session. An UPDATE sent after the End-of-RIB can overtake it. A full queue must block, which reopens the circle |
| An election ignores a wait that only an End-of-RIB causes | The worker is still stuck. One later UPDATE of A, or the End-of-RIB of a second family, holds the election again |
| `bgp-gr` does not wait for a cleanup that is running | Cleanups for an end or a return must still finish in order, so the End-of-RIB of another neighbor still waits. A purge that runs late could remove routes that a second loss has just retained |

### D26: the design

**The rule.** A filter question to a plugin in its own process does not wait for the
handler of an event. It is answered beside the handlers, as the question to an internal
plugin is today.

**What changes.** Only the Go SDK changes, for a plugin in its own process that
registers a filter (`OnFilter`). The part that reads the connection hands each filter
question to one worker of its own, before the queue that the event loop reads. The SDK
already does this for other requests, for example `runtime-inspect`
(`RegisterIndependentRequestHandler` in `pkg/plugin/rpc/mux_independent.go`). The
engine, the message on the wire and internal plugins do not change.

**Every plugin, without a switch.** `bgp-rs` has a filter too, and so can a plugin of
another party. A switch would keep two behaviors, and an author would learn about it
only after routes were lost.

**Order**

- An event that the engine waited for is handled before any question sent after that
  wait ended. Such events are a configuration, the check of an OPEN, a received OPEN, and
  the start and the end of a session.
- A question can now be answered while an earlier event is still being handled. That is
  how an internal plugin works today.
- The order was never complete. Events wait in a queue of the engine that filter
  questions do not go through, so a question can already pass an event that is not on
  the wire yet.
- Questions are answered one at a time, in the order they came. The engine has one
  exchange in flight per plugin, with up to 64 routes.

**What `llgr-egress` can miss.** It reads its state under locks, and needs three facts:

| Fact | Can an event still in the queue change it? |
|------|--------------------------------------------|
| Did the client send the long-lived capability? | No. The engine waits until `bgp-gr` has handled a received OPEN, and the fact belongs to that one connection |
| Is `advertise-llgr-stale` set for the client? | No. The engine waits for the configuration |
| Is the source of a route rebuilt from storage long-lived stale? | Yes, until `bgp-gr` has recorded the start of the long-lived period. For a route from `bgp-rib` the level is in the question itself |

So one wrong answer is possible. The source is lost, and `bgp-gr` has not written its record
yet: the event of that loss still waits, or its handler is still at work. A copy rebuilt by
`bgp-rr` or `bgp-rs` then leaves without LLGR_STALE, or reaches a client without LLGR. For an
internal `bgp-gr` this is the same as today. For a forked one it becomes more likely. It is
not new there, because a question can already pass a loss that is still in the engine's queue.

`bgp-gr` writes the record before the first command of the long-lived transition. At the first
loss of a family listed only in `long-lived`, other commands come before that: any purge,
`retain-routes` and the first `mark-stale`. A question answered during those commands can get
the wrong answer too. The resend is the last command of the transition, so it always comes
after the record, and it corrects the client. One case stays, as today: a relay of the
engine itself that is already under way at that moment can stay unmarked until the next
refresh or reload.

No requirement found forbids that answer. RFC 9494 Section 4.3 speaks of a route that
already carries the mark, and Ze attaches it only when the period starts. Section 4.2 then
asks Ze to send the route again, and the resend does. A filter that accepted a route when
it gives no answer is another case (see "Set aside"): the period can have started long ago,
and no resend would follow. A source that is back has a new connection, so its routes are
never taken for stale ones.

**The other filters.** Seven plugins of Ze answer filter questions (`OnFilter`), and each
can run as its own process. The other filter packages, such as `filter_prefix`, register no
such answer, so D26 does not reach them. Each one also runs internal, where Ze calls the filter beside the handlers. Their
state was read for this design (A-24):

| Plugin | What its filter reads |
|--------|-----------------------|
| `bgp-rs` | Nothing. The answer is constant |
| `bgp-filter-family`, `bgp-filter-remove-private-as` | One snapshot, replaced as a whole |
| `bgp-role`, `bgp-filter-community`, `bgp-filter-irr` | Snapshots, and maps under a lock |
| `bgp-gr` | The records above, under the lock that each handler takes to write them |

**One worker is enough.** The evaluators of these plugins send no command to Ze and wait
for no route. `bgp-gr` releases its locks before it sends commands, so a filter never waits
for a command either. The engine has one exchange in flight per plugin, so a second worker
would have nothing to do. A filter of another party that waits for a second answer blocks
itself, and the 5 seconds end that.

**A reload.** An election never waits for one. A reload that ends a retention waits for
`bgp-gr` to handle `retention-ended`, for up to 30 seconds, and that event can wait behind a
running cleanup. So the reload waits for the cleanup, and the cleanup for the election. The
election waits for the UPDATEs already received, for the queue of `bgp-rib` and for
`llgr-egress`. None of them needs the reload: it holds no lock of the reactor or of a peer
during the purge, and it pauses new input only. D24 and D26 let the cleanup end, and the
reload then goes on. This was read from the contract of `runRetainedPurge` and its two
callers, and not run.

**A full queue.** The worker has room for 16 exchanges. More than one can wait only when
earlier ones passed their 5 seconds. A question that finds no room is dropped with a
warning in the plugin's log. The connection stays open, and the filter's `on-error`
applies when the 5 seconds end. `llgr-egress` then refuses the route.

**Stopping.** The SDK first stops taking questions, then ends the worker and waits for
it, before the plugin's `Run` returns. A question that was not answered fails with the
connection. The worker starts before the plugin reports that it is ready, so no question
comes too early. A filter that panics ends the plugin, as today.

**What an author of a plugin notices**

- A Go filter in its own process can run at the same time as `OnEvent` and the other
  callbacks. State they share needs a lock or a snapshot. The guide asks this of every
  filter today, because one filter serves both placements. A plugin that only ever ran in
  its own process could ignore it without harm until now (R-49).
- A question can be answered before an earlier event is finished.
- A plugin in another language is not changed. It meets the same circle when it waits for
  Ze inside a handler and does not read its connection. The protocol page says so.

This is a public contract, C-6 under "Choices for Thomas". The main session decided it by
the criterion he gave.

**What it ends, and what stays.** It ends the four waits of the scope section. The
cleanup, the resend and the commands of `bgp-gr` still take their time, and a forked
`bgp-gr` still has 5 seconds for one delivery (R-43).

**A forked `bgp-rib` has the same 5 seconds, and D26 does not help it (R-43).** The event
loop of a plugin in its own process runs one request at a time, commands included
(`eventLoop`, `answerExecuteCommand`). While `bgp-rib` runs a long command, it takes no
event. Each batch of events that waits has 5 seconds (`ze.plugin.delivery.timeout`). What
then happens depends on the event:

- **The start or the end of any neighbor's session.** Ze stops `bgp-rib`
  (`endFailedStateRecipient`). The clients then lose the retained routes, as D22 says for
  the end of `bgp-rib`.
- **Any other event, an UPDATE for example.** `bgp-rib` runs on. Ze no longer knows whether
  it applied that batch, so it refuses later election rounds and resets the sessions of the
  clients that need one (R-48). It also refuses `clear bgp rib out`.

| Command of `bgp-rib` | How long it can hold the event loop |
|----------------------|-------------------------------------|
| `readvertise` (D23) | Up to 30 seconds for all clients together, 10 of them for one slow client |
| `purge-stale`, `purge-retained`, `release-routes`, `delete-with-community` | Up to 30 seconds, while they wait for the last writes under the purged leases |
| `clear bgp rib out`, `clear bgp rib out-excluding-owner` | Up to 30 seconds, as today. From phase 5i the second one can use them for a prefix that an election owes (D22) |
| Any command that declares D25's wait | Nothing for the wait itself. The engine waits before it sends the command (`routeToProcessWithEvents`), so `bgp-rib` goes on with its events. It is the caller, a handler of `bgp-gr`, that is held |

**This stays a stated limit, for these reasons:**

- Every long command of a forked `bgp-rib` has it today. D23 makes the longest one of a
  restart shorter: it sends the routes of one connection in place of a whole family.
- The internal `bgp-rib`, which is the default, does not have it. Its commands already run
  beside its events, and no delivery to it has a time limit.
- The operator can raise `ze.plugin.delivery.timeout`.
- No mechanism that exists repairs it. The worker of `source-policy`
  (`startAsyncCallbacks`) answers with one receipt and not with the lines of a command. A
  worker for commands would need a new public registration in the SDK, or it would let the
  commands of every Go plugin run beside `OnEvent`. That is a public contract of its own.

The tests with a forked `bgp-rib` therefore use small tables. AC-28 and AC-32 (b) promise
their results there for a command that ends within the 5 seconds.

**After such a `bgp-gr` was stopped.** `bgp-gr` declares no failure policy, so Ze does
not start it again by itself. While a peer configures `long-lived`, `llgr-egress` stays
in every export list and nobody answers for it. Ze then refuses every route it would
send, to every neighbor, fresh ones included. The run of 2026-12-29 showed this. It is so
today, and D26 does not change it:

| State | What a client gets for a prefix that an election decides |
|-------|----------------------------------------------------------|
| No peer configures `long-lived` | The next route, or the withdrawal when there is none |
| A peer configures `long-lived`, `bgp-gr` stopped | The withdrawal, also where another source offers the prefix. `llgr-egress` is asked about each route and gives no answer, so the election refuses each one (phase 5h). The session stays up. Today Ze resets the client's session when a route is left to offer (seen on 2026-12-29), and refuses every route to it when the session is back |
| The same, and `bgp-gr` runs again after `request plugin restart` or a reload | The next route, when it is fresh. `bgp-gr` has not seen the OPENs of the running sessions, so it takes every client as one without LLGR until its session comes back |

**An election takes a filter that gives no answer as a refusal (phase 5h).** The main
session decided this on 2026-12-29. When a filter with `on-error reject` cannot answer for
a route, the election refuses that route. It goes to the next route, and with none left the
client gets the withdrawal. Ze does not reset the session. AC-27 (k) and (w) hold as they
stand.

The reset is there so that no client keeps a route its source withdrew
(`recoveryWorker.retire`). The withdrawal does that. The reset also takes every other route
of the session, and while `bgp-gr` is stopped Ze refuses them all when the session is back.

*Where it changes.* The error starts in `forwardUpdateCore` (`reactor_api_forward.go`).
When the export chain answers `failed`, that function counts a drop and stages nothing.
With one client it then returns `errNoEstablishedPeersToForwardTo`. `queueRecoveryOutcome`
does not know that error as a refusal and hands it up to `recoveryWorker.run`, which calls
`retire`. The change is in that one branch: for a route that an election offers, `failed`
takes the path of a policy refusal. The two callers already pass over a refused route:
`queueRecoveryOutcome`, and `queuePathsLimitElection` for a client with a PATHS-LIMIT. The
error itself cannot be read as a refusal there, because other faults return it too.

| What happens at an election | Today | After phase 5h |
|-----------------------------|-------|----------------|
| A filter gives no answer, `on-error reject` | Reset | The route is refused |
| The chain accepted, and Ze cannot build its result (`failed` with `unbuilt`) | Reset | The route is refused. The same route would fail again |
| The chain cannot run: no chain was compiled, or a filter in it runs on import only | Reset | The route is refused |
| A filter gives no answer, `on-error accept` | The route goes on without that filter's changes | The same |
| `bgp-rib` refuses the round or has stopped, a route cannot be rebuilt from what `bgp-rib` stored, the client has no forwarding facts, the write fails, or no buffer comes free in 32 rounds | Reset | The same (R-48) |
| The session is lost, or the context is cancelled | The worker ends without a reset | The same |

*Why an election differs from the other senders.* A live forward keeps what the client
holds when a filter cannot answer, and a transactional refresh ends with an error
(`docs/architecture/bgp/structural-forwarding.md`). Both stay. There the client still holds
a route that Ze offered under its policy. At an election the client usually holds a route
that is gone, and only a replacement or a withdrawal takes it away. An election can also
run while the client holds a route that is still offered. If a filter with `on-error reject`
gives no answer for that one, and no other route passes, the client gets its withdrawal too,
where today it loses the whole session.

*A filter that fails once and then answers.* The prefix stays missing at that client until
it next changes. Today the reset brings it back, because the new session gets every route
again. To keep the prefix owed and decide it again was examined, and it is not small:

- `request quiesce` waits for the owed prefixes.
- Ze refuses a resend of an owed prefix, so no resend command could repair it.
- `stallWait` waits for the whole worker, so it would hold back new withdrawals. After 32
  rounds it ends in the reset. No signal tells the worker that a filter answers again.

The departure of a neighbor is no longer a reason. It waits for its owed prefixes for 5
seconds at most, and they stay owed after that ("What stays" in "D24: the design").

So this is a stated limit. A live forward has the same one today. The spec
`spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step` (its G-2, journal row
`announced-state-never-replayed` of 2026-12-28) owns the repair for both. Its design must
also cover a filter that failed once while its plugin ran on.

*The repair by hand.* First the filter must answer again. After a stop of `bgp-gr` that
needs `request plugin restart bgp-gr`. The next command depends on who feeds the client:

| The client | Command that brings the prefix back |
|------------|-------------------------------------|
| A client of `bgp-rr` or `bgp-rs`, and the source of the route is up | `request peer <source> refresh <family>`, for example `request peer transit-a refresh ipv4/unicast`. It asks the source for its routes again, and no session is lost |
| A client of `bgp-rr`, or of `bgp-rs` while `bgp-adj-rib-in` runs, and the source is down, so that Ze only retains the route | `request peer <client> teardown 4`, which resets the client's session (Cease, Administrative Reset) |
| A client of `bgp-rs` without `bgp-adj-rib-in`, and the source is down | None until the source is back. A reset of the client brings back FlowSpec routes only |
| A client that `bgp-rib` itself feeds | `clear bgp rib out`. It sends the current selection again |

The refresh works because `bgp-rr` and `bgp-rs` forward each received UPDATE, also one that
changes nothing (`selectForwardTargets`, `targetsWithHold`). The final writer sends such a
repeat, or leaves it to an election that sends it (`comparesReceived`,
`docs/architecture/update-building.md`, "Shared ownership admission"). The source must have
sent the Route Refresh capability. For a source that did not, use the row of a source that
is down. The cost: every client of that source gets the routes of that family once more.

`clear bgp rib out` does not help a client of `bgp-rr` or `bgp-rs`. For such a client it
sends only the rows of the sent table (`outboundResend`), and the withdrawal deleted the row
(`removeSentNLRIs`).

The reset works because both plugins replay every eligible stored route when the client is
up again (`replayForPeer`, `walkReplayRoutes`). They start from the beginning of the table in
`bgp-adj-rib-in`, which only a received UPDATE changes. The withdrawal of an election
does not touch it, and the prefixes owed with their exclusions end with the old session
(`dropOwed`). The new session costs what every reset costs: Ze also loses the routes that
this client sent, until it sends them again.

This was read in the code on 2026-12-29 and not run. `gr-election-gr-stopped-forked` proves
the refresh and the reset for the client it has (phase 5h).

*A filter that hangs.* A round asks its questions one after the other, for up to 500
prefixes, and writes only when all are decided. Without a limit each question would cost 5
seconds. The questions add up inside one prefix too: over its candidates, and over the
filters of one chain when they have `on-error accept`. The client would hold dead routes for
more than 40 minutes, which is worse than the reset of today. The main session therefore
decided on a limit on 2026-12-29:

- One election round has one allowance of 5 seconds (`FilterUpdateTimeout`) for questions
  that end without an answer. The time of each such question counts, whichever filter,
  route or prefix it was for.
- Once the allowance is spent, the round asks no plugin's filter again. Each further
  question fails at once, and the filter's own `on-error` applies. With `on-error reject`
  the route is refused. A prefix ends in the withdrawal when each of its routes is refused.
  With `on-error accept` the route goes on without that filter's changes, as after every
  failed question. A route that needs no plugin's filter is judged as before. Then the
  round writes.
- A question that fails at once (stopped plugin, no such filter) uses almost nothing, so
  each route is still judged. A chain that cannot be built asks nothing. A filter that is
  slow but answers uses nothing.
- A prefix refused in this way has the limit stated above: it comes back at its next change
  or with the command under "The repair by hand". `doctor-bgp-filter-failing` counts its
  routes too.

*Where the allowance stands.* The round's `recoveryAdmission` holds it: each round makes a
new one, and `forwardUpdateCore` already receives it with a route that an election offers.
The export chain hands it to `libraryCaller.CallFilter` (`filter_library.go`), the one place
where a chain asks a plugin. That place measures the question with the session's clock and
refuses the next one. So it covers every candidate, every filter, the later passes of the
chain, and the election of a client with a PATHS-LIMIT, with one check. A live forward
carries no admission, and nothing changes for it.

| Bound that exists | Why it does not do this |
|-------------------|-------------------------|
| The time limit of one question (`FilterUpdateTimeout`) | It starts again for each question |
| A deadline on the context of the question | It would count the time of filters that answer. It also ends only the wait for a place in the plugin's queue, not a question already queued |
| Writing the decided prefixes first, as a round does when no buffer is free (`errRecoveryBufferPartial`) | The next round asks again, so each prefix would still cost 5 seconds. With the allowance, the decided prefixes wait for the hang once |

*What the limit does not cover.* The allowance does not cut a question that has started. A
round therefore waits for the allowance and at most one more question. A question normally
ends within 5 seconds. When other senders filled the queue of the same plugin, it also waits
for the batches before it, about 30 seconds in all. Each round has its own allowance, so
5,000 owed prefixes cost it about ten times, and each round writes before the next one
starts. Nothing limits a plugin inside Ze that never returns: it is called directly, today
too.

*What the operator sees.* `doctor-bgp-plugin-events-undelivered` names `bgp-gr` when Ze
stops it. `doctor-bgp-filter-failing` then names each neighbor, the direction, the filter
`bgp-gr:llgr-egress` and `reject`, with the number of refused routes. Ze raises it today
too. `doctor-bgp-recovery-reset` no longer comes from a filter.

A prefix that nothing touches keeps the route the client holds. Nothing was found that
offers a refused prefix again when `bgp-gr` runs again: it waits for the next change of
that prefix or for an operator ("The repair by hand" above). Ze asks the neighbors for their routes only when
the restarted plugin receives UPDATEs, and `bgp-gr` does not. This was not checked by a run
(R-50). It is a defect of its own, without a design yet: G-2 of
`spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step`, journal row
`announced-state-never-replayed` (2026-12-28).

**Set aside**

| Alternative | Why not |
|-------------|---------|
| A worker as `source-policy` has (`startAsyncCallbacks`) | It does not end the circle. The event loop itself takes such a request from the queue and hands it to the worker, and the loop is what stands still. That mechanism also promises that every earlier callback was applied first, which is the wait to remove |
| The same change, only for a plugin that asks for it | It needs a new public field, `bgp-rs` and later plugins can forget it, and the two placements go on to differ |
| `bgp-gr` runs its cleanups outside its event handler | The end of a session must be finished when its delivery returns, because D22 closes the receipt on that. It does not cover the resend of D23 or the wait of D25, and it repairs one plugin only |
| A longer time for a filter question | The circle lasts until the cleanup gives up. A longer time only makes the client wait longer |
| `llgr-egress` accepts a route when it gives no answer | A long-lived stale route would leave without its mark, which RFC 9494 Section 4.3 forbids |
| A worker for the commands of a plugin in its own process too, so that a forked `bgp-rib` takes events during a long command | It is a further public contract, which nobody has judged yet. The internal `bgp-rib` does not need it, and D23 already shortens the work. It is the repair to design if the limit of R-43 is refused |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, registration over enumeration
  → Constraint: `bgp-gr` and `bgp-rib` work identically internal and forked; a forwarding plane registers the families it keeps, and BGP names no plane
- [ ] `internal/component/bgp/README.md`, `docs/architecture/bgp/README.md` - BGP engine, the refresh markers and the capabilities of an OPEN
  → Constraint: a refusal that a plugin must act on crosses the plugin RPC by name, never as text
- [ ] `internal/component/bgp/plugins/gr/README.md`, `internal/component/bgp/plugins/rib/README.md` - `bgp-gr`, `bgp-rib`
  → Constraint: Stage 1 declarations and compiled `registry.Registration` (`register.go`) must agree; no plugin imports another plugin's package
- [ ] `internal/le/README.md`, `internal/test/README.md` - functional `.ci` and Docker interop tests
  → Constraint: new interop scenario directories are named, never numbered, and must register a checker in `internal/le/interoplab/bgp/`
- [ ] `docs/architecture/plugin/rib-storage-design.md` - stale route tracking and the restart cycle
  → Constraint: the source commands stay scoped to the original owner and connection
- [ ] `docs/architecture/testing/interop.md` - `bgp-graceful-restart-frr` and BGP interop suite discovery
  → Constraint: update the `bgp-graceful-restart-frr` description when adding its NOTIFICATION phase, and document the four `bgp-gr-*` scenarios
- [ ] `docs/guide/graceful-restart.md` - user guide for graceful restart
  → Constraint: the decision of 2026-11-22 stands: a peer with `long-lived` alone keeps `0000` in code 64

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4724.md`, `standards/rfc/short/rfc7313.md`, `standards/rfc/short/rfc9494.md`, `standards/rfc/full/rfc9494.txt` Sections 3.1, 4.2 and 5
  → Constraint: RFC 7313 Section 4 forbids a BoRR before the End-of-RIB of the family; RFC 9494 Section 4.2 lets local configuration change a received Long-Lived Stale Time
  → Constraint: RFC scope is frozen: no enrolment of new RFCs, and `standards/rfc/short/rfc8538.md` stays blocked

**Key insights:**
- D1, D2, D3, D4, and D6 are already implemented in HEAD. D2, D3, D4 and D6 are `enforced`. D1 was `weak` (`RFC4724-4-2`), because two proofs were missing. Both now exist, and the audit of 2026-12-28 gave `enforced`. They landed in `d8c8a93e4c` (V2). What remains here is D11 and D16 (Forwarding State bit), D12 (refresh before End-of-RIB), D17 (limit on a peer's stale time), D18 (stale routes after the return), D19 (purge by hand), D22 (an election that counts retained routes), D23 (each route sent once at the start of the long-lived period), D24 (an End-of-RIB that does not wait for an election), D25 (a command of `bgp-gr` that keeps its place behind queued UPDATEs), D26 (a filter question that does not wait behind an event), and five Docker interop proofs.
- The Forwarding State bit is a claim about the forwarding plane across the restart. The child spec's retained-routes record, bound to the kernel boot, says what the stop left; the kernel table, read before the first plugin tier, says whether it is still there (D11).

## Current Behavior (MANDATORY)

**Source files read (verified at HEAD on 2026-11-26):**
- [ ] `internal/component/bgp/plugins/gr/gr.go`, `gr_state.go`, `gr_capability.go` - D1 (`ReasonForbidsRetention`), D2 (`reconnectKeepsFamily`, Q-1 AND), and GR capability tuple emission (`parseGRCapValue`) are all landed in HEAD. D2 and the tuple emission are `enforced`; D1 was `weak` and is `enforced` since the second audit of 2026-12-28, which landed in `d8c8a93e4c` (`RFC4724-4-2`, V2)
- [ ] `internal/component/bgp/config/loader.go`, `internal/component/bgp/reactor/peer_gr_flags.go`, `peer.go`, `internal/component/plugin/registry/registry.go`, `internal/plugins/fib/kernel/register.go` - `consumeGRMarker` consumes the marker and, on an unexpired grant, calls `SetRestartUntil(expiry)` and `SetForwardingPreserved(registry.ForwardingStatePreserved(tree))`, the tree being this start's configuration; `ForwardingStatePreserved` ORs each registration's `PreservesForwardingState`, and `fib-kernel`'s `preservesForwardingState` answers true for a written `fib { kernel { } }` with `flush-on-stop` absent or false, and false without that block, also when Ze loads `fib-kernel` itself. `pluginCapabilitySnapshot` passes the window and that flag to `restartFlagsFor`, which sets R inside the window and F when the flag is true, on every family of the capability. Nothing asks whether the previous run's stop kept the routes, whether the kernel that holds them is the one running now, or whether they are still in its table
- [ ] `internal/plugins/fib/kernel/backend_linux.go`, `fibkernel.go` - `listZeRoutes` lists every protocol-250 (`rtprotZE`) route of every table in one netlink dump, leaving out the private MPLS push-context tables, and answers an error when the dump fails; `startupSweep` calls it when `fib-kernel` starts and marks each listed prefix stale (`retained`, `staleTables`). Nothing reads the kernel's table before that, so no answer about it exists when BGP's start hook runs

**Behavior to preserve:**
- The landed D1 and D2 behaviors, and the `enforced` verdict of `RFC9494-4.2-8` (D2). The verdict of `RFC4724-4-2` (D1) was `weak`, and V2 adds the two missing proofs. With them the audit of 2026-12-28 gave `enforced`, landed in `d8c8a93e4c`.

**Behavior to change:**
- D11: the Forwarding State bit reports what the forwarding plane kept across the restart, not what this start's configuration predicts. The five conditions are under "The rule for F" in the Task. The evidence is the child's record, which is written only at a stop where a FIB writer that ran kept its routes, so it says what the stop left in the kernel. Its boot identity says that the same kernel still runs. The child's listing, taken before the first plugin tier, says which recorded prefixes were removed since. The record names the route table and the family of each prefix, so a missing prefix clears F for the families that use that table, in its network instance. A record without a prefix has nothing missing. When the kernel cannot be listed, every recorded prefix counts as missing. The Restart State bit is the child's.
- I1: the `bgp-graceful-restart-frr` NOTIFICATION phase.
- D12: a refresh that comes before Ze sent its End-of-RIB for a family is answered in full once that End-of-RIB is sent, for a request of the peer, `clear bgp rib out` and `request bgp reset peer-group soft out`. A request of the peer that comes before the peer-up event of its session is kept until that event. `clear bgp rib out-excluding-owner` is the exception: it fails that family at once, as today, and names it. The two other commands say which families they postponed.
- D16: the Forwarding State bit is decided per family, and code 64 and code 71 carry the same answer. The FIB writer that runs decides, also one that Ze loaded itself, and not a written `fib` block. The grant lasts for the longest sum of a Restart Time and a Long-Lived Stale Time.
- D17: `max-stale-time` limits how long Ze keeps a peer's long-lived stale routes, whatever the peer asked for.
- D18: a peer that is back within its Restart Time keeps its stale routes until its End-of-RIB, or until `end-of-rib-wait` ends, counted from the return.
- D19: the operator's `purge-stale` keeps the restart cycle that `bgp-gr` opened, so the later commands of `bgp-gr` are answered and no failure is reported. The engine ends a retention with its own hidden command, `purge-retained`.
- D22: the election for a client of `bgp-rr` or `bgp-rs` also counts a route that Ze retains from a restarting neighbor, in best-path order, and sends it under its retained lease. When the long-lived period starts for the route a client holds, an election runs for every such client without ADD-PATH, with or without LLGR. The resend that starts it, `readvertise` (D23), gets the answer *left to an election*, and `bgp-rib` goes on with the next route. No other resend gets that answer. A refresh announces each route that the export policy permits and withdraws a denied one. The EoRR of a ROUTE-REFRESH, of `clear bgp rib out` and of the peer-group soft reset waits for the prefixes that an election still owes. `clear bgp rib out-excluding-owner` offers such a prefix again for at most 30 seconds (phase 5i), then fails the family and sends no EoRR. A route whose filter gives no answer is neither sent nor withdrawn by a refresh when `on-error` is `reject`, as today. The refresh of that family then fails: Ze sends the other routes and no EoRR, names the destination, the family and the filter, and does not offer the route again by itself. Today `clear bgp rib out` and the peer-group soft reset send the EoRR there, and a ROUTE-REFRESH stops at that route.
- D23: the start of the long-lived period sends each stale route to a neighbor once, and sends no unchanged route, of another source or of Ze's own. `clear bgp rib out-excluding-owner` goes on past a route that failed. It already passes over a family the neighbor did not negotiate (repaired on 2026-12-29, outside the phases).
- D24: the engine queues an End-of-RIB to each plugin in the same order as today and no longer waits for each one. So the End-of-RIB removes the stale routes while another source's departure goes on.
- D25: a command of `bgp-rib` can declare that it runs after the events queued for the plugin. The commands that remove routes, begin their retention or read the sent rows declare it.
- D26: a Go plugin in its own process answers a filter question while it handles an event, as an internal one does.
- V2 changes no behavior.

## Existing Mechanisms (MANDATORY)

Every mechanism already in HEAD (including retired D1, D2, and already-fixed
journal items verified on 2026-11-26; the retired D3, D4 and D6 stand in the LLGR
egress child):

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Refresh kept and tried again after a refusal | `selectedDispatch.refreshStep`, `selectedDispatchRetry` (`internal/component/bgp/plugins/rib`) | The ordinary refresh keeps a refused refresh and tries again on a wake or once a second, until the session ends | Extends (D12): `RIBManager.replayLegacyRefresh`, `RIBManager.resendFamiliesBracketed` and `Reactor.ResendDirectAndConfiguredForPeer`, which each have their own answer path, also keep a refused refresh until the session ends. They try again at other moments (D12, points 2 and 3). Extends (D22): the entry of the two in `bgp-rib` also keeps the prefixes that an election still owes, and the EoRR waits for them. `RIBManager.resendExcludedSent` keeps nothing |
| Result of a peer-group reset per peer | `RIBManager.replayBound` (`internal/component/bgp/plugins/rib/rib_bound_replay.go`); `internal/component/bgp/plugins/cmd/peer/reset.go` | The RIB answers `skipped`, `queued`, `failed` or `replayed`. The command prints it, and turns a result it does not know into a failure | Extends (D12): `postponed`, with its reason, in the writer and in the reader |
| End-of-RIB check before a BoRR | `internal/component/bgp/reactor/selected_refresh_eor.go` `checkBoRRAllowedHeld`, `errBoRRBeforeEOR` | Refuses a BoRR for a family whose End-of-RIB this session has not sent | Keeps the check. Extends its answer: the refusal has a name on the plugin RPC, so a forked `bgp-rib` can tell it apart |
| What a forwarding plane says it preserves | `registry.Registration.PreservesForwardingState` (`internal/component/plugin/registry`) | One yes or no for the whole plane. Every registered plane is asked, and `fib-kernel` says no without its block | Extends (D16): the same registration also declares the families the plane keeps. Only the writers that the caller names are asked: at the start the ones that will run, at the stop the ones that run. And `fib-kernel` answers for its defaults without a block ("The writer that runs") |
| Which FIB writer runs for a configuration | `kernelFIBLoads`, `pluginsThatWillRun` (`internal/component/kernelcap/predicate.go`); `registry.JudgeDataPlaneWriter`; `appendDataPlaneWriterWithReason` (`internal/component/plugin/server/startup_autoload.go`) | The start adds the writer of the data plane when a route producer runs and no writer is chosen. `kernelFIBLoads` makes the same judgement from the configuration alone, for the kernel's writer only | Extends (D16, C-2): the logic of `kernelFIBLoads` moves to `internal/component/config/` and answers every writer, for `kernelcap`, for "The rule for F" (phase 5b) and for the check of `bgp-gr` (phase 5m) |
| Long-lived stale timer of a helper | `internal/component/bgp/plugins/gr/gr_state.go` `enterLLGRLocked` | Runs for the time the peer sent | Extends (D17): runs for the smaller of that time and `max-stale-time` |
| Restart Time timer and End-of-RIB of a helper | `internal/component/bgp/plugins/gr/gr_state.go` `onSessionReestablishedComplete`, `onEORReceivedComplete` | A return stops the plugin's own Restart Time timer. End-of-RIB removes what is still stale in the family | Extends (D18): a return also starts the `end-of-rib-wait` timer, whose end takes the same path as an End-of-RIB |
| Safety timer of the RIB | `internal/component/bgp/plugins/rib`: `autoExpireStale`, `grTimerMargin`, `markPhysicalSourceCommand`, `armPhysicalExpiryLocked` | Removes stale routes 5 seconds after the Restart Time, counted from the loss, also when the session is back | Extends (D18): `bgp-gr` moves the deadline at the return, through the source `mark-stale` command that exists. The operator's `mark-stale` is unchanged |
| Purge of stale routes | `internal/component/bgp/plugins/rib`: `purgeStaleCommand` (operator and engine), `removalPruneFamily` (source `purge-stale`), `physicalSourceKnownLocked` | The operator's command deletes the cycle with the last stale route, whoever opened it. The source command never deletes the cycle | Extends (D19): the operator's command deletes only a cycle that an operator opened (`peerGRState.source` is nil) |
| End of a retention by the engine | `internal/component/bgp/reactor/source_policy_reload.go` `runRetainedPurge`, `purgeStalePaths`; `ribevents.QueryRetainedCommand` | Announces the end to `bgp-gr`, then sends the operator's `purge-stale` | Extends (D19): sends the hidden `purge-retained`, registered as `query-retained` is. With no family it deletes the cycle. With a family it ends that family's deadline, and the cycle only when nothing else needs it (`endRetainedCycleLocked`) |
| Length of the restart grant | `internal/component/bgp/grmarker/grmarker.go` `RestartWindow`; `internal/component/bgp/config/register.go` `prepareGRMarker`, `reserveGRMarker` | The longest Restart Time of code 64. Zero arms no grant | Extends (D16): also reads code 71, and answers the largest sum for one family of one peer |
| D1 (retired): NOTIFICATION close forbids retention | `internal/component/bgp/reactor/peer_close.go::sessionCloseFor`; `pkg/plugin/rpc/enums.go::ReasonNotification`, `ReasonForbidsRetention`; `internal/component/bgp/plugins/gr/gr.go::handleStructuredState`, `handleStateEvent`; `standards/rfc/audit/rfc4724/RFC4724-4-2.json` (`weak`, then `enforced` in a second audit, both on 2026-12-28; the second landed in `d8c8a93e4c`) | Reactor emits `rpc.ReasonNotification` on sent or received NOTIFICATION; both GR state handlers enforce `ReasonForbidsRetention`, flushing routes instead of retaining. At the first audit six tagged units proved both polarities for a received NOTIFICATION, no tagged test sent one, and none ended a reconnected session while routes of an earlier restart were retained. V2 adds both (`d8c8a93e4c`). No single test goes from a NOTIFICATION Ze sends to deleted routes | Does not apply for code (already landed, and the auditor found no code that breaks the requirement). Extends the proof: the two unit proofs (V2, AC-26) and the NOTIFICATION phase of `bgp-graceful-restart-frr` |
| D2 (retired): per-family LLGR reconnect F-bit validation | `internal/component/bgp/plugins/gr/gr_state.go::onSessionReestablished`, `reconnectKeepsFamily`; `standards/rfc/audit/rfc9494/RFC9494-4.2-8.json` (`enforced`) | Captures `inLLGRPeriod` before timer updates and enforces Q-1 (AND of GR and LLGR F-bits for LLGR-period families; RFC 4724 alone for GR-period families). Seven tagged units prove all bullets and negative polarities | Does not apply (already landed and `enforced`) |
| Restarting Speaker bits | `internal/component/bgp/config/loader.go::readGRMarker`, `consumeGRMarker`; `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor`; `internal/component/plugin/registry/registry.go::ForwardingStatePreserved`; `internal/plugins/fib/kernel/register.go::preservesForwardingState` | R from the marker's window, F from this start's configuration alone, and one answer for every family | Extends (D11, D16): F follows "The rule for F" in the Task, per family. `ForwardingStatePreserved` stays one of its conditions. R is the child's (D14, D15) |
| Retained-routes record bound to the kernel boot (child spec, landed in `a8a273f431`) | `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding` (closed), Task items 1 and 2, Data Flow steps 1 and 4, AC-9 and AC-10; `docs/architecture/storage-backends.md`, Facts (`/proc/sys/kernel/random/boot_id`) | Written by BGP's restart preparation at every stop that opens a retention window while its running configuration preserves forwarding state, a header-only record when the Loc-RIB holds no BGP best (child AC-10); handed back once at the next start; decoded by the child's start hook, which hands the reactor the consumed grant, the record-valid fact and the recorded prefixes that the forwarding plane lost (child Data Flow step 4, AC-9) | Reuses (D11): the reactor reads the three. Nothing here reads the record or the boot identity again |
| Question about the routes the kernel still holds (child spec, landed in `a8a273f431`) | `registry.ForwardingStateHeld` and `fib-kernel`'s answer to it, child Data Flow and AC-16 | Asks every plane that preserves state, by route table and prefix, before the first plugin tier, and answers the missing prefixes. A listing that fails holds nothing | Extends (D16): the child asks and hands over the answer, and this spec adds no listing. The question goes only to the writers that run at the stop, and at the start to those that will run, one that Ze loaded itself included, so the child's stop also writes its record for such a router. The format of the record does not change |
| Election of a replacement route for a client | `recoveryEligibleLocked` (`internal/component/bgp/plugins/rib/rib_recovery.go`); `queueRecovery` (`internal/component/bgp/reactor/relay_recovery.go`) | Chooses the next route after a withdrawal. Refuses every route whose source is down, a retained one included | Extends (D22): a retained route is eligible, and is sent under a write token |
| Best-path order with the stale level | `compareBeforeMED` (`internal/component/bgp/plugins/rib/bestpath.go`), `storage.DepreferenceThreshold` | Level 1 is equal to fresh. Level 2 and above loses to everything below it | Uses as it is (D22) |
| Lease of `bgp-rib` on a received route | `sourceReceiptLease` (`internal/component/bgp/reactor/source_receipt.go`); `sourceLeases` (`internal/component/bgp/plugins/rib`) | `bgp-rib` holds a lease for every route it stores. Retained, the lease lets a replay or a reload send the route after its session ended. A purge revokes it and waits for the writes that are out | Extends (D22): an election sends under the same lease. No second kind of right is added |
| Owed prefixes and the recovery worker | `adjOutOwed`, `recoveryWorker` (`internal/component/bgp/reactor/recovery_owed.go`), `owesWithdrawal` (`session_ownership.go`) | A withdrawal or a contested announcement at a client leaves the prefix owed. One worker per client session asks `bgp-rib` and writes the answer | Extends (D22): one more trigger, a long-lived stale route that `readvertise` offers (phase 5i), and the decision to retain a source that an election left out |
| Cleanup of a selecting process that ended | `sourceGenerationCleanup` (`internal/component/bgp/reactor/register_source_lease.go`), `RetireSelectedOwner` (`selected_cleanup.go`) | Revokes the leases of the ended process and withdraws the outputs it selected. A copy that an election sent has no selection, so it stays at the client | Extends (D22): also withdraws the routes of ended sessions that were retained under its leases |
| Late projection of a recovery write | `projectRecoveryWriteLocked` (`internal/component/bgp/plugins/rib/rib_sent_lifecycle.go`) | Queues the removal that a purge could not send, because the client's copy was not recorded yet | Extends (D22): also when the route became long-lived stale in between |
| Export rules for long-lived stale routes | `llgr-egress` and the LLGR egress child's D21 record (`internal/component/bgp/plugins/gr`) | Mark, withhold, or send with NO_EXPORT and LOCAL_PREF 0. The election passes the stale level and tries the next route after a refusal | Uses as it is (D22) |
| Retained routes in a policy reload | `offersRetained`, `leavesRetained` (`internal/component/bgp/reactor/session_ownership.go`) | Keep a retained route away from an election | Replaces (D22) wherever an electing process receives the source. Stays where none does |
| Slots of a PATHS-LIMIT client | `pathsLimitHeldState`, `planPathsLimitElection` (`internal/component/bgp/reactor/session_paths_limit_elect.go`) | A path of an ended source keeps its slot, and no election moves it | Extends (D22): with a retained lease it is ranked like the others |
| Whole-family resend at the start of the long-lived period | `readvertiseLLGR` (`internal/component/bgp/plugins/gr/gr_consecutive.go`) | Asks `bgp-rib` for the whole family after the stale mark already sent the changed routes | Replaces (D23): asks for the routes of the one connection, to the neighbors that the mark does not reach, with the new `readvertise` command |
| Resend of one route, and the failure rule around it | `resendExcludedSent`, `resendExcludedKeyTransactional`, `executeReplayTransition` (`internal/component/bgp/plugins/rib`) | Offers each sent row in a transaction of its own. An offer that wrote nothing is tried up to eight times and then fails, and the first failure ends the resend | Extends (D22, D23): for `readvertise` alone, *left to an election* counts as done. For the operator's command, an owed prefix joins the retry that an overtaken route has: each second, at most 30 seconds (`ownerExcludedRetryDelay`). A failed route no longer stops the next one |
| Refresh that leaves out a route its filter did not judge | `Reactor.ResendDirectAndConfiguredForPeer`, `errRefreshUnanswered` (`internal/component/bgp/reactor`) | For a peer with `rib from disable`, Ze sends the other routes and no EoRR, and answers an error that says which filter to look for (`TestUnansweredRefreshStaysOpen`) | Extends (D22): the same rule for `RIBManager.replayLegacyRefresh` and `RIBManager.resendFamiliesBracketed`, with one wait of 5 seconds for each family, because each route there has its own question |
| Refusal by the export chain on a resend | `owesWithdrawal` (`session_ownership.go`), `isPolicyDenialWithdrawal` (`replay_transition.go`), both in `internal/component/bgp/reactor` | The withdrawal is written at once, and no election runs | Extends (D22, with D23): for `readvertise` alone, at stale level 2 and above and without ADD-PATH, it is left to an election. Every other resend is withdrawn at once, as today |
| Wait for a plugin's queued events before a command | `routeToProcessWithEvents`, `drainCommandEvents`, `ForwardToPluginAfterEvents` (`internal/component/plugin/dispatch/command.go`) | Waits only when the caller asks, and refuses the command for ever after one failed event | Extends (D25): also waits when the command declares it. An earlier failed event does not refuse a declared command |
| Facts a plugin declares about a command | `CommandDecl` (`pkg/plugin/rpc/types.go`), `RegisteredCommand` (`internal/component/plugin/dispatch/command_registry.go`), `sourceCommandDecls` (`rib_source_commands.go`) | The declared time limit is copied from the first to the second when the plugin starts | Extends (D25): one more optional fact takes the same path |
| Queue of events per plugin | `Process.Deliver` (`internal/component/plugin/process/delivery.go`) | One queue with one reader per plugin. It drops nothing. An UPDATE is queued without a wait | Reuses (D24): the End-of-RIB is queued the same way |
| Delivery of a session's start and end to the plugins | `deliverPeerState` (`internal/component/bgp/server/events.go`); `PeerUpReceipt` in `plugin.PeerInfo` (`internal/component/plugin/types_bgp.go`) | Delivers to one process after another and waits for each. At a start, `PeerUpReceipt` reports to the reactor. At an end the reactor learns nothing of a refusal, a failure or a timeout | Extends (D22): the `down` event carries a recorder of the same kind, for those three cases |
| Delivery of a received End-of-RIB | `onEORReceived` (`internal/component/bgp/server/events.go`); `handleEOREvent` (`internal/component/bgp/plugins/gr/gr.go`) | The worker that delivers the session's events waits until every plugin has handled it, the cleanup of `bgp-gr` included | Extends (D24): the event is queued to each plugin in the same order, and that worker does not wait |
| Requests that the SDK serves beside the event loop | `RegisterIndependentRequestHandler` (`pkg/plugin/rpc/mux_independent.go`); `startReadSnapshotWorker` (`pkg/plugin/sdk/sdk_read_snapshot.go`) | The reader of the connection hands a registered request to its own worker, before the queue of the event loop. Used by `runtime-inspect` and four other requests. `TestRuntimeInspectBypassesDeadlockedEventLoop` proves it with a loop that stands still | Extends (D26): filter questions take the same path |
| Callbacks that run on a worker after the event loop took them | `startAsyncCallbacks` (`pkg/plugin/sdk/sdk_async_callback.go`), used by `source-policy` | The loop takes the request and hands it to the worker, so every earlier callback was applied first | Does not apply (D26): the loop that must take the request is the one that stands still |
| Filter of an internal plugin | `CallFilterSlot` (`pkg/plugin/rpc/filter_slot.go`) | The engine calls it directly, beside the handlers | Uses as it is (D26) |
| Batches of filter questions | `filterBatcher` (`internal/component/plugin/ipc/filter_batch.go`) | One exchange in flight per plugin, up to 64 routes, 5 seconds each, separate from the event queue | Uses as it is (D26) |
| Sent events of UPDATEs | `RIBManager.noteSentApplied` (`internal/component/bgp/plugins/rib/rib_refresh_sent_order.go`), called where `bgp-rib` stores a sent UPDATE, internal and forked | The engine publishes each UPDATE it wrote, and `bgp-rib` keeps its record of sent routes from those events | Extends (D12, point 7): `bgp-rib` also keeps the ID of the last event it applied on each session, and a refresh reads its routes only after the event of the last UPDATE before its BoRR |
| Answer to a BoRR | `reactorAPIAdapter.SendBoundRefresh` (`internal/component/bgp/reactor/destination_marker.go`); `SelectRefresh` (`internal/component/bgp/reactor/selected_refresh.go`) | Says that the marker was written, or why not | Extends (D12, point 7): the answer to a BoRR names the last UPDATE before it, `last-update-id`. The one to the selecting owner leaves out that owner's own output |
| Refresh of a peer with `rib from disable` by command | `Reactor.ResendRIBFromDisabledPeersInInstance` (`internal/component/bgp/reactor/reactor_rib_refresh.go`), behind `clear bgp rib out` | Sends the direct and configured routes of such peers again. It looked only at the default network instance | Extends (AC-14 (p)): it looks at the network instance of the command |
| Retired journal fixes already in HEAD | `gr_state.go::onSessionDownPlan` (LLGR-only family retention; `RFC9494-4.2-1`/`4.2-2` `enforced`); `internal/component/bgp/format/decode.go::formatCapability` (`buf[2:]` header strip); `gr_capability.go::parseGRCapValue` (GR family tuples; `RFC4724-4-4` `enforced`); `adj_rib_in/rib_validation_config_test.go::TestLateReflectorClaimsExistingReplayOwner` (`NewBridgedConn`); `rib_source_mutation.go::retainPhysicalStateLocked` (`peerMeta` retention + `dispatchSourceAnswer`) | Each defect recorded in the earlier owned journal rows is already fixed in HEAD source | Does not apply for code; journal rows stay listed in `## Owned journal rows` and are verified and marked `fixed:` during closure Commit A |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a help string or a completion table elsewhere" | agrees | A forwarding plane declares the families it keeps in its own registration, so no BGP package names a plane or its families (D16) |
| `docs/architecture/api/architecture.md` | RIB Ownership | anchored to `reactor_api_forward.go` | "The engine is a minimal BGP speaker." | agrees | Stale routes and their timers stay in `bgp-gr` and `bgp-rib` (D17, D18, D19). The engine refuses an early BoRR and sets the bits of its own OPEN (D12, D16) |
| `docs/guide/graceful-restart.md` | Peer Restarts | `// Design:` of `gr/gr_filter.go`, `rib/rib_source_commands.go` | "The GR plugin uses the internal `request bgp rib source` commands, always with `owner <original-owner> connection <original-connection>` before the operation's arguments." | agrees | D18 sends the existing source `mark-stale` once more at the return, with the same grammar and the original owner and connection |
| `docs/guide/graceful-restart.md` | Fail-Safe | `// Design:` of `gr/gr_filter.go`; modified by this spec | "the GR plugin gives the RIB a new deadline for each family" | agrees | D18: the return moves the deadline of that timer to `end-of-rib-wait` plus 5 seconds, counted from the return. This spec changed the page |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | `// Design:` of `rib/rib_commands_community.go`; modified by this spec | "keeps its own Restart Time plus five seconds until the session is back." | agrees | D18: from the return the family keeps its stale routes for `end-of-rib-wait` plus 5 seconds. This spec changed the page |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | `// Design:` of `rib/rib_query_retained.go`; modified by this spec | "`peerGRState.source` says who opened a cycle, and so which purge ends it" | agrees | D19: an operator's purge ends only a cycle that an operator opened. This spec changed the page |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | `// Design:` of `internal/component/bgp/retention/ended.go`; modified by this spec | "The engine runs its hidden command `request bgp rib purge-retained` for the address." | agrees | D19: that command also ends the cycle. This spec changed the page |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D16, C-2) | "1: Ze loads the kernel FIB itself, so you need no block." | agrees | D16: without a `fib` block the writer that Ze loads itself decides, and a router that runs BGP alone keeps 0. This spec changed the page |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D16) | "It follows the same conditions, so a family listed in both capabilities has the same bit in both" | agrees | D16: the bit of code 71 follows "The rule for F", as the bit of code 64 does. This spec changed the page |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D16) | "and a first start sends 0 in both." | agrees | D16, as the row above. This spec changed the page |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D16, C-2) | "the payload already has the Forwarding State bit" | agrees | C-2: for a family under `forwarding-state-always`, `bgp-gr` writes the bit when it reads the configuration. Every other bit is written on the way to the OPEN. This spec changed the page |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D11, D16, C-2) | "Ze decides it for each family, and for each network instance on its own." | agrees | D11 and D16: the condition is judged per family. For a family under the setting the bit is 1 in every OPEN (C-2). This spec changed the page |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D11, D16, C-2) | "The bit is 1 only when all of these hold:" | agrees | "The rule for F" reads the grant, the record, the plane and the running deferral (D11, D16). This spec changed the page |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D16, C-2) | "In both cases the Forwarding State bit of a family under `forwarding-state-always` is still set." | agrees | C-2: the setting decides also when the marker cannot be read. This spec changed the page |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | modified by this spec (D17) | "The smaller of this and the time the peer sent sets Ze's timer" | agrees | D17: the smaller of the received value and `max-stale-time` governs the timers. This spec changed the page |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | modified by this spec (D17) | "The LLST expiry uses the time in the **remote peer's received OPEN**, up to `max-stale-time`" | agrees | D17: Ze's own `stale-time` still plays no part. This spec changed the page |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | modified by this spec (D17) | "or plus `max-stale-time` when that is smaller." | agrees | D17: the deadline of each family uses the lowered time. This spec changed the page |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | modified by this spec (D17) | "for each family whose Long-Lived Stale Time is nonzero (the time the peer sent, or `max-stale-time` when that is smaller)" | agrees | D17: with `max-stale-time 0` the family has no long-lived period, whatever the peer sent. This spec changed the page |
| `docs/guide/graceful-restart.md` | Peer Restarts | modified by this spec (D17) | "plus exchanged LLGR families whose stale time is nonzero, after `max-stale-time` limited it" | agrees | D17, as the row above: the lowered time decides. This spec changed the page |
| `docs/guide/graceful-restart.md` | Special Case: Skip GR | modified by this spec (D17) | "its LLST is nonzero after `max-stale-time` limited it" | agrees | D17, as the row above. This spec changed the page |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | modified by this spec (D17) | "(`max-stale-time` at most)" | agrees | D17: the retention ends at the lowered time, so an idle member of a dynamic group can be removed before the time its neighbor sent. This spec changed the page |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | modified by this spec (D17) | "Ze keeps them for one day at most, unless you set" | agrees | D17: one day is the default of `max-stale-time`, and 194 days stays the largest value |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | modified by this spec (D23) | "Each LLGR entry sends again only the routes of the peer that enters it." | agrees | D23: the start of a long-lived period sends the marked routes of one connection, through `readvertise`. This spec changed the page |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | modified by this spec (D18) | "A neighbor that runs Ze keeps them for its [`end-of-rib-wait`](graceful-restart.md#limit-the-wait-for-end-of-rib), 360 seconds by default." | agrees | D18: once the session is back, `end-of-rib-wait` limits the stale routes. This spec changed the page |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | modified by this spec (D18) | "That time counts from the return of the session, so the length of the restart plays no part." | agrees | D18, as the row above: `max-delay` alone must stay below `end-of-rib-wait`. This spec changed the page |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | modified by this spec (D12) | "Ze sends no UPDATE and no End-of-RIB marker until the hold ends, with one exception." | agrees | D12: the exception is the answer to a refresh of a peer with `rib from disable`, on a session without graceful restart or enhanced route refresh. The behavior is as before, and this spec made the page state it |
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | modified by this spec (D12) | "The configured routes of that peer then leave during the hold, although the first routes and the End-of-RIB still wait." | agrees | D12, as the row above. This spec changed the page |
| `docs/architecture/update-building.md` | Facts | fact the design rests on (D12) | "For a peer whose compiled bus filter sets `rib from disable`, `Session.handleRouteRefresh` answers a normal ROUTE-REFRESH directly through `Reactor.ResendDirectAndConfiguredForPeer`, and `clear bgp rib out` reaches the same helper via `ResendRIBFromDisabledPeers`. When Enhanced Route Refresh is negotiated, the reactor brackets configured static, default-originate, and standing direct routes with BoRR and EoRR via `Session.sendEngineRefreshMarker` under the engine-owned `engineRefreshHolder`, which no plugin can overwrite or close. For all other peers, `bgp-rib` still answers via `SelectRefresh` or `SendBoundRefresh`." | agrees | D12 adds the postponed answer to that path and leaves it where no BoRR is refused |
| `docs/guide/configuration.md` | Dummy FIB Backend (`fib dummy`) | modified by this spec (C-2) | "The BGP Graceful Restart Forwarding State bit is clear, except for an address family under" | agrees | C-2: a route reflector with `fib dummy` is the router that `forwarding-state-always` is for. This spec changed the page |
| `features/fib-dummy.md` | Description | modified by this spec (C-2) | "except for a family under `graceful-restart forwarding-state-always`" | agrees | C-2, as the row above. This spec changed the page |
| `docs/architecture/config/yang-config-design.md` | 12. Structure, Toggles, Defaults and Layout | the shape of a new setting (D16, C-2) | "A two-value on/off is not `enumeration { enum enable; enum disable; }`." | agrees | `forwarding-state-always` is a list of families. A family is in it or not, so no on/off value is needed |
| `docs/architecture/cli/command-verbs.md` | The verb classes | anchored to `reactor/policy_dryrun.go` | - | silent | This page defines the CLI command verb taxonomy; this spec adds no verb and renames no command. The hidden `request bgp rib purge-retained` (D19) stands under the existing verb `request`, beside `purge-stale` |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | `// Design:` of `internal/le/interoplab/bgp/register_llgr.go`; modified by this spec | "A scenario directory carries only declarative inputs its runner reads: `ze.conf` plus the peer configuration and argument files that topology needs. Assertions never live there. They are typed Go checkers under `internal/le/interoplab/`" | agrees | The four `bgp-gr-*` scenarios carry only the configurations of Ze and of FRR or BIRD. Their typed Go checkers, and the NOTIFICATION phase of the existing one, are in `internal/le/interoplab/bgp/`, and `interop.md` is updated with them |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | This spec adds no new automatic filter insertion and preserves inline `# implied:` display for existing `bgp-gr:llgr-ingress` and `bgp-gr:llgr-egress` insertions |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | `bgp-gr` and `bgp-rib` keep their registered declarations of events |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | No participant bus routing or `send > to` compilation logic is altered by this spec |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | No participant `receive > from` enforcement is altered by this spec |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | No bus allow-list compilation or enforcement is altered by this spec |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | This spec touches no bus-filter compilation or commit validation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | No exclusive-role rule or bus arbitration is introduced |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | No bus effective-filter display behavior is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | This spec adds no feature of one plane. Each plane declares the families it keeps (D16) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | This spec introduces no data-plane backend mismatch or validation path divergence |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | This spec touches no firewall or VPP configuration or verifier |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | This spec introduces no data-plane selector or backend naming |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | This spec does not touch egress next-hop rewriting or session next-hop config |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | `policychain.Sets` next-hop intent and its authoring forms remain untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Built-in `next-hop:*` engine steps are untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Changes no export chain and no raw override |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Next-hop handling on import and export chains is untouched by this spec |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Trailing `next-hop:auto` scoping on forwarded vs originated routes is untouched by this spec |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | `bgp-gr`'s `llgr-ingress` and `llgr-egress` remain declared `FilterInsertions` published through the existing `filterapi.ImpliedFilter` seam |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | BGP is an essential service, so the row of 2026-11-29 below takes it out of this rule. This spec adds refusals of the configuration text: the ranges of `max-stale-time` and `end-of-rib-wait`, which the schema checks, and the two refusals of `forwarding-state-always` (C-2), which `bgp-gr` makes. The two rows of 2026-12-24 below say what a start does with each |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | This spec introduces no kernel/VPP backend mismatch |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`, both carrying keyed `list family` (`restart-time` inside `short-lived`; mandatory `stale-time` per family inside `long-lived`), with legacy `long-lived-stale-time`, top-level `restart-time`, and `family { name [...] }` removed" | agrees | `max-stale-time` (D17) stands beside `stale-time` in the family entry of `long-lived`. `end-of-rib-wait` (D18) stands beside the two containers, because it limits the routes of a neighbor whichever of them the operator writes, and it brings back none of the removed statements. `forwarding-state-always` (D16, C-2) also stands beside them, because it acts on both capabilities. It is no third list of families to offer: it changes one bit of the families the two lists offer. A peer with `long-lived` alone still sends code 64 as `0000`, which this decision rests on: the guide gains the cost of that form and the form that avoids it (D16) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | This spec adds no selector words. Two paths are new, both hidden. `request bgp rib purge-retained` (D19) names an action and takes the peer, as `purge-stale` does. `request bgp rib source readvertise` (D23) names an action and takes the words of the six other source commands |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer." | agrees | This spec adds or modifies no pipe operation or override |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | D16 only gives the marker a later expiry. It is reserved and published at the same points as today, and a failure is reported as today. A peer whose only time is a Long-Lived Stale Time now needs a marker too, so storage is reserved for it in the same way |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Touches no command output layout |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Touches no `show bgp` view or pipe declaration |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | Registers no view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | Changes the grammar of no existing command; `clear bgp rib out` takes the words it takes today. The hidden `purge-retained` (D19) declares its three arguments: the peer, an optional family and an optional level |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | Adds no `\| limit` key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | Touches no `\| limit family` key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | Registers no view. `purge-retained` (D19) is an action under `request bgp rib` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | Renames no command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | The two new child commands, `purge-retained` (D19) under `request bgp rib` and `readvertise` (D23) under `request bgp rib source`, stand where no configured object is named |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form" | agrees | Touches no word typed after a RIB command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | Changes no `\| limit` or `\| where` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | Touches no peer view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | Changes no peer row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Changes no summary |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | Changes no state cell |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | Changes no history row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "every displayed CLI table heading is plain English" | agrees | The postponed families in the answer of `clear bgp rib out` (D12) get a lowercase, hyphenated, plain English key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "the default key is `name`" | agrees | Changes no selector of `show bgp peer`. For peers with `rib from disable`, `clear bgp rib out` matched an address only. It now takes every form that the command takes for the other peers, a name or an AS too, in the network instance of the command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | Changes no selector of `show bgp peer`. For peers with `rib from disable`, `clear bgp rib out` matched an address only. It now takes every form that the command takes for the other peers, a name or an AS too, in the network instance of the command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | Changes no selector of `show bgp peer`. For peers with `rib from disable`, `clear bgp rib out` matched an address only. It now takes every form that the command takes for the other peers, a name or an AS too, in the network instance of the command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | Changes no selector of `show bgp peer`. For peers with `rib from disable`, `clear bgp rib out` matched an address only. It now takes every form that the command takes for the other peers, a name or an AS too, in the network instance of the command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | Touches no named commit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Touches no editing session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | Touches no editing session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Touches no permission |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Touches no editing session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Adds no editor command |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Touches no WireGuard setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Adds no leaf that takes an address |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "that names an empty address group is refused at commit, and the refusal carries the fix" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Touches no address list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Touches no address list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | Adds no named definition |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "is refused even beside usable literals or groups" | agrees | Touches no firewall match |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | Touches no management access |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Prunes nothing |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | Touches no IPsec policy |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add" | agrees | Touches no policy group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | `max-stale-time` (D17) and `stale-time` have the same range, so both use one shared type. No other leaf means what `end-of-rib-wait` (D18) means |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for IS-IS and OSPF key references" | agrees | Touches neither name |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address of its packets" | agrees | Contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "is set on each server, not once for the service" | agrees | Contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server." | agrees | Contacts no outside service, and no new default names one |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | Touches no IPsec peer |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Adds no completion of servers |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | Adds no `request interface` command |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | `bgp-gr` and `bgp-rib` are BGP plugins, so they hold the boot; this spec adds no start-time exclusion and changes no `HoldsBoot` declaration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Touches no plugin boot-failure handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor publishes a read-only peer list, an atomic pointer to an immutable slice of its peers" | agrees | Adds and removes no peer |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Changes no reporting of a peer definition. The two refusals of C-2 are not of this kind: the peer is complete and its families decode. They stand in `refuseUncarriedGRSections`, beside the refusals of the two family lists. At a start `bgp-gr` runs it when it receives its configuration, so a refusal is a plugin that fails while it starts, and the last sentence of the decision of 2026-12-24 below governs it. The start does not refuse the configuration text, and Ze runs no earlier configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Changes no re-establishment rule. A changed `max-stale-time` applies the next time the session goes down (AC-13) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no `locrib`, `sysrib` or MPLS path; D7, which does, is the child's |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no gNMI listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Adds no RIB or distribution setting on a peer. Of the three new settings, two limit how long stale routes stay (D17, D18), and `forwarding-state-always` sets a bit of the OPEN (C-2) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Touches no plugin boot-failure policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Adds no process grant |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Adds no refusal class and changes no record. From phase 5h an election also refuses a route whose export filter gives no answer (D22), and it is counted in the class that exists for a filter that failed. A postponed answer (D12) refuses nothing: it is sent whole later |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The tests assert the order of BoRR, routes and EoRR (AC-14), never an order between prefixes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Touches no next-hop resolution |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no ExaBGP api-flow scenario; the graceful-restart scenarios have their own checkers |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN helper scenario |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the stored sent receipt and no replay marker: the RIB applies its sent event, and the final writer sets the path's revision to the rebuild's own receipt while it keeps the owner. A replay (the resend of `clear bgp rib out`, the answer to a ROUTE-REFRESH, the Configured phase of the selected refresh) of a route its current export policy still permits keeps the owner and the revision; when the current export policy denies a held route, the replay withdraws it and ends its sent receipt, and a later replay that the policy permits advertises it again under a fresh receipt so its revision advances, with the owner that authorized the restore (the same source while the output cut recorded with the withdrawal still holds, or, after the cut moved, the current owner through its own fresh offer). Thomas chose that the rebuild advances the revision (answered "a", voice-transcribed)" | agrees | The three replays that the row names keep its rule at every stale level: a permitted route is announced, and a denied one is withdrawn. D22 leaves only `readvertise` (D23) to an election, a new command that is none of the three. An EoRR that waits for an election changes no route of the row. D12 touches no condition-flip rebuild, and an answer it keeps is dropped with its session (AC-14 (f)) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | This spec adds no new engine operation; the existing request for a refresh marker gains a named refusal and `last-update-id` in its answer (D12), and a replay gains a named value in its offer and a named outcome in its answer (D22) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | D22 reads how each delivery of a session's end finished, and changes no queue, no order and no delivery. D24 puts the End-of-RIB in the queue that each plugin has, which drops nothing. Every End-of-RIB of a session is in that queue before the end of the session. D25 adds a wait on the same queue and removes no event from it. D26 can drop a filter question when 16 already wait. That is a request with a time limit and an `on-error`, not a subscribed event, and events stay in their own queue |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | Changes no install path and no package layout |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Changes neither the launcher nor the choice of a version |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Changes no service unit |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | Installs and removes no version |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | Adds and renames no version command |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | Adds no installer and no release artifact |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | Needs no new privilege. The recorder of D22 stays in the engine's memory |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Ships no VPP file. The decision in the next row supersedes this one |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-30 | "VPP is supported in the first release alongside the Linux kernel dataplane" | agrees | What this spec does for `fib-vpp` is release work: `ze doctor` sees a router that forwards through VPP, and F stays clear there (D16, C-2). The check of what VPP kept has a release spec of its own ("Work Not Done") |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The sweep | `// Design:` of `fib/vpp/routesource.go`; modified by this spec (D16) | "VPP keeps its FIB when Ze stops, and `fib-vpp` does not flush on stop, so the routes a previous writer installed keep forwarding after a restart." | agrees | D16 rests on it: VPP can hold the routes, and Ze does not check them, so F stays clear. This spec adds to the page that it is about a VPP in its systemd unit, and that a VPP that Ze spawned is killed with Ze |
| `docs/architecture/fib/README.md` | The routes the kernel still holds | modified by this spec (D16) | "Nothing compares what VPP holds with what Ze installed, so Ze claims nothing." | agrees | D16: a family counts only when every running writer that declares it claims to keep it. This spec changed the page |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "We will not wait for peers to have sent us EOR for sending ours." | agrees | No End-of-RIB of Ze waits for a neighbor or a process through this spec. D12 makes a refresh wait for Ze's own End-of-RIB, D18 and D24 handle the End-of-RIB that a neighbor sends. After a restart of Ze its End-of-RIB leaves after the route selection, which waits for the neighbors (RFC 4724 Section 4.1). The child builds that wait, and the row's "It forbids" cell leaves it alone. This spec only reads whether it runs (D11, D16) |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Adds no drift sweep, and its three settings are in the module of `bgp-gr` |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Changes no drift check. The question that D11 reads, whether the kernel still holds the recorded routes, is asked once at the start and is not one |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | Registers no drift subsystem |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | modified by this spec (D16) | "because Ze does not check which routes VPP kept." | agrees | D16: the bit is 0 wherever `fib-vpp` runs, for this reason. This spec changed the page |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Loads no kernel module and changes no pre-step of the service |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | Adds no `limit` key and changes no completion. The hidden `request bgp rib purge-retained` (D19) has no such key |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "claims every discovered device by default, including the ones another program owns" | agrees | Touches no `ze init` and no device discovery |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "takes only an explicit answer" | agrees | Asks the operator nothing and changes no prompt |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "MTU, MAC address, and interface/IP migration are declarative through configuration editing and" | agrees | Adds no interface command and no interface RPC |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | Changes no listener and no credential check |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Touches no fleet device and no alarm timer. The timers here belong to BGP sessions |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an explicit disposition" | agrees | Touches no policy route rule |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert is done" | agrees | Touches no policy route rule and no order of rules |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on, one or several" | agrees | D26 changes the filter dispatch of the SDK, not the configuration transaction this page is anchored to. Touches no listener |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | The new fixtures are BGP plugins. Touches no looking glass |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | Touches no certificate |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | Touches no certificate and no start rule |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | Touches no looking glass |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | decision of 2026-12-21 | "A requirement the kernel or a library meets for Ze counts as proven once a positive test shows that behavior" | agrees | The requirements this spec proves are met by Ze's own code, so each one keeps its recorded break |
| `docs/contributing/rfc-conformance-gates.md` | Design decisions | decision of 2026-12-21 | "A commit whose shipped Go code starts to follow an RFC that no profile lists waits" | agrees | The code follows RFC 4724, RFC 7313, RFC 2918 and RFC 9494, which the shipped code already cites |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "it warns and still starts VPP" | agrees | Touches no VPP start |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | Touches no container |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "proposes a larger cap first" | agrees | Touches no container |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | decision of 2026-12-24 | "The rate of a subscriber has one setting for every backend" | agrees | Touches no subscriber setting |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | decision of 2026-12-30 | "Subscriber shaping is configured as named policies under" | agrees | Touches no subscriber setting |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | Design decisions | decision of 2026-12-30 | "select a named subscriber rate policy via multi-valued" | agrees | Touches no RADIUS attribute and no subscriber rate |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | The tests run through `le` and choose no directory of their own |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-07 | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry" | agrees | Touches no cache |
| `docs/contributing/running-commands.md` | Design decisions | decision of 2026-12-21 | "is 40G by default, replacing 20G" | agrees | Touches no cache |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | Touches no release name |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Touches no release name |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "a live VPP that Ze cannot adopt is killed and restarted" | agrees | Touches no PPPoE session and no VPP |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "retained owners are read back by exact identity over the new connection of the same pidfd-proven process, and cleaned there" | agrees | Touches no PPPoE session and no VPP. The retained owners here are BGP neighbors |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process" | agrees | Touches no PPPoE session and no VPP |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "resolves on the VPP lifecycle's two recovery forms" | agrees | Touches no PPPoE session and no VPP |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "E-1 (unknown-outcome PPPoE session creation during a Form 1 reconnect)" | agrees | Touches no PPPoE session and no VPP |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "C-1 (configured subscriber rate for PPPoE on VPP and kernel)" | agrees | Touches no subscriber rate. C-1 of this spec is another choice with the same label, the default of `max-stale-time` |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only" | agrees | Touches no update |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | This spec declares the address families of `fib-vpp` (D16), and `ze doctor` reads one test configuration that names VPP. It starts, stops and programs no VPP. "Touches no VPP" in each row of this page below means that |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted." | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration use the same time" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | Touches no VPP and no BGP hold timer |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "is reported under `doctor-vpp-outside-unit` and used while it works" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze's own VPP build is always shipped with Ze" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Touches no package |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP: no package, tarball or appliance image of the first release holds Ze's VPP, and no first-release page presents VPP as a supported data plane. The rows of this section about Ze's own VPP build, the port of its patches to v26.06 and the appliance image carrying it apply from the first release that ships VPP. In Thomas's words (voice-transcribed): "VPP is for post-release", "yes we do not have the time to complete VPP before the release"" | departs | Thomas's decision of 2026-12-30 in `docs/architecture/cli/plugin-modes.md` supersedes it: "VPP is supported in the first release alongside the Linux kernel dataplane". This spec does release work for VPP: D16 and C-2 cover `fib-vpp`, and a release spec owns the check of the routes that VPP kept |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | Touches no package |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "Ze detects how to start VPP, and no configuration setting chooses it" | agrees | Touches no VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "When a new Ze finds the VPP that an older Ze release started" | agrees | Touches no VPP |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | This spec does not touch FlowSpec MP_REACH next-hop emission or `flowspec-redirect-next-hop` |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | `bgp-graceful-restart-frr` and the four `bgp-gr-*` scenarios require no unrelated kernel capability |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode, never its run loop" | agrees | The families a plane keeps (D16) are a plain value of its registration, readable without a run loop |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Adds three leaves, `max-stale-time` (D17), `end-of-rib-wait` (D18) and the leaf-list `forwarding-state-always` (D16, C-2), and changes no printer. The existing one prints them as it prints every leaf and leaf-list |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no grouped list and no printer form |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Adds no validation hint |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Touches no list keying, parser refusal or `inactive:` handling |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | `max-stale-time` (D17), `end-of-rib-wait` (D18) and `forwarding-state-always` (D16, C-2) change `bgp-gr`'s own module, so its hash changes and the schema is compiled again |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | Puts no generated YANG file into Git |
| `standards/rfc/short/rfc9494.md` | Compliance Checklist | governing standard of `internal/component/bgp/plugins/gr` | "[RFC9494-4.2-12] [MAY] The value of a Long-Lived Stale Time in the capability received from a neighbor MAY be reduced by local configuration." | agrees | D17 reduces the received value to `max-stale-time` |
| `standards/rfc/short/rfc7313.md` | Compliance Checklist | governing standard of `internal/component/bgp/reactor` and `internal/component/bgp/plugins/rib` | "[RFC7313-4-6] [MUST NOT] For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor." | agrees | D12 postpones the whole answer to a refresh, not its BoRR alone |
| `standards/rfc/full/rfc4724.txt` | 3. Graceful Restart Capability | definition the design rests on (D11, D16); no requirement id, because it has no level | "indicate whether the forwarding state for routes that were advertised with the given AFI and SAFI has indeed been preserved during the previous BGP restart." | agrees | So F is judged for each family, on evidence of the last restart and not on this start's configuration. FlowSpec and EVPN have no forwarding state that Ze keeps |
| `standards/rfc/full/rfc4724.txt` | 3. Graceful Restart Capability | definition the design rests on (D16) | "In that case, the value of the "Restart Time" field advertised by the sender is irrelevant." | agrees | A peer with `long-lived` alone sends code 64 as `0000`. The family then counts with a Restart Time of zero in the window |
| `standards/rfc/full/rfc4724.txt` | 4. Operation | governing standard of `internal/component/bgp/plugins/gr` (V2) | "the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message." | agrees | Ze retains nothing after a NOTIFICATION. V2 adds the two proofs that were missing |
| `standards/rfc/full/rfc4724.txt` | 4.1. Procedures for the Restarting Speaker | governing standard of `internal/component/bgp/reactor` (D11, D16, C-2) | "Unless allowed via configuration, the "Forwarding State" bit for an address family in the capability can be set only if the forwarding state has indeed been preserved for that address family during the restart." | agrees | "The rule for F" is the second half, and `forwarding-state-always` the first |
| `standards/rfc/full/rfc4724.txt` | 4.1. Procedures for the Restarting Speaker | governing standard of `internal/component/bgp/reactor` (D16, D18) | "it MUST defer route selection for an address family until it either (a) receives the End-of-RIB marker from all its peers" | agrees | F ends with that deferral, because the routes nobody sent again are removed then. A neighbor that defers is why D18 waits longer than the Restart Time |
| `standards/rfc/full/rfc4724.txt` | 4.2. Procedures for the Receiving Speaker | governing standard of `internal/component/bgp/plugins/gr` (D18) | "If the session does not get re-established within the "Restart Time" that the peer advertised previously, the Receiving Speaker MUST delete all the stale routes from the peer that it is retaining." | agrees | D18 changes nothing before the return |
| `standards/rfc/full/rfc4724.txt` | 4.2. Procedures for the Receiving Speaker | governing standard of `internal/component/bgp/plugins/gr` and of the helpers of Ze (D16) | "if a specific address family is not included in the newly received Graceful Restart Capability" | agrees | So a helper drops the long-lived routes of a Ze with `long-lived` alone at the return. The guide says so |
| `standards/rfc/full/rfc4724.txt` | 4.2. Procedures for the Receiving Speaker | governing standard of `internal/component/bgp/plugins/rib` (D22) | "The router MUST NOT differentiate between stale and other routing information during forwarding." | agrees | D22 ranks a route retained in the Restart Time as an equal of a fresh one |
| `standards/rfc/full/rfc4724.txt` | 4.2. Procedures for the Receiving Speaker | governing standard of `internal/component/bgp/plugins/rib` (D24, D25) | "it MUST immediately remove any routes from the peer that are still marked as stale for that address family." | agrees | D24 ends the circle that delays this removal. D25 makes it follow the UPDATEs that came before the End-of-RIB |
| `standards/rfc/full/rfc4724.txt` | 4.2. Procedures for the Receiving Speaker | governing standard of `internal/component/bgp/plugins/gr` (D18, C-3) | "To put an upper bound on the amount of time a router retains the stale routes, an implementation MAY support a (configurable) timer that imposes this upper bound." | agrees | `end-of-rib-wait` is that timer |
| `standards/rfc/full/rfc8538.txt` | 4.1. Rules for the Receiving Speaker | suggestion that C-3 weighs. Ze does not implement this RFC | "A suggested default value for the stale timer is 180 seconds." | agrees | It is a suggestion and binds nobody. C-3 takes 360 seconds, because a restarted BIRD can wait 240 seconds before it advertises |
| `standards/rfc/full/rfc8538.txt` | 4.1. Rules for the Receiving Speaker | rule that C-3 weighs. Ze does not implement this RFC | "An implementation MAY provide the option to disable the timer (i.e., to provide an infinite retention time) but MUST NOT do so by default." | agrees | `end-of-rib-wait` has a default and no value for "off", so nothing has to change when Ze implements the RFC |
| `standards/rfc/full/rfc9494.txt` | 3.1. Long-Lived Graceful Restart Capability | definition the design rests on (D16) | "When set (value 1), the bit indicates that the state has been preserved." | agrees | F of code 71 follows "The rule for F", as F of code 64 does |
| `standards/rfc/full/rfc9494.txt` | 3.1. Long-Lived Graceful Restart Capability | definition the design rests on (D17, C-1) | "Because the potential use cases for this extension vary widely, there is no suggested default value for the LLST." | agrees | So the default of `max-stale-time`, one day, is a choice of Ze (C-1) |
| `standards/rfc/full/rfc9494.txt` | 4.1. Use of the Graceful Restart Capability | definition the design rests on (D16) | "the conventional GR phase can be skipped by omitting all AFIs/SAFIs from the GR Capability, advertising a Restart Time of zero, or both." | agrees | Both forms that the guide compares skip that phase |
| `standards/rfc/full/rfc9494.txt` | 4.2. Session Resets | governing standard of `internal/component/bgp/plugins/gr` (D16) | "The interval for which they are retained is limited by the sum of the Restart Time in the received Graceful Restart Capability and the Long-Lived Stale Time in the received Long-Lived Graceful Restart Capability." | agrees | The window in which Ze may claim F becomes the largest such sum that Ze advertised |
| `standards/rfc/full/rfc9494.txt` | 4.2. Session Resets | governing standard of `internal/component/bgp/plugins/gr` (D16) | "the GR Restart Time shall be deemed zero for those AFIs/SAFIs that are not listed." | agrees | Ze as the helper starts the long-lived period of such a family at the loss (`onSessionDownPlan`), and the window counts it so |
| `standards/rfc/full/rfc9494.txt` | 4.2. Session Resets | governing standard of `internal/component/bgp/plugins/gr` (D17) | "The timers received in the Long-Lived Graceful Restart Capability SHOULD be modifiable by local configuration, which may impose an upper bound, a lower bound, or both on their respective values." | agrees | `max-stale-time` is the upper bound |
| `standards/rfc/full/rfc9494.txt` | 4.2. Session Resets | governing standard of `internal/component/bgp/plugins/gr` (D18) | "However, the timer continues to run once the session has re-established." | agrees | D18 leaves a family in its long-lived period to its own timer |
| `standards/rfc/full/rfc9494.txt` | 4.2. Session Resets | governing standard of `internal/component/bgp/plugins/rib` (D23) | "the routes would need to be readvertised in order to disseminate the modified community." | agrees | `readvertise` sends the marked routes, and no others |
| `standards/rfc/full/rfc9494.txt` | 4.3. Processing LLGR_STALE Routes | governing standard of `internal/component/bgp/plugins/gr` (D22, D23) | "The route SHOULD NOT be advertised to any neighbor from which the Long-Lived Graceful Restart Capability has not been received." | agrees | Such a client ends without the route. It keeps the old one, unmarked, until its election has run, and the RFC gives no time for the withdrawal (R-46) |
| `standards/rfc/full/rfc9494.txt` | 4.4. Route Selection | governing standard of `internal/component/bgp/plugins/rib` (D22) | "A least preferred route MUST be treated as less preferred than any other route that is not also least preferred." | agrees | D22 ranks a long-lived stale route after every route below stale level 2 |
| `standards/rfc/full/rfc9494.txt` | 5. Deployment Considerations | advice the design rests on (D16, C-2); no requirement id, because it has no level | "for control-plane-only entities, such as dedicated route reflectors that do not participate in the forwarding plane, it makes sense to always set the F bit." | agrees | `forwarding-state-always` is for such a router |
| `standards/rfc/full/rfc9494.txt` | 5. Deployment Considerations | advice the design rests on (D16, C-2) | "if loss of state on the restarting router can reasonably be expected to cause a forwarding loop or persistent packet loss, the F bit should be set scrupulously according to whether state has been retained." | agrees | It is the default. An operator who sets `forwarding-state-always` on a router that forwards departs from it, so the guide and `ze doctor` warn |
| `standards/rfc/full/rfc9494.txt` | 5. Deployment Considerations | advice the design rests on (D16) | "If the LLGR F bit is set, the corresponding GR F bit should also be set, since to do otherwise would cause the state to be cleared on the Receiving Router per the normal rules of GR, violating the intent of the set LLGR bit." | agrees | A family has one answer for both capabilities, and one setting drives both |
| `standards/rfc/full/rfc7313.txt` | 4. Operation | governing standard of `internal/component/bgp/plugins/rib` (D12, D22) | "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message." | departs | The EoRR waits for a prefix that an election owes, and does not leave when a route could not be sent again. After the process of `bgp-rib` was started again on a running session, Ze cannot tell whether the table is complete. See `### Documents departed from` |
| `standards/rfc/full/rfc7313.txt` | 4. Operation | governing standard of the receiver (D22) | "An implementation MAY impose a locally configurable upper bound on how long it would retain any stale routes." | agrees | The limit on a refresh without its EoRR is the neighbor's. Ze sets none of its own |
| `standards/rfc/full/rfc2918.txt` | 4. Operation | governing standard of `internal/component/bgp/reactor` and `internal/component/bgp/plugins/rib` (D12) | "the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy." | agrees | A request before the End-of-RIB is postponed and not dropped. A peer with `rib from disable` gets its configured and direct routes, which are its whole Adj-RIB-Out |
| `standards/rfc/full/rfc4271.txt` | 5. Path Attributes | governing standard of `internal/component/bgp/plugins/rib` (D23) | "The sender of an UPDATE message SHOULD order path attributes within the UPDATE message in ascending order of attribute type." | agrees | The mark puts a new COMMUNITIES attribute before the first one with a higher type code |
| `standards/rfc/full/rfc4271.txt` | 9.2. Update-Send Process | governing standard of `internal/component/bgp/plugins/rib` (D23) | "A BGP speaker SHOULD NOT advertise a given feasible BGP route from its Adj-RIB-Out if it would produce an UPDATE message containing the same BGP route as was previously advertised." | agrees | The start of a long-lived period no longer sends unchanged routes. A client that connects during the mark can get a stale route twice (R-44) |
| `standards/rfc/full/rfc4271.txt` | 9.2. Update-Send Process | governing standard of `internal/component/bgp/reactor` (D22) | "All newly installed routes and all newly unfeasible routes for which there is no replacement route SHALL be advertised to its peers by means of an UPDATE message." | agrees | A retained route is a replacement, so the client gets it in place of a withdrawal |
| `standards/rfc/full/rfc4271.txt` | 9.2.1.1. Frequency of Route Advertisement | rule that D22 weighs | "Two UPDATE messages sent by a BGP speaker to a peer that advertise feasible routes and/or withdrawal of unfeasible routes to some common set of destinations MUST be separated by at least MinRouteAdvertisementIntervalTimer." | departs | Ze has no such timer for any change of route today, and this spec adds none. Where D22 sends a withdrawal and then a route, it adds one more pair that is not spaced. `standards/rfc/short/rfc4271.md` records the missing timer as the gap of `RFC4271-9.2.1.1-2` |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D22) | "When a prefix has a stale route retained from a restarting source and its other source withdraws, FRR 10.7.1 and BIRD 3.4.1 select the retained route and advertise it to the client. The client gets no withdrawal, provided that the next hop still resolves and the export policy accepts the route." | agrees | D22 gives a client of Ze the same |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D22) | "A plain stale route (graceful restart, no LLGR_STALE) competes as an equal. BIRD 3.4.1 selection does not test plain staleness at all. FRR 10.7.1 tests it only at its last tie-break, the neighbor address, where the stale route loses." | agrees | Ze does not test it, as BIRD |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D22, D23) | "When the routes of a source enter the long-lived period, FRR 10.7.1 and BIRD 3.4.1 attach LLGR_STALE and run route selection again for each prefix. A fresh route of another source then wins before local preference is compared, and the client moves to it if export policy accepts it." | agrees | The start of a long-lived period starts an election in Ze too |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D22) | "When a restarted source is back but has sent neither the prefix nor End-of-RIB, FRR 10.7.1 and BIRD 3.4.1 still use its retained route: if the other source withdraws, the client gets the retained route. The condition is that the new OPEN of the source lists the family in code 64 with the Forwarding State bit set. Otherwise the stale routes are removed when the session is established, and the client gets a withdrawal." | agrees | Ze ranks the route until the End-of-RIB or `end-of-rib-wait` |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D22) | "When the selected route carries LLGR_STALE, FRR 10.7.1 and BIRD 3.4.1 do not advertise it to a client that did not advertise the LLGR capability, and withdraw the prefix if that client held it. FRR does the same for a route server client. BIRD does it only while it interprets well-known communities on that session." | agrees | Ze does the same after the election |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D18) | "FRR 10.7.1 accepts `bgp graceful-restart select-defer-time` from 0 to 3600, so 180 and 360 too. It compares the value with neither `stalepath-time` (1 to 4095) nor `restart-time` (0 to 4095). 0 sets a flag that disables the deferral." | agrees | `end-of-rib-wait` has the range of `stalepath-time` |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16) | "When the neighbor is back with the family in code 64 and its Forwarding State bit set, FRR 10.7.1 and BIRD 3.4.1 keep the stale routes until End-of-RIB. The `stalepath-time` of FRR, 360 seconds from the loss, still ends them when the session came back within it. The long-lived stale timer of BIRD goes on after the return, and removes them when it expires." | agrees | What the `short-lived { restart-time 0; }` form gives, and the limits of the helper that can end it first |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | fact the design rests on (D22) | "FRR 10.7.1 ignores a BoRR in two cases: the neighbor sent the Graceful Restart capability and FRR has not yet received that neighbor's End-of-RIB for the family, or the peer's refresh stale-path timer is already running. That timer is one per peer, not one per family, so a BoRR for a second family is ignored while the bracket of a first family is open." | agrees | An ignored BoRR marks nothing, so a family whose EoRR waits harms no other family |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | fact the design rests on (D22, R-53) | "On an accepted BoRR, FRR 10.7.1 marks every usable path of that peer and family stale and starts the stale-path timer with the instance's stale-path time, 360 seconds by default." | agrees | It is how long FRR keeps a route that Ze could not send again |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | Adds no `mandatory` entry |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | Changes no plugin's failure handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Changes neither command. A postponed answer (D12) leaves from the peer's own worker, outside the reactor lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | Touches no profile |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | Touches no prefix-list |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Changes no session acceptance |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Touches no listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | Changes no rail choice |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | Compiles no graph per session or per peer |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | Touches no API config session |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | Touches no editor |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | Touches no TCP-MD5 setting |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "declares one default selector: one of its" | agrees | Adds no `\| limit` key, and no command with rows to select: `purge-retained` (D19) answers as `purge-stale` does |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | A forked `bgp-rib` is built from the daemon's commit, so both ends know the named refusal of D12. No compatibility code is written |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until its list is downloaded." | agrees | Changes no peer start. D12 acts on an established session |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval." | agrees | Touches no IRR list |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | Changes no start order |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Changes no start order |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming." | agrees | Touches no SSH start |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | Changes no start timing. The child asks the kernel for its held routes, once, before BGP connects |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | Changes no apply order |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by" | agrees | Changes no apply order |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "is a dependent gate of `ze_bgp`" | agrees | Adds no build tag |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | Adds no feature. A build without a forwarding plane has no plane to declare families, so F is clear |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | Touches no address group |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Touches no address group |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "runs inside the daemon only, for now" | agrees | Touches no IPsec engine |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering" | agrees | Touches no login |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Resolves no name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Resolves no name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Adds no DNS setting |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | The hidden `request bgp rib purge-retained <peer> [<family> [<level>]]` (D19) has no subcommand beside its values. The hidden `request bgp rib source readvertise` (D23) puts a keyword before each value, as the six other source commands do |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | Adds no top-level block. The three new settings stand under a BGP peer or group |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly" | agrees | Registers no environment setting |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks" | agrees | The three new settings stand in the BGP configuration, and none is under `environment` |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "When two overlapping environment keys are set for the same setting" | agrees | Registers no environment key |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | Changes no choice of the configuration file |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Touches no syslog destination |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under" | agrees | Adds log lines and no logging setting or subsystem name |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "supports multiple syslog hosts" | agrees | Touches no syslog destination |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "are separate programs, and `le` contains no tool that loads Ze" | agrees | The interop checkers this spec adds read what FRR, BIRD and Ze print, and load no part of Ze. The `.ci` tests start a built `ze` |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "hands the building of an appliance image to" | agrees | Builds no image |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | Changes no process model. `bgp-gr` holds the three new settings where it holds `restart-time` today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | Touches no policy route |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "When startup refuses the configuration text itself" | agrees | Adds no start path. The schema refuses a `max-stale-time` or an `end-of-rib-wait` outside its range when the text is loaded, as it refuses every such value, so Ze runs the earlier configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "A plugin that fails while it starts still stops startup as before." | agrees | The two refusals of `forwarding-state-always` (C-2) stand in `refuseUncarriedGRSections`. A commit and `ze config validate` run it on the text. A start runs it when `bgp-gr` receives its configuration, and a refusal there stops the start (`FatalOnConfigError`), so Ze names the peer and the family and exits 1. The refusals of the two family lists do the same today, and C-2 changes nothing in that path |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "an address belongs to the peer or to the group, never to both" | agrees | Touches no address of a peer or a group |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | Touches no watchdog route |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | Adds no source address |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "root protection row above stands with the earlier-configuration start path" | agrees | Touches no `policy` configuration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps the full text of every saved change" | agrees | Changes no editor draft |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers" | agrees | Changes no pending change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant" | agrees | Changes no commit or discard |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | Changes no rename |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague had saved an edit" | agrees | Changes no delete |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | Changes no discard command |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | Changes no discard command |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current one" | agrees | Changes no editing session |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | Removes no address |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session." | agrees | Stops no session and starts none. The timers of D17 and D18 follow the loss and the return of a session, whatever caused them |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie" | agrees | Touches no login |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | Touches no web API |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Touches no profile |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Touches no browser flow |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Names no authentication mode |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Touches no listener |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Touches no listener |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "The daemon's own web editor passes on the audit text of a discard" | agrees | Touches no configuration editor and no audit row |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "writes an audit row, forced or not" | agrees | Touches no configuration editor and no audit row |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | decision of 2026-12-29 | "A configuration that no parser reads is shown with what follows a secret keyword hidden" | agrees | In `internal/component/config/` this spec only answers which FIB writers will run (D16). It shows no configuration text |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "a package imports a component or a plugin only to use its service, never to read that component's config" | agrees | Each FIB plugin registers the families it keeps and reads its own settings. BGP asks the registry and imports no FIB plugin (D16) |
| `docs/architecture/container/runtime.md` | Design decisions | decision of 2026-12-29 | "Container workloads ship in the first release" | agrees | Touches no container workload and no page that lists one |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address for an IPv4 nlri add route" | agrees | Changes when a route is sent again and which route an election sends, never how a next hop is encoded |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry." | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | Touches no firewall table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | Touches no firewall table |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Publish development documentation under `release/master/`" | agrees | Publishes no page |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Use the feature catalogue for discovery" | agrees | Changes no catalogue |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Validate rendered examples using the checkout's daemon" | agrees | The `max-stale-time`, `end-of-rib-wait` and `restart-time 0` examples in the guide go through that check |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-14 | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Touches no hook |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | Touches no CLI or editor key handling |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | D12 only postpones that answer until the End-of-RIB is sent. Its content is unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no ExaBGP neighbor inspection output |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Adds no bridge config section or bridge mode |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer" | agrees | Adds no RIB or distribution setting on a peer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | Changes no event delivery format |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Adds no flap-history suppression |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Touches no re-advertisement timing or cooldown |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Keeps the candidate-family unit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Touches no link-scope publication or reader |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener" | agrees | Touches no managed listener or certificate; the `bgp-rib` fleet samples are unchanged |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "through the post-release fleet web surface" | agrees | Touches no fleet device configuration editing |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | Changes no community on any advertisement. The LLGR egress child finishes this decision |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | Changes no community on any advertisement. The LLGR egress child finishes this decision |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | The LLGR egress child delivers this decision, and D23 sends no such neighbor a stale route. D22 adds a delay for a neighbor without LLGR that already holds the route, as a client of `bgp-rr` or `bgp-rs`: it keeps the route, unmarked, from the start of the long-lived period until its election has run. No single limit bounds that time (R-46). It then gets another source's route or the withdrawal, so it ends without the stale route, as the decision says. Before, the withdrawal left at once. "Documents departed from" lists that change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Touches no interface command, shell or CLI |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | Adds and reshapes no operational subject |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Server-side indexed narrowing uses" | agrees | Adds no pipe and no path-baked `status`, `summary`, `brief` or `detail` subcommand |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Ze uses horizontal columns when they fit and switches to transposed layout" | agrees | Changes no renderer and no structured payload |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Adds no answer keyed by identity and touches no decoration pipe |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` holds the configured peer name" | agrees | Touches no peer-row command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | Changes no route row |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "an OTC Attribute a route already carries is never rewritten or stripped" | agrees | Touches no path attribute |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | `max-stale-time` (D17), `end-of-rib-wait` (D18) and `forwarding-state-always` (D16, C-2) belong to graceful restart, so `bgp-gr`'s own module defines them |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Touches no BFD leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | Touches no BFD client grammar |
| `docs/architecture/storage-backends.md` | Facts | fact the design rests on (D11) | "Linux exposes `/proc/sys/kernel/random/boot_id`, a read-only random string the running kernel generates once, so a value that differs from a recorded one shows the kernel has booted again since the record was written." | agrees | The Forwarding State bit is set only when the child's record carries the running kernel's boot identity |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (AC-8) | "FRR 10.7.1's hard `clear bgp <neighbor>` sends an Established neighbour NOTIFICATION Cease subcode Administrative Reset, one for each active address family, which becomes a Hard Reset only when the RFC 8538 N bit was exchanged in both directions and `bgp hard-administrative-reset` is on, its default." | agrees | Ze advertises no N bit (`gr_capability.go` builds none), so FRR's `clear bgp` sends Cease/Administrative Reset, the NOTIFICATION RFC 4724 Section 4 says ends graceful restart, and the scenario's NOTIFICATION phase expects the flush |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16, C-2) | "FRR 10.7.1 lists address families in the Graceful Restart capability only for a neighbor in restart mode (`bgp graceful-restart`). It sets their Forwarding State bit in an OPEN when both of these hold: its restart window is open, and `bgpd` was started with `-K` or holds `bgp graceful-restart preserve-fw-state`. The window is open while its startup timer runs, which is 120 seconds from the creation of the BGP instance whatever `restart-time` says, or while a start with `-K` is not complete. `debug bgp graceful-restart` logs each bit it sends as `... F-bit SET for IPv4 Unicast`." | agrees | C-2 compares Ze's rule for code 64 with it, and the interop checker reads this log line for the bits FRR sends |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16, C-2) | "FRR 10.7.1 sets the Forwarding State bit of the LLGR capability (code 71) for every active family, always. BIRD 3.4.1 sets it, as it sets the bit of code 64, for each channel with full restart enabled and only while it recovers from a start with `-R`. Neither asks the kernel before it sets either bit." | agrees | Ze gives code 71 the answer of code 64, as BIRD does, and differs from FRR. Ze also asks the kernel, which neither does. An operator can order the claim per family with `forwarding-state-always` (C-2) |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16) | "When a restarted neighbor is back, FRR 10.7.1 and BIRD 3.4.1 judge its preserved forwarding from code 64 alone, for the long-lived families too. A family that code 64 does not list, or lists with the Forwarding State bit clear, loses its stale routes at once." | agrees | The bit of code 71 alone keeps nothing at the return, in FRR or in BIRD. So the guide shows `short-lived { restart-time 0; }` beside `long-lived`, and an interop scenario proves it |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D18, C-3) | "As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time. For plain graceful restart, no timer was found in BIRD that ends the stale routes once the session is back. Its long-lived stale timer does go on after the return (the row of 2026-12-30 on that timer)." | agrees | D18 gives Ze a limit after the return too, counted from the return. That is C-3 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (C-3) | "BIRD 3.4.1 waits up to 240 seconds by default after a restart (`graceful restart wait`), with one timer for the whole daemon, and only when it was started with `-R`. It holds its exports and not its selection. A configured peer that never comes up holds the whole wait." | agrees | The default of `end-of-rib-wait` must be longer than these 240 seconds, or Ze drops a restarted BIRD's routes before BIRD advertises again |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D17, C-1) | "FRR 10.7.1 cuts a received long-lived stale time to its own `bgp long-lived-graceful-restart stale-time`, one value per BGP instance, which it also advertises. The default is 0, so by default it keeps no route past the Restart Time. BIRD 3.4.1 cuts it to `max long lived stale time`, which is set apart from the time it advertises and has no limit by default." | agrees | D17 has a separate limit, as BIRD does. Its default is C-1 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16), 2026-12-30 | "When code 64 lists no family (with a Restart Time of 0) and code 71 lists one, FRR 10.7.1 keeps nothing when the session is lost. BIRD 3.4.1 keeps the routes while the neighbor is down, marked LLGR_STALE at once, and drops them when the session is back with the same capabilities." | agrees | This is what `long-lived` alone costs. Ze still sends that form (decision of 2026-11-22), and the guide says what each helper keeps |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16), 2026-12-30 | "When code 64 lists a family with a Restart Time of 0 and code 71 has a stale time for it, FRR 10.7.1 and BIRD 3.4.1 mark the routes LLGR_STALE at once at the loss of the session, and keep them. FRR keeps them for the smaller of the received stale time and its own `bgp long-lived-graceful-restart stale-time`, whose default of 0 removes them at once. BIRD keeps them for the received stale time, within its minimum and maximum. Routes with NO_LLGR go." | agrees | The `short-lived { restart-time 0; }` form beside `long-lived` keeps the routes with both, on the condition of FRR that the next row states |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16), 2026-12-30 | "To keep long-lived routes, FRR 10.7.1 needs `bgp long-lived-graceful-restart stale-time <1-16777215>`, set before the OPEN of the neighbor arrives. Its default helper mode is enough for the rest. BIRD 3.4.1 needs no statement: its long-lived mode is `aware` by default." | agrees | The guide names this statement beside the `restart-time 0` form, and `bgp-gr-restart-bits-frr` configures it |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D12) | "A ROUTE-REFRESH from a neighbor with enhanced route refresh, received before the End-of-RIB is sent: FRR 10.7.1 remembers it and sends BoRR and the whole table after its End-of-RIB; BIRD 3.4.1 drops it, and the neighbor still gets the initial table. From a neighbor without enhanced route refresh, both send the table again at once." | agrees | Ze postpones, as FRR does. A session without enhanced route refresh gets the table again at once, except for a request that arrives before the peer-up event: that one is kept until the event (D12) |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Touches no restore of filter records; a restore matters here only as one way the next start's `flush-on-stop` can differ from the stop's, and AC-11 answers it from the record, not from the restored configuration |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Hold affected BGP evaluations while the firewall switches the complete rules and sets" | agrees | Changes no live restore staging |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "A backup never arms another router" | agrees | D11 reads only what the child's record, kept beside the marker and bound to this database and kernel boot, hands back; a backup or another router's restore gets no record and therefore no Forwarding State bit |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | D11 reads the child's answer and touches no kernel route. The child compares by route table and prefix, never by next hop, so a route that takeover moved to its backup next hop still answers for its prefix |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer" | agrees | D11 adds no metric and no event from `fib-kernel` back to a protocol: its outcome is a log line |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | anchored to `session_ownership.go` | "The election, under the same conditions as for a live route" | agrees | D22: an election ranks retained routes. The writer decides only while the end of the session is still being delivered, or when no electing process receives the source. This spec changed the page |
| `docs/architecture/plugin/rib-storage-design.md` | Source-DOWN replacement and sent ordering | `// Design:` of `rib_recovery.go` | "The RIB skips every candidate of an excluded source, the destination's own candidates and those of a down peer whose routes are not retained" | agrees | D22: a down peer whose routes are retained is not skipped. This spec changed the page |
| `docs/architecture/plugin/rib-storage-design.md` | Source-DOWN replacement and sent ordering | `// Design:` of `rib_recovery.go` | "A down peer whose routes graceful restart retains takes part" | agrees | D22: once the receipt of the ended session is closed, a retained route is sent under a write token or passed over. While it is open the prefix is noted and decided again. This spec changed the page |
| `docs/architecture/update-building.md` | Shared ownership admission | anchored to `session_paths_limit_elect.go` | "Ranked with the others." | agrees | D22: the path is ranked while the electing process holds the retained lease. This spec changed the page |
| `docs/architecture/update-building.md` | Shared ownership admission | anchored to `relay_recovery.go` | "A route whose export filter gives no answer and has `on-error reject` counts as denied here" | agrees | D22: the election goes on and the session stays up. The other cases still reset it. This spec changed the page |
| `docs/architecture/update-building.md` | Shared ownership admission | anchored to `relay_recovery.go` | "A survivor whose session has ended is sent when `bgp-rib` retains it, under a write token of its lease, and passed over when it does not." | agrees | D22, as for the retained peer in `rib-storage-design.md`. This spec changed the page |
| `docs/architecture/update-building.md` | Shared ownership admission | anchored to `session_ownership.go` | "replay of an owed key (ROUTE-REFRESH, `clear bgp rib out`) is refused and leaves" | agrees | D22: the refusal stays, and so does the record. The page gains two sentences: a refresh offers the prefix again and sends its EoRR after the election (phase 5h), and `readvertise` gets the answer *left to an election* for such a key (phase 5i) |
| `docs/architecture/update-building.md` | Shared ownership admission | anchored to `session_ownership_walk.go` | "asks for (`relay-stored-route`) with no mark are always written." | agrees | D22: a refresh and `relay-stored-route` are written as the page says. `readvertise` (D23) is neither of them. The page gains one sentence for it: the final writer can leave its route to an election (phase 5i) |
| `docs/architecture/bgp/structural-forwarding.md` | Withheld routes are withdrawn | anchored to `filter_ordered.go` | "For a route that an election offers it is the refusal of that route" | agrees | D22: the client usually holds a route that is gone. A live forward still drops, as before. This spec changed the page |
| `docs/guide/command-reference.md` | RIB Commands | modified by this spec (D22) | "its other routes are sent at once, and Ze offers that route again every second until the refresh is complete" | agrees | D22: the EoRR waits for a prefix that an election owes. When an export filter gave no answer the command answers an error, as the page also says. This spec changed the page |
| `docs/architecture/api/commands.md` | RIB Commands | modified by this spec (D22) | "no EoRR leaves for that family and the command answers an error." | agrees | D22: the same change as in the row above. This spec changed the page |
| `docs/guide/add-path.md` | Best paths under the peer's limit | `// Design:` of `session_paths_limit_elect.go` | "it keeps its slot while the RIB ranks it among the best, and is withdrawn otherwise" | agrees | D22: a retained path is ranked like the others. This spec changed the page |
| `docs/architecture/api/process-protocol.md` | Current selection validation | `// Design:` of `source_receipt.go` | "The deciding plugin owns retention and MUST revoke its lease on expiry, purge or removal." | agrees | D22 takes tokens of that lease and never extends it |
| `docs/architecture/api/process-protocol.md` | Original source leases | anchored to `register_source_lease.go` | "the cleanup also withdraws, from every client, each route of an ended session that this process retained." | agrees | D22: that is the cleanup of the process that answers elections. This spec changed the page |
| `docs/guide/plugins.md` | Dependencies | modified by this spec (D24) | "delivers state/EOR events to dependents first" | agrees | D24 keeps the order in which each End-of-RIB is handed over. The page gains one sentence: the engine does not wait for one plugin before it hands the event to the next, except at the start and the end of a session |
| `docs/guide/graceful-restart.md` | Running bgp-gr in a child process | modified by this spec (D24) | "The engine delivers a DOWN to one plugin at a time" | agrees | This row is about the DOWN only, which D24 does not change. The start and the end of a session are still delivered to one plugin at a time and waited for. The next row has the End-of-RIB |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | modified by this spec (D24) | "An End-of-RIB is handed over in the same order, and Ze does not wait until one plugin has finished with it." | agrees | D24: the start and the end of a session keep the order and the wait. This spec changed the page |
| `docs/guide/graceful-restart.md` | Readvertising a Stale Route | modified by this spec (D23) | "The GR plugin sends `request bgp rib source readvertise owner <id> connection <id> family <afi/safi>` for the others" | agrees | D23: the hidden source command sends the routes of one connection only. The operator's command stays. This spec changed the page |
| `docs/architecture/plugin/rib-storage-design.md` | Owner-excluded operational replay | modified by this spec (D23) | "It captures each remaining live owner's current UP receipt before output." | agrees | The operator's command keeps this, and `readvertise` does the same for the neighbors it reaches. The retry each second, the 30 seconds, the error and the missing EoRR stay. The page gains two sentences in phase 5i: the command goes on past a failed route, and a prefix that an election owes is retried as an overtaken row is |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `// Design:` of `plugin/process/delivery.go`; modified by this spec (D25) | "A later successful batch or barrier MUST NOT clear the error" | agrees | D25 does not clear it. A declared command reads the error and goes on, because the order was kept. Every other user of the strict wait still refuses |
| `docs/architecture/api/commands.md` | RIB Commands | modified by this spec (D25) | "Before `clear bgp rib out` starts replay, bgp-rib applies its queued events." | agrees | Unchanged for that command, which still refuses after a failed event. The declared source commands gain the same wait without that refusal |
| `docs/plugin-development/commands.md` | CommandDecl Fields | modified by this spec (D25) | "Stage 1 decodes the declaration strictly" | agrees | The new field is optional and its absence means today's behavior. An engine that does not know it refuses the declaration by name |
| `docs/plugin-development/handlers.md` | Register an evaluator | modified by this spec (D26) | "A filter has one evaluator for both transports." | agrees | D26 gives both placements the same timing too. The page gains the rule for state shared with `OnEvent` |
| `docs/plugin-development/protocol.md` | The filter-update batch | modified by this spec (D26) | "When it expires, or the plugin answers an error, each route of the" | agrees | The message, its 5 seconds and the `on-error` of each route stay. The page gains one warning: a plugin that waits for Ze inside a handler must still read and answer filter questions |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | modified by this spec (D26) | "Engine sends a batch of routes to a plugin's filters" | agrees | The message does not change. The page gains where the SDK runs the handler |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- D11 and D16: a BGP start with an unexpired grant, which builds code 64 and code 71 of every OPEN Ze sends while its deferral runs; and the stop before it, which gives the grant its expiry.
- D12: a refresh request, `clear bgp rib out` or `request bgp reset peer-group soft out`, for a family whose End-of-RIB Ze has not sent.
- D17: the loss of a session whose peer sent a Long-Lived Stale Time.
- D18: the return of a session whose stale routes Ze keeps.
- D19: `request bgp rib purge-stale` typed by an operator, and the engine's purge when a peer loses its import policy or a dynamic peer changes its AS.
- D22: a withdrawal, a worse announcement or the end of a session at a source whose route a client holds; the end of a retention; the start of the long-lived period for the route a client holds; the decision to retain a source that an election left out; the end of the `bgp-rib` process; and a refresh while an election owes a prefix, or while an export filter gives no answer.
- D23: the end of the Restart Time of a lost peer with a long-lived period, or its loss when the family has only a long-lived period.
- D24: an End-of-RIB that a peer sends.
- D25: an End-of-RIB, or the end of a session, while `bgp-rib` still has UPDATEs of that peer in its queue.
- D26: a route that Ze sends while a plugin with a filter, in its own process, handles an event.

### Transformation Path

Steps 1 to 4 and 11 are the LLGR egress child's. The other steps keep their numbers.

5. **D11 (Forwarding State bit):**
   - The child's start hook runs before the first plugin tier. It consumes the marker and hands the reactor three things: the consumed grant, the record-valid fact, and the recorded prefixes that the forwarding plane lost, each with its route table and family (child Data Flow step 4, AC-9). `bgp update-delay max-delay` and `flush-on-stop` never change the fact.
   - The reactor applies "The rule for F" of the Task for each family of code 64 and code 71 when it builds an OPEN. In an instance with `max-delay 0` F is clear from the first OPEN on, for every family that `forwarding-state-always` does not name. R is applied as the child's D14 and D15 say.
   - Without a valid record F is clear for every family: a kernel boot since the stop, a stop that flushed the kernel, a record that failed to write, a damaged or foreign record. With a valid record, a missing prefix clears the families that use the table it is missing from, in that network instance, and no other. A kernel that cannot be listed makes every recorded prefix missing. RFC 4724 Section 4.2 then tells the helper: "the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family". The log says at Info which condition cleared F, for which family, and for a missing prefix names the first one and the count.
6. **D16 (families, both capabilities, and the window):**
   - A plane that preserves state declares its forwarding tables, as families, in its registration. Labeled unicast is judged by the table of unicast. A plane without a declaration keeps none.
   - At the start, the caller takes the FIB writers that will run from the shared answer in `internal/component/config/`. At the stop, it asks the plugin server which FIB writers run (`registry.LoadedPlugins`). Each asks the registry whether one of them preserves state. A writer that Ze loaded itself answers for its defaults. At the stop this decides whether the child writes its record.
   - `bgp-gr` writes code 71 with F clear. The reactor sets it with the bits of code 64, for an internal and a forked `bgp-gr` alike, because it edits the accepted capability.
   - At the stop the expiry is computed from both capabilities of every declared peer: for each family the Restart Time (zero when code 64 does not list the family) plus the Long-Lived Stale Time (zero when code 71 does not list it). The largest sum is the window. Storage for the marker is reserved as soon as any peer declares graceful restart, whatever the times are. A peer with `long-lived` alone now also has a grant and, through the child, a record.
   - For a family under `forwarding-state-always` (C-2), `bgp-gr` writes F set in code 64 and code 71 when it builds them from the configuration. The reactor adds its own bits and clears none.
7. **D12 (refresh before End-of-RIB):** the refusal gets a name in the plugin RPC. Each answerer keeps the family for that session. `bgp-rib` sends BoRR, routes and EoRR when the sent End-of-RIB event reaches it. Without that event it asks for a BoRR every 10 seconds, and one second after an accepted one it sends a new BoRR with the whole answer. At the start of a session the routes and the EoRR wait for that event also where the engine accepts the BoRR. The engine sends its own answer from the peer's worker, which the write of the End-of-RIB wakes. The end of the session drops what was kept. `clear bgp rib out-excluding-owner` keeps nothing: it fails the family and names it.
   - A refresh before the peer-up event: `bgp-rib` keeps the family for that session, then the peer-up event takes it. With `bgp-rib` as the selecting owner, the worker of the neighbor sends the first routes and then the refresh. At the start of a session its routes and EoRR wait for the sent End-of-RIB event, at most 10 seconds after the BoRR. Without, the family goes to the kept families above. With `rib from disable` it is dropped, because the engine answers.
8. **D17 (limit on the peer's stale time):** when the session goes down, `bgp-gr` takes the smaller of the received time and `max-stale-time` for each family, and logs a value it lowered. The rest of the long-lived period reads that one value.
9. **D18 (stale routes after the return):**
   - The session returns within the Restart Time. `bgp-gr` first applies today's rules for the families the new capability drops. For the families that stay in their Restart Time period it starts the `end-of-rib-wait` timer and sends the RIB one source `mark-stale` per family, with the original connection and this length. The RIB finds only routes that are still stale, so a route the peer already sent again stays fresh. It moves its own deadline to that length plus 5 seconds.
   - End-of-RIB for a family removes its remaining stale routes, as today. The timer stops with the last family.
   - When the timer ends, the remaining families take the same path as an End-of-RIB.
   - When the session is lost again, the timer stops before the new loss is handled. The new loss sets the deadlines, as today.
10. **D19 (purge by hand):**
   - The operator's `purge-stale` removes the stale routes and withdraws their copies, as today. `bgp-rib` then deletes the cycle only when no source connection owns it. A cycle of `bgp-gr` keeps its connection, its earlier connections and its safety timer.
   - The next source commands of `bgp-gr` find the cycle. They mark or remove zero routes, and `release-routes` ends the cycle.
   - The engine announces the end of the retention, waits for `bgp-gr`, and sends `purge-retained`. `bgp-rib` removes the stale routes. With no family it then deletes the cycle. With a family the cycle goes on for the others: `bgp-rib` ends the deadline of that family, and deletes the cycle only when nothing else needs it.
13. **D22 (retained routes in an election):**
   - The final writer of the client leaves the prefix owed, in place of a bare withdrawal or, from phase 5i, of a long-lived stale route that `readvertise` offers. The client's recovery worker asks `bgp-rib`.
   - `bgp-rib` answers every eligible route in best-path order, retained ones included, each with its receipt and stale level.
   - For each route in turn: a live source is sent as today. A source whose session ended needs a retained lease and a closed receipt that records that every delivery of the end completed. While its receipt is open the round passes over it and notes the prefix on that receipt, also when the client already holds that source's route. Once the receipt is closed, a route that lacks one of these is passed over for the next one, also when the client holds it. For a client with a PATHS-LIMIT the round excludes that session once and asks again.
   - The `down` event of the ended session carries a recorder. `deliverPeerState` calls it once, after the last delivery, when every process handled the event without an error. The record is on the receipt before the receipt closes.
   - When the receipt closes, the noted prefixes are owed again. The notes are dropped only when no process answers elections or the whole daemon stops.
   - The export chain judges the route with its stale level. A refusal moves on to the next route, and the last refusal ends in the withdrawal.
   - The round takes the token when the client's writer admits it, and gives it back once the bytes are flushed or the round ends otherwise.
   - `bgp-rib` records the sent copy. When the route was purged or became long-lived stale in between, it queues the removal, and the prefix is elected again.
   - When `bgp-rib` ends, the step that revokes its leases also returns the sessions that were retained, and the cleanup withdraws the routes of those sessions from every client. Each client has 35 seconds. One whose writer needs longer loses its session.
   - The offers of `readvertise` (D23) carry the named value that permits it. A long-lived stale route that the writer then leaves to an election is answered *left to an election*, at the offer. With a closed receipt no export filter is asked first. While the receipt is open, or for a client with a PATHS-LIMIT, the export chain judges the offer, and the commit that writes the route owes the prefix. A withdrawal that the chain makes for a client without ADD-PATH is left to the election at the offer. `bgp-rib` reads the answer as done and offers the next route.
   - A refresh carries no such value. The engine answers the offer with cause 4 for a route that an election still owes or that a newer write overtook, and with cause 5 for one whose source can no longer send it. In a replay transaction it answers 4 before any export filter is asked. `bgp-rib` keeps these prefixes, offers them again once a second between the same markers, and sends the EoRR when none is left. `clear bgp rib out-excluding-owner` does that inside the command, for at most 30 seconds (phase 5i), and then fails the family with no EoRR. Until 5i an owed prefix fails the family at once.
   - When an export filter with `on-error reject` gives no answer for a route of a refresh, the engine answers the offer with the cause *export filter did not answer*, and names the filter. `bgp-rib` sends the other routes and no EoRR. When a filter did not answer in time, the answer to the offer says so, also when the route was sent. Each later offer of that family then says *do not wait for filter plugins*: the engine asks no plugin's filter and applies `on-error`. It keeps nothing and reports the failure.
14. **D24 (End-of-RIB during an election):**
   - The worker of the session puts the End-of-RIB in the queue of each plugin, dependents first, and goes on with the next message.
   - `bgp-gr` takes it from its queue, waits for the cleanups it needs, and sends `purge-stale` and `release-routes`.
   - The election rounds of another source's departure find A's earlier events handed over, and go on.
   - When the session ends, its worker ends first. The end is then announced and waited for, plugin by plugin, behind every End-of-RIB.
15. **D23 (each route once):**
   - `bgp-gr` sends `delete-with-community`, `attach-community` and `mark-stale`. `bgp-rib` sends each changed route to the ordinary neighbors.
   - `bgp-gr` sends `readvertise` once per family and marked connection. `bgp-rib` applies its queued events first (D25).
   - `bgp-rib` takes the sessions of the other neighbors, reads the rows sent to them from that connection, and offers each row with the highest stale level it knows.
   - The final writer sends the route, withdraws it, or leaves it to an election. A failed route is counted, and the next one follows.
   - The answer names the clients that failed and the number of routes. `bgp-gr` reports it once.
16. **D25 (a command keeps its place):**
   - `bgp-rib` declares its commands when it starts. The engine copies the new field into the registered command.
   - `bgp-gr` sends a declared command. The engine puts a marker at the end of the queue of `bgp-rib` and waits until everything before it was handled.
   - The engine checks that the same process and connection still run, and sends the command with the time that is left.
   - The time limit or a stopped plugin refuses the command. A full queue makes the marker wait within that limit. An event that failed earlier refuses nothing.
17. **D26 (a filter question during an event):**
   - The export chain of a neighbor reaches a filter of a plugin in its own process. The engine sends the question as today.
   - The SDK's reader of the connection hands the question to the filter worker. The event loop can be inside a handler at that moment.
   - The worker runs the plugin's filter for each route of the exchange and answers. The next exchange follows.
   - The route goes on along the export chain, and the work that the handler waits for can end.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ a forked plugin with a filter (D26) | The `filter-update` message that exists, unchanged. The SDK serves it beside the event loop | No |
| `internal/component/bgp/server` ↔ `reactor`, whether every delivery of a session's end completed (D22) | The recorder in the `plugin.PeerInfo` of the `down` event, in process and in the engine only. No plugin sees it, internal or forked | No |
| Child's start hook ↔ `reactor` | The consumed grant, the record-valid fact and the missing prefixes, handed in process before the reactor is built (child Data Flow step 4, AC-9) | No |
| `reactor` ↔ the FIB plugin's registration (D16) | The families a plane declares, read from the registry in process, as `ForwardingStatePreserved` is today. `fib-kernel` runs in the daemon only | No |
| `bgp-gr` (internal or forked) ↔ `bgp-rib` at the return (D18) | The source `mark-stale` command that exists, one per family, over the bus | No |
| `reactor` ↔ `bgp-rib` (internal or forked), a refused BoRR (D12) | A named refusal in the plugin RPC | No |
| `bgp-rib` (internal or forked) ↔ the peer-group reset command (D12) | The result `postponed` with its reason, in the answer that carries `replayed` today | No |
| `reactor` ↔ `bgp-rib` (internal or forked), the engine's purge (D19) | The hidden command `request bgp rib purge-retained`, sent where `purge-stale` is sent today | No |
| `reactor` ↔ `bgp-rib` (internal or forked), an election (D22) | The recovery request and answer that exist, unchanged: in process, or `request bgp rib recovery` over the bus. The write token stays in the engine | No |
| `reactor` ↔ `bgp-rib` (internal or forked), the resend `readvertise` of a long-lived stale route (D22, D23) | The offer of a replay gains one optional named value, *may be left to an election*, and its answer gains the named outcome *left to an election* | No |
| `reactor` ↔ `bgp-rib` (internal or forked), a route of a refresh whose filter gave no answer (D22) | The answer to the offer gains one named failure cause, *export filter did not answer*, and its text names the filter. The offer gains one optional value, *do not wait for filter plugins*, and the answer one, *a filter did not answer in time* | No |
| `reactor` ↔ `bgp-rib` (internal or forked), a route of a refresh that the engine left alone (D22) | The answer to the offer gains two named failure causes: *not settled yet* (4: an election owes the route, or a newer write overtook it) and *source ended* (5). `bgp-rib` offers such a route again each second | No |
| `bgp-gr` (internal or forked) ↔ `bgp-rib` (internal or forked) at the start of the long-lived period (D23) | The hidden command `request bgp rib source readvertise`, one per family and connection, over the bus | No |
| Engine ↔ each plugin that receives End-of-RIB events (D24) | The queue of events that each plugin has. The event itself does not change | No |
| Plugin ↔ engine at the plugin's start (D25) | One optional field in the declaration of a command | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/bgp/` for `SetFBit`, `ForwardingPreserved` and `SetForwardingPreserved` (positive control: `SetRBit` beside them), and read the writer and the reader of every other wire below in source, as each row says. No BGP wire message format and no grammar of an existing CLI command changes. The YANG schema gains three configuration leaves, `max-stale-time` (D17), `end-of-rib-wait` (D18) and the leaf-list `forwarding-state-always` (D16, C-2), and two hidden commands, `request bgp rib purge-retained` (D19) and `request bgp rib source readvertise` (D23). One plugin RPC answer gains a named refusal, and the answer of a bound replay gains one result (D12). The offer of a replay gains one optional value and its answer one outcome (D22, for the command of D23). For a refresh, a failed offer gains three named causes (3, 4 and 5), and the offer and its answer each gain one optional yes or no value for a filter that hangs (D22), and the declaration of a command gains one optional field (D25). The message of a filter question does not change. The moment at which the Go SDK serves it does (D26).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin RPC that asks for a refresh marker, answer "End-of-RIB not sent yet" | writer | The engine's answer to the marker request, from `checkBoRRAllowedHeld` (`internal/component/bgp/reactor/selected_refresh_eor.go`) | Today the refusal reaches a plugin as an unnamed error | Change (D12): the refusal gets a name in `pkg/plugin/rpc`, beside the one for an ended session. Every other answer is unchanged |
| Plugin RPC that asks for a refresh marker, answer "End-of-RIB not sent yet" | reader | `RIBManager.replayLegacyRefresh`, `RIBManager.resendFamiliesBracketed` and `RIBManager.resendExcludedSent` (`internal/component/bgp/plugins/rib`) | The first two test only for an ended session (`isReplaySessionEnded`). The third returns the refusal as a failure | Change (D12): the first two keep the family and ask again. The third fails the family at once and names it, as today. A plugin that does not know the name sees a failed request, as today |
| Plugin RPC that asks for a refresh marker, `last-update-id` in the answer to a BoRR | writer | `SendBoundRefresh` and `SelectRefresh` (`internal/component/bgp/reactor`), declared in `ze-plugin-engine.yang` and `pkg/plugin/rpc` | The answer named no UPDATE | Change (D12, point 7): an optional member. It is absent when no UPDATE left before the BoRR |
| Plugin RPC that asks for a refresh marker, `last-update-id` in the answer to a BoRR | reader | `RIBManager.openRefresh` and the worker of an ordinary destination (`internal/component/bgp/plugins/rib`) | Neither waited | Change (D12, point 7): the routes are read once the event with that ID is applied. A plugin that does not read the member behaves as before |
| Answer of a bound replay, result `postponed` | writer | `RIBManager.replayBound` (`internal/component/bgp/plugins/rib/rib_bound_replay.go`) | It writes `skipped`, `queued`, `failed` or `replayed` today | Change (D12): `postponed` with the families and the reason. From phase 5h also for a family with a prefix that an election owes (D22) |
| Answer of a bound replay, result `postponed` | reader | `internal/component/bgp/plugins/cmd/peer/reset.go` | It knows `replayed`, `requested`, `queued`, `skipped` and `failed`, and turns any other result into "failed: The RIB returned an unknown replay result." | Change (D12): it knows `postponed` and prints the reason. Writer and reader change in one commit, or the operator reads a failure |
| Source `mark-stale` command at the return | writer | `bgp-gr`, at the re-establishment (`internal/component/bgp/plugins/gr`) | Sent today only when a session is lost | Change (D18): also sent at the return. Same words, same grammar |
| Source `mark-stale` command at the return | reader | `markPhysicalSourceCommand` (`internal/component/bgp/plugins/rib`) | Sets the family's deadline to now plus the given time plus `grTimerMargin` | Preserve: the same handler moves the deadline. The recorded time of the loss stays |
| `request bgp rib purge-retained` command | writer | `purgeStalePaths` (`internal/component/bgp/reactor/source_policy_reload.go`) | It sends the operator's `purge-stale` today | Change (D19): sends the hidden command. The repair text for the operator still names `purge-stale` |
| `request bgp rib purge-retained` command | reader | `bgp-rib`, internal or forked, beside `purgeStaleCommand` (`internal/component/bgp/plugins/rib/rib_commands.go`) | No such command today | Change (D19): same removal and same answer as `purge-stale`. With no family it deletes the cycle; with a family it ends that family's deadline, and the cycle only when nothing else needs it. Writer and reader change in one commit |
| BGP OPEN Long-Lived Graceful Restart capability, F bit per family | writer | `parseLLGRCapValueWithOmissions` (`internal/component/bgp/plugins/gr/gr_llgr.go`) writes the configured value; the reactor edits it when it builds the OPEN | The octet is a constant today | Change (D16): the configured value has F clear, and the reactor sets the bit from the same per-family answer as code 64 |
| BGP OPEN Long-Lived Graceful Restart capability, F bit per family | reader | Every LLGR helper, Ze's own included | RFC 9494 Section 4.2 | Preserve: no reader changes |
| BGP OPEN Graceful Restart capability, Forwarding State bit per family | writer | `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor` via `peer.go::pluginCapabilitySnapshot`, input set at BGP start (`config/loader.go::consumeGRMarker` today, the child's start hook after it lands) | Searched `internal/component/bgp/` for `SetFBit`, `ForwardingPreserved` and `SetForwardingPreserved`: one producer of the bit (`grmarker.SetFBit` in `restartFlagsFor`) and one writer of its input (`consumeGRMarker`); control: `SetRBit` beside it | Change (D11, D16): F follows "The rule for F" for each family. Preserved: the format of the capability, every family list and the Restart Time. R is the child's |
| BGP OPEN Graceful Restart capability, Forwarding State bit per family | reader | Every GR helper (FRR, BIRD, GoBGP, Ze's own `bgp-gr` helper side) | RFC 4724 Section 4.2: with F clear "the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family" | Preserve: no reader changes; a helper flushes stale routes it would otherwise keep forwarding on, which is the RFC's answer when Ze holds no forwarding state |
| Answer to a replay, outcome *left to an election* | writer | The final writer's replay path (`replay_transition.go`, `internal/component/bgp/reactor`), into `ReplayResult` (`pkg/plugin/rpc/update_route_result.go`) | A replay that writes nothing fails with `errReplayWriteWithheld` today | Change (D22, phase 5i): a named outcome, only for an offer that carried the value of the next two rows. Every other answer is unchanged |
| Answer to a replay, outcome *left to an election* | reader | `executeReplayTransition`, for the command `readvertise` (`internal/component/bgp/plugins/rib`), internal and forked | Tries up to eight times, then `errReplayAdmissionChurn` ends the resend | Change (D22, phase 5i): counts as done. Writer and reader change in one commit |
| Offer of a replay, value *may be left to an election* | writer | `buildReplayOfferInput` (`internal/component/bgp/plugins/rib/rib_replay_tx.go`), for `readvertise` alone | The offer carries the stale level and no such value today | Change (D22, phase 5i): new and optional. A refresh never sets it |
| Offer of a replay, value *may be left to an election* | reader | `replayControlFromMeta` (`internal/component/bgp/plugins/cmd/update/replay_control.go`) and the transaction slot in `replay_transition.go` (`internal/component/bgp/reactor`) | The names of the values are a closed list, and the slot keeps the stale level until the commit | Change (D22, phase 5i): read and used at the offer (`resendElectionFor`, `replay_election.go`). Beside the level, the slot keeps only whether the commit owes the prefix. Absent means today's rule. Writer and reader change in one commit |
| Offer of a refresh, value *do not wait for filter plugins*, and its answer, value *a filter did not answer in time* | writer | The offer: `replayRequestMeta`, `replayPendingOfferMeta` and `buildReplayRenewInput` (`internal/component/bgp/plugins/rib`), with and without a replay transaction. The answer: the reactor, when a question of `libraryCaller.CallFilter` reached its time limit, into `UpdateRouteOutput` (`pkg/plugin/rpc/types.go`) through `extractUpdateRouteOutput` (`internal/component/plugin/server/dispatch.go`) | Neither value exists today | Change (D22, phase 5h): both new and optional. The answer's value stands with a failure and without one |
| Offer of a refresh, value *do not wait for filter plugins*, and its answer, value *a filter did not answer in time* | reader | The offer: `DispatchNLRIGroups` (`internal/component/bgp/plugins/cmd/update/update_text.go`), beside the stale level, then the export chain (`internal/component/bgp/reactor`). The answer: `executeReplayTransition` and `sendReplay` (`internal/component/bgp/plugins/rib`) | `replayControlFromMeta` refuses its values without a replay action, and `resendRoutesWithCursor` sends none, so the value is not one of those. `sendReplay` reads only counts and an error today, and takes the whole answer from `UpdateRouteRequestResult` | Change (D22, phase 5h): an absent value means today's behavior. Writer and reader change in one commit |
| Answer to a bound offer, failure cause *export filter did not answer* | writer | `forwardUpdateCore` and `handleReplayOffer` (`internal/component/bgp/reactor`) give a typed error, and `classifyBoundUpdateRouteFailure` (`internal/component/plugin/server/dispatch_registry.go`) turns it into the cause | A failure in plain text today. `UpdateRouteFailureCause` names only an ended session | Change (D22, phase 5h): one more value, and the text names the filter. Never beside a `replay-result` |
| Answer to a bound offer, failure cause *export filter did not answer* | reader | `sendRoutesTransactional`, `resendRoutesWithCursor` and `executeReplayTransition` (`internal/component/bgp/plugins/rib`), through `validateFailureCause` (`pkg/plugin/rpc/update_route_result.go`) | `validateFailureCause` refuses a value it does not know | Change (D22, phase 5h): the refresh goes on, fails the family and sends no EoRR. Writer and reader change in one commit. A plugin built on an older SDK gets a validation error for it, which is a failed request, as today |
| Answer to a bound offer, failure causes *not settled yet* (4) and *source ended* (5) | writer | `handleReplayOffer` and `handleReplayCommit` (`replay_transition.go`) and the final writer (`keysLeftAlone`, `route_left_alone.go`), all in `internal/component/bgp/reactor`, give a typed error. `classifyBoundUpdateRouteFailure` (`internal/component/plugin/server/dispatch_registry.go`) turns it into the cause | A refusal in plain text, or a warning, before phase 5h | Change (D22, phase 5h): two more values. An offer in a replay transaction gets 4 before any export filter is asked (`errReplayKeyOwed`). Never beside a `replay-result` (`TestRouteLeftAloneCrossesRPC`, `TestOfferOfOwedRouteNamesTheElection`) |
| Answer to a bound offer, failure causes *not settled yet* (4) and *source ended* (5) | reader | `isRouteHeldBack` (`internal/component/bgp/plugins/rib/rib_refresh_offers.go`), internal and forked, through `validateFailureCause` (`pkg/plugin/rpc/update_route_result.go`) | `validateFailureCause` refuses a value it does not know | Change (D22, phase 5h): the route is not settled. `bgp-rib` sends the other routes, offers this one again each second, and holds the EoRR back until none is left. Writer and reader change in one commit (`TestRouteLeftAloneCrossesRPC`) |
| `request bgp rib source readvertise` command | writer | `readvertiseLLGR` (`internal/component/bgp/plugins/gr/gr_consecutive.go`) | It sends `clear bgp rib out-excluding-owner` today | Change (D23): sends the hidden command with owner, connection and family |
| `request bgp rib source readvertise` command | reader | `bgp-rib`, beside the six source commands (`rib_source_commands.go`), and its node in `internal/component/bgp/plugins/cmd/rib` | No such command today | Change (D23): new. Writer and reader change in one commit |
| `clear bgp rib out-excluding-owner` command | writer | An operator, and `readvertiseLLGR` of `bgp-gr` until D23 | The words are owner and an optional family | Preserve: the words do not change. `bgp-gr` no longer sends it (D23) |
| `clear bgp rib out-excluding-owner` command | reader | `resend` and `resendExcludedSent` (`rib_resend_excluding_owner.go`) | The first failed route ends the resend. A family the neighbor did not negotiate is passed over since 2026-12-29 (`dropUnnegotiatedRefresh`, `rib_selected_refresh.go`) | Change (D22, phase 5i): a prefix that an election owes is offered again each second for at most 30 seconds, as an overtaken route is today, and then fails its family. Change (D23): goes on, and sends no EoRR for a family with a failed route. The rule for a family that was not negotiated stays |
| Declaration of a command, "runs after queued events" | writer | `sourceCommandDecls` (`rib_source_commands.go`), and any plugin that sets the field | No such field in `CommandDecl` today | Change (D25): optional, absent means no |
| Declaration of a command, "runs after queued events" | reader | Stage 1 in the engine, the copy into `RegisteredCommand`, and `routeToProcessWithEvents` | Stage 1 refuses a key it does not know | Change (D25): read, copied and applied. A plugin without the field sees no change |
| End-of-RIB event to a plugin | writer | `onEORReceived` (`internal/component/bgp/server/events.go`) | Waits for each plugin in turn | Change (D24): queues it in the same order without a wait |
| End-of-RIB event to a plugin | reader | Every plugin that subscribes to it, `handleEOREvent` of `bgp-gr` first | Reads the event from its queue | Preserve: same event, same order in the queue |
| `filter-update` question to a plugin in its own process | writer | `filterBatcher` (`internal/component/plugin/ipc/filter_batch.go`) | One exchange in flight per connection, up to 64 routes, 5 seconds | Preserve (D26): nothing changes |
| `filter-update` question to a plugin in its own process | reader | The Go SDK (`pkg/plugin/sdk/sdk_dispatch.go`), for every plugin that registers `OnFilter` | `eventLoop` serves it in turn with the events | Change (D26): a worker beside the event loop serves it. The answer does not change. A plugin in another language is not touched |

### Integration Points
- D11: the grant, the record-valid fact and the missing prefixes, which the child's start hook hands the reactor (child Data Flow step 4, AC-9, AC-10, AC-16). `peer.go::pluginCapabilitySnapshot` reads them, and `peer_gr_flags.go::restartFlagsFor` applies them per family
- D16: the family declaration in `registry.Registration`, beside `PreservesForwardingState`; `grmarker.RestartWindow`, which also reads code 71
- D12: the named refusal in `pkg/plugin/rpc`, and the result `postponed` between `bgp-rib` and the peer-group reset command
- D17 and D18: `max-stale-time` and `end-of-rib-wait` in the YANG module of `bgp-gr`, and the source `mark-stale` command at the return
- D19: `purgeStaleCommand` and the hidden `purge-retained` beside it in `bgp-rib`, and `purgeStalePaths` in the reactor, which sends the hidden command
- D22: `recoveryEligibleLocked` and `projectRecoveryWriteLocked` in `bgp-rib`; `queueRecovery`, the admission of a round, the forward worker, the final writer and `pathsLimitHeldState` in the reactor; the closing of a source receipt with a retained lease, which marks the noted prefixes owed again; the recorder on the `down` event, which `OnPeerClosed` sets and `deliverPeerState` calls; and the cleanup of an ended process (`sourceGenerationCleanup`), which works from the retained sessions that the revocation returns
- D22, the resend `readvertise`: the named value in the offer (`buildReplayOfferInput`, `replayControlFromMeta`), the decision at the offer (`resendElectionFor`) and the commit that owes the prefix (`oweResend`) in the reactor, the outcome in `pkg/plugin/rpc`, and its reader in `bgp-rib`
- D22, a refresh during an election: the kept family entry of D12 in `bgp-rib`, which also holds the prefixes that are not settled, and `isRouteHeldBack`, which reads causes 4 and 5. The reactor names the two causes: `route_left_alone.go`, `handleReplayOffer` with `errReplayKeyOwed`, which answers before any export filter is asked, and the count of the final writer (`keysLeftAlone`). `classifyBoundUpdateRouteFailure` in the plugin server puts them in the answer
- D22, a refresh whose filter gives no answer: the filter's name out of the export chain (`Outcome.Member`, `egressStepResult`), the typed error of the reactor, the failure cause in `pkg/plugin/rpc`, and its readers in `bgp-rib`. For a filter that hangs: the yes or no value in each offer and in each answer, kept in `bgp-rib` for each family, and checked in `libraryCaller.CallFilter`, where the election checks its allowance
- D23: `readvertiseLLGR` in `bgp-gr`; the `readvertise` command in `bgp-rib`, with its hidden node; and the failure rule of `clear bgp rib out-excluding-owner`
- D24: `onEORReceived` in `internal/component/bgp/server`. `handleEOREvent` in `bgp-gr` does not change
- D25: the field in `CommandDecl`, its copy in `RegisteredCommand`, `routeToProcessWithEvents`, and the declarations of `bgp-rib` in `sourceCommandDecls`
- D26: the start and the stop of a plugin in `pkg/plugin/sdk`, which registers `filter-update` with `RegisterIndependentRequestHandler` when the plugin has a filter. No plugin changes its code
- `internal/le/interoplab/bgp/` checker registration for `bgp-graceful-restart-frr`, `bgp-gr-restart-bits-frr`, `bgp-gr-restart-bits-bird`, `bgp-gr-helper-timers-frr` and `bgp-gr-helper-timers-bird`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes (design) | `bgp-gr` moves the deadline of `bgp-rib` through the source `mark-stale` command that exists (D18), and a postponed answer still passes `checkBoRRAllowedHeld` (D12) |
| No unintended coupling (components stay isolated) | Yes (design) | `bgp-gr` and `bgp-rib` meet over the bus alone, and a refusal crosses the plugin RPC by name (D12) |
| No duplicated functionality (extends existing, does not recreate) | Yes (design) | Reuses the retry of `selectedDispatch.refreshStep` (D12), the child's record and its question to the plane (D11), and the removal of `purgeStaleCommand` (D19). D22 reuses the retained lease, the owed prefixes and the export chain, and adds no second election |
| Zero-copy preserved where applicable (refs, not copies) | Yes (design) | D22 changes no copy: a retained winner is rebuilt from the bytes `bgp-rib` answers, as every election winner is |
| Registration over hardcoding, outbound | Yes (design) | `fib-kernel` declares its families in its own registration (D16); the three settings stand in `bgp-gr`'s own YANG module (D16, D17, D18) |
| Registration over hardcoding, inbound | Yes (design) | The reactor reads the declared families from the registry, so a second plane needs no edit in BGP (D16) |
| Forwarding State bit from evidence, not prediction (D11) | Yes (design) | F needs the record, the kernel's own answer and a declared family ("The rule for F"). The child hands the evidence to the reactor in process, before any plugin runs. The families come from a registration, so no BGP package names `fib-kernel` or its families |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-6 | The child's start hook hands the reactor the consumed grant, the record-valid fact and the missing prefixes with their families, whatever `max-delay` and `flush-on-stop` say, and the child writes a record at every stop that opens a retention window and preserves forwarding, header-only when no BGP best exists | Child Data Flow steps 1 and 4, AC-9, AC-10 and AC-16 | AC-11 needs a second channel from the record to the reactor, or a stop with no BGP best clears F | Read against the child's text of 2026-12-22; the child's own tests prove the implementation | confirmed: `applyStartupGRMarkers` hands over the grant, the record-valid fact and the missing prefixes, and `fbit` and `fbit-family` are green in lane 94 |
| A-9 | Every prefix the record names had a route of Ze in the kernel at the stop | Child Data Flow step 1 and AC-16 (a): a best that `sysrib` left unprogrammed is not recorded | A prefix the kernel refused reads as lost and clears F for the families that use its forwarding table, in its network instance: correct, because it was not forwarded either | The child's AC-16 tests | confirmed: `TestPrepareWritesRetainedRoutes` records no route that the plane does not hold (`unit bcfg` rc=0 in lanes 87 and 90) |
| A-10 | A source `mark-stale` sent at the return, on the original connection, finds only the routes that are still stale and keeps the recorded time of the loss | Read in `markPhysicalSourceCommand` (`internal/component/bgp/plugins/rib`) | A route the peer already sent again would be marked stale once more, and End-of-RIB would remove it | `TestReturnMovesStaleDeadlineOfStaleRoutesOnly` | confirmed: `unit rib` rc=0 in lanes 87 and 90 |
| A-16 | `bgp-rib` holds a lease on every route it stores, and `bgp-gr`'s retention is recorded on that lease by the retain step, before `bgp-rib` handles the end of the session and before the receipt of the ended session closes (D22) | Read in `sourceLeases` and `rib_source_lease.go` of `bgp-rib`, and in `liveSourceReceipt.close` | A retained route has no token, and the client gets the withdrawal it gets today | `TestElectionDoesNotWaitForRetentionDecision`, `gr-election-keeps-retained-route` and its forked form | confirmed: `unit rea` rc=0 in lane 87, both `.ci` tests green in lane 90, the first one clean in 80 runs in lane 88 |
| A-17 | No plugin waits for a prefix that the decision to retain marks owed again (D22) | Read in the round, which waits for two things: the receive cut of every source (`drainRecoverySources`), and the events `bgp-rib` still has to apply (`DrainEventsApplied`). Neither waits for a noted prefix. The export chain of each route it offers can also ask `llgr-egress` of `bgp-gr`, which a forked `bgp-gr` answers during a handler only after D26 (A-25). `recoverNLRIBatch` waits only for its own records, and for 5 seconds at most (`departureJoinLimit`). Also read in `lease.retain` and `liveSourceReceipt.close`, which take one lock and return at once | `bgp-gr`'s cleanup and an election would wait for each other until the engine ends the wait of the departure, 5 seconds at most for each client. Before commit `fcc2f80911` it was up to 30 seconds, and the purge was not sent | `TestElectionDoesNotWaitForRetentionDecision`, `TestGRCleanupWithDepartureInProgress` and `gr-election-during-cleanup` | confirmed: `unit rea` rc=0 in lane 87, `gr-election-during-cleanup` green in lane 90 and clean in 80 runs in lane 88 |
| A-18 | The LLGR egress child's D21 record in `llgr-egress` names a source before any route is judged after its long-lived period started (D22) | The LLGR egress child's D21 | A copy could stay unmarked. The check at the late projection is the second line | `TestElectionCrossingLongLivedStart` | confirmed: `unit rib` rc=0 in lanes 87 and 90 |
| A-19 | A route of `readvertise` that is left to an election at the start of the long-lived period is offered again at a policy reload, through `bgp-rr` or `bgp-rs`, although `bgp-rib` keeps no pending row for it (D22) | Read in `relayRetainedRun` | A reload that newly permits the route does not send it to the client | `test/plugin/llgr-advertise-stale-reload-rr.ci`, `test/plugin/llgr-advertise-stale-reload-rs.ci` and their forked forms | confirmed: all four tests pass in the CI run of `b5ab83055e` (shard 13, which is red for other tests). That commit has phase 5i |
| A-20 | No plugin of Ze relies on `bgp-gr` having finished with an End-of-RIB before that plugin is handed it (D24) | Read in every plugin that receives the event | That plugin acts on stale routes that the purge has not removed yet | `TestEndOfRIBIsQueuedInOrder` and `TestEndOfRIBDuringDeparture` | validated on 2026-12-29: phase 5j is in the tree, and both tests are green |
| A-21 | While `bgp-rib` handles an event it waits for `bgp-gr` in one way only: it sends a route, and `llgr-egress` judges it. After D26 a forked `bgp-gr` answers that during its own handler (D25) | Read in the event handlers of `bgp-rib`. `replayLegacyRefresh` sends inside the handler of a ROUTE-REFRESH. The same wait exists today through `clear bgp rib out-excluding-owner` | A declared command waits until its time limit and is refused | The four queued-UPDATE tests of D25, `gr-queued-update-retained-forked` and `gr-election-during-cleanup` | confirmed: `unit rea` rc=0 in lane 87, both `.ci` tests green in lane 90 and clean in 80 runs in lane 88 |
| A-22 | A copy that already carries LLGR_STALE gives the same bytes when it is offered at level 2 as at level 0 (D23) | Inferred from the export chains for both levels | A client gets other attributes than it holds | `TestMarkedCopySameBytesAtBothLevels` | confirmed: `unit rea` rc=0 in lane 87 |
| A-23 | The three commands before `readvertise` publish one change per route to an ordinary neighbor (D23) | Inferred, and false as the code stood: attaching LLGR_STALE set the attribute fingerprint of the route to "unknown", so each route was published a second time. `RouteEntry.NoteAttachedCommunity` now gives the changed attributes an identity of their own | An ordinary neighbor gets a stale route twice, and AC-28 (a) fails | `TestLongLivedMarkPublishesOneChangePerRoute` | broken, and repaired in phase 5i |
| A-24 | No filter plugin of Ze needs a question to wait for an earlier event that the engine did not wait for, and each one guards the state its filter shares with its other callbacks (D26) | Read in every plugin that registers `OnFilter`: `filter_family`, `role`, `filter_community`, `gr`, `rs`, `filter_remove_private_as` and `filter_irr` use snapshots or locks. The filters of the interop helpers and of two test plugins were read too, and each is safe for a concurrent read. In `internal/le/interoplab/bgp/`, the filters in `helper.go` and `helper_atomic_policy.go` keep no state, and the one in `helper_srv6_identity.go` keeps its receipts under a mutex and hands out copies. In `internal/test/plugins/`, `filterwirecases` keeps no state, and `fakefilter` has an atomic count and settings that do not change after its start. The fixture plugins in `internal/test/fixture/` were read less closely | A data race, or a route judged on old state, in a forked plugin | The forked filter tests and the fixture plugins under the race detector (phase 5l), and `CheckFilterConformance` | confirmed: `./le test unit pkg` has the race detector, and `sdk` and `gr` are green in lane 87. `filter_family`, `role`, `filter_community`, `rs`, `rr`, `gr`, `filter_remove_private_as`, `filter_irr` and `fakefilter` are green in lane 98 on 2026-12-31. The closing agent read the filters of the fixture plugins: what they share is atomic or under a mutex. The fixture package ended red in lane 90 in two tests of other work, which have no filter |
| A-25 | An election round asks `bgp-gr` for one thing, the answer of `llgr-egress`, and only when a peer configures `long-lived` (D24, D26) | Read in the round. It waits for the receive cut of each source, which D24 frees, for the queue of `bgp-rib` (A-21), and for the export chain of each route it offers | The circle stays open at another place, and the cleanup ends at its time limit | `gr-eor-during-departure-forked` and `gr-election-during-cleanup-forked`, both with `long-lived` configured | confirmed: both `.ci` tests are promoted, green in lane 90 and in the CI run of `b5ab83055e`. `unit rea` rc=0 in lane 87 has `TestForkedLongLivedStartAnswersItsOwnFilter`, `TestEndOfRIBDuringDeparture` and `TestGRCleanupWithDepartureInProgress` |

"Lane N" is one run on the Linux server. The logs are `r87.log` and `s88.log` in
`tmp/session/2026-12-31-014343/scratch`, and `s90.log` in
`tmp/session/2026-12-31-024236/scratch`. `rea`, `rib` and `bcfg` are the packages `reactor`,
`plugins/rib` and `config` of `internal/component/bgp`. All of these runs are from before the
code of AC-14 (l) to (p).

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-8 | F is cleared on a start that did keep the kernel routes, because the record failed to write or was damaged | Helpers flush Ze's routes at reconnect (RFC 4724 Section 4.2) | Fail-closed by design: RFC 4724 allows F only where preservation is known, and the failure is already reported under `doctor-bgp-gr-marker` by the child |
| R-9 | Between the stop and the start, on the same kernel boot, another program removes Ze's protocol-250 routes (`ip route flush proto 250`, a network manager that removes foreign routes, a route deleted by hand), and the record still reads valid (the child's R-11) | AC-11 case (g) | The child finds the missing prefix and F is clear for the families that use its forwarding table, in its network instance (D11). A removal after the hook ran is a change to forwarding after the restart, which the bit does not report |
| R-10 | The kernel cannot be listed at the hook | The hook's log line names the failure | Every recorded prefix counts as missing, so F is clear for each family whose forwarding table has one, in each network instance; `fib-kernel`'s own `startupSweep` reports a failing dump under `doctor-fib-sweep-incomplete` moments later |
| R-17 | The longer window claims F when nothing is left to claim (D16) | AC-12 case (f) | F needs a record of this kernel boot and the kernel's own answer, and it ends with the deferral. Both land in one phase, F first |
| R-18 | A peer that never sends End-of-RIB now has its stale routes kept longer than today, for example 360 seconds after the return and not 125 after the loss (D18) | The log line that names the peer and the families | The peer is back, so its old routes are the ones it had. The operator lowers `end-of-rib-wait`. C-3 weighs the length |
| R-19 | A large and slow peer sends its table for longer than `end-of-rib-wait`, and the routes it has not sent again yet are removed and come back later (D18) | The same log line | As today, only later. The operator raises the value for that peer |
| R-20 | A cycle emptied by hand stays in `gr-state` until `bgp-gr` releases it (D19) | `show rib bgp \| received \| status` lists the peer with no stale route | It is true: `bgp-gr` still waits for that peer. The safety timer ends the cycle when `bgp-gr` stopped working, and when the engine's purge failed after `bgp-gr` dropped its cycle and the operator ran the repair command |
| R-13 | A plane declares a family it does not really keep, and F is claimed for it again (D16) | `TestForwardingStateBitPerFamily`, `TestKernelPlaneDeclaresOnlyFamiliesItKeeps` | A plane's declaration is proven against its own kernel table for each family it names. Whether the kernel plane keeps multicast routes was not checked here, and that test settles it |
| R-14 | The default of `max-stale-time` shortens a retention an operator relies on (D17) | The log line that names the peer, the family and both numbers | The operator raises the limit for that family. C-1 weighs the default |
| R-15 | A postponed answer is never sent, because nobody requests the End-of-RIB of a `manual-eor` peer (D12) | The Info line names the peer and the family; `clear bgp rib out` lists the family as postponed | The RFC forbids an earlier BoRR. The kept entry is one per family, and it goes with the session |
| R-16 | A script on a `manual-eor` peer waits for a refresh before it requests the End-of-RIB, and the refresh waits for the End-of-RIB (D12) | `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`, script case | The refresh event is delivered to plugins at once, as today. Only Ze's own answer waits |
| R-32 | A write token is not given back on one way out, and the next purge of that source waits for it (D22) | The purge reports that its final writes did not finish, under the existing lease cleanup code | One place owns the tokens of a round. `TestElectionTokenReturnedOnEveryExit` drives each way out. The write also publishes a sent event to `bgp-rib`, so a full event queue of `bgp-rib` can hold a token, as it can for the token of a live or bound write today |
| R-33 | A client keeps a purged route, because one of the late checks was missed (D22) | `TestElectionRacesPurge` | When the purge ended the lease, no token is given and nothing is written. When it purged one family and left the lease, the route is written and the projection removes the copy. The test stops at each step |
| R-34 | A note is lost, or is acted on twice, and a client stays without a route Ze retains (D22) | `TestElectionDoesNotWaitForRetentionDecision`, with the decision placed before, between and after the steps | The exclusion, the test of the receipt and the note are one step. A lost note leaves the client as it is today |
| R-35 | The start of the long-lived period owes many prefixes at once at a client (D22) | The time to empty the owed set | The worker already takes them in bounded chunks, and the client is sent one UPDATE per changed prefix, as the resend does today. An answer equal to what the client holds writes nothing |
| R-36 | The receipt store is read while the client's locks are held (D22) | A deadlock in the race tests | The store's lock is taken last and never held over a wait, as `adjOutWrite.allow` does today. The notes are acted on after it is released |
| R-37 | The end of `bgp-rib` withdraws every retained route from the clients, also where a live source offers the prefix, until that source's route arrives again (D22) | The client's withdrawal after a `bgp-rib` stop | Each client has 35 seconds, and one whose writer needs longer loses its session (`slotWithdrawalLimit`). Without the withdrawal a route of a neighbor that never returns would stay for ever, which RFC 4724 Section 4.2 forbids |
| R-38 | A forked `bgp-gr` exceeds the delivery timeout during the end of a session. The receipt closes with the lease retained and the marks unfinished, and an election sends a route unmarked or one with NO_LLGR (D22) | `gr-election-gr-stopped-forked` | The receipt records that every delivery of the session's end completed, through the recorder the `down` event carries (design part 4). A refused, failed or timed-out delivery, a panic or a skipped announcement leaves no record, and that session then counts as not retained for elections. An election passes over its routes, also at a client that holds one. The same goroutine announces the end and closes the receipt, so the record comes first. When `bgp-gr` itself is the stopped process and a peer configures `long-lived`, the election refuses the next route too, and the client gets the withdrawal. The run of 2026-12-29 showed that Ze resets the client's session there today. Phase 5h changes that (R-50) |
| R-40 | A's session ends while `bgp-rib` ends or after it, and a client keeps a route that nothing can remove (D22) | `TestSessionEndRacesEndOfRIB`, `TestRefusedRetainPublishesEmptyVerdict` | The revocation returns the retained sessions in one step, and a refused `retain-routes` makes the end an ordinary departure |
| R-41 | The cleanup after an End-of-RIB and an election wait for each other, until the cleanup gives up after 30 seconds and `purge-stale` is not sent (D24). Until D24 lands, the additional elections of D22 make it somewhat more likely | After an End-of-RIB, a cleanup of `bgp-gr` reaches its time limit | It was found by reading and not reproduced. Phase 5j removes it, before or after 5h, and always after 5l. With a forked `bgp-gr` and `long-lived` configured both are needed: 5l lets `llgr-egress` answer during the cleanup, and 5j lets the election get its events. Until then the time limit ends the wait, and `bgp-rib`'s safety timer removes the stale routes. The 30 seconds are the state before commit `fcc2f80911`: since then the engine ends the wait of a departure after 5 seconds at most for each slow client, and at once for one behind its replay fence. What remains after 5j is a cleanup that waits for those departures, for 30 seconds at most ("What stays" in "D24: the design"). `bgp-gr` asks again for one that gave up (R-42) |
| R-42 | A declared command reaches its 30 seconds while it waits, and is refused: two neighbors go down together, and a slow client holds the handler of `bgp-rib` (D25) | `doctor-bgp-gr-rib-command-failed` after a double loss | `bgp-gr` asks for a refused purge again, after 1 second and then with a pause that doubles up to 30 seconds, until `bgp-rib` removed the routes. When `bgp-gr` stops meanwhile, the safety timer of `bgp-rib` removes them. A refused `retain-routes` is not asked again: it ends the retention, and D22's empty verdict makes `bgp-rr` and `bgp-rs` release the routes. That rule lands first |
| R-43 | A forked `bgp-gr` needs more than its 5 seconds more often, and is stopped (R-38). D25 makes it wait for the queue of `bgp-rib` at the end of a session. D24 lets a slow End-of-RIB share a batch with that end. A forked `bgp-rib` misses the same 5 seconds when it runs a long command (`readvertise`, a purge, `clear bgp rib out`) while the start or the end of any session waits, and Ze stops it | `doctor-bgp-plugin-events-undelivered` naming `bgp-gr` or `bgp-rib` | D26 removes one cause for `bgp-gr`, the filter question that waits behind the handler. `ze.plugin.delivery.timeout` can be raised. After `bgp-gr` was stopped, a client for which an election decides ends on the next route or the withdrawal when no peer configures `long-lived`. When a peer does, the client gets the withdrawal until `bgp-gr` runs again, also where another source offers the prefix. There Ze resets the client's session today, and phase 5h changes that (R-50). For `bgp-rib` it is a stated limit: D23 shortens the longest command, D25's wait is in the engine, and "What it ends, and what stays" in "D26: the design" gives the reasons. An internal `bgp-gr` or `bgp-rib` has no such limit |
| R-44 | A client that connects while the period starts gets a stale route twice (D23) | AC-28 (c) | Accepted. Every copy it ends with is marked |
| R-45 | One slow client uses the 30 seconds that all clients share, and others keep a route unmarked (D23) | `doctor-bgp-gr-rib-command-failed` with the number of routes | Every route has its first turn before any second one. The operator's `clear bgp rib out-excluding-owner` repairs the rest |
| R-46 | A client without LLGR keeps a long-lived stale route, unmarked, until its election has run. RFC 9494 Section 4.3 says the route SHOULD NOT be advertised to it (D22) | `gr-election-held-route` | Accepted, and not bounded by one limit. The delay is normally short. The steps of `bgp-gr` have limits of 5 or 30 seconds each, their number has none, and an election round has no time limit. The wait ends when the round decides, or when the client's session is reset or ends. With no process to answer elections the withdrawal is written at once. "Why the withdrawal is left to the election" in "D22: the design" gives the reason |
| R-47 | A plugin of another party relies on an End-of-RIB being finished by the plugins before it (D24) | Its author reports it | The order of handing over stays, and `docs/guide/plugins.md` says what changed |
| R-48 | One event of `bgp-rib` failed earlier, so every election round is refused. The start of the long-lived period then resets the session of each client whose resend is left to an election (D22) | `doctor-plugin-delivery-failed` for `bgp-rib`, then client sessions reset when a long-lived period starts | Today the same failure resets a client's session at any withdrawal that needs an election. D22 adds the start of the long-lived period to those moments. No client keeps a wrong route. The failed event is already reported |
| R-49 | A plugin of another party, in its own process, shares state between its filter and its events without a lock, and now races (D26) | Its author reports it, or runs the race detector | The guide already asks for a filter that works in both placements. The three pages say what changed. This is C-6 |
| R-50 | A forked `bgp-gr` was stopped while a peer configures `long-lived`. Ze then refuses every route to every neighbor until `bgp-gr` runs again, and nothing starts it again by itself | `doctor-bgp-plugin-events-undelivered` naming `bgp-gr`, then `doctor-bgp-filter-failing` for each neighbor, naming `bgp-gr:llgr-egress` and `reject`, and neighbors that get no new route | The refusal of every route is so today, and no phase here changes it. What an election does changes in phase 5h: a filter that gives no answer refuses the route, the client gets the withdrawal, and its session stays up. Today Ze resets the session, as the run of 2026-12-29 showed for both clients. Two costs stay. A prefix stays missing at the client until it next changes, also when the filter failed only once. A filter that hangs costs each election round one allowance of 5 seconds, and at most one more question. Then each further question of that round fails at once, and the filter's own `on-error` applies (`TestElectionStopsAskingFilterThatHangs`). Both are stated limits ("After such a `bgp-gr` was stopped" in "D26: the design"). The operator runs `request plugin restart bgp-gr` first. Then `request peer <source> refresh <family>` brings the prefix back to a client of `bgp-rr` or `bgp-rs`, and no session is lost. The source must be up and have sent the Route Refresh capability. Otherwise `request peer <client> teardown 4` does it for a client of `bgp-rr`, or of `bgp-rs` when `bgp-adj-rib-in` runs. `clear bgp rib out` does it for a client that `bgp-rib` itself feeds, and not for the others ("The repair by hand" in "D26: the design"). This was read and not run. `gr-election-gr-stopped-forked` proves the refresh and the reset in phase 5h |
| R-51 | An operator sets `forwarding-state-always` on a router that forwards. After a kernel boot its peers send traffic to routes it no longer has, until its End-of-RIB (D16, C-2) | `ze doctor` reports `doctor-bgp-gr-forwarding-state-always` when `fib-kernel` or `fib-vpp` will run, written in a `fib` block or loaded by Ze itself | Off by default. The guide says who may set it. The doctor sees only a writer that declares its families, which are `fib-kernel` and `fib-vpp`. These routers have the guide alone: one with `fib p4`; one that applies FlowSpec rules; and one where a program outside Ze reads the routes and forwards. An offline `ze doctor` sees only the `--plugin` of its own command line |
| R-52 | The EoRR of a refresh waits longer than usual, because an election still owes a prefix (D22) | The command answers *postponed*, or the client logs a refresh that did not end | The wait ends when the election has decided. An election that fails resets the session. An election that never answers leaves the refresh open until the session ends: Ze sets no limit of its own, and RFC 7313 Section 4 gives the limit to the receiver. A client with a limit of its own for stale routes can remove the prefix first, and the election's answer or the repeat then brings it back. `clear bgp rib out-excluding-owner` fails at once on an owed prefix until phase 5i. From then on it waits at most its 30 seconds, then fails and names the destination |
| R-53 | A refresh of a family fails because an export filter with `on-error reject` gave no answer, and the neighbor keeps routes marked stale (D22) | `clear bgp rib out` answers with an error that names the peer, the family and the filter; the peer-group soft reset gives `failed`; for a ROUTE-REFRESH, a log line under `doctor-bgp-selected-output`; `doctor-bgp-filter-failing` names the filter | No EoRR leaves, so the neighbor drops nothing at that moment. The operator repairs the filter and runs `clear bgp rib out` for that peer and family. Ze waits for a filter that does not answer once in the refresh of one family, 5 seconds. After that each question to a filter plugin fails at once and that filter's `on-error` applies, and every other route is still sent (`TestRefreshStopsAskingFilterThatHangs`). A neighbor with a limit of its own for stale routes removes what was not sent again at that limit |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A refresh that is never answered (D12); or a helper that forwards to routes Ze lost (D11, D16); or stale routes dropped too early or kept too long (D17, D18); or a retention that is over and still listed in `gr-state` (D19); or a client that keeps a route Ze no longer retains (D22); or a neighbor that misses a stale route at the start of the long-lived period (D23); or an End-of-RIB handled after the end of its session (D24); or a retention refused because a wait took too long (D25); or a filter of a forked plugin that judges a route on state its handler is still changing (D26). D26 touches every forked Go plugin with a filter |
| How is it reverted? | Single commit revert per phase; no persistent state migration. After a revert of D17 or D18 a configuration that writes `max-stale-time` or `end-of-rib-wait` is refused until the line is removed |
| Who else touches this path? | `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding` (closed split child that owned D7, D13, D14 and D15: the marker, the start hook and the Restart State bit; D11 and D16 land after it); `spec-bgp-graceful-restart-rfc-defects-2-llgr-egress` (split child that does not depend on this spec; D22 and D23 here land after it, because they change code it writes. It edits the same `gr`, `rib`, `reactor` and `interoplab` directories, and its D9 makes the source `mark-stale` that D18 sends reach pending-desired rows); `plan/post-release/features/spec-gr-advanced.md` (RFC 8538 N bit on top of landed D1; its AC-7 and Q-1 lose the half that D18 takes) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A peer sends ROUTE-REFRESH before Ze sent its End-of-RIB for the family (D12) | → | marker request refused by name -> family kept -> BoRR, routes, EoRR after the End-of-RIB | `test/plugin/refresh-before-end-of-rib.ci` |
| A peer sends ROUTE-REFRESH while `bgp update-delay` holds back the first routes (D12) | → | `keepEarlyRefresh` -> peer-up event -> `answerEarlyRefreshes` -> first routes, End-of-RIB, BoRR, routes, EoRR | `test/plugin/gr-refresh-during-update-delay.ci` and `test/plugin/gr-refresh-during-update-delay-forked.ci` |
| A peer asks for a long stale time and is lost, with `max-stale-time` set (D17) | → | `enterLLGRLocked` arms the smaller value -> stale routes purged | `test/plugin/llgr-received-stale-time-limit.ci` |
| `request restart` of a session with unicast, FlowSpec and EVPN (D16) | → | the plane's declared families -> F bit in code 64 and code 71 | `test/plugin/gr-restart-forwarding-bit-per-family.ci` |
| `forwarding-state-always` for a family, then `request restart` with no `fib` block (D16, C-2) | → | `bgp-gr` builds both values with F set -> the OPEN | `test/plugin/gr-forwarding-state-always.ci` and `test/plugin/gr-forwarding-state-always-forked.ci` |
| `ze doctor` on a configuration with `forwarding-state-always`, where `fib-kernel` or `fib-vpp` will run, written or loaded for a `static` route (C-2) | → | the writers that will run -> their declared families -> warning | `test/plugin/doctor-bgp-gr-forwarding-state-always.ci` |
| A commit, and a start, of a configuration whose `forwarding-state-always` names a family that is not offered (C-2) | → | `refuseUncarriedGRSections` -> refusal with the peer and the family | `test/plugin/gr-forwarding-state-always-refused.ci` |
| A peer returns within its Restart Time and sends its End-of-RIB later than the Restart Time plus 5 seconds after the loss (D18) | → | `bgp-gr` re-establishment -> `end-of-rib-wait` timer and source `mark-stale` -> `bgp-rib` deadline | `test/plugin/gr-helper-keeps-stale-after-return.ci` and `test/plugin/gr-helper-keeps-stale-after-return-forked.ci` |
| An operator runs `request bgp rib purge-stale` for a peer in graceful restart, and the peer returns (D19) | → | `purgeStaleCommand` keeps the cycle -> source `purge-stale` and `release-routes` of `bgp-gr` are answered | `test/plugin/gr-manual-purge-before-end-of-rib.ci` |
| Real peer daemons (FRR 10.7.1 and BIRD 3.4.1) for D12, D16, D17 and D18 | → | see the Interop Tests table | `test/interop/scenarios/bgp-gr-restart-bits-frr/`, `test/interop/scenarios/bgp-gr-restart-bits-bird/`, `test/interop/scenarios/bgp-gr-helper-timers-frr/`, `test/interop/scenarios/bgp-gr-helper-timers-bird/` |
| `request restart` of a daemon with `fib kernel`, or with a `static` route and no `fib` block (D16), then the next start's OPEN | → | child's start hook (grant, record-valid fact, missing prefixes) -> reactor -> `restartFlagsFor` | `test/plugin/gr-restart-forwarding-bit.ci` and `TestForwardingStateBitNeedsRecordOfThisBoot` |
| Real peer daemon (FRR 10.7.1) | → | NOTIFICATION teardown (D1) | `test/interop/scenarios/bgp-graceful-restart-frr/` |
| Ze ends a session with a NOTIFICATION, or receives one while it retains routes of an earlier restart (V2) | → | `sessionCloseFor` -> `down` event -> `onSessionDownPlan` -> purge in `bgp-rib` and `bgp-adj-rib-in` | `TestCloseCauseReachesTheStateEvent`, from the end of the session to the `down` event a subscribed process reads. `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart`, from a `down` with `rpc.ReasonNotification` handed to `bgp-gr` to the two stores. No single test covers the whole path |
| A neighbor withdraws a prefix that Ze retains from another, restarting neighbor (D22) | → | withdrawal -> prefix owed -> `bgp-rib` ranks the retained route -> write token -> export chain -> the client | `test/plugin/gr-election-keeps-retained-route.ci`, `-forked.ci` and `-rr.ci` |
| B's session ends while `bgp-gr` handles the end of A's session (D22) | → | `bgp-gr` cleanup and the departure in `bgp-rr` or `bgp-rs` -> election without A -> decision to retain -> prefix owed again -> A's route | `test/plugin/gr-election-during-cleanup.ci` and `-forked.ci` |
| `bgp-rib` ends while a client holds a retained route (D22) | → | `sourceGenerationCleanup` -> leases revoked -> withdrawal to the client | `test/plugin/gr-election-rib-stops.ci` |
| The long-lived period starts for the route a client holds, and another source has a fresh one (D22, with D23) | → | `readvertiseLLGR` -> `readvertise` -> prefix owed at the final writer -> election -> the fresh route | `test/plugin/gr-election-moves-off-long-lived.ci` |
| A client that holds a long-lived stale route sends ROUTE-REFRESH (D22, AC-27 (z)) | → | `replayLegacyRefresh` -> BoRR -> the marked route is announced -> EoRR | `test/plugin/llgr-refresh-keeps-stale-route.ci` and `-rr.ci` |
| An operator runs `clear bgp rib out`, or a client sends ROUTE-REFRESH, while an election owes a prefix (D22, AC-27 (z)) | → | `resendFamiliesBracketed` or `replayLegacyRefresh` -> BoRR and the other routes -> family kept -> election decides -> prefix offered again -> EoRR | `test/plugin/llgr-refresh-waits-for-election.ci` |
| An operator runs `clear bgp rib out`, or a client sends ROUTE-REFRESH, while an export filter gives no answer for a route (D22, AC-27 (aa)) | → | `resendFamiliesBracketed` or `replayLegacyRefresh` -> BoRR and the other routes -> family failed, no EoRR -> filter repaired -> next refresh with BoRR, every route and EoRR | `test/plugin/refresh-filter-without-answer.ci` |
| The Restart Time of a lost peer with a long-lived period ends (D23) | → | stale mark -> `readvertiseLLGR` -> `request bgp rib source readvertise` -> each route once | `test/plugin/llgr-start-sends-each-route-once.ci`, `-rs.ci` and `-forked.ci` |
| A returned neighbor sends a route again and then its End-of-RIB, while `bgp-rib` still has the UPDATE in its queue (D25) | → | `handleEOREvent` -> `purge-stale` -> `routeToProcessWithEvents` waits for the queue -> the route is fresh and stays | `TestEndOfRIBPurgeKeepsAQueuedResentRoute` |
| A neighbor's session is lost while `bgp-rib` still has its last UPDATE in its queue (D25) | → | `bgp-gr` handles the end -> `retain-routes` waits for the queue -> the route is retained and marked | `TestDownRetainsAQueuedRouteForAnOrdinaryClient`, `TestDownRetainsAQueuedRouteForARouteServerClient`, `TestDownRetainsAQueuedRouteForAReflectorClient` |
| A is lost, for a family listed only in `long-lived`, while a client holds A's route (D22, AC-27 (t) and (u)) | → | `bgp-gr` marks the routes -> the round finds the route already held and notes the prefix -> the receipt closes -> election -> B's route, A's with its mark, or the withdrawal | `test/plugin/gr-election-held-route.ci` |
| A returned neighbor sends its End-of-RIB while another source's departure is being decided (D24) | → | `onEORReceived` -> `handleEOREvent` -> `purge-stale`, while the election rounds of the departure go on | `test/plugin/gr-eor-during-departure.ci` and `-forked.ci` |
| `bgp-rib` still has an UPDATE of A in its queue when A's session is lost, through a running daemon (D25) | → | `retain-routes` waits for the queue -> the route is retained -> the client keeps it | `test/plugin/gr-queued-update-retained.ci` and `-forked.ci` |
| Ze sends a route while a forked plugin with a filter handles an event (D26) | → | export chain -> `filter-update` -> filter worker of the SDK -> the route leaves | `test/plugin/filter-question-during-event-forked.ci` |
| The loss of a session itself starts the long-lived period, with a forked `bgp-gr` (D26) | → | handler of `bgp-gr` -> resend -> export chain -> `llgr-egress` answers during the handler -> the client gets the marked route | `test/plugin/llgr-start-at-loss-forked.ci`, `test/plugin/llgr-start-at-loss-forked-rib.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-8 | (a) `bgp-graceful-restart-frr` gains a NOTIFICATION phase: FRR 10.7.1 runs a hard `clear bgp <ze>`, which sends Cease/Administrative Reset because Ze advertises no N bit (interop.md Facts). Part (b), the scenario `bgp-llgr-stale-received-frr`, is the LLGR egress child's | (a) Ze holds none of FRR's routes within a bound well below FRR's Restart Time and withdraws them onward. (a) is red with D1 reverted, recorded | Existing GR negotiation, route retention and End-of-RIB phases of `bgp-graceful-restart-frr` stay green |
| AC-11 | Ze restarts with an unexpired grant (except in (f)) and `fib kernel` configured, on a session with `ipv4/unicast` and `ipv6/unicast`: (a) `request restart`, `flush-on-stop` false at the stop and at the start, the child's record written and handed back on the same kernel boot; (b) the same, but the kernel booted again between stop and start (`request reboot`); (c) the stop's running configuration had `flush-on-stop` true (no record written) and the start's configuration, edited or restored, has it false; (d) the record failed to write at the stop, or comes back truncated, altered or from another database; (e) the start's configuration has `flush-on-stop` true; (f) a cold start; (g) as (a), but one recorded `ipv4/unicast` route was deleted from the kernel between the stop and the start (`ip route del <prefix> proto 250`), every other recorded route kept; (h) as (a), with a header-only record (the stop's Loc-RIB held no BGP best, child AC-10) and no Ze route in the kernel; (i) as (a), with recorded prefixes of both families, but the kernel listing fails; (j) as (a), and a session is lost and opened again after the deferral ended, while the grant has not expired; (k) as (a), with `max-delay 0` in the network instance of the session; (p) as (a), and a session is opened after `bgp-rib` released `ipv4/unicast` and before it released `ipv6/unicast`; (q) as (a), but a second `request restart` comes while the route selection of the first start still runs, in one run with every recorded route still in the kernel and in another with one lost. Without a `fib` block (D16): (l) as (a), with a `static` route, so that Ze loads `fib-kernel` itself, and the same with `ospf` and with `isis`; (m) as (g), with the configuration of (l); (n) as (a), with BGP as the only protocol; (o) as (l), with `fib { dummy { } }`. With two writers: (r) as (a), with `fib { kernel { } vpp { } }`. With another writer than the configuration at the stop suggests: (s) a router with a `static` route and no `fib` block, where a reload changed `interface { backend }` from `vpp` to `kernel` and kept `fib-vpp`, then `request restart`; (t) as (l), with an endpoint named `fib-kernel` that runs a program of another party. With two families in one table: (u) as (g), on a session that also carries `ipv4/mpls-label`; and the same with a labeled route as the lost one | (a) and (h) R is set, and F is set for both families. (b) to (e) and (i) R is set and F is clear for both. (g) R is set, F is clear for `ipv4/unicast` and set for `ipv6/unicast`. A session of another network instance, whose table lost nothing, has F set for both. (f) neither bit, as today. (j) F is clear for both in the new OPEN. (k) R is set and F is clear for both, from the first OPEN on. A session of another network instance, which does wait, has F set for both. (p) R is set, F is clear for `ipv4/unicast` and set for `ipv6/unicast`. (q) The second stop writes no record. R is set and F is clear for both. (l) The same as (a): the stop writes the record, and F is set for both families. (m) The same as (g). (n) and (o) R is set and F is clear for both, because no writer that preserves state runs. (r) R is set and F is clear for both, because `fib-vpp` writes the same families and does not claim to preserve them, and the log names that writer. (s) and (t) The stop writes no record, because no writer of Ze that runs keeps its routes. R is set and F is clear for both. (u) F is clear for `ipv4/unicast` and `ipv4/mpls-label`, and set for `ipv6/unicast`. In (b) to (e), (g), (i), (k) and (m) to (u) the log names the condition that cleared F and the family, and for (g) and (u) the missing prefix and the count | R follows the restart (child D14, D15), so a helper still knows Ze restarted. F clear makes the helper drop its stale routes of that family at once (RFC 4724 Section 4.2), which is correct exactly when Ze's routes are gone or unproven. The session that is open when the deferral ends keeps the bits of its OPEN |
| AC-12 | A peer whose session carries `ipv4/unicast`, IPv4 FlowSpec and EVPN, with graceful restart on and all three listed under `long-lived`. (a) The first start. (b) `request restart` under the conditions of AC-11 (a). (c) `request reboot`. (d) The same as (b), with `long-lived` alone, so that code 64 lists no family. (e) The same as (b), with `short-lived { restart-time 0; }` beside `long-lived`. (f) The same as (b), with `restart-time 5` and a stale time of 3600 for `ipv4/unicast`, and Ze back after 60 seconds. (g) The same as (f), with Ze back after 3700 seconds | (a) F is clear for all three families in code 64 and in code 71. (b) F is set for `ipv4/unicast` in both, and clear for FlowSpec and EVPN in both. (c) F is clear everywhere. (d) Code 64 is `0000`. In code 71 F is set for `ipv4/unicast` alone. (e) Code 64 has a Restart Time of 0 and lists all three families, with the F bits of (b) in both capabilities. (f) The same as (b). (g) F is clear everywhere: the grant expired after 3605 seconds. In every case, a family listed in both capabilities has the same F in both | The families, the Restart Time and the stale times of both capabilities are unchanged. What a helper keeps while the session is down does not depend on F: it follows from the capabilities of the session that was lost (D16 has the table for `long-lived` alone, where FRR keeps nothing) |
| AC-13 | A peer sends a Long-Lived Stale Time of 16777215 for `ipv4/unicast`, then its session goes down without a NOTIFICATION and its Restart Time runs out. `max-stale-time` for that family is (a) `60`, (b) unset, (c) `0`, (d) `16777215`; and (e) the peer sends 30 with `max-stale-time 60` | (a) Ze removes the peer's stale routes 60 seconds after the Restart Time ended, and the log named the peer, the family, 16777215 and 60. (b) The same at the default limit. (c) Ze removes them when the Restart Time ends. (d) Ze keeps them for the time the peer asked. (e) Ze removes them after 30 seconds and logs no lowering | A limit changed by a reload leaves a running timer alone and applies the next time the session goes down. A family not listed under `long-lived` keeps no long-lived stale routes, as today |
| AC-14 | A session where Ze advertised graceful restart and both sides have enhanced route refresh. Before Ze sent its End-of-RIB for `ipv4/unicast`: (a) the peer asks `bgp-rib`, internal and forked, for a refresh on the path that has no selecting owner; (b) the same with `rib from disable`; (c) the operator runs `clear bgp rib out`; (d) as (a), with `manual-eor`; (e) as (a), three times; (f) as (a), but the session ends first; (g) as (a), on a session where Ze did not advertise graceful restart; (h) as (a), on a session without enhanced route refresh; (i) the operator runs `request bgp reset peer-group soft out` for this peer and an established peer whose End-of-RIB was sent; (j) the operator runs `clear bgp rib out-excluding-owner` for another owner; (k) as (a), and also with `bgp-rib` as the selecting owner, while the startup hold (`bgp update-delay`) keeps the session, so before its peer-up event; (l) in the middle of a session with enhanced route refresh, a new prefix leaves before the BoRR of a refresh, and its sent event is applied after the caller of the refresh returned, for the callers of (a), (c), (i) and (j) and for a kept refresh; (m) as (l), but that sent event never comes, also because `bgp-rib` joined the session after the UPDATE left; (n) in the middle of a session with enhanced route refresh and with `bgp-rib` as the selecting owner, a reload writes a configured route just before the BoRR of a refresh, and its sent event is applied after that BoRR; (o) as (n), but that sent event never comes; (p) the operator runs `clear bgp rib out` in one network instance, for an address, a name, an AS or `*`, while two neighbors with `rib from disable` have one address, one in the default instance and one in `red` | (a) to (c): no route and no EoRR of that answer leave before the End-of-RIB; after it the peer receives BoRR, the routes, EoRR, in that order. The answer starts when `bgp-rib` gets the sent End-of-RIB event, and in (b) when the End-of-RIB is written. An End-of-RIB written as a raw packet gives `bgp-rib` no such event: the answer in (a) and (c) then starts within about 11 seconds, after one more BoRR that no route follows. In (a) and (c) a request that comes after the End-of-RIB was written and before `bgp-rib` applied its sent event waits in the same way, and no BoRR is asked for meanwhile. Another family whose End-of-RIB was sent is answered at once, in (a) and (c) once that event is applied. In (c) the command names the postponed family, why, and what ends the wait. The first answer always gives as the reason that Ze has not recorded all the routes that it sent on this session yet, also when the End-of-RIB is not sent. Once the engine refused the BoRR, the reason is that the End-of-RIB is not sent. (d) The answer follows the requested End-of-RIB. (e) One answer. (f) Nothing is sent, on this session or on the next one. A command that serves a session which ended meanwhile lists no postponed family, and `clear bgp rib out-excluding-owner` says that the session ended. (g) BoRR, routes, EoRR, once `bgp-rib` applied the sent event of the End-of-RIB. Without that event the answer leaves after about 11 seconds, after one more BoRR that no route follows, and each later refresh of that family in the session is answered at once. With `bgp-rib` as the selecting owner, at the start of a session, the BoRR can leave before the End-of-RIB. The routes and the EoRR leave only after `bgp-rib` applied that event, or 10 seconds after the BoRR without it. (h) The routes at once, with no marker: such a peer removes nothing, so nothing waits for that event. `bgp-rib` knows this from `bgp:negotiated`, and as the selecting owner from the engine's answer to the BoRR request. During the startup hold the peer gets the first table, and then the routes once more without markers. RFC 2918 does not owe the second. A session of (g) or (h) with `rib from disable` is answered at once, during the hold too. (i) The answer has `postponed` with the family and the reason of (c) for this peer. It has `replayed` for the other once the sent event of its End-of-RIB is applied, or when that peer needs no wait, and `postponed` before that. This peer gets its answer after the End-of-RIB, as in (a). (j) The command fails, names this peer and family and why, and names `clear bgp rib out` for them as the repair. It does the same after the End-of-RIB was sent, until its sent event is applied. The peer receives no route and no marker of this command, before or after the End-of-RIB. (k) Nothing leaves before the peer-up event. Then the peer receives the first routes, the End-of-RIB, BoRR, the routes, EoRR, in that order. One answer, however often it asked. With `bgp-rib` as the selecting owner, the routes after the BoRR and the EoRR wait as in (g). Without a selecting owner the whole answer waits as in (a), on a session of (g) or (h) too. A session that ends first is sent nothing, and nor is the next one. A request on a new session drops what an earlier session of the same neighbor asked for, also when `bgp-rib` gets no state event of it. (l) The BoRR leaves alone, and the commands of (c) and (i) name the family as postponed. Once the event is applied, the routes with the new prefix and one EoRR follow, with no second BoRR. In (j) the command waits for the event and succeeds. When that command runs while a refresh of the family waits, it sends its own pair of markers, and the refresh then starts again with a new BoRR. When two refreshes of the family run side by side while the event is missing, the whole refresh starts again about a second after the second BoRR. (m) 10 seconds after the BoRR the recorded routes leave and no EoRR does. Ze logs the reason and the repair, and the family stays owed. When that event or a later one of the session is applied, one whole new refresh follows without a request: BoRR, all routes, EoRR. The end of the session drops it. On a session that ran before `bgp-rib` joined it nothing stays owed, and a later event starts no refresh. In (j) the command fails when its 30 seconds end, and no route and no EoRR follow its BoRR. (n) The BoRR leaves alone, and the refresh holds back no other route. Within a second after the event is applied, the configured route and one EoRR follow, with no second BoRR. UPDATEs that carried only the selection are not waited for: with only their events missing, the routes and the EoRR leave at once. (o) 10 seconds after the BoRR the recorded configured routes leave and no EoRR does. Ze logs the reason and the repair, and the family stays owed as in (m); the worker of the neighbor sends that refresh. `request bgp rib refresh-selected` fails with that reason. (p) Only the neighbor of the instance that the line names gets BoRR, its routes and EoRR. The other one gets nothing. `clear bgp rib out *` in an instance with no peer answers zero counts, while a named selector that matches nothing is refused, and the refusal names the command that lists the peers of that instance. A selector that names a neighbor with nothing to resend is not refused | The initial routing update and its End-of-RIB are unchanged and are never postponed by a kept refresh. A plugin that subscribed to refresh events gets the event when it arrives |
| AC-15 | Ze is the helper of a peer that announced a Restart Time of 5 seconds, with `end-of-rib-wait 20`, and `bgp-gr` internal and forked. The peer is lost without a NOTIFICATION and returns after 2 seconds with F set for `ipv4/unicast` and `ipv6/unicast`. It then (a) sends half of its `ipv4/unicast` routes at once and its End-of-RIB 15 seconds after the loss; (b) sends the same half and never an End-of-RIB; (c) is lost again 5 seconds after its return; (d) as (b), with `bgp-gr` stopped after the return; (e) does not return at all; (f) as (b), for a family already in its long-lived period at the return | (a) Ze keeps every stale route until the End-of-RIB and then removes the ones not sent again. (b) Ze removes them 20 seconds after the return, keeps the half that was sent, and logs the peer and the two families. (c) The timer of the return never fires, and the new loss starts the Restart Time again. (d) `bgp-rib` removes them 25 seconds after the return. (e) Ze removes them when the 5 seconds end, as today. (f) The long-lived deadline of the family decides, and the return does not move it | A route the peer sent again is never removed by the timer. A family the peer lists without F, or does not list, loses its stale routes at the return (RFC 4724 Section 4.2). A route the operator marked with `request bgp rib mark-stale` keeps the time the operator gave |
| AC-16 | Ze is the helper of a peer with stale routes in `ipv4/unicast` and `ipv6/unicast` after a loss without a NOTIFICATION. (a) The operator runs `request bgp rib purge-stale <peer>`; the peer returns and sends its End-of-RIB for both families before the safety timer ends. (b) As (a), but the operator purges `ipv4/unicast` alone. (c) As (a), for a peer with a long-lived period whose Restart Time ends before it returns | In every case `show errors`, `ze doctor` and the log carry no `doctor-bgp-gr-rib-command-failed`, and `show rib bgp \| received \| status` no longer lists the peer under `gr-state` after the last End-of-RIB. (a) and (c) Another peer receives the withdrawal of every stale route at the purge. (b) It receives the `ipv4/unicast` withdrawals at the purge, and those of `ipv6/unicast` routes not sent again only after that family's End-of-RIB | A command that `bgp-rib` refuses for another reason is still reported. A purge of routes an operator marked with `request bgp rib mark-stale` still ends that cycle. The engine's own purge leaves no `gr-state` row |
| AC-26 | The two missing proofs of `RFC4724-4-2` (V2). (a) Ze ends a session with a NOTIFICATION that it sends: an operator's teardown, and the end of the hold timer. (b) A peer that sent two routes loses its TCP session, connects again and sends one of the two routes again. Before its End-of-RIB the session ends with a NOTIFICATION | (a) The `down` event carries `rpc.ReasonNotification`, the reason that makes `bgp-gr` retain nothing. A transport failure carries another reason. `TestCloseCauseReachesTheStateEvent` has positive and negative `RFC4724-4-2` tags and a discrimination record for each. (b) Both routes are gone from the real RIB. The test goes red when `purgeAllPrevious` is dropped from the NOTIFICATION branch of `onSessionDownPlan`, and that red run is recorded. After (a) and (b) an independent audit judges `RFC4724-4-2` again | A session that ends without a NOTIFICATION still retains its routes |
| AC-27 | A and B offer one prefix, and Ze retains A's route after A's session ended (D22). The client holds B's route unless a case says otherwise. In (a) to (d) and (q) the decision for A is known before B goes. (a) B withdraws the prefix, and the client is served by `bgp-rr`; (b) the same with `bgp-rs`; (c) each of the two with `bgp-rib` forked; (d) B's session ends without retention, in place of the withdrawal; (e) the client holds A's better route, and B announces a worse one; (f) A is back, has sent neither the prefix nor its End-of-RIB, and B withdraws; (g) A's route is in its long-lived period when B withdraws; (h) the client holds A's better route, B's is fresh, and A's long-lived period starts; (i) as (a), with A, B and the client in a network instance, and the default instance holding another route for the same prefix; (j) a client with a PATHS-LIMIT of 1 on an ADD-PATH session, as (a) and as (h); (k) B withdraws after A's session ended and before the decision to retain; (l) A's retention ends during the election, before the write, and in another run after the write and before `bgp-rib` records it; (m) A announces the prefix again during the election; (n) A's long-lived period starts between the ranking and the record of the sent copy; (o) as (a), and then a reload changes the client's export policy; (p) as (a), with an import policy of A replaced after A's route was admitted; (q) as (a), with no route of A retained; (r) B's session ends while `bgp-gr` handles the end of A's session and its cleanup runs, with `bgp-rr` and with `bgp-rs`, with `bgp-gr` and `bgp-rib` internal and forked, at a first loss, at a first loss of a family listed only in `long-lived` (with a client that has LLGR and an external one that does not), and at a second loss before End-of-RIB; (s) `bgp-rib` ends while a client holds A's retained route, sent by an election, and in another run held since the loss, and then `bgp-rib` runs again; (t) the client holds A's better route when A is lost for the first time, for a family listed only in `long-lived`, with and without LLGR at the client, with and without a fresh route of B; (u) the same four at a second loss, while the long-lived period of the first one runs; (v) a client with a PATHS-LIMIT of 1 holds A's path, and an election for it runs after A's session ended and before its receipt closes, at the losses of (t) and (u); (w) a process refuses the end of A's session, or fails or times out while handling it, with the client holding B's route as in (k), and in another run holding A's as in (t); (x) the client holds A's route, and A's session ends while `bgp-rib` ends, and in another run after it ended; (y) the client holds B's routes for several prefixes that a third source offers too, B leaves, and an export filter in its own process, which is asked about each of these routes, never answers: in one run with `on-error reject`, in another with `on-error accept`; (z) a client with LLGR of `bgp-rs`, and one of `bgp-rr`, holds A's long-lived stale route and sends ROUTE-REFRESH on a session with enhanced route refresh, in one run with nothing owed and in another while an election still owes the prefix; the same two runs with `clear bgp rib out` in place of the ROUTE-REFRESH; and, from phase 5i, the second run with `clear bgp rib out-excluding-owner`, naming another owner than the client; (aa) a client of `bgp-rs` holds several routes on a session with enhanced route refresh, no election owes any of them, and an export filter with `on-error reject` gives no answer for one: once with a ROUTE-REFRESH, once with `clear bgp rib out`, once with the peer-group soft reset, and then again after the filter answers; in more runs the filter hangs, with `on-error reject` and with `accept`, or answers with a rejection. `refresh-filter-without-answer.ci` carries the ROUTE-REFRESH, `clear bgp rib out` and the refresh after the filter answers again. The unit tests carry these too, and alone the peer-group soft reset, the filter that hangs and the rejection | (aa) The client receives BoRR and the other routes, no EoRR and no withdrawal, and still holds the route. Ze does not offer that route again by itself. `clear bgp rib out` answers with an error that names the client, the family and the filter. The peer-group soft reset gives the client the result `failed` with the same reason, and Ze logs it for the ROUTE-REFRESH. The next refresh after the filter answers sends BoRR, every route and one EoRR. When the filter hangs, Ze waits for it once in the refresh of one family, 5 seconds. After that each question to a filter plugin fails at once and that filter's `on-error` applies. A route that needs no such filter is still sent, and so is one whose filters have `on-error accept`, without their changes. No EoRR leaves when any route stayed neither sent nor withdrawn. When every route was sent, the EoRR follows. When the filter answers with a rejection, the client receives the withdrawal and the EoRR. (z) The client receives BoRR, the route with LLGR_STALE, and EoRR, and still holds the route after the EoRR. In the second run its other routes are sent too, the EoRR follows the election, and the client ends with the election's answer or with the same route sent again. `clear bgp rib out` names the family as postponed there. `clear bgp rib out-excluding-owner` never does: when the election decides within 30 seconds it succeeds, and the EoRR follows. Otherwise it fails, names the client, and sends no EoRR. (y) One round has one allowance of 5 seconds for questions without an answer. Once it is spent, each further question to a plugin fails at once, and the filter's own `on-error` applies. With `on-error reject` the client receives the withdrawal of each of these prefixes. They come back at their next change, or by "The repair by hand" in "D26: the design" once the filter answers. With `on-error accept` it receives the third source's routes, without that filter's changes. Its session stays up in both runs. A route that needs no plugin's filter is still judged. The other cases: (a) to (d) The client receives A's route and never a withdrawal. When the retention ends and no other route is left, it receives the withdrawal. (e) The client stays on A's route. (f) When A's new graceful restart capability lists the family with F set, the client receives A's old route, and after A's End-of-RIB the withdrawal if A did not send the prefix. Otherwise A's old routes went at its return (`RFC4724-4.2-8`), and the client receives the withdrawal. (g) A client with LLGR receives A's route with LLGR_STALE. An internal client without LLGR and with `advertise-llgr-stale enable` receives it with NO_EXPORT and LOCAL_PREF 0. Any other client receives the withdrawal, or the next route it may have. (h) Every client ends on B's route, with or without LLGR. (i) The client receives A's route of its own instance. (j) The same as (a) and as (h), and the client never holds two paths. (k) The election does not wait: the client receives the next route or the withdrawal. If A's routes are retained, it receives A's route once every plugin has handled the end of A's session, with no other event. If not, it receives nothing more. No other prefix waits. When a forked `bgp-gr` in (r) exceeds its delivery timeout during the end of A's session, no election sends A's route: the client keeps the next route or the withdrawal. That `bgp-gr` is then stopped. When a peer configures `long-lived`, each prefix that an election decides after that ends in the withdrawal, also where another source offers it (R-50). (l) The client ends with no route, or with the next one. (m) The client ends on A's new route. (n) A client with LLGR ends with a marked route, and one without ends with none. (o) The client keeps A's route when the new policy permits it, and loses it when it does not. (p) and (q) The client receives the withdrawal. (r) The cleanup ends without reaching its time limit, its purge is sent, and nothing is reported under `doctor-bgp-gr-rib-command-failed`. The client ends on A's route. For the family listed only in `long-lived`, the client with LLGR ends on A's route marked LLGR_STALE and never holds it unmarked, the client without LLGR never receives it, and a route with NO_LLGR reaches neither. (s) The client receives the withdrawal. After the restart it receives a live source's route once that source sends it again, and never A's old route. When the whole daemon stops, no withdrawal precedes the end of the session. (t) and (u) With no other event after the receipt closed: where B has a route, every client ends on it. Where B has none, a client with LLGR ends on A's route marked LLGR_STALE, and one that may not hold it ends with no route. (v) The client never holds two paths, and after the receipt closed it ends as in (t). (w) No election sends A's route or leaves a client on it. In the first run the client keeps the next route or the withdrawal. In the second, once the receipt closed, every client ends on the next route or the withdrawal, with and without LLGR, with and without a PATHS-LIMIT, and whether the failure came before or after `bgp-gr` published its verdict. In both runs the outcome is the withdrawal alone, also where another source offers the prefix, when the stopped process is `bgp-gr` and a peer configures `long-lived` (R-50). There, once `bgp-gr` runs again and the operator asks the third source for its routes again, or resets the client's session, the client receives the third source's route for a prefix that A does not offer. In a third run the family has a Restart Time and a long-lived period, the client holds A's route, a process other than `bgp-gr` fails after the verdict, and no election runs before the Restart Time ends: when the long-lived period starts from its timer, every client ends on the next route or the withdrawal. In a fourth run A comes back after the failure and announces the prefix: the client can be given A's new route. (x) No client holds A's route once both ends are handled. It received the next route or the withdrawal, or its session was reset because no process answers elections. That reset reaches every Established client that has the family, also one that holds no route of A. In (h), (t) and (u) the client can hold several routes of A: each one is decided, a route left to an election does not stop the next one, and nothing is reported under `doctor-bgp-gr-rib-command-failed` | An election among live sources sends what it sends today, at the same cost. A route that the export rules refuse for a client is not sent to it. A copy equal to what the client holds is not sent again |
| AC-28 | A peer with a long-lived period is lost for the first time, and its Restart Time ends. Another source has routes in the same family, and Ze originates one (D23). (a) An ordinary neighbor, which the stale mark reaches; the other source is one of them. (b) A client of `bgp-rr` or `bgp-rs`, which the mark does not reach. (a) and (b) were Established, with their initial routes sent, before the period began. (c) A client whose replay is in progress at that moment, or that connects at that moment. (d) One stale route of (b) cannot be sent. Each case holds with `bgp-gr` internal and forked, and with `bgp-rib` internal. (a) and (b) also hold with `bgp-rib` forked, when `readvertise` ends within the delivery timeout of 5 seconds (R-43) | (a) and (b) The neighbor receives each stale route it may hold once, with LLGR_STALE. When another route replaces it, the neighbor receives that route once instead. (c) The replay is completed, no route is missing after it, and each stale route the client may hold ends with LLGR_STALE. The client can receive a stale route twice. (a), (b) and (c) Because the period began, the neighbor receives no other route that did not change, whatever its source, the routes that Ze originates included. (d) Every other stale route is still sent, and `doctor-bgp-gr-rib-command-failed` reports the failure | A neighbor that must not hold a long-lived stale route receives its withdrawal, or the route that replaces it, as today. `clear bgp rib out-excluding-owner` still sends the whole family |
| AC-30 | A is back after a restart, and Ze still holds stale routes of A. Another source has left, and its departure has more than 500 prefixes at one client of `bgp-rs`. A's End-of-RIB arrives between two election rounds of that departure (D24). (a) `bgp-gr` is internal. (b) `bgp-gr` is forked, a peer configures `long-lived`, a third source has an eligible route for some of the departing prefixes, and the departure completes within the delivery timeout of 5 seconds. This case needs D26 too | In both cases the departure completes, and A's routes that are still stale are removed at the End-of-RIB and withdrawn from the client. In (b) the client ends on the third source's route for each prefix that this source offers, and no filter question reaches its time limit. No cleanup reaches its time limit, no delivery times out, and nothing is reported under `doctor-bgp-gr-rib-command-failed` | A route that A sent again before its End-of-RIB stays. When `bgp-rib` has not applied that UPDATE yet, AC-31 (a) holds this and not AC-30, because D24 can land without D25. The end of A's session is still handled after every End-of-RIB that A sent before it |
| AC-31 | `bgp-rib` still has UPDATEs of A in its queue when `bgp-gr` acts for A (D25). (a) A is back, sent a stale route again, and then its End-of-RIB. (b) A's session ends without a NOTIFICATION right after an UPDATE with a new route, and in another run right after one that changes a route Ze already holds. The client is an ordinary one, one of `bgp-rs`, and one of `bgp-rr`. (c) As (a) and (b), after an earlier event of `bgp-rib` failed; the client of (a) is an ordinary one. (d) As (a) and (b), and the queue does not empty within 30 seconds. (e) As (a) and (b), with `bgp-rib` forked, and with `bgp-gr` forked and the queue empty within 5 seconds | (a) The route stays, and the client receives no withdrawal of it. A stale route that A did not send again is withdrawn. (b) Ze retains the route with the attributes of the last UPDATE, and the client receives no withdrawal. (c) The same as (a) and (b). For a client of `bgp-rs` or `bgp-rr`, the withdrawal of a stale route needs an election, and after such a failure Ze resets that client's session, today and after this change (R-48). (d) The command is refused and `doctor-bgp-gr-rib-command-failed` reports it. In (a) `bgp-gr` asks for the purge again, after 1 second and then with a pause that doubles up to 30 seconds. Once `bgp-rib` has handled its queue, a repeat removes what is still stale, and the client receives its withdrawal. When `bgp-gr` stops before that, the safety timer of `bgp-rib` removes it. In (b) nothing is retained: `bgp-gr` publishes an empty verdict, and no client keeps a route of A once the end is handled. (e) The same as (a) and (b) | A command that does not declare the wait runs at once, as today. `clear bgp rib out` still refuses after a failed event. A plugin that declares nothing sees no change |
| AC-32 | A plugin in its own process has a filter in a neighbor's export list (D26). (a) The filter declares `on-error reject`. The plugin's event handler is held while Ze sends a route to that neighbor. The hold has no time limit of its own, and it is released only once the filter was asked. (b) The plugin is `bgp-gr`, a family is listed only in `long-lived`, and A's session is lost while a client of `bgp-rs` and one of `bgp-rr`, both with LLGR, hold A's route. `bgp-rib` is internal, and in another run it is forked too, with so few routes that each of its commands ends within the 5 seconds (R-43). (c) `bgp-rib` answers the ROUTE-REFRESH of a neighbor inside its handler, while `bgp-gr` waits for the queue of `bgp-rib` (after D25). (d) The filter itself is held past its time limit, until the worker has no room. (e) The plugin stops while a question runs and others wait. (f) Several questions arrive, and a configuration, an OPEN and the start of a session come before some of them | (a) The filter judges the route while the handler still runs, and the route leaves within the time limit of the question. With the fault present the filter is never asked, the question reaches its time limit, and `on-error reject` keeps the route from the neighbor. (b) Both clients receive A's route with LLGR_STALE, no filter question and no delivery reach their time limits, and `bgp-gr` keeps running. (c) The neighbor gets its answer, and the command of `bgp-gr` runs before its time limit. (d) A question without room is dropped with a warning, its routes take the filter's `on-error`, and the connection and the events of the plugin go on. (e) `Run` returns, no goroutine stays, and each open question fails on the engine's side. (f) They are answered one at a time in the order they came, and each one sees every configuration, OPEN and session start that the engine waited for before it asked | An internal plugin is asked as today. The message, the batches and the 5 seconds do not change. A plugin without a filter starts no worker. A plugin in another language is not changed |
| AC-33 | A peer whose session carries `ipv4/unicast` and `ipv6/unicast`, with `short-lived` and both families under `long-lived`. In (a) to (d) there is no `fib` block and BGP is the only protocol, so no FIB writer runs (D16, C-2). (a) `forwarding-state-always [ ipv4/unicast ]`, first start. (b) The same, after `request restart`. (c) Without the setting, after `request restart`. (d) The setting names a family the session does not carry, or one that neither capability lists. (e) The setting is on, and `ze doctor` runs with each of these: (e1) `fib { kernel { } }`, with `flush-on-stop` absent and with it true; (e2) no `fib` block and a `static` route, and the same with `ospf`; (e3) as (e2), with `fib { dummy { } }`; (e4) as (e2), with `rib { fib-withhold [ bgp ] }`; (e5) no `fib` block, and BGP as the only protocol; (e6) a router that forwards through VPP: `interface { backend vpp; }` and a `static` route; (e7) as (e1), with `ipv4/mpls-label` in the session and under the setting | (a) F is set for `ipv4/unicast` and clear for `ipv6/unicast`, in code 64 and in code 71. The Restart State bit is clear. (b) The same F bits, with the Restart State bit set. (c) The Restart State bit is set, and F is clear for both families in both capabilities. (d) Refused by a commit, by the start and by `ze config validate`, with the peer and the family named. After the refused commit the running configuration is unchanged. The refused start exits 1. (e) In (e1), (e2), (e6) and (e7) `ze doctor` warns under `doctor-bgp-gr-forwarding-state-always`, names the peer and the family, and gives the three fixes. In (e3), (e4) and (e5) it does not warn | The families, the Restart Time and the stale times of both capabilities do not change. A family not named follows "The rule for F". Internal and forked `bgp-gr` send the same bytes |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 2 | Runs `clear bgp` on an FRR GR neighbour (sending Cease NOTIFICATION) | peer NOTIFICATION -> `peer_close.go` `ReasonNotification` -> `gr.go` `ReasonForbidsRetention` -> RIB flush & onward withdraw | `test/interop/scenarios/bgp-graceful-restart-frr/` |
| 5 | Runs `clear bgp rib out` toward a `manual-eor` peer before its End-of-RIB (D12) | The BoRR is refused by name -> the command says "postponed" -> the End-of-RIB is requested -> BoRR, routes, EoRR | `test/plugin/refresh-before-end-of-rib.ci` |
| 6 | Runs `request restart` on a router with unicast and FlowSpec sessions (D11, D16) | stop: grant and record -> start: evidence and declared families -> F per family in both capabilities -> the peer keeps the unicast routes and drops the FlowSpec rules | `test/plugin/gr-restart-forwarding-bit-per-family.ci`, `test/interop/scenarios/bgp-gr-restart-bits-frr/`, `test/interop/scenarios/bgp-gr-restart-bits-bird/` |
| 7 | Sets `max-stale-time` for a peer that asks for 194 days (D17) | received time -> smaller value -> timer -> purge | `test/plugin/llgr-received-stale-time-limit.ci` |
| 8 | Restarts a neighbor that needs minutes before it advertises again (D18) | loss -> stale routes -> return -> `end-of-rib-wait` -> End-of-RIB | `test/plugin/gr-helper-keeps-stale-after-return.ci`, `test/interop/scenarios/bgp-gr-helper-timers-frr/`, `test/interop/scenarios/bgp-gr-helper-timers-bird/` |
| 9 | Removes the stale routes of a restarting peer by hand (D19) | `purge-stale` -> routes withdrawn, cycle kept -> return -> End-of-RIB -> cycle released with no error | `test/plugin/gr-manual-purge-before-end-of-rib.ci` |
| 10 | Restarts one of two neighbors that offer a prefix to the clients of a route server or route reflector, while the other one withdraws it (D22) | withdrawal -> election -> retained route under its lease -> client; end of retention -> purge -> election -> withdrawal | `test/plugin/gr-election-keeps-retained-route.ci`, `test/plugin/gr-election-keeps-retained-route-rr.ci`, `test/interop/scenarios/bgp-gr-helper-timers-frr/` |
| 11 | Watches a neighbor's log while another neighbor stays down past its Restart Time (D23) | stale mark -> `readvertise` -> each stale route once, nothing else | `test/plugin/llgr-start-sends-each-route-once.ci` |
| 12 | Restarts one route server member while another one leaves (D24) | End-of-RIB queued -> purge, beside the election rounds of the departure -> both sets of routes gone from the clients | `test/plugin/gr-eor-during-departure.ci` |
| 13 | Pulls the cable of a neighbor that has just announced a route (D25) | UPDATE queued -> session lost -> `retain-routes` waits -> route retained -> the client keeps it | `TestDownRetainsAQueuedRouteForAnOrdinaryClient`, `test/plugin/gr-queued-update-retained.ci` |
| 14 | Runs `bgp-gr` in its own process, with `long-lived` configured, and loses a neighbor (D26) | loss -> handler of `bgp-gr` -> resend -> `llgr-egress` answers beside the handler -> the clients hold the marked route, and `bgp-gr` runs on | `test/plugin/llgr-start-at-loss-forked.ci`, `test/plugin/llgr-start-at-loss-forked-rib.ci` |
| 15 | Restarts a route reflector that forwards no traffic, with `forwarding-state-always` for its families (D16, C-2) | setting -> F in both capabilities of the OPEN -> the peers keep its routes until its End-of-RIB | `test/plugin/gr-forwarding-state-always.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestForwardingStateAlwaysSetsBothCapabilities` | `internal/component/bgp/plugins/gr/` | AC-33 (a) to (c): the two configured values carry F for the named family alone. With `long-lived` alone the bit is in code 71 and code 64 stays `0000`. A peer's block without the setting replaces a group's block with it | new |
| `TestForwardingStateAlwaysRefusesUnofferedFamily` | `internal/component/bgp/plugins/gr/` | AC-33 (d): both refusals name the peer and the family. `TestForwardingStateAlwaysRefusalSaysHowToOfferTheFamily` holds the fix when `short-lived` has a family list, and `TestForwardingStateAlwaysRefusalNamesTheInstance` the network instance | new |
| `TestDoctorForwardingStateAlwaysOnForwardingRouter` | `internal/component/bgp/plugins/gr/` | AC-33 (e), on a test writer and a test route producer under `registry.Snapshot`. A warning when the writer declares the family and will run: chosen in the configuration, also when it flushes at the stop (e1), or added for the producer with no `fib` block (e2). None when another writer that declares no family is chosen beside the producer (e3), when `bgp` is withheld (e4), when nothing loads a writer (e5), or when the writer declares another family. `TestDoctorForwardingStateAlwaysFollowsTheForwardingTable` beside it holds (e6) and (e7): a writer that declares a family and preserves nothing, and a labeled unicast family | new |
| `TestForwardingStatePreservedAsksWritersThatRun` | `internal/component/plugin/registry/` and `internal/plugins/fib/kernel/` | D16, "The writer that runs": only a writer that the caller names is asked. `fib-kernel` says yes without a section, yes with a section and no `flush-on-stop`, and no with it true or malformed. A registered plane that will not run is not asked, also when it would say yes. No writer means no. Red before the fix | new |
| `TestFibVPPDeclaresItsFamiliesAndPreservesNone` | `internal/plugins/fib/vpp/` | D16 and AC-33 (e6): the shipped registration of `fib-vpp` declares IPv4 and IPv6 unicast, and no family counts as preserved for it | new |
| `TestForwardingStateHeldDoesNotAskAPlaneThatDoesNotRun`, `TestWritersDeclaringFamilyIgnoresTheStop` | `internal/component/plugin/registry/` | D16 and C-2: a preserving plane that will not run is not asked about routes and causes no error. A writer that flushes at the stop still declares its families | new |
| `TestSetFBitInLongLivedCapability` | `internal/component/bgp/grmarker/` | AC-12: the F bit is set in the bytes of code 71 for the preserved family alone, and the reserved bits and the stale times do not change | new |
| `TestFIBWritersThatWillRunMatchBoot` | `internal/component/config/infra/` | D16 and C-2, in phase 5b: the shared answer is the written writer, the writer added for a producer, the chosen one alone beside a producer, a writer given with `--plugin`, and none for BGP alone. The existing tests of `kernelcap.kernelFIBLoads` pass unchanged on top of it | new |
| `TestFIBWritersThatWillRunAskBoot` | `internal/component/plugin/server/` | D16, AC-11 (t): for eleven configurations the shared answer is the set of writers that the selection of the start loads. When a program of another party has the name of a FIB writer, both are empty | new |
| `TestStopRecordsWhatTheRunningWritersHold` | `internal/component/bgp/config/` | AC-11 (s) and (t) at the stop, on test planes: the stop writes a valid record when the plane that keeps its routes runs. It writes none when a reload kept another writer, when no writer of Ze runs, and when nobody says what runs, which alone is reported. The window and the Restart State bit stay | new |
| `TestSecondRestartDuringSelectionWritesNoRecord` | `internal/component/bgp/config/` | AC-11 (q): a second stop during the route selection of a restarting start writes no record, with every route in the kernel and with one lost. The window and the restart are still recorded. `TestSelectsAfterRestartUntilEveryInstanceIsDone` in `internal/component/bgp/reactor/` holds when that selection is over, in every network instance | new |
| `TestForwardingStateBitNeedsEveryWriterOfTheFamily`, `TestPreservedFamiliesNeedEveryWriterOfTheFamily` | `internal/component/bgp/reactor/` and `internal/component/plugin/registry/` | AC-11 (r): a family that one running writer keeps and another one loses is not preserved, and F stays clear for it | new |
| `TestForwardingStateBitOfLabeledUnicast` | `internal/component/bgp/reactor/` | "The rule for F", conditions 3 to 5, for unicast and labeled unicast in one forwarding table, reading code 64, code 71 and the logged causes. With every route kept, F is set for both, for IPv4 and for IPv6. AC-11 (u): a lost unicast route clears F for both, and so does a lost labeled one. Condition 5: when the selection of one family ends and removes a route of the last run, F is clear for the other family too, and it stays set there when nothing was removed. A second writer that loses the table, or no writer that has it, clears F for both | new |
| `TestLostRouteCountsForEveryFamilyOfItsTable` | `internal/component/bgp/retainedroutes/` | "The rule for F", condition 4, AC-11 (u): a lost best path, aggregate, labeled route or VPN import counts for unicast and labeled unicast of its address family, in the instance whose table held it. It counts for no other address family and no other instance | new |
| `TestFamilyEndCountsForTheOtherFamilyOfItsTable` | `internal/component/bgp/retainedroutes/` | "The rule for F", condition 5: the selection of unicast ends before that of labeled unicast, and the reverse. When that end removes a route of the last run, the family that still waits no longer counts as kept, already while the route is removed. When it removes nothing, the other family stays kept. IPv6 and another instance are left alone | new |
| `TestInstanceThatChangesTableLosesItsRestartGrant`, `TestInstanceWhoseDeviceIsMadeAgainClaimsNoForwarding` | `internal/component/bgp/reactor/` | "The rule for F" in a named network instance: another table drops the grant, and a refused reload keeps it. A VRF device made again clears F, with the same table and after an undone move. The same reload with the device untouched keeps F | new |
| `TestForwardingStateClearIsLoggedForTheRestartAlone`, `TestStartWithoutHookNamesTheRecordAndNotTheWriter`, `TestConfiguredForwardingStateBitStays` | `internal/component/bgp/reactor/` | The log line of a clear F: written for a peer that is still owed R while the window is open, and not after. A start whose FIB writers nobody read is not blamed on them. A bit that the configured value sets stays, and nothing is logged for it | new |
| `TestForwardingStateBitNeedsRecordOfThisBoot` | `internal/component/bgp/reactor/` | AC-11: cases (a) to (p) drive the start with a store fake, an injected boot identity, a fake clock and a test plane under `registry.Snapshot` that holds every route, lacks one, or fails to list, and read the GR capability bytes `pluginCapabilitySnapshot` builds: F for both families in (a), (h) and (l), for `ipv6/unicast` alone in (g), (m) and (p), for none in the other cases; (k) runs with `max-delay 0` in the instance of the session, and once more in another instance, where F stays set for both; in (l) and (m) a test route producer makes Ze add the test plane as its writer, and (l) also runs the stop, so that the record is written for a loaded writer; (n) has no producer, and (o) chooses a second test writer that preserves nothing; R as the child says. Untagged: the Section 4.1 sentence ("can be set only if the forwarding state has indeed been preserved") uses no RFC 2119 keyword and has no requirement row in `standards/rfc/short/rfc4724.md`, where it stands in the constraints table; the enforcing code quotes it | new |
| `TestRestartWindowCountsLongLivedStaleTime` | `internal/component/bgp/grmarker/` | AC-12 (f) and (g): the window is the largest sum for one family of one peer; a family only in code 71 counts with a Restart Time of zero; the times of two peers or two families are never added together; both capabilities at zero give no window | new |
| `TestForwardingStateBitPerFamily` | `internal/component/bgp/reactor/` | AC-12: cases (a) to (g) on a test plane that declares `ipv4/unicast` alone, reading the bytes of code 64 and code 71: F is set only for that family, only after a preserved restart, and is equal in both capabilities for every shared family. AC-11 (g): a prefix that is missing in one network instance clears F toward the sessions of that instance, and a session of another instance keeps it | new |
| `TestKernelPlaneDeclaresOnlyFamiliesItKeeps` | `internal/plugins/fib/kernel/` (Linux integration) | AC-12: for each family the kernel plane declares, a route programmed by one run is still in the kernel when the next run starts; FlowSpec, EVPN and VPN families are not declared | new |
| `TestLLGRConfiguredValueCarriesFClear` | `internal/component/bgp/plugins/gr/` | AC-12 (a): the configured code 71 value has F clear and the reserved bits zero for every family. The review reports two existing tests tagged `RFC9494-3.1-2` that assert the octet is exactly `0x80`. That row is about the reserved bits, so those tests keep that assertion and change only the one on F, after `ze-test-judge` judged the change | new |
| `TestRFC9494ReceivedStaleTimeIsLimited` | `internal/component/bgp/plugins/gr/` | AC-13: cases (a) to (e) on a fake clock, for a family in the peer's GR capability and for one that enters the long-lived period at once, and a reload that changes the limit while a timer runs (tagged `RFC9494-4.2-11` and `RFC9494-4.2-12`) | new |
| `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt` | `internal/component/bgp/plugins/rib/` | AC-14 (a), (c) to (j) on a fake engine and a fake clock: nothing is sent while the marker request answers "End-of-RIB not sent yet", then BoRR, routes and EoRR once, when the sent End-of-RIB event arrives. Without that event, `TestPostponedRefreshWithoutTheSentEvent` beside it proves a BoRR request every 10 seconds, and a new BoRR with the whole answer one second after an accepted one; one kept entry per family; dropped with the session; the two commands that postpone name the family; for (j) `clear bgp rib out-excluding-owner` fails, names the destination and keeps nothing, which is green before the change (tagged `RFC7313-4-6`, `RFC7313-4-1` and `RFC7313-4-13`) | new |
| `TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB` | `internal/component/bgp/plugins/rib/` | AC-14 (k), `bgp-rib` as the selecting owner, on the structured and the JSON events: two requests before the peer-up event. The first route leaves, a BoRR is refused, the readiness report leaves, and then one BoRR, the route and one EoRR (tagged `RFC7313-4-6` and `RFC2918-4-3`) | new |
| `TestRefreshWaitsForRoutesSentBeforeTheBoRR`, `TestKeptRefreshWaitsForRoutesSentBeforeItsBoRR`, `TestOwnerExcludedResendWaitsForRoutesSentBeforeTheBoRR`, `TestOwnerExcludedResendRestartsRefreshThatWaits`, `TestSecondRefreshBesideOneThatWaitsIsAnsweredSoon`, `TestRefreshWhoseSentEventNeverComesEndsWithoutEoRR`, `TestRefreshIsSentAgainAfterLateEvent`, `TestRefreshOfSessionJoinedLateSendsNoEoRR` | `internal/component/bgp/plugins/rib/rib_refresh_sent_order_test.go` | AC-14 (l) and (m), the owed refresh included, on a fake engine that names the last UPDATE in its answer to the BoRR. The sent event is applied after the caller returned, in the first test through the structured and the JSON handler | new (`816a3c21ba`), green in lane 99, red with their breaks there |
| `TestOrdinaryRefreshWaitsForConfiguredRouteOfReload`, `TestOrdinaryRefreshNeedsNoEventOfSelectedRoutes`, `TestOrdinaryRefreshWithoutSentEventSendsNoEoRR`, `TestOrdinaryRefreshIsSentAgainAfterLateEvent` | `internal/component/bgp/plugins/rib/rib_refresh_sent_order_test.go` | AC-14 (n), the first test on both delivery rails, and AC-14 (o) with the owed refresh | new (`816a3c21ba`), green in lane 99, red with their breaks there |
| `TestBoRRNamesTheLastUpdateOfItsSession`, `TestSelectedBoRRNamesTheLastUpdate`, `TestSelectedBoRRLeavesOutSelectedOutput` | `internal/component/bgp/reactor/bound_marker_last_update_test.go` | AC-14 (l) and (n), the half of the engine: the answer to a BoRR names the last UPDATE of that session, and not of another one. The second test does the same for the answer of `SelectRefresh`, also after the JSON framing that a forked `bgp-rib` reads. The third shows that this answer leaves out the UPDATEs of the selecting owner, and that the bound one does not. The answer to an EoRR names none | new (`816a3c21ba`), green in lane 99, red with their breaks there |
| `TestClearRIBOutStaysInItsNetworkInstance`, `TestClearRIBOutAsksTheReactorForItsInstance` | `internal/component/bgp/reactor/`, `internal/component/bgp/plugins/cmd/rib/` | AC-14 (p). The first reads the wire of both neighbors, for a clear in each instance by address, name, AS and `*`. The second types the command, bare, for `red` and with a family, and reads which instance the reactor is asked for and what the refusal names | new (`816a3c21ba`), green in lane 99, red with their breaks there |
| `TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner` | `internal/component/bgp/plugins/rib/` | AC-14 (k), `bgp-rib` not the selecting owner, on both kinds of event: nothing leaves before the End-of-RIB, and one whole answer after it for two requests (tagged `RFC7313-4-6` and `RFC2918-4-3`) | new |
| `TestRefreshBeforePeerUpEndsWithItsSession` | `internal/component/bgp/plugins/rib/` | AC-14 (k): a session that ends before its peer-up event leaves nothing behind, and the next one is sent nothing. A session with `rib from disable` gets no answer of `bgp-rib` | new |
| `TestRefreshWithoutPeerStateKeepsOneSession` | `internal/component/bgp/plugins/rib/` | AC-14 (k): without a state event, a request on a new session drops what the earlier session asked for. What another neighbor asked for stays | new |
| `TestRefreshWaitsForSentConfiguredRoute` | `internal/component/bgp/plugins/rib/` | AC-14 (g) and (k), with and without graceful restart, on both kinds of event: no EoRR leaves before a configured route whose sent event is late. One BoRR. The readiness report, a new route and an event settlement do not wait | new |
| `TestRefreshIsAnsweredWithoutSentEndOfRIB` | `internal/component/bgp/plugins/rib/` | AC-14 (g): without the sent event the answer leaves 10 seconds after the BoRR, with no second BoRR. A later refresh of the session is answered at once | new |
| `TestRefreshAfterLateEndOfRIB` | `internal/component/bgp/plugins/rib/` | AC-14 (d), `bgp-rib` as the selecting owner: the End-of-RIB leaves after a minute. Nothing of the refresh leaves before it. Then the refresh waits as at the start of a session | new |
| `TestRefreshThatWaitsForNoSentEvent` | `internal/component/bgp/plugins/rib/` | AC-14 (h), and a session that was up before `bgp-rib` joined it: the answer leaves at once | new |
| `TestRefreshAskedAgainWhileItWaits` | `internal/component/bgp/plugins/rib/` | AC-14 (e), `bgp-rib` as the selecting owner: three requests while the refresh waits for the sent event get one BoRR, one answer and one EoRR | new |
| `TestPrefixRequestPassesWaitingRefresh` | `internal/component/bgp/plugins/rib/` | D12: `request bgp rib refresh-selected` for one prefix writes it and answers at once, while a refresh waits for the sent event or for a withheld End-of-RIB | new |
| `TestWaitForSentEventIsNoFault` | `internal/component/bgp/plugins/rib/` | D12: the status names the wait, with no warning and no doctor finding. A real failure that comes meanwhile is raised at once | new |
| `TestWaitingRefreshKeepsRealFailure` | `internal/component/bgp/plugins/rib/` | D12: while route batches fail beside a refresh that waits, the status and the doctor name the real failure. The warning is raised once, stays through the end of the wait, and is cleared once when the batches leave again | new |
| `TestFailureBesideWaitingRefreshEnds` | `internal/component/bgp/plugins/rib/` | D12: a failure of a route batch, or of the BoRR, that ends while the refresh waits clears the warning once. The status names the wait again | new |
| `TestSourceReleaseConvergesBesideWaitingRefresh` | `internal/component/bgp/plugins/rib/` | D12: while a route is on its way beside a refresh that waits for the sent event or for a withheld End-of-RIB, the release of a source answers that the output converges. It fails once the route cannot leave | new |
| `TestWaitingRefreshIsNoFailedDestination` | `internal/component/bgp/plugins/rib/` | D12: `ze_rib_selected_failed_destinations` is 0 during the wait, and 1 once a route batch fails | new |
| `TestRefreshWithoutSelectingOwnerWaitsForSentEvent` | `internal/component/bgp/plugins/rib/` | AC-14 (a) and (g), `bgp-rib` not the selecting owner, on both kinds of event, also while the route selection is deferred: no BoRR is asked for before the sent events are applied. Then one BoRR, the route and one EoRR for two requests. A later refresh is answered at once | new |
| `TestRefreshWithoutSelectingOwnerWaitsOnce` | `internal/component/bgp/plugins/rib/` | AC-14 (g), `bgp-rib` not the selecting owner: without the sent event the answer leaves after 11 seconds, after one more BoRR that no route follows. A later refresh is answered at once, with one BoRR | new |
| `TestRefreshWithoutSelectingOwnerThatDoesNotWait` | `internal/component/bgp/plugins/rib/` | AC-14 (h), `bgp-rib` not the selecting owner, also when an earlier session had enhanced route refresh; and a session that was up before `bgp-rib` joined it: the answer leaves at once | new |
| `TestClearRIBOutWaitsForSentEvent` | `internal/component/bgp/plugins/rib/` | AC-14 (c): the command, run after the End-of-RIB was sent and before its sent event is applied, reports the family as postponed and sends nothing. After the event the neighbor gets BoRR, the route and EoRR once, and the next command is answered at once | new |
| `TestRefreshOfEndedSessionIsNotPostponed` | `internal/component/bgp/plugins/rib/` | AC-14 (f): a command that serves a session which ended meanwhile lists no postponed family, and `clear bgp rib out-excluding-owner` says that the session ended | new |
| `TestOwnerExcludedResendFailsBeforeSentEvent` | `internal/component/bgp/plugins/rib/` | AC-14 (j): before the sent event is applied the command fails at once, sends nothing, keeps nothing and names the repair. The repair ends the wait without the event, and the command then succeeds | new |
| `TestPeerGroupResetReportsPostponed` | `internal/component/bgp/plugins/cmd/peer/` | AC-14 (i) at the reader: the result `postponed` is printed with its reason; a result nobody defined is still a failure | new |
| `TestEndOfRIBWaitEndsStaleRoutesAfterReturn` | `internal/component/bgp/plugins/gr/` | AC-15 (a) to (c), (e) and (f) on a fake clock, and a reload that changes `end-of-rib-wait` while the timer runs. Tagged `RFC4724-4.2-13` | new |
| `TestReturnMovesStaleDeadlineOfStaleRoutesOnly` | `internal/component/bgp/plugins/rib/` | AC-15 (d) on a fake clock: a source `mark-stale` after the return moves the deadline, leaves a route that was sent again fresh, and keeps the recorded time of the loss | new |
| `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB` | `internal/component/bgp/reactor/` | AC-14 (b): the engine's own answer waits, leaves from the peer's worker, and follows the End-of-RIB; script case: the refresh event reaches the script before the End-of-RIB it then requests (tagged `RFC7313-4-6` and `RFC2918-4-3`) | new |
| `TestRefreshRefusalNameCrossesRPC` | `pkg/plugin/rpc/` | AC-14 (a), forked: "End-of-RIB not sent yet" keeps its name across the RPC and is not taken for an ended session | new |
| `TestCloseCauseReachesTheStateEvent` | `internal/component/bgp/reactor/rfc4724_peer_close_cause_event_test.go` | AC-26 (a): a session that Ze ends with a NOTIFICATION reports the reason that forbids retention, and a transport failure does not. It had no tag. It now has positive and negative `RFC4724-4-2` tags and a discrimination record for each | exists, tagged and recorded (`d8c8a93e4c`); the file got this name in `de9affd27d` |
| `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart` | `internal/component/bgp/plugins/gr/rfc4724_notification_prior_cycle_test.go` | AC-26 (b): TCP loss, reconnection, one route sent again, then a `down` with `rpc.ReasonNotification` handed to `bgp-gr`. The route still stale from the first connection is gone from the real `bgp-rib` and `bgp-adj-rib-in` before either handles that `down`. Afterwards neither store holds either route. Its recorded red drops `purgeAllPrevious` from the NOTIFICATION branch of `onSessionDownPlan` (tagged `RFC4724-4-2`, positive). It sends no NOTIFICATION on a session | written and recorded (`d8c8a93e4c`) |
| `TestRFC4724ElectionRanksRetainedRoute` | `internal/component/bgp/plugins/rib/` | AC-27 (a), (e), (g), (h), (i) and (q) at the ranking: a retained route at level 1 is ranked by its attributes alone, one at level 2 after every fresh route, and a source that is down with nothing retained is left out. Tagged `RFC4724-4.2-5` and `RFC9494-4.4-1` | new |
| `TestElectionSendsRetainedWinnerUnderLease` | `internal/component/bgp/reactor/` | AC-27 (a), (f) and (p): the winner's session has ended, and the route is written with the facts of that session, also when A has a new one. A replaced import policy refuses it. A live winner asks for no token | new |
| `TestElectionTokenReturnedOnEveryExit` | `internal/component/bgp/reactor/` | R-32: the token is back after a write, a refusal by the export chain, an equal copy, a canceled round, a stopped worker and a closed client session. A purge started before each of them ends. While a round is queued behind a blocked client, a purge does not wait | new |
| `TestElectionRacesPurge` | `internal/component/bgp/reactor/` and `internal/component/bgp/plugins/rib/` | AC-27 (l) and (m): the purge or the new announcement is held at each step of the write | new |
| `TestElectionDoesNotWaitForRetentionDecision` | `internal/component/bgp/reactor/` | AC-27 (k) and R-34: the decision is placed before the lookup, between staging and admission, before the exclusion is written, and after the withdrawal was flushed. An end without retention owes the notes once, and writes nothing at a client that already holds the answer. With no process to answer elections, and at a daemon stop, the notes are dropped. An exclusion made by a departure is not lifted. A session that only `bgp-rr`'s lease retains is passed over. A lease retained while the receipt is still open lifts no exclusion | new |
| `TestGRCleanupWithDepartureInProgress` | `internal/component/bgp/reactor/`, or a fixture that spans the plugins: the phase names the package | AC-27 (r), internal: `bgp-gr`'s real cleanup runs while B departs, for `bgp-rr` and `bgp-rs` and all three kinds of loss. It asserts on state, not on time | new |
| `TestEndedRIBTakesBackRetainedRoutes` | `internal/component/bgp/reactor/` | AC-27 (s): the end of `bgp-rib` withdraws the retained routes under its leases, sent by an election or held since the loss. The end of `bgp-rr` alone withdraws nothing | new |
| `TestElectionCrossingLongLivedStart` | `internal/component/bgp/plugins/rib/` | AC-27 (n): a copy recorded below level 2 for a route that is now at level 2 is removed and elected again | new |
| `TestLongLivedResendIsLeftToElection` | `internal/component/bgp/reactor/` | Phase 5i, AC-27 (h): a resend at level 2 of a received route is owed when its offer carries the value of `readvertise`. The same offer without the value is written, or withdrawn when the export chain denies it. When A's route is still the only one, it is sent with its mark, also over a copy whose bytes were not recorded. A copy sent at level 2 with the same bytes is not sent again. One from before the period is. For a PATHS-LIMIT client the resend is written and the prefix is owed (`TestResendToAPathsLimitClientIsWrittenAndOwed`). The same holds for every client while the receipt of the source's ended session is open (AC-27 (t) and (u), `TestResendWhileTheEndIsDeliveredIsWrittenAndOwed`). After a failed delivery of that end the resend is left to the election, which passes over A (AC-27 (w), the subtest "a delivery of the end failed, and the period starts later"). For a client without LLGR the withdrawal is also left to the election, with the receipt closed and open (`TestWithheldResendWhileTheEndIsDeliveredIsLeftToElection` holds the open case, and is written): with B's route the client moves to it and gets no withdrawal, and without one it gets the withdrawal. The answer is *left to an election* each time, also for a key that is already owed. A resend below level 2, one toward an ADD-PATH client without a limit, and one whose source no electing process receives are written as today | new |
| `TestResendDuringARoundAsksAgain` | `internal/component/bgp/reactor/` | Phase 5i, AC-27 (h) and (j): the resend comes while an election round asks `bgp-rib`, which answers with the order from before the period. That round settles nothing, and the next one moves the client to the fresh route. One case is left to the election, one is written and owed | new |
| `TestElectionNotesHeldRouteOfEndingSource` | `internal/component/bgp/reactor/` | AC-27 (t) and (u): the client holds A's route and the round runs before the receipt closes. Nothing is written, no source is excluded, and the prefix is noted. The close owes it again, also when a round for the same prefix is in progress and settles after the close. With the receipt closed and the lease retained before the settle, the prefix stays owed. At a second loss a route of the earlier session is elected at once | new |
| `TestPathsLimitElectionNotesPassedSource` | `internal/component/bgp/reactor/` | AC-27 (v): a limited election that leaves A's path out notes the prefix, and the election after the close ranks the path. A source left out because it departed gets no note | new |
| `TestPeerDownCompletionReachesRecorder` | `internal/component/bgp/server/` | AC-27 (w): the recorder of the `down` event is called once when every process handled the event, before `OnPeerStateChange` returns. It is not called when a process refuses the event, when its handler returns an error or panics, or when a forked process times out. The `down` of an unbound plugin carries no recorder. The recorder is not in the event a forked plugin reads | new |
| `TestFailedDownDeliveryKeepsSourceOutOfElections` | `internal/component/bgp/reactor/` | AC-27 (w): the session puts the record on its receipt before the receipt closes. Without the record no election, lookup or admission accepts the source, although its lease is retained. The close owes the noted prefixes again, and the client gets B's route or the withdrawal, also when it holds A's route. `TestLongLivedResendIsLeftToElection` holds the case where the long-lived period starts later from its timer (phase 5i). A client with a PATHS-LIMIT gets the next path after one more round. A's next session stays electable, also when A sends several paths and the old one ranks first, and the rounds end | new |
| `TestElectionPassesOverRouteItsFilterDidNotJudge` | `internal/component/bgp/reactor/` | AC-27 (k) and (w), D22: an export filter with `on-error reject` gives no answer. When it fails for the first route only, the client gets the second one. When it fails for each route, the client gets the withdrawal, the prefix is no longer owed, the departure completes, and the session stays up. A result that Ze cannot build after the chain accepted is refused in the same way. With `on-error accept` the first route is sent. A client with a PATHS-LIMIT keeps its other paths, and the refused path takes no slot. Red today: Ze resets the session. `TestFailedExportFilterCountsAnnouncedOnly` and `TestFailedExportPolicyStillSendsCarriedWithdrawals` hold the live forward and do not change | new |
| `TestElectionStopsAskingFilterThatHangs` | `internal/component/bgp/reactor/` | AC-27 (y), D22: a client owes several prefixes, each with two routes left, and its export filter has `on-error reject`. The fake filter transport moves the session's fake clock by 5 seconds and returns an error, so the test measures no wall time. One question is asked, every prefix gets its withdrawal in one admission, none stays owed, and the session stays up. A later round asks again. Two failures of 2 and 4 seconds, for two prefixes, spend the allowance together. A filter that fails with no time passing is asked about every route. A filter that takes 4 seconds for each route and answers is asked about every prefix, and its routes are sent. Two hanging filters with `on-error accept` in one chain cost one question, and the routes are sent without their changes. After the allowance is spent, a route that needs no plugin's filter is still judged by the rest of the chain. A client with a PATHS-LIMIT keeps the paths it holds that are not gone. A live forward after the round asks as before. Red without the allowance: one question for each route offered | new |
| `TestRefusedRetainPublishesEmptyVerdict` | `internal/component/bgp/plugins/gr/` | AC-27 (x): `retain-routes` is refused, and the verdict for that session names no family. When it is applied, the verdict names the retained families, as today | new |
| `TestSessionEndRacesEndOfRIB` | `internal/component/bgp/reactor/` | AC-27 (x): the retain step is held before and after the revocation. Before it, the session is in the set the revocation returns and its routes are withdrawn, with the receipt still open and closed. After it, the step is refused | new |
| `TestPathsLimitElectionRanksRetainedPath` | `internal/component/bgp/reactor/` | AC-27 (j): a held path with a retained lease keeps its slot only while it is ranked among the best. A path without a lease keeps it. `TestPathsLimitElectionRetainedSurvivorFillsOneSlot` states the old rule for a retained path. It changes only after `ze-test-judge` judged the change | new |
| `TestElectionAmongLiveSourcesCostsNothingMore` | `internal/component/bgp/reactor/` and `internal/component/bgp/plugins/rib/` | Design point 6: with no retained source, the withdrawal path and the election make the same number of allocations and requests as before the change. The numbers are taken before the first edit | new |
| `TestPolicyReloadRestoresRetainedRouteWithoutElection`, `TestPolicyReloadRetainedRouteYieldsToLiveSource` | `internal/component/bgp/reactor/policy_reload_retained_election_test.go` | AC-27 (o). The first one asserts that no election runs, which stays true only for a source that no electing process receives. Its change goes to `ze-test-judge` first, and a new case holds that the route is restored through the election. The second one keeps one half of its assertion: the client holds the live route at the end. The other half changed: an election now runs in both orders, whether the live or the retained offer comes first | exist |
| `TestRecoveryLookupRejectsReconnectedSource`, `TestRecoverySourceLossBeforeEnqueueReowes` | `internal/component/bgp/reactor/relay_recovery_test.go` | Both end the winner's session during an election and require that its old route is never sent. That stays true, because nothing retains it, and both hold unchanged. A change to them goes to `ze-test-judge` | exist |
| `TestResendGoesOnAfterRouteLeftToElection` | `internal/component/bgp/plugins/rib/` | Phase 5i, AC-27 (h), (t) and (u), D22: `readvertise` sets the value in each offer, and no refresh sets it. The answer *left to an election* ends one route and not the resend. It is not tried again, and the command reports no failure. An answer that names nothing still fails | new |
| `TestReplayLeftToElectionCrossesRPC` | `pkg/plugin/rpc/` | Phase 5i, D22, forked: the value of the offer and the outcome keep their names across the RPC, and the outcome is not taken for a refusal | new |
| `TestRefreshAnnouncesLongLivedRoute` | `internal/component/bgp/reactor/` | Phase 5h, AC-27 (z), first run: an offer at level 2 without the value, for a client that holds the same bytes, is written with LLGR_STALE. For a client that may not hold the route the withdrawal is written at once. Green today, and it guards the rule. It is red when every resend at level 2 may be left to an election | new |
| `TestRefreshEndWaitsForOwedPrefix` | `internal/component/bgp/plugins/rib/` | Phase 5h, AC-27 (z), second run, on a fake engine and a fake clock, for a ROUTE-REFRESH, `clear bgp rib out` and the peer-group soft reset: one of three prefixes is owed. The other two are sent, no EoRR leaves, the handler or command returns, and the two commands say postponed. In one more run `clear bgp rib out-excluding-owner` sends its BoRR for the family meanwhile and fails: the kept answer starts again as a whole after it, with a BoRR of its own. Once the election has decided, the prefix is offered with the row of that moment, or is settled when it has none, and one EoRR follows. A new request starts with a new BoRR, and the end of the session drops the entry. Red before the fix: a ROUTE-REFRESH ends with no EoRR, and `clear bgp rib out` sends the EoRR without the prefix. Tagged `RFC7313-4-2` | new |
| `TestRefreshWithoutFilterAnswerSendsNoEoRR` | `internal/component/bgp/plugins/rib/` | Phase 5h, AC-27 (aa), on a fake engine and a fake clock, for a ROUTE-REFRESH, `clear bgp rib out` and the peer-group soft reset: the offer of the second of three routes ends with the cause *export filter did not answer*. The other two are sent and no EoRR leaves. The second route is offered once, also after the clock moved on by a minute. The error names the destination, the family and the filter. The next refresh, with an engine that answers, sends BoRR, three routes and one EoRR. More cases: the answer to the first offer says that a filter did not answer in time, and each later route is still offered, with the value *do not wait for filter plugins*; the same when that first route was sent, because its filter has `on-error accept`, and with every route sent the EoRR follows; the answer to an offer is lost after 10 seconds, and the next try carries the value; a second family starts without it; these cases run with and without a replay transaction; another route is owed, and nothing is kept; the filter fails while a kept family is offered again, and the entry is dropped with a log line; the filter rejects, and the EoRR follows. Red before the fix: `clear bgp rib out` and the reset send the EoRR, and a ROUTE-REFRESH does not send the third route. Tagged `RFC7313-4-2` | new |
| `TestRefreshStopsAskingFilterThatHangs` | `internal/component/bgp/reactor/` | Phase 5h, AC-27 (aa), on a fake filter transport that reaches its time limit without wall time: offers of one refresh pass an export filter plugin that never answers. The first question ends at its time limit and the answer says so. An offer with the value *do not wait for filter plugins* does not reach the plugin. With `on-error reject` it fails with the cause and a text that says the filter was not asked. With `accept` it is sent without that filter's changes. Two filters that hang in one chain cost one wait. A filter that fails at once is asked for each route. A route that needs no plugin's filter is sent. An offer without the value asks the filter, as today. Red before the fix: each offer asks the filter again | new |
| `TestRouteLeftAloneCrossesRPC`, `TestOfferOfOwedRouteNamesTheElection` | `internal/component/plugin/server/`, `internal/component/bgp/reactor/` | Phase 5h, AC-27 (z): the causes 4 and 5, internal and forked, with the engine's text, and which cause wins when several apply. An offer of an owed route in a replay transaction is answered with 4 and asks no export filter | exist |
| `TestUnansweredExportFilterCrossesRPC` | `internal/component/plugin/server/` | Phase 5h, AC-27 (aa), internal and forked: an offer that the export filter did not answer comes back with that cause and the filter's name in its text. The value *do not wait for filter plugins* reaches the engine, and *a filter did not answer in time* comes back, for a route that was sent too. A rejection comes back as `denied`, and an ended session keeps its own cause. Red before the fix: the answer carries no cause and names no filter | new |
| `TestSourceReadvertiseSendsOnlyThatConnection` | `internal/component/bgp/plugins/rib/` | AC-28 (b): the rows of the named connection are sent, and so is a row of an earlier connection that is behind it (D23, "What it sends"). Those of another source and every other row of another connection are not, and neither is a marker. Cases for IPv4 unicast, ADD-PATH and FlowSpec. `TestResendGoesOnAfterRouteLeftToElection` holds Ze's own routes and an ordinary neighbor, which are not sent | written |
| `TestSourceReadvertiseStaysInItsInstance` | `internal/component/bgp/plugins/rib/` | D23, "Whom it reaches": the command runs in one network instance and reaches the clients of that instance alone, with the same source and client in the default one. An instance that `bgp-rib` does not have is refused | written |
| `TestSourceReadvertiseStatesHighestLevel` | `internal/component/bgp/plugins/rib/` | D23: a row recorded after the mark, which reads level 0, is offered at level 2. The same for a route received with LLGR_STALE | new |
| `TestSourceReadvertiseGoesOnAfterFailure` | `internal/component/bgp/plugins/rib/` | AC-28 (d): two clients. The first one refuses its routes, or its session ends, and the second one still gets both. The error counts the failed routes and names only the clients that failed. A session that ended is no failure, and the next session of that client gets no route from this command. `TestResendGoesOnAfterRouteLeftToElection` holds the refused row before a good one and the overtaken row | written |
| `TestSourceReadvertiseToClientThatConnectsDuringMark` | `internal/component/bgp/plugins/rib/` | AC-28 (c): a client that connects between the commands that mark the routes gets its copy again, once, at level 2. One that connects while `readvertise` runs is left to its initial routes, and is no failure. `TestResendLeavesARunningReplayAlone` in `internal/component/bgp/reactor/` holds a client whose replay runs | written |
| `TestLongLivedMarkPublishesOneChangePerRoute` | `internal/component/bgp/plugins/rib/` | AC-28 (a) and A-23: the three commands before `readvertise` give an ordinary neighbor one change per route. Red without `RouteEntry.NoteAttachedCommunity`: each route is then published twice | new |
| `TestCommunityOnSentCopyHasTheOrderOfTheElection`, `TestNewCommunityLeavesMPReachFirst` | `internal/component/bgp/plugins/rib/` | D23, "The place of LLGR_STALE": a sent copy and the stored route that it was made from have the same bytes after the mark, with and without attributes of a higher type code. MP_REACH_NLRI keeps its place | new |
| `TestExcludingOwnerErrorNamesOneRoute`, `TestPlainResendErrorCountsUnsettledRoutes` | `internal/component/bgp/plugins/rib/` | D23, the error of the operator's command: it names one route that did not settle, counts the others, and counts those never offered apart. The second test holds the count for an engine without replay transactions | new |
| `TestExcludingOwnerErrorRepairsOneNeighbor`, `TestExcludingOwnerSessionEndsAfterFailure` | `internal/component/bgp/plugins/rib/` | D23, the fix of that error: one failed neighbor is named alone, and one whose session ended needs no repair, also when a route or a family failed before the end | new |
| `TestMarkedCopySameBytesAtBothLevels` | `internal/component/bgp/reactor/` | A-22: a copy that carries the mark gives the same bytes at level 0 and at level 2, toward an internal and an external client, with and without an export filter that changes the route, and after a change of the export policy. It can be green before the change | written |
| `TestExcludingOwnerResendRetriesOwedPrefix` | `internal/component/bgp/plugins/rib/` | Phase 5i, AC-27 (z), on a fake engine and a fake clock: an election owes one prefix of three. `clear bgp rib out-excluding-owner` sends the other two and offers the owed one again each second. In one run the election decides after some seconds: the prefix is sent, one EoRR follows, and the command succeeds. In another run it never decides: at 30 seconds the command fails, names the destination, and no EoRR leaves. It never says postponed. Red before the change: the family fails at the first offer. `TestRIBOwnerExcludedResendRetriesOvertakenReplay` stays as it is. Tagged `RFC7313-4-2` | new |
| `TestExcludingOwnerResendGoesOnAfterFailure` | `internal/component/bgp/plugins/rib/` | D23: the operator's command goes on past a failed route and a failed family, and sends no EoRR for a family with a failed route. One more case (D22): after an answer that says that a filter did not answer in time, the later offers of that family carry *do not wait for filter plugins*. Tagged with the RFC 7313 Section 4 row it proves | new |
| `TestReadvertiseNamesTheConnection` | `internal/component/bgp/plugins/gr/` | D23: `readvertiseLLGR` sends owner, connection and family for each marked connection, and the list of commands that `bgp-gr` sends (`grBusSends`) names the new command and not the old one | new |
| `gr_connection_test.go`, `gr_open_normalization_test.go`, `rfc9494_llgr_reconnect_entry_test.go`, `rfc9494_omitted_gr_family_test.go`, `validation_cleanup_test.go` | `internal/component/bgp/plugins/gr/` | D23: one test in each expects the old command. Each change goes to `ze-test-judge` first. The two `rfc9494_` files carry RFC tags | exist |
| `TestEndOfRIBDeliveryDoesNotHoldTheSession` | `internal/component/bgp/server/` | AC-30: the handler of `bgp-gr` is held, and the worker of the session goes on with the next message. Red before the fix | new |
| `TestEndOfRIBIsQueuedInOrder` | `internal/component/bgp/server/` | AC-30 and A-20: an UPDATE, two End-of-RIB, an UPDATE and the end of the session reach each plugin in that order, and dependents are handed each End-of-RIB first. A failed delivery is reported once. A daemon stop and a removed plugin report nothing | new |
| `TestEndOfRIBDuringDeparture` | `internal/component/bgp/reactor/` | AC-30: the whole circle with the real `bgp-rs`, `bgp-rib` and `bgp-gr`, held between two rounds of a departure. The departure completes and the purge is sent. Red before the fix | new |
| `TestEndOfRIBPurgeKeepsAQueuedResentRoute` | `internal/component/bgp/reactor/rfc4724_purge_queued_update_test.go` | AC-31 (a), ordinary client | written, red on 2026-12-28, green on 2026-12-29 with phase 5k |
| `TestDownRetainsAQueuedRouteForAnOrdinaryClient`, `TestDownRetainsAQueuedRouteForARouteServerClient`, `TestDownRetainsAQueuedRouteForAReflectorClient` | `internal/component/bgp/reactor/rfc4724_down_queued_update_test.go` | AC-31 (b), one per kind of client. The route applied before the end was retained in each run, so the test setup holds. The run with a changed route is added | written, red on 2026-12-28, green on 2026-12-29 with phase 5k |
| `TestPurgeAfterEarlierFailedEvent` | `internal/component/bgp/reactor/` | AC-31 (c): the purge and the retention still run, and in order, after an earlier event of `bgp-rib` failed. The purge is judged at an ordinary client, because an election is refused after such a failure. It guards the choice not to refuse | new |
| `TestDeclaredCommandWaitsForQueuedEvents` | `internal/component/plugin/dispatch/` | AC-31 (c), (d) and the survivors: a declared command waits, also after a kept failure. With a full queue it waits for a free place within the time limit. The time limit and a stopped plugin refuse it. A command that does not declare it does not wait | new |
| `TestRemovalRefusedByTheRIBIsAskedAgain` | `internal/component/bgp/plugins/gr/` | AC-31 (d), the end of (a): a purge that `bgp-rib` refused because its queue did not empty stays owed, is sent again until `bgp-rib` does it, and then no more | in the repository since `bd2ee6c66c` |
| `TestCommandWaitDeclarationReachesTheEngine` | `internal/component/plugin/` | AC-31 (e): the field survives the start of an internal and a forked plugin, and an unknown key is still refused. With a forked `bgp-rib` over real IPC the End-of-RIB case of (a) holds | new |
| `TestFilterAnsweredWhileEventHandlerIsHeld` | `pkg/plugin/sdk/` | AC-32 (a): the event handler is held over a real connection, and a filter question is answered. The filter declares `on-error reject`. The test reads the filter's own answer, and it checks that the handler was still held when the answer came. Nothing but the filter being asked releases the hold, and no timer does. The event loop stands still, as in `TestRuntimeInspectBypassesDeadlockedEventLoop`. Red before the fix | new |
| `TestFilterWorkerKeepsQuestionOrder` | `pkg/plugin/sdk/` | AC-32 (f): questions are answered one at a time in order, and each sees the configuration and the OPEN that were acknowledged before it. It can be green before the change, and then it guards the order | new |
| `TestFilterWorkerFullQueueKeepsConnection` | `pkg/plugin/sdk/` | AC-32 (d): with 16 exchanges waiting, the next one is dropped with a warning, and an event after it is still answered | new |
| `TestFilterWorkerStopsBeforeRunReturns` | `pkg/plugin/sdk/` | AC-32 (e): a stop during a question ends the worker before `Run` returns. A plugin without a filter starts none | new |
| `TestForkedLongLivedStartAnswersItsOwnFilter` | `internal/component/bgp/reactor/` | AC-32 (b) and (c): the real `bgp-gr` over a real connection. Its handler waits for a resend, and in another run for the queue of `bgp-rib`, while Ze asks `llgr-egress`. Case (b) is red before the fix, through `clear bgp rib out-excluding-owner`. Case (c) is added in phase 5k | new |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `max-stale-time` (D17) | `0..16777215` seconds | `16777215`; `0` keeps no long-lived stale routes | a negative number, refused by the schema | `16777216`, refused by the schema |
| `end-of-rib-wait` (D18) | `1..4095` seconds | `4095` | `0`, refused by the schema | `4096`, refused by the schema |
| Restart window (D16) | the largest sum: `4095 + 16777215` seconds | `16781310` | `0` opens no window | not reachable: each part has its own limit |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `gr-forwarding-state-always` and `-forked` | `test/plugin/gr-forwarding-state-always.ci`, `test/plugin/gr-forwarding-state-always-forked.ci` | AC-33 (a) to (c): one Ze without a `fib` block has two peers, one with the setting and one without. Ze runs `request restart`, and the test reads the bytes of the OPEN each peer gets before and after it. Red before the fix | new |
| `doctor-bgp-gr-forwarding-state-always` | `test/plugin/doctor-bgp-gr-forwarding-state-always.ci` | AC-33 (e), and the `ze config validate` part of (d): `ze config validate` refuses the two families. `ze doctor` warns with `fib kernel` configured, with a `static` route and no `fib` block, and with a `static` route under `interface { backend vpp; }`. It is silent with that route beside `fib { dummy { } }`, with it beside `rib { fib-withhold [ bgp ] }`, and for BGP alone. Red before the fix | new |
| `gr-forwarding-state-always-refused` | `test/plugin/gr-forwarding-state-always-refused.ci` | AC-33 (d) through a running daemon: a commit of each of the two bad families is refused with the peer and the family named, and `show config` still gives the running configuration. Then a start on each of the two texts prints the same refusal and exits 1. Red before the fix | new |
| `gr-election-during-cleanup` and `-forked` | `test/plugin/gr-election-during-cleanup.ci`, `test/plugin/gr-election-during-cleanup-forked.ci` | AC-27 (r): one client of `bgp-rs` and one of `bgp-rr`. B's session ends while `bgp-gr` handles the end of A's session. Both clients end on A's route, and the test rejects `doctor-bgp-gr-rib-command-failed` on stderr. The forked form configures `long-lived` at a peer, so that an election asks `llgr-egress` (A-25) | promoted (`82ece53cff`), green in lane 90. The drafts were red on 2026-12-28 as predicted. The forked one then got `long-lived` and was red on 2026-12-29 in the Linux guest at line 42 of its stages, as predicted: the client never got the third source's route, because Ze stopped `bgp-gr` and reset the client's session (D26). After phase 5l `bgp-gr` answers, and the client gets that route |
| `gr-election-gr-stopped-forked` | `test/plugin/gr-election-gr-stopped-forked.ci` | AC-27 (w), R-38 and R-50: the forked `bgp-gr` exceeds its delivery timeout during the end of A's session, with `long-lived` configured at a peer, and Ze stops it. B then withdraws, and a third source still offers the prefix. No election sends A's route. The client ends on the withdrawal, and its session stays up. The test rejects `doctor-bgp-recovery-reset` on stderr and finds `doctor-bgp-filter-failing` with `bgp-gr:llgr-egress`. Red before phase 5h, with the reset. Two last steps prove the repair by hand. B and the third source also offer a second prefix and a third one, which A does not. After the withdrawals the test runs `request plugin restart bgp-gr` and `request peer <third-source> refresh ipv4/unicast`. The third source sends its route for the second prefix again and not the one for the third prefix, and the client receives it on the session that stayed up. The test then runs `request peer <client> teardown 4`. The client connects again and receives the third source's route for the third prefix. It is a file of its own, because `gr-election-during-cleanup-forked` refuses a withdrawal of the same prefix | new |
| `gr-election-rib-stops` | `test/plugin/gr-election-rib-stops.ci` | AC-27 (s): `bgp-rib` ends while a client holds A's retained route, and the client receives the withdrawal. Red before the fix | promoted (`82ece53cff`), green in lane 90. The draft was red on 2026-12-28 as predicted |
| `refresh-before-end-of-rib` | `test/plugin/refresh-before-end-of-rib.ci` | AC-14 (b) and (d) through the real entry point: a peer with `manual-eor` asks for a refresh and receives nothing for it; after the End-of-RIB is requested it receives the End-of-RIB, then BoRR, the routes and EoRR. Red before the fix | new |
| `gr-refresh-during-update-delay` and `-forked` | `test/plugin/gr-refresh-during-update-delay.ci`, `test/plugin/gr-refresh-during-update-delay-forked.ci` | AC-14 (k) through the real entry point, with `bgp-rib` in the daemon and in its own process: the only neighbor sends ROUTE-REFRESH and then its End-of-RIB, which ends the hold. It receives the route, the End-of-RIB, BoRR, the route and EoRR | promoted (`82ece53cff`), green in lane 90 |
| `llgr-received-stale-time-limit` | `test/plugin/llgr-received-stale-time-limit.ci` | AC-13 (a) through the real entry point: a peer asks for 16777215 with `max-stale-time` set low, drops its TCP session, and a second peer that sent the long-lived capability receives the withdrawal once the limit ran out. Red before the fix. Since D23 its step 4 no longer expects the unchanged route 10.0.0.3 of the neighbor Control a second time, for the same reason as `llgr-peer-stale-time-drives-timer` | exists, changed for D23 |
| `gr-restart-forwarding-bit-per-family` | `test/plugin/gr-restart-forwarding-bit-per-family.ci` (`option=needs-linux`) | AC-12 (a) and (b): the peer's first OPEN has F clear in both capabilities, and its OPEN after `request restart` has F set for `ipv4/unicast` alone in both. Red before the fix | new |
| `gr-restart-forwarding-bit` | `test/plugin/gr-restart-forwarding-bit.ci` (`option=needs-linux`) | AC-11 (a), (e), (l) and (n) through `request restart`: with `fib kernel` and `flush-on-stop` false the peer's next OPEN carries R and F; with `flush-on-stop` true it carries R and no F. With a `static` route and no `fib` block it carries R and F, and that run is red before the fix. With BGP alone it carries R and no F. Cases (b) to (d) need a kernel boot or a damaged record, and cases (g) to (i) a kernel change between the stop and the start that a `.ci` cannot place there, so they are proven by `TestForwardingStateBitNeedsRecordOfThisBoot` and, against a real kernel, by the child's AC-16 tests | new |
| `gr-helper-keeps-stale-after-return` and `-forked` | `test/plugin/gr-helper-keeps-stale-after-return.ci`, `test/plugin/gr-helper-keeps-stale-after-return-forked.ci` | AC-15 (a) through the real entry point: the peer announces a Restart Time of 5, drops its TCP session, returns, and sends its End-of-RIB later than 10 seconds after the loss. A second peer receives no withdrawal before that End-of-RIB, and one for each route that was not sent again after it. Red before the fix | new |
| `gr-manual-purge-before-end-of-rib` | `test/plugin/gr-manual-purge-before-end-of-rib.ci` | AC-16 (a) to (c) through the real entry point, with one restarting peer per case and one watching peer. The test rejects `doctor-bgp-gr-rib-command-failed` on stderr and reads `gr-state` after the last End-of-RIB. Red before the fix, on the rejected diagnostic. The engine's purge is held by one more check in the existing `test/plugin/gr-dynamic-member-as-change.ci`: no `gr-state` row for the member after its AS changed | new |
| `gr-election-keeps-retained-route` | `test/plugin/gr-election-keeps-retained-route.ci` | AC-27 (b) through the real entry point: `bgp-rs`, B withdraws, and the client receives the retained route and no withdrawal. The end of the retention then brings the withdrawal, which the draft does not check yet. Red before the fix. The header of the draft says that `bgp-rs` holds the lease that counts. It is the lease of `bgp-rib`, and the header is corrected | promoted (`82ece53cff`), green in lane 90. The draft was red on 2026-12-28 as predicted |
| `gr-election-keeps-retained-route-rr` | `test/plugin/gr-election-keeps-retained-route-rr.ci` | AC-27 (a): the same for `bgp-rr`, with the ORIGINATOR_ID of A's ended session. Red before the fix | promoted (`82ece53cff`), green in lane 90. The draft was red on 2026-12-28 as predicted |
| `gr-election-keeps-retained-route-forked` | `test/plugin/gr-election-keeps-retained-route-forked.ci` | AC-27 (c): both cases with `bgp-rib` in its own process, one client of `bgp-rs` and one of `bgp-rr`. Red before the fix | promoted (`82ece53cff`), green in lane 90. The draft was red on 2026-12-28 as predicted |
| `gr-election-long-lived` | `test/plugin/gr-election-long-lived.ci` | AC-27 (g): B withdraws in A's long-lived period. The client with LLGR receives A's route with LLGR_STALE, and an external one without LLGR receives the withdrawal. The first half is red before the fix. The second half passes today and holds the rule | promoted (`82ece53cff`), without `option=repeats` since D23, green in lane 90. The draft was red on 2026-12-28 as predicted |
| `gr-election-moves-off-long-lived` | `test/plugin/gr-election-moves-off-long-lived.ci` | AC-27 (h): the client with LLGR moves from A's route to B's when the long-lived period starts. Red before the fix | promoted (`82ece53cff`), without `option=repeats` since D23, green in lane 90. The draft was red on 2026-12-28 as predicted |
| `llgr-refresh-keeps-stale-route` and `-rr` | `test/plugin/llgr-refresh-keeps-stale-route.ci`, `test/plugin/llgr-refresh-keeps-stale-route-rr.ci` | AC-27 (z), first run: a client of `bgp-rs`, and in the other file one of `bgp-rr`, holds A's route with LLGR_STALE. After `request quiesce` it sends ROUTE-REFRESH and receives BoRR, the marked route and EoRR, in that order. A second part does the same with `clear bgp rib out`. Expected green today from reading the code: it guards the rule. If every resend at level 2 were left to an election, the client would receive BoRR and then EoRR with no route between them, and the test would be red | promoted (`82ece53cff`), green in lane 90 |
| `llgr-refresh-waits-for-election` | `test/plugin/llgr-refresh-waits-for-election.ci` | AC-27 (z), second run, phase 5h, for a client of `bgp-rs` with LLGR and enhanced route refresh. The script and what holds the election are in "How this test holds an election" below. Red without the rule: `clear bgp rib out` does not say postponed, and the client receives the EoRR without the owed prefix. A ROUTE-REFRESH alone would show no EoRR at all | promoted (`82ece53cff`), green in lane 90 |
| `refresh-filter-without-answer` | `test/plugin/refresh-filter-without-answer.ci` | AC-27 (aa), phase 5h: a client of `bgp-rs` with enhanced route refresh holds three routes with different attributes. The export filter that `llgr-refresh-waits-for-election` adds to `internal/test/plugins/fakefilter/` gets a second named prefix. For that one it returns an error while a file exists, and `on-error` is `reject`. The test writes the file and runs `clear bgp rib out`, which answers with an error that names the client, the family and the filter. Then the client sends ROUTE-REFRESH. The test removes the file and runs the command again. The client receives BoRR and two routes, the same again, and then BoRR, three routes and one EoRR, with no withdrawal. The routes between two markers may come in any order. No step depends on time: a wrong EoRR would stand before the next BoRR. Red before the fix: the EoRR follows the first two routes | promoted (`82ece53cff`), green in lane 90 |
| `gr-election-returned-source` | `test/plugin/gr-election-returned-source.ci` | AC-27 (d) and (f): B's session ends, and in a second part A is back and silent about the prefix when B withdraws. After A's End-of-RIB the client receives the withdrawal. Red before the fix | promoted (`82ece53cff`), green in lane 90. The draft was red on 2026-12-28 as predicted |
| `gr-election-network-instance` | `test/plugin/gr-election-network-instance.ci` | AC-27 (i). Red before the fix | promoted (`cf13df97c4`), green in QEMU in lane 93. The draft was red on 2026-12-28 as predicted |
| `llgr-start-sends-each-route-once`, `-rs` and `-forked` | `test/plugin/llgr-start-sends-each-route-once.ci`, `test/plugin/llgr-start-sends-each-route-once-rs.ci`, `test/plugin/llgr-start-sends-each-route-once-forked.ci` | AC-28 (a) and (b) through the real entry point: an ordinary neighbor, B, a client and a route that Ze originates, without `option=repeats`. The test waits for `request quiesce` and then for a fence route. The three forms use a client of `bgp-rr`, one of `bgp-rs`, and a forked `bgp-gr` with a forked `bgp-rib`. The table is small, because a forked `bgp-rib` takes no event during the command (R-43). Red before the fix. Unit tests hold cases (c) and (d) | new |
| `llgr-stale-withheld-from-internal-peer` and its forked form | `test/plugin/` | AC-28 (a): the same two files without `option=repeats`. Red before the fix. The other tests that name D23 as their reason for the option lose it too, after a check that a reload does not need it | exist |
| `llgr-peer-stale-time-drives-timer` | `test/plugin/llgr-peer-stale-time-drives-timer.ci` | D23: its step 4 required the unchanged route 10.0.0.3 of the neighbor Control again. It no longer does, and another copy of that route now fails the step (RFC 4271 Section 9.2) | exists, changed |
| `gr-election-held-route` | `test/plugin/gr-election-held-route.ci` | AC-27 (t) and (u): two clients, one with LLGR and an external one without, hold A's better routes when A is lost, for a family listed only in `long-lived`. B offers one of the two prefixes. Both clients end on B's route for that one. For the other, the first client ends on A's route with LLGR_STALE and the second with none. A then returns and is lost again during the long-lived period, with the same result. Red before the fix | promoted (`82ece53cff`), without `option=repeats` since D23, green in lane 90. The draft was red on 2026-12-28 as predicted |
| `gr-eor-during-departure` and `-forked` | `test/plugin/gr-eor-during-departure.ci`, `test/plugin/gr-eor-during-departure-forked.ci` | AC-30: a source with more than 500 prefixes leaves `bgp-rs`, and a returned neighbor sends its End-of-RIB between two rounds. The client receives every change, and the test rejects `doctor-bgp-gr-rib-command-failed` on stderr. An export filter of a compiled fixture plugin holds the first round. A second source offers the same prefixes, so there is a route to judge. The fixture releases the round when Ze reports A's End-of-RIB as received. The forked form configures `long-lived` at a peer, and a third source offers some of the departing prefixes: the client ends on that source's route for them (AC-30 (b)). Both forms are red before phase 5j, predicted from reading the code | new |
| `gr-queued-update-retained` and `-forked` | `test/plugin/gr-queued-update-retained.ci`, `test/plugin/gr-queued-update-retained-forked.ci` | AC-31 (a) and (b): `bgp-rib` is held inside a handler while A announces a route and its session is lost. The client keeps the route. In a second part A is back, sends the route again and then its End-of-RIB, and the client receives no withdrawal of it. The forked form runs `bgp-gr` in its own process with `long-lived` configured, which is AC-32 (c). Red before phase 5k | new |
| `filter-question-during-event-forked` | `test/plugin/filter-question-during-event-forked.ci` | AC-32 (a) through a running daemon: a compiled fixture plugin in its own process has an export filter with `on-error reject` and holds its event handler until its filter was asked. The hold has no time limit of its own. The neighbor receives the route. Red before phase 5l: the filter is not asked, and the route is rejected when the question reaches its 5 seconds. With `on-error accept`, or with a hold that ends by itself, the test could pass with the fault present | new |
| `llgr-start-at-loss-forked` and `llgr-start-at-loss-forked-rib` | `test/plugin/llgr-start-at-loss-forked.ci`, `test/plugin/llgr-start-at-loss-forked-rib.ci` | AC-32 (b): a family listed only in `long-lived`, and a forked `bgp-gr`. The first file has an internal `bgp-rib`, the second a forked one. Each has one client of `bgp-rs` and one of `bgp-rr`. A is lost, and both clients receive the route with LLGR_STALE. The test rejects `doctor-bgp-plugin-events-undelivered` on stderr. Predicted red today, through `clear bgp rib out-excluding-owner`: every existing forked test of the long-lived period has a Restart Time above 0, so its resend starts from a timer | new |

The tests of D24 and D25 are required, and each one is seen red before its phase changes
code. The reactor tests stand beside them and do not replace them. For D25 the way to hold
`bgp-rib` was read in the code and not tried: `bgp-rib` answers some ROUTE-REFRESH
messages inside its handler (`replayLegacyRefresh`), and an export filter of a compiled
fixture plugin can hold one of those routes for less than its 5 seconds. If that does not
hold `bgp-rib`, phase 5k finds another way to hold it. It does not land without the test.

**How this test holds an election (`llgr-refresh-waits-for-election`).** An export filter
that blocks on the route the election offers cannot be used. `forwardUpdateCore` holds one
lock of the whole reactor while the export filters run (`aigpState.dispatch`). The election
and every offer of a refresh go through it, so that filter would also stop the refresh it
is there to test.

An election round starts with a wait: every UPDATE that any source sent must first be
handed to the plugins (`drainRecoverySources`). The test holds that step. A source D has
`rs-fast-path enable`. On that path the reactor counts an UPDATE of D as received and then
runs the client's export filters on D's own reading goroutine (`reactorForwardRS`), before
it hands the UPDATE on. That path does not take the lock. A filter that blocks on one
prefix of D there holds every election round, and only D's session stands still. An import
filter cannot do this: it runs before the UPDATE counts as received.

The carrier is a second filter of `internal/test/plugins/fakefilter`, for export, internal,
so the call is direct and has no limit of 5 seconds. It reads the prefix. For the one prefix that the
test names it writes a file, waits until a second file exists or the plugin stops, and
accepts. It accepts every other route at once. A filter must not block, so this is a breach
on purpose, in test code only.

| Step | What the test waits for before the next step |
|------|----------------------------------------------|
| A and B offer the prefix, and B has a second route. A is lost and its long-lived period starts | The client holds B's routes, and A's route is long-lived stale |
| D announces its prefix | The file that the filter writes |
| B withdraws the prefix and then announces a third one | The third route at the client. It follows the withdrawal on B's session, so the prefix is owed by then |
| The operator runs `clear bgp rib out` for the client | The answer says postponed. The client receives BoRR and B's other routes, no EoRR and no withdrawal |
| The client sends ROUTE-REFRESH | A second BoRR and B's other routes again, and still no EoRR |
| The test writes the second file | A's route with LLGR_STALE, and after it one EoRR |

No step depends on time. The client accepts repeated routes, and D's prefix from the moment
of the release. The hold times of the sessions are longer than the test. This was read in
the code on 2026-12-29 and not run: the draft must first show that the round waits and that
the refresh goes on.

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-graceful-restart-frr` (extended) | `test/interop/scenarios/bgp-graceful-restart-frr/` | FRR 10.7.1 | AC-8 (a): FRR's hard `clear bgp <ze>` sends Cease/Administrative Reset (no N bit exchanged); Ze holds none of FRR's routes within a bound far below Restart Time and withdraws onward (D1) | extend |
| `bgp-gr-restart-bits-frr` | `test/interop/scenarios/bgp-gr-restart-bits-frr/` | FRR 10.7.1 as the helper | AC-12: Ze restarts with `fib kernel`. FRR accepts `short-lived { restart-time 0; }` with families beside `long-lived`, reads the F bits of AC-12 (e), and keeps Ze's unicast routes until the End-of-RIB. When Ze comes back with `long-lived` alone, after a run that had `short-lived` too, FRR drops them at the return: it kept them under the capabilities of the run before. No run reads what FRR keeps of a Ze that had `long-lived` alone before the restart (interop.md Facts: nothing). AC-33: Ze runs BGP alone, with no `fib` block. With `forwarding-state-always` FRR keeps Ze's routes until the End-of-RIB after `request restart`, and also after the Ze process was killed, with `max-delay` unset (child D15). Without the setting FRR drops them at the return. AC-14: FRR asks for a refresh before Ze's End-of-RIB and gets BoRR, the routes and EoRR after it | written, with its checker (`check_gr_restart_bits.go` in `internal/le/interoplab/bgp/`) and unit tests of the checker. Green on Linux on 2026-12-30. Red the same day with two breaks: `forwarding-state-always` sets no bit, and the End-of-RIB does not wait for the first routes. Red in lane 74 (2026-12-30) with the breaks of the code 71 bit (`code71`), of `long-lived` alone (`alone`) and of the kernel table (`table-kept`, `table-kernel`) |
| `bgp-gr-restart-bits-bird` | `test/interop/scenarios/bgp-gr-restart-bits-bird/` | BIRD 3.4.1 as the helper | The same as the FRR scenario, on the second implementation | written, with the same checker. Green on Linux on 2026-12-30. Red the same day with one break: Ze does not hold back after the restart. Red in lane 74 (2026-12-30) with the breaks of the bit per family (`anyfamily`) and of the kernel table (`table-kept`, `table-dropped`). The break of the postponed refresh (`postpone`) was green in lane 74 and is red in lane 80, the same day |
| `bgp-gr-helper-timers-frr` | `test/interop/scenarios/bgp-gr-helper-timers-frr/` | FRR 10.7.1 as the restarting neighbor, started with `-K` | AC-15: FRR returns in time and waits for a peer that stays down. Ze keeps its stale routes until its End-of-RIB. AC-13: FRR announces a long-lived stale time above `max-stale-time`, stays down, and Ze removes its routes at the limit. AC-27 (a) and (b): while FRR is down, a second source withdraws a prefix that FRR also announced, and a client of Ze keeps it through FRR's retained route | written, with its checker. Green on Linux on 2026-12-30. Red the same day with the limit of D17 broken |
| `bgp-gr-helper-timers-bird` | `test/interop/scenarios/bgp-gr-helper-timers-bird/` | BIRD 3.4.1 as the restarting neighbor, started with `-R` | The same as the FRR scenario, on the second implementation | written, with the same checker. Green on Linux on 2026-12-30. Red the same day with the lease of D22 broken. Red in lane 74 on 2026-12-31 with the break of `end-of-rib-wait` (D18, `eorwait`) |

Each new scenario runs once with its fix reverted, and that red run is recorded.

## Subsystems changed

- `internal/component/bgp/config/` - D11: this start's `registry.ForwardingStatePreserved` answer goes to the reactor beside what the child's start hook hands it, and the log names the condition that cleared F. D16: the grant expires after the longest sum of both times, and storage is reserved for it.
- `internal/le/interoplab/bgp/` - the checkers of the four new scenarios and the NOTIFICATION phase of the `bgp-graceful-restart-frr` checker.
- `test/plugin/` - the functional tests named in the TDD Test Plan (`gr-forwarding-state-always` internal and forked, `gr-forwarding-state-always-refused`, `doctor-bgp-gr-forwarding-state-always`, `gr-restart-forwarding-bit`, `gr-restart-forwarding-bit-per-family`, `refresh-before-end-of-rib`, `gr-refresh-during-update-delay` internal and forked, `llgr-received-stale-time-limit`, `gr-helper-keeps-stale-after-return` internal and forked).
- `test/interop/scenarios/bgp-graceful-restart-frr/` - the configuration the NOTIFICATION teardown phase needs.
- `test/interop/scenarios/` - the configurations of the four new scenarios: Ze with FRR or BIRD, for D12, D16, D17, D18 and D22.
- `internal/component/bgp/reactor/` - D12: the refusal of an early BoRR gets a name, and the answer for a `rib from disable` peer is kept until the End-of-RIB is sent, then leaves from the peer's worker. D11 and D16: "The rule for F" per family, applied to code 64 and code 71.
- `internal/component/bgp/plugins/rib/` - D12: every answer path keeps a family whose BoRR is refused by that name and asks again; a refresh that comes before the peer-up event of its session is kept until that event; `clear bgp rib out` and the answer of a bound replay report it as postponed. `clear bgp rib out-excluding-owner` still fails it. D18: the safety timer takes a new deadline at the return.
- `internal/component/bgp/plugins/cmd/peer/` - D12: the peer-group reset knows the result `postponed` and prints its reason.
- `pkg/plugin/rpc/` - D12: the name of the answer "End-of-RIB not sent yet", beside the one for an ended session.
- `internal/component/bgp/grmarker/` - D16: the bit edits work on one family, in both capabilities, and the window counts the Long-Lived Stale Time.
- `internal/component/plugin/registry/` - D16: a plane that preserves forwarding state also declares the families it keeps, `ForwardingStatePreserved` and the child's `ForwardingStateHeld` ask only the writers that the caller names, and the registry says whether one of the named FIB writers declares a family (C-2).
- `internal/component/bgp/plugin/` - D16: `applyStartupGRMarkers` hands the writers that will run to the same question, for named network instances.
- `internal/component/config/` - D16 and C-2: one function answers which FIB writers a start on a configuration will load, with the judgement of the start.
- `internal/component/bgp/retainedroutes/` - D16: the stop asks which FIB writers run, and writes the record only when one of them keeps its routes.
- `internal/component/kernelcap/` - D16 (phase 5b): `kernelFIBLoads` takes that answer in place of its own copy of the logic. Its results do not change.
- `internal/plugins/fib/kernel/` - D16: `fib-kernel` declares its families from its own registration, and `preservesForwardingState` answers for its defaults when no `fib { kernel { } }` block is written.
- `internal/plugins/fib/vpp/` - D16 and C-2: `fib-vpp` declares the families it programs. It does not claim to preserve them.
- `internal/component/bgp/plugins/gr/` - D16: the configured code 71 value has F clear, except for a family under `forwarding-state-always` (C-2), which this plugin also defines, checks and warns about. D17: `max-stale-time` in its own YANG module, applied where the long-lived timer is armed. D18: `end-of-rib-wait` in the same module, and the timer that starts when a session returns.
- `internal/component/bgp/plugins/rib/` - D19: the operator's `purge-stale` keeps a cycle that `bgp-gr` opened, and the hidden `purge-retained` ends it, or with a family that family's deadline first.
- `internal/component/bgp/plugins/cmd/rib/` - D19: the hidden node and the forwarding entry of `purge-retained`, as `query-retained` has.
- `internal/core/bgp/ribevents/` - D19: the name of `purge-retained`, beside `QueryRetainedCommand`.
- `internal/component/bgp/reactor/` - D19: `purgeStalePaths` sends `purge-retained`; the repair text keeps `purge-stale`.
- `test/plugin/` - D19: `gr-manual-purge-before-end-of-rib`, and one more check in `gr-dynamic-member-as-change`. D22: the twelve `gr-election-*` tests of the Functional Tests table, `llgr-refresh-keeps-stale-route` with its `-rr` form, `llgr-refresh-waits-for-election` and `refresh-filter-without-answer`. D23: `llgr-start-sends-each-route-once`. D24: `gr-eor-during-departure` and its forked form.
- `internal/component/bgp/reactor/` - V2: tags on `TestCloseCauseReachesTheStateEvent`. D22: the election sends a retained winner under a write token of its lease, elects again when a source it left out is retained, withdraws retained routes when `bgp-rib` ends, and leaves a long-lived stale route of `readvertise` to an election; a PATHS-LIMIT election ranks a held retained path; a reload leaves retained routes to the election; an election takes a filter with `on-error reject` that gives no answer as a refusal (`forwardUpdateCore` in `reactor_api_forward.go`), and one round has one allowance of 5 seconds for filters that do not answer. An offer that an export filter did not answer fails with a typed error that names the filter. So does an offer of a route that the engine left alone, with one of two causes (`route_left_alone.go`). An offer of a refresh that says *do not wait for filter plugins* asks none, and the answer to an offer says when a filter did not answer in time.
- `internal/component/bgp/plugins/rib/` - D22: the election ranks retained routes too, and the late projection also compares the stale level.
- `internal/component/bgp/server/` - D22: `deliverPeerState` calls the recorder of a `down` event once, when every process has handled the event without an error. D24: `onEORReceived` queues a received End-of-RIB to each plugin and does not wait.
- `internal/component/plugin/` - D22: `plugin.PeerInfo` carries that recorder, beside `PeerUpReceipt` and never on the wire. `classifyBoundUpdateRouteFailure` in `server/` gives a filter without an answer its own cause, and a route that the engine left alone one of two more, and `extractUpdateRouteOutput` carries *a filter did not answer in time* into the answer. D25: the declared fact goes from Stage 1 to the registered command.
- `internal/component/plugin/dispatch/` - D25: `RegisteredCommand` holds the fact, and `routeToProcessWithEvents` waits for a command that declares it.
- `internal/component/plugin/all/testdata/` - D19 and D23: the snapshot of wire methods gains the hidden commands.
- `pkg/plugin/rpc/` - D22: the value in the offer of `readvertise` and the outcome *left to an election* in its answer; the three failure causes *export filter did not answer* (3), *not settled yet* (4) and *source ended* (5), and the value *a filter did not answer in time* in the answer. D25: the optional field in `CommandDecl`.
- `internal/component/bgp/plugins/gr/` - V2: the new test for a NOTIFICATION after a reconnection. D22: a refused `retain-routes` retains nothing and publishes an empty verdict. D23: `readvertiseLLGR` sends `readvertise` for each marked connection.
- `internal/component/bgp/plugins/rib/` - D22: a refresh keeps the prefixes that an election owes and sends its EoRR after them. A refresh goes on past a route whose filter gave no answer, waits once for such a filter in each family, and then fails the family with no EoRR. `readvertise` sets the value in its offers and reads *left to an election* as done. D23: the source command `readvertise`, and the failure rule of `clear bgp rib out-excluding-owner`. D25: the declarations of the source commands.
- `internal/component/bgp/plugins/cmd/rib/` - D23: the hidden node and the forwarding entry of `readvertise`, with its YANG.
- `internal/component/bgp/reactor/` - D22: a long-lived route of `readvertise` is left to an election, and the transaction slot keeps whether its commit owes the prefix. D23, D24 and D25: tests only.
- `internal/component/bgp/types/` - D22: the name of that value in the offer of a replay, and the field of `NLRIBatch` for *do not wait for filter plugins*.
- `internal/component/bgp/plugins/cmd/update/` - D22: its reader, `replayControlFromMeta`, and the reader of *do not wait for filter plugins*, `DispatchNLRIGroups`.
- `test/plugin/` - D23: the tests that lose `option=repeats`.
- `test/draft/plugin/` - D12: the two drafts of `gr-refresh-during-update-delay`, until they are promoted. D22: the twelve `gr-election-*` drafts, until they are promoted. D23: the header of the draft `llgr-stale-split-batch`, which names the old command.
- `pkg/plugin/sdk/` - D26: the filter worker of a plugin in its own process, its start and its stop.
- `internal/test/plugins/fakefilter/` - D22: an export filter that holds one named prefix until a file exists, with its two settings in `compiledin/`, for `llgr-refresh-waits-for-election`. For `refresh-filter-without-answer` it also returns an error for a second named prefix while a file exists, with two more settings.
- `internal/test/fixture/` - D24, D25 and D26: the compiled fixture plugins that hold a route or an event handler, and the corrected comment in `atomic_aggregate_policy.go`.
- `test/plugin/` - D25: `gr-queued-update-retained` and its forked form. D26: `filter-question-during-event-forked`, `llgr-start-at-loss-forked` and `llgr-start-at-loss-forked-rib`.
- `standards/rfc/audit/rfc4724/` - V2: the new verdict of `RFC4724-4-2`, written by an independent audit. The nine verdicts that phase 7 names.

The pages this change updates are named in the Documentation Update Checklist (rows 2, 3, 5, 6, 8 to 10, 12 and 15 to 17).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Three settings in `bgp-gr`'s own module: `max-stale-time` in the `long-lived` family entry (D17), `end-of-rib-wait` (D18) and the leaf-list `forwarding-state-always` (D16, C-2), the last two in `graceful-restart`. The leaf-list has the validator `registered-address-family`, and `bgp-gr` refuses a family that is not offered. The editor completes all three. Row 2 of the Documentation Update Checklist covers them. D19 adds the hidden command node `request bgp rib purge-retained` with the leaves of `purge-stale`: the peer, an optional family and an optional level. D23 adds the hidden command node `request bgp rib source readvertise` with the owner, the connection and the family |
| YANG validation constraints | Yes | D17: range `0..16777215`. D18: range `1..4095` |
| YANG custom validators | Yes | `forwarding-state-always` takes the existing `registered-address-family`, and no new validator is written (C-2). The range of the D17 and D18 leaves is their whole check |
| CLI commands/flags | No | None added for an operator. `purge-retained` (D19) is hidden and only the engine sends it. `request bgp rib source readvertise` (D23) is hidden and only `bgp-gr` sends it. Both have a YANG command node |
| CLI grammar (keyword before value) | Yes | `readvertise` (D23) takes `owner`, `connection` and `family`, each before its value, as the six other source commands |
| Editor autocomplete | Yes | The editor completes the three new settings from the schema, and the families of `forwarding-state-always` from its validator |
| Functional test for new RPC/API | Yes | `test/plugin/llgr-received-stale-time-limit.ci` (D17), `test/plugin/gr-helper-keeps-stale-after-return.ci` and `-forked.ci` (D18), `test/plugin/gr-manual-purge-before-end-of-rib.ci` (D19), `test/plugin/llgr-start-sends-each-route-once.ci` (D23), `test/plugin/gr-eor-during-departure.ci` (D24). D25: `test/plugin/gr-queued-update-retained.ci` and `-forked.ci`. D26: `test/plugin/filter-question-during-event-forked.ci`, `test/plugin/llgr-start-at-loss-forked.ci` and `test/plugin/llgr-start-at-loss-forked-rib.ci` |
| Pipe completeness | N-A | No output command added |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | Yes | One new warning, `doctor-bgp-gr-forwarding-state-always`, in `internal/component/bgp/plugins/gr/` (C-2). No other new code. D11's line naming the fact that cleared the Forwarding State bit is logged at Info: a clear bit is the correct answer to a plane that lost routes, not a fault. A kernel that cannot be listed is reported by `fib-kernel`'s existing `doctor-fib-sweep-incomplete` when its `startupSweep` lists it next |
| Prometheus counters/metrics | No | None added |
| BGP family surface (new SAFI / capability / attribute) | No | No family, capability, or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | GR/LLGR feature level unchanged; fixes existing RFC compliance defects |
| 2 | Config syntax changed? | Yes | `max-stale-time` (D17), `end-of-rib-wait` (D18) and `forwarding-state-always` (D16, C-2), in `docs/guide/graceful-restart.md` and the generated configuration reference. For the last one the guide gives the example of a route reflector, corrects "The Two Bits Ze Sets at Connection Time", and has this warning: "Set `forwarding-state-always` only on a router that forwards no traffic for that family, such as a dedicated route reflector. On a router that forwards, neighbors keep sending traffic to Ze after a restart that lost its routes, and that traffic is dropped until Ze sends its End-of-RIB." It also says that Ze waits for its peers after a crash as after a planned restart (child D15), and that `bgp update-delay max-delay 0` on a route reflector turns that wait off. `docs/guide/configuration.md`, "Startup Convergence Hold": the sentence that says a neighbor running Ze removes the routes five seconds after the Restart Time is replaced by the rule of D18. The same page, "Dummy FIB Backend (`fib dummy`)", and `features/fib-dummy.md`: the Forwarding State bit stays clear except for a family under `forwarding-state-always` (C-2). The guide text on the setting also names `fib dummy` and `rib { fib-withhold [ bgp ] }` as the two forms for a router that forwards nothing for BGP. `docs/architecture/doctor-and-health-checks.md`, "BGP problems the supplied configuration alone shows": the new check, its code and its fixes |
| 3 | CLI command added/changed? | Yes | No new operator command. `clear bgp rib out` and `request bgp reset peer-group soft out` gain the answer "postponed" (D12), from phase 5h also for a prefix that an election owes (D22): `docs/architecture/api/commands.md`. From phase 5h both fail a family, with no EoRR, when an export filter with `on-error reject` gives no answer, and name the peer, the family and the filter (D22): the same page, `docs/guide/command-reference.md`, and the row of the error with its fix in `docs/guide/command-catalogue.md`. `docs/architecture/api/commands.md` describes the hidden `purge-retained` beside `query-retained` (D19), the hidden `readvertise` beside the six source commands (D23), and which commands wait for queued events (D25). `docs/guide/command-reference.md` and `docs/guide/command-catalogue.md` get the failure rule of `clear bgp rib out-excluding-owner` (D23) and its 30 seconds for a prefix that an election owes (D22, phase 5i) |
| 4 | API/RPC added/changed? | Yes | The plugin protocol gains the name of a refusal (D12), an outcome in the answer to a replay, three causes for a failed one, and one value each in the offer and the answer of a refresh (D22), and an optional field in the declaration of a command (D25). The pages are in row 8 |
| 5 | Plugin added/changed? | Yes | `docs/guide/graceful-restart.md`: also "How It Works" (the order of commands and events, D24 and D25), the list of source commands, "Readvertising a Stale Route" and the paragraph on the timer test (D23), "Peer Restarts" and "Fail-Safe" (a refused wait, D25). `docs/guide/plugins.md`, "Dependencies": an End-of-RIB is handed over in order and no longer waited for (D24) |
| 6 | Has a user guide page? | Yes | `docs/guide/graceful-restart.md`: when Ze sets the Forwarding State bit after a restart ("The rule for F", D11 and D16), that a router with static routes, OSPF or IS-IS needs no `fib` block for it and that `flush-on-stop` needs one (D16), what `long-lived` alone costs with each helper, at the loss of the session or at the return, the `restart-time 0` form that avoids it, and the `stale-time` that FRR needs for that form (D16), how long Ze keeps the routes of a peer that is back ("Peer Restarts" and "Fail-Safe", D18), and what a purge by hand leaves and which command the engine runs to end a retention (D19), and that a client of `bgp-rr` or `bgp-rs` can be given a retained route when another source withdraws, and what a stop of `bgp-rib` does to retained routes (D22); `docs/guide/add-path.md`: the PATHS-LIMIT row on a retained path (D22); `docs/architecture/storage-backends.md` ("BGP graceful-restart permission"): the longer grant |
| 7 | Wire format changed? | No | The format of both capabilities is unchanged. Only the value of a bit changes (D11, D16) |
| 8 | Plugin SDK/protocol changed? | Yes | `pkg/plugin/rpc` gains the name of the answer "End-of-RIB not sent yet" (D12), documented in `docs/architecture/api/process-protocol.md`. The same page gets the value in the offer of `readvertise` and the outcome *left to an election* (D22, phase 5i), the three new numbers of `failure-cause`, 3 *export filter did not answer*, 4 *not settled yet* and 5 *source ended*, with what a caller does with each, and the two values for a filter that hangs (D22, phase 5h), the list of bound replays (D23), the End-of-RIB in "Event Delivery" (D24) and the wait that a command declares (D25). `docs/plugin-development/protocol.md` and `docs/plugin-development/commands.md` get the new field of `CommandDecl` (D25). `docs/architecture/plugin/rib-storage-design.md` gets "Owner-excluded operational replay" and "Stale Route Tracking" (D23, D25), and `docs/architecture/testing/ci-format.md` the example in its `repeats` row (D23). For D26: `docs/plugin-development/handlers.md` ("Route filters": a filter can run beside `OnEvent`, internal and forked), `docs/plugin-development/protocol.md` ("The filter-update batch": a plugin in another language must answer while it waits for Ze), `docs/architecture/api/process-protocol.md` (the `filter-update` row of "Engine to Plugin (Callbacks)": the worker, its order, its room and its stop), and `docs/guide/graceful-restart.md` ("Running bgp-gr in a child process": what Ze refuses after such a `bgp-gr` was stopped with `long-lived` configured, and the commands that repair it: first `request plugin restart bgp-gr`, then `request peer <source> refresh <family>` for a client of `bgp-rr` or `bgp-rs`; `request peer <client> teardown 4` when the source is down, for a client of `bgp-rr`, or of `bgp-rs` with `bgp-adj-rib-in`; and `clear bgp rib out` for a client that `bgp-rib` itself feeds; and that a `bgp-rib` in its own process takes no event during a long command, so with large tables the operator runs it in the daemon or raises `ze.plugin.delivery.timeout`, R-43) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc9494.md`: "F Bit Coordination", "Open Defects" and the enrolment reason said that the bit of code 71 is always 1 (D16). `standards/rfc/short/rfc4724.md`, "Later RFCs": `rfc8538.md` has one requirement row. No requirement row or tag changes in either. The discrimination records of the requirements that this spec's tagged tests name: `RFC4724-4-2` (V2, with a new audit), `RFC4724-4.2-13`, `RFC7313-4-1`, `RFC7313-4-6`, `RFC7313-4-13`, `RFC2918-4-3`, `RFC9494-4.2-11` and `RFC9494-4.2-12`, and `RFC9494-3.1-2`, whose two tests change. For D22, `RFC4724-4.2-5`, `RFC9494-4.4-1` and `RFC7313-4-2`. For D23, `RFC7313-4-2` and `RFC9494-4.3-1`. For D25, `RFC4724-4.2-3`, `RFC4724-4.2-10` and `RFC4724-4.2-11`; the two written test files carry no tag yet, and phase 5k adds them |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` |
| 11 | Affects daemon comparison? | Yes | `website/data/comparisons/bgp.json` and `nos.json`: the cells on graceful restart and LLGR (`6a006f523c`, `a37966f438`) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/api/process-protocol.md` ("Original source leases": the cleanup of an ended process also withdraws retained routes, D22); `docs/architecture/plugin/plugin-system.md` (the registration fields: the families a plane keeps, D16); `docs/architecture/plugin/rib-storage-design.md` ("Stale Route Tracking (Graceful Restart)": the deadline after the return, D18, and which purge ends a cycle, D19); `docs/architecture/behavior/peer-lifecycle.md` (the sentence that names the command of the engine's purge, D19, and who answers a refresh during the startup hold for a peer with `rib from disable`, D12); for D22, `docs/architecture/core-design.md` ("Routes of an ended source"), `docs/architecture/plugin/rib-storage-design.md` ("Source-DOWN replacement and sent ordering": the rule on down peers in an election, in both places that state it, and what a round does with a route whose source has no Established session: sent under a write token or passed over, never held, once the receipt is closed), `docs/architecture/update-building.md` ("Shared ownership admission": the same rule on such a route, the PATHS-LIMIT election, what an election does when a filter gives no answer, the 5 seconds that a round allows for such filters, and two additions: the EoRR that waits for the prefixes an election owes, phase 5h, and `readvertise`, whose offer can be left to an election, phase 5i) and `docs/architecture/bgp/structural-forwarding.md` ("Withheld routes are withdrawn": the same exception, beside the rule for a live forward, and the rule that a refresh from `bgp-rib` also ends without an EoRR when a filter gave no answer, with its one wait of 5 seconds, phase 5h). Also for D22 in phase 5h, `docs/architecture/bgp/replay-cursor.md` (the refresh that ends without an EoRR, which it describes for a peer with `rib from disable` only) and `docs/architecture/plugin/rib-storage-design.md` (the paragraph on `replayLegacyRefresh` and `resendFamiliesBracketed`: when the EoRR waits and when none leaves). The pages for D23, D24 and D25 are in rows 3, 5 and 8. For D16, on what VPP keeps while Ze restarts and why Ze claims nothing for it: `docs/architecture/fib/README.md`, `docs/architecture/fib/fib-vpp-route-ownership.md` ("The sweep") and `docs/guide/vpp.md` (the text on the upgrade); and `docs/research/vpp-deployment-reference.md` ("Design decisions": the row of 2026-11-28 no longer holds) |
| 13 | Route metadata keys added/changed? | No | `stale` and `rebuilt` metadata keys are already documented at HEAD |
| 14 | Prometheus counters added/changed? | No | None added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Two hidden commands, `request bgp rib purge-retained` (D19) and `request bgp rib source readvertise` (D23), on the pages of rows 3, 5, 8 and 12. No new plugin, event, send type, or capability |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked with `./le spec citation anchors`: the pages this spec updates (rows 2, 3, 6, 8, 10 and 12) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The `graceful-restart` examples of `docs/guide/graceful-restart.md` |

### Public Pages (BLOCKING when an operator sees the change)
Added at the closure. The last column names the commit that updated the page.

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/fib-dummy.md` | The bit stays clear, except under `forwarding-state-always` | 5m, `74d081b883` |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/graceful-restart.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/guide/add-path.md`, `docs/guide/plugins.md`, `docs/features/bgp-protocol.md` | Rows 2, 3, 5 and 6 above | `a8a273f431` to `1abb4cb6f8` |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: nine pages that `./le doc pages list` ties to the change were read at their source link, and none describes retention, refresh or the two bits | - | closure |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/bgp.md` and `website/compare/nos.md`, through their data files. `website/compare/igp.md` was read and is still right | The cells on graceful restart and LLGR described the old bit and the old wait | `6a006f523c`, `a37966f438` |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `bgp-gr.md`, `graceful-restart.md`, `upgrade-and-restart.md` and the pages that follow the ones above | They copy the old text | wiki sync |

## Design presentation

### What changes

This spec finishes how Ze restarts and how it helps a neighbor that restarts. The
routes that Ze itself brings back after its restart are the child's work, and the
advertisement of long-lived stale routes is the LLGR egress child's, except for D22
and D23, which come after it. One FRR
10.7.1 scenario also proves the flush after a NOTIFICATION, which landed before.

Two unit proofs of that flush are added as well (V2). They change no behavior.

These changes concern what an operator sees, most of them at a restart:

- **What Ze claims after its own restart (D11, D16).** Ze sets the Forwarding
  State bit for a family only when the kernel kept every route of that family
  that Ze recorded at the stop, and only while it still waits for its peers. Both
  capabilities say the same. The claim is now possible for as long as a helper
  keeps Ze's long-lived routes. An operator whose router forwards no traffic, such as a
  dedicated route reflector, can order the claim per family with
  `forwarding-state-always [ ipv4/unicast ipv6/unicast ];` in `graceful-restart`. It is
  off by default, and `ze doctor` warns when it is on and Ze will write the routes of
  BGP to the kernel or to VPP, with or without a `fib` block. Without the setting the bit
  stays clear on a router with VPP: VPP can keep its routes while Ze restarts, but Ze does
  not check which ones. A spec of its own owns that check.
- **A refresh before the End-of-RIB (D12).** Ze answers it in full after the
  End-of-RIB, whoever asked, and a command says that it waits. This includes a neighbor
  that asks while `bgp update-delay` holds back the first routes. Later in a session a
  refresh waits until `bgp-rib` has recorded every route that left before it. When that
  takes longer than 10 seconds, the family fails with a log line and its repair, and the
  whole refresh is sent again once the record is complete.
- **`clear bgp rib out` stays in its network instance (D12).** For peers with `rib from
  disable` it looked only at the default instance.
- **How long a lost peer binds Ze (D17).** `max-stale-time` limits the time a
  peer can ask for.
- **How long a returned peer's old routes stay (D18).** They stay until its
  End-of-RIB, or until `end-of-rib-wait` ends.
- **A purge by hand reports no false failure (D19).** The operator removes the
  stale routes of a peer, and Ze raises no error when that peer returns.
- **A client keeps a prefix that Ze still retains (D22).** Another source withdraws
  the prefix, and the client gets the retained route. It keeps that route until the
  retention ends or a better one comes. When the long-lived period starts, a client
  moves to a fresh route if there is one. There is nothing to configure.
- **The start of the long-lived period sends each route once (D23).** Today every
  neighbor gets the routes of the other sources again. A neighbor for which `bgp-rib`
  itself chooses the routes also gets the stale routes twice.
- **An End-of-RIB takes effect while another source leaves (D24).** Today the two can
  wait for each other for 30 seconds or longer, and the stale routes then stay until the safety
  timer. This was found by reading and not reproduced.
- **A route that Ze received last is not lost at a restart (D25).** Today a command of
  `bgp-gr` can overtake an UPDATE that still waits for `bgp-rib`. The clients then get
  a withdrawal of a route that Ze must retain, or that the neighbor has just sent
  again. This was reproduced on 2026-12-28 by tests that hold the queue. How often it
  happens under load is not known.
- **`bgp-gr` in its own process can answer for a route while it works (D26).** Today it
  cannot, when a peer configures `long-lived`: Ze refuses the routes that `bgp-gr` itself
  waits for, and can stop `bgp-gr`. This was reproduced on 2026-12-29 by a functional
  test. Ze also reset the sessions of two clients in that run.

**Four of these change what a plugin of another party can see.** They are public
contracts, so they are named here, and the first three again under "Choices for Thomas":

- **The filter of a Go plugin in its own process can run beside its other callbacks
  (D26).** State that they share needs a lock or a snapshot, as in an internal plugin.
- **The declaration of a command gets one optional field (D25).** It says that the
  command runs after the plugin's queued events. A plugin that does not write it sees
  no change.
- **The engine no longer waits for a plugin at an End-of-RIB (D24).** It still hands the
  event to the plugins in the same order, dependents first. A plugin can no longer
  assume that the plugins before it have finished with that event. At the start and the
  end of a session Ze still waits.
- **The answer to a BoRR gets one optional member (D12).** `last-update-id` names the last
  UPDATE before it. A plugin that builds its list of sent routes from sent events applies
  that event before it reads the list (`docs/plugin-development/protocol.md`). A plugin
  that does not read the member sees no change.

### Before and after

Items 1 to 4, 6, 15 and 16 are the LLGR egress child's.

5. **Interop:**
   - Before: `bgp-graceful-restart-frr` skips NOTIFICATION teardown.
   - After: it passes against FRR 10.7.1, after failing with D1 reverted.
7. **`request reboot` with `fib kernel` and `flush-on-stop` false:**
   - Before: the next OPEN carries R and F for every family, though the new kernel holds none of Ze's routes; a helper keeps forwarding on routes Ze no longer has until its stale timer runs out.
   - After: R with F clear; the helper drops its stale routes at once (RFC 4724 Section 4.2), and Ze's routes return as Ze learns them. A `request restart` on the same kernel boot keeps R and F as today.
8. **`request restart`, then `ip route del 198.51.100.0/24 proto 250` before Ze is back:**
   - Before: the next OPEN carries R and F; the helper keeps sending traffic for 198.51.100.0/24 to Ze, whose kernel no longer has a route for it.
   - After: R, with F clear for `ipv4/unicast` and set for `ipv6/unicast`. The log names `198.51.100.0/24` as the recorded prefix the kernel no longer holds. The helper drops its stale IPv4 routes at once and re-routes around Ze until Ze re-advertises, and keeps the IPv6 ones. On a session that also carries `ipv4/mpls-label`, F is clear for that family too, because its routes are in the same forwarding table.
9. **`request restart` of a session that carries `ipv4/unicast` and IPv4 FlowSpec (D16):**
   - Before: F is set for both families, though Ze removes its old FlowSpec rules as it starts. A first start sends F clear in code 64 and F set in code 71.
   - After: F is set for `ipv4/unicast` alone, and both capabilities say the same. A first start sends F clear in both.
10. **A peer asks Ze to keep its long-lived stale routes for 194 days, then disappears (D17):**
    - Before: Ze keeps them for 194 days.
    - After: with `long-lived { family ipv4/unicast { stale-time 3600; max-stale-time 86400; } }` Ze keeps them one day, and logs the peer, the family and both numbers.
11. **A peer with `manual-eor` asks for a refresh before the End-of-RIB was requested (D12):**
    - Before: with `rib from disable` the peer gets no answer, ever. Otherwise it can get the routes and an EoRR with no BoRR before them, so it purges nothing.
    - After: once the End-of-RIB is sent, the peer gets BoRR, the routes and EoRR. An operator who runs `clear bgp rib out` in that time reads that the family is postponed until the End-of-RIB.
12. **A neighbor announces a Restart Time of 120 seconds, is back after 20, and advertises again 135 seconds after the loss (D18):**
    - Before: Ze removes its routes 125 seconds after the loss, and gets them again 10 seconds later. Traffic through that neighbor stops in between, though the neighbor still forwarded.
    - After: Ze keeps them until the neighbor's End-of-RIB. A neighbor that never sends one loses the routes it did not send again when `end-of-rib-wait` ends.
13. **Ze has `short-lived { restart-time 120; }` and `long-lived { family ipv4/unicast { stale-time 3600; } }`, and is back after 10 minutes (D16):**
    - Before: the grant ended after 120 seconds, so F is clear and the helper drops the routes that the kernel still forwards.
    - After: the grant lasts 3720 seconds. With every recorded route still in the kernel, F is set and the helper keeps them until Ze's End-of-RIB.
14. **An operator runs `request bgp rib purge-stale 192.0.2.1` while that peer restarts, and the peer returns (D19):**
    - Before: the routes go. At the peer's End-of-RIB Ze raises `doctor-bgp-gr-rib-command-failed`, though nothing failed.
    - After: the routes go, and Ze raises nothing.
17. **Two neighbors offer 198.51.100.0/24 to a client of `bgp-rs`. One is restarting, and the other withdraws the prefix (D22, reproduced on 2026-12-28 by the draft tests):**
    - Before: the client gets a withdrawal, though Ze retains the route of the restarting neighbor.
    - After: the client gets the retained route, in one UPDATE that replaces the other one. If the restarting neighbor does not come back, or comes back without the prefix, the client gets the withdrawal when the retention ends.
    - An operator who looks at the client's session sees a route whose source is down. `show rib bgp | received | status` names that source under `gr-state`.
    - If the restarting neighbor is already in its long-lived period, a client with LLGR gets the route marked LLGR_STALE. An external client without LLGR gets the withdrawal, as today.
    - If the other neighbor goes in the short time before Ze has decided to retain the routes, the client can get a withdrawal, or a worse route, and then the retained route.
    - If the `bgp-rib` process ends, every client gets the withdrawal of the retained routes. A route of a live neighbor comes back when that neighbor has sent it again.
    - If the client held the restarting neighbor's route and the other neighbor still offers the prefix, the client moves to that one when the long-lived period starts. Before, a client with LLGR stayed on the stale route.
18. **The Restart Time of a lost peer ends and its long-lived period starts (D23):**
    - Before: a neighbor gets every route of the other sources in that family once more. It gets each stale route twice, or once when it is a client of `bgp-rr` or `bgp-rs`.
    - After: it gets each stale route once, or the route that replaces it, and nothing else. A neighbor that may not hold the route gets the withdrawal, as today.
    - A client of `bgp-rr` or `bgp-rs` without LLGR, when another neighbor still offers the prefix (D22): before, it got a withdrawal and stayed without the prefix. After, it gets the other neighbor's route. Until that election has run it keeps the stale route, unmarked (R-46).
19. **A route server member leaves while another one is back from a restart and sends its End-of-RIB (D24, read in the code and not run):**
    - Before: the clients keep the routes of the member that left for 30 to 60 seconds. The old routes of the returned one stay until the safety timer.
    - After: both go as soon as Ze has decided each prefix.
20. **A neighbor with graceful restart announces 203.0.113.0/24, and its TCP session is lost at once (D25, reproduced on 2026-12-28 with the queue held):**
    - Before: a client gets a withdrawal of 203.0.113.0/24 when `bgp-rib` had not read that UPDATE yet.
    - After: Ze retains the route, and the client keeps it. The same holds for a route that a returned neighbor sends again just before its End-of-RIB.
    - When the queue does not empty in 30 seconds, Ze raises `doctor-bgp-gr-rib-command-failed`. After a lost session the clients then lose the neighbor's routes, as without graceful restart.
21. **`bgp-gr` runs in its own process, `long-lived { family ipv4/unicast { stale-time 3600; } }` is configured without `short-lived`, and a neighbor is lost (D26; the circle was reproduced on 2026-12-29 at the loss of a neighbor with two clients, and the resend of this example was read in the code):**
    - Before: Ze asks `bgp-gr` about each marked route while `bgp-gr` waits for those routes to leave. Each question fails after 5 seconds, the routes are refused, and Ze stops `bgp-gr`. It then refuses every new route to every neighbor.
    - After: `bgp-gr` answers, and the clients with LLGR get the marked routes.
    - If `bgp-gr` is stopped for another reason, Ze still refuses every new route until an operator starts it again. A client that needs an election gets the withdrawal and keeps its session. Before, Ze reset that session (R-50).

22. **A dedicated route reflector that runs BGP alone, or that has `fib { dummy { } }`, restarts, with `forwarding-state-always [ ipv4/unicast ];` (D16, C-2):**
    - Before: the peers drop the reflector's routes when it is back and learn them again.
    - After: the peers keep them until the End-of-RIB. Without the setting nothing changes for them.
23. **A router with BGP, OSPF and no `fib` block runs `request restart` (D16):**
    - Before: Ze loaded `fib-kernel` itself, and the kernel keeps forwarding. The next OPEN carries R with F clear, so the peers drop routes that still work.
    - After: the next OPEN carries R and F, as with a written `fib { kernel { } }` block, and the peers keep the routes until the End-of-RIB.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Write the claim in the family entries of `short-lived` and `long-lived` (D16, C-2) | A family entry in `short-lived` narrows code 64, and the two lists could disagree. One list beside them acts on both capabilities |
| Make the claim only after a planned restart (D16, C-2) | A crash is when a route reflector needs it most, and RFC 9494 Section 5 says "always" |
| Send the BoRR anyway (D12) | `RFC7313-4-6` forbids it |
| Send the routes with neither BoRR nor EoRR (D12) | `RFC7313-4-1` asks for the BoRR before the routes of a refresh, and the peer could purge nothing |
| Hold the refresh event itself in the session, away from every plugin, until the End-of-RIB is sent (D12) | One place instead of two, but a script on a `manual-eor` peer may be the one that requests the End-of-RIB: it would wait for an event that waits for it |
| Have BGP list the families a forwarding plane keeps (D16) | BGP would name a plane's facts, and each new plane would need an edit in BGP. The plane registers them |
| Refuse a peer's OPEN when its stale time is above the limit (D17) | The RFC lets Ze reduce the value locally, and a refused session loses every route |
| Read the kernel boot identity in this spec to decide F (D11) | The child already reads it and consumes the record before any plugin starts; a second reader would be a second declaration of one fact |
| Move D11 into the child | The child's Known Limitations hands the Forwarding State bit to this spec, and the child's ACs are about route retention, not the capability; the child only has to hand over one more fact it already computes |
| Leave a removal by another program between the stop and the start to a risk row (the child's R-11), setting F from the record and the boot identity alone | RFC 4724 Section 3 defines F as saying "the forwarding state for routes that were advertised with the given AFI and SAFI has indeed been preserved during the previous BGP restart", and Section 4.1 allows it "only if the forwarding state has indeed been preserved". The condition is the state of the forwarding plane, not Ze's intent, and the guide already promises the bit means the routes "were still being forwarded while Ze was down". A route removed before the start was not preserved, and Ze can see that at the moment it decides the bit with one dump `fib-kernel` already knows how to take; a risk row would set F on a state Ze could know is false, which the RFC does not allow and no strong reason excuses |
| Clear F for every family when one prefix is missing | D16 decides F per family anyway, and the record names the forwarding table of each prefix. A helper would drop routes of another table that the kernel still forwards |
| Clear F only for the family of the recorded route, and keep it for the other family that uses the same forwarding table | The record holds only the winner of a prefix. When a neighbor sent a prefix as unicast and as labeled unicast, the kernel lost it for both, and Ze would claim the other family without knowing that its forwarding state was preserved (RFC 4724 Section 4.1) |
| List in code 64 the families that are only in code 71 (D16) | It would undo the `0000` that the decision of 2026-11-22 rests on, and the operator already has a form that lists them: `short-lived { restart-time 0; }` |
| Leave F set for as long as the grant lasts (D16) | The kernel routes that nobody refreshed are removed when the deferral ends, so a session opened later would claim routes that are gone |
| Stop the safety timer of `bgp-rib` at the return and add no new limit (D18) | It is what BIRD appears to do. A neighbor that never sends End-of-RIB would then keep its old routes in Ze for ever, also when `bgp-gr` has stopped |
| Let the timer of D18 run in `bgp-rib` alone | The state that waits for the End-of-RIB is in `bgp-gr`, and only it knows which families are in their long-lived period |
| Reuse `max-delay` for the length (D18) | `max-delay` says how long Ze waits after its own restart. How long Ze waits for another router is a different question, and one peer can need another answer |
| Have `bgp-gr` ignore the refusal (D19) | A refusal for an unknown connection can also be a real fault, and it would then be hidden |
| Have `bgp-rib` answer zero for a connection it does not know (D19) | It hides the same real faults: a wrong connection, or a `bgp-gr` that did not take the engine's announcement. `TestGRSourceCommandRegistrationAndRefusal` holds the refusal of an unknown source |
| Have `bgp-rib` remember the connections it finished (D19) | A list with no natural end. `physicalSourceKnownLocked` accepts only a connection that still has a lifetime |
| Keep one command for the operator and the engine (D19) | After the engine's purge nobody releases the cycle, so `gr-state` would name a retention that is over, for hours with a long-lived period |
| Have `bgp-gr` release the cycle when the engine announces the end (D19) | The engine's purge would no longer be the one that removes the routes and reports a failure. The order that `runRetainedPurge` documents would change for a wrong log line |
| Rank retained routes last in the Restart Time too (D22) | `RFC4724-4.2-5` forbids telling them apart. BIRD does not test staleness there, and FRR tests it only at its last tie-break. A client would leave a better route for the length of a restart |
| Send the withdrawal, then have `bgp-rr`, `bgp-rs` or `bgp-rib` replay the retained route (D22) | A replay ranks nothing |
| A second election in the reactor for retained routes alone (D22) | Two rankings of one prefix can disagree. The reactor holds no routes |
| Send a retained winner without a write token, on the word of `bgp-rib` (D22) | A purge could finish while the write is still under way, and nothing would take the route back |
| Wait, for the one prefix, until it is known whether the source is retained (D22) | `bgp-gr`'s purge of an earlier cycle comes before its decision and waits for `bgp-rs` to settle every departure, and a departure waits for its election. The election would wait for the decision, and the decision for the election, until the engine ends the wait of the departure, after 5 seconds at most for each client (before commit `fcc2f80911`, until the cleanup gave up after 30 seconds). The clients would keep the route that is gone for that time. Limiting the wait to sources with graceful restart does not change that order |
| Let an election choose a source as soon as its lease is retained, and have `bgp-gr` record the long-lived period before it retains (D22) | That stops an unmarked route and a route to a client without LLGR. An election could still send a route with NO_LLGR, or rank the route as an equal of a fresh one |
| Judge from the capabilities and the reason of the close (D22) | They can only say that nothing is retained. The right to send comes from the lease, which `bgp-gr` decides |
| Reset the client's session when `bgp-rib` ends (D22) | It would cost every route of that client, for the few that were retained |
| Have `bgp-rib` withdraw every long-lived stale route from its clients, to start the elections (D22) | A client with LLGR and no other route would lose the prefix for a moment |
| Keep `offersRetained` for every retained route (D22) | A reload would then restore a retained route by another rule than the election uses, and the two could choose differently |
| Keep D7 (Restarting Speaker forwarding deferral vs IGP) inside this spec | D7 touches `locrib`, `sysrib`, `zefs`, and Linux/QEMU kernel verification, completely disjoint from BGP filter/community/interop work; splitting into child spec `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` keeps both designs focused |
| Leave every resend of a long-lived stale route to an election, a refresh included (D22) | The client gets BoRR and EoRR with no route between them and removes the route, and the election writes nothing because Ze recorded the same bytes. RFC 7313 Section 4 and RFC 2918 Section 4 ask for the route |
| Write the withdrawal of a long-lived stale route at once, alone or with the prefix owed (D22) | Alone, the client stays without a route that another source offers. With the prefix owed, it gets two UPDATEs and a gap. "Why the withdrawal is left to the election" in the design weighs the three |
| Keep the resend of the whole family and skip only the ordinary neighbors (D23) | The clients still get every unchanged route. "D23: the design" lists the others |
| Give each session its own queue of End-of-RIB events (D24) | It must block when it is full, which reopens the circle. "D24: the design" lists the others |
| Wait before every plugin command (D25) | One old failed event would refuse every later purge and retention. "D25: the design" lists the others |
| Serve filter questions on a worker as `source-policy` has, or have `bgp-gr` work outside its event handler (D26) | The first does not end the circle, because the event loop itself hands out that work. The second repairs one plugin and not the resend of D23 or the wait of D25. "D26: the design" lists the others |

### Documents departed from

Two recorded decisions and one sentence of each of two RFCs are departed from. The main
session tells Thomas about all four.

| Document | Section | Before | After | Whose words | Reason |
|----------|---------|--------|-------|-------------|--------|
| `plan/records/rfc-verdict-test-fix-pass-rulings.md` | OWNER RULING 7 (2026-10-02, Thomas, RFC4724-4-4) | *"The F bit keeps its existing rule (set only when the forwarding plane kept its routes)."* | That rule holds for every family that is not under `forwarding-state-always`. For a family under it the bit is 1 in every OPEN, because the operator ordered it (C-2). The setting is off by default | The record's, not Thomas's. His words in that ruling are about which families the capability lists, and C-2 does not change that list: "we should allow this for all family for which the Ze configuration has a RIB and can re-send the routes, so it depends on the plugin loaded" | RFC 4724 Section 4.1 opens the rule with "Unless allowed via configuration". RFC 9494 Section 5 says of dedicated route reflectors that "it makes sense to always set the F bit" |
| `docs/research/vpp-deployment-reference.md` | Design decisions, the row of 2026-11-28 | *"VPP is post-release."* | VPP is supported in the first release. The row stays as the record of that day, and the page now says above the table that it no longer holds | Thomas's, in both decisions | His decision of 2026-12-30, in `docs/architecture/cli/plugin-modes.md`: "VPP is supported in the first release alongside the Linux kernel dataplane" |
| `standards/rfc/full/rfc4271.txt` | 9.2.1.1. Frequency of Route Advertisement | *"Two UPDATE messages sent by a BGP speaker to a peer that advertise feasible routes and/or withdrawal of unfeasible routes to some common set of destinations MUST be separated by at least MinRouteAdvertisementIntervalTimer."* Ze has no such timer and spaces no pair of UPDATEs | Ze still has no such timer. D22 adds one pair that is not spaced: a withdrawal, then the retained route, when another source goes before every plugin handled the end of the restarting one | The RFC's | The gap is older than this spec, for every change of route, and `standards/rfc/short/rfc4271.md` records it (`RFC4271-9.2.1.1-2`). RFC 4271 Section 9.2 asks for the withdrawal, and RFC 4724 Section 4.2 for the route |
| `standards/rfc/full/rfc7313.txt` | 4. Operation | *"After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."* After `bgp-rib` joined a running session, the EoRR left although `bgp-rib` did not know the configured and direct routes sent before, so the neighbor removed them | On such a session a refresh ends with no EoRR, and none is owed, until `bgp-rib` has applied a sent event as late as the UPDATE that the BoRR names. That is so also when every route was sent again. After such an event, or after a sent event that was refused or lost, the EoRR still leaves without the routes that `bgp-rib` does not know | The RFC's | Without the knowledge of what was sent, an EoRR makes the neighbor remove valid routes, and no EoRR leaves it with stale ones until its own limit. The second is the smaller harm. The repair is that `bgp-rib` learns what was sent before it joined: defect G-7 of `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md`. `standards/rfc/short/rfc7313.md` marks `RFC7313-4-2` partial for it |

This spec also changed behavior that the pages below described. Each page said X, this
spec changes it to Y, and the page now says Y. Each of those sentences described the code
and not a decision. The last column names the reason and the row of the Documentation
Update Checklist. The rows of "Design documents" quote what each page says now.

| Document | Section | The page said | This spec changes it to, and the page now says so | Reason, checklist row |
|----------|---------|---------------|---------------------------------------------------|-----------------------|
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | *"configuring no FIB at all, means nothing was preserved and the bit stays 0."* | True for a router that runs BGP alone without the new setting. When Ze loads `fib-kernel` itself, for `static`, OSPF or IS-IS, the bit follows "The rule for F" as with a written block. For a family under `forwarding-state-always` the bit is 1 in every OPEN | D16, C-2. Rows 2 and 6 |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | *"Ze always sends it as 1, on a cold start too"*, *"so after a cold start Ze reports preserved state it does not have."* | The bit of code 71 follows "The rule for F", as the bit of code 64 does. A cold start sends 0 | D16. The page described the fault that this spec repairs. Row 6 |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | *"to Ze, and both are written on the way to the OPEN."*, *"the Restart State and Forwarding State bits stay clear."* | True for a family that is not under `forwarding-state-always`. For one that is, `bgp-gr` writes F from the configuration, and it is 1 also when the marker cannot be read | D16, C-2. Row 2 |
| `docs/guide/graceful-restart.md` | The Two Bits Ze Sets at Connection Time | *"and only when the forwarding plane kept its routes."*, *"The forwarding plane determines the Forwarding State bit."* | "The rule for F" decides per family: the grant, the record, the plane and the running deferral. For a family under the setting, the setting alone decides | D11, D16, C-2. Rows 2 and 6 |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | *"received peer values govern Ze's helper timers"*, *"The LLST expiry uses the time in the"* peer's received OPEN, *"Each family's LLST deadline is the original GR deadline plus that family's"* received time | The smaller of the received time and `max-stale-time` governs each of them | D17. Rows 2 and 6 |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494), Peer Restarts, Special Case: Skip GR | *"for each family with a nonzero received Long-Lived Stale Time"*, *"plus exchanged LLGR families whose received LLST is nonzero"*, *"declare LLGR for that family and its received LLST is nonzero, Ze retains it"* | Each condition reads the lowered time, so `max-stale-time 0` gives the family no long-lived period | D17. Row 6 |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | An idle member is removed at the first idle time *"that ends after the Restart Time, and the Long-Lived Stale Time when the neighbor"* negotiated one | The same, with the lowered time | D17. Row 6 |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | Each start of a long-lived period calls *"`clear bgp rib out-excluding-owner`, which resends the whole family to every"* destination | It calls `readvertise`, which sends the marked routes of one connection | D23. Row 5 |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | A neighbor *"that runs Ze removes the routes still stale five seconds after the Restart Time,"* *"counted from the loss of the session, so there the restart and `max-delay`"* together must take less than that | It keeps them for its `end-of-rib-wait`, counted from the return, so `max-delay` alone must stay below that | D18. Row 2 |
| `docs/guide/configuration.md` | Startup Convergence Hold (`update-delay`) | *"Ze sends no UPDATE and no End-of-RIB marker until the hold"* ends | True with one exception: a peer with `rib from disable` that asks for a refresh gets its configured routes at once, when Ze did not advertise graceful restart to it or the session has no enhanced route refresh | D12, AC-14 (g) and (h). The code did this before, and no End-of-RIB is owed first on such a session. Row 2 |
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | A held neighbor's ROUTE-REFRESH: *"`bgp-rib` keeps the request until that"* event, with no word on `rib from disable` | The reactor answers a peer with `rib from disable` itself: after the End-of-RIB where the BoRR has to wait for it, and at once otherwise | D12, AC-14 (b), (g) and (h). Row 12 |
| `standards/rfc/short/rfc9494.md` | F Bit Coordination | *"Ze does not do this today: see "Open Defects" below."* | A family has one answer for the bits of code 64 and code 71 | D16. Row 9 |
| `standards/rfc/short/rfc9494.md` | Open Defects, and the enrolment reason in Meta | *"`gr_llgr.go::parseLLGRCapValueWithOmissions` sets the long-lived F bit for every family when the configuration is loaded, and nothing clears it."* | The bit is clear when the configuration is loaded, but for a family under `forwarding-state-always`, and the reactor sets it as "The rule for F" says. The section now names the one gap left, Section 4.7.2 | D16, C-2. Row 9 |
| `docs/guide/configuration.md` | Dummy FIB Backend (`fib dummy`) | Ze *"keeps the BGP Graceful Restart Forwarding State bit clear."* | True for a family that is not under `forwarding-state-always`. For one that is, the bit is 1 | C-2. Row 2 |
| `features/fib-dummy.md` | Description | *"so BGP Graceful Restart leaves its Forwarding State bit clear."* | The same change | C-2. Row 2 |
| `docs/guide/graceful-restart.md` | Long-Lived Graceful Restart (RFC 9494) | *"State and End-of-RIB events run in reverse implementation-dependency order:"* | The start and the end of a session run in that order. An End-of-RIB is handed over in that order and not waited for | D24. Row 5 |
| `docs/guide/graceful-restart.md` | Readvertising a Stale Route | *"omit the exact original peer whose"* | It uses the hidden source command `readvertise` | D23. Row 5 |
| `docs/guide/graceful-restart.md` | Readvertising a Stale Route | A neighbor without LLGR: *"Withdraw the route (Section 4.3)"*. The withdrawal left at once when the long-lived period started | A client of `bgp-rr` or `bgp-rs` keeps the old route, unmarked, until its election has run. It then gets another source's route or the withdrawal. No single limit bounds the time (R-46). When no process answers elections, the withdrawal still leaves at once | D22, phase 5i. An immediate withdrawal leaves the client without a prefix that another source offers. RFC 9494 Section 4.3 says SHOULD NOT and gives no time. The decision of 2026-12-27 stands: the neighbor ends without the route. Row 5 |
| `docs/architecture/api/process-protocol.md` | Original source leases | The cleanup of an ended process *"revokes and joins original-source writes before retiring that incarnation's current selected output"* | For the process that answers elections, it also withdraws the retained routes under its leases | D22. Row 12 |
| `docs/guide/graceful-restart.md` | Fail-Safe | *"The timer keeps running after the peer reconnects"* | The return gives the timer a new deadline: `end-of-rib-wait` plus 5 seconds, counted from the return | D18. Rows 2 and 6 |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | A family in conventional GR *"keeps its own Restart Time plus five seconds."* | True until the session is back; from then on `end-of-rib-wait` plus 5 seconds | D18. Row 12 |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | The RIB discards the cycle when the peer goes down without *"retention or an operator purges the last stale path, even with no Adj-RIB-In."* | An operator's purge ends only a cycle that an operator opened. A cycle of `bgp-gr` stays until `bgp-gr` releases it, its safety timer ends or the engine ends the retention | D19. Row 12 |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | *"The engine runs `request bgp rib purge-stale` for the address."* | The engine runs the hidden `request bgp rib purge-retained` | D19. Row 6 |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | *"A retained route is never left to an election, because an election ranks routes of live sessions only."* | A retained route goes to the election like any other. The old rule stays for a source that no electing process receives | D22. Row 12 |
| `docs/architecture/plugin/rib-storage-design.md` | Source-DOWN replacement and sent ordering | The RIB skips the candidates of *"down peers"* | It skips those of a down peer whose routes are not retained | D22. Row 12 |
| `docs/architecture/plugin/rib-storage-design.md` | Source-DOWN replacement and sent ordering | A survivor whose source has no Established session *"to send it from (a source graceful restart holds, or one going away) cannot be"* written. It is held, or owed again with the source excluded | True while the receipt of the ended session is open. After that a retained route is sent under a write token or passed over. No prefix is settled as held on it, and nothing is excluded, but for a client with a PATHS-LIMIT | D22, phase 5h. Row 12 |
| `docs/architecture/update-building.md` | Shared ownership admission | *"graceful restart retains is pinned and keeps its slot"* | It is ranked, and keeps its slot while it is among the best | D22. Row 12 |
| `docs/architecture/update-building.md` | Shared ownership admission | *"admission the worker cannot decide resets the destination session. Every"* | True for the other cases. A route is refused when its filter gives no answer and has `on-error reject`, and the election goes on to the next route or the withdrawal | D22. Row 12 |
| `docs/architecture/update-building.md` | Shared ownership admission | *"A survivor whose source has no Established session to send it from is held"*, or owed again with the source excluded | The same change as in the row on `rib-storage-design.md` with "cannot be" written | D22, phase 5h. Row 12 |
| `docs/architecture/bgp/structural-forwarding.md` | Withheld routes are withdrawn | *"A filter step that could not run is a drop, not a reject. Export policy decides"* | True for a live forward. For a route that an election offers, it is a refusal of that route | D22. Row 12 |
| `docs/guide/command-reference.md` | RIB Commands | *"Each family is sent between a BoRR and an EoRR to a peer that negotiated Enhanced Route Refresh"* | True when every route of the family was sent, withdrawn or settled. While an election owes a prefix the EoRR leaves later. When an export filter gives no answer the family fails, and no EoRR leaves | D22, phase 5h. Row 3 |
| `docs/architecture/api/commands.md` | RIB Commands | *"brackets each family with a BoRR before and an EoRR after"* | The same change | D22, phase 5h. Row 3 |
| `docs/guide/add-path.md` | Best paths under the peer's limit | A path graceful restart retains: *"Nothing: it keeps its slot."* | The same change | D22. Row 6 |

The decision of 2026-11-22 in `docs/guide/graceful-restart.md` is not departed
from: a peer with `long-lived` alone keeps `0000` in code 64 (D16).

### Choices for Thomas

All six are decided, and no phase waits for an answer. Thomas saw the six choices on
2026-12-28 and answered with a criterion: "We have not released, we can change
documentation if it's correct and is usable by a user and provide them the features they
need and expect, that's what you should judge against." The main session decided each
choice by that criterion. Thomas did not rule on the choices one by one.

| Choice | Decided by the main session | Why, by the criterion |
|--------|-----------------------------|-----------------------|
| C-1 | (a): one day by default, `max-stale-time` changes it | A peer can be down for a night, and a mistake of the peer ends by itself |
| C-2 | (b): a setting per family, off by default | A route reflector that forwards no traffic is common. Its operator needs the peers to keep their routes over a restart, and FRR offers such a setting. Without the setting Ze claims only what it checked |
| C-3 | (a): 360 seconds from the return, `end-of-rib-wait` changes it | A slow neighbor keeps its routes without any configuration |
| C-4 | Yes: a command can declare that it runs after its queued events | A route received last is not lost at a restart, and no plugin changes for it |
| C-5 | Yes: the engine does not wait at an End-of-RIB | Old routes leave at once and not after 30 to 60 seconds |
| C-6 | Yes: for every Go plugin with a filter, without a setting | `bgp-gr` in its own process works as the internal one does, and nobody has to know a setting |

No RFC that Ze implements answers C-1 to C-3. No earlier decision was found for C-1 and
C-3. One bears on C-2: the record of the ruling of 2026-10-02 says "The F bit keeps its
existing rule (set only when the forwarding plane kept its routes)." Those are the record's
words, not Thomas's. C-2 departs from them ("Documents departed from"). What FRR and BIRD
do is in the Facts of `docs/architecture/testing/interop.md`. C-4, C-5 and C-6 are of
another kind: each is a public contract that the design changes.

**C-6: may a Go plugin in its own process be asked its filter question while it handles
an event (D26)?**
Decided: yes, for every plugin with a filter, without a setting. An internal plugin
is asked that way today. Example: `bgp-gr` runs in its own process, a peer configures
`long-lived`, and a neighbor is lost. `bgp-gr` sends the marked routes and can answer for
each one while it does. Today it cannot, the routes are refused after 5 seconds, and Ze
stops `bgp-gr`. The cost: a plugin of another party that never ran internal, and that
shares state between its filter and its events without a lock, now has a data race. The
other way is a setting that a plugin must ask for. It protects such a plugin, and every
plugin that does not know the setting keeps the fault.

**C-4: may a plugin declare that a command runs after its queued events (D25)?**
Decided: yes, as one optional field of a command's declaration that is off when it
is absent. Example: `bgp-rib` declares it for `retain-routes`, so a route received just
before the session was lost is retained. The cost: one more field to document and keep,
and a declared command can wait up to its time limit. The other way is that `bgp-gr`
asks for the wait in each call. That needs a public field too, and each caller can
forget it.

**C-5: may the engine stop waiting for each plugin at an End-of-RIB (D24)?**
Decided: yes. The plugins are handed the event in the same order as today. Example:
a plugin of another party that depends on `bgp-gr` is still handed the End-of-RIB before
it. A plugin that `bgp-gr` depends on can now see the event while `bgp-gr` still works on
it. The cost: such a plugin can no longer rely on finished work. No plugin of Ze does.
The other way is to keep the wait, with the 30 to 60 seconds of D24.

**C-1: a peer is gone and had asked Ze to keep its old routes for a very long
time. How long does Ze keep them when the operator set no limit (D17)?**

Example: `long-lived { family ipv4/unicast { stale-time 3600; } }`. The peer asks
for 194 days, the most the field can hold, and does not come back. The operator
can write `max-stale-time 604800` in that family entry to allow one week.

FRR has one number per router. It is the limit and also what FRR asks of others,
and its default is 0, so FRR keeps nothing long-lived. BIRD has a separate limit,
and by default none. RFC 9494 Section 3.1: "there is no suggested default value
for the LLST".

| Option | What happens in the example | Cost |
|--------|-----------------------------|------|
| (a) **One day, 86400 seconds** (decided) | The routes go after one day | A peer that asks for a week, for example for FlowSpec filters, gets one day until the operator raises the limit. Neither FRR nor BIRD has this number |
| (b) The family's own `stale-time` | The routes go after one hour | What Ze asks of others also limits what others get, which are two different needs |
| (c) No limit, as today and as BIRD | The routes stay for 194 days | One wrong number on the peer's side fills Ze with dead routes |

Decided: (a). It lets a peer be down for a night or a day, and a mistake
of the peer ends after a day.

**C-2: can an operator order Ze to claim that it kept its routes, for a family
where Ze did not check or knows that it did not (D16)?**

Example: a route reflector that forwards no traffic and has `fib { dummy { } }`.
After `request restart` Ze claims nothing, so its peers drop the old
routes when Ze is back and learn them again. The setting
`forwarding-state-always [ ipv4/unicast ];` in `graceful-restart` makes the peers keep them
until Ze has sent everything.

FRR has such a setting for the conventional capability, for all families
together, off by default. In the long-lived capability FRR always makes the
claim. BIRD makes the claim only while it recovers from a start with `-R`. D16
is close to BIRD, with a check that BIRD does not make, and differs from FRR in
the long-lived capability. RFC 4724 Section 4.1 and RFC 9494 Section 5 allow a
setting and do not ask for one.

| Option | What happens in the example | Cost |
|--------|-----------------------------|------|
| (a) No setting now (the drafting agent's recommendation) | The peers drop Ze's routes at the return and learn them again | A short gap for a route reflector, and for FlowSpec and EVPN routes |
| (b) **A setting per family, off by default** (decided) | The peers keep the routes | An operator who sets it on a router that forwards sends traffic into a hole after a kernel boot. One more leaf to explain and test |
| (c) Always claim it in the long-lived capability, as FRR | The same as (a) with FRR or BIRD as the peer: both judge by the conventional capability alone | Ze says something false, and gains nothing with those two |

Decided: (b), against the recommendation of the draft. The operator of a route reflector
needs it and FRR has it. The setting is `forwarding-state-always` in `graceful-restart`,
and "An operator can order the claim" in the Task has its design.

**C-3: a neighbor restarted and is back, but does not say that it has sent all
its routes. How long does Ze keep the old ones (D18)?**

Example: the neighbor is back after 20 seconds and then waits for its own peers
before it advertises. With `graceful-restart { end-of-rib-wait 600; }` on that
peer Ze waits 10 minutes from the return. Without the line the default applies.

FRR waits 360 seconds, counted from the loss of the session. In BIRD no limit was
found. RFC 8538 suggests 180 seconds and forbids "no limit" as a default, but Ze
does not implement RFC 8538. RFC 4724 leaves the timer open. Today Ze stops at
the Restart Time plus 5 seconds, counted from the loss.

| Option | What happens | Cost |
|--------|--------------|------|
| (a) **360 seconds from the return** (decided) | A restarted BIRD, which can wait 240 seconds by default, still has 2 minutes to send its routes | A neighbor that never says it is done keeps its withdrawn routes in Ze for 6 minutes |
| (b) 180 seconds from the return | The number RFC 8538 suggests | Shorter than BIRD's default wait: Ze would drop the routes of a BIRD that waits to the end |
| (c) 360 seconds from the loss, as FRR | The same number as FRR | A neighbor that needs 4 minutes to boot has 2 minutes left |
| (d) No limit (none was found in BIRD) | The routes stay until the neighbor says it is done | A neighbor that never does leaves dead routes in Ze for ever |

Decided: (a). It is longer than the longest default wait of Ze, FRR and
BIRD, and a slow boot does not use it up.

## Implementation Steps

Phases 1 to 5 and 5f are the LLGR egress child's. The other phases keep their
numbers. No phase here can be wired before the others: each one starts with the
wiring tests of its own rows in the Wiring Test table, red, before its feature code.

The order of the phases for D12 and D22 to D26: 5e and 5l first, in either order. Then
5h, 5k and 5i. 5j comes at any point after 5l.

5a. **Phase: D19 (purge by hand), independent of the child, before 5c** -- in `internal/component/bgp/plugins/rib/`, `purgeStaleCommand` deletes the cycle only when no source connection owns it, and the hidden `purge-retained` runs the same removal and deletes it, or with a family ends that family's deadline and deletes the cycle only when nothing else needs it; its name in `internal/core/bgp/ribevents/`, its hidden node and forwarding entry in `internal/component/bgp/plugins/cmd/rib/`; in `internal/component/bgp/reactor/`, `purgeStalePaths` sends it. Update the comment of `runRetainedPurge`. Test: `test/plugin/gr-manual-purge-before-end-of-rib.ci`, red first (AC-16), and the `gr-state` check in `test/plugin/gr-dynamic-member-as-change.ci`. Pages: `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/api/commands.md`, `docs/guide/graceful-restart.md`.
5b. **Phase: D11 and D16 (the rule for F, then the longer window), after the child spec lands** -- one phase, landed together. First the rule: the preserving plane declares its families; the reactor combines the grant, the record-valid fact, the missing prefixes, `registry.ForwardingStatePreserved` and the running deferral into one answer per network instance and family, applies it to code 64 and code 71 when the OPEN is built, and logs the condition that cleared F. "The writer that runs" is part of this step: the shared answer in `internal/component/config/` (which FIB writers will run for a configuration) is taken out of `kernelcap.kernelFIBLoads`, which then uses it. `registry.ForwardingStatePreserved`, and the child's `ForwardingStateHeld`, ask only those writers, and `fib-kernel` answers for its defaults without a section. Every caller changes in the same commit: `consumeGRMarker` or the child's start hook that replaces it, `applyStartupGRMarkers` for named network instances, and the child's stop, which decides whether the record is written and takes the writers from `registry.LoadedPlugins`. The log line is written only for a bit that is still 0 after the rule: it skips a bit that the configured value already sets, so phase 5m needs no change in the reactor. The configured code 71 value carries F clear; the comment of `SetFBit` that gives the false reason is corrected. Then the window: the grant and its storage count the Long-Lived Stale Time. Tests: `TestForwardingStateBitNeedsRecordOfThisBoot`, `TestForwardingStatePreservedAsksWritersThatRun`, `TestFIBWritersThatWillRunMatchBoot`, `TestFIBWritersThatWillRunAskBoot`, `TestStopRecordsWhatTheRunningWritersHold`, `TestForwardingStateBitPerFamily`, `TestForwardingStateBitOfLabeledUnicast`, `TestLostRouteCountsForEveryFamilyOfItsTable`, `TestFamilyEndCountsForTheOtherFamilyOfItsTable`, `TestKernelPlaneDeclaresOnlyFamiliesItKeeps`, `TestLLGRConfiguredValueCarriesFClear`, `TestRestartWindowCountsLongLivedStaleTime`, `test/plugin/gr-restart-forwarding-bit.ci`, `test/plugin/gr-restart-forwarding-bit-per-family.ci` (AC-11, AC-12). Pages: `docs/guide/graceful-restart.md`, `docs/architecture/storage-backends.md`, `docs/architecture/plugin/plugin-system.md`.
5m. **Phase: C-2 of D16 (`forwarding-state-always`), after 5b** -- it needs the clear F of code 71, the declared families and the shared answer (which FIB writers will run) of 5b. The leaf-list and its two refusals in `internal/component/bgp/plugins/gr/`, F set in both configured values, the question to the registry (does one of these writers declare the family), and the doctor check with its code and its three fixes. Tests: `TestForwardingStateAlwaysSetsBothCapabilities`, `TestForwardingStateAlwaysRefusesUnofferedFamily`, `TestDoctorForwardingStateAlwaysOnForwardingRouter`, `test/plugin/gr-forwarding-state-always.ci` and `-forked.ci`, `test/plugin/gr-forwarding-state-always-refused.ci`, `test/plugin/doctor-bgp-gr-forwarding-state-always.ci`, each red first (AC-33). The FRR and BIRD cases come with phase 6. Pages: `docs/guide/graceful-restart.md` (the setting, who may set it, the warning, the wait after a crash and what `max-delay 0` does to it, "The Two Bits Ze Sets at Connection Time"), `docs/guide/configuration.md` ("Dummy FIB Backend (`fib dummy`)"), `features/fib-dummy.md`, `docs/architecture/doctor-and-health-checks.md` (the new check in the tables of "BGP problems the supplied configuration alone shows") and the generated configuration reference.
5c. **Phase: D18 (stale routes after the return), independent of the child** -- the leaf and its default (C-3), the timer in `internal/component/bgp/plugins/gr/`, and the new deadline of the safety timer in `internal/component/bgp/plugins/rib/`. Tests: `TestEndOfRIBWaitEndsStaleRoutesAfterReturn`, `TestReturnMovesStaleDeadlineOfStaleRoutesOnly`, `test/plugin/gr-helper-keeps-stale-after-return.ci` and `-forked.ci` (AC-15). Pages: `docs/guide/graceful-restart.md`, `docs/guide/configuration.md`, `docs/architecture/plugin/rib-storage-design.md`.
5d. **Phase: D17 (limit on a received stale time), independent of the child** -- the leaf, its default (C-1), and the one place that lowers the received value. Tests: `TestRFC9494ReceivedStaleTimeIsLimited`, `test/plugin/llgr-received-stale-time-limit.ci` (AC-13). Pages: `docs/guide/graceful-restart.md`, with the setting's syntax and an example.
5e. **Phase: D12 (refresh before the End-of-RIB), independent of the child, before 5h** -- the named refusal in `pkg/plugin/rpc/` and the reactor, then the kept family in `internal/component/bgp/plugins/rib/` for every answer path (answered on the sent End-of-RIB event, with a BoRR request every 10 seconds without it) and in `internal/component/bgp/reactor/` for `rib from disable` (answered by the peer's worker, which the write of the End-of-RIB wakes), then the word "postponed" in `clear bgp rib out` and the peer-group soft reset. `clear bgp rib out-excluding-owner` keeps its failure. A refresh that comes before the peer-up event is kept until that event ("Before the peer-up event", added on 2026-12-30). Tests: `TestRefreshRefusalNameCrossesRPC`, `TestPeerGroupResetReportsPostponed`, `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`, `TestPostponedRefreshWithoutTheSentEvent`, `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`, `TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB`, `TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner`, `TestRefreshBeforePeerUpEndsWithItsSession`, `TestRefreshWithoutPeerStateKeepsOneSession`, `TestRefreshWaitsForSentConfiguredRoute`, `TestRefreshIsAnsweredWithoutSentEndOfRIB`, `TestRefreshAfterLateEndOfRIB`, `TestRefreshThatWaitsForNoSentEvent`, `test/plugin/refresh-before-end-of-rib.ci`, `test/plugin/gr-refresh-during-update-delay.ci` and `-forked.ci` (AC-14). Pages: `docs/architecture/update-building.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/api/commands.md` (the answer "postponed"), and the guide text on `clear bgp rib out`.
5g. **Phase: V2 (the two proofs of `RFC4724-4-2`), independent of both children** -- tag `TestCloseCauseReachesTheStateEvent`, write `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart`, and record the discrimination of both. The second test is shown red with `purgeAllPrevious` dropped from the NOTIFICATION branch of `onSessionDownPlan`. Then an independent audit judges the requirement again (AC-26). State on 2026-12-28: both tests are written and recorded, and the audit gave `enforced`. All of it landed in `d8c8a93e4c`.
5l. **Phase: D26 (a filter question during an event), independent of both children, before 5h, 5k, 5i and 5j** -- in `pkg/plugin/sdk/`, a plugin in its own process that registered a filter gets one filter worker, fed by the reader of the connection. It starts before the plugin reports ready and ends before `Run` returns. First check that every filter plugin and every fixture plugin guards the state its filter shares (A-24), and repair one that does not. The fixture plugins are in `internal/test/fixture/`, `internal/test/plugins/filterwirecases/`, `internal/test/plugins/fakefilter/` and `internal/le/interoplab/bgp/` (`helper.go`, `helper_atomic_policy.go`, `helper_srv6_identity.go`). Those outside `internal/test/fixture/` were read on 2026-12-28 and need no repair. Tests: the D26 rows of the Unit Tests table, `test/plugin/filter-question-during-event-forked.ci`, `test/plugin/llgr-start-at-loss-forked.ci` and `test/plugin/llgr-start-at-loss-forked-rib.ci`, each red first (AC-32, except (c), which 5k adds), and the existing forked filter tests under the race detector. Correct the comment on `atomicAggregatePolicyForwarder` in `internal/test/fixture/atomic_aggregate_policy.go`, which says that a filter cannot answer during an event handler. Pages: row 8 of the Documentation Update Checklist. The journal row `goroutine-waits-on-its-own-exit` (2026-12-28) about `eventLoop` is marked after this phase.
5h. **Phase: D22 (retained routes in an election), after the LLGR egress child lands, after 5e and 5l, and after its design is judged** -- in four steps, landed together, because the ranking without the token changes nothing a client sees. With step (2) comes one more change: an election takes a filter with `on-error reject` that gives no answer as a refusal ("After such a `bgp-gr` was stopped" in "D26: the design"). It is one branch of `forwardUpdateCore` in `internal/component/bgp/reactor/reactor_api_forward.go`, for a route that an election offers. `TestElectionPassesOverRouteItsFilterDidNotJudge` is red first. The allowance for filters that hang lands with it, never after it, because the reset it removes is what ends a hang today: a field of `recoveryAdmission` (`relay_recovery.go`), handed on by `forwardUpdateCore` through the export chain (`filter_ordered.go`) to `libraryCaller.CallFilter` (`filter_library.go`), all in `internal/component/bgp/reactor/`. `TestElectionStopsAskingFilterThatHangs` is red with the refusal alone (AC-27 (y)). The two last steps of `gr-election-gr-stopped-forked` prove that a refresh toward the source, and a reset of the client's session, each bring a refused prefix back once `bgp-gr` runs again (AC-27 (w), "The repair by hand"). When one of them is red for its command, stop and correct the design and the guide text before this phase lands. (1) Take the numbers of `TestElectionAmongLiveSourcesCostsNothingMore`. (2) The write token through the round, the forward worker and every way out, then the ranking in `bgp-rib`, then the notes on a source that an election left out, then the withdrawal of retained routes at the end of `bgp-rib`. The exclusion is written in `recoveryAdmission.settle`, under the client's table lock, so the test of the receipt and the note belong there. Only the process that answers elections triggers the withdrawal, never `bgp-rr` or `bgp-rs`, which hold leases on the same sessions. Its command is already unregistered when the cleanup runs, so that fact comes from what the process declared. The cleanup writes the withdrawal itself, because a prefix owed with no elector resets the client's session (`errRecoveryOwnerGone`). (3) The level check at the late projection, and the EoRR of a refresh that waits for the prefixes an election still owes. That uses the kept family entry of D12, so **5h also lands after 5e**. A kept answer whose family `clear bgp rib out-excluding-owner` bracketed meanwhile starts again as a whole after that command. `llgr-refresh-waits-for-election` proves this step, with the export filter that it adds to `internal/test/plugins/fakefilter/`. With it land the failure causes 4 and 5 and their reader in `bgp-rib` ("How `bgp-rib` knows that a route is not settled"; `TestRouteLeftAloneCrossesRPC`), and the rule for a filter that gives no answer in a refresh ("A refresh and a filter that gives no answer"): the failure cause with the filter's name, first out of the export chain and then in `pkg/plugin/rpc/`; its reader in `bgp-rib`, which sends the other routes and then fails the family with no EoRR; the two yes or no values that let a family wait once for a filter that hangs, with and without a replay transaction, with the check in `libraryCaller.CallFilter` that the election uses; and the error of `clear bgp rib out`. `TestRefreshWithoutFilterAnswerSendsNoEoRR`, `TestRefreshStopsAskingFilterThatHangs`, `TestUnansweredExportFilterCrossesRPC` and `refresh-filter-without-answer` are red first (AC-27 (aa)). No existing test was found that expects an EoRR after a route that failed; one that turns up goes to `ze-test-judge` before it changes. `clear bgp rib out-excluding-owner` still ends at the first failed route until 5i. (4) The PATHS-LIMIT rank and the reload rule, each after `ze-test-judge` judged the existing test it changes. Tests: every D22 row of the Unit Tests and Functional Tests tables but those that 5i lists, the `.ci` ones red first and promoted from `test/draft/plugin/` as `/ze-test` says (AC-27). `llgr-refresh-keeps-stale-route` and `-rr` are guards that are green before the change. Pages: rows 3, 6, 8 and 12 of the Documentation Update Checklist, the parts that name D22 and not phase 5i. Row 12 includes `docs/architecture/bgp/replay-cursor.md` and the paragraph on the legacy ROUTE-REFRESH in `docs/architecture/plugin/rib-storage-design.md`.
   **What 5h leaves to 5i.** The election at the start of the long-lived period, the outcome *left to an election* and the value that permits it land with `readvertise`. Until then `bgp-gr` sends `clear bgp rib out-excluding-owner` at that moment. It has markers, so its routes are announced or withdrawn between them as today, and no election starts there. A prefix that an election already owes fails that family at once, as today, and `bgp-gr` reports it. The 30 seconds for such a prefix come with 5i, when `bgp-gr` no longer sends this command from its handler. The cases of AC-27 that need that election or that retry hold after 5i: (z) for this command, (h), (t), (u), (j) as (h), (v) as (t), and the runs of (w) that start from (t) or from the end of the Restart Time. The rule for a refused `retain-routes` (an empty verdict, `TestRefusedRetainPublishesEmptyVerdict`) needs nothing else of 5h and neither child, and it can land first, on its own.
5k. **Phase: D25 (a command keeps its place), after 5l, with or after the rule for a refused `retain-routes`, before 5i, independent of both children** -- the optional field in `CommandDecl` and its copy in the registered command; the wait in `routeToProcessWithEvents`, which goes on after an event that failed earlier; and the declarations in `sourceCommandDecls`. Tests: the four written reactor tests, red on 2026-12-28, the new D25 rows of the Unit Tests table (AC-31), case (c) of AC-32, and `test/plugin/gr-queued-update-retained.ci` and `-forked.ci`, both required and red first. The four get the RFC tags that row 9 of the Documentation Update Checklist names for D25. Pages: rows 3, 5 and 8 of the Documentation Update Checklist. The journal row `false-synchronization-claim` (2026-12-28) is marked after this phase.
5i. **Phase: D23 (each route once), after 5l, 5h and 5k** -- the source command `readvertise` in `bgp-rib` with its declaration, its hidden node and its failure rule; `readvertiseLLGR` sends it for each marked connection; the operator's command goes on past a failed route, and retries a prefix that an election owes for at most 30 seconds (`TestExcludingOwnerResendRetriesOwedPrefix`, red first). With it land three parts of D22: the named value in the offers of `readvertise`, the outcome *left to an election* with its reader, and the election at the start of the long-lived period, also in place of the withdrawal that the export chain makes. Without the outcome the first route left to an election would stop the resend of the others. Their tests: `TestLongLivedResendIsLeftToElection`, `TestResendGoesOnAfterRouteLeftToElection`, `TestReplayLeftToElectionCrossesRPC`, `gr-election-moves-off-long-lived` and `gr-election-held-route`, red first, and the cases of AC-27 that 5h names. The run of AC-27 (w) where the long-lived period starts from its timer is the subtest "a delivery of the end failed, and the period starts later" of `TestLongLivedResendIsLeftToElection`. `docs/architecture/update-building.md` gains the sentence on `readvertise` (row 12). Tests of D23: `test/plugin/llgr-start-sends-each-route-once.ci` and its two other forms, red first, and the D23 rows of the Unit Tests table (AC-28). `option=repeats` goes from the tests that name D23 as its reason. The existing tests that expect the old command change after `ze-test-judge` judged them. Pages: rows 3, 5 and 8. The journal row `unchanged-route-advertised-again` (2026-12-28) is marked after this phase.
5j. **Phase: D24 (End-of-RIB during an election), at any point after 5l, independent of the other phases and of both children** -- `onEORReceived` queues the event to each plugin in the same order and does not wait. A failed delivery is reported by a callback with a fixed cause, and a daemon stop or a removed plugin reports nothing. Correct the comment on `onEORReceived`. Tests: the three D24 rows of the Unit Tests table, `test/plugin/gr-eor-during-departure.ci` and `-forked.ci`, red first (AC-30). Pages: rows 5 and 8. The journal row `goroutine-waits-on-its-own-exit` (2026-12-28) about `onEORReceived` is marked after this phase.
6. **Phase: Interop (I1's NOTIFICATION phase, and D12, D16, D17, D18 and D22), after 5b, 5c, 5d, 5h and 5m** -- extend `test/interop/scenarios/bgp-graceful-restart-frr/` with the NOTIFICATION teardown phase, add the four `bgp-gr-restart-bits` and `bgp-gr-helper-timers` scenarios, each with its checker in `internal/le/interoplab/bgp/`, confirm red with each fix reverted and green with it in place, and update `docs/architecture/testing/interop.md`.
7. **Phase: Records & Journal Closure** -- record the discrimination records of the requirements in row 9 of the Documentation Update Checklist, verify `./le rfc check` clean, and mark every owned journal row `fixed:` in Commit A. On 2026-12-28 the RFC evidence check reported nine verdicts as out of date. An independent audit judges six again: `RFC4724-3-2`, `RFC4724-3-3`, `RFC4724-4.1-1`, `RFC4724-4.1-2`, `RFC4724-4.1-3` and `RFC4724-4.1-6`. Three need a new stamp only: `RFC4724-3-4`, `RFC4724-4-1` and `RFC4724-4.2-9`. Run the check again first, because the phases before this one can add more. The rows of `announced-state-never-replayed` have no phase here: another spec owns them ("Work Not Done"). The row `guard-added-to-one-half-of-a-pair` (2026-12-28) is marked after phase 5h.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-8 (a), every AC-11..AC-16 and every AC-26..AC-28 and AC-30..AC-33 have an implementation and a passing test (AC-26 adds proofs only) |
| Feature completeness | Both internal and forked `bgp-gr` pass `gr-helper-keeps-stale-after-return` |
| Correctness | F is equal in code 64 and code 71 for every family listed in both (AC-12); a kept refresh is answered once and dies with its session (AC-14); a route the peer sent again is never removed by the timer of the return (AC-15) |
| Data flow | The reactor reads the child's evidence and asks the kernel nothing itself; the engine ends a retention only with `purge-retained` |
| Rule: rfc-compliance | Every new enforcing function quotes its RFC 4724, RFC 7313 or RFC 9494 sentence; `./le rfc check` passes with zero violations |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Functional `.ci` proofs pass | `./le test plugin` on every test of the Functional Tests table, `gr-helper-keeps-stale-after-return` also in its `-forked` form |
| Interop scenarios pass (after red confirmation) | `./le test integration interop` for `bgp-graceful-restart-frr`, `bgp-gr-restart-bits-frr`, `bgp-gr-restart-bits-bird`, `bgp-gr-helper-timers-frr` and `bgp-gr-helper-timers-bird` |
| Discrimination records clean | `./le rfc check` exits 0 |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| False protocol claim | The Forwarding State bit is set for a family only under the five conditions of "The rule for F" (AC-11, AC-12), or when the operator named the family in `forwarding-state-always` (AC-33); every other unproven case, a failed listing included, clears it |
| A peer that holds Ze's memory | `max-stale-time` bounds a peer that is gone (D17), and `end-of-rib-wait` a peer that is back and never says it is done (D18) |
| A route sent without a right to it | An election sends a route of an ended session only under a valid token (D22). A removed peer, a replaced import policy or a purge refuses it (AC-27 (l), (p) and (q)) |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior; if misunderstood → RESEARCH |
| Functional or interop test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `negotiated-family-lost-at-retention-boundary` | 2026-10-04 | `onSessionDownDeferred` (`gr/gr_state.go`) -- fixed in HEAD (`onSessionDownPlan`), close row in Commit A |
| `declared-format-contradicts-payload` | 2026-10-02 | `formatCapability` (`format/decode.go`) -- fixed in HEAD (`buf[2:]`), close row in Commit A |
| `unwired-feature` | 2026-09-08 | `parseGRCapValue` (`gr/gr_capability.go`) -- fixed in HEAD (GR family tuples), close row in Commit A |
| `test-against-broken-path` | 2026-10-23 | `TestLateReflectorClaimsExistingReplayOwner` (`adj_rib_in/rib_validation_config_test.go`) -- fixed in HEAD (`NewBridgedConn`), close row in Commit A |
| `false-synchronization-claim` | 2026-10-31 | `retainRoutes` (`rib/rib_commands.go`) -- `gr.go` now uses `source retain-routes` (`peerMeta` + `dispatchSourceAnswer`); marked fixed on 2026-12-30 with D25 (phase 5k) |
| `normal-state-logged-at-error.md` | 2026-12-19 | A manual `request bgp rib purge-stale` can leave `bgp-gr` reporting `doctor-bgp-gr-rib-command-failed` when it later releases the same connection -- open, fixed by D19 / AC-16 |
| `silent-fall-through.md` | 2026-12-22 | a refresh before Ze's own End-of-RIB gets an EoRR with no BoRR, or no answer (RFC 7313 Section 4) -- open, D12, AC-14 |
| `constant-reported-as-measured-state.md` | 2026-12-22 | F bit: one answer for every family in code 64 (`SetFBit`), a constant in code 71 (`parseLLGRCapValueWithOmissions`) -- open, D16 / AC-12 |
| `mandatory-algorithm-absent.md` | 2026-12-22 | no local limit on a received Long-Lived Stale Time (`enterLLGRLocked`, RFC9494-4.2-11) -- open, D17 / AC-13 |
| `requirement-applied-outside-the-case-it-names.md` | 2026-12-22 | the Restart Time plus 5 seconds, counted from the loss, ends the stale routes of a neighbor that is back (`autoExpireStale`, `grTimerMargin`) -- open, D18 / AC-15 |
| `unchanged-route-advertised-again.md` | 2026-12-28 | start of the long-lived period (`readvertiseLLGR`, `gr/gr_consecutive.go`) -- open, found by the second child; D23 / AC-28, after that child lands |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-28 | replacement election for a `bgp-rr` or `bgp-rs` client (`recoveryEligibleLocked`, `queueRecovery`) -- open, found by the second child; D22 / AC-27, designed in "D22: the design", after that child lands |
| `goroutine-waits-on-its-own-exit.md` | 2026-12-28 | the cleanup after an End-of-RIB and an election wait for each other (`onEORReceived`, `handleEOREvent`) -- found by reading while D22 was designed; D24 / AC-30, marked fixed on 2026-12-30 (phase 5j) |
| `goroutine-waits-on-its-own-exit.md` | 2026-12-28 | a forked `bgp-gr` answers filter questions on the loop that runs its event handlers (`eventLoop`, `pkg/plugin/sdk/sdk_dispatch.go`) -- open, reproduced on 2026-12-29 by the draft `gr-election-during-cleanup-forked`; D26 / AC-32, designed in "D26: the design", marked fixed (phase 5l) |
| `definite-refusal-retried-as-transient.md` | 2026-12-29 | `clear bgp rib out-excluding-owner` and `clear bgp rib out` tried the refresh of a family the neighbor had not negotiated for ever (refresh worker of `bgp-rib`) -- repaired outside the phases of this spec, not committed yet; its three tests stand in the row |
| `definite-refusal-retried-as-transient.md` | 2026-12-29 | `SelectRefresh` (`internal/component/bgp/reactor/selected_refresh.go`), a neighbor in a network instance: the receipt did not name the instance, so `bgp-rib` refused each receipt and tried every refresh there again for ever -- found by reading, not run; repaired outside the phases of this spec, not committed yet; `TestSelectedRefreshReceiptNamesNetworkInstance` |
| `false-synchronization-claim.md` | 2026-12-28 | a command of `bgp-gr` runs in `bgp-rib` before the UPDATEs queued there (`routeToProcessWithEvents`, `internal/component/plugin/dispatch`) -- open, reproduced by four reactor tests; D25 / AC-31. It also answers the open question of the row of 2026-10-31: the retention can overtake the UPDATEs. Both rows were marked fixed on 2026-12-30 (phase 5k) |
| `policy-change-never-re-evaluates-what-it-admitted.md` | 2026-12-30 | an import policy reload leaves an older copy of a rejected route at a client (`pinDeniedSentLocked`, `rib/source_policy.go`) -- repaired in `bd2ee6c66c` (`removedReceivedPaths.ended`; `TestSourcePolicyRIBApplyWithdrawsOlderCopy`), close row in Commit A |

State at the closure: each of these rows says `fixed:` in `plan/journal/`. The words "open" and
"not committed yet" above are from before that.

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| D7, what is left of it: a BGP route in VPP is not kept against an IGP route after a planned restart (`RFC4724-4.1-1`, journal row `reconciler-claims-state-another-owner-installed` 2026-11-24) | The kernel half is done in `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding`, closed. VPP needs a design of its own | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` |
| The check of the routes that VPP still holds after a restart of Ze, which would let Ze set F on a router with VPP (D16) | The same | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` |
| When an interface goes away after a planned restart and before BGP has chosen, the kernel drops the kept routes that need it. Nothing replaces them for up to 120 seconds by default, and the F bit can stay at 1 (finding p1-2; read, not run) | One repair answers this and the next row, asking the planes again while BGP waits, and it needs a design | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` |
| With the kernel FIB and the VPP FIB together, and a VPP that stops with Ze, a prefix can have no route in VPP for up to 120 seconds (finding d1-8 of child 1; read, not run) | Whether a route that one plane lost counts as held needs a design | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` |
| Seven defects that no phase covers: the six rows of `announced-state-never-replayed` (2026-12-27, 2026-12-28 and four of 2026-12-30) and the row of `bound-too-small-for-its-own-burst` (2026-12-30). The last of the four is G-7 there: after a restart of `bgp-rib`, a refresh makes a neighbor remove the configured and direct routes, which keeps `RFC7313-4-2` and `RFC2918-4-3` partial | Each needs a design of its own | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md` |

The advertisement of long-lived stale routes (D5a, D5b, D8, D9, D10, D20, D21 and V1, with
AC-1 to AC-7, AC-8 (b), AC-9, AC-10, AC-17 to AC-25 and AC-29) is done, in
`spec-bgp-graceful-restart-rfc-defects-2-llgr-egress`, closed.

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| D12: an answer refused because Ze's End-of-RIB is not sent yet is kept per family and sent whole after it | Send the BoRR early; send the routes with no markers; hold the refresh event back from every plugin | The ordinary refresh already keeps a refused refresh. The first two break RFC 7313 Section 4, and the third can block a script that requests the End-of-RIB |
| D16: each forwarding plane registers the families it keeps, and code 64 and code 71 share one answer per family | A family list inside BGP; keep one answer for all families | A plane knows its own facts, and BGP names no plane |
| D17: a local limit, `max-stale-time`, applied when the long-lived timer starts | Refuse the peer's OPEN; no limit | RFC 9494 Section 4.2 asks for a local limit. Its default is one day (C-1) |
| D16: `forwarding-state-always` lets an operator order F for a family, in both capabilities, off by default (C-2) | No setting; an entry in each family list; the claim in code 71 alone | RFC 4724 Section 4.1 allows it by configuration, and RFC 9494 Section 5 names the dedicated route reflector |
| D11 and D16: Ze sets F for a family only when the five conditions of "The rule for F" hold in the network instance of the session. The child gathers the evidence, and this spec turns it into bits. R is the child's (D14, D15) | Keep F from this start's configuration alone; set F from the record alone; clear F for every family, or in every network instance, when one prefix is missing; keep F for as long as the grant lasts | RFC 4724 Section 4.1 allows F for a family only "if the forwarding state has indeed been preserved for that address family during the restart": a fact about the plane, not about the configuration. Ze can know each condition at the moment it builds the OPEN |
| D16: the FIB writer that runs decides about F, also one that Ze loaded itself. At the start the answer comes from the judgement that boot and C-2's check use. The stop asks which plugins run | Ask for a written `fib { kernel { } }` block, as today, and say so in the guide; at the start, ask which plugins are running; at the stop, judge the configuration | A router with static routes, OSPF or IS-IS forwards without that block, so its operator expects the bit. At the start the answer is needed before any plugin runs, so only the configuration can give it. At the stop the configuration can name another writer than the one that runs, because a reload keeps a writer that Ze loaded |
| D16: the grant lasts for the longest sum of the Restart Time and the Long-Lived Stale Time, and lands with the rule for F | Keep the Restart Time alone; list long-lived families in code 64 | A helper keeps Ze's routes for that sum (RFC 9494 Section 4.2). The decision of 2026-11-22 keeps code 64 at `0000` for a peer with `long-lived` alone |
| D18: a returned peer's stale routes stay until its End-of-RIB or until `end-of-rib-wait` ends, counted from the return | Keep the Restart Time plus 5 seconds from the loss; no limit; a timer in `bgp-rib` alone | RFC 4724 Section 4.2 limits the time before the return and leaves the time after it to an optional, configurable timer. The default is 360 seconds from the return (C-3) |
| D19: an operator's purge keeps the cycle that `bgp-gr` opened, and the engine ends a retention with its own hidden command | Ignore the refusal in `bgp-gr`; answer zero for an unknown connection, or remember finished ones, in `bgp-rib`; one command for both callers | The owner of a cycle ends it, as the source `purge-stale` already leaves it to `bgp-gr`. Real refusals stay reported |
| D22: one election ranks every route Ze holds, retained ones included, and sends a retained winner under the lease `bgp-rib` already holds. The start of the long-lived period starts an election for every client that holds the route. An election never waits for the decision to retain. A prefix whose election left that source out is elected again | Rank retained routes last; withdraw and then replay; a second election in the reactor; send without a token; wait for the decision | RFC 4724 Section 4.2 and RFC 9494 Section 4.4 give the order, and FRR and BIRD do the same but for FRR's last tie-break. The lease already joins a write with a purge. An election that waited could hold up the cleanup of `bgp-gr` that it waits for |
| D22: the withdrawal of a long-lived stale route at a client without LLGR is left to the election at the start of the long-lived period. Only the resend `readvertise` is answered *left to an election*. A refresh announces or withdraws each route, and its EoRR waits for an election that still owes a prefix. `clear bgp rib out-excluding-owner` waits for that at most 30 seconds and then fails, as its pages say. The main session decided that limit on 2026-12-29 | Write it at once, as today; write it at once and also owe the prefix | It keeps both halves of the invariant with one UPDATE and no gap. The cost is a delay that no single limit bounds (R-46), and a session reset after an earlier failed event of `bgp-rib` (R-48) |
| D22: an election takes a filter that gives no answer as the refusal of that route, as the filter's `on-error reject` says. It goes to the next route, and then to the withdrawal. One round has one allowance of 5 seconds for filters that do not answer. Once it is spent, each question to a plugin fails at once, and `on-error` applies. The main session decided this on 2026-12-29 | Keep the reset of the session; keep the prefix owed and decide it again | The withdrawal already takes away the route that is gone. The reset also takes every other route of the session, and while the plugin is stopped none comes back. An owed prefix would hold up `request quiesce`, no resend could repair it, and the retry ends in the reset. The cost is a prefix that stays missing until it next changes or an operator repairs it (R-50) |
| D22: in a refresh, a filter with `on-error reject` that gives no answer fails that family. Ze sends the other routes and no EoRR, names the filter, and does not offer the route again by itself. The main session decided this on 2026-12-29. In the refresh of one family Ze waits once, 5 seconds, for a filter that does not answer. After that each question to a plugin fails at once, `on-error` applies, and the other routes are still sent | Send the EoRR, as `clear bgp rib out` does today; stop at the first such route, as a ROUTE-REFRESH does today; keep the route and offer it each second; withdraw the route | An EoRR would make the neighbor drop a route that nothing denied. A repeat each second would hold the reactor-wide lock again and again. The cost is a refresh that stays open until the filter is repaired and the operator, or the neighbor, asks again |
| D23: a source command resends the routes of one connection to the neighbors that the mark does not reach, and goes on past a failed route | The seven under "D23: the design" | No other route needs to be sent, and those neighbors get the mark in no other way |
| D24: the End-of-RIB is queued to each plugin in the same order, without a wait | A queue per session; an election that ignores the wait; a `bgp-gr` that does not wait | It ends the circle with no new queue, goroutine or state. It is a public contract, C-5 |
| D25: the owner of a command declares that it runs after the queued events | The six under "D25: the design" | The owner of the queue knows which commands depend on it, and the engine names no plugin. It is a public contract, C-4 |
| D26: the Go SDK answers filter questions of a plugin in its own process on one worker, fed by the reader of the connection | The six under "D26: the design" | It ends all four waits at one place, with a mechanism the SDK has, and gives both placements the same behavior. It is a public contract, C-6 |
| Split D7 into child spec `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding` (closed) | Keep D7 inside this control-plane spec | D7 spans `locrib`, `sysrib`, `zefs`, and Linux/QEMU kernel forwarding verification, completely independent of BGP filter/community/interop phases |
| Split the advertisement of long-lived stale routes into `spec-bgp-graceful-restart-rfc-defects-2-llgr-egress` (2026-12-27) | Keep it here | This spec had grown too large for one package, and neither half needed the other. Since 2026-12-28 D22 and D23, which that child found, land here after it |

## Known Limitations

- RFC 8538 N-bit retention stays in `plan/post-release/features/spec-gr-advanced.md`.
- RFC9494-4.2-7, 4.2-9, 4.2-10, and 5-2 are already implemented in HEAD (`18b491ae23`, `26d70dfa0d`, `21587224da`, `3c2a055fd9`).
- D11 fails closed (R-8): when the child's retained-routes record failed to write at the stop, or comes back damaged, Ze advertises R with F clear even if the kernel did keep its routes, so the helpers flush them at reconnect (RFC 4724 Section 4.2). RFC 4724 Section 4.1 allows F only where preservation is known, and the record is the only evidence; the write or decode failure is reported by the child under `doctor-bgp-gr-marker`.
- One missing prefix clears F for its whole family, and for the other family that uses the same forwarding table, in its network instance (D11), because the bit has no finer unit in the OPEN of a session. A removal that happens after the start hook ran is a change to forwarding after the restart and is not reported by the bit.
- A neighbor that is away across two planned restarts, the second one after the route selection of the first ended, can be told F for routes that the run in the middle dropped (D11). RFC 4724 Section 3 defines the bit by "the previous BGP restart", and that restart did preserve the routes. The neighbor holds such a route until Ze's End-of-RIB.
- The stop writes a record when one writer that runs keeps its routes, not only when each one does. Whether every writer of a family keeps it is judged on the writers of the start alone (D11, D16). So an edit between stop and start from `fib { kernel { } vpp { } }` to `fib { kernel { } }` gives F=1 for the kernel routes, although the traffic of the peers went through VPP and Ze did not check the routes there. The edit must also change `interface { backend }` from `vpp` to `kernel`, because the start otherwise leaves `fib-kernel` off. A full restore of an older backup with that configuration does the same.
- The peers of a router with VPP drop its routes when the session is back after a planned restart, also the ones that VPP may still forward (D16). A VPP in its systemd unit keeps its table while Ze restarts, and Ze does not check it, so F stays clear. RFC 4724 Section 4.1 allows that. `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` owns the check.
- A FIB plugin that is given both in a `fib` block and with `--plugin`, and that the start left off because it does not fit `interface { backend }`, still counts as a writer that this start loads (`FIBWritersThatWillRun`). After an edit of the backend between stop and start, F can then be 1 for the kernel routes of the last run (D16). `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-vpp-forwarding-state.md` owns it: the case needs a router whose backend was VPP or becomes VPP, and that spec decides there which FIB writers' claims count.
- With `long-lived` alone, whatever F says in code 71, FRR keeps none of Ze's routes from the loss of the session on, and BIRD and Ze as the helper keep them only until Ze is back (D16). The guide gives the form that keeps them longer. FRR also needs its own `bgp long-lived-graceful-restart stale-time` for that form.
- `plan/post-release/features/spec-gr-advanced.md` (its AC-7 and Q-1) keeps the one wait for End-of-RIB that D18 does not end: a family whose long-lived timer ran out after the return. Ze has removed its routes by then and keeps only its state.
- The end of `bgp-rib` withdraws every retained route from the clients, also where a live source offers the prefix, until that source's route arrives again (D22, R-37). A client whose writer needs more than 35 seconds for that loses its session.
- When the removal of the routes with NO_LLGR fails, such a route stays retained and is marked, so an election can choose it (D22). `bgp-gr` asks for the removal again, after 1 second and then with a pause that doubles up to 30 seconds, and the limit ends when `bgp-rib` did it.
- When a process refuses, fails or times out on the end of a session, an election no longer uses the routes Ze retains from that session. A client can then lose such a route although `bgp-rib` still retains it (D22, R-38).
- When a session of a neighbor with graceful restart ends and no `bgp-rib` answers, Ze resets the session of every Established client that has the family, also one that holds no route of that neighbor (D22). Today this happens for a neighbor without graceful restart.
- A client with a PATHS-LIMIT can hold fewer paths than its limit allows until the prefix next changes, when three things meet: a delivery of the end of a neighbor's session failed, that neighbor sends several paths for the prefix, and it is back (D22).
- A client without LLGR keeps a long-lived stale route, unmarked, until its election has run. No single limit bounds that time (D22, R-46).
- After one failed event of `bgp-rib`, the start of a long-lived period resets the session of each client whose resend is left to an election (D22, R-48).
- A client that connects while the long-lived period starts can get a stale route twice (D23, R-44). An election round that was judged before that period settles nothing once the resend owes the prefix, and the next round decides. A route that another path judged just before the period was recorded can stay unmarked until the next refresh or reload.
- The timers of `bgp-rib`, the engine's own purge and the commands an operator types can still overtake a queued UPDATE (D25).
- A wait for the queue of `bgp-rib` that reaches 30 seconds, or 5 seconds in a forked `bgp-gr`, ends the retention of a lost neighbor (D25, R-42, R-43).
- A forked `bgp-rib` takes no event while it runs a command. When the command needs more than 5 seconds and a session starts or ends meanwhile, Ze stops `bgp-rib` (D23, R-43). This is so today for every long command. The operator can raise `ze.plugin.delivery.timeout` or run `bgp-rib` in the daemon, which is the default.
- Until D23 lands, `clear bgp rib out-excluding-owner` still ends at the first route that failed, a prefix that an election owes included. From phase 5i it retries such a prefix for at most 30 seconds and then fails. With a forked `bgp-rib` an election that still waits for an event cannot decide during that time, so the command fails and the election decides after it. A family that a neighbor did not negotiate no longer stops it or that neighbor (repaired on 2026-12-29).
- The election and `bgp-gr`'s cleanup can meet again when the queue of one plugin is full: 65,536 events by default, and 256 for `bgp-rs` and `bgp-rr` (D24).
- A cleanup of `bgp-gr` still waits for the departures of other sources, for 30 seconds at most. A client that reads slowly holds one back for 5 seconds at most, and several such clients add up. A write that blocks in a client's socket can hold it until the write deadline of that session, 30 seconds by default (D24, R-41).
- When a forked `bgp-gr` was stopped and a peer configures `long-lived`, Ze refuses every route to every neighbor until an operator starts `bgp-gr` again (R-50). This is so today, and the run of 2026-12-29 showed it. A client that needs an election gets the withdrawal and keeps its session, where Ze resets it today.
- When an export filter with `on-error reject` gives no answer at an election, the prefix stays missing at that client until it next changes, also when the filter answers again a moment later (D22, R-50). An operator brings it back once the filter answers: `request peer <source> refresh <family>` for a client of `bgp-rr` or `bgp-rs`, when the source is up and sent the Route Refresh capability. When it is not, `request peer <client> teardown 4` for a client of `bgp-rr`, or of `bgp-rs` with `bgp-adj-rib-in`; a client of `bgp-rs` without it waits for the source. `clear bgp rib out` for a client that `bgp-rib` itself feeds. This was read and not run. Today the reset of the session brings it back. The spec `spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step` (G-2) owns the repair. An election can also take away a route that is still offered, when such a filter gives no answer for it.
- An export filter that hangs holds up an election round of up to 500 prefixes for one allowance of 5 seconds, and at most one more question. Each further round pays it again. Once the allowance is spent, each further question of the round to a plugin fails at once, also one to a filter that would answer. With `on-error reject` the prefix gets the withdrawal and stays missing until its next change or the repair of the limit above. With `on-error accept` the route is sent without that filter's changes (D22, R-50). Today, with `on-error reject`, the reset ends it at the first question.
- A plugin in another language that waits for Ze inside a handler, without reading its connection, still cannot answer a filter question (D26).
- An export filter with `on-error reject` that never answers for a route the neighbor holds keeps the EoRR back at each refresh (D22, R-53). The routes that were not sent again stay marked stale at the neighbor. One with a limit of its own removes them at that limit. If the `bgp-rib` process ends while the EoRR is still missing, the engine closes the session of that neighbor.
- An export filter that hangs costs the refresh of a family one wait of 5 seconds. After that every question to a filter plugin fails at once for that family, also one to a filter that would answer (D22). With `on-error reject` its routes are not sent and the family fails. With `accept` they leave without its changes.
- The refresh of an ordinary neighbor, which `selectedDispatch` answers, still offers a route again each second when its filter gives no answer (D22). It sends no EoRR before that. Each offer asks the filter under the reactor-wide lock, with no such limit. This is so today, and was read and not run. This spec does not change that path and does not make it worse.
- When an election never answers, a refresh of that family stays without its EoRR until the session ends (D22, R-52). At its own limit for stale routes the neighbor can remove the owed prefix, and only that one.
- When a bus filter keeps `bgp:negotiated` from `bgp-rib` and `bgp-rib` is not the selecting owner, it takes the neighbor for one without enhanced route refresh and does not wait for the sent event. A refresh at the start of a session can then leave out a configured route, which the neighbor removes at the EoRR (D12).
- Not checked: a client under `rib from disable`, and the time that `readvertise` needs for a large table (D23).

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code:
RFC 4724 Section 4.1 ("can be set only if the
forwarding state has indeed been preserved for that address family during
the restart") where the reactor decides F per family (D11, D16); RFC 9494
Section 4.2 (the sum of both times) at the retention window (D16) and
(`RFC9494-4.2-11`) at the limit on the received time (D17); RFC 4724 Section 4.2
(the optional timer on stale routes) at the timer of D18; RFC 7313 Section 4
(`RFC7313-4-6`) where an answer is kept until the End-of-RIB (D12); and, for D22,
RFC 4724 Section 4.2 (`RFC4724-4.2-5`) where a retained route becomes eligible and
RFC 9494 Section 4.4 (`RFC9494-4.4-1`) where `readvertise` leaves a long-lived stale
route to an election, and RFC 7313 Section 4 (`RFC7313-4-2`) where the EoRR of a refresh
waits for a prefix that an election owes. For D23, RFC 9494 Section 4.3 (`RFC9494-4.3-1`) stands where
`readvertise` states the stale level, and RFC 7313 Section 4 (`RFC7313-4-2`) where the
operator's command withholds the EoRR of a family with a failed route. For D25, RFC
4724 Section 4.2 (`RFC4724-4.2-3`, the routes of a lost session are retained) stands
where `bgp-rib` declares that `retain-routes` runs after its queued events. D24
enforces no RFC sentence of its own.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 4.2 (`RFC4724-4.2-13`, `RFC4724-4.2-7`, D18) | The stale routes of a returned peer stay until its End-of-RIB, or until the default of `end-of-rib-wait` (C-3) ends. A peer that does not return in its Restart Time loses them then | `end-of-rib-wait` set by the operator; a family in its long-lived period keeps its own deadline | `TestEndOfRIBWaitEndsStaleRoutesAfterReturn` cases (a), (b), (c) and (e) | the same test, case (f) and the reload case, and `test/plugin/gr-helper-keeps-stale-after-return.ci` |
| RFC 4724 Section 4 (`RFC4724-4-2`, V2) | A session that ends with a NOTIFICATION, sent or received, retains no route, the routes of an earlier restart included | None: Ze does not implement the N bit of RFC 8538 | `TestCloseCauseReachesTheStateEvent` (the reason in the `down` event, sent and received), `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart` (what `bgp-gr` does with that reason, the routes of an earlier restart included) | - |
| RFC 4724 Section 4.2 (`RFC4724-4.2-5`) and RFC 9494 Sections 4.3 and 4.4 (`RFC9494-4.4-1`), D22 | A client is sent the best route Ze holds. A retained route is equal to a fresh one in the Restart Time and loses to every fresh one in the long-lived period. A client without LLGR loses a long-lived stale route when its election has run, not at once (`RFC9494-4.3-3`, a SHOULD NOT; R-46) | `advertise-llgr-stale` and the export policy of the client decide whether it may have the winner; a PATHS-LIMIT bounds how many it gets | `TestRFC4724ElectionRanksRetainedRoute`, `test/plugin/gr-election-keeps-retained-route.ci`, `test/plugin/gr-election-moves-off-long-lived.ci` | `test/plugin/gr-election-long-lived.ci`, `TestPathsLimitElectionRanksRetainedPath` |
| RFC 9494 Section 4.3 (`RFC9494-4.3-1`, `RFC9494-4.3-3`) and RFC 7313 Section 4 (`RFC7313-4-2`), D23 | At the start of the long-lived period each neighbor that may hold a stale route receives it once with LLGR_STALE, and no unchanged route. A neighbor without LLGR receives the withdrawal or the replacing route | `advertise-llgr-stale enable` on an internal neighbor. `clear bgp rib out-excluding-owner` still sends the whole family, and sends an EoRR only for a family with no failed route | `test/plugin/llgr-start-sends-each-route-once.ci`, `TestSourceReadvertiseStatesHighestLevel` | `test/plugin/llgr-stale-withheld-from-internal-peer.ci`, `TestExcludingOwnerResendGoesOnAfterFailure` |
| RFC 4724 Section 4.2 (`RFC4724-4.2-3`, `RFC4724-4.2-10`, `RFC4724-4.2-11`), D25 | A route received just before the session is lost is retained. A route sent again before the End-of-RIB replaces the stale one and stays, and the End-of-RIB removes the rest | None: there is no setting. A command that does not declare the wait runs at once | `TestDownRetainsAQueuedRouteForAnOrdinaryClient`, `TestEndOfRIBPurgeKeepsAQueuedResentRoute` | `TestDeclaredCommandWaitsForQueuedEvents` |
| RFC 4724 Section 4.1 (Forwarding State bit, D11, D16) | Default `fib { kernel { } }` with `flush-on-stop` absent (false), or no `fib` block where Ze loads `fib-kernel` itself (AC-11 (l) and (m)): a `request restart` on the same kernel boot, with the child's retained-routes record handed back valid, advertises R, and F for each family the kernel plane keeps and of whose forwarding table the kernel still holds every recorded prefix in the network instance of the session, until the route selection of the family ends, or that of the other family of the same table ends and removes a route of the last run; with `max-delay 0` in that instance, R with F clear; every case without a valid record of this kernel boot (a `request reboot`, a stop whose running configuration flushed the kernel, a failed write, a damaged or foreign record), and a kernel that cannot be listed, advertises R with F clear | `flush-on-stop true` keeps its meaning: the kernel is flushed at stop and the next start advertises R only; when R is owed is the child's rule (D14, D15) | `TestForwardingStateBitNeedsRecordOfThisBoot` cases (a) to (d) and (f) to (k) (a cold start sets neither bit), `test/plugin/gr-restart-forwarding-bit.ci` case (a) | `TestForwardingStateBitNeedsRecordOfThisBoot` case (e), `test/plugin/gr-restart-forwarding-bit.ci` case (e) (`flush-on-stop true` -> R only) |
| RFC 9494 Section 3.1 and Section 5 (F bit of code 71, D16) | F in code 71 is set for a family only when its forwarding state was preserved, and equals F in code 64 for that family | `forwarding-state-always` sets F for a family in both capabilities, whatever the plane kept (C-2, AC-33) | `TestForwardingStateBitPerFamily`, `TestLLGRConfiguredValueCarriesFClear`, `test/plugin/gr-restart-forwarding-bit-per-family.ci` | `TestKernelPlaneDeclaresOnlyFamiliesItKeeps` |
| RFC 9494 Section 4.2 (`RFC9494-4.2-11`, `RFC9494-4.2-12`, D17) | A received Long-Lived Stale Time is reduced to the default of `max-stale-time` (C-1) | `max-stale-time` set higher keeps the peer's value; `0` keeps no long-lived stale routes | `TestRFC9494ReceivedStaleTimeIsLimited` case (b) | the same test, cases (a), (c), (d) and (e), and `test/plugin/llgr-received-stale-time-limit.ci` |
| RFC 7313 Section 4 (`RFC7313-4-6`, `RFC7313-4-1`, `RFC7313-4-13`) and RFC 2918 Section 4 (`RFC2918-4-3`), D12 | A refresh asked for before Ze's own End-of-RIB is answered after it, with BoRR, the routes and EoRR | `manual-eor` decides when the End-of-RIB leaves; a session without enhanced route refresh gets the routes with no marker | `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`, `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`, and before the peer-up event `TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB`, `TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner` and `test/plugin/gr-refresh-during-update-delay.ci` with its `-forked` form | the same tests, cases (d), (g) and (h), and `test/plugin/refresh-before-end-of-rib.ci` |
| RFC 7313 Section 4 (`RFC7313-4-2`) and RFC 2918 Section 4 (`RFC2918-4-3`), D22 | A refresh sends a long-lived stale route that the client may hold again between BoRR and EoRR. The EoRR waits for a prefix that an election owes. No EoRR leaves when an export filter gave no answer for a route, because the re-advertisement is not complete | None. A session without enhanced route refresh gets the routes with no marker | `test/plugin/llgr-refresh-keeps-stale-route.ci`, `test/plugin/llgr-refresh-waits-for-election.ci`, `test/plugin/refresh-filter-without-answer.ci`, `TestRefreshEndWaitsForOwedPrefix`, `TestRefreshWithoutFilterAnswerSendsNoEoRR` (AC-27 (aa)), `TestExcludingOwnerResendRetriesOwedPrefix` | `TestRefreshAnnouncesLongLivedRoute` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, checkboxes kept unticked
- [ ] No code snippets
- [ ] Subsystems changed names feature code directories, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks every row Yes / No / N-A with reason

### Goal Gates (MUST pass)
- [ ] AC-8 (a), AC-11..AC-16, AC-26..AC-28 and AC-30..AC-33 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted package, functional `.ci`, and interop tests pass in the main checkout (run by the main thread; GitHub CI runs whole-tree verification on push)
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (before the fix)
- [ ] Tests PASS (after the fix)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior (internal and forked)
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + journal row closures
- [ ] **Commit B:** `remove plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md` only, in the same `./le commit create` script

## Implementation Summary

**Names of the runs.** "Lane N" is one run on the Linux server. The logs are, under
`tmp/session`: lanes 70, 74, 78 and 80 `r70.log`, `v74.log`, `v78.log` and `w80.log` in
`2026-12-30-073428/scratch`; lanes 87 and 88 `r87.log` and `s88.log` in
`2026-12-31-014343/scratch`; lanes 90 to 105 `s90.log` to `s105.log` in
`2026-12-31-024236/scratch`. "The CI run" is shard 13 of `b5ab83055e`
(`ci-shard13-b5ab.log` there), which is red for tests of other work. A result named below
was read in its log. The closing agent ran no test.

### What Was Implemented
- D12, `43f7bec26a`, `74d081b883`, `816a3c21ba`: a refresh asked for before Ze's End-of-RIB, or before `bgp-rib` recorded what was sent, is kept and answered whole.
- D19, `43f7bec26a`: a purge by hand leaves the cycle of `bgp-gr` to `bgp-gr`. The engine ends a retention with the hidden `purge-retained`.
- D17, `a617e71813`: `max-stale-time`, one day by default.
- D18, `a8a273f431`: `end-of-rib-wait`, 360 seconds from the return by default.
- D22, D24 and D25, `a8a273f431`: elections rank retained routes, an End-of-RIB is queued and not waited for, and a declared command runs behind the queued events.
- D23, `74d081b883`: `readvertise` sends each long-lived stale route once.
- D11 and D16, `74d081b883`, `7dd4477e7b`: `forwardingStateKept` decides the Forwarding State bit per family for both capabilities, and `forwarding-state-always` lets an operator order it.
- D26, `feea6dd174`: the Go SDK answers filter questions on a worker beside the event loop.
- V2, `d8c8a93e4c`: the two proofs of `RFC4724-4-2`.
- I1, `c4eda5c6d7`: the interop scenarios. The functional tests were promoted in `82ece53cff`, `cf13df97c4` and `f2c753e7f8`.
- `a37966f438`: the repair text of a refresh names the network instance.

### Bugs Found/Fixed
- A changed route refused at the loss of its source left the old copy at a client (`8ac2dce559`).
- One late write ended the connection of a healthy plugin (`faa213a353`). Its breaks are red in lane 90.
- The bit of labeled unicast was never set, because Ze asked for a table that no writer has (`7dd4477e7b`). Covered by `TestForwardingStateBitOfLabeledUnicast`, red with two breaks in lane 98.
- `graceful-restart` written as a word did nothing (`a617e71813`).
- `clear bgp rib out` in one network instance reached the peers of the default one (`816a3c21ba`). Covered by `TestClearRIBOutStaysInItsNetworkInstance`, red in lane 99.
- A session that ended during the startup hold left its routes (`816a3c21ba`). Covered by `held-session-leaves-no-route`.

### Documentation Updates
- The pages of the Documentation Update Checklist changed in the commits above, and last in `a608e6ceb3`, `6a006f523c`, `a37966f438` and `1abb4cb6f8`.
- Written at the closure: `### Public Pages`, the `checked` line of the news fragment, two citations in `standards/rfc/short/rfc4724.md`, and a dated note under ruling 7 of `plan/records/rfc-verdict-test-fix-pass-rulings.md`.
- `./le doc check all` exits 1 on 2026-12-31. The closing agent found no line about a page of this spec in its output, and did not trace the failure to its cause.
- `./le doc pages list spec bgp-graceful-restart-rfc-defects` names 233 more pages under "To read". The closure did not read them.
- Wiki: 71 pages follow a page that this work edited and wait for the next sync. The first ones to read are `bgp-gr.md`, `graceful-restart.md`, `upgrade-and-restart.md`, `bgp-rib.md`, `bgp-rr.md` and `bgp-rs.md`.

### Deviations from Plan
- AC-14 says "within about 11 seconds" for an answer without the sent End-of-RIB event. That is the time to the second BoRR. The text that Ze prints for routes that are not recorded says 20 seconds, because 10 more follow the BoRR (`RefreshPostponement.Texts`, `a37966f438`).
- `RFC2918-4-3` and `RFC7313-4-2` are `partial`. The spec on client copies owns both. For `RFC7313-4-2` the case left is its G-7. `RFC2918-4-3` names three cases in its row, and G-7 is one of them.
- Row 11 of the Documentation Update Checklist said that no comparison changes. `bgp.json` and `nos.json` did (`6a006f523c`, `a37966f438`).
- A-23 was wrong as the code stood. See the Mistake Log.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-23: the stale mark publishes one change for each route | It published two, because the mark made the attribute identity unknown | Phase 5i, a test on the wire | `RouteEntry.NoteAttachedCommunity`, `TestLongLivedMarkPublishesOneChangePerRoute` |
| approach | The checklist answered No for the comparison pages, and the spec had no `### Public Pages` table | Two data files described the old behavior | Closing review of child 1 | Files corrected in `6a006f523c` and `a37966f438`. Table added at the closure |
| approach | The break `red-postpone` was green in lane 74 | The scenario did not reach the postponed refresh | The break run | Red in lane 80 |
| approach | The break `f2-order` was green in lane 99 | Its test released both families too early | The break run | Test corrected, red in lane 100 |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| I1, its NOTIFICATION half | Done | `test/interop/scenarios/bgp-graceful-restart-frr/` | |
| D11, D16 | Done | `internal/component/bgp/reactor/peer_gr_flags.go` `forwardingStateKept`, `restartFlagsFor`; `internal/component/bgp/plugins/gr/gr_forwarding_always.go` `forwardStateFlags` | With VPP the bit stays clear |
| D12 | Done | `internal/component/bgp/plugins/rib/rib_refresh_postponed.go` `postponeUnfinished`, `keepEarlyRefresh`; `internal/component/bgp/reactor/refresh_postponed.go` `answerPostponedRefreshes` | |
| D17 | Done | `internal/component/bgp/plugins/gr/gr_stale_time_limit.go` `limitedTo` | |
| D18 | Done | `internal/component/bgp/plugins/gr/gr_end_of_rib_wait.go` `awaitEndOfRIB`, `handleEndOfRIBWaitEnded` | |
| D19 | Done | `internal/component/bgp/plugins/rib/rib_purge_retained.go` `endOperatorCycleLocked`, `endRetainedCycleLocked` | |
| D22 | Done | `internal/component/bgp/plugins/rib/rib_recovery.go` `recoveryEligibleLocked`; `internal/component/bgp/reactor/relay_recovery.go` `settle` | |
| D23 | Done | `internal/component/bgp/plugins/rib/rib_source_readvertise.go` `readvertisePhysicalSourceCommand` | |
| D24 | Done | `internal/component/bgp/server/events.go` `onEORReceived` | |
| D25 | Done | `AfterQueuedEvents` in `pkg/plugin/rpc/types.go`; `routeToProcessWithEvents` | |
| D26 | Done | `pkg/plugin/sdk/sdk_filter_worker.go` `filterWorker` | |
| V2 | Done | `rfc4724_peer_close_cause_event_test.go`, `rfc4724_notification_prior_cycle_test.go` | `RFC4724-4-2` is `enforced` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-8 (a) | Done | `bgp-graceful-restart-frr`, green in lane 80, red without D1 in lane 78 | |
| AC-11 | Done | `TestForwardingStateBitNeedsRecordOfThisBoot`, `TestStopRecordsWhatTheRunningWritersHold`, `TestForwardingStateBitOfLabeledUnicast`; `gr-restart-forwarding-bit` in lane 94 | |
| AC-12 | Done | `TestForwardingStateBitPerFamily`, `TestRestartWindowCountsLongLivedStaleTime`; `gr-restart-forwarding-bit-per-family` in lane 94; both `bgp-gr-restart-bits` scenarios in lane 74 | |
| AC-13 | Done | `TestRFC9494ReceivedStaleTimeIsLimited`; `llgr-received-stale-time-limit` in the CI run; `bgp-gr-helper-timers-frr` in lane 70, red without the limit | |
| AC-14 | Done | (a) to (k) `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt` and its neighbors, `refresh-before-end-of-rib`, `gr-refresh-during-update-delay`; (l) to (p) the tests of `816a3c21ba`, green in lane 99 and red under their breaks | |
| AC-15 | Done | `TestEndOfRIBWaitEndsStaleRoutesAfterReturn`, `TestReturnMovesStaleDeadlineOfStaleRoutesOnly`; `gr-helper-keeps-stale-after-return` and its forked form in lane 90; red without the wait in lanes 70 and 74 | |
| AC-16 | Done | `gr-manual-purge-before-end-of-rib` in the CI run | |
| AC-26 | Done | `TestCloseCauseReachesTheStateEvent`, `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart` | `d8c8a93e4c` |
| AC-27 | Done | The `gr-election` tests in lane 90, `gr-election-network-instance` in lane 93, and the D22 rows of Unit Tests | Red with the lease broken, lane 70 |
| AC-28 | Done | `llgr-start-sends-each-route-once` and `-rs` in lane 90; `-forked`, no failure in 80 runs in lane 94 | |
| AC-30 | Done | `TestEndOfRIBDuringDeparture`; `gr-eor-during-departure` and its forked form in lane 90 | |
| AC-31 | Done | The four queued-UPDATE tests, `TestDeclaredCommandWaitsForQueuedEvents`; `gr-queued-update-retained` and its forked form in lane 90 | |
| AC-32 | Done | The filter worker tests of `pkg/plugin/sdk`; `filter-question-during-event-forked` and both `llgr-start-at-loss-forked` tests in CI runs | |
| AC-33 | Done | `gr-forwarding-state-always`, no failure in 80 runs in lane 94; its forked and refused forms and the doctor test in lane 90 | The doctor test is red in the QEMU guest of lane 94. The session notes give the cause: the guest is an appliance whose clock is not set, so `ze doctor` exits 1 for that |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| The 153 Go tests that the plan names | Exist | `internal`, `pkg` | A function of each name was found on 2026-12-31 |
| The 41 `.ci` files that the plan names | Exist | `test/plugin` | Tracked by git |
| The five interop scenarios | Pass | `test/interop/scenarios` | Lanes 70, 74 and 80 |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The directories of `## Subsystems changed` | Changed | `feea6dd174` to `1abb4cb6f8` |

### Audit Summary
- **Total items:** 14 criteria
- **Done:** 14
- **Partial:** 0
- **Skipped:** 0
- **Changed:** see Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Ze tells a neighbor that it kept a family only when it did | interop, and functional in QEMU | `bgp-gr-restart-bits-frr` and `-bird` pass in lane 74, and are red there with the bit wrong for one family (`anyfamily`), in code 71 (`code71`) and with the kernel table breaks (`table-kept`, `table-dropped`, `table-kernel`) |
| A refresh before the End-of-RIB is answered whole after it | interop | The same scenarios. Red without the postponed answer in lane 80 |
| A refresh in the middle of a session loses no route | unit, on the wire | `TestRefreshWaitsForRoutesSentBeforeTheBoRR` and `TestOrdinaryRefreshWaitsForConfiguredRouteOfReload`, green in lane 99 and red under the breaks `f1-command` and `f1-ordinary`. No interop run holds the event back |
| The stale routes of a neighbor stay for the right time | interop | `bgp-gr-helper-timers-frr` and `-bird` pass in lane 70. Red without `max-stale-time` (`limit`) and without `end-of-rib-wait` (`eorwait`) |
| A client gets the retained route when another source goes | interop | The same scenarios. Red with the lease broken (`lease`, lane 70) |
| A NOTIFICATION ends the retention | interop | `bgp-graceful-restart-frr`: green in lane 80, red without the rule in lane 78 |
| An operator can order the bit for a router that forwards nothing | interop | `bgp-gr-restart-bits-frr`, red without the setting in lane 74 |
| Each stale route is sent once | functional | `llgr-start-sends-each-route-once` in lane 90, its forked form in lane 94 |
| A forked plugin answers its filter during an event | functional | `filter-question-during-event-forked`, in the CI run |

## Review Gate

| Field | Value |
|-------|-------|
| Verdict | CLEAN after Run 3: 0 BLOCKER, 0 ISSUE open here. One ISSUE, p1-2, has another spec as owner |
| Artifact | The main thread records it with `./le spec review record`, which prints the path |
| `./le spec review check` | not run |
| Rounds | 3 at this closure. The reviews of the implementation are in the handoffs and commit messages |
| Reviewer lenses used | repair commands and instances; the rule for the bit; timers and races of the two waits; the filter worker; pages, citers and journal |

### Run 1 (2026-12-31, the closing agent, which wrote none of the code)

What was reviewed before, by the records found: `8ac2dce559` twice, `816a3c21ba` twice, the
labeled bit of `7dd4477e7b` once, phases 5b, 5m and 5i in several rounds. For the last
corrections of 5b and 5m, and for D17, D18 and D26, no record of a review was found. The
code of `a37966f438` had been read for its RFC claims alone. This run read those.

Read: the whole code change of `a37966f438`; `peer_gr_flags.go`; `wait.go` and most of
`start.go` in `retainedroutes`; `forwarding_held.go` in the plugin registry;
`gr_forwarding_always.go`, `doctor_forwarding_always.go`, `gr_end_of_rib_wait.go` and
`gr_stale_time_limit.go`; `sdk_filter_worker.go`; `rib_source_readvertise.go`,
`rib_purge_retained.go` and `refresh_postponed.go`; the filters of the fixture plugins (A-24).
Read in part: `rib_refresh_postponed.go`, `rib_recovery.go`, `relay_recovery.go`. Not read: the
rest of the 1249 files, most of the election code of D22 among them.

No defect was found in that code. Each repair command puts the instance after the verb, as
`command.WithInstance` does. A bit is set only when every condition of `forwardingStateKept`
holds. The timer of a return checks its cycle and its session under the lock, so one that
fires late removes nothing. A question that finds no room in the filter worker is dropped
with a warning, and the connection stays open.

| # | Severity | Finding | State |
|---|----------|---------|-------|
| p0-1 | NOTE | The news fragment left ten published pages without an answer | `checked` names them. Each was read at its source link: none describes what this work changed |
| p0-2 | NOTE | Ten journal rows were open although the code is fixed | marked, each with its commit |
| p0-3 | NOTE | `standards/rfc/short/rfc4724.md` cited the path of this spec twice | bare stem |
| p0-4 | NOTE | No `### Public Pages` table, and row 11 of the checklist was wrong | corrected |
| p0-5 | NOTE | Ruling 7 of `plan/records/rfc-verdict-test-fix-pass-rulings.md` did not say that `forwarding-state-always` is an exception to its last sentence | dated note under the ruling |
| p0-6 | NOTE | The `RFC gaps` row of the spec on client copies names neither `RFC7313-4-2` nor `RFC2918-4-3` | corrected in this closure |

### Run 2 (2026-12-31, six independent readers, none of which wrote code of this spec)

The closure gate asks for a review of all 989 code files that the commits of this spec
changed, as they stand now. Run 1 did not cover that. So one reader compared the files with the
records of earlier reviews. 934 files had not changed since the last commit of this spec. The
reader read the changes that other work made to the other 55, except the end of
`managed_serve.go`, and found nothing that breaks this work. Commits without a record of a
review, `a8a273f431` the largest, then went to five more readers:

| Part | Files | How they were read |
|------|-------|--------------------|
| The RIB plugin | 43 | 18 whole, 9 as a diff with parts of the file, 16 as a diff |
| The reactor, `gr` and the BGP command plugins | 79 | 18 whole, 61 as a diff. One hunk of `replay_transition.go` was not seen |
| Retained routes, FIB, system RIB, storage, plugin host and SDK | 62 | 27 whole, 35 as a diff |
| Tests and fixtures | 197 | 96 whole, 101 as a diff. Eleven of the 101 have more than 60 changed lines and were due a whole reading. They got the diff, six of them with parts of the file |

The reader of the records read ten more files of the election code whole. Reading a diff shows
the change and not always the whole function. No test was run by a reader.

| # | Severity | Finding | State |
|---|----------|---------|-------|
| p1-1 | ISSUE | `reselectDeferredFamily` announced every route after the last election, so the Withdraw of an UPDATE could go out before the older Add of the same route. `reelectSourcePolicy`, older code, had the same shape | fixed, see below |
| p1-2 | ISSUE | The kernel can lose a kept route while BGP still waits, when an interface goes away. Nothing replaces it until BGP has chosen, and the F bit can stay at 1 | recorded, not fixed: `## Work Not Done`. A second reader confirmed it. The repair needs a design |
| p1-3 | NOTE | A rebind of the instance that feeds another one, inside the restart window, can complete the other one early (`selectionCompletion.remove`) | recorded here |
| p1-4 | NOTE | An End-of-RIB that somebody asks for can leave while `bgp-rib` still sends its first table (`announceEORInInstance`). Nothing asks for one by default | recorded here |
| p1-5 | NOTE | A plugin that only watches sessions and fails to take a DOWN cancels the retention for elections (`deliverPeerState`) | written design, AC-27 (w) |
| p1-6 | NOTE | Ten tests check a little less than their comment says. None hides a defect | recorded here: `TestUnansweredGroupFailsTheUpdate`, `grOverRun.release`, `TestHoldIgnoresEventsOfReplacedPeer`, `TestPostponedRefreshIsNotAForwardFailure`, `TestRetainedRoutesCodecAndBootIdentity`, `TestRefreshFailsWhenMarkerDoesNotLeave`, `TestSecondReloadBeforeReleaseRuns`, `reportOvertake`, `TestRestartStateBitOwedWithoutRestartTime`, `TestStartHookHandsRecordValidFact` |

### Run 3 (2026-12-31, a reader of the repair of p1-1)

0 BLOCKER, 0 ISSUE. No lock is held at the announcement, a family is announced after its last
change, and the stop waits for one election. Two texts claimed too much and are corrected. A
window of one route stays between a choice and its announcement. It is older than this work.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| p1-1 | ISSUE | Routes announced after the whole pass | `reselectDeferredFamily`, `reelectSourcePolicy` | `0857941dac`: each route is announced as soon as it is chosen. `TestReleasedFamilyPublishesEachRouteAsItIsElected` and `TestSourcePolicyPublishesEachRouteAsItIsElected`, red without it |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| The 41 `.ci` files named in Wiring Test and Functional Tests | yes | `git ls-files --error-unmatch` found each one |
| The five interop scenarios | yes | `ls -d test/interop/scenarios/bgp-gr-*` and `bgp-graceful-restart-frr` |
| `gr_end_of_rib_wait.go`, `gr_stale_time_limit.go`, `gr_forwarding_always.go`, `sdk_filter_worker.go`, `rib_refresh_sent_order.go`, `rib_source_readvertise.go`, `rib_purge_retained.go` | yes | `wc -l` on each |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-8 (a) | NOTIFICATION ends the retention | Lane 80: `interop green bgp-graceful-restart-frr rc=0`. Lane 78: `red-notif rc=1` |
| AC-11, AC-12 | The bit follows the routes | Lane 94: `qemu fbit rc=0`, `qemu fbit-family rc=0`. Lane 98: `break l-table rc=1`, `break l-swept-bit rc=1` |
| AC-13 | The limit on the stale time | CI run: `PASS 1019 llgr-received-stale-time-limit`. Lane 70: `red-limit rc=1` |
| AC-14 | The kept refresh | Lane 99: `unit rib`, `unit rea` rc=0. The breaks `f1`, `late-again`, `soon`, `h2` and `unselected` rc=1 |
| AC-15 | The wait after the return | Lane 90: `ci promoted rc=0`. Lane 74: `red-eorwait rc=1` |
| AC-16 | A purge by hand | CI run: `PASS 832 gr-manual-purge-before-end-of-rib` |
| AC-26 | The two proofs | `RFC4724-4-2.json`: `enforced` |
| AC-27 | Retained routes in elections | Lane 90: `ci promoted rc=0`. Lane 93: `qemu election-ni rc=0` |
| AC-28 | Each route once | Lane 90: `ci promoted rc=0`. Lane 94: "not reproduced in 80 invocation(s)" for the forked form |
| AC-30, AC-31 | End-of-RIB and queued UPDATEs | Lane 90: `ci promoted rc=0`. Lane 105: `unit rea rc=0` |
| AC-32 | The filter worker | CI run: `PASS 720 filter-question-during-event-forked`, `PASS 1045 llgr-start-at-loss-forked` |
| AC-33 | The ordered bit | Lane 90: `ci promoted rc=0`. Lane 94: "not reproduced in 80 invocation(s)" |

One run of the reactor tests under the race detector ended red in lane 99, and its log is lost.
The same tests then passed 60 repeats and 20 more in parts (lanes 101 and 102, and the message
of `816a3c21ba`). The failing test is not known.

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| The rows of Wiring Test with a `.ci` file | the 41 files above | Green in lanes 90, 93 and 94 or in a CI run. The closing agent read their results and not each file |
| Real peer daemons | the five scenarios | Lanes 70, 74 and 80 |
| A VPP that kept running | none | No run beside a real VPP. The deployment runs of lanes 103 and 104 are red: the first could not program a real VPP for IKE, and in the second the `vpp` plugin failed at its start, on a sysctl that was denied |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-6 | confirmed | `newStart` hands over the deadlines, the record-valid fact and the missing prefixes. Lane 94: `qemu fbit rc=0` |
| A-9, A-10, A-16 to A-19, A-21, A-22, A-25 | confirmed | The Status column of the Assumptions table |
| A-20 | confirmed | `TestEndOfRIBDuringDeparture`: `unit rea rc=0` in lane 105. `TestEndOfRIBIsQueuedInOrder`: the Status column of the Assumptions table |
| A-23 | broken | Repaired in phase 5i. Mistake Log and Deviations |
| A-24 | confirmed | The units of every filter plugin and of `fakefilter` have rc=0 in lane 98. The filters of fourteen fixture files were read at the closure: what a filter shares is atomic or under a mutex. The two tests red in that package in lane 90, `TestDNSStubFixture` and `TestVRFDecoyWatchFixture`, are of other work |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| The news fragment: 360 seconds, one day, and what clears the bit | `endOfRIBWaitDefault`, `maxStaleTimeDefault`, `forwardingStateKept` | Yes |
| The VPP row of `docs/research/vpp-deployment-reference.md` | `1abb4cb6f8` | Yes, the page changed under this stem |
| RFC 4271 Section 9.2.1.1 in Ze's summary | `1abb4cb6f8`, read against "What the client sees" in D22 | Yes |
| RFC 7313 Section 4 in Ze's summary | `816a3c21ba`; `RFC7313-4-2` is `partial` | Yes |
| Ruling 7 on the Forwarding State bit | `git log`: last changed in `9c67f29b04`, on 2026-11-14, before this work | Yes, since the note of the closure (p0-5) |
