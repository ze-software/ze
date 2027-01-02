# RFC 9494 - Long-Lived Graceful Restart for BGP

Long-Lived Graceful Restart. Every requirement listed for RFC 9494, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 23 | of 25 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 25 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 25 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 25 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 160 | 160 of 162 tests linked to requirements, 2 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 2 | of 25 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 25 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 25 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 25 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 25 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 25 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 25 | of 36 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 25 mandatory requirements: they add up to 25. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | Long-Lived Graceful Restart |
| Automatic checks | Included |
| Requirements | 36 |
| Mandatory requirements (MUST level) | 25 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 2 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 162 |
| Tests linked to requirements | 162 |
| Recorded audit verdicts | 21 |
| Fault test records | 160 |
| Summary | `standards/rfc/short/rfc9494.md` |
| Requirement table | `standards/rfc/requirements/rfc9494.md` |
| RFC text | `standards/rfc/full/rfc9494.txt` |

## Automatic checks

Included in automatic checks: Long-Lived Graceful Restart for BGP (RFC 9494), both speaker roles. Open: no RFC 6368 PE-CE handling (RFC9494-4.7.2-1, RFC9494-4.7.2-2).

## Published support status

**Area:** Long-Lived Graceful Restart

**Test verification:** 23 of 25 MUST proven

**Evidence:** functional 3, unit 20

**Unmet:** RFC9494-4.7.2-1, RFC9494-4.7.2-2


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 23 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 2 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **25** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (23):** [`RFC9494-3.1-1`](#rfc9494-3.1-1), [`RFC9494-4.1-1`](#rfc9494-4.1-1), [`RFC9494-3.1-2`](#rfc9494-3.1-2), [`RFC9494-4-1`](#rfc9494-4-1), [`RFC9494-4.2-1`](#rfc9494-4.2-1), [`RFC9494-4.2-2`](#rfc9494-4.2-2), [`RFC9494-4.2-3`](#rfc9494-4.2-3), [`RFC9494-4.2-4`](#rfc9494-4.2-4), [`RFC9494-4.2-5`](#rfc9494-4.2-5), [`RFC9494-4.2-6`](#rfc9494-4.2-6), [`RFC9494-4.2-7`](#rfc9494-4.2-7), [`RFC9494-4.2-8`](#rfc9494-4.2-8), [`RFC9494-4.2-9`](#rfc9494-4.2-9), [`RFC9494-4.3-1`](#rfc9494-4.3-1), [`RFC9494-4.3-2`](#rfc9494-4.3-2), [`RFC9494-4.4-1`](#rfc9494-4.4-1), [`RFC9494-4.5-1`](#rfc9494-4.5-1), [`RFC9494-4.6-1`](#rfc9494-4.6-1), [`RFC9494-4.6-2`](#rfc9494-4.6-2), [`RFC9494-4.6-3`](#rfc9494-4.6-3), [`RFC9494-5-1`](#rfc9494-5-1), [`RFC9494-5-2`](#rfc9494-5-2), [`RFC9494-4.2-10`](#rfc9494-4.2-10)

**Annotated (including scoped evidence) (2):** [`RFC9494-4.7.2-1`](#rfc9494-4.7.2-1), [`RFC9494-4.7.2-2`](#rfc9494-4.7.2-2)

## Figures

- **MUST bar**: Ze verified 23, Not built 2
- **Overview bar**: Ze MUST verified 23, SHOULD verified 3, Not assessed 8, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 25 |
| MUST rows kept (the MUST bar) | 25 |
| Ze verified | 23 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 2 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 11 |
| SHOULD verified | 3 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 8 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc9494.json](../../../../../data/rfc/rfc9494.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC9494-3.1-1` | If the LLGR capability is advertised, the Graceful Restart capability [RFC4724] MUST also be advertised; see Section 4.1. (§3.1, §4.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC9494_LLGRCapDeclaredWithGRCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L29). **negative:** `unit/verify` [`TestRFC9494_NoLLGRCapWithoutGRContainer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L53) |
| `RFC9494-4.1-1` | If it is not so advertised, the LLGR Capability MUST be disregarded. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestHandleStructuredOpenLLGRNoGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L610). **negative:** `unit/verify` [`TestHandleStructuredOpenGRPlusLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L689) |
| `RFC9494-3.1-2` | The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC9494OpenFlagsOctetHasNoReservedBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_open_flags_octet_test.go#L29). **positive:** `unit/verify` [`TestRFC9494_FlagsReservedBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L72). **positive:** `unit/verify` [`TestRFC9494_FlagsReservedBitsZeroUnderForwardingAlways`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L97). **negative:** `unit/verify` [`TestRFC9494_FlagsReservedBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L121) |
| `RFC9494-4-1` | If a BGP speaker is configured to support the procedures of this document, it MUST use BGP Capabilities Advertisement [RFC5492] to advertise the Long-Lived Graceful Restart Capability. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestExtractLLGRCapabilities_Basic`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L680). **negative:** `unit/verify` [`TestExtractLLGRCapabilities_NoLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L707) |
| `RFC9494-4.2-1` | After the session goes down, and before the session is re- established, the stale routes for an AFI/SAFI MUST be retained. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestLLGROmittedGRFamilyReadvertisementDoesNotDelaySiblingExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L211). **positive:** `unit/verify` [`TestLLGROmittedGRFamilyRetainsRealRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L27). **positive:** `unit/verify` [`TestLLGROmittedGRFamilyTimerSurvivesConventionalEntry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L110). **positive:** `unit/verify` [`TestLLSTTimerExpiry_LastFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L708). **positive:** `unit/verify` [`TestRFC9494DelayedDownPreservesLLSTDeadlines`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L180). **positive:** `unit/verify` [`TestRFC9494RestartTimeThenLongLivedStaleTime`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L137). **positive:** `unit/verify` [`TestRFC9494ZeroRestartTimeRetainsThroughTheLLGRPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L67). **negative:** `unit/verify` [`TestLLGROmittedGRFamilyWithoutLLSTIsRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L164). **negative:** `unit/verify` [`TestOnTimerExpired_WithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L606). **negative:** `unit/verify` [`TestRFC9494BothTimesZeroRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L101) |
| `RFC9494-4.2-2` | * For each AFI/SAFI for which it has received a nonzero Long-Lived Stale Time, the helper router MUST start a timer for that Long- Lived Stale Time. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestLLGROmittedGRFamilyReadvertisementDoesNotDelaySiblingExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L212). **positive:** `unit/verify` [`TestLLGROmittedGRFamilyRetainsRealRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L28). **positive:** `unit/verify` [`TestLLGROmittedGRFamilyTimerSurvivesConventionalEntry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L111). **positive:** `unit/verify` [`TestOnTimerExpired_WithLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L571). **positive:** `unit/verify` [`TestRFC9494RestartTimeThenLongLivedStaleTime`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L138). **negative:** `unit/verify` [`TestLLGROmittedGRFamilyWithoutLLSTIsRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L165). **negative:** `unit/verify` [`TestOnSessionDown_ZeroGR_ZeroLLST`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L770). **negative:** `unit/verify` [`TestRFC9494BothTimesZeroRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L102) |
| `RFC9494-4.2-3` | If the timer for the Long-Lived Stale Time for a given AFI/SAFI expires before the session is re-established, the helper MUST delete all stale routes of that AFI/SAFI from the neighbor that it is retaining. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestLLGRExpiryBeforeOutputJoin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_expiry_test.go#L27). **positive:** `unit/verify` [`TestLLSTTimerExpiry_SingleFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L664). **positive:** `unit/verify` [`TestRFC9494ConsecutiveRestartExpiryDeletesEveryConnectionsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L176). **positive:** `unit/verify` [`TestRFC9494DelayedDownPreservesLLSTDeadlines`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L181). **positive:** `unit/verify` [`TestRFC9494LLSTExpiryDeletesTheFamilysStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L207). **negative:** `unit/verify` [`TestRFC9494ConsecutiveRestartExpiryDeletesEveryConnectionsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L177). **negative:** `unit/verify` [`TestRFC9494DelayedDownPreservesLLSTDeadlines`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L182) |
| `RFC9494-4.2-4` | * The helper router MUST attach the LLGR_STALE community to the stale routes being retained. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestAttachCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_rib_gr_test.go#L639). **positive:** `unit/verify` [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L34). **positive:** `unit/verify` [`TestRFC9494ConsecutiveRestartMarksTheLaterConnectionsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L153). **positive:** `unit/verify` [`TestRFC9494ReconnectDuringLLGREntryStillAttachesLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_entry_test.go#L109). **positive:** `unit/verify` [`TestRFC9494ZeroRestartTimeRetainsThroughTheLLGRPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L68). **negative:** `unit/verify` [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L35). **negative:** `unit/verify` [`TestRFC9494ReconnectDuringLLGREntryLeavesTheNewConnectionsRouteFresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_entry_test.go#L152). **negative:** `unit/verify` [`TestRFC9494_FreshRoutesDoNotGetLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L33) |
| `RFC9494-4.2-5` | * If any of the routes from the peer have been marked with the NO_LLGR community, either as sent by the peer or as the result of a configured policy, they MUST NOT be retained and MUST be removed as per the normal operation of [RFC4271]. (§4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestDeleteWithCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_rib_gr_test.go#L676). **positive:** `unit/verify` [`TestRFC9494NoLLGRSweepWithdrawsTheBestPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_no_llgr_withdraw_test.go#L80). **positive:** `unit/verify` [`TestRFC9494ReconnectDuringLLGREntryStillRemovesNoLLGRRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_entry_test.go#L132). **positive:** `unit/verify` [`TestRFC9494ZeroRestartTimeRetainsThroughTheLLGRPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L69). **negative:** `unit/verify` [`TestRFC9494SweepKeepsTheBestPathWithoutNoLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_no_llgr_withdraw_test.go#L100). **negative:** `unit/verify` [`TestRFC9494_StaleRouteWithoutNoLLGRRetained`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L62). **positive:** `functional/verify` [`llgr-import-no-llgr.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-import-no-llgr.ci#L6). **negative:** `functional/verify` [`llgr-import-no-llgr.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-import-no-llgr.ci#L7) |
| `RFC9494-4.2-6` | * The helper router MUST perform the procedures listed in Section 4.3. (§4.2, §4.3) | MUST | 4.2 | **positive:** `unit/verify` [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L150). **positive:** `unit/verify` [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L159). **positive:** `unit/verify` [`TestRFC9494_LLGRStaleRouteIsLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L136). **negative:** `unit/verify` [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L151). **negative:** `unit/verify` [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L160). **negative:** `unit/verify` [`TestRFC9494_RouteWithoutLLGRStaleNotLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L174). **positive:** `functional/verify` [`llgr-stale-kept-under-send-none.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-kept-under-send-none.ci#L19). **negative:** `functional/verify` [`llgr-stale-kept-under-send-none.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-kept-under-send-none.ci#L20) |
| `RFC9494-4.2-7` | However, in the case of consecutive restarts, the previously marked stale routes MUST NOT be deleted before the timer for the Long-Lived Stale Time expires. (§4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestRFC9494ConsecutiveRestartKeepsTheEarlierConnectionsStaleRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L130). **positive:** `unit/verify` [`TestRFC9494ConsecutiveRestartPreservesLLGRStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L32). **negative:** `unit/verify` [`TestRFC9494ConsecutiveRestartPreservesLLGRStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L36) |
| `RFC9494-4.2-8` | Similar to [RFC4724], once the LLGR Period begins, the Helper MUST immediately remove all the stale routes from the peer that it is retaining for that address family if any of the following occur: * the F bit for a specific address family is not set in the newly received LLGR Capability, or * a specific address family is not included in the newly received LLGR Capability, or * the LLGR and accompanying GR Capability are not received in the re-established session at all. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestOnSessionReestablished_DuringLLGR_NoCaps`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L849). **positive:** `unit/verify` [`TestOnSessionReestablished_FamilyAbsentFromLLGRPurges`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L65). **positive:** `unit/verify` [`TestOnSessionReestablished_LLGRFBitClearPurges`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L40). **positive:** `unit/verify` [`TestOnSessionReestablished_NoLLGRCapPurgesLLGRPeriodFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L93). **positive:** `unit/verify` [`TestRFC9494ReconnectInLongLivedPeriodRemovesRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_rib_test.go#L74). **negative:** `unit/verify` [`TestOnSessionReestablished_BothFBitsSetKeepsLLGRPeriodFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L133). **negative:** `unit/verify` [`TestOnSessionReestablished_DuringLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L798). **negative:** `unit/verify` [`TestOnSessionReestablished_GRPeriodFamilyIgnoresLLGRBullets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L156). **negative:** `unit/verify` [`TestRFC9494ReconnectInLongLivedPeriodKeepsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_rib_test.go#L111) |
| `RFC9494-4.2-9` | If a Long-Lived Stale Time timer is running for routes with a given AFI/SAFI received from a peer, it MUST NOT be updated (other than by manual operator intervention) until the peer has established and synchronized a new session. (§4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestRFC9494LLSTTimerNotUpdatedUntilSynchronized`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L157). **negative:** `unit/verify` [`TestRFC9494LLSTTimerNotUpdatedUntilSynchronized`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L160) |
| `RFC9494-4.3-1` | A BGP speaker that has advertised the Long-Lived Graceful Restart Capability to a neighbor MUST perform the following upon receiving a route from that neighbor with the LLGR_STALE community or upon attaching the LLGR_STALE community itself per Section 4.2: * Treat the route as the least preferred in route selection (see below). (§4.3, §4.4) | MUST | 4.3 | **positive:** `unit/verify` [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L149). **positive:** `unit/verify` [`TestComparePair_LLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L821). **positive:** `unit/verify` [`TestLLGRIngressFilter_MarksReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_ingress_test.go#L72). **positive:** `unit/verify` [`TestRFC9494LLGRStaleLosesEveryLaterTieBreak`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_least_preferred_test.go#L37). **positive:** `unit/verify` [`TestRFC9494NegotiateWithKeysOnAdvertisedLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_trigger_test.go#L46). **positive:** `unit/verify` [`TestRFC9494ReceivedEventCarriesIngressStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_ingress_meta_test.go#L101). **positive:** `unit/verify` [`TestRFC9494ReceivedLLGRStaleIsLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_received_stale_test.go#L125). **positive:** `unit/verify` [`TestRFC9494SelfAttachedLLGRStaleIsLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_self_attach_test.go#L95). **negative:** `unit/verify` [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L148). **negative:** `unit/verify` [`TestComparePair_GRStaleCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L857). **negative:** `unit/verify` [`TestLLGRIngressFilter_NoLLGRSentLeavesFresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_ingress_test.go#L91). **negative:** `unit/verify` [`TestRFC9494NegotiateWithKeysOnAdvertisedLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_trigger_test.go#L48). **negative:** `unit/verify` [`TestRFC9494ReceivedEventNoLLGRSessionStaysFresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_ingress_meta_test.go#L117). **negative:** `unit/verify` [`TestRFC9494ReceivedLLGRStaleFromNonLLGRNeighborCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_received_stale_test.go#L198). **negative:** `unit/verify` [`TestRFC9494ReceivedOtherCommunityCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_received_stale_test.go#L146). **negative:** `unit/verify` [`TestRFC9494SelfAttachSkipsRouteLearnedAfterLoss`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_self_attach_test.go#L114). **positive:** `functional/verify` [`llgr-stale-received-depreferenced.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-received-depreferenced.ci#L10). **negative:** `functional/verify` [`llgr-stale-received-depreferenced.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-received-depreferenced.ci#L11) |
| `RFC9494-4.3-2` | The LLGR_STALE community MUST NOT be removed when the route is further advertised (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestCommunityHandler_PreservedFromRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L115). **positive:** `unit/verify` [`TestEgressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L188). **positive:** `unit/verify` [`TestIngressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L143). **positive:** `unit/verify` [`TestIngressStripExemptsPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L193). **positive:** `unit/verify` [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L32). **positive:** `unit/verify` [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L155). **positive:** `unit/verify` [`TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_pending_desired_llgr_test.go#L221). **positive:** `unit/verify` [`TestRFC9494LLGRStaleNotRemovedOnEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L28). **negative:** `unit/verify` [`TestCommunityHandler_PreservedFromRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L116). **negative:** `unit/verify` [`TestEgressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L189). **negative:** `unit/verify` [`TestIngressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L144). **negative:** `unit/verify` [`TestIngressStripExemptsPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L194). **negative:** `unit/verify` [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L33). **negative:** `unit/verify` [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L156). **negative:** `unit/verify` [`TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_pending_desired_llgr_test.go#L222). **negative:** `unit/verify` [`TestRFC9494LLGRStaleNotRemovedOnEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L32) |
| `RFC9494-4.4-1` | A least preferred route MUST be treated as less preferred than any other route that is not also least preferred. (§4.4) | MUST | 4.4 | **positive:** `unit/verify` [`TestLongLivedResendIsLeftToElection`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_replay_election_test.go#L90). **positive:** `unit/verify` [`TestRFC4724ElectionRanksRetainedRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_election_retained_test.go#L54). **positive:** `unit/verify` [`TestSelectBest_LLGRStaleDepreference`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L756). **negative:** `unit/verify` [`TestSelectBest_BothLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L784) |
| `RFC9494-4.5-1` | If the LLGR Capability is received without an accompanying GR Capability, the LLGR Capability MUST be ignored, that is, the implementation MUST behave as though no LLGR Capability has been received. (§4.5) | MUST | 4.5 | **positive:** `unit/verify` [`TestHandleEventOpenLLGR_NoGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L301). **negative:** `unit/verify` [`TestHandleEventOpenLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L266) |
| `RFC9494-4.6-1` | The neighbors MUST be internal (Internal BGP (IBGP) or Confederation) neighbors. (§4.6) | MUST | 4.6 | **positive:** `unit/verify` [`TestAdvertiseLLGRStaleRefusedForExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L310). **positive:** `unit/verify` [`TestLLGREgressFilter_IBGPPartial`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L409). **positive:** `unit/verify` [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L145). **negative:** `unit/verify` [`TestAdvertiseLLGRStaleRefusedForExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L311). **negative:** `unit/verify` [`TestLLGREgressFilter_EBGPNonLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L379) |
| `RFC9494-4.6-2` | * The NO_EXPORT community [RFC1997] MUST be attached to the stale routes. (§4.6) | MUST | 4.6 | **positive:** `unit/verify` [`TestCommunityHandler_AttachSurvivesSuppress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_section46_attach_test.go#L62). **positive:** `unit/verify` [`TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_section46_suppress_test.go#L88). **positive:** `unit/verify` [`TestLLGREgressFilter_IBGPPartial`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L413). **positive:** `unit/verify` [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L146). **negative:** `unit/verify` [`TestCommunityHandler_AddDroppedBySuppress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_section46_attach_test.go#L89). **negative:** `unit/verify` [`TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_section46_suppress_test.go#L89). **negative:** `unit/verify` [`TestLLGREgressFilter_LLGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L349) |
| `RFC9494-4.6-3` | * The stale routes MUST have their LOCAL_PREF set to zero. (§4.6) | MUST | 4.6 | **positive:** `unit/verify` [`TestLLGREgressFilter_IBGPPartial`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L416). **positive:** `unit/verify` [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L147). **negative:** `unit/verify` [`TestLLGREgressFilter_LLGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L353) |
| `RFC9494-4.7.2-1` | In addition to including the path attributes derived from the ATTR_SET attribute in the advertised route as per [RFC6368], the PE router MUST also include the LLGR_STALE community if it is present in the path attributes of the imported route, even if it is not present in the ATTR_SET attribute. (§4.7.2) | MUST | 4.7.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze knows the ATTR_SET code and checks a received one (internal/component/bgp/message/rfc7606_optional_attrs.go::validateAttrSetAttr), but builds none and implements no RFC 6368 PE-CE model: no VRF imports a VPN route into a CE session, so no imported route's LLGR_STALE is carried |
| `RFC9494-4.7.2-2` | In addition to including in the VPN route the ATTR_SET derived from the path attributes as per [RFC6368], the PE router MUST also include the LLGR_STALE community in the VPN route if it is present in the path attributes of the route as received from the CE. (§4.7.2) | MUST | 4.7.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements no VRF export of a CE route into a VPN address family and no owner decision declines it: route-target handling is only the extended community and the RTC NLRI codec (internal/component/bgp/plugins/nlri/rtc), so no CE route's LLGR_STALE reaches a VPN route |
| `RFC9494-5-1` | Implementations MUST NOT enable these procedures by default. (§5) | MUST NOT | 5 | **positive:** `unit/verify` [`TestRFC9494HelperProceduresOnPerConfiguredFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_helper_default_red_test.go#L117). **positive:** `unit/verify` [`TestRFC9494_LLGRNotEnabledByDefault`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L149). **negative:** `unit/verify` [`TestRFC9494HelperProceduresOffWithoutLocalConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_helper_default_red_test.go#L81). **negative:** `unit/verify` [`TestRFC9494_LLGREnabledByExplicitConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L174) |
| `RFC9494-5-2` | They MUST require affirmative configuration per AFI/SAFI in order to enable them. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC9494_PerFamilyLLGRConfigPositive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_per_family_test.go#L48). **negative:** `unit/verify` [`TestRFC9494_PerFamilyLLGRConfigNegative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_per_family_test.go#L100) |
| `RFC9494-4.2-10` | If the session subsequently resets prior to becoming synchronized, any remaining routes (for the AFI/SAFI whose LLST timer expired) MUST be removed immediately. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC9494ResetAfterSyncLLSTExpiryRemovesImmediately`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L259). **negative:** `unit/verify` [`TestRFC9494ResetAfterSyncLLSTExpiryRemovesImmediately`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L262) |
| `RFC9494-4.2-11` | The timers received in the Long-Lived Graceful Restart Capability SHOULD be modifiable by local configuration, which may impose an upper bound, a lower bound, or both on their respective values. (§4.2) | SHOULD | 4.2 | **positive:** `unit/verify` [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L133). **negative:** `unit/verify` [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L134) |
| `RFC9494-4.3-3` | The route SHOULD NOT be advertised to any neighbor from which the Long-Lived Graceful Restart Capability has not been received. The exception is described in Section 4.6. (§4.3) | SHOULD NOT | 4.3 | **positive:** `unit/verify` [`TestBuildRelayUpdateMarksRebuilt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_relay_rebuilt_test.go#L69). **positive:** `unit/verify` [`TestLLGREgressFilter_NilStateWithdrawsEBGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L158). **positive:** `unit/verify` [`TestLLGREgressFilter_NilStateWithdrawsIBGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L182). **positive:** `unit/verify` [`TestLLGREgressFilter_RebuiltRecoversReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L106). **positive:** `unit/verify` [`TestLLGREgressFilter_StateLoadedWithdrawsEBGPNonLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L46). **positive:** `unit/verify` [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L157). **positive:** `unit/verify` [`TestPeerUpReplayReportsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L126). **positive:** `unit/verify` [`TestRFC9494CachedForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L276). **positive:** `unit/verify` [`TestRFC9494RouteServerForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L309). **positive:** `unit/verify` [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L143). **positive:** `unit/verify` [`TestRIBReplayMetaReadsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L172). **negative:** `unit/verify` [`TestBuildRelayUpdateMarksRebuilt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_relay_rebuilt_test.go#L73). **negative:** `unit/verify` [`TestLLGREgressFilter_GRStaleLevelOnePassesThrough`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L73). **negative:** `unit/verify` [`TestLLGREgressFilter_RebuiltRecoversReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L110). **negative:** `unit/verify` [`TestLLGREgressFilter_StateLoadedStillAdvertisesToLLGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L320). **negative:** `unit/verify` [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L158). **negative:** `unit/verify` [`TestPeerUpReplayReportsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L130). **negative:** `unit/verify` [`TestRFC9494CachedForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L278). **negative:** `unit/verify` [`TestRFC9494RouteServerForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L311). **negative:** `unit/verify` [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L144). **negative:** `unit/verify` [`TestRIBReplayMetaReadsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L177). **positive:** `functional/verify` [`llgr-egress-state-unloaded.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-egress-state-unloaded.ci#L21) |
| `RFC9494-4.7.1-1` | Finally, if this exception is used, the implementation SHOULD, by default, attach the NO_EXPORT community to the routes in question, as an additional protection against stale routes spreading without limit. (§4.7.1) | SHOULD | 4.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9494-3.2-1` | An implementation MAY allow users to configure policies that accept, reject, or modify routes based on the presence or absence of this community. (§3.2) | MAY | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9494-3.3-1` | An implementation MAY allow users to configure policies that accept, reject, or modify routes based on the presence or absence of this community. (§3.3) | MAY | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9494-4.2-12` | The value of a Long-Lived Stale Time in the capability received from a neighbor MAY be reduced by local configuration. (§4.2) | MAY | 4.2 | **positive:** `unit/verify` [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L135). **negative:** `unit/verify` [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L136) |
| `RFC9494-4.6-4` | However, to facilitate incremental deployment, stale routes MAY be advertised to neighbors that have not advertised the Long-Lived Graceful Restart Capability under the following conditions: * The neighbors MUST be internal (Internal BGP (IBGP) or Confederation) neighbors. (§4.6) | MAY | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9494-4.7.1-2` | For this reason, an implementation MAY advertise stale routes over a PE-CE session, when explicitly configured to do so. (§4.7.1) | MAY | 4.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9494-4.7.1-3` | an implementation MAY advertise stale routes over a PE-CE session, when explicitly configured to do so. That is, the second rule listed in Section 4.3 MAY be disregarded in such cases. (§4.7.1) | MAY | 4.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9494-4.7.1-4` | Attachment of the NO_EXPORT community MAY be disabled by explicit configuration in order to accommodate exceptional cases. (§4.7.1) | MAY | 4.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9494-4.7.2-3` | If the CE router does not support the procedures of this document: Then the optional procedures of Section 4.6 MAY be followed, attaching the NO_EXPORT community and setting the value of LOCAL_PREF to zero, overriding the value found in the ATTR_SET. (§4.7.2) | MAY | 4.7.2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC9494-4.7.2-1`](#rfc9494-4.7.2-1) In addition to including the path attributes derived from the ATTR_SET attribute in the advertised route as per [RFC6368], the PE router MUST also include the LLGR_STALE community if it is present in the path attributes of the imported route, even if it is not present in the ATTR_SET attribute. (§4.7.2) | {gap}, no test | ze knows the ATTR_SET code and checks a received one (internal/component/bgp/message/rfc7606_optional_attrs.go::validateAttrSetAttr), but builds none and implements no RFC 6368 PE-CE model: no VRF imports a VPN route into a CE session, so no imported route's LLGR_STALE is carried |
| [`RFC9494-4.7.2-2`](#rfc9494-4.7.2-2) In addition to including in the VPN route the ATTR_SET derived from the path attributes as per [RFC6368], the PE router MUST also include the LLGR_STALE community in the VPN route if it is present in the path attributes of the route as received from the CE. (§4.7.2) | {gap}, no test | ze implements no VRF export of a CE route into a VPN address family and no owner decision declines it: route-target handling is only the extended community and the RTC NLRI codec (internal/component/bgp/plugins/nlri/rtc), so no CE route's LLGR_STALE reaches a VPN route |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC9494-3.1-1`](#rfc9494-3.1-1)

If the LLGR capability is advertised, the Graceful Restart capability [RFC4724] MUST also be advertised; see Section 4.1. (§3.1, §4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 9494 Sections 3.1 and 4.1 ('If the LLGR capability is advertised, the Graceful Restart capability [RFC4724] MUST also be advertised') after splitting graceful-restart into short-lived and long-lived > family. parseLLGRCapValue requires capMap['graceful-restart'] to be a map, parseGRCapValue emits a non-empty code-64 payload ('0000' when short-lived is omitted, or header + tuples when present) for every peer with that container, and both share grCapabilityFor for peer/group precedence. Positive TestRFC9494_LLGRCapDeclaredWithGRCap asserts both code 71 and code 64 are declared for the same peer under configWithLLST. Negative TestRFC9494_NoLLGRCapWithoutGRContainer places long-lived > family outside graceful-restart and asserts neither code 71 nor code 64 is declared. Bounded to the plugin capability-declaration boundary; reactor OPEN framing is not asserted in these units. Note: in rfc/discrimination/rfc9494/RFC9494-3.1-1.json, the positive extractLLGRCapabilities revert record still carries prior producer-sha 5e2ede5080554e41 (vs current f3f24d396d6d7969) and must be renewed by main before ./le rfc check.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494_NoLLGRCapWithoutGRContainer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L53) | unit/verify | mutant, verified |
| positive | [`TestRFC9494_LLGRCapDeclaredWithGRCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L29) | unit/verify | mutant, verified |

### [`RFC9494-4.1-1`](#rfc9494-4.1-1)

If it is not so advertised, the LLGR Capability MUST be disregarded. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-27 after commit 0dc0ccfc7c against RFC 9494 Section 4.1 ("If it is not so advertised, the LLGR Capability MUST be disregarded."). extractGRCapsWithStatus, forgetGRCapability, and handleStructuredOpen now scope peerCaps and peerLLGRCaps by normalizeGRInstance(source.networkInstance) via ensureStateForInstanceLocked and stateForInstanceLocked with no cross-VRF fallback; TestGRIsolatesVRFs verifies isolation across default/red/blue. TestHandleStructuredOpenLLGRNoGR (positive) and TestHandleStructuredOpenGRPlusLLGR (negative) still prove LLGR is dropped when code 64 is absent and retained with exact families, F bits, Restart Time 240, and LLST 7200/3600 when code 64 is present. No compliance defect introduced by 0dc0ccfc7c. Pre-existing notes: extractGRCapsWithStatus briefly writes st.peerLLGRCaps under gp.mu before handleStructuredOpen calls forgetGRCapability; test doc comments cite stale gr.go line numbers; tests start from empty maps and place code 64 before code 71 rather than exercising replacement, 71-before-64 order, or Restart Time 0 / empty GR tuples.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestHandleStructuredOpenGRPlusLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L689) | unit/verify | mutant, verified |
| positive | [`TestHandleStructuredOpenLLGRNoGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L610) | unit/verify | mutant, verified |

### [`RFC9494-3.1-2`](#rfc9494-3.1-2)

The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 9494 Section 3.1: "The remaining bits are reserved and MUST be set to zero by the sender and ignored by the receiver." Every write of the octet is now read by a tagged test that asserts its exact value: the configured value 0x00, the value 0x80 beside 0x00 under forwarding-state-always (forwardStateFlags), and the whole code 71 capability that the reactor builds for an OPEN after a planned restart, 0x80 for the kept family and 0x00 for the other (SetFBit through pluginCapabilitySnapshot). A reserved bit set in any of the three turns one of them red. The receiver clause holds: 0xFF decodes as 0x80, and 0x7F reads as F clear.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494_FlagsReservedBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L121) | unit/verify | mutant, verified |
| positive | [`TestRFC9494_FlagsReservedBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L72) | unit/verify | mutant, verified |
| positive | [`TestRFC9494_FlagsReservedBitsZeroUnderForwardingAlways`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L97) | unit/verify | mutant, verified |
| positive | [`TestRFC9494OpenFlagsOctetHasNoReservedBit`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_open_flags_octet_test.go#L29) | unit/verify | mutant, verified |

### [`RFC9494-4-1`](#rfc9494-4-1)

If a BGP speaker is configured to support the procedures of this document, it MUST use BGP Capabilities Advertisement [RFC5492] to advertise the Long-Lived Graceful Restart Capability. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 9494 Section 4 ('If a BGP speaker is configured to support the procedures of this document, it MUST use BGP Capabilities Advertisement [RFC5492] to advertise the Long-Lived Graceful Restart Capability') after updating test inputs to graceful-restart > short-lived and long-lived > family. Positive TestExtractLLGRCapabilities_Basic drives extractLLGRCapabilities (wired into grCapabilities via DeclareCapabilitiesFrom) with ipv4/unicast stale-time 3600 and asserts one CapabilityDecl with Code 71, hex encoding, peer 192.168.1.1, and payload decoding to one family with LLST 3600. Negative TestExtractLLGRCapabilities_NoLLGR passes short-lived-only config and asserts an empty declaration slice. Both units carry current extractLLGRCapabilities revert records (producer-sha f3f24d396d6d7969). Bounded to the plugin capability-declaration boundary; OPEN wire framing is not asserted in these units.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestExtractLLGRCapabilities_NoLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L707) | unit/verify | mutant, verified |
| positive | [`TestExtractLLGRCapabilities_Basic`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_test.go#L680) | unit/verify | mutant, verified |

### [`RFC9494-4.2-1`](#rfc9494-4.2-1)

After the session goes down, and before the session is re- established, the stale routes for an AFI/SAFI MUST be retained. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 9494 Section 4.2: stale routes are retained, for at most the received Restart Time plus Long-Lived Stale Time. The tests drive both event paths into the registered bgp-rib and read its routes: retained at level 1 and then 2, present one nanosecond before the bound and gone at it, also when the DOWN dispatch is slow, when the received GR Capability omits the family, and when the readvertisement of a sibling blocks. The changed test blocks the new command, request bgp rib source readvertise, in place of the resend of the whole family. Negatives: both times zero, and a family with zero or unexchanged stale time, retain nothing. TestLLSTTimerExpiry_LastFamily and TestOnTimerExpired_WithoutLLGR read the state machine alone and carry little. Limit: when bgp-rib refuses retain-routes, nothing is retained and the DOWN is an ordinary one (dropRefusedRetention), which is reported.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOnTimerExpired_WithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L606) | unit/verify | mutant, verified |
| negative | [`TestRFC9494BothTimesZeroRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L101) | unit/verify | mutant, verified |
| negative | [`TestLLGROmittedGRFamilyWithoutLLSTIsRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L164) | unit/verify | mutant, verified |
| positive | [`TestLLSTTimerExpiry_LastFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L708) | unit/verify | mutant, verified |
| positive | [`TestRFC9494DelayedDownPreservesLLSTDeadlines`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L180) | unit/verify | mutant, verified |
| positive | [`TestRFC9494RestartTimeThenLongLivedStaleTime`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L137) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ZeroRestartTimeRetainsThroughTheLLGRPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestLLGROmittedGRFamilyReadvertisementDoesNotDelaySiblingExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L211) | unit/verify | mutant, verified |
| positive | [`TestLLGROmittedGRFamilyRetainsRealRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L27) | unit/verify | mutant, verified |
| positive | [`TestLLGROmittedGRFamilyTimerSurvivesConventionalEntry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L110) | unit/verify | mutant, verified |

### [`RFC9494-4.2-2`](#rfc9494-4.2-2)

* For each AFI/SAFI for which it has received a nonzero Long-Lived Stale Time, the helper router MUST start a timer for that Long- Lived Stale Time. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 9494 Section 4.2: one timer for each family with a nonzero received stale time. The real-RIB tests read each family at its own bound: an omitted family counts from the DOWN, a listed one from the end of its Restart Time, a sibling's entry does not reset a running timer, and a blocked readvertisement does not postpone the sibling's. Negatives: a stale time of zero, or a family that Ze did not declare, arms no timer. newWiredStateManager now sends the readvertisement per source connection after the marks; the timers are armed before it, in onSessionDownPlan and enterLLGRLocked. TestOnTimerExpired_WithLLGR and TestOnSessionDown_ZeroGR_ZeroLLST are thin and the verdict does not rest on them.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOnSessionDown_ZeroGR_ZeroLLST`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L770) | unit/verify | mutant, verified |
| negative | [`TestRFC9494BothTimesZeroRetainsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L102) | unit/verify | mutant, verified |
| negative | [`TestLLGROmittedGRFamilyWithoutLLSTIsRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L165) | unit/verify | mutant, verified |
| positive | [`TestOnTimerExpired_WithLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L571) | unit/verify | mutant, verified |
| positive | [`TestRFC9494RestartTimeThenLongLivedStaleTime`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L138) | unit/verify | mutant, verified |
| positive | [`TestLLGROmittedGRFamilyReadvertisementDoesNotDelaySiblingExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L212) | unit/verify | mutant, verified |
| positive | [`TestLLGROmittedGRFamilyRetainsRealRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L28) | unit/verify | mutant, verified |
| positive | [`TestLLGROmittedGRFamilyTimerSurvivesConventionalEntry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go#L111) | unit/verify | mutant, verified |

### [`RFC9494-4.2-3`](#rfc9494-4.2-3)

If the timer for the Long-Lived Stale Time for a given AFI/SAFI expires before the session is re-established, the helper MUST delete all stale routes of that AFI/SAFI from the neighbor that it is retaining. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 9494 Section 4.2: 'If the timer for the Long-Lived Stale Time for a given AFI/SAFI expires before the session is re-established, the helper MUST delete all stale routes of that AFI/SAFI from the neighbor that it is retaining.' Two pieces of code decide this, and each has its own proof now. (1) The GR plugin: the tests of plugins/gr, unchanged since the last verdict, cover a single connection, a delayed DOWN and consecutive restarts, with the negative one nanosecond before the deadline. (2) The timer of bgp-rib, which was the gap: TestLLGRExpiryBeforeOutputJoin (plugins/rib/rfc9494_llgr_expiry_test.go, moved with the same body) has no GR plugin. It requires three stale routes, then only the IPv6 one at two seconds, so the IPv4 routes of both connections are gone, and none at three seconds. Its record makes expirePhysicalFamily select no stale route. KNOWN REST: restalePreservedLLGR, which sends the purge again when the timer ran out during a second DOWN, has no test; a named network instance runs the same code; the new test does not read the routes just before the deadline.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494ConsecutiveRestartExpiryDeletesEveryConnectionsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L177) | unit/verify | mutant, verified |
| negative | [`TestRFC9494DelayedDownPreservesLLSTDeadlines`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L182) | unit/verify | mutant, verified |
| positive | [`TestLLSTTimerExpiry_SingleFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L664) | unit/verify | mutant, verified |
| positive | [`TestRFC9494LLSTExpiryDeletesTheFamilysStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_retention_test.go#L207) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ConsecutiveRestartExpiryDeletesEveryConnectionsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L176) | unit/verify | mutant, verified |
| positive | [`TestRFC9494DelayedDownPreservesLLSTDeadlines`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L181) | unit/verify | mutant, verified |
| positive | [`TestLLGRExpiryBeforeOutputJoin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_expiry_test.go#L27) | unit/verify | mutant, verified |

### [`RFC9494-4.2-4`](#rfc9494-4.2-4)

* The helper router MUST attach the LLGR_STALE community to the stale routes being retained. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go::TestRFC9494ConsecutiveRestartMarksTheLaterConnectionsRoutes moved. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 9494 Section 4.2: "The helper router MUST attach the LLGR_STALE community to the stale routes being retained." attachCommunity moved: it writes the old octets and the new community through RouteEntry.ReplaceCommunities, which changes this route alone and leaves it as it was on an error, and still gives the set a new fingerprint. The tests start from session events of bgp-gr and read the real RIB: 0xffff0006 with a Restart Time of zero, for the routes of the later connection after a consecutive restart, and when a reconnect overtakes the entry. The negative is the route that the new connection sent again, which has no level and no community. TestAttachCommunity and TestRFC9494_FreshRoutesDoNotGetLLGRStale changed only how they read the stored attributes. Limits: a route whose new community set a full table refuses keeps its old set; the command answers an error, mark-stale still raises the route to level 2, and llgr-egress adds the community on egress from that level. No tag of this row reads the readvertisement at a neighbor; llgr-stale-kept-under-send-none.ci does, under RFC9494-4.2-6.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L35) | unit/verify | mutant, verified |
| negative | [`TestRFC9494ReconnectDuringLLGREntryLeavesTheNewConnectionsRouteFresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_entry_test.go#L152) | unit/verify | mutant, verified |
| negative | [`TestRFC9494_FreshRoutesDoNotGetLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L33) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ConsecutiveRestartMarksTheLaterConnectionsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L153) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ZeroRestartTimeRetainsThroughTheLLGRPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L68) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ReconnectDuringLLGREntryStillAttachesLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_entry_test.go#L109) | unit/verify | mutant, verified |
| positive | [`TestAttachCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_rib_gr_test.go#L639) | unit/verify | mutant, verified |

### [`RFC9494-4.2-5`](#rfc9494-4.2-5)

* If any of the routes from the peer have been marked with the NO_LLGR community, either as sent by the peer or as the result of a configured policy, they MUST NOT be retained and MUST be removed as per the normal operation of [RFC4271]. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 9494 Section 4.2: routes marked NO_LLGR "MUST NOT be retained and MUST be removed as per the normal operation of [RFC4271]." deletePhysicalSourceCommunityCommand moved only in how it reads COMMUNITIES. A route whose attributes cannot be read counts as one that carries the attribute, so the command answers an error for it and does not say that it is clean. The entry tests start from session events of bgp-gr and read the real RIB: the NO_LLGR route is gone and its sibling stays, also when a reconnect comes while the deletion is held. TestRFC9494NoLLGRSweepWithdrawsTheBestPath requires exactly one Withdraw of the best path, and its pair requires none. llgr-import-no-llgr.ci adds the community by import policy and loses a real TCP session, with an unmarked route that stays and carries LLGR_STALE. The other tagged tests drive the operator form of the command.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494SweepKeepsTheBestPathWithoutNoLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_no_llgr_withdraw_test.go#L100) | unit/verify | mutant, verified |
| negative | [`TestRFC9494_StaleRouteWithoutNoLLGRRetained`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L62) | unit/verify | not verified |
| negative | [`llgr-import-no-llgr.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-import-no-llgr.ci#L7) | functional/verify | revert, verified |
| positive | [`TestRFC9494ZeroRestartTimeRetainsThroughTheLLGRPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_entry_test.go#L69) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ReconnectDuringLLGREntryStillRemovesNoLLGRRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_entry_test.go#L132) | unit/verify | mutant, verified |
| positive | [`TestRFC9494NoLLGRSweepWithdrawsTheBestPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_no_llgr_withdraw_test.go#L80) | unit/verify | mutant, verified |
| positive | [`TestDeleteWithCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_rib_gr_test.go#L676) | unit/verify | not verified |
| positive | [`llgr-import-no-llgr.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-import-no-llgr.ci#L6) | functional/verify | revert, verified |

### [`RFC9494-4.2-6`](#rfc9494-4.2-6)

* The helper router MUST perform the procedures listed in Section 4.3. (§4.2, §4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 9494 Section 4.2: "The helper router MUST perform the procedures listed in Section 4.3." extractCandidateInto moved: readCandidateAttributes, now in the code map, reads the stored attributes, and still gives the candidate the higher of the retention level and the received LLGR_STALE. Depreference: TestAttachCommunityDepreferencesOnlyLLGRStale runs the command that bgp-gr sends. A LOCAL_PREF 200 route goes to level 2 and loses to a fresh LOCAL_PREF 100 route at BestStepStale, and with another community it stays at level 1 and wins. Without the level in the candidate the first case fails. Withholding: TestLLGREgressRecoversLevelOfRetainedSource opens the period with session events and requires a withdrawal toward an external neighbor without LLGR, and an accept before the period and for a newer connection. Keeping: llgr-stale-kept-under-send-none.ci reads 0xFFFF0006 at two clients with send none. Limits: TestRFC9494_LLGRStaleRouteIsLeastPreferred builds its candidates by hand, so it does not prove the extraction; no tag runs from session events to best-path selection; internal neighbors are under RFC9494-4.3-3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L160) | unit/verify | mutant, verified |
| negative | [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L151) | unit/verify | mutant, verified |
| negative | [`TestRFC9494_RouteWithoutLLGRStaleNotLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L174) | unit/verify | mutant, verified |
| negative | [`llgr-stale-kept-under-send-none.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-kept-under-send-none.ci#L20) | functional/verify | revert, verified |
| positive | [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L159) | unit/verify | mutant, verified |
| positive | [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L150) | unit/verify | mutant, verified |
| positive | [`TestRFC9494_LLGRStaleRouteIsLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_test.go#L136) | unit/verify | mutant, verified |
| positive | [`llgr-stale-kept-under-send-none.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-kept-under-send-none.ci#L19) | functional/verify | revert, verified |

### [`RFC9494-4.2-7`](#rfc9494-4.2-7)

However, in the case of consecutive restarts, the previously marked stale routes MUST NOT be deleted before the timer for the Long-Lived Stale Time expires. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494ConsecutiveRestartPreservesLLGRStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ConsecutiveRestartKeepsTheEarlierConnectionsStaleRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_rib_test.go#L130) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ConsecutiveRestartPreservesLLGRStaleRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L32) | unit/verify | mutant, verified |

### [`RFC9494-4.2-8`](#rfc9494-4.2-8)

Similar to [RFC4724], once the LLGR Period begins, the Helper MUST immediately remove all the stale routes from the peer that it is retaining for that address family if any of the following occur: * the F bit for a specific address family is not set in the newly received LLGR Capability, or * a specific address family is not included in the newly received LLGR Capability, or * the LLGR and accompanying GR Capability are not received in the re-established session at all. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 9494 Section 4.2: "the Helper MUST immediately remove all the stale routes from the peer that it is retaining for that address family" when the new LLGR Capability clears the F bit, omits the family, or is absent with GR. The hole of the last judgement is closed. TestRFC9494ReconnectInLongLivedPeriodRemovesRoutes retains one IPv4 and one IPv6 route in the registered bgp-rib, reads both as long-lived stale, reconnects, and finds the IPv4 route gone for each of the conditions, with GR always listing the family with F set where GR is present, so the LLGR rule alone decides. The IPv6 route stays when its F bit is set, which holds the clause to one family. No End-of-RIB is sent and the timer runs for 3600 seconds, so the removal is the immediate one. TestRFC9494ReconnectInLongLivedPeriodKeepsRoutes keeps both routes when no condition holds. A decision that is not sent to bgp-rib, or names the wrong connection, turns the first red; a reconnect that drops everything turns the second red. The older tests hold the decision for each condition and period.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOnSessionReestablished_DuringLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L798) | unit/verify | mutant, verified |
| negative | [`TestRFC9494ReconnectInLongLivedPeriodKeepsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_rib_test.go#L111) | unit/verify | mutant, verified |
| negative | [`TestOnSessionReestablished_BothFBitsSetKeepsLLGRPeriodFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L133) | unit/verify | mutant, verified |
| negative | [`TestOnSessionReestablished_GRPeriodFamilyIgnoresLLGRBullets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L156) | unit/verify | mutant, verified |
| positive | [`TestOnSessionReestablished_DuringLLGR_NoCaps`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/gr_state_test.go#L849) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ReconnectInLongLivedPeriodRemovesRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_rib_test.go#L74) | unit/verify | mutant, verified |
| positive | [`TestOnSessionReestablished_FamilyAbsentFromLLGRPurges`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L65) | unit/verify | mutant, verified |
| positive | [`TestOnSessionReestablished_LLGRFBitClearPurges`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L40) | unit/verify | mutant, verified |
| positive | [`TestOnSessionReestablished_NoLLGRCapPurgesLLGRPeriodFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_reconnect_test.go#L93) | unit/verify | mutant, verified |

### [`RFC9494-4.2-9`](#rfc9494-4.2-9)

If a Long-Lived Stale Time timer is running for routes with a given AFI/SAFI received from a peer, it MUST NOT be updated (other than by manual operator intervention) until the peer has established and synchronized a new session. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494LLSTTimerNotUpdatedUntilSynchronized`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L160) | unit/verify | mutant, verified |
| positive | [`TestRFC9494LLSTTimerNotUpdatedUntilSynchronized`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L157) | unit/verify | mutant, verified |

### [`RFC9494-4.3-1`](#rfc9494-4.3-1)

A BGP speaker that has advertised the Long-Lived Graceful Restart Capability to a neighbor MUST perform the following upon receiving a route from that neighbor with the LLGR_STALE community or upon attaching the LLGR_STALE community itself per Section 4.2: * Treat the route as the least preferred in route selection (see below). (§4.3, §4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 9494 Section 4.3: least preferred, for a route received with LLGR_STALE from a neighbor that Ze sent the capability to, and for one Ze attached it to. Attached: the operator and the source command raise the route to level 2 and it loses at BestStepStale to a fresh route with a lower LOCAL_PREF; another community, and a route learned after the loss, are decided on LOCAL_PREF. Received: the trigger is Ze's own OPEN and not the peer's, the ingress filter writes level 2, notifyOneMessage puts it on the received event, and the RIB decides at BestStepStale, each in both directions. llgr-stale-received-depreferenced.ci joins the steps in the daemon. The stale route holds the higher LOCAL_PREF, so only the stale step can make it lose. The reactor tests use a stand-in ingress step; the .ci runs the real one.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLLGRIngressFilter_NoLLGRSentLeavesFresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_ingress_test.go#L91) | unit/verify | mutant, verified |
| negative | [`TestComparePair_GRStaleCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L857) | unit/verify | mutant, verified |
| negative | [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L148) | unit/verify | mutant, verified |
| negative | [`TestRFC9494ReceivedLLGRStaleFromNonLLGRNeighborCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_received_stale_test.go#L198) | unit/verify | mutant, verified |
| negative | [`TestRFC9494ReceivedOtherCommunityCompetesNormally`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_received_stale_test.go#L146) | unit/verify | mutant, verified |
| negative | [`TestRFC9494SelfAttachSkipsRouteLearnedAfterLoss`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_self_attach_test.go#L114) | unit/verify | mutant, verified |
| negative | [`TestRFC9494ReceivedEventNoLLGRSessionStaysFresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_ingress_meta_test.go#L117) | unit/verify | mutant, verified |
| negative | [`TestRFC9494NegotiateWithKeysOnAdvertisedLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_trigger_test.go#L48) | unit/verify | mutant, verified |
| negative | [`llgr-stale-received-depreferenced.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-received-depreferenced.ci#L11) | functional/verify | revert, verified |
| positive | [`TestLLGRIngressFilter_MarksReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_ingress_test.go#L72) | unit/verify | mutant, verified |
| positive | [`TestComparePair_LLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L821) | unit/verify | mutant, verified |
| positive | [`TestAttachCommunityDepreferencesOnlyLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestRFC9494LLGRStaleLosesEveryLaterTieBreak`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_least_preferred_test.go#L37) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ReceivedLLGRStaleIsLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_received_stale_test.go#L125) | unit/verify | mutant, verified |
| positive | [`TestRFC9494SelfAttachedLLGRStaleIsLeastPreferred`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_self_attach_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ReceivedEventCarriesIngressStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_ingress_meta_test.go#L101) | unit/verify | mutant, verified |
| positive | [`TestRFC9494NegotiateWithKeysOnAdvertisedLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_trigger_test.go#L46) | unit/verify | mutant, verified |
| positive | [`llgr-stale-received-depreferenced.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-stale-received-depreferenced.ci#L10) | functional/verify | revert, verified |

### [`RFC9494-4.3-2`](#rfc9494-4.3-2)

The LLGR_STALE community MUST NOT be removed when the route is further advertised (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the route is further advertised." Only TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale moved: it stores and releases its own fixture block through pool.StoreSent and pool.ReleaseSent. Every assertion on the route is the same. A route that policy withdrew is offered again at stale level 2 with attributes equal to those of the copy never withdrawn, which equal a built block that ends in LLGR_STALE, on a ROUTE-REFRESH and on clear bgp rib out-excluding-owner. The negatives are another owner, another connection and a route that the source sent again. The other edits that can rewrite COMMUNITIES are asserted in both polarities and did not move: Suppress, Set and Remove, the ingress strip, and a raw answer on import and on export. An ordinary community in the same input is removed, so the exemption is not for all. The gr/ tags assert that llgr-egress adds the community, which is nearer to 4.2-4, so this verdict does not rest on them. No tag of this row reads the wire.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCommunityHandler_PreservedFromRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L116) | unit/verify | mutant, verified |
| negative | [`TestIngressStripExemptsPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L194) | unit/verify | mutant, verified |
| negative | [`TestRFC9494LLGRStaleNotRemovedOnEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L32) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L33) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L156) | unit/verify | mutant, verified |
| negative | [`TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_pending_desired_llgr_test.go#L222) | unit/verify | mutant, verified |
| negative | [`TestEgressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L189) | unit/verify | mutant, verified |
| negative | [`TestIngressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L144) | unit/verify | mutant, verified |
| positive | [`TestCommunityHandler_PreservedFromRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L115) | unit/verify | mutant, verified |
| positive | [`TestIngressStripExemptsPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L193) | unit/verify | mutant, verified |
| positive | [`TestRFC9494LLGRStaleNotRemovedOnEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_llgr_stale_preserve_test.go#L28) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressAttachesLLGRStaleFromLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_level_attach_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L155) | unit/verify | mutant, verified |
| positive | [`TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_pending_desired_llgr_test.go#L221) | unit/verify | mutant, verified |
| positive | [`TestEgressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L188) | unit/verify | mutant, verified |
| positive | [`TestIngressRawOverrideRestoresPreservedCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_raw_override_test.go#L143) | unit/verify | mutant, verified |

### [`RFC9494-4.4-1`](#rfc9494-4.4-1)

A least preferred route MUST be treated as less preferred than any other route that is not also least preferred. (§4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 9494 Section 4.4: a least preferred route is less preferred than any that is not. TestSelectBest_LLGRStaleDepreference gives the stale candidate LOCAL_PREF 300 against 100, in both input orders. TestRFC4724ElectionRanksRetainedRoute does the same through the stored routes of a source that is down: first at level 1, last at level 2. TestLongLivedResendIsLeftToElection requires that a client whose route became long-lived stale is moved to the route of another source, with no withdrawal between; its ranking is supplied by the test, and the test above proves the ranking. Negative: two stale candidates are decided on LOCAL_PREF. Limits: the third test is untracked and has no discrimination record; two routes at different levels of 2 and above, which only an operator command can make, are ordered by level and not by the normal tiebreaking.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSelectBest_BothLLGRStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L784) | unit/verify | mutant, verified |
| positive | [`TestSelectBest_LLGRStaleDepreference`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/bestpath_test.go#L756) | unit/verify | mutant, verified |
| positive | [`TestRFC4724ElectionRanksRetainedRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4724_election_retained_test.go#L54) | unit/verify | mutant, verified |
| positive | [`TestLongLivedResendIsLeftToElection`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_replay_election_test.go#L90) | unit/verify | mutant, verified |

### [`RFC9494-4.5-1`](#rfc9494-4.5-1)

If the LLGR Capability is received without an accompanying GR Capability, the LLGR Capability MUST be ignored, that is, the implementation MUST behave as though no LLGR Capability has been received. (§4.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment 2026-12-27 after commit 0dc0ccfc7c against RFC 9494 Section 4.5 ("If the LLGR Capability is received without an accompanying GR Capability, the LLGR Capability MUST be ignored, that is, the implementation MUST behave as though no LLGR Capability has been received."). handleOpenEvent and forgetGRCapability now scope peerCaps and peerLLGRCaps by normalizeGRInstance(source.networkInstance) via ensureStateForInstanceLocked and stateForInstanceLocked with no cross-VRF fallback. TestHandleEventOpenLLGR_NoGR (positive) and TestHandleEventOpenLLGR (negative) still prove the JSON event returns no error, discards LLGR when code 64 is absent, and stores both capabilities with exact Restart Time and LLST when code 64 is present. No compliance defect introduced by 0dc0ccfc7c. Pre-existing notes: case 71 briefly inserts st.peerLLGRCaps under gp.mu before forgetGRCapability deletes it; test doc comments cite stale gr.go line numbers; tests start from empty maps and place code 64 before code 71.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestHandleEventOpenLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L266) | unit/verify | mutant, verified |
| positive | [`TestHandleEventOpenLLGR_NoGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_event_test.go#L301) | unit/verify | mutant, verified |

### [`RFC9494-4.6-1`](#rfc9494-4.6-1)

The neighbors MUST be internal (Internal BGP (IBGP) or Confederation) neighbors. (§4.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-28, by reading; no test was run. This replaces the note that described delivery to internal neighbors by default. Delivery now needs advertise-llgr-stale and dest.IsIBGP: TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR turns the setting on for an external session and asserts a withdrawal, and TestAdvertiseLLGRStaleRefusedForExternalPeer asserts that the configuration is refused. TestLLGREgressFilter_EBGPNonLLGR no longer isolates the rule: its destination has no setting, so it is withdrawn whether or not IsIBGP is read, and its revert record cannot show that. Ze has no confederation configuration, so that half has no neighbor to apply to.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAdvertiseLLGRStaleRefusedForExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L311) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressFilter_EBGPNonLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L379) | unit/verify | mutant, verified |
| positive | [`TestAdvertiseLLGRStaleRefusedForExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L310) | unit/verify | mutant, verified |
| positive | [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L145) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressFilter_IBGPPartial`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L409) | unit/verify | mutant, verified |

### [`RFC9494-4.6-2`](#rfc9494-4.6-2)

* The NO_EXPORT community [RFC1997] MUST be attached to the stale routes. (§4.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-28, by reading; no test was run. With advertise-llgr-stale on, the exact value 0xFFFFFF01 is asserted on the route sent to an internal neighbor without LLGR, on both transports, and both forward rails keep it on the socket when send-community is none. An LLGR neighbor gets no modification.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCommunityHandler_AddDroppedBySuppress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_section46_attach_test.go#L89) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressFilter_LLGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L349) | unit/verify | mutant, verified |
| negative | [`TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_section46_suppress_test.go#L89) | unit/verify | mutant, verified |
| positive | [`TestCommunityHandler_AttachSurvivesSuppress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc9494_section46_attach_test.go#L62) | unit/verify | mutant, verified |
| positive | [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L146) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressFilter_IBGPPartial`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L413) | unit/verify | mutant, verified |
| positive | [`TestForwardRailsPreserveSection46NoExportUnderSendCommunityNone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_section46_suppress_test.go#L88) | unit/verify | mutant, verified |

### [`RFC9494-4.6-3`](#rfc9494-4.6-3)

* The stale routes MUST have their LOCAL_PREF set to zero. (§4.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-28, by reading; no test was run. With advertise-llgr-stale on, LOCAL_PREF exactly zero is asserted on the route sent to an internal neighbor without LLGR, on both transports. An LLGR neighbor gets no modification.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLLGREgressFilter_LLGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L353) | unit/verify | mutant, verified |
| positive | [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L147) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressFilter_IBGPPartial`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L416) | unit/verify | mutant, verified |

### [`RFC9494-4.7.2-1`](#rfc9494-4.7.2-1)

In addition to including the path attributes derived from the ATTR_SET attribute in the advertised route as per [RFC6368], the PE router MUST also include the LLGR_STALE community if it is present in the path attributes of the imported route, even if it is not present in the ATTR_SET attribute. (§4.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9494-4.7.2-1, so there is no linked test.

### [`RFC9494-4.7.2-2`](#rfc9494-4.7.2-2)

In addition to including in the VPN route the ATTR_SET derived from the path attributes as per [RFC6368], the PE router MUST also include the LLGR_STALE community in the VPN route if it is present in the path attributes of the route as received from the CE. (§4.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9494-4.7.2-2, so there is no linked test.

### [`RFC9494-5-1`](#rfc9494-5-1)

Implementations MUST NOT enable these procedures by default. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-28, by reading; no test was run. Without long-lived configuration Ze sends no code 71 and honors no family the peer advertised, on both transports; with it, both happen.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494HelperProceduresOffWithoutLocalConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_helper_default_red_test.go#L81) | unit/verify | mutant, verified |
| negative | [`TestRFC9494_LLGREnabledByExplicitConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L174) | unit/verify | mutant, verified |
| positive | [`TestRFC9494HelperProceduresOnPerConfiguredFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_helper_default_red_test.go#L117) | unit/verify | mutant, verified |
| positive | [`TestRFC9494_LLGRNotEnabledByDefault`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_test.go#L149) | unit/verify | mutant, verified |

### [`RFC9494-5-2`](#rfc9494-5-2)

They MUST require affirmative configuration per AFI/SAFI in order to enable them. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-30 of the working tree, by reading; no test was run. RFC 9494 Section 5: affirmative configuration for each AFI/SAFI. The positive goes through the configuration loader: one configured family of two gives one tuple, and two give two, each with its own stale time, 0 and 16777215 included. Its expected bytes now have the F bit clear, because the configuration no longer claims preserved state; which families are declared is asserted as before. Negatives: short-lived alone and an empty long-lived container declare no code 71, and a family that only the peer listed is purged at the end of its Restart Time and never gets LLGR_STALE.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494_PerFamilyLLGRConfigNegative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_per_family_test.go#L100) | unit/verify | mutant, verified |
| positive | [`TestRFC9494_PerFamilyLLGRConfigPositive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_per_family_test.go#L48) | unit/verify | mutant, verified |

### [`RFC9494-4.2-10`](#rfc9494-4.2-10)

If the session subsequently resets prior to becoming synchronized, any remaining routes (for the AFI/SAFI whose LLST timer expired) MUST be removed immediately. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494ResetAfterSyncLLSTExpiryRemovesImmediately`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L262) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ResetAfterSyncLLSTExpiryRemovesImmediately`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_llgr_consecutive_test.go#L259) | unit/verify | mutant, verified |

### [`RFC9494-4.2-11`](#rfc9494-4.2-11)

The timers received in the Long-Lived Graceful Restart Capability SHOULD be modifiable by local configuration, which may impose an upper bound, a lower bound, or both on their respective values. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L134) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L133) | unit/verify | mutant, verified |

### [`RFC9494-4.3-3`](#rfc9494-4.3-3)

The route SHOULD NOT be advertised to any neighbor from which the Long-Lived Graceful Restart Capability has not been received. The exception is described in Section 4.6. (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2027-01-02 after 742a1f4155, 5708888273 and 8493513473 (attribute tables), by reading; no test was run. RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from which the Long-Lived Graceful Restart Capability has not been received." collectGroupedRibOutRoutesFiltered reads the stored blocks of a batch in readPendingGroups, and still groups by storage.AdvertisedStaleLevel and gives that level to the route. buildRelayUpdateWithScratch calls compactRelayAttrs for what it did inline: only the two MP attributes, and a NEXT_HOP that is not for IPv4 unicast, are left out, so COMMUNITIES reaches LLGREgressFilter, and the route is still marked rebuilt. The tagged tests did not move. bgp-gr: a withdrawal toward a neighbor without LLGR, external or internal, with the state loaded or not, and the route for a neighbor with LLGR or at level 1. bgp-rib: the peer-up replay, the resend and the refresh give level 2 for a copy of a route received with LLGR_STALE, and none for the other. Reactor: the cached and the route-server forward write a withdrawal. llgr-egress-state-unloaded.ci reads the withdrawal on the wire at an internal neighbor. Not proved by a tag of this row: that COMMUNITIES survives the relay rebuild, the wire at an external neighbor, and request bgp rib source readvertise. Limit: a sent route whose attributes a full table refused cannot be sent again from its record, so a replay leaves it out.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L144) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressFilter_GRStaleLevelOnePassesThrough`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L73) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressFilter_RebuiltRecoversReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L110) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressFilter_StateLoadedStillAdvertisesToLLGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L320) | unit/verify | mutant, verified |
| negative | [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L158) | unit/verify | mutant, verified |
| negative | [`TestPeerUpReplayReportsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L130) | unit/verify | mutant, verified |
| negative | [`TestRIBReplayMetaReadsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L177) | unit/verify | mutant, verified |
| negative | [`TestRFC9494CachedForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L278) | unit/verify | mutant, verified |
| negative | [`TestRFC9494RouteServerForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L311) | unit/verify | mutant, verified |
| negative | [`TestBuildRelayUpdateMarksRebuilt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_relay_rebuilt_test.go#L73) | unit/verify | mutant, verified |
| positive | [`TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go#L143) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressFilter_RebuiltRecoversReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L106) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressFilter_StateLoadedWithdrawsEBGPNonLLGR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_rails_test.go#L46) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressFilter_NilStateWithdrawsEBGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L158) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressFilter_NilStateWithdrawsIBGP`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_gr_egress_test.go#L182) | unit/verify | mutant, verified |
| positive | [`TestLLGREgressRecoversLevelOfRetainedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_retained_source_test.go#L157) | unit/verify | mutant, verified |
| positive | [`TestPeerUpReplayReportsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L126) | unit/verify | mutant, verified |
| positive | [`TestRIBReplayMetaReadsSourceIngressLevel`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc9494_llgr_replay_stale_test.go#L172) | unit/verify | mutant, verified |
| positive | [`TestRFC9494CachedForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L276) | unit/verify | mutant, verified |
| positive | [`TestRFC9494RouteServerForwardWithholdsReceivedStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go#L309) | unit/verify | mutant, verified |
| positive | [`TestBuildRelayUpdateMarksRebuilt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9494_relay_rebuilt_test.go#L69) | unit/verify | mutant, verified |
| positive | [`llgr-egress-state-unloaded.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/llgr-egress-state-unloaded.ci#L21) | functional/verify | revert, verified |

### [`RFC9494-4.2-12`](#rfc9494-4.2-12)

The value of a Long-Lived Stale Time in the capability received from a neighbor MAY be reduced by local configuration. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L136) | unit/verify | mutant, verified |
| positive | [`TestRFC9494ReceivedStaleTimeIsLimited`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc9494_stale_time_limit_test.go#L135) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc9494.txt |
| Source fingerprint | c6e4d6c4836c4b4e |
| Record | standards/rfc/extraction/rfc9494.json |
| Mapped sentences | 25 |
| Declined as scope | 3 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.2` | not stated | 0 | reviewed | not stated |
| `2.3` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 2 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `3.3` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 1 | reviewed | not stated |
| `4.1` | not stated | 2 | reviewed | not stated |
| `4.2` | not stated | 12 | reviewed | not stated |
| `4.3` | not stated | 2 | reviewed | not stated |
| `4.4` | not stated | 1 | reviewed | not stated |
| `4.5` | not stated | 1 | reviewed | not stated |
| `4.6` | not stated | 3 | reviewed | not stated |
| `4.7` | not stated | 0 | reviewed | not stated |
| `4.7.1` | not stated | 0 | reviewed | not stated |
| `4.7.2` | not stated | 2 | reviewed | not stated |
| `5` | not stated | 2 | reviewed | not stated |
| `5.1` | not stated | 0 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `9.1` | not stated | 0 | reviewed | not stated |
| `9.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `4.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.1 restates the Section 3.1 obligation verbatim; site 3.1:1 carries it and cites Section 4.1 itself ("see Section 4.1"). | If the LLGR Capability is advertised, the Graceful Restart capability MUST also be advertised. |
| `4.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A quotation of superseded RFC 4724 text, introduced by "The following text in Section 4.2 of [RFC4724] no longer applies" and followed by "and the following procedures are specified instead". The block is set off with change bars and states no obligation of this document. | \| If the session does not get re-established within the "Restart \| Time" that the peer advertised previously, the Receiving Speaker \| MUST delete all the stale routes from the peer that it is \| retaining. |
| `4.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The chapeau introducing the LLGR-period bullet list. Each enumerated procedure carries its own MUST and is mapped separately (sites 4.2:4 through 4.2:8); the chapeau's own content, that the procedures begin once the Restart Time period ends, is carried in RFC9494-4.2-2. | Once the Restart Time period ends (including the case in which the Restart Time is zero), the LLGR period is said to have begun and the following procedures MUST be performed: |

## Superseded

No document obsoletes RFC 9494, so its obligations are stated where they were written.
