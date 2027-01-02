# RFC 7947 - Internet Exchange BGP Route Server

BGP Route Server. Every requirement listed for RFC 7947, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 2 | of 3 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 3 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 3 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 3 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 3 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 26 | 26 of 36 tests linked to requirements, 10 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |
| Audit verdicts | 8 | of 3 mandatory requirements reviewed | 0 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 3 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 3 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 3 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 3 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 3 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 3 | of 9 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 3 mandatory requirements: they add up to 3. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | ok | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | ok | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | ok | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | BGP Route Server |
| Automatic checks | Included |
| Requirements | 9 |
| Mandatory requirements (MUST level) | 3 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 36 |
| Tests linked to requirements | 36 |
| Recorded audit verdicts | 8 |
| Fault test records | 26 |
| Summary | `standards/rfc/short/rfc7947.md` |
| Requirement table | `standards/rfc/requirements/rfc7947.md` |
| RFC text | `standards/rfc/full/rfc7947.txt` |

## Automatic checks

Included in automatic checks: BGP Route Server: two MUST-level transparency requirements over the reactor-native RS forwarding path (internal/component/bgp/reactor/forward_rs.go), plus the advisory-level RFC7947-x-1, which the gate does not require and whose tests cover the forwarding of a received route and the two paths that offer a stale route again (rfc7947_stale_offer_test.go). RFC7947-x-1 (SHOULD NOT prepend own AS for RS clients -- Section 2.2.2.1 calls it "a recommendation rather than a requirement", so it is not MUST-level and the gate does not require it) has both polarities: TestReactorForwardRSTransparent proves an RS client's forwarded body is byte-identical (no prepend), TestReactorForwardRSEBGPPrepend proves a non-RS eBGP peer DOES get the local AS prepended, so the no-prepend is confined to RS clients. Ze deviates from RFC7947-x-1 under one gate only: an RS client is sent its route server's AS prepended when, and only when, the route itself carries the route server's large-community prepend request naming that client or every client (`<rs-asn>:101..103:<asn>`, wireu.CommunityPolicy.RSPrepend, called from both forward rails). Section 2.2.2.1 states the recommendation exists "solely to provide backwards compatibility with legacy route server client implementations", and a route whose sender asks for the prepend has asked for the modification (owner decision, spec-bcp194-1-communities). Without the request the AS_PATH is untouched, which is what TestReactorForwardRSTransparent proves; TestRSPrependReachesWire proves the gated prepend on both rails. RFC7947-x-2 (MUST NOT rewrite NEXT_HOP) is {single-polarity: positive}: the byte-identical transparency test proves it, and it has no natural negative, NEXT_HOP transparency not being RS-specific. RFC7947-x-3 is NOT MUST-level and the gate does not require it: Section 2.2.3 reads "this attribute SHOULD be propagated to other route server clients, and the route server SHOULD NOT modify its value", so the row is [SHOULD] and the earlier MUST here misquoted it. The same transparency test proves Ze meets it anyway: medPropagationAllowedTo (internal/component/bgp/reactor/forward_med.go) never applies the automatic RFC 4271 Section 5.1.4 strip to a route server client. An operator's own `del { med; }` policy still removes the metric upstream of that predicate (test/plugin/med-removal-configured.ci, against an rs-client receiver), which is Section 5.1.4's required removal mechanism rather than an exception to this recommendation. RFC7947-x-4 (per-client import/export policy applied on each redistribution) has both polarities: TestReactorForwardRSFallback proves an export-filtered client is routed to the per-client policy path, TestReactorForwardRSBasic proves an unfiltered client is forwarded directly. RFC7947-x-5 (SHOULD perform one or more BGP Decision Processes) is not MUST-level and the gate does not require it, but it is carried in both polarities: TestRFC7947RouteServerWorseReannouncementYieldsOtherSourceRoute tags the positive (a client without ADD-PATH ends on another source's better route when the source of its route re-announces a worse one) and TestRFC7947RouteServerWorseLaterRouteDoesNotDisplace the negative (a worse route from a second source sends that client nothing). Two more positive carriers cover the configuration the decision takes into account: TestRSAnnouncementAddPathClientGetsEveryPath (a client with ADD-PATH send receives both sources' paths, each under its own Path Identifier, and owes no election, the multiple-path case of Section 2.3.2.2) and TestRSOwnerWithdrawalPolicyDeniedSkipsToNextSurvivor (a survivor the client's export policy denies is stepped past to the next permitted one, the per-client policy of Section 2.3.2.1).

## Published support status

**Area:** BGP Route Server

**Test verification:** 3 of 3 MUST proven

**Evidence:** unit 3

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 2 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **3** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (2):** [`RFC7947-2.2.2.2-1`](#rfc7947-2.2.2.2-1), [`RFC7947-2.1-1`](#rfc7947-2.1-1)

**Annotated (including scoped evidence) (1):** [`RFC7947-x-2`](#rfc7947-x-2)

## Figures

- **MUST bar**: Ze verified 3
- **Overview bar**: Ze MUST verified 3, SHOULD verified 5, Tests awaiting verification 1

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 3 |
| MUST rows kept (the MUST bar) | 3 |
| Ze verified | 3 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 0 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 6 |
| SHOULD verified | 5 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 1 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 0 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7947.json](../../../../../data/rfc/rfc7947.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7947-x-1` | the route server SHOULD NOT prepend its own AS number to the AS_PATH segment nor modify the AS_PATH segment in any other way. (§2.2.2.1) | SHOULD NOT | 2.2.2.1 - Route Server AS_PATH Management | **positive:** `unit/verify` [`TestRFC7947StaleOfferAfterPolicyChangeKeepsClientPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L199). **positive:** `unit/verify` [`TestRFC7947StaleOfferUnchangedPolicyKeepsClientPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L233). **positive:** `unit/verify` [`TestReactorForwardRSTransparent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L469). **positive:** `unit/verify` [`TestRelayStoredRouteRSClientPreservesASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_reactor_api_relay_test.go#L231). **negative:** `unit/verify` [`TestRFC7947StaleOfferAfterPolicyChangePrependsTowardOrdinaryPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L214). **negative:** `unit/verify` [`TestRFC7947StaleOfferUnchangedPolicyKeepsOneLocalASTowardOrdinaryPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L248). **negative:** `unit/verify` [`TestReactorForwardRSEBGPPrepend`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L334). **negative:** `unit/verify` [`TestRelayStoredRoutePlainEBGPPrependsLocalAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_reactor_api_relay_test.go#L267). **positive:** `functional/verify` [`bgp-rs-relay-aspath-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-relay-aspath-transparency.ci#L4). **negative:** `functional/verify` [`bgp-rs-relay-aspath-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-relay-aspath-transparency.ci#L8). **positive:** `interop/nightly` [`checkRouteServerASPath`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L976) |
| `RFC7947-x-2` | As the route server does not participate in the actual routing of traffic, the NEXT_HOP attribute MUST be passed unmodified to the route server clients, similar to the "third-party" next-hop feature described in Section 5.1.3. of [RFC4271]. (§2.2.1) | MUST | 2.2.1 - NEXT_HOP Attribute | **positive:** `unit/verify` [`TestReactorForwardRSTransparent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L474). **negative:** no negative test. **{single-polarity}:** NEXT_HOP transparency is not RS-specific -- every forwarded route preserves it by default (nhModeNone, internal/component/bgp/reactor/peer_forward_facts.go:147), so unlike x-1's AS-path prepend there is no "confined" negative where a comparable non-RS peer rewrites NEXT_HOP; the only rewrite is an explicit per-peer next-hop-self/explicit override, which exercises the override feature rather than the RS-transparency MUST-NOT. The positive is proven byte-identical in TestReactorForwardRSTransparent |
| `RFC7947-x-3` | Contrary to Section 5.1.4 of [RFC4271], if applied to an NLRI UPDATE sent to a route server, this attribute SHOULD be propagated to other route server clients, and the route server SHOULD NOT modify its value. (§2.2.3) | SHOULD | 2.2.3 - MULTI_EXIT_DISC Attribute | **positive:** `unit/verify` [`TestForwardKeepsMEDForRouteServerClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/forward_med_test.go#L348). **positive:** `unit/verify` [`TestReactorForwardRSTransparent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L476). **positive:** `functional/verify` [`med-not-propagated-across-as.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/med-not-propagated-across-as.ci#L11). **negative:** `functional/verify` [`med-not-propagated-across-as.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/med-not-propagated-across-as.ci#L15) |
| `RFC7947-x-4` | The route server SHOULD forward UPDATE messages from its Loc-RIB or Loc-RIBs to its clients as determined by local policy. (§2.1) | SHOULD | 2.1 - Client UPDATE Messages | **positive:** `unit/verify` [`TestRFC7947ClientPolicyControlsWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L95). **negative:** `unit/verify` [`TestRFC7947ClientPolicyControlsWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L96) |
| `RFC7947-x-5` | The route server SHOULD perform one or more BGP Decision Processes to select routes for subsequent advertisement to its clients, taking into account possible configuration to provide multiple Network Layer Reachability Information (NLRI) paths to a particular client as described in Section 2.3.2.2 or multiple Loc-RIBs as described in Section 2.3.2.1. (§2.1) | SHOULD | 2.1 - Client UPDATE Messages | **positive:** `unit/verify` [`TestRFC7947RouteServerWorseReannouncementYieldsOtherSourceRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_decision_test.go#L28). **positive:** `unit/verify` [`TestRSAnnouncementAddPathClientGetsEveryPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_announcement_election_test.go#L664). **positive:** `unit/verify` [`TestRSOwnerWithdrawalPolicyDeniedSkipsToNextSurvivor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_withdrawal_replacement_test.go#L503). **negative:** `unit/verify` [`TestRFC7947RouteServerWorseLaterRouteDoesNotDisplace`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_decision_test.go#L86) |
| `RFC7947-2.2-1` | Therefore, contrary to what is specified in Section 5 of [RFC4271], route servers SHOULD NOT by default (unless explicitly configured) update well-known BGP attributes received from route server clients before redistributing them to their other route server clients. Optional recognized and unrecognized BGP attributes, whether transitive or non-transitive, SHOULD NOT be updated by the route server (unless enforced by local IXP operator configuration) and SHOULD be passed on to other route server clients. (§2.2) | SHOULD NOT | 2.2 - Attribute Transparency | **positive:** `unit/verify` [`TestRFC7947AllAttributesReachClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L35). **negative:** `unit/verify` [`TestRouteServerTransparencyStopsAtOrdinaryPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L60). **positive:** `functional/verify` [`bgp-rs-opaque-transparency-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency-forked.ci#L35). **positive:** `functional/verify` [`bgp-rs-opaque-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency.ci#L28). **negative:** `functional/verify` [`bgp-rs-opaque-transparency-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency-forked.ci#L39). **negative:** `functional/verify` [`bgp-rs-opaque-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency.ci#L32) |
| `RFC7947-2.2.2.2-1` | In contrast to what is recommended in Section 6.3 of [RFC4271], route server clients need to be able to accept UPDATE messages where the leftmost AS in the AS_PATH attribute is not equal to the AS number of the route server that sent the UPDATE message. If the route server client BGP system has implemented a check for this, the BGP implementation MUST allow this check to be disabled and SHOULD allow the check to be disabled on a per-peer basis. (§2.2.2.2) | MUST | 2.2.2.2 - Route Server client AS_PATH Management | **positive:** `unit/verify` [`TestEnforceFirstASConfigDisablesCheckPerPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_enforce_first_as_test.go#L78). **positive:** `unit/verify` [`TestSessionASPAFirstASRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_session_first_as_test.go#L185). **negative:** `unit/verify` [`TestEnforceFirstASConfigDisablesCheckPerPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_enforce_first_as_test.go#L79). **negative:** `unit/verify` [`TestSessionASPAFirstASRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_session_first_as_test.go#L190) |
| `RFC7947-2.2.4-1` | Transitive as well as non-transitive Communities attributes applied to an NLRI UPDATE sent to a route server SHOULD NOT be modified, processed, or removed, except as defined by local policy. (§2.2.4) | SHOULD NOT | 2.2.4 - Communities Attributes | **positive:** `unit/verify` [`TestNonTransitiveCommunitiesAcrossRouteServer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/non_transitive_community_test.go#L443). **negative:** `unit/verify` [`TestNonTransitiveCommunitiesAcrossRouteServer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/non_transitive_community_test.go#L444) |
| `RFC7947-2.1-1` | A route server MUST accept all UPDATE messages received from each of its clients for inclusion in its Adj-RIB-In. (§2.1) | MUST | 2.1 - Client UPDATE Messages | **positive:** `unit/verify` [`TestRFC7947ClientDeniedUpdateRetainedInAdjRIBIn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_filtered_conformance_test.go#L32). **negative:** `unit/verify` [`TestRFC7947OrdinaryPeerDeniedUpdateAbsentFromAdjRIBIn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_filtered_conformance_test.go#L137) |

## Gaps and untested MUSTs

RFC 7947 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7947-x-1`](#rfc7947-x-1)

the route server SHOULD NOT prepend its own AS number to the AS_PATH segment nor modify the AS_PATH segment in any other way. (§2.2.2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-01 by reading, no test and no break run by the auditor. RFC 7947 Section 2.2.2.1: 'the route server SHOULD NOT prepend its own AS number to the AS_PATH segment nor modify the AS_PATH segment in any other way.' Ze holds four prepend gates that a received route can meet, and each is now reached in both polarities by decoded AS numbers or whole bodies: reactorForwardRSSectionResult (fast path); forwardUpdateCore (general rail, which cached forwards, relay recovery, RelayStoredRoute and a fresh replay share), also on the wire in bgp-rs-relay-aspath-transparency.ci; evaluateStaleForwardWholeChain (a stale route offered again after the export policy changed); and planBatchAttrs through planOriginatedReplay (the same offer under an unchanged policy). The last two were the gap. The four tests of rfc7947_stale_offer_test.go send the route once for real, offer it again through the replay transaction, check which of the two runs the offer takes, and compare the AS_PATH on the connection with the received one: unchanged for a client, Ze's AS exactly once in front for an ordinary external neighbor. They run at stale level 1; no branch that decides the AS_PATH reads the level. The gate on the queue (buildBatchASPathAttr from queueAnnounceForPeerWithFallback) takes routes Ze announces itself: a re-advertisement of a received route names its sent receipt and is never queued. as-override, a policy's as-path-prepend and the prepend a route's own control community asks for are explicit requests, not the default path.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReactorForwardRSEBGPPrepend`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L334) | unit/verify | mutant, verified |
| negative | [`TestRelayStoredRoutePlainEBGPPrependsLocalAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_reactor_api_relay_test.go#L267) | unit/verify | not verified |
| negative | [`TestRFC7947StaleOfferAfterPolicyChangePrependsTowardOrdinaryPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L214) | unit/verify | mutant, verified |
| negative | [`TestRFC7947StaleOfferUnchangedPolicyKeepsOneLocalASTowardOrdinaryPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L248) | unit/verify | mutant, verified |
| negative | [`bgp-rs-relay-aspath-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-relay-aspath-transparency.ci#L8) | functional/verify | not verified |
| positive | [`TestReactorForwardRSTransparent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L469) | unit/verify | mutant, verified |
| positive | [`TestRelayStoredRouteRSClientPreservesASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_reactor_api_relay_test.go#L231) | unit/verify | not verified |
| positive | [`TestRFC7947StaleOfferAfterPolicyChangeKeepsClientPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L199) | unit/verify | mutant, verified |
| positive | [`TestRFC7947StaleOfferUnchangedPolicyKeepsClientPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_stale_offer_test.go#L233) | unit/verify | mutant, verified |
| positive | [`checkRouteServerASPath`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L976) | interop/nightly | not verified |
| positive | [`bgp-rs-relay-aspath-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-relay-aspath-transparency.ci#L4) | functional/verify | not verified |

### [`RFC7947-x-2`](#rfc7947-x-2)

As the route server does not participate in the actual routing of traffic, the NEXT_HOP attribute MUST be passed unmodified to the route server clients, similar to the "third-party" next-hop feature described in Section 5.1.3. of [RFC4271]. (§2.2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-03 by an independent auditor who authored none of ee1025b381. RFC 7947 Section 2.2.1: "As the route server does not participate in the actual routing of traffic, the NEXT_HOP attribute MUST be passed unmodified to the route server clients, similar to the "third-party" next-hop feature described in Section 5.1.3. of [RFC4271]." The sole carrier TestReactorForwardRSTransparent changed only in the x-1 claim comment (ExtractASPathPrependOps -> prependASPathOps); its body forwards NEXT_HOP 10.0.0.254 to an RS client and requires complete byte identity of a non-empty dispatch, so a rewritten or dropped next-hop fails. Discrimination record verified by ./le rfc discriminate: peer_forward_facts.go precomputeNextHop 'f.nhMode = nhModeNone' -> explicit 192.0.2.1 reddens it. The {single-polarity: positive} annotation stays justified: next-hop transparency is the default for every forwarded route, and the only rewrite is an explicit override feature, not an RS-confined negative. Verdict unchanged: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestReactorForwardRSTransparent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L474) | unit/verify | mutant, verified |

### [`RFC7947-x-3`](#rfc7947-x-3)

Contrary to Section 5.1.4 of [RFC4271], if applied to an NLRI UPDATE sent to a route server, this attribute SHOULD be propagated to other route server clients, and the route server SHOULD NOT modify its value. (§2.2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-20 (auditor authored none of the change). RFC 7947 Section 2.2.3: "Contrary to Section 5.1.4 of [RFC4271], if applied to an NLRI UPDATE sent to a route server, this attribute SHOULD be propagated to other route server clients, and the route server SHOULD NOT modify its value." 274284d4f8 only added option=linger:value=true to test/plugin/med-not-propagated-across-as.ci so the three sessions stay up until the observer stops the daemon; no sent or expected wire hex changed. Positive (conn=2 rs-client receives the byte-identical UPDATE with MED 100, 80040400000064, plus TestForwardKeepsMEDForRouteServerClient and TestReactorForwardRSTransparent) and the confining negative (conn=3 ordinary eBGP receiver gets no MED) remain intact. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`med-not-propagated-across-as.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/med-not-propagated-across-as.ci#L15) | functional/verify | not verified |
| positive | [`TestForwardKeepsMEDForRouteServerClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/forward_med_test.go#L348) | unit/verify | mutant, verified |
| positive | [`TestReactorForwardRSTransparent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_forward_rs_test.go#L476) | unit/verify | not verified |
| positive | [`med-not-propagated-across-as.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/med-not-propagated-across-as.ci#L11) | functional/verify | not verified |

### [`RFC7947-x-4`](#rfc7947-x-4)

The route server SHOULD forward UPDATE messages from its Loc-RIB or Loc-RIBs to its clients as determined by local policy. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 7947 Section 2.1 ("The route server SHOULD forward UPDATE messages from its Loc-RIB or Loc-RIBs to its clients as determined by local policy."). Re-read standards/rfc/full/rfc7947.txt Section 2.1 and internal/component/bgp/reactor/rfc7947_consumer_test.go::TestRFC7947ClientPolicyControlsWire. Diffs since the prior verdict touch only test-fixture bus wiring (other.settings.Bus = f.destination.settings.Bus.Clone(), other.SetReactor(f.r), publishTestBusGraph(t, f.r), and removing obsolete NextHopMode). Both rounds swapping accepted and rejected RS clients, exact 1 export-policy call per client, exact withdrawal to the rejected client, and exact UPDATE (NLRI + ORIGIN 2) to the accepted client are unchanged. Verdict unchanged: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7947ClientPolicyControlsWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L96) | unit/verify | mutant, verified |
| positive | [`TestRFC7947ClientPolicyControlsWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L95) | unit/verify | mutant, verified |

### [`RFC7947-x-5`](#rfc7947-x-5)

The route server SHOULD perform one or more BGP Decision Processes to select routes for subsequent advertisement to its clients, taking into account possible configuration to provide multiple Network Layer Reachability Information (NLRI) paths to a particular client as described in Section 2.3.2.2 or multiple Loc-RIBs as described in Section 2.3.2.1. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-31 by an independent auditor who authored none of the change. RFC text (rfc7947): "The route server SHOULD perform one or more BGP Decision Processes to select routes for subsequent advertisement to its clients, taking into account possible configuration to provide multiple Network Layer Reachability Information (NLRI) paths to a particular client as described in Section 2.3.2.2 or multiple Loc-RIBs as described in Section 2.3.2.1." be95c10053 wraps the settings of TestRSAnnouncementAddPathClientGetsEveryPath (and the shared fixture builders) in acceptingPolicies (FinalAccept import and export, no refs) because every peer is EBGP. An accepting policy removes no path, so every path the ADD-PATH client must receive is still selected by the route server's own election. Assertions unchanged. Verdict unchanged: enforced. Earlier judgements are in this file's git history. Independent companion-fixture rejudgment against RFC 7947 Section 2.1, all four tagged entries and their assertion-producing helpers: the complete current non-ADD-PATH controls still require an inferior later arrival to send nothing and a worsened owner reannouncement to select the other source's exact route after causal settled TCP fences. The ADD-PATH carrier still requires two distinct identifiers and both exact paths; the client-policy carrier still refuses a denied survivor and selects the next permitted one or withdraws when none remains. The shared extendedRecoveryPeers helper now supplies terminal interior host routes for the scenario's next hops, proves their resolution through the real Loc-RIB, and registers cleanup. These prerequisite routes do not insert or remove any BGP prefix under judgment. lowLiveReconnect retains its complete establishment-and-initial-sync wait after the extracted same handshake. Only the deliberately held, untagged peer-up replay carrier moves that settlement observation after its release; its EOR, route order, elected attributes and no-withdrawal assertions stay intact. The exact existing advisory-level requirement, four-entry population and enforced verdict remain; this source judgment claims no new execution.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7947RouteServerWorseLaterRouteDoesNotDisplace`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_decision_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestRSAnnouncementAddPathClientGetsEveryPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_announcement_election_test.go#L664) | unit/verify | mutant, verified |
| positive | [`TestRFC7947RouteServerWorseReannouncementYieldsOtherSourceRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_decision_test.go#L28) | unit/verify | mutant, verified |
| positive | [`TestRSOwnerWithdrawalPolicyDeniedSkipsToNextSurvivor`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_rs_withdrawal_replacement_test.go#L503) | unit/verify | mutant, verified |

### [`RFC7947-2.2-1`](#rfc7947-2.2-1)

Therefore, contrary to what is specified in Section 5 of [RFC4271], route servers SHOULD NOT by default (unless explicitly configured) update well-known BGP attributes received from route server clients before redistributing them to their other route server clients. Optional recognized and unrecognized BGP attributes, whether transitive or non-transitive, SHOULD NOT be updated by the route server (unless enforced by local IXP operator configuration) and SHOULD be passed on to other route server clients. (§2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-20 (auditor authored none of the change). RFC 7947 Section 2.2: route servers SHOULD NOT by default update well-known attributes from clients, and optional attributes SHOULD NOT be updated and SHOULD be passed on to other clients. e75ac5a2d2 only added option=linger:value=true to test/plugin/bgp-rs-opaque-transparency.ci and bgp-rs-opaque-transparency-forked.ci (sessions held until the observer stops the daemon); no wire input or expectation changed. Receiver A (rs-client) still asserts the byte-identical attribute hex, and the ordinary eBGP receiver still proves confinement (AS_PATH prepend, attribute 0xF1 Partial set, 0xF2 absent, NEXT_HOP 127.0.0.13). TestRouteServerTransparencyStopsAtOrdinaryPeer is unchanged. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRouteServerTransparencyStopsAtOrdinaryPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L60) | unit/verify | mutant, verified |
| negative | [`bgp-rs-opaque-transparency-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency-forked.ci#L39) | functional/verify | mutant, verified |
| negative | [`bgp-rs-opaque-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency.ci#L32) | functional/verify | mutant, verified |
| positive | [`TestRFC7947AllAttributesReachClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_consumer_test.go#L35) | unit/verify | mutant, verified |
| positive | [`bgp-rs-opaque-transparency-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency-forked.ci#L35) | functional/verify | mutant, verified |
| positive | [`bgp-rs-opaque-transparency.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/bgp-rs-opaque-transparency.ci#L28) | functional/verify | mutant, verified |

### [`RFC7947-2.2.2.2-1`](#rfc7947-2.2.2.2-1)

In contrast to what is recommended in Section 6.3 of [RFC4271], route server clients need to be able to accept UPDATE messages where the leftmost AS in the AS_PATH attribute is not equal to the AS number of the route server that sent the UPDATE message. If the route server client BGP system has implemented a check for this, the BGP implementation MUST allow this check to be disabled and SHOULD allow the check to be disabled on a per-peer basis. (§2.2.2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-11 by an independent auditor who authored neither tagged unit nor the enforce-first-as change. RFC 7947 Section 2.2.2.2 read: "If the route server client BGP system has implemented a check for this, the BGP implementation MUST allow this check to be disabled and SHOULD allow the check to be disabled on a per-peer basis." Ze implements the check (Session.firstASMismatch, Session.prepareRFC7606FirstAS), both gated on the current Session.firstASPeer, which returns no check when the peer's own PeerSettings.EnforceFirstAS is false (session enforce-first-as leaf, default true, parsed in parsePeerFromTree), on IBGP, or when this session's own OPEN carries Role RS-client (localRSClient). Two units carry both polarities. (1) rfc7947_enforce_first_as_test.go::TestEnforceFirstASConfigDisablesCheckPerPeer parses two EBGP peers (AS 65002, local AS 65000) from one config tree through PeersFromTree, asserts the leaf-false peer parses to EnforceFirstAS false and the leaf-absent peer to true, then opens a real session for each over net.Pipe (OPEN, KEEPALIVE, UPDATE through ReadAndProcess) and compares the exact payload the message callback receives. Positive: leaf false, an UPDATE with AS_PATH AS_SEQUENCE [65003] arrives byte-identical (the check is disabled by configuration, the MUST). Negative: the leaf-absent peer of the same config receives exactly the withdrawal of 203.0.113.0/24 (the check stays on for the other peer, the per-peer SHOULD, and it proves the positive is not vacuous). Isolation: both subtests send the same UPDATE, neither session sends a Role, so only the leaf branch of firstASPeer can exempt; the path's only fault is the leftmost AS and local AS 65000 is absent, so no loop rule fires. Question 2 by reading: removing the EnforceFirstAS guard turns the positive red (withdrawal instead of the announce); not parsing the leaf turns require.False red; a leaf leaking to every peer turns require.True red. Records: positive is a whole-function revert of firstASPeer (proves dependence on the function only); negative is a hand-written mutant 'if !s.settings.EnforceFirstAS {' -> 'if true {', under which only the leaf-absent subtest goes red, the exact per-peer violation. (2) rfc7947_session_first_as_test.go::TestSessionASPAFirstASRoles (unit unchanged) judged by reading against the current firstASPeer: its sessions use NewPeerSettings, EnforceFirstAS true, so only the role branch can exempt; local Role RS-client (remote RS or none) arrives byte-identical, local Role RS or none withdraws exactly. Its recorded mutants name the earlier single-expression form of firstASPeer (line 340), which the rewrite removed; by reading, dropping the localRSClient branch reds its positive and forcing the check off reds its negative. Not covered by a tagged unit: group-level inheritance of the leaf (ResolveBGPTree deep-merges group then peer fields) and the config-text path through the daemon, which test/plugin/enforce-first-as-disabled-accepts.ci (leaf on a group) and enforce-first-as-default-withdraws.ci exercise, untagged. Verdict: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEnforceFirstASConfigDisablesCheckPerPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_enforce_first_as_test.go#L79) | unit/verify | mutant, verified |
| negative | [`TestSessionASPAFirstASRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_session_first_as_test.go#L190) | unit/verify | mutant, verified |
| positive | [`TestEnforceFirstASConfigDisablesCheckPerPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_enforce_first_as_test.go#L78) | unit/verify | mutant, verified |
| positive | [`TestSessionASPAFirstASRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_session_first_as_test.go#L185) | unit/verify | mutant, verified |

### [`RFC7947-2.2.4-1`](#rfc7947-2.2.4-1)

Transitive as well as non-transitive Communities attributes applied to an NLRI UPDATE sent to a route server SHOULD NOT be modified, processed, or removed, except as defined by local policy. (§2.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNonTransitiveCommunitiesAcrossRouteServer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/non_transitive_community_test.go#L444) | unit/verify | not verified |
| positive | [`TestNonTransitiveCommunitiesAcrossRouteServer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/non_transitive_community_test.go#L443) | unit/verify | not verified |

### [`RFC7947-2.1-1`](#rfc7947-2.1-1)

A route server MUST accept all UPDATE messages received from each of its clients for inclusion in its Adj-RIB-In. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-20 (auditor authored none of the change). RFC 7947 Section 2.1: "A route server MUST accept all UPDATE messages received from each of its clients for inclusion in its Adj-RIB-In." e78b5dc8b7 moved Adj-RIB-In onto show rib: TestRFC7947ClientDeniedUpdateRetainedInAdjRIBIn now decodes `request bgp adj-rib-in query-routes` rows with core keys family/hidden/hidden-reason and the plugin's facts under attributes (address, attr-hex, nlri-hex, filtered, filter-step), filtering by attributes.address. Both subtests (loop denial, import-policy denial) keep every prior assertion (exactly one row for the source, ipv4/unicast, pre-policy attr-hex and nlri-hex, filtered=true, filter step, total-routes 2 and filtered-routes 1, requireWithheld) and add hidden=true with hidden-reason import-policy-denied, which adj_rib_in/rib_commands.go emits for every ImportFiltered entry (hiddenReasonImportPolicyDenied). The test is stronger, not weaker; the negative TestRFC7947OrdinaryPeerDeniedUpdateAbsentFromAdjRIBIn is unchanged. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7947OrdinaryPeerDeniedUpdateAbsentFromAdjRIBIn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_filtered_conformance_test.go#L137) | unit/verify | mutant, verified |
| positive | [`TestRFC7947ClientDeniedUpdateRetainedInAdjRIBIn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7947_filtered_conformance_test.go#L32) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-rfcgate-6, rfc7947 |
| Signed off | 2026-09-01 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7947.txt |
| Source fingerprint | 6d8434457eff580c |
| Record | standards/rfc/extraction/rfc7947.json |
| Mapped sentences | 3 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of This Memo, Copyright Notice, Abstract and Table of Contents. The Abstract restates section 1 and directs no speaker. |
| `1` | Introduction to Multilateral Interconnection | 0 | reviewed | Introduction to Multilateral Interconnection. Indicative prose: why dense bilateral peering scales badly at an IXP, what a route server is, that it forwards no traffic and is therefore not a router, that it is similar in function to a route reflector but runs eBGP, and that route server functionality is not mandatory in BGP implementations. The last paragraph fixes the term 'route server' against 'route collector'. No sentence directs a speaker. |
| `1.1` | Notational Conventions | 0 | reviewed | Notational Conventions. The RFC 2119 key-words paragraph. It tells a reader how to read the other sections and binds no speaker, which is why the derivation excludes it from the site inventory. |
| `2` | Technical Considerations for Route Server Implementations | 0 | reviewed | Technical Considerations for Route Server Implementations. One paragraph saying a route server brokers reachability with BGP, that its behavior differs from a speaker strictly compliant with RFC 4271, and that the differences follow. No directive. |
| `2.1` | Client UPDATE Messages | 1 | reviewed | Client UPDATE Messages. Carries the document's only MUST that binds the route server itself, site 2.1:1 below, mapped to RFC7947-2.1-1. Ze meets it for route-server client peers (rs-client true): notifyOneMessage (internal/component/bgp/reactor/reactor_notify.go) calls retainDeniedIngress and enqueueFilteredIngress on non-teardown ingress denial and mixed-UPDATE denied announcements, queueing withdrawals on the ordinary update rail followed by the original pre-policy UPDATE bytes on update-filtered so bgp-adj-rib-in (handleReceivedStructured, internal/component/bgp/plugins/adj_rib_in/rib.go) stores the entry marked ImportFiltered while walkReplayRoutes, replayPathCommand, and routeEligible omit it from selection and re-advertisement. Section 2.1's remaining directives carry no MUST-level keyword, so the site scan cannot see them: the MAY that lets a configured policy filter omit an UPDATE from the Loc-RIB, the SHOULD to perform one or more BGP Decision Processes, and the SHOULD to forward UPDATE messages from the Loc-RIB to the clients as determined by local policy. RFC7947-x-4 is read from that last SHOULD and from the MAY beside it, which is why it is declared unsourced here rather than mapped from a site. |
| `2.2` | Attribute Transparency | 0 | reviewed | Attribute Transparency. Three advisory sentences and no MUST-level keyword, so the site scan sees nothing here: contrary to RFC 4271 Section 5, route servers SHOULD NOT by default update well-known BGP attributes received from clients before redistributing them; optional recognized and unrecognized attributes SHOULD NOT be updated unless enforced by local IXP operator configuration; and those attributes SHOULD be passed on to the other clients. rfc/short/rfc7947.md carries the AS_PATH and MULTI_EXIT_DISC instances of this rule as RFC7947-x-1 and RFC7947-x-3. The general well-known and optional attribute recommendation has no id of its own; Ze meets it by relaying an RS client's received bytes unchanged (TestReactorForwardRSTransparent, internal/component/bgp/reactor/rfc7947_forward_rs_test.go). |
| `2.2.1` | NEXT_HOP Attribute | 1 | reviewed | NEXT_HOP Attribute. Defines the attribute, then states the transparency MUST mapped below to RFC7947-x-2. |
| `2.2.2` | AS_PATH Attribute | 0 | reviewed | AS_PATH Attribute. One sentence saying what AS_PATH identifies. No directive: the two AS_PATH rules are stated in 2.2.2.1 and 2.2.2.2. |
| `2.2.2.1` | Route Server AS_PATH Management | 0 | reviewed | Route Server AS_PATH Management. The route server SHOULD NOT prepend its own AS number nor modify the AS_PATH segment in any other way, which rfc/short/rfc7947.md carries as RFC7947-x-1 at [SHOULD NOT]. The section says outright that this 'is a recommendation rather than a requirement', existing solely for backwards compatibility with legacy clients that do not yet support Section 2.2.2.2, so no MUST-level keyword appears and the site scan sees nothing here. |
| `2.2.2.2` | Route Server client AS_PATH Management | 1 | reviewed | Route Server client AS_PATH Management. States that route server clients need to accept UPDATEs whose leftmost AS is not the sending route server's AS, then puts a conditional MUST and a conditional SHOULD on the client's own BGP implementation. That MUST is site 2.2.2.2:1 below, excluded as binding a role Ze does not implement. |
| `2.2.3` | MULTI_EXIT_DISC Attribute | 0 | reviewed | MULTI_EXIT_DISC Attribute. Defines the attribute, then states, contrary to RFC 4271 Section 5.1.4, that a metric applied to an NLRI UPDATE sent to a route server SHOULD be propagated to the other clients and that the route server SHOULD NOT modify its value. rfc/short/rfc7947.md carries both halves as RFC7947-x-3 at [SHOULD]. No MUST-level keyword, so no site. |
| `2.2.4` | Communities Attributes | 0 | reviewed | Communities Attributes. Transitive and non-transitive Communities and Extended Communities applied to an UPDATE sent to a route server SHOULD NOT be modified, processed, or removed except as defined by local policy, and a Communities attribute intended for processing by the route server itself MAY be modified or removed. Both are advisory, so the site scan sees nothing here, and neither has an id in rfc/short/rfc7947.md. Ze meets the recommendation the same way it meets section 2.2, by relaying the client's received bytes unchanged to the other RS clients. |
| `2.3` | Per-Client Policy Control in Multilateral Interconnection | 0 | reviewed | Per-Client Policy Control in Multilateral Interconnection. Introduces per-client path distribution control and names its consequence, 'path hiding'. Its last paragraph states that neither this section nor its subsections form part of the normative specification, so nothing under 2.3 can bind a speaker. |
| `2.3.1` | Path Hiding on a Route Server | 0 | reviewed | Path Hiding on a Route Server. Figure 1 and a worked example of how a single best path plus a per-client outbound filter hides an alternative path. Descriptive, and inside the non-normative scope its parent declares. |
| `2.3.2` | Mitigation of Path Hiding | 0 | reviewed | Mitigation of Path Hiding. One sentence saying several approaches exist. Non-normative by its parent's declaration. |
| `2.3.2.1` | Multiple Route Server RIBs | 0 | reviewed | Multiple Route Server RIBs. Describes per-client Loc-RIBs with filtering between the Adj-RIB-In and each per-client Loc-RIB, and the delta optimization. RFC7947-x-5 reads its 'multi-RIB per client' mitigation from here. Non-normative by its parent's declaration. |
| `2.3.2.2` | Advertising Multiple Paths | 0 | reviewed | Advertising Multiple Paths. Describes how sending more than one path per prefix would remove path hiding, and announces the two methods below. Non-normative by its parent's declaration. |
| `2.3.2.2.1` | Diverse BGP Path Approach | 0 | reviewed | Diverse BGP Path Approach. Describes RFC 6774: one BGP session per distributed path, bounded by the number of sessions, and not guaranteed to remove path hiding. Non-normative by its parent's declaration. |
| `2.3.2.2.2` | BGP ADD-PATH Approach | 0 | reviewed | BGP ADD-PATH Approach. Describes RFC 7911 and the send-only mode a route server 'should enforce' toward its clients. Section 2.3 explicitly states: "Neither Section 2.3 nor its subsections form part of the normative specification of this document; they are included for information purposes only." No normative permission or replacement requirement is extracted from this subsection. |
| `2.3.3` | Implementation Suggestions | 0 | reviewed | Implementation Suggestions. Authors 'may wish to consider' one of the methods in 2.3.2, and operational recommendations are deferred to RFC 7948. Non-normative by its parent's declaration. |
| `3` | Security Considerations | 0 | reviewed | Security Considerations. Three statements, none a MUST-level keyword: route server operators should be aware that path hiding can be used to block third-party announcements, the AS_PATH check of Section 2.2.2 SHOULD NOT be disabled by IXP participants unless it is needed to bring up a route server session, and operators should consider the practices in RFC 7454. The second binds the IXP participant configuring its own router, which is the same role site 2.2.2.2:1 is excluded against. |
| `4` | References | 0 | skipped (references) | References. A heading over 4.1 and 4.2. |
| `4.1` | Normative References: RFC 1997, RFC 2119, RFC 4271, RFC 4360 | 0 | skipped (references) | Normative References: RFC 1997, RFC 2119, RFC 4271, RFC 4360. |
| `4.2` | not stated | 0 | skipped (references) | Informative References: RFC 1863, RFC 4223, RFC 4456, RFC 6774, RFC 7454, RFC 7911, RFC 7948. The derived section list ends here, so the Acknowledgments and Authors' Addresses that follow in the source are read under this heading; neither states an obligation. |

### Excluded sentences

The review of RFC 7947 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 7947, so its obligations are stated where they were written.
