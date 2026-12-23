# Egress attribute rules: provenance and final wire admission

Two RFC 4271 sections, one apart, constrain what an UPDATE carries when ze
relays it. They share one mechanism and they answer an operator filter in
opposite ways. Reading either as the template for the other produces a defect
that no compiler and no type sees.

<!-- source: internal/component/bgp/reactor/forward_local_pref.go -- Section 5.1.5, LOCAL_PREF -->
<!-- source: internal/component/bgp/reactor/forward_med.go -- Section 5.1.4, MULTI_EXIT_DISC -->

RFC 7607 Section 2 adds an unconditional final-wire prohibition: no originated
or propagated route may carry AS zero in AS_PATH, AS4_PATH, AGGREGATOR or
AS4_AGGREGATOR. `Session.writeUpdateBodyWithOptions` applies it after export
transformation on ordinary origination, both forwarding rails, and explicit raw
injection of an UPDATE Ze can parse. Raw bytes that Ze cannot read as one UPDATE
are not judged: Ze sends them as given and then ends the session.
`transmittedASZeroAttribute` visits every attribute occurrence at the recipient's
negotiated width, sharing the receive validators' ASN walkers while leaving
NLRI and internal unknown-AS state untouched. A session with no negotiation and no
send context is read at four octets, the width the route encoders use there.

An offending announcement leaves as a withdrawal through the existing family
synthesizer; original withdrawals survive too. The ordinary ownership filter
prevents a withdrawal for a route the peer never held, while explicit raw writes
retain their raw ownership semantics. A forwarded replacement first projects
the original section identities into withdrawal spans. This keeps the source's
identity and the recipient's assigned ADD-PATH identifier distinct, including
when export policy replaced the complete payload or sizing splits the output.
The projection lasts for that write; the original manifest is restored on
success and failure. The refusal appears in `ze show doctor` and `ze show errors`
under `doctor-bgp-as-zero-outbound`, rate limited per session. Remove AS zero
from the route source, plugin or export policy, then send the corrected route.
This outbound admission does not change
the receive-side distinction: RFC 7606 treats malformed AS_PATH as withdrawn
and discards AGGREGATOR, while RFC 6793 discards malformed AS4 attributes.
The final-socket matrix in `rfc7607_egress_test.go` pairs each zero case with a
real-AS case that must still reach the recipient.
<!-- source: internal/component/bgp/reactor/session_rfc7607.go -- transmittedASZeroAttribute, writeASZeroAsWithdrawal -->
<!-- source: internal/component/bgp/reactor/forward_provenance_withdraw.go -- projectFwdWithdrawals, bindWithdrawalChunk -->
<!-- source: internal/component/bgp/message/rfc7607.go -- AttributeHasASZero -->

## The two rules

| | LOCAL_PREF (Section 5.1.5) | MULTI_EXIT_DISC (Section 5.1.4) |
|---|---|---|
| What the RFC forbids | including the attribute in an UPDATE sent to an external peer | propagating a metric RECEIVED from one neighboring AS to another one |
| What decides | the destination alone | the value's provenance AND the destination |
| An egress filter that SETS it | loses. The Suppress is recorded last and `filterapi.LastSetOrSuppress` makes it win | wins. The suppression is not recorded at all |
| Exemption | RFC 3065 confederations, which ze cannot configure, so the prohibition is absolute | RFC 7947 Section 2.2.3, a route server client, gated on `PeerSettings.RSClient` |
| Predicate | `localPrefAllowedTo` | `medPropagationAllowedTo` |

## Why the precedence differs

Section 5.1.5 prohibits the attribute. A policy that puts LOCAL_PREF on an
external peer's wire is asking for a thing the RFC refuses, so the prohibition
is not a policy the operator may override.

Section 5.1.5 also states the other side: LOCAL_PREF "SHALL be included in all
UPDATE messages that a given BGP speaker sends to other internal peers". A route
learned from an external peer arrives with no LOCAL_PREF, so the forward rails
add LOCAL_PREF 100 toward an internal peer, the same value the announce rail
writes (`planBatchAttrs`). A received value is kept, and so is a value that an
egress filter set. `applyFactsLocalPref` records both operations.

Section 5.1.4 prohibits relaying somebody else's metric. A metric ze sets
toward a peer is what MULTI_EXIT_DISC is for, and an operator who steers
inbound traffic by advertising different metrics to two providers is using the
attribute as designed. So the rule targets the RECEIVED value and leaves an
originated one alone. A blanket suppression of attribute 4 on external egress
would satisfy the letter of Section 5.1.4 and delete the feature.

## How provenance is established

Both forward rails relay an UPDATE another speaker sent, after import policy
has had a chance to rewrite it. Their source payload is that post-import
admitted body, not necessarily the exact received bytes. A MULTI_EXIT_DISC in
it is the received forwarding baseline for this egress comparison.
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyOneMessage -->
<!-- source: internal/component/bgp/reactor/forward_med.go -- applyFactsMED -->

A metric ze originates reaches a peer by two other routes, and both are visible
at the egress transform:

- the announce rails (`writeAnnounceUpdate`, `buildRIBRouteUpdate`), which
  encode a route ze produced and never call the forward transform at all.
- an egress filter, either as a Set operation on the destination's accumulator,
  or as the export policy chain's whole-payload override. The override carries
  no provenance, so the base is compared against the source: a metric that
  differs from the one received was written here.

A policy that rewrites the metric to the value it already held is
indistinguishable on the wire from the propagation Section 5.1.4 forbids, and
the MUST NOT decides that tie.

### Raw-override next-hop provenance

Auto-appended trailing `next-hop:auto` uses the same wire-byte provenance check
when an export chain ends with a whole-payload raw override (`wireOverride`):

- If an earlier chain member already selected an explicit next-hop intent
  (`unchanged`, `self`, `auto`, or an explicit IPv4/IPv6 address), that folded
  intent wins and trailing `next-hop:auto` stands aside.
- Otherwise, Ze compares each emitted next-hop field (`NEXT_HOP` attr 3 and
  `MP_REACH_NLRI` next-hop bytes) in the raw override against the received
  forwarding baseline: a field whose emitted next-hop bytes differ from the
  received bytes was deliberately rewritten by the raw filter and is kept
  intact, while a field whose next-hop bytes match the received bytes still
  receives trailing `next-hop:auto` (rewriting to self on ordinary eBGP).
- Post-policy RFC 2545/4271 scope normalization and refusal gates
  (`applyEgressNextHopScope`, `egressNextHopWithheld`) still inspect the final
  emitted bytes.
<!-- source: internal/component/bgp/policychain/nexthop.go -- NextHopIntent, foldNextHopIntent -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopScope, egressNextHopWithheld -->

### A refused route of Ze's own

When a next hop or a size rule refuses the new version of a route Ze originates,
the peer must not keep the version that it replaces, so Ze withdraws that version.
A version that export policy denies is treated in the same way.
This holds for configured routes too: a static route, a default route, the routes
of a plugin and a named commit. A configured static route is withdrawn from its
NLRI alone, so an attribute that cannot be built cannot stop the withdrawal.
Each of these origins withdraws only a route of its own kind: a static default
route and `default-originate` share one prefix, and a refusal of one leaves the
route of the other. The removal or refusal of a static route also leaves a route
that a command, a participant or a named commit put in its place since. When the
static route had itself replaced a participant's route, that route is sent again
after the withdrawal. When a static default route is refused or removed, the
default route of `default-originate` takes its place.
[Structural forwarding](structural-forwarding.md) states which held routes are
spared.
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- withdrawStaticUpTo, staticRouteNLRI -->
<!-- source: internal/component/bgp/reactor/configured_refused.go -- withdrawRefusedDefault -->
<!-- source: internal/component/bgp/reactor/origin_refused.go -- itemOriginSlot, fwdItem.sparesSlotOf -->
<!-- source: internal/component/bgp/reactor/commit_refused.go -- WithdrawUnbuiltRoutes -->
<!-- source: internal/component/bgp/reactor/peer_static_restore.go -- giveDefaultBackFor -->
<!-- test: internal/component/bgp/reactor/refused_give_back_test.go TestStaticDefaultGivesDefaultOriginateBack, TestRemovedStaticDefaultSparesACommand -->
<!-- test: internal/component/bgp/reactor/refused_review_test.go TestRemovedStaticRouteSparesANamedCommit, TestStaticRouteGivesTheParticipantBack -->

## ATOMIC_AGGREGATE policy admission

RFC 4271 Section 5.1.6 binds the marked received route even if a filter removes
its output marker. Ze therefore restricts modifications of marked message-policy
inputs on both import and export. If output still announces routes, it must
retain a valid ATOMIC_AGGREGATE and announce only an exact native-key subset
of its original chain input. Attribute changes, reordering and route removal
remain supported. Pure withdrawal and EOR output need no marker.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->

The RFC assigns SHOULD NOT to marker removal and MUST NOT to making NLRI more
specific. This release boundary is stronger than those requirements. New marked native
keys are unavailable even when a raw rewrite is less specific or disjoint.
That optional facility would require an explicit relationship between raw
output routes and their received sources. A raw UPDATE supplies none.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->
<!-- source: standards/rfc/full/rfc4271.txt -- Section 5.1.6 -->

The restriction preserves the received condition in existing cache/store/replay
bytes, so no extra source envelope or parallel route store is needed. An
originally unmarked chain input retains its rewrite behavior, including when
the result adds ATOMIC_AGGREGATE.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->
<!-- source: standards/rfc/full/rfc4271.txt -- Section 5.1.6 -->

`runLibraryChain` checks every accepting modified result, raw and typed alike.
Final-judge and stale passes use `intent.chainInput` as the original input.
The helper uses registered native framing and keys, with per-family ADD-PATH
identity. It does not treat labels or native length fields as CIDR bits. Later
encoding and splitting preserve the admitted destinations or withdraw them.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- runStaleChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- buildFwdBody, fwdReencodeNLRIs -->

A refusal becomes `OutcomeWithdraw` for the original source routes. It does
not withdraw the rejected output's new prefixes. Import publishes source
removals before the effective replacement. Both forwarding rails use existing
recipient ownership admission to preserve foreign owners and omit withdrawals
for paths the recipient never held.
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- runIngressPolicyChainMeta, runEgressPolicyChainASN4ForPeer, ingressChainWithdrawal -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- allow -->

The refusal is a
bounded historical event under `doctor-bgp-atomic-aggregate-policy`, visible in
`ze show doctor` and `ze show errors`. Edit the offending filter so it keeps
the marker and only original destinations. Commit the correction with
the configuration editor (`ze config edit`). A repaired route leaves no active
warning. The bounded event history records what happened.
<!-- source: internal/component/bgp/reactor/filter_atomic_diagnostic.go -- reportAtomicAggregatePolicyRefusal -->

An accepted marked subset must also retire source keys the final output leaves
out. The difference includes original explicit withdrawals omitted by a raw
answer, and excludes keys the final answer announces or withdraws. It is
computed against the original chain input after each effective rewrite. A
final pass that changes nothing retains the preceding result and its removals.
The owned removal result can contain two bodies when the source's MP_REACH
and MP_UNREACH name different families. Each body uses the registered native
withdrawal writer and original received Path Identifier.
<!-- source: internal/component/bgp/reactor/filter_atomic_subset.go -- atomicAggregatePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- runStaleChain -->

Forwarding keeps those removal bodies under the same queued item and write
fence as the retained output, with separate source ownership manifests. The
children add no destination count. Source-removal admission precedes
announcements or EOR. Immediate withdrawals retain that wire order.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler, releaseItem -->
<!-- source: internal/component/bgp/reactor/forward_rs_direct.go -- tryDirectWriteNoFlush -->

If a RIB recovery owner receives the source, a non-ADD-PATH destination can
instead owe a later route decision. That decision withdraws the key or installs
an export-permitted replacement. Kept output and unrelated prefixes do not wait
for that decision.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler, releaseItem -->
<!-- source: internal/component/bgp/reactor/forward_rs_direct.go -- tryDirectWriteNoFlush -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor, run, decide -->

Import publishes owned, already-judged continuations in that order with monotonic
message IDs and the original admission epoch and metadata. Only the effective
replacement takes the original receive buffer, once. Derived bodies are not
physical receipts and do not increment the peer's receive or EOR counters.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler, releaseItem -->
<!-- source: internal/component/bgp/reactor/forward_rs_direct.go -- tryDirectWriteNoFlush -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver, notifyOneMessage -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor, run, decide -->

Accepted received-source retirements are staged before survivor construction.
If later AS-path resolution, attribute rebuilding or destination-size encoding
fails, the same pending item submits only the owed source removals.
Those removals pass through the same ownership and recovery admission. The failed
survivor remains a forwarding failure and adds no successful destination count.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->

Before materialization, removal sections are projected onto actual negotiated
families, preserving eligible legacy bytes beside an omitted MP sibling.
An unsupported indivisible native key
cannot suppress a useful supported route, and an empty projection emits no
generic End-of-RIB. Final source and exact-receipt admission still applies.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, projectFwdPolicyRemoval -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->

## The cost constraint both rules obey

The presence question is asked ONCE per UPDATE, not once per destination.
Recording the operation unconditionally would be simpler and would put every
route to every external peer on the payload-rebuild path, which is the cost the
route-server fast path exists to avoid. Both predicates also read the attribute
SECTION rather than the payload bytes, so a prefix holding the byte 0x04 or
0x05 in its NLRI is never mistaken for an attribute.

## The third trigger, and why it is not on this rail

RFC 4271 Section 5.1.4 asks for one more thing: "A BGP speaker MUST implement a
mechanism (based on local configuration) that allows the MULTI_EXIT_DISC
attribute to be removed from a route." Public `del { med; }` in a modify policy
(`docs/guide/plugins.md`) requests this removal. The plugin answers it as a
`med` remove in its sets, and `Sets.ApplyTo`
(`internal/component/bgp/policychain/sets.go`) writes the same
`filterapi.AttrModSuppress` on attribute 4 that `applyFactsMED` emits. One
suppression has two triggers: a rule ze derives, and a removal an operator requests.

It does not run on this rail. `removeMED`
(`internal/component/bgp/policychain/external_attributes.go`) honors it on an
import chain alone, because the same section requires the removal
to happen "prior to determining the degree of preference of the route and prior
to performing route selection (Decision Process phases 1 and 2)". The import
chain's rewritten payload replaces the WireUpdate before the UPDATE is cached
and dispatched (`reactor_notify.go`), so the route reaches the RIB plugin with
no metric at all, and every egress rail then has nothing to suppress.

An export-side removal would be a different defect rather than a second option.
RFC 4271 Section 9.1.2.2: "Including the MULTI_EXIT_DISC of an EBGP-learned
route in the comparison with an IBGP-learned route, then removing the
MULTI_EXIT_DISC attribute, and advertising the route has been proven to cause
route loops."

## How the Section 9.1.2.2 boundary is enforced

The same paragraph states an obligation: "If an implementation chooses to remove
MULTI_EXIT_DISC, then the optional comparison on MULTI_EXIT_DISC, if performed,
MUST be performed only among EBGP-learned routes." Ze does not restrict its
comparison, so removal must not occur after selection before an IBGP
readvertisement.

The public `del { med; }` mechanism satisfies Section 5.1.4 by running on the
import chain only. In-process `policy { statement }` rules compile `del { med; }`
via `parseStatementDelBlock`
(`internal/component/bgp/policychain/statement_ops.go`) into a `med` remove in
`Sets` on an import chain, and `removeMED`
(`internal/component/bgp/policychain/external_attributes.go`) enforces the same
boundary for external plugin filters. On an export chain
`checkExportStatementMEDDelete`
(`internal/component/bgp/config/statement_checks.go`) refuses the config at
load (and `bgp-statement-med-export` flags it under `doctor-bgp-modify-med-ignored`),
`parseStatementDelBlock` refuses export compilation, and `removeMED` fails an
export route whose external filter answers one. `medPropagationAllowedTo`
(`internal/component/bgp/reactor/forward_med.go`) returns true for every non-eBGP
destination. That path keeps the value used for comparison aligned with the value
advertised to an IBGP peer.

The lower raw egress replacement path needs the same boundary. A policy handler
can return a full UPDATE body on the common IBGP egress rail. `applyFactsMED`
receives the source payload and the post-policy destination base. For an IBGP
destination, it records a MED Set when the source carries MED and the base omits
it. The function records no operation if the base already carries MED, the source
had no MED, or policy already recorded a MED Set.

**No later RFC changed the clause.** Of RFC 4271's twelve updaters, ten never
mention MULTI_EXIT_DISC. RFC 7606 Section 7.4 governs a malformed length. RFC
6793 Section 7 adds an AS_TRANS warning. No erratum touches Section 9.1.2.2.

**The invariant is MED presence at IBGP readvertisement.** A selected route that
used MED in comparison must keep that MED before an IBGP advertisement. The only
exception is a candidate set whose comparison is restricted to EBGP-learned
routes.

### What FRR and BIRD do, and why it corroborates

The reading above was derived from the RFC text with no implementation open, then
checked against FRR 10.5.3 and BIRD 2.19.0. The order was deliberate: a reading
assembled from what daemons happen to do is a description of the installed base,
not of the obligation.

| | A removal driven by configuration | Where it runs | Comparison restricted when a removal is configured |
|---|---|---|---|
| FRR | None. `route_set_metric` (`bgpd/bgp_routemap.c`) only overwrites | The one place it clears the bit is `subgroup_announce_check` (`bgpd/bgp_route.c`), the Section 5.1.4 eBGP strip, gated on `peer->sort == BGP_PEER_EBGP` | No. `bgp_path_info_cmp` gates on AS_PATH shape (`aspath_cmp_left`, plus `always-compare-med`), never on peer sort or removal state |
| BIRD | Yes. `med` is a named filter attribute, so `unset(bgp_med)` is a real removal | Import AND export filters, plus the Section 5.1.4 strip in `bgp_update_attrs` (`proto/bgp/attrs.c`) | No. `bgp_rte_better` gates on `bgp_get_neighbor` equality or `med_metric`, never on removal state |

Neither daemon carries a comment, a log line or a documentation sentence
reproducing this loop. Their loop warnings are about MED oscillation, which is
order-dependence in the decision process and a different failure.

So the two implementations sit on opposite sides of the fault line the text
predicted, and neither guards it. FRR escapes the obligation because it does not
offer the feature. That is a consequence of its feature set, not a conformance
decision. BIRD offers the removal on the export side. That side reopens the
hazard, and BIRD leaves its comparison unrestricted.

That is the corroboration, and it is not agreement. Neither daemon reasoned about
the clause. They show that placement is the whole question. An implementation
that can place removal after selection owes the restricted comparison until that
path is removed, guarded, or proven unreachable.

## Non-transitive extended communities at the AS boundary

RFC 4360 Section 6 says a non-transitive extended community SHOULD be removed
before a route crosses the AS boundary. The T bit, `0x40` of the first octet,
marks it. RFC 5701 Section 2 gives the same bit the same meaning in the 20-octet
communities of `IPV6_EXTENDED_COMMUNITIES` (code 25).

Unlike `LOCAL_PREF` and `MULTI_EXIT_DISC`, the rule removes members of an
attribute, not the attribute. `Session.writeUpdateBody` applies it on every
egress rail (forwarded, route server fast path, originated, policy-tagged, and
raw writes), in the walk that also clears the reserved flag bits.
`normalizeTransmittedUpdateAt` runs once on the session's private `writeBuf`
copy, before ownership filtering, Adj-RIB-Out recording, and `DirectionSent`
events, and asks `communityBoundary.filter` about attributes 16 and 25. The
filter works in place, and an UPDATE with no non-transitive community costs one
scan of its communities and no allocation. The other communities keep their
order, the header keeps `FlagPartial` and `FlagExtLength`, and an attribute left
empty is omitted. A value whose length is not a multiple of its entry length is
sent as it is.

An internal peer receives every community. Towards an external peer the filter
removes every one whose T bit is set, except:

| Kept towards an external peer | Why |
|-------------------------------|-----|
| A community export policy added for this peer (`set { extended-community-add ... }`, an egress tag of `bgp-filter-community`) | It is the operator's explicit choice. The filter compares the output with the export input Ze recorded for the route, and keeps what the input does not hold. A community the route already carried is removed even when the policy adds it as well. |
| A community of a route Ze originates: a static route (`extended-community`), or a route announced through the API | The operator wrote it, or a program announced it through the API. Ze treats an API announcement as the operator's own, and does not check where the program got the community. `Session.drainProvenance` says whether Ze originates the route, from the write itself or from the source recorded for the held route. A route refresh and a replay therefore keep what the first announcement carried. |
| A community on a route received from a route-server client and sent to another route-server client | RFC 7947 Section 2.2.4 names the non-transitive communities of an UPDATE sent to a route server, and says they SHOULD NOT be removed. The filter reads `rs-client` from the source's settings, so the answer is the same after the source's session ends. |
| `0x43/0x00`, when `send-origin-validation-state` is `true` | RFC 8097, below. No other exemption applies to it. |

A community that a raw injection carries is removed. So is one that import policy
added to a received route, except between two route-server clients. A
route-server client's community is removed when the route goes to an ordinary
external peer, and an ordinary peer's when it goes to a client. A stale
re-advertisement that names no sent receipt does not say whose route it is, so it
is judged as a received route.

Ze has no confederation setting. A peer in another member AS is an external peer
to it, so the filter removes the communities there too. RFC 4360 Section 6 says
they SHOULD NOT be removed at that boundary.

A received route that Ze sends again is compared with the input recorded at its
first send, so under the same export policy it leaves with the same communities.
The replay is built from the attributes sent before. When the policy changed while
the peer was down, it can still carry a community that the old policy added.
This matters for a peer-up replay. Export policy then runs over the attributes
sent before, which already hold what
the policy added and lack what this boundary removed. The filter therefore reads
the recorded input (`fwdItem.judgedInput`) before the one captured for the write.

A drain replay restates attributes that already passed this boundary, and a
transactional replay of a received route is judged when its candidate is built
(`Session.settleReplayBoundary`), because its settlement register keeps a hash
and no route bytes. Neither is judged a second time.
<!-- source: internal/component/bgp/reactor/session_non_transitive.go -- communityBoundary, boundaryExemption, Session.boundaryExemptionHeld, betweenRouteServerClients, Session.settleReplayBoundary -->
<!-- source: internal/component/bgp/reactor/session_egress_normalize.go -- normalizeTransmittedUpdateAt -->
<!-- source: internal/component/bgp/reactor/drain.go -- Session.drainProvenance -->

### RFC 8097 Origin Validation State (`0x43/0x00`)

RFC 8097 Section 2 recommends not sending type `0x43`, sub-type `0x00` to eBGP
peers by default. Operators can still enable it explicitly on trusted eBGP
boundaries such as IXP route servers or adjacent ASes under common
administration. The same filter applies the setting:

- `originValidationStateSendAllowedHeld` returns `true` on iBGP sessions
  (including RFC 7705 Section 4.2 AS-migration iBGP via `PeerSettings.IsEBGP`)
  and on eBGP sessions with `session { send-origin-validation-state true; }`
  (default `false`).
- When `false`, the filter removes every `0x43/0x00` entry, whatever added it.
- When `true`, `ZeroOriginValidationStateReservedBytes` zeroes Reserved octets
  `[2..6]` in place so even raw writes satisfy RFC 8097 Section 2.
<!-- source: internal/component/bgp/reactor/session_origin_validation.go -- originValidationStateSendAllowedTo, Session.originValidationStateSendAllowedHeld -->
<!-- source: internal/component/bgp/reactor/session_non_transitive.go -- communityBoundary -->
<!-- source: internal/component/bgp/reactor/session_write.go -- Session.writeUpdateBody -->

## Proof

| Rule | Unit | Functional | Interop |
|------|------|-----------|---------|
| LOCAL_PREF | `rfc4271_forward_local_pref_test.go` | `test/plugin/local-pref-strip-ebgp.ci` | `test/interop/scenarios/bgp-local-pref-strip-gobgp/` |
| MULTI_EXIT_DISC, the propagation rule | `forward_med_test.go`, `rfc4271_originated_med_established_test.go` | `test/plugin/med-not-propagated-across-as.ci`, `test/plugin/med-locally-set-reaches-peer.ci` | `test/interop/scenarios/bgp-med-across-as-gobgp/` |
| MULTI_EXIT_DISC, the configured removal | `forward_med_test.go`, `policychain/rfc4271_statement_modify_test.go` | `test/plugin/med-removal-configured.ci`, `test/plugin/med-removal-before-decision.ci`, `test/plugin/med-removal-export-refused.ci` | `test/interop/scenarios/bgp-med-remove-configured-gobgp/` |
| MULTI_EXIT_DISC, IBGP post-selection preservation | `forward_med_test.go`, `rfc4271_ordinary_med_readvertisement_test.go` | `test/plugin/med-ibgp-post-selection-removal.ci` (route-server rail), `test/plugin/med-ibgp-ordinary-post-selection-removal.ci` (ordinary `bgp-rib` rail) | `test/interop/scenarios/bgp-med-ibgp-post-selection-removal-gobgp/` (route-server rail), `test/interop/scenarios/bgp-med-ibgp-ordinary-post-selection-removal-gobgp/` (ordinary `bgp-rib` rail) |
| Non-transitive extended communities, eBGP boundary | `non_transitive_community_test.go`, `non_transitive_replay_test.go` | none yet | none yet |
| Origin Validation State (`0x43/0x00`), eBGP boundary | `rfc8097_origin_validation_state_test.go` | `test/plugin/rpki-ov-community-ebgp-boundary.ci` | `test/interop/scenarios/bgp-rpki-ov-ebgp-boundary-gobgp/` |

Each functional test carries its confining negative in the same run: one
UPDATE, several destinations, opposite transforms, so neither half can pass by
accident. The interop scenarios carry the same pair against a foreign RIB.
In `bgp-med-across-as-gobgp`, the relayed metric is gone from GoBGP's view and
ze's own metric is in it. In `bgp-med-remove-configured-gobgp`, the destination
is INTERNAL, so the automatic rule never fires there, and of two routes on one
session the one the policy names arrives with no metric while the one it does
not keeps 100. In `bgp-med-ibgp-post-selection-removal-gobgp`, a raw export
filter removes MED from the destination base on the route-server egress rail,
and GoBGP still receives MED. In
`bgp-med-ibgp-ordinary-post-selection-removal-gobgp`, the same raw export
filter runs on ordinary `bgp-rib` selected-route iBGP readvertisement (without
`bgp-rs`): GoBGP still receives `Med: 100` for the route selected with MED 100,
while the control route whose MED was removed on import before selection
arrives with no MED synthesized.

The configured removal has work only when the route carries a metric, from the
peer or from an earlier member of the chain: `Chain.overlayMEDRemove` forgets a
removal from a route with no MULTI_EXIT_DISC, so `Sets.ApplyTo` writes the
suppression only where there is one to remove.

<!-- source: internal/component/bgp/policychain/chain.go -- overlayMEDRemove -->
<!-- source: internal/component/bgp/policychain/sets.go -- Sets.ApplyTo, the med suppression -->
<!-- source: internal/component/bgp/reactor/forward_med.go -- medPropagationAllowedTo, the internal-destination exemption Section 9.1.2.2 rests on -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- parseStatementDelBlock -->
<!-- source: internal/component/bgp/config/statement_checks.go -- checkExportStatementMEDDelete -->
<!-- source: internal/component/bgp/policychain/external_attributes.go -- removeMED, the export-chain refusal -->
