# RFC 1661 - The Point-to-Point Protocol (PPP)

PPP LCP. Every requirement listed for RFC 1661, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 55 | of 85 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 10 | of 85 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 85 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 85 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 221 | 221 of 278 tests linked to requirements, 57 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 18 | of 85 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 66 | of 85 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 85 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 85 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 2 | of 85 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 85 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 85 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 85 | of 135 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 85 mandatory requirements: they add up to 85. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Audit verdicts | bad | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | PPP LCP |
| Automatic checks | Included |
| Requirements | 135 |
| Mandatory requirements (MUST level) | 85 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 18 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 278 |
| Tests linked to requirements | 278 |
| Recorded audit verdicts | 66 |
| Fault test records | 221 |
| Summary | `standards/rfc/short/rfc1661.md` |
| Requirement table | `standards/rfc/requirements/rfc1661.md` |
| RFC text | `standards/rfc/full/rfc1661.txt` |

## Automatic checks

Included in automatic checks: PPP LCP under L2TP and PPPoE. Ze implements framing, option negotiation, authentication phase selection, restart and termination actions, Code-Reject and Protocol-Reject, and Echo keepalive. The checklist records remaining behavior and evidence gaps; the requirement index binds the tagged tests.

## Published support status

**Area:** PPP LCP

**Test verification:** 67 of 85 MUST proven

**Evidence:** interop 4, unit 61, os 2

**Unmet:** RFC1661-2-2, RFC1661-3.5-2, RFC1661-3.5-4, RFC1661-3.7-2, RFC1661-4.4-1, RFC1661-5-1, RFC1661-5-3, RFC1661-5.2-5, RFC1661-5.3-12, RFC1661-5.3-4, RFC1661-5.4-6, RFC1661-5.5-5, RFC1661-5.7-6, RFC1661-5.8-6, RFC1661-5.9-1, RFC1661-5.9-3, RFC1661-6.5-3, RFC1661-6.5-4


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 55 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 30 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **85** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (55):** [`RFC1661-2-1`](#rfc1661-2-1), [`RFC1661-5-2`](#rfc1661-5-2), [`RFC1661-6-2`](#rfc1661-6-2), [`RFC1661-3.1-2`](#rfc1661-3.1-2), [`RFC1661-3.4-1`](#rfc1661-3.4-1), [`RFC1661-3.4-2`](#rfc1661-3.4-2), [`RFC1661-3.5-1`](#rfc1661-3.5-1), [`RFC1661-3.5-3`](#rfc1661-3.5-3), [`RFC1661-3.6-1`](#rfc1661-3.6-1), [`RFC1661-3.6-3`](#rfc1661-3.6-3), [`RFC1661-4.3-1`](#rfc1661-4.3-1), [`RFC1661-4.3-3`](#rfc1661-4.3-3), [`RFC1661-5.1-1`](#rfc1661-5.1-1), [`RFC1661-5.1-2`](#rfc1661-5.1-2), [`RFC1661-5.1-3`](#rfc1661-5.1-3), [`RFC1661-5.2-1`](#rfc1661-5.2-1), [`RFC1661-5.2-2`](#rfc1661-5.2-2), [`RFC1661-5.2-3`](#rfc1661-5.2-3), [`RFC1661-5.2-4`](#rfc1661-5.2-4), [`RFC1661-5.3-1`](#rfc1661-5.3-1), [`RFC1661-5.3-2`](#rfc1661-5.3-2), [`RFC1661-5.3-3`](#rfc1661-5.3-3), [`RFC1661-5.3-5`](#rfc1661-5.3-5), [`RFC1661-5.3-6`](#rfc1661-5.3-6), [`RFC1661-5.3-7`](#rfc1661-5.3-7), [`RFC1661-5.3-8`](#rfc1661-5.3-8), [`RFC1661-5.4-1`](#rfc1661-5.4-1), [`RFC1661-5.4-2`](#rfc1661-5.4-2), [`RFC1661-5.4-3`](#rfc1661-5.4-3), [`RFC1661-5.4-4`](#rfc1661-5.4-4), [`RFC1661-5.4-5`](#rfc1661-5.4-5), [`RFC1661-5.5-1`](#rfc1661-5.5-1), [`RFC1661-5.6-1`](#rfc1661-5.6-1), [`RFC1661-5.6-3`](#rfc1661-5.6-3), [`RFC1661-5.7-1`](#rfc1661-5.7-1), [`RFC1661-5.7-2`](#rfc1661-5.7-2), [`RFC1661-5.7-4`](#rfc1661-5.7-4), [`RFC1661-5.8-1`](#rfc1661-5.8-1), [`RFC1661-5.8-2`](#rfc1661-5.8-2), [`RFC1661-6.4-1`](#rfc1661-6.4-1), [`RFC1661-6.4-2`](#rfc1661-6.4-2), [`RFC1661-6.4-3`](#rfc1661-6.4-3), [`RFC1661-4.6-1`](#rfc1661-4.6-1), [`RFC1661-4.6-2`](#rfc1661-4.6-2), [`RFC1661-4.6-3`](#rfc1661-4.6-3), [`RFC1661-4.6-4`](#rfc1661-4.6-4), [`RFC1661-4.4-2`](#rfc1661-4.4-2), [`RFC1661-5.5-2`](#rfc1661-5.5-2), [`RFC1661-5.8-4`](#rfc1661-5.8-4), [`RFC1661-5.8-5`](#rfc1661-5.8-5), [`RFC1661-6.1-1`](#rfc1661-6.1-1), [`RFC1661-6.4-5`](#rfc1661-6.4-5), [`RFC1661-6.4-6`](#rfc1661-6.4-6), [`RFC1661-6.4-7`](#rfc1661-6.4-7), [`RFC1661-6.4-8`](#rfc1661-6.4-8)

**Annotated (including scoped evidence) (30):** [`RFC1661-2-2`](#rfc1661-2-2), [`RFC1661-5-1`](#rfc1661-5-1), [`RFC1661-3.1-1`](#rfc1661-3.1-1), [`RFC1661-3.5-2`](#rfc1661-3.5-2), [`RFC1661-3.5-4`](#rfc1661-3.5-4), [`RFC1661-3.6-2`](#rfc1661-3.6-2), [`RFC1661-3.7-1`](#rfc1661-3.7-1), [`RFC1661-3.7-2`](#rfc1661-3.7-2), [`RFC1661-4.3-2`](#rfc1661-4.3-2), [`RFC1661-5.3-4`](#rfc1661-5.3-4), [`RFC1661-5.6-2`](#rfc1661-5.6-2), [`RFC1661-5.7-3`](#rfc1661-5.7-3), [`RFC1661-5.9-1`](#rfc1661-5.9-1), [`RFC1661-5.9-2`](#rfc1661-5.9-2), [`RFC1661-6.2-1`](#rfc1661-6.2-1), [`RFC1661-6.5-1`](#rfc1661-6.5-1), [`RFC1661-6.5-2`](#rfc1661-6.5-2), [`RFC1661-6.5-3`](#rfc1661-6.5-3), [`RFC1661-6.6-1`](#rfc1661-6.6-1), [`RFC1661-6.6-2`](#rfc1661-6.6-2), [`RFC1661-4.4-1`](#rfc1661-4.4-1), [`RFC1661-5.9-3`](#rfc1661-5.9-3), [`RFC1661-5-3`](#rfc1661-5-3), [`RFC1661-5.2-5`](#rfc1661-5.2-5), [`RFC1661-5.3-12`](#rfc1661-5.3-12), [`RFC1661-5.4-6`](#rfc1661-5.4-6), [`RFC1661-5.5-5`](#rfc1661-5.5-5), [`RFC1661-5.7-6`](#rfc1661-5.7-6), [`RFC1661-5.8-6`](#rfc1661-5.8-6), [`RFC1661-6.5-4`](#rfc1661-6.5-4)

## Figures

- **MUST bar**: Ze verified 65, OS verified 2, Not built 18
- **Overview bar**: Ze MUST verified 65, OS verified 2, SHOULD verified 3, Tests awaiting verification 1, Not assessed 46, Not built 18

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 85 |
| MUST rows kept (the MUST bar) | 85 |
| Ze verified | 65 |
| OS verified | 2 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 18 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 50 |
| SHOULD verified | 3 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 1 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 46 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc1661.json](../../../../../data/rfc/rfc1661.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC1661-2-1` | All Protocols MUST be odd; the least significant bit of the least significant octet MUST equal "1".  Also, all Protocols MUST be assigned such that the least significant bit of the most significant octet equals "0".  Frames received which don't comply with these rules MUST be treated as having an unrecognized Protocol. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC1661ClientWritesCompliantProtocolValues`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_protocol_values_test.go#L57). **positive:** `unit/verify` [`TestRFC1661CompliantProtocolRecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L233). **positive:** `unit/verify` [`TestRFC1661ServerWritesCompliantProtocolValues`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_values_test.go#L61). **positive:** `unit/verify` [`TestVPPIPv6CarrierWritesLiteralDHCPv6`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/dataplane/vpp/rfc1661_ipv6_protocol_test.go#L88). **negative:** `unit/verify` [`TestRFC1661ClientIgnoresNonCompliantProtocols`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_noncompliant_protocol_test.go#L255). **negative:** `unit/verify` [`TestRFC1661ClientRejectsNonCompliantProtocols`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_noncompliant_protocol_test.go#L147). **negative:** `unit/verify` [`TestRFC1661NonCompliantProtocolTreatedUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L198). **negative:** `unit/verify` [`TestRFC1661ProtocolWithOddHighOctetTreatedUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L51). **negative:** `unit/verify` [`TestRFC1661ServerAuthenticationReadsNoNonCompliantProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_auth_protocol_test.go#L96). **negative:** `unit/verify` [`TestRFC1661VPPReaderTakesNoNonCompliantIPv6Protocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/dataplane/vpp/rfc1661_ipv6_protocol_test.go#L35) |
| `RFC1661-2-2` | The maximum length for the Information field, including Padding, but not including the Protocol field, is termed the Maximum Receive Unit (MRU), which defaults to 1500 octets. (§2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: both roles take the transmit limit from TransmitMRU (internal/component/l2tp/ppp/session_run.go), the smaller of the peer's MRU, 1500 when it negotiated none, and Ze's own limit. On the shared L2TP and PPPoE server, writeFrame in the same file refuses a longer frame. The PPPoE client cuts its Echo-Reply, Code-Reject and Protocol-Reject to the limit, withholds an LCP, IPCP or IPv6CP Configure reply above it (replyWithheld in internal/component/l2tp/pppoeclient/lcp_opened.go, sendLCPOptionReply in internal/component/l2tp/pppoeclient/session.go), and refuses to authenticate with a PAP or CHAP packet above it (credentialsTooLong in the same file); no test is tagged for it |
| `RFC1661-5-1` | The Length MUST NOT exceed the MRU of the link. (§5) | MUST NOT | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: on the shared L2TP and PPPoE server, writeFrame in internal/component/l2tp/ppp/session_run.go refuses any LCP packet longer than transmitMRU allows, and the Echo-Reply, Code-Reject and Protocol-Reject are cut to that limit. The PPPoE client cuts the same three replies to TransmitMRU and withholds a longer Configure-Ack, Configure-Nak or Configure-Reject (replyWithheld in internal/component/l2tp/pppoeclient/lcp_opened.go, sendLCPOptionReply in internal/component/l2tp/pppoeclient/session.go); no test is tagged for it |
| `RFC1661-5-2` | When a packet is received with an invalid Length field, the packet is silently discarded without affecting the automaton. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestIPCPFrameRejectsNonSinglePacket`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/frame_test.go#L188). **positive:** `unit/verify` [`TestRFC1661InvalidLengthPacketSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_packet_length_test.go#L36). **negative:** `unit/verify` [`TestRFC1661ValidLengthWithPaddingIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_packet_length_test.go#L77) |
| `RFC1661-6-1` | If a negotiable Configuration Option is received in a Configure- Request, but with an invalid or unrecognized Length, a Configure- Nak SHOULD be transmitted which includes the desired Configuration Option with an appropriate Length and Data. (§6) | SHOULD | 6 | **positive:** `unit/verify` [`TestRFC1661ClientInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L201). **positive:** `unit/verify` [`TestRFC1661InvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L239). **positive:** `unit/verify` [`TestRFC1661LCPInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L403). **positive:** `unit/verify` [`TestRFC1661LCPWrongLengthMagicIsNakedNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L489). **positive:** `unit/verify` [`TestRFC1661ReplyListsEachOptionTypeOnce`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L887). **negative:** `unit/verify` [`TestRFC1661ClientInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L207). **negative:** `unit/verify` [`TestRFC1661InvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L244). **negative:** `unit/verify` [`TestRFC1661LCPInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L410). **negative:** `unit/verify` [`TestRFC1661LCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L550). **negative:** `unit/verify` [`TestRFC1661LCPWrongLengthMagicIsNakedNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L493). **negative:** `unit/verify` [`TestRFC1661ReplyListsEachOptionTypeOnce`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L891) |
| `RFC1661-6-2` | When the Data field is indicated by the Length to extend beyond the end of the Information field, the entire packet is silently discarded without affecting the automaton. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC1661ClientRequestPastEndSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L122). **positive:** `unit/verify` [`TestRFC1661LCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L669). **positive:** `unit/verify` [`TestRFC1661LCPTruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L321). **positive:** `unit/verify` [`TestRFC1661NCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L760). **positive:** `unit/verify` [`TestRFC1661TruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L75). **negative:** `unit/verify` [`TestRFC1661ClientRequestPastEndSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L129). **negative:** `unit/verify` [`TestRFC1661LCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L675). **negative:** `unit/verify` [`TestRFC1661LCPTruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L328). **negative:** `unit/verify` [`TestRFC1661NCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L765). **negative:** `unit/verify` [`TestRFC1661TruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L81) |
| `RFC1661-3.1-1` | In order to establish communications over a point-to-point link, each end of the PPP link MUST first send LCP packets to configure and test the data link. (Section 3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC1661RunSendsLCPBeforeAnyOtherProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L51). **negative:** no negative test. **{single-polarity}:** run (internal/component/l2tp/ppp/session_run.go) drives the synthetic Initial->Closed->ReqSent sequence whose scr action puts an LCP Configure-Request on the wire before any other traffic, and the sole branch that skips it is the RFC 2661 Section 4.4.5 proxy-LCP path where the LAC has already run LCP and the LNS policy is `proxy-lcp accept` (under `proxy-lcp renegotiate` the scr runs as for any session), so there is no case in which ze opens a link with LCP packets unsent |
| `RFC1661-3.1-2` | Then, PPP MUST send NCP packets to choose and configure one or more network-layer protocols. (Section 3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC1661NCPConfiguresEachFamilySeparately`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L326). **positive:** `unit/verify` [`TestRFC1661RunSendsNCPAfterLCPOpens`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L66). **negative:** `unit/verify` [`TestRFC1661NoNCPPacketsWhenNoNetworkProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L365) |
| `RFC1661-3.4-1` | Any non-LCP packets received during this phase MUST be silently discarded. (Section 3.4) | MUST | 3.4 - Link Establishment Phase | **positive:** `unit/verify` [`TestRenegotiationDiscardsNonLCPPackets`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L777). **negative:** `unit/verify` [`TestRenegotiationReopenedLinkRejectsUnsupportedProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L803) |
| `RFC1661-3.4-2` | The receipt of the LCP Configure-Request causes a return to the Link Establishment phase from the Network-Layer Protocol phase or Authentication phase. (Section 3.4) | MUST | 3.4 - Link Establishment Phase | **positive:** `unit/verify` [`TestRFC1661RenegotiateOnConfigureRequestInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L623). **positive:** `unit/verify` [`TestRenegotiationBeforeEstablishmentRerunsAuth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L383). **positive:** `unit/verify` [`TestRenegotiationRestartsNCPOnKeptAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L567). **negative:** `unit/verify` [`TestRFC1661EchoDoesNotRenegotiate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L663) |
| `RFC1661-3.5-1` | If an implementation desires that the peer authenticate with some specific authentication protocol, then it MUST request the use of that authentication protocol during Link Establishment phase. (Section 3.5) | MUST | 3.5 | **positive:** `unit/verify` [`TestRFC1661AuthProtocolRequestedDuringEstablishment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L437). **positive:** `unit/verify` [`TestRenegotiationUnderReauthKeepsAuthProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L444). **negative:** `unit/verify` [`TestRFC1661NoAuthProtocolWhenNotDesired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L468). **negative:** `unit/verify` [`TestRenegotiationConfigureRequestOmitsAuthProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L287) |
| `RFC1661-3.5-2` | An implementation MUST NOT allow the exchange of link quality determination packets to delay authentication indefinitely. (Section 3.5) | MUST NOT | 3.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: internal/component/l2tp/ppp/lcp_options.go::negotiatePeerOption meets it, because it Configure-Rejects the Quality-Protocol option (type 4) as an unknown type, so ze exchanges no link quality determination packet that could delay authentication; no test asserts it |
| `RFC1661-3.5-3` | Advancement from the Authentication phase to the Network-Layer Protocol phase MUST NOT occur until authentication has completed. (Section 3.5) | MUST NOT | 3.5 | **positive:** `unit/verify` [`TestRFC1661NoNetworkPhaseBeforeAuthenticationCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L85). **positive:** `unit/verify` [`TestRFC1661NoNetworkPhaseUntilAuthCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L495). **negative:** `unit/verify` [`TestRFC1661NetworkPhaseRunsAfterAuthCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L527). **negative:** `unit/verify` [`TestRFC1661NoNetworkPhaseBeforeAuthenticationCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L84) |
| `RFC1661-3.5-4` | All other packets received during this phase MUST be silently discarded. (Section 3.5) | MUST | 3.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** RFC 1661 gives two answers for an unsupported protocol received during authentication. Section 3.5 discards it, while Sections 3.6 and 5.7 require a Protocol-Reject for it whenever LCP is Opened, and LCP is Opened in this phase. The shared L2TP and PPPoE server follows Sections 3.6 and 5.7: rejectUnsupportedProtocol in internal/component/l2tp/ppp/session_run.go answers a protocol such as CCP with a Protocol-Reject. handleFrame in the same file silently discards IPCP and IPv6CP received before authentication completes. Phase and lifetime tests exist, and none covers every protocol type |
| `RFC1661-3.6-1` | Once PPP has finished the previous phases, each network-layer protocol (such as IP, IPX, or AppleTalk) MUST be separately configured by the appropriate Network Control Protocol (NCP). (Section 3.6) | MUST | 3.6 | **positive:** `unit/verify` [`TestRFC1661NCPConfiguresEachFamilySeparately`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L330). **positive:** `unit/verify` [`TestRenegotiationRestartsNCPOnKeptAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L573). **negative:** `unit/verify` [`TestRFC1661NCPStatesAreIndependent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L382) |
| `RFC1661-3.6-2` | Any supported network-layer protocol packets received when the corresponding NCP is not in the Opened state MUST be silently discarded. (Section 3.6) | MUST | 3.6 | **positive:** `unit/verify` [`TestDialRenegotiatesLCPInNetworkPhase`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_packets_integration_linux_test.go#L29). **positive:** `unit/verify` [`TestRFC1661NetworkLayerPacketDiscardedBeforeNCPOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L401). **negative:** no negative test. **{single-polarity}:** handleFrame (internal/component/l2tp/ppp/session_run.go) dispatches only LCP, PAP, IPCP and IPv6CP, and rejectUnsupportedProtocol discards an IPv4 (0x0021) or IPv6 (0x0057) frame whose NCP ze supports in every NCP state, so no state exists in which a network-layer packet is processed in userspace and there is no accepting counterpart to assert |
| `RFC1661-3.6-3` | While LCP is in the Opened state, any protocol packet which is unsupported by the implementation MUST be returned in a Protocol- Reject (described later). (Section 3.6) | MUST | 3.6 | **positive:** `unit/verify` [`TestRFC1661UnsupportedProtocolRejectedInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L46). **negative:** `unit/verify` [`TestRFC1661UnsupportedProtocolNotRejectedBeforeOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L93) |
| `RFC1661-3.7-1` | The receiver of a Terminate-Request SHOULD wait for the peer to disconnect, and MUST NOT disconnect until at least one Restart time has passed after sending a Terminate-Ack. (§3.7) | MUST NOT | 3.7 | **positive:** `unit/verify` [`TestRFC1661TerminateAckHoldsLinkForRestartTime`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L380). **positive:** `unit/verify` [`TestRFC1661TerminateAckSentAndLinkHeld`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L559). **negative:** no negative test. **{single-polarity}:** on the shared L2TP and PPPoE server, the Opened+RTR edge of LCPDoTransition (internal/component/l2tp/ppp/ppp_fsm.go) lands in Stopping, and applyTransition reports the session down only once the automaton is Closed or Stopped (internal/component/l2tp/ppp/session_run.go), so after sending a Terminate-Ack that server holds the link and has no early-disconnect branch to assert. The PPPoE client waits one configured Restart time after its first Terminate-Ack in every phase (acknowledgeTerminate in internal/component/l2tp/pppoeclient/lcp_opened.go); only a local stop, a PADT, a transport or write failure, or IPv4 or IPv6 that cannot be stopped ends that wait early or skips it |
| `RFC1661-3.7-2` | Any non-LCP packets received during this phase MUST be silently discarded. (Section 3.7) | MUST | 3.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** handleFrame and performAction in internal/component/l2tp/ppp/session_run.go now gate NCP on the current LCP lifetime and clear admission when that lifetime ends. Bounded lifecycle tests exist; complete requirement-level proof remains open. |
| `RFC1661-4.3-1` | The implementation MUST be prepared to immediately renegotiate the Configuration Options. (Section 4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRFC1661ClientRenegotiatesLCPDuringAuth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_renegotiation_test.go#L126). **positive:** `unit/verify` [`TestRFC1661ClientRenegotiatesLCPDuringIPCP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_renegotiation_test.go#L189). **positive:** `unit/verify` [`TestRFC1661ClientRenegotiatesLCPInNetworkPhase`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_renegotiation_test.go#L197). **positive:** `unit/verify` [`TestRFC1661ConfigureRequestInOpenedRenegotiates`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L224). **positive:** `unit/verify` [`TestRFC1661RenegotiateOnConfigureRequestInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L619). **positive:** `unit/verify` [`TestRenegotiationEmitsParamsChangedNotSessionUp`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L239). **negative:** `unit/verify` [`TestRFC1661EchoDoesNotRenegotiate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L658) |
| `RFC1661-4.3-2` | The implementation MUST be prepared to receive a new Configure-Request without network administrator intervention. (Section 4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRFC1661NewConfigureRequestAcceptedAfterTerminateRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L682). **positive:** `unit/verify` [`TestRFC1661StoppedAfterPeerTerminateTakesNewConfigureRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L265). **negative:** no negative test. **{single-polarity}:** after RTR in Opened the automaton waits in Stopping for one Restart time, where Section 4.1 gives RCR no action, then reaches Stopped, where LCPDoTransition (internal/component/l2tp/ppp/ppp_fsm.go) answers a fresh Configure-Request with irc, scr and sca or scn; after RTR in Req-Sent, Ack-Rcvd or Ack-Sent it is in Req-Sent and answers at once. No code path consults an administrative flag first, so there is no refusing counterpart to assert |
| `RFC1661-4.3-3` | The implementation MUST stop sending the offending packet type. (Section 4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestCodeRejectedEchoReplyLeavesEchoRequestUnanswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_code_reject_test.go#L149). **positive:** `unit/verify` [`TestCodeRejectedEchoRequestStopsEchoProbes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_code_reject_test.go#L94). **negative:** `unit/verify` [`TestCodeRejectOfUnsentCodeKeepsEchoProbes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_code_reject_test.go#L117) |
| `RFC1661-5.1-1` | An implementation wishing to open a connection MUST transmit a Configure-Request. (Section 5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestRFC1661OpenTransmitsConfigureRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L708). **positive:** `unit/verify` [`TestRFC1661OpenTransmitsConfigureRequestOnWire`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L428). **negative:** `unit/verify` [`TestRFC1661OpenTransmitsConfigureRequestOnWire`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L429). **negative:** `unit/verify` [`TestRFC1661UpWithoutOpenSendsNoConfigureRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L739) |
| `RFC1661-5.1-2` | Upon reception of a Configure-Request, an appropriate reply MUST be transmitted. (Section 5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestRFC1661ConfigureAckEchoesOptionsVerbatim`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L757). **negative:** `unit/verify` [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L821) |
| `RFC1661-5.1-3` | The Identifier field MUST be changed whenever the contents of the Options field changes, and whenever a valid reply has been received for a previous request. (Section 5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L81). **positive:** `unit/verify` [`TestLCPConfigureRequestIdentifierLifecycle`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L492). **negative:** `unit/verify` [`TestClientLCPNakChangesIdentifierAndDropsStaleReply`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L147). **negative:** `unit/verify` [`TestLCPConfigureRequestIdentifierLifecycle`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L493) |
| `RFC1661-5.2-1` | If every Configuration Option received in a Configure-Request is recognizable and all values are acceptable, then the implementation MUST transmit a Configure-Ack. (Section 5.2) | MUST | 5.2 | **positive:** `unit/verify` [`TestRFC1661ClientAckRepeatsOptionsInReceivedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_ack_test.go#L22). **positive:** `unit/verify` [`TestRFC1661ConfigureAckEchoesOptionsVerbatim`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L761). **negative:** `unit/verify` [`TestRFC1661ClientDoesNotAckUnacceptableRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_ack_test.go#L65). **negative:** `unit/verify` [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L825). **negative:** `unit/verify` [`TestRFC1877ConfigureAckEchoesAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L18) |
| `RFC1661-5.2-2` | The acknowledged Configuration Options MUST NOT be reordered or modified in any way. (§5.2) | MUST NOT | 5.2 | **positive:** `unit/verify` [`TestClientInitialAttachmentFollowsIPCP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_owner_test.go#L111). **positive:** `unit/verify` [`TestConnectedChangesNewestWins`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_connected_changes_test.go#L61). **positive:** `unit/verify` [`TestRFC1661ClientAckRepeatsOptionsInReceivedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_ack_test.go#L23). **positive:** `unit/verify` [`TestRFC1661ConfigureAckEchoesOptionsVerbatim`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L764). **positive:** `unit/verify` [`TestRFC1877ConfigureAckEchoesAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L14). **negative:** `unit/verify` [`TestRFC1661ConfigureAckDoesNotReorderOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L790) |
| `RFC1661-5.2-3` | On reception of a Configure-Ack, the Identifier field MUST match that of the last transmitted Configure-Request. (Section 5.2) | MUST | 5.2 | **positive:** `unit/verify` [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L19). **positive:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L399). **negative:** `unit/verify` [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L20). **negative:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L400) |
| `RFC1661-5.2-4` | Additionally, the Configuration Options in a Configure-Ack MUST exactly match those of the last transmitted Configure-Request. (Section 5.2) | MUST | 5.2 | **positive:** `unit/verify` [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L21). **positive:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L401). **negative:** `unit/verify` [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L22). **negative:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L402) |
| `RFC1661-5.3-1` | If every instance of the received Configuration Options is recognizable, but some values are not acceptable, then the implementation MUST transmit a Configure-Nak. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC1661ConfigureNakSuggestsAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L911). **negative:** `unit/verify` [`TestRFC1661NoNakForAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L946) |
| `RFC1661-5.3-2` | Options which have no value fields (boolean options) MUST use the Configure-Reject reply instead. (Section 5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC1661BooleanOptionsUseRejectNotNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L976). **positive:** `unit/verify` [`TestRFC1661WellFormedBooleanDeclinedWithReject`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L100). **negative:** `unit/verify` [`TestRFC1661ValuedOptionUsesNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L998). **negative:** `unit/verify` [`TestRFC1661WellFormedBooleanDeclinedWithReject`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L101) |
| `RFC1661-5.3-3` | Each Configuration Option which is allowed only a single instance MUST be modified to a value acceptable to the Configure-Nak sender. (Section 5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC1661ConfigureNakSuggestsAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L915). **positive:** `unit/verify` [`TestRFC1661RepeatedOptionDrawsOneNakEntry`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L345). **negative:** `unit/verify` [`TestRFC1661NoNakForAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L949) |
| `RFC1661-5.3-4` | When a particular type of Configuration Option can be listed more than once with different values, the Configure-Nak MUST include a list of all values for that option which are acceptable to the Configure-Nak sender. (Section 5.3) | MUST | 5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: the condition never holds for ze, because RFC 1661 Section 6 lists no Configuration Option that can be listed more than once and ze negotiates only types 1, 2, 3, 5, 7 and 8 (internal/component/l2tp/ppp/lcp_options.go::negotiatePeerOption); no test asserts that no input yields a multi-value Configure-Nak |
| `RFC1661-5.3-5` | Any value fields for the option MUST indicate values acceptable to the Configure-Nak sender. (Section 5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC1661NakValueIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1015). **negative:** `unit/verify` [`TestRFC1661RejectedValueStaysUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1037) |
| `RFC1661-5.3-6` | All acceptable Configuration Options are filtered out of the Configure-Nak, but otherwise the Configuration Options from the Configure-Request MUST NOT be reordered. (§5.3) | MUST NOT | 5.3 | **positive:** `unit/verify` [`TestRFC1661NakFiltersAcceptableOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L146). **positive:** `unit/verify` [`TestRFC1661NakPreservesRequestOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1054). **negative:** `unit/verify` [`TestRFC1661NakFiltersAcceptableOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L147). **negative:** `unit/verify` [`TestRFC1661NakOrderFollowsRequestNotAFixedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1082) |
| `RFC1661-5.3-7` | On reception of a Configure-Nak, the Identifier field MUST match that of the last transmitted Configure-Request. (Section 5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestClientLCPNakChangesIdentifierAndDropsStaleReply`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L146). **positive:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L403). **negative:** `unit/verify` [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L23). **negative:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L404) |
| `RFC1661-5.3-8` | Since the Nak'd Option has been modified by the peer, the implementation MUST be able to handle an Option length which is different from the original Configure-Request. (Section 5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC1661NakHandlesDifferentOptionLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1103). **negative:** `unit/verify` [`TestRFC1661NakTooShortOptionNotDecoded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1127) |
| `RFC1661-5.4-1` | If some Configuration Options received in a Configure-Request are not recognizable or are not acceptable for negotiation (as configured by a network administrator), then the implementation MUST transmit a Configure-Reject. (Section 5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestRFC1661ClientUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L250). **positive:** `unit/verify` [`TestRFC1661ConfigureRejectForOptionRefusedByConfiguration`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L177). **positive:** `unit/verify` [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L828). **positive:** `unit/verify` [`TestRFC1661LCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L544). **positive:** `unit/verify` [`TestRFC1661NCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L611). **negative:** `unit/verify` [`TestRFC1661ClientAcceptsServerAuthProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L407). **negative:** `unit/verify` [`TestRFC1661ClientUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L255). **negative:** `unit/verify` [`TestRFC1661ConfigureRejectForOptionRefusedByConfiguration`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L178). **negative:** `unit/verify` [`TestRFC1661NCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L616). **negative:** `unit/verify` [`TestRFC1661NoConfigureRejectWhenAllOptionsRecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L859). **negative:** `unit/verify` [`TestRFC1877ConfigureRejectEchoesUnsupportedOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L81) |
| `RFC1661-5.4-2` | All recognizable and negotiable Configuration Options are filtered out of the Configure-Reject, but otherwise the Configuration Options MUST NOT be reordered or modified in any way. (§5.4) | MUST NOT | 5.4 | **positive:** `unit/verify` [`TestRFC1661ClientRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L286). **positive:** `unit/verify` [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L831). **positive:** `unit/verify` [`TestRFC1661LCPRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L971). **positive:** `unit/verify` [`TestRFC1877ConfigureRejectEchoesUnsupportedOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L78). **negative:** `unit/verify` [`TestRFC1661ClientRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L298). **negative:** `unit/verify` [`TestRFC1661ConfigureRejectDoesNotReorderOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L877). **negative:** `unit/verify` [`TestRFC1661LCPRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L982) |
| `RFC1661-5.4-3` | On reception of a Configure-Reject, the Identifier field MUST match that of the last transmitted Configure-Request. (Section 5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L77). **positive:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L405). **negative:** `unit/verify` [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L24). **negative:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L406) |
| `RFC1661-5.4-4` | Additionally, the Configuration Options in a Configure-Reject MUST be a subset of those in the last transmitted Configure- Request. (§5.4, erratum 543) | MUST | 5.4 | **positive:** `unit/verify` [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L78). **positive:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L407). **negative:** `unit/verify` [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L25). **negative:** `unit/verify` [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L408) |
| `RFC1661-5.4-5` | Reception of a valid Configure-Reject indicates that when a new Configure-Request is sent, it MUST NOT include any of the Configuration Options listed in the Configure-Reject. (§5.4) | MUST NOT | 5.4 | **positive:** `unit/verify` [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L79). **positive:** `unit/verify` [`TestLCPRejectedOptionsStayRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L533). **positive:** `unit/verify` [`TestRFC1661ClientDropsRejectedDNSOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_dns_test.go#L149). **negative:** `unit/verify` [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L80). **negative:** `unit/verify` [`TestLCPRejectedOptionsStayRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L534) |
| `RFC1661-5.5-1` | Upon reception of a Terminate-Request, a Terminate-Ack MUST be transmitted. (Section 5.5) | MUST | 5.5 | **positive:** `unit/verify` [`TestRFC1661TerminateAckAcrossAllStates`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_rtr_ruc_states_test.go#L26). **positive:** `unit/verify` [`TestRFC1661TerminateAckSentAndLinkHeld`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L564). **negative:** `unit/verify` [`TestRFC1661NoTerminateAckForTerminateAck`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L598). **positive:** `interop/nightly` [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L98) |
| `RFC1661-5.6-1` | This MUST be reported back to the sender of the unknown Code by transmitting a Code- Reject. (Section 5.6) | MUST | 5.6 | **positive:** `unit/verify` [`TestRFC1661CodeRejectAcrossAllStates`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_rtr_ruc_states_test.go#L92). **positive:** `unit/verify` [`TestRFC1661CodeRejectForUnknownCode`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1151). **negative:** `unit/verify` [`TestRFC1661NoCodeRejectForKnownCode`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1183). **positive:** `interop/nightly` [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L84) |
| `RFC1661-5.6-2` | The Identifier field MUST be changed for each Code-Reject sent. (Section 5.6) | MUST | 5.6 | **positive:** `unit/verify` [`TestRFC1661LCPCodeRejectIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L48). **positive:** `unit/verify` [`TestRFC1661NCPCodeRejectIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L76). **negative:** no negative test. **positive:** `interop/nightly` [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L88). **{single-polarity}:** sendCodeReject (internal/component/l2tp/ppp/session_run.go) advances lcpCodeRejectID, and sendNCPCodeReject (internal/component/l2tp/ppp/ncp.go) advances the family's ipcpCodeRejectID or ipv6cpCodeRejectID, before every packet written, and no input asks ze to hold the Identifier still, so the obligation has no refusing counterpart to assert |
| `RFC1661-5.6-3` | The Rejected-Packet MUST be truncated to comply with the peer's established MRU. (Section 5.6) | MUST | 5.6 | **positive:** `unit/verify` [`TestRFC1661CodeRejectTruncatedToMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L122). **negative:** `unit/verify` [`TestRFC1661CodeRejectKeptWhenItFits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L185). **positive:** `interop/nightly` [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L93) |
| `RFC1661-5.7-1` | If the LCP automaton is in the Opened state, then this MUST be reported back to the peer by transmitting a Protocol-Reject. (Section 5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestRFC1661UnsupportedProtocolRejectedInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L40). **negative:** `unit/verify` [`TestRFC1661UnsupportedProtocolNotRejectedBeforeOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L88) |
| `RFC1661-5.7-2` | Upon reception of a Protocol-Reject, the implementation MUST stop sending packets of the indicated protocol at the earliest opportunity. (Section 5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestProtocolRejectAfterSessionUpWithdrawsFamily`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L335). **positive:** `unit/verify` [`TestProtocolRejectIPv6CPKeepsIPv4Session`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L247). **negative:** `unit/verify` [`TestProtocolRejectIPCPKeepsIPv6Session`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L263) |
| `RFC1661-5.7-3` | The Identifier field MUST be changed for each Protocol-Reject sent. (Section 5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestRFC1661ProtocolRejectIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L136). **negative:** no negative test. **{single-polarity}:** sendProtocolReject (internal/component/l2tp/ppp/session_run.go) advances protocolRejectID before every packet it writes, and no input asks ze to hold the Identifier still, so the obligation has no refusing counterpart to assert |
| `RFC1661-5.7-4` | The Rejected-Information MUST be truncated to comply with the peer's established MRU. (Section 5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestRFC1661ProtocolRejectInformationTruncatedToMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L165). **negative:** `unit/verify` [`TestRFC1661ProtocolRejectInformationKeptWhenItFits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L200) |
| `RFC1661-5.8-1` | Upon reception of an Echo-Request in the LCP Opened state, an Echo-Reply MUST be transmitted. (Section 5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestRFC1661EchoReplyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1204). **negative:** `unit/verify` [`TestRFC1661NoEchoOutsideOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1245) |
| `RFC1661-5.8-2` | Echo-Request and Echo-Reply packets MUST only be sent in the LCP Opened state. (Section 5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestRFC1661EchoReplyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1207). **positive:** `unit/verify` [`TestRFC1661KeepaliveEchoOnlyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L125). **negative:** `unit/verify` [`TestClientLCPEchoBeforeOpenDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_transition_test.go#L115). **negative:** `unit/verify` [`TestRFC1661KeepaliveEchoOnlyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L126). **negative:** `unit/verify` [`TestRFC1661NoEchoOutsideOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1249) |
| `RFC1661-5.9-1` | Discard-Request packets MUST only be sent in the LCP Opened state. (Section 5.9) | MUST | 5.9 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze sends no Discard-Request, so the condition never arises and no test asserts it: LCPDiscardRequest is a constant and a name in internal/component/l2tp/ppp/lcp.go, and internal/component/l2tp/ppp/session_run.go reads it on reception only; plan/post-release/features/spec-ppp-discard-request-sender.md |
| `RFC1661-5.9-2` | On reception, the receiver MUST silently discard any Discard- Request that it receives. (Section 5.9) | MUST | 5.9 | **positive:** `unit/verify` [`TestRFC1661DiscardRequestSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1274). **negative:** no negative test. **{single-polarity}:** the obligation covers ANY Discard-Request, so no conforming Discard-Request exists that must instead draw a reply, and no input can make the required silence wrong. The discrimination against a receiver that answers nothing at all is carried by TestRFC1661EchoReplyInOpened, which is tagged for the Echo requirements it actually drives (RFC1661-5.8-1, RFC1661-5.8-2), not for this one |
| `RFC1661-6.2-1` | An implementation MUST NOT include multiple Authentication- Protocol Configuration Options in its Configure-Request packets. (Section 6.2) | MUST NOT | 6.2 | **positive:** `unit/verify` [`TestRFC1661SingleAuthProtocolOptionInRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1319). **negative:** no negative test. **{single-polarity}:** LCPOptions.AuthProto is a single uint16 (internal/component/l2tp/ppp/lcp_options.go) and BuildLocalConfigRequest appends the option once (internal/component/l2tp/ppp/lcp_options.go), so no input produces two Authentication-Protocol options and there is no violating case to assert |
| `RFC1661-6.4-1` | If an implementation does transmit a Configure-Request with a Magic-Number Configuration Option, then it MUST NOT respond with a Configure-Reject when it receives a Configure-Request with a Magic-Number Configuration Option. (Section 6.4) | MUST NOT | 6.4 | **positive:** `unit/verify` [`TestRFC1661ZeroMagicNumberRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1397). **negative:** `unit/verify` [`TestRFC1661UnknownOptionRejectedWhileMagicIsNot`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1369) |
| `RFC1661-6.4-2` | If Magic-Number has been successfully negotiated, an implementation MUST transmit these packets with the Magic-Number field set to its negotiated Magic-Number. (Section 6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestEchoRequestCarriesNegotiatedMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L418). **positive:** `unit/verify` [`TestRFC1661EchoReplyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1216). **negative:** `unit/verify` [`TestEchoRequestCarriesNegotiatedMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L419). **negative:** `unit/verify` [`TestRFC1661EchoReplyDoesNotMirrorPeerMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1436) |
| `RFC1661-6.4-3` | A Magic-Number of zero is illegal and MUST always be Nak'd, if it is not Rejected outright. (Section 6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestRFC1661ClientNaksZeroMagicInAWellFormedRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_negotiation_test.go#L44). **positive:** `unit/verify` [`TestRFC1661ClientNaksZeroMagicWithAValueOfItsOwn`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L455). **positive:** `unit/verify` [`TestRFC1661ZeroMagicNumberRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1389). **negative:** `unit/verify` [`TestRFC1661ClientAcksANonZeroMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_negotiation_test.go#L82). **negative:** `unit/verify` [`TestRFC1661ClientNaksZeroMagicWithAValueOfItsOwn`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L461). **negative:** `unit/verify` [`TestRFC1661PeerMagicNumberAcked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1350) |
| `RFC1661-6.5-1` | By default, all implementations MUST transmit packets with two octet PPP Protocol fields. (Section 6.5) | MUST | 6.5 | **positive:** `unit/verify` [`TestRFC1661TwoOctetProtocolField`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L254). **negative:** no negative test. **{single-polarity}:** this is a transmit obligation and WriteFrame has no compressed branch at all -- WriteFrame always writes the Protocol with binary.BigEndian.PutUint16 (internal/component/l2tp/ppp/frame.go), so no configuration or negotiated option produces a single-octet transmit to assert against. The positive test drives both PFC settings to show the option cannot change the encoder; the receive-side refusal of a one-octet Protocol is the separate RFC1661-6.5-3 |
| `RFC1661-6.5-2` | Compressed Protocol fields MUST NOT be transmitted unless this Configuration Option has been negotiated. (Section 6.5) | MUST NOT | 6.5 | **positive:** `unit/verify` [`TestRFC1661TwoOctetProtocolField`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L258). **negative:** no negative test. **{single-polarity}:** WriteFrame (internal/component/l2tp/ppp/frame.go) has no compressed-Protocol branch, so ze transmits an uncompressed Protocol field whether or not the option is negotiated and there is no compressed-transmit case to contrast |
| `RFC1661-6.5-3` | When negotiated, PPP implementations MUST accept PPP packets with either double-octet or single-octet Protocol fields, and MUST NOT distinguish between them. (§6.5) | MUST | 6.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** whole-stack reception remains unverified. ParseFrame in internal/component/l2tp/ppp/frame.go reads a two-octet Protocol field, but that alone does not establish a failure after applicable directional negotiation and Linux PPP receive normalization. The negotiated kernel boundary needs proof. |
| `RFC1661-6.6-1` | By default, all implementations MUST transmit frames with Address and Control fields appropriate to the link framing. (Section 6.6) | MUST | 6.6 | **positive:** `unit/verify` [`TestPPPFramesKeepAddressAndControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_address_control_integration_linux_test.go#L50). **positive:** `unit/verify` [`TestPPPoEFrameHasNoAddressAndControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_address_control_integration_linux_test.go#L48). **negative:** no negative test. **positive:** `interop/nightly` [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L101). **{lower-layer}:** Linux PPP channels over L2TP and PPPoE (net/l2tp/l2tp_ppp.c pppol2tp_xmit, drivers/net/ppp/pppoe.c pppoe_xmit), linux:CONFIG_PPPOL2TP; internal/component/l2tp/ppp/session_run.go::writeFrame writes the Protocol field and payload that internal/component/l2tp/ppp/frame.go::WriteFrame builds to the /dev/ppp channel, and the kernel adds the Address and Control octets 0xFF 0x03 to every L2TP frame and none to a PPPoE frame, whose RFC 2516 framing carries none; ze sets no channel flag that changes this, and no VPP path carries ze's PPP sessions |
| `RFC1661-6.6-2` | The Address and Control fields MUST NOT be compressed when sending any LCP packet. (Section 6.6) | MUST NOT | 6.6 | **positive:** `unit/verify` [`TestPPPFramesKeepAddressAndControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_address_control_integration_linux_test.go#L51). **positive:** `interop/nightly` [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L105). **negative:** `interop/nightly` [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L107). **{lower-layer}:** Linux PPP channel over L2TP (net/l2tp/l2tp_ppp.c pppol2tp_xmit), linux:CONFIG_PPPOL2TP; internal/component/l2tp/ppp/session_run.go::writeFrame hands every LCP packet to the /dev/ppp channel as Protocol field and payload, and pppol2tp_xmit pushes the uncompressed 0xFF 0x03 header onto every frame whatever ACFC negotiated; ze acks a peer's ACFC (internal/component/l2tp/ppp/lcp_options.go::negotiatePeerOption, refused on PPPoE) but sets no channel compression flag, so no LCP packet leaves compressed, and no VPP path carries ze's PPP sessions |
| `RFC1661-4.6-1` | The Restart timer MUST be configurable (§4.6) | MUST | 4.6 | **positive:** `unit/verify` [`TestConfiguredLCPRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L38). **positive:** `unit/verify` [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L19). **positive:** `unit/verify` [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L60). **positive:** `unit/verify` [`TestLCPConfiguredBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_restart_timer_test.go#L96). **positive:** `unit/verify` [`TestPPPoEClientLCPConfiguredInitialBudgetEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_lcp_timing_integration_linux_test.go#L21). **positive:** `unit/verify` [`TestPPPoEClientLCPTimingFromConfig`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_client_lcp_timing_test.go#L65). **positive:** `unit/verify` [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L13). **positive:** `unit/verify` [`TestPPPoEStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_timing_linux_test.go#L24). **positive:** `unit/verify` [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L36). **negative:** `unit/verify` [`TestConfiguredLCPRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L39) |
| `RFC1661-4.6-2` | Max-Terminate MUST be configurable (§4.6) | MUST | 4.6 | **positive:** `unit/verify` [`TestConfiguredLCPMaxTerminate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L158). **positive:** `unit/verify` [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L20). **positive:** `unit/verify` [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L61). **positive:** `unit/verify` [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L14). **positive:** `unit/verify` [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L37). **positive:** `unit/verify` [`TestRFC1661PPPoEServerSessionUsesConfiguredMaxTerminate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_start_session_limits_test.go#L61). **negative:** `unit/verify` [`TestConfiguredLCPMaxTerminate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L159) |
| `RFC1661-4.6-3` | Max-Configure MUST be configurable (§4.6) | MUST | 4.6 | **positive:** `unit/verify` [`TestConfiguredLCPMaxConfigure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L86). **positive:** `unit/verify` [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L21). **positive:** `unit/verify` [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L62). **positive:** `unit/verify` [`TestLCPConfiguredBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_restart_timer_test.go#L97). **positive:** `unit/verify` [`TestPPPoEClientLCPConfiguredInitialBudgetEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_lcp_timing_integration_linux_test.go#L22). **positive:** `unit/verify` [`TestPPPoEClientLCPTimingFromConfig`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_client_lcp_timing_test.go#L66). **positive:** `unit/verify` [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L15). **positive:** `unit/verify` [`TestPPPoEStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_timing_linux_test.go#L25). **positive:** `unit/verify` [`TestProxyLCPRenegotiationUsesConfiguredRestartBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_restart_budget_test.go#L20). **positive:** `unit/verify` [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L38). **negative:** `unit/verify` [`TestConfiguredLCPMaxConfigure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L87). **negative:** `unit/verify` [`TestProxyLCPRenegotiationAnswerStopsRestartBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_restart_budget_test.go#L69) |
| `RFC1661-4.6-4` | Max-Failure MUST be configurable (§4.6) | MUST | 4.6 | **positive:** `unit/verify` [`TestConfiguredLCPMaxFailure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L199). **positive:** `unit/verify` [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L22). **positive:** `unit/verify` [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L63). **positive:** `unit/verify` [`TestPPPoEClientLCPConfiguredMaxFailureEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_max_failure_integration_linux_test.go#L24). **positive:** `unit/verify` [`TestPPPoEClientLCPMaxFailureFromConfig`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_client_lcp_max_failure_test.go#L22). **positive:** `unit/verify` [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L16). **positive:** `unit/verify` [`TestRFC1661ClientMaxFailureConvertsFurtherNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_max_failure_test.go#L20). **positive:** `unit/verify` [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L39). **positive:** `unit/verify` [`TestRFC1661PPPoEServerSessionUsesConfiguredMaxFailure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_start_session_limits_test.go#L116). **negative:** `unit/verify` [`TestConfiguredLCPMaxFailure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L200). **negative:** `unit/verify` [`TestRFC1661ClientMaxFailureAckRenewsBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_max_failure_test.go#L58) |
| `RFC1661-4.4-1` | In addition to setting the Restart counter, the implementation MUST set the timeout period to the initial value when Restart timer backoff is used. (Section 4.4) | MUST | 4.4 - Actions | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: armRestartTimer in internal/component/l2tp/ppp/session_run.go resets the Restart timer to the configured constant period and applies no backoff, so the condition never holds; no test asserts it |
| `RFC1661-4.4-2` | In addition to zeroing the Restart counter, the implementation MUST set the timeout period to an appropriate value. (Section 4.4) | MUST | 4.4 - Actions | **positive:** `unit/verify` [`TestConfiguredLCPZeroRestartPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L243). **positive:** `unit/verify` [`TestLCPPeerTerminateRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_restart_counter_test.go#L135). **negative:** `unit/verify` [`TestConfiguredLCPZeroRestartPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L244). **negative:** `unit/verify` [`TestLCPPeerTerminateRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_restart_counter_test.go#L136) |
| `RFC1661-5.5-2` | On transmission, the Identifier field MUST be changed whenever the content of the Data field changes, and whenever a valid reply has been received for a previous request. (§5.5) | MUST | 5.5 | **positive:** `unit/verify` [`TestTerminateRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L59). **negative:** `unit/verify` [`TestTerminateRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L60) |
| `RFC1661-5.8-4` | On transmission, the Identifier field MUST be changed whenever the content of the Data field changes, and whenever a valid reply has been received for a previous request. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestEchoRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L89). **negative:** `unit/verify` [`TestEchoRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L90) |
| `RFC1661-5.8-5` | Until the Magic-Number Configuration Option has been successfully negotiated, the Magic- Number MUST be transmitted as zero. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestMagicNumberZeroUntilNegotiated`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L134). **negative:** `unit/verify` [`TestMagicNumberZeroUntilNegotiated`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L135) |
| `RFC1661-5.9-3` | The Identifier field MUST be changed for each Discard-Request sent. (Section 5.9) | MUST | 5.9 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze sends no Discard-Request, so the condition never arises and no test asserts it: LCPDiscardRequest is a constant and a name in internal/component/l2tp/ppp/lcp.go, and internal/component/l2tp/ppp/session_run.go reads it on reception only; plan/post-release/features/spec-ppp-discard-request-sender.md |
| `RFC1661-6.1-1` | If smaller packets are requested, an implementation MUST still be able to receive the full 1500 octet information field in case link synchronization is lost. (Section 6.1) | MUST | 6.1 | **positive:** `unit/verify` [`TestFullInformationFieldReceived`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L282). **positive:** `unit/verify` [`TestReceiveFullFrameBelowConfiguredMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_policy_driver_test.go#L124). **negative:** `unit/verify` [`TestReceiveFullFrameBelowConfiguredMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_policy_driver_test.go#L125) |
| `RFC1661-6.4-5` | Before this Configuration Option is requested, an implementation MUST choose its Magic-Number. (Section 6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestMagicNumberChosenBeforeRequested`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L20). **negative:** `unit/verify` [`TestMagicNumberChosenBeforeRequested`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L21) |
| `RFC1661-6.4-6` | If the two Magic-Numbers are equal, then it is possible, but not certain, that the link is looped-back and that this Configure-Request is actually the one last sent.  To determine this, a Configure-Nak MUST be sent specifying a different Magic-Number value. (§6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestEqualMagicNumberIsNaked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L66). **negative:** `unit/verify` [`TestEqualMagicNumberIsNaked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L67) |
| `RFC1661-6.4-7` | If the Magic-Number is equal to the one sent in the last Configure-Nak, the possibility of a looped-back link is increased, and a new Magic-Number MUST be chosen. (Section 6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestClientLCPMagicNakRedrawsAndUsesNegotiatedValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L187). **positive:** `unit/verify` [`TestMagicNumberRedrawnOnNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L192). **positive:** `unit/verify` [`TestRFC1661LoopedNakMagicChoosesNewMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_loop_test.go#L79). **negative:** `unit/verify` [`TestClientLCPMagicNakRedrawsAndUsesNegotiatedValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L188). **negative:** `unit/verify` [`TestMagicNumberRedrawnOnNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L193). **negative:** `unit/verify` [`TestRFC1661LoopedNakMagicRefusesRepeatedDraw`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_loop_test.go#L101) |
| `RFC1661-6.4-8` | All received Magic-Number fields MUST be equal to either zero or the peer's unique Magic-Number, depending on whether or not the peer negotiated a Magic-Number. (Section 6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestReceivedMagicNumberMustBePeers`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L230). **positive:** `unit/verify` [`TestReceivedMagicNumberZeroWhenPeerNegotiatedNone`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L361). **negative:** `unit/verify` [`TestReceivedMagicNumberMustBePeers`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L231). **negative:** `unit/verify` [`TestReceivedMagicNumberZeroWhenPeerNegotiatedNone`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L362) |
| `RFC1661-5-3` | When a packet is received with an invalid Identifier field, the packet is silently discarded without affecting the automaton. (§5) | MUST | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ValidateLCPReply in internal/component/l2tp/ppp/lcp.go discards a Configure-Ack, Configure-Nak or Configure-Reject whose Identifier is not that of the last Configure-Request. An Echo-Reply is not held to its request: handleLCPPacket in internal/component/l2tp/ppp/session_run.go accepts one with any Identifier and clears the count of unanswered Echo-Requests, and the PPPoE client does the same (openedLCP.receive in internal/component/l2tp/pppoeclient/lcp_opened.go) when the Magic-Number is the peer's. For IPCP the client matches a reply with its last Configure-Request while IPCP negotiates and once it is Opened or Stopped (ipcpRequest.answeredBy in internal/component/l2tp/pppoeclient/ipcp_request.go) |
| `RFC1661-5.2-5` | The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Ack. (§5.2) | MUST | 5.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: sendConfigureAck in internal/component/l2tp/ppp/session_run.go and sendLCPAck in internal/component/l2tp/pppoeclient/session.go meet it, because each writes the Identifier of the request it answers; no test is tagged for it |
| `RFC1661-5.3-12` | The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Nak. (§5.3) | MUST | 5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: sendConfigureNakOrReject in internal/component/l2tp/ppp/session_run.go and negotiateLCP in internal/component/l2tp/pppoeclient/session.go meet it, because each passes the Identifier of the request it answers to the reply; no test is tagged for it |
| `RFC1661-5.4-6` | The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Reject. (§5.4) | MUST | 5.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: sendConfigureNakOrReject in internal/component/l2tp/ppp/session_run.go and negotiateLCP in internal/component/l2tp/pppoeclient/session.go meet it, because each passes the Identifier of the request it answers to the reply; no test is tagged for it |
| `RFC1661-5.5-5` | On reception, the Identifier field of the Terminate-Request is copied into the Identifier field of the Terminate-Ack packet. (§5.5) | MUST | 5.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: sendTerminateAck in internal/component/l2tp/ppp/session_run.go and sendTerminateAck in internal/component/l2tp/pppoeclient/session.go meet it, because each writes the Identifier of the request it answers; no test is tagged for it |
| `RFC1661-5.7-6` | Protocol-Reject packets can only be sent in the LCP Opened state. (§5.7) | MUST | 5.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: rejectUnsupportedProtocol in internal/component/l2tp/ppp/session_run.go meets it, because it reads the LCP state and sends nothing outside Opened, and the PPPoE client calls its sendProtocolReject only after negotiateLCP has reached Opened; no test is tagged for it |
| `RFC1661-5.8-6` | On reception, the Identifier field of the Echo-Request is copied into the Identifier field of the Echo-Reply packet. (§5.8) | MUST | 5.8 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: sendEchoReply in internal/component/l2tp/ppp/session_run.go and sendEchoReply in internal/component/l2tp/pppoeclient/session.go meet it, because each writes the Identifier of the request it answers; no test is tagged for it |
| `RFC1661-6.5-4` | The Protocol field is never compressed when sending any LCP packet. (§6.5) | MUST NOT | 6.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: WriteFrame in internal/component/l2tp/ppp/frame.go meets it, because it writes a two-octet Protocol field for every packet and has no compressed form; no test is tagged for it |
| `RFC1661-4.6-5` | The Restart timer MUST be configurable, but SHOULD default to three (3) seconds. (§4.6) | SHOULD | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.6-6` | Max-Terminate MUST be configurable, but SHOULD default to two (2) transmissions. (§4.6) | SHOULD | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.6-7` | Max-Configure MUST be configurable, but SHOULD default to ten (10) transmissions. (§4.6) | SHOULD | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.6-8` | Max-Failure MUST be configurable, but SHOULD default to five (5) transmissions. (§4.6) | SHOULD | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-1.2-1` | The implementation SHOULD provide the capability of logging the error, including the contents of the silently discarded packet, and SHOULD record the event in a statistics counter. (§1.2) | SHOULD | 1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.5-5` | Authentication SHOULD take place as soon as possible after link establishment. (§3.5) | SHOULD | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.5-6` | If authentication fails, the authenticator SHOULD proceed instead to the Link Termination phase. (§3.5) | SHOULD | 3.5 | **positive:** `unit/verify` [`TestAuthRefusalTerminationCleanup`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L148). **negative:** `unit/verify` [`TestAuthRefusalTerminationCleanup`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L149) |
| `RFC1661-3.5-7` | An implementation SHOULD NOT fail authentication simply due to timeout or lack of response. (§3.5) | SHOULD NOT | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.6-4` | Because an implementation may initially use a significant amount of time for link quality determination, implementations SHOULD avoid fixed timeouts when waiting for their peers to configure a NCP. (§3.6) | SHOULD | 3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.7-3` | After the exchange of Terminate packets, the implementation SHOULD signal the physical-layer to disconnect in order to enforce the termination of the link, particularly in the case of an authentication failure. (§3.7) | SHOULD | 3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.7-4` | The sender of the Terminate-Request SHOULD disconnect after receiving a Terminate-Ack, or after the Restart counter expires. (§3.7) | SHOULD | 3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.7-5` | The receiver of a Terminate-Request SHOULD wait for the peer to disconnect (§3.7) | SHOULD | 3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.1-4` | Configuration Options SHOULD NOT be included with default values. (§5.1) | SHOULD NOT | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.6-4` | Upon reception of the Code-Reject of a code which is fundamental to this version of the protocol, the implementation SHOULD report the problem and drop the connection, since it is unlikely that the situation can be rectified automatically. (§5.6) | SHOULD | 5.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.7-5` | Protocol-Reject packets received in any state other than the LCP Opened state SHOULD be silently discarded. (§5.7) | SHOULD | 5.7 | **positive:** `unit/verify` [`TestProtocolRejectIgnoredOutsideLCPOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L284). **negative:** `unit/verify` [`TestProtocolRejectIPv6CPKeepsIPv4Session`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L252) |
| `RFC1661-5.8-3` | Echo-Request and Echo-Reply packets received in any state other than the LCP Opened state SHOULD be silently discarded. (§5.8) | SHOULD | 5.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.2-2` | Instead, it SHOULD attempt to configure the most desirable protocol first.  If that protocol is Configure-Nak'd, then the implementation SHOULD attempt the next most desirable protocol in the next Configure-Request. (§6.2) | SHOULD | 6.2 | **positive:** `unit/verify` [`TestAuthAllowSelectionMatrix`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L31). **negative:** `unit/verify` [`TestAuthAllowSelectionMatrix`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L32) |
| `RFC1661-6.4-4` | It is recommended that the Magic- Number be chosen in the most random manner possible in order to guarantee with very high probability that an implementation will arrive at a unique number. (§6.4) | SHOULD | 6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.2-1` | After the peer fails to respond to Configure-Requests, an implementation MAY wait passively for the peer to send Configure-Requests.  In this case, the This-Layer-Finished action is not used for the TO- event in states Req-Sent, Ack- Rcvd and Ack-Sent.  This option is useful for dedicated circuits, or circuits which have no status signals available, but SHOULD NOT be used for switched circuits. (§4.2) | SHOULD NOT | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.5-9` | The authentication SHOULD allow some method of retransmission, and proceed to the Link Termination phase only after a number of authentication attempts has been exceeded. (§3.5) | SHOULD | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.7-6` | PPP SHOULD proceed to the Link Dead phase. (§3.7) | SHOULD | 3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.2-2` | When entering the Opened state, the implementation SHOULD signal the upper layers that it is now Up. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.2-3` | Conversely, when leaving the Opened state, the implementation SHOULD signal the upper layers that it is now Down. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.3-4` | At the very least, this occurance SHOULD be logged. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.3-5` | When authentication fails, the link SHOULD be terminated, to prevent attack by repetition and denial of service to other users. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.4-4` | No transition is taken, and the implementation SHOULD NOT reset or freeze. (§4.4) | SHOULD NOT | 4.4 - Actions | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.4-5` | The lower layer SHOULD respond with an Up event when the lower layer is available. (§4.4) | SHOULD | 4.4 - Actions | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.4-6` | The lower layer SHOULD respond with a Down event when the lower layer has terminated. (§4.4) | SHOULD | 4.4 - Actions | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.5-1` | Implementors should keep this in mind and SHOULD implement loop detection mechanisms or higher level timeouts. (§4.5) | SHOULD | 4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.6-10` | The Restart timer SHOULD be based on the speed of the link. (§4.6) | SHOULD | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.6-11` | Higher speed links, or links with low switching latency, SHOULD have correspondingly faster retransmission times. (§4.6) | SHOULD | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.6-12` | The initial value SHOULD be large enough to account for the size of the packets, twice the round trip time for transmission at the link speed, and at least an additional 100 milliseconds to allow the peer to process the packets before responding. (§4.6) | SHOULD | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.3-11` | When multiple instances of a Configuration Option are present, the peer SHOULD select a single value to include in its next Configure-Request packet. (§5.3) | SHOULD | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.5-3` | An implementation wishing to close a connection SHOULD transmit a Terminate-Request. (§5.5) | SHOULD | 5.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.5-4` | Terminate-Request packets SHOULD continue to be sent until Terminate-Ack is received, the lower layer indicates that it has gone down, or a sufficiently large number have been transmitted such that the peer is down with reasonable certainty. (§5.5) | SHOULD | 5.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6-3` | An implementation which does not understand any option SHOULD interoperate with one which implements every option. (§6) | SHOULD | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.2-3` | An implementation receiving a Configure-Ack SHOULD expect the peer to authenticate with the acknowledged protocol. (§6.2) | SHOULD | 6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.3-1` | An implementation receiving a Configure-Ack SHOULD expect the peer to send the acknowledged protocol. (§6.3) | SHOULD | 6.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.4-9` | If the two Magic-Numbers are different, then the link is not looped-back, and the Magic-Number SHOULD be acknowledged. (§6.4) | SHOULD | 6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.4-10` | The Magic-Number field of these packets SHOULD be inspected on reception. (§6.4) | SHOULD | 6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.4-11` | A new Configure-Request SHOULD NOT be sent to the peer until normal processing would cause it to be sent (that is, until a Configure- Nak is received or the Restart timer runs out). (§6.4) | SHOULD NOT | 6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.4-12` | In this case, an implementation SHOULD act as if the negotiation had been successful (as if it had instead received a Configure-Ack). (§6.4) | SHOULD | 6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.4-13` | In either case, a new Configure- Request SHOULD be sent with the new Magic-Number. (§6.4) | SHOULD | 6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-6.4-14` | If a good source of uniqueness cannot be found, it is recommended that this Configuration Option not be enabled; Configure-Requests with the option SHOULD NOT be transmitted and any Magic-Number Configuration Options which the peer sends SHOULD be either acknowledged or rejected. (§6.4) | SHOULD NOT | 6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-3.5-8` | Authentication SHOULD take place as soon as possible after link establishment.  However, link quality determination MAY occur concurrently. (§3.5) | MAY | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-4.6-9` | Instead of a constant value, the Restart timer MAY begin at an initial small value and increase to the configured final value.  Each successive value less than the final value SHOULD be at least twice the previous value. (§4.6) | MAY | 4.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.1-5` | For retransmissions, the Identifier MAY remain unchanged. (§5.1) | MAY | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.3-9` | Reception of a valid Configure-Nak indicates that when a new Configure-Request is sent, the Configuration Options MAY be modified as specified in the Configure-Nak. (§5.3) | MAY | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC1661-5.3-10` | Finally, an implementation may be configured to request the negotiation of a specific Configuration Option.  If that option is not listed, then that option MAY be appended to the list of Nak'd Configuration Options, in order to prompt the peer to include that option in its next Configure-Request packet. (§5.3) | MAY | 5.3 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC1661-2-2`](#rfc1661-2-2) The maximum length for the Information field, including Padding, but not including the Protocol field, is termed the Maximum Receive Unit (MRU), which defaults to 1500 octets. (§2) | {gap}, no test | gap in proof: both roles take the transmit limit from TransmitMRU (internal/component/l2tp/ppp/session_run.go), the smaller of the peer's MRU, 1500 when it negotiated none, and Ze's own limit. On the shared L2TP and PPPoE server, writeFrame in the same file refuses a longer frame. The PPPoE client cuts its Echo-Reply, Code-Reject and Protocol-Reject to the limit, withholds an LCP, IPCP or IPv6CP Configure reply above it (replyWithheld in internal/component/l2tp/pppoeclient/lcp_opened.go, sendLCPOptionReply in internal/component/l2tp/pppoeclient/session.go), and refuses to authenticate with a PAP or CHAP packet above it (credentialsTooLong in the same file); no test is tagged for it |
| [`RFC1661-5-1`](#rfc1661-5-1) The Length MUST NOT exceed the MRU of the link. (§5) | {gap}, no test | gap in proof: on the shared L2TP and PPPoE server, writeFrame in internal/component/l2tp/ppp/session_run.go refuses any LCP packet longer than transmitMRU allows, and the Echo-Reply, Code-Reject and Protocol-Reject are cut to that limit. The PPPoE client cuts the same three replies to TransmitMRU and withholds a longer Configure-Ack, Configure-Nak or Configure-Reject (replyWithheld in internal/component/l2tp/pppoeclient/lcp_opened.go, sendLCPOptionReply in internal/component/l2tp/pppoeclient/session.go); no test is tagged for it |
| [`RFC1661-3.5-2`](#rfc1661-3.5-2) An implementation MUST NOT allow the exchange of link quality determination packets to delay authentication indefinitely. (Section 3.5) | {gap}, no test | gap in proof: internal/component/l2tp/ppp/lcp_options.go::negotiatePeerOption meets it, because it Configure-Rejects the Quality-Protocol option (type 4) as an unknown type, so ze exchanges no link quality determination packet that could delay authentication; no test asserts it |
| [`RFC1661-3.5-4`](#rfc1661-3.5-4) All other packets received during this phase MUST be silently discarded. (Section 3.5) | {gap}, no test | RFC 1661 gives two answers for an unsupported protocol received during authentication. Section 3.5 discards it, while Sections 3.6 and 5.7 require a Protocol-Reject for it whenever LCP is Opened, and LCP is Opened in this phase. The shared L2TP and PPPoE server follows Sections 3.6 and 5.7: rejectUnsupportedProtocol in internal/component/l2tp/ppp/session_run.go answers a protocol such as CCP with a Protocol-Reject. handleFrame in the same file silently discards IPCP and IPv6CP received before authentication completes. Phase and lifetime tests exist, and none covers every protocol type |
| [`RFC1661-3.7-2`](#rfc1661-3.7-2) Any non-LCP packets received during this phase MUST be silently discarded. (Section 3.7) | {gap}, no test | handleFrame and performAction in internal/component/l2tp/ppp/session_run.go now gate NCP on the current LCP lifetime and clear admission when that lifetime ends. Bounded lifecycle tests exist; complete requirement-level proof remains open. |
| [`RFC1661-5.3-4`](#rfc1661-5.3-4) When a particular type of Configuration Option can be listed more than once with different values, the Configure-Nak MUST include a list of all values for that option which are acceptable to the Configure-Nak sender. (Section 5.3) | {gap}, no test | gap in proof: the condition never holds for ze, because RFC 1661 Section 6 lists no Configuration Option that can be listed more than once and ze negotiates only types 1, 2, 3, 5, 7 and 8 (internal/component/l2tp/ppp/lcp_options.go::negotiatePeerOption); no test asserts that no input yields a multi-value Configure-Nak |
| [`RFC1661-5.9-1`](#rfc1661-5.9-1) Discard-Request packets MUST only be sent in the LCP Opened state. (Section 5.9) | {gap}, no test | Ze sends no Discard-Request, so the condition never arises and no test asserts it: LCPDiscardRequest is a constant and a name in internal/component/l2tp/ppp/lcp.go, and internal/component/l2tp/ppp/session_run.go reads it on reception only; plan/post-release/features/spec-ppp-discard-request-sender.md |
| [`RFC1661-6.5-3`](#rfc1661-6.5-3) When negotiated, PPP implementations MUST accept PPP packets with either double-octet or single-octet Protocol fields, and MUST NOT distinguish between them. (§6.5) | {gap}, no test | whole-stack reception remains unverified. ParseFrame in internal/component/l2tp/ppp/frame.go reads a two-octet Protocol field, but that alone does not establish a failure after applicable directional negotiation and Linux PPP receive normalization. The negotiated kernel boundary needs proof. |
| [`RFC1661-4.4-1`](#rfc1661-4.4-1) In addition to setting the Restart counter, the implementation MUST set the timeout period to the initial value when Restart timer backoff is used. (Section 4.4) | {gap}, no test | gap in proof: armRestartTimer in internal/component/l2tp/ppp/session_run.go resets the Restart timer to the configured constant period and applies no backoff, so the condition never holds; no test asserts it |
| [`RFC1661-5.9-3`](#rfc1661-5.9-3) The Identifier field MUST be changed for each Discard-Request sent. (Section 5.9) | {gap}, no test | Ze sends no Discard-Request, so the condition never arises and no test asserts it: LCPDiscardRequest is a constant and a name in internal/component/l2tp/ppp/lcp.go, and internal/component/l2tp/ppp/session_run.go reads it on reception only; plan/post-release/features/spec-ppp-discard-request-sender.md |
| [`RFC1661-5-3`](#rfc1661-5-3) When a packet is received with an invalid Identifier field, the packet is silently discarded without affecting the automaton. (§5) | {gap}, no test | ValidateLCPReply in internal/component/l2tp/ppp/lcp.go discards a Configure-Ack, Configure-Nak or Configure-Reject whose Identifier is not that of the last Configure-Request. An Echo-Reply is not held to its request: handleLCPPacket in internal/component/l2tp/ppp/session_run.go accepts one with any Identifier and clears the count of unanswered Echo-Requests, and the PPPoE client does the same (openedLCP.receive in internal/component/l2tp/pppoeclient/lcp_opened.go) when the Magic-Number is the peer's. For IPCP the client matches a reply with its last Configure-Request while IPCP negotiates and once it is Opened or Stopped (ipcpRequest.answeredBy in internal/component/l2tp/pppoeclient/ipcp_request.go) |
| [`RFC1661-5.2-5`](#rfc1661-5.2-5) The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Ack. (§5.2) | {gap}, no test | gap in proof: sendConfigureAck in internal/component/l2tp/ppp/session_run.go and sendLCPAck in internal/component/l2tp/pppoeclient/session.go meet it, because each writes the Identifier of the request it answers; no test is tagged for it |
| [`RFC1661-5.3-12`](#rfc1661-5.3-12) The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Nak. (§5.3) | {gap}, no test | gap in proof: sendConfigureNakOrReject in internal/component/l2tp/ppp/session_run.go and negotiateLCP in internal/component/l2tp/pppoeclient/session.go meet it, because each passes the Identifier of the request it answers to the reply; no test is tagged for it |
| [`RFC1661-5.4-6`](#rfc1661-5.4-6) The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Reject. (§5.4) | {gap}, no test | gap in proof: sendConfigureNakOrReject in internal/component/l2tp/ppp/session_run.go and negotiateLCP in internal/component/l2tp/pppoeclient/session.go meet it, because each passes the Identifier of the request it answers to the reply; no test is tagged for it |
| [`RFC1661-5.5-5`](#rfc1661-5.5-5) On reception, the Identifier field of the Terminate-Request is copied into the Identifier field of the Terminate-Ack packet. (§5.5) | {gap}, no test | gap in proof: sendTerminateAck in internal/component/l2tp/ppp/session_run.go and sendTerminateAck in internal/component/l2tp/pppoeclient/session.go meet it, because each writes the Identifier of the request it answers; no test is tagged for it |
| [`RFC1661-5.7-6`](#rfc1661-5.7-6) Protocol-Reject packets can only be sent in the LCP Opened state. (§5.7) | {gap}, no test | gap in proof: rejectUnsupportedProtocol in internal/component/l2tp/ppp/session_run.go meets it, because it reads the LCP state and sends nothing outside Opened, and the PPPoE client calls its sendProtocolReject only after negotiateLCP has reached Opened; no test is tagged for it |
| [`RFC1661-5.8-6`](#rfc1661-5.8-6) On reception, the Identifier field of the Echo-Request is copied into the Identifier field of the Echo-Reply packet. (§5.8) | {gap}, no test | gap in proof: sendEchoReply in internal/component/l2tp/ppp/session_run.go and sendEchoReply in internal/component/l2tp/pppoeclient/session.go meet it, because each writes the Identifier of the request it answers; no test is tagged for it |
| [`RFC1661-6.5-4`](#rfc1661-6.5-4) The Protocol field is never compressed when sending any LCP packet. (§6.5) | {gap}, no test | gap in proof: WriteFrame in internal/component/l2tp/ppp/frame.go meets it, because it writes a two-octet Protocol field for every packet and has no compressed form; no test is tagged for it |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC1661-2-1`](#rfc1661-2-1)

All Protocols MUST be odd; the least significant bit of the least significant octet MUST equal "1".  Also, all Protocols MUST be assigned such that the least significant bit of the most significant octet equals "0".  Frames received which don't comply with these rules MUST be treated as having an unrecognized Protocol. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 1661 Section 2: 'All Protocols MUST be odd; the least significant bit of the least significant octet MUST equal "1".', the matching rule for the most significant octet, and 'Frames received which don't comply with these rules MUST be treated as having an unrecognized Protocol.' The two VPP gaps of the last audit are closed. controlSocket.Read, which compares the Protocol before the PPP session does, returns a valid Router Solicitation under 0x0056 and under 0x0157 unchanged, queues nothing and counts no discard, and the same packet under 0x0057 is queued, which shows that the carrier was open. Its record masks both parity bits. writeIPv6Control, the one writer behind Router Advertisements and DHCPv6 replies on VPP, is read as 0x00 0x57 in a literal packet, and its record writes 0x0157. The other readers are each reached under both rules: handleFrame, runPAPAuthPhase, waitCHAPLike and serveFrameAwaitingDecision in the server, and negotiateLCP, runClientAuth, runIPCP, keepaliveLoop and receiveStopping in the client, each with the right value as fence. LCP, PAP, CHAP, IPCP and IPv6CP are read from real writers of the server and of the client against literal values. Limits: one or two frames of each protocol are read and not every call of WriteFrame, so the MS-CHAPv2 writers, which pass the same constant, are not read. The Protocol field of forwarded IPv4 and IPv6 packets is written and read by Linux or by VPP, and no test here reads it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661ServerAuthenticationReadsNoNonCompliantProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_auth_protocol_test.go#L96) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ProtocolWithOddHighOctetTreatedUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L51) | unit/verify | mutant, verified |
| negative | [`TestRFC1661NonCompliantProtocolTreatedUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L198) | unit/verify | mutant, verified |
| negative | [`TestRFC1661VPPReaderTakesNoNonCompliantIPv6Protocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/dataplane/vpp/rfc1661_ipv6_protocol_test.go#L35) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ClientIgnoresNonCompliantProtocols`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_noncompliant_protocol_test.go#L255) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ClientRejectsNonCompliantProtocols`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_noncompliant_protocol_test.go#L147) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ServerWritesCompliantProtocolValues`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_values_test.go#L61) | unit/verify | mutant, verified |
| positive | [`TestRFC1661CompliantProtocolRecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L233) | unit/verify | mutant, verified |
| positive | [`TestVPPIPv6CarrierWritesLiteralDHCPv6`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/dataplane/vpp/rfc1661_ipv6_protocol_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientWritesCompliantProtocolValues`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_protocol_values_test.go#L57) | unit/verify | mutant, verified |

### [`RFC1661-2-2`](#rfc1661-2-2)

The maximum length for the Information field, including Padding, but not including the Protocol field, is termed the Maximum Receive Unit (MRU), which defaults to 1500 octets. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-2-2, so there is no linked test.

### [`RFC1661-5-1`](#rfc1661-5-1)

The Length MUST NOT exceed the MRU of the link. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5-1, so there is no linked test.

### [`RFC1661-5-2`](#rfc1661-5-2)

When a packet is received with an invalid Length field, the packet is silently discarded without affecting the automaton. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge ppp4 2026-09-30. Row text is the verbatim RFC 1661 Section 5 sentence (rfc/full/rfc1661.txt lines 1582-1584), MUST under D-3, listed in extraction section 5 unsourced-ids. TestRFC1661InvalidLengthPacketSilentlyDiscarded (+): an Opened session with a matching peer Magic, through handleFrame, gets an Echo-Request that would draw a reply, with Length 3 (below the header) and Length 16 (past the 8 octets present): no frame written, still Opened, no lifecycle event; the buffer is otherwise valid, so only the Length decides. TestRFC1661ValidLengthWithPaddingIsAnswered (-): Length 8 plus 4 padding octets is answered (Echo-Reply Id 0x62, still Opened), so an over-eager discard turns it red. TestIPCPFrameRejectsNonSinglePacket (+) proves ParseLCPPacket's errLCPLengthMismatch detection on an IPCP packet; its claim names only the detection. Records: ParseLCPPacket revert, observed red, all three units.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661ValidLengthWithPaddingIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_packet_length_test.go#L77) | unit/verify | mutant, verified |
| positive | [`TestIPCPFrameRejectsNonSinglePacket`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/frame_test.go#L188) | unit/verify | mutant, verified |
| positive | [`TestRFC1661InvalidLengthPacketSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_packet_length_test.go#L36) | unit/verify | mutant, verified |

### [`RFC1661-6-1`](#rfc1661-6-1)

If a negotiable Configuration Option is received in a Configure- Request, but with an invalid or unrecognized Length, a Configure- Nak SHOULD be transmitted which includes the desired Configuration Option with an appropriate Length and Data. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sentence: a negotiable option received with an invalid or unrecognized Length SHOULD draw a Configure-Nak carrying the desired option with an appropriate Length and Data. (a) Rejecting or ignoring it, or Naking with a bad Length or value: TestRFC1661LCPInvalidOptionLengthDrawsNak (Length 3, 1, 0) goes red on onlyLCPNak, ParseLCPOptions, len(opts[0].Data) != 2 and value != 1500; TestRFC1661LCPWrongLengthMagicIsNakedNotRejected checks Magic at 4 octets, non-zero; TestRFC1661InvalidOptionLengthDrawsNak and TestRFC1661ClientInvalidOptionLengthDrawsNak cover IPCP and the PPPoE client. Negative: valid Length draws an Ack, unrecognized Type draws a Reject.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661InvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L244) | unit/verify | not verified |
| negative | [`TestRFC1661LCPInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L410) | unit/verify | not verified |
| negative | [`TestRFC1661LCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L550) | unit/verify | not verified |
| negative | [`TestRFC1661LCPWrongLengthMagicIsNakedNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L493) | unit/verify | not verified |
| negative | [`TestRFC1661ReplyListsEachOptionTypeOnce`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L891) | unit/verify | not verified |
| negative | [`TestRFC1661ClientInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L207) | unit/verify | not verified |
| positive | [`TestRFC1661InvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L239) | unit/verify | not verified |
| positive | [`TestRFC1661LCPInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L403) | unit/verify | not verified |
| positive | [`TestRFC1661LCPWrongLengthMagicIsNakedNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L489) | unit/verify | not verified |
| positive | [`TestRFC1661ReplyListsEachOptionTypeOnce`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L887) | unit/verify | not verified |
| positive | [`TestRFC1661ClientInvalidOptionLengthDrawsNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L201) | unit/verify | not verified |

### [`RFC1661-6-2`](#rfc1661-6-2)

When the Data field is indicated by the Length to extend beyond the end of the Information field, the entire packet is silently discarded without affecting the automaton. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. ACTUAL LIVE SOURCE VERDICT: the final NCP-request a69f41b7 and independent B-approved client8020de7d units now match their frozen proposals in normalized body comparison, and the complete ten-tag census is confirmed. Final PPP carrier raw source pin d433ecb656ff65ffc7fa1a7de943b78e94ab543445dd096596b0cff96d0bdf5c and client carrier2b6b31a3d06cd2f7c5af9636daae782fd83b5f0220ad47a5b9070855f198ad2c are provenance only, not native audit fingerprints. No further source repair is needed for these two proof gaps; this is pending source judgment only and MAIN owns actual validation and any supported audit stamp. Read full RFC1661 section6 and the exact summary row, then every tagged unit in both carriers: PPP TestRFC1661TruncatedOptionSilentlyDiscarded, TestRFC1661LCPTruncatedOptionSilentlyDiscarded, TestRFC1661LCPReplyWithOptionsPastEndDiscarded, TestRFC1661NCPReplyWithOptionsPastEndDiscarded, and PPPoE-client TestRFC1661ClientRequestPastEndSilentlyDiscarded, ten tags total. The requirement binds whole-packet silence and an unaffected automaton when an option extends past Information; valid-contained opposite controls must still respond. Core LCP request tests isolate three malformed layouts in actual ReqSent/AckSent with exact wire/state assertions, and reply tests use correlated request identifiers with unchanged-state/wire assertions and valid controls. A independently judged B's repaired NCPReply: retained strayC1, real matching outstanding-ID truncated Reject, all-wire timeout-only silence, no lifecycle event, same-original-request completion, plus matching complete mandatory-option Reject causing exact ipv4 fatal Down. A independently judged B's NCP-request a69f: all old IPCP/IPv6CP malformed bytes and contained-unacceptable Nak cases remain; exact following Ack Data and actual original-Control family assignment/SessionUp prove AckRcvd survives, while two actual AckSent cases count every frame and require silence before only the original local request Ack completes, with no replacement peer request. The four ac4f source cuts each directly violate a named assertion: AckRcvd reset loses completion, AckSent reset loses completion, hidden CR fails all-frame silence, unconditional discard loses valid-contained Nak. A authored the client strengthening and does not self-judge it: independent B read full HEAD/current/proposal and actual custom-client producer/helpers, approved8020 and officially recorded332 row137. B's verdict covers both retained malformed layouts and two added genuine AckSent sequences: exact two total writes and original CR1/Ack0x0F Data exclude response/state-reset and replacement-request escape. These separate source judgments close both custom-client and NCP state-preservation weaknesses. No compile, runtime, observed mutant RED, proof record or native audit stamp is claimed here. MAIN owes focused named-unit canonical GREEN and behavioral RED for reviewed cuts, then supported rejudge stamp after confirming final formatting remains semantically identical; no whole verifier is requested.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661LCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L675) | unit/verify | not verified |
| negative | [`TestRFC1661LCPTruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L328) | unit/verify | not verified |
| negative | [`TestRFC1661NCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L765) | unit/verify | mutant, verified |
| negative | [`TestRFC1661TruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L81) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ClientRequestPastEndSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L129) | unit/verify | mutant, verified |
| positive | [`TestRFC1661LCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L669) | unit/verify | not verified |
| positive | [`TestRFC1661LCPTruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L321) | unit/verify | not verified |
| positive | [`TestRFC1661NCPReplyWithOptionsPastEndDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L760) | unit/verify | mutant, verified |
| positive | [`TestRFC1661TruncatedOptionSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L75) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientRequestPastEndSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L122) | unit/verify | mutant, verified |

### [`RFC1661-3.1-1`](#rfc1661-3.1-1)

In order to establish communications over a point-to-point link, each end of the PPP link MUST first send LCP packets to configure and test the data link. (Section 3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-29. TestRFC1661RunSendsLCPBeforeAnyOtherProtocol drives run() from Initial with IPCP enabled (the input pushed toward a violation) and readLifecyclePacket fails on any first frame other than LCP Configure-Request (one frame read, exact protocol/code). Observed red with sendConfigureRequest broken; a run() writing an NCP or auth frame first turns it red by construction. Tag removed from TestRFC1661LCPPacketsSentFirst (performAction only); no orphan record left. single-polarity: positive marker stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661RunSendsLCPBeforeAnyOtherProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L51) | unit/verify | mutant, verified |

### [`RFC1661-3.1-2`](#rfc1661-3.1-2)

Then, PPP MUST send NCP packets to choose and configure one or more network-layer protocols. (Section 3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent CURRENT-Core source rejudgment against RFC1661 Section3.1: after link establishment/authentication PPP sends NCP packets for the network protocols to configure. Complete TestRFC1661RunSendsNCPAfterLCPOpens runs the actual session from LCP negotiation, accepts the genuine no-auth request, then requires an actual IPv4 address request and IPCP Configure-Request via pendingLifecycleNCP. TestRFC1661NCPConfiguresEachFamilySeparately writes IPv4 and IPv6 NCP separately and requires exactly two frames with protocols0x8021/0x8057 and Configure-Request Codes. TestRFC1661NoNCPPacketsWhenNoNetworkProtocol exercises the distinct no-selected-protocol boundary and requires zero frames with successful NCP phase return. Read afterLCPOpen/runNCPPhase/sendNCPConfigureRequest: configured family enablement, not an unconditional writer, causes packets. The negative is the meaningful complement where no protocol is selected, not a malformed peer input. Source judgment only; existing/new native breaks are not certified here. Rejudged independently after full old/current tagged-unit and B private lint-proposal reads. The address-taking caller edits and immediate helper-local copies preserve every old input, wire assertion, state transition, timeout and cleanup join; the changed helpers still construct genuine Driver/request/Attempt capabilities. All tagged units were included, including inline tags. Producer behavior for this requirement is unchanged by the scoped lint packet. This pending source verdict claims neither a fresh compiler/runtime result nor a native discrimination observation; MAIN owns final source stamping and recorded cuts.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NoNCPPacketsWhenNoNetworkProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L365) | unit/verify | mutant, verified |
| positive | [`TestRFC1661RunSendsNCPAfterLCPOpens`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L66) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NCPConfiguresEachFamilySeparately`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L326) | unit/verify | mutant, verified |

### [`RFC1661-3.4-1`](#rfc1661-3.4-1)

Any non-LCP packets received during this phase MUST be silently discarded. (Section 3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive TestRenegotiationDiscardsNonLCPPackets sends IPCP and IPv6CP Configure-Requests, IPv4 and IPv6 datagrams, a CHAP Response, a PAP Authenticate-Request and a CCP Configure-Request while the renegotiated LCP is in Ack-Sent, then the peer's Configure-Ack; readLifecyclePacket reads the very next frame strictly, so any reply to those frames (a Protocol-Reject for CCP or CHAP, an IPCP Ack/Nak) arrives first and fails it, and a session-down fails renegotiationEventsUntil. Initial and renegotiated Link Establishment share the producer (handleFrame: the ncpStarted guard, and rejectUnsupportedProtocol's LCP-Opened check), so the renegotiated route exercises the phase's discard. Negative TestRenegotiationReopenedLinkRejectsUnsupportedProtocol shows the discard is bound to the phase: once LCP reopens, CCP draws a Protocol-Reject naming 0x80fd, which a drop-everything stub fails. No discrimination record yet.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRenegotiationReopenedLinkRejectsUnsupportedProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L803) | unit/verify | mutant, verified |
| positive | [`TestRenegotiationDiscardsNonLCPPackets`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L777) | unit/verify | mutant, verified |

### [`RFC1661-3.4-2`](#rfc1661-3.4-2)

The receipt of the LCP Configure-Request causes a return to the Link Establishment phase from the Network-Layer Protocol phase or Authentication phase. (Section 3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 1661 Section 3.4 and the Opened column of Section 4.1 (RCR+ tld,scr,sca/8; RCR- tld,scr,scn/6). The earlier question-4 finding is cleared: TestRFC1661RenegotiateOnConfigureRequestInOpened now carries an RFC1661-3.4-2 positive tag and asserts the exact Opened+RCR- edge (Req-Sent, actions exactly [tld, scr, scn]) beside Opened+RCR+ (Ack-Sent, [tld, scr, sca]); its claim states only what the body checks. Its discrimination record breaks ppp_fsm.go:430 (LCPDoTransition, Opened+RCR-) to stay Opened with [scn], which is the violation the earlier finding named: an unacceptable Configure-Request that does not return the link to Link Establishment. Every received Configure-Request raises RCR+ or RCR- (codeToEvent, session_run.go), and both events run through the same applyTransition, so the two session-level positives prove the tld/scr handling in both phases: TestRenegotiationBeforeEstablishmentRerunsAuth for the Authentication phase (CHAP-MD5 and PAP: new Configure-Request, Configure-Ack for Identifier 0x42, EventLCPDown, same Authentication-Protocol, fresh round) and TestRenegotiationRestartsNCPOnKeptAddress for the Network-Layer phase (same LCP restart, IPv4 release on the kept lifetime, new IPCP Configure-Request). The negative TestRFC1661EchoDoesNotRenegotiate asserts Opened+RXR stays Opened with neither tld nor scr (Section 4.1 RXR/Opened = ser/9), so the return is specific to a Configure-Request. Each tagged unit carries a recorded producer break in LCPDoTransition.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661EchoDoesNotRenegotiate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L663) | unit/verify | mutant, verified |
| positive | [`TestRenegotiationBeforeEstablishmentRerunsAuth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L383) | unit/verify | mutant, verified |
| positive | [`TestRenegotiationRestartsNCPOnKeptAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L567) | unit/verify | mutant, verified |
| positive | [`TestRFC1661RenegotiateOnConfigureRequestInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L623) | unit/verify | mutant, verified |

### [`RFC1661-3.5-1`](#rfc1661-3.5-1)

If an implementation desires that the peer authenticate with some specific authentication protocol, then it MUST request the use of that authentication protocol during Link Establishment phase. (Section 3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged for the two renegotiation tags. Positive TestRenegotiationUnderReauthKeepsAuthProtocol: with reauthInterval set, the renegotiated Configure-Request must carry Authentication-Protocol exactly c22305 and the next frame must be a CHAP Challenge with a new Identifier; TestRFC1661AuthProtocolRequestedDuringEstablishment pins 0xC223 in the first Configure-Request. Negative TestRenegotiationConfigureRequestOmitsAuthProtocol (CHAP-MD5 and PAP, no periodic re-authentication) requires the first request to name the configured protocol byte for byte and the renegotiated one to name none; TestRFC1661NoAuthProtocolWhenNotDesired requires no option for AuthMethodNone. Together they check the condition 'if an implementation desires', so a mutant that always or never sends the option fails one side.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRenegotiationConfigureRequestOmitsAuthProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L287) | unit/verify | mutant, verified |
| negative | [`TestRFC1661NoAuthProtocolWhenNotDesired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L468) | unit/verify | not verified |
| positive | [`TestRenegotiationUnderReauthKeepsAuthProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L444) | unit/verify | mutant, verified |
| positive | [`TestRFC1661AuthProtocolRequestedDuringEstablishment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L437) | unit/verify | not verified |

### [`RFC1661-3.5-2`](#rfc1661-3.5-2)

An implementation MUST NOT allow the exchange of link quality determination packets to delay authentication indefinitely. (Section 3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-3.5-2, so there is no linked test.

### [`RFC1661-3.5-3`](#rfc1661-3.5-3)

Advancement from the Authentication phase to the Network-Layer Protocol phase MUST NOT occur until authentication has completed. (Section 3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent CURRENT-Core source rejudgment against RFC1661 Section3.5: advancement to Network-Layer Protocol phase must wait for completed authentication. Complete TestRFC1661NoNetworkPhaseBeforeAuthenticationCompletes holds a real CHAP exchange with IPCP enabled: after durable one-second pending observation no address request exists, rejected exchange still has none, while an accepted Response leads to a genuine address request and IPCP Configure-Request. Distinct direct afterLCPOpen tests use actual emitted no-auth requests: rejection requires false return and zero MTU/admin-up/MRU operations; acceptance requires exactly one relevant interface operation. Read afterLCPOpen and runAuthPhase/runNCPPhase: auth returns before NCP and interface activation, with failed/canceled requests returning false. Pending CHAP input is structurally valid and isolated, so silence is authentication ordering rather than invalid frame rejection; positive acceptance proves the network path live. Current immutable request replies preserve these causal gates. Fresh records remain owed. Rejudged independently after full old/current tagged-unit and B private lint-proposal reads. The address-taking caller edits and immediate helper-local copies preserve every old input, wire assertion, state transition, timeout and cleanup join; the changed helpers still construct genuine Driver/request/Attempt capabilities. All tagged units were included, including inline tags. Producer behavior for this requirement is unchanged by the scoped lint packet. This pending source verdict claims neither a fresh compiler/runtime result nor a native discrimination observation; MAIN owns final source stamping and recorded cuts.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NoNetworkPhaseBeforeAuthenticationCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L84) | unit/verify | mutant, verified |
| negative | [`TestRFC1661NetworkPhaseRunsAfterAuthCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L527) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NoNetworkPhaseBeforeAuthenticationCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L85) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NoNetworkPhaseUntilAuthCompletes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L495) | unit/verify | mutant, verified |

### [`RFC1661-3.5-4`](#rfc1661-3.5-4)

All other packets received during this phase MUST be silently discarded. (Section 3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-3.5-4, so there is no linked test.

### [`RFC1661-3.6-1`](#rfc1661-3.6-1)

Once PPP has finished the previous phases, each network-layer protocol (such as IP, IPX, or AppleTalk) MUST be separately configured by the appropriate Network Control Protocol (NCP). (Section 3.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged for the new tag. Positive TestRenegotiationRestartsNCPOnKeptAddress: after the renegotiated LCP reopens, the next frame must be an IPCP Configure-Request, the address handler must not be asked again (len(ips)==0), Ze must Configure-Ack the peer's IPCP request, and EventSessionIPAssigned must carry 192.0.2.1/192.0.2.2 on the first network lifetime; TestRFC1661NCPConfiguresEachFamilySeparately pins IPv4 to 0x8021 and IPv6 to 0x8057 Configure-Requests. Negative TestRFC1661NCPStatesAreIndependent is thin (it checks the two state fields, not the wire) but goes red on a shared NCP state, the 'separately' clause.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NCPStatesAreIndependent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L382) | unit/verify | not verified |
| positive | [`TestRenegotiationRestartsNCPOnKeptAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L573) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NCPConfiguresEachFamilySeparately`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L330) | unit/verify | not verified |

### [`RFC1661-3.6-2`](#rfc1661-3.6-2)

Any supported network-layer protocol packets received when the corresponding NCP is not in the Opened state MUST be silently discarded. (Section 3.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudge 2026-11-09: 65044f40ad added only the //ze:guest-root directive to TestDialRenegotiatesLCPInNetworkPhase's doc comment, which selects the uid the guest observation runs under; the body, assertions and inputs are byte-identical to the 2026-11-08 judgement. That judgement stands: client-role positive over a real PPPoE session through the kernel PPP channel, operator config through plugin delivery: IPv4 in both directions is delivered before renegotiation and after IPCP reopens, and is NOT delivered while LCP, PAP and IPCP renegotiate with each Ack held back; the inbound drop window fails on any delivered datagram, and a late one also fails the next stage's payload match. Producer: connected_session.go/ipcp_independent.go set NPModeDrop on restart; NPModePass there turns the inbound DROP checks red. {single-polarity} stands. TestRFC1661NetworkLayerPacketDiscardedBeforeNCPOpened (ppp) unchanged. Client IPv6 while IPv6CP is not Opened is not covered by any tag of this row (other units exercise setIPv6Mode, untagged).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestDialRenegotiatesLCPInNetworkPhase`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_packets_integration_linux_test.go#L29) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NetworkLayerPacketDiscardedBeforeNCPOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L401) | unit/verify | mutant, verified |

### [`RFC1661-3.6-3`](#rfc1661-3.6-3)

While LCP is in the Opened state, any protocol packet which is unsupported by the implementation MUST be returned in a Protocol- Reject (described later). (Section 3.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC 1661 Section 3.6: "While LCP is in the Opened state, any protocol packet which is unsupported by the implementation MUST be returned in a Protocol-Reject (described later)." Rejudged statically at HEAD; the narrowed claim drops supportsProtocol, which the body never exercised. TestRFC1661UnsupportedProtocolRejectedInOpened sends MPLSCP in Opened and asserts exactly one frame, ProtoLCP, code 8, Rejected-Protocol, the Information field returned verbatim, and state Opened; the mutant at the handleFrame fall-through goes red. TestRFC1661UnsupportedProtocolNotRejectedBeforeOpened asserts zero frames in ReqSent, AckSent and Stopped; removing the Opened gate goes red by reading, though its recorded break is a producer panic that shows reachability only. One unsupported value is sufficient because handleFrame's fall-through handles every unnamed protocol. Disabled-NCP rejection added by 926f01f732 is proved by ncp_disabled_test.go, which this row does not cite.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661UnsupportedProtocolNotRejectedBeforeOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L93) | unit/verify | mutant, verified |
| positive | [`TestRFC1661UnsupportedProtocolRejectedInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L46) | unit/verify | mutant, verified |

### [`RFC1661-3.7-1`](#rfc1661-3.7-1)

The receiver of a Terminate-Request SHOULD wait for the peer to disconnect, and MUST NOT disconnect until at least one Restart time has passed after sending a Terminate-Ack. (§3.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Single-polarity accepted: no early-disconnect branch exists after sca in Opened+RTR. TestRFC1661TerminateAckSentAndLinkHeld pins the instant of receipt; TestRFC1661TerminateAckHoldsLinkForRestartTime adds the time bound: after the Terminate-Ack the Restart timer is running (armed by zrc via armRestartTimer, which uses defaultRestartTimer, asserted >= 3 s), and a Configure-Request and an Echo-Request meanwhile keep Stopping with no end and no EventSessionDown. Residual: the armed duration is asserted through the constant, not read off the timer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661TerminateAckHoldsLinkForRestartTime`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L380) | unit/verify | mutant, verified |
| positive | [`TestRFC1661TerminateAckSentAndLinkHeld`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L559) | unit/verify | mutant, verified |

### [`RFC1661-3.7-2`](#rfc1661-3.7-2)

Any non-LCP packets received during this phase MUST be silently discarded. (Section 3.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-3.7-2, so there is no linked test.

### [`RFC1661-4.3-1`](#rfc1661-4.3-1)

The implementation MUST be prepared to immediately renegotiate the Configuration Options. (Section 4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 1661 Section 4.3 under RCR+/RCR- ('These events may occur on a connection which is already in the Opened state. The implementation MUST be prepared to immediately renegotiate the Configuration Options.') after TestRFC1661RenegotiateOnConfigureRequestInOpened gained an RFC1661-3.4-2 tag paragraph. That change is doc comment only: the function body and its RFC1661-4.3-1 positive paragraph are byte-identical, and it still asserts the exact next state and action list of LCPDoTransition from Opened, RCR+ to Ack-Sent with [tld, scr, sca] and RCR- to Req-Sent with [tld, scr, scn], matching the Section 4.1 table, so dropping scr or staying Opened turns it red. The negative TestRFC1661EchoDoesNotRenegotiate is unchanged and still asserts Opened is kept with no scr or tld on RXR, the case just outside the clause. The other five positives are unchanged: handleLCPPacket writing Configure-Request and Configure-Ack into Ack-Sent with no session-down, restartLifecycleLCP's Configure-Request then Configure-Ack Identifier 0x42 with EventSessionParamsChanged and no second EventSessionUp, and the PPPoE client's Configure-Request then Configure-Ack for Identifier 0x73 in authentication, IPCP and the network phase.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661EchoDoesNotRenegotiate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L658) | unit/verify | mutant, verified |
| positive | [`TestRenegotiationEmitsParamsChangedNotSessionUp`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/renegotiate_test.go#L239) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ConfigureRequestInOpenedRenegotiates`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L224) | unit/verify | mutant, verified |
| positive | [`TestRFC1661RenegotiateOnConfigureRequestInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L619) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientRenegotiatesLCPDuringAuth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_renegotiation_test.go#L126) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientRenegotiatesLCPDuringIPCP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_renegotiation_test.go#L189) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientRenegotiatesLCPInNetworkPhase`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_renegotiation_test.go#L197) | unit/verify | mutant, verified |

### [`RFC1661-4.3-2`](#rfc1661-4.3-2)

The implementation MUST be prepared to receive a new Configure-Request without network administrator intervention. (Section 4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-29 (R16). RFC 1661 4.3 RTR note plus 4.4 tlf read. TestRFC1661StoppedAfterPeerTerminateTakesNewConfigureRequest: Opened + Terminate-Request, Timeout -> run not ended, Stopped, exactly one EventSessionDown (User Request, the tlf signal), then a Configure-Request with no Open event draws ze's CONFREQ and an Ack echoing Id 0x32, Ack-Sent, no end, no second down. Red if Stopped ends the session (sessionEndedAt) or if tlf is not signalled (recorded against signalLayerFinished). Producer checked: signalLayerFinished runs only on a Stopped sessionEndedAt kept; sendEvent's at-most-once drop cannot swallow a legitimate down because every other emitter (fail, auth, NCP, run exit paths, ncp.go) ends the session and was the first down; after tlf a renegotiation ends at Opened (TestRFC1661StoppedAfterPeerTerminateEndsOnOpened) or at a later Stopped/Closed, so the wait is bounded by the CDN/PADT teardown ze started (L2TP teardownSession -> kernel worker closes the PPPoX socket; PPPoE handleSessionDown closes the transport). Valid single-polarity: no refusing counterpart; marker still true.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661StoppedAfterPeerTerminateTakesNewConfigureRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L265) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NewConfigureRequestAcceptedAfterTerminateRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L682) | unit/verify | mutant, verified |

### [`RFC1661-4.3-3`](#rfc1661-4.3-3)

The implementation MUST stop sending the offending packet type. (Section 4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCodeRejectOfUnsentCodeKeepsEchoProbes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_code_reject_test.go#L117) | unit/verify | mutant, verified |
| positive | [`TestCodeRejectedEchoReplyLeavesEchoRequestUnanswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_code_reject_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestCodeRejectedEchoRequestStopsEchoProbes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_code_reject_test.go#L94) | unit/verify | mutant, verified |

### [`RFC1661-5.1-1`](#rfc1661-5.1-1)

An implementation wishing to open a connection MUST transmit a Configure-Request. (Section 5.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC1661OpenTransmitsConfigureRequestOnWire runs applyTransition (the same path run() uses for its synthetic Open) for Closed+Open and Starting+Up: red unless exactly one LCP Configure-Request reaches the wire and state is Req-Sent. Initial+Up (no Open) writes nothing and lands in Closed. The run() entry itself is RFC1661-3.1-1's, still open.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661OpenTransmitsConfigureRequestOnWire`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L429) | unit/verify | mutant, verified |
| negative | [`TestRFC1661UpWithoutOpenSendsNoConfigureRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L739) | unit/verify | mutant, verified |
| positive | [`TestRFC1661OpenTransmitsConfigureRequestOnWire`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L428) | unit/verify | mutant, verified |
| positive | [`TestRFC1661OpenTransmitsConfigureRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L708) | unit/verify | mutant, verified |

### [`RFC1661-5.1-2`](#rfc1661-5.1-2)

Upon reception of a Configure-Request, an appropriate reply MUST be transmitted. (Section 5.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: no reply, or the wrong reply, to a Configure-Request. TestRFC1661ConfigureAckEchoesOptionsVerbatim goes red when no Configure-Ack (Identifier 0x21) is written for an acceptable request; TestRFC1661ConfigureRejectForUnrecognizedOption goes red on an Ack or a missing Configure-Reject for an unrecognized option. Driven in ReqSent through handleLCPPacket.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L821) | unit/verify | not verified |
| positive | [`TestRFC1661ConfigureAckEchoesOptionsVerbatim`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L757) | unit/verify | mutant, verified |

### [`RFC1661-5.1-3`](#rfc1661-5.1-3)

The Identifier field MUST be changed whenever the contents of the Options field changes, and whenever a valid reply has been received for a previous request. (Section 5.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.1 names two triggers, and TestLCPConfigureRequestIdentifierLifecycle separates them on the server. Changed options with no reply received must change the Identifier. After a valid Ack, a new request with identical options must change it as well, so dropping either condition of sendConfigureRequest goes red alone. The boundary is the lost reply: the timeout retransmission keeps the Identifier and the bytes, which Section 5.1 permits, and a stale Ack does not advance the request. On the PPPoE client, a valid Reject and a valid Nak must each give the replacement request a new Identifier, and the client Reject test also requires an unchanged retransmission. Limits: the client negative tag asserts the same thing as the client positive tag, so the boundary case rests on the server unit. The client's new Identifier after an Ack followed by a timeout is read in negotiateLCP and has no tagged unit. The server unit has no discrimination record, so its value here is judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLCPConfigureRequestIdentifierLifecycle`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L493) | unit/verify | not verified |
| negative | [`TestClientLCPNakChangesIdentifierAndDropsStaleReply`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L147) | unit/verify | mutant, verified |
| positive | [`TestLCPConfigureRequestIdentifierLifecycle`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L492) | unit/verify | not verified |
| positive | [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L81) | unit/verify | mutant, verified |

### [`RFC1661-5.2-1`](#rfc1661-5.2-1)

If every Configuration Option received in a Configure-Request is recognizable and all values are acceptable, then the implementation MUST transmit a Configure-Ack. (Section 5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.2: when every option is recognizable and every value acceptable, "the implementation MUST transmit a Configure-Ack". Ze has two LCP Ack senders, and each is tested in both directions through its real receive path. Shared L2TP and PPPoE server (handleLCPPacket to sendConfigureAck): an acceptable MRU and Magic-Number draw an Ack with the request's Identifier. An unrecognized option beside an acceptable one draws a Reject and no Ack. For IPCP, a wrong IP-Address draws a Nak as the first reply. PPPoE client (negotiateLCP to sendLCPAck): acceptable MRU, CHAP-MD5, Magic-Number and PFC options draw an Ack with the request's Identifier. An MRU of 2000 draws a Nak and an unrecognized Type draws a Reject, and every packet with that Identifier is read, so an Ack before or after the refusal goes red too. Each LCP refusal holds one acceptable option beside the bad one, so the bad one alone decides. The recorded breaks are the ones that matter in each role: no Ack or another Code sent, and a refusal turned into an Ack.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1877ConfigureAckEchoesAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L18) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L825) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ClientDoesNotAckUnacceptableRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_ack_test.go#L65) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ConfigureAckEchoesOptionsVerbatim`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L761) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientAckRepeatsOptionsInReceivedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_ack_test.go#L22) | unit/verify | mutant, verified |

### [`RFC1661-5.2-2`](#rfc1661-5.2-2)

The acknowledged Configuration Options MUST NOT be reordered or modified in any way. (§5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.2: "The acknowledged Configuration Options MUST NOT be reordered or modified in any way." Each function that writes an LCP Ack is compared with the request's own bytes. Shared L2TP and PPPoE server (sendConfigureAck): two options are sent in both orders and must come back in each order, and the recorded breaks change the last octet and move one option. PPPoE client (sendLCPAck, its only LCP Ack writer): four options are sent in ascending and in mixed Type order and must come back byte for byte, so a changed value and a list sorted by Type both go red, and the recorded break is that sort. The client's whole Ack frame is also compared during initial negotiation. IPCP Acks are checked as well: three options from the server, and the one option the client accepts. The IPv6CP Acks carry no tag for this row. The server's shares sendNCPConfigureAck with its IPCP, and the client's has a writer of its own (answerRequest in ipv6cp_client.go), which this LCP clause does not need.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661ConfigureAckDoesNotReorderOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L790) | unit/verify | mutant, verified |
| positive | [`TestRFC1877ConfigureAckEchoesAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L14) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ConfigureAckEchoesOptionsVerbatim`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L764) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientAckRepeatsOptionsInReceivedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_ack_test.go#L23) | unit/verify | mutant, verified |
| positive | [`TestClientInitialAttachmentFollowsIPCP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_owner_test.go#L111) | unit/verify | mutant, verified |
| positive | [`TestConnectedChangesNewestWins`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_connected_changes_test.go#L61) | unit/verify | mutant, verified |

### [`RFC1661-5.2-3`](#rfc1661-5.2-3)

On reception of a Configure-Ack, the Identifier field MUST match that of the last transmitted Configure-Request. (Section 5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.2: "On reception of a Configure-Ack, the Identifier field MUST match that of the last transmitted Configure-Request." On the server and on the PPPoE client, an Ack with the exact options and only the Identifier changed must leave negotiation where it was, with no frame written. The same Ack with the right Identifier must then advance the server to Ack-Rcvd and open the client, so ignoring every Ack also goes red. Only the Identifier differs, so the option comparison cannot carry the result. ValidateLCPReply makes the check before any state changes. The client tags have recorded breaks. The server tags have none and are judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L400) | unit/verify | not verified |
| negative | [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L20) | unit/verify | mutant, verified |
| positive | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L399) | unit/verify | not verified |
| positive | [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L19) | unit/verify | mutant, verified |

### [`RFC1661-5.2-4`](#rfc1661-5.2-4)

Additionally, the Configuration Options in a Configure-Ack MUST exactly match those of the last transmitted Configure-Request. (Section 5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.2: the options in a Configure-Ack "MUST exactly match those of the last transmitted Configure-Request". With the right Identifier, the server must ignore an Ack with a changed value, a missing option, an extra option or reordered options, and the PPPoE client must ignore an empty, a changed and a reordered one. The Acks are well formed, so no parse error carries the result. The exact options then advance both sides. A length-only, prefix or set comparison goes red on at least one case. The extra-option case is on the server alone, but both sides call ValidateLCPReply. The client tags have recorded breaks. The server tags have none and are judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L402) | unit/verify | not verified |
| negative | [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L401) | unit/verify | not verified |
| positive | [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L21) | unit/verify | mutant, verified |

### [`RFC1661-5.3-1`](#rfc1661-5.3-1)

If every instance of the received Configuration Options is recognizable, but some values are not acceptable, then the implementation MUST transmit a Configure-Nak. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sentence: if every instance of the received options is recognizable but some values are not acceptable, the implementation MUST transmit a Configure-Nak. (a) Answering an unacceptable MRU 2000 with Ack, Reject or nothing: TestRFC1661ConfigureNakSuggestsAcceptableValue findCode(LCPConfigureNak) fails. (b) Nak where all values are acceptable: TestRFC1661NoNakForAcceptableValue findCode(LCPConfigureNak) ok goes red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NoNakForAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L946) | unit/verify | not verified |
| positive | [`TestRFC1661ConfigureNakSuggestsAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L911) | unit/verify | mutant, verified |

### [`RFC1661-5.3-2`](#rfc1661-5.3-2)

Options which have no value fields (boolean options) MUST use the Configure-Reject reply instead. (Section 5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC1661WellFormedBooleanDeclinedWithReject removes the length-fault confound: a well-formed Length-2 ACFC declined on PPPoE draws a Configure-Reject whose options are exactly that ACFC and no Nak; beside a Nak-earning MRU, NegotiatePeerOptions puts the ACFC in rejects not naks and the wire reply is the Reject naming only ACFC. Red on a Nak for the boolean.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661WellFormedBooleanDeclinedWithReject`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L101) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ValuedOptionUsesNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L998) | unit/verify | mutant, verified |
| positive | [`TestRFC1661WellFormedBooleanDeclinedWithReject`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L100) | unit/verify | mutant, verified |
| positive | [`TestRFC1661BooleanOptionsUseRejectNotNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L976) | unit/verify | mutant, verified |

### [`RFC1661-5.3-3`](#rfc1661-5.3-3)

Each Configuration Option which is allowed only a single instance MUST be modified to a value acceptable to the Configure-Nak sender. (Section 5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Nak that repeats an unacceptable single-instance value. TestRFC1661ConfigureNakSuggestsAcceptableValue goes red unless the Nak carries one MRU at 1500 for a requested 2000; TestRFC1661RepeatedOptionDrawsOneNakEntry goes red on more than one Magic entry; TestRFC1661NoNakForAcceptableValue goes red if an acceptable MRU is Nak'd or modified.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NoNakForAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L949) | unit/verify | not verified |
| positive | [`TestRFC1661RepeatedOptionDrawsOneNakEntry`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L345) | unit/verify | not verified |
| positive | [`TestRFC1661ConfigureNakSuggestsAcceptableValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L915) | unit/verify | mutant, verified |

### [`RFC1661-5.3-4`](#rfc1661-5.3-4)

When a particular type of Configuration Option can be listed more than once with different values, the Configure-Nak MUST include a list of all values for that option which are acceptable to the Configure-Nak sender. (Section 5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.3-4, so there is no linked test.

### [`RFC1661-5.3-5`](#rfc1661-5.3-5)

Any value fields for the option MUST indicate values acceptable to the Configure-Nak sender. (Section 5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Nak value the Nak sender would not accept. TestRFC1661NakValueIsAcceptable re-offers the Nak'd MRU (from 2000 and 32) and goes red unless it draws ack=1 nak=0 rej=0; TestRFC1661RejectedValueStaysUnacceptable goes red if the original 2000 is accepted. Only the MRU option is exercised.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661RejectedValueStaysUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1037) | unit/verify | not verified |
| positive | [`TestRFC1661NakValueIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1015) | unit/verify | mutant, verified |

### [`RFC1661-5.3-6`](#rfc1661-5.3-6)

All acceptable Configuration Options are filtered out of the Configure-Nak, but otherwise the Configuration Options from the Configure-Request MUST NOT be reordered. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Reordering: TestRFC1661NakPreservesRequestOrder / TestRFC1661NakOrderFollowsRequestNotAFixedOrder. Filtering: TestRFC1661NakFiltersAcceptableOptions puts an acceptable ACCM between Magic 0 and MRU 2000 in both orders and reads the wire Configure-Nak: red unless its Types are exactly the two Nak-earning ones in request order, so a copied ACCM or a reorder both fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NakFiltersAcceptableOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L147) | unit/verify | mutant, verified |
| negative | [`TestRFC1661NakOrderFollowsRequestNotAFixedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1082) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NakFiltersAcceptableOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L146) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NakPreservesRequestOrder`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1054) | unit/verify | mutant, verified |

### [`RFC1661-5.3-7`](#rfc1661-5.3-7)

On reception of a Configure-Nak, the Identifier field MUST match that of the last transmitted Configure-Request. (Section 5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.3: "On reception of a Configure-Nak, the Identifier field MUST match that of the last transmitted Configure-Request." On both sides a well-formed MRU Nak whose only fault is the Identifier must write no new request. On the server it must also leave the state and the Magic-Number alone. The matching Nak must produce a request with a new Identifier: the server's must carry the suggested MRU 1400, and the client must refuse an Ack of the old request and open on an Ack of the new one. Accepting a stale Nak would write an extra request, so the negative can fail. The client tags have recorded breaks. The server tags have none and are judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L404) | unit/verify | not verified |
| negative | [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L23) | unit/verify | mutant, verified |
| positive | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L403) | unit/verify | not verified |
| positive | [`TestClientLCPNakChangesIdentifierAndDropsStaleReply`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L146) | unit/verify | mutant, verified |

### [`RFC1661-5.3-8`](#rfc1661-5.3-8)

Since the Nak'd Option has been modified by the peer, the implementation MUST be able to handle an Option length which is different from the original Configure-Request. (Section 5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC 1661 Section 5.3: Since the Nak'd Option has been modified by the peer, the implementation MUST be able to handle an Option length which is different from the original Configure-Request. Rejudged TestRFC1661NakHandlesDifferentOptionLength and TestRFC1661NakTooShortOptionNotDecoded: Q1 yes, the shorter 4-octet PAP suggestion is accepted against the offered 5-octet CHAP form while a one-octet protocol value is not decoded; Q2 yes, the recorded WalkLCPOptions minimum-length mutant and adjustAuthOnNakOrReject one-byte decode mutant discriminate these exact assertions; Q3 yes, explicit permitted orders and the already-offered CHAP bit isolate length handling from authentication fallback eligibility, and the malformed value remains structurally inside its own option; Q4 yes, the variable-length acceptance obligation and unsafe-short-input boundary are covered. Existing enforced verdict retained; no product fix identified.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NakTooShortOptionNotDecoded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1127) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NakHandlesDifferentOptionLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1103) | unit/verify | mutant, verified |

### [`RFC1661-5.4-1`](#rfc1661-5.4-1)

If some Configuration Options received in a Configure-Request are not recognizable or are not acceptable for negotiation (as configured by a network administrator), then the implementation MUST transmit a Configure-Reject. (Section 5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Clause (a) unrecognized: TestRFC1661ConfigureRejectForUnrecognizedOption and the OutranksInvalidLength units. Clause (b) refused by configuration: TestRFC1661ConfigureRejectForOptionRefusedByConfiguration sends Auth-Protocol (any session) and ACCM (PPPoE), red unless the Reject carries exactly that option and no Ack is written; the same ACCM on L2TP, which configuration accepts, must be Acked with no Reject.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661ConfigureRejectForOptionRefusedByConfiguration`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L178) | unit/verify | mutant, verified |
| negative | [`TestRFC1877ConfigureRejectEchoesUnsupportedOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L81) | unit/verify | mutant, verified |
| negative | [`TestRFC1661NCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L616) | unit/verify | mutant, verified |
| negative | [`TestRFC1661NoConfigureRejectWhenAllOptionsRecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L859) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ClientAcceptsServerAuthProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L407) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ClientUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L255) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ConfigureRejectForOptionRefusedByConfiguration`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_clauses_test.go#L177) | unit/verify | mutant, verified |
| positive | [`TestRFC1661LCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L544) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NCPUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L611) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L828) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientUnrecognizedTypeOutranksInvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L250) | unit/verify | mutant, verified |

### [`RFC1661-5.4-2`](#rfc1661-5.4-2)

All recognizable and negotiable Configuration Options are filtered out of the Configure-Reject, but otherwise the Configuration Options MUST NOT be reordered or modified in any way. (§5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sentence: all recognizable and negotiable options are filtered out of the Configure-Reject, but otherwise the options MUST NOT be reordered or modified in any way. (a) Keeping a recognizable option: TestRFC1661ConfigureRejectForUnrecognizedOption sends MRU(1400)+type 99 and bytes.Equal(pkt.Data, optStream(unknown)) goes red if MRU stays. (b) Reordering: TestRFC1661ConfigureRejectDoesNotReorderOptions compares Types in both orders. (c) Modifying: the same test compares each Data, and TestRFC1661LCPRejectEchoesTheRefusedOptionUnmodified / TestRFC1661ClientRejectEchoesTheRefusedOptionUnmodified check the echoed bytes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661LCPRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L982) | unit/verify | not verified |
| negative | [`TestRFC1661ConfigureRejectDoesNotReorderOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L877) | unit/verify | not verified |
| negative | [`TestRFC1661ClientRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L298) | unit/verify | not verified |
| positive | [`TestRFC1877ConfigureRejectEchoesUnsupportedOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_dns_options_test.go#L78) | unit/verify | mutant, verified |
| positive | [`TestRFC1661LCPRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_option_length_test.go#L971) | unit/verify | not verified |
| positive | [`TestRFC1661ConfigureRejectForUnrecognizedOption`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L831) | unit/verify | not verified |
| positive | [`TestRFC1661ClientRejectEchoesTheRefusedOptionUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L286) | unit/verify | not verified |

### [`RFC1661-5.4-3`](#rfc1661-5.4-3)

On reception of a Configure-Reject, the Identifier field MUST match that of the last transmitted Configure-Request. (Section 5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.4: "On reception of a Configure-Reject, the Identifier field MUST match that of the last transmitted Configure-Request." On both sides a Reject that copies the requested MRU option byte for byte, with only the Identifier changed, must write nothing, and on the server it must leave the state alone. The option content is valid, so the subset check cannot carry the result. The matching Reject must produce one new request without that option. The client tags have recorded breaks. The server tags have none and are judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L406) | unit/verify | not verified |
| negative | [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L405) | unit/verify | not verified |
| positive | [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L77) | unit/verify | mutant, verified |

### [`RFC1661-5.4-4`](#rfc1661-5.4-4)

Additionally, the Configuration Options in a Configure-Reject MUST be a subset of those in the last transmitted Configure- Request. (§5.4, erratum 543)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.4 as corrected by verified erratum 543, stored in standards/rfc/errata/rfc1661/543.txt: the rejected options must be a subset of the last request, and the whole set is allowed. With the right Identifier, a Reject with a changed value or reordered options must be ignored on both sides, and on the server so must one naming an option Ze never sent. The accepted cases are MRU alone on the server, and MRU alone, Magic-Number alone and the whole request on the client, so a return to the uncorrected 'proper subset' rule goes red. ValidateLCPReply compares each option byte for byte and in order. Limits: a Reject that repeats one option is refused by the code but has no tagged case. The client tags have recorded breaks. The server tags have none and are judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L408) | unit/verify | not verified |
| negative | [`TestClientLCPReplyCorrelation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestLCPRepliesMatchOutstandingRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L407) | unit/verify | not verified |
| positive | [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L78) | unit/verify | mutant, verified |

### [`RFC1661-5.4-5`](#rfc1661-5.4-5)

Reception of a valid Configure-Reject indicates that when a new Configure-Request is sent, it MUST NOT include any of the Configuration Options listed in the Configure-Reject. (§5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.4: after a valid Configure-Reject a new Configure-Request "MUST NOT include any of the Configuration Options listed in the Configure-Reject". The server must send an empty request after a Reject of MRU, Authentication-Protocol and Magic-Number together, and after a Reject of MRU alone must send the other two unchanged. The PPPoE client must send the exact remaining bytes after a Reject of MRU, Magic-Number or both, repeat them on retransmission, and still omit the option after a later Nak suggests it again. Its IPCP drops both DNS options or the secondary one alone. Dropping too little or too much goes red. Limits: the server unit reads only the next request. That a later Nak cannot bring a rejected option back on the server is read in adjustAuthOnNakOrReject and sendConfigureRequest and has no tagged unit. The server unit has no discrimination record. The client tags have recorded breaks.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLCPRejectedOptionsStayRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L534) | unit/verify | not verified |
| negative | [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L80) | unit/verify | mutant, verified |
| positive | [`TestLCPRejectedOptionsStayRemoved`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_test.go#L533) | unit/verify | not verified |
| positive | [`TestRFC1661ClientDropsRejectedDNSOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_dns_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestClientLCPRejectRemovesOnlyRejectedOptions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L79) | unit/verify | mutant, verified |

### [`RFC1661-5.5-1`](#rfc1661-5.5-1)

Upon reception of a Terminate-Request, a Terminate-Ack MUST be transmitted. (Section 5.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged after e4ecb98678 changed handleLCPPacket: its refusal of a peer Nak or Reject of the Authentication-Protocol now asks authOptionRequired, which equals authRequired before establishment and is false only on an established session without periodic re-authentication (048e653e29 had only added a ze_ppp_malformed_frames_total count for an Echo missing its Magic-Number). No Identifier, Ack, Nak, Reject, Terminate or Code-Reject branch changed and the tagged units are byte-identical, so the verdict holds. Earlier judgement: Rejudged after adding TestRFC1661TerminateAckAcrossAllStates (rfc1661_rtr_ruc_states_test.go) and after 7db39c4b2d replaced checkPPPCodeReject's constant-arg fail(7, parseErr) closure with equivalent pppCodeRejectFailure(name, 7, parseErr). Re-read RFC 1661 Section 5.5 ('Upon reception of a Terminate-Request, a Terminate-Ack MUST be transmitted.') and Section 4.1 row RTR. The former whole-row gap (untagged non-Opened states) is closed: TestRFC1661TerminateAckAcrossAllStates drives handleLCPPacket with Terminate-Request (Identifier 0x77) in all eight packet-receiving states (Closed, Stopped, Closing, Stopping, Req-Sent, Ack-Rcvd, Ack-Sent, Opened), asserting the exact Section 4.1 next state, exact ended boolean, exactly one LCP frame, Code Terminate-Ack and echoed Identifier 0x77 (dropping LCPActSTA from any state's LCPEventRTR arm in LCPDoTransition fails that state's subtest). Existing TestRFC1661TerminateAckSentAndLinkHeld keeps the Opened no-EventSessionDown check, TestRFC1661NoTerminateAckForTerminateAck provides the negative control (Terminate-Ack draws no Terminate-Ack), and checkPPPCodeReject proves live xl2tpd/pppd Terminate-Ack echoing Identifier 0x5a.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NoTerminateAckForTerminateAck`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L598) | unit/verify | not verified |
| positive | [`TestRFC1661TerminateAckAcrossAllStates`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_rtr_ruc_states_test.go#L26) | unit/verify | mutant, verified |
| positive | [`TestRFC1661TerminateAckSentAndLinkHeld`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L564) | unit/verify | mutant, verified |
| positive | [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L98) | interop/nightly | mutant, verified |

### [`RFC1661-5.6-1`](#rfc1661-5.6-1)

This MUST be reported back to the sender of the unknown Code by transmitting a Code- Reject. (Section 5.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged after e4ecb98678 changed handleLCPPacket: its refusal of a peer Nak or Reject of the Authentication-Protocol now asks authOptionRequired, which equals authRequired before establishment and is false only on an established session without periodic re-authentication (048e653e29 had only added a ze_ppp_malformed_frames_total count for an Echo missing its Magic-Number). No Identifier, Ack, Nak, Reject, Terminate or Code-Reject branch changed and the tagged units are byte-identical, so the verdict holds. Earlier judgement: Rejudged after adding TestRFC1661CodeRejectAcrossAllStates (rfc1661_rtr_ruc_states_test.go) and after 7db39c4b2d replaced checkPPPCodeReject's constant-arg fail(7, parseErr) closure with equivalent pppCodeRejectFailure(name, 7, parseErr). Re-read RFC 1661 Section 5.6 ('This MUST be reported back to the sender of the unknown Code by transmitting a Code-Reject.') and Section 4.1 row RUC. The former whole-row gap (untagged Closing and Stopping states) is closed: TestRFC1661CodeRejectAcrossAllStates drives handleLCPPacket with unknownLCPCode (Identifier 0x41, payload aabb) across all eight packet-receiving states (Closed, Stopped, Closing, Stopping, Req-Sent, Ack-Rcvd, Ack-Sent, Opened), asserting unchanged state, exact ended boolean, exactly one LCP Code-Reject frame and exact Rejected-Packet bytes (dropping LCPActSCJ from any state's LCPEventRUC arm in LCPDoTransition fails that state's subtest). Existing TestRFC1661CodeRejectForUnknownCode and TestRFC1661NoCodeRejectForKnownCode keep the positive and negative unit controls, and checkPPPCodeReject proves two LCP and two IPCP Code-Rejects with distinct Identifiers and rejected packet prefixes against live xl2tpd/pppd.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NoCodeRejectForKnownCode`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1183) | unit/verify | not verified |
| positive | [`TestRFC1661CodeRejectAcrossAllStates`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_rtr_ruc_states_test.go#L92) | unit/verify | mutant, verified |
| positive | [`TestRFC1661CodeRejectForUnknownCode`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1151) | unit/verify | not verified |
| positive | [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L84) | interop/nightly | mutant, verified |

### [`RFC1661-5.6-2`](#rfc1661-5.6-2)

The Identifier field MUST be changed for each Code-Reject sent. (Section 5.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged at HEAD after checkPPPCodeReject replaced fail(7, parseErr) with pppCodeRejectFailure(name, 7, parseErr) inside Wait callbacks (identical behavior). Re-read RFC 1661 Section 5.6: 'The Identifier field MUST be changed for each Code-Reject sent.' Unit tests TestRFC1661LCPCodeRejectIdentifierChanges and TestRFC1661NCPCodeRejectIdentifierChanges send two unknown-code packets sharing one Identifier (0x41 for LCP, 0x51 for IPCP and IPv6CP) and assert two distinct Code-Reject Identifiers. Interop checkPPPCodeReject assertion 3 sends two LCP (Code 99) and two IPCP (Code 12) probes all with Identifier 0x42 and asserts distinctIdentifiers. Producers sendCodeReject (lcpCodeRejectID++) and sendNCPCodeReject/nextNCPCodeRejectID (ipcpCodeRejectID++/ipv6cpCodeRejectID++) advance per-protocol counters on every send; the single-polarity annotation holds. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661LCPCodeRejectIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L48) | unit/verify | mutant, verified |
| positive | [`TestRFC1661NCPCodeRejectIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L76) | unit/verify | mutant, verified |
| positive | [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L88) | interop/nightly | mutant, verified |

### [`RFC1661-5.6-3`](#rfc1661-5.6-3)

The Rejected-Packet MUST be truncated to comply with the peer's established MRU. (Section 5.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged at HEAD after checkPPPCodeReject replaced fail(7, parseErr) with pppCodeRejectFailure(name, 7, parseErr) inside Wait callbacks (identical behavior). Re-read RFC 1661 Section 5.6: 'The Rejected-Packet MUST be truncated to comply with the peer's established MRU.' Positive TestRFC1661CodeRejectTruncatedToMRU sends 404-octet LCP and IPCP unknown-code packets with negotiatedMRU 100 and asserts exact 100-octet Information field, preserved Code/Identifier/original Length 404, and first 92 octets of Data. Negative TestRFC1661CodeRejectKeptWhenItFits sends a 44-octet LCP packet with negotiatedMRU 100 and asserts all 44 octets stay intact. Interop checkPPPCodeReject assertion 4 enforces rejectsWithinMRU for 204-octet probes under MRU 128. Producer writeCodeReject clamps to min(frameLen(transmitMRU), MaxFrameBufLen). Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661CodeRejectKeptWhenItFits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L185) | unit/verify | mutant, verified |
| positive | [`TestRFC1661CodeRejectTruncatedToMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_code_reject_test.go#L122) | unit/verify | mutant, verified |
| positive | [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L93) | interop/nightly | mutant, verified |

### [`RFC1661-5.7-1`](#rfc1661-5.7-1)

If the LCP automaton is in the Opened state, then this MUST be reported back to the peer by transmitting a Protocol-Reject. (Section 5.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC 1661 Section 5.7: "If the LCP automaton is in the Opened state, then this MUST be reported back to the peer by transmitting a Protocol-Reject." Rejudged statically at HEAD; the body is unchanged. TestRFC1661UnsupportedProtocolRejectedInOpened goes red unless one LCP code-8 frame names the received protocol. TestRFC1661UnsupportedProtocolNotRejectedBeforeOpened requires zero frames outside Opened, matching the same section: "Protocol-Reject packets can only be sent in the LCP Opened state." The mutant record on the handleFrame fall-through is semantic; the negative record is a producer panic showing reachability only, and removing the Opened gate goes red by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661UnsupportedProtocolNotRejectedBeforeOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestRFC1661UnsupportedProtocolRejectedInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L40) | unit/verify | mutant, verified |

### [`RFC1661-5.7-2`](#rfc1661-5.7-2)

Upon reception of a Protocol-Reject, the implementation MUST stop sending packets of the indicated protocol at the earliest opportunity. (Section 5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestProtocolRejectIPCPKeepsIPv6Session`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L263) | unit/verify | mutant, verified |
| positive | [`TestProtocolRejectAfterSessionUpWithdrawsFamily`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L335) | unit/verify | mutant, verified |
| positive | [`TestProtocolRejectIPv6CPKeepsIPv4Session`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L247) | unit/verify | mutant, verified |

### [`RFC1661-5.7-3`](#rfc1661-5.7-3)

The Identifier field MUST be changed for each Protocol-Reject sent. (Section 5.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. {single-polarity} justified. Forbidden: two Protocol-Rejects with one Identifier. TestRFC1661ProtocolRejectIdentifierChanges goes red when the two consecutive Protocol-Rejects carry equal Identifiers.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661ProtocolRejectIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L136) | unit/verify | mutant, verified |

### [`RFC1661-5.7-4`](#rfc1661-5.7-4)

The Rejected-Information MUST be truncated to comply with the peer's established MRU. (Section 5.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: Rejected-Information exceeding the peer's MRU. TestRFC1661ProtocolRejectInformationTruncatedToMRU goes red unless the frame is frameLen(100) and the kept data is 94 octets from the head; TestRFC1661ProtocolRejectInformationKeptWhenItFits goes red if a fitting 40-octet packet is cut.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661ProtocolRejectInformationKeptWhenItFits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L200) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ProtocolRejectInformationTruncatedToMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_protocol_reject_test.go#L165) | unit/verify | mutant, verified |

### [`RFC1661-5.8-1`](#rfc1661-5.8-1)

Upon reception of an Echo-Request in the LCP Opened state, an Echo-Reply MUST be transmitted. (Section 5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge ppp4 2026-09-30. TestRFC1661EchoReplyInOpened: Opened, Echo-Request with the peer's Magic-Number draws an Echo-Reply with Identifier 0x51 and ze's Magic (+). TestRFC1661NoEchoOutsideOpened (-): now sets peerMagic 0x99887766 and sends that Magic, so the Magic-Number filter in handleLCPPacket passes and the FSM state alone decides; at HEAD the Data equalled the local magic with peerMagic 0 and the packet was dropped before the FSM, a vacuous negative that is now fixed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661NoEchoOutsideOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1245) | unit/verify | not verified |
| positive | [`TestRFC1661EchoReplyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1204) | unit/verify | mutant, verified |

### [`RFC1661-5.8-2`](#rfc1661-5.8-2)

Echo-Request and Echo-Reply packets MUST only be sent in the LCP Opened state. (Section 5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 5.8: "Echo-Request and Echo-Reply packets MUST only be sent in the LCP Opened state." Both packet types and polarities are enforced on the server with verified mutant discrimination records. Echo-Request: TestRFC1661KeepaliveEchoOnlyInOpened runs startPhaseSession with a 1s echoInterval and reads LCPEchoRequest in Opened after openLifecycleLCP, then calls restartLifecycleLCP to leave Opened for Ack-Sent and requires the next frame at the 3s restart timer to be the retransmitted LCPConfigureRequest rather than an Echo-Request. Echo-Reply: TestRFC1661EchoReplyInOpened emits LCPEchoReply in LCPStateOpened, and TestRFC1661NoEchoOutsideOpened sends matching peerMagic (0x99887766) so state alone decides across LCPStateReqSent, LCPStateAckSent, LCPStateAckRcvd, and LCPStateStopped with neither Echo-Reply nor Echo-Request emitted. Client: TestClientLCPEchoBeforeOpenDiscarded sends LCPEchoRequest in Req-Sent and Ack-Rcvd during negotiateLCP and asserts no frame is written beyond the initial Configure-Request (note: the client payload uses non-zero magic [1,2,3,4] while peerMagic is 0, isolated today because negotiateLCP discards LCPEchoRequest directly before Magic-Number checks). Commit f8fe5a7695 only changed inbound FrameQueue delivery in run() and left Opened gating untouched. Untested boundary states (server Closed/Closing/Stopping and client Ack-Sent, Stopping in acknowledgeTerminate, and keepaliveLoop Echo-Request) are verified by inspection.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661KeepaliveEchoOnlyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L126) | unit/verify | mutant, verified |
| negative | [`TestRFC1661NoEchoOutsideOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1249) | unit/verify | mutant, verified |
| negative | [`TestClientLCPEchoBeforeOpenDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_transition_test.go#L115) | unit/verify | mutant, verified |
| positive | [`TestRFC1661KeepaliveEchoOnlyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_phase_lifecycle_test.go#L125) | unit/verify | mutant, verified |
| positive | [`TestRFC1661EchoReplyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1207) | unit/verify | mutant, verified |

### [`RFC1661-5.9-1`](#rfc1661-5.9-1)

Discard-Request packets MUST only be sent in the LCP Opened state. (Section 5.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.9-1, so there is no linked test.

### [`RFC1661-5.9-2`](#rfc1661-5.9-2)

On reception, the receiver MUST silently discard any Discard- Request that it receives. (Section 5.9)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The opened PPP session now receives Discard-Request twice, first with the original mismatched Magic-Number, then with the negotiated zero. The latter reaches the action that could send a reply. Both inputs require an empty wire, an unchanged Opened state, no termination and no lifecycle event, exercising the silent discard in RFC 1661 section 5.9.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661DiscardRequestSilentlyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1274) | unit/verify | mutant, verified |

### [`RFC1661-6.2-1`](#rfc1661-6.2-1)

An implementation MUST NOT include multiple Authentication- Protocol Configuration Options in its Configure-Request packets. (Section 6.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. {single-polarity} justified. Forbidden: two Authentication-Protocol options in a request. TestRFC1661SingleAuthProtocolOptionInRequest goes red when BuildLocalConfigRequest emits a count != 1 for PAP, CHAP-MD5 or MS-CHAPv2.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661SingleAuthProtocolOptionInRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1319) | unit/verify | mutant, verified |

### [`RFC1661-6.4-1`](#rfc1661-6.4-1)

If an implementation does transmit a Configure-Request with a Magic-Number Configuration Option, then it MUST NOT respond with a Configure-Reject when it receives a Configure-Request with a Magic-Number Configuration Option. (Section 6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: Configure-Rejecting a peer Magic-Number while ze sends one. TestRFC1661ZeroMagicNumberRefused goes red on any reject of a zero Magic; TestRFC1661UnknownOptionRejectedWhileMagicIsNot goes red unless the Magic is Acked while Type 99 in the same request is Rejected (proving the reject path is live).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661UnknownOptionRejectedWhileMagicIsNot`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1369) | unit/verify | not verified |
| positive | [`TestRFC1661ZeroMagicNumberRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1397) | unit/verify | mutant, verified |

### [`RFC1661-6.4-2`](#rfc1661-6.4-2)

If Magic-Number has been successfully negotiated, an implementation MUST transmit these packets with the Magic-Number field set to its negotiated Magic-Number. (Section 6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge ppp4 2026-09-30. Re-read after the comment-only edit to TestRFC1661EchoReplyInOpened: it still asserts the Echo-Reply Magic-Number equals the local negotiated value (+); negatives and the Echo-Request half (TestEchoRequestCarriesNegotiatedMagic) unchanged. ze sends no Discard-Request (no producer).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEchoRequestCarriesNegotiatedMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L419) | unit/verify | mutant, verified |
| negative | [`TestRFC1661EchoReplyDoesNotMirrorPeerMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1436) | unit/verify | mutant, verified |
| positive | [`TestEchoRequestCarriesNegotiatedMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L418) | unit/verify | mutant, verified |
| positive | [`TestRFC1661EchoReplyInOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1216) | unit/verify | mutant, verified |

### [`RFC1661-6.4-3`](#rfc1661-6.4-3)

A Magic-Number of zero is illegal and MUST always be Nak'd, if it is not Rejected outright. (Section 6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: accepting a zero Magic-Number. TestRFC1661ZeroMagicNumberRefused (server) and TestRFC1661ClientNaksZeroMagicInAWellFormedRequest / ...WithAValueOfItsOwn (client) go red unless a zero Magic draws a Nak carrying a 4-octet non-zero value; negatives Ack a non-zero Magic (TestRFC1661PeerMagicNumberAcked, TestRFC1661ClientAcksANonZeroMagic).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1661PeerMagicNumberAcked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1350) | unit/verify | not verified |
| negative | [`TestRFC1661ClientAcksANonZeroMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_negotiation_test.go#L82) | unit/verify | not verified |
| negative | [`TestRFC1661ClientNaksZeroMagicWithAValueOfItsOwn`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L461) | unit/verify | not verified |
| positive | [`TestRFC1661ZeroMagicNumberRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L1389) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientNaksZeroMagicInAWellFormedRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_client_negotiation_test.go#L44) | unit/verify | not verified |
| positive | [`TestRFC1661ClientNaksZeroMagicWithAValueOfItsOwn`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_option_length_test.go#L455) | unit/verify | not verified |

### [`RFC1661-6.5-1`](#rfc1661-6.5-1)

By default, all implementations MUST transmit packets with two octet PPP Protocol fields. (Section 6.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. {single-polarity} justified. Forbidden: a one-octet Protocol field on transmit. TestRFC1661TwoOctetProtocolField goes red when WriteFrame writes off != 2 or octets != c021.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661TwoOctetProtocolField`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L254) | unit/verify | mutant, verified |

### [`RFC1661-6.5-2`](#rfc1661-6.5-2)

Compressed Protocol fields MUST NOT be transmitted unless this Configuration Option has been negotiated. (Section 6.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. {single-polarity} justified: WriteFrame has no compressed branch. Forbidden: a compressed Protocol without negotiation. TestRFC1661TwoOctetProtocolField goes red if WriteFrame writes one octet. Its pfc loop is decorative (the built option list never reaches WriteFrame); the assertion that discriminates is the off != 2 check.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC1661TwoOctetProtocolField`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_test.go#L258) | unit/verify | mutant, verified |

### [`RFC1661-6.5-3`](#rfc1661-6.5-3)

When negotiated, PPP implementations MUST accept PPP packets with either double-octet or single-octet Protocol fields, and MUST NOT distinguish between them. (§6.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-6.5-3, so there is no linked test.

### [`RFC1661-6.6-1`](#rfc1661-6.6-1)

By default, all implementations MUST transmit frames with Address and Control fields appropriate to the link framing. (Section 6.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-21 (independent judge) against RFC 1661 Section 6.6 in standards/rfc/full/rfc1661.txt: 'By default, all implementations MUST transmit frames with Address and Control fields appropriate to the link framing.' The row is {lower-layer}: internal/component/l2tp/ppp/session_run.go::writeFrame hands the frame to /dev/ppp from the Protocol field on, and Linux adds what each link's framing carries, so a positive test of what the kernel does on what Ze installs proves it. The earlier weak verdict named three points. PPPoE was not covered: TestPPPoEFrameHasNoAddressAndControl now reads the Ethernet frame at the far end of a kernel PPPoE session and requires the LCP Protocol field directly after the PPPoE header, with an LCP Length that fills the PPPoE payload. There was one polarity: over PPPoE, whose framing has neither octet, the opposite outcome is the correct one, so that test shows ff 03 is tied to the link framing and is not put on every frame. The recorded breaks sat in the relay: a {lower-layer} row owes no recorded break. TestPPPFramesKeepAddressAndControl requires ff 03 on the first frame Ze sends over L2TP, before any option is negotiated, and on every later one. checkPPPCodeReject requires it on a whole live L2TP session, IPCP and IP traffic included.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestPPPoEFrameHasNoAddressAndControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_address_control_integration_linux_test.go#L48) | unit/verify | not verified |
| positive | [`TestPPPFramesKeepAddressAndControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_address_control_integration_linux_test.go#L50) | unit/verify | not verified |
| positive | [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L101) | interop/nightly | mutant, verified |

### [`RFC1661-6.6-2`](#rfc1661-6.6-2)

The Address and Control fields MUST NOT be compressed when sending any LCP packet. (Section 6.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-21 (independent judge) against RFC 1661 Section 6.6 in standards/rfc/full/rfc1661.txt: 'The Address and Control fields MUST NOT be compressed when sending any LCP packet.' The row is {lower-layer}: Linux's pppol2tp_xmit puts the two octets in front of the frame internal/component/l2tp/ppp/session_run.go::writeFrame hands to /dev/ppp, so a positive test of what the kernel does on what Ze installs proves it. The earlier weak verdict rested on two points. The first was that no LCP packet was seen after ACFC was negotiated. TestPPPFramesKeepAddressAndControl now covers it: Ze's real PPP driver runs LCP over a kernel L2TP session, acknowledges the peer's ACFC option with the exact Configure-Ack, and the peer then receives an Echo-Reply and a Code-Reject. lcpPacket fails the test on any received frame that does not start ff 03 c0 21, so a compressed LCP packet goes red. The second was that the recorded breaks sit in the relay and say nothing of the PPP writer. A {lower-layer} row owes no recorded break. PPPoE is outside the obligation: its framing has no such fields and Ze refuses ACFC there. The negative is the reception side: checkPPPCodeReject sends one LCP Echo-Request without ff 03 and Ze's correlated reply still carries it. LCP packets of other codes after ACFC are not driven; they leave through the same writeFrame and the same kernel path.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L107) | interop/nightly | mutant, verified |
| positive | [`TestPPPFramesKeepAddressAndControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_address_control_integration_linux_test.go#L51) | unit/verify | not verified |
| positive | [`checkPPPCodeReject`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/l2tp/ppp_code_reject.go#L105) | interop/nightly | mutant, verified |

### [`RFC1661-4.6-1`](#rfc1661-4.6-1)

The Restart timer MUST be configurable (§4.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 4.6: "The Restart timer MUST be configurable". All three LCP roles are proven from configuration to use. L2TP server: TestRFC1661L2TPStartCarriesConfiguredLCPLimits parses 'restart-timer 500', runs the real Subsystem.Start and reads 500 ms in the StartSession the started reactor's own loop dispatches; no step hands the value to the reactor, so losing it in Start or in newL2TPReactor (the recorded break) turns it red. The shared Driver's use of StartSession.LCP is timed in the proxy-LCP and PPPoE server tests, and armRestartTimer exactly at 500 ms and 3 s. PPPoE server: 'restart-timer 150' crosses applyInterfaceConfig and handlePADR to the wire. PPPoE client: 'restart-timer 500' crosses Dial to the wire, and negotiateLCP spaces requests exactly 500 ms or 60 s apart. Negative: no early expiry, and the timer stops in Opened. Judged for LCP. Outside this row: the PPPoE client's IPCP retransmits on the constant ipcpRestartInterval, an obligation that comes from RFC 1332 Section 2.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestConfiguredLCPRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L39) | unit/verify | mutant, verified |
| positive | [`TestPPPoEClientLCPTimingFromConfig`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_client_lcp_timing_test.go#L65) | unit/verify | mutant, verified |
| positive | [`TestPPPoEClientLCPConfiguredInitialBudgetEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_lcp_timing_integration_linux_test.go#L21) | unit/verify | mutant, verified |
| positive | [`TestConfiguredLCPRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L38) | unit/verify | mutant, verified |
| positive | [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L13) | unit/verify | mutant, verified |
| positive | [`TestPPPoEStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_timing_linux_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestLCPConfiguredBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_restart_timer_test.go#L96) | unit/verify | mutant, verified |
| positive | [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L19) | unit/verify | mutant, verified |
| positive | [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L60) | unit/verify | mutant, verified |
| positive | [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L36) | unit/verify | mutant, verified |

### [`RFC1661-4.6-2`](#rfc1661-4.6-2)

Max-Terminate MUST be configurable (§4.6)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Section 4.6: "There is one required restart counter for Terminate-Requests" and "Max-Terminate MUST be configurable". The two server roles are proven: the shared automaton sends exactly two or four Terminate-Requests and one when the first is answered, the PPPoE server sends exactly the configured three, and TestRFC1661L2TPStartCarriesConfiguredLCPLimits carries 'max-terminate 3' through Subsystem.Start into the StartSession. The PPPoE client does not comply and no tagged test notices. closeIdleLCP and openedLCP.terminate each send one LCP Terminate-Request, arm no Restart timer, wait for no Terminate-Ack, and the client's 'lcp' container has no max-terminate leaf, so its limit is a fixed one. Section 5.5 makes repeating the request a SHOULD, but Section 4.6 calls the counter required and its configuration a MUST, and exempts no sender; the summary's sentence that Max-Terminate does not apply to the client quotes no RFC text. To reach enforced: the client gets the counter, the Restart timer on its Terminate-Request and the max-terminate leaf, with tagged tests from configuration to the wire and their recorded breaks. Until then the row owes a partial annotation naming the client.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestConfiguredLCPMaxTerminate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L159) | unit/verify | mutant, verified |
| positive | [`TestConfiguredLCPMaxTerminate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L158) | unit/verify | mutant, verified |
| positive | [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L14) | unit/verify | mutant, verified |
| positive | [`TestRFC1661PPPoEServerSessionUsesConfiguredMaxTerminate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_start_session_limits_test.go#L61) | unit/verify | mutant, verified |
| positive | [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L20) | unit/verify | mutant, verified |
| positive | [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L61) | unit/verify | mutant, verified |
| positive | [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L37) | unit/verify | mutant, verified |

### [`RFC1661-4.6-3`](#rfc1661-4.6-3)

Max-Configure MUST be configurable (§4.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 4.6: "Max-Configure MUST be configurable". All three LCP roles are proven. L2TP server: TestRFC1661L2TPStartCarriesConfiguredLCPLimits parses 'max-configure 4', runs the real Subsystem.Start and reads four in the StartSession the started reactor dispatches, with no step handing the value over; the recorded break sits in newL2TPReactor on that one path. PPPoE server: 'max-configure 3' gives a silent subscriber exactly three requests. PPPoE client: 'max-configure 3' crosses Dial and gives a silent access concentrator exactly three requests before the PADT. The shared automaton sends exactly three or five, also after accepted proxy LCP through the real Driver. Negative: a peer that answers the second request opens LCP after exactly two.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestConfiguredLCPMaxConfigure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L87) | unit/verify | mutant, verified |
| negative | [`TestProxyLCPRenegotiationAnswerStopsRestartBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_restart_budget_test.go#L69) | unit/verify | mutant, verified |
| positive | [`TestPPPoEClientLCPTimingFromConfig`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_client_lcp_timing_test.go#L66) | unit/verify | mutant, verified |
| positive | [`TestPPPoEClientLCPConfiguredInitialBudgetEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_lcp_timing_integration_linux_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestConfiguredLCPMaxConfigure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestProxyLCPRenegotiationUsesConfiguredRestartBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_restart_budget_test.go#L20) | unit/verify | mutant, verified |
| positive | [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L15) | unit/verify | mutant, verified |
| positive | [`TestPPPoEStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_timing_linux_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestLCPConfiguredBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_restart_timer_test.go#L97) | unit/verify | mutant, verified |
| positive | [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L21) | unit/verify | mutant, verified |
| positive | [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L62) | unit/verify | mutant, verified |
| positive | [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L38) | unit/verify | mutant, verified |

### [`RFC1661-4.6-4`](#rfc1661-4.6-4)

Max-Failure MUST be configurable (§4.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 4.6: "Max-Failure MUST be configurable". All three LCP roles are proven. L2TP server: TestRFC1661L2TPStartCarriesConfiguredLCPLimits parses 'max-failure 6', runs the real Subsystem.Start and reads six in the StartSession the started reactor dispatches, with no step handing the value over; the recorded break sits in newL2TPReactor on that one path. PPPoE server and PPPoE client: 'max-failure 2' draws exactly two Configure-Naks and then a Configure-Reject of the peer's own MRU on the wire. The shared automaton and the client's negotiateLCP do the same for two and five. Negative: a sent Configure-Ack renews the budget, so the next unacceptable request gets a Nak.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestConfiguredLCPMaxFailure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L200) | unit/verify | mutant, verified |
| negative | [`TestRFC1661ClientMaxFailureAckRenewsBudget`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_max_failure_test.go#L58) | unit/verify | mutant, verified |
| positive | [`TestPPPoEClientLCPMaxFailureFromConfig`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_client_lcp_max_failure_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestPPPoEClientLCPConfiguredMaxFailureEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc1661_pppoe_max_failure_integration_linux_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestConfiguredLCPMaxFailure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L199) | unit/verify | mutant, verified |
| positive | [`TestPPPoEParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_lcp_config_test.go#L16) | unit/verify | mutant, verified |
| positive | [`TestRFC1661PPPoEServerSessionUsesConfiguredMaxFailure`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoe/rfc1661_start_session_limits_test.go#L116) | unit/verify | mutant, verified |
| positive | [`TestRFC1661ClientMaxFailureConvertsFurtherNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_max_failure_test.go#L20) | unit/verify | mutant, verified |
| positive | [`TestL2TPParseLCPContainer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestL2TPStartSessionCarriesLCPRestartConfig`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_config_test.go#L63) | unit/verify | mutant, verified |
| positive | [`TestRFC1661L2TPStartCarriesConfiguredLCPLimits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc1661_lcp_start_linux_test.go#L39) | unit/verify | mutant, verified |

### [`RFC1661-4.4-1`](#rfc1661-4.4-1)

In addition to setting the Restart counter, the implementation MUST set the timeout period to the initial value when Restart timer backoff is used. (Section 4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-4.4-1, so there is no linked test.

### [`RFC1661-4.4-2`](#rfc1661-4.4-2)

In addition to zeroing the Restart counter, the implementation MUST set the timeout period to an appropriate value. (Section 4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged after e4ecb98678 changed applyTransition (and run's re-authentication ticker condition, now reauthInForce): it sets lcpRenegotiating for each transition, asks authOptionRequired, and keeps an established session's negotiated method. The irc load from Max-Terminate or Max-Configure, the zrc timer arming, sendTerminateRequest and armRestartTimer are unchanged, as are the tagged units, so the verdict holds. Earlier judgement: Rejudged at HEAD after applyTransition converted its sessionEndedAt reason/cause if-else chain to a switch statement (no behavior change). Re-read RFC 1661 Section 4.4 (zrc): 'In addition to zeroing the Restart counter, the implementation MUST set the timeout period to an appropriate value.' Producer applyTransition still runs s.restartCount = 0 and s.armRestartTimer() on LCPActZRC, and armRestartTimer resets s.restartTimer to s.lcpConfig.RestartTimer(). TestConfiguredLCPZeroRestartPeriod and TestLCPPeerTerminateRestartTimer (both synctest) assert that Opened+RTR zeroes a live counter and arms the exact configured 500 ms / default 3 s grace timer before Stopped, contrasted against Closed+RTR which sends Terminate-Ack without arming any timer. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestConfiguredLCPZeroRestartPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L244) | unit/verify | mutant, verified |
| negative | [`TestLCPPeerTerminateRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_restart_counter_test.go#L136) | unit/verify | mutant, verified |
| positive | [`TestConfiguredLCPZeroRestartPeriod`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_configured_restart_test.go#L243) | unit/verify | mutant, verified |
| positive | [`TestLCPPeerTerminateRestartTimer`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_lcp_restart_counter_test.go#L135) | unit/verify | mutant, verified |

### [`RFC1661-5.5-2`](#rfc1661-5.5-2)

On transmission, the Identifier field MUST be changed whenever the content of the Data field changes, and whenever a valid reply has been received for a previous request. (§5.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judge (R10). TestTerminateRequestIdentifierChanges: Terminate-Request, a Terminate-Ack with its Identifier accepted as a valid reply (state Closed asserted), a second Terminate-Request; red when the second reuses the Identifier, and only the two requests are written. Data is empty on both and asserted so: sendTerminateRequest always writes nil Data, so the Data-change clause has no reachable case. The negative tag reads the same Identifier assertion as the positive; the send-side MUST has no refusing input, so this is in substance a single-polarity positive (a marker on the row would say so). The recorded break panics sendTerminateRequest; the reply-clause break (dropping terminateID++) is caught by reading the assertion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTerminateRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L60) | unit/verify | mutant, verified |
| positive | [`TestTerminateRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L59) | unit/verify | mutant, verified |

### [`RFC1661-5.8-4`](#rfc1661-5.8-4)

On transmission, the Identifier field MUST be changed whenever the content of the Data field changes, and whenever a valid reply has been received for a previous request. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestEchoRequestIdentifierChanges isolates both triggers: a valid Echo-Reply (echoOutstanding cleared) between two Echo-Requests with the same Data (asserted equal), red on a reused Identifier; then magicNegotiated flips with no reply, Data asserted changed, red on a reused Identifier. sendEchoReply Identifier copy also pinned.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEchoRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestEchoRequestIdentifierChanges`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L89) | unit/verify | mutant, verified |

### [`RFC1661-5.8-5`](#rfc1661-5.8-5)

Until the Magic-Number Configuration Option has been successfully negotiated, the Magic- Number MUST be transmitted as zero. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sentence: until the Magic-Number option has been successfully negotiated, the Magic-Number MUST be transmitted as zero. (a) Sending the chosen Magic-Number before negotiation: TestMagicNumberZeroUntilNegotiated goes red on req != 0 || rep != 0 before any Ack, and again after a Configure-Ack that carries no option 5. Positive: after an Ack with option 5 both packets carry the value. Echo-Request and Echo-Reply both covered; the identical Discard-Request sentence is Section 5.9 and ze sends no Discard-Request.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMagicNumberZeroUntilNegotiated`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L135) | unit/verify | mutant, verified |
| positive | [`TestMagicNumberZeroUntilNegotiated`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L134) | unit/verify | mutant, verified |

### [`RFC1661-5.9-3`](#rfc1661-5.9-3)

The Identifier field MUST be changed for each Discard-Request sent. (Section 5.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.9-3, so there is no linked test.

### [`RFC1661-6.1-1`](#rfc1661-6.1-1)

If smaller packets are requested, an implementation MUST still be able to receive the full 1500 octet information field in case link synchronization is lost. (Section 6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Read all RFC1661 Section6.1: requesting smaller packets must retain ability to receive the full1500-octet Information field; the Protocol field is outside that1500. Read every tagged body: TestFullInformationFieldReceived checks actual1502-octet frame parsing, a1500-octet control Length and reader-buffer capacity. TestReceiveFullFrameBelowConfiguredMRU drives a real Driver with requested MRU1492 and sends a structurally valid1500-octet LCP Information field through its actual reader, requiring complete receipt before the separately capped response; independently, exact fakeOps receive-MRU assertion remains1500. readFrames reads into full-frame capacity and afterLCPOpen installs MaxFrameLen receive MRU independently of the smaller negotiated request. The read-cap cut and receive-MRU cut target distinct observations; parser-only acceptance alone is not credited as whole-path proof. Rejudged independently after full old/current tagged-unit and B private lint-proposal reads. The address-taking caller edits and immediate helper-local copies preserve every old input, wire assertion, state transition, timeout and cleanup join; the changed helpers still construct genuine Driver/request/Attempt capabilities. All tagged units were included, including inline tags. Producer behavior for this requirement is unchanged by the scoped lint packet. This pending source verdict claims neither a fresh compiler/runtime result nor a native discrimination observation; MAIN owns final source stamping and recorded cuts.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReceiveFullFrameBelowConfiguredMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_policy_driver_test.go#L125) | unit/verify | mutant, verified |
| positive | [`TestFullInformationFieldReceived`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L282) | unit/verify | mutant, verified |
| positive | [`TestReceiveFullFrameBelowConfiguredMRU`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_proxy_policy_driver_test.go#L124) | unit/verify | mutant, verified |

### [`RFC1661-6.4-5`](#rfc1661-6.4-5)

Before this Configuration Option is requested, an implementation MUST choose its Magic-Number. (Section 6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: requesting option 5 before a Magic-Number is chosen. TestMagicNumberChosenBeforeRequested goes red if BuildLocalConfigRequest emits option 5 with no chosen value, or if the chosen request carries a value other than the generated non-zero one.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMagicNumberChosenBeforeRequested`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L21) | unit/verify | mutant, verified |
| positive | [`TestMagicNumberChosenBeforeRequested`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L20) | unit/verify | mutant, verified |

### [`RFC1661-6.4-6`](#rfc1661-6.4-6)

If the two Magic-Numbers are equal, then it is possible, but not certain, that the link is looped-back and that this Configure-Request is actually the one last sent.  To determine this, a Configure-Nak MUST be sent specifying a different Magic-Number value. (§6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sentence: if the received Magic-Number equals the one last sent, a Configure-Nak MUST be sent specifying a different Magic-Number value. (a) Acking or Rejecting the equal value, or Naking with the same value: TestEqualMagicNumberIsNaked goes red on len(acks) != 0, len(rejects) != 0, offered == localMagic (and offered == 0). Negative: a different value is Acked unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEqualMagicNumberIsNaked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestEqualMagicNumberIsNaked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_choice_test.go#L66) | unit/verify | mutant, verified |

### [`RFC1661-6.4-7`](#rfc1661-6.4-7)

If the Magic-Number is equal to the one sent in the last Configure-Nak, the possibility of a looped-back link is increased, and a new Magic-Number MUST be chosen. (Section 6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 6.4: when a Nak repeats the Magic-Number of Ze's last Configure-Nak, "a new Magic-Number MUST be chosen". Both implementations are proven on the case the sentence describes. Server: playMagicLoop sends Ze's own Nak back, the next Configure-Request must carry a new non-zero value, and with the old value as the first random draw it must carry the second. Client: the test reflects the client's own Nak, and now feeds clientMagic as the first draw and requires the second draw in the next request. The Nak's suggestion uses no random draw (nakMagic), so that first draw does reach generateDifferentMagic, and removing its 'magic != previous' check goes red. Keeping the old value or adopting the looped suggestion goes red too. The boundary, a Nak naming only the MRU, keeps the value (TestMagicNumberRedrawnOnNak). This closes the one gap the earlier 'weak' named.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMagicNumberRedrawnOnNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L193) | unit/verify | mutant, verified |
| negative | [`TestRFC1661LoopedNakMagicRefusesRepeatedDraw`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_loop_test.go#L101) | unit/verify | mutant, verified |
| negative | [`TestClientLCPMagicNakRedrawsAndUsesNegotiatedValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L188) | unit/verify | mutant, verified |
| positive | [`TestMagicNumberRedrawnOnNak`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L192) | unit/verify | mutant, verified |
| positive | [`TestRFC1661LoopedNakMagicChoosesNewMagic`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_loop_test.go#L79) | unit/verify | mutant, verified |
| positive | [`TestClientLCPMagicNakRedrawsAndUsesNegotiatedValue`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc1661_lcp_reply_test.go#L187) | unit/verify | mutant, verified |

### [`RFC1661-6.4-8`](#rfc1661-6.4-8)

All received Magic-Number fields MUST be equal to either zero or the peer's unique Magic-Number, depending on whether or not the peer negotiated a Magic-Number. (Section 6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both cases now driven. Negotiated: TestReceivedMagicNumberMustBePeers (0, peer+1, own refused; peer's accepted). Not negotiated: TestReceivedMagicNumberZeroWhenPeerNegotiatedNone acks a Configure-Request without Magic over a stale peerMagic, then zero draws an Echo-Reply and clears echoOutstanding, while the stale value and ze's own draw no reply and leave the count. Red if handleLCPPacket kept the stale peerMagic.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReceivedMagicNumberMustBePeers`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L231) | unit/verify | mutant, verified |
| negative | [`TestReceivedMagicNumberZeroWhenPeerNegotiatedNone`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L362) | unit/verify | mutant, verified |
| positive | [`TestReceivedMagicNumberMustBePeers`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L230) | unit/verify | mutant, verified |
| positive | [`TestReceivedMagicNumberZeroWhenPeerNegotiatedNone`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_magic_echo_test.go#L361) | unit/verify | mutant, verified |

### [`RFC1661-5-3`](#rfc1661-5-3)

When a packet is received with an invalid Identifier field, the packet is silently discarded without affecting the automaton. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5-3, so there is no linked test.

### [`RFC1661-5.2-5`](#rfc1661-5.2-5)

The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Ack. (§5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.2-5, so there is no linked test.

### [`RFC1661-5.3-12`](#rfc1661-5.3-12)

The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Nak. (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.3-12, so there is no linked test.

### [`RFC1661-5.4-6`](#rfc1661-5.4-6)

The Identifier field is a copy of the Identifier field of the Configure-Request which caused this Configure-Reject. (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.4-6, so there is no linked test.

### [`RFC1661-5.5-5`](#rfc1661-5.5-5)

On reception, the Identifier field of the Terminate-Request is copied into the Identifier field of the Terminate-Ack packet. (§5.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.5-5, so there is no linked test.

### [`RFC1661-5.7-6`](#rfc1661-5.7-6)

Protocol-Reject packets can only be sent in the LCP Opened state. (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.7-6, so there is no linked test.

### [`RFC1661-5.8-6`](#rfc1661-5.8-6)

On reception, the Identifier field of the Echo-Request is copied into the Identifier field of the Echo-Reply packet. (§5.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-5.8-6, so there is no linked test.

### [`RFC1661-6.5-4`](#rfc1661-6.5-4)

The Protocol field is never compressed when sending any LCP packet. (§6.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1661-6.5-4, so there is no linked test.

### [`RFC1661-3.5-6`](#rfc1661-3.5-6)

If authentication fails, the authenticator SHOULD proceed instead to the Link Termination phase. (§3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAuthRefusalTerminationCleanup`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestAuthRefusalTerminationCleanup`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L148) | unit/verify | mutant, verified |

### [`RFC1661-5.7-5`](#rfc1661-5.7-5)

Protocol-Reject packets received in any state other than the LCP Opened state SHOULD be silently discarded. (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestProtocolRejectIPv6CPKeepsIPv4Session`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L252) | unit/verify | mutant, verified |
| positive | [`TestProtocolRejectIgnoredOutsideLCPOpened`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/rfc1661_ncp_protocol_reject_test.go#L284) | unit/verify | mutant, verified |

### [`RFC1661-6.2-2`](#rfc1661-6.2-2)

Instead, it SHOULD attempt to configure the most desirable protocol first.  If that protocol is Configure-Nak'd, then the implementation SHOULD attempt the next most desirable protocol in the next Configure-Request. (§6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAuthAllowSelectionMatrix`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestAuthAllowSelectionMatrix`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/ppp/auth_policy_driver_test.go#L31) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc1661.txt |
| Source fingerprint | 2547412836baf372 |
| Record | standards/rfc/extraction/rfc1661.json |
| Mapped sentences | 73 |
| Declined as scope | 9 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 3 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 4 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 2 | reviewed | not stated |
| `3.2` | not stated | 1 | reviewed | not stated |
| `3.3` | not stated | 0 | reviewed | not stated |
| `3.4` | Link Establishment Phase | 1 | reviewed | Link Establishment Phase. One keyword site, the discard of non-LCP packets (RFC1661-3.4-1). The paragraph after it states the phase change in indicative prose ('The receipt of the LCP Configure-Request causes a return to the Link Establishment phase from the Network-Layer Protocol phase or Authentication phase'), so the site scan sees no keyword there and RFC1661-3.4-2 is declared unsourced. ze performs the phase change (internal/component/l2tp/ppp/ppp_fsm.go LCPDoTransition). |
| `3.5` | not stated | 4 | reviewed | not stated |
| `3.6` | not stated | 3 | reviewed | not stated |
| `3.7` | not stated | 2 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 0 | reviewed | not stated |
| `4.2` | not stated | 0 | reviewed | not stated |
| `4.3` | not stated | 3 | reviewed | not stated |
| `4.4` | Actions | 2 | reviewed | Actions. Two keyword sites, the Restart timer settings (RFC1661-4.4-1, RFC1661-4.4-2). The This-Layer-Down description ('Typically, this action is used by the LCP to signal the Down event to a NCP, Authentication Protocol, or Link Quality Protocol') describes what an implementation usually does and obliges nobody, so it gives no row (RFC1661-4.4-3, which quoted it, is retired in rfc/corrections/rfc1661.md); the sentence's second clause, whose MAY binds an NCP's own tld, is advisory and gives no site. |
| `4.5` | not stated | 0 | reviewed | not stated |
| `4.6` | not stated | 4 | reviewed | not stated |
| `5` | not stated | 1 | reviewed | not stated |
| `5.1` | not stated | 3 | reviewed | not stated |
| `5.2` | not stated | 4 | reviewed | not stated |
| `5.3` | not stated | 8 | reviewed | not stated |
| `5.4` | not stated | 5 | reviewed | not stated |
| `5.5` | not stated | 2 | reviewed | not stated |
| `5.6` | not stated | 3 | reviewed | not stated |
| `5.7` | not stated | 4 | reviewed | not stated |
| `5.8` | not stated | 4 | reviewed | not stated |
| `5.9` | not stated | 4 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 1 | reviewed | not stated |
| `6.2` | not stated | 1 | reviewed | not stated |
| `6.3` | not stated | 0 | reviewed | not stated |
| `6.4` | not stated | 8 | reviewed | not stated |
| `6.5` | not stated | 3 | reviewed | not stated |
| `6.6` | not stated | 2 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 1.1 'Specification of Requirements' defines the keyword MUST itself. The capitalised word is the term being defined, not an obligation on an implementation. | MUST This word, or the adjective "required", means that the definition is an absolute requirement of the specification. |
| `1.1:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 1.1 'Specification of Requirements' defines the phrase MUST NOT itself. The capitalised words are the term being defined, not an obligation on an implementation. | MUST NOT This phrase means that the definition is an absolute prohibition of the specification. |
| `1.1:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Part of the Section 1.1 definition of MAY: it states what the word 'optional' means for a reader of this document. The interoperation obligation it describes is discharged by the option-by-option rows, not by this definition. | An implementation which does not include this option MUST be prepared to interoperate with another implementation which does include the option. |
| `2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The second half of the same Protocol-field parity rule, which the mapped row states in full: odd least-significant octet, even most-significant octet. | Also, all Protocols MUST be assigned such that the least significant bit of the most significant octet equals "0". |
| `2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The receive-side consequence of the same parity rule, which the mapped row carries: a frame failing the rule is treated as an unrecognized Protocol. | Frames received which don't comply with these rules MUST be treated as having an unrecognized Protocol. |
| `2:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Addressed to whoever defines a NEW PPP protocol number, as a registration action with IANA. Ze defines no new PPP protocol: internal/component/l2tp/pppoe and the LCP code speak the numbers this document and its successors already assign. The producer would be the developer of a new PPP protocol, who registers with IANA and is not a Ze code path. | Developers of new protocols MUST obtain a number from the Internet Assigned Numbers Authority (IANA), at IANA@isi.edu. |
| `3.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Introduces the phase descriptions that follow ('Not all transitions are specified in this diagram. The following semantics MUST be followed.'). It states no obligation of its own; every phase obligation is carried at its own site in Sections 3.4 to 3.7. | The following semantics MUST be followed. |
| `5.9:4` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The identical sentence appears under Echo-Request/Echo-Reply and under Discard-Request; the mapped row covers all three packet types. | Until the Magic-Number Configuration Option has been successfully negotiated, the Magic- Number MUST be transmitted as zero. |
| `6.4:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the preceding sentence: an implementation that uses Magic Numbers must let its peer use them, which is the ban on Configure-Reject the mapped row carries. | That is, if an implementation desires to use Magic Numbers, then it MUST also allow its peer to do so. |

## Superseded

No document obsoletes RFC 1661, so its obligations are stated where they were written.
