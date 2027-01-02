# RFC 3748 - Extensible Authentication Protocol (EAP)

EAP. Every requirement listed for RFC 3748, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 50 | of 59 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 3 | of 59 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 59 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 59 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 143 | 143 of 160 tests linked to requirements, 17 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 6 | of 59 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 59 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 59 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 59 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 59 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 59 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 59 | of 63 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 59 mandatory requirements: they add up to 59. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | EAP |
| Automatic checks | Included |
| Requirements | 63 |
| Mandatory requirements (MUST level) | 59 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 6 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 160 |
| Tests linked to requirements | 160 |
| Recorded audit verdicts | 36 |
| Fault test records | 143 |
| Summary | `standards/rfc/short/rfc3748.md` |
| Requirement table | `standards/rfc/requirements/rfc3748.md` |
| RFC text | `standards/rfc/full/rfc3748.txt` |

## Automatic checks

Included in automatic checks: IKEv2-carried EAP peer and co-located authenticator are enrolled, with local method termination and no pass-through. Tagged tests cover packet handling and method exchanges, but do not establish full conformance. Current source discards undefined and wrong-role Codes before charging the peer's exchange budget or producing an authenticator Failure. The strengthened IKE carrier proof still requires recorded execution, semantic discrimination and independent rejudgment.

## Published support status

**Area:** EAP

**Test verification:** 53 of 59 MUST proven

**Evidence:** unit 53

**Unmet:** RFC3748-2.3-1, RFC3748-3.1-1, RFC3748-3.1-2, RFC3748-3.1-3, RFC3748-4.1-2, RFC3748-5.7-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 50 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 9 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **59** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (50):** [`RFC3748-4-1`](#rfc3748-4-1), [`RFC3748-4-2`](#rfc3748-4-2), [`RFC3748-2-2`](#rfc3748-2-2), [`RFC3748-2.1-1`](#rfc3748-2.1-1), [`RFC3748-2.1-2`](#rfc3748-2.1-2), [`RFC3748-2.1-3`](#rfc3748-2.1-3), [`RFC3748-4.1-1`](#rfc3748-4.1-1), [`RFC3748-4.2-2`](#rfc3748-4.2-2), [`RFC3748-7.10-2`](#rfc3748-7.10-2), [`RFC3748-4-4`](#rfc3748-4-4), [`RFC3748-4.1-3`](#rfc3748-4.1-3), [`RFC3748-4.1-4`](#rfc3748-4.1-4), [`RFC3748-4.1-5`](#rfc3748-4.1-5), [`RFC3748-4.2-5`](#rfc3748-4.2-5), [`RFC3748-4.2-6`](#rfc3748-4.2-6), [`RFC3748-4-5`](#rfc3748-4-5), [`RFC3748-4.2-7`](#rfc3748-4.2-7), [`RFC3748-4.2-8`](#rfc3748-4.2-8), [`RFC3748-4.2-9`](#rfc3748-4.2-9), [`RFC3748-2-3`](#rfc3748-2-3), [`RFC3748-2.2-1`](#rfc3748-2.2-1), [`RFC3748-4.1-6`](#rfc3748-4.1-6), [`RFC3748-4.1-7`](#rfc3748-4.1-7), [`RFC3748-4.1-8`](#rfc3748-4.1-8), [`RFC3748-4.1-9`](#rfc3748-4.1-9), [`RFC3748-4.1-10`](#rfc3748-4.1-10), [`RFC3748-4.1-11`](#rfc3748-4.1-11), [`RFC3748-2.1-4`](#rfc3748-2.1-4), [`RFC3748-4.2-15`](#rfc3748-4.2-15), [`RFC3748-4.2-10`](#rfc3748-4.2-10), [`RFC3748-4.2-11`](#rfc3748-4.2-11), [`RFC3748-4.2-12`](#rfc3748-4.2-12), [`RFC3748-4.2-13`](#rfc3748-4.2-13), [`RFC3748-4.2-14`](#rfc3748-4.2-14), [`RFC3748-7.10-5`](#rfc3748-7.10-5), [`RFC3748-7.10-6`](#rfc3748-7.10-6), [`RFC3748-7.10-7`](#rfc3748-7.10-7), [`RFC3748-5-1`](#rfc3748-5-1), [`RFC3748-5-2`](#rfc3748-5-2), [`RFC3748-5.2-1`](#rfc3748-5.2-1), [`RFC3748-5.2-2`](#rfc3748-5.2-2), [`RFC3748-5.3.1-1`](#rfc3748-5.3.1-1), [`RFC3748-5.3.1-2`](#rfc3748-5.3.1-2), [`RFC3748-5.3.1-3`](#rfc3748-5.3.1-3), [`RFC3748-5.3.1-4`](#rfc3748-5.3.1-4), [`RFC3748-5.4-1`](#rfc3748-5.4-1), [`RFC3748-5.4-2`](#rfc3748-5.4-2), [`RFC3748-5.1-2`](#rfc3748-5.1-2), [`RFC3748-7.5-1`](#rfc3748-7.5-1), [`RFC3748-7.10-4`](#rfc3748-7.10-4)

**Annotated (including scoped evidence) (9):** [`RFC3748-2-1`](#rfc3748-2-1), [`RFC3748-4.1-2`](#rfc3748-4.1-2), [`RFC3748-4.2-1`](#rfc3748-4.2-1), [`RFC3748-4.2-4`](#rfc3748-4.2-4), [`RFC3748-2.3-1`](#rfc3748-2.3-1), [`RFC3748-3.1-1`](#rfc3748-3.1-1), [`RFC3748-3.1-2`](#rfc3748-3.1-2), [`RFC3748-3.1-3`](#rfc3748-3.1-3), [`RFC3748-5.7-1`](#rfc3748-5.7-1)

## Figures

- **MUST bar**: Ze verified 53, Not built 6
- **Overview bar**: Ze MUST verified 53, Not assessed 4, Not built 6

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 59 |
| MUST rows kept (the MUST bar) | 59 |
| Ze verified | 53 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 6 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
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

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc3748.json](../../../../../data/rfc/rfc3748.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC3748-4-1` | A message with the Length field set to a value larger than the number of received octets MUST be silently discarded. (S4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC3748AuthenticatorDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L113). **positive:** `unit/verify` [`TestRFC3748PacketLengthDiscard`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L76). **positive:** `unit/verify` [`TestRFC3748PeerDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L160). **negative:** `unit/verify` [`TestRFC3748AuthenticatorDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L112). **negative:** `unit/verify` [`TestRFC3748PacketLengthDiscard`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L83). **negative:** `unit/verify` [`TestRFC3748PeerDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L159) |
| `RFC3748-4-2` | The Length field is two octets and indicates the length, in octets, of the EAP packet including the Code, Identifier, Length, and Data fields. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC3748LengthCountsTheWholePacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L357). **positive:** `unit/verify` [`TestRFC3748MinimumPacketLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L92). **negative:** `unit/verify` [`TestRFC3748LengthCountsTheWholePacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L375). **negative:** `unit/verify` [`TestRFC3748MinimumPacketLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L102) |
| `RFC3748-2-1` | EAP is a 'lock step' protocol, so that other than the initial Request, a new Request cannot be sent prior to receiving a valid Response. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC3748AuthenticatorLockStep`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L171). **positive:** `unit/verify` [`TestRFC3748NoNewRequestBeforeAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L123). **negative:** no negative test. **{single-polarity}:** the authenticator Session emits one packet per call -- Begin returns a single Request (internal/core/eap/eap.go:164) and each Process returns a single *Packet (eap.go:176), so a new Request cannot precede its Response and no path leaves two outstanding, giving no negative case |
| `RFC3748-2-2` | other than the initial Request, a new Request cannot be sent prior to receiving a valid Response. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC3748AuthenticatorRequiresValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L212). **positive:** `unit/verify` [`TestRFC3748NoNewRequestBeforeAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L128). **negative:** `unit/verify` [`TestRFC3748NoNewRequestBeforeAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L109) |
| `RFC3748-2.1-1` | the peer and authenticator MUST utilize only one authentication method (Type 4 or greater) within an EAP conversation (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC3748OneMethodPerConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L226). **positive:** `unit/verify` [`TestRFC3748ThePeerKeepsToOneMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L238). **negative:** `unit/verify` [`TestRFC3748OneMethodPerConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L233). **negative:** `unit/verify` [`TestRFC3748ThePeerKeepsToOneMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L229) |
| `RFC3748-2.1-2` | However, the peer and authenticator MUST utilize only one authentication method (Type 4 or greater) within an EAP conversation, after which the authenticator MUST send a Success or Failure packet. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC3748MethodCompletionSendsResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L258). **positive:** `unit/verify` [`TestRFC3748OneMethodThenTheResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L195). **negative:** `unit/verify` [`TestRFC3748MethodCompletionSendsResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L268). **negative:** `unit/verify` [`TestRFC3748OneMethodThenTheResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L210) |
| `RFC3748-2.1-3` | A peer MUST NOT send a Nak (legacy or expanded) in reply to a Request after an initial non-Nak Response has been sent. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC3748PeerNaksBeforeItCommitsToAMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L372). **negative:** `unit/verify` [`TestRFC3748PeerNaksBeforeItCommitsToAMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L385) |
| `RFC3748-4.1-1` | Responses MUST only be sent in reply to a valid Request and never be retransmitted on a timer. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC3748PeerHasNoRetransmitTimer`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L280). **positive:** `unit/verify` [`TestRFC3748PeerNeverRetransmitsOnATimer`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_peer_timer_test.go#L29). **negative:** `unit/verify` [`TestRFC3748PeerAnswersNoInvalidRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L201) |
| `RFC3748-4.1-2` | If a peer receives a valid duplicate Request for which it has already sent a Response, it MUST resend its original Response without reprocessing the Request. (S4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a gap in proof. ze as the EAP peer is the IKE initiator, and its IKEv2 carrier stands in for this: a retransmitted IKE response is recognised by message ID and not re-processed, and on timeout the initiator resends the stored message holding its last EAP Response (sa.LastSentMsg, set in internal/component/ike/engine/fsm.go and multiple_auth.go), so the EAP peer never reprocesses a Request; no test shows a duplicate Request draws the original Response |
| `RFC3748-4.2-1` | Because the Success and Failure packets are not acknowledged, they are not retransmitted by the authenticator (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748SuccessFailureNotRetransmitted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L144). **negative:** no negative test. **{single-polarity}:** the authenticator Session emits Success or Failure once and then enters a terminal state where Process returns nil (internal/core/eap/eap.go:186), so the EAP layer never retransmits them; there is no negative case |
| `RFC3748-4.2-2` | Success and Failure packets MUST NOT contain additional data. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748SuccessAndFailureCarryNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L332). **positive:** `unit/verify` [`TestRFC3748SuccessFailureFormat`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L113). **negative:** `unit/verify` [`TestRFC3748SuccessAndFailureCarryNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L341) |
| `RFC3748-4.2-4` | The Identifier field MUST match the Identifier field of the Response packet that it is sent in response to. (S4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestFailureIdentifierMatchesResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L24). **positive:** `unit/verify` [`TestFailureIdentifierMatchesResponseOnNAK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L59). **positive:** `unit/verify` [`TestIdentityFailureIdentifierMatchesResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L94). **positive:** `unit/verify` [`TestSuccessIdentifierMatchesResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L163). **negative:** no negative test. **{single-polarity}:** this obligation is on the SENDER. The authenticator's terminal packets are produced by Session.failure and the result.Done arm of Session.handleMethod (internal/core/eap/eap.go), and both now stamp the answered Response's Identifier. A negative case would need a RECEIVER that discards a mismatched Success or Failure, which Section 4.2 does not require of a sender and which ze's PeerSession.Process (internal/core/eap/peer.go) does not do: it switches on request.Code alone |
| `RFC3748-2.3-1` | Compliant pass- through authenticator implementations MUST by default forward EAP packets of any Type. (S2.3) | MUST | 2.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a gap in proof. ze never fills the pass-through role. The IKE engine's authenticator terminates the method itself (internal/component/ike/engine/eap_auth.go builds an eap.Session, internal/core/eap/eap.go) and holds no AAA back end to forward to. The RADIUS EAP path, internal/component/radius/authenticator_eap.go::authenticateEAPWith, runs internal/core/eap's PeerSession in process as the EAP peer, so every EAP packet it sends to the RADIUS server came out of that peer, and it forwards none from another node. The exclusion would be binds-another-role, which the gate presumes wrong (internal/le/rfc/artifact.go::ExclusionPresumedWrong), so the row stays a gap in proof until a test shows ze never forwards an EAP packet it did not produce |
| `RFC3748-3.1-1` | Lower layer transports for EAP MUST preserve ordering between a source and destination at a given priority level (the ordering guarantee provided by [IEEE-802]). (S3.1) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a gap in proof. ze's own IKEv2 carrier is the lower layer here, so ze fills the role: each EAP packet rides in an IKE_AUTH exchange, and the message ID sequencing in internal/component/ike/engine/msgid.go (SA.advanceMsgID, SA.advanceExpectedMsgID) delivers them in order, but no test ties that ordering to EAP |
| `RFC3748-3.1-2` | While EAP does not assume that the lower layer is reliable, it does rely on lower layer error detection (e.g., CRC, Checksum, MIC, etc.). (§3.1) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a gap in proof. ze's own IKEv2 carrier is the lower layer here, so ze fills the role: an EAP packet travels inside the IKEv2 Encrypted payload, whose integrity check in internal/component/ike/engine/auth.go::decryptSKPayload rejects a corrupted message before EAP sees it, but no test ties that check to EAP |
| `RFC3748-3.1-3` | EAP is capable of functioning on lower layers that provide an EAP MTU size of 1020 octets or greater. (§3.1) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a gap in proof. ze's own IKEv2 carrier is the lower layer here, so ze fills the role: it carries EAP packets inside IKEv2 messages over UDP, and EAP-TLS fragments its method data in 1024-octet pieces (internal/core/eap/eap_tls.go, eapTLSFragmentSize), so an EAP MTU of 1020 octets or more is expected, but no test shows the carrier passes an EAP packet of that size |
| `RFC3748-5.7-1` | An implementation that supports the Expanded attribute MUST treat EAP Types that are less than 256 equivalently, whether they appear as a single octet or as the 32-bit Vendor-Type within an Expanded Type where Vendor-Id is 0. (§5.7) | MUST | 5.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the condition is an optional feature ze does not implement, and no owner decision declines it. ze offers MD5-Challenge (4), EAP-TLS (13) and EAP-MSCHAPv2 (26), NewSession (internal/core/eap/eap.go) rejects every other type, and the codec never encodes or parses an Expanded Type (254) packet or its Vendor-Id; the peer only answers a Type 254 Request with the legacy Nak (PeerSession.naks, internal/core/eap/peer.go). The row stays a gap until ze supports Expanded Types or Thomas declines the feature |
| `RFC3748-7.10-2` | an EAP method supporting key derivation MUST export a Master Session Key (MSK) of at least 64 octets, and an Extended Master Session Key (EMSK) of at least 64 octets. (§7.10) | MUST | 7.10 | **positive:** `unit/verify` [`TestRFC3748EAPTLSExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L110). **positive:** `unit/verify` [`TestRFC3748MSCHAPv2ExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L92). **positive:** `unit/verify` [`TestRFC3748MSCHAPv2MSKIsTheRFC3079Derivation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L91). **positive:** `unit/verify` [`TestRFC3748MSKSize`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L328). **negative:** `unit/verify` [`TestRFC3748NoEMSKWithoutACompletedExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L194). **negative:** `unit/verify` [`TestRFC3748NoMSCHAPv2EMSKWithoutASuccessfulExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L154) |
| `RFC3748-4-4` | Octets outside the range of the Length field should be treated as Data Link Layer padding and MUST be ignored upon reception. (S4, S4.1) | MUST | 4 | **positive:** `unit/verify` [`TestRFC3748LengthBoundsTypeData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L107). **positive:** `unit/verify` [`TestRFC3748PaddingPastLengthIsNotData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L393). **negative:** `unit/verify` [`TestRFC3748LengthBoundsTypeData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L119). **negative:** `unit/verify` [`TestRFC3748PaddingPastLengthIsNotData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L414) |
| `RFC3748-4.1-3` | The Identifier field MUST be the same if a Request packet is retransmitted due to a timeout while waiting for a Response. Any new (non-retransmission) Requests MUST modify the Identifier field. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L99). **positive:** `unit/verify` [`TestRFC3748NewRequestChangesIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L137). **negative:** `unit/verify` [`TestRFC3748NewRequestChangesIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L148) |
| `RFC3748-4.1-4` | The Identifier field of the Response MUST match that of the currently outstanding Request. (S4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC3748ResponseEchoesRequestIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L169). **negative:** `unit/verify` [`TestRFC3748ResponseEchoesRequestIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L180) |
| `RFC3748-4.1-5` | The Type field of a Response MUST either match that of the Request, or correspond to a legacy or Expanded Nak (see Section 5.3) indicating that a Request Type is unacceptable to the peer. (S4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC3748ResponseTypeMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L206). **negative:** `unit/verify` [`TestRFC3748ResponseTypeMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L217) |
| `RFC3748-4.2-5` | On the peer, once the method completes unsuccessfully (that is, either the authenticator sends a failure result indication, or the peer decides that it does not want to continue the conversation, possibly after sending a failure result indication), the peer MUST terminate the conversation and indicate failure to the lower layer. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748PeerEndsAConversationItRefuses`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L286). **positive:** `unit/verify` [`TestRFC3748PeerEndsAnUnsuccessfulConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L251). **negative:** `unit/verify` [`TestRFC3748PeerEndsAConversationItRefuses`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L315). **negative:** `unit/verify` [`TestRFC3748PeerEndsAnUnsuccessfulConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L266) |
| `RFC3748-4.2-6` | If the authenticator has not sent a result indication, and the peer is willing to continue the conversation, the peer waits for a Success or Failure packet once the method completes, and MUST NOT silently discard either of them. (S4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestRFC3748PeerActsOnTheTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L285). **negative:** `unit/verify` [`TestRFC3748PeerActsOnTheTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L297) |
| `RFC3748-4-5` | Since EAP only defines Codes 1-4, EAP packets with other codes MUST be silently discarded by both authenticators and peers. (S4) | MUST | 4 | **positive:** `unit/verify` [`TestEngineDiscardedEAPCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_discard_admission_test.go#L22). **positive:** `unit/verify` [`TestRFC3748DiscardedCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_role_budget_test.go#L12). **positive:** `unit/verify` [`TestRFC3748UndefinedCodesAreSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L223). **negative:** `unit/verify` [`TestEngineDiscardedEAPCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_discard_admission_test.go#L25). **negative:** `unit/verify` [`TestRFC3748DiscardedCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_role_budget_test.go#L13). **negative:** `unit/verify` [`TestRFC3748UndefinedCodesAreSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L263) |
| `RFC3748-4.2-7` | By default, an EAP peer MUST silently discard a "canned" Success packet (a Success packet sent immediately upon connection). (S4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748PeerDiscardsACannedSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L82). **negative:** `unit/verify` [`TestRFC3748PeerDiscardsACannedSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L103) |
| `RFC3748-4.2-8` | A peer EAP implementation receiving a Success or Failure packet where sending one is not explicitly permitted MUST silently discard it. (S4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748PeerDiscardsAFailureWhereNoneIsPermitted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L258). **positive:** `unit/verify` [`TestRFC3748PeerDiscardsASuccessTheMethodDoesNotPermitYet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L132). **negative:** `unit/verify` [`TestRFC3748PeerDiscardsAFailureWhereNoneIsPermitted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L270). **negative:** `unit/verify` [`TestRFC3748PeerDiscardsASuccessTheMethodDoesNotPermitYet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L145) |
| `RFC3748-4.2-9` | On the peer, after success result indications have been exchanged by both sides, a Failure packet MUST be silently discarded (S4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748PeerDiscardsAFailureAfterMutualSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L178). **negative:** `unit/verify` [`TestRFC3748PeerDiscardsAFailureAfterMutualSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L199) |
| `RFC3748-2-3` | The authenticator MUST NOT send a Success or Failure packet when retransmitting or when it fails to get a response from the peer (S2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestRFC3748NoTerminalPacketWhileTheRequestStands`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_retransmission_test.go#L33). **negative:** `unit/verify` [`TestRFC3748NoTerminalPacketWhileTheRequestStands`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_retransmission_test.go#L86) |
| `RFC3748-2.2-1` | Given these considerations, the Success, Failure, Nak Response(s), and Notification Request/Response messages MUST NOT be used to carry data destined for delivery to other EAP methods. (S2.2) | MUST NOT | 2.2 | **positive:** `unit/verify` [`TestRFC3748FrameworkMessagesReachNoMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L292). **positive:** `unit/verify` [`TestRFC3748NoFrameworkMessageReachesAnEAPMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L181). **positive:** `unit/verify` [`TestRFC3748TheAuthenticatorSendsNoNotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L281). **negative:** `unit/verify` [`TestRFC3748ANotificationRequestCarriesNothingToTheMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L303). **negative:** `unit/verify` [`TestRFC3748FrameworkMessagesReachNoMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L330). **negative:** `unit/verify` [`TestRFC3748NoFrameworkMessageReachesAnEAPMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L214) |
| `RFC3748-4.1-6` | Additional Request packets MUST be sent until a valid Response packet is received, an optional retry counter expires, or a lower layer failure indication is received (S4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestEAPAuthenticatorRetransmitsUntilValidResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L142). **positive:** `unit/verify` [`TestRFC3748OutstandingRequestStandsUntilAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L126). **negative:** `unit/verify` [`TestEAPAuthenticatorRetransmitsUntilValidResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L144). **negative:** `unit/verify` [`TestRFC3748OutstandingRequestStandsUntilAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L141) |
| `RFC3748-4.1-7` | The peer MUST send a Response packet in reply to a valid Request packet (S4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC3748PeerAnswersAValidRequestAndDiscardsAnInvalidOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L100). **positive:** `unit/verify` [`TestRFC3748PeerAnswersOnlyAValidRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L163). **negative:** `unit/verify` [`TestRFC3748PeerAnswersAValidRequestAndDiscardsAnInvalidOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L117). **negative:** `unit/verify` [`TestRFC3748PeerAnswersOnlyAValidRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L179) |
| `RFC3748-4.1-8` | Requests MUST be processed in the order that they are received, and MUST be processed to their completion before inspecting the next Request (S4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC3748PeerReadsEachRequestAgainstItsPredecessors`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L140). **positive:** `unit/verify` [`TestRFC3748RequestsAreProcessedInOrderToCompletion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L208). **negative:** `unit/verify` [`TestRFC3748PeerReadsEachRequestAgainstItsPredecessors`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L157). **negative:** `unit/verify` [`TestRFC3748RequestsAreProcessedInOrderToCompletion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L225) |
| `RFC3748-4.1-9` | A single Type MUST be specified for each EAP Request or Response (S4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC3748OnePacketCarriesOneType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L248). **negative:** `unit/verify` [`TestRFC3748OnePacketCarriesOneType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L274) |
| `RFC3748-4.1-10` | An authenticator receiving a Response whose Identifier value does not match that of the currently outstanding Request MUST silently discard the Response (S4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestAuthenticatorDiscardsAResponseAnsweringNoOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L192). **negative:** `unit/verify` [`TestAuthenticatorProcessesAResponseAnsweringTheOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L213) |
| `RFC3748-4.1-11` | An EAP server receiving a Response not meeting these requirements MUST silently discard it. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestAuthenticatorDiscardsAResponseOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L278). **positive:** `unit/verify` [`TestRFC3748AuthenticatorDiscardsANakAfterTheInitialNonNakResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L169). **negative:** `unit/verify` [`TestAuthenticatorProcessesAResponseOfTheMethodType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L305) |
| `RFC3748-2.1-4` | Once a peer has sent a Response of the same Type as the initial Request, an authenticator MUST NOT send a Request of a different Type prior to completion of the final round of a given method (with the exception of a Notification-Request) and MUST NOT send a Request for an additional method of any Type after completion of the initial authentication method; a peer receiving such Requests MUST treat them as invalid, and silently discard them. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestPeerDiscardsARequestOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L328). **positive:** `unit/verify` [`TestRFC3748TheAuthenticatorSendsNoRequestOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L147). **negative:** `unit/verify` [`TestPeerProcessesARequestOfTheMethodType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L368). **negative:** `unit/verify` [`TestRFC3748TheAuthenticatorSendsNoRequestOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L165) |
| `RFC3748-4.2-15` | the peer MUST terminate the conversation and indicate failure to the lower layer. The peer MUST silently discard Success packets and MAY silently discard Failure packets. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748PeerDiscardsASuccessAfterItEndedTheSession`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L316). **negative:** `unit/verify` [`TestRFC3748PeerDiscardsASuccessAfterItEndedTheSession`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L341) |
| `RFC3748-4.2-10` | Success and Failure packets MUST NOT be sent by an EAP authenticator if the specification of the given method does not explicitly permit the method to finish at that point (S4.2) | MUST NOT | 4.2 | **positive:** `unit/verify` [`TestRFC3748NoTerminalPacketLeavesMidMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L94). **negative:** `unit/verify` [`TestRFC3748NoTerminalPacketLeavesMidMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L110) |
| `RFC3748-4.2-11` | Because the Success and Failure packets are not acknowledged, they are not retransmitted by the authenticator, and may be potentially lost. A peer MUST allow for this circumstance as described in this note. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748PeerConcludesFailureWithoutTheFailurePacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L238). **positive:** `unit/verify` [`TestRFC3748PeerOutlivesALostTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L284). **negative:** `unit/verify` [`TestRFC3748PeerOutlivesALostTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L255) |
| `RFC3748-4.2-12` | After the authenticator sends a failure result indication to the peer, regardless of the response from the peer, it MUST subsequently send a Failure packet (S4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748FailureFollowsTheFailureIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L129). **negative:** `unit/verify` [`TestRFC3748FailureFollowsTheFailureIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L155) |
| `RFC3748-4.2-13` | After the authenticator sends a success result indication to the peer and receives a success result indication from the peer, it MUST subsequently send a Success packet (S4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748SuccessFollowsBothSuccessIndications`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L177). **negative:** `unit/verify` [`TestRFC3748SuccessFollowsBothSuccessIndications`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L196) |
| `RFC3748-4.2-14` | If the peer attempts to authenticate to the authenticator and fails to do so, the authenticator MUST send a Failure packet and MUST NOT grant access by sending a Success packet (S4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC3748FailedAuthenticationIsRefusedNotGranted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L215). **negative:** `unit/verify` [`TestRFC3748FailedAuthenticationIsRefusedNotGranted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L231) |
| `RFC3748-7.10-5` | The MSK and EMSK MUST NOT be used directly to protect data (S7.10) | MUST NOT | 7.10 | **positive:** `unit/verify` [`TestRFC3748TheEAPMSKNeverKeysTheDataItProtects`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_msk_test.go#L114). **negative:** `unit/verify` [`TestRFC3748TheEAPMSKNeverKeysTheDataItProtects`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_msk_test.go#L148) |
| `RFC3748-7.10-6` | The EMSK is reserved for future use and MUST remain on the EAP peer and EAP server where it is derived; it MUST NOT be transported to, or shared with, additional parties, or used to derive any other keys. (S7.10) | MUST | 7.10 | **positive:** `unit/verify` [`TestRFC3748EAPTLSExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L160). **positive:** `unit/verify` [`TestRFC3748MSCHAPv2MSKIsTheRFC3079Derivation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L96). **positive:** `unit/verify` [`TestRFC3748TheEMSKStaysOnBothEndsThatDerivedIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L248). **positive:** `unit/verify` [`TestRFC3748TheMSCHAPv2EMSKStaysWhereItWasDerived`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L207). **negative:** `unit/verify` [`TestRFC3748TheEMSKIsNeverHandedOutward`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L286). **negative:** `unit/verify` [`TestRFC3748TheMSCHAPv2EMSKIsNeverHandedOutward`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L245) |
| `RFC3748-7.10-7` | Since EAP does not provide for explicit key lifetime negotiation, EAP peers, authenticators, and authentication servers MUST be prepared for situations in which one of the parties discards the key state, which remains valid on another party. (§7.10) | MUST | 7.10 | **positive:** `unit/verify` [`TestRFC3748AnExchangeOutlivesDiscardedKeyState`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_key_state_test.go#L54). **negative:** `unit/verify` [`TestRFC3748AnExchangeOutlivesDiscardedKeyState`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_key_state_test.go#L40) |
| `RFC3748-5-1` | Nak (Type 3) or Expanded Nak (Type 254) are valid only for Response packets, they MUST NOT be sent in a Request. (S5) | MUST NOT | 5 | **positive:** `unit/verify` [`TestRFC3748NoNAKInARequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L314). **negative:** `unit/verify` [`TestRFC3748NoNAKInARequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L324) |
| `RFC3748-5-2` | All EAP implementations MUST support Types 1-4, which are defined in this document (S5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC3748PeerSupportsTypesOneToFour`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L320). **negative:** `unit/verify` [`TestRFC3748PeerRefusesATypeOutsideOneToFour`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L391) |
| `RFC3748-5.2-1` | The peer MUST respond to a Notification Request with a Notification Response unless the EAP authentication method specification prohibits the use of Notification messages. (S5.2) | MUST | 5.2 | **positive:** `unit/verify` [`TestPeerAnswersANotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L89). **negative:** `unit/verify` [`TestPeerNeverNaksANotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L147) |
| `RFC3748-5.2-2` | In any case, a Nak Response MUST NOT be sent in response to a Notification Request. (S5.2) | MUST NOT | 5.2 | **positive:** `unit/verify` [`TestPeerNeverNaksANotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L153). **negative:** `unit/verify` [`TestPeerNaksAnAuthenticationTypeButNotANotification`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L179) |
| `RFC3748-5.3.1-1` | Where a peer receives a Request for an unacceptable authentication Type (4-253,255), or a peer lacking support for Expanded Types receives a Request for Type 254, a Nak Response (Type 3) MUST be sent (S5.3.1, S5.7) | MUST | 5.3.1 | **positive:** `unit/verify` [`TestPeerNaksAnExpandedTypeRequestWithALegacyNak`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L259). **positive:** `unit/verify` [`TestPeerNaksAnUnacceptableAuthenticationType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L140). **negative:** `unit/verify` [`TestPeerDoesNotNakATypeItHandles`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L179) |
| `RFC3748-5.3.1-2` | The Type-Data field of the Nak Response (Type 3) MUST contain one or more octets indicating the desired authentication Type(s), one octet per Type, or the value zero (0) to indicate no proposed alternative (S5.3.1) | MUST | 5.3.1 | **positive:** `unit/verify` [`TestPeerNaksAnUnacceptableAuthenticationType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L147). **negative:** `unit/verify` [`TestNakNamesTheConfiguredMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L230) |
| `RFC3748-5.3.1-3` | The Identifier field of a legacy Nak Response MUST match the Identifier field of the Request packet that it is sent in response to (S5.3.1) | MUST | 5.3.1 | **positive:** `unit/verify` [`TestNakIdentifierMatchesTheRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L289). **negative:** `unit/verify` [`TestNakIdentifierMatchesTheRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L304) |
| `RFC3748-5.3.1-4` | Since the legacy Nak Type is valid only in Responses and has very limited functionality, it MUST NOT be used as a general purpose error indication, such as for communication of error messages, or negotiation of parameters specific to a particular EAP method. (S5.3.1) | MUST NOT | 5.3.1 | **positive:** `unit/verify` [`TestPeerDoesNotNakAMethodError`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L324). **negative:** `unit/verify` [`TestPeerDoesNotNakAMethodError`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L347) |
| `RFC3748-5.4-1` | The Request contains a "challenge" message to the peer. A Response MUST be sent in reply to the Request. (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestRFC3748MD5ChallengeAnswersOnlyARequestThatCarriesOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L431). **positive:** `unit/verify` [`TestRFC3748MD5ChallengeRequestDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L117). **negative:** `unit/verify` [`TestRFC3748MD5ChallengeAnswersOnlyARequestThatCarriesOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L454) |
| `RFC3748-5.4-2` | EAP peer and EAP server implementations MUST support the MD5- Challenge mechanism. (S5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestRFC3748MD5ChallengeServerRefusesAWrongValue`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L472). **positive:** `unit/verify` [`TestRFC3748MD5ChallengeSupportedByBothRoles`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L239). **negative:** `unit/verify` [`TestRFC3748MD5ChallengeServerRefusesAWrongValue`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L490) |
| `RFC3748-5.1-2` | The Identity Response field MUST NOT be null terminated (S5.1) | MUST NOT | 5.1 | **positive:** `unit/verify` [`TestRFC3748IdentityResponseIsNotNullTerminated`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L367). **negative:** `unit/verify` [`TestRFC3748IdentityResponseIsNotNullTerminated`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L375) |
| `RFC3748-7.5-1` | If a per- packet MIC is employed within an EAP method, then peers, authentication servers, and authenticators not operating in pass- through mode MUST validate the MIC. (S7.5) | MUST | 7.5 | **positive:** `unit/verify` [`TestRFC3748EAPTLSValidatesItsPerPacketMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L475). **positive:** `unit/verify` [`TestRFC3748TheServerValidatesThePeersMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L572). **negative:** `unit/verify` [`TestRFC3748EAPTLSValidatesItsPerPacketMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L488). **negative:** `unit/verify` [`TestRFC3748TheServerValidatesThePeersMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L582) |
| `RFC3748-7.10-4` | EAP Methods deriving keys MUST provide for mutual authentication between the EAP peer and the EAP Server. (S7.10) | MUST | 7.10 | **positive:** `unit/verify` [`TestRFC3748KeyDerivingMethodAuthenticatesBothEnds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L508). **positive:** `unit/verify` [`TestRFC3748KeyDerivingMethodsAuthenticateThePeerToo`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L596). **negative:** `unit/verify` [`TestRFC3748KeyDerivingMethodAuthenticatesBothEnds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L523). **negative:** `unit/verify` [`TestRFC3748KeyDerivingMethodsAuthenticateThePeerToo`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L609) |
| `RFC3748-5.1-1` | EAP Methods SHOULD include a method-specific mechanism for obtaining the identity, so that they do not have to rely on the Identity Response. Identity Requests and Responses are sent in cleartext, so an attacker may snoop on the identity, or even modify or spoof identity exchanges. (§5.1) | SHOULD | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC3748-7.4-1` | This attack may be mitigated by the following measures: [a] Requiring mutual authentication within EAP tunneling mechanisms. (§7.4) | SHOULD | 7.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC3748-4.2-3` | To improve reliability, if a peer receives a lower layer success indication as defined in Section 7.2, it MAY conclude that a Success packet has been lost, and behave as if it had actually received a Success packet. (§3.4) | MAY | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC3748-2.3-2` | Network Access Server (NAS) devices (e.g., a switch or access point) do not have to understand each authentication method and MAY act as a pass-through agent for a backend authentication server. (§2) | MAY | 2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC3748-4.1-2`](#rfc3748-4.1-2) If a peer receives a valid duplicate Request for which it has already sent a Response, it MUST resend its original Response without reprocessing the Request. (S4.1) | {gap}, no test | a gap in proof. ze as the EAP peer is the IKE initiator, and its IKEv2 carrier stands in for this: a retransmitted IKE response is recognised by message ID and not re-processed, and on timeout the initiator resends the stored message holding its last EAP Response (sa.LastSentMsg, set in internal/component/ike/engine/fsm.go and multiple_auth.go), so the EAP peer never reprocesses a Request; no test shows a duplicate Request draws the original Response |
| [`RFC3748-2.3-1`](#rfc3748-2.3-1) Compliant pass- through authenticator implementations MUST by default forward EAP packets of any Type. (S2.3) | {gap}, no test | a gap in proof. ze never fills the pass-through role. The IKE engine's authenticator terminates the method itself (internal/component/ike/engine/eap_auth.go builds an eap.Session, internal/core/eap/eap.go) and holds no AAA back end to forward to. The RADIUS EAP path, internal/component/radius/authenticator_eap.go::authenticateEAPWith, runs internal/core/eap's PeerSession in process as the EAP peer, so every EAP packet it sends to the RADIUS server came out of that peer, and it forwards none from another node. The exclusion would be binds-another-role, which the gate presumes wrong (internal/le/rfc/artifact.go::ExclusionPresumedWrong), so the row stays a gap in proof until a test shows ze never forwards an EAP packet it did not produce |
| [`RFC3748-3.1-1`](#rfc3748-3.1-1) Lower layer transports for EAP MUST preserve ordering between a source and destination at a given priority level (the ordering guarantee provided by [IEEE-802]). (S3.1) | {gap}, no test | a gap in proof. ze's own IKEv2 carrier is the lower layer here, so ze fills the role: each EAP packet rides in an IKE_AUTH exchange, and the message ID sequencing in internal/component/ike/engine/msgid.go (SA.advanceMsgID, SA.advanceExpectedMsgID) delivers them in order, but no test ties that ordering to EAP |
| [`RFC3748-3.1-2`](#rfc3748-3.1-2) While EAP does not assume that the lower layer is reliable, it does rely on lower layer error detection (e.g., CRC, Checksum, MIC, etc.). (§3.1) | {gap}, no test | a gap in proof. ze's own IKEv2 carrier is the lower layer here, so ze fills the role: an EAP packet travels inside the IKEv2 Encrypted payload, whose integrity check in internal/component/ike/engine/auth.go::decryptSKPayload rejects a corrupted message before EAP sees it, but no test ties that check to EAP |
| [`RFC3748-3.1-3`](#rfc3748-3.1-3) EAP is capable of functioning on lower layers that provide an EAP MTU size of 1020 octets or greater. (§3.1) | {gap}, no test | a gap in proof. ze's own IKEv2 carrier is the lower layer here, so ze fills the role: it carries EAP packets inside IKEv2 messages over UDP, and EAP-TLS fragments its method data in 1024-octet pieces (internal/core/eap/eap_tls.go, eapTLSFragmentSize), so an EAP MTU of 1020 octets or more is expected, but no test shows the carrier passes an EAP packet of that size |
| [`RFC3748-5.7-1`](#rfc3748-5.7-1) An implementation that supports the Expanded attribute MUST treat EAP Types that are less than 256 equivalently, whether they appear as a single octet or as the 32-bit Vendor-Type within an Expanded Type where Vendor-Id is 0. (§5.7) | {gap}, no test | the condition is an optional feature ze does not implement, and no owner decision declines it. ze offers MD5-Challenge (4), EAP-TLS (13) and EAP-MSCHAPv2 (26), NewSession (internal/core/eap/eap.go) rejects every other type, and the codec never encodes or parses an Expanded Type (254) packet or its Vendor-Id; the peer only answers a Type 254 Request with the legacy Nak (PeerSession.naks, internal/core/eap/peer.go). The row stays a gap until ze supports Expanded Types or Thomas declines the feature |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC3748-4-1`](#rfc3748-4-1)

A message with the Length field set to a value larger than the number of received octets MUST be silently discarded. (S4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Clauses: a Length larger than the received octets; the message MUST be silently discarded. Both roles are driven through the engine's real entry points with an IKE layer that is valid (checksum verifies, generic header states the true length), so the one fault is the EAP Length. Authenticator (TestRFC3748AuthenticatorDiscardsAnOverlongEAPLength, handleResponderInbound): the overlong EAP Response leaves StateEAPInProgress and writes no datagram (rtxExpectSilence), then the real round-2 request at the same Message ID is processed and answered. Peer (TestRFC3748PeerDiscardsAnOverlongEAPLength, handleInbound): an overlong EAP Request on the first IKE_AUTH response and on round 2 leaves state, NextMsgID and LastSentMsg unchanged, then the real message is processed. Producer: wire/payload_eap.go returns ErrEAPLengthExceedsData, engine/eap_auth.go::eapMessageDiscarded, the three callers return before any state change. Both tests went red on the pre-fix code (StateDead). The four records are panic breaks of eapMessageDiscarded (reach only); the targeted discrimination is the pre-fix red. core/eap TestRFC3748PacketLengthDiscard still covers only the decode error.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748AuthenticatorDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L112) | unit/verify | mutant, verified |
| negative | [`TestRFC3748PeerDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L159) | unit/verify | mutant, verified |
| negative | [`TestRFC3748PacketLengthDiscard`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L83) | unit/verify | mutant, verified |
| positive | [`TestRFC3748AuthenticatorDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L113) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerDiscardsAnOverlongEAPLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_length_test.go#L160) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PacketLengthDiscard`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L76) | unit/verify | mutant, verified |

### [`RFC3748-4-2`](#rfc3748-4-2)

The Length field is two octets and indicates the length, in octets, of the EAP packet including the Code, Identifier, Length, and Data fields. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: a Request with Type and 3 data octets encodes to 8 octets with Length 8, and decodes back. Negative: the same packet with Length 4 (Data only) or 3 (Type-Data only) is refused by DecodePacket; a decoder reading Length as data length would accept both, so the pair discriminates the header-inclusive reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748LengthCountsTheWholePacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L375) | unit/verify | mutant, verified |
| negative | [`TestRFC3748MinimumPacketLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestRFC3748LengthCountsTheWholePacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L357) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MinimumPacketLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L92) | unit/verify | mutant, verified |

### [`RFC3748-2-1`](#rfc3748-2-1)

EAP is a 'lock step' protocol, so that other than the initial Request, a new Request cannot be sent prior to receiving a valid Response. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Single-polarity positive (row marker). TestRFC3748NoNewRequestBeforeAValidResponse: after Responses with another Identifier and another Type drew nil, only the peer's valid Response draws the next packet, under a new Identifier, and its replay draws nil (eap.go Session.Process Identifier check). The legacy TestRFC3748AuthenticatorLockStep tag still cannot fail on its own; the verdict rests on the new unit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC3748NoNewRequestBeforeAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L123) | unit/verify | mutant, verified |
| positive | [`TestRFC3748AuthenticatorLockStep`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L171) | unit/verify | mutant, verified |

### [`RFC3748-2-2`](#rfc3748-2-2)

other than the initial Request, a new Request cannot be sent prior to receiving a valid Response. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read RFC 3748 in full, especially Section 2 [3] (no new Request before a valid Response), Sections 2.2-2.3 role routing and 4.1 Identifier/Type validity, and every tagged unit. TestRFC3748AuthenticatorRequiresValidResponse now supplies a genuine matching Identity Response and requires a non-nil CodeRequest of TypeMSCHAPv2; it does not expect a wrong-role Request to draw Failure. TestRFC3748NoNewRequestBeforeAValidResponse separately supplies a wrong-Identifier Response and a wrong-Type Response while the Challenge is outstanding and requires nil for each; the real peer then answers the retained Challenge, requires a next packet with a changed Identifier if it is a Request, and requires nil on replay. Session.Process checks CodeResponse and the outstanding Identifier before state dispatch; handleMethod checks the configured Type before calling the method. The malformed method payload in the wrong-Identifier probe cannot independently satisfy its nil assertion: mschapv2Method.handleResponse returns Err on that short payload and Session.handleMethod would emit Failure, which the assertion rejects. The wrong-Type probe likewise reaches a non-nil Failure if the framework Type discard is removed. handleIdentity, handleMethod and finalRequest emit their next Requests only while processing the admitted Response; handleResponderEAP consumes nil as no output and forwards non-nil packets through sendResponderEAP. Retain enforced for this lock-step obligation; this source rejudgment is not an executed test or named-peer result.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748NoNewRequestBeforeAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L109) | unit/verify | mutant, verified |
| positive | [`TestRFC3748NoNewRequestBeforeAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L128) | unit/verify | mutant, verified |
| positive | [`TestRFC3748AuthenticatorRequiresValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L212) | unit/verify | mutant, verified |

### [`RFC3748-2.1-1`](#rfc3748-2.1-1)

the peer and authenticator MUST utilize only one authentication method (Type 4 or greater) within an EAP conversation (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Authenticator clause: TestRFC3748OneMethodPerConversation (a Type-13 Response once MS-CHAPv2 is active draws nil, no success; unproven, no record). Peer clause: TestRFC3748ThePeerKeepsToOneMethod: an EAP-TLS Request to a peer mid-MS-CHAPv2 is discarded (no Response, no Err), and the same peer then acks the MS-CHAPv2 Success with Type 26 and concludes. Records are whole-body panics of handleRequest, so Q2 for the discard is answered by reading, not by the record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748ThePeerKeepsToOneMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L229) | unit/verify | mutant, verified |
| negative | [`TestRFC3748OneMethodPerConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L233) | unit/verify | mutant, verified |
| positive | [`TestRFC3748ThePeerKeepsToOneMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L238) | unit/verify | mutant, verified |
| positive | [`TestRFC3748OneMethodPerConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L226) | unit/verify | mutant, verified |

### [`RFC3748-2.1-2`](#rfc3748-2.1-2)

However, the peer and authenticator MUST utilize only one authentication method (Type 4 or greater) within an EAP conversation, after which the authenticator MUST send a Success or Failure packet. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both clauses: every method Request of a full MS-CHAPv2 flight carries Type 26 (wantOneMethodRequests) and the flight ends in EAP-Success; the wrong-password flight also stays on Type 26 and ends in EAP-Failure with Succeeded false; after either result a Type-4 Response draws nil. Positive and negative are distinct inputs.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748OneMethodThenTheResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L210) | unit/verify | mutant, verified |
| negative | [`TestRFC3748MethodCompletionSendsResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L268) | unit/verify | mutant, verified |
| positive | [`TestRFC3748OneMethodThenTheResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L195) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MethodCompletionSendsResult`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L258) | unit/verify | mutant, verified |

### [`RFC3748-2.1-3`](#rfc3748-2.1-3)

A peer MUST NOT send a Nak (legacy or expanded) in reply to a Request after an initial non-Nak Response has been sent. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a peer answering a Request with a legacy or expanded Nak after its first non-Nak Response. TestRFC3748PeerNaksBeforeItCommitsToAMethod negative: after commitment a Type-40 Request must be Discarded and fails on res.Response != nil (any Response, so both Nak forms) or res.Err. Positive: before commitment the same Type-40 Request draws a legacy Nak naming MS-CHAPv2 (wantLegacyNak), so the discard is tied to commitment.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerNaksBeforeItCommitsToAMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L385) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerNaksBeforeItCommitsToAMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L372) | unit/verify | mutant, verified |

### [`RFC3748-4.1-1`](#rfc3748-4.1-1)

Responses MUST only be sent in reply to a valid Request and never be retransmitted on a timer. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 3748 Section 4.1 ("Responses MUST only be sent in reply to a valid Request and never be retransmitted on a timer."). Never retransmitted on a timer: TestRFC3748PeerNeverRetransmitsOnATimer and TestRFC3748PeerHasNoRetransmitTimer reflect on PeerSession (and package-local field types) for time.Timer, time.Ticker, or chan time.Time (none), verify Process is the only method returning *Packet or PeerResult, and confirm an early non-Request CodeSuccess after answering a Request draws Response==nil with Discarded==true. Only in reply to a valid Request: TestRFC3748PeerHasNoRetransmitTimer verifies valid Requests yield one Response per round, and TestRFC3748PeerAnswersNoInvalidRequest verifies invalid Requests (wrong method mid-method, method Request post-Success) draw Response==nil, Err==nil, Discarded==true while the valid Request in between draws a Response. All three carry verified mutant discrimination records on peer.go::Process and peer.go::handleRequest. Note: timerField does not walk func-typed callbacks (none exist on PeerSession).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerAnswersNoInvalidRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L201) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerNeverRetransmitsOnATimer`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_peer_timer_test.go#L29) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerHasNoRetransmitTimer`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L280) | unit/verify | mutant, verified |

### [`RFC3748-4.1-2`](#rfc3748-4.1-2)

If a peer receives a valid duplicate Request for which it has already sent a Response, it MUST resend its original Response without reprocessing the Request. (S4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3748-4.1-2, so there is no linked test.

### [`RFC3748-4.2-1`](#rfc3748-4.2-1)

Because the Success and Failure packets are not acknowledged, they are not retransmitted by the authenticator (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. {single-polarity: positive} carried on the row. Forbidden: the authenticator re-sending Success or Failure. TestRFC3748SuccessFailureNotRetransmitted fails on a non-nil packet from Process after a Failure (Nak path) and after a Success (full MS-CHAPv2 flight).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC3748SuccessFailureNotRetransmitted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L144) | unit/verify | mutant, verified |

### [`RFC3748-4.2-2`](#rfc3748-4.2-2)

Success and Failure packets MUST NOT contain additional data. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: Encode of a Success and of a Failure carrying Type 26 and Type-Data yields exactly code,id,00,04. Negative: a received Success/Failure whose Length covers 3 data octets is delivered with Type 0 and nil Type-Data (DecodePacket). The sender obligation is fully proven by the exact 4-octet encode; the neighbouring Request-needs-Type arm is untagged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748SuccessAndFailureCarryNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L341) | unit/verify | mutant, verified |
| positive | [`TestRFC3748SuccessAndFailureCarryNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L332) | unit/verify | mutant, verified |
| positive | [`TestRFC3748SuccessFailureFormat`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L113) | unit/verify | mutant, verified |

### [`RFC3748-4.2-4`](#rfc3748-4.2-4)

The Identifier field MUST match the Identifier field of the Response packet that it is sent in response to. (S4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read the full RFC 3748 text and Section 4.2 Identifier rule, all four tagged test units, Session.Process/handleIdentity/handleMethod/finalRequest/failure, and the real MS-CHAPv2 producer and peer routing. The sender-only single-polarity annotation remains appropriate: the forbidden outcome is a terminal packet whose Identifier differs from the Response it answers, not a receiver acceptance rule. TestFailureIdentifierMatchesResponse now drives real wrong credentials through the method Failure Request, the peer acknowledgement and stateLastWord, requires CodeFailure within eight rounds, and compares its Identifier exactly with that actual acknowledgement Response (the previous refused-code 0x42 fixture no longer describes this unit). TestFailureIdentifierMatchesResponseOnNAK pins CodeFailure and Identifier 0x7E; TestIdentityFailureIdentifierMatchesResponse pins CodeFailure and 0x11 on the existing identity refusal branch; TestSuccessIdentifierMatchesResponse pins CodeSuccess and 0x5A on the Done branch. These assertions reject the former terminal Identifier increment. failure copies answered.Identifier, and the Done arm stamps response.Identifier; the IKE consumer forwards both terminal packet kinds without changing the EAP Identifier. The malformed identity fixture is evidence only for the Identifier on that existing terminal branch, not proof that emitting Failure for a wrong Type complies with the separate Section 4.1 discard obligation. Retain enforced for the scoped sender Identifier rule, with no live interop or test-execution claim.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestFailureIdentifierMatchesResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L24) | unit/verify | not verified |
| positive | [`TestFailureIdentifierMatchesResponseOnNAK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L59) | unit/verify | mutant, verified |
| positive | [`TestIdentityFailureIdentifierMatchesResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L94) | unit/verify | not verified |
| positive | [`TestSuccessIdentifierMatchesResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L163) | unit/verify | not verified |

### [`RFC3748-2.3-1`](#rfc3748-2.3-1)

Compliant pass- through authenticator implementations MUST by default forward EAP packets of any Type. (S2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3748-2.3-1, so there is no linked test.

### [`RFC3748-3.1-1`](#rfc3748-3.1-1)

Lower layer transports for EAP MUST preserve ordering between a source and destination at a given priority level (the ordering guarantee provided by [IEEE-802]). (S3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3748-3.1-1, so there is no linked test.

### [`RFC3748-3.1-2`](#rfc3748-3.1-2)

While EAP does not assume that the lower layer is reliable, it does rely on lower layer error detection (e.g., CRC, Checksum, MIC, etc.). (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3748-3.1-2, so there is no linked test.

### [`RFC3748-3.1-3`](#rfc3748-3.1-3)

EAP is capable of functioning on lower layers that provide an EAP MTU size of 1020 octets or greater. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3748-3.1-3, so there is no linked test.

### [`RFC3748-5.7-1`](#rfc3748-5.7-1)

An implementation that supports the Expanded attribute MUST treat EAP Types that are less than 256 equivalently, whether they appear as a single octet or as the 32-bit Vendor-Type within an Expanded Type where Vendor-Id is 0. (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3748-5.7-1, so there is no linked test.

### [`RFC3748-7.10-2`](#rfc3748-7.10-2)

an EAP method supporting key derivation MUST export a Master Session Key (MSK) of at least 64 octets, and an Extended Master Session Key (EMSK) of at least 64 octets. (§7.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-27 independently against RFC 3748 Section 7.10 (rfc/full/rfc3748.txt): "an EAP method supporting key derivation MUST export a Master Session Key (MSK) of at least 64 octets, and an Extended Master Session Key (EMSK) of at least 64 octets." TestRFC3748NoEMSKWithoutACompletedExport and emskExchange added matching ServerIdentity="eap-tls-server" (with AllowedIdentities=["eap-tls-client"] on serverConfig). Positive units still assert exact 64-octet MSK and EMSK derivation matching the TLS 1.2/1.3 export on EAP-TLS and HKDF/RFC 3079 on MS-CHAPv2; negative units still assert zero EMSK/MSK on untrusted-CA refusal and on refused TLS 1.2 export. Verdict stands: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748NoEMSKWithoutACompletedExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L194) | unit/verify | mutant, verified |
| negative | [`TestRFC3748NoMSCHAPv2EMSKWithoutASuccessfulExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L154) | unit/verify | mutant, verified |
| positive | [`TestRFC3748EAPTLSExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L110) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MSCHAPv2ExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L92) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MSCHAPv2MSKIsTheRFC3079Derivation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L91) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MSKSize`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_test.go#L328) | unit/verify | mutant, verified |

### [`RFC3748-4-4`](#rfc3748-4-4)

Octets outside the range of the Length field should be treated as Data Link Layer padding and MUST be ignored upon reception. (S4, S4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: an Identity Response with 3 octets past Length decodes with Type-Data 'user', and Session.Process records identity 'user' and draws the method Request. Negative: the same octets with Length raised to cover them are delivered as 'userXYZ', so the positive reads the Length field, not the buffer. Distinct inputs, unlike the legacy TestRFC3748LengthBoundsTypeData pair.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PaddingPastLengthIsNotData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L414) | unit/verify | mutant, verified |
| negative | [`TestRFC3748LengthBoundsTypeData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L119) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PaddingPastLengthIsNotData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L393) | unit/verify | mutant, verified |
| positive | [`TestRFC3748LengthBoundsTypeData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L107) | unit/verify | mutant, verified |

### [`RFC3748-4.1-3`](#rfc3748-4.1-3)

The Identifier field MUST be the same if a Request packet is retransmitted due to a timeout while waiting for a Response. Any new (non-retransmission) Requests MUST modify the Identifier field. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Clause 2 (new Requests modify the Identifier): TestRFC3748NewRequestChangesIdentifier, each Request differs from the one before and no Identifier repeats in the exchange. Clause 1 (a retransmitted Request keeps the Identifier): Ze runs no EAP-layer retransmission timer (IKEv2 carries EAP and the IKE initiator retransmits), so the retransmission path is the replay of the cached IKE_AUTH response; TestEapRtxResponderReplaysCachedResponseMidEAP asserts the EAP Request re-sent on a retransmitted IKE_AUTH is byte-identical to the first, so its Identifier is unchanged, while a rebuild cannot match (fresh CBC IV). Record: revert responder.go::replayCachedResponse.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748NewRequestChangesIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L148) | unit/verify | mutant, verified |
| positive | [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L99) | unit/verify | mutant, verified |
| positive | [`TestRFC3748NewRequestChangesIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L137) | unit/verify | mutant, verified |

### [`RFC3748-4.1-4`](#rfc3748-4.1-4)

The Identifier field of the Response MUST match that of the currently outstanding Request. (S4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a peer Response whose Identifier differs from the outstanding Request's. TestRFC3748ResponseEchoesRequestIdentifier fails on resp.Identifier != requests[i].Identifier for every Response of a full MS-CHAPv2 flight, and on an unusual Identifier 0xC3 not echoed (catches a peer that counts or uses a constant).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748ResponseEchoesRequestIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L180) | unit/verify | mutant, verified |
| positive | [`TestRFC3748ResponseEchoesRequestIdentifier`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L169) | unit/verify | not verified |

### [`RFC3748-4.1-5`](#rfc3748-4.1-5)

The Type field of a Response MUST either match that of the Request, or correspond to a legacy or Expanded Nak (see Section 5.3) indicating that a Request Type is unacceptable to the peer. (S4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Clauses: the Response Type matches the Request; or it is a Nak for an unacceptable Type. Clause 1: resp.Type != requests[i].Type fails over the flight. Clause 2 and the forbidden case (answering an unacceptable Type with a non-Nak): a Type-99 Request fails on res.Err, no Response, Response.Type != TypeNAK, or Type-Data != [MS-CHAPv2].

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748ResponseTypeMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L217) | unit/verify | mutant, verified |
| positive | [`TestRFC3748ResponseTypeMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L206) | unit/verify | mutant, verified |

### [`RFC3748-4.2-5`](#rfc3748-4.2-5)

On the peer, once the method completes unsuccessfully (that is, either the authenticator sends a failure result indication, or the peer decides that it does not want to continue the conversation, possibly after sending a failure result indication), the peer MUST terminate the conversation and indicate failure to the lower layer. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both triggers: authenticator failure indication on TestRFC3748PeerEndsAnUnsuccessfulConversation (unproven legacy); peer-decides trigger on TestRFC3748PeerEndsAConversationItRefuses: a wrong Authenticator Response gives Err, no ack, a following EAP-Success concludes nothing with zero MSK and Succeeded false (peer.go handleMSCHAPv2Success sets peerStateFailed, Process discards). Negative: the matching value is acked and concludes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerEndsAConversationItRefuses`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L315) | unit/verify | mutant, verified |
| negative | [`TestRFC3748PeerEndsAnUnsuccessfulConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L266) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerEndsAConversationItRefuses`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L286) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerEndsAnUnsuccessfulConversation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L251) | unit/verify | mutant, verified |

### [`RFC3748-4.2-6`](#rfc3748-4.2-6)

If the authenticator has not sent a result indication, and the peer is willing to continue the conversation, the peer waits for a Success or Failure packet once the method completes, and MUST NOT silently discard either of them. (S4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: the waiting peer silently discarding the Success or the Failure. Success: peerFinal.Done false or an all-zero MSK fails. Failure: peerFinal.Err nil or Done true fails. Both packets of the quoted 'either of them' are covered.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerActsOnTheTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L297) | unit/verify | not verified |
| positive | [`TestRFC3748PeerActsOnTheTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L285) | unit/verify | mutant, verified |

### [`RFC3748-4-5`](#rfc3748-4-5)

Since EAP only defines Codes 1-4, EAP packets with other codes MUST be silently discarded by both authenticators and peers. (S4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 3748 Section 4: 'Since EAP only defines Codes 1-4, EAP packets with other codes MUST be silently discarded by both authenticators and peers.' Of the cited producers only engine/responder.go::handleResponderInbound changed, and only in its StateSAInitReceived arm, which hands the datagram to resendResponderSAInit for a comparison. No EAP packet passes there. The StateEAPInProgress arm, handleResponderEAP, handleEAPResponse, openProtected and both Process functions read as before. Proven: Codes 0, 5 and 255 are discarded by the authenticator (Session.Process) and by the peer (PeerSession.Process) with no answer, no round counted and no state, Message ID or timer changed, twenty-one times over in each round through real IKE_AUTH messages, and the next valid packet is then taken and the exchange ends with matching keys. The records break the Code comparison and the silence in each of the two functions. All tagged units are unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEngineDiscardedEAPCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_discard_admission_test.go#L25) | unit/verify | mutant, verified |
| negative | [`TestRFC3748UndefinedCodesAreSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L263) | unit/verify | mutant, verified |
| negative | [`TestRFC3748DiscardedCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_role_budget_test.go#L13) | unit/verify | mutant, verified |
| positive | [`TestEngineDiscardedEAPCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_eap_discard_admission_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestRFC3748UndefinedCodesAreSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L223) | unit/verify | mutant, verified |
| positive | [`TestRFC3748DiscardedCodesPreserveExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_role_budget_test.go#L12) | unit/verify | mutant, verified |

### [`RFC3748-4.2-7`](#rfc3748-4.2-7)

By default, an EAP peer MUST silently discard a "canned" Success packet (a Success packet sent immediately upon connection). (S4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: acting on a Success sent at connection. A Success on a fresh peer fails on eapdWantDiscarded, on Succeeded(), and if the following Identity Request is no longer answered. Positive: the same Success at method end must conclude Done with a non-zero MSK.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerDiscardsACannedSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L103) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerDiscardsACannedSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L82) | unit/verify | mutant, verified |

### [`RFC3748-4.2-8`](#rfc3748-4.2-8)

A peer EAP implementation receiving a Success or Failure packet where sending one is not explicitly permitted MUST silently discard it. (S4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both halves. Success: TestRFC3748PeerDiscardsASuccessTheMethodDoesNotPermitYet. Failure: TestRFC3748PeerDiscardsAFailureWhereNoneIsPermitted: after both success indications an EAP-Failure is discarded (no Err, no Response) and the following EAP-Success still concludes; mid-method, where Failure is permitted, the same packet yields ErrEAPFailure and is not discarded (peer.go Process CodeFailure arm).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerDiscardsAFailureWhereNoneIsPermitted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L270) | unit/verify | mutant, verified |
| negative | [`TestRFC3748PeerDiscardsASuccessTheMethodDoesNotPermitYet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L145) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerDiscardsAFailureWhereNoneIsPermitted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L258) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerDiscardsASuccessTheMethodDoesNotPermitYet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L132) | unit/verify | mutant, verified |

### [`RFC3748-4.2-9`](#rfc3748-4.2-9)

On the peer, after success result indications have been exchanged by both sides, a Failure packet MUST be silently discarded (S4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerDiscardsAFailureAfterMutualSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L199) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerDiscardsAFailureAfterMutualSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L178) | unit/verify | mutant, verified |

### [`RFC3748-2-3`](#rfc3748-2-3)

The authenticator MUST NOT send a Success or Failure packet when retransmitting or when it fails to get a response from the peer (S2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748NoTerminalPacketWhileTheRequestStands`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_retransmission_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestRFC3748NoTerminalPacketWhileTheRequestStands`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_retransmission_test.go#L33) | unit/verify | mutant, verified |

### [`RFC3748-2.2-1`](#rfc3748-2.2-1)

Given these considerations, the Success, Failure, Nak Response(s), and Notification Request/Response messages MUST NOT be used to carry data destined for delivery to other EAP methods. (S2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. All four message kinds asserted at the receiver and the composer: a Nak Response carrying a desired-Type list ends the exchange with EAP-Failure and reaches no method (recording/tap method sees nothing), Success and Failure encode to their four octets, the peer's Notification Response carries zero octets of Type-Data, ze's authenticator sends no Notification Request, and an injected Notification carrying MS-CHAPv2 result bytes does not advance the method. A live Response of the method Type reaches the method with its Type-Data (control arm), so the silence is not a dead method layer. Every unit now carries an observed-red record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748FrameworkMessagesReachNoMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L330) | unit/verify | mutant, verified |
| negative | [`TestRFC3748NoFrameworkMessageReachesAnEAPMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L214) | unit/verify | mutant, verified |
| negative | [`TestRFC3748ANotificationRequestCarriesNothingToTheMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L303) | unit/verify | mutant, verified |
| positive | [`TestRFC3748FrameworkMessagesReachNoMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L292) | unit/verify | mutant, verified |
| positive | [`TestRFC3748NoFrameworkMessageReachesAnEAPMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L181) | unit/verify | mutant, verified |
| positive | [`TestRFC3748TheAuthenticatorSendsNoNotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L281) | unit/verify | mutant, verified |

### [`RFC3748-4.1-6`](#rfc3748-4.1-6)

Additional Request packets MUST be sent until a valid Response packet is received, an optional retry counter expires, or a lower layer failure indication is received (S4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPAuthenticatorRetransmitsUntilValidResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L144) | unit/verify | mutant, verified |
| negative | [`TestRFC3748OutstandingRequestStandsUntilAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L141) | unit/verify | not verified |
| positive | [`TestEAPAuthenticatorRetransmitsUntilValidResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L142) | unit/verify | mutant, verified |
| positive | [`TestRFC3748OutstandingRequestStandsUntilAValidResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L126) | unit/verify | not verified |

### [`RFC3748-4.1-7`](#rfc3748-4.1-7)

The peer MUST send a Response packet in reply to a valid Request packet (S4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerAnswersOnlyAValidRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L179) | unit/verify | not verified |
| negative | [`TestRFC3748PeerAnswersAValidRequestAndDiscardsAnInvalidOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L117) | unit/verify | not verified |
| positive | [`TestRFC3748PeerAnswersOnlyAValidRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L163) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerAnswersAValidRequestAndDiscardsAnInvalidOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L100) | unit/verify | not verified |

### [`RFC3748-4.1-8`](#rfc3748-4.1-8)

Requests MUST be processed in the order that they are received, and MUST be processed to their completion before inspecting the next Request (S4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748RequestsAreProcessedInOrderToCompletion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L225) | unit/verify | not verified |
| negative | [`TestRFC3748PeerReadsEachRequestAgainstItsPredecessors`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L157) | unit/verify | mutant, verified |
| positive | [`TestRFC3748RequestsAreProcessedInOrderToCompletion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L208) | unit/verify | not verified |
| positive | [`TestRFC3748PeerReadsEachRequestAgainstItsPredecessors`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_ordering_test.go#L140) | unit/verify | not verified |

### [`RFC3748-4.1-9`](#rfc3748-4.1-9)

A single Type MUST be specified for each EAP Request or Response (S4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748OnePacketCarriesOneType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L274) | unit/verify | not verified |
| positive | [`TestRFC3748OnePacketCarriesOneType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_lockstep_test.go#L248) | unit/verify | mutant, verified |

### [`RFC3748-4.1-10`](#rfc3748-4.1-10)

An authenticator receiving a Response whose Identifier value does not match that of the currently outstanding Request MUST silently discard the Response (S4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAuthenticatorProcessesAResponseAnsweringTheOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L213) | unit/verify | not verified |
| positive | [`TestAuthenticatorDiscardsAResponseAnsweringNoOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_identifier_test.go#L192) | unit/verify | mutant, verified |

### [`RFC3748-4.1-11`](#rfc3748-4.1-11)

An EAP server receiving a Response not meeting these requirements MUST silently discard it. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both 'these requirements' asserted at the authenticator: a Response of another Type draws nil and does not complete the exchange (exact nil, Succeeded false), a Nak after the initial non-Nak Response is discarded and the method still concludes; the method-Type control Response is processed to EAP-Success, so the discard is the Type check, not a refusal of every Response. All three units carry observed-red records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAuthenticatorProcessesAResponseOfTheMethodType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L305) | unit/verify | mutant, verified |
| positive | [`TestAuthenticatorDiscardsAResponseOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L278) | unit/verify | mutant, verified |
| positive | [`TestRFC3748AuthenticatorDiscardsANakAfterTheInitialNonNakResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L169) | unit/verify | mutant, verified |

### [`RFC3748-2.1-4`](#rfc3748-2.1-4)

Once a peer has sent a Response of the same Type as the initial Request, an authenticator MUST NOT send a Request of a different Type prior to completion of the final round of a given method (with the exception of a Notification-Request) and MUST NOT send a Request for an additional method of any Type after completion of the initial authentication method; a peer receiving such Requests MUST treat them as invalid, and silently discard them. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Authenticator MUST NOTs: every Request of a completed MS-CHAPv2 flight is Type 26 and a Type-13 Response after EAP-Success draws nil (no additional method); mid-method a Type-13 Response draws nil and the MS-CHAPv2 method continues with a Type-26 Request. Peer clause: TestPeerDiscardsARequestOfAnotherType (record); TestAuthenticatorProcessesAResponseOfTheMethodType is an unproven control. Ze's authenticator holds one configured method, so the mid-method provocation is the reachable violation.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748TheAuthenticatorSendsNoRequestOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L165) | unit/verify | mutant, verified |
| negative | [`TestPeerProcessesARequestOfTheMethodType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L368) | unit/verify | mutant, verified |
| positive | [`TestRFC3748TheAuthenticatorSendsNoRequestOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L147) | unit/verify | mutant, verified |
| positive | [`TestPeerDiscardsARequestOfAnotherType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_discard_test.go#L328) | unit/verify | mutant, verified |

### [`RFC3748-4.2-15`](#rfc3748-4.2-15)

the peer MUST terminate the conversation and indicate failure to the lower layer. The peer MUST silently discard Success packets and MAY silently discard Failure packets. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Clauses: the peer terminates and indicates failure; MUST silently discard Success (the Failure discard is a MAY). Termination: the EAP-Failure fails unless res.Err is ErrEAPFailure. Success discard: a later Success fails on !Discarded, Done, a non-zero MSK or Succeeded(). Positive: a completed peer concludes on the Success (Done false or Discarded fails).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerDiscardsASuccessAfterItEndedTheSession`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L341) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerDiscardsASuccessAfterItEndedTheSession`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L316) | unit/verify | mutant, verified |

### [`RFC3748-4.2-10`](#rfc3748-4.2-10)

Success and Failure packets MUST NOT be sent by an EAP authenticator if the specification of the given method does not explicitly permit the method to finish at that point (S4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748NoTerminalPacketLeavesMidMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L110) | unit/verify | mutant, verified |
| positive | [`TestRFC3748NoTerminalPacketLeavesMidMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L94) | unit/verify | mutant, verified |

### [`RFC3748-4.2-11`](#rfc3748-4.2-11)

Because the Success and Failure packets are not acknowledged, they are not retransmitted by the authenticator, and may be potentially lost. A peer MUST allow for this circumstance as described in this note. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both halves of the note. Lost Success: the peer does not conclude before it, discards strays, concludes on the late Success. Lost Failure (TestRFC3748PeerConcludesFailureWithoutTheFailurePacket): after the MS-CHAPv2 failure indication is acknowledged and the EAP-Failure is dropped, a forged EAP-Success or a stray Request ends with ErrEAPFailure, not Done, no MSK, no Response; the producer parks pendingErr in handleMSCHAPv2Failure, and without it the forged Success would be silently discarded and the test fails. Every tagged unit carries a record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerOutlivesALostTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L255) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerConcludesFailureWithoutTheFailurePacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L238) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerOutlivesALostTerminalPacket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L284) | unit/verify | mutant, verified |

### [`RFC3748-4.2-12`](#rfc3748-4.2-12)

After the authenticator sends a failure result indication to the peer, regardless of the response from the peer, it MUST subsequently send a Failure packet (S4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748FailureFollowsTheFailureIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L155) | unit/verify | mutant, verified |
| positive | [`TestRFC3748FailureFollowsTheFailureIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L129) | unit/verify | mutant, verified |

### [`RFC3748-4.2-13`](#rfc3748-4.2-13)

After the authenticator sends a success result indication to the peer and receives a success result indication from the peer, it MUST subsequently send a Success packet (S4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748SuccessFollowsBothSuccessIndications`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L196) | unit/verify | mutant, verified |
| positive | [`TestRFC3748SuccessFollowsBothSuccessIndications`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L177) | unit/verify | mutant, verified |

### [`RFC3748-4.2-14`](#rfc3748-4.2-14)

If the peer attempts to authenticate to the authenticator and fails to do so, the authenticator MUST send a Failure packet and MUST NOT grant access by sending a Success packet (S4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748FailedAuthenticationIsRefusedNotGranted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L231) | unit/verify | mutant, verified |
| positive | [`TestRFC3748FailedAuthenticationIsRefusedNotGranted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_result_indication_test.go#L215) | unit/verify | mutant, verified |

### [`RFC3748-7.10-5`](#rfc3748-7.10-5)

The MSK and EMSK MUST NOT be used directly to protect data (S7.10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748TheEAPMSKNeverKeysTheDataItProtects`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_msk_test.go#L148) | unit/verify | mutant, verified |
| positive | [`TestRFC3748TheEAPMSKNeverKeysTheDataItProtects`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3748_msk_test.go#L114) | unit/verify | mutant, verified |

### [`RFC3748-7.10-6`](#rfc3748-7.10-6)

The EMSK is reserved for future use and MUST remain on the EAP peer and EAP server where it is derived; it MUST NOT be transported to, or shared with, additional parties, or used to derive any other keys. (S7.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. EAP-TLS side now closed: TestRFC3748EAPTLSExportsASixtyFourOctetEMSK asserts the MSK equals export octets 0-63 exactly, TLS 1.2 and 1.3, so an MSK hashed from or mixed with the EMSK fails; MS-CHAPv2 MSK asserted octet by octet from the MPPE MasterKey alone. Remain-on-both-ends: the EMSK is held on both ends and appears in no outward value or wire octet (negatives on both methods). All units recorded.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748TheEMSKIsNeverHandedOutward`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L286) | unit/verify | mutant, verified |
| negative | [`TestRFC3748TheMSCHAPv2EMSKIsNeverHandedOutward`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L245) | unit/verify | mutant, verified |
| positive | [`TestRFC3748EAPTLSExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L160) | unit/verify | mutant, verified |
| positive | [`TestRFC3748TheEMSKStaysOnBothEndsThatDerivedIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L248) | unit/verify | mutant, verified |
| positive | [`TestRFC3748TheMSCHAPv2EMSKStaysWhereItWasDerived`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_mschapv2_emsk_test.go#L207) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MSCHAPv2MSKIsTheRFC3079Derivation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_remaining_clause_test.go#L96) | unit/verify | mutant, verified |

### [`RFC3748-7.10-7`](#rfc3748-7.10-7)

Since EAP does not provide for explicit key lifetime negotiation, EAP peers, authenticators, and authentication servers MUST be prepared for situations in which one of the parties discards the key state, which remains valid on another party. (§7.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: an exchange that fails when one party discarded key state the other still holds. With the authenticator's ticket keys discarded and a peer offering the stale ticket, resumption on either side fails the test (lines 67, 70) and the new MSK must differ from the kept-state MSK; control: with the state kept, both sides resume (lines 48, 51).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748AnExchangeOutlivesDiscardedKeyState`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_key_state_test.go#L40) | unit/verify | mutant, verified |
| positive | [`TestRFC3748AnExchangeOutlivesDiscardedKeyState`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_key_state_test.go#L54) | unit/verify | mutant, verified |

### [`RFC3748-5-1`](#rfc3748-5-1)

Nak (Type 3) or Expanded Nak (Type 254) are valid only for Response packets, they MUST NOT be sent in a Request. (S5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The full EAP MS-CHAPv2 exchange inspects each outgoing Request for the two Nak types forbidden by RFC 3748 section 5. After an incoming Nak the test now checks explicitly for a forbidden Request before requiring the terminating Failure. An unexpected Type 3 Request fails that assertion directly.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748NoNAKInARequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L324) | unit/verify | mutant, verified |
| positive | [`TestRFC3748NoNAKInARequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L314) | unit/verify | not verified |

### [`RFC3748-5-2`](#rfc3748-5-2)

All EAP implementations MUST support Types 1-4, which are defined in this document (S5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748PeerRefusesATypeOutsideOneToFour`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L391) | unit/verify | mutant, verified |
| positive | [`TestRFC3748PeerSupportsTypesOneToFour`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L320) | unit/verify | mutant, verified |

### [`RFC3748-5.2-1`](#rfc3748-5.2-1)

The peer MUST respond to a Notification Request with a Notification Response unless the EAP authentication method specification prohibits the use of Notification messages. (S5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: no Notification Response to a Notification Request (the prohibiting-method exception applies to no method Ze runs). wantNotificationResponse fails in the identity state, on a 4000-octet message, on a zero-length and a non-UTF-8 message, and res.Discarded fails; the identity exchange must continue afterwards.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPeerNeverNaksANotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L147) | unit/verify | mutant, verified |
| positive | [`TestPeerAnswersANotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L89) | unit/verify | mutant, verified |

### [`RFC3748-5.2-2`](#rfc3748-5.2-2)

In any case, a Nak Response MUST NOT be sent in response to a Notification Request. (S5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Nak answering a Notification Request. wantNotificationResponse (Type 2 Response) fails on each malformed Notification Request; the same peer Naks a Type-40 Request (Response.Type != TypeNAK fails) and then answers a Notification with a Notification Response, so the Notification path is distinguished from the Nak path.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPeerNaksAnAuthenticationTypeButNotANotification`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L179) | unit/verify | mutant, verified |
| positive | [`TestPeerNeverNaksANotificationRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_notification_test.go#L153) | unit/verify | mutant, verified |

### [`RFC3748-5.3.1-1`](#rfc3748-5.3.1-1)

Where a peer receives a Request for an unacceptable authentication Type (4-253,255), or a peer lacking support for Expanded Types receives a Request for Type 254, a Nak Response (Type 3) MUST be sent (S5.3.1, S5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPeerDoesNotNakATypeItHandles`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L179) | unit/verify | mutant, verified |
| positive | [`TestPeerNaksAnExpandedTypeRequestWithALegacyNak`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L259) | unit/verify | mutant, verified |
| positive | [`TestPeerNaksAnUnacceptableAuthenticationType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L140) | unit/verify | mutant, verified |

### [`RFC3748-5.3.1-2`](#rfc3748-5.3.1-2)

The Type-Data field of the Nak Response (Type 3) MUST contain one or more octets indicating the desired authentication Type(s), one octet per Type, or the value zero (0) to indicate no proposed alternative (S5.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNakNamesTheConfiguredMethod`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L230) | unit/verify | mutant, verified |
| positive | [`TestPeerNaksAnUnacceptableAuthenticationType`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L147) | unit/verify | mutant, verified |

### [`RFC3748-5.3.1-3`](#rfc3748-5.3.1-3)

The Identifier field of a legacy Nak Response MUST match the Identifier field of the Request packet that it is sent in response to (S5.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNakIdentifierMatchesTheRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L304) | unit/verify | mutant, verified |
| positive | [`TestNakIdentifierMatchesTheRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L289) | unit/verify | mutant, verified |

### [`RFC3748-5.3.1-4`](#rfc3748-5.3.1-4)

Since the legacy Nak Type is valid only in Responses and has very limited functionality, it MUST NOT be used as a general purpose error indication, such as for communication of error messages, or negotiation of parameters specific to a particular EAP method. (S5.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Nak used as an error indication. A truncated MS-CHAPv2 Challenge must return the method error with no Response (res.Response != nil fails, so no Nak carries it); control: the same peer Naks an unacceptable Type 40 (wantLegacyNak).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPeerDoesNotNakAMethodError`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L347) | unit/verify | mutant, verified |
| positive | [`TestPeerDoesNotNakAMethodError`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_nak_test.go#L324) | unit/verify | mutant, verified |

### [`RFC3748-5.4-1`](#rfc3748-5.4-1)

The Request contains a "challenge" message to the peer. A Response MUST be sent in reply to the Request. (§5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: the peer answers ze's MD5-Challenge Request with a Type-4 Response carrying the Request's Identifier and the MD5 value computed outside the package. Negative: a Type-4 Request carrying no challenge (Value-Size 0, or no Type-Data) violates the row's first sentence and draws no Response and an error. The Identity Requery tag was removed; its orphan record is the stale entry rfc check reports.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748MD5ChallengeAnswersOnlyARequestThatCarriesOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L454) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MD5ChallengeAnswersOnlyARequestThatCarriesOne`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L431) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MD5ChallengeRequestDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L117) | unit/verify | mutant, verified |

### [`RFC3748-5.4-2`](#rfc3748-5.4-2)

EAP peer and EAP server implementations MUST support the MD5- Challenge mechanism. (S5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: ze's peer and ze's server run Type 4 to EAP-Success and peer Done (two units). Negative: a peer holding another secret draws EAP-Failure and Succeeded false, so a server that accepts any Type-4 Response (no real support of the mechanism) goes red. The configured-method Nak unit is no longer tagged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748MD5ChallengeServerRefusesAWrongValue`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L490) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MD5ChallengeServerRefusesAWrongValue`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L472) | unit/verify | mutant, verified |
| positive | [`TestRFC3748MD5ChallengeSupportedByBothRoles`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_md5challenge_test.go#L239) | unit/verify | mutant, verified |

### [`RFC3748-5.1-2`](#rfc3748-5.1-2)

The Identity Response field MUST NOT be null terminated (S5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748IdentityResponseIsNotNullTerminated`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L375) | unit/verify | not verified |
| positive | [`TestRFC3748IdentityResponseIsNotNullTerminated`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L367) | unit/verify | mutant, verified |

### [`RFC3748-7.5-1`](#rfc3748-7.5-1)

If a per- packet MIC is employed within an EAP method, then peers, authentication servers, and authenticators not operating in pass- through mode MUST validate the MIC. (S7.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-27 independently against RFC 3748 Section 7.5 (rfc/full/rfc3748.txt): "If a per-packet MIC is employed within an EAP method, then peers, authentication servers, and authenticators not operating in pass-through mode MUST validate the MIC." Both tagged units (TestRFC3748EAPTLSValidatesItsPerPacketMIC on peer, TestRFC3748TheServerValidatesThePeersMIC on server) only added matching ServerIdentity="eap-tls-server" (and serverConfig Added AllowedIdentities=["eap-tls-client"]) to satisfy RFC 5216 Section 5.3. Clean exchanges still complete with EAP-Success; single-octet in-flight tampering of server or peer TLS records still fails record integrity without completion or EAP-Success, unconfounded by identity checks. Ze has no pass-through mode. Verdict stands: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748TheServerValidatesThePeersMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L582) | unit/verify | mutant, verified |
| negative | [`TestRFC3748EAPTLSValidatesItsPerPacketMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L488) | unit/verify | mutant, verified |
| positive | [`TestRFC3748TheServerValidatesThePeersMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L572) | unit/verify | mutant, verified |
| positive | [`TestRFC3748EAPTLSValidatesItsPerPacketMIC`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L475) | unit/verify | mutant, verified |

### [`RFC3748-7.10-4`](#rfc3748-7.10-4)

EAP Methods deriving keys MUST provide for mutual authentication between the EAP peer and the EAP Server. (S7.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 3748 Section 7.10 ("EAP Methods deriving keys MUST provide for mutual authentication between the EAP peer and the EAP Server."). Both key-deriving methods in Ze (EAP-TLS Type 13 and EAP-MSCHAPv2 Type 26) are verified in both authentication directions and both polarities. EAP-TLS: TestRFC3748KeyDerivingMethodAuthenticatesBothEnds verifies mutual certificate exchange on a trusted handshake and peer rejection (x509.UnknownAuthorityError, !peerDone, zero peer MSK) against an untrusted server cert with matching ServerIdentity ("rogue-server") to isolate CA trust; TestRFC3748KeyDerivingMethodsAuthenticateThePeerToo verifies server rejection (!serverEAPSuccess, zero server MSK) of an untrusted client cert. EAP-MSCHAPv2: TestRFC3748KeyDerivingMethodsAuthenticateThePeerToo verifies mutual auth yields CodeSuccess + non-zero MSK, wrong NT-Response yields CodeFailure + zero server MSK, and forged MS-CHAPv2 Authenticator Response yields peer Err + zero peer MSK even on subsequent EAP-Success. All four covers carry verified mutant records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748KeyDerivingMethodsAuthenticateThePeerToo`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L609) | unit/verify | mutant, verified |
| negative | [`TestRFC3748KeyDerivingMethodAuthenticatesBothEnds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L523) | unit/verify | mutant, verified |
| positive | [`TestRFC3748KeyDerivingMethodsAuthenticateThePeerToo`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_clause_test.go#L596) | unit/verify | mutant, verified |
| positive | [`TestRFC3748KeyDerivingMethodAuthenticatesBothEnds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_walk_test.go#L508) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | rfc3748walk (extraction sign-off agent, spec rfcgate-6-supported-extraction-signoff) |
| Signed off | 2026-08-31 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc3748.txt |
| Source fingerprint | df5b1ebf6f637eef |
| Record | standards/rfc/extraction/rfc3748.json |
| Mapped sentences | 53 |
| Declined as scope | 50 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, abstract, status of this memo and table of contents. |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 1 | reviewed | not stated |
| `1.3` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 3 | reviewed | not stated |
| `2.1` | not stated | 4 | reviewed | not stated |
| `2.2` | not stated | 1 | reviewed | not stated |
| `2.3` | not stated | 4 | reviewed | not stated |
| `2.4` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 1 | reviewed | not stated |
| `3.2` | not stated | 1 | reviewed | not stated |
| `3.2.1` | not stated | 0 | reviewed | not stated |
| `3.3` | not stated | 0 | reviewed | not stated |
| `3.4` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 3 | reviewed | not stated |
| `4.1` | not stated | 16 | reviewed | not stated |
| `4.2` | not stated | 16 | reviewed | not stated |
| `4.3` | not stated | 1 | reviewed | not stated |
| `5` | not stated | 2 | reviewed | not stated |
| `5.1` | not stated | 1 | reviewed | not stated |
| `5.2` | not stated | 5 | reviewed | not stated |
| `5.3` | not stated | 0 | reviewed | not stated |
| `5.3.1` | not stated | 4 | reviewed | not stated |
| `5.3.2` | not stated | 4 | reviewed | not stated |
| `5.4` | not stated | 4 | reviewed | not stated |
| `5.5` | not stated | 4 | reviewed | not stated |
| `5.6` | not stated | 5 | reviewed | not stated |
| `5.7` | not stated | 2 | reviewed | not stated |
| `5.8` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | skipped (iana) | IANA Considerations: the registry actions bind IANA, not an implementation. |
| `6.1` | not stated | 0 | skipped (iana) | IANA Considerations, Packet Codes: a registry allocation policy. |
| `6.2` | not stated | 0 | skipped (iana) | IANA Considerations, Method Types: a registry allocation policy. |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 0 | reviewed | not stated |
| `7.2` | not stated | 4 | reviewed | not stated |
| `7.2.1` | not stated | 2 | reviewed | not stated |
| `7.3` | not stated | 0 | reviewed | not stated |
| `7.4` | not stated | 0 | reviewed | not stated |
| `7.5` | not stated | 1 | reviewed | not stated |
| `7.6` | not stated | 0 | reviewed | not stated |
| `7.7` | not stated | 0 | reviewed | not stated |
| `7.8` | not stated | 0 | reviewed | not stated |
| `7.9` | not stated | 0 | reviewed | not stated |
| `7.10` | not stated | 11 | reviewed | not stated |
| `7.11` | not stated | 0 | reviewed | not stated |
| `7.12` | not stated | 0 | reviewed | not stated |
| `7.13` | not stated | 1 | reviewed | not stated |
| `7.14` | not stated | 0 | reviewed | not stated |
| `7.15` | not stated | 0 | reviewed | not stated |
| `7.16` | not stated | 2 | reviewed | not stated |
| `8` | Acknowledgements | 0 | skipped (acknowledgements) | Acknowledgements. |
| `9` | References | 0 | skipped (references) | References. |
| `9.1` | Normative References | 0 | skipped (references) | Normative References. |
| `9.2` | Informative References | 0 | skipped (references) | Informative References. |
| `A` | not stated | 0 | skipped (appendix-non-normative) | Appendix A, Changes from RFC 2284: a historical diff against an obsoleted document. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 1.2 is the Terminology list and the sentence sits inside the definition ENTRY for 'Displayable Message', fixing what the term means wherever a later section uses it. The obligations that put a displayable message on the wire are stated at Sections 5.1, 5.2, 5.5 and 5.6, and those sites carry their own dispositions. | The message encoding MUST follow the UTF-8 transformation format [RFC2279]. |
| `2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the Section 2.1 obligation to close the conversation with a Success or a Failure, for the Failure arm. Site 4.2:1 maps the id. | [4] The conversation continues until the authenticator cannot authenticate the peer (unacceptable Responses to one or more Requests), in which case the authenticator implementation MUST transmit an EAP Failure (Code 4). |
| `2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the same Section 2.1 obligation for the Success arm. Site 4.2:1 maps the id. | Alternatively, the authentication conversation can continue until the authenticator determines that successful authentication has occurred, in which case the authenticator MUST transmit an EAP Success (Code 3). |
| `2.1:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of a 'tunneled' EAP method specification, a document role rather than a wire role, and the sentence states what such a specification must say about running a second method inside the tunnel. Ze publishes no EAP method specification, and neither method it runs tunnels a second one: tlsMethod carries TLS records and no EAP packet (tlsMethod.Process, internal/core/eap/eap_tls.go), and mschapv2Method carries the MS-CHAPv2 opcodes alone (mschapv2Method.Process, internal/core/eap/eap_mschapv2.go). The producer that would act as the role if Ze did is the specification of such a method, and Ze holds only the implementations of RFC 5216 and draft-kamath-pppext-eap-mschapv2-02. | To address security vulnerabilities, "tunneled" methods MUST support protection against man-in-the-middle attacks. |
| `2.3:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on pass-through operation, which Ze does not offer. The sentence states that a pass-through authenticator must be capable of forwarding a Code=2 Response to the backend authentication server. RFC 3748 Section 2 states the option in its own words: 'Network Access Server (NAS) devices (e.g., a switch or access point) do not have to understand each authentication method and MAY act as a pass-through agent for a backend authentication server.  Support for pass-through is optional.' NewSession (internal/core/eap/eap.go) builds the method in process and the IKE engine has no AAA back end for EAP: nothing under internal/component/radius/ produces an EAP-Message attribute, and handleResponderEAP (internal/component/ike/engine/responder_eap.go) answers from the local eap.Session alone. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | A pass-through authenticator implementation MUST be capable of forwarding EAP packets received from the peer with Code=2 (Response) to the backend authentication server. |
| `2.3:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on pass-through operation, which Ze does not offer. The sentence states that a pass-through authenticator must be capable of forwarding Code=1, Code=3 and Code=4 packets received from the backend authentication server to the peer. RFC 3748 Section 2 states the option in its own words: 'Network Access Server (NAS) devices (e.g., a switch or access point) do not have to understand each authentication method and MAY act as a pass-through agent for a backend authentication server.  Support for pass-through is optional.' NewSession (internal/core/eap/eap.go) builds the method in process and the IKE engine has no AAA back end for EAP: nothing under internal/component/radius/ produces an EAP-Message attribute, and handleResponderEAP (internal/component/ike/engine/responder_eap.go) answers from the local eap.Session alone. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | It also MUST be capable of receiving EAP packets from the backend authentication server and forwarding EAP packets of Code=1 (Request), Code=3 (Success), and Code=4 (Failure) to the peer. |
| `2.3:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on pass-through operation, which Ze does not offer. The sentence states that a compliant pass-through authenticator must by default forward EAP packets of any Type. RFC 3748 Section 2 states the option in its own words: 'Network Access Server (NAS) devices (e.g., a switch or access point) do not have to understand each authentication method and MAY act as a pass-through agent for a backend authentication server.  Support for pass-through is optional.' NewSession (internal/core/eap/eap.go) builds the method in process and the IKE engine has no AAA back end for EAP: nothing under internal/component/radius/ produces an EAP-Message attribute, and handleResponderEAP (internal/component/ike/engine/responder_eap.go) answers from the local eap.Session alone. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | For sessions in which the authenticator acts as a pass-through, it MUST determine the outcome of the authentication solely based on the Accept/Reject indication sent by the backend authentication server; the outcome MUST NOT be determined by the contents of an EAP packet sent along with the Accept/Reject indication, or the absence of such an encapsulated EAP packet. |
| `3.2:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is a PPP implementation that has negotiated EAP as its LCP Authentication-Protocol (0xC227), which Section 3.2 titles 'EAP Usage Within PPP'. Ze never acts as it, and the producer that would is authMethodFromAuthProto (internal/component/l2tp/ppp/auth.go): it recognises PAP and CHAP alone and answers AuthMethodNone for every other Auth-Protocol value, 0xC227 included, so Ze's PPP falls back to the no-wire-auth phase rather than starting an EAP conversation. Ze carries EAP only inside the IKEv2 SK payload (startEAPExchange, internal/component/ike/engine/fsm.go). RFC 3748 obliges no implementation to support PPP as a lower layer: Section 2.2 lists PPP among the layers EAP 'has been run over', which is a description rather than a requirement. | If authentication of the link is desired, an implementation MUST specify the Authentication Protocol Configuration Option during the Link Establishment phase. |
| `4.1:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the same-Identifier rule for a retransmitted Request. Site 4.1:8 maps the id. | Retransmitted Requests MUST be sent with the same Identifier value in order to distinguish them from new Requests. |
| `4.1:7` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the same-Identifier rule for a Request retransmitted on a timeout. Site 4.1:8 maps the id. | The Identifier field MUST be the same if a Request packet is retransmitted due to a timeout while waiting for a Response. |
| `4.1:11` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Repeats the Section 4 Length paragraph verbatim inside Section 4.1. Site 4:2 maps the id. | Octets outside the range of the Length field should be treated as Data Link Layer padding and MUST be ignored upon reception. |
| `4.1:12` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Repeats the Section 4 Length paragraph verbatim inside Section 4.1. Site 4:3 maps the id. | A message with the Length field set to a value larger than the number of received octets MUST be silently discarded. |
| `4.1:15` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates Section 2.1's ban on a Nak after an initial non-Nak Response. Site 2.1:3 maps the id. | A peer MUST NOT send a Nak (legacy or expanded) in response to a Request, after an initial non-Nak Response has been sent. |
| `4.2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The Failure arm of the same obligation, one sentence after the Success arm. Site 4.2:1 maps the id. | If the authenticator cannot authenticate the peer (unacceptable Responses to one or more Requests), then after unsuccessful completion of the EAP method in progress, the implementation MUST transmit an EAP packet with the Code field set to 4 (Failure). |
| `4.2:15` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | The MUST is the consequent of an unexercised MAY: 'However, an authenticator MAY omit having the peer authenticate to it in situations where limited access is offered (e.g., guest access).  In this case, the authenticator MUST send a Success packet.' Ze's authenticator offers no guest access: every path to a Success runs through a completed method (Session.handleMethod, internal/core/eap/eap.go). | In this case, the authenticator MUST send a Success packet. |
| `4.3:1` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | The MUST is the consequent of a MAY inside a RECOMMENDED algorithm: '...the retransmission timer is calculated with a jitter by using the RTO value and randomly adding a value drawn between -RTOmin/2 and RTOmin/2.  Alternative calculations to create jitter MAY be used.  These MUST be pseudo-random.' Ze runs no EAP-layer retransmission timer at all, which Section 4.3 itself directs for a reliable lower layer. | These MUST be pseudo-random. |
| `5.2:3` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | The MUST is the consequent of a MAY, and the enclosing construction is: 'An EAP method MAY indicate within its specification that Notification messages must not be sent during that method.  In this case, the peer MUST silently discard Notification Requests from the point where an initial Request for that Type is answered with a Response of the same Type.' The antecedent is false for every method Ze runs. Neither specification exercises that MAY: the string 'Notification' appears nowhere in rfc/full/rfc5216.txt and nowhere in rfc/full/rfc2759.txt, so no method Ze offers prohibits Notification messages and the peer is never in the state this sentence describes. What Ze owes a Notification Request OUTSIDE that state is Section 5.2's opening obligation, which sites 5.2:1 and 5.2:5 relocate to plan/spec-eap-notification-and-nak.md under RFC3748-5.2-1. | In this case, the peer MUST silently discard Notification Requests from the point where an initial Request for that Type is answered with a Response of the same Type. |
| `5.2:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on SENDING a Notification Request, which RFC 3748 Section 5.2 states as an option in its own words: "An authenticator MAY send a Notification Request to the peer at any time when there is no outstanding Request, prior to completion of an EAP authentication method." The owner decided on 2026-09-01 (D-2 of plan/spec-eap-notification-and-nak.md) that ze's authenticator sends none, and Section 5.2 itself notes "In most circumstances, Notification should not be required." No producer composes a Type-2 Request: Session.Begin issues Identity and Session.handleMethod issues only the method's own packets (internal/core/eap/eap.go). The absent FEATURE is disclosed in rfc/short/rfc3748.md and a later scope decision can revisit it. Ze's peer ANSWERS a Notification Request, which is the mandatory half and is RFC3748-5.2-1. | The message MUST NOT be null terminated. |
| `5.2:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates Section 5.2's opening obligation to answer a Notification Request with a Notification Response, which site 5.2:1 maps to RFC3748-5.2-1. | A Response MUST be sent in reply to the Request with a Type field of 2 (Notification). |
| `5.3.2:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Expanded Type (254) namespace, which Ze does not offer. The sentence states when an Expanded Nak may be sent. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' TypeExpandedEAP is a bare constant with no producer and NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered (internal/core/eap/eap.go). Section 5.7 routes a peer that cannot interpret an Expanded Type to the LEGACY Nak of Section 5.3.1 instead, which is site 5.7:2, so declining Type 254 leaves Ze a conformant answer rather than none. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | It MUST be sent only in reply to a Request of Type 254 (Expanded Type) where the authentication Type is unacceptable. |
| `5.3.2:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Expanded Type (254) namespace, which Ze does not offer. The sentence states the ban on an Expanded Nak as a general error indication. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' TypeExpandedEAP is a bare constant with no producer and NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered (internal/core/eap/eap.go). Section 5.7 routes a peer that cannot interpret an Expanded Type to the LEGACY Nak of Section 5.3.1 instead, which is site 5.7:2, so declining Type 254 leaves Ze a conformant answer rather than none. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | Since the Expanded Nak Type is valid only in Responses and has very limited functionality, it MUST NOT be used as a general purpose error indication, such as for communication of error messages, or negotiation of parameters specific to a particular EAP method. |
| `5.3.2:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Expanded Type (254) namespace, which Ze does not offer. The sentence states the Expanded Nak Identifier rule. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' TypeExpandedEAP is a bare constant with no producer and NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered (internal/core/eap/eap.go). Section 5.7 routes a peer that cannot interpret an Expanded Type to the LEGACY Nak of Section 5.3.1 instead, which is site 5.7:2, so declining Type 254 leaves Ze a conformant answer rather than none. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The Identifier field of an Expanded Nak Response MUST match the Identifier field of the Request packet that it is sent in response to. |
| `5.3.2:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Expanded Type (254) namespace, which Ze does not offer. The sentence states the Expanded Nak Vendor-Data contents. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' TypeExpandedEAP is a bare constant with no producer and NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered (internal/core/eap/eap.go). Section 5.7 routes a peer that cannot interpret an Expanded Type to the LEGACY Nak of Section 5.3.1 instead, which is site 5.7:2, so declining Type 254 leaves Ze a conformant answer rather than none. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The Vendor-Data field of the Nak Response MUST contain one or more authentication Types (4 or greater), all in expanded format, 8 octets per Type, or the value zero (0), also in Expanded Type format, to indicate no proposed alternative. |
| `5.4:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on pass-through operation, which Ze does not offer. The sentence states what an authenticator that supports only pass-through must do with an MD5-Challenge Response. RFC 3748 Section 2 states the option in its own words: 'Network Access Server (NAS) devices (e.g., a switch or access point) do not have to understand each authentication method and MAY act as a pass-through agent for a backend authentication server.  Support for pass-through is optional.' NewSession (internal/core/eap/eap.go) builds the method in process and the IKE engine has no AAA back end for EAP: nothing under internal/component/radius/ produces an EAP-Message attribute, and handleResponderEAP (internal/component/ike/engine/responder_eap.go) answers from the local eap.Session alone. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | An authenticator that supports only pass- through MUST allow communication with a backend authentication server that is capable of supporting MD5-Challenge, although the EAP authenticator implementation need not support MD5-Challenge itself. |
| `5.4:4` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The obligation is [RFC1994]'s, cited by this sentence: 'while [RFC1994] states that both the Identifier and Challenge fields MUST change each time a Challenge ... is sent'. | EAP allows for retransmission of MD5-Challenge Request packets, while [RFC1994] states that both the Identifier and Challenge fields MUST change each time a Challenge (the CHAP equivalent of the MD5-Challenge Request packet) is sent. |
| `5.5:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the One Time Password method (Type 5), which Ze does not offer. The sentence states answering an OTP Request. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 5 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | A Response MUST be sent in reply to the Request. |
| `5.5:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the One Time Password method (Type 5), which Ze does not offer. The sentence states the Type of the answering Response. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 5 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The Response MUST be of Type 5 (OTP), Nak (Type 3), or Expanded Nak (Type 254). |
| `5.5:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the One Time Password method (Type 5), which Ze does not offer. The sentence states the ban on cleartext passwords. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 5 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The EAP OTP method is intended for use with the One-Time Password system only, and MUST NOT be used to provide support for cleartext passwords. |
| `5.5:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the One Time Password method (Type 5), which Ze does not offer. The sentence states the message not being null terminated. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 5 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The messages MUST NOT be null terminated. |
| `5.6:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Generic Token Card method (Type 6), which Ze does not offer. The sentence states answering a GTC Request. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 6 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | A Response MUST be sent in reply to the Request. |
| `5.6:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Generic Token Card method (Type 6), which Ze does not offer. The sentence states the Type of the answering Response. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 6 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The Response MUST be of Type 6 (GTC), Nak (Type 3), or Expanded Nak (Type 254). |
| `5.6:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Generic Token Card method (Type 6), which Ze does not offer. The sentence states the ban on cleartext passwords outside a protected tunnel. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 6 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The EAP GTC method is intended for use with the Token Cards supporting challenge/response authentication and MUST NOT be used to provide support for cleartext passwords in the absence of a protected tunnel with server authentication. |
| `5.6:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Generic Token Card method (Type 6), which Ze does not offer. The sentence states the message not being null terminated. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 6 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | The message MUST NOT be null terminated. |
| `5.6:5` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on the Generic Token Card method (Type 6), which Ze does not offer. The sentence states the Type field of the answering Response. RFC 3748 Section 5 states the option in its own words: 'All EAP implementations MUST support Types 1-4, which are defined in this document, and SHOULD support Type 254.  Implementations MAY support other Types defined here or in future RFCs.' NewSession (internal/core/eap/eap.go) builds a method for Type 4, Type 13 and Type 26 and refuses every other type, so no other Type is offered, and Type 6 derives no MSK, so RFC 7296 Section 2.16 would key its AUTH payloads from SK_pi and SK_pr; RFC3748-7.10-3 states that as a SHOULD NOT rather than a prohibition. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | A Response MUST be sent in reply to the Request with a Type field of 6 (Generic Token Card). |
| `5.7:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The Nak this sentence demands IS the legacy Nak of Section 5.3.1, which it cites by number, so the obligation is the one site 5.3.1:3 maps to RFC3748-5.3.1-1. PeerSession.naks routes Type 254 to that same builder rather than composing an Expanded Nak (internal/core/eap/peer.go). | Peers not equipped to interpret the Expanded Type MUST send a Nak as described in Section 5.3.1, and negotiate a more suitable authentication method. |
| `7.2:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the Security Claims section a method specification must include. | In order to clearly articulate the security provided by an EAP method, EAP method specifications MUST include a Security Claims section, including the following declarations: |
| `7.2:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the effective key strength estimate. | If the method derives keys, then the effective key strength MUST be estimated. |
| `7.2:3` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the key hierarchy reference or MSK/EMSK derivation description. | EAP methods deriving keys MUST either provide a reference to a key hierarchy specification, or describe how Master Session Keys (MSKs) and Extended Master Session Keys (EMSKs) are to be derived. |
| `7.2:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the claims that are NOT being made. | In addition to the security claims that are made, the specification MUST indicate which of the security claims detailed in Section 7.2.1 are NOT being made. |
| `7.2.1:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. Section 7.2.1 is the claims VOCABULARY a specification writes its Security Claims section in, and this sentence states describing the EAP packets and fields protected. | When making this claim, a method specification MUST describe the EAP packets and fields within the EAP packet that are protected. |
| `7.2.1:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. Section 7.2.1 is the claims VOCABULARY a specification writes its Security Claims section in, and this sentence states the identity protection a claiming method must support. | A method making this claim MUST support identity protection (see Section 7.3). |
| `7.10:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states that keying material a method exports must be independent of the ciphersuite negotiated to protect data, which is a property of the DERIVATION a specification defines. The two Ze runs are defined elsewhere: RFC 5216 Section 2.3 for EAP-TLS (exportEAPTLSMSK, internal/core/eap/eap_tls.go) and draft-kamath-pppext-eap-mschapv2-02 for EAP-MSCHAPv2 (DeriveMSK, internal/core/eap/mschapv2.go). | Keying material exported by EAP methods MUST be independent of the ciphersuite negotiated to protect data. |
| `7.10:5` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states cryptographic separation between the MSK and EMSK branches, which is a property a method's key hierarchy must be SHOWN to have. The showing is the specification's, and Ze holds the implementations of the two it runs. | Methods supporting key derivation MUST demonstrate cryptographic separation between the MSK and EMSK branches of the EAP key hierarchy. |
| `7.10:6` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the non-recoverability of one key from the other, which is a property a method's key hierarchy must be SHOWN to have. The showing is the specification's, and Ze holds the implementations of the two it runs. | Without violating a fundamental cryptographic assumption (such as the non-invertibility of a one-way function), an attacker recovering the MSK or EMSK MUST NOT be able to recover the other quantity with a level of effort less than brute force. |
| `7.10:7` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the separation of non-overlapping MSK substrings, which is a property a method's key hierarchy must be SHOWN to have. The showing is the specification's, and Ze holds the implementations of the two it runs. | Non-overlapping substrings of the MSK MUST be cryptographically separate from each other, as defined in Section 7.2.1. |
| `7.10:8` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the same property stated as a knowledge bound, which is a property a method's key hierarchy must be SHOWN to have. The showing is the specification's, and Ze holds the implementations of the two it runs. | That is, knowledge of one substring MUST NOT help in recovering some other substring without breaking some hard cryptographic assumption. |
| `7.10:9` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the separation of non-overlapping EMSK substrings, which is a property a method's key hierarchy must be SHOWN to have. The showing is the specification's, and Ze holds the implementations of the two it runs. | Likewise, non-overlapping substrings of the EMSK MUST be cryptographically separate from each other, and from substrings of the MSK. |
| `7.13:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on pass-through operation, which Ze does not offer. The sentence states that the AAA protocol spoken between an authenticator and a backend authentication server must support per-packet authentication. Section 7.13 states its own antecedent, 'in the case where the authenticator and authentication server reside on different machines', which is pass-through. RFC 3748 Section 2 states the option in its own words: 'Network Access Server (NAS) devices (e.g., a switch or access point) do not have to understand each authentication method and MAY act as a pass-through agent for a backend authentication server.  Support for pass-through is optional.' NewSession (internal/core/eap/eap.go) builds the method in process and the IKE engine has no AAA back end for EAP: nothing under internal/component/radius/ produces an EAP-Message attribute, and handleResponderEAP (internal/component/ike/engine/responder_eap.go) answers from the local eap.Session alone. The absent feature is disclosed in docs/features/rfc-status.md as an implementation gap a later scope decision can revisit, never as a conformance gap. | In practice, this implies that the AAA protocol spoken between the authenticator and authentication server MUST support per-packet authentication, integrity, and replay protection. |
| `7.16:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states which result indications are protected, which a specification claiming protected result indications must document. | A method supporting protected result indications MUST indicate which result indications are protected, and which are not. |
| `7.16:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The role is the AUTHOR of an EAP METHOD SPECIFICATION, which is a document role rather than a wire role: Section 7.2 addresses it as 'EAP method specifications MUST include a Security Claims section'. Ze publishes no EAP method specification. The producer that would act as the role if Ze did is the specification itself, and for the two methods Ze runs those documents are RFC 5216 (EAP-TLS) and draft-kamath-pppext-eap-mschapv2-02 (EAP-MSCHAPv2); newTLSMethod and newMSCHAPv2Method (internal/core/eap/eap.go) implement what those two state, and state nothing themselves. This sentence states the four claims a protected-result-indication method must also support, which a specification claiming protected result indications must document. | Since protected result indications require use of a key for per-packet authentication and integrity protection, methods supporting protected result indications MUST also support the "key derivation", "mutual authentication", "integrity protection", and "replay protection" claims. |

## Superseded

No document obsoletes RFC 3748, so its obligations are stated where they were written.
