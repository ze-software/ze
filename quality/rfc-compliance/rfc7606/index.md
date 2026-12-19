# RFC 7606 - Revised Error Handling for BGP UPDATE Messages

Revised UPDATE error handling. Every requirement listed for RFC 7606, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 47 | of 53 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 5 | of 53 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 53 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 53 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 53 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 140 | 140 of 236 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 53 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 1 | of 53 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 53 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified: it is OS verified once a tagged test checks that layer's behavior on the state Ze installs, with a recorded break, and an OS testing gap until then |
| Optional feature declined | 0 | of 53 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 53 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 53 | of 57 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 53 mandatory requirements: they add up to 53. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Audit verdicts | warn | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | Revised UPDATE error handling |
| Automatic checks | Included |
| Requirements | 57 |
| Mandatory requirements (MUST level) | 53 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 238 |
| Tests linked to requirements | 236 |
| Recorded audit verdicts | 53 |
| Fault test records | 140 |
| Summary | `standards/rfc/short/rfc7606.md` |
| Requirement table | `standards/rfc/requirements/rfc7606.md` |
| RFC text | `standards/rfc/full/rfc7606.txt` |

## Automatic checks

Included in automatic checks: Revised UPDATE error handling: the error-handling contract for every UPDATE Ze parses. Pilot for this system -- ~60 near-1:1 tests already exist. Its one real divergence (5.1 MP ordering) was carried as a {gap} until it closed on 2026-10-19 (docs/architecture/wire/mp-nlri-ordering.md), which showed the {gap} path is honest rather than an escape hatch.

## Published support status

**Area:** Revised UPDATE error handling

**Test verification:** 52 of 53 MUST proven

**Evidence:** interop 2, functional 5, unit 45

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 47 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 6 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **53** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (47):** [`RFC7606-2-1`](#rfc7606-2-1), [`RFC7606-2-2`](#rfc7606-2-2), [`RFC7606-2-3`](#rfc7606-2-3), [`RFC7606-3.b-1`](#rfc7606-3.b-1), [`RFC7606-3.c-1`](#rfc7606-3.c-1), [`RFC7606-3.d-1`](#rfc7606-3.d-1), [`RFC7606-3.e-1`](#rfc7606-3.e-1), [`RFC7606-3.f-1`](#rfc7606-3.f-1), [`RFC7606-3.g-1`](#rfc7606-3.g-1), [`RFC7606-3.i-1`](#rfc7606-3.i-1), [`RFC7606-3.j-1`](#rfc7606-3.j-1), [`RFC7606-4-1`](#rfc7606-4-1), [`RFC7606-5.1-1`](#rfc7606-5.1-1), [`RFC7606-5.1-2`](#rfc7606-5.1-2), [`RFC7606-5.2-1`](#rfc7606-5.2-1), [`RFC7606-5.4-1`](#rfc7606-5.4-1), [`RFC7606-7.1-1`](#rfc7606-7.1-1), [`RFC7606-7.2-1`](#rfc7606-7.2-1), [`RFC7606-7.3-1`](#rfc7606-7.3-1), [`RFC7606-7.4-1`](#rfc7606-7.4-1), [`RFC7606-7.5-1`](#rfc7606-7.5-1), [`RFC7606-7.5-2`](#rfc7606-7.5-2), [`RFC7606-7.6-1`](#rfc7606-7.6-1), [`RFC7606-7.7-1`](#rfc7606-7.7-1), [`RFC7606-7.8-1`](#rfc7606-7.8-1), [`RFC7606-7.9-1`](#rfc7606-7.9-1), [`RFC7606-7.9-2`](#rfc7606-7.9-2), [`RFC7606-7.10-1`](#rfc7606-7.10-1), [`RFC7606-7.10-2`](#rfc7606-7.10-2), [`RFC7606-7.11-1`](#rfc7606-7.11-1), [`RFC7606-7.13-1`](#rfc7606-7.13-1), [`RFC7606-7.14-1`](#rfc7606-7.14-1), [`RFC7606-7.15-1`](#rfc7606-7.15-1), [`RFC7606-7.16-1`](#rfc7606-7.16-1), [`RFC7606-4-3`](#rfc7606-4-3), [`RFC7606-4-2`](#rfc7606-4-2), [`RFC7606-3.g-2`](#rfc7606-3.g-2), [`RFC7606-6-1`](#rfc7606-6-1), [`RFC7606-3.a-1`](#rfc7606-3.a-1), [`RFC7606-2-5`](#rfc7606-2-5), [`RFC7606-5.3-1`](#rfc7606-5.3-1), [`RFC7606-5.3-2`](#rfc7606-5.3-2), [`RFC7606-5.3-3`](#rfc7606-5.3-3), [`RFC7606-5.3-4`](#rfc7606-5.3-4), [`RFC7606-5.3-5`](#rfc7606-5.3-5), [`RFC7606-5.3-6`](#rfc7606-5.3-6), [`RFC7606-2-6`](#rfc7606-2-6)

**Annotated (including scoped evidence) (6):** [`RFC7606-3.h-1`](#rfc7606-3.h-1), [`RFC7606-3.h-2`](#rfc7606-3.h-2), [`RFC7606-5.1-3`](#rfc7606-5.1-3), [`RFC7606-7.14-2`](#rfc7606-7.14-2), [`RFC7606-7.15-2`](#rfc7606-7.15-2), [`RFC7606-8-1`](#rfc7606-8-1)

## Figures

- **MUST bar**: Ze verified 52
- **Overview bar**: Ze MUST verified 52, Not owed 1, Not assessed 4

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 53 |
| MUST rows kept (the MUST bar) | 52 |
| Ze verified | 52 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 0 |
| MUST rows not owed | 1 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 1 |
| SHOULD / MAY rows | 4 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 4 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. Behavior provided by the operating system or a library is OS verified when a test checks it using the settings Ze installs and has also been shown to detect a deliberate fault; until then, it is an OS testing gap. Tests awaiting verification counts requirements a tagged test covers that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7606.json](../../../data/rfc/rfc7606.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7606-2-1` | o Treat-as-withdraw: In this approach, the UPDATE message containing the path attribute in question MUST be treated as though all contained routes had been withdrawn just as if they had been listed in the WITHDRAWN ROUTES field (or in the MP_UNREACH_NLRI attribute if appropriate) of the UPDATE message, thus causing them to be removed from the Adj-RIB-In according to the procedures of [RFC4271]. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestSessionRFC7606ValidUpdateDispatchesAnnouncement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L278). **negative:** `unit/verify` [`TestInjectTreatAsWithdrawRemovesStoredMPRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L73). **negative:** `unit/verify` [`TestInjectTreatAsWithdrawRemovesStoredRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L27). **negative:** `unit/verify` [`TestRIBTreatAsWithdrawAddPathPreservesPathID`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_structured_test.go#L170). **negative:** `unit/verify` [`TestRIBTreatAsWithdrawRemovesInstalledRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_structured_test.go#L95). **negative:** `unit/verify` [`TestSessionRFC7606TreatAsWithdrawDispatchesWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L1978). **negative:** `unit/verify` [`TestSynthesizeWithdrawConvertsMPReachToMPUnreach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L57). **negative:** `unit/verify` [`TestSynthesizeWithdrawMovesNLRIToWithdrawn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L21) |
| `RFC7606-2-2` | o Attribute discard: In this approach, the malformed attribute MUST be discarded and the UPDATE message continues to be processed. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestApplyAttrDiscardEmptyEntries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L336). **negative:** `unit/verify` [`TestApplyAttrDiscardMultipleEntries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L255). **negative:** `unit/verify` [`TestInjectAttributeDiscardStoresRouteWithoutAttribute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L131). **negative:** `unit/verify` [`TestSessionRFC7606AttributeDiscardContinues`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2058) |
| `RFC7606-2-3` | This approach MUST NOT be used except in the case of an attribute that has no effect on route selection or installation. (§2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestRFC7606NonRouteSelectionAttributesAreDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L494). **negative:** `unit/verify` [`TestRFC7606RouteSelectionAttributesNeverDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L423) |
| `RFC7606-3.b-1` | If the Withdrawn Routes Length or Total Attribute Length is too large (i.e., if Withdrawn Routes Length + Total Attribute Length + 23 exceeds the message Length), then the Error Subcode MUST be set to Malformed Attribute List. (§3.b) | MUST | 3.b | **positive:** `unit/verify` [`TestEnforceRFC7606_SectionLengthsExactlyFitAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L114). **negative:** `unit/verify` [`TestSessionRFC7606SectionLengthConflictNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L153) |
| `RFC7606-3.c-1` | If the value of either the Optional or Transitive bits in the Attribute Flags is in conflict with their specified values, then the attribute MUST be treated as malformed and the "treat-as-withdraw" approach used, unless the specification for the attribute mandates different handling for incorrect Attribute Flags. (§3.c) | MUST | 3.c | **positive:** `unit/verify` [`TestRFC7606FlagsOptionalAttributeAsSpecifiedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_optional_test.go#L112). **positive:** `unit/verify` [`TestRFC7606FlagsOptionalAttributeValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1232). **positive:** `unit/verify` [`TestRFC7606FlagsPluginAttributeAsSpecifiedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_plugin_test.go#L104). **negative:** `unit/verify` [`TestRFC7606AttributeEnvelopeSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_attribute_envelope_test.go#L20). **negative:** `unit/verify` [`TestRFC7606FlagsOptionalAttributeConflict`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_optional_test.go#L49). **negative:** `unit/verify` [`TestRFC7606FlagsPluginAttributeConflict`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_plugin_test.go#L56). **negative:** `unit/verify` [`TestRFC7606FlagsWellKnownMarkedOptional`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1191). **negative:** `unit/verify` [`TestRFC7606FlagsWellKnownNotTransitive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1212). **negative:** `unit/verify` [`TestRFC7606ImplementedAttributeFlagConflicts`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attribute_envelope_test.go#L52) |
| `RFC7606-3.d-1` | If any of the well-known mandatory attributes are not present in an UPDATE message, then "treat-as-withdraw" MUST be used. (§3.d) | MUST | 3.d | **positive:** `unit/verify` [`TestRFC7606ValidUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L192). **negative:** `unit/verify` [`TestRFC7606MissingASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L155). **negative:** `unit/verify` [`TestRFC7606MissingOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L137). **negative:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2322) |
| `RFC7606-3.e-1` | "Treat-as-withdraw" MUST be used for the cases that specify a session reset and involve any of the attributes ORIGIN, AS_PATH, NEXT_HOP, MULTI_EXIT_DISC, or LOCAL_PREF. (§3.e) | MUST | 3.e | **positive:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1634). **negative:** `unit/verify` [`TestRFC7606ASPathUnrecognizedSegmentType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L459). **negative:** `unit/verify` [`TestRFC7606LocalPrefIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1028). **negative:** `unit/verify` [`TestRFC7606MalformedOriginLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L21) |
| `RFC7606-3.f-1` | "Attribute discard" MUST be used for any of the cases that specify a session reset and involve ATOMIC_AGGREGATE or AGGREGATOR. (§3.f) | MUST | 3.f | **positive:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1635). **negative:** `unit/verify` [`TestRFC7606AggregatorLen8NoASN4Invalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1348). **negative:** `unit/verify` [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L421). **negative:** `unit/verify` [`TestRFC7606MalformedAtomicAggregate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L174) |
| `RFC7606-3.g-1` | If the MP_REACH_NLRI attribute or the MP_UNREACH_NLRI [RFC4760] attribute appears more than once in the UPDATE message, then a NOTIFICATION message MUST be sent with the Error Subcode "Malformed Attribute List". (§3.g) | MUST | 3.g | **positive:** `unit/verify` [`TestRFC7606MPReachIPv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L708). **negative:** `unit/verify` [`TestRFC7606MultipleMPReach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L219). **negative:** `unit/verify` [`TestRFC7606Section3gDuplicateMPBeatsAnAbandonedWalk`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_dupmp_test.go#L48). **negative:** `unit/verify` [`TestRFC7606Section3gDuplicateMPUnreachBeatsAnAbandonedWalk`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_dupmp_test.go#L79). **negative:** `unit/verify` [`TestRFC7606Section3gDuplicateMPUnreachResetsWithRoutesPresent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_dupmp_unreach_test.go#L51). **negative:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2263). **negative:** `unit/verify` [`TestSessionRFC7606DuplicateMPUnreachNotificationOnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_dupmp_unreach_wire_test.go#L30). **negative:** `unit/verify` [`TestSessionRFC7606SessionResetNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L1826) |
| `RFC7606-3.h-1` | When multiple attribute errors exist in an UPDATE message, if the same approach (as described in Section 2) is specified for the handling of these malformed attributes, then the specified approach MUST be used. (§3.h) | MUST | 3.h | **positive:** no positive test. **negative:** `unit/verify` [`TestRFC7606CollectAllErrors`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1536). **{single-polarity}:** "multiple attribute errors exist" has no conforming instance -- an UPDATE with zero errors is not a case of this rule, it is the absence of the rule |
| `RFC7606-3.h-2` | Otherwise, the approach with the strongest action MUST be used. (§3.h) | MUST | 3.h | **positive:** no positive test. **negative:** `unit/verify` [`TestRFC7606MultipleErrorsStrongest`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1512). **{single-polarity}:** as 3.h-1: the premise of the rule is that errors exist, so no positive case can be constructed |
| `RFC7606-3.i-1` | The Withdrawn Routes field MUST be checked for syntactic correctness in the same manner as the NLRI field (§3.i) | MUST | 3.i | **positive:** `unit/verify` [`TestEnforceRFC7606_ValidWithdrawnNLRIAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L72). **negative:** `unit/verify` [`TestEnforceRFC7606_InvalidWithdrawnNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L177) |
| `RFC7606-3.j-1` | If this is not possible, the procedures of [RFC4271] and/or [RFC4760] continue to apply, meaning that the "session reset" approach (or the "AFI/SAFI disable" approach) MUST be followed. (§3.j) | MUST | 3.j | **positive:** `unit/verify` [`TestRFC7606NLRIPrefixLengthValidIPv4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L836). **positive:** `unit/verify` [`TestRFC7606NLRIPrefixLengthValidIPv6`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L880). **negative:** `unit/verify` [`TestEnforceRFC7606_InvalidTrailingNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L203). **negative:** `unit/verify` [`TestRFC7606MPReachTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L810). **negative:** `unit/verify` [`TestRFC7606MPUnreachTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1425). **negative:** `unit/verify` [`TestRFC7606NLRIOverrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L940). **negative:** `unit/verify` [`TestRFC7606NLRIPrefixLengthTooLongIPv4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L856). **negative:** `unit/verify` [`TestRFC7606NLRIPrefixLengthTooLongIPv6`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L909). **negative:** `functional/verify` [`rfc7606-reset.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-reset.ci#L12) |
| `RFC7606-4-1` | In either of these cases, an error condition exists and the "treat- as-withdraw" approach MUST be used (unless some other, more severe error is encountered dictating a stronger approach) (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC7606FewerThanThreeOctetsRemainTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L116). **positive:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1636). **negative:** `unit/verify` [`TestRFC7606AttributeLengthConflictTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L245). **negative:** `unit/verify` [`TestRFC7606FewerThanThreeOctetsRemainTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L118) |
| `RFC7606-5.1-1` | o The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if present) SHALL be encoded as the very first path attribute in an UPDATE message. (§5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestBuildUpdatePayloadMPAttributeFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_split_mp_first_test.go#L21). **positive:** `unit/verify` [`TestEgressOverrideMovesTrailingMPAttributeFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_egress_override_shape_test.go#L65). **positive:** `unit/verify` [`TestForwardMovesTrailingMPAttributeFirstAcrossContexts`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L101). **positive:** `unit/verify` [`TestForwardMovesTrailingMPAttributeFirstSameContext`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L59). **positive:** `unit/verify` [`TestForwardRebuildMovesSourcedMPAttributeFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L133). **positive:** `unit/verify` [`TestRFC7606Section51MPAttributeEncodedFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_mp_first_test.go#L27). **positive:** `unit/verify` [`TestRelayPayloadLeadsWithMPReach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_relay_payload_test.go#L168). **positive:** `unit/verify` [`TestSplitMP_PreservesAscendingAttributeOrder`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4271_update_split_attr_order_test.go#L78). **negative:** `unit/verify` [`TestForwardLeadingMPAttributeKeepsZeroCopy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L82) |
| `RFC7606-5.1-2` | o An UPDATE message MUST NOT contain more than one of the following: non-empty Withdrawn Routes field, non-empty Network Layer Reachability Information field, MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute. (§5.1) | MUST NOT | 5.1 | **positive:** `unit/verify` [`TestEgressOverrideSplitsMixedShape`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_egress_override_shape_test.go#L92). **positive:** `unit/verify` [`TestForwardSplitsMixedShapeAcrossContextsThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_body_test.go#L164). **positive:** `unit/verify` [`TestForwardSplitsMixedShapeSameContextThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_body_test.go#L51). **positive:** `unit/verify` [`TestNLRIBearingFieldCountEveryCombination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_shape_test.go#L57). **positive:** `unit/verify` [`TestSplitCompliantSplitsMixedUpdateThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_shape_test.go#L127). **positive:** `unit/verify` [`TestSplitWireUpdateDoesNotManufactureEoR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_split_eor_test.go#L32). **positive:** `unit/verify` [`TestSplitWireUpdateSplitsMixedShapeThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_shape_test.go#L23). **negative:** `unit/verify` [`TestForwardCompliantShapeKeepsZeroCopy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_body_test.go#L124). **negative:** `unit/verify` [`TestSplitCompliantPassesThroughCompliantUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_shape_test.go#L159). **negative:** `unit/verify` [`TestSplitWireUpdateCompliantShapeUntouched`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_shape_test.go#L58). **positive:** `functional/verify` [`rfc7606-relay-one-field.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-relay-one-field.ci#L4) |
| `RFC7606-5.1-3` | Since older BGP speakers may not implement these restrictions, an implementation MUST still be prepared to receive these fields in any position or combination. (§5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestRFC7606MPReachIPv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L709). **positive:** `unit/verify` [`TestRFC7606Section51AcceptsMPReachWithLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L62). **positive:** `unit/verify` [`TestRFC7606Section51AcceptsMPUnreachAfterOtherAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L41). **positive:** `unit/verify` [`TestRFC7606Section51AcceptsMPUnreachWithLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L72). **positive:** `unit/verify` [`TestRFC7606Section51AcceptsReachAndUnreachTogether`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L51). **negative:** no negative test. **positive:** `functional/verify` [`rfc7606-receive-combinations.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-receive-combinations.ci#L3). **positive:** `functional/verify` [`rfc7606-relay-one-field.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-relay-one-field.ci#L8). **positive:** `interop/nightly` [`checkRFC7606MixedUpdate`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L785). **{single-polarity}:** the obligation is to accept the four named fields, non-empty Withdrawn Routes, non-empty NLRI, MP_REACH_NLRI and MP_UNREACH_NLRI, in any permitted position or combination. Rejecting a shape solely for the sender restrictions would contradict this receiver obligation, not provide a conforming negative. |
| `RFC7606-5.2-1` | Thus, if an UPDATE message is encountered that does contain path attributes other than MP_UNREACH_NLRI and doesn't encode any reachable NLRI, we cannot be confident that the NLRI have been successfully parsed as Section 3 (j) requires. For this reason, if any path attribute errors are encountered in such an UPDATE message and if any encountered error specifies an error-handling approach other than "attribute discard", then the "session reset" approach MUST be used. (§5.2) | MUST | 5.2 | **positive:** `unit/verify` [`TestRFC7606MPUnreachMinValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1453). **positive:** `unit/verify` [`TestRFC7606NoNLRIAttributeDiscardNoEscalation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1493). **positive:** `unit/verify` [`TestRFC7606Section52EscalatesWhenTheAttributeWalkIsAbandoned`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_noreach_test.go#L40). **positive:** `unit/verify` [`TestRFC7606Section52MPUnreachOnlyNotEscalated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_mpunreach_only_test.go#L47). **positive:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2299). **negative:** `unit/verify` [`TestRFC7606AttributeEnvelopeSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_attribute_envelope_test.go#L19). **negative:** `unit/verify` [`TestRFC7606EmptyMPReachEscalatesToReset`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attribute_envelope_test.go#L9). **negative:** `unit/verify` [`TestRFC7606NoNLRIEscalation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1473). **negative:** `unit/verify` [`TestRFC7606Section52LeavesAnUpdateWithNLRIAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_noreach_test.go#L69). **negative:** `unit/verify` [`TestRFC7606Section52MPUnreachOnlyNotEscalated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_mpunreach_only_test.go#L48). **negative:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2285). **negative:** `unit/verify` [`TestRFC9830NLRILengthReceiveVerdicts`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9830_nlri_receive_test.go#L233) |
| `RFC7606-5.4-1` | A BGP speaker advertising support for such a typed address family MUST handle routes with unrecognized NLRI types within that address family by discarding them, unless the relevant specification for that address family specifies otherwise. (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestRFC7606Section54DiscardsUnrecognizedEVPNType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L149). **positive:** `unit/verify` [`TestRFC7606Section54DiscardsUnrecognizedMUPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_typed_test.go#L126). **positive:** `unit/verify` [`TestRFC7606Section54DiscardsUnrecognizedMVPNType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_typed_test.go#L97). **positive:** `unit/verify` [`TestRFC7606Section54DropsMPUnreachOnlyUpdateRatherThanForgeEOR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L254). **positive:** `unit/verify` [`TestRFC7606Section54FiltersTreatAsWithdrawSynthesis`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_typed_test.go#L159). **positive:** `unit/verify` [`TestRFC7606Section54FiltersWhenTheAttributeWalkIsAbandoned`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validation_nlritype_bypass_test.go#L44). **positive:** `unit/verify` [`TestRFC7606Section54ReadsTypedNLRIUnderAddPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validation_nlritype_bypass_test.go#L89). **positive:** `unit/verify` [`TestRFC7606Section54SessionResetsUnparseableTypedNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L336). **positive:** `unit/verify` [`mup/TestRecognizeNLRIRejectsUnimplementedTypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mup/rfc7606_test.go#L64). **positive:** `unit/verify` [`mvpn/TestRecognizeNLRIRejectsUnimplementedTypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mvpn/rfc7606_test.go#L45). **negative:** `unit/verify` [`TestRFC7606Section54PropagatesUnknownBGPLSType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L187). **positive:** `functional/verify` [`rfc7606-54-discard-unrecognized-mup-nlri.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-54-discard-unrecognized-mup-nlri.ci#L4). **positive:** `functional/verify` [`rfc7606-54-discard-unrecognized-nlri.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-54-discard-unrecognized-nlri.ci#L4). **negative:** `functional/verify` [`rfc7606-54-bgpls-override-propagates.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-54-bgpls-override-propagates.ci#L4). **positive:** `interop/nightly` [`checkRFC7606TypedNLRIDiscard`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L795) |
| `RFC7606-7.1-1` | The attribute is considered malformed if its length is not 1 or if it has an undefined value [RFC4271]. An UPDATE message with a malformed ORIGIN attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.1) | MUST | 7.1 | **positive:** `unit/verify` [`TestRFC7606OriginValueEGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L572). **positive:** `unit/verify` [`TestRFC7606OriginValueIGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L555). **positive:** `unit/verify` [`TestRFC7606OriginValueIncomplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L589). **negative:** `unit/verify` [`TestRFC7606MalformedOriginLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L20). **negative:** `unit/verify` [`TestRFC7606OriginValueInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L606). **negative:** `functional/verify` [`rfc7606-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-withdraw.ci#L8) |
| `RFC7606-7.2-1` | An AS_PATH is considered malformed if an unrecognized segment type is encountered or if it contains a malformed segment. A segment is considered malformed if any of the following are true: o There is an overrun where the Path Segment Length field of the last segment encountered would cause the Attribute Length to be exceeded. o There is an underrun where after the last successfully parsed segment there is only a single octet remaining (that is, there is not enough unconsumed data to provide even an empty segment header). o It has a Path Segment Length field of zero. An UPDATE message with a malformed AS_PATH attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.2) | MUST | 7.2 | **positive:** `unit/verify` [`TestRFC7606ASPath4ByteASN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1396). **positive:** `unit/verify` [`TestRFC7606ASPathValidSequence`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L412). **positive:** `unit/verify` [`TestRFC7606ASPathValidSet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L436). **negative:** `unit/verify` [`TestRFC7606ASPath4ByteASNOverrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2391). **negative:** `unit/verify` [`TestRFC7606ASPathSegmentOverrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L481). **negative:** `unit/verify` [`TestRFC7606ASPathSegmentUnderrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L503). **negative:** `unit/verify` [`TestRFC7606ASPathUnrecognizedSegmentType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L458). **negative:** `unit/verify` [`TestRFC7606ASPathZeroSegmentLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L530) |
| `RFC7606-7.3-1` | The attribute is considered malformed if its length is not 4 [RFC4271]. An UPDATE message with a malformed NEXT_HOP attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.3) | MUST | 7.3 | **positive:** `unit/verify` [`TestRFC7606ValidUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L193). **negative:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1785) |
| `RFC7606-7.4-1` | The attribute is considered malformed if its length is not 4 [RFC4271]. An UPDATE message with a malformed MULTI_EXIT_DISC attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.4) | MUST | 7.4 | **positive:** `unit/verify` [`TestRFC7606FlagsOptionalAttributeValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1233). **negative:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1799) |
| `RFC7606-7.5-1` | o if the LOCAL_PREF attribute is received from an external neighbor, it SHALL be discarded using the approach of "attribute discard"; or (§7.5) | MUST | 7.5 | **positive:** `unit/verify` [`TestRFC7606LocalPrefIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1007). **negative:** `unit/verify` [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L407). **negative:** `unit/verify` [`TestRFC7606LocalPrefEBGPDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L986). **negative:** `unit/verify` [`TestSessionRFC7606AttributeDiscardContinues`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2059) |
| `RFC7606-7.5-2` | if received from an internal neighbor, it SHALL be considered malformed if its length is not equal to 4. If malformed, the UPDATE message SHALL be handled using the approach of "treat-as- withdraw". (§7.5) | MUST | 7.5 | **positive:** `unit/verify` [`TestRFC7606LocalPrefIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1008). **negative:** `unit/verify` [`TestRFC7606LocalPrefIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1027) |
| `RFC7606-7.6-1` | The attribute SHALL be considered malformed if its length is not 0 [RFC4271]. An UPDATE message with a malformed ATOMIC_AGGREGATE attribute SHALL be handled using the approach of "attribute discard". (§7.6) | MUST | 7.6 | **positive:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1638). **negative:** `unit/verify` [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L420). **negative:** `unit/verify` [`TestRFC7606MalformedAtomicAggregate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L173) |
| `RFC7606-7.7-1` | The AGGREGATOR attribute SHALL be considered malformed if any of the following applies: o Its length is not 6 (when the 4-octet AS number capability is not advertised to or not received from the peer [RFC6793]). o Its length is not 8 (when the 4-octet AS number capability is both advertised to and received from the peer). An UPDATE message with a malformed AGGREGATOR attribute SHALL be handled using the approach of "attribute discard". (§7.7) | MUST | 7.7 | **positive:** `unit/verify` [`TestForwardRelaysWellFormedAggregatorAtMatchingWidth`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_aggregator_relay_test.go#L95). **positive:** `unit/verify` [`TestRFC7606AggregatorLen6NoASN4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1303). **positive:** `unit/verify` [`TestRFC7606AggregatorLen8WithASN4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1325). **negative:** `unit/verify` [`TestForwardDiscardsMalformedAggregatorAtMatchingWidth`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_aggregator_relay_test.go#L29). **negative:** `unit/verify` [`TestRFC7606AggregatorLen6WithASN4Invalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1372). **negative:** `unit/verify` [`TestRFC7606AggregatorLen8NoASN4Invalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1347). **negative:** `unit/verify` [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L434) |
| `RFC7606-7.8-1` | The Community attribute SHALL be considered malformed if its length is not a non-zero multiple of 4. o An UPDATE message with a malformed Community attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.8) | MUST | 7.8 | **positive:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1639). **negative:** `unit/verify` [`TestRFC7606CommunityZeroLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L71). **negative:** `unit/verify` [`TestRFC7606MalformedCommunityLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L40) |
| `RFC7606-7.9-1` | o if the ORIGINATOR_ID attribute is received from an external neighbor, it SHALL be discarded using the approach of "attribute discard"; or (§7.9) | MUST | 7.9 | **positive:** `unit/verify` [`TestRFC7606OriginatorIDIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1074). **negative:** `unit/verify` [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L449). **negative:** `unit/verify` [`TestRFC7606OriginatorIDEBGPDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1053) |
| `RFC7606-7.9-2` | if received from an internal neighbor, it SHALL be considered malformed if its length is not equal to 4. If malformed, the UPDATE message SHALL be handled using the approach of "treat-as- withdraw". (§7.9) | MUST | 7.9 | **positive:** `unit/verify` [`TestRFC7606OriginatorIDIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1075). **negative:** `unit/verify` [`TestRFC7606OriginatorIDIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1094) |
| `RFC7606-7.10-1` | if the CLUSTER_LIST attribute is received from an external neighbor, it SHALL be discarded using the approach of "attribute discard" (§7.10) | MUST | 7.10 | **positive:** `unit/verify` [`TestRFC7606ClusterListIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1140). **negative:** `unit/verify` [`TestRFC7606ClusterListEBGPDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1119). **negative:** `unit/verify` [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L462) |
| `RFC7606-7.10-2` | if received from an internal neighbor, it SHALL be considered malformed if its length is not a non-zero multiple of 4. If malformed, the UPDATE message SHALL be handled using the approach of "treat-as-withdraw". (§7.10) | MUST | 7.10 | **positive:** `unit/verify` [`TestRFC7606ClusterListIBGPNonMultipleOf4IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L64). **positive:** `unit/verify` [`TestRFC7606ClusterListIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1141). **negative:** `unit/verify` [`TestRFC7606ClusterListIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1166). **negative:** `unit/verify` [`TestRFC7606ClusterListIBGPNonMultipleOf4IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L66) |
| `RFC7606-7.11-1` | If the Length of Next Hop Network Address field of the MP_REACH attribute is inconsistent with that which was expected, the attribute is considered malformed. Since the next hop precedes the NLRI field in the attribute, in this case it will not be possible to reliably locate the NLRI; thus, the "session reset" or "AFI/SAFI disable" approach MUST be used. (§7.11) | MUST | 7.11 | **positive:** `unit/verify` [`TestRFC7606MPReachIPv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L707). **positive:** `unit/verify` [`TestRFC7606MPReachIPv6NextHopDualValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L654). **positive:** `unit/verify` [`TestRFC7606MPReachIPv6NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L629). **positive:** `unit/verify` [`TestRFC7606MPReachVPNv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L759). **negative:** `unit/verify` [`TestRFC7606MPReachIPv4NextHopInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L734). **negative:** `unit/verify` [`TestRFC7606MPReachIPv6NextHopInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L682). **negative:** `unit/verify` [`TestRFC7606MPReachVPNv4NextHopInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L785) |
| `RFC7606-7.13-1` | In the interim, an implementation that determines (for whatever reason) that an UPDATE message contains a malformed Traffic Engineering path attribute MUST handle it using the approach of "treat-as-withdraw". (§7.13) | MUST | 7.13 | **positive:** `unit/verify` [`TestRFC7606TrafficEngineeringValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L83). **negative:** `unit/verify` [`TestRFC7606TrafficEngineeringTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L56) |
| `RFC7606-7.14-1` | The Extended Community attribute SHALL be considered malformed if its length is not a non-zero multiple of 8. o An UPDATE message with a malformed Extended Community attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.14) | MUST | 7.14 | **positive:** `unit/verify` [`TestRFC7606ExtendedCommunityNonMultipleOf8IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L37). **positive:** `unit/verify` [`TestRFC7606ExtendedCommunityValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L309). **negative:** `unit/verify` [`TestRFC7606ExtendedCommunityNonMultipleOf8IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L39). **negative:** `unit/verify` [`TestRFC7606ExtendedCommunityZeroLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L340) |
| `RFC7606-7.14-2` | Note that a BGP speaker MUST NOT treat an unrecognized Extended Community Type or Sub-Type as an error. (§7.14) | MUST NOT | 7.14 | **positive:** `unit/verify` [`TestRFC7606ExtendedCommunityUnrecognizedType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L369). **negative:** no negative test. **{single-polarity}:** the rule is a prohibition (MUST NOT treat an unrecognized type as an error), not a detection duty -- the only conforming observation is acceptance, and a negative would assert the rejection the RFC forbids |
| `RFC7606-7.15-1` | The IPv6 Address Specific Extended Community attribute SHALL be considered malformed if its length is not a non-zero multiple of 20. o An UPDATE message with a malformed IPv6 Address Specific Extended Community attribute SHALL be handled using the approach of "treat- as-withdraw". (§7.15) | MUST | 7.15 | **positive:** `unit/verify` [`TestRFC7606IPv6ExtCommunityValidLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L142). **negative:** `unit/verify` [`TestRFC7606IPv6ExtCommunityBadLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L115) |
| `RFC7606-7.15-2` | Note that a BGP speaker MUST NOT treat an unrecognized IPv6 Address Specific Extended Community Type or Sub-Type as an error. (§7.15) | MUST NOT | 7.15 | **positive:** `unit/verify` [`TestRFC7606IPv6ExtCommunityUnrecognizedType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L172). **negative:** no negative test. **{single-polarity}:** the rule is a prohibition (MUST NOT treat an unrecognized type as an error), not a detection duty -- the only conforming observation is acceptance, and a negative would assert the rejection the RFC forbids. Now met BY DESIGN rather than by omission: validateIPv6ExtCommunityAttr takes the attribute value as `_` and tests length alone, so no Type or Sub-Type can reach a rejection |
| `RFC7606-7.16-1` | An UPDATE message with a malformed ATTR_SET attribute SHALL be handled using the approach of "treat as withdraw". (§7.16) | MUST | 7.16 | **positive:** `unit/verify` [`TestRFC7606AttrSetIncludedASSetKeepsRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L133). **positive:** `unit/verify` [`TestRFC7606AttrSetInnerASPathAlwaysFourOctet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L31). **positive:** `unit/verify` [`TestRFC7606AttrSetInnerIBGPAttributesOnEBGPSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L55). **positive:** `unit/verify` [`TestRFC7606AttrSetValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L252). **negative:** `unit/verify` [`TestRFC7606AttrSetIncludedASSetKeepsRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L136). **negative:** `unit/verify` [`TestRFC7606AttrSetInnerDiscardWithdraws`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_discard_test.go#L13). **negative:** `unit/verify` [`TestRFC7606AttrSetInnerMalformedStillWithdraws`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L79). **negative:** `unit/verify` [`TestRFC7606AttrSetMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L207). **negative:** `unit/verify` [`TestRFC7606AttrSetMalformedInnerAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attribute_envelope_test.go#L89). **negative:** `unit/verify` [`TestRFC7606AttrSetNestingCapBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L96). **negative:** `unit/verify` [`TestRFC7606AttributeEnvelopeSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_attribute_envelope_test.go#L21) |
| `RFC7606-4-3` | the Total Attribute Length MUST be relied upon to enable the beginning of the NLRI field to be located. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC7606NLRILocatedByTotalAttributeLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_nlri_locate_test.go#L23). **negative:** `unit/verify` [`TestRFC7606NLRILocatedByTotalAttributeLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_nlri_locate_test.go#L24) |
| `RFC7606-4-2` | For all path attributes other than those specified as having an attribute length that may be zero, it SHALL be considered a syntax error for the attribute to have a length of zero. Of the path attributes considered in this specification, only AS_PATH and ATOMIC_AGGREGATE may validly have an attribute length of zero. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1637). **positive:** `unit/verify` [`TestRFC7606ValidUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L194). **negative:** `unit/verify` [`TestRFC7606ZeroLengthAttributeMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L278) |
| `RFC7606-3.g-2` | If any other attribute (whether recognized or unrecognized) appears more than once in an UPDATE message, then all the occurrences of the attribute other than the first one SHALL be discarded and the UPDATE message will continue to be processed. (§3.g) | MUST | 3.g | **positive:** `unit/verify` [`TestRFC7606DuplicateAttributeFirstOccurrenceWins`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L547). **positive:** `unit/verify` [`TestRFC7606UnrecognizedDuplicateAttributeLaterOccurrenceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L89). **negative:** `unit/verify` [`TestInjectDuplicateAttributeKeepsFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L177). **negative:** `unit/verify` [`TestRFC7606DuplicateAttributeFirstOccurrenceIsValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L568). **negative:** `unit/verify` [`TestRFC7606UnrecognizedDuplicateAttributeLaterOccurrenceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L91) |
| `RFC7606-8-1` | A document that specifies a new BGP attribute MUST provide specifics regarding what constitutes an error for that attribute and how that error is to be handled. (§8) | MUST | 8 | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "A document that specifies a new BGP attribute MUST provide specifics regarding what constitutes an error for that attribute and how that error is to be handled."; binds a document; ze is a BGP speaker and authors no BGP attribute specification |
| `RFC7606-6-1` | Because of these potential issues, a BGP speaker must provide debugging facilities to permit issues caused by a malformed attribute to be diagnosed. At a minimum, such facilities must include logging an error listing the NLRI involved and containing the entire malformed UPDATE message when such an attribute is detected. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC7606DiagnosticWireAndMPNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L203). **positive:** `unit/verify` [`TestRFC7606DiagnosticsCoverSessionReset`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diagnostics_test.go#L107). **positive:** `unit/verify` [`TestRFC7606DiagnosticsListNLRIAndUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diagnostics_test.go#L64). **negative:** `unit/verify` [`TestRFC7606DiagnosticWireAndMPNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L204). **negative:** `unit/verify` [`TestRFC7606DiagnosticsCostsNothingWhenDisabled`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diag_cost_test.go#L26). **negative:** `unit/verify` [`TestRFC7606DiagnosticsSilentWhenDebugDisabled`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diagnostics_test.go#L89) |
| `RFC7606-7.2-2` | A BGP implementation SHOULD also handle routes that violate this check using "treat-as-withdraw" (§7.2) | SHOULD | 7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7606-8-2` | The document SHOULD also provide consideration of what debugging facilities may be required to permit issues caused by a malformed attribute to be diagnosed. (§8) | SHOULD | 8 | **positive:** no positive test. **negative:** no negative test |
| `RFC7606-7.2-3` | but MAY follow the "session reset" behavior if configured to do so. (§7.2) | MAY | 7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7606-2-4` | AFI/SAFI disable: Section 7 of [RFC4760] allows a BGP speaker that detects an error in a message for a given AFI/SAFI to optionally "ignore all the subsequent routes with that AFI/SAFI received over that session". (§2) | MAY | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7606-3.a-1` | An error detected while processing the UPDATE message for which a session reset is specified MUST be indicated by sending the NOTIFICATION message with the Error Code UPDATE Message Error. (§3.a) | MUST | 3.a | **positive:** `unit/verify` [`TestSessionRFC7606ValidUpdateSendsNoNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L218). **negative:** `unit/verify` [`TestEnforceRFC7606_ShortBody`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L153). **negative:** `functional/verify` [`rfc7606-reset.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-reset.ci#L9) |
| `RFC7606-2-5` | thus causing them to be removed from the Adj-RIB-In according to the procedures of [RFC4271]. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/adj_rib_in/rfc7606_rib_test.go#L305). **negative:** `unit/verify` [`TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/adj_rib_in/rfc7606_rib_test.go#L306) |
| `RFC7606-5.3-1` | The NLRI field or Withdrawn Routes field SHALL be considered "syntactically incorrect" if either of the following are true: o The length of any of the included NLRI is greater than 32. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC7606NLRIMaxPrefixLengthAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L54). **negative:** `unit/verify` [`TestEnforceRFC7606_InvalidTrailingNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L201). **negative:** `unit/verify` [`TestRFC7606NLRIPrefixLengthTooLongIPv4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L854) |
| `RFC7606-5.3-2` | When parsing NLRI contained in the field, the length of the last NLRI found exceeds the amount of unconsumed data remaining in the field. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC7606CoalescedMalformedNLRIBoundaries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L119). **positive:** `unit/verify` [`TestRFC7606NLRILastPrefixExactlyFitsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L75). **negative:** `unit/verify` [`TestEnforceRFC7606_InvalidWithdrawnNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L175). **negative:** `unit/verify` [`TestRFC7606CoalescedMalformedNLRIBoundaries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L120) |
| `RFC7606-5.3-3` | Similarly, the MP_REACH_NLRI or MP_UNREACH_NLRI attribute of an update SHALL be considered to be incorrect if any of the following are true: o The length of any of the included NLRI is inconsistent with the given AFI/SAFI (for example, if an IPv4 NLRI has a length greater than 32 or an IPv6 NLRI has a length greater than 128). (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC7606MPNLRILengthConsistentWithAFIAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L97). **positive:** `unit/verify` [`TestRFC7606MPReachWellFormedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L290). **negative:** `unit/verify` [`TestRFC7606NLRIPrefixLengthTooLongIPv6`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L907) |
| `RFC7606-5.3-4` | When parsing NLRI contained in the attribute, the length of the last NLRI found exceeds the amount of unconsumed data remaining in the attribute. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC7606MPReachNLRIConsistentWithAFISAFIAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L128). **positive:** `unit/verify` [`TestRFC7606MPReachWellFormedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L291). **negative:** `unit/verify` [`TestRFC7606MPReachNLRIOverrunsAttribute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L225) |
| `RFC7606-5.3-5` | The attribute flags of the attribute are inconsistent with those specified in [RFC4760]. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC7606MPReachWellFormedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L292). **negative:** `unit/verify` [`TestRFC7606MPReachFlagsInconsistentWithRFC4760`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L262) |
| `RFC7606-5.3-6` | The length of the MP_UNREACH_NLRI attribute is less than 3, or the length of the MP_REACH_NLRI attribute is less than 5. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC7606MPMinimumLengthsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L159). **negative:** `unit/verify` [`TestRFC7606MPReachLengthFourIsIncorrect`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_minimum_length_test.go#L9). **negative:** `unit/verify` [`TestRFC7606MPUnreachTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1426). **negative:** `functional/verify` [`rfc7606-reset.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-reset.ci#L8) |
| `RFC7606-2-6` | They are as follows (listed in order, from the one with the "strongest" action to the one with the "weakest" action): (§2, §3.h) | MUST | 2 | **positive:** `unit/verify` [`TestRFC7606EqualStrengthErrorsDoNotEscalate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L375). **negative:** `unit/verify` [`TestRFC7606StrongestActionWins`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L321) |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7606-8-1`](#rfc7606-8-1) A document that specifies a new BGP attribute MUST provide specifics regarding what constitutes an error for that attribute and how that error is to be handled. (§8) | no test | no test carries this requirement id; annotated {not-applicable}: "A document that specifies a new BGP attribute MUST provide specifics regarding what constitutes an error for that attribute and how that error is to be handled."; binds a document; ze is a BGP speaker and authors no BGP attribute specification |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior.

### [`RFC7606-2-1`](#rfc7606-2-1)

o Treat-as-withdraw: In this approach, the UPDATE message containing the path attribute in question MUST be treated as though all contained routes had been withdrawn just as if they had been listed in the WITHDRAWN ROUTES field (or in the MP_UNREACH_NLRI attribute if appropriate) of the UPDATE message, thus causing them to be removed from the Adj-RIB-In according to the procedures of [RFC4271]. (§2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/reactor/session_test.go::TestSessionRFC7606TreatAsWithdrawDispatchesWithdrawal moved. Re-judged 2026-12-09 after 981f9c0fe4 tagged two RIB inject units, against RFC 7606 Section 2: "the UPDATE message containing the path attribute in question MUST be treated as though all contained routes had been withdrawn just as if they had been listed in the WITHDRAWN ROUTES field (or in the MP_UNREACH_NLRI attribute if appropriate) of the UPDATE message, thus causing them to be removed from the Adj-RIB-In". The six previously judged units are byte-identical since the 7c183a92c9 reseal (git diff of their files is empty), so their reading stands: exact session withdraw-only dispatch, exact legacy and MP_REACH-to-MP_UNREACH synthesis, Adj-RIB-In removal with per-PathID ADD-PATH. New negative TestInjectTreatAsWithdrawRemovesStoredRoute stores 10.0.0.0/24 and 10.1.0.0/24 from a valid injected UPDATE (its Len==2 require also proves the empty eBGP AS_PATH and the rest of the buffer pass validation), then injects the same attributes with ORIGIN value 3 (Section 7.1 treat-as-withdraw) naming 10.0.0.0/24 only, and asserts 10.0.0.0/24 gone, 10.1.0.0/24 kept, Len==1: the only byte that differs is ORIGIN, so the rule is isolated; the old early return, a session-reset style drop that stores nothing, and storing the malformed re-announce all leave 10.0.0.0/24 present and go red, and a peer-wide purge drops 10.1.0.0/24 and goes red. New negative TestInjectTreatAsWithdrawRemovesStoredMPRoute does the same through MP_REACH_NLRI for 2001:db8::/32 (lengths 36 and 26 check out) and asserts removal with Len==0, the 'or in the MP_UNREACH_NLRI attribute' clause on the inject path. Records: both new units red under treatAsWithdraw left false in handleInjectWireRoute. Residual, not a finding: each malformed inject UPDATE names one prefix, so 'all contained routes' with several prefixes or legacy plus MP in one UPDATE rests on the synthesis units, not on the inject units. Positive stays TestSessionRFC7606ValidUpdateDispatchesAnnouncement, a conforming UPDATE. Source re-judgment only; no test or gate run claimed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSynthesizeWithdrawConvertsMPReachToMPUnreach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L57) | unit/verify | not verified |
| negative | [`TestSynthesizeWithdrawMovesNLRIToWithdrawn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L21) | unit/verify | not verified |
| negative | [`TestInjectTreatAsWithdrawRemovesStoredMPRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L73) | unit/verify | mutant, verified |
| negative | [`TestInjectTreatAsWithdrawRemovesStoredRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L27) | unit/verify | mutant, verified |
| negative | [`TestRIBTreatAsWithdrawAddPathPreservesPathID`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_structured_test.go#L170) | unit/verify | not verified |
| negative | [`TestRIBTreatAsWithdrawRemovesInstalledRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_structured_test.go#L95) | unit/verify | mutant, verified |
| negative | [`TestSessionRFC7606TreatAsWithdrawDispatchesWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L1978) | unit/verify | not verified |
| positive | [`TestSessionRFC7606ValidUpdateDispatchesAnnouncement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L278) | unit/verify | not verified |

### [`RFC7606-2-2`](#rfc7606-2-2)

o Attribute discard: In this approach, the malformed attribute MUST be discarded and the UPDATE message continues to be processed. (§2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/reactor/session_test.go::TestSessionRFC7606AttributeDiscardContinues moved. Re-judged 2026-12-09 after 981f9c0fe4 tagged a RIB inject unit, against RFC 7606 Section 2: "Attribute discard: In this approach, the malformed attribute MUST be discarded and the UPDATE message continues to be processed." The three previously judged units are byte-identical since the 7c183a92c9 reseal (git diff of their files is empty), so their reading stands: TestApplyAttrDiscardMultipleEntries discards codes 6/7 and keeps ORIGIN/AS_PATH/NEXT_HOP, TestSessionRFC7606AttributeDiscardContinues dispatches with the session Established, positive TestApplyAttrDiscardEmptyEntries guards against unconditional discard. New negative TestInjectAttributeDiscardStoresRouteWithoutAttribute injects a 6-octet AGGREGATOR under four-octet AS (Section 7.7 attribute discard; flags 0xc0 and total length 23 correct, no other fault) and asserts both clauses on the stored route: 10.0.0.0/24 is stored with ORIGIN (continues to be processed), HasAggregator is false and the AGGREGATOR value bytes fd e8 0a 00 00 01 are absent from its wire form (discarded). It also asserts the ATTR_TOMBSTONE marker c0 fc 06 07 02 00 00 00 00 and the caller's buffer unchanged: Ze's own design (draft-mangin-idr-attr-tombstone, the session path's ApplyAttrDiscard), beyond the RFC sentence but not contrary to it, since the malformed attribute's content is gone. Treat-as-withdraw instead of discard leaves no route and fails the stored require; skipping the discard stores or refuses the malformed AGGREGATOR and goes red either way. Record: red when repairInjectedAttrs skips its ApplyAttrDiscard step. Source re-judgment only; no test or gate run claimed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestApplyAttrDiscardMultipleEntries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L255) | unit/verify | revert, verified |
| negative | [`TestInjectAttributeDiscardStoresRouteWithoutAttribute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L131) | unit/verify | mutant, verified |
| negative | [`TestSessionRFC7606AttributeDiscardContinues`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2058) | unit/verify | not verified |
| positive | [`TestApplyAttrDiscardEmptyEntries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L336) | unit/verify | revert, verified |

### [`RFC7606-2-3`](#rfc7606-2-3)

This approach MUST NOT be used except in the case of an attribute that has no effect on route selection or installation. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7606RouteSelectionAttributesNeverDiscarded (rfc7606_structural_test.go:426) enumerates ORIGIN/AS_PATH/NEXT_HOP/MED/LOCAL_PREF(iBGP) and asserts NotEqual(AttributeDiscard) AND NotEqual(None) AND DiscardEntries empty with AttrCode pinned per case — a two-sided exclusion that fails if any route-selection attr is discarded or silently accepted. Positive TestRFC7606NonRouteSelectionAttributesAreDiscarded (:497) shows ATOMIC_AGGREGATE/AGGREGATOR ARE discarded, so the MUST NOT is not trivially satisfied by never discarding. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quote reads "except in the case of an attribute that has no effect on route selection or installation", the paraphrase's scope. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606RouteSelectionAttributesNeverDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L423) | unit/verify | revert, verified |
| positive | [`TestRFC7606NonRouteSelectionAttributesAreDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L494) | unit/verify | revert, verified |

### [`RFC7606-3.b-1`](#rfc7606-3.b-1)

If the Withdrawn Routes Length or Total Attribute Length is too large (i.e., if Withdrawn Routes Length + Total Attribute Length + 23 exceeds the message Length), then the Error Subcode MUST be set to Malformed Attribute List. (§3.b)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestSessionRFC7606SectionLengthConflictNotification (rfc7606_session_structural_test.go:153) declares Total Attr Length=0xFF over a shorter body and reads the NOTIFICATION off the wire: require.Equal notifBody[1]==NotifyUpdateMalformedAttr (subcode 1) plus callbackCount==0. Positive TestEnforceRFC7606_SectionLengthsExactlyFitAccepted (:114) pins the exact-fit boundary with explicit arithmetic asserts so an off-by-one is caught. Exact subcode assertion fails on non-compliance. 2026-07-22 re-stamp: the verdict went stale only because commit c4038def0 prepended an rfc-test-change-approved header and swapped package qualifiers (bgptypes.RouteAction*->routeaction.*, message.Type*->msgtype.Type*, rib/events->core/bgp/ribevents) in the tagged files; tagged_unit_shas fingerprints the whole enclosing file. Normalising the 254772452..HEAD diff under that rename cancels with ZERO unmatched assertion deletions, and rfc/short/rfc7606.md is byte-identical since the audit, so the judgement above still describes exactly what it judged. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSessionRFC7606SectionLengthConflictNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L153) | unit/verify | revert, verified |
| positive | [`TestEnforceRFC7606_SectionLengthsExactlyFitAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L114) | unit/verify | revert, verified |

### [`RFC7606-3.c-1`](#rfc7606-3.c-1)

If the value of either the Optional or Transitive bits in the Attribute Flags is in conflict with their specified values, then the attribute MUST be treated as malformed and the "treat-as-withdraw" approach used, unless the specification for the attribute mandates different handling for incorrect Attribute Flags. (§3.c)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-24 (independent auditor, authored none of 9c3697d0d1). RFC 7606 Section 3(c): "If the value of either the Optional or Transitive bits in the Attribute Flags is in conflict with their specified values, then the attribute MUST be treated as malformed and the "treat-as-withdraw" approach used, unless the specification for the attribute mandates different handling for incorrect Attribute Flags." The only change to TestRFC7606ImplementedAttributeFlagConflicts is the call: the deleted ValidateUpdateRFC7606AddPath(..., nil, false) became ValidateUpdateRFC7606Peer(..., nil, false, false). The added acceptASSet=false is the RFC 9774 default and reaches only the AS_PATH/AS4_PATH validators, which this unit's TRAFFIC_ENGINEERING and ATTR_SET inputs never touch. No input byte or assertion changed: per attribute the correct flags give exact None and each Optional and Transitive conflict gives exact TreatAsWithdraw with the attribute's own code. Producer read at HEAD: validateAttributeFlags and the registered validators are unchanged in behavior (signature gained an ignored receivePolicy). The other carriers are unchanged. Unit ran green at HEAD; the revert records for this row verify.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606ImplementedAttributeFlagConflicts`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attribute_envelope_test.go#L52) | unit/verify | revert, verified |
| negative | [`TestRFC7606FlagsOptionalAttributeConflict`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_optional_test.go#L49) | unit/verify | revert, verified |
| negative | [`TestRFC7606FlagsPluginAttributeConflict`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_plugin_test.go#L56) | unit/verify | revert, verified |
| negative | [`TestRFC7606FlagsWellKnownMarkedOptional`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1191) | unit/verify | not verified |
| negative | [`TestRFC7606FlagsWellKnownNotTransitive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1212) | unit/verify | not verified |
| negative | [`TestRFC7606AttributeEnvelopeSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_attribute_envelope_test.go#L20) | unit/verify | revert, verified |
| positive | [`TestRFC7606FlagsOptionalAttributeAsSpecifiedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_optional_test.go#L112) | unit/verify | revert, verified |
| positive | [`TestRFC7606FlagsPluginAttributeAsSpecifiedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_flags_plugin_test.go#L104) | unit/verify | revert, verified |
| positive | [`TestRFC7606FlagsOptionalAttributeValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1232) | unit/verify | not verified |

### [`RFC7606-3.d-1`](#rfc7606-3.d-1)

If any of the well-known mandatory attributes are not present in an UPDATE message, then "treat-as-withdraw" MUST be used. (§3.d)

Audit verdict: enforced (the tests do what the requirement demands), fresh. MissingOrigin and MissingASPath assert exact treat-as-withdraw and identify the missing attribute; ValidUpdate accepts the complete mandatory set, and MandatoryAttributesAcrossUpdateForms distinguishes a missing legacy NEXT_HOP from MP-only reception; the corrected empty-MP systematic cases still detect missing ORIGIN/AS_PATH but now require the stronger Section 5.2 session reset rather than an invalid withdrawal of no routes

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MissingASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L155) | unit/verify | mutant, verified |
| negative | [`TestRFC7606MissingOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L137) | unit/verify | mutant, verified |
| negative | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2322) | unit/verify | revert, verified |
| positive | [`TestRFC7606ValidUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L192) | unit/verify | mutant, verified |

### [`RFC7606-3.e-1`](#rfc7606-3.e-1)

"Treat-as-withdraw" MUST be used for the cases that specify a session reset and involve any of the attributes ORIGIN, AS_PATH, NEXT_HOP, MULTI_EXIT_DISC, or LOCAL_PREF. (§3.e)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Malformed ORIGIN length, unrecognized AS_PATH segment, invalid IBGP LOCAL_PREF and isolated NEXT_HOP/MED length cases assert exact treat-as-withdraw rather than accepting session reset as a severity floor; exact accepted EBGP/IBGP baselines guard against indiscriminate rejection, and receive controls exercise withdrawal dispatch rather than a producer halt

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606ASPathUnrecognizedSegmentType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L459) | unit/verify | mutant, verified |
| negative | [`TestRFC7606LocalPrefIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1028) | unit/verify | mutant, verified |
| negative | [`TestRFC7606MalformedOriginLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L21) | unit/verify | mutant, verified |
| positive | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1634) | unit/verify | revert, verified |

### [`RFC7606-3.f-1`](#rfc7606-3.f-1)

"Attribute discard" MUST be used for any of the cases that specify a session reset and involve ATOMIC_AGGREGATE or AGGREGATOR. (§3.f)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Malformed ATOMIC_AGGREGATE and wrong-width AGGREGATOR cases assert exact attribute-discard with the offending code and discard reason, while valid baselines remain accepted; extended-session discard controls verify the offending attribute is removed and the surviving announcement continues through both readers

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L421) | unit/verify | not verified |
| negative | [`TestRFC7606AggregatorLen8NoASN4Invalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1348) | unit/verify | not verified |
| negative | [`TestRFC7606MalformedAtomicAggregate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L174) | unit/verify | not verified |
| positive | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1635) | unit/verify | revert, verified |

### [`RFC7606-3.g-1`](#rfc7606-3.g-1)

If the MP_REACH_NLRI attribute or the MP_UNREACH_NLRI [RFC4760] attribute appears more than once in the UPDATE message, then a NOTIFICATION message MUST be sent with the Error Subcode "Malformed Attribute List". (§3.g)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/reactor/session_test.go::TestSessionRFC7606SessionResetNotification moved. Re-judged 2026-10-24 (independent auditor, authored none of 9c3697d0d1). RFC 7606 Section 3(g): "If the MP_REACH_NLRI attribute or the MP_UNREACH_NLRI [RFC4760] attribute appears more than once in the UPDATE message, then a NOTIFICATION message MUST be sent with the Error Subcode "Malformed Attribute List"." The only change to TestRFC7606Section3gDuplicateMPBeatsAnAbandonedWalk is a doc-comment rename (ValidateUpdateRFC7606AddPath to ValidateUpdateRFC7606Peer). Re-read the body: two MP_REACH (EVPN with reachable NLRI, then ipv4 10.0.0.0/24) followed by an AS_PATH declaring 64 octets with none present; the abandoned walk alone is treat-as-withdraw because reachable NLRI exists, so only the duplicate can yield the asserted exact SessionReset plus error, which isolates 3(g). The 3/1 subcode is asserted by the session-level carriers (TestSessionRFC7606SessionResetNotification, TestSessionRFC7606DuplicateMPUnreachNotificationOnTheWire), and single-MP controls stay accepted. Producer ValidateUpdateRFC7606Peer's in-loop duplicate reset is unchanged by 9c3697d0d1. Unit ran green at HEAD.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MultipleMPReach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L219) | unit/verify | not verified |
| negative | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2263) | unit/verify | revert, verified |
| negative | [`TestRFC7606Section3gDuplicateMPBeatsAnAbandonedWalk`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_dupmp_test.go#L48) | unit/verify | not verified |
| negative | [`TestRFC7606Section3gDuplicateMPUnreachBeatsAnAbandonedWalk`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_dupmp_test.go#L79) | unit/verify | not verified |
| negative | [`TestRFC7606Section3gDuplicateMPUnreachResetsWithRoutesPresent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_dupmp_unreach_test.go#L51) | unit/verify | not verified |
| negative | [`TestSessionRFC7606DuplicateMPUnreachNotificationOnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_dupmp_unreach_wire_test.go#L30) | unit/verify | not verified |
| negative | [`TestSessionRFC7606SessionResetNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L1826) | unit/verify | not verified |
| positive | [`TestRFC7606MPReachIPv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L708) | unit/verify | not verified |

### [`RFC7606-3.h-1`](#rfc7606-3.h-1)

When multiple attribute errors exist in an UPDATE message, if the same approach (as described in Section 2) is specified for the handling of these malformed attributes, then the specified approach MUST be used. (§3.h)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7606CollectAllErrors (rfc7606_test.go:1393) uses two attribute-discard errors (ATOMIC_AGG + AGGREGATOR) and asserts require.Equal(AttributeDiscard) with DiscardEntries len 2 covering codes 6 and 7 — fails on escalation or on dropping either entry. The {single-polarity,negative} annotation is sound: 'multiple attribute errors exist' has no error-free instance, so no positive can be constructed. Exact assertion, isolated buffer. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606CollectAllErrors`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1536) | unit/verify | revert, verified |

### [`RFC7606-3.h-2`](#rfc7606-3.h-2)

Otherwise, the approach with the strongest action MUST be used. (§3.h)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7606MultipleErrorsStrongest (rfc7606_test.go:1369) combines ATOMIC_AGG discard (weaker) with COMMUNITY TAW (stronger) and asserts require.Equal(TreatAsWithdraw) AttrCode 8 — fails if the weaker action wins or if it over-escalates to SessionReset. The {single-polarity,negative} annotation holds (premise is that errors exist). The stronger boundary (TAW vs SessionReset) is separately pinned by 2-6. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MultipleErrorsStrongest`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1512) | unit/verify | revert, verified |

### [`RFC7606-3.i-1`](#rfc7606-3.i-1)

The Withdrawn Routes field MUST be checked for syntactic correctness in the same manner as the NLRI field (§3.i)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Negative TestEnforceRFC7606_InvalidWithdrawnNLRI (session_validate_test.go:87) puts prefix-length 33 in the Withdrawn Routes field (withdrawn-only body, isolated) and asserts require.Equal(SessionReset)+err — proving the withdrawn field IS syntax-checked like NLRI (mirror of TestEnforceRFC7606_InvalidTrailingNLRI for the NLRI field). Positive TestEnforceRFC7606_ValidWithdrawnNLRIAccepted (rfc7606_session_structural_test.go:72) drives a deliberately non-empty valid withdrawn field through enforceRFC7606 => ActionNone, unrewritten. 2026-07-22 re-stamp: the verdict went stale only because commit c4038def0 prepended an rfc-test-change-approved header and swapped package qualifiers (bgptypes.RouteAction*->routeaction.*, message.Type*->msgtype.Type*, rib/events->core/bgp/ribevents) in the tagged files; tagged_unit_shas fingerprints the whole enclosing file. Normalising the 254772452..HEAD diff under that rename cancels with ZERO unmatched assertion deletions, and rfc/short/rfc7606.md is byte-identical since the audit, so the judgement above still describes exactly what it judged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEnforceRFC7606_InvalidWithdrawnNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L177) | unit/verify | revert, verified |
| positive | [`TestEnforceRFC7606_ValidWithdrawnNLRIAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L72) | unit/verify | revert, verified |

### [`RFC7606-3.j-1`](#rfc7606-3.j-1)

If this is not possible, the procedures of [RFC4271] and/or [RFC4760] continue to apply, meaning that the "session reset" approach (or the "AFI/SAFI disable" approach) MUST be followed. (§3.j)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit at HEAD against RFC 7606 Section 3 (j): "If this is not possible, the procedures of [RFC4271] and/or [RFC4760] continue to apply, meaning that the \"session reset\" approach (or the \"AFI/SAFI disable\" approach) MUST be followed." test/plugin/rfc7606-reset.ci migrated to bus { endpoint ... } (065e6e2d16) with identical MP_REACH length 2 input and 3/9 NOTIFICATION expectation. All seven message-level tests (MP_REACH/MP_UNREACH too short, IPv4/IPv6 prefix length overruns and valid lengths, NLRI overrun) and session-level TestEnforceRFC7606_InvalidTrailingNLRI continue to assert exact RFC7606ActionSessionReset on unparseable NLRI and nil on parseable NLRI. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MPReachTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L810) | unit/verify | not verified |
| negative | [`TestRFC7606MPUnreachTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1425) | unit/verify | revert, verified |
| negative | [`TestRFC7606NLRIOverrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L940) | unit/verify | not verified |
| negative | [`TestRFC7606NLRIPrefixLengthTooLongIPv4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L856) | unit/verify | not verified |
| negative | [`TestRFC7606NLRIPrefixLengthTooLongIPv6`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L909) | unit/verify | not verified |
| negative | [`TestEnforceRFC7606_InvalidTrailingNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L203) | unit/verify | not verified |
| negative | [`rfc7606-reset.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-reset.ci#L12) | functional/verify | revert, verified |
| positive | [`TestRFC7606NLRIPrefixLengthValidIPv4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L836) | unit/verify | not verified |
| positive | [`TestRFC7606NLRIPrefixLengthValidIPv6`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L880) | unit/verify | not verified |

### [`RFC7606-4-1`](#rfc7606-4-1)

In either of these cases, an error condition exists and the "treat- as-withdraw" approach MUST be used (unless some other, more severe error is encountered dictating a stronger approach) (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-24 (independent auditor, after 66858fa127). RFC 7606 Section 4: "In either of these cases, an error condition exists and the "treat- as-withdraw" approach MUST be used (unless some other, more severe error is encountered dictating a stronger approach)"; the first case is "the length of the last encountered path attribute would cause the Total Attribute Length to be exceeded when parsing the enclosed path attributes." Changed unit: TestRFC7606AttributeLengthConflictTreatAsWithdraw lost its RFC8654-3-1 tag and gained an RFC 7606 quote and a claim naming exactly what it asserts; body unchanged. Buffer isolates case 1: ORIGIN, AS_PATH, NEXT_HOP, then COMMUNITY declaring 8 (a legal COMMUNITY length, so 7.8 cannot fire) with 4 octets following; hasNLRI=true, so the Section 5.2 escalation in structuralError does not apply. Exact TreatAsWithdraw, AttrCode 8 and "Section 4" text: a reset or a silent accept both fail it. Producer read: ValidateUpdateRFC7606AddPath bounds check returns structuralError (treat-as-withdraw with reachable NLRI); every session-reset check returns immediately, so the collected strongest before a structural exit is never above treat-as-withdraw and the "more severe" carve-out is not downgraded. Case 2 is TestRFC7606FewerThanThreeOctetsRemainTreatAsWithdraw (1 and 2 trailing octets, 3 with Extended Length: exact TreatAsWithdraw; clean mandatory set: exact None). Positives: that clean control and the exact-None baselines of TestRFC7606SystematicLengthCorruption. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606FewerThanThreeOctetsRemainTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L118) | unit/verify | revert, verified |
| negative | [`TestRFC7606AttributeLengthConflictTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L245) | unit/verify | revert, verified |
| positive | [`TestRFC7606FewerThanThreeOctetsRemainTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L116) | unit/verify | revert, verified |
| positive | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1636) | unit/verify | revert, verified |

### [`RFC7606-5.1-1`](#rfc7606-5.1-1)

o The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if present) SHALL be encoded as the very first path attribute in an UPDATE message. (§5.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent HEAD re-judgment against RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if present) SHALL be encoded as the very first path attribute in an UPDATE message." Read all nine tagged units and producers (MPAttributesTrail, WriteMPAttributesFirst, writeOrdinaryUpdateBody, buildUpdatePayload). Eight positive tests assert exact MP-first encoding across every emitting path: builders (TestRFC7606Section51MPAttributeEncodedFirst), parsed splitter (TestSplitMP_PreservesAscendingAttributeOrder), wire splitter (TestBuildUpdatePayloadMPAttributeFirst), raw export override (TestEgressOverrideMovesTrailingMPAttributeFirst), same/cross-context forwarding (TestForwardMovesTrailingMPAttributeFirstSameContext, TestForwardMovesTrailingMPAttributeFirstAcrossContexts), per-destination rebuild (TestForwardRebuildMovesSourcedMPAttributeFirst), and stored-route relay (TestRelayPayloadLeadsWithMPReach). Negative control TestForwardLeadingMPAttributeKeepsZeroCopy asserts backing-array pointer identity (require.Same) when MP_REACH_NLRI already leads, catching unconditional rewrites. Since the prior audit, helper signatures gained negotiateForwardTestFamilies/fwdPathOrigin and writeOrdinaryUpdateBody added CheckedWriteTo/flush handling while keeping MPAttributesTrail and WriteMPAttributesFirst intact. Source re-judgment only; no test or gate run claimed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestForwardLeadingMPAttributeKeepsZeroCopy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L82) | unit/verify | mutant, verified |
| positive | [`TestSplitMP_PreservesAscendingAttributeOrder`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4271_update_split_attr_order_test.go#L78) | unit/verify | mutant, verified |
| positive | [`TestRFC7606Section51MPAttributeEncodedFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_mp_first_test.go#L27) | unit/verify | mutant, verified |
| positive | [`TestEgressOverrideMovesTrailingMPAttributeFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_egress_override_shape_test.go#L65) | unit/verify | mutant, verified |
| positive | [`TestForwardMovesTrailingMPAttributeFirstAcrossContexts`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L101) | unit/verify | mutant, verified |
| positive | [`TestForwardMovesTrailingMPAttributeFirstSameContext`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L59) | unit/verify | mutant, verified |
| positive | [`TestForwardRebuildMovesSourcedMPAttributeFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_mp_first_test.go#L133) | unit/verify | mutant, verified |
| positive | [`TestRelayPayloadLeadsWithMPReach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_relay_payload_test.go#L168) | unit/verify | mutant, verified |
| positive | [`TestBuildUpdatePayloadMPAttributeFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_split_mp_first_test.go#L21) | unit/verify | mutant, verified |

### [`RFC7606-5.1-2`](#rfc7606-5.1-2)

o An UPDATE message MUST NOT contain more than one of the following: non-empty Withdrawn Routes field, non-empty Network Layer Reachability Information field, MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute. (§5.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/reactor/rfc7606_forward_body_test.go::TestForwardSplitsMixedShapeAcrossContextsThatFits, internal/component/bgp/reactor/rfc7606_forward_body_test.go::TestForwardSplitsMixedShapeSameContextThatFits moved. Independent re-audit at HEAD against RFC 7606 Section 5.1: "An UPDATE message MUST NOT contain more than one of the following: non-empty Withdrawn Routes field, non-empty Network Layer Reachability Information field, MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute." Re-read all 11 tagged tests and all four cited producers. test/plugin/rfc7606-relay-one-field.ci migrated to bus + rs-client true + export filter next-hop:unchanged (065e6e2d16), updating seq=4 contains to transparent RS AS_PATH [65001] while keeping the exact withdraw-only seq=3 frame preceding announcement seq=4. SplitCompliant (update_split.go) still splits mixed shapes via splitByShape (with same-prefix withdraw/announce deduplication added in 670cc23baa), and writeOrdinaryUpdateBody (session_write.go) still invokes SplitCompliant for mixed overrides. All positive splitting and negative zero-copy/passthrough assertions remain intact. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSplitCompliantPassesThroughCompliantUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_shape_test.go#L159) | unit/verify | revert, verified |
| negative | [`TestForwardCompliantShapeKeepsZeroCopy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_body_test.go#L124) | unit/verify | not verified |
| negative | [`TestSplitWireUpdateCompliantShapeUntouched`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_shape_test.go#L58) | unit/verify | not verified |
| positive | [`TestNLRIBearingFieldCountEveryCombination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_shape_test.go#L57) | unit/verify | revert, verified |
| positive | [`TestSplitCompliantSplitsMixedUpdateThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_shape_test.go#L127) | unit/verify | revert, verified |
| positive | [`TestEgressOverrideSplitsMixedShape`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_egress_override_shape_test.go#L92) | unit/verify | mutant, verified |
| positive | [`TestForwardSplitsMixedShapeAcrossContextsThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_body_test.go#L164) | unit/verify | not verified |
| positive | [`TestForwardSplitsMixedShapeSameContextThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_forward_body_test.go#L51) | unit/verify | not verified |
| positive | [`TestSplitWireUpdateSplitsMixedShapeThatFits`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_shape_test.go#L23) | unit/verify | not verified |
| positive | [`TestSplitWireUpdateDoesNotManufactureEoR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc7606_split_eor_test.go#L32) | unit/verify | not verified |
| positive | [`rfc7606-relay-one-field.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-relay-one-field.ci#L4) | functional/verify | revert, verified |

### [`RFC7606-5.1-3`](#rfc7606-5.1-3)

Since older BGP speakers may not implement these restrictions, an implementation MUST still be prepared to receive these fields in any position or combination. (§5.1)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/le/interoplab/bgp/check_rfc.go::checkRFC7606MixedUpdate moved. Independent re-audit at HEAD against RFC 7606 Section 5.1: "Since older BGP speakers may not implement these restrictions, an implementation MUST still be prepared to receive these fields in any position or combination." {single-polarity: positive} remains valid. Both test/plugin/rfc7606-receive-combinations.ci and test/plugin/rfc7606-relay-one-field.ci migrated to bus + rs-client true (065e6e2d16) while preserving all nonconforming received UPDATE shapes, distinct receiver expectations, and the Error-NOTIFICATION stderr reject rule. All five Go unit tests, checkRFC7606MixedUpdate (FRR interop), and producer applyRFC7606 continue to verify receive-side acceptance. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7606Section51AcceptsMPReachWithLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L62) | unit/verify | not verified |
| positive | [`TestRFC7606Section51AcceptsMPUnreachAfterOtherAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L41) | unit/verify | not verified |
| positive | [`TestRFC7606Section51AcceptsMPUnreachWithLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L72) | unit/verify | not verified |
| positive | [`TestRFC7606Section51AcceptsReachAndUnreachTogether`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_section51_receive_test.go#L51) | unit/verify | not verified |
| positive | [`TestRFC7606MPReachIPv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L709) | unit/verify | not verified |
| positive | [`checkRFC7606MixedUpdate`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L785) | interop/nightly | not verified |
| positive | [`rfc7606-receive-combinations.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-receive-combinations.ci#L3) | functional/verify | mutant, verified |
| positive | [`rfc7606-relay-one-field.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-relay-one-field.ci#L8) | functional/verify | mutant, verified |

### [`RFC7606-5.2-1`](#rfc7606-5.2-1)

Thus, if an UPDATE message is encountered that does contain path attributes other than MP_UNREACH_NLRI and doesn't encode any reachable NLRI, we cannot be confident that the NLRI have been successfully parsed as Section 3 (j) requires. For this reason, if any path attribute errors are encountered in such an UPDATE message and if any encountered error specifies an error-handling approach other than "attribute discard", then the "session reset" approach MUST be used. (§5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-24 (independent auditor, authored none of 9c3697d0d1). RFC 7606 Section 5.2: "For this reason, if any path attribute errors are encountered in such an UPDATE message and if any encountered error specifies an error-handling approach other than "attribute discard", then the "session reset" approach MUST be used." The only change to TestRFC7606EmptyMPReachEscalatesToReset is the call, now ValidateUpdateRFC7606Peer(attrs, legacyNLRI, false, false, nil, false, false): acceptASSet=false is RFC 9774's default and the unit's AS_PATH carries no set segment, so no input or verdict path moved. Its cases still assert exact outcomes on the population boundary: empty MP_REACH plus ORIGIN=3 gives SessionReset with AttrCode 1; the same error beside reachable MP NLRI or legacy NLRI gives TreatAsWithdraw; an attribute-discard-only error stays AttributeDiscard (code 7, one entry); an abandoned walk escalates only without reachable NLRI. Producer read at HEAD: the post-walk escalation (!hasReachableNLRI && hasAttrOtherThanMPUnreach && strongest > AttributeDiscard) is unchanged. Other carriers unchanged; rfc9830_nlri_receive_test.go working copy equals HEAD. Unit ran green at HEAD.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606EmptyMPReachEscalatesToReset`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attribute_envelope_test.go#L9) | unit/verify | revert, verified |
| negative | [`TestRFC7606Section52MPUnreachOnlyNotEscalated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_mpunreach_only_test.go#L48) | unit/verify | revert, verified |
| negative | [`TestRFC7606NoNLRIEscalation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1473) | unit/verify | not verified |
| negative | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2285) | unit/verify | revert, verified |
| negative | [`TestRFC7606AttributeEnvelopeSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_attribute_envelope_test.go#L19) | unit/verify | revert, verified |
| negative | [`TestRFC7606Section52LeavesAnUpdateWithNLRIAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_noreach_test.go#L69) | unit/verify | not verified |
| negative | [`TestRFC9830NLRILengthReceiveVerdicts`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9830_nlri_receive_test.go#L233) | unit/verify | revert, verified |
| positive | [`TestRFC7606Section52MPUnreachOnlyNotEscalated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_mpunreach_only_test.go#L47) | unit/verify | revert, verified |
| positive | [`TestRFC7606MPUnreachMinValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1453) | unit/verify | not verified |
| positive | [`TestRFC7606NoNLRIAttributeDiscardNoEscalation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1493) | unit/verify | not verified |
| positive | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2299) | unit/verify | revert, verified |
| positive | [`TestRFC7606Section52EscalatesWhenTheAttributeWalkIsAbandoned`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_noreach_test.go#L40) | unit/verify | not verified |

### [`RFC7606-5.4-1`](#rfc7606-5.4-1)

A BGP speaker advertising support for such a typed address family MUST handle routes with unrecognized NLRI types within that address family by discarding them, unless the relevant specification for that address family specifies otherwise. (§5.4)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/le/interoplab/bgp/check_rfc.go::checkRFC7606TypedNLRIDiscard moved. Re-judged 2026-11-28 by an independent auditor (3c4d467c): After adding a valid Prefix-SID attribute and accept-srv6-prefix-sid true so the flanking ISD route satisfies Section 3.3.3, test/plugin/rfc7606-54-discard-unrecognized-mup-nlri.ci has exact wire framing (124B UPDATE, 101B attrs, 54B MP_REACH_NLRI carrying ISD + unknown RT 5 + T2ST, 28B Prefix-SID) and still proves ISD and T2ST arrive adjacent while RT 5 never reaches the peer in any framing and the session survives; TestRecognizeNLRIRejectsUnimplementedTypes and all other tagged EVPN/MVPN/BGP-LS units remain unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606Section54PropagatesUnknownBGPLSType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L187) | unit/verify | not verified |
| negative | [`rfc7606-54-bgpls-override-propagates.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-54-bgpls-override-propagates.ci#L4) | functional/verify | not verified |
| positive | [`mup/TestRecognizeNLRIRejectsUnimplementedTypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mup/rfc7606_test.go#L64) | unit/verify | not verified |
| positive | [`mvpn/TestRecognizeNLRIRejectsUnimplementedTypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mvpn/rfc7606_test.go#L45) | unit/verify | not verified |
| positive | [`TestRFC7606Section54DiscardsUnrecognizedEVPNType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L149) | unit/verify | not verified |
| positive | [`TestRFC7606Section54DropsMPUnreachOnlyUpdateRatherThanForgeEOR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L254) | unit/verify | not verified |
| positive | [`TestRFC7606Section54SessionResetsUnparseableTypedNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_test.go#L336) | unit/verify | not verified |
| positive | [`TestRFC7606Section54DiscardsUnrecognizedMUPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_typed_test.go#L126) | unit/verify | not verified |
| positive | [`TestRFC7606Section54DiscardsUnrecognizedMVPNType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_typed_test.go#L97) | unit/verify | not verified |
| positive | [`TestRFC7606Section54FiltersTreatAsWithdrawSynthesis`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_validation_nlritype_typed_test.go#L159) | unit/verify | not verified |
| positive | [`TestRFC7606Section54FiltersWhenTheAttributeWalkIsAbandoned`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validation_nlritype_bypass_test.go#L44) | unit/verify | not verified |
| positive | [`TestRFC7606Section54ReadsTypedNLRIUnderAddPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validation_nlritype_bypass_test.go#L89) | unit/verify | not verified |
| positive | [`checkRFC7606TypedNLRIDiscard`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L795) | interop/nightly | not verified |
| positive | [`rfc7606-54-discard-unrecognized-mup-nlri.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-54-discard-unrecognized-mup-nlri.ci#L4) | functional/verify | revert, verified |
| positive | [`rfc7606-54-discard-unrecognized-nlri.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-54-discard-unrecognized-nlri.ci#L4) | functional/verify | revert, verified |

### [`RFC7606-7.1-1`](#rfc7606-7.1-1)

The attribute is considered malformed if its length is not 1 or if it has an undefined value [RFC4271]. An UPDATE message with a malformed ORIGIN attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit at HEAD against RFC 7606 Section 7.1: "The attribute is considered malformed if its length is not 1 or if it has an undefined value [RFC4271]. An UPDATE message with a malformed ORIGIN attribute SHALL be handled using the approach of \"treat-as-withdraw\"." test/plugin/rfc7606-withdraw.ci migrated from plugin/attach to bus { endpoint ... } (b1eba99cf9) without altering its wire sequence (route 1, malformed ORIGIN len=2, EOR fence, route 2 proving session survival). Unit tests cover both malformation clauses (ORIGIN length 2 and value 3 -> exact TreatAsWithdraw, AttrCode 1, Section 7.1) and all three defined values (IGP 0, EGP 1, INCOMPLETE 2 -> ActionNone). Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MalformedOriginLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L20) | unit/verify | mutant, verified |
| negative | [`TestRFC7606OriginValueInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L606) | unit/verify | mutant, verified |
| negative | [`rfc7606-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-withdraw.ci#L8) | functional/verify | not verified |
| positive | [`TestRFC7606OriginValueEGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L572) | unit/verify | mutant, verified |
| positive | [`TestRFC7606OriginValueIGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L555) | unit/verify | mutant, verified |
| positive | [`TestRFC7606OriginValueIncomplete`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L589) | unit/verify | mutant, verified |

### [`RFC7606-7.2-1`](#rfc7606-7.2-1)

An AS_PATH is considered malformed if an unrecognized segment type is encountered or if it contains a malformed segment. A segment is considered malformed if any of the following are true: o There is an overrun where the Path Segment Length field of the last segment encountered would cause the Attribute Length to be exceeded. o There is an underrun where after the last successfully parsed segment there is only a single octet remaining (that is, there is not enough unconsumed data to provide even an empty segment header). o It has a Path Segment Length field of zero. An UPDATE message with a malformed AS_PATH attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-19 (independent auditor, after ca4eae70a0). Section 7.2: "An AS_PATH is considered malformed if an unrecognized segment type is encountered or if it contains a malformed segment." and "An UPDATE message with a malformed AS_PATH attribute SHALL be handled using the approach of "treat-as-withdraw"." RFC 9774 Section 3 (owner decision: AS_SET is treat-as-withdraw) now makes validateASPath return asPathSetVerdict after the structure walk. TestRFC7606ASPathValidSet changed from asserting None to asserting TreatAsWithdraw with the exact description "RFC 9774 Section 3: AS_SET in AS_PATH". As a 7.2 positive it still discriminates: a regression that read AS_SET (type 1) as an unrecognized or malformed segment returns from the walk first with a Section 7.2 description and fails the exact Equal; the input is well-framed so nothing else trips. It no longer proves acceptance, which is correct now that RFC 9774 deprecates AS_SET; TestRFC7606ASPathValidSequence remains the exact-None positive. The four isolated negatives (segment type, overrun, underrun, zero length) are unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606ASPath4ByteASNOverrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L2391) | unit/verify | mutant, verified |
| negative | [`TestRFC7606ASPathSegmentOverrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L481) | unit/verify | mutant, verified |
| negative | [`TestRFC7606ASPathSegmentUnderrun`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L503) | unit/verify | mutant, verified |
| negative | [`TestRFC7606ASPathUnrecognizedSegmentType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L458) | unit/verify | mutant, verified |
| negative | [`TestRFC7606ASPathZeroSegmentLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L530) | unit/verify | mutant, verified |
| positive | [`TestRFC7606ASPath4ByteASN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1396) | unit/verify | mutant, verified |
| positive | [`TestRFC7606ASPathValidSequence`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L412) | unit/verify | mutant, verified |
| positive | [`TestRFC7606ASPathValidSet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L436) | unit/verify | mutant, verified |

### [`RFC7606-7.3-1`](#rfc7606-7.3-1)

The attribute is considered malformed if its length is not 4 [RFC4271]. An UPDATE message with a malformed NEXT_HOP attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. SystematicLengthCorruption's isolated padded NEXT_HOP length-eight case uses an exact treat-as-withdraw assertion with AttrCode 3, not the surrounding tables' severity-floor assertion; ValidUpdate accepts length four, while RFC6368 inner NEXT_HOP is correctly ignored in its distinct ATTR_SET context

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1785) | unit/verify | revert, verified |
| positive | [`TestRFC7606ValidUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L193) | unit/verify | mutant, verified |

### [`RFC7606-7.4-1`](#rfc7606-7.4-1)

The attribute is considered malformed if its length is not 4 [RFC4271]. An UPDATE message with a malformed MULTI_EXIT_DISC attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. SystematicLengthCorruption's isolated padded MED length-eight case requires exact treat-as-withdraw and AttrCode 4; FlagsOptionalAttributeValid accepts an otherwise valid four-octet MED, and the zero-length MED case independently exercises malformed length zero without a framing cascade

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1799) | unit/verify | revert, verified |
| positive | [`TestRFC7606FlagsOptionalAttributeValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1233) | unit/verify | not verified |

### [`RFC7606-7.5-1`](#rfc7606-7.5-1)

o if the LOCAL_PREF attribute is received from an external neighbor, it SHALL be discarded using the approach of "attribute discard"; or (§7.5)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/reactor/session_test.go::TestSessionRFC7606AttributeDiscardContinues moved. Negative rfc7606_test.go:846 TestRFC7606LocalPrefEBGPDiscard sends a valid-LENGTH (4) LOCAL_PREF over eBGP and asserts require.Equal AttributeDiscard + AttrCode 5 + '7.5', so the discard is attributable purely to eBGP not to length. The positive at :868 sends the identical bytes over iBGP and gets Action None, isolating the eBGP rule. Reinforced by attr_discard_test.go:408 (exact AttributeDiscard + Code 5 + Reason EBGPInvalid) and reactor test session_test.go:1990 which proves the session stays Established (not reset) and the UPDATE is still dispatched. 2026-07-22 re-stamp: the verdict went stale only because commit c4038def0 prepended an rfc-test-change-approved header and swapped package qualifiers (bgptypes.RouteAction*->routeaction.*, message.Type*->msgtype.Type*, rib/events->core/bgp/ribevents) in the tagged files; tagged_unit_shas fingerprints the whole enclosing file. Normalising the 254772452..HEAD diff under that rename cancels with ZERO unmatched assertion deletions, and rfc/short/rfc7606.md is byte-identical since the audit, so the judgement above still describes exactly what it judged. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L407) | unit/verify | not verified |
| negative | [`TestRFC7606LocalPrefEBGPDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L986) | unit/verify | mutant, verified |
| negative | [`TestSessionRFC7606AttributeDiscardContinues`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2059) | unit/verify | not verified |
| positive | [`TestRFC7606LocalPrefIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1007) | unit/verify | mutant, verified |

### [`RFC7606-7.5-2`](#rfc7606-7.5-2)

if received from an internal neighbor, it SHALL be considered malformed if its length is not equal to 4. If malformed, the UPDATE message SHALL be handled using the approach of "treat-as- withdraw". (§7.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Negative rfc7606_test.go:888 TestRFC7606LocalPrefIBGPInvalid sends iBGP LOCAL_PREF len 3 and asserts require.Equal TreatAsWithdraw + AttrCode 5 + '7.5'; buffer isolates the malformed LOCAL_PREF. Positive :868 accepts iBGP LOCAL_PREF len 4 (Action None). The exact Action equal fails on both non-detection and over-reaction. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606LocalPrefIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1027) | unit/verify | mutant, verified |
| positive | [`TestRFC7606LocalPrefIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1008) | unit/verify | mutant, verified |

### [`RFC7606-7.6-1`](#rfc7606-7.6-1)

The attribute SHALL be considered malformed if its length is not 0 [RFC4271]. An UPDATE message with a malformed ATOMIC_AGGREGATE attribute SHALL be handled using the approach of "attribute discard". (§7.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. MalformedAtomicAggregate and DiscardEntryReasonCodes require exact attribute-discard for nonzero lengths, including the named invalid-length discard entry; the systematic EBGP baseline requires exact acceptance of length zero, and session discard controls distinguish continued announcement processing from withdrawal or reset

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L420) | unit/verify | not verified |
| negative | [`TestRFC7606MalformedAtomicAggregate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L173) | unit/verify | not verified |
| positive | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1638) | unit/verify | revert, verified |

### [`RFC7606-7.7-1`](#rfc7606-7.7-1)

The AGGREGATOR attribute SHALL be considered malformed if any of the following applies: o Its length is not 6 (when the 4-octet AS number capability is not advertised to or not received from the peer [RFC6793]). o Its length is not 8 (when the 4-octet AS number capability is both advertised to and received from the peer). An UPDATE message with a malformed AGGREGATOR attribute SHALL be handled using the approach of "attribute discard". (§7.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both length variants are pinned in both directions: positives accept len 6 without asn4 (TestRFC7606AggregatorLen6NoASN4) and len 8 with asn4 (TestRFC7606AggregatorLen8WithASN4), each Action None; negatives assert require.Equal AttributeDiscard + AttrCode 7 + '7.7' for len 8 without asn4 and len 6 with asn4, so the capability-dependent expected length is genuinely exercised. Reinforced by attr_discard_test.go (exact AttributeDiscard + Code 7 + Reason InvalidLength). INDEPENDENT RE-AUDIT 2026-09-20, after a new tagged carrier made the verdict stale: reactor/rfc7606_aggregator_relay_test.go::TestForwardDiscardsMalformedAggregatorAtMatchingWidth. It is genuine added evidence and it reaches a clause the message-level units cannot. Section 7.7 sends a malformed AGGREGATOR to 'attribute discard', and Section 2 defines that as 'the malformed attribute MUST be discarded and the UPDATE message continues to be processed'. Until this unit, every tagged carrier stopped at the CLASSIFICATION ValidateUpdateRFC7606 returns; nothing asserted that the octets are absent from the body ze rebuilds for a peer. This one drives ASPathEdit.Record and buildModifiedPayload over a 7-octet and a 1-octet AGGREGATOR at a four-octet/four-octet width pair, asserts the AGGREGATOR code is gone from the rebuilt payload and that the route is not suppressed, which is the 'continues to be processed' half. Both lengths are malformed under the second bullet of Section 7.7 and neither trips a structural error first, so the buffer isolates the rule. The verdict stays enforced: the message-level pair is exact and unchanged, and this unit only strengthens it. FINDING, recorded rather than fixed because the carrier is another session's uncommitted work. Its tag reads 'RFC7606-7.7-1 positive' and the unit is a NEGATIVE. parseTagRest (internal/le/rfc/tags.go) fixes the meaning: 'a negative-only test passes if the code rejects everything and a positive-only one passes if it accepts everything'. This unit feeds a MALFORMED AGGREGATOR and asserts it is discarded, so an implementation that accepted everything fails it and one that discarded every AGGREGATOR passes it. The sibling tags in rfc7606_test.go use the word the same way the gate does: len 6 without asn4 accepted is 'positive', len 8 without asn4 discarded is 'negative'. The row is not deceived today, because the two genuine positives are still tagged, but the relay path itself now carries a negative and no positive: nothing tagged asserts that a WELL-FORMED AGGREGATOR survives the rebuild, so a recordAggregatorDiscard that fired on every AGGREGATOR would keep this row green. The tag word wants correcting to 'negative', and the relay path wants a positive beside it. RE-AUDIT 2026-09-20 (second pass), by a reader who wrote neither unit. The FINDING the paragraph above recorded is CLOSED IN THE CODE, not waived. The relay-rail carrier now reads 'RFC7606-7.7-1 negative', which is the word parseTagRest gives that polarity and the word its assertions earn, and TestForwardRelaysWellFormedAggregatorAtMatchingWidth is the positive that was missing. It is a genuine opposite input on the same rail rather than the negative's assertion in another hat: an eight-octet AGGREGATOR under SrcASN4 and DstASN4 both true, which RFC 7606 Section 7.7 leaves well-formed ('Its length is not 8 (when the 4-octet AS number capability is both advertised to and received from the peer)'), driven through the same ASPathEdit.Record then buildModifiedPayload path, asserting the value survives byte for byte, the flags stay 0xC0, and no ATTR_TOMBSTONE is written. That closes the hole the previous entry named: a recordAggregatorDiscard firing on EVERY AGGREGATOR now reddens this unit. Both relay units carry a discrimination record in rfc/discrimination/rfc7606.json observed by reverting recordAggregatorDiscard. SCOPE, recorded and not a downgrade: the relay rail's positive covers the four-octet/four-octet width arm alone, which is the arm its name claims, so the two-octet-width and cross-width relay arms still carry a negative and no positive there. Both length arms of the requirement itself stay proven in both polarities by the message-level units above. The verdict stays enforced. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quote carries both length variants (6 without, 8 with the 4-octet AS capability); both are pinned in both directions. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L434) | unit/verify | not verified |
| negative | [`TestRFC7606AggregatorLen6WithASN4Invalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1372) | unit/verify | not verified |
| negative | [`TestRFC7606AggregatorLen8NoASN4Invalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1347) | unit/verify | not verified |
| negative | [`TestForwardDiscardsMalformedAggregatorAtMatchingWidth`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_aggregator_relay_test.go#L29) | unit/verify | revert, verified |
| positive | [`TestRFC7606AggregatorLen6NoASN4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1303) | unit/verify | not verified |
| positive | [`TestRFC7606AggregatorLen8WithASN4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1325) | unit/verify | not verified |
| positive | [`TestForwardRelaysWellFormedAggregatorAtMatchingWidth`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_aggregator_relay_test.go#L95) | unit/verify | revert, verified |

### [`RFC7606-7.8-1`](#rfc7606-7.8-1)

The Community attribute SHALL be considered malformed if its length is not a non-zero multiple of 4. o An UPDATE message with a malformed Community attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. MalformedCommunityLength requires exact treat-as-withdraw for length five and identifies COMMUNITY; the zero-length COMMUNITY case separately checks the nonzero requirement, and the exact valid EBGP baseline accepts a four-octet community; floor-only length-corruption cases are supplementary and are not used to establish the required action

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606CommunityZeroLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L71) | unit/verify | not verified |
| negative | [`TestRFC7606MalformedCommunityLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L40) | unit/verify | not verified |
| positive | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1639) | unit/verify | revert, verified |

### [`RFC7606-7.9-1`](#rfc7606-7.9-1)

o if the ORIGINATOR_ID attribute is received from an external neighbor, it SHALL be discarded using the approach of "attribute discard"; or (§7.9)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Negative pins the exact eBGP-context discard: attr_discard_test.go:449 (originator_id_ebgp_reason_1, isIBGP=false, code 9) asserts Action==AttributeDiscard, DiscardEntries len 1, Code==9, Reason==DiscardReasonEBGPInvalid; rfc7606_test.go:913 repeats AttributeDiscard+AttrCode 9+"7.9". Positive rfc7606_test.go:935 sends the identical ORIGINATOR_ID from iBGP and asserts ActionNone, pinning the context dependence. Fails if the code stopped discarding eBGP ORIGINATOR_ID. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L449) | unit/verify | not verified |
| negative | [`TestRFC7606OriginatorIDEBGPDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1053) | unit/verify | revert, verified |
| positive | [`TestRFC7606OriginatorIDIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1074) | unit/verify | revert, verified |

### [`RFC7606-7.9-2`](#rfc7606-7.9-2)

if received from an internal neighbor, it SHALL be considered malformed if its length is not equal to 4. If malformed, the UPDATE message SHALL be handled using the approach of "treat-as- withdraw". (§7.9)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive rfc7606_test.go:935 (len-4 iBGP ORIGINATOR_ID) asserts ActionNone; negative rfc7606_test.go:954 (len-5 iBGP) asserts the exact TreatAsWithdraw + AttrCode 9 + Description "7.9", matching validateOriginatorIDAttr (rfc7606.go:517). Fails if a malformed-length iBGP ORIGINATOR_ID were accepted. Minor: only len 5 exercises the !=4 predicate, so a hypothetical >4 bug would slip len 3, but the len-4-accept/len-5-reject boundary is pinned. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606OriginatorIDIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1094) | unit/verify | revert, verified |
| positive | [`TestRFC7606OriginatorIDIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1075) | unit/verify | revert, verified |

### [`RFC7606-7.10-1`](#rfc7606-7.10-1)

if the CLUSTER_LIST attribute is received from an external neighbor, it SHALL be discarded using the approach of "attribute discard" (§7.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Negative attr_discard_test.go:462 (cluster_list_ebgp_reason_1, isIBGP=false) asserts AttributeDiscard + Code 10 + Reason DiscardReasonEBGPInvalid; rfc7606_test.go:979 repeats AttributeDiscard+AttrCode 10+"7.10". Positive rfc7606_test.go:1001 sends the same CLUSTER_LIST from iBGP and asserts ActionNone. Pins the eBGP-context discard of validateClusterListAttr (rfc7606.go:530). 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606DiscardEntryReasonCodes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attr_discard_test.go#L462) | unit/verify | not verified |
| negative | [`TestRFC7606ClusterListEBGPDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1119) | unit/verify | revert, verified |
| positive | [`TestRFC7606ClusterListIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1140) | unit/verify | revert, verified |

### [`RFC7606-7.10-2`](#rfc7606-7.10-2)

if received from an internal neighbor, it SHALL be considered malformed if its length is not a non-zero multiple of 4. If malformed, the UPDATE message SHALL be handled using the approach of "treat-as-withdraw". (§7.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7606ClusterListIBGPNonMultipleOf4IsMalformed, isIBGP true: lengths 4, 8 None; 0, 3, 5, 6 exact TreatAsWithdraw, AttrCode 10, '7.10', the attribute last so no cascade. Covers the zero and the multiple clauses.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606ClusterListIBGPNonMultipleOf4IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L66) | unit/verify | revert, verified |
| negative | [`TestRFC7606ClusterListIBGPInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1166) | unit/verify | not verified |
| positive | [`TestRFC7606ClusterListIBGPNonMultipleOf4IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L64) | unit/verify | revert, verified |
| positive | [`TestRFC7606ClusterListIBGPValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1141) | unit/verify | not verified |

### [`RFC7606-7.11-1`](#rfc7606-7.11-1)

If the Length of Next Hop Network Address field of the MP_REACH attribute is inconsistent with that which was expected, the attribute is considered malformed. Since the next hop precedes the NLRI field in the attribute, in this case it will not be possible to reliably locate the NLRI; thus, the "session reset" or "AFI/SAFI disable" approach MUST be used. (§7.11)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Three negatives assert the exact SessionReset + AttrCode 14 + "7.11" across families for an inconsistent next-hop length: IPv6 NH_LEN=5 (rfc7606_test.go:557), IPv4 NH_LEN=3 (:609), VPNv4 NH_LEN=4 (:660). Four positives assert ActionNone for consistent lengths (IPv6/16 :504, IPv6/32 :529, IPv4/4 :586, VPNv4/12 :634). validateMPReachNextHop (rfc7606.go:695-720) checks nhLen against the per-AFI/SAFI ValidNextHopLens table, so the reset fires for NH inconsistency specifically, not a structural cascade. Would fail if Ze weakened the action below session reset. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MPReachIPv4NextHopInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L734) | unit/verify | not verified |
| negative | [`TestRFC7606MPReachIPv6NextHopInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L682) | unit/verify | revert, verified |
| negative | [`TestRFC7606MPReachVPNv4NextHopInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L785) | unit/verify | not verified |
| positive | [`TestRFC7606MPReachIPv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L707) | unit/verify | not verified |
| positive | [`TestRFC7606MPReachIPv6NextHopDualValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L654) | unit/verify | not verified |
| positive | [`TestRFC7606MPReachIPv6NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L629) | unit/verify | revert, verified |
| positive | [`TestRFC7606MPReachVPNv4NextHopValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L759) | unit/verify | not verified |

### [`RFC7606-7.13-1`](#rfc7606-7.13-1)

In the interim, an implementation that determines (for whatever reason) that an UPDATE message contains a malformed Traffic Engineering path attribute MUST handle it using the approach of "treat-as-withdraw". (§7.13)

Audit verdict: enforced (the tests do what the requirement demands), fresh. IMPLEMENTED 2026-07-20. validateTrafficEngineeringAttr (message/rfc7606_optional_attrs.go) registers code 24 and rejects anything shorter than one RFC 5543 descriptor (36 octets: SwitchingCap+Encoding+Reserved+8x4 bandwidth). Negative TestRFC7606TrafficEngineeringTooShort pins lengths 0/1/35 to TreatAsWithdraw with AttrCode 24; positive TestRFC7606TrafficEngineeringValid pins 36/44/72 to Action None, so a validator that rejected everything would fail. Both drive ValidateUpdateRFC7606, not the validator directly. The check is deliberately minimal because 7.13 states RFC 5543 'does not detail what constitutes malformation'; over-validating would blackhole valid routes. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606TrafficEngineeringTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L56) | unit/verify | revert, verified |
| positive | [`TestRFC7606TrafficEngineeringValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L83) | unit/verify | revert, verified |

### [`RFC7606-7.14-1`](#rfc7606-7.14-1)

The Extended Community attribute SHALL be considered malformed if its length is not a non-zero multiple of 8. o An UPDATE message with a malformed Extended Community attribute SHALL be handled using the approach of "treat-as-withdraw". (§7.14)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7606ExtendedCommunityNonMultipleOf8IsMalformed: lengths 8, 16 None; 0, 5, 7, 9, 12, 15 exact TreatAsWithdraw, AttrCode 16, '7.14', attribute last. Judge break (drop the length==0 arm in validateExtCommunityAttr): red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606ExtendedCommunityNonMultipleOf8IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L39) | unit/verify | revert, verified |
| negative | [`TestRFC7606ExtendedCommunityZeroLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L340) | unit/verify | not verified |
| positive | [`TestRFC7606ExtendedCommunityNonMultipleOf8IsMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L37) | unit/verify | revert, verified |
| positive | [`TestRFC7606ExtendedCommunityValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L309) | unit/verify | not verified |

### [`RFC7606-7.14-2`](#rfc7606-7.14-2)

Note that a BGP speaker MUST NOT treat an unrecognized Extended Community Type or Sub-Type as an error. (§7.14)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Single-polarity (positive-only) argument holds: §7.14 is a MUST NOT prohibition ('MUST NOT treat an unrecognized Extended Community Type or Sub-Type as an error'), so acceptance is the only conforming observation. Positive rfc7606_test.go:247 uses valid length 8 with unrecognized Type 0x3f/Sub-Type 0xee and asserts ActionNone; length kept valid so the 7.14-1 length clause cannot mask the type question. validateExtCommunityAttr (rfc7606.go:550-560) inspects only length, never type, so introducing a type allowlist would flip this test to TreatAsWithdraw and fail it. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7606ExtendedCommunityUnrecognizedType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L369) | unit/verify | revert, verified |

### [`RFC7606-7.15-1`](#rfc7606-7.15-1)

The IPv6 Address Specific Extended Community attribute SHALL be considered malformed if its length is not a non-zero multiple of 20. o An UPDATE message with a malformed IPv6 Address Specific Extended Community attribute SHALL be handled using the approach of "treat- as-withdraw". (§7.15)

Audit verdict: enforced (the tests do what the requirement demands), fresh. IMPLEMENTED 2026-07-20. validateIPv6ExtCommunityAttr registers code 25 and applies 7.15's exact rule: malformed unless the length is a non-zero multiple of 20. Negative TestRFC7606IPv6ExtCommunityBadLength pins 0/19/21/30; positive TestRFC7606IPv6ExtCommunityValidLength pins 20/40. Zero is covered explicitly because 0 % 20 == 0 would pass a multiple-of-20 test alone. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quote is the Section 7.15 malformation rule and its handling; the tagged negative pins 0, 19, 21 and 30. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606IPv6ExtCommunityBadLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L115) | unit/verify | revert, verified |
| positive | [`TestRFC7606IPv6ExtCommunityValidLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L142) | unit/verify | revert, verified |

### [`RFC7606-7.15-2`](#rfc7606-7.15-2)

Note that a BGP speaker MUST NOT treat an unrecognized IPv6 Address Specific Extended Community Type or Sub-Type as an error. (§7.15)

Audit verdict: enforced (the tests do what the requirement demands), fresh. IMPLEMENTED 2026-07-20, and the basis CHANGED. Previously met by omission (nothing validated code 25, so nothing could error). Now met by design: validateIPv6ExtCommunityAttr takes the attribute value as `_` and tests length alone, so no Type or Sub-Type can reach a rejection. TestRFC7606IPv6ExtCommunityUnrecognizedType pins Type 0x3f / Sub-Type 0xee with a valid length 20 to Action None -- the length clause cannot fire and mask the type question. Positive-only by the same argument as 7.14-2: the rule is a prohibition, so a negative would assert the rejection the RFC forbids. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quoted sentence states the same obligation the paraphrase did, and no clause is new. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7606IPv6ExtCommunityUnrecognizedType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L172) | unit/verify | revert, verified |

### [`RFC7606-7.16-1`](#rfc7606-7.16-1)

An UPDATE message with a malformed ATTR_SET attribute SHALL be handled using the approach of "treat as withdraw". (§7.16)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-24 by an independent auditor who authored neither f9a295a7cf nor 37b21d0c46. RFC 7606 Section 7.16, New Text: "An UPDATE message with a malformed ATTR_SET attribute SHALL be handled using the approach of "treat as withdraw"." RFC 6368 Section 5 still defines malformed, including "The included attributes are malformed themselves." The only unit change since the last verdict is the new TestRFC7606AttrSetIncludedASSetKeepsRoute; the eight other units are byte-identical and their earlier judgement stands (exact TreatAsWithdraw with AttrCode 128 for malformed inner attributes, nesting cap, inner discard, MP_REACH presence, short length; exact None for conforming ATTR_SETs with 4-octet inner AS_PATH and inner iBGP attributes on eBGP). New unit, positive: an ATTR_SET whose included AS_PATH holds an AS_SET or AS_CONFED_SET, or whose included AS4_PATH holds an AS_SET, draws exact RFC7606ActionNone from ValidateUpdateRFC7606Peer under acceptASSet false and true, with a set-free top-level AS_PATH so only code 128 is judged. That input is conforming: RFC 7606 Section 7.2 and RFC 4271 Section 4.3 make AS_SET a valid segment type, and RFC 9774 Section 3 binds "reception of BGP UPDATE messages containing AS_SETs or AS_CONFED_SETs in the AS_PATH or AS4_PATH [RFC6793]." without calling a set malformed. Interop check read at source: FRR bgpd/bgp_attr.c has no ATTR_SET case, code 128 falls to "default: ret = bgp_attr_unknown(&attr_args);"; BIRD proto/bgp/attrs.c sends it to the "Unknown attribute" branch, bgp_decode_unknown. Neither inspects the included path, so keeping the route matches both. Negative: the same included AS_SET holding AS 0 (RFC 7607 Section 2 malformed) draws exact TreatAsWithdraw, AttrCode 128 and the exact description "... an included attribute is itself malformed, code (2)" under both policies, which also proves the producer's receivePolicy{acceptASSet: true} at the inner validateAttribute call (validateAttrSetDepth) keeps the structural and AS 0 checks while dropping only the set scan. The earlier finding (no test pinned the inner AS_SET reading) is closed by this unit. Discrimination records exist for both polarities of the new unit on validateAttrSetDepth. Units ran green at HEAD (go test -run TestRFC7606AttrSet, message package; TestRFC7606AttributeEnvelopeSession, reactor).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606AttrSetMalformedInnerAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attribute_envelope_test.go#L89) | unit/verify | revert, verified |
| negative | [`TestRFC7606AttrSetIncludedASSetKeepsRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L136) | unit/verify | revert, verified |
| negative | [`TestRFC7606AttrSetInnerMalformedStillWithdraws`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L79) | unit/verify | revert, verified |
| negative | [`TestRFC7606AttrSetNestingCapBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L96) | unit/verify | revert, verified |
| negative | [`TestRFC7606AttrSetInnerDiscardWithdraws`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_discard_test.go#L13) | unit/verify | revert, verified |
| negative | [`TestRFC7606AttrSetMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L207) | unit/verify | not verified |
| negative | [`TestRFC7606AttributeEnvelopeSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_attribute_envelope_test.go#L21) | unit/verify | revert, verified |
| positive | [`TestRFC7606AttrSetIncludedASSetKeepsRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L133) | unit/verify | revert, verified |
| positive | [`TestRFC7606AttrSetInnerASPathAlwaysFourOctet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L31) | unit/verify | revert, verified |
| positive | [`TestRFC7606AttrSetInnerIBGPAttributesOnEBGPSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_attrset_context_test.go#L55) | unit/verify | revert, verified |
| positive | [`TestRFC7606AttrSetValid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_optional_attrs_test.go#L252) | unit/verify | not verified |

### [`RFC7606-4-3`](#rfc7606-4-3)

the Total Attribute Length MUST be relied upon to enable the beginning of the NLRI field to be located. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: locating the NLRI from an overrunning attribute's own length instead of the Total Attribute Length. TestRFC7606NLRILocatedByTotalAttributeLength builds an UPDATE whose COMMUNITY declares 8 octets where 4 remain, confirms the validator returns TreatAsWithdraw at code 8, and fails unless SynthesizeWithdraw's Withdrawn Routes equal the two prefixes at the Total Attribute Length offset (assert.Equal nlri); the negative assert.NotEqual rejects the tail the overrun would have pointed at. SynthesizeWithdraw is SynthesizeWithdrawFamilies(body, nil), the same locator the receive path calls in session_read.go. Rejudged 2026-10-16 (independent reader) after the owner-approved multi-label withdrawal change (RFC 8277 Section 2.4, nlrisplit.LabeledWithdrawal): SynthesizeWithdraw gained an addPath bool and SynthesizeWithdrawFamilies/mpReachToUnreach an addPath predicate, which mpReachToUnreach reads only for a family nlrisplit.CarriesCompatibility names (labeled unicast, VPN). The one edit in TestRFC7606NLRILocatedByTotalAttributeLength passes false to SynthesizeWithdraw; the input is legacy IPv4 NLRI after a COMMUNITY that overruns, so the assertion that the NLRI at Total Attribute Length is what is withdrawn is unchanged. RFC 7606 Section 4: "the Total Attribute Length MUST be relied upon to enable the beginning of the NLRI field to be located." Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606NLRILocatedByTotalAttributeLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_nlri_locate_test.go#L24) | unit/verify | revert, verified |
| positive | [`TestRFC7606NLRILocatedByTotalAttributeLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_nlri_locate_test.go#L23) | unit/verify | revert, verified |

### [`RFC7606-4-2`](#rfc7606-4-2)

For all path attributes other than those specified as having an attribute length that may be zero, it SHALL be considered a syntax error for the attribute to have a length of zero. Of the path attributes considered in this specification, only AS_PATH and ATOMIC_AGGREGATE may validly have an attribute length of zero. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. ZeroLengthAttributeMalformed supplies otherwise complete valid attributes and isolates zero-length COMMUNITY, MED and LARGE_COMMUNITY, asserting exact treat-as-withdraw and each offending code; ValidUpdate and the exact systematic EBGP baseline accept the specified zero-length AS_PATH and ATOMIC_AGGREGATE exceptions; severity-floor corruption sweeps are not relied upon as semantic proof

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606ZeroLengthAttributeMalformed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L278) | unit/verify | not verified |
| positive | [`TestRFC7606SystematicLengthCorruption`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1637) | unit/verify | revert, verified |
| positive | [`TestRFC7606ValidUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L194) | unit/verify | not verified |

### [`RFC7606-3.g-2`](#rfc7606-3.g-2)

If any other attribute (whether recognized or unrecognized) appears more than once in an UPDATE message, then all the occurrences of the attribute other than the first one SHALL be discarded and the UPDATE message will continue to be processed. (§3.g)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-09 after 981f9c0fe4 tagged a RIB inject unit, against RFC 7606 Section 3.g: "If any other attribute (whether recognized or unrecognized) appears more than once in an UPDATE message, then all the occurrences of the attribute other than the first one SHALL be discarded and the UPDATE message will continue to be processed." The four previously judged units are unchanged since the last stamp (only the file header of rfc7606_structural_test.go moved, rfc/ to standards/rfc/), so their reading stands: the recognized case by the first-wins and first-occurrence-validated pair, the unrecognized case by TestRFC7606UnrecognizedDuplicateAttributeLaterOccurrenceDiscarded (0xF0 twice, DuplicateRanges exactly the later occurrence, StripAttrRanges leaving mandatory+first byte for byte), applied by the reactor. New negative TestInjectDuplicateAttributeKeepsFirst injects MULTI_EXIT_DISC 100 then 200 (flags 0x80, total length 28 correct, no other fault) and asserts 10.0.0.0/24 stored (continues to be processed), the first MED 80 04 04 00 00 00 64 present and the second ...c8 absent in the stored wire form, and the caller's buffer unchanged: keep-last, keep-both and the old path where storage refused the duplicate code and stored no route all go red. It covers the recognized case on the BMP inject path; the unrecognized case on that path runs the same DuplicateRanges strip (repairInjectedAttrs) and is proven at the message layer only. Record: red when repairInjectedAttrs skips the duplicate strip. Source re-judgment only; no test or gate run claimed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606UnrecognizedDuplicateAttributeLaterOccurrenceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L91) | unit/verify | revert, verified |
| negative | [`TestRFC7606DuplicateAttributeFirstOccurrenceIsValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L568) | unit/verify | not verified |
| negative | [`TestInjectDuplicateAttributeKeepsFirst`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7606_rib_inject_test.go#L177) | unit/verify | mutant, verified |
| positive | [`TestRFC7606UnrecognizedDuplicateAttributeLaterOccurrenceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_clause_test.go#L89) | unit/verify | revert, verified |
| positive | [`TestRFC7606DuplicateAttributeFirstOccurrenceWins`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L547) | unit/verify | not verified |

### [`RFC7606-8-1`](#rfc7606-8-1)

A document that specifies a new BGP attribute MUST provide specifics regarding what constitutes an error for that attribute and how that error is to be handled. (§8)

Audit verdict: not-applicable (the requirement has no reachable code path in Ze), fresh. Independent re-judgment (2026-11-22) against rfc/full/rfc7606.txt Section 8, rfc/short/rfc7606.md, and rfc/extraction/rfc7606.json (site 8:1). The row's verbatim text, [MUST] level, Ze roles ('BGP speaker'), and {not-applicable} annotation accurately reflect a document-author obligation. Replaces the 2026-10-30 unimplemented placeholder recorded when the gate lacked document-author {not-applicable} evidence support; per-attribute runtime error handling belongs to Section 7 and each attribute's own RFC, not Section 8's specification-author directive. No tests tag RFC7606-8-1.

No test carries RFC7606-8-1, so there is no linked test.

### [`RFC7606-6-1`](#rfc7606-6-1)

Because of these potential issues, a BGP speaker must provide debugging facilities to permit issues caused by a malformed attribute to be diagnosed. At a minimum, such facilities must include logging an error listing the NLRI involved and containing the entire malformed UPDATE message when such an attribute is detected. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent HEAD re-judgment against RFC 7606 Section 6: "Because of these potential issues, a BGP speaker must provide debugging facilities to permit issues caused by a malformed attribute to be diagnosed. At a minimum, such facilities must include logging an error listing the NLRI involved and containing the entire malformed UPDATE message when such an attribute is detected." Read all six tagged unit bindings (TestRFC7606DiagnosticWireAndMPNLRI positive and negative, TestRFC7606DiagnosticsListNLRIAndUpdate, TestRFC7606DiagnosticsCoverSessionReset, TestRFC7606DiagnosticsSilentWhenDebugDisabled, TestRFC7606DiagnosticsCostsNothingWhenDisabled) and producers rfc7606Diagnostics/rfc7606DiagnosticsWithWire/mpDiagnosticNLRI. Positive tests drive both ordinary and coalesced readers across standard and extended frames, legacy IPv4, MP IPv4, MP IPv6, typed EVPN NLRI, first-AS (NEW and OLD/AS4_PATH), after in-place discard (confirming pre-rewrite received bytes), late empty-MP reset, late tunnel-encap errors, and structural session reset, asserting exact header-inclusive update-wire-hex and exact NLRI lists. Negative tests verify zero diagnostic records for conforming adjacent UPDATEs, silence when debug is disabled, and zero allocations via the Enabled() guard. The only change since the prior audit was adding the leading *Session parameter to SetMessageCallback in rfc7606_receive_boundary_test.go; all inputs and assertions are unchanged. Source re-judgment only; no test or gate run claimed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606DiagnosticWireAndMPNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L204) | unit/verify | revert, verified |
| negative | [`TestRFC7606DiagnosticsCostsNothingWhenDisabled`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diag_cost_test.go#L26) | unit/verify | not verified |
| negative | [`TestRFC7606DiagnosticsSilentWhenDebugDisabled`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diagnostics_test.go#L89) | unit/verify | revert, verified |
| positive | [`TestRFC7606DiagnosticWireAndMPNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L203) | unit/verify | revert, verified |
| positive | [`TestRFC7606DiagnosticsCoverSessionReset`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diagnostics_test.go#L107) | unit/verify | revert, verified |
| positive | [`TestRFC7606DiagnosticsListNLRIAndUpdate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_diagnostics_test.go#L64) | unit/verify | revert, verified |

### [`RFC7606-3.a-1`](#rfc7606-3.a-1)

An error detected while processing the UPDATE message for which a session reset is specified MUST be indicated by sending the NOTIFICATION message with the Error Code UPDATE Message Error. (§3.a)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit at HEAD against RFC 7606 Section 3 (a) New Text: "An error detected while processing the UPDATE message for which a session reset is specified MUST be indicated by sending the NOTIFICATION message with the Error Code UPDATE Message Error." Since the prior audit, test/plugin/rfc7606-reset.ci migrated from plugin/attach syntax to bus { endpoint ... } (065e6e2d16) with no change to its wire input (MP_REACH_NLRI length 2) or byte-exact NOTIFICATION assertion (code 3 UPDATE Message Error, subcode 9 Optional Attribute Error, Data = full MP_REACH attribute). TestSessionRFC7606ValidUpdateSendsNoNotification (positive) and TestEnforceRFC7606_ShortBody (negative) continue to enforce both polarities. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEnforceRFC7606_ShortBody`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L153) | unit/verify | not verified |
| negative | [`rfc7606-reset.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-reset.ci#L9) | functional/verify | revert, verified |
| positive | [`TestSessionRFC7606ValidUpdateSendsNoNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_session_structural_test.go#L218) | unit/verify | not verified |

### [`RFC7606-2-5`](#rfc7606-2-5)

thus causing them to be removed from the Adj-RIB-In according to the procedures of [RFC4271]. (§2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/plugins/adj_rib_in/rfc7606_rib_test.go::TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute, internal/component/bgp/plugins/adj_rib_in/rfc7606_rib_test.go::TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute#2 moved. Independent re-judgment against RFC 7606 Section 2 ('thus causing them to be removed from the Adj-RIB-In according to the procedures of [RFC4271].'). Read standards/rfc/full/rfc7606.txt Section 2, standards/rfc/short/rfc7606.md, TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute (positive and negative tags), and producers. installStructuredNLRIsWithFilter (plugins/adj_rib_in/rib.go) only replaced time.Now() with r.now() on the RPKI pending branch; handleReceivedStructured added an early return for rib-to-disable peers that store no routes in ribIn. SynthesizeWithdraw, installStructuredNLRIs, removeStructuredNLRIs, removeReceivedLocked, and the tagged test are unchanged and still prove valid UPDATE installation (Len==1) followed by malformed-ORIGIN SynthesizeWithdraw removal (Len==0).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/adj_rib_in/rfc7606_rib_test.go#L306) | unit/verify | mutant, verified |
| positive | [`TestAdjRIBInRFC7606TreatAsWithdrawRemovesRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/adj_rib_in/rfc7606_rib_test.go#L305) | unit/verify | mutant, verified |

### [`RFC7606-5.3-1`](#rfc7606-5.3-1)

The NLRI field or Withdrawn Routes field SHALL be considered "syntactically incorrect" if either of the following are true: o The length of any of the included NLRI is greater than 32. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Negative session_validate_test.go:107 (TestEnforceRFC7606_InvalidTrailingNLRI) runs the production path enforceRFC7606 -> ValidateNLRISyntax(nlri,false) on a trailing /33; asserts require.Error + require.Equal(SessionReset). Valid ORIGIN/AS_PATH/NEXT_HOP filler isolates it, and removing the >32 check (rfc7606.go:857) would let the /33 parse cleanly (5 bytes fit) -> ActionNone -> test fails. Positive structural_test.go:55 accepts /32; direct unit negative rfc7606_test.go:736 reinforces. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quote is the lead-in plus its first bullet ("The length of any of the included NLRI is greater than 32."). Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606NLRIPrefixLengthTooLongIPv4`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L854) | unit/verify | revert, verified |
| negative | [`TestEnforceRFC7606_InvalidTrailingNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L201) | unit/verify | not verified |
| positive | [`TestRFC7606NLRIMaxPrefixLengthAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L54) | unit/verify | revert, verified |

### [`RFC7606-5.3-2`](#rfc7606-5.3-2)

When parsing NLRI contained in the field, the length of the last NLRI found exceeds the amount of unconsumed data remaining in the field. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12 (independent auditor). SHIFTED by 4e731b2d96 (owner-approved lint-only reactor test edits). The tagged unit is byte-identical (gate-verified); the file-level changes are comment punctuation, slices.Concat over the same bytes, joined appends, strings.SplitSeq, newDefaultOriginatePeer taking its fixed addresses from constants with the same values, and registerTypeLenRecognizer losing a lo every caller passed as 1, none of which changes what a helper this unit calls produces. Verdict stands. NLRILastPrefixExactlyFitsAccepted provides the exact-boundary positive; InvalidWithdrawnNLRI uses a legal /24 with only two prefix octets, isolating the last-prefix overrun from the greater-than-32 rule and requiring session reset; CoalescedMalformedNLRIBoundaries additionally checks original physical-message boundaries with and without ADD-PATH and Extended Message so adjoining messages cannot repair a truncated NLRI

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606CoalescedMalformedNLRIBoundaries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L120) | unit/verify | revert, verified |
| negative | [`TestEnforceRFC7606_InvalidWithdrawnNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_validate_test.go#L175) | unit/verify | not verified |
| positive | [`TestRFC7606NLRILastPrefixExactlyFitsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L75) | unit/verify | not verified |
| positive | [`TestRFC7606CoalescedMalformedNLRIBoundaries`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7606_receive_boundary_test.go#L119) | unit/verify | revert, verified |

### [`RFC7606-5.3-3`](#rfc7606-5.3-3)

Similarly, the MP_REACH_NLRI or MP_UNREACH_NLRI attribute of an update SHALL be considered to be incorrect if any of the following are true: o The length of any of the included NLRI is inconsistent with the given AFI/SAFI (for example, if an IPv4 NLRI has a length greater than 32 or an IPv6 NLRI has a length greater than 128). (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-23 (independent auditor, after a59427f8c0). RFC 7606 Section 5.3: "Similarly, the MP_REACH_NLRI or MP_UNREACH_NLRI attribute of an update SHALL be considered to be incorrect if any of the following are true: o The length of any of the included NLRI is inconsistent with the given AFI/SAFI (for example, if an IPv4 NLRI has a length greater than 32 or an IPv6 NLRI has a length greater than 128)." The only change to a tagged unit is a comment in TestRFC7606MPNLRILengthConsistentWithAFIAccepted renaming validateMPReachAttr to validateMPNLRIField, which is the current producer (rfc7606.go validateMPNLRIField -> validateMPNLRISyntax -> ValidateNLRISyntaxAddPath). Body unchanged: IPv6 /64 and /128 return nil from ValidateNLRISyntax. The production-path pair is unchanged: TestRFC7606NLRIPrefixLengthTooLongIPv6 (IPv6 MP_REACH prefixLen 129 through ValidateUpdateRFC7606, exact SessionReset) and TestRFC7606MPReachWellFormedAccepted; that reset now also carries the 3/9 NOTIFICATION with the attribute, which this row does not assert and does not need. All three ran green. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606NLRIPrefixLengthTooLongIPv6`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L907) | unit/verify | revert, verified |
| positive | [`TestRFC7606MPNLRILengthConsistentWithAFIAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L97) | unit/verify | revert, verified |
| positive | [`TestRFC7606MPReachWellFormedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L290) | unit/verify | not verified |

### [`RFC7606-5.3-4`](#rfc7606-5.3-4)

When parsing NLRI contained in the attribute, the length of the last NLRI found exceeds the amount of unconsumed data remaining in the attribute. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-24 (independent auditor, authored none of 9c3697d0d1 or 439a413ffd). RFC 7606 Section 5.3: "When parsing NLRI contained in the attribute, the length of the last NLRI found exceeds the amount of unconsumed data remaining in the attribute." 439a413ffd replaced the negative's require.Contains("overrun") with require.Equal on the exact description "RFC 7606 Section 5.3/3(j): NLRI overrun (need 16 bytes, have 2)" plus require.Equal AttrCode 14. Re-read the unit: IPv6 MP_REACH with a valid 16-octet next hop and a /128 NLRI with 2 octets left; the description is produced only by the NLRI overrun guard in ValidateNLRISyntaxAddPath (rfc7606.go), so a next-hop or ADD-PATH identifier overrun can no longer pass in its place, and the action is exact SessionReset (Section 3(j)). The previous finding is closed. Positives TestRFC7606MPReachWellFormedAccepted and TestRFC7606MPReachNLRIConsistentWithAFISAFIAccepted (last NLRI needs exactly the one remaining octet) unchanged and assert exact ActionNone. Discrimination record observed red under the overrun-guard mutant. Units ran green at HEAD.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MPReachNLRIOverrunsAttribute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L225) | unit/verify | mutant, verified |
| positive | [`TestRFC7606MPReachNLRIConsistentWithAFISAFIAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L128) | unit/verify | revert, verified |
| positive | [`TestRFC7606MPReachWellFormedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L291) | unit/verify | not verified |

### [`RFC7606-5.3-5`](#rfc7606-5.3-5)

The attribute flags of the attribute are inconsistent with those specified in [RFC4760]. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. validateAttributeFlags now checks MP_REACH/MP_UNREACH flags per RFC 4760 (optional, non-transitive) and returns SessionReset. Negative (TestRFC7606MPReachFlagsInconsistentWithRFC4760) uses a valid next hop and NLRI with flags 0x40; flipping to 0x80 yields None, proving isolation; asserts 'RFC 4760'. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The quote is the flags bullet alone; the paraphrase's NOTE about Section 3.j routing is gone from the line, and the units still assert SessionReset. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MPReachFlagsInconsistentWithRFC4760`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L262) | unit/verify | revert, verified |
| positive | [`TestRFC7606MPReachWellFormedAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_withdraw_test.go#L292) | unit/verify | revert, verified |

### [`RFC7606-5.3-6`](#rfc7606-5.3-6)

The length of the MP_UNREACH_NLRI attribute is less than 3, or the length of the MP_REACH_NLRI attribute is less than 5. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit at HEAD against RFC 7606 Section 5.3: "The length of the MP_UNREACH_NLRI attribute is less than 3, or the length of the MP_REACH_NLRI attribute is less than 5." test/plugin/rfc7606-reset.ci migrated to bus { endpoint ... } (065e6e2d16) with identical MP_REACH length 2 input and exact 3/9 NOTIFICATION assertion. Both boundary clauses retain exact positive and negative proof via TestRFC7606MPReachLengthFourIsIncorrect (length 4 < 5), TestRFC7606MPUnreachTooShort (length 2 < 3), and TestRFC7606MPMinimumLengthsAccepted (MP_REACH 5, MP_UNREACH 3). Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606MPReachLengthFourIsIncorrect`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_minimum_length_test.go#L9) | unit/verify | not verified |
| negative | [`TestRFC7606MPUnreachTooShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_test.go#L1426) | unit/verify | revert, verified |
| negative | [`rfc7606-reset.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/rfc7606-reset.ci#L8) | functional/verify | revert, verified |
| positive | [`TestRFC7606MPMinimumLengthsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L159) | unit/verify | not verified |

### [`RFC7606-2-6`](#rfc7606-2-6)

They are as follows (listed in order, from the one with the "strongest" action to the one with the "weakest" action): (§2, §3.h)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7606StrongestActionWins (rfc7606_structural_test.go:324) has two require.Equal cases: ATOMIC_AGG(discard)+COMMUNITY(TAW) => TreatAsWithdraw AttrCode 8, and COMMUNITY(TAW)+MP_REACH IPv6 5-byte-NH => SessionReset AttrCode 14. Positive TestRFC7606EqualStrengthErrorsDoNotEscalate (:378) requires two discard errors to yield EXACTLY AttributeDiscard (both DiscardEntries present), which only require.Equal can enforce against escalation. Buffers isolate the intended errors with controlled ordering. 2026-09-26 RE-AUDIT, stale-requirement: the checklist line was rewritten to a verbatim span of rfc/full/rfc7606.txt (spec-rfc-requirement-verbatim-quote). The tagged units are byte-identical to the last judgement, so its reading of them stands; this pass compared the new sentence clause by clause against what those units assert. The row now quotes the Section 2 ordering sentence ("listed in order, from the one with the strongest action to the one with the weakest"). Ze implements three of the four approaches (RFC7606Action: AttributeDiscard, TreatAsWithdraw, SessionReset; AFI/SAFI disable is the MAY of RFC7606-2-4 that ze does not take), and the tagged units pin discard < treat-as-withdraw < session reset with require.Equal, so the order among the approaches ze can select is proven. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7606StrongestActionWins`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L321) | unit/verify | revert, verified |
| positive | [`TestRFC7606EqualStrengthErrorsDoNotEscalate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc7606_structural_test.go#L375) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7606.txt |
| Source fingerprint | a291720189c2ff63 |
| Record | standards/rfc/extraction/rfc7606.json |
| Mapped sentences | 52 |
| Declined as scope | 5 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 3 | reviewed | not stated |
| `3` | not stated | 15 | reviewed | not stated |
| `4` | not stated | 2 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 3 | reviewed | not stated |
| `5.2` | not stated | 1 | reviewed | not stated |
| `5.3` | not stated | 2 | reviewed | not stated |
| `5.4` | not stated | 1 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 1 | reviewed | not stated |
| `7.2` | not stated | 1 | reviewed | not stated |
| `7.3` | not stated | 1 | reviewed | not stated |
| `7.4` | not stated | 1 | reviewed | not stated |
| `7.5` | not stated | 3 | reviewed | not stated |
| `7.6` | not stated | 2 | reviewed | not stated |
| `7.7` | not stated | 2 | reviewed | not stated |
| `7.8` | not stated | 2 | reviewed | not stated |
| `7.9` | not stated | 3 | reviewed | not stated |
| `7.10` | not stated | 2 | reviewed | not stated |
| `7.11` | not stated | 1 | reviewed | not stated |
| `7.12` | not stated | 0 | reviewed | not stated |
| `7.13` | not stated | 1 | reviewed | not stated |
| `7.14` | not stated | 3 | reviewed | not stated |
| `7.15` | not stated | 3 | reviewed | not stated |
| `7.16` | not stated | 3 | reviewed | not stated |
| `8` | not stated | 1 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `3:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Old Text quotation: RFC 7606 Section 3.a prints the superseded RFC 4271 Section 6.3 wording under an explicit 'Old Text:' heading in order to REPLACE it. The obligation in force is the 'New Text' block, mapped at site 3:2. | All errors detected while processing the UPDATE message MUST be indicated by sending the NOTIFICATION message with the Error Code UPDATE Message Error. |
| `3:4` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Old Text quotation: RFC 7606 Section 3.c prints the superseded RFC 4271 Section 6.3 wording under an explicit 'Old Text:' heading in order to REPLACE it. The obligation in force is the 'New Text' block, mapped at site 3:6. | If any recognized attribute has Attribute Flags that conflict with the Attribute Type Code, then the Error Subcode MUST be set to Attribute Flags Error. |
| `3:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Old Text quotation: RFC 7606 Section 3.c prints the superseded RFC 4271 Section 6.3 wording under an explicit 'Old Text:' heading in order to REPLACE it. The obligation in force is the 'New Text' block, mapped at site 3:6. This sentence is the second half of the same Old Text block; the New Text drops the Data-field mandate along with the Attribute Flags Error subcode. | The Data field MUST contain the erroneous attribute (type, length, and value). |
| `7.16:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Old Text quotation: RFC 7606 Section 7.16 prints the superseded RFC 6368 Section 5 wording under an explicit 'Old Text:' heading in order to REPLACE it. The obligation in force is the 'New Text' block, mapped at site 7.16:3. | An UPDATE message with a malformed ATTR_SET attribute SHALL be handled as follows. |
| `7.16:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Old Text quotation: RFC 7606 Section 7.16 prints the superseded RFC 6368 Section 5 wording under an explicit 'Old Text:' heading in order to REPLACE it. The obligation in force is the 'New Text' block, mapped at site 7.16:3. The New Text replaces the Partial/Neighbor-Complete split with one unconditional treat-as-withdraw, so the RFC 4271 Optional Attribute Error branch no longer exists. | Otherwise (i.e., Partial flag is clear or Neighbor-Complete is set), the procedures of the BGP-4 base specification [RFC4271] MUST be followed with respect to an Optional Attribute Error. |

## Superseded

No document obsoletes RFC 7606, so its obligations are stated where they were written.
