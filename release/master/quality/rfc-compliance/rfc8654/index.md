# RFC 8654 - Extended Message Support for BGP

BGP Extended Message. Every requirement listed for RFC 8654, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 10 | of 12 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 12 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 12 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 12 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 12 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 51 | 51 of 67 tests linked to requirements, 16 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 12 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 1 | of 12 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 12 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 12 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 12 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 12 | of 16 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 12 mandatory requirements: they add up to 12. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | BGP Extended Message |
| Automatic checks | Included |
| Requirements | 16 |
| Mandatory requirements (MUST level) | 12 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 2 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 67 |
| Tests linked to requirements | 67 |
| Recorded audit verdicts | 8 |
| Fault test records | 51 |
| Summary | `standards/rfc/short/rfc8654.md` |
| Requirement table | `standards/rfc/requirements/rfc8654.md` |
| RFC text | `standards/rfc/full/rfc8654.txt` |

## Automatic checks

Included in automatic checks: Extended Message capability and framing are implemented in internal/component/bgp. Receive permission follows local advertisement; send permission follows peer advertisement. Tests exercise accumulation, RFC7606 discard and route removal, fatal-error cleanup, replacement-best delivery, and deterministic owner-release ordering through outbound admission on both route-server (admitRecovery) and ordinary selected-output (bgp-rib) paths.

## Published support status

**Area:** BGP Extended Message

**Test verification:** 11 of 12 MUST proven

**Evidence:** interop 2, unit 9

**Unmet:** RFC8654-4-4, RFC8654-4-5


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 10 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 2 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **12** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (10):** [`RFC8654-3-1`](#rfc8654-3-1), [`RFC8654-3-3`](#rfc8654-3-3), [`RFC8654-4-1`](#rfc8654-4-1), [`RFC8654-4-2`](#rfc8654-4-2), [`RFC8654-4-3`](#rfc8654-4-3), [`RFC8654-6-1`](#rfc8654-6-1), [`RFC8654-5-1`](#rfc8654-5-1), [`RFC8654-5-2`](#rfc8654-5-2), [`RFC8654-5-3`](#rfc8654-5-3), [`RFC8654-5-4`](#rfc8654-5-4)

**Annotated (including scoped evidence) (2):** [`RFC8654-3-2`](#rfc8654-3-2), [`RFC8654-5-5`](#rfc8654-5-5)

## Figures

- **MUST bar**: Ze verified 11
- **Overview bar**: Ze MUST verified 11, SHOULD verified 1, Not owed 1, Not assessed 1, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 12 |
| MUST rows kept (the MUST bar) | 11 |
| Ze verified | 11 |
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
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 1 |
| SHOULD not built | 2 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8654.json](../../../../../data/rfc/rfc8654.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8654-3-1` | Peers that wish to use the BGP Extended Message Capability MUST support error handling for BGP UPDATE messages per [RFC7606]. (§3) | MUST | 3 - BGP Extended Message Capability | **positive:** `unit/verify` [`TestRFC8654ExtendedAttributeDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L336). **positive:** `unit/verify` [`TestRFC8654ExtendedDuplicateAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L411). **positive:** `unit/verify` [`TestRFC8654ExtendedDuplicateMPResets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L479). **positive:** `unit/verify` [`TestRFC8654ExtendedMessageSessionUsesRFC7606ErrorHandling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L252). **positive:** `unit/verify` [`TestRFC8654ExtendedTwoFamilyWithdrawalRecovery`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L505). **positive:** `unit/verify` [`TestRFC8654TreatAsWithdrawRemovesInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L36). **negative:** `unit/verify` [`TestRFC8654ExtendedAttributeDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L337). **negative:** `unit/verify` [`TestRFC8654ExtendedDuplicateAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L412). **negative:** `unit/verify` [`TestRFC8654ExtendedDuplicateMPResets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L480). **negative:** `unit/verify` [`TestRFC8654ExtendedMessageSessionUsesRFC7606ErrorHandling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L255). **negative:** `unit/verify` [`TestRFC8654ExtendedTwoFamilyWithdrawalRecovery`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L506). **negative:** `unit/verify` [`TestRFC8654TreatAsWithdrawRemovesInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L37) |
| `RFC8654-3-2` | The BGP Extended Message Capability is a new BGP capability [RFC5492] defined with Capability Code 6 (§3) | MUST | 3 - BGP Extended Message Capability | **positive:** `unit/verify` [`TestCapabilityCodeConstants`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L26). **positive:** `unit/verify` [`TestRFC8654ExtendedMessageWireIsCode6Length0`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L26). **negative:** no negative test. **{single-polarity}:** the capability-code assignment is a single fixed value, so the only falsifiable check is that CodeExtendedMessage encodes as 6; there is no distinct rejection behavior for a negative case to exercise |
| `RFC8654-3-3` | The BGP Extended Message Capability is a new BGP capability [RFC5492] defined with Capability Code 6 and Capability Length 0. (§3) | MUST | 3 - BGP Extended Message Capability | **positive:** `unit/verify` [`TestCapabilityRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L518). **positive:** `unit/verify` [`TestRFC8654ExtendedMessageWireIsCode6Length0`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L27). **negative:** `unit/verify` [`TestRFC8654ExtendedMessageNonZeroLengthRefused`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L52) |
| `RFC8654-4-1` | An implementation that advertises the BGP Extended Message Capability MUST be capable of receiving a message with a length up to and including 65,535 octets (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L28). **positive:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L265). **negative:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L256). **positive:** `interop/nightly` [`checkExtendedAsymmetricFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L13) |
| `RFC8654-4-2` | Applications generating information that might be encapsulated within BGP messages MUST limit the size of their payload to take the maximum message size into account. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestSendPluginRoutesLeavesAFittingGroupWhole`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L366). **positive:** `unit/verify` [`TestSendPluginRoutesTracksTheNegotiatedMaximum`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L394). **positive:** `unit/verify` [`TestSendUpdateWithSplitLeavesAFittingPayloadWhole`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L187). **positive:** `unit/verify` [`TestSendUpdateWithSplitTracksTheNegotiatedMaximum`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L224). **positive:** `unit/verify` [`TestSplitUpdate_VPNChunksFitMaxMessageSize`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_update_split_test.go#L1417). **negative:** `unit/verify` [`TestBuildOpenRefusesOver4096`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_session_open_size_test.go#L57). **negative:** `unit/verify` [`TestSendPluginRoutesBoundsAnOversizeGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L330). **negative:** `unit/verify` [`TestSendUpdateWithSplitBoundsAnOversizePayload`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L143) |
| `RFC8654-4-3` | The BGP Extended Message Capability applies to all messages except for OPEN and KEEPALIVE messages. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestMaxMessageLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L321). **negative:** `unit/verify` [`TestRFC8654AdvertisementDoesNotExtendControlBounds`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L259). **negative:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L241) |
| `RFC8654-6-1` | [RFC4271] states "The value of the Length field MUST always be at least 19 and no greater than 4096." This document changes the latter number to 65,535 for all messages except for OPEN and KEEPALIVE messages. Section 6.1 of [RFC4271] specifies raising an error if the length of a message is over 4,096 octets. For all messages except for OPEN and KEEPALIVE messages, if the receiver has advertised the BGP Extended Message Capability, this document raises that limit to 65,535. (§6) | MUST | 6 - Changes to RFC 4271 | **positive:** `unit/verify` [`TestBuildOpenRefusesOver4096`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_session_open_size_test.go#L55). **positive:** `unit/verify` [`TestRFC8654AnnouncementAccumulation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L108). **positive:** `unit/verify` [`TestRFC8654ExtendedMessageDirections`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L69). **positive:** `unit/verify` [`TestRFC8654LengthBoundsPerTypeAndCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_length_bounds_test.go#L35). **positive:** `unit/verify` [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L26). **positive:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L253). **negative:** `unit/verify` [`TestBuildOpenRefusesOver4096`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_session_open_size_test.go#L56). **negative:** `unit/verify` [`TestRFC8654AnnouncementAccumulation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L109). **negative:** `unit/verify` [`TestRFC8654ExtendedMessageDirections`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L70). **negative:** `unit/verify` [`TestRFC8654LengthBoundsPerTypeAndCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_length_bounds_test.go#L38). **negative:** `unit/verify` [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L27). **negative:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L248) |
| `RFC8654-5-1` | A BGP speaker that has the ability to use BGP Extended Messages but has not advertised the BGP Extended Message Capability, presumably due to configuration, MUST NOT accept a BGP Extended Message. (§5) | MUST NOT | 5 - Error Handling | **positive:** `unit/verify` [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L29). **positive:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L259). **negative:** `unit/verify` [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L30). **negative:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L267). **positive:** `interop/nightly` [`checkExtendedNeitherRejectFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L76). **positive:** `interop/nightly` [`checkExtendedRemoteOnlyRejectFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L58) |
| `RFC8654-5-2` | A speaker MUST NOT implement a more liberal policy accepting BGP Extended Messages (§5) | MUST NOT | 5 - Error Handling | **positive:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L261). **negative:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L270) |
| `RFC8654-5-3` | However, if a NOTIFICATION is to be sent to a BGP speaker that has not advertised the BGP Extended Message Capability, the size of the message MUST NOT exceed 4,096 octets. (§5) | MUST NOT | 5 - Error Handling | **positive:** `unit/verify` [`TestRFC8654NotificationToPeerWithoutExtendedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_notification_limit_test.go#L57). **negative:** `unit/verify` [`TestRFC8654NotificationToPeerWithoutExtendedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_notification_limit_test.go#L58) |
| `RFC8654-5-4` | Similarly, any speaker that treats an improper BGP Extended Message as a fatal error MUST follow the error-handling procedures of [RFC4271]. (§5) | MUST | 5 - Error Handling | **positive:** `unit/verify` [`TestRFC8654FatalLengthHoldsRouteOwnerUntilRecoveryAdmission`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_owner_order_test.go#L116). **positive:** `unit/verify` [`TestRFC8654FatalLengthOrdinaryRIBHoldsSourceOwnerUntilSelectedOutput`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_owner_order_test.go#L331). **positive:** `unit/verify` [`TestRFC8654FatalLengthReelectsAlternateBest`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L176). **positive:** `unit/verify` [`TestRFC8654FatalLengthReleasesInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_length_cleanup_test.go#L53). **positive:** `unit/verify` [`TestRFC8654LengthBoundsPerTypeAndCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_length_bounds_test.go#L41). **positive:** `unit/verify` [`TestRFC8654OverLengthUpdateFollowsRFC4271ErrorHandling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_bad_length_session_test.go#L27). **positive:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L290). **negative:** `unit/verify` [`TestRFC8654ValidLengthRetainsInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_length_cleanup_test.go#L130). **negative:** `unit/verify` [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L298) |
| `RFC8654-5-5` | Future protocol specifications MUST describe how to handle peers that can only accommodate 4,096 octet messages. (§5) | MUST | 5 - Error Handling | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "Future protocol specifications MUST describe how to handle peers that can only accommodate 4,096 octet messages."; binds future protocol specifications; ze writes no specification: it is a BGP speaker that implements the Extended Message capability as RFC 8654 defines it |
| `RFC8654-4-4` | A BGP speaker that is capable of receiving BGP Extended Messages SHOULD advertise the BGP Extended Message Capability to its peers using BGP Capabilities Advertisement [RFC5492]. (§4) | SHOULD | 4 - Operation | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze advertises the capability only to a peer whose extended-message capability is configured enable or require, so by default it is not advertised; internal/component/bgp/reactor/config_capabilities.go::parseCapabilitiesFromTree |
| `RFC8654-4-5` | When propagating that UPDATE onward to a neighbor that has not advertised the BGP Extended Message Capability, the speaker SHOULD try to reduce the outgoing message size by removing attributes eligible under the "attribute discard" approach of [RFC7606]. (§4) | SHOULD | 4 - Operation | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze removes no attribute to make a propagated UPDATE fit a peer limited to 4,096 octets. It does not send the UPDATE, and withdraws from that peer the routes it announced; internal/component/bgp/reactor/forward_body.go::buildFwdBody |
| `RFC8654-5-6` | BGP protocol developers and implementers are conservative in their application and use of BGP Extended Messages (§5) | RECOMMENDED | 5 - Error Handling | **positive:** no positive test. **negative:** no negative test |
| `RFC8654-4-6` | A BGP speaker MAY send BGP Extended Messages to a peer only if the BGP Extended Message Capability was received from that peer (§4) | MAY | 4 - Operation | **positive:** `unit/verify` [`TestRFC8654SendLimitFollowsPeerOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L196). **negative:** `unit/verify` [`TestRFC8654SendLimitFollowsPeerOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L197). **positive:** `interop/nightly` [`checkExtendedAsymmetricFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L17). **negative:** `interop/nightly` [`checkExtendedSendDeniedFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L40) |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8654-5-5`](#rfc8654-5-5) Future protocol specifications MUST describe how to handle peers that can only accommodate 4,096 octet messages. (§5) | no test | no test carries this requirement id; annotated {not-applicable}: "Future protocol specifications MUST describe how to handle peers that can only accommodate 4,096 octet messages."; binds future protocol specifications; ze writes no specification: it is a BGP speaker that implements the Extended Message capability as RFC 8654 defines it |
| [`RFC8654-4-4`](#rfc8654-4-4) A BGP speaker that is capable of receiving BGP Extended Messages SHOULD advertise the BGP Extended Message Capability to its peers using BGP Capabilities Advertisement [RFC5492]. (§4) | {gap} | Ze advertises the capability only to a peer whose extended-message capability is configured enable or require, so by default it is not advertised; internal/component/bgp/reactor/config_capabilities.go::parseCapabilitiesFromTree |
| [`RFC8654-4-5`](#rfc8654-4-5) When propagating that UPDATE onward to a neighbor that has not advertised the BGP Extended Message Capability, the speaker SHOULD try to reduce the outgoing message size by removing attributes eligible under the "attribute discard" approach of [RFC7606]. (§4) | {gap} | Ze removes no attribute to make a propagated UPDATE fit a peer limited to 4,096 octets. It does not send the UPDATE, and withdraws from that peer the routes it announced; internal/component/bgp/reactor/forward_body.go::buildFwdBody |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8654-3-1`](#rfc8654-3-1)

Peers that wish to use the BGP Extended Message Capability MUST support error handling for BGP UPDATE messages per [RFC7606]. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-24 (independent auditor, authored none of 9c3697d0d1 or 439a413ffd). RFC 8654 Section 3: "Peers that wish to use the BGP Extended Message Capability MUST support error handling for BGP UPDATE messages per [RFC7606]." 439a413ffd added a well-formed subtest to TestRFC8654ExtendedMessageSessionUsesRFC7606ErrorHandling and moved the positive tag onto it: on a session negotiating Extended Message both ways, a >4096-octet UPDATE (1100 /24s, valid ORIGIN, AS_PATH, NEXT_HOP) leaves ReadAndProcess error-free, the session Established, exactly one dispatch whose withdrawn section is empty, attribute section byte-equal and NLRI byte-equal to what was sent, and no NOTIFICATION. That is a genuinely conforming input, which closes the previous finding (positive tag on an error input). The negative now names both error subtests: malformed ORIGIN (length 2) dispatches every route as withdrawn with no attributes, session up, no NOTIFICATION; attribute section overrunning the message gives an error, Idle, nothing dispatched and NOTIFICATION 3/1 with empty data. Positive and negative are distinct subtests with distinct inputs. Other carriers unchanged. Discrimination records observed red: positive under session_read.go extendedMessage forced false, negative under the treat-as-withdraw branch forced to None. Units ran green at HEAD. Independent companion-fixture rejudgment against RFC 8654 Section 3 and its referenced RFC 7606 handling, all twelve tagged entries and their assertion-producing helpers: the shared extendedRecoveryPeers repair installs separately owned terminal interior host routes for the next hops and checks actual Loc-RIB resolution with cleanup. It does not seed subject BGP routes; both affected RIB-recovery carriers still install their exact subject routes through live BGP first. The ORIGIN-only invalid input still requires actual Adj-RIB-In and Loc-RIB removal plus downstream withdrawals without resetting, and post-error controls require useful restoration on the same session. The two-family carrier still preserves its unrelated survivor, reinstalls the previously withdrawn family before the malformed input and observes both withdrawals and recovery. The supplementary session matrix still distinguishes conforming extended UPDATEs, exact treat-as-withdraw, attribute discard, keep-first duplicates and duplicate-MP/session-reset outcomes through its stated readers with unchanged exact payload and notification assertions. Existing twelve-entry scope and enforced verdict remain; this source rejudgment invents no new runtime receipt.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8654ExtendedTwoFamilyWithdrawalRecovery`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L506) | unit/verify | revert, verified |
| negative | [`TestRFC8654TreatAsWithdrawRemovesInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L37) | unit/verify | revert, verified |
| negative | [`TestRFC8654ExtendedAttributeDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L337) | unit/verify | revert, verified |
| negative | [`TestRFC8654ExtendedDuplicateAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L412) | unit/verify | revert, verified |
| negative | [`TestRFC8654ExtendedDuplicateMPResets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L480) | unit/verify | revert, verified |
| negative | [`TestRFC8654ExtendedMessageSessionUsesRFC7606ErrorHandling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L255) | unit/verify | mutant, verified |
| positive | [`TestRFC8654ExtendedTwoFamilyWithdrawalRecovery`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L505) | unit/verify | revert, verified |
| positive | [`TestRFC8654TreatAsWithdrawRemovesInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L36) | unit/verify | revert, verified |
| positive | [`TestRFC8654ExtendedAttributeDiscard`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L336) | unit/verify | revert, verified |
| positive | [`TestRFC8654ExtendedDuplicateAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L411) | unit/verify | revert, verified |
| positive | [`TestRFC8654ExtendedDuplicateMPResets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L479) | unit/verify | revert, verified |
| positive | [`TestRFC8654ExtendedMessageSessionUsesRFC7606ErrorHandling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_receive_session_dispatch_test.go#L252) | unit/verify | mutant, verified |

### [`RFC8654-3-2`](#rfc8654-3-2)

The BGP Extended Message Capability is a new BGP capability [RFC5492] defined with Capability Code 6 (§3)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/core/bgp/capability/capability_test.go::TestCapabilityCodeConstants moved. Code 6 is the whole obligation; row single-polarity positive (a fixed code has no refusal form). TestRFC8654ExtendedMessageWireIsCode6Length0 reads the octet WriteTo puts at a non-zero offset (06), Code()==6, and Parse(06 00) yields *ExtendedMessage: a code drift in WriteTo or in Parse's dispatch goes red. The old TestCapabilityCodeConstants tag (constant only) is supplementary. Judge 2026-09-30.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestCapabilityCodeConstants`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L26) | unit/verify | not verified |
| positive | [`TestRFC8654ExtendedMessageWireIsCode6Length0`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L26) | unit/verify | revert, verified |

### [`RFC8654-3-3`](#rfc8654-3-3)

The BGP Extended Message Capability is a new BGP capability [RFC5492] defined with Capability Code 6 and Capability Length 0. (§3)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/core/bgp/capability/capability_test.go::TestCapabilityRoundTrip moved. Positive: WriteTo writes exactly 06 00 with Len 2 and nothing beyond, Parse(06 00) accepted. Negative: TestRFC8654ExtendedMessageNonZeroLengthRefused sends code 6 with length 1 and 4 and requires ErrInvalidLength and no capability. Judge break: parseZeroLengthCapability accepting a non-zero length (len>8 guard) turned the negative red. Single-polarity marker removal is correct: a refusal path exists.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8654ExtendedMessageNonZeroLengthRefused`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L52) | unit/verify | revert, verified |
| positive | [`TestCapabilityRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L518) | unit/verify | not verified |
| positive | [`TestRFC8654ExtendedMessageWireIsCode6Length0`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L27) | unit/verify | revert, verified |

### [`RFC8654-4-1`](#rfc8654-4-1)

An implementation that advertises the BGP Extended Message Capability MUST be capable of receiving a message with a length up to and including 65,535 octets (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L256) | unit/verify | not verified |
| positive | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L265) | unit/verify | not verified |
| positive | [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L28) | unit/verify | revert, verified |
| positive | [`checkExtendedAsymmetricFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L13) | interop/nightly | revert, verified |

### [`RFC8654-4-2`](#rfc8654-4-2)

Applications generating information that might be encapsulated within BGP messages MUST limit the size of their payload to take the maximum message size into account. (§4)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/message/update_build_test.go::TestBuildUnicast_MaxSize_Fits, internal/component/bgp/message/update_build_test.go::TestBuildUnicast_MaxSize_TooLarge moved. Independent rejudgment against full RFC 8654 Section 4 ("Applications generating information that might be encapsulated within BGP messages MUST limit the size of their payload to take the maximum message size into account.") after adding TestBuildOpenRefusesOver4096. All 10 tagged tests across 4 files were read with their producers. UPDATE generation bounds are enforced by Peer.sendUpdateWithSplit + Splitter.Split (TestSendUpdateWithSplitBoundsAnOversizePayload splits >4096 to <=4096 preserving full attributes and NLRI; TestSendUpdateWithSplitLeavesAFittingPayloadWhole keeps fitting payloads whole; TestSendUpdateWithSplitTracksTheNegotiatedMaximum raises the bound to 65535 when negotiated; TestSplitUpdate_VPNChunksFitMaxMessageSize enforces 4096 including VPN RD overhead), grouped plugin-route packing via sendPluginRoutesVia/packNLRIs (TestSendPluginRoutesBoundsAnOversizeGroup, TestSendPluginRoutesLeavesAFittingGroupWhole, TestSendPluginRoutesTracksTheNegotiatedMaximum), and UpdateBuilder.buildUnicastWithMaxSize (TestBuildUnicast_MaxSize_Fits, TestBuildUnicast_MaxSize_TooLarge). Newly tagged negative TestBuildOpenRefusesOver4096 isolates the 4096-octet OPEN ceiling in buildOpenMessage/Session.sendOpen/ValidatePeerOpenSize using valid RFC 9072 extended OPEN capability lists differing by 1 octet: 4096 builds, writes exactly 4096 bytes, and validates, while 4097 returns ErrOpenTooLarge (*OpenTooLargeError with Size=4097, Limit=4096, non-empty Capabilities), writes 0 bytes to the wire, leaves s.proposal nil, and fails ValidatePeerOpenSize. Removing openLen > message.MaxMsgLen in buildOpenMessage immediately fails the 4097 subtest (its discrimination record is a whole-body revert on buildOpenMessage). Both polarities are genuinely distinct and enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSendPluginRoutesBoundsAnOversizeGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L330) | unit/verify | not verified |
| negative | [`TestSendUpdateWithSplitBoundsAnOversizePayload`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L143) | unit/verify | not verified |
| negative | [`TestBuildOpenRefusesOver4096`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_session_open_size_test.go#L57) | unit/verify | revert, verified |
| positive | [`TestSplitUpdate_VPNChunksFitMaxMessageSize`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_update_split_test.go#L1417) | unit/verify | revert, verified |
| positive | [`TestSendPluginRoutesLeavesAFittingGroupWhole`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L366) | unit/verify | not verified |
| positive | [`TestSendPluginRoutesTracksTheNegotiatedMaximum`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L394) | unit/verify | not verified |
| positive | [`TestSendUpdateWithSplitLeavesAFittingPayloadWhole`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L187) | unit/verify | not verified |
| positive | [`TestSendUpdateWithSplitTracksTheNegotiatedMaximum`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_max_message_size_test.go#L224) | unit/verify | not verified |

### [`RFC8654-4-3`](#rfc8654-4-3)

The BGP Extended Message Capability applies to all messages except for OPEN and KEEPALIVE messages. (§4)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/message/header.go::ValidateLengthWithMax moved. Prior independent judgment retained after scope comparison, not gratuitously re-audited. The complete Section 4 exception sentence and tagged units are unchanged: TestMaxMessageLength, TestValidateLengthWithMax, and TestRFC8654AdvertisementDoesNotExtendControlBounds. The directional test file gained an import and sibling accumulation unit; its control-bound unit is unchanged in the scoped diff. OPEN 4097 and KEEPALIVE 20 still require exact NOTIFICATION 1/2 in both readers, while valid controls and all supported type maxima are pinned. No new foreign execution or canonical fingerprint computation is claimed. The parent stamping tool must compute current unit/file hashes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L241) | unit/verify | not verified |
| negative | [`TestRFC8654AdvertisementDoesNotExtendControlBounds`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L259) | unit/verify | revert, verified |
| positive | [`TestMaxMessageLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L321) | unit/verify | not verified |

### [`RFC8654-6-1`](#rfc8654-6-1)

[RFC4271] states "The value of the Length field MUST always be at least 19 and no greater than 4096." This document changes the latter number to 65,535 for all messages except for OPEN and KEEPALIVE messages. Section 6.1 of [RFC4271] specifies raising an error if the length of a message is over 4,096 octets. For all messages except for OPEN and KEEPALIVE messages, if the receiver has advertised the BGP Extended Message Capability, this document raises that limit to 65,535. (§6)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/message/header_test.go::TestValidateLengthWithMax, internal/component/bgp/message/header_test.go::TestValidateLengthWithMax#2, internal/component/bgp/message/rfc8654_length_bounds_test.go::TestRFC8654LengthBoundsPerTypeAndCapability, internal/component/bgp/message/rfc8654_length_bounds_test.go::TestRFC8654LengthBoundsPerTypeAndCapability#2 moved. Independent rejudgment against both paragraphs of full RFC 8654 Section 6 (19..4096 baseline; 65,535 raised ceiling for all messages except OPEN and KEEPALIVE when the receiver advertised Extended Message Capability; RFC 4271 Section 6.1 Bad Message Length error otherwise) after adding TestBuildOpenRefusesOver4096. All 6 tagged test functions (12 tags) and their producers were read. Receive-side bounds are proven by Header.ValidateLengthWithMax (TestValidateLengthWithMax and TestRFC8654LengthBoundsPerTypeAndCapability cover per-type minimums, 0/18 rejection, 4096/4097 non-extended boundaries, 65535 extended acceptance for UPDATE/NOTIFICATION/ROUTE-REFRESH, OPEN 4097/65535 rejection even with extended, KEEPALIVE 20 rejection, and exact Message Header Error / Bad Message Length with erroneous 2-byte Length Data), directional negotiation in capability.Negotiate (TestRFC8654ExtendedMessageDirections checks all four asymmetric/symmetric combinations), and both single and coalesced session readers over real OPEN exchanges (TestRFC8654ReceiveLimitFollowsLocalOPEN at 4096/4097/65535 with complete payload equality or exact 1/2 NOTIFICATION and zero dispatch; TestRFC8654AnnouncementAccumulation through exact 65535 vs 4096 batches). Newly tagged TestBuildOpenRefusesOver4096 adds genuine positive/negative outbound OPEN proof at the exact 4096/4097 boundary through buildOpenMessage, Session.sendOpen, and ValidatePeerOpenSize: exact 4096 builds and writes 4096 bytes while 4097 returns ErrOpenTooLarge with zero wire bytes and nil proposal. All clauses and both polarities are enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L248) | unit/verify | not verified |
| negative | [`TestRFC8654LengthBoundsPerTypeAndCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_length_bounds_test.go#L38) | unit/verify | revert, verified |
| negative | [`TestRFC8654AnnouncementAccumulation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L109) | unit/verify | revert, verified |
| negative | [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L27) | unit/verify | revert, verified |
| negative | [`TestBuildOpenRefusesOver4096`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_session_open_size_test.go#L56) | unit/verify | revert, verified |
| negative | [`TestRFC8654ExtendedMessageDirections`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L70) | unit/verify | revert, verified |
| positive | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L253) | unit/verify | not verified |
| positive | [`TestRFC8654LengthBoundsPerTypeAndCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_length_bounds_test.go#L35) | unit/verify | revert, verified |
| positive | [`TestRFC8654AnnouncementAccumulation`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L108) | unit/verify | revert, verified |
| positive | [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L26) | unit/verify | revert, verified |
| positive | [`TestBuildOpenRefusesOver4096`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_session_open_size_test.go#L55) | unit/verify | revert, verified |
| positive | [`TestRFC8654ExtendedMessageDirections`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8654_extended_message_test.go#L69) | unit/verify | revert, verified |

### [`RFC8654-5-1`](#rfc8654-5-1)

A BGP speaker that has the ability to use BGP Extended Messages but has not advertised the BGP Extended Message Capability, presumably due to configuration, MUST NOT accept a BGP Extended Message. (§5)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/reactor/session_coalesce.go::readAndProcessCoalesced, internal/core/bgp/capability/negotiated.go::Negotiate moved. Independent re-judgment 2026-12-23 at d16a540bd9 against RFC 8654 Section 5 ("A BGP speaker that has the ability to use BGP Extended Messages but has not advertised the BGP Extended Message Capability, presumably due to configuration, MUST NOT accept a BGP Extended Message."). Since the last judgment 932fd85581 moved the failed-header-read path of Session.readFrame into Session.headerReadFailed. That path runs only when no header was read, so it decides nothing about a Length. The check itself is unchanged: readFrame still calls Header.ValidateLengthWithMax(s.extendedMessage) before it reads the body, sends NOTIFICATION 1/2 with the refused Length and closes, and readAndProcessCoalesced does the same. TestRFC8654ReceiveLimitFollowsLocalOPEN drives real OPENs through both readers at Length 4096, 4097 and 65535 for each side's advertisement: without a local capability 6 the two larger ones must give NOTIFICATION 1/2 and no dispatch, with it they must be dispatched whole. Removing or loosening the check fails it. The tagged units are unchanged at that commit. Judged on committed source: uncommitted edits to capability.Negotiate and readAndProcessCoalesced were in the working tree and are not covered.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L267) | unit/verify | revert, verified |
| negative | [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L30) | unit/verify | revert, verified |
| positive | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L259) | unit/verify | revert, verified |
| positive | [`TestRFC8654ReceiveLimitFollowsLocalOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L29) | unit/verify | revert, verified |
| positive | [`checkExtendedNeitherRejectFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L76) | interop/nightly | not verified |
| positive | [`checkExtendedRemoteOnlyRejectFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L58) | interop/nightly | not verified |

### [`RFC8654-5-2`](#rfc8654-5-2)

A speaker MUST NOT implement a more liberal policy accepting BGP Extended Messages (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L270) | unit/verify | revert, verified |
| positive | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L261) | unit/verify | revert, verified |

### [`RFC8654-5-3`](#rfc8654-5-3)

However, if a NOTIFICATION is to be sent to a BGP speaker that has not advertised the BGP Extended Message Capability, the size of the message MUST NOT exceed 4,096 octets. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8654NotificationToPeerWithoutExtendedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_notification_limit_test.go#L58) | unit/verify | revert, verified |
| positive | [`TestRFC8654NotificationToPeerWithoutExtendedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_notification_limit_test.go#L57) | unit/verify | revert, verified |

### [`RFC8654-5-4`](#rfc8654-5-4)

Similarly, any speaker that treats an improper BGP Extended Message as a fatal error MUST follow the error-handling procedures of [RFC4271]. (§5)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/message/header_test.go::TestValidateLengthWithMax, internal/component/bgp/message/header_test.go::TestValidateLengthWithMax#2, internal/component/bgp/message/rfc8654_length_bounds_test.go::TestRFC8654LengthBoundsPerTypeAndCapability, internal/component/bgp/reactor/rfc8654_bad_length_session_test.go::TestRFC8654OverLengthUpdateFollowsRFC4271ErrorHandling moved. Independent re-judgment against RFC 8654 Section 5 ("Similarly, any speaker that treats an improper BGP Extended Message as a fatal error MUST follow the error-handling procedures of [RFC4271]."). Re-read standards/rfc/full/rfc8654.txt Section 5 and reviewed diffs across all 9 tagged test units since the prior verdict. In rfc8654_fatal_owner_order_test.go::TestRFC8654FatalLengthHoldsRouteOwnerUntilRecoveryAdmission, the pause gate narrowed to `armed.Load() && key.peerAddr == recipientKey` so only the target recipient's recovery batch pauses; helper extendedRecoveryPeersWithGate and extendedRecoveryPeers migrated ProcessBindings to addTestPeerBusGrant. All assertions on exact NOTIFICATION 1/2 Data 0x1001, TCP EOF, Idle teardown, Adj-RIB-In/Loc-RIB clearance, alternate-best re-election, valid 4096-octet retention, and source-owner hold until outbound recovery admission (both RS and ordinary RIB modes) remain intact. Verdict unchanged: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L298) | unit/verify | revert, verified |
| negative | [`TestRFC8654ValidLengthRetainsInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_length_cleanup_test.go#L130) | unit/verify | revert, verified |
| positive | [`TestValidateLengthWithMax`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L290) | unit/verify | revert, verified |
| positive | [`TestRFC8654LengthBoundsPerTypeAndCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc8654_length_bounds_test.go#L41) | unit/verify | revert, verified |
| positive | [`TestRFC8654OverLengthUpdateFollowsRFC4271ErrorHandling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_bad_length_session_test.go#L27) | unit/verify | revert, verified |
| positive | [`TestRFC8654FatalLengthReleasesInstalledRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_length_cleanup_test.go#L53) | unit/verify | revert, verified |
| positive | [`TestRFC8654FatalLengthHoldsRouteOwnerUntilRecoveryAdmission`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_owner_order_test.go#L116) | unit/verify | revert, verified |
| positive | [`TestRFC8654FatalLengthOrdinaryRIBHoldsSourceOwnerUntilSelectedOutput`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_fatal_owner_order_test.go#L331) | unit/verify | revert, verified |
| positive | [`TestRFC8654FatalLengthReelectsAlternateBest`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_rib_recovery_test.go#L176) | unit/verify | revert, verified |

### [`RFC8654-5-5`](#rfc8654-5-5)

Future protocol specifications MUST describe how to handle peers that can only accommodate 4,096 octet messages. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8654-5-5, so there is no linked test.

### [`RFC8654-4-6`](#rfc8654-4-6)

A BGP speaker MAY send BGP Extended Messages to a peer only if the BGP Extended Message Capability was received from that peer (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8654SendLimitFollowsPeerOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L197) | unit/verify | revert, verified |
| negative | [`checkExtendedSendDeniedFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L40) | interop/nightly | revert, verified |
| positive | [`TestRFC8654SendLimitFollowsPeerOPEN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8654_directional_session_test.go#L196) | unit/verify | revert, verified |
| positive | [`checkExtendedAsymmetricFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_extended_message_scenarios.go#L17) | interop/nightly | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-rfcgate-6 phase 5, rfc8654 |
| Signed off | 2026-08-31 |
| Register | prose |
| Source | standards/rfc/full/rfc8654.txt |
| Source fingerprint | b14e6e2fbf6eafd8 |
| Record | standards/rfc/extraction/rfc8654.json |
| Mapped sentences | 9 |
| Declined as scope | 5 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | skipped (front-matter) | Title block, Abstract, Status of This Memo, Copyright Notice and Table of Contents. The Abstract restates section 1. Its one site is the IETF Trust Legal Provisions sentence, excluded below. |
| `1` | Introduction | 0 | reviewed | Introduction. Indicative prose: RFC 4271 mandates 4,096 octets, new AFIs, SAFIs and capabilities need more, and this document raises the limit to 65,535 octets for every message except OPEN and KEEPALIVE. No sentence directs a speaker. |
| `1.1` | Requirements Language | 0 | reviewed | Requirements Language. The BCP 14 key-words paragraph, which states that the key words bind when, and only when, they appear in all capitals. It tells a reader how to read the other sections and binds no speaker, which is why the derivation excludes it from the site inventory. It is also what makes the lowercase modals in sections 4 and 8 non-normative in this document. |
| `2` | BGP Extended Message | 0 | reviewed | BGP Extended Message. Definitions only: a message over 4,096 octets is a BGP Extended Message, extended messages have a maximum size of 65,535 octets, and the smallest message is a 19-octet KEEPALIVE. Stated indicatively, so under section 1.1 it carries no RFC 2119 level. The 65,535 and 19 octet bounds are carried normatively by site 6:1, which maps RFC8654-6-1, and by the Wire Formats and Constants tables of standards/rfc/short/rfc8654.md. |
| `3` | BGP Extended Message Capability | 1 | reviewed | BGP Extended Message Capability. Its one capitalised site is the RFC 7606 error-handling prerequisite, mapped below to RFC8654-3-1. The rest is value assignment and description: Capability Code 6, Capability Length 0, how a speaker advertises it with RFC 5492, and what advertising conveys. Those are indicative, so the two wire-value obligations the summary declares from them are the unsourced ids below. |
| `4` | Operation | 5 | reviewed | Operation. Two capitalised MUST-level sites, mapped below to RFC8654-4-1 and RFC8654-4-2. Its three remaining sites carry lowercase modals that section 1.1 gives no normative level, and each is excluded below. The section's other directives are the SHOULD to advertise the capability, the SHOULD to try attribute discard when propagating to a peer that did not advertise it, the MAY that permits sending an extended message only to a peer the capability was received from, and the scoping sentence that the capability applies to all messages except OPEN and KEEPALIVE; the summary declares those as the unsourced ids below. The sentence stating that a listener which has not advertised the capability will generate a NOTIFICATION with Bad Message Length is written in the indicative future and cites RFC 4271 Section 6.1 for the subcode, so the site scan cannot see it; standards/rfc/short/rfc8654.md carries it in its Errors list and in the Error Handling table. |
| `5` | Error Handling | 5 | reviewed | Error Handling. The document's densest normative section: five capitalised MUST-level sites, all mapped below to RFC8654-5-1 through RFC8654-5-5. Its one advisory, the RECOMMENDED that developers and implementers are conservative in their use of extended messages, is the unsourced id below. The sentence stating that UPDATE error handling per RFC 4271 Section 6.3 is unchanged is indicative and adds no obligation. |
| `6` | Changes to RFC 4271 | 1 | reviewed | Changes to RFC 4271. Its one site quotes the RFC 4271 Length-field MUST and states the change to 65,535, mapped below to RFC8654-6-1. Its second paragraph restates the same change against RFC 4271 Section 6.1 in the indicative and adds no separate obligation. |
| `7` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records the allocation of value 6, "BGP Extended Message", in the "Capability Codes" registry. Binds IANA, not a speaker; the wire value itself is RFC8654-3-2. |
| `8` | Security Considerations | 1 | reviewed | Security Considerations. States that the extension does not change BGP's underlying security issues, that buffering 65,535-octet messages increases exposure to resource exhaustion, and lists three consequences of reducing an outgoing message for a peer that does not support extended messages. Its one site is the RFC 7606 eligibility criterion for attribute discard, excluded below. No countermeasure is directed at a speaker. |
| `9` | References heading | 0 | skipped (references) | References heading. |
| `9.1` | not stated | 0 | skipped (references) | Normative References: RFC 2119, RFC 4271, RFC 5492, RFC 7606, RFC 8174. |
| `9.2` | Informative References: RFC 4272, RFC 7752, RFC 8205 | 0 | skipped (references) | Informative References: RFC 4272, RFC 7752, RFC 8205. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Boilerplate the extractor did not strip: the IETF Trust Legal Provisions paragraph of the Copyright Notice. It states a licensing condition on code extracted from the document text and directs no protocol behavior at a BGP speaker. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |
| `4:3` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The obligation belongs to RFC 4271 Section 9.2, which the sentence cites as its authority. RFC 8654 raises the Length ceiling only for a neighbor that advertised the capability, so for a neighbor that did not, RFC 4271's own 4,096-octet limit is what forbids the send. The modal is lowercase, which section 1.1 gives no RFC 2119 level in this document. | If the message is still too big, then it must not be sent to the neighbor ([RFC4271], Section 9.2). |
| `4:4` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The obligation belongs to RFC 4271 Section 9.1.3, which the sentence cites: withdrawing a route that can no longer be advertised is the Update-Send Process's own rule, not a new one this document states. The modal is lowercase, which section 1.1 gives no RFC 2119 level in this document. | Additionally, if the NLRI was previously advertised to that peer, it must be withdrawn from service ([RFC4271], Section 9.1.3). |
| `4:5` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AS operator, not a BGP speaker. The paragraph's own next sentences name that role: a consistent view is guaranteed only if all the iBGP speakers advertise the capability, and if that is not the case "the operator should consider whether or not" to advertise it to external peers. It is a deployment judgement about which speakers are configured to advertise, and no code path in a speaker can carry it. The role is the AS operator, so no producer could act as it. Ze CONSUMES the operator's decision: the capability is negotiated per session in the reactor (`internal/component/bgp/reactor`), which advertises what it is configured to and decides no AS-wide policy. | If an Autonomous System (AS) has multiple internal BGP speakers and also has multiple external BGP neighbors, care must be taken to ensure a consistent view within the AS in order to present a consistent external view. |
| `8:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | Eligibility for attribute discard is defined by RFC 7606, which the sentence cites. This sentence restates that criterion inside a security note about the consequence of discarding, and its modal is lowercase, which section 1.1 gives no RFC 2119 level in this document. | The attributes eligible under the "attribute discard" approach must have no effect on route selection or installation [RFC7606]. |

## Superseded

No document obsoletes RFC 8654, so its obligations are stated where they were written.
