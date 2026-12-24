# Spec: bgp-graceful-restart-rfc-defects

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Implemented GR and LLGR must not drop RFC 9494 Section 4.3/4.6 communities, depreference non-LLGR communities, or ship without full RFC9494-4.2-6 / 4.3-2 audit verdicts and interop proof. |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`, for AC-11 and AC-12 (D11 and D16): its start hook hands the reactor the record-valid fact and the missing prefixes (its AC-9), it writes a record at every stop that opens a retention window and preserves forwarding (its AC-10), and it builds the question to the forwarding plane (its AC-16). Every other phase is independent of it |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The strict RFC re-read of `spec-rfc-requirement-quote-hand-backfill` (2026-09-27)
identified six control-plane Graceful Restart (RFC 4724) and Long-Lived Graceful
Restart (RFC 9494) defects (D1 through D6), five `weak` RFC audit verdicts (AC-4),
and one `RFC9494-4.3-2` gap, followed by a Restarting Speaker forwarding-deferral
defect (D7, 2026-11-24) and six control-plane journal rows.

A full HEAD verification on 2026-11-26 confirmed that D1, D2, D3, D4, and D6,
four of the five AC-4 verdicts (`RFC4724-4-2`, `RFC9494-4.2-8`, `RFC9494-4.3-1`,
`RFC9494-4.3-3`), the `RFC9494-4.3-2` `{gap}` removal, and four of the six
control-plane journal rows have ALREADY landed in HEAD (retired below into
`## Existing Mechanisms` with exact symbol and audit proof).

D7 (RFC 4724 Section 4.1 Restarting Speaker forwarding-state retention against a
competing IGP route during `selectionDeferral`, touching the daemon unified
Loc-RIB, `sysrib`, `zefs`, and Linux/QEMU kernel verification) has been split
into its own child spec in this set,
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`
(see `## Work Not Done`).

Ownership between the two specs (re-checked 2026-12-22): this spec owns D5a,
D5b, D8 to D12, D16 to D19, V1 and I1, its acceptance criteria AC-1 to AC-16,
and every journal row in its `## Owned journal rows` table. The child owns D7,
D13 (deferral by default), D14 and D15 (when the Restart State bit is owed), its
own AC-1 to AC-16 and the journal rows it lists. No acceptance criterion or
journal row is owned by both.

The two bits a restarted Ze sends are split between the specs:

- **The Restart State bit (R)** is the child's. It follows the restart, not a
  time window.
- **The Forwarding State bit (F)** is this spec's: D11 says what evidence it
  needs, D16 decides it per family. The evidence comes from the child: the
  record-valid fact and the recorded prefixes that the kernel lost (its AC-9),
  and a record at every stop that opens a retention window and preserves
  forwarding (its AC-10). The child also builds the question that finds the lost
  prefixes, `registry.ForwardingStateHeld`, with its tests (its AC-16). This spec
  reads the answer and asks nothing itself.

This spec now owns the remaining open BGP control-plane GR/LLGR work:

| ID | RFC section | Verbatim quote | Producer | What Ze still does wrong at HEAD (2026-11-26) |
|----|-------------|----------------|----------|----------------------------------------------|
| D5a | RFC 9494 Section 4.3 (RFC9494-4.3-2) | "The LLGR_STALE community MUST NOT be removed when the route is further advertised." | `internal/component/bgp/filterapi/filterapi.go`, `internal/component/bgp/plugins/gr/register.go`, `internal/component/bgp/plugins/filter_community/handler.go`, `internal/component/bgp/plugins/filter_community/config.go`, `internal/component/bgp/plugins/filter_community/filter.go`, `internal/component/bgp/reactor/filter_library.go::evaluateLibraryChain` | Three remaining gaps after commit `eeb7041f6a`: (1) `filter_community/handler.go` hardcodes `llgrStaleWire` (`0xFFFF0006`) instead of reading a `filterapi` preserved-community registry that `bgp-gr` populates from `init()`, coupling `filter_community` to an LLGR constant; (2) `filter_community/config.go::parseCommunityDefinitions` and `filter.go::ingressStripCommunities` still include `0xFFFF0006` in code-8 strip sets (emitting a redundant `FilterModify` remove op on ingress); (3) `reactor/filter_library.go::evaluateLibraryChain`'s raw-override branch returns `run.sets.Raw()` without restoring a registered preserved community that the raw override dropped on import (where `runFinalJudges` does not run) or on an export chain where `llgr-egress` is not inserted or the route is below `llgrStaleLevel` (the 2026-10-14 decision row of `docs/guide/graceful-restart.md`: preservation is "unconditional on presence") |
| D5b | RFC 9494 Section 4.6 (RFC9494-4.6-2) | "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes." | `internal/component/bgp/policyview/register.go`, `internal/component/bgp/plugins/gr/gr_filter.go::grFilterDecls`, `llgrEgressVerdict`, `internal/component/bgp/reactor/reactor_api_forward.go`, `internal/component/bgp/reactor/forward_rs.go`, `internal/component/bgp/reactor/stale_readvertise_chain.go::evaluateStaleForwardWholeChain`, `internal/component/bgp/filterapi/filterapi.go`, `internal/component/bgp/plugins/filter_community/handler.go::genericCommunityHandler`, `internal/component/bgp/reactor/policy_dryrun.go::wireModVerb` | `gr_filter.go::llgrEgressVerdict` adds `NO_EXPORT` (`65535:65281`) inside the export chain run; the three rails that run that chain on a received route (the live forward rail in `reactor_api_forward.go`, the route-server rail in `forward_rs.go`, and the stale readvertise rail `evaluateStaleForwardWholeChain`, which `sendStaleReadvertiseAttempt` and the replay transition call) then call `applyFactsSendCommunity` on top of the chain's result, recording `AttrModSuppress` on code 8 for a peer with `send-community none` or a list omitting `standard`; `genericCommunityHandler` preserves only `LLGR_STALE` on `Suppress`, silently dropping Section 4.6 `NO_EXPORT`. The stale readvertise rail is the one that carries most LLGR-stale routes, because it is the rail that re-sends a source's routes when it enters LLGR |
| D8 (journal) | RFC 9494 Section 4.3 (RFC9494-4.3-1) | "A BGP speaker that has advertised the Long-Lived Graceful Restart Capability to a neighbor MUST perform the following upon receiving a route from that neighbor with the LLGR_STALE community or upon attaching the LLGR_STALE community itself per Section 4.2:" | `internal/component/bgp/plugins/rib/rib_commands_community.go::attachCommunityCommand`, `internal/component/bgp/plugins/rib/rib_source_commands.go::attachPhysicalSourceCommunityCommand`, `internal/component/bgp/plugins/rib/rib_sent_lifecycle.go::attachSentSourceCommunityLocked` | Both `attach-community` commands unconditionally raise `entry.StaleLevel` to `storage.DepreferenceThreshold` (2) for ANY attached 4-byte community, not only `LLGR_STALE` (`0xFFFF0006`); owned journal row `escape-hatch-scoped-wider-than-its-justification` (2026-10-18) |
| V1 (AC-4) | RFC 9494 Section 4.2 / 4.3 (RFC9494-4.2-6, RFC9494-4.3-2) | "The helper router MUST perform the procedures listed in Section 4.3." and "The LLGR_STALE community MUST NOT be removed when the route is further advertised." | `standards/rfc/audit/rfc9494/RFC9494-4.2-6.json`, `standards/rfc/audit/rfc9494/RFC9494-4.3-2.json`, `internal/component/bgp/plugins/rib/rfc9494_test.go` | `RFC9494-4.2-6` remains `weak` (tagged tests prove only self-attached depreference, not the remaining Section 4.3 procedures triggered by Section 4.2 attachment); `RFC9494-4.3-2` has discrimination records for `genericCommunityHandler` only and no independent audit verdict yet |
| I1 (interop) | RFC 4724 Section 4, RFC 9494 Section 4.3 | Real-daemon proof of NOTIFICATION flush (D1) and received LLGR_STALE handling (D3/D4/D5) | `test/interop/scenarios/bgp-graceful-restart-frr/`, `test/interop/scenarios/bgp-llgr-stale-received-frr/`, `internal/le/interoplab/bgp/`, `docs/architecture/testing/interop.md` | `bgp-graceful-restart-frr` still excludes NOTIFICATION teardown, and no `bgp-llgr-stale-received-frr` interop scenario exists yet |
| D9 (journal) | RFC 9494 Section 4.3 (RFC9494-4.3-2) | "The LLGR_STALE community MUST NOT be removed when the route is further advertised." | `bgp-rib` pending-desired rows (`pendingDesiredEntry`, `RIBManager.pendingStaleLevelLocked`); source `mark-stale` and `attach-community` (`rib_source_commands.go`) | A route that export policy withdrew before its source entered LLGR waits as a pending-desired row holding the stale level and input copied at withdrawal. Source `mark-stale` and `attach-community` walk only the received paths and the sent inventory (`ribOut`), so a restore during LLGR (a ROUTE-REFRESH answer, `clear bgp rib out`, the selected refresh's Configured phase) sends the route without `LLGR_STALE` and at its old stale level; owned journal row `value-computed-once-never-refreshed` (2026-12-04) |
| D10 (found 2026-12-08) | RFC 9494 Section 4.6 (RFC9494-4.6-2) and RFC 1997 | "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes." | `internal/component/bgp/policyview/treatment.go::MustRegisterTreatment`, `internal/component/bgp/policychain/sets_treatment.go::treatmentsSettable`, `applyExternalTreatment`, `internal/component/bgp/policychain/chain.go` (the member compile that fills `treatmentSettable`), `internal/component/bgp/config/register.go::exportSettable` | A treatment is registered with no owner, and `treatmentsSettable` lets ANY external filter at `bgp export` set every registered treatment, unlike attribute numbers, whose `attributeNumbersSettable` accepts a set only from a filter of the owning plugin. Registering D5b's `attach-no-export` as it stands would let any third-party export filter attach a NO_EXPORT that survives `send-community none`, toward any destination and for any route, outside the Section 4.6 case that justifies it |
| D11 (handed here by the child, 2026-12-08) | RFC 4724 Section 4.1 | "Unless allowed via configuration, the "Forwarding State" bit for an address family in the capability can be set only if the forwarding state has indeed been preserved for that address family during the restart." | `internal/component/bgp/config/loader.go::consumeGRMarker`, `readGRMarker`; `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor`; `internal/component/plugin/registry/registry.go::ForwardingStatePreserved` | `consumeGRMarker` sets `ForwardingPreserved` from `registry.ForwardingStatePreserved` over THIS start's configuration alone. After a `request reboot` (the kernel boots again and holds none of Ze's routes) or after a stop whose running configuration flushed the kernel (`flush-on-stop` true, then a full-store restore or an edited configuration that sets it false), Ze comes back with the marker's Restart State bit and advertises the Forwarding State bit over an empty kernel table, so every helper keeps forwarding on routes Ze no longer has |

The owner decisions these defects rest on are the decision rows of
`docs/guide/graceful-restart.md` (2026-10-14, records
`plan/records/ruling-llgr-stale-preserved-unconditionally.md` and
`plan/records/ruling-llgr-no-export-survives-send-community.md`); the spec cites
them in `## Design documents` and copies neither. Because
`gr_egress.go::LLGREgressFilter` runs inside `gr_filter.go::evaluateLLGREgress`
and communicates with the reactor across the `filter-update` boundary (internal
and forked) through a registered `policyview.Treatment`
(`TreatmentAttachNoExport`, owned by `bgp-gr` under D10) rather than through
`LLGREgressFilter`'s own `AttrModAdd` op, the two RFC9494-4.6-2 tagged units in
`gr/rfc9494_gr_egress_test.go` are not modified, and no owner question remains.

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

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, registration over enumeration
  → Constraint: every plugin filter and forwarding treatment works identically internal and forked; no plugin hardcodes another plugin's protocol constant when a registry belongs in `filterapi`
- [ ] `ai/doors/bgp-engine.md` - BGP engine filter pipeline, `filterapi`, `policyview`, `policychain`, reactor forward rails
  → Constraint: plugin filters cross `filter-update` on both transports; per-destination forwarding treatments travel in `egressStepResult.treatments` (`policyview.Treatment`), never via process-local globals
- [ ] `ai/doors/bgp-plugins.md` - `bgp-gr`, `bgp-filter-community`, `bgp-rib`
  → Constraint: Stage 1 declarations (`grFilterDecls`) and compiled `registry.Registration` (`register.go`) must agree; no plugin imports another plugin's package
- [ ] `ai/doors/le-tooling.md` - functional `.ci` and Docker interop tests
  → Constraint: new interop scenario directories are named, never numbered, and must register a checker in `internal/le/interoplab/bgp/`
- [ ] `docs/architecture/core-design.md` - Section 9 (Policy Filter Chain, `AttrOp` actions, `policyview.Treatment`)
  → Constraint: `AttrOp` stays 32 bytes (`Action` is one byte of the closed action vocabulary); `AttrModAttach` uses that existing `Action` byte and adds no field
- [ ] `docs/architecture/api/architecture.md` - BGP route filter pipeline
  → Constraint: filter modification handlers are registered by attribute code in `filterapi` and invoked by `buildModifiedPayload`
- [ ] `docs/architecture/bgp/structural-forwarding.md` - route-server forward rail (`forward_rs.go`)
  → Constraint: `forward_rs.go`, `reactor_api_forward.go` and the stale readvertise rail (`evaluateStaleForwardWholeChain`) must apply `TreatmentAttachNoExport` identically beside `applyFactsSendCommunity`, through one helper
- [ ] `docs/architecture/plugin/rib-storage-design.md` - community attach/delete and sent lifecycle inventory
  → Constraint: `attach-community` raises `StaleLevel` to `DepreferenceThreshold` only for `LLGR_STALE` (`0xFFFF0006`)
- [ ] `docs/architecture/testing/interop.md` - `bgp-graceful-restart-frr` and BGP interop suite discovery
  → Constraint: update the `bgp-graceful-restart-frr` description when adding its NOTIFICATION phase, and document `bgp-llgr-stale-received-frr`
- [ ] `docs/guide/graceful-restart.md` - user guide for GR/LLGR readvertisement and community preservation
  → Constraint: document Section 4.6 IBGP `NO_EXPORT` surviving `send-community none` and unconditional `LLGR_STALE` preservation across raw overrides

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4724.md`, `standards/rfc/short/rfc9494.md`, `standards/rfc/full/rfc9494.txt` Sections 4.2, 4.3, and 4.6
  → Constraint: RFC 9494 Section 4.3 binds preservation of `LLGR_STALE` unconditionally ("MUST NOT be removed when the route is further advertised"); Section 4.6 binds `NO_EXPORT` attachment ("MUST be attached to the stale routes") on internal partial deployment; Section 4.3 depreference on self-attachment applies to `LLGR_STALE` alone
  → Constraint: RFC scope is frozen: no enrolment of new RFCs, and `standards/rfc/short/rfc8538.md` stays blocked

**Key insights:**
- D1, D2, D3, D4, and D6 are already implemented and `enforced` in HEAD; only D5a (registration + strip-set + raw-override restoration, the 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md`), D5b (Section 4.6 `NO_EXPORT` surviving `send-community` Suppress, the 2026-10-14 NO_EXPORT decision row of the same page), D8 (`attach-community` depreference scoped to `LLGR_STALE`), D9 (pending-desired rows during LLGR), D10 (treatment owner), D11 and D16 (Forwarding State bit), D12 (refresh before End-of-RIB), D17 (limit on a peer's stale time), D18 (stale routes after the return), D19 (purge by hand), the `RFC9494-4.2-6` / `RFC9494-4.3-2` audit verdicts, and the six Docker interop proofs remain.
- Because `llgr-egress` runs inside `runEgressPolicyChain` over `filter-update` (internal and forked) and `applyFactsSendCommunity` runs afterward in `reactor_api_forward.go`, `forward_rs.go` and `stale_readvertise_chain.go::evaluateStaleForwardWholeChain`, carrying Section 4.6 `NO_EXPORT` protection as a registered `policyview.Treatment` (`TreatmentAttachNoExport`) works across both transports AND leaves `gr_egress.go::LLGREgressFilter` and its RFC9494-4.6-2 tagged tests unchanged.
- `internal/component/bgp/config/register.go::exportSettable` already derives settable export treatments from `policyview.TreatmentFields()`, so registering `TreatmentAttachNoExport` from `gr/register.go::init()` requires zero central-list edits. What `exportSettable` lets an export filter set is not what the chain accepts from it: like an attribute number, a treatment owned by `bgp-gr` is accepted only from a `bgp-gr` filter (D10), or any plugin could force NO_EXPORT past `send-community none`.
- The Forwarding State bit is a claim about the forwarding plane across the restart. The child spec's retained-routes record, bound to the kernel boot, says what the stop left; the kernel table, read before the first plugin tier, says whether it is still there (D11).

## Current Behavior (MANDATORY)

**Source files read (verified at HEAD on 2026-11-26):**
- [ ] `internal/component/bgp/filterapi/filterapi.go` - declares `AttrModSet`, `AttrModAdd`, `AttrModRemove`, `AttrModPrepend`, `AttrModSuppress`, `AttrModReplaceNLRI`, `LastSetOrSuppress`, `RegisterAttrModHandler`; holds no `AttrModAttach` and no preserved-community registry
- [ ] `internal/component/bgp/plugins/gr/register.go` - registers `bgp-gr`, its `fieldStale` metadata, `grFilterDecls`, `grInsertions`, and `llgr-stale`/`no-llgr` community names; registers no preserved community in `filterapi`
- [ ] `internal/component/bgp/plugins/gr/gr_filter.go` - `grFilterDecls` declares `llgr-ingress` and `llgr-egress` (`Readvertise: true`, `JudgesFinal: true`); `evaluateLLGREgress` calls `LLGREgressFilter` and `llgrEgressVerdict` translates its ops to `rpc.FilterSet` (`community add "65535:65281"`, `local-preference set 0`); emits no forwarding treatment for `NO_EXPORT`
- [ ] `internal/component/bgp/plugins/gr/gr_egress.go` - `LLGREgressFilter` (threshold `llgrStaleLevel = 2`, Q-2) and `advertisedStaleLevel` (`meta["stale"]` + `MetaKeyRebuilt` calling `llgrStaleFromSource`); already landed and `enforced` for RFC9494-4.3-3 and RFC9494-4.6-2
- [ ] `internal/component/bgp/plugins/gr/gr_ingress.go`, `gr.go`, `gr_state.go`, `gr_capability.go` - D1 (`ReasonForbidsRetention`), D2 (`reconnectKeepsFamily`, Q-1 AND), D3 (`LLGRIngressFilter`, `llgrStaleFromSource`), and GR capability tuple emission (`parseGRCapValue`) are all landed and `enforced` in HEAD
- [ ] `internal/component/bgp/policyview/register.go` - declares `FieldPreserveOpaqueAttributes` and `TreatmentPreserveOpaqueAttributes = MustRegisterTreatment(...)`; `internal/component/bgp/config/register.go::exportSettable` automatically exposes every `policyview.TreatmentFields()` entry on `bgp export`
- [ ] `internal/component/bgp/plugins/filter_community/handler.go` - `genericCommunityHandler` hardcodes `llgrStaleWire = [4]byte{0xFF, 0xFF, 0x00, 0x06}` and exempts it on Suppress, Set, and Remove; ignores any `AttrModAttach` action and drops `NO_EXPORT` on `AttrModSuppress`
- [ ] `internal/component/bgp/plugins/filter_community/config.go`, `filter.go`, `community_filter.go` - `parseCommunityDefinitions` builds one `wireValues` slice used for both `tag` and `strip`; `ingressStripCommunities` strips `0xFFFF0006` in `ingressFilter`, causing `rewriteVerdict` to emit a `FilterSetActionRemove` that `genericCommunityHandler` later ignores
- [ ] `internal/component/bgp/reactor/filter_library.go` - `evaluateLibraryChain` returns `run.sets.Raw()` directly when a chain member supplies a raw UPDATE override, without checking whether the input carried a preserved community that the override removed
- [ ] `internal/component/bgp/reactor/reactor_api_forward.go`, `forward_rs.go` - both call `applyFactsSendCommunity(facts, &mods)` after `runEgressPolicyChain` / `runsExportChain` on top of `exportWireOverride`; both read `treatments` for `TreatmentPreserveOpaqueAttributes`, neither checks a `NO_EXPORT` attachment treatment
- [ ] `internal/component/bgp/reactor/reactor_api_batch.go`, `stale_readvertise_chain.go` - corrected 2026-12-08: `sendStaleReadvertiseUnit` retries `sendStaleReadvertiseAttempt`, which for a received-rail route (`wireu.PrePolicyRailForward`) calls `evaluateStaleForwardWholeChain`; the replay transition (`replay_transition.go`) calls it too. That function runs the export chain over the route's pre-policy input, reads the chain's `treatments` (it already applies `TreatmentPreserveOpaqueAttributes`), and calls `applyFactsSendCommunity(destFacts, &mods)` after it, exactly as the two forward rails do. The earlier claim that this rail never calls `applyFactsSendCommunity` was wrong. A stale originated route (`buildStaleOriginatedPrePolicy`) is not rebuilt through `applySendCommunityMask`: `git grep` finds that mask applied only by `applyFactsSendCommunity` (three rails) and by `applySendCommunityFilter`, which has no caller
- [ ] `internal/component/bgp/policyview/treatment.go`, `internal/component/bgp/policychain/sets_treatment.go`, `sets_attribute_numbers.go`, `chain.go` - `MustRegisterTreatment(field)` takes no owner; `treatmentsSettable(attachment, reference)` returns every registered treatment the attachment lets a filter set (`policy.CheckDeclaredFilter`), with no owner test; `applyExternalTreatment` refuses only an undeclared field, a field outside that mask, an action other than `set` or a value other than `true`. `attributeNumbersSettable(attachment, reference, plugin)` skips an attribute whose `Owner()` is not `plugin`, and `applyExternalAttributeNumber` refuses its set with "sets <field>, which only a filter of <owner> may set at this attachment". The chain compile fills both masks per external member. `preserve-opaque-attributes` is the one treatment today, set by `bgp-rs:transparency` and documented as settable by any filter in a destination's export chain (`docs/architecture/bgp/structural-forwarding.md`, `docs/architecture/api/capability-contract.md`)
- [ ] `internal/component/bgp/config/loader.go`, `internal/component/bgp/reactor/peer_gr_flags.go`, `peer.go`, `internal/component/plugin/registry/registry.go`, `internal/plugins/fib/kernel/register.go` - `consumeGRMarker` consumes the marker and, on an unexpired grant, calls `SetRestartUntil(expiry)` and `SetForwardingPreserved(registry.ForwardingStatePreserved(tree))`, the tree being this start's configuration; `ForwardingStatePreserved` ORs each registration's `PreservesForwardingState`, and `fib-kernel`'s `preservesForwardingState` answers true for a written `fib { kernel { } }` with `flush-on-stop` absent or false. `pluginCapabilitySnapshot` passes the window and that flag to `restartFlagsFor`, which sets R inside the window and F when the flag is true, on every family of the capability. Nothing asks whether the previous run's stop kept the routes, whether the kernel that holds them is the one running now, or whether they are still in its table
- [ ] `internal/plugins/fib/kernel/backend_linux.go`, `fibkernel.go` - `listZeRoutes` lists every protocol-250 (`rtprotZE`) route of every table in one netlink dump, leaving out the private MPLS push-context tables, and answers an error when the dump fails; `startupSweep` calls it when `fib-kernel` starts and marks each listed prefix stale (`retained`, `staleTables`). Nothing reads the kernel's table before that, so no answer about it exists when BGP's start hook runs
- [ ] `internal/component/bgp/reactor/policy_dryrun.go` - `wireModVerb` maps each `AttrMod*` action to a string; has no case for `AttrModAttach`
- [ ] `internal/component/bgp/plugins/rib/rib_commands_community.go`, `rib_source_commands.go`, `rib_sent_lifecycle.go` - `attachCommunityCommand` (in its `ModifyFamilyAllKeyed` callback over received entries) and `attachPhysicalSourceCommunityCommand` (once for received entries, once for sent entries) unconditionally set `entry.StaleLevel = storage.DepreferenceThreshold` for any 4-byte community; `attachSentSourceCommunityLocked` (its `level < storage.DepreferenceThreshold` guard) skips received entries with `level < storage.DepreferenceThreshold` before attaching to sent copies and copying `entry.StaleLevel`

**Behavior to preserve:**
- All landed D1, D2, D3, D4, and D6 behaviors and their `enforced` RFC audit verdicts (`RFC4724-4-2`, `RFC9494-4.2-8`, `RFC9494-4.3-1`, `RFC9494-4.3-3`, `RFC9494-4.6-2`).
- Ordinary `AttrModAdd` on code 8 (`filter_community` `community { tag }`, policy `community-add`) is still dropped by a `send-community` Suppress (`none`, `extended`, `large`) or a Set.
- A route without `LLGR_STALE` sent to a `send-community none` peer still carries no `COMMUNITIES` attribute unless Section 4.6 partial deployment applies.
- `filter_community` `community { tag }` still appends every configured value (including `65535:6` if an operator explicitly configures a tag set naming it).
- `genericCommunityHandler` keeps zero-copy `p.Keep` fragments and zero-allocation fast paths; `AttrOp` stays 32 bytes.
- `gr_egress.go::LLGREgressFilter` keeps its existing `AttrModAdd` op and both RFC9494-4.6-2 tagged units in `gr/rfc9494_gr_egress_test.go` stay untouched.

**Behavior to change:**
- D5a: `bgp-gr` registers `LLGR_STALE` (`0xFFFF0006`) as a preserved standard community via `filterapi`; `genericCommunityHandler`, `filter_community` code-8 strip sets, and `evaluateLibraryChain`'s raw-override branch (both import and export) preserve every registered community unconditionally on presence (the 2026-10-14 LLGR_STALE row of `docs/guide/graceful-restart.md`).
- D5b: `bgp-gr`'s `llgr-egress` sets `TreatmentAttachNoExport` on Section 4.6 IBGP delivery; the three rails that apply `send-community` after the export chain (live forward, route server, stale readvertise) record `AttrModAttach` for `NO_EXPORT` on code 8; `genericCommunityHandler` emits `AttrModAttach` values (deduplicated) after Suppress, Set, and Remove/Add; `wireModVerb` prints `"attach"` (the 2026-10-14 NO_EXPORT row of `docs/guide/graceful-restart.md`).
- D10: every treatment is registered with its owner. `MustRegisterTreatment` takes the owner beside the field, as `MustRegisterAttributeNumber` does, and refuses an empty one. The owner is either a plugin name, and then only that plugin's filters may set the treatment, or the one named value meaning "any filter at `bgp export`", which `preserve-opaque-attributes` keeps so its documented surface is unchanged. `attach-no-export` is owned by `bgp-gr`. `treatmentsSettable` takes the member's plugin, as `attributeNumbersSettable` does, and leaves out a treatment another plugin owns; `applyExternalTreatment` refuses such a set with the refusal shape of attribute numbers, naming the owner and the fix.
- D11: the Forwarding State bit reports what the forwarding plane kept across the restart, not what this start's configuration predicts. The five conditions are under "The rule for F" in the Task. The evidence is the child's record, which is written only at a stop whose running configuration preserved forwarding state, so it says what the stop left in the kernel. Its boot identity says that the same kernel still runs. The child's listing, taken before the first plugin tier, says which recorded prefixes were removed since. The record names the route table and the family of each prefix, so a missing prefix clears F for its own family alone. A record without a prefix has nothing missing. When the kernel cannot be listed, every recorded prefix counts as missing. The Restart State bit is the child's.
- D8: `attachCommunityCommand`, `attachPhysicalSourceCommunityCommand`, and `attachSentSourceCommunityLocked` raise `StaleLevel` to `storage.DepreferenceThreshold` only when attaching `attribute.CommunityLLGRStale` (`0xFFFF0006`).
- D9: source `mark-stale` and `attach-community` also walk the source's pending-desired rows, matched by the same owner and connection scoping they apply to the sent inventory (`matchesSent`), raising the row's stale level and attaching the community to the attributes the row's restore sends, the way `attachSentCommunity` does for a sent copy, under D8's rule (only `LLGR_STALE` raises the level to `storage.DepreferenceThreshold`). A restore of such a row then carries the stale level and `LLGR_STALE` that a never-withdrawn copy of the same route carries, and `pendingStaleLevelLocked` needs no change. Chosen over recomputing at restore time: the stale level is written only by those two commands, and at restore nothing else holds it (`sentSourceState` answers only whether the copy is current and the received `LLGR_STALE` flag).
- V1 & I1: full `RFC9494-4.2-6` and `RFC9494-4.3-2` audit verdicts (`enforced`), `llgr-stale-community-preserved.ci` (+ `-forked.ci`), `bgp-graceful-restart-frr` NOTIFICATION phase, and `bgp-llgr-stale-received-frr` interop scenario.
- D12: a refresh that comes before Ze sent its End-of-RIB for a family is answered in full once that End-of-RIB is sent, whoever asked: the peer, `clear bgp rib out`, `clear bgp rib out-excluding-owner` or `request bgp reset peer-group soft out`. The three commands say which families they postponed.
- D16: the Forwarding State bit is decided per family, and code 64 and code 71 carry the same answer. The grant lasts for the longest sum of a Restart Time and a Long-Lived Stale Time.
- D17: `max-stale-time` limits how long Ze keeps a peer's long-lived stale routes, whatever the peer asked for.
- D18: a peer that is back within its Restart Time keeps its stale routes until its End-of-RIB, or until `end-of-rib-wait` ends, counted from the return.
- D19: the operator's `purge-stale` keeps the restart cycle that `bgp-gr` opened, so the later commands of `bgp-gr` are answered and no failure is reported. The engine ends a retention with its own hidden command, `purge-retained`.

## Existing Mechanisms (MANDATORY)

Every mechanism already in HEAD (including retired D1, D2, D3, D4, D6, and
already-fixed journal items verified on 2026-11-26):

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
| D1 (retired): NOTIFICATION close forbids retention | `internal/component/bgp/reactor/peer_close.go::sessionCloseFor`; `pkg/plugin/rpc/enums.go::ReasonNotification`, `ReasonForbidsRetention`; `internal/component/bgp/plugins/gr/gr.go::handleStructuredState`, `handleStateEvent`; `standards/rfc/audit/rfc4724/RFC4724-4-2.json` (`enforced`) | Reactor emits `rpc.ReasonNotification` on sent or received NOTIFICATION; both GR state handlers enforce `ReasonForbidsRetention`, flushing routes instead of retaining. Six tagged units prove both polarities | Does not apply for code (already landed and `enforced`); extends interop proof only (`bgp-graceful-restart-frr` NOTIFICATION phase) |
| D2 (retired): per-family LLGR reconnect F-bit validation | `internal/component/bgp/plugins/gr/gr_state.go::onSessionReestablished`, `reconnectKeepsFamily`; `standards/rfc/audit/rfc9494/RFC9494-4.2-8.json` (`enforced`) | Captures `inLLGRPeriod` before timer updates and enforces Q-1 (AND of GR and LLGR F-bits for LLGR-period families; RFC 4724 alone for GR-period families). Seven tagged units prove all bullets and negative polarities | Does not apply (already landed and `enforced`) |
| D3 (retired): received `LLGR_STALE` depreference | `internal/component/bgp/plugins/gr/gr_ingress.go::LLGRIngressFilter`, `llgrStaleFromSource`; `gr_filter.go::evaluateLLGRIngress`; `internal/component/bgp/plugins/rib/storage/routeentry.go::ReceivedLLGRStale`, `AdvertisedStaleLevel`; `test/plugin/llgr-stale-received-depreferenced.ci` (+ `-forked.ci`, `llgr-stale-kept-after-community-strip.ci`); `standards/rfc/audit/rfc9494/RFC9494-4.3-1.json` (`enforced`) | Inserted `llgr-ingress` (priority 50) marks routes received with `LLGR_STALE` from an LLGR-advertised session at stale level 2 before operator import policy; RIB keeps `ReceivedLLGRStale` distinct from retention `StaleLevel` | Does not apply for code (already landed and `enforced`); extends interop proof (`bgp-llgr-stale-received-frr`) |
| D4 & D6 (retired): `LLGREgressFilter` across all rails at threshold 2 | `internal/component/bgp/plugins/gr/gr_egress.go::LLGREgressFilter`, `advertisedStaleLevel`; `gr_filter.go::evaluateLLGREgress`; `internal/component/bgp/plugins/rib/sent_owner.go::sentSourceState`; `internal/component/bgp/reactor/reactor_api_relay.go::buildRelayUpdate`; `standards/rfc/audit/rfc9494/RFC9494-4.3-3.json` (`enforced`) | Threshold `llgrStaleLevel = 2` (Q-2) passes level-1 GR routes through; live forward, RS forward, RIB peer-up/refresh replay, and relay rebuilt rails all deliver or recover stale level 2 and withhold from EBGP non-LLGR peers | Does not apply for D4/D6 decision (already landed and `enforced`); extends `gr_filter.go::llgrEgressVerdict` for D5b and adds interop scenario `bgp-llgr-stale-received-frr` |
| D5 partial: code-8 community handler & `JudgesFinal` export pass | `internal/component/bgp/plugins/filter_community/handler.go::genericCommunityHandler` (commit `eeb7041f6a`); `internal/component/bgp/plugins/gr/gr_filter.go::lostLLGRStale`; `internal/component/bgp/reactor/filter_library.go::runFinalJudges` | `genericCommunityHandler` preserves hardcoded `llgrStaleWire` across Suppress, Set, and Remove (covering `bgp-filter-community:ingress` via `rewriteVerdict` as well as egress); `llgr-egress` (`JudgesFinal: true`) restores `LLGR_STALE` on LLGR-governed export rewrites | Extends: replaces hardcoded `llgrStaleWire` with `filterapi` preserved-community registry, exempts preserved values from code-8 strip sets at config parse, restores preserved values on raw overrides in `evaluateLibraryChain`, and adds `AttrModAttach` for D5b |
| Forwarding treatments across `filter-update` | `internal/component/bgp/policyview/register.go::TreatmentPreserveOpaqueAttributes`; `internal/component/bgp/policyview/treatment.go::MustRegisterTreatment`; `internal/component/bgp/config/register.go::exportSettable`; `internal/component/bgp/reactor/reactor_api_forward.go`; `internal/component/bgp/reactor/forward_rs.go` | Export chain members set registered `policyview.Treatment` flags across both internal and forked transports; `egressStepResult.treatments` delivers the bitmask to both forward rails | Extends: registers `TreatmentAttachNoExport` so `llgr-egress` signals Section 4.6 `NO_EXPORT` attachment to the three rails that apply `send-community` without breaking process isolation or editing `LLGREgressFilter`; the stale readvertise rail (`stale_readvertise_chain.go::evaluateStaleForwardWholeChain`) already reads `treatments` the same way and is extended with them |
| Owner-scoped settable fields | `internal/component/bgp/policyview/attribute_numbers.go::MustRegisterAttributeNumber` (owner argument, empty owner panics); `internal/component/bgp/policychain/sets_attribute_numbers.go::attributeNumbersSettable`, `applyExternalAttributeNumber`; `docs/architecture/core-design.md`, "The BGP route view" ("the chain accepts the set only from a filter of the owner") | An attribute number registers with its owner plugin (`otc` by `bgp-role`); the chain's per-member mask holds only the attributes that member's plugin owns, and a set from any other plugin's filter is refused naming the owner | Extends (D10): the treatment registry takes the same owner argument and `treatmentsSettable` the same plugin test, so `attach-no-export` is accepted only from `bgp-gr`. Chosen over a treatment-specific gate because the owner test already exists for the sibling registry and is documented |
| Restarting Speaker bits | `internal/component/bgp/config/loader.go::readGRMarker`, `consumeGRMarker`; `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor`; `internal/component/plugin/registry/registry.go::ForwardingStatePreserved`; `internal/plugins/fib/kernel/register.go::preservesForwardingState` | R from the marker's window, F from this start's configuration alone, and one answer for every family | Extends (D11, D16): F follows "The rule for F" in the Task, per family. `ForwardingStatePreserved` stays one of its conditions. R is the child's (D14, D15) |
| Retained-routes record bound to the kernel boot (child spec, not yet landed) | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`, Task items 1 and 2, Data Flow steps 1 and 4, AC-9 and AC-10; `docs/architecture/storage-backends.md`, Facts (`/proc/sys/kernel/random/boot_id`) | Written by BGP's restart preparation at every stop that opens a retention window while its running configuration preserves forwarding state, a header-only record when the Loc-RIB holds no BGP best (child AC-10); handed back once at the next start; decoded by the child's start hook, which hands the reactor the consumed grant, the record-valid fact and the recorded prefixes that the forwarding plane lost (child Data Flow step 4, AC-9) | Reuses (D11): the reactor reads the three. Nothing here reads the record or the boot identity again |
| Question about the routes the kernel still holds (child spec, not yet landed) | `registry.ForwardingStateHeld` and `fib-kernel`'s answer to it, child Data Flow and AC-16 | Asks every plane that preserves state, by route table and prefix, before the first plugin tier, and answers the missing prefixes. A listing that fails holds nothing | Reuses (D11): the child asks and hands over the answer. This spec adds no question and no listing |
| `AttrMod` vocabulary and dry-run display | `internal/component/bgp/filterapi/filterapi.go::AttrOp`, `LastSetOrSuppress`; `internal/component/bgp/reactor/policy_dryrun.go::wireModVerb` | Six-value `Action` byte drives progressive attribute rebuilds in `buildModifiedPayload` and dry-run rendering | Extends: adds `AttrModAttach` to the existing `Action` byte (keeping `AttrOp` at 32 bytes) and `"attach"` in `wireModVerb` |
| RIB `attach-community` commands | `internal/component/bgp/plugins/rib/rib_commands_community.go::attachCommunityCommand`; `internal/component/bgp/plugins/rib/rib_source_commands.go::attachPhysicalSourceCommunityCommand`; `internal/component/bgp/plugins/rib/rib_sent_lifecycle.go::attachSentSourceCommunityLocked` | Attaches a 4-byte community to stale routes and copies to sent inventory; unconditionally raises `StaleLevel` to `DepreferenceThreshold` | Extends (D8): scopes the `DepreferenceThreshold` raise to `attribute.CommunityLLGRStale` (`0xFFFF0006`) only |
| Retired journal fixes already in HEAD | `gr_state.go::onSessionDownPlan` (LLGR-only family retention; `RFC9494-4.2-1`/`4.2-2` `enforced`); `internal/component/bgp/format/decode.go::formatCapability` (`buf[2:]` header strip); `gr_capability.go::parseGRCapValue` (GR family tuples; `RFC4724-4-4` `enforced`); `adj_rib_in/rib_validation_config_test.go::TestLateReflectorClaimsExistingReplayOwner` (`NewBridgedConn`); `rib_source_mutation.go::retainPhysicalStateLocked` (`peerMeta` retention + `dispatchSourceAnswer`) | Each defect recorded in the earlier owned journal rows is already fixed in HEAD source | Does not apply for code; journal rows stay listed in `## Owned journal rows` and are verified and marked `fixed:` during closure Commit A |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a help string or a completion table elsewhere" | agrees | `bgp-gr` registers `LLGR_STALE` in `filterapi` from `gr/register.go::init()`, `TreatmentAttachNoExport` registers via `policyview.MustRegisterTreatment` and is discovered automatically by `exportSettable`, and `filter_community` carries no LLGR constant |
| `docs/architecture/api/architecture.md` | RIB Ownership | `// Design:` of `filterapi/filterapi.go`; anchored to `reactor_api_forward.go` | "The engine is a minimal BGP speaker." | agrees | Protocol policy (`bgp-gr`, `bgp-filter-community`) stays in plugins; `filterapi` and `policyview` carry only generic registration seams and `AttrModAttach` |
| `docs/architecture/core-design.md` | Policy Filter Chain | `// Design:` of `policyview/register.go`, `filter_community/*`, `reactor/filter_library.go`, `reactor_api_forward.go`, `forward_rs.go`, `policy_dryrun.go`; modified by this spec | "without `bgp-gr` in the chain nothing runs and an operator's removal stands. An import member can still strip the community before any export chain runs." | departs | Per the 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md` (cited in its own row below), RFC 9494 Section 4.3 preservation of `LLGR_STALE` is unconditional on presence rather than limited to `llgr-egress`'s `JudgesFinal` export pass: `bgp-gr` registers `0xFFFF0006` in `filterapi` at `init()`, `filter_community` preserves registered values across Suppress/Set/Remove and omits them from code-8 ingress strip sets even without `bgp-gr` in the chain, and `evaluateLibraryChain` restores dropped registered values on both import and export raw overrides; `bgp-gr:llgr-egress` stays a policy-chain member carrying `TreatmentAttachNoExport` over `filter-update` on both transports, and this spec updates `docs/architecture/core-design.md` (`Policy Filter Chain`) to reflect the departure plus `AttrModAttach`, `TreatmentAttachNoExport`, and preserved-community registration |
| `docs/guide/graceful-restart.md` | Peer Restarts | `// Design:` of `gr/gr_filter.go`, `rib/rib_source_commands.go` | "The GR plugin uses the internal `request bgp rib source` commands, always with `owner <original-owner> connection <original-connection>` before the operation's arguments." | agrees | D8 narrows `DepreferenceThreshold` inside both `attachCommunityCommand` and `attachPhysicalSourceCommunityCommand` without changing command grammar or owner/connection scoping, and D18 sends the existing source `mark-stale` once more at the return; this spec updates the guide for Section 4.6 `NO_EXPORT` and raw-override preservation |
| `docs/guide/graceful-restart.md` | Fail-Safe | `// Design:` of `gr/gr_filter.go`; modified by this spec | "The timer keeps running after the peer reconnects" | departs | D18: the return moves the deadline of that timer to `end-of-rib-wait` plus 5 seconds, counted from the return. The page says what the code does today and records no decision of Thomas. This spec updates it |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | `// Design:` of `rib/rib_commands_community.go`; modified by this spec | "keeps its own Restart Time plus five seconds." | departs | D18: this stays true until the session is back. From the return the family keeps its stale routes for `end-of-rib-wait` plus 5 seconds. This spec updates the page |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | `// Design:` of `rib/rib_query_retained.go`; modified by this spec | "retention or an operator purges the last stale path, even with no Adj-RIB-In." | departs | D19: an operator's purge ends only a cycle that an operator opened. The page describes the code and records no decision of Thomas here. This spec updates it |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | `// Design:` of `internal/component/bgp/retention/ended.go`; modified by this spec | "The engine runs `request bgp rib purge-stale` for the address." | departs | D19: the engine runs the hidden `request bgp rib purge-retained`, which also ends the cycle. The page describes the code. This spec updates it |
| `docs/architecture/wire/attributes.md` | 8. COMMUNITY (Code 8) | anchored to `filter_community/handler.go`, `reactor/filter_library.go` | "Registered community names retain their display spelling in both `String` and `AppendText`." | agrees | Standard 4-octet RFC 1997 `COMMUNITIES` wire format and registered community names (`llgr-stale`, `no-export`) are unchanged; `filterapi`'s preserved-community registry holds 4-byte wire values alongside existing attribute code-8 handling |
| `docs/architecture/meta/filter-community.md` | Ordering | anchored to `filter_community/filter.go`; modified by this spec | "The config loader places every inserted member ahead of the operator's, so `bgp-gr`'s `llgr-ingress` marks a route carrying LLGR_STALE before an operator strip can remove it, and an operator tag of LLGR_STALE marks nothing (RFC 9494 Section 4.3)." | agrees | `filter_community` keeps its declared member order so an operator `tag` of `LLGR_STALE` still marks nothing, reads `filterapi.IsPreservedCommunity` when compiling code-8 strip sets and handling code-8 mods so `LLGR_STALE` is neither stripped on ingress nor coupled via a hardcoded constant, and updates the Ordering section's wording to note the code-8 strip exemption |
| `docs/architecture/api/commands.md` | Operational Report Bus (ze-cmd:show-warnings, ze-cmd:show-errors) | anchored to `reactor/filter_library.go`, `reactor/policy_dryrun.go` | "A plugin member that rewrote the whole UPDATE body (a raw answer) is a modify with no `delta`, and its `text-after` is the body it answered, though the policy's final still decides whether the route keeps it. The result's `text-after` is the rewritten UPDATE." | agrees | Under `Query RPCs` (`ze-bgp:show-policy-test`), `wireModVerb` adds `"attach"` for `AttrModAttach` within the existing `wire-changes` `"<ATTRIBUTE> <verb>"` format, and `evaluateLibraryChain`'s raw-override preserved-community restore runs after `chain.Trace` so each member's trace `text-after` (`libraryRewriteText`) stays the body that member answered while the final result's `text-after` matches the live rewritten UPDATE (with the policy's final still deciding whether the route keeps it); under `Inter-Plugin RIB Commands (GR/LLGR)`, D8 keeps `request bgp rib attach-community` syntax unchanged while scoping stale level 2 (`DepreferenceThreshold`) to `LLGR_STALE` (preserving `level: 1=GR, 2=LLGR`) |
| `docs/architecture/api/process-protocol.md` | Event Delivery | anchored to `reactor/filter_library.go`, `reactor_api_forward.go`, `policy_dryrun.go`, `rib_source_commands.go` | "Every participant registers the messages it sends and receives at compile time (`registry.Registration`) or Stage 1 (`declare-registration`)." | agrees | `bgp-gr` shares `grFilterDecls` between compiled and Stage 1 registrations so `attach-no-export` is declared identically internal and forked; no process-protocol framing or event delivery contract changes |
| `docs/architecture/bgp/egress-attribute-rules.md` | ATOMIC_AGGREGATE policy admission | anchored to `reactor/filter_library.go`, `reactor_api_forward.go`, `forward_rs.go` | "`runLibraryChain` checks every accepting modified result, raw and typed alike." | agrees | Preserved-community restoration in `evaluateLibraryChain` runs on raw-override outputs before `runLibraryChain`'s final admission checks, leaving LOCAL_PREF, MED, AS-zero, and ATOMIC_AGGREGATE provenance rules untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | `// Design:` of `reactor/forward_rs.go`; anchored to `filter_library.go`, `reactor_api_forward.go`, `forward_rs.go` | "Each rail reads the treatment from the export chain's result (`egressStepResult.treatments`) for each destination, and keys body reuse and edit-set deduplication by it." | agrees | The live forward rail, the route-server rail and the stale readvertise rail read `TreatmentAttachNoExport` from the export chain's treatments beside `applyFactsSendCommunity` and record `AttrModAttach` into `mods`, so edit-set fingerprinting and dedup cover it automatically. This spec adds to that section that `attach-no-export` is owned by `bgp-gr`, while `preserve-opaque-attributes` stays settable by any export filter as the section says (D10) |
| `docs/architecture/buffer-architecture.md` | Executive Summary | `// Design:` of `reactor/reactor_api_forward.go` | "Ze uses a **buffer-first** architecture where BGP messages are represented as byte buffers with iterators and partial parsers." | agrees | `genericCommunityHandler` emits `AttrModAttach` and preserved `p.Keep` slices into the caller's pooled buffer through `buildModifiedPayload` with zero extra allocations and keeps `AttrOp` at 32 bytes |
| `docs/architecture/api/update-syntax.md` | Overview | anchored to `reactor/reactor_api_forward.go` | - | silent | This page specifies the `update text` and `update wire` route-injection grammar; this spec adds no keywords, attributes, or syntax to route injection commands |
| `docs/architecture/bgp/fanout-dedup.md` | The decisions | anchored to `reactor/reactor_api_forward.go` | "The fingerprint is a hint. Full equality decides." | agrees | `AttrModAttach` is an `AttrOp.Action` value inside `filterapi.ModAccumulator`, so fan-out edit-set fingerprinting and full `ModAccumulator` equality distinguish attached `NO_EXPORT` destinations automatically without bypassing equality |
| `docs/architecture/encoding-context.md` | Overview | anchored to `reactor/reactor_api_forward.go` | - | silent | This page governs per-peer negotiated capability contexts and zero-copy `ContextID` matching; this spec modifies only post-policy `COMMUNITIES` preservation/attachment and does not alter `EncodingContext` or `ContextID` comparison |
| `docs/architecture/forward-congestion-pool.md` | Invariant | anchored to `reactor/reactor_api_forward.go` | - | silent | This page governs two-tier forward buffer pool sizing and congestion backpressure; this spec does not change pool capacities, block allocation, or buffer recycling |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | anchored to `reactor/reactor_api_forward.go`, `reactor/forward_rs.go` | "On the hot path Ze **borrows** bytes (zero-copy slices) rather than copying them." | agrees | `genericCommunityHandler` keeps zero-copy `p.Keep` borrows within `buildModifiedPayload` and `communityNoExportWire` is a fixed 4-byte package array, introducing no borrowed slice that outlives its boundary |
| `docs/architecture/meta/role.md` | Keys Set | anchored to `reactor/reactor_api_forward.go` | - | silent | This page specifies RFC 9234 peer-role metadata and OTC enforcement; this spec touches neither peer roles nor `src-peer-role` metadata |
| `docs/architecture/plugin/rib-storage-design.md` | Received attribute flags | `// Design:` of `rib/rib_commands_community.go`, `rib/rib_sent_lifecycle.go`; anchored to `reactor_api_forward.go`, `rib_source_commands.go` | "Appending a community to an existing stored attribute preserves that received fact; a fresh received replacement establishes its own flags." | agrees | D8 scopes only the `entry.StaleLevel = storage.DepreferenceThreshold` raise in `attachCommunityCommand` and `attachPhysicalSourceCommunityCommand` to `LLGR_STALE`, leaving stored attribute flags, pooling, and sent provenance unchanged |
| `docs/architecture/update-building.md` | Three Paths for UPDATE Messages | anchored to `reactor/reactor_api_forward.go` | - | silent | This page specifies outbound UPDATE construction paths and cross-peer update grouping; this spec modifies only code-8 community handler actions and raw-override post-processing, leaving message framing and builder paths unchanged |
| `docs/architecture/route-selection.md` | Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2) | anchored to `reactor/forward_rs.go` | "GR/LLGR stale-level; threshold = 2. A route received carrying LLGR_STALE from a neighbor Ze sent the LLGR Capability to enters at the threshold (`extractCandidate`)" | agrees | Step 9 (`stale-deprioritized`, RFC 9494, threshold = 2) is preserved for `LLGR_STALE` (both received via `llgr-ingress` and self-attached via `attach-community` with `0xFFFF0006`); D8 scopes the `DepreferenceThreshold` raise in `attachCommunityCommand`, `attachPhysicalSourceCommunityCommand`, and `attachSentSourceCommunityLocked` to `LLGR_STALE` alone so non-LLGR `attach-community` keeps `StaleLevel` at 1 (below threshold 2) |
| `docs/architecture/cli/command-verbs.md` | The verb classes | anchored to `reactor/policy_dryrun.go` | - | silent | This page defines the CLI command verb taxonomy; this spec adds no verb and renames no command. The hidden `request bgp rib purge-retained` (D19) stands under the existing verb `request`, beside `purge-stale` |
| `docs/architecture/rib-transition.md` | Executive Summary | anchored to `reactor/policy_dryrun.go` | - | silent | This page documents the architectural move of RIB storage out of the engine into API plugins and `msg-id` cache control; this spec does not alter RIB ownership or cache-control verbs |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | `// Design:` of `internal/le/interoplab/bgp/register_llgr.go`; modified by this spec | "A scenario directory carries only declarative inputs its runner reads: `ze.conf` plus the peer configuration and argument files that topology needs. Assertions never live there. They are typed Go checkers under `internal/le/interoplab/`" | agrees | `bgp-llgr-stale-received-frr` carries only declarative peer configs (`ze.conf`, `frr.conf`, `gobgp.toml`) with its typed Go checker registered in `internal/le/interoplab/bgp/register_llgr.go`, and `interop.md` is updated alongside it |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | This spec adds no new automatic filter insertion and preserves inline `# implied:` display for existing `bgp-gr:llgr-ingress` and `bgp-gr:llgr-egress` insertions |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | `bgp-gr`, `bgp-filter-community`, and `bgp-rib` keep their registered bus declarations unchanged; no undocumented bus traffic is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | No participant bus routing or `send > to` compilation logic is altered by this spec |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | No participant `receive > from` enforcement is altered by this spec |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | No bus allow-list compilation or enforcement is altered by this spec |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | This spec touches no bus-filter compilation or commit validation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | No exclusive-role rule or bus arbitration is introduced; `bgp-gr` registers `LLGR_STALE` preservation and sets `TreatmentAttachNoExport` within its own filter evaluation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | No bus effective-filter display behavior is altered; `grFilterDecls` remains the single declaration for `bgp-gr:llgr-egress` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | This spec is pure BGP control-plane policy/community handling with no kernel-only data-plane dependency |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | This spec introduces no data-plane backend mismatch or validation path divergence |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | This spec touches no firewall or VPP configuration or verifier |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | This spec introduces no data-plane selector or backend naming |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | This spec does not touch egress next-hop rewriting or session next-hop config; `TreatmentAttachNoExport` applies only to code-8 `COMMUNITIES` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | `policychain.Sets` next-hop intent and its authoring forms remain untouched; `TreatmentAttachNoExport` uses the existing treatment bitmask alongside `TreatmentPreserveOpaqueAttributes` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Built-in `next-hop:*` engine steps are untouched; `bgp-gr:llgr-egress` stays a plugin filter step using `filter-update` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Raw-override preserved-community restoration in `evaluateLibraryChain` touches only attribute code 8 (`COMMUNITIES`), leaving next-hop provenance and trailing `next-hop:auto` intact |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Next-hop handling on import and export chains is untouched by this spec |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Trailing `next-hop:auto` scoping on forwarded vs originated routes is untouched by this spec |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | `bgp-gr`'s `llgr-ingress` and `llgr-egress` remain declared `FilterInsertions` published through the existing `filterapi.ImpliedFilter` seam |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | This spec adds no startup refusal; `community-remove ffff0006` stays accepted at config load and inert at runtime, as the 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md` rules ("No config refusal for `community-remove ffff0006`") |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | This spec introduces no kernel/VPP backend mismatch and no startup refusal |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`, both carrying keyed `list family` (`restart-time` inside `short-lived`; mandatory `stale-time` per family inside `long-lived`), with legacy `long-lived-stale-time`, top-level `restart-time`, and `family { name [...] }` removed" | agrees | `max-stale-time` (D17) stands beside `stale-time` in the family entry of `long-lived`. `end-of-rib-wait` (D18) stands beside the two containers, because it limits the routes of a neighbor whichever of them the operator writes, and it brings back none of the removed statements. A peer with `long-lived` alone still sends code 64 as `0000`, which this decision rests on: the guide gains the cost of that form and the form that avoids it (D16) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | This spec adds no selector words. The one new path, the hidden `request bgp rib purge-retained` (D19), names an action and takes the peer, as `purge-stale` does |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer." | agrees | This spec adds or modifies no pipe operation or override; `show policy test` keeps its `wire-changes` format and only gains the `attach` verb |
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
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | Adds no `request interface` command; `request bgp rib attach-community` keeps its grammar |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | `bgp-gr`, `bgp-filter-community` and `bgp-rib` are BGP and BGP-filter plugins, so they hold the boot; this spec adds no start-time exclusion and changes no `HoldsBoot` declaration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Touches no plugin boot-failure handling; the preserved-community registration is made from `init()` and cannot fail at boot |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor publishes a read-only peer list, an atomic pointer to an immutable slice of its peers" | agrees | Adds and removes no peer; both forward rails read the treatment from the export chain result and take no new lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Touches no peer-definition reporting |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Touches no reload; `send-community` changes keep their existing live or re-establishment handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no `locrib`, `sysrib` or MPLS path; D7, which does, is the child's |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no gNMI listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Adds no RIB or distribution setting on a peer; D9 acts on routes the RIB already restores, whatever the participants' `rib` blocks say |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Touches no plugin boot-failure policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Adds no process grant; `attach-no-export` is a registered treatment carried by `filter-update` on both transports |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | A Section 4.3 withhold toward an EBGP non-LLGR peer keeps the refusal class and record it has today; this spec adds no refusal class |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | AC-9 and the functional tests assert each route's own content, never an order between prefixes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Touches no next-hop resolution; D8 changes only which attached community raises the stale level |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no ExaBGP api-flow scenario; the two GR scenarios have their own checkers |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN helper scenario |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | D9 keeps each replay kind's receipt and owner rules: it changes only the stale level and communities a pending row carries into the restore, not the receipt the restore records |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | This spec adds no new engine operation; `TreatmentAttachNoExport` travels inside the existing authorized `filter-update` reply |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | No event queue or delivery behavior is changed; lossless event delivery guarantees GR/RIB state-event ordering |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | This spec does not touch FlowSpec MP_REACH next-hop emission or `flowspec-redirect-next-hop` |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | Both `bgp-graceful-restart-frr` and `bgp-llgr-stale-received-frr` are pure-BGP scenarios requiring no unrelated kernel capabilities (`KernelCapabilities` empty) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode, never its run loop" | agrees | `attach-no-export` joins `llgr-egress`'s sets inside `grFilterDecls`, a pure declaration value, so a forked `bgp-gr` queried with no daemon running declares it without starting its run loop; validation of a config against that declaration is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Adds two leaves, `max-stale-time` (D17) and `end-of-rib-wait` (D18), and changes no printer. The existing one prints them as it prints every leaf |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no grouped list and no printer form |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Adds no validation hint; `community-remove ffff0006` stays accepted at config load, as the 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md` rules |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Touches no list keying, parser refusal or `inactive:` handling |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | `max-stale-time` (D17) and `end-of-rib-wait` (D18) change `bgp-gr`'s own module, so its hash changes and the schema is compiled again |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | Puts no generated YANG file into Git |
| `standards/rfc/short/rfc9494.md` | Compliance Checklist | governing standard of `internal/component/bgp/plugins/gr` and `internal/component/bgp/plugins/filter_community` | "[RFC9494-4.3-2] [MUST NOT] The LLGR_STALE community MUST NOT be removed when the route is further advertised" | agrees | D5a keeps the community through every place that can drop it today |
| `standards/rfc/short/rfc7313.md` | Compliance Checklist | governing standard of `internal/component/bgp/reactor` and `internal/component/bgp/plugins/rib` | "[RFC7313-4-6] [MUST NOT] For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor." | agrees | D12 postpones the whole answer to a refresh, not its BoRR alone |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | Adds no `mandatory` entry |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | Changes no plugin's failure handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Changes neither command. A postponed answer (D12) leaves from the peer's own worker, outside the reactor lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | Touches no profile |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | Touches no prefix-list |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Changes no session acceptance |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Touches no listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | Changes no rail choice |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | Adds no bus message |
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
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Resolves no name |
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
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | D9 changes only the stale level and communities of pending-desired rows the RIB restores; toward a participant with `rib from disable` the RIB sends nothing, so its refresh answer stays the scripts' and configured routes, as ExaBGP answers |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no ExaBGP neighbor inspection output |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Adds no bridge config section or bridge mode |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer" | agrees | Adds no RIB or distribution setting on a peer; D8 and D9 act only on routes the RIB already holds |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | Changes no event delivery format; the UPDATE bytes a wrapper endpoint receives are those the forward rails build, now with `LLGR_STALE` and Section 4.6 `NO_EXPORT` kept where RFC 9494 requires |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Adds no flap-history suppression; the depreference D8 scopes is RFC 9494 Section 4.3's, keyed on `LLGR_STALE`, not on flaps |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Touches no re-advertisement timing or cooldown |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Keeps the candidate-family unit; a re-advertised stale route passes the same export chain and forward rail as any other send, so it carries the `LLGR_STALE` and Section 4.6 `NO_EXPORT` this spec keeps, and its content is otherwise unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Touches no link-scope publication or reader |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener" | agrees | Touches no managed listener or certificate; the `bgp-rib` fleet samples are unchanged |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "through the post-release fleet web surface" | agrees | Touches no fleet device configuration editing |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | D5a preserves a registered community on presence through `send-community`, `community-remove`, `community { strip }`, a policy Set or Suppress and a raw override on import and export, and adds no refusal for `community-remove ffff0006`; the `core-design.md` departure above is this row carried onto that page |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | D5b carries the Section 4.6 NO_EXPORT past `send-community` Suppress on all three rails that apply it, as this spec's own defect (no journal row), and D10 keeps that power with `bgp-gr` alone |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Touches no interface command, shell or CLI |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | Adds and reshapes no operational subject: `show policy test` gains only the `attach` verb inside its existing `wire-changes` strings, and the tests read FRR's RIB or the `.ci` peer's received bytes, never a new Ze view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Server-side indexed narrowing uses" | agrees | Adds no pipe and no path-baked `status`, `summary`, `brief` or `detail` subcommand |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Ze uses horizontal columns when they fit and switches to transposed layout" | agrees | Changes no renderer and no structured payload |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Adds no answer keyed by identity and touches no decoration pipe |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` holds the configured peer name" | agrees | Touches no peer-row command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | Changes no route row; D8 and D9 change the stale level and communities a stored route carries, which that row already shows under `attributes` |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "an OTC Attribute a route already carries is never rewritten or stripped" | agrees | The raw-override restore edits code 8 alone and leaves an OTC Attribute as the override wrote it; D10 gives treatments the owner rule `otc` already has under `bgp-role` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | `max-stale-time` (D17) and `end-of-rib-wait` (D18) belong to graceful restart, so `bgp-gr`'s own module defines them. The treatment owner is a registration argument, not configuration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Touches no BFD leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | Touches no BFD client grammar |
| `docs/architecture/core-design.md` | The BGP route view | relied on, and modified by this spec (D10) | "the chain accepts the set only from a filter of the owner" | agrees | D10 applies the same owner test to forwarding treatments, and this spec adds a bullet to the section saying so: `attach-no-export` is accepted only from a `bgp-gr` filter, `preserve-opaque-attributes` from any export filter, and a set from another plugin is refused naming the owner |
| `docs/architecture/storage-backends.md` | Facts | fact the design rests on (D11) | "Linux exposes `/proc/sys/kernel/random/boot_id`, a read-only random string the running kernel generates once, so a value that differs from a recorded one shows the kernel has booted again since the record was written." | agrees | The Forwarding State bit is set only when the child's record carries the running kernel's boot identity |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (AC-8) | "FRR 10.7.1 applies a neighbour's outbound route-map before its RFC 9494 Section 4.3 check, and sends a route whose COMMUNITIES carry LLGR_STALE only to a peer from which it received the LLGR capability. `community_gettoken` parses the keyword `llgr-stale`, so a route-map `set community llgr-stale` marks a route that FRR then sends to an LLGR-capable peer alone." | agrees | The sending FRR marks the route with an outbound `set community llgr-stale`, and Ze advertises the LLGR capability to it, so FRR sends the route |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (AC-8) | "FRR 10.7.1 sends the LLGR capability only in an OPEN that carries its GR capability, and sends the GR capability only while the neighbour holds the graceful-restart or the helper flag, which `bgp_peer_gr_flags_update` sets from the neighbour's GR mode. A neighbour in FRR's default helper mode therefore advertises LLGR (stale time `bgp long-lived-graceful-restart stale-time`, default `BGP_DEFAULT_LLGR_STALE_TIME`), and one whose GR mode carries neither state advertises neither capability." | agrees | The two FRR peers that must be non-LLGR to Ze set `neighbor <ze> graceful-restart-disable`, and the checker reads each one's `show bgp neighbor <ze> json` first and fails the run as unproven unless FRR advertised no GR and no LLGR capability, so a default helper peer cannot make the withhold or Section 4.6 check pass or fail for the wrong reason |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (AC-8) | "FRR 10.7.1 route selection makes a path whose COMMUNITIES carry LLGR_STALE lose to any path without it, before every other comparison and whatever capability its sender exchanged." | agrees | The receiving FRR has only Ze's path for each prefix, so its own depreference never chooses between paths the checker reads |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (AC-8) | "FRR 10.7.1 prints LLGR_STALE as `llgr-stale` (JSON community list entry `llgrStale`) and NO_EXPORT as `no-export` (JSON list entry `noExport`)." | agrees | The checker matches `llgrStale` and `noExport` in the receiving FRR's JSON community list |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (AC-8) | "FRR 10.7.1's hard `clear bgp <neighbor>` sends an Established neighbour NOTIFICATION Cease subcode Administrative Reset, which becomes a Hard Reset only when the RFC 8538 N bit was exchanged in both directions." | agrees | Ze advertises no N bit (`gr_capability.go` builds none), so FRR's `clear bgp` sends Cease/Administrative Reset, the NOTIFICATION RFC 4724 Section 4 says ends graceful restart, and the scenario's NOTIFICATION phase expects the flush |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16, C-2) | "FRR 10.7.1 lists address families in the Graceful Restart capability only for a neighbor in restart mode (`bgp graceful-restart`). It sets their Forwarding State bit in an OPEN when both of these hold: its restart window is open, and `bgpd` was started with `-K` or holds `bgp graceful-restart preserve-fw-state`. The window is open while its startup timer runs, which is 120 seconds from the creation of the BGP instance whatever `restart-time` says, or while a start with `-K` is not complete. `debug bgp graceful-restart` logs each bit it sends as `... F-bit SET for IPv4 Unicast`." | agrees | C-2 compares Ze's rule for code 64 with it, and the interop checker reads this log line for the bits FRR sends |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16, C-2) | "FRR 10.7.1 sets the Forwarding State bit of the LLGR capability (code 71) for every active family, always. BIRD 3.4.1 sets it, as it sets the bit of code 64, for each channel with full restart enabled and only while it recovers from a start with `-R`. Neither asks the kernel before it sets either bit." | agrees | Ze gives code 71 the answer of code 64, as BIRD does, and differs from FRR. Ze also asks the kernel, which neither does. That is C-2 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D16) | "When a restarted neighbor is back, FRR 10.7.1 and BIRD 3.4.1 judge its preserved forwarding from code 64 alone, for the long-lived families too. A family that code 64 does not list, or lists with the Forwarding State bit clear, loses its stale routes at once." | agrees | The bit of code 71 alone keeps nothing in FRR or BIRD. So the guide shows `short-lived { restart-time 0; }` beside `long-lived`, and an interop scenario proves it |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D18, C-3) | "As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time, and no timer was found that ends the stale routes once the session is back." | agrees | D18 gives Ze a limit after the return too, counted from the return. That is C-3 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (C-3) | "BIRD 3.4.1 waits up to 240 seconds by default after a restart (`graceful restart wait`), with one timer for the whole daemon, and only when it was started with `-R`. It holds its exports and not its selection. A configured peer that never comes up holds the whole wait." | agrees | The default of `end-of-rib-wait` must be longer than these 240 seconds, or Ze drops a restarted BIRD's routes before BIRD advertises again |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D17, C-1) | "FRR 10.7.1 cuts a received long-lived stale time to its own `bgp long-lived-graceful-restart stale-time`, one value per BGP instance, which it also advertises. The default is 0, so by default it keeps no route past the Restart Time. BIRD 3.4.1 cuts it to `max long lived stale time`, which is set apart from the time it advertises and has no limit by default." | agrees | D17 has a separate limit, as BIRD does. Its default is C-1 |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on (D12) | "A ROUTE-REFRESH from a neighbor with enhanced route refresh, received before the End-of-RIB is sent: FRR 10.7.1 remembers it and sends BoRR and the whole table after its End-of-RIB; BIRD 3.4.1 drops it, and the neighbor still gets the initial table. From a neighbor without enhanced route refresh, both send the table again at once." | agrees | Ze postpones, as FRR does. A session without enhanced route refresh is unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Touches no restore of filter records; a restore matters here only as one way the next start's `flush-on-stop` can differ from the stop's, and AC-11 answers it from the record, not from the restored configuration |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Hold affected BGP evaluations while the firewall switches the complete rules and sets" | agrees | Changes no live restore staging; the treatment owner test runs at the chain compile a restore already performs |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "A backup never arms another router" | agrees | D11 reads only what the child's record, kept beside the marker and bound to this database and kernel boot, hands back; a backup or another router's restore gets no record and therefore no Forwarding State bit |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | D11 reads the child's answer and touches no kernel route. The child compares by route table and prefix, never by next hop, so a route that takeover moved to its backup next hop still answers for its prefix |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer" | agrees | D11 adds no metric and no event from `fib-kernel` back to a protocol: its outcome is a log line |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- D5a: any BGP UPDATE traversing `filter_community` (`ingressStripCommunities` / `genericCommunityHandler`) or a raw-override chain member (`evaluateLibraryChain` on import or export) whose input `COMMUNITIES` (code 8) contains a registered preserved community (`LLGR_STALE`, `0xFFFF0006`).
- D5b (the 2026-10-14 NO_EXPORT decision row of `docs/guide/graceful-restart.md`): any LLGR-stale BGP UPDATE (`advertisedStaleLevel >= 2`) forwarded toward an IBGP non-LLGR destination whose `send-community` suppresses standard communities (`none`, `extended`, or `large`).
- D8: `request bgp rib attach-community` or `request bgp rib source attach-community` with a 4-byte community hex argument.
- D9: `bgp-gr`'s source `mark-stale` and `attach-community` when the source enters LLGR, then a restore (ROUTE-REFRESH answer, `clear bgp rib out`, the selected refresh's Configured phase).
- D10: the chain compile of every external member of a `bgp export` chain, and every `filter-update` reply that sets a treatment.
- D11 and D16: a BGP start with an unexpired grant, which builds code 64 and code 71 of every OPEN Ze sends while its deferral runs; and the stop before it, which gives the grant its expiry.
- D12: a refresh request, or one of the three commands, for a family whose End-of-RIB Ze has not sent.
- D17: the loss of a session whose peer sent a Long-Lived Stale Time.
- D18: the return of a session whose stale routes Ze keeps.
- D19: `request bgp rib purge-stale` typed by an operator, and the engine's purge when a peer loses its import policy or a dynamic peer changes its AS.

### Transformation Path
1. **D5a (preserved-community registry & raw-override restore):**
   - At startup `init()`, `gr/register.go` calls `filterapi.RegisterPreservedCommunity(llgrStaleWire)` to register `0xFFFF0006` (standard 4-octet community). `filterapi.Snapshot` / `Restore` / `ResetForTest` preserve and restore the set for test isolation (`ai/doors/core.md` Traps).
   - At config parse time, `filter_community/config.go::parseCommunityDefinitions` populates `communityDef.wireValues` (all configured values, used by `tag`) and, for `communityTypeStandard`, populates `communityDef.stripWireValues` with registered preserved values excluded; `filter.go::applyIngressOps` passes `stripWireValues` to `ingressStripCommunities` so stripping a definition naming `65535:6` neither mutates the payload for `65535:6` nor emits a redundant remove op. Codes 16 and 32 are untouched.
   - In `filter_community/handler.go::genericCommunityHandler`, the hardcoded `llgrStaleWire` checks on Suppress, Set, and Remove are replaced by `filterapi.IsPreservedCommunity` over the source `p.Value()` values (zero-copy `p.Keep(off, 4)` fragments, zero allocation on the hot path).
   - In `reactor/filter_library.go::evaluateLibraryChain`, inside the `if raw := run.sets.Raw(); raw != nil` branch (which handles BOTH import and export raw overrides): when `filterapi.HasPreservedCommunities()` is true, scan the input `payload`'s `COMMUNITIES` attribute for any registered preserved value absent from `raw`'s `COMMUNITIES`; if any are missing, accumulate one `AttrModAdd` on code 8 per missing value into `run.mods` and rebuild via `buildModifiedPayload(raw, &run.mods, r.attrModHandlers, nil, nil)` (failing the rewrite if `modFail.failed()`). When `raw` is nil, or the input carries no preserved value, or `raw` already keeps it, zero rebuild runs.
2. **D5b (Section 4.6 `NO_EXPORT` surviving `send-community` Suppress, the 2026-10-14 NO_EXPORT decision row of `docs/guide/graceful-restart.md`):**
   - `gr/register.go::init()` registers the field `attach-no-export` and the treatment `TreatmentAttachNoExport` with owner `bgp-gr` and the attached community NO_EXPORT (step 4). `bgp/config/register.go::exportSettable` discovers it automatically via `policyview.TreatmentFields()`.
   - `gr/gr_filter.go::grFilterDecls` adds the `attach-no-export` field name to `llgr-egress`'s `Sets` list (shared by both `registry.Registration` and Stage 1 `sdk.Registration`).
   - When `gr/gr_filter.go::llgrEgressVerdict` translates `LLGREgressFilter`'s Section 4.6 IBGP `NO_EXPORT` op, it emits both `FilterSet{Field: "community", Action: Add, Value: "\"65535:65281\""}` (unless `session.holdsNoExport` is already true) and `FilterSet{Field: "attach-no-export", Action: Set, Value: "true"}` (always, even if `session.holdsNoExport` was true, because a later `applyFactsSendCommunity` Suppress would otherwise strip the existing `NO_EXPORT`). `gr_egress.go::LLGREgressFilter` itself is unchanged.
   - `policychain` folds `TreatmentAttachNoExport` into `egressStepResult.treatments` identically for internal and forked `bgp-gr` processes.
   - The three rails that apply `send-community` after the export chain (`reactor/reactor_api_forward.go`, `reactor/forward_rs.go` and `reactor/stale_readvertise_chain.go::evaluateStaleForwardWholeChain`), immediately beside `applyFactsSendCommunity`, call the one helper of step 4 that records an `AttrModAttach` op on code 8 for each set treatment that declares an attached community (NO_EXPORT for `attach-no-export`). One helper serves all three, so no rail can be left out the way `applySendCommunityFilter` was left without a caller.
   - The treatment is accepted only from a `bgp-gr` filter (step 4 below), so no other plugin can make a rail attach NO_EXPORT.
   - `filter_community/handler.go::genericCommunityHandler` honours `filterapi.AttrModAttach`:
     - On `AttrModSuppress`: emits preserved source values (`p.Keep`), then every `AttrModAttach` op value not already emitted, and calls `p.Drop()` only if nothing was emitted.
     - On `AttrModSet`: emits `ops[setIdx].Buf`, then preserved source values absent from `ops[setIdx].Buf`, then `AttrModAttach` op values absent from what was already emitted, and calls `p.Drop()` only if nothing was emitted.
     - On Remove/Add (no Set or Suppress): keeps retained source values, emits `AttrModAdd` ops, then emits `AttrModAttach` ops whose 4-byte values were not already emitted (so an already-present `NO_EXPORT` from `exportWireOverride` is never duplicated when `send-community` allows standard communities).
     - Every `AttrModAdd` producer (`filter_community` `tag`, policy `community-add`, etc.) keeps today's contract and is still dropped by `AttrModSuppress` or `AttrModSet`.
   - `reactor/policy_dryrun.go::wireModVerb` maps `filterapi.AttrModAttach` to `"attach"`.
3. **D8 (`attach-community` depreference scope):**
   - `rib/rib_commands_community.go::attachCommunityCommand` and `rib/rib_source_commands.go::attachPhysicalSourceCommunityCommand` test `binary.BigEndian.Uint32(commBytes) == uint32(attribute.CommunityLLGRStale)` (using a shared helper `isLLGRStaleCommunity(comm []byte) bool`): only when true do they raise `entry.StaleLevel` to `storage.DepreferenceThreshold` (2) on received entries (and on sent entries in `attachPhysicalSourceCommunityCommand`); attaching any other 4-byte community leaves `entry.StaleLevel` at 1.
   - In `rib/rib_sent_lifecycle.go::attachSentSourceCommunityLocked`, the guard changes from `if level < storage.DepreferenceThreshold` to `if level == storage.StaleLevelFresh`: because non-LLGR `attach-community` now keeps `entry.StaleLevel` at 1 on received entries, checking `level == storage.StaleLevelFresh` ensures sent copies still receive the attached non-LLGR community while preserving their `StaleLevel` (1), and still take `DepreferenceThreshold` (2) when `LLGR_STALE` is attached.
4. **D10 (treatment owner):**
   - `policyview.MustRegisterTreatment` takes an owner beside the field and panics on an empty one, as `MustRegisterAttributeNumber` does. The owner is a plugin name, or one exported named value of `policyview` meaning "any filter at `bgp export`"; the value is named, never an empty string, so the open case cannot arise by omission.
   - `policyview/register.go` keeps registering `preserve-opaque-attributes`, now with the any-filter owner (its documented surface: "A filter in a destination's export chain selects preservation", `structural-forwarding.md`). `attach-no-export` is registered by its owner from `gr/register.go::init()` with owner `bgp-gr`, as `bgp-role` registers `otc` from `role/register.go`, so no engine package names the plugin. The `gr` package is linked into the daemon whenever BGP is (`plugin/all`), so the daemon holds the registration even when `bgp-gr` itself runs forked and answers `filter-update` by field name.
   - A treatment may declare one effect the forward path applies generically: a 4-octet standard community it attaches past `send-community` suppression. `attach-no-export` declares NO_EXPORT (`0xFFFFFF01`); `preserve-opaque-attributes` declares none and keeps its own dedicated reader. The rails never name `attach-no-export`: one helper beside `applyFactsSendCommunity` walks the registered treatments set in the run's mask (at most `treatmentMax`, no allocation) and records one `AttrModAttach` on code 8 per declared community. Registration over enumeration (`ai/doors/system.md`): a second such treatment needs no reactor edit.
   - `treatmentsSettable(attachment, reference, plugin)` leaves out a treatment whose owner is neither `plugin` nor the any-filter value; the chain compile passes `m.Plugin`, as it does for `attributeNumbersSettable`.
   - `applyExternalTreatment` refuses a set outside the mask. For an owned treatment the refusal names the owner and the fix: "sets attach-no-export, which only a filter of bgp-gr may set at this attachment; remove attach-no-export from the filter's declared sets". The member's `on-error` then decides the route, as for every member failure, and `logMemberFailures` reports it.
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

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `bgp-gr` ↔ `bgp-filter-community` / `reactor` | `filterapi.RegisterPreservedCommunity` / `IsPreservedCommunity` (in-process registry in `filterapi`; `bgp-gr` imports `filterapi`, never `filter_community`, and `filter_community` never imports `gr`) | No |
| `bgp-gr` (internal or forked) ↔ `reactor` export path | `filter-update` reply `FilterSet` on registered treatment field `attach-no-export` (`policyview.TreatmentAttachNoExport`) carried in `egressStepResult.treatments` | No |
| `reactor` forward rails ↔ `filter_community` code-8 handler | `filterapi.ModAccumulator` op with `Action: filterapi.AttrModAttach` | No |
| Any plugin's export filter (internal, forked or third-party) ↔ `policychain` | `filter-update` reply `FilterSet` on a treatment field, accepted only when the member's plugin owns the treatment or the treatment is open to any export filter (D10) | No |
| Child's start hook ↔ `reactor` | The consumed grant, the record-valid fact and the missing prefixes, handed in process before the reactor is built (child Data Flow step 4, AC-9) | No |
| `reactor` ↔ the FIB plugin's registration (D16) | The families a plane declares, read from the registry in process, as `ForwardingStatePreserved` is today. `fib-kernel` runs in the daemon only | No |
| `bgp-gr` (internal or forked) ↔ `bgp-rib` at the return (D18) | The source `mark-stale` command that exists, one per family, over the bus | No |
| `reactor` ↔ `bgp-rib` (internal or forked), a refused BoRR (D12) | A named refusal in the plugin RPC | No |
| `bgp-rib` (internal or forked) ↔ the peer-group reset command (D12) | The result `postponed` with its reason, in the answer that carries `replayed` today | No |
| `reactor` ↔ `bgp-rib` (internal or forked), the engine's purge (D19) | The hidden command `request bgp rib purge-retained`, sent where `purge-stale` is sent today | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/bgp/policyview/`, `internal/component/bgp/policychain/`, `internal/component/bgp/plugins/gr/`, `internal/component/bgp/reactor/`, and `pkg/plugin/rpc/` for `FilterSet`, `Treatment`, `FieldPreserveOpaqueAttributes`, and `FilterUpdateOutput` (positive control: `TreatmentPreserveOpaqueAttributes` in `policyview/register.go` written by `bgp-rs` over `filter-update` and read by `policychain/sets_treatment.go::applyExternalTreatment`). The `filter-update` JSON schema (`pkg/plugin/rpc/filter.go`) is UNCHANGED (no new JSON keys or RPC verbs); one new treatment field name (`"attach-no-export"`) travels as an existing `FilterSet{Field, Action: "set", Value: "true"}` entry on `filter-update` replies from `bgp-gr:llgr-egress`. No BGP wire message format and no grammar of an existing CLI command changes. The YANG schema gains two configuration leaves, `max-stale-time` (D17) and `end-of-rib-wait` (D18), and one hidden command, `request bgp rib purge-retained` (D19). One plugin RPC answer gains a named refusal, and the answer of a bound replay gains one result (D12). The BGP `COMMUNITIES` attribute bytes emitted to peers now conform to RFC 9494 Sections 4.3 and 4.6.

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
| `filter-update` `FilterSet` field `"attach-no-export"` | writer | `internal/component/bgp/plugins/gr/gr_filter.go::llgrEgressVerdict` (declared in `grFilterDecls`) | Emits `rpc.FilterSet{Field: policyview.FieldAttachNoExport.String(), Action: rpc.FilterSetActionSet, Value: []byte("true")}` on Section 4.6 IBGP delivery | Change: additive treatment field declared in `grFilterDecls` and `policyview/register.go`; ignored by peers where Section 4.6 does not fire; proven in both internal and forked `bgp-gr` modes |
| `filter-update` `FilterSet` field `"attach-no-export"` | reader | `internal/component/bgp/policychain/sets_treatment.go::applyExternalTreatment` -> `internal/component/bgp/reactor/reactor_api_forward.go::forwardUpdateCore` & `internal/component/bgp/reactor/forward_rs.go::reactorForwardRS` | `policychain` resolves registered treatments via `policyview.TreatmentNamed`, sets `TreatmentAttachNoExport.Bit()` in `egressStepResult.treatments`; the three rails (live forward, route server, stale readvertise `evaluateStaleForwardWholeChain`) read the bit through the one helper beside `applyFactsSendCommunity` and record `filterapi.AttrModAttach` | Change: reuses the existing generic treatment dispatch path (identical to `TreatmentPreserveOpaqueAttributes`), requiring zero `policychain` or `rpc` wire schema changes |
| BGP UPDATE `COMMUNITIES` attribute (code 8) | writer | `internal/component/bgp/plugins/filter_community/handler.go::genericCommunityHandler` and `internal/component/bgp/reactor/filter_library.go::evaluateLibraryChain` | Emits preserved `0xFFFF0006` (`LLGR_STALE`) across Suppress/Set/Remove/raw-override and `0xFFFFFF01` (`NO_EXPORT`) on `AttrModAttach` toward Section 4.6 IBGP peers | Change: RFC 9494 Section 4.3 / 4.6 compliant attribute emission; standard 4-octet RFC 1997 format unchanged |
| BGP UPDATE `COMMUNITIES` attribute (code 8) | reader | External BGP protocol peers (FRR, GoBGP, BIRD, `le test peer` in `.ci` tests) | Standard RFC 1997 / RFC 9494 Section 3.2 well-known 4-octet communities parsed by any RFC 4271/1997/9494 peer | Preserve: wire encoding is unchanged RFC 1997 4-octet communities; proven by `.ci` tests and the FRR interop scenarios |
| `filter-update` `FilterSet` on any treatment field | writer | `internal/component/bgp/plugins/rs/transparency.go::transparencySets` (`preserve-opaque-attributes`), `internal/component/bgp/plugins/gr/gr_filter.go::llgrEgressVerdict` (`attach-no-export`, new), and any third-party export filter that declares a treatment in its Stage 1 `Sets` | Searched `internal/` and `pkg/` for `FieldPreserveOpaqueAttributes` and treatment field names in `FilterSet`: `rs/transparency.go` is the one in-tree writer today | Preserve for `bgp-rs` (the treatment it sets stays open to any export filter). Change for a third-party filter: one that sets `attach-no-export` is refused, because `bgp-gr` owns it |
| `filter-update` `FilterSet` on any treatment field | reader | `internal/component/bgp/policychain/sets_treatment.go::applyExternalTreatment`, fed by `treatmentsSettable` at the chain compile (`policychain/chain.go`) | Searched `policychain/` and `policyview/` for `Treatment`: the mask is the one gate between a reply and the treatment bit | Change (D10): a reply setting a treatment another plugin owns is refused naming the owner and the fix |
| BGP OPEN Graceful Restart capability, Forwarding State bit per family | writer | `internal/component/bgp/reactor/peer_gr_flags.go::restartFlagsFor` via `peer.go::pluginCapabilitySnapshot`, input set at BGP start (`config/loader.go::consumeGRMarker` today, the child's start hook after it lands) | Searched `internal/component/bgp/` for `SetFBit`, `ForwardingPreserved` and `SetForwardingPreserved`: one producer of the bit (`grmarker.SetFBit` in `restartFlagsFor`) and one writer of its input (`consumeGRMarker`); control: `SetRBit` beside it | Change (D11, D16): F follows "The rule for F" for each family. Preserved: the format of the capability, every family list and the Restart Time. R is the child's |
| BGP OPEN Graceful Restart capability, Forwarding State bit per family | reader | Every GR helper (FRR, BIRD, GoBGP, Ze's own `bgp-gr` helper side) | RFC 4724 Section 4.2: with F clear "the Receiving Speaker MUST immediately remove all the stale routes from the peer that it is retaining for that address family" | Preserve: no reader changes; a helper flushes stale routes it would otherwise keep forwarding on, which is the RFC's answer when Ze holds no forwarding state |

### Integration Points
- `filterapi.RegisterPreservedCommunity` / `IsPreservedCommunity` / `HasPreservedCommunities` / `AttrModAttach` (`internal/component/bgp/filterapi/filterapi.go`)
- `policyview.MustRegisterTreatment` with an owner and an optional attached community (D10): `attach-no-export` / `TreatmentAttachNoExport` registered from `gr/register.go::init()` with owner `bgp-gr` and NO_EXPORT attached; `preserve-opaque-attributes` re-registered in `policyview/register.go` with the named any-filter owner. Both are discovered automatically by `bgp/config/register.go::exportSettable` and `policychain/sets_treatment.go`
- `policychain/sets_treatment.go::treatmentsSettable` takes the member's plugin, and the chain compile (`policychain/chain.go`) passes `m.Plugin` as it does to `attributeNumbersSettable`; `applyExternalTreatment` refuses a set from a non-owner naming the owner and the fix
- The one reactor helper beside `applyFactsSendCommunity` that turns each set treatment's attached community into an `AttrModAttach` on code 8, called by the three rails (`reactor_api_forward.go`, `forward_rs.go`, `stale_readvertise_chain.go::evaluateStaleForwardWholeChain`)
- `gr/gr_filter.go::grFilterDecls` (both compiled `registry.Registration` and Stage 1 `sdk.Registration`)
- D11: the grant, the record-valid fact and the missing prefixes, which the child's start hook hands the reactor (child Data Flow step 4, AC-9, AC-10, AC-16). `peer.go::pluginCapabilitySnapshot` reads them, and `peer_gr_flags.go::restartFlagsFor` applies them per family
- D16: the family declaration in `registry.Registration`, beside `PreservesForwardingState`; `grmarker.RestartWindow`, which also reads code 71
- D12: the named refusal in `pkg/plugin/rpc`, and the result `postponed` between `bgp-rib` and the peer-group reset command
- D17 and D18: `max-stale-time` and `end-of-rib-wait` in the YANG module of `bgp-gr`, and the source `mark-stale` command at the return
- D19: `purgeStaleCommand` and the hidden `purge-retained` beside it in `bgp-rib`, and `purgeStalePaths` in the reactor, which sends the hidden command
- `internal/le/interoplab/bgp/` checker registration for `bgp-graceful-restart-frr`, `bgp-llgr-stale-received-frr`, `bgp-gr-restart-bits-frr`, `bgp-gr-restart-bits-bird`, `bgp-gr-helper-timers-frr` and `bgp-gr-helper-timers-bird`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes (design) | `llgr-egress` signals `TreatmentAttachNoExport` through the standard `filter-update` / `policychain` treatment mechanism; raw overrides rebuild via `buildModifiedPayload` with `r.attrModHandlers` |
| No unintended coupling (components stay isolated) | Yes (design) | `filter_community` no longer hardcodes `LLGR_STALE`; it reads `filterapi` preserved-community registration populated by `bgp-gr` at `init()` |
| No duplicated functionality (extends existing, does not recreate) | Yes (design) | Reuses `policyview.MustRegisterTreatment`, `genericCommunityHandler`, and `buildModifiedPayload` |
| Zero-copy preserved where applicable (refs, not copies) | Yes (design) | `genericCommunityHandler` retains zero-copy `p.Keep` fragments and deduplicates `AttrModAttach` inline; `AttrOp` stays 32 bytes |
| Registration over hardcoding, outbound | Yes (design) | `bgp-gr` registers `LLGR_STALE` via `filterapi.RegisterPreservedCommunity` and `TreatmentAttachNoExport` via `policyview.MustRegisterTreatment`, both from `gr/register.go::init()`, with owner `bgp-gr` on the treatment; no engine package names `bgp-gr` or `attach-no-export` |
| Registration over hardcoding, inbound | Yes (design) | Searched `bgp/config/register.go::exportSettable` and `policychain/sets_treatment.go`: both derive from `policyview.TreatmentFields()` with zero switch or seed-map edits; the owner test in `treatmentsSettable` reads the registered owner, as `attributeNumbersSettable` reads `Owner()`; the rails apply a set treatment's declared attached community generically through one helper, so a second such treatment needs no reactor edit; `policy_dryrun.go::wireModVerb` is the one closed-enum display switch on `AttrOp.Action`, which is a closed vocabulary of the engine, not a feature list |
| Forwarding State bit from evidence, not prediction (D11) | Yes (design) | F needs the record, the kernel's own answer and a declared family ("The rule for F"). The child hands the evidence to the reactor in process, before any plugin runs. The families come from a registration, so no BGP package names `fib-kernel` or its families |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `bgp-gr` is linked whenever LLGR runs, so its `init()` registers `0xFFFF0006` in `filterapi` before any route is parsed or forwarded | `internal/component/plugin/all/all_ze_bgp.go` blank-imports `plugins/gr` whenever `ze_bgp` is built | A test of `filter_community` that does not import `gr` sees an empty preserved set unless it registers the value itself | `filter_community` unit tests explicitly register/snapshot `filterapi` preserved communities, and `gr` tests assert `filterapi.IsPreservedCommunity` holds `0xFFFF0006` | unvalidated |
| A-2 | `filter_community`'s code-8 handler is linked in every build that forwards | `filter_community/register.go::init()` registers code 8 via `filterapi.RegisterAttrModHandler` | A build without it would bypass code-8 preservation | Existing `plugin/all/all_ze_bgp.go` blank import | unvalidated |
| A-3 | `policyview.Treatment` bitmask (`uint8`) has free slots beyond `TreatmentPreserveOpaqueAttributes` | `internal/component/bgp/policyview/register.go` registers only 1 treatment today (slot 0 of 8) | Slot overflow panics at `init()` | `policyview` unit tests + build | unvalidated |
| A-4 | FRR 10.7.1 sends a route its outbound route-map marked `llgr-stale` to Ze when Ze advertised LLGR to it, advertises neither GR nor LLGR to a neighbour configured `graceful-restart-disable`, and prints `llgrStale` and `noExport` in its JSON community list | The four FRR 10.7.1 facts of `docs/architecture/testing/interop.md` `## Facts` (2026-12-08), each read in FRR's source at the lab's pinned tag: `subgroup_announce_check`, `community_gettoken`, `bgp_peer_send_gr_capability`, `bgp_peer_send_llgr_capability`, `bgp_peer_gr_flags_update`, `community_com2str` | The scenario cannot pass, or a non-LLGR peer is LLGR to Ze and the withhold and Section 4.6 phases test nothing | The source reading (verified); the one link not re-read, which GR mode `graceful-restart-disable` selects, is checked by the scenario itself: it reads each non-LLGR FRR's `show bgp neighbor <ze> json` and fails as unproven unless no GR and no LLGR capability was advertised | verified (source), runtime precondition in the checker |
| A-6 | The child's start hook hands the reactor the consumed grant, the record-valid fact and the missing prefixes with their families, whatever `max-delay` and `flush-on-stop` say, and the child writes a record at every stop that opens a retention window and preserves forwarding, header-only when no BGP best exists | Child Data Flow steps 1 and 4, AC-9, AC-10 and AC-16 | AC-11 needs a second channel from the record to the reactor, or a stop with no BGP best clears F | Read against the child's text of 2026-12-22; the child's own tests prove the implementation | validated (design) |
| A-9 | Every prefix the record names had a route of Ze in the kernel at the stop | Child Data Flow step 1 and AC-16 (a): a best that `sysrib` left unprogrammed is not recorded | A prefix the kernel refused reads as lost and clears F for its family: correct, because it was not forwarded either | The child's AC-16 tests | unvalidated |
| A-10 | A source `mark-stale` sent at the return, on the original connection, finds only the routes that are still stale and keeps the recorded time of the loss | Read in `markPhysicalSourceCommand` (`internal/component/bgp/plugins/rib`) | A route the peer already sent again would be marked stale once more, and End-of-RIB would remove it | `TestReturnMovesStaleDeadlineOfStaleRoutesOnly` | unvalidated |
| A-7 | Every in-tree writer of a treatment is the treatment's owner or sets an open one | `git grep` of treatment field names in `FilterSet`: only `bgp-rs:transparency` sets one (`preserve-opaque-attributes`) | An in-tree filter is refused after D10 | `TestTreatmentSetRefusedFromNonOwner` positive arm (`bgp-rs` still sets its treatment) and the existing `bgp-rs` transparency tests | unvalidated |
| A-5 | `policychain` `Sets.Treatments()` merges treatments across `runFinalJudges` | `internal/component/bgp/reactor/filter_library.go::runFinalJudges` (`last.treatments \|= res.treatments`) | Final-judge pass could lose the treatment bit | Verified in source (`runFinalJudges`, 2026-12-08) and covered by `TestLLGREgressTreatmentSurvivesFinalJudge` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Moving `llgrStaleWire` from a hardcoded constant in `filter_community` to a `gr`-registered `filterapi` entry causes existing `filter_community/rfc9494_llgr_stale_preserve_test.go` to fail when `gr` is not imported by that package's test binary | `go test ./internal/component/bgp/plugins/filter_community/` fails | Register `0xFFFF0006` via `filterapi.RegisterPreservedCommunity` in the test setup (with `Snapshot`/`Restore` cleanup) or blank-import `gr` in the RFC9494-4.3-2 test, and test both "registered preserves" and "unregistered removes" |
| R-2 | Adding `AttrModAttach` on both forward rails duplicates `NO_EXPORT` when `send-community` allows standard communities (because `exportWireOverride` already carries `NO_EXPORT`) | `TestCommunityHandler_AttachNoDuplicateWhenPresent` or `.ci` hex assertion fails | `genericCommunityHandler` checks whether the attached 4-byte value is already present in emitted source/Set/Add bytes before emitting it |
| R-3 | Raw-override restore in `evaluateLibraryChain` adds hot-path cost on non-override routes | Benchmark regression on normal library chain | Guarded strictly inside `if raw := run.sets.Raw(); raw != nil` and skips rebuild when input has no preserved community or `raw` already retains it |
| R-4 | A raw-override import or export filter deliberately removed `LLGR_STALE` | AC-3 / AC-4 units | Intended: RFC 9494 Section 4.3 "MUST NOT be removed when the route is further advertised" is unconditional, as the 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md` records |
| R-6 | A third-party export filter relied on setting a treatment it does not own | Its replies are refused after D10, the member's `on-error` applies, and `logMemberFailures` reports the refusal naming the owner | No such writer exists today (A-7); the only open treatment, `preserve-opaque-attributes`, stays open, so the documented surface is unchanged |
| R-7 | The stale readvertise rail is missed by D5b, as it was by the first draft of this spec | AC-5's stale readvertise case is red | One helper beside `applyFactsSendCommunity` serves the three rails, and AC-5 names each rail |
| R-8 | F is cleared on a start that did keep the kernel routes, because the record failed to write or was damaged | Helpers flush Ze's routes at reconnect (RFC 4724 Section 4.2) | Fail-closed by design: RFC 4724 allows F only where preservation is known, and the failure is already reported under `doctor-bgp-gr-marker` by the child |
| R-9 | Between the stop and the start, on the same kernel boot, another program removes Ze's protocol-250 routes (`ip route flush proto 250`, a network manager that removes foreign routes, a route deleted by hand), and the record still reads valid (the child's R-11) | AC-11 case (g) | The child finds the missing prefix and F is clear for its family (D11). A removal after the hook ran is a change to forwarding after the restart, which the bit does not report |
| R-10 | The kernel cannot be listed at the hook | The hook's log line names the failure | Every recorded prefix counts as missing, so F is clear for each family with one; `fib-kernel`'s own `startupSweep` reports a failing dump under `doctor-fib-sweep-incomplete` moments later |
| R-17 | The longer window claims F when nothing is left to claim (D16) | AC-12 case (f) | F needs a record of this kernel boot and the kernel's own answer, and it ends with the deferral. Both land in one phase, F first |
| R-18 | A peer that never sends End-of-RIB now has its stale routes kept longer than today, for example 360 seconds after the return and not 125 after the loss (D18) | The log line that names the peer and the families | The peer is back, so its old routes are the ones it had. The operator lowers `end-of-rib-wait`. C-3 weighs the length |
| R-19 | A large and slow peer sends its table for longer than `end-of-rib-wait`, and the routes it has not sent again yet are removed and come back later (D18) | The same log line | As today, only later. The operator raises the value for that peer |
| R-20 | A cycle emptied by hand stays in `gr-state` until `bgp-gr` releases it (D19) | `show rib bgp \| received \| status` lists the peer with no stale route | It is true: `bgp-gr` still waits for that peer. The safety timer ends the cycle when `bgp-gr` stopped working, and when the engine's purge failed after `bgp-gr` dropped its cycle and the operator ran the repair command |
| R-13 | A plane declares a family it does not really keep, and F is claimed for it again (D16) | `TestForwardingStateBitPerFamily`, `TestKernelPlaneDeclaresOnlyFamiliesItKeeps` | A plane's declaration is proven against its own kernel table for each family it names. Whether the kernel plane keeps multicast routes was not checked here, and that test settles it |
| R-14 | The default of `max-stale-time` shortens a retention an operator relies on (D17) | The log line that names the peer, the family and both numbers | The operator raises the limit for that family. C-1 weighs the default |
| R-5 | Editing `genericCommunityHandler`, `evaluateLibraryChain`, `attachCommunityCommand`, or `attachPhysicalSourceCommunityCommand` stales existing discrimination records | `./le rfc check` reports `producer-sha` mismatch | Re-record every affected discrimination record in the same phase (`RFC9012-11-10`, `RFC9494-4.3-2`, `RFC9494-4.3-1`, and any `evaluateLibraryChain` records) and verify `./le rfc check` clean |
| R-15 | A postponed answer is never sent, because nobody requests the End-of-RIB of a `manual-eor` peer (D12) | The Info line names the peer and the family; `clear bgp rib out` lists the family as postponed | The RFC forbids an earlier BoRR. The kept entry is one per family, and it goes with the session |
| R-16 | A script on a `manual-eor` peer waits for a refresh before it requests the End-of-RIB, and the refresh waits for the End-of-RIB (D12) | `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`, script case | The refresh event is delivered to plugins at once, as today. Only Ze's own answer waits |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `LLGR_STALE` stripped by raw overrides or `NO_EXPORT` stripped under `send-community none`, leaking stale routes beyond IBGP; or `NO_EXPORT` duplicated on IBGP updates; or non-LLGR `attach-community` wrongly depreferencing routes; or a refresh that is never answered (D12); or a helper that forwards to routes Ze lost (D11, D16); or stale routes dropped too early or kept too long (D17, D18); or a retention that is over and still listed in `gr-state` (D19) |
| How is it reverted? | Single commit revert per phase; no persistent state migration. After a revert of D17 or D18 a configuration that writes `max-stale-time` or `end-of-rib-wait` is refused until the line is removed |
| Who else touches this path? | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` (split child owning D7, D13, D14 and D15: the marker, the start hook and the Restart State bit; D11 and D16 land after it); `plan/post-release/features/spec-gr-advanced.md` (RFC 8538 N bit on top of landed D1; its AC-7 and Q-1 lose the half that D18 takes) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A peer sends ROUTE-REFRESH before Ze sent its End-of-RIB for the family (D12) | → | marker request refused by name -> family kept -> BoRR, routes, EoRR after the End-of-RIB | `test/plugin/refresh-before-end-of-rib.ci` |
| A peer asks for a long stale time and is lost, with `max-stale-time` set (D17) | → | `enterLLGRLocked` arms the smaller value -> stale routes purged | `test/plugin/llgr-received-stale-time-limit.ci` |
| `request restart` of a session with unicast, FlowSpec and EVPN (D16) | → | the plane's declared families -> F bit in code 64 and code 71 | `test/plugin/gr-restart-forwarding-bit-per-family.ci` |
| A peer returns within its Restart Time and sends its End-of-RIB later than the Restart Time plus 5 seconds after the loss (D18) | → | `bgp-gr` re-establishment -> `end-of-rib-wait` timer and source `mark-stale` -> `bgp-rib` deadline | `test/plugin/gr-helper-keeps-stale-after-return.ci` and `test/plugin/gr-helper-keeps-stale-after-return-forked.ci` |
| An operator runs `request bgp rib purge-stale` for a peer in graceful restart, and the peer returns (D19) | → | `purgeStaleCommand` keeps the cycle -> source `purge-stale` and `release-routes` of `bgp-gr` are answered | `test/plugin/gr-manual-purge-before-end-of-rib.ci` |
| Real peer daemons (FRR 10.7.1 and BIRD 3.4.1) for D12, D16, D17 and D18 | → | see the Interop Tests table | `test/interop/scenarios/bgp-gr-restart-bits-frr/`, `test/interop/scenarios/bgp-gr-restart-bits-bird/`, `test/interop/scenarios/bgp-gr-helper-timers-frr/`, `test/interop/scenarios/bgp-gr-helper-timers-bird/` |
| `gr/register.go::init()` registers `0xFFFF0006` + `send-community none` / `community-remove` / export policy Suppress | → | `filterapi` preserved set -> `genericCommunityHandler` | `test/plugin/llgr-stale-community-preserved.ci` and `test/plugin/llgr-stale-community-preserved-forked.ci` |
| IBGP non-LLGR peer with `send-community none` receives LLGR-stale route | → | `gr_filter.go::llgrEgressVerdict` (`TreatmentAttachNoExport`) -> `reactor_api_forward.go` / `forward_rs.go` (`AttrModAttach`) -> `genericCommunityHandler` | `test/plugin/llgr-stale-community-preserved.ci` and `test/plugin/llgr-stale-community-preserved-forked.ci` (IBGP destination + `community { tag }` step) |
| Import or export raw-override plugin returns UPDATE omitting `LLGR_STALE` | → | `reactor/filter_library.go::evaluateLibraryChain` raw-override restore | `TestIngressRawOverrideRestoresPreservedCommunity` and `TestEgressRawOverrideRestoresPreservedCommunity` |
| `request bgp rib attach-community` / `source attach-community` with non-LLGR vs `LLGR_STALE` community | → | `rib_commands_community.go::attachCommunityCommand` & `rib_source_commands.go::attachPhysicalSourceCommunityCommand` | `TestAttachCommunityDepreferencesOnlyLLGRStale` |
| A source entering LLGR re-sends its routes to an IBGP non-LLGR peer with `send-community none` (stale readvertise rail) | → | `stale_readvertise_chain.go::evaluateStaleForwardWholeChain` (`AttrModAttach` helper) -> `genericCommunityHandler` | `test/plugin/llgr-stale-community-preserved.ci` and `-forked.ci` (stale readvertise destination) and `TestStaleReadvertisePreservesSection46NoExportUnderSendCommunityNone` |
| Export policy withdrew a route before its source entered LLGR; a reload then permits it (selected refresh, Configured phase) | → | source `mark-stale` / `attach-community` over pending-desired rows (D9) -> restore | `test/plugin/llgr-pending-desired-restore-carries-llgr-stale.ci` and `TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale` |
| An external export filter of another plugin declares and sets `attach-no-export` | → | `policychain` chain compile (`treatmentsSettable` with the member's plugin) -> `applyExternalTreatment` refusal | `test/plugin/llgr-attach-no-export-refused-from-non-owner.ci` and `TestTreatmentSetRefusedFromNonOwner` |
| `request restart` of a daemon with `fib kernel`, then the next start's OPEN | → | child's start hook (grant, record-valid fact, missing prefixes) -> reactor -> `restartFlagsFor` | `test/plugin/gr-restart-forwarding-bit.ci` and `TestForwardingStateBitNeedsRecordOfThisBoot` |
| Real peer daemons (FRR 10.7.1) | → | NOTIFICATION teardown (D1) and received `LLGR_STALE` selection, EBGP withhold, Section 4.6 delivery under `send-community none` and preservation (D3, D4, D5a, D5b) | `test/interop/scenarios/bgp-graceful-restart-frr/` and `test/interop/scenarios/bgp-llgr-stale-received-frr/` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `bgp-gr` starts and registers `0xFFFF0006` via `filterapi.RegisterPreservedCommunity`; a route carrying `LLGR_STALE` and another standard community is forwarded to peers with `send-community none`, `community-remove ffff0006`, or a policy Set/Suppress | Each destination receives `COMMUNITIES` containing `LLGR_STALE` (`0xFFFF0006`) while the other standard community is removed or replaced as configured, and `filter_community` contains zero hardcoded `LLGR_STALE` constants | Unregistered communities remain removable/suppressible as configured; when `bgp-gr` is not registered, `filterapi` holds no preserved value and `genericCommunityHandler` removes every named community |
| AC-2 | A route WITHOUT `LLGR_STALE` is forwarded to the same `send-community none`, `community-remove`, and policy Set/Suppress destinations (negative polarity) | Destination receives byte-for-byte unchanged output (no `COMMUNITIES` for `send-community none`, configured removals/sets otherwise) | Existing `test/plugin/send-community-suppress.ci` and non-LLGR policy behavior remain unchanged |
| AC-3 | A `filter_community` `community { strip }` definition includes `65535:6` alongside another standard community and runs on ingress | The other standard community is stripped while `LLGR_STALE` stays in the route without emitting a remove op for `65535:6`; a `community { tag }` definition naming `65535:6` still appends `65535:6` | Codes 16 (extended) and 32 (large) community definitions and non-preserved standard values are stripped as configured |
| AC-4 | A raw-override filter on import (`runIngressPolicyChainMeta`) or export (`runEgressPolicyChainASN4`) returns a rewritten UPDATE body that dropped `LLGR_STALE` from an input carrying it | `evaluateLibraryChain` restores `LLGR_STALE` (`0xFFFF0006`) into the returned UPDATE's `COMMUNITIES` attribute while keeping all other raw-override edits intact; an input without `LLGR_STALE` or an override that kept it is returned untouched | All non-preserved attributes and communities modified by the raw override remain as the override wrote them |
| AC-5 | An LLGR-stale route is sent on each of the three rails that apply `send-community` (the live forward rail, the route-server rail, and the stale readvertise rail that re-sends a source's routes when it enters LLGR), with `bgp-gr` internal AND forked, to an IBGP non-LLGR peer configured with `send-community none` (or a list omitting `standard`) | `llgr-egress` sets `TreatmentAttachNoExport`, the forward rail records `AttrModAttach` for `NO_EXPORT`, and the peer receives `COMMUNITIES` holding `LLGR_STALE` (`FFFF0006`) and `NO_EXPORT` (`FFFFFF01`) with `LOCAL_PREF 0`, with no duplicate `NO_EXPORT` when `send-community` allows standard communities; an operator `community { tag }` or policy `community-add` toward that `send-community none` peer is still suppressed | Operator-added standard communities (`AttrModAdd`) remain suppressed by `send-community none`; non-stale routes to that peer remain without `COMMUNITIES`; `gr_egress.go::LLGREgressFilter` and its RFC9494-4.6-2 tagged units remain unchanged |
| AC-6 | `request bgp rib attach-community` and `request bgp rib source attach-community` run on GR-stale routes with a non-LLGR community (for example `65000:100`) vs `LLGR_STALE` (`ffff0006`) | Attaching `ffff0006` attaches the community and raises `StaleLevel` to `storage.DepreferenceThreshold` (2) on received and matching sent entries; attaching any other 4-byte community attaches the community to both received and matching sent entries (`attachSentSourceCommunityLocked` checks `level == storage.StaleLevelFresh` instead of `< DepreferenceThreshold`) while keeping `StaleLevel` at 1 (normal selection) | Other community values remain attachable to received and sent copies without falsely triggering RFC 9494 Section 4.3 depreference |
| AC-7 | `RFC9494-4.2-6` and `RFC9494-4.3-2` compliance proof and `./le rfc check` | Tagged tests prove all RFC 9494 Section 4.3 procedures triggered by Section 4.2 self-attachment (depreference, EBGP non-LLGR withdrawal, IBGP Section 4.6 partial deployment, `LLGR_STALE` preservation) and unconditional `LLGR_STALE` preservation; every new or modified tagged unit and edited producer carries a fresh discrimination record; independent re-judgment stamps `enforced` in `standards/rfc/audit/rfc9494/RFC9494-4.2-6.json` and `standards/rfc/audit/rfc9494/RFC9494-4.3-2.json`; `./le rfc check` exits 0 with zero violations for RFC 4724 and RFC 9494 | Existing `enforced` verdicts (`RFC4724-4-2`, `RFC9494-4.2-8`, `RFC9494-4.3-1`, `RFC9494-4.3-3`, `RFC9494-4.6-2`) remain `enforced`; `standards/rfc/short/rfc8538.md` stays `blocked` |
| AC-8 | (a) `bgp-graceful-restart-frr` gains a NOTIFICATION phase: FRR 10.7.1 runs a hard `clear bgp <ze>`, which sends Cease/Administrative Reset because Ze advertises no N bit (interop.md Facts). (b) New `bgp-llgr-stale-received-frr`, all peers FRR 10.7.1, Ze in AS 65000. `frr` (the source) is an EBGP peer in AS 65001, LLGR negotiated both ways (Ze advertises LLGR to it, FRR in helper mode with `bgp long-lived-graceful-restart stale-time` advertises LLGR to Ze); its outbound route-map sets `llgr-stale` on P1 (198.51.100.0/24) and leaves the control prefix P2 (203.0.113.0/24) unmarked. `frr-backup` (the competitor) is an EBGP peer in AS 65002 configured `graceful-restart-disable`, advertising P1 with AS_PATH `65002 65002 65002` (outbound prepend). `frr-sink` (the receiver) is an IBGP peer in AS 65000 configured `graceful-restart-disable`, and Ze's peer toward it sets `send-community none`. Before any route check the checker reads `show bgp neighbor <ze> json` on `frr-backup` and `frr-sink` and fails the run as unproven unless neither advertised GR or LLGR, and on `frr` that LLGR was exchanged. Phase 1: all three sessions up. Phase 2: `frr-backup` withdraws P1 (`no network`), its session staying up | (a) Ze holds none of FRR's routes within a bound well below FRR's Restart Time and withdraws them onward. (b) Phase 1: `frr-sink`'s path for P1 has AS_PATH `65002 65002 65002`, so Ze ranked the shorter but LLGR_STALE-carrying path from `frr` below the longer one (RFC 9494 Section 4.3, "Treat the route as the least preferred in route selection"; route selection step 9 sits ahead of AS_PATH length). Phase 2: `frr-sink`'s path for P1 has AS_PATH `65001`, LOCAL_PREF 0 and a JSON community list holding both `llgrStale` and `noExport` (Sections 4.3 and 4.6), while its path for P2 carries no community (`send-community none` still holds); `frr-backup` holds P2 learned from Ze and holds no path for P1 at all (Section 4.3, "The route SHOULD NOT be advertised to any neighbor from which the Long-Lived Graceful Restart Capability has not been received"). The phase 2 `noExport` check is red on today's HEAD (D5b drops it under `send-community none`), the phase 1 check is red with D3 reverted, the withhold check red with D4 reverted, and (a) red with D1 reverted, each recorded | Existing GR negotiation, route retention and End-of-RIB phases of `bgp-graceful-restart-frr` stay green. P2 reaching `frr-backup` is the control that makes P1's absence a withhold rather than a dead session, and Ze's best for P1 is proven by `frr-sink` in the same phase. No GoBGP peer: the competitor needs no behaviour FRR's source does not show, and three FRR peers already run in `bgp-best-route-transit-frr` |
| AC-10 | An external export filter whose plugin is not `bgp-gr` (a test plugin internal, and the same forked) declares `attach-no-export` in its Stage 1 `Sets` and answers `set attach-no-export true` toward an IBGP peer with `send-community none`; beside it `bgp-rs:transparency` sets `preserve-opaque-attributes` and `bgp-gr:llgr-egress` sets `attach-no-export` | The non-owner's set is refused with "sets attach-no-export, which only a filter of bgp-gr may set at this attachment; remove attach-no-export from the filter's declared sets", its member's `on-error` applies and is logged, and the peer receives no NO_EXPORT from that member; `bgp-rs`'s and `bgp-gr`'s sets are accepted and applied | `preserve-opaque-attributes` stays settable by any export filter, because `structural-forwarding.md` and `capability-contract.md` document it so and no RFC limits it; a non-owner that only reads treatments is unaffected |
| AC-11 | Ze restarts with an unexpired grant (except in (f)) and `fib kernel` configured, on a session with `ipv4/unicast` and `ipv6/unicast`: (a) `request restart`, `flush-on-stop` false at the stop and at the start, the child's record written and handed back on the same kernel boot; (b) the same, but the kernel booted again between stop and start (`request reboot`); (c) the stop's running configuration had `flush-on-stop` true (no record written) and the start's configuration, edited or restored, has it false; (d) the record failed to write at the stop, or comes back truncated, altered or from another database; (e) the start's configuration has `flush-on-stop` true; (f) a cold start; (g) as (a), but one recorded `ipv4/unicast` route was deleted from the kernel between the stop and the start (`ip route del <prefix> proto 250`), every other recorded route kept; (h) as (a), with a header-only record (the stop's Loc-RIB held no BGP best, child AC-10) and no Ze route in the kernel; (i) as (a), with recorded prefixes of both families, but the kernel listing fails; (j) as (a), and a session is lost and opened again after the deferral ended, while the grant has not expired; (k) as (j), with `max-delay 0` and after the child's default bound | (a) and (h) R is set, and F is set for both families. (b) to (e) and (i) R is set and F is clear for both. (g) R is set, F is clear for `ipv4/unicast` and set for `ipv6/unicast`. (f) neither bit, as today. (j) and (k) F is clear for both in the new OPEN. In (b) to (e), (g) and (i) the log names the condition that cleared F and the family, and for (g) the missing prefix and the count | R follows the restart (child D14, D15), so a helper still knows Ze restarted. F clear makes the helper drop its stale routes of that family at once (RFC 4724 Section 4.2), which is correct exactly when Ze's routes are gone or unproven. The session that is open when the deferral ends keeps the bits of its OPEN |
| AC-12 | A peer whose session carries `ipv4/unicast`, IPv4 FlowSpec and EVPN, with graceful restart on and all three listed under `long-lived`. (a) The first start. (b) `request restart` under the conditions of AC-11 (a). (c) `request reboot`. (d) The same as (b), with `long-lived` alone, so that code 64 lists no family. (e) The same as (b), with `short-lived { restart-time 0; }` beside `long-lived`. (f) The same as (b), with `restart-time 5` and a stale time of 3600 for `ipv4/unicast`, and Ze back after 60 seconds. (g) The same as (f), with Ze back after 3700 seconds | (a) F is clear for all three families in code 64 and in code 71. (b) F is set for `ipv4/unicast` in both, and clear for FlowSpec and EVPN in both. (c) F is clear everywhere. (d) Code 64 is `0000`. In code 71 F is set for `ipv4/unicast` alone. (e) Code 64 has a Restart Time of 0 and lists all three families, with the F bits of (b) in both capabilities. (f) The same as (b). (g) F is clear everywhere: the grant expired after 3605 seconds. In every case, a family listed in both capabilities has the same F in both | The families, the Restart Time and the stale times of both capabilities are unchanged. A helper keeps every stale route while the session is down, whatever F says later |
| AC-13 | A peer sends a Long-Lived Stale Time of 16777215 for `ipv4/unicast`, then its session goes down without a NOTIFICATION and its Restart Time runs out. `max-stale-time` for that family is (a) `60`, (b) unset, (c) `0`, (d) `16777215`; and (e) the peer sends 30 with `max-stale-time 60` | (a) Ze removes the peer's stale routes 60 seconds after the Restart Time ended, and the log named the peer, the family, 16777215 and 60. (b) The same at the default limit. (c) Ze removes them when the Restart Time ends. (d) Ze keeps them for the time the peer asked. (e) Ze removes them after 30 seconds and logs no lowering | A limit changed by a reload leaves a running timer alone and applies the next time the session goes down. A family not listed under `long-lived` keeps no long-lived stale routes, as today |
| AC-14 | A session where Ze advertised graceful restart and both sides have enhanced route refresh. Before Ze sent its End-of-RIB for `ipv4/unicast`: (a) the peer asks `bgp-rib`, internal and forked, for a refresh on the path that has no selecting owner; (b) the same with `rib from disable`; (c) the operator runs `clear bgp rib out`; (d) as (a), with `manual-eor`; (e) as (a), three times; (f) as (a), but the session ends first; (g) as (a), on a session where Ze did not advertise graceful restart; (h) as (a), on a session without enhanced route refresh; (i) the operator runs `request bgp reset peer-group soft out` for this peer and an established peer whose End-of-RIB was sent; (j) the operator runs `clear bgp rib out-excluding-owner` for another owner | (a) to (c): no route and no EoRR of that answer leave before the End-of-RIB; after it the peer receives BoRR, the routes, EoRR, in that order. Another family whose End-of-RIB was sent is answered at once. In (c) the command names the postponed family, why, and what ends the wait. (d) The answer follows the requested End-of-RIB. (e) One answer. (f) Nothing is sent, on this session or on the next one. (g) BoRR, routes, EoRR at once. (h) The routes at once, with no marker. (i) The answer has `postponed` with the family and the reason for this peer, and `replayed` for the other; this peer gets its answer after the End-of-RIB, as in (a). (j) The command names this peer and family as postponed, not as failed, and the answer follows as in (a) | The initial routing update and its End-of-RIB are unchanged and are never postponed by a kept refresh. A plugin that subscribed to refresh events gets the event when it arrives |
| AC-15 | Ze is the helper of a peer that announced a Restart Time of 5 seconds, with `end-of-rib-wait 20`, and `bgp-gr` internal and forked. The peer is lost without a NOTIFICATION and returns after 2 seconds with F set for `ipv4/unicast` and `ipv6/unicast`. It then (a) sends half of its `ipv4/unicast` routes at once and its End-of-RIB 15 seconds after the loss; (b) sends the same half and never an End-of-RIB; (c) is lost again 5 seconds after its return; (d) as (b), with `bgp-gr` stopped after the return; (e) does not return at all; (f) as (b), for a family already in its long-lived period at the return | (a) Ze keeps every stale route until the End-of-RIB and then removes the ones not sent again. (b) Ze removes them 20 seconds after the return, keeps the half that was sent, and logs the peer and the two families. (c) The timer of the return never fires, and the new loss starts the Restart Time again. (d) `bgp-rib` removes them 25 seconds after the return. (e) Ze removes them when the 5 seconds end, as today. (f) The long-lived deadline of the family decides, and the return does not move it | A route the peer sent again is never removed by the timer. A family the peer lists without F, or does not list, loses its stale routes at the return (RFC 4724 Section 4.2). A route the operator marked with `request bgp rib mark-stale` keeps the time the operator gave |
| AC-16 | Ze is the helper of a peer with stale routes in `ipv4/unicast` and `ipv6/unicast` after a loss without a NOTIFICATION. (a) The operator runs `request bgp rib purge-stale <peer>`; the peer returns and sends its End-of-RIB for both families before the safety timer ends. (b) As (a), but the operator purges `ipv4/unicast` alone. (c) As (a), for a peer with a long-lived period whose Restart Time ends before it returns | In every case `show errors`, `ze doctor` and the log carry no `doctor-bgp-gr-rib-command-failed`, and `show rib bgp \| received \| status` no longer lists the peer under `gr-state` after the last End-of-RIB. (a) and (c) Another peer receives the withdrawal of every stale route at the purge. (b) It receives the `ipv4/unicast` withdrawals at the purge, and those of `ipv6/unicast` routes not sent again only after that family's End-of-RIB | A command that `bgp-rib` refuses for another reason is still reported. A purge of routes an operator marked with `request bgp rib mark-stale` still ends that cycle. The engine's own purge leaves no `gr-state` row |
| AC-9 | A route from a source is withdrawn toward a peer by its export policy; the source then enters LLGR (source `mark-stale` at level 2 and source `attach-community ffff0006`); the policy then permits the route again, through each of a ROUTE-REFRESH answer, `clear bgp rib out` and the selected refresh's Configured phase | Each restore sends the route carrying `LLGR_STALE` at stale level 2, with COMMUNITIES byte-identical to a copy of the same route that was never withdrawn, and toward an EBGP peer that did not advertise LLGR the route is withheld as RFC 9494 Section 4.3 requires. Closes journal row `value-computed-once-never-refreshed` (2026-12-04) | A restore after the source re-established and its routes were refreshed (stale level fresh) carries no `LLGR_STALE`, because the route is no longer stale; a pending row of another source keeps its own level, because `mark-stale` and `attach-community` are scoped to one owner and connection |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `send-community none` on an IBGP non-LLGR peer while an upstream LLGR peer restarts or sends `LLGR_STALE` routes | `llgr-egress` (`TreatmentAttachNoExport`) -> `reactor_api_forward` / `forward_rs` (`AttrModAttach`) -> `genericCommunityHandler` -> wire UPDATE carrying `LLGR_STALE` + `NO_EXPORT` | `test/plugin/llgr-stale-community-preserved.ci` and `-forked.ci` |
| 2 | Runs `clear bgp` on an FRR GR neighbour (sending Cease NOTIFICATION) | peer NOTIFICATION -> `peer_close.go` `ReasonNotification` -> `gr.go` `ReasonForbidsRetention` -> RIB flush & onward withdraw | `test/interop/scenarios/bgp-graceful-restart-frr/` |
| 3 | Upstream FRR helper readvertises `LLGR_STALE` routes to Ze, beside an EBGP FRR and an IBGP FRR that both have graceful restart off | `llgr-ingress` -> RIB `ReceivedLLGRStale` least preferred -> `llgr-egress` withholds from the EBGP FRR and sends `LLGR_STALE` and `NO_EXPORT` to the IBGP FRR | `test/interop/scenarios/bgp-llgr-stale-received-frr/` |
| 4 | Runs `request bgp rib attach-community` with a non-LLGR community on GR-stale routes | `attachCommunityCommand` -> attaches community, preserves GR stale level 1 without depreferencing | `TestAttachCommunityDepreferencesOnlyLLGRStale` |
| 5 | Runs `clear bgp rib out` toward a `manual-eor` peer before its End-of-RIB (D12) | The BoRR is refused by name -> the command says "postponed" -> the End-of-RIB is requested -> BoRR, routes, EoRR | `test/plugin/refresh-before-end-of-rib.ci` |
| 6 | Runs `request restart` on a router with unicast and FlowSpec sessions (D11, D16) | stop: grant and record -> start: evidence and declared families -> F per family in both capabilities -> the peer keeps the unicast routes and drops the FlowSpec rules | `test/plugin/gr-restart-forwarding-bit-per-family.ci`, `test/interop/scenarios/bgp-gr-restart-bits-frr/`, `test/interop/scenarios/bgp-gr-restart-bits-bird/` |
| 7 | Sets `max-stale-time` for a peer that asks for 194 days (D17) | received time -> smaller value -> timer -> purge | `test/plugin/llgr-received-stale-time-limit.ci` |
| 8 | Restarts a neighbor that needs minutes before it advertises again (D18) | loss -> stale routes -> return -> `end-of-rib-wait` -> End-of-RIB | `test/plugin/gr-helper-keeps-stale-after-return.ci`, `test/interop/scenarios/bgp-gr-helper-timers-frr/`, `test/interop/scenarios/bgp-gr-helper-timers-bird/` |
| 9 | Removes the stale routes of a restarting peer by hand (D19) | `purge-stale` -> routes withdrawn, cycle kept -> return -> End-of-RIB -> cycle released with no error | `test/plugin/gr-manual-purge-before-end-of-rib.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPreservedCommunityRegistrySnapshotRestore` | `internal/component/bgp/filterapi/filterapi_test.go` | AC-1: register, query, `HasPreservedCommunities`, `Snapshot`/`Restore` isolation | new |
| `TestGRInitRegistersLLGRStalePreserved` | `internal/component/bgp/plugins/gr/rfc9494_gr_ingress_test.go` | AC-1: `gr` `init()` registers `0xFFFF0006` in `filterapi` | new |
| `TestCommunityHandler_PreservedFromRegistry` | `internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go` | AC-1, AC-2: Suppress, Set, Remove preserve registered values and remove unregistered values (tagged RFC9494-4.3-2 positive and negative) | new |
| `TestCommunityHandler_AttachSurvivesSuppress`, `_AttachSurvivesSet`, `_AttachNoDuplicateWhenPresent`, `_AddDroppedBySuppress` | `internal/component/bgp/plugins/filter_community/handler_test.go` | AC-5: `AttrModAttach` survives Suppress and Set, deduplicates against already-emitted `NO_EXPORT`, and `AttrModAdd` stays dropped by Suppress (tagged RFC9494-4.6-2 positive/negative; `_AttachSurvivesSet` untagged handler contract) | new |
| `TestIngressStripExemptsPreservedCommunity` | `internal/component/bgp/plugins/filter_community/filter_test.go` | AC-3: `parseCommunityDefinitions` + `applyIngressFilter` keeps registered `0xFFFF0006` on strip while stripping other values and keeping `tag` intact (tagged RFC9494-4.3-2 positive/negative) | new |
| `TestIngressRawOverrideRestoresPreservedCommunity`, `TestEgressRawOverrideRestoresPreservedCommunity` | `internal/component/bgp/reactor/rfc9494_raw_override_test.go` | AC-4: `evaluateLibraryChain` restores dropped `LLGR_STALE` on both import and export raw overrides; negative polarity leaves non-LLGR inputs untouched (tagged RFC9494-4.3-2) | new |
| `TestLLGREgressSetsAttachNoExportTreatment` | `internal/component/bgp/plugins/gr/gr_filter_test.go` | AC-5: `evaluateLLGREgress` sets `attach-no-export` on Section 4.6 IBGP delivery (both view and forked JSON paths), and omits it on LLGR-capable or EBGP destinations | new |
| `TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone` | `internal/component/bgp/reactor/rfc9494_section46_suppress_test.go` | AC-5: both `forwardUpdateCore` and `reactorForwardRS` preserve `NO_EXPORT` and `LLGR_STALE` under `send-community none` while suppressing operator `AttrModAdd` tags (tagged RFC9494-4.6-2) | new |
| `TestWireModVerbAttach` | `internal/component/bgp/reactor/policy_dryrun_test.go` | AC-5: `wireModVerb(filterapi.AttrModAttach)` returns `"attach"` | new |
| `TestAttachCommunityDepreferencesOnlyLLGRStale` | `internal/component/bgp/plugins/rib/rfc9494_test.go` | AC-6: `attachCommunityCommand`, `attachPhysicalSourceCommunityCommand`, and `attachSentSourceCommunityLocked` attach the community to both received and sent copies, raising `StaleLevel` to 2 for `ffff0006` and keeping level 1 for non-LLGR communities (tagged RFC9494-4.3-1 negative) | new |
| `TestRFC9494Section42SelfAttachFullSection43Procedures` | `internal/component/bgp/plugins/rib/rfc9494_test.go` | AC-7: proves Section 4.2 self-attachment triggers all Section 4.3 procedures (depreference, EBGP non-LLGR withdrawal, IBGP 4.6 partial deployment, `LLGR_STALE` preservation; tagged RFC9494-4.2-6 positive and negative) | new |
| `TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale` | `internal/component/bgp/plugins/rib/rfc9494_test.go` | AC-9: a route withdrawn by export policy before source `mark-stale` level 2 and source `attach-community ffff0006`, then restored by each of the ROUTE-REFRESH answer, `clear bgp rib out` and the selected refresh's Configured phase, is sent with `LLGR_STALE` and level 2, COMMUNITIES equal to a never-withdrawn copy's; negative: a pending row of another owner or connection keeps its level, and a restore after the source was refreshed fresh carries no `LLGR_STALE` (tagged RFC9494-4.3-2) | new |
| `TestStaleReadvertisePreservesSection46NoExportUnderSendCommunityNone` | `internal/component/bgp/reactor/rfc9494_section46_suppress_test.go` | AC-5: `evaluateStaleForwardWholeChain` keeps `NO_EXPORT` and `LLGR_STALE` under `send-community none` when the treatment is set, and an operator `AttrModAdd` tag stays suppressed (tagged RFC9494-4.6-2) | new |
| `TestTreatmentRegistryRequiresOwner` | `internal/component/bgp/policyview/treatment_test.go` | AC-10: registering a treatment with an empty owner panics; the any-filter value and a plugin owner register; the declared attached community is answered for `attach-no-export` and none for `preserve-opaque-attributes` | new |
| `TestTreatmentSetRefusedFromNonOwner` | `internal/component/bgp/policychain/sets_treatment_test.go` | AC-10: a member of another plugin gets no `attach-no-export` bit in its mask and its set is refused naming `bgp-gr` and the fix; a `bgp-gr` member's set is applied; a `bgp-rs` member's `preserve-opaque-attributes` set is applied | new |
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

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `max-stale-time` (D17) | `0..16777215` seconds | `16777215`; `0` keeps no long-lived stale routes | a negative number, refused by the schema | `16777216`, refused by the schema |
| `end-of-rib-wait` (D18) | `1..4095` seconds | `4095` | `0`, refused by the schema | `4096`, refused by the schema |
| Restart window (D16) | the largest sum: `4095 + 16777215` seconds | `16781310` | `0` opens no window | not reachable: each part has its own limit |
| `AttrOp.Action` | `0..6` (`AttrModSet`..`AttrModAttach`) | `AttrModAttach` (6) | N/A (`uint8`) | Unknown values map to `"modified"` in `wireModVerb` |
| `policyview.Treatment` slot | `0..7` (bits in `uint8`) | slot 1 (`TreatmentAttachNoExport`) | N/A | >7 panics in `MustRegisterTreatment` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `refresh-before-end-of-rib` | `test/plugin/refresh-before-end-of-rib.ci` | AC-14 (b) and (d) through the real entry point: a peer with `manual-eor` asks for a refresh and receives nothing for it; after the End-of-RIB is requested it receives the End-of-RIB, then BoRR, the routes and EoRR. Red before the fix | new |
| `llgr-stale-community-preserved` | `test/plugin/llgr-stale-community-preserved.ci` | Route carrying `LLGR_STALE` and another standard community forwarded to (1) LLGR peer with `send-community none`, (2) LLGR peer with `community-remove ffff0006`, (3) LLGR peer with export policy suppressing communities, (4) IBGP non-LLGR peer with `send-community none` and `community { tag }`: destinations (1)-(3) receive `FFFF0006`, destination (4) receives exact `FFFF0006 FFFFFF01` with `LOCAL_PREF 0` and no operator tag; fresh control route carries no `COMMUNITIES` | new |
| `llgr-stale-community-preserved-forked` | `test/plugin/llgr-stale-community-preserved-forked.ci` | Same scenario with `bgp-gr` and `bgp-filter-community` running as forked subprocesses, proving `TreatmentAttachNoExport` over the `filter-update` RPC wire; both files add a destination reached by the stale readvertise rail (the source's session drops into LLGR after the route was sent), which receives exact `FFFF0006 FFFFFF01` with `LOCAL_PREF 0` | new |
| `llgr-pending-desired-restore-carries-llgr-stale` | `test/plugin/llgr-pending-desired-restore-carries-llgr-stale.ci` | AC-9 through the real entry point: an export policy denies a route toward peer B, the LLGR source's session drops (LLGR entered), a reload permits the route, and B receives it carrying `FFFF0006`, toward an EBGP peer C without LLGR it is withheld; control: a route the policy never denied, same bytes | new |
| `llgr-attach-no-export-refused-from-non-owner` | `test/plugin/llgr-attach-no-export-refused-from-non-owner.ci` | AC-10 through the real entry point: a test export filter of another plugin sets `attach-no-export` toward a `send-community none` IBGP peer; the peer receives the route with no COMMUNITIES and the log carries the refusal naming `bgp-gr`; control: the LLGR-stale route on the same peer receives `FFFF0006 FFFFFF01` | new |
| `llgr-received-stale-time-limit` | `test/plugin/llgr-received-stale-time-limit.ci` | AC-13 (a) through the real entry point: a peer asks for 16777215 with `max-stale-time` set low, drops its TCP session, and a second peer that sent the long-lived capability receives the withdrawal once the limit ran out. Red before the fix | new |
| `gr-restart-forwarding-bit-per-family` | `test/plugin/gr-restart-forwarding-bit-per-family.ci` (`option=needs-linux`) | AC-12 (a) and (b): the peer's first OPEN has F clear in both capabilities, and its OPEN after `request restart` has F set for `ipv4/unicast` alone in both. Red before the fix | new |
| `gr-restart-forwarding-bit` | `test/plugin/gr-restart-forwarding-bit.ci` (`option=needs-linux`) | AC-11 (a) and (e) through `request restart`: with `fib kernel` and `flush-on-stop` false the peer's next OPEN carries R and F; with `flush-on-stop` true it carries R and no F. Cases (b) to (d) need a kernel boot or a damaged record, and cases (g) to (i) a kernel change between the stop and the start that a `.ci` cannot place there, so they are proven by `TestForwardingStateBitNeedsRecordOfThisBoot` and, against a real kernel, by the child's AC-16 tests | new |
| `gr-helper-keeps-stale-after-return` and `-forked` | `test/plugin/gr-helper-keeps-stale-after-return.ci`, `test/plugin/gr-helper-keeps-stale-after-return-forked.ci` | AC-15 (a) through the real entry point: the peer announces a Restart Time of 5, drops its TCP session, returns, and sends its End-of-RIB later than 10 seconds after the loss. A second peer receives no withdrawal before that End-of-RIB, and one for each route that was not sent again after it. Red before the fix | new |
| `gr-manual-purge-before-end-of-rib` | `test/plugin/gr-manual-purge-before-end-of-rib.ci` | AC-16 (a) to (c) through the real entry point, with one restarting peer per case and one watching peer. The test rejects `doctor-bgp-gr-rib-command-failed` on stderr and reads `gr-state` after the last End-of-RIB. Red before the fix, on the rejected diagnostic. The engine's purge is held by one more check in the existing `test/plugin/gr-dynamic-member-as-change.ci`: no `gr-state` row for the member after its AS changed | new |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-graceful-restart-frr` (extended) | `test/interop/scenarios/bgp-graceful-restart-frr/` | FRR 10.7.1 | AC-8 (a): FRR's hard `clear bgp <ze>` sends Cease/Administrative Reset (no N bit exchanged); Ze holds none of FRR's routes within a bound far below Restart Time and withdraws onward (D1) | extend |
| `bgp-llgr-stale-received-frr` | `test/interop/scenarios/bgp-llgr-stale-received-frr/` (`ze.conf`, `frr.conf`, `frr-backup.conf`, `frr-sink.conf`) | FRR 10.7.1 three times: `frr` EBGP source with LLGR, `frr-backup` EBGP competitor without GR or LLGR, `frr-sink` IBGP receiver without GR or LLGR behind Ze's `send-community none` | AC-8 (b): the capability preconditions, phase 1 depreference (D3), phase 2 EBGP withhold with the P2 control (D4) and Section 4.6 delivery with `llgrStale` and `noExport` under `send-community none` (D5a, D5b); red on today's HEAD for the `noExport` check | new |
| `bgp-gr-restart-bits-frr` | `test/interop/scenarios/bgp-gr-restart-bits-frr/` | FRR 10.7.1 as the helper | AC-12: Ze restarts with `fib kernel`. FRR accepts `short-lived { restart-time 0; }` with families beside `long-lived`, reads the F bits of AC-12 (e), and keeps Ze's unicast routes until the End-of-RIB. With `long-lived` alone it drops them at the return. AC-14: FRR asks for a refresh before Ze's End-of-RIB and gets BoRR, the routes and EoRR after it | new |
| `bgp-gr-restart-bits-bird` | `test/interop/scenarios/bgp-gr-restart-bits-bird/` | BIRD 3.4.1 as the helper | The same as the FRR scenario, on the second implementation | new |
| `bgp-gr-helper-timers-frr` | `test/interop/scenarios/bgp-gr-helper-timers-frr/` | FRR 10.7.1 as the restarting neighbor, started with `-K` | AC-15: FRR returns in time and waits for a peer that stays down. Ze keeps its stale routes until its End-of-RIB. AC-13: FRR announces a long-lived stale time above `max-stale-time`, stays down, and Ze removes its routes at the limit | new |
| `bgp-gr-helper-timers-bird` | `test/interop/scenarios/bgp-gr-helper-timers-bird/` | BIRD 3.4.1 as the restarting neighbor, started with `-R` | The same as the FRR scenario, on the second implementation | new |

Each new scenario runs once with its fix reverted, and that red run is recorded.

## Subsystems changed

- `internal/component/bgp/filterapi/` - the preserved-community registry (register a 4-byte standard community, ask whether a value is preserved, ask whether any is registered, snapshot and restore for test isolation) and the `AttrModAttach` value of the existing one-byte `AttrOp.Action`, keeping `AttrOp` at 32 bytes.
- `internal/component/bgp/policyview/` - D10: the treatment registry takes an owner (a plugin name or the named any-export-filter value, never empty) and an optional attached standard community; `preserve-opaque-attributes` is registered with the any-filter owner and no community.
- `internal/component/bgp/policychain/` - D10: `treatmentsSettable` takes the member's plugin and leaves out a treatment another plugin owns; `applyExternalTreatment` refuses such a set naming the owner and the fix.
- `internal/component/bgp/config/` - D11: this start's `registry.ForwardingStatePreserved` answer goes to the reactor beside what the child's start hook hands it, and the log names the condition that cleared F. D16: the grant expires after the longest sum of both times, and storage is reserved for it.
- `internal/component/bgp/plugins/gr/` - `bgp-gr` registers `LLGR_STALE` (`0xFFFF0006`) as a preserved community, and the treatment `attach-no-export` (owner `bgp-gr`, attached community NO_EXPORT), from its own `init()`; `grFilterDecls` declares `attach-no-export` in `llgr-egress`'s sets (compiled and Stage 1 alike), and `llgrEgressVerdict` emits it on Section 4.6 IBGP delivery. `LLGREgressFilter` and its RFC9494-4.6-2 tagged units are unchanged.
- `internal/component/bgp/plugins/filter_community/` - `genericCommunityHandler` reads the `filterapi` registry in place of its hardcoded `LLGR_STALE` and honours `AttrModAttach` (deduplicated) after Suppress, Set and Remove/Add; code-8 strip sets compiled by `parseCommunityDefinitions` omit registered preserved values while `tag` keeps every configured value.
- `internal/component/bgp/reactor/` - `evaluateLibraryChain`'s raw-override branch restores a registered preserved community the override dropped, on import and export; one helper beside `applyFactsSendCommunity`, called by the live forward, route-server and stale readvertise rails, records `AttrModAttach` for each set treatment's attached community; `wireModVerb` prints `attach`.
- `internal/component/bgp/plugins/rib/` - D8: `attachCommunityCommand`, `attachPhysicalSourceCommunityCommand` and `attachSentSourceCommunityLocked` raise the stale level to `storage.DepreferenceThreshold` only for `LLGR_STALE`; D9: source `mark-stale` and `attach-community` also walk the source's pending-desired rows under the same owner and connection scoping.
- `internal/le/interoplab/bgp/` - the checkers of the five new scenarios and the NOTIFICATION phase of the `bgp-graceful-restart-frr` checker.
- `test/plugin/` - the functional tests named in the TDD Test Plan (`llgr-stale-community-preserved` internal and forked, `llgr-pending-desired-restore-carries-llgr-stale`, `llgr-attach-no-export-refused-from-non-owner`, `gr-restart-forwarding-bit`, `gr-restart-forwarding-bit-per-family`, `refresh-before-end-of-rib`, `llgr-received-stale-time-limit`, `gr-helper-keeps-stale-after-return` internal and forked).
- `test/interop/scenarios/bgp-graceful-restart-frr/` - the configuration the NOTIFICATION teardown phase needs.
- `test/interop/scenarios/` - the configurations of the five new scenarios: Ze and three FRR for `bgp-llgr-stale-received-frr`, and Ze with FRR or BIRD for the four of D12, D16, D17 and D18.
- `standards/rfc/audit/rfc9494/` - the `RFC9494-4.2-6` and `RFC9494-4.3-2` verdicts, re-judged by an independent agent.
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
- `test/plugin/` - D19: `gr-manual-purge-before-end-of-rib`, and one more check in `gr-dynamic-member-as-change`.

The pages this change updates are named in the Documentation Update Checklist (rows 2 to 6, 8 to 10, 12 and 15 to 17).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Two leaves in `bgp-gr`'s own module: `max-stale-time` in the `long-lived` family entry (D17) and `end-of-rib-wait` in `graceful-restart` (D18). Row 2 of the Documentation Update Checklist covers both. D19 adds the hidden command node `request bgp rib purge-retained` with one leaf, the peer |
| YANG validation constraints | Yes | D17: range `0..16777215`. D18: range `1..4095` |
| YANG custom validators | N-A | The range of each new leaf is its whole check; `community-remove ffff0006` stays accepted and inert at runtime (the 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md`: no config refusal) |
| CLI commands/flags | No | None added for an operator. `purge-retained` (D19) is hidden and only the engine sends it |
| CLI grammar (keyword before value) | N-A | None added |
| Editor autocomplete | Yes | The editor completes the two new leaves from the schema |
| Functional test for new RPC/API | Yes | `test/plugin/llgr-stale-community-preserved.ci` and `-forked.ci` |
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
| 2 | Config syntax changed? | Yes | `max-stale-time` (D17) and `end-of-rib-wait` (D18), in `docs/guide/graceful-restart.md`. `docs/guide/configuration.md`, "Startup Convergence Hold": the sentence that says a neighbor running Ze removes the routes five seconds after the Restart Time is replaced by the rule of D18 |
| 3 | CLI command added/changed? | Yes | No new operator command. Three commands gain the answer "postponed" (D12): `docs/architecture/api/commands.md`. The same page describes the hidden `purge-retained` beside `query-retained` (D19) |
| 4 | API/RPC added/changed? | Yes | The `filter-update` schema is unchanged, but what a reply may set narrows (D10): a reply setting a treatment another plugin owns is refused, as for attribute numbers. Pages: `docs/architecture/core-design.md` ("The BGP route view", the owner bullet) and `docs/architecture/bgp/structural-forwarding.md` ("Four costs, and what replaced them": `attach-no-export` is `bgp-gr`'s, `preserve-opaque-attributes` stays open) |
| 5 | Plugin added/changed? | Yes | `docs/guide/graceful-restart.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/graceful-restart.md`: Section 4.6 NO_EXPORT surviving `send-community`, preservation across raw overrides, when Ze sets the Forwarding State bit after a restart ("The rule for F", D11 and D16), what a peer with `long-lived` alone costs at the return and the `restart-time 0` form that avoids it (D16), how long Ze keeps the routes of a peer that is back ("Peer Restarts" and "Fail-Safe", D18), and what a purge by hand leaves and which command the engine runs to end a retention (D19); `docs/architecture/storage-backends.md` ("BGP graceful-restart permission"): the longer grant |
| 7 | Wire format changed? | No | Standard RFC 1997 4-octet `COMMUNITIES` format unchanged |
| 8 | Plugin SDK/protocol changed? | Yes | `pkg/plugin/rpc` gains the name of the answer "End-of-RIB not sent yet" (D12), documented in `docs/architecture/api/process-protocol.md`. No message changes its fields, but the accepted replies of the plugin protocol narrow for a third-party export filter (D10); documented on the pages of row 4, which a plugin author reaches from `docs/architecture/api/process-protocol.md` through the filter chain reference |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/audit/rfc9494/RFC9494-4.2-6.json`, `standards/rfc/audit/rfc9494/RFC9494-4.3-2.json`, and discrimination records (`standards/rfc/short/rfc9494.md` already dropped the 4.3-2 `{gap}`) |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` |
| 11 | Affects daemon comparison? | No | No daemon comparison table rows change |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (`Policy Filter Chain`: the departure under `### Documents departed from`, `AttrModAttach`, `TreatmentAttachNoExport`, preserved-community registration) and `docs/architecture/meta/filter-community.md` ("Ordering", the strip-exemption wording); `docs/architecture/core-design.md` ("The BGP route view": treatment owners and attached communities); `docs/architecture/plugin/plugin-system.md` (the registration fields: the families a plane keeps, D16); `docs/architecture/plugin/rib-storage-design.md` ("Stale Route Tracking (Graceful Restart)": the deadline after the return, D18, and which purge ends a cycle, D19); `docs/architecture/behavior/peer-lifecycle.md` (the sentence that names the command of the engine's purge, D19) |
| 13 | Route metadata keys added/changed? | No | `stale` and `rebuilt` metadata keys are already documented at HEAD |
| 14 | Prometheus counters added/changed? | No | None added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | One hidden command, `request bgp rib purge-retained` (D19), on the pages of rows 3 and 12. No new plugin, event, send type, or capability; `bgp-gr:llgr-egress` adds one treatment field to its existing `Sets` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked with `./le spec citation anchors`: the pages this spec updates (`docs/architecture/core-design.md`, `docs/architecture/meta/filter-community.md`, `docs/architecture/testing/interop.md`, `docs/guide/graceful-restart.md`); declared `// Design:` page `docs/architecture/buffer-architecture.md` (declared by `reactor_api_forward.go`) is unaffected because `AttrModAttach` reuses the existing buffer-first `ModAccumulator` and `buildModifiedPayload` path into the caller's pooled buffer without changing buffer ownership or encoding contracts |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/graceful-restart.md` readvertisement and community preservation examples |

## Design presentation

### What changes

This spec finishes the remaining BGP control-plane Graceful Restart and Long-Lived
Graceful Restart compliance fixes after D1, D2, D3, D4, and D6 landed in HEAD,
and splits D7 (Restarting Speaker forwarding-state deferral against IGP routes)
into child spec
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`.
Specifically: `bgp-gr` registers `LLGR_STALE` (`0xFFFF0006`) in a `filterapi`
preserved-community registry so `bgp-filter-community` removes its hardcoded
constant and exempts `LLGR_STALE` from code-8 strip sets at config parse;
`reactor/filter_library.go::evaluateLibraryChain` restores dropped preserved
communities on both import and export raw overrides (the 2026-10-14 LLGR_STALE
row of `docs/guide/graceful-restart.md`); `bgp-gr`'s `llgr-egress` signals RFC
9494 Section 4.6 `NO_EXPORT` protection across both internal and forked
transports via a registered `policyview.Treatment` (`TreatmentAttachNoExport`),
which the live forward, route-server and stale readvertise rails translate into
a new `filterapi.AttrModAttach` op that survives `send-community` Suppress
without letting operator `AttrModAdd` tags leak past `send-community none` (the
2026-10-14 NO_EXPORT row of the same page); every treatment now has an owner,
so only `bgp-gr` can set `attach-no-export` (D10); `bgp-rib`'s
`attach-community` commands raise `StaleLevel` to `DepreferenceThreshold` only
for `LLGR_STALE` (D8), and its source commands reach pending-desired rows (D9);
`RFC9494-4.2-6` and `RFC9494-4.3-2` reach `enforced` audit verdicts; and two FRR
10.7.1 interop scenarios prove NOTIFICATION teardown and received `LLGR_STALE`
end to end.

Five changes concern what an operator sees at a restart:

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

### Before and after

1. **Section 4.6 IBGP peer with `send-community none`:**
   - Before: `llgr-egress` adds `NO_EXPORT` in `exportWireOverride`, then `applyFactsSendCommunity` suppresses code 8 and `genericCommunityHandler` keeps only `LLGR_STALE`, so the IBGP non-LLGR peer receives `COMMUNITIES: 65535:6` without `NO_EXPORT` (violating RFC 9494 Section 4.6).
   - After: `llgr-egress` sets `attach-no-export`, the live forward, route-server and stale readvertise rails emit `AttrModAttach` for `NO_EXPORT`, and the IBGP non-LLGR peer receives `COMMUNITIES: 65535:6 65535:65281` with `LOCAL_PREF 0`, while operator `community { tag }` values stay suppressed.
2. **Import or export raw-override filter dropping `LLGR_STALE`:**
   - Before: `evaluateLibraryChain` returns the raw-override bytes verbatim, dropping `LLGR_STALE` from the stored or advertised route.
   - After: `evaluateLibraryChain` detects any registered preserved community present in the input and missing from the raw override, and restores it into `COMMUNITIES` via `buildModifiedPayload`.
3. **Hardcoded `LLGR_STALE` in `bgp-filter-community` and ingress strip:**
   - Before: `filter_community/handler.go` hardcodes `llgrStaleWire`, and `ingressStripCommunities` strips `65535:6` before `rewriteVerdict` emits a remove op that `genericCommunityHandler` later discards.
   - After: `bgp-gr` registers `0xFFFF0006` via `filterapi.RegisterPreservedCommunity`; `filter_community` reads the registry in both `genericCommunityHandler` and `parseCommunityDefinitions`.
4. **`request bgp rib attach-community` with a non-LLGR community:**
   - Before: attaching `65000:100` to GR-stale routes unconditionally raises `StaleLevel` to 2, depreferencing routes that are not `LLGR_STALE`.
   - After: only attaching `ffff0006` raises `StaleLevel` to 2; any other community keeps `StaleLevel` unchanged.
5. **Interop and RFC verdicts:**
   - Before: `RFC9494-4.2-6` is `weak`, `RFC9494-4.3-2` has no audit verdict, `bgp-graceful-restart-frr` skips NOTIFICATION teardown, and no received-`LLGR_STALE` interop scenario exists.
   - After: both verdicts are independently judged `enforced`, and both interop scenarios pass against FRR 10.7.1 (after failing with each fix reverted; the `noExport` check of `bgp-llgr-stale-received-frr` fails on today's HEAD).
6. **A third-party export filter sets `attach-no-export`:**
   - Before: the chain accepts it, and once D5b lands the destination would receive NO_EXPORT past `send-community none` on any route the filter chose.
   - After: the set is refused: `sets attach-no-export, which only a filter of bgp-gr may set at this attachment; remove attach-no-export from the filter's declared sets`. `bgp-rs` still sets `preserve-opaque-attributes`, which any export filter may set.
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

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Send the BoRR anyway (D12) | `RFC7313-4-6` forbids it |
| Send the routes with neither BoRR nor EoRR (D12) | `RFC7313-4-1` asks for the BoRR before the routes of a refresh, and the peer could purge nothing |
| Hold the refresh event itself in the session, away from every plugin, until the End-of-RIB is sent (D12) | One place instead of two, but a script on a `manual-eor` peer may be the one that requests the End-of-RIB: it would wait for an event that waits for it |
| Have BGP list the families a forwarding plane keeps (D16) | BGP would name a plane's facts, and each new plane would need an edit in BGP. The plane registers them |
| Refuse a peer's OPEN when its stale time is above the limit (D17) | The RFC lets Ze reduce the value locally, and a refused session loses every route |
| Change `gr_egress.go::LLGREgressFilter` to emit `AttrModAttach` directly (2026-10-14 round-6 design) | After `spec-filter-wire-6-stage-filters`, `LLGREgressFilter` runs inside `gr_filter.go::evaluateLLGREgress` (possibly in a forked process) and translates ops into `rpc.FilterSet`s baked into `exportWireOverride`; `applyFactsSendCommunity` runs later in the reactor on a fresh `ModAccumulator`, so `AttrModAttach` inside `gr_egress.go` would never reach `applyFactsSendCommunity` and would needlessly require changing two RFC9494-4.6-2 tagged tests (retiring Q-8) |
| Exempt every `AttrModAdd` from `AttrModSuppress` in `genericCommunityHandler` | Would leak operator `community { tag }` and policy `community-add` values past `send-community none` |
| Add `NO_EXPORT` (`0xFFFFFF01`) to `filterapi`'s preserved-community registry | Would prevent operators from stripping received `NO_EXPORT` on ordinary non-LLGR routes, which no RFC requires |
| Keep treatments open to any export filter and document `attach-no-export` as a plugin surface (D10) | Any third-party filter could then force NO_EXPORT past `send-community none` on any route, which neither RFC 9494 Section 4.6 nor the 2026-10-14 NO_EXPORT row allows: that row lets the GR egress filter's NO_EXPORT survive the Suppress, nothing else |
| Gate `attach-no-export` alone with a treatment-specific check | A second mechanism beside the owner test attribute numbers already have; the owner argument covers every future treatment at no extra cost |
| Make `preserve-opaque-attributes` owned by `bgp-rs` | Narrows a surface two pages document as open to any export filter, with no RFC or defect requiring it; that would be a scope change for Thomas |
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
| Keep D7 (Restarting Speaker forwarding deferral vs IGP) inside this spec | D7 touches `locrib`, `sysrib`, `zefs`, and Linux/QEMU kernel verification, completely disjoint from BGP filter/community/interop work; splitting into child spec `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` keeps both designs focused |

### Documents departed from

| Document | Section | Before | After | Rationale and doc update |
|----------|---------|--------|-------|--------------------------|
| `docs/architecture/core-design.md` | `Policy Filter Chain` (the `bgp-gr` paragraph on LLGR_STALE restoration) | `llgr-egress` restores `LLGR_STALE` only via `runFinalJudges` on export; *"without `bgp-gr` in the chain nothing runs and an operator's removal stands. An import member can still strip the community before any export chain runs."* | `bgp-gr` registers `LLGR_STALE` (`0xFFFF0006`) in `filterapi`'s preserved-community registry at `init()`, `filter_community` preserves registered values across Suppress, Set, Remove, and code-8 ingress strip sets even without `bgp-gr` in the chain, and `evaluateLibraryChain` restores any dropped registered preserved community on both import and export raw overrides unconditionally on presence. | The 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md`: RFC 9494 Section 4.3 (*"The LLGR_STALE community MUST NOT be removed when the route is further advertised"*) binds unconditionally on presence and must not be defeated by an import strip, raw override, or chain omitting `bgp-gr`, while keeping `bgp-gr` as the sole owner of the `LLGR_STALE` constant via registration. `docs/architecture/core-design.md` (`Policy Filter Chain`) is updated in this spec (Documentation Update Checklist rows 12 and 16). |
| `docs/guide/graceful-restart.md` | Fail-Safe | *"The timer keeps running after the peer reconnects"* | The return gives the timer a new deadline: `end-of-rib-wait` plus 5 seconds, counted from the return | D18. The page describes the code of today, and none of its decision rows says it, so no decision of Thomas is departed from. Rows 2 and 6 of the checklist |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | A family in conventional GR *"keeps its own Restart Time plus five seconds."* | True until the session is back; from then on `end-of-rib-wait` plus 5 seconds | D18, as above. Row 12 of the checklist |
| `docs/architecture/plugin/rib-storage-design.md` | Stale Route Tracking (Graceful Restart) | The RIB discards the cycle when the peer goes down without *"retention or an operator purges the last stale path, even with no Adj-RIB-In."* | An operator's purge ends only a cycle that an operator opened. A cycle of `bgp-gr` stays until `bgp-gr` releases it, its safety timer ends or the engine ends the retention | D19. The page describes the code of today and records no decision of Thomas here. Row 12 of the checklist |
| `docs/guide/graceful-restart.md` | When the engine ends a retention | *"The engine runs `request bgp rib purge-stale` for the address."* | The engine runs the hidden `request bgp rib purge-retained` | D19, as above. Row 6 of the checklist |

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

1. **Phase: Wiring (MANDATORY FIRST)** -- in `internal/component/bgp/filterapi/`, the preserved-community registry and `AttrModAttach`; in `internal/component/bgp/plugins/gr/`, the `init()` registration of `0xFFFF0006` and `attach-no-export` in `grFilterDecls`; in `internal/component/bgp/policyview/`, `FieldAttachNoExport` and `TreatmentAttachNoExport`. Failing wiring tests first: `TestPreservedCommunityRegistrySnapshotRestore`, `TestGRInitRegistersLLGRStalePreserved`, `TestLLGREgressSetsAttachNoExportTreatment`, and `test/plugin/llgr-stale-community-preserved.ci` red.
2. **Phase: D5a (Preserved-community registration, strip exemption, and raw-override restore)** -- in `internal/component/bgp/plugins/filter_community/`, `genericCommunityHandler` reads the registry and `parseCommunityDefinitions` compiles strip sets without preserved values; in `internal/component/bgp/reactor/`, `evaluateLibraryChain` restores a dropped preserved community on raw overrides. Tests: `TestCommunityHandler_PreservedFromRegistry`, `TestIngressStripExemptsPreservedCommunity`, `TestIngressRawOverrideRestoresPreservedCommunity`, `TestEgressRawOverrideRestoresPreservedCommunity`. Re-record affected discrimination records (`RFC9012-11-10`, `RFC9494-4.3-2`, and any `evaluateLibraryChain` records). Update `docs/architecture/meta/filter-community.md` ("Ordering") wording.
3. **Phase: D10 then D5b (treatment owner, then Section 4.6 `NO_EXPORT` under `send-community` Suppress)** -- D10 first, in the same phase so `attach-no-export` never exists without its owner: in `internal/component/bgp/policyview/` the owner and attached-community arguments, in `internal/component/bgp/policychain/` the plugin test in `treatmentsSettable` and the refusal; tests `TestTreatmentRegistryRequiresOwner`, `TestTreatmentSetRefusedFromNonOwner`, `test/plugin/llgr-attach-no-export-refused-from-non-owner.ci`; pages `core-design.md` ("The BGP route view") and `structural-forwarding.md`. Then D5b: in `internal/component/bgp/plugins/gr/`, `init()` registers `attach-no-export` and `llgrEgressVerdict` emits it; in `internal/component/bgp/reactor/`, the one attach helper is called by the live forward, route-server and stale readvertise rails (test `TestStaleReadvertisePreservesSection46NoExportUnderSendCommunityNone` beside the others) and `wireModVerb` prints `attach`; in `internal/component/bgp/plugins/filter_community/`, `genericCommunityHandler` honours `AttrModAttach` (deduplicated). Tests: `TestCommunityHandler_AttachSurvivesSuppress`, `_AttachSurvivesSet`, `_AttachNoDuplicateWhenPresent`, `_AddDroppedBySuppress`, `TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone`, `TestWireModVerbAttach`, `test/plugin/llgr-stale-community-preserved.ci` and `-forked.ci`. Update `docs/architecture/core-design.md` (`Policy Filter Chain`) and `docs/guide/graceful-restart.md`.
4. **Phase: D8 (`attach-community` depreference scope)** -- in `internal/component/bgp/plugins/rib/`, `attachCommunityCommand` and `attachPhysicalSourceCommunityCommand` raise the level to `storage.DepreferenceThreshold` only for `attribute.CommunityLLGRStale`, and `attachSentSourceCommunityLocked` skips only fresh entries (`level == storage.StaleLevelFresh`, in place of `level < storage.DepreferenceThreshold`), so sent copies receive an attached non-LLGR community at their own level (1) and take level 2 for `LLGR_STALE`. Tests: `TestAttachCommunityDepreferencesOnlyLLGRStale`. Re-record affected `RFC9494-4.3-1` discrimination records.
5. **Phase: D9 (pending-desired rows during LLGR)** -- in `internal/component/bgp/plugins/rib/`, source `mark-stale` and `attach-community` also walk the source's pending-desired rows under the owner and connection scoping `matchesSent` applies, raising the row's stale level and attaching the community to the attributes its restore sends, under D8's rule. Tests: `TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale` and `test/plugin/llgr-pending-desired-restore-carries-llgr-stale.ci` (AC-9).
5a. **Phase: D19 (purge by hand), independent of the child, before 5c** -- in `internal/component/bgp/plugins/rib/`, `purgeStaleCommand` deletes the cycle only when no source connection owns it, and the hidden `purge-retained` runs the same removal and always deletes it; its name in `internal/core/bgp/ribevents/`, its hidden node and forwarding entry in `internal/component/bgp/plugins/cmd/rib/`; in `internal/component/bgp/reactor/`, `purgeStalePaths` sends it. Update the comment of `runRetainedPurge`. Test: `test/plugin/gr-manual-purge-before-end-of-rib.ci`, red first (AC-16), and the `gr-state` check in `test/plugin/gr-dynamic-member-as-change.ci`. Pages: `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/api/commands.md`, `docs/guide/graceful-restart.md`.
5b. **Phase: D11 and D16 (the rule for F, then the longer window), after the child spec lands** -- one phase, landed together. First the rule: the preserving plane declares its families; the reactor combines the grant, the record-valid fact, the missing prefixes, `registry.ForwardingStatePreserved` and the running deferral into one answer per family, applies it to code 64 and code 71 when the OPEN is built, and logs the condition that cleared F; the configured code 71 value carries F clear; the comment of `SetFBit` that gives the false reason is corrected. Then the window: the grant and its storage count the Long-Lived Stale Time. Tests: `TestForwardingStateBitNeedsRecordOfThisBoot`, `TestForwardingStateBitPerFamily`, `TestKernelPlaneDeclaresOnlyFamiliesItKeeps`, `TestLLGRConfiguredValueCarriesFClear`, `TestRestartWindowCountsLongLivedStaleTime`, `test/plugin/gr-restart-forwarding-bit.ci`, `test/plugin/gr-restart-forwarding-bit-per-family.ci` (AC-11, AC-12). Pages: `docs/guide/graceful-restart.md`, `docs/architecture/storage-backends.md`, `docs/architecture/plugin/plugin-system.md`.
5c. **Phase: D18 (stale routes after the return), independent of the child** -- the leaf and its default (C-3), the timer in `internal/component/bgp/plugins/gr/`, and the new deadline of the safety timer in `internal/component/bgp/plugins/rib/`. Tests: `TestEndOfRIBWaitEndsStaleRoutesAfterReturn`, `TestReturnMovesStaleDeadlineOfStaleRoutesOnly`, `test/plugin/gr-helper-keeps-stale-after-return.ci` and `-forked.ci` (AC-15). Pages: `docs/guide/graceful-restart.md`, `docs/guide/configuration.md`, `docs/architecture/plugin/rib-storage-design.md`.
5d. **Phase: D17 (limit on a received stale time), independent of the child** -- the leaf, its default (C-1), and the one place that lowers the received value. Tests: `TestRFC9494ReceivedStaleTimeIsLimited`, `test/plugin/llgr-received-stale-time-limit.ci` (AC-13). Pages: `docs/guide/graceful-restart.md`, with the setting's syntax and an example.
5e. **Phase: D12 (refresh before the End-of-RIB), independent of the child** -- the named refusal in `pkg/plugin/rpc/` and the reactor, then the kept family in `internal/component/bgp/plugins/rib/` for every answer path and in `internal/component/bgp/reactor/` for `rib from disable`, then the word "postponed" in the three commands. Tests: `TestRefreshRefusalNameCrossesRPC`, `TestPeerGroupResetReportsPostponed`, `TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`, `TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`, `test/plugin/refresh-before-end-of-rib.ci` (AC-14). Pages: `docs/architecture/update-building.md`, `docs/architecture/api/process-protocol.md`, and the guide text on `clear bgp rib out`.
6. **Phase: Interop (I1, and D12, D16, D17, D18)** -- extend `test/interop/scenarios/bgp-graceful-restart-frr/` with the NOTIFICATION teardown phase, add `test/interop/scenarios/bgp-llgr-stale-received-frr/` and the four `bgp-gr-restart-bits` and `bgp-gr-helper-timers` scenarios, each with its checker in `internal/le/interoplab/bgp/`, confirm red with each fix reverted and green with it in place, and update `docs/architecture/testing/interop.md`.
7. **Phase: Verdicts & Journal Closure (V1)** -- add `TestRFC9494Section42SelfAttachFullSection43Procedures`, record all new and refreshed discrimination records, verify `./le rfc check` clean, obtain independent `enforced` audit verdicts for `RFC9494-4.2-6` and `RFC9494-4.3-2`, and mark every owned journal row `fixed:` in Commit A.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-16 has an implementation and a passing test |
| Feature completeness | Both internal and forked `bgp-gr` / `bgp-filter-community` pass `llgr-stale-community-preserved` |
| Correctness | `AttrModAttach` never duplicates `NO_EXPORT` when `send-community` allows standard communities; `AttrModAdd` stays dropped by Suppress and Set; raw-override restore preserves all other override edits; `attach-community` raises level only for `0xFFFF0006` |
| Data flow | `filter_community` holds zero LLGR constants; `llgr-egress` communicates `NO_EXPORT` protection only via `policyview.TreatmentAttachNoExport` (surviving process boundary) |
| Rule: performance | `AttrOp` stays 32 bytes; zero allocations on `genericCommunityHandler` retained-run path; raw-override restore does zero work when `raw == nil` or input carries no preserved community |
| Rule: rfc-compliance | Every new enforcing function quotes its RFC 9494 Section 4.3 / 4.6 sentence; `./le rfc check` passes with zero violations |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Zero hardcoded `LLGR_STALE` constant in `filter_community` | `git grep -n "llgrStaleWire\|FFFF.*0006\|65535:6" internal/component/bgp/plugins/filter_community/` returns no non-test match |
| Internal and forked `.ci` proofs pass | `./le test plugin llgr-stale-community-preserved` and `llgr-stale-community-preserved-forked` |
| Interop scenarios pass (after red confirmation) | `./le test integration interop` for `bgp-graceful-restart-frr`, `bgp-llgr-stale-received-frr`, `bgp-gr-restart-bits-frr`, `bgp-gr-restart-bits-bird`, `bgp-gr-helper-timers-frr` and `bgp-gr-helper-timers-bird` |
| Audit verdicts `enforced` and records clean | `./le rfc check` exits 0; `standards/rfc/audit/rfc9494/RFC9494-4.2-6.json` and `RFC9494-4.3-2.json` report `"verdict": "enforced"` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Malformed `COMMUNITIES` lengths are already treat-as-withdraw at receipt (RFC 7606); raw-override restore ignores partial trailing bytes and fails closed if `buildModifiedPayload` refuses |
| Policy bypass | Preserved-community registry holds `LLGR_STALE` (`0xFFFF0006`) only; `TreatmentAttachNoExport` is owned by `bgp-gr`, so the chain accepts it from `bgp-gr:llgr-egress` alone and refuses it from every other plugin's export filter (D10, AC-10, negative test `TestTreatmentSetRefusedFromNonOwner` and `llgr-attach-no-export-refused-from-non-owner.ci`); operator `community { tag }` / `community-add` (`AttrModAdd`) never leak past `send-community none` |
| False protocol claim | The Forwarding State bit is set for a family only under the five conditions of "The rule for F" (AC-11, AC-12); every unproven case, a failed listing included, clears it |
| A peer that holds Ze's memory | `max-stale-time` bounds a peer that is gone (D17), and `end-of-rib-wait` a peer that is back and never says it is done (D18) |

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
| `escape-hatch-scoped-wider-than-its-justification` | 2026-10-18 | `attachCommunityCommand` (`rib/rib_commands_community.go`) -- fixed by D8 |
| `guard-added-to-one-half-of-a-pair.md` | 2026-11-06 | BGP forward rails and import chain, RFC 9494 Sections 4.3 and 4.6 (raw import override stripping `LLGR_STALE`) -- fixed by D5a / AC-4 |
| `declared-format-contradicts-payload` | 2026-10-02 | `formatCapability` (`format/decode.go`) -- fixed in HEAD (`buf[2:]`), close row in Commit A |
| `unwired-feature` | 2026-09-08 | `parseGRCapValue` (`gr/gr_capability.go`) -- fixed in HEAD (GR family tuples), close row in Commit A |
| `test-against-broken-path` | 2026-10-23 | `TestLateReflectorClaimsExistingReplayOwner` (`adj_rib_in/rib_validation_config_test.go`) -- fixed in HEAD (`NewBridgedConn`), close row in Commit A |
| `false-synchronization-claim` | 2026-10-31 | `retainRoutes` (`rib/rib_commands.go`) -- `gr.go` now uses `source retain-routes` (`peerMeta` + `dispatchSourceAnswer`); verify and close row in Commit A |
| `value-computed-once-never-refreshed` | 2026-12-04 | pending-desired rows (`rib/rib_replay_pending.go`) restored during LLGR without LLGR_STALE, RFC 9494 Section 4.3 -- open, fixed by D9 / AC-9 |
| `normal-state-logged-at-error.md` | 2026-12-19 | A manual `request bgp rib purge-stale` can leave `bgp-gr` reporting `doctor-bgp-gr-rib-command-failed` when it later releases the same connection -- open, fixed by D19 / AC-16 |
| `silent-fall-through.md` | 2026-12-22 | a refresh before Ze's own End-of-RIB gets an EoRR with no BoRR, or no answer (RFC 7313 Section 4) -- open, D12, AC-14 |
| `constant-reported-as-measured-state.md` | 2026-12-22 | F bit: one answer for every family in code 64 (`SetFBit`), a constant in code 71 (`parseLLGRCapValueWithOmissions`) -- open, D16 / AC-12 |
| `mandatory-algorithm-absent.md` | 2026-12-22 | no local limit on a received Long-Lived Stale Time (`enterLLGRLocked`, RFC9494-4.2-11) -- open, D17 / AC-13 |
| `requirement-applied-outside-the-case-it-names.md` | 2026-12-22 | the Restart Time plus 5 seconds, counted from the loss, ends the stale routes of a neighbor that is back (`autoExpireStale`, `grTimerMargin`) -- open, D18 / AC-15 |

## Work Not Done

| Item | Destination spec |
|------|------------------|
| D7: Restarting Speaker forwarding-state retention against competing IGP routes during `selectionDeferral` (`RFC4724-4.1-1`, journal row `reconciler-claims-state-another-owner-installed` 2026-11-24) | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| D12: an answer refused because Ze's End-of-RIB is not sent yet is kept per family and sent whole after it | Send the BoRR early; send the routes with no markers; hold the refresh event back from every plugin | The ordinary refresh already keeps a refused refresh. The first two break RFC 7313 Section 4, and the third can block a script that requests the End-of-RIB |
| D16: each forwarding plane registers the families it keeps, and code 64 and code 71 share one answer per family | A family list inside BGP; keep one answer for all families | A plane knows its own facts, and BGP names no plane |
| D17: a local limit, `max-stale-time`, applied when the long-lived timer starts | Refuse the peer's OPEN; no limit | RFC 9494 Section 4.2 asks for a local limit. Its default value is C-1, still a proposal |
| D5a: `filterapi` preserved-community registry populated by `bgp-gr` at `init()`, consulted by `genericCommunityHandler`, `parseCommunityDefinitions`, and `evaluateLibraryChain` raw-override branch | Hardcode `llgrStaleWire` in `filter_community`; handle raw overrides only in `llgr-egress` `JudgesFinal` | Removing the hardcoded constant keeps `bgp-gr` owning its protocol surface (`ai/doors/system.md`); restoring in `evaluateLibraryChain` covers both import (no `runFinalJudges`) and export raw overrides unconditionally, as the 2026-10-14 LLGR_STALE decision row of `docs/guide/graceful-restart.md` requires ("unconditional on presence") |
| D5b (the 2026-10-14 NO_EXPORT decision row of `docs/guide/graceful-restart.md`): `policyview.TreatmentAttachNoExport` set by `llgr-egress` over `filter-update`, turned into `filterapi.AttrModAttach` by one helper beside `applyFactsSendCommunity` on the three rails (live forward, route server, stale readvertise), honoured by `genericCommunityHandler` with deduplication | Change `gr_egress.go::LLGREgressFilter` to emit `AttrModAttach` directly; exempt all `AttrModAdd` from Suppress; put `NO_EXPORT` in the preserved-community registry; patch only the two forward rails | `llgr-egress` runs in the export chain (internal or forked) before `applyFactsSendCommunity`; a `policyview.Treatment` crosses the process boundary using existing machinery, preserves operator `send-community none` isolation for every other community, and keeps `LLGREgressFilter` and its RFC9494-4.6-2 tagged units unchanged. The stale readvertise rail (`evaluateStaleForwardWholeChain`) carries most LLGR-stale routes, so a fix on two rails would miss the case the row names |
| D10: every treatment registered with an owner; `treatmentsSettable` takes the member's plugin and `applyExternalTreatment` refuses a set from a filter of another plugin, naming the owner and the fix; `attach-no-export` registered from `gr/register.go::init()` with owner `bgp-gr`; `preserve-opaque-attributes` keeps the named any-filter owner | Keep treatments ownerless (any export filter may set any treatment); hardcode a check for `attach-no-export` in `policychain`; register `attach-no-export` in `policyview/register.go` | An ownerless `attach-no-export` would let any third-party export filter attach a NO_EXPORT that survives `send-community none` for any route, outside the RFC 9494 Section 4.6 case; attribute numbers already solve the same problem with `attributeNumbersSettable` and its owner refusal, so the treatment registry follows that mechanism rather than adding a second one. Registering from the owner's `init()` keeps engine packages free of the plugin's name (`ai/doors/system.md`), and the named any-filter value keeps the documented `preserve-opaque-attributes` surface |
| D11 and D16: Ze sets F for a family only when the five conditions of "The rule for F" hold. The child gathers the evidence, and this spec turns it into bits. R is the child's (D14, D15) | Keep F from this start's configuration alone; set F from the record alone; clear F for every family when one prefix is missing; keep F for as long as the grant lasts | RFC 4724 Section 4.1 allows F for a family only "if the forwarding state has indeed been preserved for that address family during the restart": a fact about the plane, not about the configuration. Ze can know each condition at the moment it builds the OPEN |
| D16: the grant lasts for the longest sum of the Restart Time and the Long-Lived Stale Time, and lands with the rule for F | Keep the Restart Time alone; list long-lived families in code 64 | A helper keeps Ze's routes for that sum (RFC 9494 Section 4.2). The decision of 2026-11-22 keeps code 64 at `0000` for a peer with `long-lived` alone |
| D18: a returned peer's stale routes stay until its End-of-RIB or until `end-of-rib-wait` ends, counted from the return | Keep the Restart Time plus 5 seconds from the loss; no limit; a timer in `bgp-rib` alone | RFC 4724 Section 4.2 limits the time before the return and leaves the time after it to an optional, configurable timer. The default is C-3, still a proposal |
| D19: an operator's purge keeps the cycle that `bgp-gr` opened, and the engine ends a retention with its own hidden command | Ignore the refusal in `bgp-gr`; answer zero for an unknown connection, or remember finished ones, in `bgp-rib`; one command for both callers | The owner of a cycle ends it, as the source `purge-stale` already leaves it to `bgp-gr`. Real refusals stay reported |
| D8: scope `DepreferenceThreshold` raise in `attach-community` to `attribute.CommunityLLGRStale` | Keep raising level for any attached community | RFC 9494 Section 4.3 justifies depreference for `LLGR_STALE` alone |
| Split D7 into child spec `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md` | Keep D7 inside this control-plane spec | D7 spans `locrib`, `sysrib`, `zefs`, and Linux/QEMU kernel forwarding verification, completely independent of BGP filter/community/interop phases |

## Known Limitations

- RFC 8538 N-bit retention stays in `plan/post-release/features/spec-gr-advanced.md`.
- RFC9494-4.2-7, 4.2-9, 4.2-10, and 5-2 are already implemented in HEAD (`18b491ae23`, `26d70dfa0d`, `21587224da`, `3c2a055fd9`).
- D11 fails closed (R-8): when the child's retained-routes record failed to write at the stop, or comes back damaged, Ze advertises R with F clear even if the kernel did keep its routes, so the helpers flush them at reconnect (RFC 4724 Section 4.2). RFC 4724 Section 4.1 allows F only where preservation is known, and the record is the only evidence; the write or decode failure is reported by the child under `doctor-bgp-gr-marker`.
- One missing prefix clears F for its whole family (D11), because the bit has no finer unit. A removal that happens after the start hook ran is a change to forwarding after the restart and is not reported by the bit.
- A peer with `long-lived` alone loses Ze's stale routes when Ze is back, whatever F says in code 71 (D16). The guide gives the form that keeps them.
- `plan/post-release/features/spec-gr-advanced.md` (its AC-7 and Q-1) keeps the one wait for End-of-RIB that D18 does not end: a family whose long-lived timer ran out after the return. Ze has removed its routes by then and keeps only its state.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code: RFC
9494 Section 4.3 at `gr/register.go` preserved-community registration,
`filter_community/config.go` strip exemption, `filter_community/handler.go`
preserved-community lookups, `reactor/filter_library.go` raw-override restore,
and `rib` `attach-community` `LLGR_STALE` guard; RFC 9494 Section 4.6 at
`gr/gr_filter.go::llgrEgressVerdict` `TreatmentAttachNoExport` emission,
the `TreatmentAttachNoExport` registration in `gr/register.go` (with its
owner, D10), the one reactor helper that records the `AttrModAttach` ops
for the three rails, `policychain/sets_treatment.go::applyExternalTreatment`'s
owner refusal (D10: the Section 4.6 case is the only one that justifies a
NO_EXPORT surviving `send-community`), and `filter_community/handler.go`
`AttrModAttach` emission; RFC 4724 Section 4.1 ("can be set only if the
forwarding state has indeed been preserved for that address family during
the restart") where the reactor decides F per family (D11, D16); RFC 9494
Section 4.2 (the sum of both times) at the retention window (D16) and
(`RFC9494-4.2-11`) at the limit on the received time (D17); RFC 4724 Section 4.2
(the optional timer on stale routes) at the timer of D18; and RFC 7313 Section 4
(`RFC7313-4-6`) where an answer is kept until the End-of-RIB (D12).

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 4.2 (`RFC4724-4.2-13`, `RFC4724-4.2-7`, D18) | The stale routes of a returned peer stay until its End-of-RIB, or until the default of `end-of-rib-wait` (C-3) ends. A peer that does not return in its Restart Time loses them then | `end-of-rib-wait` set by the operator; a family in its long-lived period keeps its own deadline | `TestEndOfRIBWaitEndsStaleRoutesAfterReturn` cases (a), (b), (c) and (e) | the same test, case (f) and the reload case, and `test/plugin/gr-helper-keeps-stale-after-return.ci` |
| RFC 9494 Section 4.3 (RFC9494-4.3-2) | `LLGR_STALE` (`0xFFFF0006`) is preserved on further advertisement across `send-community`, `community-remove`, `community { strip }`, and raw-override import/export filters | Non-LLGR communities obey configured `send-community`, `strip`, `remove`, and raw overrides unchanged; `community { tag }` still adds all configured values | `TestCommunityHandler_PreservedFromRegistry`, `TestIngressStripExemptsPreservedCommunity`, `TestIngressRawOverrideRestoresPreservedCommunity`, `TestEgressRawOverrideRestoresPreservedCommunity`, `test/plugin/llgr-stale-community-preserved.ci` | `test/plugin/send-community-suppress.ci`, negative polarity arms of each unit |
| RFC 9494 Section 4.6 (RFC9494-4.6-2) | Internal non-LLGR peer receiving an LLGR-stale route receives `NO_EXPORT` (`0xFFFFFF01`) and `LOCAL_PREF 0` even when `send-community` suppresses standard communities | Operator `community { tag }` and policy `community-add` (`AttrModAdd`) remain suppressed under `send-community none`; LLGR-capable peers receive routes unchanged | `TestCommunityHandler_AttachSurvivesSuppress`, `TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone`, `test/plugin/llgr-stale-community-preserved.ci`, `-forked.ci` | `TestCommunityHandler_AddDroppedBySuppress`, `test/plugin/llgr-stale-community-preserved.ci` tag step |
| RFC 4724 Section 4.1 (Forwarding State bit, D11) | Default `fib { kernel { } }` with `flush-on-stop` absent (false): a `request restart` on the same kernel boot, with the child's retained-routes record handed back valid, advertises R, and F for each family the kernel plane keeps and of which the kernel still holds every recorded prefix, until the deferral ends; every case without a valid record of this kernel boot (a `request reboot`, a stop whose running configuration flushed the kernel, a failed write, a damaged or foreign record), and a kernel that cannot be listed, advertises R with F clear | `flush-on-stop true` keeps its meaning: the kernel is flushed at stop and the next start advertises R only; when R is owed is the child's rule (D14, D15) | `TestForwardingStateBitNeedsRecordOfThisBoot` cases (a) to (d) and (f) to (k) (a cold start sets neither bit), `test/plugin/gr-restart-forwarding-bit.ci` case (a) | `TestForwardingStateBitNeedsRecordOfThisBoot` case (e), `test/plugin/gr-restart-forwarding-bit.ci` case (e) (`flush-on-stop true` -> R only) |
| RFC 9494 Section 4.6 (RFC9494-4.6-2), treatment owner (D10) | `attach-no-export` is set by `bgp-gr:llgr-egress` alone, so NO_EXPORT survives `send-community` suppression only on the Section 4.6 delivery | `preserve-opaque-attributes` stays settable by any filter in a destination's export chain (`bgp-rs:transparency` today) | `TestTreatmentSetRefusedFromNonOwner`, `TestTreatmentRegistryRequiresOwner`, `test/plugin/llgr-attach-no-export-refused-from-non-owner.ci` | `TestTreatmentSetRefusedFromNonOwner` (`bgp-rs` member keeps `preserve-opaque-attributes`) and the existing `bgp-rs` transparency tests |
| RFC 9494 Section 4.2 / 4.3 (RFC9494-4.2-6, RFC9494-4.3-1) | Self-attached `LLGR_STALE` triggers all Section 4.3 procedures; only `LLGR_STALE` raises `StaleLevel` to `DepreferenceThreshold` | Operator/plugin `attach-community` of non-LLGR communities attaches the community without altering `StaleLevel` | `TestRFC9494Section42SelfAttachFullSection43Procedures`, `TestAttachCommunityDepreferencesOnlyLLGRStale` | Negative polarity arm of `TestAttachCommunityDepreferencesOnlyLLGRStale` |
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
- [ ] AC-1..AC-16 all demonstrated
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
