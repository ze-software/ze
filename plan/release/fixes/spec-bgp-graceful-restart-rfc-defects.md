# Spec: bgp-graceful-restart-rfc-defects

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Implemented GR and LLGR must not claim preserved forwarding state that Ze did not verify, answer an early refresh without its BoRR or not at all, keep a neighbor's stale routes for the wrong time, or ship without interop proof. |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`, for AC-11 and AC-12 (D11 and D16): its start hook hands the reactor the record-valid fact and the missing prefixes (its AC-9), it writes a record at every stop that opens a retention window and preserves forwarding (its AC-10), and it builds the question to the forwarding plane (its AC-16). Every other phase is independent of it. `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-2-llgr-egress.md`, for AC-27 and AC-28 (D22 and D23): they change code that it writes |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-28 |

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
| This spec | D11, D12, D16 to D19 and D22 to D24; V2; AC-8 (a), AC-11 to AC-16, AC-26 to AC-28 and AC-30; the NOTIFICATION phase of `bgp-graceful-restart-frr` and the four `bgp-gr-*` interop scenarios; the rows of its `## Owned journal rows` |
| "The child": `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` | D7, D13 (deferral by default), D14 and D15 (when the Restart State bit is owed), its own AC-1 to AC-16 and the journal rows it lists |
| "The LLGR egress child": `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-2-llgr-egress.md` | D5a, D5b, D8, D9, D10, D20, D21 and V1; AC-1 to AC-7, AC-8 (b), AC-9, AC-10, AC-17 to AC-25 and AC-29; the interop scenario `bgp-llgr-stale-received-frr`; the audits of `RFC9494-4.2-6`, `RFC9494-4.3-2`, `RFC9494-4.3-3`, `RFC9494-4.6-1`, `RFC9494-4.6-2` and `RFC9494-4.6-3`; the audits of `RFC4724-4-2` and `RFC4724-4.2-4` made on 2026-12-28; its journal rows |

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

The two items below, and D12, D16 to D19, V2 and D22 to D24 in their own sections,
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
only on a session where Ze advertised Graceful Restart.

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
an End-of-RIB is requested. Ze's ordinary refresh does not have this defect:
`selectedDispatch.refreshStep` returns the refusal and keeps the refresh for a
later attempt. FRR 10.7.1 postpones the answer to a neighbor with enhanced route
refresh too. BIRD 3.4.1 drops the request (both are Facts in
`docs/architecture/testing/interop.md`). `RFC2918-4-3` asks for an answer, so Ze
postpones.

**Design.** This is the drafting agent's choice, to be judged with the rest of
the spec. Ze has the right behavior in one place already: when the ordinary
refresh is refused, it keeps the refresh and tries again, at the latest once a
second, until the session ends (`selectedDispatchRetry`). Every other answerer
gets the same rule:

1. The refusal becomes an answer of its own, "End-of-RIB not sent yet". It
   crosses the plugin RPC, so an internal and a forked `bgp-rib` can tell it
   from an ended session and from "no BoRR is owed here".
2. On that answer `bgp-rib` sends neither routes nor EoRR for that family. It
   keeps the family for that session, asks again once a second, and sends the
   whole answer (BoRR, routes, EoRR) once the BoRR is accepted. Other families
   are answered at once.
3. The engine does the same for a peer with `rib from disable`. It keeps the
   family on the session and answers from the peer's own worker, never from the
   goroutine that reads the session.
4. A family is kept once, however often the peer or the operator asks. When the
   session ends, everything kept for it is dropped.
5. A postponed family is neither a success nor a failure, and each of the three
   commands says so. `clear bgp rib out` and `clear bgp rib out-excluding-owner`
   name the peer and the family they postponed, why, and what ends the wait. In
   the answer of `request bgp reset peer-group soft out` the row of that peer
   gets the result `postponed`, beside today's `replayed`, `queued`, `skipped`
   and `failed`, with the same reason. A command does not wait for the
   End-of-RIB. Ze logs a postponed answer once per family, at Info.

With `manual-eor` the wait lasts until the End-of-RIB is requested, which is what
the RFC sentence asks for. A session without enhanced route refresh, or where Ze
did not advertise graceful restart, owes no such order and is unchanged.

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
   identity of the running kernel.
2. This start's configuration preserves forwarding state
   (`registry.ForwardingStatePreserved`, today's test).
3. A forwarding plane that preserves state declares the family. It declares its
   families in its own registration, so BGP names no plane and no plane's
   families. A family no plane declares has no preserved state.
4. The kernel still holds every recorded prefix of that family. The child hands
   over the prefixes that are missing. One missing prefix clears F for its own
   family, in whichever route table it was, and leaves the other families alone.
5. The deferral of this start still runs. When it ends, the routes that nothing
   refreshed are removed, so nothing is left to claim. A start that defers
   nothing (`max-delay 0`) ends F at the child's default bound.

Code 64 and code 71 take the same answer for the same family. A cold start and a
start after a cut-off run (child D15) have no grant, so F is clear in both. The
configured code 71 value carries F clear, and the reactor sets the bit when it
builds the OPEN, where code 64 gets its own.

FlowSpec, EVPN and VPN families then carry R with F clear after a restart. The
cost is that a helper drops its stale routes of those families when the session
comes back (RFC 4724 Section 4.2) and relearns them from Ze. While the session
is down it keeps them as before. RFC 9494 Section 5 allows another choice for
such routes: "it may make sense to always set the F bit". That is C-2 under
`### Choices for Thomas`.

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
rests on evidence and ends with the deferral, whatever the window is.

**A peer with `long-lived` alone keeps code 64 without families.** All three
known helpers (FRR 10.7.1, BIRD 3.4.1 and Ze itself) drop the stale routes of a
family that the new code 64 does not list, so they keep Ze's long-lived routes
only until Ze is back. RFC 4724 Section 4.2 requires that. Ze does not list those
families in code 64 by itself. The decision of 2026-11-22 in
`docs/guide/graceful-restart.md` rests on "omitting `short-lived` already sends
`0000`", RFC 9494 Section 4.1 allows it, and the operator can already ask for the
other form:

| Written | Code 64 | After Ze is back |
|---------|---------|------------------|
| `graceful-restart { long-lived { family ipv4/unicast { stale-time 3600; } } }` | Restart Time 0, no family | The helper drops Ze's stale routes and relearns them |
| `graceful-restart { short-lived { restart-time 0; } long-lived { family ipv4/unicast { stale-time 3600; } } }` | Restart Time 0, every family of the session, with F as the rule says | With F set, the helper keeps them until Ze's End-of-RIB |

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
routes of that family from that peer. Its default is C-1 under
`### Choices for Thomas`. Ze logs a value it lowered, with the peer, the family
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
   running long-lived timer. Its length is C-3 under `### Choices for Thomas`.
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
   the safety timer ends. So the engine gets its own hidden command,
   `request bgp rib purge-retained <peer>`, beside `query-retained`. It runs the
   same removal and always deletes the cycle.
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
accept it under its retained lease. This was read in the code and not run. The
direction is to rank retained routes too, and to send the winner under its lease.
The design is under "D22: the design" below. No code is written before an
independent judge has judged it.

Two facts behind that design, both of 2026-12-28:

- **What others do.** A separate clean-room research agent read the source of FRR
  10.7.1 and BIRD 3.4.1. In this case both send the client the retained route of the
  restarting source. Both also elect again when the routes of a source become
  long-lived stale.
- **Draft tests.** Four exist in `test/draft/plugin/`, and none has run:
  `gr-election-keeps-retained-route`, `gr-election-keeps-retained-route-rr`,
  `gr-election-long-lived` and `gr-election-moves-off-long-lived`.

**D23: the start of the long-lived period sends routes twice.** RFC 4271 Section
9.2 says that a speaker should not advertise a route again when nothing in it
changed. The stale mark sends the changed routes. Then `readvertiseLLGR`
(`internal/component/bgp/plugins/gr/gr_consecutive.go`) asks `bgp-rib` for the whole
family again. A neighbor gets each stale route twice, and every route of the other
sources once more. The functional test `llgr-stale-withheld-from-internal-peer`
showed it on the wire. The direction is to resend only to the neighbors that the
mark does not reach, without losing a replay that is already in progress.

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

A round takes at most 500 prefixes, so a larger departure needs several rounds, and
the End-of-RIB can arrive between two of them. `bgp-rs` can meet this with any
source, and `bgp-rr` rarely. `bgp-gr` also handles its events one after another:
while it cleans up for one neighbor that went down, the End-of-RIB of any other
neighbor waits behind it.

A time limit ends the circle. The cleanup gives up after 30 seconds, and
`purge-stale` is then never sent. `release-routes` can add another 30 seconds. With
a forked `bgp-gr` the delivery times out after 5 seconds. A client keeps the routes
of the departed source for 30 to 60 seconds. The routes that A did not send again
stay until `bgp-rib`'s safety timer ends. No session is reset. It is likely when
several members with large tables go down and return together, and rare otherwise.
That is a judgment, not a measurement.

D22 adds no wait to this circle. Its additional elections make it somewhat more
likely (R-41).

The direction is to give the End-of-RIB events of a session a queue of their own, in
order. The end of the session waits for that queue before it is announced, and the
worker that delivers A's other events does not wait for it. It was not checked
whether another subscriber to the End-of-RIB event relies on its order with the
UPDATEs. This spec has no design for D24 yet. No code is written before one is
written and an independent judge has judged it.

### D22: the design

Everything here was read in the code on 2026-12-28. Nothing was run. In this
section A is the neighbor that restarts, B is another source of the same prefix,
and the client is a neighbor that `bgp-rr` or `bgp-rs` serves.

**In one paragraph.** An election ranks every route Ze still holds, the retained
ones included, in the order Ze already uses to choose a best route. A retained
winner leaves under the lease that `bgp-rib` already holds for it. The export chain
judges it as it judges any other route. When the retention ends, the purge that
exists today takes the route back and starts the next election. An election never
waits to learn whether a source is retained. No message, setting or command is
added.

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
| The long-lived period starts for the route the client holds, and the client has no LLGR | The client's withdrawal already starts an election | The same |
| The same, and the client has LLGR | **No election.** The client gets A's route again with LLGR_STALE and stays on it, although B is fresh | An election runs, and the client moves to B. Without another route it keeps A's, marked |

The last row breaks `RFC9494-4.4-1` today, and it is the only new trigger. The
resend that reaches these clients (`readvertiseLLGR`, which D23 must keep for them)
carries the stale level. When the final writer meets such a resend at level 2 or
above, for a key whose withdrawal it would leave to an election (`owesWithdrawal`),
it leaves the key to an election and does not write the resend. In two cases it
writes the resend and also owes the prefix:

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
ADD-PATH that withdrawal is left to the election, as today, also while the receipt is
open. The client then keeps A's route until the receipt closes, and the election after
the close gives it the next route or the withdrawal. With ADD-PATH the withdrawal is
written at once, as today.

Every other resend is written as today. After the receipt closed, a client with LLGR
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
  or refuses a route it judges after the period started (the child's D21). For a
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
  stays retained and is marked, as today, so an election can choose it after the
  close. A family with both times enters the long-lived period from its timer, long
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
  the withdrawal, whether or not `bgp-gr` had published its verdict. Where it published
  none, `bgp-rr` and `bgp-rs` also read that as "nothing is retained" (`Ledger.Take` in
  `internal/component/bgp/retention`) and treat the end as an ordinary departure. A
  prefix that no election touches keeps A's route during the Restart Time, as today. If
  the Restart Time then ends into the long-lived period, part 2 leaves each client
  without ADD-PATH to an election, which passes over A. A client with ADD-PATH that may
  not hold the route is sent the withdrawal at once. So no client without LLGR keeps a
  long-lived stale route of that session. The cost: after a failure, a client with LLGR
  can also lose a route that `bgp-rib` still retains, because Ze cannot know whether
  its marks are complete.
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
grows by up to 30 seconds for each cleanup that does not finish. When many sessions
end at once, their ends are handled one after another, so the last one waits for the
others.

RFC 4271 Section 9.2 asks for the withdrawal while no replacement can be sent and for
the route once it can, and RFC 4724 Section 4.2 asks Ze to retain the route, which it
does. RFC 4271 Section 9.2.1.1 asks for a minimum time between two UPDATEs for one
destination. Ze has no such timer today for any change of route, and the withdrawal
followed by the route is one more pair it does not space. FRR and BIRD send no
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

**7. Internal and forked.** The request and the answer between the reactor and
`bgp-rib` do not change. The answer already names the receipt and the stale level of
each route. The token is taken in the engine, on the lease of the process that
answered, so a forked `bgp-rib` needs nothing more.

**What an approval covers.** An approval of this section covers D22 only. D23 and D24
have no design here, and each needs its own judgment once it is written.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, registration over enumeration
  → Constraint: `bgp-gr` and `bgp-rib` work identically internal and forked; a forwarding plane registers the families it keeps, and BGP names no plane
- [ ] `ai/doors/bgp-engine.md` - BGP engine, the refresh markers and the capabilities of an OPEN
  → Constraint: a refusal that a plugin must act on crosses the plugin RPC by name, never as text
- [ ] `ai/doors/bgp-plugins.md` - `bgp-gr`, `bgp-rib`
  → Constraint: Stage 1 declarations and compiled `registry.Registration` (`register.go`) must agree; no plugin imports another plugin's package
- [ ] `ai/doors/le-tooling.md` - functional `.ci` and Docker interop tests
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
- D1, D2, D3, D4, and D6 are already implemented in HEAD. D2, D3, D4 and D6 are `enforced`. D1 was `weak` (`RFC4724-4-2`), because two proofs were missing. Both now exist, and the audit of 2026-12-28 gave `enforced`. They landed in `d8c8a93e4c` (V2). What remains here is D11 and D16 (Forwarding State bit), D12 (refresh before End-of-RIB), D17 (limit on a peer's stale time), D18 (stale routes after the return), D19 (purge by hand), D22 (an election that counts retained routes), D23 (each route sent once at the start of the long-lived period), D24 (an End-of-RIB that does not wait for an election), and five Docker interop proofs.
- The Forwarding State bit is a claim about the forwarding plane across the restart. The child spec's retained-routes record, bound to the kernel boot, says what the stop left; the kernel table, read before the first plugin tier, says whether it is still there (D11).

## Current Behavior (MANDATORY)

**Source files read (verified at HEAD on 2026-11-26):**
- [ ] `internal/component/bgp/plugins/gr/gr.go`, `gr_state.go`, `gr_capability.go` - D1 (`ReasonForbidsRetention`), D2 (`reconnectKeepsFamily`, Q-1 AND), and GR capability tuple emission (`parseGRCapValue`) are all landed in HEAD. D2 and the tuple emission are `enforced`; D1 was `weak` and is `enforced` since the second audit of 2026-12-28, which landed in `d8c8a93e4c` (`RFC4724-4-2`, V2)
- [ ] `internal/component/bgp/config/loader.go`, `internal/component/bgp/reactor/peer_gr_flags.go`, `peer.go`, `internal/component/plugin/registry/registry.go`, `internal/plugins/fib/kernel/register.go` - `consumeGRMarker` consumes the marker and, on an unexpired grant, calls `SetRestartUntil(expiry)` and `SetForwardingPreserved(registry.ForwardingStatePreserved(tree))`, the tree being this start's configuration; `ForwardingStatePreserved` ORs each registration's `PreservesForwardingState`, and `fib-kernel`'s `preservesForwardingState` answers true for a written `fib { kernel { } }` with `flush-on-stop` absent or false. `pluginCapabilitySnapshot` passes the window and that flag to `restartFlagsFor`, which sets R inside the window and F when the flag is true, on every family of the capability. Nothing asks whether the previous run's stop kept the routes, whether the kernel that holds them is the one running now, or whether they are still in its table
- [ ] `internal/plugins/fib/kernel/backend_linux.go`, `fibkernel.go` - `listZeRoutes` lists every protocol-250 (`rtprotZE`) route of every table in one netlink dump, leaving out the private MPLS push-context tables, and answers an error when the dump fails; `startupSweep` calls it when `fib-kernel` starts and marks each listed prefix stale (`retained`, `staleTables`). Nothing reads the kernel's table before that, so no answer about it exists when BGP's start hook runs

**Behavior to preserve:**
- The landed D1 and D2 behaviors, and the `enforced` verdict of `RFC9494-4.2-8` (D2). The verdict of `RFC4724-4-2` (D1) was `weak`, and V2 adds the two missing proofs. With them the audit of 2026-12-28 gave `enforced`, landed in `d8c8a93e4c`.

**Behavior to change:**
- D11: the Forwarding State bit reports what the forwarding plane kept across the restart, not what this start's configuration predicts. The five conditions are under "The rule for F" in the Task. The evidence is the child's record, which is written only at a stop whose running configuration preserved forwarding state, so it says what the stop left in the kernel. Its boot identity says that the same kernel still runs. The child's listing, taken before the first plugin tier, says which recorded prefixes were removed since. The record names the route table and the family of each prefix, so a missing prefix clears F for its own family alone. A record without a prefix has nothing missing. When the kernel cannot be listed, every recorded prefix counts as missing. The Restart State bit is the child's.
- I1: the `bgp-graceful-restart-frr` NOTIFICATION phase.
- D12: a refresh that comes before Ze sent its End-of-RIB for a family is answered in full once that End-of-RIB is sent, whoever asked: the peer, `clear bgp rib out`, `clear bgp rib out-excluding-owner` or `request bgp reset peer-group soft out`. The three commands say which families they postponed.
- D16: the Forwarding State bit is decided per family, and code 64 and code 71 carry the same answer. The grant lasts for the longest sum of a Restart Time and a Long-Lived Stale Time.
- D17: `max-stale-time` limits how long Ze keeps a peer's long-lived stale routes, whatever the peer asked for.
- D18: a peer that is back within its Restart Time keeps its stale routes until its End-of-RIB, or until `end-of-rib-wait` ends, counted from the return.
- D19: the operator's `purge-stale` keeps the restart cycle that `bgp-gr` opened, so the later commands of `bgp-gr` are answered and no failure is reported. The engine ends a retention with its own hidden command, `purge-retained`.
- D22: the election for a client of `bgp-rr` or `bgp-rs` also counts a route that Ze retains from a restarting neighbor, in best-path order, and sends it under its retained lease. When the long-lived period starts for the route a client holds, an election runs for every such client, with or without LLGR.
- D23: the start of the long-lived period sends each stale route to a neighbor once, and sends no unchanged route of another source.
- D24: the cleanup after an End-of-RIB and an election no longer wait for each other, so the End-of-RIB removes the stale routes while another source's departure goes on. It has no design yet.
- V2 changes no behavior.

## Existing Mechanisms (MANDATORY)

Every mechanism already in HEAD (including retired D1, D2, and already-fixed
journal items verified on 2026-11-26; the retired D3, D4 and D6 stand in the LLGR
egress child):

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Refresh kept and tried again after a refusal | `selectedDispatch.refreshStep`, `selectedDispatchRetry` (`internal/component/bgp/plugins/rib`) | The ordinary refresh keeps a refused refresh and tries again on a wake or once a second, until the session ends | Extends (D12): the same rule for `RIBManager.replayLegacyRefresh`, `RIBManager.resendFamiliesBracketed`, `RIBManager.resendExcludedSent` and `Reactor.ResendDirectAndConfiguredForPeer`, which each have their own answer path |
| Result of a peer-group reset per peer | `RIBManager.replayBound` (`internal/component/bgp/plugins/rib/rib_bound_replay.go`); `internal/component/bgp/plugins/cmd/peer/reset.go` | The RIB answers `skipped`, `queued`, `failed` or `replayed`. The command prints it, and turns a result it does not know into a failure | Extends (D12): `postponed`, with its reason, in the writer and in the reader |
| End-of-RIB check before a BoRR | `internal/component/bgp/reactor/selected_refresh_eor.go` `checkBoRRAllowedHeld`, `errBoRRBeforeEOR` | Refuses a BoRR for a family whose End-of-RIB this session has not sent | Keeps the check. Extends its answer: the refusal has a name on the plugin RPC, so a forked `bgp-rib` can tell it apart |
| What a forwarding plane says it preserves | `registry.Registration.PreservesForwardingState` (`internal/component/plugin/registry`) | One yes or no for the whole plane | Extends (D16): the same registration also declares the families the plane keeps |
| Long-lived stale timer of a helper | `internal/component/bgp/plugins/gr/gr_state.go` `enterLLGRLocked` | Runs for the time the peer sent | Extends (D17): runs for the smaller of that time and `max-stale-time` |
| Restart Time timer and End-of-RIB of a helper | `internal/component/bgp/plugins/gr/gr_state.go` `onSessionReestablishedComplete`, `onEORReceivedComplete` | A return stops the plugin's own Restart Time timer. End-of-RIB removes what is still stale in the family | Extends (D18): a return also starts the `end-of-rib-wait` timer, whose end takes the same path as an End-of-RIB |
| Safety timer of the RIB | `internal/component/bgp/plugins/rib`: `autoExpireStale`, `grTimerMargin`, `markPhysicalSourceCommand`, `armPhysicalExpiryLocked` | Removes stale routes 5 seconds after the Restart Time, counted from the loss, also when the session is back | Extends (D18): `bgp-gr` moves the deadline at the return, through the source `mark-stale` command that exists. The operator's `mark-stale` is unchanged |
| Purge of stale routes | `internal/component/bgp/plugins/rib`: `purgeStaleCommand` (operator and engine), `removalPruneFamily` (source `purge-stale`), `physicalSourceKnownLocked` | The operator's command deletes the cycle with the last stale route, whoever opened it. The source command never deletes the cycle | Extends (D19): the operator's command deletes only a cycle that an operator opened (`peerGRState.source` is nil) |
| End of a retention by the engine | `internal/component/bgp/reactor/source_policy_reload.go` `runRetainedPurge`, `purgeStalePaths`; `ribevents.QueryRetainedCommand` | Announces the end to `bgp-gr`, then sends the operator's `purge-stale` | Extends (D19): sends the hidden `purge-retained`, registered as `query-retained` is, which always deletes the cycle |
| Length of the restart grant | `internal/component/bgp/grmarker/grmarker.go` `RestartWindow`; `internal/component/bgp/config/register.go` `prepareGRMarker`, `reserveGRMarker` | The longest Restart Time of code 64. Zero arms no grant | Extends (D16): also reads code 71, and answers the largest sum for one family of one peer |
| D1 (retired): NOTIFICATION close forbids retention | `internal/component/bgp/reactor/peer_close.go::sessionCloseFor`; `pkg/plugin/rpc/enums.go::ReasonNotification`, `ReasonForbidsRetention`; `internal/component/bgp/plugins/gr/gr.go::handleStructuredState`, `handleStateEvent`; `standards/rfc/audit/rfc4724/RFC4724-4-2.json` (`weak`, then `enforced` in a second audit, both on 2026-12-28; the second landed in `d8c8a93e4c`) | Reactor emits `rpc.ReasonNotification` on sent or received NOTIFICATION; both GR state handlers enforce `ReasonForbidsRetention`, flushing routes instead of retaining. At the first audit six tagged units proved both polarities for a received NOTIFICATION, no tagged test sent one, and none ended a reconnected session while routes of an earlier restart were retained. V2 adds both (`d8c8a93e4c`). No single test goes from a NOTIFICATION Ze sends to deleted routes | Does not apply for code (already landed, and the auditor found no code that breaks the requirement). Extends the proof: the two unit proofs (V2, AC-26) and the NOTIFICATION phase of `bgp-graceful-restart-frr` |
| D2 (retired): per-family LLGR reconnect F-bit validation | `internal/component/bgp/plugins/gr/gr_state.go::onSessionReestablished`, `reconnectKeepsFamily`; `standards/rfc/audit/rfc9494/RFC9494-4.2-8.json` (`enforced`) | Captures `inLLGRPeriod` before timer updates and enforces Q-1 (AND of GR and LLGR F-bits for LLGR-period families; RFC 4724 alone for GR-period families). Seven tagged units prove all bullets and negative polarities | Does not apply (already landed and `enforced`) |
| Restarting Speaker bits | `internal/component/bgp/config/loader.go::readGRMarker`, `consumeGRMarker`; `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor`; `internal/component/plugin/registry/registry.go::ForwardingStatePreserved`; `internal/plugins/fib/kernel/register.go::preservesForwardingState` | R from the marker's window, F from this start's configuration alone, and one answer for every family | Extends (D11, D16): F follows "The rule for F" in the Task, per family. `ForwardingStatePreserved` stays one of its conditions. R is the child's (D14, D15) |
| Retained-routes record bound to the kernel boot (child spec, not yet landed) | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`, Task items 1 and 2, Data Flow steps 1 and 4, AC-9 and AC-10; `docs/architecture/storage-backends.md`, Facts (`/proc/sys/kernel/random/boot_id`) | Written by BGP's restart preparation at every stop that opens a retention window while its running configuration preserves forwarding state, a header-only record when the Loc-RIB holds no BGP best (child AC-10); handed back once at the next start; decoded by the child's start hook, which hands the reactor the consumed grant, the record-valid fact and the recorded prefixes that the forwarding plane lost (child Data Flow step 4, AC-9) | Reuses (D11): the reactor reads the three. Nothing here reads the record or the boot identity again |
| Question about the routes the kernel still holds (child spec, not yet landed) | `registry.ForwardingStateHeld` and `fib-kernel`'s answer to it, child Data Flow and AC-16 | Asks every plane that preserves state, by route table and prefix, before the first plugin tier, and answers the missing prefixes. A listing that fails holds nothing | Reuses (D11): the child asks and hands over the answer. This spec adds no question and no listing |
| Election of a replacement route for a client | `recoveryEligibleLocked` (`internal/component/bgp/plugins/rib/rib_recovery.go`); `queueRecovery` (`internal/component/bgp/reactor/relay_recovery.go`) | Chooses the next route after a withdrawal. Refuses every route whose source is down, a retained one included | Extends (D22): a retained route is eligible, and is sent under a write token |
| Best-path order with the stale level | `compareBeforeMED` (`internal/component/bgp/plugins/rib/bestpath.go`), `storage.DepreferenceThreshold` | Level 1 is equal to fresh. Level 2 and above loses to everything below it | Uses as it is (D22) |
| Lease of `bgp-rib` on a received route | `sourceReceiptLease` (`internal/component/bgp/reactor/source_receipt.go`); `sourceLeases` (`internal/component/bgp/plugins/rib`) | `bgp-rib` holds a lease for every route it stores. Retained, the lease lets a replay or a reload send the route after its session ended. A purge revokes it and waits for the writes that are out | Extends (D22): an election sends under the same lease. No second kind of right is added |
| Owed prefixes and the recovery worker | `adjOutOwed`, `recoveryWorker` (`internal/component/bgp/reactor/recovery_owed.go`), `owesWithdrawal` (`session_ownership.go`) | A withdrawal or a contested announcement at a client leaves the prefix owed. One worker per client session asks `bgp-rib` and writes the answer | Extends (D22): one more trigger, the resend of a long-lived stale route, and the decision to retain a source that an election left out |
| Cleanup of a selecting process that ended | `sourceGenerationCleanup` (`internal/component/bgp/reactor/register_source_lease.go`), `RetireSelectedOwner` (`selected_cleanup.go`) | Revokes the leases of the ended process and withdraws the outputs it selected. A copy that an election sent has no selection, so it stays at the client | Extends (D22): also withdraws the routes of ended sessions that were retained under its leases |
| Late projection of a recovery write | `projectRecoveryWriteLocked` (`internal/component/bgp/plugins/rib/rib_sent_lifecycle.go`) | Queues the removal that a purge could not send, because the client's copy was not recorded yet | Extends (D22): also when the route became long-lived stale in between |
| Export rules for long-lived stale routes | `llgr-egress` and the child's D21 record (`internal/component/bgp/plugins/gr`) | Mark, withhold, or send with NO_EXPORT and LOCAL_PREF 0. The election passes the stale level and tries the next route after a refusal | Uses as it is (D22) |
| Retained routes in a policy reload | `offersRetained`, `leavesRetained` (`internal/component/bgp/reactor/session_ownership.go`) | Keep a retained route away from an election | Replaces (D22) wherever an electing process receives the source. Stays where none does |
| Slots of a PATHS-LIMIT client | `pathsLimitHeldState`, `planPathsLimitElection` (`internal/component/bgp/reactor/session_paths_limit_elect.go`) | A path of an ended source keeps its slot, and no election moves it | Extends (D22): with a retained lease it is ranked like the others |
| Whole-family resend at the start of the long-lived period | `readvertiseLLGR` (`internal/component/bgp/plugins/gr/gr_consecutive.go`) | Asks `bgp-rib` for the whole family after the stale mark already sent the changed routes | Extends (D23): asks only for the neighbors that the mark does not reach |
| Delivery of a session's start and end to the plugins | `deliverPeerState` (`internal/component/bgp/server/events.go`); `PeerUpReceipt` in `plugin.PeerInfo` (`internal/component/plugin/types_bgp.go`) | Delivers to one process after another and waits for each. At a start, `PeerUpReceipt` reports to the reactor. At an end the reactor learns nothing of a refusal, a failure or a timeout | Extends (D22): the `down` event carries a recorder of the same kind, for those three cases |
| Delivery of a received End-of-RIB | `onEORReceived` (`internal/component/bgp/server/events.go`); `handleEOREvent` (`internal/component/bgp/plugins/gr/gr.go`) | The worker that delivers the session's events waits until every plugin has handled it, the cleanup of `bgp-gr` included | Extends (D24): that worker does not wait. Not designed yet |
| Retired journal fixes already in HEAD | `gr_state.go::onSessionDownPlan` (LLGR-only family retention; `RFC9494-4.2-1`/`4.2-2` `enforced`); `internal/component/bgp/format/decode.go::formatCapability` (`buf[2:]` header strip); `gr_capability.go::parseGRCapValue` (GR family tuples; `RFC4724-4-4` `enforced`); `adj_rib_in/rib_validation_config_test.go::TestLateReflectorClaimsExistingReplayOwner` (`NewBridgedConn`); `rib_source_mutation.go::retainPhysicalStateLocked` (`peerMeta` retention + `dispatchSourceAnswer`) | Each defect recorded in the earlier owned journal rows is already fixed in HEAD source | Does not apply for code; journal rows stay listed in `## Owned journal rows` and are verified and marked `fixed:` during closure Commit A |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a help string or a completion table elsewhere" | agrees | A forwarding plane declares the families it keeps in its own registration, so no BGP package names a plane or its families (D16) |
| `docs/architecture/api/architecture.md` | RIB Ownership | anchored to `reactor_api_forward.go` | "The engine is a minimal BGP speaker." | agrees | Stale routes and their timers stay in `bgp-gr` and `bgp-rib` (D17, D18, D19). The engine refuses an early BoRR and sets the bits of its own OPEN (D12, D16) |
| `docs/guide/graceful-restart.md` | Peer Restarts | `// Design:` of `gr/gr_filter.go`, `rib/rib_source_commands.go` | "The GR plugin uses the internal `request bgp rib source` commands, always with `owner <original-owner> connection <original-connection>` before the operation's arguments." | agrees | D18 sends the existing source `mark-stale` once more at the return, with the same grammar and the original owner and connection |
| `docs/guide/graceful-restart.md` | Fail-Safe | `// Design:` of `gr/gr_filter.go`; modified by this spec | "The timer keeps running after the peer reconnects" | departs | D18: the return moves the deadline of that timer to `end-of-rib-wait` plus 5 seconds, counted from the return. The page says what the code does today and records no decision of Thomas. This spec updates it |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | `// Design:` of `rib/rib_commands_community.go`; modified by this spec | "keeps its own Restart Time plus five seconds." | departs | D18: this stays true until the session is back. From the return the family keeps its stale routes for `end-of-rib-wait` plus 5 seconds. This spec updates the page |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | `// Design:` of `rib/rib_query_retained.go`; modified by this spec | "retention or an operator purges the last stale path, even with no Adj-RIB-In." | departs | D19: an operator's purge ends only a cycle that an operator opened. The page describes the code and records no decision of Thomas here. This spec updates it |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | `// Design:` of `internal/component/bgp/retention/ended.go`; modified by this spec | "The engine runs `request bgp rib purge-stale` for the address." | departs | D19: the engine runs the hidden `request bgp rib purge-retained`, which also ends the cycle. The page describes the code. This spec updates it |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | BGP is an essential service, so the row of 2026-11-29 below takes it out of this rule. This spec adds no refusal at the start beyond the ranges of its two leaves, which the schema checks |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | This spec introduces no kernel/VPP backend mismatch |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`, both carrying keyed `list family` (`restart-time` inside `short-lived`; mandatory `stale-time` per family inside `long-lived`), with legacy `long-lived-stale-time`, top-level `restart-time`, and `family { name [...] }` removed" | agrees | `max-stale-time` (D17) stands beside `stale-time` in the family entry of `long-lived`. `end-of-rib-wait` (D18) stands beside the two containers, because it limits the routes of a neighbor whichever of them the operator writes, and it brings back none of the removed statements. A peer with `long-lived` alone still sends code 64 as `0000`, which this decision rests on: the guide gains the cost of that form and the form that avoids it (D16) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | This spec adds no selector words. The one new path, the hidden `request bgp rib purge-retained` (D19), names an action and takes the peer, as `purge-stale` does |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer." | agrees | This spec adds or modifies no pipe operation or override |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | D16 only gives the marker a later expiry. It is reserved and published at the same points as today, and a failure is reported as today. A peer whose only time is a Long-Lived Stale Time now needs a marker too, so storage is reserved for it in the same way |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Touches no command output layout |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Touches no `show bgp` view or pipe declaration |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | Registers no view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | Changes the grammar of no existing command; `clear bgp rib out` takes the words it takes today. The hidden `purge-retained` (D19) declares its one argument, the peer |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | Adds no `\| limit` key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | Touches no `\| limit family` key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | Registers no view. `purge-retained` (D19) is an action under `request bgp rib` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | Renames no command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | The one new child command, `purge-retained` (D19), stands under `request bgp rib`, where no configured object is named |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form" | agrees | Touches no word typed after a RIB command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | Changes no `\| limit` or `\| where` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | Touches no peer view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | Changes no peer row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Changes no summary |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | Changes no state cell |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | Changes no history row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "every displayed CLI table heading is plain English" | agrees | The postponed families in the answer of `clear bgp rib out` (D12) get a lowercase, hyphenated, plain English key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "the default key is `name`" | agrees | Touches no peer selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | Touches no peer selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | Touches no peer selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | Touches no peer selector |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Touches no peer-definition reporting |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Changes no re-establishment rule. A changed `max-stale-time` applies the next time the session goes down (AC-13) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no `locrib`, `sysrib` or MPLS path; D7, which does, is the child's |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no gNMI listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Adds no RIB or distribution setting on a peer; the two new leaves limit how long stale routes stay (D17, D18) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Touches no plugin boot-failure policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Adds no process grant |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Refuses no route and adds no refusal class. A postponed answer (D12) is sent whole later |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The tests assert the order of BoRR, routes and EoRR (AC-14), never an order between prefixes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Touches no next-hop resolution |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no ExaBGP api-flow scenario; the graceful-restart scenarios have their own checkers |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN helper scenario |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | Touches no condition-flip rebuild. An answer that D12 keeps is dropped with its session (AC-14 (f)) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | This spec adds no new engine operation; the existing request for a refresh marker gains a named refusal (D12) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | D22 reads how each delivery of a session's end finished, and changes no queue, no order and no delivery. D24 is to give the End-of-RIB events of a session a queue of their own, and has no design yet. That design must keep two things: no event is lost, and every End-of-RIB of a session is handled before the end of that session |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | Changes no install path and no package layout |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Changes neither the launcher nor the choice of a version |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Changes no service unit |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | Installs and removes no version |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | Adds and renames no version command |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | Adds no installer and no release artifact |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | Needs no new privilege. The recorder of D22 stays in the engine's memory |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Ships no VPP file |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Loads no kernel module and changes no pre-step of the service |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | Adds no `limit` key and changes no completion. The hidden `request bgp rib purge-retained` (D19) has no such key |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "claims every discovered device by default, including the ones another program owns" | agrees | Touches no `ze init` and no device discovery |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "takes only an explicit answer" | agrees | Asks the operator nothing and changes no prompt |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "MTU, MAC address, and interface/IP migration are declarative through configuration editing and" | agrees | Adds no interface command and no interface RPC |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | Changes no listener and no credential check |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Touches no fleet device and no alarm timer. The timers here belong to BGP sessions |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an explicit disposition" | agrees | Touches no policy route rule |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | This spec does not touch FlowSpec MP_REACH next-hop emission or `flowspec-redirect-next-hop` |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | `bgp-graceful-restart-frr` and the four `bgp-gr-*` scenarios require no unrelated kernel capability |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode, never its run loop" | agrees | The families a plane keeps (D16) are a plain value of its registration, readable without a run loop |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Adds two leaves, `max-stale-time` (D17) and `end-of-rib-wait` (D18), and changes no printer. The existing one prints them as it prints every leaf |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no grouped list and no printer form |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Adds no validation hint |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Touches no list keying, parser refusal or `inactive:` handling |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | `max-stale-time` (D17) and `end-of-rib-wait` (D18) change `bgp-gr`'s own module, so its hash changes and the schema is compiled again |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | Puts no generated YANG file into Git |
| `standards/rfc/short/rfc9494.md` | Compliance Checklist | governing standard of `internal/component/bgp/plugins/gr` | "[RFC9494-4.2-12] [MAY] The value of a Long-Lived Stale Time in the capability received from a neighbor MAY be reduced by local configuration." | agrees | D17 reduces the received value to `max-stale-time` |
| `standards/rfc/short/rfc7313.md` | Compliance Checklist | governing standard of `internal/component/bgp/reactor` and `internal/component/bgp/plugins/rib` | "[RFC7313-4-6] [MUST NOT] For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor." | agrees | D12 postpones the whole answer to a refresh, not its BoRR alone |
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
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | The one new command, the hidden `request bgp rib purge-retained <peer>` (D19), has no subcommand beside its peer value |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | Adds no top-level block. The two new leaves stand under a BGP peer or group |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly" | agrees | Registers no environment setting |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks" | agrees | The two new leaves stand in the BGP configuration, and none is under `environment` |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "When two overlapping environment keys are set for the same setting" | agrees | Registers no environment key |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | Changes no choice of the configuration file |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Touches no syslog destination |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under" | agrees | Adds log lines and no logging setting or subsystem name |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "supports multiple syslog hosts" | agrees | Touches no syslog destination |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "are separate programs, and `le` contains no tool that loads Ze" | agrees | The interop checkers this spec adds read what FRR, BIRD and Ze print, and load no part of Ze. The `.ci` tests start a built `ze` |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "hands the building of an appliance image to" | agrees | Builds no image |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | Changes no process model. `bgp-gr` holds the two new leaves where it holds `restart-time` today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | Touches no policy route |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "When startup refuses the configuration text itself" | agrees | Adds no start path. The schema refuses a `max-stale-time` or an `end-of-rib-wait` outside its range, as it refuses every such value |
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
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | Changes no community on any advertisement. The LLGR egress child finishes this decision |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | Changes no community on any advertisement. The LLGR egress child finishes this decision |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | D22 and D23 change when and how often a stale route is sent, never which neighbor may hold one. The LLGR egress child delivers this decision |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Touches no interface command, shell or CLI |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | Adds and reshapes no operational subject |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Server-side indexed narrowing uses" | agrees | Adds no pipe and no path-baked `status`, `summary`, `brief` or `detail` subcommand |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Ze uses horizontal columns when they fit and switches to transposed layout" | agrees | Changes no renderer and no structured payload |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Adds no answer keyed by identity and touches no decoration pipe |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` holds the configured peer name" | agrees | Touches no peer-row command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | Changes no route row |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "an OTC Attribute a route already carries is never rewritten or stripped" | agrees | Touches no path attribute |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | `max-stale-time` (D17) and `end-of-rib-wait` (D18) belong to graceful restart, so `bgp-gr`'s own module defines them |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Touches no BFD leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | Touches no BFD client grammar |
| `docs/architecture/storage-backends.md` | Facts | fact the design rests on (D11) | "Linux exposes `/proc/sys/kernel/random/boot_id`, a read-only random string the running kernel generates once, so a value that differs from a recorded one shows the kernel has booted again since the record was written." | agrees | The Forwarding State bit is set only when the child's record carries the running kernel's boot identity |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (AC-8) | "FRR 10.7.1's hard `clear bgp <neighbor>` sends an Established neighbour NOTIFICATION Cease subcode Administrative Reset, which becomes a Hard Reset only when the RFC 8538 N bit was exchanged in both directions." | agrees | Ze advertises no N bit (`gr_capability.go` builds none), so FRR's `clear bgp` sends Cease/Administrative Reset, the NOTIFICATION RFC 4724 Section 4 says ends graceful restart, and the scenario's NOTIFICATION phase expects the flush |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16, C-2) | "FRR 10.7.1 lists address families in the Graceful Restart capability only for a neighbor in restart mode (`bgp graceful-restart`). It sets their Forwarding State bit in an OPEN when both of these hold: its restart window is open, and `bgpd` was started with `-K` or holds `bgp graceful-restart preserve-fw-state`. The window is open while its startup timer runs, which is 120 seconds from the creation of the BGP instance whatever `restart-time` says, or while a start with `-K` is not complete. `debug bgp graceful-restart` logs each bit it sends as `... F-bit SET for IPv4 Unicast`." | agrees | C-2 compares Ze's rule for code 64 with it, and the interop checker reads this log line for the bits FRR sends |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16, C-2) | "FRR 10.7.1 sets the Forwarding State bit of the LLGR capability (code 71) for every active family, always. BIRD 3.4.1 sets it, as it sets the bit of code 64, for each channel with full restart enabled and only while it recovers from a start with `-R`. Neither asks the kernel before it sets either bit." | agrees | Ze gives code 71 the answer of code 64, as BIRD does, and differs from FRR. Ze also asks the kernel, which neither does. That is C-2 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16) | "When a restarted neighbor is back, FRR 10.7.1 and BIRD 3.4.1 judge its preserved forwarding from code 64 alone, for the long-lived families too. A family that code 64 does not list, or lists with the Forwarding State bit clear, loses its stale routes at once." | agrees | The bit of code 71 alone keeps nothing in FRR or BIRD. So the guide shows `short-lived { restart-time 0; }` beside `long-lived`, and an interop scenario proves it |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D18, C-3) | "As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time, and no timer was found that ends the stale routes once the session is back." | agrees | D18 gives Ze a limit after the return too, counted from the return. That is C-3 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (C-3) | "BIRD 3.4.1 waits up to 240 seconds by default after a restart (`graceful restart wait`), with one timer for the whole daemon, and only when it was started with `-R`. It holds its exports and not its selection. A configured peer that never comes up holds the whole wait." | agrees | The default of `end-of-rib-wait` must be longer than these 240 seconds, or Ze drops a restarted BIRD's routes before BIRD advertises again |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D17, C-1) | "FRR 10.7.1 cuts a received long-lived stale time to its own `bgp long-lived-graceful-restart stale-time`, one value per BGP instance, which it also advertises. The default is 0, so by default it keeps no route past the Restart Time. BIRD 3.4.1 cuts it to `max long lived stale time`, which is set apart from the time it advertises and has no limit by default." | agrees | D17 has a separate limit, as BIRD does. Its default is C-1 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D12) | "A ROUTE-REFRESH from a neighbor with enhanced route refresh, received before the End-of-RIB is sent: FRR 10.7.1 remembers it and sends BoRR and the whole table after its End-of-RIB; BIRD 3.4.1 drops it, and the neighbor still gets the initial table. From a neighbor without enhanced route refresh, both send the table again at once." | agrees | Ze postpones, as FRR does. A session without enhanced route refresh is unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Touches no restore of filter records; a restore matters here only as one way the next start's `flush-on-stop` can differ from the stop's, and AC-11 answers it from the record, not from the restored configuration |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Hold affected BGP evaluations while the firewall switches the complete rules and sets" | agrees | Changes no live restore staging |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "A backup never arms another router" | agrees | D11 reads only what the child's record, kept beside the marker and bound to this database and kernel boot, hands back; a backup or another router's restore gets no record and therefore no Forwarding State bit |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | D11 reads the child's answer and touches no kernel route. The child compares by route table and prefix, never by next hop, so a route that takeover moved to its backup next hop still answers for its prefix |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer" | agrees | D11 adds no metric and no event from `fib-kernel` back to a protocol: its outcome is a log line |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | anchored to `session_ownership.go` | "A retained route is never left to an election, because an election ranks routes of live sessions only." | departs | D22 removes the reason: an election ranks retained routes. The page keeps the rule for a source that no electing process receives. It describes the code and records no decision of Thomas |
| `docs/architecture/plugin/rib-storage-design.md` | Source-DOWN replacement and sent ordering | `// Design:` of `rib_recovery.go` | "The RIB skips every candidate of an excluded source, the destination's own candidates and those of down peers" | departs | D22: a down peer whose routes are retained is not skipped. The other two rules stay |
| `docs/architecture/update-building.md` | Shared ownership admission | anchored to `session_paths_limit_elect.go` | "graceful restart retains is pinned and keeps its slot" | departs | D22: ranked while the electing process holds the retained lease |
| `docs/guide/add-path.md` | Best paths under the peer's limit | `// Design:` of `session_paths_limit_elect.go` | "Nothing: it keeps its slot." | departs | D22, as the row above |
| `docs/architecture/api/process-protocol.md` | Current selection validation | `// Design:` of `source_receipt.go` | "The deciding plugin owns retention and MUST revoke its lease on expiry, purge or removal." | agrees | D22 takes tokens of that lease and never extends it |
| `docs/architecture/api/process-protocol.md` | Original source leases | anchored to `register_source_lease.go` | "It revokes and joins original-source writes before retiring that incarnation's current selected output through the server's own reactor." | departs | D22: the cleanup of the process that answers elections also withdraws the routes retained under its leases |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- D11 and D16: a BGP start with an unexpired grant, which builds code 64 and code 71 of every OPEN Ze sends while its deferral runs; and the stop before it, which gives the grant its expiry.
- D12: a refresh request, or one of the three commands, for a family whose End-of-RIB Ze has not sent.
- D17: the loss of a session whose peer sent a Long-Lived Stale Time.
- D18: the return of a session whose stale routes Ze keeps.
- D19: `request bgp rib purge-stale` typed by an operator, and the engine's purge when a peer loses its import policy or a dynamic peer changes its AS.
- D22: a withdrawal, a worse announcement or the end of a session at a source whose route a client holds; the end of a retention; the start of the long-lived period for the route a client holds; the decision to retain a source that an election left out; and the end of the `bgp-rib` process.

### Transformation Path

Steps 1 to 4 and 11 are the LLGR egress child's. The other steps keep their numbers.

5. **D11 (Forwarding State bit):**
   - The child's start hook runs before the first plugin tier. It consumes the marker and hands the reactor three things: the consumed grant, the record-valid fact, and the recorded prefixes that the forwarding plane lost, each with its route table and family (child Data Flow step 4, AC-9). `bgp update-delay max-delay` and `flush-on-stop` never change the fact.
   - The reactor applies "The rule for F" of the Task for each family of code 64 and code 71 when it builds an OPEN. R is applied as the child's D14 and D15 say.
   - Without a valid record F is clear for every family: a kernel boot since the stop, a stop that flushed the kernel, a record that failed to write, a damaged or foreign record. With a valid record, a missing prefix clears its own family. A kernel that cannot be listed makes every recorded prefix missing. RFC 4724 Section 4.2 then tells the helper: "the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family". The log says at Info which condition cleared F, for which family, and for a missing prefix names the first one and the count.
6. **D16 (families, both capabilities, and the window):**
   - A plane that preserves state declares its families in its registration. A plane without a declaration keeps none.
   - `bgp-gr` writes code 71 with F clear. The reactor sets it with the bits of code 64, for an internal and a forked `bgp-gr` alike, because it edits the accepted capability.
   - At the stop the expiry is computed from both capabilities of every declared peer: for each family the Restart Time (zero when code 64 does not list the family) plus the Long-Lived Stale Time (zero when code 71 does not list it). The largest sum is the window. Storage for the marker is reserved whenever this sum is above zero, so a peer with `long-lived` alone now has a grant and, through the child, a record.
7. **D12 (refresh before End-of-RIB):** the refusal gets a name in the plugin RPC. Each answerer keeps the family for that session, asks again once a second, and sends BoRR, routes and EoRR when the BoRR is accepted. The end of the session drops what was kept.
8. **D17 (limit on the peer's stale time):** when the session goes down, `bgp-gr` takes the smaller of the received time and `max-stale-time` for each family, and logs a value it lowered. The rest of the long-lived period reads that one value.
9. **D18 (stale routes after the return):**
   - The session returns within the Restart Time. `bgp-gr` first applies today's rules for the families the new capability drops. For the families that stay in their Restart Time period it starts the `end-of-rib-wait` timer and sends the RIB one source `mark-stale` per family, with the original connection and this length. The RIB finds only routes that are still stale, so a route the peer already sent again stays fresh. It moves its own deadline to that length plus 5 seconds.
   - End-of-RIB for a family removes its remaining stale routes, as today. The timer stops with the last family.
   - When the timer ends, the remaining families take the same path as an End-of-RIB.
   - When the session is lost again, the timer stops before the new loss is handled. The new loss sets the deadlines, as today.
10. **D19 (purge by hand):**
   - The operator's `purge-stale` removes the stale routes and withdraws their copies, as today. `bgp-rib` then deletes the cycle only when no source connection owns it. A cycle of `bgp-gr` keeps its connection, its earlier connections and its safety timer.
   - The next source commands of `bgp-gr` find the cycle. They mark or remove zero routes, and `release-routes` ends the cycle.
   - The engine announces the end of the retention, waits for `bgp-gr`, and sends `purge-retained`. `bgp-rib` removes the stale routes and deletes the cycle.
13. **D22 (retained routes in an election):**
   - The final writer of the client leaves the prefix owed, in place of a bare withdrawal or of the resend of a long-lived stale route. The client's recovery worker asks `bgp-rib`.
   - `bgp-rib` answers every eligible route in best-path order, retained ones included, each with its receipt and stale level.
   - For each route in turn: a live source is sent as today. A source whose session ended needs a retained lease and a closed receipt that records that every delivery of the end completed. While its receipt is open the round passes over it and notes the prefix on that receipt, also when the client already holds that source's route. Once the receipt is closed, a route that lacks one of these is passed over for the next one, also when the client holds it. For a client with a PATHS-LIMIT the round excludes that session once and asks again.
   - The `down` event of the ended session carries a recorder. `deliverPeerState` calls it once, after the last delivery, when every process handled the event without an error. The record is on the receipt before the receipt closes.
   - When the receipt closes, the noted prefixes are owed again. The notes are dropped only when no process answers elections or the whole daemon stops.
   - The export chain judges the route with its stale level. A refusal moves on to the next route, and the last refusal ends in the withdrawal.
   - The round takes the token when the client's writer admits it, and gives it back once the bytes are flushed or the round ends otherwise.
   - `bgp-rib` records the sent copy. When the route was purged or became long-lived stale in between, it queues the removal, and the prefix is elected again.
   - When `bgp-rib` ends, the step that revokes its leases also returns the sessions that were retained, and the cleanup withdraws the routes of those sessions from every client.
14. **D24 (End-of-RIB during an election):** the four waits are under "Scope added on 2026-12-28 (D24)". The new path is not designed yet.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/component/bgp/server` ↔ `reactor`, whether every delivery of a session's end completed (D22) | The recorder in the `plugin.PeerInfo` of the `down` event, in process and in the engine only. No plugin sees it, internal or forked | No |
| Child's start hook ↔ `reactor` | The consumed grant, the record-valid fact and the missing prefixes, handed in process before the reactor is built (child Data Flow step 4, AC-9) | No |
| `reactor` ↔ the FIB plugin's registration (D16) | The families a plane declares, read from the registry in process, as `ForwardingStatePreserved` is today. `fib-kernel` runs in the daemon only | No |
| `bgp-gr` (internal or forked) ↔ `bgp-rib` at the return (D18) | The source `mark-stale` command that exists, one per family, over the bus | No |
| `reactor` ↔ `bgp-rib` (internal or forked), a refused BoRR (D12) | A named refusal in the plugin RPC | No |
| `bgp-rib` (internal or forked) ↔ the peer-group reset command (D12) | The result `postponed` with its reason, in the answer that carries `replayed` today | No |
| `reactor` ↔ `bgp-rib` (internal or forked), the engine's purge (D19) | The hidden command `request bgp rib purge-retained`, sent where `purge-stale` is sent today | No |
| `reactor` ↔ `bgp-rib` (internal or forked), an election (D22) | The recovery request and answer that exist, unchanged: in process, or `request bgp rib recovery` over the bus. The write token stays in the engine | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/bgp/` for `SetFBit`, `ForwardingPreserved` and `SetForwardingPreserved` (positive control: `SetRBit` beside them), and read the writer and the reader of every other wire below in source, as each row says. No BGP wire message format and no grammar of an existing CLI command changes. The YANG schema gains two configuration leaves, `max-stale-time` (D17) and `end-of-rib-wait` (D18), and one hidden command, `request bgp rib purge-retained` (D19). One plugin RPC answer gains a named refusal, and the answer of a bound replay gains one result (D12).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Plugin RPC that asks for a refresh marker, answer "End-of-RIB not sent yet" | writer | The engine's answer to the marker request, from `checkBoRRAllowedHeld` (`internal/component/bgp/reactor/selected_refresh_eor.go`) | Today the refusal reaches a plugin as an unnamed error | Change (D12): the refusal gets a name in `pkg/plugin/rpc`, beside the one for an ended session. Every other answer is unchanged |
| Plugin RPC that asks for a refresh marker, answer "End-of-RIB not sent yet" | reader | `RIBManager.replayLegacyRefresh`, `RIBManager.resendFamiliesBracketed` and `RIBManager.resendExcludedSent` (`internal/component/bgp/plugins/rib`) | The first two test only for an ended session (`isReplaySessionEnded`). The third returns the refusal as a failure | Change (D12): all three keep the family and ask again. A plugin that does not know the name sees a failed request, as today |
| Answer of a bound replay, result `postponed` | writer | `RIBManager.replayBound` (`internal/component/bgp/plugins/rib/rib_bound_replay.go`) | It writes `skipped`, `queued`, `failed` or `replayed` today | Change (D12): `postponed` with the families and the reason |
| Answer of a bound replay, result `postponed` | reader | `internal/component/bgp/plugins/cmd/peer/reset.go` | It knows `replayed`, `requested`, `queued`, `skipped` and `failed`, and turns any other result into "failed: The RIB returned an unknown replay result." | Change (D12): it knows `postponed` and prints the reason. Writer and reader change in one commit, or the operator reads a failure |
| Source `mark-stale` command at the return | writer | `bgp-gr`, at the re-establishment (`internal/component/bgp/plugins/gr`) | Sent today only when a session is lost | Change (D18): also sent at the return. Same words, same grammar |
| Source `mark-stale` command at the return | reader | `markPhysicalSourceCommand` (`internal/component/bgp/plugins/rib`) | Sets the family's deadline to now plus the given time plus `grTimerMargin` | Preserve: the same handler moves the deadline. The recorded time of the loss stays |
| `request bgp rib purge-retained` command | writer | `purgeStalePaths` (`internal/component/bgp/reactor/source_policy_reload.go`) | It sends the operator's `purge-stale` today | Change (D19): sends the hidden command. The repair text for the operator still names `purge-stale` |
| `request bgp rib purge-retained` command | reader | `bgp-rib`, internal or forked, beside `purgeStaleCommand` (`internal/component/bgp/plugins/rib/rib_commands.go`) | No such command today | Change (D19): same removal and same answer as `purge-stale`, and it always deletes the cycle. Writer and reader change in one commit |
| BGP OPEN Long-Lived Graceful Restart capability, F bit per family | writer | `parseLLGRCapValueWithOmissions` (`internal/component/bgp/plugins/gr/gr_llgr.go`) writes the configured value; the reactor edits it when it builds the OPEN | The octet is a constant today | Change (D16): the configured value has F clear, and the reactor sets the bit from the same per-family answer as code 64 |
| BGP OPEN Long-Lived Graceful Restart capability, F bit per family | reader | Every LLGR helper, Ze's own included | RFC 9494 Section 4.2 | Preserve: no reader changes |
| BGP OPEN Graceful Restart capability, Forwarding State bit per family | writer | `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor` via `peer.go::pluginCapabilitySnapshot`, input set at BGP start (`config/loader.go::consumeGRMarker` today, the child's start hook after it lands) | Searched `internal/component/bgp/` for `SetFBit`, `ForwardingPreserved` and `SetForwardingPreserved`: one producer of the bit (`grmarker.SetFBit` in `restartFlagsFor`) and one writer of its input (`consumeGRMarker`); control: `SetRBit` beside it | Change (D11, D16): F follows "The rule for F" for each family. Preserved: the format of the capability, every family list and the Restart Time. R is the child's |
| BGP OPEN Graceful Restart capability, Forwarding State bit per family | reader | Every GR helper (FRR, BIRD, GoBGP, Ze's own `bgp-gr` helper side) | RFC 4724 Section 4.2: with F clear "the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family" | Preserve: no reader changes; a helper flushes stale routes it would otherwise keep forwarding on, which is the RFC's answer when Ze holds no forwarding state |

### Integration Points
- D11: the grant, the record-valid fact and the missing prefixes, which the child's start hook hands the reactor (child Data Flow step 4, AC-9, AC-10, AC-16). `peer.go::pluginCapabilitySnapshot` reads them, and `peer_gr_flags.go::restartFlagsFor` applies them per family
- D16: the family declaration in `registry.Registration`, beside `PreservesForwardingState`; `grmarker.RestartWindow`, which also reads code 71
- D12: the named refusal in `pkg/plugin/rpc`, and the result `postponed` between `bgp-rib` and the peer-group reset command
- D17 and D18: `max-stale-time` and `end-of-rib-wait` in the YANG module of `bgp-gr`, and the source `mark-stale` command at the return
- D19: `purgeStaleCommand` and the hidden `purge-retained` beside it in `bgp-rib`, and `purgeStalePaths` in the reactor, which sends the hidden command
- D22: `recoveryEligibleLocked` and `projectRecoveryWriteLocked` in `bgp-rib`; `queueRecovery`, the admission of a round, the forward worker, the final writer and `pathsLimitHeldState` in the reactor; the closing of a source receipt with a retained lease, which marks the noted prefixes owed again; the recorder on the `down` event, which `OnPeerClosed` sets and `deliverPeerState` calls; and the cleanup of an ended process (`sourceGenerationCleanup`), which works from the retained sessions that the revocation returns
- D24: `onEORReceived` in `internal/component/bgp/server` and `handleEOREvent` in `bgp-gr`. Its design names the rest
- `internal/le/interoplab/bgp/` checker registration for `bgp-graceful-restart-frr`, `bgp-gr-restart-bits-frr`, `bgp-gr-restart-bits-bird`, `bgp-gr-helper-timers-frr` and `bgp-gr-helper-timers-bird`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes (design) | `bgp-gr` moves the deadline of `bgp-rib` through the source `mark-stale` command that exists (D18), and a postponed answer still passes `checkBoRRAllowedHeld` (D12) |
| No unintended coupling (components stay isolated) | Yes (design) | `bgp-gr` and `bgp-rib` meet over the bus alone, and a refusal crosses the plugin RPC by name (D12) |
| No duplicated functionality (extends existing, does not recreate) | Yes (design) | Reuses the retry of `selectedDispatch.refreshStep` (D12), the child's record and its question to the plane (D11), and the removal of `purgeStaleCommand` (D19). D22 reuses the retained lease, the owed prefixes and the export chain, and adds no second election |
| Zero-copy preserved where applicable (refs, not copies) | Yes (design) | D22 changes no copy: a retained winner is rebuilt from the bytes `bgp-rib` answers, as every election winner is |
| Registration over hardcoding, outbound | Yes (design) | `fib-kernel` declares its families in its own registration (D16); the two leaves stand in `bgp-gr`'s own YANG module (D17, D18) |
| Registration over hardcoding, inbound | Yes (design) | The reactor reads the declared families from the registry, so a second plane needs no edit in BGP (D16) |
| Forwarding State bit from evidence, not prediction (D11) | Yes (design) | F needs the record, the kernel's own answer and a declared family ("The rule for F"). The child hands the evidence to the reactor in process, before any plugin runs. The families come from a registration, so no BGP package names `fib-kernel` or its families |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-6 | The child's start hook hands the reactor the consumed grant, the record-valid fact and the missing prefixes with their families, whatever `max-delay` and `flush-on-stop` say, and the child writes a record at every stop that opens a retention window and preserves forwarding, header-only when no BGP best exists | Child Data Flow steps 1 and 4, AC-9, AC-10 and AC-16 | AC-11 needs a second channel from the record to the reactor, or a stop with no BGP best clears F | Read against the child's text of 2026-12-22; the child's own tests prove the implementation | validated (design) |
| A-9 | Every prefix the record names had a route of Ze in the kernel at the stop | Child Data Flow step 1 and AC-16 (a): a best that `sysrib` left unprogrammed is not recorded | A prefix the kernel refused reads as lost and clears F for its family: correct, because it was not forwarded either | The child's AC-16 tests | unvalidated |
| A-10 | A source `mark-stale` sent at the return, on the original connection, finds only the routes that are still stale and keeps the recorded time of the loss | Read in `markPhysicalSourceCommand` (`internal/component/bgp/plugins/rib`) | A route the peer already sent again would be marked stale once more, and End-of-RIB would remove it | `TestReturnMovesStaleDeadlineOfStaleRoutesOnly` | unvalidated |
| A-16 | `bgp-rib` holds a lease on every route it stores, and `bgp-gr`'s retention is recorded on that lease by the retain step, before `bgp-rib` handles the end of the session and before the receipt of the ended session closes (D22) | Read in `sourceLeases` and `rib_source_lease.go` of `bgp-rib`, and in `liveSourceReceipt.close` | A retained route has no token, and the client gets the withdrawal it gets today | `TestElectionDoesNotWaitForRetentionDecision`, `gr-election-keeps-retained-route` and its forked form | unvalidated |
| A-17 | No plugin waits for a prefix that the decision to retain marks owed again (D22) | Read in the round, which waits for two things: the receive cut of every source (`drainRecoverySources`), and the events `bgp-rib` still has to apply (`DrainEventsApplied`). Neither waits for a noted prefix. `recoverNLRIBatch` waits only for its own records. Also read in `lease.retain` and `liveSourceReceipt.close`, which take one lock and return at once | `bgp-gr`'s cleanup and an election would wait for each other for up to 30 seconds, and the purge would not be sent | `TestElectionDoesNotWaitForRetentionDecision`, `TestGRCleanupWithDepartureInProgress` and `gr-election-during-cleanup` | unvalidated |
| A-18 | The child's D21 record in `llgr-egress` names a source before any route is judged after its long-lived period started (D22) | The child's D21 | A copy could stay unmarked. The check at the late projection is the second line | `TestElectionCrossingLongLivedStart` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-8 | F is cleared on a start that did keep the kernel routes, because the record failed to write or was damaged | Helpers flush Ze's routes at reconnect (RFC 4724 Section 4.2) | Fail-closed by design: RFC 4724 allows F only where preservation is known, and the failure is already reported under `doctor-bgp-gr-marker` by the child |
| R-9 | Between the stop and the start, on the same kernel boot, another program removes Ze's protocol-250 routes (`ip route flush proto 250`, a network manager that removes foreign routes, a route deleted by hand), and the record still reads valid (the child's R-11) | AC-11 case (g) | The child finds the missing prefix and F is clear for its family (D11). A removal after the hook ran is a change to forwarding after the restart, which the bit does not report |
| R-10 | The kernel cannot be listed at the hook | The hook's log line names the failure | Every recorded prefix counts as missing, so F is clear for each family with one; `fib-kernel`'s own `startupSweep` reports a failing dump under `doctor-fib-sweep-incomplete` moments later |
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
| R-34 | A note is lost, or is acted on twice, and a client stays without a route Ze retains (D22) | `TestElectionDoesNotWaitForRetentionDecision`, with the decision placed before, between and after the steps | The exclusion, the test of the lease and the note are one step. A lost note leaves the client as it is today |
| R-35 | The start of the long-lived period owes many prefixes at once at a client (D22) | The time to empty the owed set | The worker already takes them in bounded chunks, and the client is sent one UPDATE per changed prefix, as the resend does today. An answer equal to what the client holds writes nothing |
| R-36 | The receipt store is read while the client's locks are held (D22) | A deadlock in the race tests | The store's lock is taken last and never held over a wait, as `adjOutWrite.allow` does today. The notes are acted on after it is released |
| R-37 | The end of `bgp-rib` withdraws every retained route from the clients, also where a live source offers the prefix, until that source's route arrives again (D22) | The client's withdrawal after a `bgp-rib` stop | Without it a route of a neighbor that never returns would stay for ever, which RFC 4724 Section 4.2 forbids |
| R-38 | A forked `bgp-gr` exceeds the delivery timeout during the end of a session. The receipt closes with the lease retained and the marks unfinished, and an election sends a route unmarked or one with NO_LLGR (D22) | `gr-election-during-cleanup-forked`, its timeout case | The receipt records that every delivery of the session's end completed, through the recorder the `down` event carries (design part 4). A refused, failed or timed-out delivery, a panic or a skipped announcement leaves no record, and that session then counts as not retained for elections. An election passes over its routes, also at a client that holds one. The same goroutine announces the end and closes the receipt, so the record comes first |
| R-40 | A's session ends while `bgp-rib` ends or after it, and a client keeps a route that nothing can remove (D22) | `TestSessionEndRacesEndOfRIB`, `TestRefusedRetainPublishesEmptyVerdict` | The revocation returns the retained sessions in one step, and a refused `retain-routes` makes the end an ordinary departure |
| R-41 | The cleanup after an End-of-RIB and an election wait for each other, until the cleanup gives up after 30 seconds and `purge-stale` is not sent (D24). The additional elections of D22 make it somewhat more likely | After an End-of-RIB, a cleanup of `bgp-gr` reaches its time limit | It was found by reading and not reproduced. Phase 5j removes it. Until then the time limit ends the wait, and `bgp-rib`'s safety timer removes the stale routes |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A refresh that is never answered (D12); or a helper that forwards to routes Ze lost (D11, D16); or stale routes dropped too early or kept too long (D17, D18); or a retention that is over and still listed in `gr-state` (D19); or a client that keeps a route Ze no longer retains (D22); or a neighbor that misses a stale route at the start of the long-lived period (D23) |
| How is it reverted? | Single commit revert per phase; no persistent state migration. After a revert of D17 or D18 a configuration that writes `max-stale-time` or `end-of-rib-wait` is refused until the line is removed |
| Who else touches this path? | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` (split child owning D7, D13, D14 and D15: the marker, the start hook and the Restart State bit; D11 and D16 land after it); `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-2-llgr-egress.md` (split child that does not depend on this spec; D22 and D23 here land after it, because they change code it writes. It edits the same `gr`, `rib`, `reactor` and `interoplab` directories, and its D9 makes the source `mark-stale` that D18 sends reach pending-desired rows); `plan/post-release/features/spec-gr-advanced.md` (RFC 8538 N bit on top of landed D1; its AC-7 and Q-1 lose the half that D18 takes) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A peer sends ROUTE-REFRESH before Ze sent its End-of-RIB for the family (D12) | → | marker request refused by name -> family kept -> BoRR, routes, EoRR after the End-of-RIB | `test/plugin/refresh-before-end-of-rib.ci` |
| A peer asks for a long stale time and is lost, with `max-stale-time` set (D17) | → | `enterLLGRLocked` arms the smaller value -> stale routes purged | `test/plugin/llgr-received-stale-time-limit.ci` |
| `request restart` of a session with unicast, FlowSpec and EVPN (D16) | → | the plane's declared families -> F bit in code 64 and code 71 | `test/plugin/gr-restart-forwarding-bit-per-family.ci` |
| A peer returns within its Restart Time and sends its End-of-RIB later than the Restart Time plus 5 seconds after the loss (D18) | → | `bgp-gr` re-establishment -> `end-of-rib-wait` timer and source `mark-stale` -> `bgp-rib` deadline | `test/plugin/gr-helper-keeps-stale-after-return.ci` and `test/plugin/gr-helper-keeps-stale-after-return-forked.ci` |
| An operator runs `request bgp rib purge-stale` for a peer in graceful restart, and the peer returns (D19) | → | `purgeStaleCommand` keeps the cycle -> source `purge-stale` and `release-routes` of `bgp-gr` are answered | `test/plugin/gr-manual-purge-before-end-of-rib.ci` |
| Real peer daemons (FRR 10.7.1 and BIRD 3.4.1) for D12, D16, D17 and D18 | → | see the Interop Tests table | `test/interop/scenarios/bgp-gr-restart-bits-frr/`, `test/interop/scenarios/bgp-gr-restart-bits-bird/`, `test/interop/scenarios/bgp-gr-helper-timers-frr/`, `test/interop/scenarios/bgp-gr-helper-timers-bird/` |
| `request restart` of a daemon with `fib kernel`, then the next start's OPEN | → | child's start hook (grant, record-valid fact, missing prefixes) -> reactor -> `restartFlagsFor` | `test/plugin/gr-restart-forwarding-bit.ci` and `TestForwardingStateBitNeedsRecordOfThisBoot` |
| Real peer daemon (FRR 10.7.1) | → | NOTIFICATION teardown (D1) | `test/interop/scenarios/bgp-graceful-restart-frr/` |
| Ze ends a session with a NOTIFICATION, or receives one while it retains routes of an earlier restart (V2) | → | `sessionCloseFor` -> `down` event -> `onSessionDownPlan` -> purge in `bgp-rib` and `bgp-adj-rib-in` | `TestCloseCauseReachesTheStateEvent`, from the end of the session to the `down` event a subscribed process reads. `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart`, from a `down` with `rpc.ReasonNotification` handed to `bgp-gr` to the two stores. No single test covers the whole path |
| A neighbor withdraws a prefix that Ze retains from another, restarting neighbor (D22) | → | withdrawal -> prefix owed -> `bgp-rib` ranks the retained route -> write token -> export chain -> the client | `test/plugin/gr-election-keeps-retained-route.ci`, `-forked.ci` and `-rr.ci` |
| B's session ends while `bgp-gr` handles the end of A's session (D22) | → | `bgp-gr` cleanup and the departure in `bgp-rr` or `bgp-rs` -> election without A -> decision to retain -> prefix owed again -> A's route | `test/plugin/gr-election-during-cleanup.ci` and `-forked.ci` |
| `bgp-rib` ends while a client holds a retained route (D22) | → | `sourceGenerationCleanup` -> leases revoked -> withdrawal to the client | `test/plugin/gr-election-rib-stops.ci` |
| The long-lived period starts for the route a client holds, and another source has a fresh one (D22) | → | `readvertiseLLGR` -> prefix owed at the final writer -> election -> the fresh route | `test/plugin/gr-election-moves-off-long-lived.ci` |
| The Restart Time of a lost peer with a long-lived period ends (D23) | → | stale mark -> `readvertiseLLGR` -> each route once | `test/plugin/llgr-start-sends-each-route-once.ci` |
| A is lost, for a family listed only in `long-lived`, while a client holds A's route (D22, AC-27 (t) and (u)) | → | `bgp-gr` marks the routes -> the round finds the route already held and notes the prefix -> the receipt closes -> election -> B's route, A's with its mark, or the withdrawal | `test/plugin/gr-election-held-route.ci` |
| A returned neighbor sends its End-of-RIB while another source's departure is being decided (D24) | → | `onEORReceived` -> `handleEOREvent` -> `purge-stale`, while the election rounds of the departure go on | `test/plugin/gr-eor-during-departure.ci` and `-forked.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-8 | (a) `bgp-graceful-restart-frr` gains a NOTIFICATION phase: FRR 10.7.1 runs a hard `clear bgp <ze>`, which sends Cease/Administrative Reset because Ze advertises no N bit (interop.md Facts). Part (b), the scenario `bgp-llgr-stale-received-frr`, is the LLGR egress child's | (a) Ze holds none of FRR's routes within a bound well below FRR's Restart Time and withdraws them onward. (a) is red with D1 reverted, recorded | Existing GR negotiation, route retention and End-of-RIB phases of `bgp-graceful-restart-frr` stay green |
| AC-11 | Ze restarts with an unexpired grant (except in (f)) and `fib kernel` configured, on a session with `ipv4/unicast` and `ipv6/unicast`: (a) `request restart`, `flush-on-stop` false at the stop and at the start, the child's record written and handed back on the same kernel boot; (b) the same, but the kernel booted again between stop and start (`request reboot`); (c) the stop's running configuration had `flush-on-stop` true (no record written) and the start's configuration, edited or restored, has it false; (d) the record failed to write at the stop, or comes back truncated, altered or from another database; (e) the start's configuration has `flush-on-stop` true; (f) a cold start; (g) as (a), but one recorded `ipv4/unicast` route was deleted from the kernel between the stop and the start (`ip route del <prefix> proto 250`), every other recorded route kept; (h) as (a), with a header-only record (the stop's Loc-RIB held no BGP best, child AC-10) and no Ze route in the kernel; (i) as (a), with recorded prefixes of both families, but the kernel listing fails; (j) as (a), and a session is lost and opened again after the deferral ended, while the grant has not expired; (k) as (j), with `max-delay 0` and after the child's default bound | (a) and (h) R is set, and F is set for both families. (b) to (e) and (i) R is set and F is clear for both. (g) R is set, F is clear for `ipv4/unicast` and set for `ipv6/unicast`. (f) neither bit, as today. (j) and (k) F is clear for both in the new OPEN. In (b) to (e), (g) and (i) the log names the condition that cleared F and the family, and for (g) the missing prefix and the count | R follows the restart (child D14, D15), so a helper still knows Ze restarted. F clear makes the helper drop its stale routes of that family at once (RFC 4724 Section 4.2), which is correct exactly when Ze's routes are gone or unproven. The session that is open when the deferral ends keeps the bits of its OPEN |
| AC-12 | A peer whose session carries `ipv4/unicast`, IPv4 FlowSpec and EVPN, with graceful restart on and all three listed under `long-lived`. (a) The first start. (b) `request restart` under the conditions of AC-11 (a). (c) `request reboot`. (d) The same as (b), with `long-lived` alone, so that code 64 lists no family. (e) The same as (b), with `short-lived { restart-time 0; }` beside `long-lived`. (f) The same as (b), with `restart-time 5` and a stale time of 3600 for `ipv4/unicast`, and Ze back after 60 seconds. (g) The same as (f), with Ze back after 3700 seconds | (a) F is clear for all three families in code 64 and in code 71. (b) F is set for `ipv4/unicast` in both, and clear for FlowSpec and EVPN in both. (c) F is clear everywhere. (d) Code 64 is `0000`. In code 71 F is set for `ipv4/unicast` alone. (e) Code 64 has a Restart Time of 0 and lists all three families, with the F bits of (b) in both capabilities. (f) The same as (b). (g) F is clear everywhere: the grant expired after 3605 seconds. In every case, a family listed in both capabilities has the same F in both | The families, the Restart Time and the stale times of both capabilities are unchanged. A helper keeps every stale route while the session is down, whatever F says later |
| AC-13 | A peer sends a Long-Lived Stale Time of 16777215 for `ipv4/unicast`, then its session goes down without a NOTIFICATION and its Restart Time runs out. `max-stale-time` for that family is (a) `60`, (b) unset, (c) `0`, (d) `16777215`; and (e) the peer sends 30 with `max-stale-time 60` | (a) Ze removes the peer's stale routes 60 seconds after the Restart Time ended, and the log named the peer, the family, 16777215 and 60. (b) The same at the default limit. (c) Ze removes them when the Restart Time ends. (d) Ze keeps them for the time the peer asked. (e) Ze removes them after 30 seconds and logs no lowering | A limit changed by a reload leaves a running timer alone and applies the next time the session goes down. A family not listed under `long-lived` keeps no long-lived stale routes, as today |
| AC-14 | A session where Ze advertised graceful restart and both sides have enhanced route refresh. Before Ze sent its End-of-RIB for `ipv4/unicast`: (a) the peer asks `bgp-rib`, internal and forked, for a refresh on the path that has no selecting owner; (b) the same with `rib from disable`; (c) the operator runs `clear bgp rib out`; (d) as (a), with `manual-eor`; (e) as (a), three times; (f) as (a), but the session ends first; (g) as (a), on a session where Ze did not advertise graceful restart; (h) as (a), on a session without enhanced route refresh; (i) the operator runs `request bgp reset peer-group soft out` for this peer and an established peer whose End-of-RIB was sent; (j) the operator runs `clear bgp rib out-excluding-owner` for another owner | (a) to (c): no route and no EoRR of that answer leave before the End-of-RIB; after it the peer receives BoRR, the routes, EoRR, in that order. Another family whose End-of-RIB was sent is answered at once. In (c) the command names the postponed family, why, and what ends the wait. (d) The answer follows the requested End-of-RIB. (e) One answer. (f) Nothing is sent, on this session or on the next one. (g) BoRR, routes, EoRR at once. (h) The routes at once, with no marker. (i) The answer has `postponed` with the family and the reason for this peer, and `replayed` for the other; this peer gets its answer after the End-of-RIB, as in (a). (j) The command names this peer and family as postponed, not as failed, and the answer follows as in (a) | The initial routing update and its End-of-RIB are unchanged and are never postponed by a kept refresh. A plugin that subscribed to refresh events gets the event when it arrives |
| AC-15 | Ze is the helper of a peer that announced a Restart Time of 5 seconds, with `end-of-rib-wait 20`, and `bgp-gr` internal and forked. The peer is lost without a NOTIFICATION and returns after 2 seconds with F set for `ipv4/unicast` and `ipv6/unicast`. It then (a) sends half of its `ipv4/unicast` routes at once and its End-of-RIB 15 seconds after the loss; (b) sends the same half and never an End-of-RIB; (c) is lost again 5 seconds after its return; (d) as (b), with `bgp-gr` stopped after the return; (e) does not return at all; (f) as (b), for a family already in its long-lived period at the return | (a) Ze keeps every stale route until the End-of-RIB and then removes the ones not sent again. (b) Ze removes them 20 seconds after the return, keeps the half that was sent, and logs the peer and the two families. (c) The timer of the return never fires, and the new loss starts the Restart Time again. (d) `bgp-rib` removes them 25 seconds after the return. (e) Ze removes them when the 5 seconds end, as today. (f) The long-lived deadline of the family decides, and the return does not move it | A route the peer sent again is never removed by the timer. A family the peer lists without F, or does not list, loses its stale routes at the return (RFC 4724 Section 4.2). A route the operator marked with `request bgp rib mark-stale` keeps the time the operator gave |
| AC-16 | Ze is the helper of a peer with stale routes in `ipv4/unicast` and `ipv6/unicast` after a loss without a NOTIFICATION. (a) The operator runs `request bgp rib purge-stale <peer>`; the peer returns and sends its End-of-RIB for both families before the safety timer ends. (b) As (a), but the operator purges `ipv4/unicast` alone. (c) As (a), for a peer with a long-lived period whose Restart Time ends before it returns | In every case `show errors`, `ze doctor` and the log carry no `doctor-bgp-gr-rib-command-failed`, and `show rib bgp \| received \| status` no longer lists the peer under `gr-state` after the last End-of-RIB. (a) and (c) Another peer receives the withdrawal of every stale route at the purge. (b) It receives the `ipv4/unicast` withdrawals at the purge, and those of `ipv6/unicast` routes not sent again only after that family's End-of-RIB | A command that `bgp-rib` refuses for another reason is still reported. A purge of routes an operator marked with `request bgp rib mark-stale` still ends that cycle. The engine's own purge leaves no `gr-state` row |
| AC-26 | The two missing proofs of `RFC4724-4-2` (V2). (a) Ze ends a session with a NOTIFICATION that it sends: an operator's teardown, and the end of the hold timer. (b) A peer that sent two routes loses its TCP session, connects again and sends one of the two routes again. Before its End-of-RIB the session ends with a NOTIFICATION | (a) The `down` event carries `rpc.ReasonNotification`, the reason that makes `bgp-gr` retain nothing. A transport failure carries another reason. `TestCloseCauseReachesTheStateEvent` has positive and negative `RFC4724-4-2` tags and a discrimination record for each. (b) Both routes are gone from the real RIB. The test goes red when `purgeAllPrevious` is dropped from the NOTIFICATION branch of `onSessionDownPlan`, and that red run is recorded. After (a) and (b) an independent audit judges `RFC4724-4-2` again | A session that ends without a NOTIFICATION still retains its routes |
| AC-27 | A and B offer one prefix, and Ze retains A's route after A's session ended (D22). The client holds B's route unless a case says otherwise. In (a) to (d) and (q) the decision for A is known before B goes. (a) B withdraws the prefix, and the client is served by `bgp-rr`; (b) the same with `bgp-rs`; (c) each of the two with `bgp-rib` forked; (d) B's session ends without retention, in place of the withdrawal; (e) the client holds A's better route, and B announces a worse one; (f) A is back, has sent neither the prefix nor its End-of-RIB, and B withdraws; (g) A's route is in its long-lived period when B withdraws; (h) the client holds A's better route, B's is fresh, and A's long-lived period starts; (i) as (a), with A, B and the client in a network instance, and the default instance holding another route for the same prefix; (j) a client with a PATHS-LIMIT of 1 on an ADD-PATH session, as (a) and as (h); (k) B withdraws after A's session ended and before the decision to retain; (l) A's retention ends during the election, before the write, and in another run after the write and before `bgp-rib` records it; (m) A announces the prefix again during the election; (n) A's long-lived period starts between the ranking and the record of the sent copy; (o) as (a), and then a reload changes the client's export policy; (p) as (a), with an import policy of A replaced after A's route was admitted; (q) as (a), with no route of A retained; (r) B's session ends while `bgp-gr` handles the end of A's session and its cleanup runs, with `bgp-rr` and with `bgp-rs`, with `bgp-gr` and `bgp-rib` internal and forked, at a first loss, at a first loss of a family listed only in `long-lived` (with a client that has LLGR and an external one that does not), and at a second loss before End-of-RIB; (s) `bgp-rib` ends while a client holds A's retained route, sent by an election, and in another run held since the loss, and then `bgp-rib` runs again; (t) the client holds A's better route when A is lost for the first time, for a family listed only in `long-lived`, with and without LLGR at the client, with and without a fresh route of B; (u) the same four at a second loss, while the long-lived period of the first one runs; (v) a client with a PATHS-LIMIT of 1 holds A's path, and an election for it runs after A's session ended and before its receipt closes, at the losses of (t) and (u); (w) a process refuses the end of A's session, or fails or times out while handling it, with the client holding B's route as in (k), and in another run holding A's as in (t); (x) the client holds A's route, and A's session ends while `bgp-rib` ends, and in another run after it ended | (a) to (d) The client receives A's route and never a withdrawal. When the retention ends and no other route is left, it receives the withdrawal. (e) The client stays on A's route. (f) When A's new graceful restart capability lists the family with F set, the client receives A's old route, and after A's End-of-RIB the withdrawal if A did not send the prefix. Otherwise A's old routes went at its return (`RFC4724-4.2-8`), and the client receives the withdrawal. (g) A client with LLGR receives A's route with LLGR_STALE. An internal client without LLGR and with `advertise-llgr-stale enable` receives it with NO_EXPORT and LOCAL_PREF 0. Any other client receives the withdrawal, or the next route it may have. (h) Every client ends on B's route, with or without LLGR. (i) The client receives A's route of its own instance. (j) The same as (a) and as (h), and the client never holds two paths. (k) The election does not wait: the client receives the next route or the withdrawal. If A's routes are retained, it receives A's route once every plugin has handled the end of A's session, with no other event. If not, it receives nothing more. No other prefix waits. When a forked `bgp-gr` in (r) exceeds its delivery timeout during the end of A's session, no election sends A's route: the client keeps the next route or the withdrawal. (l) The client ends with no route, or with the next one. (m) The client ends on A's new route. (n) A client with LLGR ends with a marked route, and one without ends with none. (o) The client keeps A's route when the new policy permits it, and loses it when it does not. (p) and (q) The client receives the withdrawal. (r) The cleanup ends without reaching its time limit, its purge is sent, and nothing is reported under `doctor-bgp-gr-rib-command-failed`. The client ends on A's route. For the family listed only in `long-lived`, the client with LLGR ends on A's route marked LLGR_STALE and never holds it unmarked, the client without LLGR never receives it, and a route with NO_LLGR reaches neither. (s) The client receives the withdrawal. After the restart it receives a live source's route once that source sends it again, and never A's old route. When the whole daemon stops, no withdrawal precedes the end of the session. (t) and (u) With no other event after the receipt closed: where B has a route, every client ends on it. Where B has none, a client with LLGR ends on A's route marked LLGR_STALE, and one that may not hold it ends with no route. (v) The client never holds two paths, and after the receipt closed it ends as in (t). (w) No election sends A's route or leaves a client on it. In the first run the client keeps the next route or the withdrawal. In the second, once the receipt closed, every client ends on the next route or the withdrawal, with and without LLGR, with and without a PATHS-LIMIT, and whether the failure came before or after `bgp-gr` published its verdict. In a third run the family has a Restart Time and a long-lived period, the client holds A's route, a process other than `bgp-gr` fails after the verdict, and no election runs before the Restart Time ends: when the long-lived period starts from its timer, every client ends on the next route or the withdrawal. In a fourth run A comes back after the failure and announces the prefix: the client can be given A's new route. (x) No client holds A's route once both ends are handled. It received the next route or the withdrawal, or its session was reset because no process answers elections. That reset reaches every Established client that has the family, also one that holds no route of A | An election among live sources sends what it sends today, at the same cost. A route that the export rules refuse for a client is not sent to it. A copy equal to what the client holds is not sent again |
| AC-28 | A peer with a long-lived period is lost, and its Restart Time ends. Other sources have routes in the same family (D23). (a) A neighbor that the stale mark reaches. (b) A neighbor that the mark does not reach. (c) A neighbor whose replay is in progress at that moment | (a) The neighbor receives each stale route once, and no unchanged route of another source. (b) The neighbor receives each stale route once. (c) The replay is completed, and no route is missing after it | A neighbor that must not hold a long-lived stale route receives its withdrawal, as today |
| AC-30 | A is back after a restart, and Ze still holds stale routes of A. Another source has left, and its departure has more than 500 prefixes at one client of `bgp-rs`. A's End-of-RIB arrives between two election rounds of that departure (D24). (a) `bgp-gr` is internal. (b) `bgp-gr` is forked | In both cases the departure completes, and A's routes that are still stale are removed at the End-of-RIB and withdrawn from the client. No cleanup reaches its time limit, no delivery times out, and nothing is reported under `doctor-bgp-gr-rib-command-failed` | A route that A sent again before its End-of-RIB stays. The end of A's session is still handled after every End-of-RIB that A sent before it |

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

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestForwardingStateBitNeedsRecordOfThisBoot` | `internal/component/bgp/config/` (beside the child's start-hook tests) | AC-11: cases (a) to (k) drive the start with a store fake, an injected boot identity, a fake clock and a test plane under `registry.Snapshot` that holds every route, lacks one, or fails to list, and read the GR capability bytes `pluginCapabilitySnapshot` builds: F for both families in (a) and (h), for `ipv6/unicast` alone in (g), for none in the other cases; R as the child says. Untagged: the Section 4.1 sentence ("can be set only if the forwarding state has indeed been preserved") uses no RFC 2119 keyword and has no requirement row in `standards/rfc/short/rfc4724.md`, where it stands in the constraints table; the enforcing code quotes it | new |
| `TestRestartWindowCountsLongLivedStaleTime` | `internal/component/bgp/grmarker/` | AC-12 (f) and (g): the window is the largest sum for one family of one peer; a family only in code 71 counts with a Restart Time of zero; the times of two peers or two families are never added together; both capabilities at zero give no window | new |
| `TestForwardingStateBitPerFamily` | `internal/component/bgp/reactor/` | AC-12: cases (a) to (g) on a test plane that declares `ipv4/unicast` alone, reading the bytes of code 64 and code 71: F is set only for that family, only after a preserved restart, and is equal in both capabilities for every shared family | new |
| `TestKernelPlaneDeclaresOnlyFamiliesItKeeps` | `internal/plugins/fib/kernel/` (Linux integration) | AC-12: for each family the kernel plane declares, a route programmed by one run is still in the kernel when the next run starts; FlowSpec, EVPN and VPN families are not declared | new |
| `TestLLGRConfiguredValueCarriesFClear` | `internal/component/bgp/plugins/gr/` | AC-12 (a): the configured code 71 value has F clear and the reserved bits zero for every family. The review reports two existing tests tagged `RFC9494-3.1-2` that assert the octet is exactly `0x80`. That row is about the reserved bits, so those tests keep that assertion and change only the one on F, after `ze-test-judge` judged the change | new |
| `TestRFC9494ReceivedStaleTimeIsLimited` | `internal/component/bgp/plugins/gr/` | AC-13: cases (a) to (e) on a fake clock, for a family in the peer's GR capability and for one that enters the long-lived period at once, and a reload that changes the limit while a timer runs (tagged `RFC9494-4.2-11` and `RFC9494-4.2-12`) | new |
| `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt` | `internal/component/bgp/plugins/rib/` | AC-14 (a), (c) to (j) on a fake engine and a fake clock: nothing is sent while the marker request answers "End-of-RIB not sent yet", then BoRR, routes and EoRR once; one kept entry per family; dropped with the session; each of the three commands names the postponed family (tagged `RFC7313-4-6`, `RFC7313-4-1` and `RFC7313-4-13`) | new |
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
| `TestLongLivedResendIsLeftToElection` | `internal/component/bgp/reactor/` | AC-27 (h): a resend at level 2 of a received route is owed. When A's route is still the only one, it is sent with its mark, also over a copy whose bytes were not recorded. For a PATHS-LIMIT client the resend is written and the prefix is owed. The same holds for every client while the receipt of the source's ended session is open (AC-27 (t) and (u)). After a failed delivery of that end the resend is left to the election, which passes over A (AC-27 (w)). A resend below level 2, one toward an ADD-PATH client without a limit, and one whose source no electing process receives are written as today | new |
| `TestElectionNotesHeldRouteOfEndingSource` | `internal/component/bgp/reactor/` | AC-27 (t) and (u): the client holds A's route and the round runs before the receipt closes. Nothing is written, no source is excluded, and the prefix is noted. The close owes it again, also when a round for the same prefix is in progress and settles after the close. With the receipt closed and the lease retained before the settle, the prefix stays owed. At a second loss a route of the earlier session is elected at once | new |
| `TestPathsLimitElectionNotesPassedSource` | `internal/component/bgp/reactor/` | AC-27 (v): a limited election that leaves A's path out notes the prefix, and the election after the close ranks the path. A source left out because it departed gets no note | new |
| `TestPeerDownCompletionReachesRecorder` | `internal/component/bgp/server/` | AC-27 (w): the recorder of the `down` event is called once when every process handled the event, before `OnPeerStateChange` returns. It is not called when a process refuses the event, when its handler returns an error or panics, or when a forked process times out. The `down` of an unbound plugin carries no recorder. The recorder is not in the event a forked plugin reads | new |
| `TestFailedDownDeliveryKeepsSourceOutOfElections` | `internal/component/bgp/reactor/` | AC-27 (w): the session puts the record on its receipt before the receipt closes. Without the record no election, lookup or admission accepts the source, although its lease is retained. The close owes the noted prefixes again, and the client gets B's route or the withdrawal, also when it holds A's route, and also when the long-lived period starts later from its timer. A client with a PATHS-LIMIT gets the next path after one more round. A's next session stays electable, also when A sends several paths and the old one ranks first, and the rounds end | new |
| `TestRefusedRetainPublishesEmptyVerdict` | `internal/component/bgp/plugins/gr/` | AC-27 (x): `retain-routes` is refused, and the verdict for that session names no family. When it is applied, the verdict names the retained families, as today | new |
| `TestSessionEndRacesEndOfRIB` | `internal/component/bgp/reactor/` | AC-27 (x): the retain step is held before and after the revocation. Before it, the session is in the set the revocation returns and its routes are withdrawn, with the receipt still open and closed. After it, the step is refused | new |
| `TestPathsLimitElectionRanksRetainedPath` | `internal/component/bgp/reactor/` | AC-27 (j): a held path with a retained lease keeps its slot only while it is ranked among the best. A path without a lease keeps it. `TestPathsLimitElectionRetainedSurvivorFillsOneSlot` states the old rule for a retained path. It changes only after `ze-test-judge` judged the change | new |
| `TestElectionAmongLiveSourcesCostsNothingMore` | `internal/component/bgp/reactor/` and `internal/component/bgp/plugins/rib/` | Design point 6: with no retained source, the withdrawal path and the election make the same number of allocations and requests as before the change. The numbers are taken before the first edit | new |
| `TestPolicyReloadRestoresRetainedRouteWithoutElection`, `TestPolicyReloadRetainedRouteYieldsToLiveSource` | `internal/component/bgp/reactor/policy_reload_retained_election_test.go` | AC-27 (o). The first one asserts that no election runs, which stays true only for a source that no electing process receives. Its change goes to `ze-test-judge` first, and a new case holds that the route is restored through the election. The second one keeps its assertion | exist |
| `TestRecoveryLookupRejectsReconnectedSource`, `TestRecoverySourceLossBeforeEnqueueReowes` | `internal/component/bgp/reactor/relay_recovery_test.go` | Both end the winner's session during an election and require that its old route is never sent. That stays true, because nothing retains it, and both hold unchanged. A change to them goes to `ze-test-judge` | exist |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `max-stale-time` (D17) | `0..16777215` seconds | `16777215`; `0` keeps no long-lived stale routes | a negative number, refused by the schema | `16777216`, refused by the schema |
| `end-of-rib-wait` (D18) | `1..4095` seconds | `4095` | `0`, refused by the schema | `4096`, refused by the schema |
| Restart window (D16) | the largest sum: `4095 + 16777215` seconds | `16781310` | `0` opens no window | not reachable: each part has its own limit |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `gr-election-during-cleanup` and `-forked` | `test/plugin/gr-election-during-cleanup.ci`, `test/plugin/gr-election-during-cleanup-forked.ci` | AC-27 (r): one client of `bgp-rs` and one of `bgp-rr`. B's session ends while `bgp-gr` handles the end of A's session. Both clients end on A's route, and the test rejects `doctor-bgp-gr-rib-command-failed` on stderr. The forked form has one more case (R-38): `bgp-gr` exceeds its delivery timeout during the end of A's session, and no election sends A's route | new |
| `gr-election-rib-stops` | `test/plugin/gr-election-rib-stops.ci` | AC-27 (s): `bgp-rib` ends while a client holds A's retained route, and the client receives the withdrawal. Red before the fix | new |
| `refresh-before-end-of-rib` | `test/plugin/refresh-before-end-of-rib.ci` | AC-14 (b) and (d) through the real entry point: a peer with `manual-eor` asks for a refresh and receives nothing for it; after the End-of-RIB is requested it receives the End-of-RIB, then BoRR, the routes and EoRR. Red before the fix | new |
| `llgr-received-stale-time-limit` | `test/plugin/llgr-received-stale-time-limit.ci` | AC-13 (a) through the real entry point: a peer asks for 16777215 with `max-stale-time` set low, drops its TCP session, and a second peer that sent the long-lived capability receives the withdrawal once the limit ran out. Red before the fix | new |
| `gr-restart-forwarding-bit-per-family` | `test/plugin/gr-restart-forwarding-bit-per-family.ci` (`option=needs-linux`) | AC-12 (a) and (b): the peer's first OPEN has F clear in both capabilities, and its OPEN after `request restart` has F set for `ipv4/unicast` alone in both. Red before the fix | new |
| `gr-restart-forwarding-bit` | `test/plugin/gr-restart-forwarding-bit.ci` (`option=needs-linux`) | AC-11 (a) and (e) through `request restart`: with `fib kernel` and `flush-on-stop` false the peer's next OPEN carries R and F; with `flush-on-stop` true it carries R and no F. Cases (b) to (d) need a kernel boot or a damaged record, and cases (g) to (i) a kernel change between the stop and the start that a `.ci` cannot place there, so they are proven by `TestForwardingStateBitNeedsRecordOfThisBoot` and, against a real kernel, by the child's AC-16 tests | new |
| `gr-helper-keeps-stale-after-return` and `-forked` | `test/plugin/gr-helper-keeps-stale-after-return.ci`, `test/plugin/gr-helper-keeps-stale-after-return-forked.ci` | AC-15 (a) through the real entry point: the peer announces a Restart Time of 5, drops its TCP session, returns, and sends its End-of-RIB later than 10 seconds after the loss. A second peer receives no withdrawal before that End-of-RIB, and one for each route that was not sent again after it. Red before the fix | new |
| `gr-manual-purge-before-end-of-rib` | `test/plugin/gr-manual-purge-before-end-of-rib.ci` | AC-16 (a) to (c) through the real entry point, with one restarting peer per case and one watching peer. The test rejects `doctor-bgp-gr-rib-command-failed` on stderr and reads `gr-state` after the last End-of-RIB. Red before the fix, on the rejected diagnostic. The engine's purge is held by one more check in the existing `test/plugin/gr-dynamic-member-as-change.ci`: no `gr-state` row for the member after its AS changed | new |
| `gr-election-keeps-retained-route` | `test/plugin/gr-election-keeps-retained-route.ci` | AC-27 (b) through the real entry point: `bgp-rs`, B withdraws, and the client receives the retained route and no withdrawal. The end of the retention then brings the withdrawal, which the draft does not check yet. Red before the fix. The header of the draft says that `bgp-rs` holds the lease that counts. It is the lease of `bgp-rib`, and the header is corrected | draft in `test/draft/plugin/`, not run |
| `gr-election-keeps-retained-route-rr` | `test/plugin/gr-election-keeps-retained-route-rr.ci` | AC-27 (a): the same for `bgp-rr`, with the ORIGINATOR_ID of A's ended session. Red before the fix | draft in `test/draft/plugin/`, not run |
| `gr-election-keeps-retained-route-forked` | `test/plugin/gr-election-keeps-retained-route-forked.ci` | AC-27 (c): both cases with `bgp-rib` in its own process, one client of `bgp-rs` and one of `bgp-rr`. Red before the fix | new |
| `gr-election-long-lived` | `test/plugin/gr-election-long-lived.ci` | AC-27 (g): B withdraws in A's long-lived period. The client with LLGR receives A's route with LLGR_STALE, and an external one without LLGR receives the withdrawal. The first half is red before the fix. The second half passes today and holds the rule | draft in `test/draft/plugin/`, not run |
| `gr-election-moves-off-long-lived` | `test/plugin/gr-election-moves-off-long-lived.ci` | AC-27 (h): the client with LLGR moves from A's route to B's when the long-lived period starts. Predicted red before the fix from reading the code | draft in `test/draft/plugin/`, not run |
| `gr-election-returned-source` | `test/plugin/gr-election-returned-source.ci` | AC-27 (d) and (f): B's session ends, and in a second part A is back and silent about the prefix when B withdraws. After A's End-of-RIB the client receives the withdrawal. Red before the fix | new |
| `gr-election-network-instance` | `test/plugin/gr-election-network-instance.ci` | AC-27 (i). Red before the fix | new |
| `llgr-start-sends-each-route-once` | `test/plugin/llgr-start-sends-each-route-once.ci` | AC-28 (a) through the real entry point: a watching peer counts the UPDATEs at the start of the long-lived period. Red before the fix. Cases (b) and (c) need a unit test, which the phase names | new |
| `gr-election-held-route` | `test/plugin/gr-election-held-route.ci` | AC-27 (t) and (u): two clients, one with LLGR and an external one without, hold A's better routes when A is lost, for a family listed only in `long-lived`. B offers one of the two prefixes. Both clients end on B's route for that one. For the other, the first client ends on A's route with LLGR_STALE and the second with none. A then returns and is lost again during the long-lived period, with the same result. Predicted red before the fix from reading the code | new |
| `gr-eor-during-departure` and `-forked` | `test/plugin/gr-eor-during-departure.ci`, `test/plugin/gr-eor-during-departure-forked.ci` | AC-30: a source with more than 500 prefixes leaves `bgp-rs`, and a returned neighbor sends its End-of-RIB between two rounds. The client receives every withdrawal, and the test rejects `doctor-bgp-gr-rib-command-failed` on stderr. The design of D24 says how the test holds the moment between two rounds. Predicted red before the fix from reading the code | new |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-graceful-restart-frr` (extended) | `test/interop/scenarios/bgp-graceful-restart-frr/` | FRR 10.7.1 | AC-8 (a): FRR's hard `clear bgp <ze>` sends Cease/Administrative Reset (no N bit exchanged); Ze holds none of FRR's routes within a bound far below Restart Time and withdraws onward (D1) | extend |
| `bgp-gr-restart-bits-frr` | `test/interop/scenarios/bgp-gr-restart-bits-frr/` | FRR 10.7.1 as the helper | AC-12: Ze restarts with `fib kernel`. FRR accepts `short-lived { restart-time 0; }` with families beside `long-lived`, reads the F bits of AC-12 (e), and keeps Ze's unicast routes until the End-of-RIB. With `long-lived` alone it drops them at the return. AC-14: FRR asks for a refresh before Ze's End-of-RIB and gets BoRR, the routes and EoRR after it | new |
| `bgp-gr-restart-bits-bird` | `test/interop/scenarios/bgp-gr-restart-bits-bird/` | BIRD 3.4.1 as the helper | The same as the FRR scenario, on the second implementation | new |
| `bgp-gr-helper-timers-frr` | `test/interop/scenarios/bgp-gr-helper-timers-frr/` | FRR 10.7.1 as the restarting neighbor, started with `-K` | AC-15: FRR returns in time and waits for a peer that stays down. Ze keeps its stale routes until its End-of-RIB. AC-13: FRR announces a long-lived stale time above `max-stale-time`, stays down, and Ze removes its routes at the limit. AC-27 (a) and (b): while FRR is down, a second source withdraws a prefix that FRR also announced, and a client of Ze keeps it through FRR's retained route | new |
| `bgp-gr-helper-timers-bird` | `test/interop/scenarios/bgp-gr-helper-timers-bird/` | BIRD 3.4.1 as the restarting neighbor, started with `-R` | The same as the FRR scenario, on the second implementation | new |

Each new scenario runs once with its fix reverted, and that red run is recorded.

## Subsystems changed

- `internal/component/bgp/config/` - D11: this start's `registry.ForwardingStatePreserved` answer goes to the reactor beside what the child's start hook hands it, and the log names the condition that cleared F. D16: the grant expires after the longest sum of both times, and storage is reserved for it.
- `internal/le/interoplab/bgp/` - the checkers of the four new scenarios and the NOTIFICATION phase of the `bgp-graceful-restart-frr` checker.
- `test/plugin/` - the functional tests named in the TDD Test Plan (`gr-restart-forwarding-bit`, `gr-restart-forwarding-bit-per-family`, `refresh-before-end-of-rib`, `llgr-received-stale-time-limit`, `gr-helper-keeps-stale-after-return` internal and forked).
- `test/interop/scenarios/bgp-graceful-restart-frr/` - the configuration the NOTIFICATION teardown phase needs.
- `test/interop/scenarios/` - the configurations of the four new scenarios: Ze with FRR or BIRD, for D12, D16, D17, D18 and D22.
- `internal/component/bgp/reactor/` - D12: the refusal of an early BoRR gets a name, and the answer for a `rib from disable` peer is kept until the End-of-RIB is sent, then leaves from the peer's worker. D11 and D16: "The rule for F" per family, applied to code 64 and code 71.
- `internal/component/bgp/plugins/rib/` - D12: every answer path keeps a family whose BoRR is refused by that name and asks again; the two `clear` commands and the answer of a bound replay report it as postponed. D18: the safety timer takes a new deadline at the return.
- `internal/component/bgp/plugins/cmd/peer/` - D12: the peer-group reset knows the result `postponed` and prints its reason.
- `pkg/plugin/rpc/` - D12: the name of the answer "End-of-RIB not sent yet", beside the one for an ended session.
- `internal/component/bgp/grmarker/` - D16: the bit edits work on one family, in both capabilities, and the window counts the Long-Lived Stale Time.
- `internal/component/plugin/registry/` - D16: a plane that preserves forwarding state also declares the families it keeps.
- `internal/plugins/fib/kernel/` - D16: `fib-kernel` declares its families from its own registration.
- `internal/component/bgp/plugins/gr/` - D16: the configured code 71 value has F clear. D17: `max-stale-time` in its own YANG module, applied where the long-lived timer is armed. D18: `end-of-rib-wait` in the same module, and the timer that starts when a session returns.
- `internal/component/bgp/plugins/rib/` - D19: the operator's `purge-stale` keeps a cycle that `bgp-gr` opened, and the hidden `purge-retained` always ends it.
- `internal/component/bgp/plugins/cmd/rib/` - D19: the hidden node and the forwarding entry of `purge-retained`, as `query-retained` has.
- `internal/core/bgp/ribevents/` - D19: the name of `purge-retained`, beside `QueryRetainedCommand`.
- `internal/component/bgp/reactor/` - D19: `purgeStalePaths` sends `purge-retained`; the repair text keeps `purge-stale`.
- `test/plugin/` - D19: `gr-manual-purge-before-end-of-rib`, and one more check in `gr-dynamic-member-as-change`. D22: the eleven `gr-election-*` tests of the Functional Tests table. D23: `llgr-start-sends-each-route-once`. D24: `gr-eor-during-departure` and its forked form.
- `internal/component/bgp/reactor/` - V2: tags on `TestCloseCauseReachesTheStateEvent`. D22: the election sends a retained winner under a write token of its lease, elects again when a source it left out is retained, withdraws retained routes when `bgp-rib` ends, and leaves the resend of a long-lived stale route to an election; a PATHS-LIMIT election ranks a held retained path; a reload leaves retained routes to the election.
- `internal/component/bgp/plugins/rib/` - D22: the election ranks retained routes too, and the late projection also compares the stale level.
- `internal/component/bgp/server/` - D22: `deliverPeerState` calls the recorder of a `down` event once, when every process has handled the event without an error. D24: how a received End-of-RIB is delivered, once its design is written.
- `internal/component/plugin/` - D22: `plugin.PeerInfo` carries that recorder, beside `PeerUpReceipt` and never on the wire.
- `internal/component/bgp/plugins/gr/` - V2: the new test for a NOTIFICATION after a reconnection. D22: a refused `retain-routes` retains nothing and publishes an empty verdict. D23: `readvertiseLLGR` asks only for the neighbors that the stale mark does not reach.
- `standards/rfc/audit/rfc4724/` - V2: the new verdict of `RFC4724-4-2`, written by an independent audit.

The pages this change updates are named in the Documentation Update Checklist (rows 2, 3, 5, 6, 8 to 10, 12 and 15 to 17).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Two leaves in `bgp-gr`'s own module: `max-stale-time` in the `long-lived` family entry (D17) and `end-of-rib-wait` in `graceful-restart` (D18). Row 2 of the Documentation Update Checklist covers both. D19 adds the hidden command node `request bgp rib purge-retained` with one leaf, the peer |
| YANG validation constraints | Yes | D17: range `0..16777215`. D18: range `1..4095` |
| YANG custom validators | N-A | The range of the D17 and D18 leaves is their whole check |
| CLI commands/flags | No | None added for an operator. `purge-retained` (D19) is hidden and only the engine sends it |
| CLI grammar (keyword before value) | N-A | None added |
| Editor autocomplete | Yes | The editor completes the two new leaves from the schema |
| Functional test for new RPC/API | Yes | `test/plugin/llgr-received-stale-time-limit.ci` (D17), `test/plugin/gr-helper-keeps-stale-after-return.ci` and `-forked.ci` (D18), `test/plugin/gr-manual-purge-before-end-of-rib.ci` (D19) |
| Pipe completeness | N-A | No output command added |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | No | No new failure class or warning code. D11's line naming the fact that cleared the Forwarding State bit is logged at Info: a clear bit is the correct answer to a plane that lost routes, not a fault. A kernel that cannot be listed is reported by `fib-kernel`'s existing `doctor-fib-sweep-incomplete` when its `startupSweep` lists it next |
| Prometheus counters/metrics | No | None added |
| BGP family surface (new SAFI / capability / attribute) | No | No family, capability, or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | GR/LLGR feature level unchanged; fixes existing RFC compliance defects |
| 2 | Config syntax changed? | Yes | `max-stale-time` (D17) and `end-of-rib-wait` (D18), in `docs/guide/graceful-restart.md` and the generated configuration reference. `docs/guide/configuration.md`, "Startup Convergence Hold": the sentence that says a neighbor running Ze removes the routes five seconds after the Restart Time is replaced by the rule of D18 |
| 3 | CLI command added/changed? | Yes | No new operator command. Three commands gain the answer "postponed" (D12): `docs/architecture/api/commands.md`. The same page describes the hidden `purge-retained` beside `query-retained` (D19) |
| 4 | API/RPC added/changed? | No | The one change to the plugin protocol, the name of a refusal (D12), is in row 8 |
| 5 | Plugin added/changed? | Yes | `docs/guide/graceful-restart.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/graceful-restart.md`: when Ze sets the Forwarding State bit after a restart ("The rule for F", D11 and D16), what a peer with `long-lived` alone costs at the return and the `restart-time 0` form that avoids it (D16), how long Ze keeps the routes of a peer that is back ("Peer Restarts" and "Fail-Safe", D18), and what a purge by hand leaves and which command the engine runs to end a retention (D19), and that a client of `bgp-rr` or `bgp-rs` can be given a retained route when another source withdraws, and what a stop of `bgp-rib` does to retained routes (D22); `docs/guide/add-path.md`: the PATHS-LIMIT row on a retained path (D22); `docs/architecture/storage-backends.md` ("BGP graceful-restart permission"): the longer grant |
| 7 | Wire format changed? | No | The format of both capabilities is unchanged. Only the value of a bit changes (D11, D16) |
| 8 | Plugin SDK/protocol changed? | Yes | `pkg/plugin/rpc` gains the name of the answer "End-of-RIB not sent yet" (D12), documented in `docs/architecture/api/process-protocol.md`. No message changes its fields |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | The discrimination records of the requirements that this spec's tagged tests name: `RFC4724-4-2` (V2, with a new audit), `RFC4724-4.2-13`, `RFC7313-4-1`, `RFC7313-4-6`, `RFC7313-4-13`, `RFC2918-4-3`, `RFC9494-4.2-11` and `RFC9494-4.2-12`, and `RFC9494-3.1-2`, whose two tests change. For D22, `RFC4724-4.2-5` and `RFC9494-4.4-1` |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` |
| 11 | Affects daemon comparison? | No | No daemon comparison table rows change |
| 12 | Internal architecture changed? | Yes | `docs/architecture/api/process-protocol.md` ("Original source leases": the cleanup of an ended process also withdraws retained routes, D22); `docs/architecture/plugin/plugin-system.md` (the registration fields: the families a plane keeps, D16); `docs/architecture/plugin/rib-storage-design.md` ("Stale Route Tracking (Graceful Restart)": the deadline after the return, D18, and which purge ends a cycle, D19); `docs/architecture/behavior/peer-lifecycle.md` (the sentence that names the command of the engine's purge, D19); for D22, `docs/architecture/core-design.md` ("Routes of an ended source"), `docs/architecture/plugin/rib-storage-design.md` (the rule on down peers in an election) and `docs/architecture/update-building.md` (the PATHS-LIMIT election) |
| 13 | Route metadata keys added/changed? | No | `stale` and `rebuilt` metadata keys are already documented at HEAD |
| 14 | Prometheus counters added/changed? | No | None added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | One hidden command, `request bgp rib purge-retained` (D19), on the pages of rows 3 and 12. No new plugin, event, send type, or capability |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked with `./le spec citation anchors`: the pages this spec updates (rows 2, 3, 6, 8, 10 and 12) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The `graceful-restart` examples of `docs/guide/graceful-restart.md` |

## Design presentation

### What changes

This spec finishes how Ze restarts and how it helps a neighbor that restarts. The
routes that Ze itself brings back after its restart are the child's work, and the
advertisement of long-lived stale routes is the LLGR egress child's, except for D22
and D23, which come after it. One FRR
10.7.1 scenario also proves the flush after a NOTIFICATION, which landed before.

Two unit proofs of that flush are added as well (V2). They change no behavior.

Eight changes concern what an operator sees at a restart:

- **What Ze claims after its own restart (D11, D16).** Ze sets the Forwarding
  State bit for a family only when the kernel kept every route of that family
  that Ze recorded at the stop, and only while it still waits for its peers. Both
  capabilities say the same. The claim is now possible for as long as a helper
  keeps Ze's long-lived routes.
- **A refresh before the End-of-RIB (D12).** Ze answers it in full after the
  End-of-RIB, whoever asked, and a command says that it waits.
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
- **The start of the long-lived period sends each route once (D23).** Today a
  neighbor gets the stale routes twice, and the routes of the other sources again.
- **An End-of-RIB takes effect while another source leaves (D24).** Today the two can
  wait for each other for 30 seconds, and the stale routes then stay until the safety
  timer. This was found by reading and not reproduced, and it has no design yet.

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
   - After: R, with F clear for `ipv4/unicast` and set for `ipv6/unicast`. The log names `198.51.100.0/24` as the recorded prefix the kernel no longer holds. The helper drops its stale IPv4 routes at once and re-routes around Ze until Ze re-advertises, and keeps the IPv6 ones.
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
17. **Two neighbors offer 198.51.100.0/24 to a client of `bgp-rs`. One is restarting, and the other withdraws the prefix (D22, read in the code and not run):**
    - Before: the client gets a withdrawal, though Ze retains the route of the restarting neighbor.
    - After: the client gets the retained route, in one UPDATE that replaces the other one. If the restarting neighbor does not come back, or comes back without the prefix, the client gets the withdrawal when the retention ends.
    - An operator who looks at the client's session sees a route whose source is down. `show rib bgp | received | status` names that source under `gr-state`.
    - If the restarting neighbor is already in its long-lived period, a client with LLGR gets the route marked LLGR_STALE. An external client without LLGR gets the withdrawal, as today.
    - If the other neighbor goes in the short time before Ze has decided to retain the routes, the client can get a withdrawal, or a worse route, and then the retained route.
    - If the `bgp-rib` process ends, every client gets the withdrawal of the retained routes. A route of a live neighbor comes back when that neighbor has sent it again.
    - If the client held the restarting neighbor's route and the other neighbor still offers the prefix, the client moves to that one when the long-lived period starts. Before, a client with LLGR stayed on the stale route.
18. **The Restart Time of a lost peer ends and its long-lived period starts (D23):**
    - Before: a neighbor gets each stale route twice, and every route of the other sources in that family once more.
    - After: it gets each stale route once, and nothing else.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Send the BoRR anyway (D12) | `RFC7313-4-6` forbids it |
| Send the routes with neither BoRR nor EoRR (D12) | `RFC7313-4-1` asks for the BoRR before the routes of a refresh, and the peer could purge nothing |
| Hold the refresh event itself in the session, away from every plugin, until the End-of-RIB is sent (D12) | One place instead of two, but a script on a `manual-eor` peer may be the one that requests the End-of-RIB: it would wait for an event that waits for it |
| Have BGP list the families a forwarding plane keeps (D16) | BGP would name a plane's facts, and each new plane would need an edit in BGP. The plane registers them |
| Refuse a peer's OPEN when its stale time is above the limit (D17) | The RFC lets Ze reduce the value locally, and a refused session loses every route |
| Read the kernel boot identity in this spec to decide F (D11) | The child already reads it and consumes the record before any plugin starts; a second reader would be a second declaration of one fact |
| Move D11 into the child | The child's Known Limitations hands the Forwarding State bit to this spec, and the child's ACs are about route retention, not the capability; the child only has to hand over one more fact it already computes |
| Leave a removal by another program between the stop and the start to a risk row (the child's R-11), setting F from the record and the boot identity alone | RFC 4724 Section 3 defines F as saying "the forwarding state for routes that were advertised with the given AFI and SAFI has indeed been preserved during the previous BGP restart", and Section 4.1 allows it "only if the forwarding state has indeed been preserved". The condition is the state of the forwarding plane, not Ze's intent, and the guide already promises the bit means the routes "were still being forwarded while Ze was down". A route removed before the start was not preserved, and Ze can see that at the moment it decides the bit with one dump `fib-kernel` already knows how to take; a risk row would set F on a state Ze could know is false, which the RFC does not allow and no strong reason excuses |
| Clear F for every family when one prefix is missing | D16 decides F per family anyway, and the record names the family of each prefix. A helper would drop routes that the kernel still forwards |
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
| Wait, for the one prefix, until it is known whether the source is retained (D22) | `bgp-gr`'s purge of an earlier cycle comes before its decision and waits for `bgp-rs` to settle every departure, and a departure waits for its election. They would wait for each other for 30 seconds, and the purge would not be sent. Limiting the wait to sources with graceful restart does not change that order |
| Let an election choose a source as soon as its lease is retained, and have `bgp-gr` record the long-lived period before it retains (D22) | That stops an unmarked route and a route to a client without LLGR. An election could still send a route with NO_LLGR, or rank the route as an equal of a fresh one |
| Judge from the capabilities and the reason of the close (D22) | They can only say that nothing is retained. The right to send comes from the lease, which `bgp-gr` decides |
| Reset the client's session when `bgp-rib` ends (D22) | It would cost every route of that client, for the few that were retained |
| Have `bgp-rib` withdraw every long-lived stale route from its clients, to start the elections (D22) | A client with LLGR and no other route would lose the prefix for a moment |
| Keep `offersRetained` for every retained route (D22) | A reload would then restore a retained route by another rule than the election uses, and the two could choose differently |
| Keep D7 (Restarting Speaker forwarding deferral vs IGP) inside this spec | D7 touches `locrib`, `sysrib`, `zefs`, and Linux/QEMU kernel verification, completely disjoint from BGP filter/community/interop work; splitting into child spec `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` keeps both designs focused |

### Documents departed from

| Document | Section | Before | After | Rationale and doc update |
|----------|---------|--------|-------|--------------------------|
| `docs/architecture/api/process-protocol.md` | Original source leases | The cleanup of an ended process *"revokes and joins original-source writes before retiring that incarnation's current selected output"* | For the process that answers elections, it also withdraws the retained routes under its leases | D22. The page describes the code of today and records no decision of Thomas here. Row 12 of the checklist |
| `docs/guide/graceful-restart.md` | Fail-Safe | *"The timer keeps running after the peer reconnects"* | The return gives the timer a new deadline: `end-of-rib-wait` plus 5 seconds, counted from the return | D18. The page describes the code of today, and none of its decision rows says it, so no decision of Thomas is departed from. Rows 2 and 6 of the checklist |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | A family in conventional GR *"keeps its own Restart Time plus five seconds."* | True until the session is back; from then on `end-of-rib-wait` plus 5 seconds | D18, as above. Row 12 of the checklist |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | The RIB discards the cycle when the peer goes down without *"retention or an operator purges the last stale path, even with no Adj-RIB-In."* | An operator's purge ends only a cycle that an operator opened. A cycle of `bgp-gr` stays until `bgp-gr` releases it, its safety timer ends or the engine ends the retention | D19. The page describes the code of today and records no decision of Thomas here. Row 12 of the checklist |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | *"The engine runs `request bgp rib purge-stale` for the address."* | The engine runs the hidden `request bgp rib purge-retained` | D19, as above. Row 6 of the checklist |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | *"A retained route is never left to an election, because an election ranks routes of live sessions only."* | A retained route goes to the election like any other. The old rule stays for a source that no electing process receives | D22. The page describes the code of today and records no decision of Thomas here. Row 12 of the checklist |
| `docs/architecture/plugin/rib-storage-design.md` | Source-DOWN replacement and sent ordering | The RIB skips the candidates of *"down peers"* | It skips those of a down peer whose routes are not retained | D22, as above. Row 12 of the checklist |
| `docs/architecture/update-building.md` | Shared ownership admission | *"graceful restart retains is pinned and keeps its slot"* | It is ranked, and keeps its slot while it is among the best | D22, as above. Row 12 of the checklist |
| `docs/guide/add-path.md` | Best paths under the peer's limit | A path graceful restart retains: *"Nothing: it keeps its slot."* | The same change | D22, as above. Row 6 of the checklist |

The decision of 2026-11-22 in `docs/guide/graceful-restart.md` is not departed
from: a peer with `long-lived` alone keeps `0000` in code 64 (D16).

### Choices for Thomas

The recommendations are the drafting agent's, not decisions. No RFC that Ze
implements and no earlier decision answers these three. What FRR and BIRD do is
in the Facts of `docs/architecture/testing/interop.md`.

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
| (a) **One day, 86400 seconds** (recommended) | The routes go after one day | A peer that asks for a week, for example for FlowSpec filters, gets one day until the operator raises the limit. Neither FRR nor BIRD has this number |
| (b) The family's own `stale-time` | The routes go after one hour | What Ze asks of others also limits what others get, which are two different needs |
| (c) No limit, as today and as BIRD | The routes stay for 194 days | One wrong number on the peer's side fills Ze with dead routes |

Recommendation: (a). It lets a peer be down for a night or a day, and a mistake
of the peer ends after a day.

**C-2: can an operator order Ze to claim that it kept its routes, for a family
where Ze did not check or knows that it did not (D16)?**

Example: a route reflector that forwards no traffic and has no `fib kernel`
block. After `request restart` Ze claims nothing, so its peers drop the old
routes when Ze is back and learn them again. A setting such as
`forwarding-state always` in the family entry would make the peers keep them
until Ze has sent everything.

FRR has such a setting for the conventional capability, for all families
together, off by default. In the long-lived capability FRR always makes the
claim. BIRD has no setting and makes the claim only after a start with `-R`. D16
is close to BIRD, with a check that BIRD does not make, and differs from FRR in
the long-lived capability. RFC 4724 Section 4.1 and RFC 9494 Section 5 allow a
setting and do not ask for one.

| Option | What happens in the example | Cost |
|--------|-----------------------------|------|
| (a) **No setting now** (recommended) | The peers drop Ze's routes at the return and learn them again | A short gap for a route reflector, and for FlowSpec and EVPN routes |
| (b) A setting per family, off by default | The peers keep the routes | An operator who sets it on a router that forwards sends traffic into a hole after a kernel boot. One more leaf to explain and test |
| (c) Always claim it in the long-lived capability, as FRR | The same as (a) with FRR or BIRD as the peer: both judge by the conventional capability alone | Ze says something false, and gains nothing with those two |

Recommendation: (a). Ze then never claims what it did not check, and (b) can be
added later without changing this design.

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
| (a) **360 seconds from the return** (recommended) | A restarted BIRD, which can wait 240 seconds by default, still has 2 minutes to send its routes | A neighbor that never says it is done keeps its withdrawn routes in Ze for 6 minutes |
| (b) 180 seconds from the return | The number RFC 8538 suggests | Shorter than BIRD's default wait: Ze would drop the routes of a BIRD that waits to the end |
| (c) 360 seconds from the loss, as FRR | The same number as FRR | A neighbor that needs 4 minutes to boot has 2 minutes left |
| (d) No limit (none was found in BIRD) | The routes stay until the neighbor says it is done | A neighbor that never does leaves dead routes in Ze for ever |

Recommendation: (a). It is longer than the longest default wait of Ze, FRR and
BIRD, and a slow boot does not use it up.

## Implementation Steps

Phases 1 to 5 and 5f are the LLGR egress child's. The other phases keep their
numbers. No phase here can be wired before the others: each one starts with the
wiring tests of its own rows in the Wiring Test table, red, before its feature code.

5a. **Phase: D19 (purge by hand), independent of the child, before 5c** -- in `internal/component/bgp/plugins/rib/`, `purgeStaleCommand` deletes the cycle only when no source connection owns it, and the hidden `purge-retained` runs the same removal and always deletes it; its name in `internal/core/bgp/ribevents/`, its hidden node and forwarding entry in `internal/component/bgp/plugins/cmd/rib/`; in `internal/component/bgp/reactor/`, `purgeStalePaths` sends it. Update the comment of `runRetainedPurge`. Test: `test/plugin/gr-manual-purge-before-end-of-rib.ci`, red first (AC-16), and the `gr-state` check in `test/plugin/gr-dynamic-member-as-change.ci`. Pages: `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/api/commands.md`, `docs/guide/graceful-restart.md`.
5b. **Phase: D11 and D16 (the rule for F, then the longer window), after the child spec lands** -- one phase, landed together. First the rule: the preserving plane declares its families; the reactor combines the grant, the record-valid fact, the missing prefixes, `registry.ForwardingStatePreserved` and the running deferral into one answer per family, applies it to code 64 and code 71 when the OPEN is built, and logs the condition that cleared F; the configured code 71 value carries F clear; the comment of `SetFBit` that gives the false reason is corrected. Then the window: the grant and its storage count the Long-Lived Stale Time. Tests: `TestForwardingStateBitNeedsRecordOfThisBoot`, `TestForwardingStateBitPerFamily`, `TestKernelPlaneDeclaresOnlyFamiliesItKeeps`, `TestLLGRConfiguredValueCarriesFClear`, `TestRestartWindowCountsLongLivedStaleTime`, `test/plugin/gr-restart-forwarding-bit.ci`, `test/plugin/gr-restart-forwarding-bit-per-family.ci` (AC-11, AC-12). Pages: `docs/guide/graceful-restart.md`, `docs/architecture/storage-backends.md`, `docs/architecture/plugin/plugin-system.md`.
5c. **Phase: D18 (stale routes after the return), independent of the child** -- the leaf and its default (C-3), the timer in `internal/component/bgp/plugins/gr/`, and the new deadline of the safety timer in `internal/component/bgp/plugins/rib/`. Tests: `TestEndOfRIBWaitEndsStaleRoutesAfterReturn`, `TestReturnMovesStaleDeadlineOfStaleRoutesOnly`, `test/plugin/gr-helper-keeps-stale-after-return.ci` and `-forked.ci` (AC-15). Pages: `docs/guide/graceful-restart.md`, `docs/guide/configuration.md`, `docs/architecture/plugin/rib-storage-design.md`.
5d. **Phase: D17 (limit on a received stale time), independent of the child** -- the leaf, its default (C-1), and the one place that lowers the received value. Tests: `TestRFC9494ReceivedStaleTimeIsLimited`, `test/plugin/llgr-received-stale-time-limit.ci` (AC-13). Pages: `docs/guide/graceful-restart.md`, with the setting's syntax and an example.
5e. **Phase: D12 (refresh before the End-of-RIB), independent of the child** -- the named refusal in `pkg/plugin/rpc/` and the reactor, then the kept family in `internal/component/bgp/plugins/rib/` for every answer path and in `internal/component/bgp/reactor/` for `rib from disable`, then the word "postponed" in the three commands. Tests: `TestRefreshRefusalNameCrossesRPC`, `TestPeerGroupResetReportsPostponed`, `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`, `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`, `test/plugin/refresh-before-end-of-rib.ci` (AC-14). Pages: `docs/architecture/update-building.md`, `docs/architecture/api/process-protocol.md`, and the guide text on `clear bgp rib out`.
5g. **Phase: V2 (the two proofs of `RFC4724-4-2`), independent of both children** -- tag `TestCloseCauseReachesTheStateEvent`, write `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart`, and record the discrimination of both. The second test is shown red with `purgeAllPrevious` dropped from the NOTIFICATION branch of `onSessionDownPlan`. Then an independent audit judges the requirement again (AC-26). State on 2026-12-28: both tests are written and recorded, and the audit gave `enforced`. All of it landed in `d8c8a93e4c`.
5h. **Phase: D22 (retained routes in an election), after the LLGR egress child lands, and after its design is judged** -- in four steps, landed together, because the ranking without the token changes nothing a client sees. (1) Run the four drafts and record what each does today, and take the numbers of `TestElectionAmongLiveSourcesCostsNothingMore`. (2) The write token through the round, the forward worker and every way out, then the ranking in `bgp-rib`, then the notes on a source that an election left out, then the withdrawal of retained routes at the end of `bgp-rib`. The exclusion is written in `recoveryAdmission.settle`, under the client's table lock, so the test of the lease and the note belong there. Only the process that answers elections triggers the withdrawal, never `bgp-rr` or `bgp-rs`, which hold leases on the same sessions. Its command is already unregistered when the cleanup runs, so that fact comes from what the process declared. The cleanup writes the withdrawal itself, because a prefix owed with no elector resets the client's session (`errRecoveryOwnerGone`). (3) The start of the long-lived period: the resend left to an election, and the level check at the late projection. (4) The PATHS-LIMIT rank and the reload rule, each after `ze-test-judge` judged the existing test it changes. Tests: every D22 row of the Unit Tests and Functional Tests tables, the `.ci` ones red first and promoted from `test/draft/plugin/` as `/ze-test` says (AC-27). Pages: rows 6 and 12 of the Documentation Update Checklist.
5i. **Phase: D23 (each route once), after 5h, and after its own design is written and judged: this spec has none yet** -- `readvertiseLLGR` asks only for the neighbors that the stale mark does not reach, and a replay in progress loses no route. It must keep the resend of a long-lived stale route toward the clients of `bgp-rr` and `bgp-rs`, which 5h depends on. Tests: `test/plugin/llgr-start-sends-each-route-once.ci`, red first, and a unit test for AC-28 (b) and (c).
5j. **Phase: D24 (End-of-RIB during an election), after 5i, and after its own design is written and judged: this spec has none yet** -- a received End-of-RIB no longer holds up the worker that delivers the events of its session, and the end of a session still comes after every End-of-RIB received before it. The design first checks whether another subscriber relies on the order of the End-of-RIB and the UPDATEs. Tests: `test/plugin/gr-eor-during-departure.ci` and `-forked.ci`, red first (AC-30). The journal row `goroutine-waits-on-its-own-exit` (2026-12-28) is marked after this phase.
6. **Phase: Interop (I1's NOTIFICATION phase, and D12, D16, D17, D18 and D22), after 5h** -- extend `test/interop/scenarios/bgp-graceful-restart-frr/` with the NOTIFICATION teardown phase, add the four `bgp-gr-restart-bits` and `bgp-gr-helper-timers` scenarios, each with its checker in `internal/le/interoplab/bgp/`, confirm red with each fix reverted and green with it in place, and update `docs/architecture/testing/interop.md`.
7. **Phase: Records & Journal Closure** -- record the discrimination records of the requirements in row 9 of the Documentation Update Checklist, verify `./le rfc check` clean, and mark every owned journal row `fixed:` in Commit A. The row `announced-state-never-replayed` (2026-12-27) has no phase here yet: it needs its own design first. The row `guard-added-to-one-half-of-a-pair` (2026-12-28) is marked after phase 5h.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-8 (a), every AC-11..AC-16 and every AC-26..AC-28 and AC-30 have an implementation and a passing test (AC-26 adds proofs only) |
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
| False protocol claim | The Forwarding State bit is set for a family only under the five conditions of "The rule for F" (AC-11, AC-12); every unproven case, a failed listing included, clears it |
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
| `false-synchronization-claim` | 2026-10-31 | `retainRoutes` (`rib/rib_commands.go`) -- `gr.go` now uses `source retain-routes` (`peerMeta` + `dispatchSourceAnswer`); verify and close row in Commit A |
| `normal-state-logged-at-error.md` | 2026-12-19 | A manual `request bgp rib purge-stale` can leave `bgp-gr` reporting `doctor-bgp-gr-rib-command-failed` when it later releases the same connection -- open, fixed by D19 / AC-16 |
| `silent-fall-through.md` | 2026-12-22 | a refresh before Ze's own End-of-RIB gets an EoRR with no BoRR, or no answer (RFC 7313 Section 4) -- open, D12, AC-14 |
| `constant-reported-as-measured-state.md` | 2026-12-22 | F bit: one answer for every family in code 64 (`SetFBit`), a constant in code 71 (`parseLLGRCapValueWithOmissions`) -- open, D16 / AC-12 |
| `mandatory-algorithm-absent.md` | 2026-12-22 | no local limit on a received Long-Lived Stale Time (`enterLLGRLocked`, RFC9494-4.2-11) -- open, D17 / AC-13 |
| `requirement-applied-outside-the-case-it-names.md` | 2026-12-22 | the Restart Time plus 5 seconds, counted from the loss, ends the stale routes of a neighbor that is back (`autoExpireStale`, `grTimerMargin`) -- open, D18 / AC-15 |
| `announced-state-never-replayed.md` | 2026-12-27 | an operator's `request bgp rib mark-stale` does not reach a `bgp-rr` or `bgp-rs` client that connects later (`markStaleCommand`, `rib/rib_commands.go`) -- open, found by the second child; needs its own design here after that child lands |
| `unchanged-route-advertised-again.md` | 2026-12-28 | start of the long-lived period (`readvertiseLLGR`, `gr/gr_consecutive.go`) -- open, found by the second child; D23 / AC-28, after that child lands |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-28 | replacement election for a `bgp-rr` or `bgp-rs` client (`recoveryEligibleLocked`, `queueRecovery`) -- open, found by the second child; D22 / AC-27, designed in "D22: the design", after that child lands |
| `goroutine-waits-on-its-own-exit.md` | 2026-12-28 | the cleanup after an End-of-RIB and an election wait for each other (`onEORReceived`, `handleEOREvent`) -- open, found by reading while D22 was designed; D24 / AC-30, no design yet |

## Work Not Done

| Item | Destination spec |
|------|------------------|
| D7: Restarting Speaker forwarding-state retention against competing IGP routes during `selectionDeferral` (`RFC4724-4.1-1`, journal row `reconciler-claims-state-another-owner-installed` 2026-11-24) | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` |
| D5a, D5b, D8, D9, D10, D20, D21 and V1: the advertisement of long-lived stale routes, with AC-1 to AC-7, AC-8 (b), AC-9, AC-10, AC-17 to AC-25 and AC-29 | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-2-llgr-egress.md` |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| D12: an answer refused because Ze's End-of-RIB is not sent yet is kept per family and sent whole after it | Send the BoRR early; send the routes with no markers; hold the refresh event back from every plugin | The ordinary refresh already keeps a refused refresh. The first two break RFC 7313 Section 4, and the third can block a script that requests the End-of-RIB |
| D16: each forwarding plane registers the families it keeps, and code 64 and code 71 share one answer per family | A family list inside BGP; keep one answer for all families | A plane knows its own facts, and BGP names no plane |
| D17: a local limit, `max-stale-time`, applied when the long-lived timer starts | Refuse the peer's OPEN; no limit | RFC 9494 Section 4.2 asks for a local limit. Its default value is C-1, still a proposal |
| D11 and D16: Ze sets F for a family only when the five conditions of "The rule for F" hold. The child gathers the evidence, and this spec turns it into bits. R is the child's (D14, D15) | Keep F from this start's configuration alone; set F from the record alone; clear F for every family when one prefix is missing; keep F for as long as the grant lasts | RFC 4724 Section 4.1 allows F for a family only "if the forwarding state has indeed been preserved for that address family during the restart": a fact about the plane, not about the configuration. Ze can know each condition at the moment it builds the OPEN |
| D16: the grant lasts for the longest sum of the Restart Time and the Long-Lived Stale Time, and lands with the rule for F | Keep the Restart Time alone; list long-lived families in code 64 | A helper keeps Ze's routes for that sum (RFC 9494 Section 4.2). The decision of 2026-11-22 keeps code 64 at `0000` for a peer with `long-lived` alone |
| D18: a returned peer's stale routes stay until its End-of-RIB or until `end-of-rib-wait` ends, counted from the return | Keep the Restart Time plus 5 seconds from the loss; no limit; a timer in `bgp-rib` alone | RFC 4724 Section 4.2 limits the time before the return and leaves the time after it to an optional, configurable timer. The default is C-3, still a proposal |
| D19: an operator's purge keeps the cycle that `bgp-gr` opened, and the engine ends a retention with its own hidden command | Ignore the refusal in `bgp-gr`; answer zero for an unknown connection, or remember finished ones, in `bgp-rib`; one command for both callers | The owner of a cycle ends it, as the source `purge-stale` already leaves it to `bgp-gr`. Real refusals stay reported |
| D22: one election ranks every route Ze holds, retained ones included, and sends a retained winner under the lease `bgp-rib` already holds. The start of the long-lived period starts an election for every client that holds the route. An election never waits for the decision to retain. A prefix whose election left that source out is elected again | Rank retained routes last; withdraw and then replay; a second election in the reactor; send without a token; wait for the decision | RFC 4724 Section 4.2 and RFC 9494 Section 4.4 give the order, and FRR and BIRD do the same but for FRR's last tie-break. The lease already joins a write with a purge. An election that waited could hold up the cleanup of `bgp-gr` that it waits for |
| Split D7 into child spec `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` | Keep D7 inside this control-plane spec | D7 spans `locrib`, `sysrib`, `zefs`, and Linux/QEMU kernel forwarding verification, completely independent of BGP filter/community/interop phases |
| Split the advertisement of long-lived stale routes into `spec-bgp-graceful-restart-rfc-defects-2-llgr-egress.md` (2026-12-27) | Keep it here | This spec had grown too large for one package, and neither half needed the other. Since 2026-12-28 D22 and D23, which that child found, land here after it |

## Known Limitations

- RFC 8538 N-bit retention stays in `plan/post-release/features/spec-gr-advanced.md`.
- RFC9494-4.2-7, 4.2-9, 4.2-10, and 5-2 are already implemented in HEAD (`18b491ae23`, `26d70dfa0d`, `21587224da`, `3c2a055fd9`).
- D11 fails closed (R-8): when the child's retained-routes record failed to write at the stop, or comes back damaged, Ze advertises R with F clear even if the kernel did keep its routes, so the helpers flush them at reconnect (RFC 4724 Section 4.2). RFC 4724 Section 4.1 allows F only where preservation is known, and the record is the only evidence; the write or decode failure is reported by the child under `doctor-bgp-gr-marker`.
- One missing prefix clears F for its whole family (D11), because the bit has no finer unit. A removal that happens after the start hook ran is a change to forwarding after the restart and is not reported by the bit.
- A peer with `long-lived` alone loses Ze's stale routes when Ze is back, whatever F says in code 71 (D16). The guide gives the form that keeps them.
- `plan/post-release/features/spec-gr-advanced.md` (its AC-7 and Q-1) keeps the one wait for End-of-RIB that D18 does not end: a family whose long-lived timer ran out after the return. Ze has removed its routes by then and keeps only its state.
- The end of `bgp-rib` withdraws every retained route from the clients, also where a live source offers the prefix, until that source's route arrives again (D22, R-37).
- When the removal of the routes with NO_LLGR fails, such a route stays retained and is marked, as today, so an election can choose it (D22).
- When a process refuses, fails or times out on the end of a session, an election no longer uses the routes Ze retains from that session. A client can then lose such a route although `bgp-rib` still retains it (D22, R-38).
- When a session of a neighbor with graceful restart ends and no `bgp-rib` answers, Ze resets the session of every Established client that has the family, also one that holds no route of that neighbor (D22). Today this happens for a neighbor without graceful restart.
- A client with a PATHS-LIMIT can hold fewer paths than its limit allows until the prefix next changes, when three things meet: a delivery of the end of a neighbor's session failed, that neighbor sends several paths for the prefix, and it is back (D22).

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
RFC 9494 Section 4.4 (`RFC9494-4.4-1`) where the resend of a long-lived stale route
is left to an election.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 4.2 (`RFC4724-4.2-13`, `RFC4724-4.2-7`, D18) | The stale routes of a returned peer stay until its End-of-RIB, or until the default of `end-of-rib-wait` (C-3) ends. A peer that does not return in its Restart Time loses them then | `end-of-rib-wait` set by the operator; a family in its long-lived period keeps its own deadline | `TestEndOfRIBWaitEndsStaleRoutesAfterReturn` cases (a), (b), (c) and (e) | the same test, case (f) and the reload case, and `test/plugin/gr-helper-keeps-stale-after-return.ci` |
| RFC 4724 Section 4 (`RFC4724-4-2`, V2) | A session that ends with a NOTIFICATION, sent or received, retains no route, the routes of an earlier restart included | None: Ze does not implement the N bit of RFC 8538 | `TestCloseCauseReachesTheStateEvent` (the reason in the `down` event, sent and received), `TestRFC4724NotificationDropsRoutesRetainedFromAPriorRestart` (what `bgp-gr` does with that reason, the routes of an earlier restart included) | - |
| RFC 4724 Section 4.2 (`RFC4724-4.2-5`) and RFC 9494 Sections 4.3 and 4.4 (`RFC9494-4.4-1`), D22 | A client is sent the best route Ze holds. A retained route is equal to a fresh one in the Restart Time and loses to every fresh one in the long-lived period | `advertise-llgr-stale` and the export policy of the client decide whether it may have the winner; a PATHS-LIMIT bounds how many it gets | `TestRFC4724ElectionRanksRetainedRoute`, `test/plugin/gr-election-keeps-retained-route.ci`, `test/plugin/gr-election-moves-off-long-lived.ci` | `test/plugin/gr-election-long-lived.ci`, `TestPathsLimitElectionRanksRetainedPath` |
| RFC 4724 Section 4.1 (Forwarding State bit, D11) | Default `fib { kernel { } }` with `flush-on-stop` absent (false): a `request restart` on the same kernel boot, with the child's retained-routes record handed back valid, advertises R, and F for each family the kernel plane keeps and of which the kernel still holds every recorded prefix, until the deferral ends; every case without a valid record of this kernel boot (a `request reboot`, a stop whose running configuration flushed the kernel, a failed write, a damaged or foreign record), and a kernel that cannot be listed, advertises R with F clear | `flush-on-stop true` keeps its meaning: the kernel is flushed at stop and the next start advertises R only; when R is owed is the child's rule (D14, D15) | `TestForwardingStateBitNeedsRecordOfThisBoot` cases (a) to (d) and (f) to (k) (a cold start sets neither bit), `test/plugin/gr-restart-forwarding-bit.ci` case (a) | `TestForwardingStateBitNeedsRecordOfThisBoot` case (e), `test/plugin/gr-restart-forwarding-bit.ci` case (e) (`flush-on-stop true` -> R only) |
| RFC 9494 Section 3.1 and Section 5 (F bit of code 71, D16) | F in code 71 is set for a family only when its forwarding state was preserved, and equals F in code 64 for that family | None: whether to offer a setting that always claims preserved state is C-2 | `TestForwardingStateBitPerFamily`, `TestLLGRConfiguredValueCarriesFClear`, `test/plugin/gr-restart-forwarding-bit-per-family.ci` | `TestKernelPlaneDeclaresOnlyFamiliesItKeeps` |
| RFC 9494 Section 4.2 (`RFC9494-4.2-11`, `RFC9494-4.2-12`, D17) | A received Long-Lived Stale Time is reduced to the default of `max-stale-time` (C-1) | `max-stale-time` set higher keeps the peer's value; `0` keeps no long-lived stale routes | `TestRFC9494ReceivedStaleTimeIsLimited` case (b) | the same test, cases (a), (c), (d) and (e), and `test/plugin/llgr-received-stale-time-limit.ci` |
| RFC 7313 Section 4 (`RFC7313-4-6`, `RFC7313-4-1`, `RFC7313-4-13`) and RFC 2918 Section 4 (`RFC2918-4-3`), D12 | A refresh asked for before Ze's own End-of-RIB is answered after it, with BoRR, the routes and EoRR | `manual-eor` decides when the End-of-RIB leaves; a session without enhanced route refresh gets the routes with no marker | `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`, `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB` | the same tests, cases (d), (g) and (h), and `test/plugin/refresh-before-end-of-rib.ci` |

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
- [ ] AC-8 (a), AC-11..AC-16 and AC-26..AC-28 and AC-30 all demonstrated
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
