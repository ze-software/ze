# RFC 5443 - LDP IGP Synchronization

LDP IGP Synchronization (OSPF). Every requirement listed for RFC 5443, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 5 | of 8 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 8 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 8 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 8 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 16 | 16 of 16 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 3 | of 8 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 8 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 8 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 8 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 8 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 8 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 8 | of 14 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 8 mandatory requirements: they add up to 8. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | ok | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | bad | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | warn | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | LDP IGP Synchronization (OSPF) |
| Automatic checks | Included |
| Requirements | 14 |
| Mandatory requirements (MUST level) | 8 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 3 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 16 |
| Tests linked to requirements | 16 |
| Recorded audit verdicts | 5 |
| Fault test records | 16 |
| Summary | `standards/rfc/short/rfc5443.md` |
| Requirement table | `standards/rfc/requirements/rfc5443.md` |
| RFC text | `standards/rfc/full/rfc5443.txt` |

## Automatic checks

Included in automatic checks: LDP IGP Synchronization: eight MUST-level requirements. Five are met with positive+negative tags in internal/plugins/ospf (OSPF LDP-IGP sync state machine): 2-1 (advertise a link at maximum metric until LDP sync is achieved), 2-2 (the maximum metric value is LSInfinity 0xFFFF), 2-5 (do not declare sync until the LDP session is up and the hold-down estimate completes), 3-1 (the cost-out applies to the whole interface/segment, not per-neighbor), and 4-1 (only the IGP link metric is raised, not TE). 2-3 (IS-IS uses 2^24-2 until sync) is {gap}: ze implements LDP-IGP sync only in OSPF; IS-IS has no sync state machine. 2-4 (IS-IS must not use 2^24-1) and 2-6 (use End-of-LIB if implemented) are {gap}: ze runs no IS-IS sync and its LDP has no End-of-LIB. Disclosed in the docs/features/rfc-status.md RFC 5443 row.

## Published support status

**Area:** LDP IGP Synchronization (OSPF)

**Test verification:** 5 of 8 MUST proven

**Evidence:** unit 5

**Unmet:** RFC5443-2-3, RFC5443-2-4, RFC5443-2-6


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 5 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 3 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **8** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (5):** [`RFC5443-2-1`](#rfc5443-2-1), [`RFC5443-2-2`](#rfc5443-2-2), [`RFC5443-2-5`](#rfc5443-2-5), [`RFC5443-3-1`](#rfc5443-3-1), [`RFC5443-4-1`](#rfc5443-4-1)

**Annotated (including scoped evidence) (3):** [`RFC5443-2-3`](#rfc5443-2-3), [`RFC5443-2-4`](#rfc5443-2-4), [`RFC5443-2-6`](#rfc5443-2-6)

## Figures

- **MUST bar**: Ze verified 5, Not built 3
- **Overview bar**: Ze MUST verified 5, Not assessed 6, Not built 3

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 8 |
| MUST rows kept (the MUST bar) | 8 |
| Ze verified | 5 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 3 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 6 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 6 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc5443.json](../../../../../data/rfc/rfc5443.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5443-2-1` | In detail: when LDP is not "fully operational" (see below) on a given link, the IGP will advertise the link with maximum cost to avoid any transit traffic over it. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC5443NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L145). **positive:** `unit/verify` [`TestRFC5443V6NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L57). **negative:** `unit/verify` [`TestRFC5443OperationalLinkAdvertisedAtConfiguredCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L170). **negative:** `unit/verify` [`TestRFC5443V6OperationalLinkAdvertisedAtConfiguredCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L76) |
| `RFC5443-2-2` | In the case of OSPF, this cost is LSInfinity (16-bit value 0xFFFF), as proposed in [RFC3137]. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC5443NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L148). **positive:** `unit/verify` [`TestRFC5443V6NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L60). **negative:** `unit/verify` [`TestRFC5443MaxCostIsNotTheConfiguredNearMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L188). **negative:** `unit/verify` [`TestRFC5443V6OperationalLinkAdvertisedAtConfiguredCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L79) |
| `RFC5443-2-3` | In the case of ISIS, the maximum metric value is 2^24-2 (0xFFFFFE). (§2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements RFC 5443 LDP-IGP sync only in OSPF (internal/plugins/ospf/ldp_sync.go); IS-IS has no LDP-IGP sync state machine, so there is no IS-IS 2^24-2 max-metric cost-out producer (internal/plugins/isis defines only the generic MaxMetric topology-removal value) |
| `RFC5443-2-4` | Indeed, if a link is configured with 2^24-1 (the maximum link metric per [RFC5305]), then this link is not advertised in the topology. It is important to keep the link in the topology to allow IP traffic to use the link as a last resort in case of massive failure. (§2) | MUST NOT | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements no IS-IS LDP-IGP synchronization and no owner decision declines it: internal/plugins/isis has no sync state machine, so no IS-IS cost-out exists to keep off the 2^24-1 value |
| `RFC5443-2-5` | LDP is considered fully operational on a link when an LDP hello adjacency exists on it, a suitable associated LDP session (matching the LDP Identifier of the hello adjacency) is established to the peer at the other end of the link, and all label bindings have been exchanged over the session. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestLDPSyncSubscribesSessionEvents`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/ldp_sync_test.go#L178). **positive:** `unit/verify` [`TestRFC5443SessionUpOnPeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5443_sessionup_test.go#L144). **negative:** `unit/verify` [`TestLDPSyncRestoresAfterHoldDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/ldp_sync_test.go#L203). **negative:** `unit/verify` [`TestRFC5443NoSessionUpBeforePeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5443_sessionup_test.go#L121) |
| `RFC5443-2-6` | The neighbor LDP session is considered fully operational when the End-of-LIB notification message is received. (§2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's LDP (internal/plugins/ldp) implements no End-of-LIB notification and no owner decision declines it, so an LDP session is never considered fully operational on End-of-LIB and internal/plugins/ospf/ldp_sync.go falls back on the hold-down estimate |
| `RFC5443-3-1` | On broadcast links with more than one IGP/LDP peer, the cost-out procedure can only be applied to the link as a whole and not to an individual peer. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC5443BroadcastCostOutCoversWholeSegment`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc6138_broadcast_origination_test.go#L156). **negative:** `unit/verify` [`TestRFC5443BroadcastOnePeerUpKeepsSegmentCostedOut`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc6138_broadcast_origination_test.go#L203) |
| `RFC5443-4-1` | The mechanism described in this document should only be applied to the IP link cost to prevent unnecessary TE tunnel reroutes. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC5443CostOutRaisesIPCostNotDefaultTEMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L208). **negative:** `unit/verify` [`TestRFC5443CostOutLeavesExplicitTEMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L226) |
| `RFC5443-3-2` | Note however that non- optimal IP forwarding only occurs for a short time after a link comes up or when there is a genuine problem on a link. In the latter case, an implementation should issue network management alerts to report the error condition and enable the operator to address it. (§3) | SHOULD | 3 | **positive:** no positive test. **negative:** no negative test |
| `RFC5443-5-1` | These errors are considered general security issues and implementors should follow the current best security practice [MPLS-GMPLS-Sec]. (§5) | SHOULD | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC5443-2-7` | A simple implementation strategy is to use a configurable hold-down timer to allow LDP session establishment before declaring LDP fully operational. (§2) | MAY | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC5443-2-8` | When LDP End-of-LIB is implemented, the configurable hold-down timer is no longer needed. (§2) | MAY | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC5443-3-3` | So a policy decision has to be made whether the unavailability of LDP service to one peer should result in the traffic being diverted away from all the peers on the link. (§3) | MAY | 3 | **positive:** no positive test. **negative:** no negative test |
| `RFC5443-4-2` | Again, raising the IP cost of the tunnel while there is no operational LDP session will solve the problem. (§4) | MAY | 4 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC5443-2-3`](#rfc5443-2-3) In the case of ISIS, the maximum metric value is 2^24-2 (0xFFFFFE). (§2) | {gap}, no test | ze implements RFC 5443 LDP-IGP sync only in OSPF (internal/plugins/ospf/ldp_sync.go); IS-IS has no LDP-IGP sync state machine, so there is no IS-IS 2^24-2 max-metric cost-out producer (internal/plugins/isis defines only the generic MaxMetric topology-removal value) |
| [`RFC5443-2-4`](#rfc5443-2-4) Indeed, if a link is configured with 2^24-1 (the maximum link metric per [RFC5305]), then this link is not advertised in the topology. It is important to keep the link in the topology to allow IP traffic to use the link as a last resort in case of massive failure. (§2) | {gap}, no test | ze implements no IS-IS LDP-IGP synchronization and no owner decision declines it: internal/plugins/isis has no sync state machine, so no IS-IS cost-out exists to keep off the 2^24-1 value |
| [`RFC5443-2-6`](#rfc5443-2-6) The neighbor LDP session is considered fully operational when the End-of-LIB notification message is received. (§2) | {gap}, no test | ze's LDP (internal/plugins/ldp) implements no End-of-LIB notification and no owner decision declines it, so an LDP session is never considered fully operational on End-of-LIB and internal/plugins/ospf/ldp_sync.go falls back on the hold-down estimate |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5443-2-1`](#rfc5443-2-1)

In detail: when LDP is not "fully operational" (see below) on a given link, the IGP will advertise the link with maximum cost to avoid any transit traffic over it. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21. The show-path helper tags in ldp_sync_test.go are gone. OSPFv2: originated Router-LSA decoded, not synchronized and hold-down give the max cost, synchronized gives the configured 100 (records applyLDPSyncOverride). OSPFv3: rfc5443_origination_v6_test.go, the same on the OSPFv3 Router-LSA (records v6RouterLSABody).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5443OperationalLinkAdvertisedAtConfiguredCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L170) | unit/verify | revert, verified |
| negative | [`TestRFC5443V6OperationalLinkAdvertisedAtConfiguredCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L76) | unit/verify | revert, verified |
| positive | [`TestRFC5443NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L145) | unit/verify | revert, verified |
| positive | [`TestRFC5443V6NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L57) | unit/verify | revert, verified |

### [`RFC5443-2-2`](#rfc5443-2-2)

In the case of OSPF, this cost is LSInfinity (16-bit value 0xFFFF), as proposed in [RFC3137]. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21. Every tag reads the originated LSA. OSPFv2: literal 0xFFFF before session-up and in hold-down; a configured 0xFFFE reads 0xFFFF until synchronized, then 0xFFFE (records routerLinks). OSPFv3: TestRFC5443V6NotOperationalLinkAdvertisedAtMaxCost reads 0xFFFF; TestRFC5443V6OperationalLinkAdvertisedAtConfiguredCost tells 0xFFFE from 0xFFFF (records v6RouterLSABody). The effectiveP2PCost show-path tags are gone.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5443MaxCostIsNotTheConfiguredNearMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L188) | unit/verify | revert, verified |
| negative | [`TestRFC5443V6OperationalLinkAdvertisedAtConfiguredCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L79) | unit/verify | revert, verified |
| positive | [`TestRFC5443NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L148) | unit/verify | revert, verified |
| positive | [`TestRFC5443V6NotOperationalLinkAdvertisedAtMaxCost`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_v6_test.go#L60) | unit/verify | revert, verified |

### [`RFC5443-2-3`](#rfc5443-2-3)

In the case of ISIS, the maximum metric value is 2^24-2 (0xFFFFFE). (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5443-2-3, so there is no linked test.

### [`RFC5443-2-4`](#rfc5443-2-4)

Indeed, if a link is configured with 2^24-1 (the maximum link metric per [RFC5305]), then this link is not advertised in the topology. It is important to keep the link in the topology to allow IP traffic to use the link as a last resort in case of massive failure. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5443-2-4, so there is no linked test.

### [`RFC5443-2-5`](#rfc5443-2-5)

LDP is considered fully operational on a link when an LDP hello adjacency exists on it, a suitable associated LDP session (matching the LDP Identifier of the hello adjacency) is established to the peer at the other end of the link, and all label bindings have been exchanged over the session. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21; the units are unchanged by the edits to ldp_sync_test.go. Established: SessionUp only after the peer KeepAlive, naming eth0 and LDP Identifier 10.0.0.2:0 (records handleInit, keepaliveReceived). Bindings exchanged, by the hold-down estimate: session-up alone leaves the link costed out, Synchronized only on hold-down expiry (records onSessionUp, onHoldDownExpiry).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5443NoSessionUpBeforePeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5443_sessionup_test.go#L121) | unit/verify | revert, verified |
| negative | [`TestLDPSyncRestoresAfterHoldDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/ldp_sync_test.go#L203) | unit/verify | revert, verified |
| positive | [`TestRFC5443SessionUpOnPeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5443_sessionup_test.go#L144) | unit/verify | revert, verified |
| positive | [`TestLDPSyncSubscribesSessionEvents`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/ldp_sync_test.go#L178) | unit/verify | revert, verified |

### [`RFC5443-2-6`](#rfc5443-2-6)

The neighbor LDP session is considered fully operational when the End-of-LIB notification message is received. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5443-2-6, so there is no linked test.

### [`RFC5443-3-1`](#rfc5443-3-1)

On broadcast links with more than one IGP/LDP peer, the cost-out procedure can only be applied to the link as a whole and not to an individual peer. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21. The TestLDPSyncTECostUntouched tags, which no input could make tell per-peer from whole-link, are gone. TestRFC5443BroadcastCostOutCoversWholeSegment: two Full peers, the originated Router-LSA has 0 transit and 0 per-peer links while not synchronized, exactly 1 transit link and 0 per-peer once synchronized. TestRFC5443BroadcastOnePeerUpKeepsSegmentCostedOut: one session up in hold-down still gives 0 and 0. Records on applyLDPSyncOverride.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5443BroadcastOnePeerUpKeepsSegmentCostedOut`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc6138_broadcast_origination_test.go#L203) | unit/verify | revert, verified |
| positive | [`TestRFC5443BroadcastCostOutCoversWholeSegment`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc6138_broadcast_origination_test.go#L156) | unit/verify | revert, verified |

### [`RFC5443-4-1`](#rfc5443-4-1)

The mechanism described in this document should only be applied to the IP link cost to prevent unnecessary TE tunnel reroutes. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-29. Level: RFC 5443 section 4 reads lowercase 'should only be applied to the IP link cost'; under D-3 a lowercase keyword keeps the row's MUST level, so no correction is owed. TestRFC5443CostOutRaisesIPCostNotDefaultTEMetric originates both LSAs from one not-synchronized snapshot: the Router-LSA link is 0xFFFF and the TE Link LSA (teOriginateType1, decoded) keeps the TE metric defaulted from the configured IP cost, 100. TestRFC5443CostOutLeavesExplicitTEMetric covers the explicit te-metric branch (50 unchanged). Both branches of applyTELinkAttributes are covered and a TE metric raised by the cost-out goes red. The false 'Ze originates no TE LSA' tags were removed from TestLDPSyncTECostUntouched.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5443CostOutLeavesExplicitTEMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L226) | unit/verify | revert, verified |
| positive | [`TestRFC5443CostOutRaisesIPCostNotDefaultTEMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5443_origination_test.go#L208) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | prose |
| Source | standards/rfc/full/rfc5443.txt |
| Source fingerprint | 2400d8b588b794a6 |
| Record | standards/rfc/extraction/rfc5443.json |
| Mapped sentences | 0 |
| Declined as scope | 1 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 1 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 1 problem statement, describing why an L2/L3 VPN service depends on an edge-to-edge LSP. The lowercase 'must have been exchanged' states a property of the network the document then sets out to protect, not an obligation on an implementation: the sentence is followed by 'If only one link along the IP shortest path is not covered by an LDP session, a blackhole exists'. Section 2 carries the obligations this document places on a router. | This means that all the links along the IP shortest path from one PE router to the other need to have operational LDP sessions, and the necessary label binding must have been exchanged over those sessions. |

## Superseded

No document obsoletes RFC 5443, so its obligations are stated where they were written.
