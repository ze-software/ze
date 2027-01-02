# RFC 2661 - Layer Two Tunneling Protocol "L2TP"

L2TPv2. Every requirement listed for RFC 2661, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 65 | of 95 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 27 | of 95 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 95 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 95 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 212 | 212 of 216 tests linked to requirements, 4 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 2 | of 95 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 95 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 95 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 1 | of 95 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 95 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 95 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 95 | of 104 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 95 mandatory requirements: they add up to 95. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | L2TPv2 |
| Automatic checks | Included |
| Requirements | 104 |
| Mandatory requirements (MUST level) | 95 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 2 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 217 |
| Tests linked to requirements | 216 |
| Recorded audit verdicts | 22 |
| Fault test records | 212 |
| Summary | `standards/rfc/short/rfc2661.md` |
| Requirement table | `standards/rfc/requirements/rfc2661.md` |
| RFC text | `standards/rfc/full/rfc2661.txt` |

## Automatic checks

Included in automatic checks: Layer Two Tunneling Protocol / L2TP (RFC 2661): Ze implements the LAC/LNS control plane. The checklist records its requirement inventory; current execution and producer discrimination determine verified coverage, not a fixed count in this paragraph. Hidden AVPs are revealed on receipt with the tunnel's shared secret (hidden.go::revealHiddenAVPs); Ze hides only AVP 33 of a PAP realm call on send. Proxy authentication and new-AVP configure-off behavior remain conditional backlog, not features selected by the authorization to finish already-started work.

## Published support status

**Area:** L2TPv2

**Test verification:** 93 of 95 MUST proven

**Evidence:** functional 5, unit 87, os 1

**Unmet:** RFC2661-4.2-2, RFC2661-9.5-2


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 65 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 30 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 1 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **95** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (65):** [`RFC2661-x-1`](#rfc2661-x-1), [`RFC2661-4.1-1`](#rfc2661-4.1-1), [`RFC2661-4.1-2`](#rfc2661-4.1-2), [`RFC2661-4.1-3`](#rfc2661-4.1-3), [`RFC2661-4.1-4`](#rfc2661-4.1-4), [`RFC2661-5.8-3`](#rfc2661-5.8-3), [`RFC2661-5.8-4`](#rfc2661-5.8-4), [`RFC2661-5.8-5`](#rfc2661-5.8-5), [`RFC2661-5.8-6`](#rfc2661-5.8-6), [`RFC2661-5.8-7`](#rfc2661-5.8-7), [`RFC2661-4.3-1`](#rfc2661-4.3-1), [`RFC2661-6.1-1`](#rfc2661-6.1-1), [`RFC2661-6.2-1`](#rfc2661-6.2-1), [`RFC2661-10-1`](#rfc2661-10-1), [`RFC2661-9-1`](#rfc2661-9-1), [`RFC2661-10-2`](#rfc2661-10-2), [`RFC2661-3.1-2`](#rfc2661-3.1-2), [`RFC2661-3.1-5`](#rfc2661-3.1-5), [`RFC2661-3.1-6`](#rfc2661-3.1-6), [`RFC2661-4.1-5`](#rfc2661-4.1-5), [`RFC2661-4.4.1-1`](#rfc2661-4.4.1-1), [`RFC2661-4.4.3-1`](#rfc2661-4.4.3-1), [`RFC2661-4.4.3-3`](#rfc2661-4.4.3-3), [`RFC2661-4.4.3-4`](#rfc2661-4.4.3-4), [`RFC2661-4.4.3-5`](#rfc2661-4.4.3-5), [`RFC2661-4.4.3-6`](#rfc2661-4.4.3-6), [`RFC2661-4.4.3-7`](#rfc2661-4.4.3-7), [`RFC2661-4.4.3-8`](#rfc2661-4.4.3-8), [`RFC2661-4.4.3-9`](#rfc2661-4.4.3-9), [`RFC2661-4.4.4-1`](#rfc2661-4.4.4-1), [`RFC2661-4.4.4-2`](#rfc2661-4.4.4-2), [`RFC2661-4.4.4-3`](#rfc2661-4.4.4-3), [`RFC2661-4.4.4-4`](#rfc2661-4.4.4-4), [`RFC2661-4.4.4-5`](#rfc2661-4.4.4-5), [`RFC2661-5.0-1`](#rfc2661-5.0-1), [`RFC2661-5.0-2`](#rfc2661-5.0-2), [`RFC2661-5.1.1-1`](#rfc2661-5.1.1-1), [`RFC2661-5.1.1-2`](#rfc2661-5.1.1-2), [`RFC2661-5.1.1-3`](#rfc2661-5.1.1-3), [`RFC2661-5.3-1`](#rfc2661-5.3-1), [`RFC2661-5.3-2`](#rfc2661-5.3-2), [`RFC2661-5.4-1`](#rfc2661-5.4-1), [`RFC2661-5.4-2`](#rfc2661-5.4-2), [`RFC2661-5.4-3`](#rfc2661-5.4-3), [`RFC2661-5.7-1`](#rfc2661-5.7-1), [`RFC2661-5.8-10`](#rfc2661-5.8-10), [`RFC2661-6.3-1`](#rfc2661-6.3-1), [`RFC2661-6.4-1`](#rfc2661-6.4-1), [`RFC2661-6.6-1`](#rfc2661-6.6-1), [`RFC2661-6.7-1`](#rfc2661-6.7-1), [`RFC2661-6.8-1`](#rfc2661-6.8-1), [`RFC2661-6.9-1`](#rfc2661-6.9-1), [`RFC2661-6.9-2`](#rfc2661-6.9-2), [`RFC2661-6.10-1`](#rfc2661-6.10-1), [`RFC2661-6.11-1`](#rfc2661-6.11-1), [`RFC2661-6.12-2`](#rfc2661-6.12-2), [`RFC2661-6.13-1`](#rfc2661-6.13-1), [`RFC2661-6.14-1`](#rfc2661-6.14-1), [`RFC2661-6.14-2`](#rfc2661-6.14-2), [`RFC2661-7.2.1-1`](#rfc2661-7.2.1-1), [`RFC2661-7.2.1-2`](#rfc2661-7.2.1-2), [`RFC2661-7.2.1-3`](#rfc2661-7.2.1-3), [`RFC2661-7.5-1`](#rfc2661-7.5-1), [`RFC2661-7.5.1-1`](#rfc2661-7.5.1-1), [`RFC2661-8.1-3`](#rfc2661-8.1-3)

**Annotated (including scoped evidence) (30):** [`RFC2661-5.8-1`](#rfc2661-5.8-1), [`RFC2661-5.8-2`](#rfc2661-5.8-2), [`RFC2661-3.1-1`](#rfc2661-3.1-1), [`RFC2661-3.1-3`](#rfc2661-3.1-3), [`RFC2661-3.1-4`](#rfc2661-3.1-4), [`RFC2661-3.1-7`](#rfc2661-3.1-7), [`RFC2661-4.2-2`](#rfc2661-4.2-2), [`RFC2661-4.3-3`](#rfc2661-4.3-3), [`RFC2661-4.4.1-2`](#rfc2661-4.4.1-2), [`RFC2661-4.4-3`](#rfc2661-4.4-3), [`RFC2661-4.4-1`](#rfc2661-4.4-1), [`RFC2661-4.4.2-1`](#rfc2661-4.4.2-1), [`RFC2661-4.4.3-2`](#rfc2661-4.4.3-2), [`RFC2661-4.4-2`](#rfc2661-4.4-2), [`RFC2661-4.4.5-1`](#rfc2661-4.4.5-1), [`RFC2661-4.4.5-2`](#rfc2661-4.4.5-2), [`RFC2661-4.4.5-3`](#rfc2661-4.4.5-3), [`RFC2661-4.4.5-4`](#rfc2661-4.4.5-4), [`RFC2661-4.4.5-5`](#rfc2661-4.4.5-5), [`RFC2661-4.4.5-6`](#rfc2661-4.4.5-6), [`RFC2661-4.4.5-7`](#rfc2661-4.4.5-7), [`RFC2661-4.4.6-1`](#rfc2661-4.4.6-1), [`RFC2661-6.5-1`](#rfc2661-6.5-1), [`RFC2661-6.5-2`](#rfc2661-6.5-2), [`RFC2661-6.5-3`](#rfc2661-6.5-3), [`RFC2661-7.5.1-2`](#rfc2661-7.5.1-2), [`RFC2661-8.1-1`](#rfc2661-8.1-1), [`RFC2661-8.1-2`](#rfc2661-8.1-2), [`RFC2661-8.2-1`](#rfc2661-8.2-1), [`RFC2661-9.5-2`](#rfc2661-9.5-2)

**Derived from other rows (1):** [`RFC2661-6.0-1`](#rfc2661-6.0-1)

## Figures

- **MUST bar**: Ze verified 92, OS verified 1, Not built 2
- **Overview bar**: Ze MUST verified 92, OS verified 1, SHOULD verified 3, Not assessed 5, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 95 |
| MUST rows kept (the MUST bar) | 95 |
| Ze verified | 92 |
| OS verified | 1 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 2 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 8 |
| SHOULD verified | 3 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 5 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc2661.json](../../../../../data/rfc/rfc2661.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC2661-x-1` | All reserved bits MUST be set to 0 on outgoing messages and ignored on incoming messages. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2661ReservedHeaderBitsSentZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L26). **positive:** `unit/verify` [`TestWriteControlHeader`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_header_test.go#L230). **negative:** `unit/verify` [`TestRFC2661ReservedHeaderBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L58). **positive:** `functional/verify` [`rfc2661-emitted-control-shape.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-emitted-control-shape.ci#L27) |
| `RFC2661-4.1-1` | Reserved bits MUST be set to 0. An AVP received with a reserved bit set to 1 MUST be treated as an unrecognized AVP. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestAVPCatalogRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_avp_test.go#L180). **positive:** `unit/verify` [`TestUnrecognizedMandatoryAVPInHelloClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L114). **negative:** `unit/verify` [`TestAVPIteratorReservedBits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_avp_test.go#L107). **negative:** `unit/verify` [`TestRFC2661ReservedAVPBitTreatedAsUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L100). **positive:** `functional/verify` [`rfc2661-emitted-control-shape.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-emitted-control-shape.ci#L29) |
| `RFC2661-4.1-2` | The Message Type AVP MUST be the first AVP in a message, immediately following the control message header (defined in section 3.1). (§4.4.1) | MUST | 4.4.1 | **positive:** `unit/verify` [`TestRFC2661EveryEmittedMessageOpensWithMessageType`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L177). **positive:** `unit/verify` [`TestWriteICRPBody`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L975). **negative:** `unit/verify` [`TestReactor_MalformedSCCRQCreatesNoTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_test.go#L256). **positive:** `functional/verify` [`rfc2661-emitted-control-shape.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-emitted-control-shape.ci#L24) |
| `RFC2661-4.1-3` | If the M bit is set on an unrecognized AVP within a message associated with a particular session, the session associated with this message MUST be terminated. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC2661UnrecognizedMandatoryAVPInEverySessionParserTerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_session_messages_test.go#L123). **positive:** `unit/verify` [`TestRFC2661UnrecognizedMandatoryAVPInWENOrSLITerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_session_messages_test.go#L86). **positive:** `unit/verify` [`TestSession_IncomingLNS_ICRQ`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L126). **positive:** `unit/verify` [`TestSession_UnknownMandatoryAVP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L578). **positive:** `unit/verify` [`TestUnrecognizedMandatoryIETFAVPInICRQTerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L36). **negative:** `unit/verify` [`TestRFC2661UnrecognizedMandatoryAVPInWENOrSLIEndsOnlyThatSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_session_messages_test.go#L177). **negative:** `unit/verify` [`TestSession_UnknownMandatoryAVP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L576). **negative:** `unit/verify` [`TestUnrecognizedMandatoryIETFAVPInICRQTerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L40) |
| `RFC2661-4.1-4` | If the M bit is set on an unrecognized AVP within a message associated with the overall tunnel, the entire tunnel (and all sessions within) MUST be terminated. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestTunnelInitiatorHandshake`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L146). **positive:** `unit/verify` [`TestUnrecognizedMandatoryAVPInHelloClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L106). **negative:** `unit/verify` [`TestTunnelSCCCNUnknownMandatoryAVP_StopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L267). **negative:** `unit/verify` [`TestUnrecognizedMandatoryAVPInHelloClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L111) |
| `RFC2661-5.8-1` | Each subsequent retransmission of a message MUST employ an exponential backoff interval. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestRFC2661RetransmitBackoffDoubles`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L516). **positive:** `unit/verify` [`TestTickBackoffSchedule`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L374). **negative:** no negative test. **{single-polarity}:** the engine doubles the retransmit timeout on each expiry, and exponential growth is a positive behavior with no meaningful negation on a correct implementation (internal/component/l2tp/reliable.go:591-595) |
| `RFC2661-5.8-2` | This cap MUST be no less than 8 seconds per retransmission. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestBackoffCapAtLeast8Seconds`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_seq_test.go#L94). **negative:** no negative test. **{single-polarity}:** the default backoff cap is the 16s constant and the reactor always constructs engines with RTimeoutCap unset, so the cap is always at least 8s with no config path or floor guard to test negatively (internal/component/l2tp/reliable_seq.go:19, reliable.go:291-292) |
| `RFC2661-5.8-3` | If no peer response is detected after several retransmissions, (a recommended default is 5, but SHOULD be configurable), the tunnel and all sessions within MUST be cleared. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestRFC2661RetransmitExhaustionClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L17). **positive:** `unit/verify` [`TestTickMaxAttempts`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L418). **negative:** `unit/verify` [`TestRFC2661RetransmitExhaustionClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L21). **negative:** `unit/verify` [`TestTickMaxAttempts`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L421) |
| `RFC2661-5.8-4` | The retransmitted message contains the same Ns value, but the Nr value MUST be updated with the sequence number of the next expected message. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestTickRetransmit`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L339). **negative:** `unit/verify` [`TestTickRetransmit`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L342) |
| `RFC2661-5.8-5` | Such a message would be considered a duplicate of a message already received and ignored from processing. However, in order to ensure that all messages are acknowledged properly (particularly in the case of a lost ZLB ACK message), receipt of duplicate messages MUST be acknowledged by the reliable transport. This acknowledgement may either piggybacked on a message in queue, or explicitly via a ZLB ACK. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestOnReceiveDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L146). **negative:** `unit/verify` [`TestOnReceiveDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L148) |
| `RFC2661-5.8-6` | An implementation may support a receive window of only 1 (i.e., by sending out a Receive Window Size AVP with a value of 1), but MUST accept a window of up to 4 from its peer (e.g. have the ability to send 4 messages before backing off). (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestRFC2661PeerWindowOfFourAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L544). **positive:** `unit/verify` [`TestWindowAvailable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_window_test.go#L183). **negative:** `unit/verify` [`TestRFC2661PeerWindowOfFourAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L547). **negative:** `unit/verify` [`TestWindowPeerRWSZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_window_test.go#L112) |
| `RFC2661-5.8-7` | When a tunnel is being shut down for reasons other than loss of connectivity, the state and reliable delivery mechanisms MUST be maintained and operated for the full retransmission interval after the final message exchange has occurred. (§5.8) | MUST | 5.8 | **positive:** `unit/verify` [`TestExpired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L564). **positive:** `unit/verify` [`TestPostTeardownAckRetention`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_integration_test.go#L191). **positive:** `unit/verify` [`TestRFC2661ClosedTunnelKeptForRetransmissionInterval`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L568). **negative:** `unit/verify` [`TestExpired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L567). **negative:** `unit/verify` [`TestPostTeardownAckRetention`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_integration_test.go#L195). **negative:** `unit/verify` [`TestRFC2661ClosedTunnelKeptForRetransmissionInterval`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L572) |
| `RFC2661-4.3-1` | If the H bit is set in any AVP(s) in a given control message, a Random Vector AVP must also be present in the message and MUST precede the first AVP having an H bit of 1. (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestWriteICCNBodyHiddenAVP33`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L198). **negative:** `unit/verify` [`TestHiddenAVPNotRevealedRefusesICRQ`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_hidden_avp_receive_test.go#L163) |
| `RFC2661-6.1-1` | The following AVPs MUST be present in the SCCRQ: Message Type AVP Protocol Version Host Name Framing Capabilities Assigned Tunnel ID (§6.1) | MUST | 6.1 | **positive:** `unit/verify` [`TestRFC2661SCCRQCarriesSection61AVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L239). **positive:** `unit/verify` [`TestSCCRQWithEveryMandatoryAVPEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_mandatory_avp_test.go#L108). **negative:** `unit/verify` [`TestSCCRQMissingMandatoryAVPIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_mandatory_avp_test.go#L45). **negative:** `unit/verify` [`TestSCCRQWithShortFramingCapabilitiesIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_mandatory_avp_test.go#L149). **positive:** `functional/verify` [`rfc2661-sccrq-mandatory-avp.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-mandatory-avp.ci#L28). **negative:** `functional/verify` [`rfc2661-sccrq-mandatory-avp.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-mandatory-avp.ci#L24) |
| `RFC2661-6.2-1` | The following AVPs MUST be present in the SCCRP: Message Type Protocol Version Framing Capabilities Host Name Assigned Tunnel ID (§6.2) | MUST | 6.2 | **positive:** `unit/verify` [`TestRFC2661SCCRPCarriesSection62AVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L254). **positive:** `unit/verify` [`TestSCCRPWithEveryMandatoryAVPEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_sccrp_mandatory_avp_test.go#L108). **negative:** `unit/verify` [`TestRFC2661SCCRPWithoutMessageTypeRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L269). **negative:** `unit/verify` [`TestSCCRPMissingMandatoryAVPTearsTheTunnelDown`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_sccrp_mandatory_avp_test.go#L58) |
| `RFC2661-10-1` | The Call-Disconnect-Notify (CDN) message is an L2TP control message sent by either the LAC or LNS to request disconnection of a specific call within the tunnel. Its purpose is to inform the peer of the disconnection and the reason why the disconnection occurred. The peer MUST clean up any resources, and does not send back any indication of success or failure for such cleanup. (§6.12) | MUST | 6.12 | **positive:** `unit/verify` [`TestRFC2661CDNCleansUpAndSendsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L392). **positive:** `unit/verify` [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L701). **positive:** `unit/verify` [`TestSession_CDN_AnyState`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L359). **positive:** `unit/verify` [`TestSession_CDN_EstablishedSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L330). **negative:** `unit/verify` [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L704). **negative:** `unit/verify` [`TestSession_CDN_UnknownSessionDropped`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L383) |
| `RFC2661-9-1` | Stop-Control-Connection-Notification (StopCCN) is a control message sent by either the LAC or LNS to inform its peer that the tunnel is being shutdown and the control connection should be closed. In addition, all active sessions are implicitly cleared (without sending any explicit call control messages). (§6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestRFC2661StopCCNClearsSessionsSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L352). **positive:** `unit/verify` [`TestSession_StopCCN_CascadeSessions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L420). **negative:** `unit/verify` [`TestStopCCNQueuesAllTeardowns`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L837) |
| `RFC2661-10-2` | The value of 0 for Session ID and Tunnel ID is special and MUST NOT be used as an Assigned Session ID or Assigned Tunnel ID. (§5.3) | MUST NOT | 5.3 | **positive:** `unit/verify` [`TestRFC2661LocalIDsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L289). **positive:** `unit/verify` [`TestSCCRQWithNonZeroAssignedTunnelIDEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_zero_tid_test.go#L112). **positive:** `unit/verify` [`TestSession_SIDBoundary_MaxUint16`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L1077). **positive:** `unit/verify` [`TestTunnelInitiatorHandshake`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L149). **negative:** `unit/verify` [`TestParseSCCRP_Rejects`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L109). **negative:** `unit/verify` [`TestRFC2661PeerZeroTunnelIDRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L320). **negative:** `unit/verify` [`TestSCCRQWithZeroAssignedTunnelIDIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_zero_tid_test.go#L70). **negative:** `unit/verify` [`TestSession_SIDBoundary_Zero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L1091). **positive:** `functional/verify` [`rfc2661-sccrq-tunnel-id-zero.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-tunnel-id-zero.ci#L24). **negative:** `functional/verify` [`rfc2661-sccrq-tunnel-id-zero.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-tunnel-id-zero.ci#L21) |
| `RFC2661-3.1-1` | This bit MUST be set to 1 for control messages (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L19). **negative:** no negative test. **{single-polarity}:** a received word with T=0 is a data message by definition (header.go::ParseMessageHeader sets IsControl false and reactor.go::handle drops it), so no violating control input exists |
| `RFC2661-3.1-2` | The S bit MUST be set to 1 for control messages (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L21). **negative:** `unit/verify` [`TestRFC2661ControlHeaderWithoutSequenceRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L77) |
| `RFC2661-3.1-3` | The O bit MUST be set to 0 (zero) for control messages (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L23). **negative:** no negative test. **{single-polarity}:** the RFC states a sender obligation and no receiver refusal, so the only assertable behavior is the O=0 header.go::WriteControlHeader stamps |
| `RFC2661-3.1-4` | The P bit MUST be set to 0 for all control messages (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L25). **negative:** no negative test. **{single-polarity}:** the RFC states a sender obligation and no receiver refusal, so the only assertable behavior is the P=0 header.go::WriteControlHeader stamps |
| `RFC2661-3.1-5` | Ver MUST be 2, indicating the version of the L2TP data message header described in this document (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L27). **negative:** `unit/verify` [`TestRFC2661UnknownVersionRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L95) |
| `RFC2661-3.1-6` | Packets received with an unknown Ver field MUST be discarded (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2661UnknownVersionRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L97). **negative:** `unit/verify` [`TestRFC2661KnownVersionAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L114) |
| `RFC2661-3.1-7` | In data messages, Nr is reserved and, if present (as indicated by the S-bit), MUST be ignored upon receipt (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestDataMessageNrIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_data_nr_integration_linux_test.go#L36). **negative:** `unit/verify` [`TestDataMessageNrIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_data_nr_integration_linux_test.go#L37). **{lower-layer}:** Linux L2TP core (net/l2tp/l2tp_core.c, l2tp_recv_common reads Nr and acts on nothing in it), linux:CONFIG_L2TP; internal/component/l2tp/kernel_linux.go::pppSetupReal creates the pppol2tp session the data plane runs on and installs no value the module reads to ignore Nr; internal/component/l2tp/reactor.go::handle drops every data message that reaches Ze's control socket before reading Ns or Nr, so no value Ze writes decides this field |
| `RFC2661-4.1-5` | If the M bit is not set, an unrecognized AVP MUST be ignored (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC2661UnrecognizedOptionalAVPIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L637). **negative:** `unit/verify` [`TestRFC2661UnrecognizedOptionalAVPIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L641) |
| `RFC2661-4.2-2` | Use of the M-bit with new AVPs (those not defined in this document) MUST provide the ability to configure the associated feature off, such that the AVP is either not sent, or sent with the M-bit not set (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze defines no AVP outside this document, so no feature exists to configure off; plan/spec-l2tp-new-avp-definitions.md |
| `RFC2661-4.3-3` | The H bit MUST only be set if a shared secret exists between the LAC and LNS (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L210). **positive:** `unit/verify` [`TestWriteICCNBodyPAPProxyHiddenOrAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L164). **negative:** no negative test. **{single-polarity}:** Ze sets H only on AVP 33 of a PAP realm call, and newICCNProxy sends that AVP only when the remote has a shared-secret; every other body writer emits H=0; the RFC states no receiver refusal |
| `RFC2661-4.4.1-1` | Thus, if the M-bit is set within the Message Type AVP and the Message Type is unknown to the implementation, the tunnel MUST be cleared (§4.4.1) | MUST | 4.4.1 | **positive:** `unit/verify` [`TestUnknownMessageTypeClearsTunnelWhenMandatory`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_type_test.go#L30). **negative:** `unit/verify` [`TestUnknownMessageTypeClearsTunnelWhenMandatory`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_type_test.go#L31) |
| `RFC2661-4.4.1-2` | The M-bit MUST be set to 1 for all message types defined in this document (§4.4.1) | MUST | 4.4.1 | **positive:** `unit/verify` [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L202). **negative:** no negative test. **{single-polarity}:** a sender obligation on the eleven message writers. reliable.go::makeRecvEntry preserves the received M-bit so handleMessage can reject unknown mandatory types, but the RFC states no receiver refusal of a known type with M=0 |
| `RFC2661-4.4-3` | This AVP MUST NOT be hidden (the H-bit MUST be 0). (§4.4) | MUST | 4.4 | **positive:** `unit/verify` [`TestRFC2661ProxyICCNAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_iccn_proxy_flags_test.go#L42). **positive:** `unit/verify` [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L208). **negative:** no negative test. **{single-polarity}:** a sender obligation; on receipt Ze reveals a hidden AVP of the MUST-NOT-hide set like any other, except a hidden Random Vector, which hidden.go::revealHiddenAVP never uses as a vector, and a hidden Message Type, which reliable.go::makeRecvEntry refuses as malformed |
| `RFC2661-4.4-1` | The M-bit for this AVP MUST be set to 1. (§4.4) | MUST | 4.4 | **positive:** `unit/verify` [`TestRFC2661HelloAVPMandatoryBits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L197). **positive:** `unit/verify` [`TestRFC2661ProxyICCNAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_iccn_proxy_flags_test.go#L38). **positive:** `unit/verify` [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L204). **negative:** no negative test. **{single-polarity}:** a sender obligation; the RFC states no receiver refusal of a mandatory AVP received with M=0 |
| `RFC2661-4.4.2-1` | Human readable text in all error messages MUST be provided in the UTF-8 charset using the Default Language [RFC2277] (§4.4.2) | MUST | 4.4.2 | **positive:** `unit/verify` [`TestRFC2661ResultCodeMessageUTF8`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L664). **negative:** no negative test. **{single-polarity}:** a sender obligation; tunnel_fsm.go::parseStopCCN refuses no message text and the RFC states no receiver refusal of invalid UTF-8 |
| `RFC2661-4.4.3-1` | A peer MUST NOT request an incoming or outgoing call with a Framing Type AVP specifying a value not advertised in the Framing Capabilities AVP it received during control connection establishment (§4.4.3) | MUST NOT | 4.4.3 | **positive:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L431). **negative:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L433) |
| `RFC2661-4.4.3-2` | This AVP MUST be present if the sender can place outgoing calls when requested (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestRFC2661BearerCapabilitiesEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L477). **negative:** no negative test. **{single-polarity}:** a sender obligation on tunnel_initiator.go::writeSCCRQBody and tunnel_fsm.go::writeSCCRPBody, which always write the AVP; the receive side of an absent AVP is RFC2661-6.9-1 |
| `RFC2661-4.4.3-3` | The lower value "wins", and the "loser" MUST silently discard its tunnel (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestTieBreakerLoserDiscardsItsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L32). **negative:** `unit/verify` [`TestTieBreakerWinnerKeepsItsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L45) |
| `RFC2661-4.4.3-4` | In the case where a tie breaker is present on both sides, and the value is equal, both sides MUST discard their tunnels (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestTieBreakerEqualDiscardsBoth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L59). **negative:** `unit/verify` [`TestTieBreakerUnequalKeepsOneTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L72) |
| `RFC2661-4.4-2` | The M-bit for this AVP MUST be set to 0. (§4.4) | MUST | 4.4 | **positive:** `unit/verify` [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L207). **negative:** no negative test. **{single-polarity}:** a sender obligation on the M=0 AVPs Ze emits (Tie Breaker; the proxy AVPs of a realm call are RFC2661-4.4.5-7); the RFC states no receiver refusal of an optional AVP received with M=1 |
| `RFC2661-4.4.3-5` | The Host Name is of arbitrary length, but MUST be at least 1 octet (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestRFC2661HostNameAtLeastOneOctet`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L447). **negative:** `unit/verify` [`TestRFC2661HostNameAtLeastOneOctet`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L449) |
| `RFC2661-4.4.3-6` | The L2TP peer MUST place this value in the Tunnel ID header field of all control and data messages that it subsequently transmits over the associated tunnel (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestRFC2661HeaderTunnelIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L183). **negative:** `unit/verify` [`TestRFC2661HeaderTunnelIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L211) |
| `RFC2661-4.4.3-7` | Before the Assigned Tunnel ID AVP is received from a peer, messages MUST be sent to that peer with a Tunnel ID value of 0 in the header of all control messages (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestRFC2661HeaderTunnelIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L177). **negative:** `unit/verify` [`TestRFC2661HeaderTunnelIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L206) |
| `RFC2661-4.4.3-8` | In the StopCCN control message, the Assigned Tunnel ID AVP MUST be the same as the Assigned Tunnel ID AVP first sent to the receiving peer, permitting the peer to identify the appropriate tunnel even if a StopCCN is sent before an Assigned Tunnel ID AVP is received (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestRFC2661StopCCNRepeatsFirstAssignedTunnelID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L241). **negative:** `unit/verify` [`TestRFC2661StopCCNRepeatsFirstAssignedTunnelID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L243) |
| `RFC2661-4.4.3-9` | This AVP MUST be present in an SCCRP or SCCCN if a challenge was received in the preceding SCCRQ or SCCRP (§4.4.3) | MUST | 4.4.3 | **positive:** `unit/verify` [`TestRFC2661InitiatorAnswersChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L260). **negative:** `unit/verify` [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L316) |
| `RFC2661-4.4.4-1` | The L2TP peer MUST place this value in the Session ID header field of all control and data messages that it subsequently transmits over the tunnel that belong to this session (§4.4.4) | MUST | 4.4.4 | **positive:** `unit/verify` [`TestRFC2661HeaderSessionIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L363). **negative:** `unit/verify` [`TestRFC2661HeaderSessionIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L395) |
| `RFC2661-4.4.4-2` | Before the Assigned Session ID AVP is received from a peer, messages MUST be sent to that peer with a Session ID of 0 in the header of all control messages (§4.4.4) | MUST | 4.4.4 | **positive:** `unit/verify` [`TestRFC2661HeaderSessionIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L357). **negative:** `unit/verify` [`TestRFC2661HeaderSessionIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L391) |
| `RFC2661-4.4.4-3` | Bits in the Value field of this AVP MUST only be set by the LNS for an OCRQ if it was set in the Bearer Capabilities AVP received from the LAC during control connection establishment (§4.4.4) | MUST | 4.4.4 | **positive:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L423). **negative:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L425) |
| `RFC2661-4.4.4-4` | Bits in the Value field of this AVP MUST only be set by the LNS for an OCRQ if it was set in the Framing Capabilities AVP received from the LAC during control connection establishment (§4.4.4) | MUST | 4.4.4 | **positive:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L427). **negative:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L429) |
| `RFC2661-4.4.4-5` | The Sequencing Required AVP, Attribute Type 39, indicates to the LNS that Sequence Numbers MUST always be present on the data channel (§4.4.4) | MUST | 4.4.4 | **positive:** `unit/verify` [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L99). **negative:** `unit/verify` [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L100) |
| `RFC2661-4.4.5-1` | This AVP MUST be present if proxy authentication is to be utilized (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L118). **negative:** no negative test. **{single-polarity}:** a LAC sender obligation: iccn_proxy.go writeICCNProxyCHAP and writeICCNProxyPAP write AVP 29 on every realm call that sends proxy authentication; the LNS half (consuming the AVP) is plan/post-release/features/spec-l2tp-proxy-authentication.md |
| `RFC2661-4.4.5-2` | This AVP MUST be present in messages containing a Proxy Authen Type AVP with an Authen Type of 1, 2, 3 or 5 (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L119). **negative:** no negative test. **{single-polarity}:** a LAC sender obligation: writeICCNProxyCHAP and writeICCNProxyPAP write AVP 30 beside every AVP 29; the LNS half (consuming the AVP) is plan/post-release/features/spec-l2tp-proxy-authentication.md |
| `RFC2661-4.4.5-3` | This AVP MUST be present for Proxy Authen Types 2 and 5 (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L120). **negative:** no negative test. **{single-polarity}:** a LAC sender obligation: writeICCNProxyCHAP writes AVP 31 for type 2, and Ze never sends type 5; the LNS half (consuming the AVP) is plan/post-release/features/spec-l2tp-proxy-authentication.md |
| `RFC2661-4.4.5-4` | ID is a 2 octet unsigned integer, the most significant octet MUST be 0 (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L121). **negative:** no negative test. **{single-polarity}:** a sender obligation: avp_compound.go writeAVPProxyAuthenID writes the high octet 0, now called from writeICCNProxyCHAP and writeICCNProxyPAP; the LNS half (consuming the AVP) is plan/post-release/features/spec-l2tp-proxy-authentication.md |
| `RFC2661-4.4.5-5` | The Proxy Authen ID AVP MUST be present for Proxy authen types 2, 3 and 5 (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L122). **negative:** no negative test. **{single-polarity}:** a LAC sender obligation: writeICCNProxyCHAP (type 2) and writeICCNProxyPAP (type 3) write AVP 32; the LNS half (consuming the AVP) is plan/post-release/features/spec-l2tp-proxy-authentication.md |
| `RFC2661-4.4.5-6` | This AVP MUST be present for Proxy authen types 1, 2, 3 and 5 (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L123). **negative:** no negative test. **{single-polarity}:** a LAC sender obligation: writeICCNProxyCHAP writes AVP 33 in clear, writeICCNProxyPAP writes it hidden; Ze never sends type 1; the LNS half (consuming the AVP) is plan/post-release/features/spec-l2tp-proxy-authentication.md |
| `RFC2661-4.4.5-7` | The M-bit for this AVP MUST be set to 0. (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L124). **negative:** no negative test. **{single-polarity}:** a sender obligation stated for each of AVPs 26 to 33: iccn_proxy.go writeICCNProxyAVPs writes every one with M=0; the RFC states no receiver refusal of an optional AVP received with M=1 |
| `RFC2661-4.4.6-1` | Reserved - Not used, MUST be 0 CRC Errors - Number of PPP frames received with CRC errors since call was established Framing Errors - Number of improperly framed PPP packets received Hardware Overruns - Number of receive buffer over-runs since call was established Buffer Overruns - Number of buffer over-runs detected since call was established Time-out Errors - Number of time-outs since call was established Alignment Errors - Number of alignment errors since call was established (§4.4.6) | MUST | 4.4.6 | **positive:** `unit/verify` [`TestRFC2661CallErrorsReservedZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L466). **negative:** no negative test. **{single-polarity}:** a sender obligation on avp_compound.go::writeAVPCallErrors; the RFC states no receiver refusal of a non-zero reserved field and readCallErrors ignores it |
| `RFC2661-5.0-1` | The Tunnel and corresponding Control Connection MUST be established before an incoming or outgoing call is initiated (§5.0) | MUST | 5.0 | **positive:** `unit/verify` [`TestRFC2661CallNeedsEstablishedTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L489). **negative:** `unit/verify` [`TestRFC2661CallNeedsEstablishedTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L491) |
| `RFC2661-5.0-2` | An L2TP Session MUST be established before L2TP can begin to tunnel PPP frames (§5.0) | MUST | 5.0 | **positive:** `unit/verify` [`TestKernelSessionRequestedOnlyOnceEstablished`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L71). **negative:** `unit/verify` [`TestKernelSessionRequestedOnlyOnceEstablished`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L72) |
| `RFC2661-5.1.1-1` | If a Challenge AVP is received in an SCCRQ or SCCRP, a Challenge Response AVP MUST be sent in the following SCCRP or SCCCN, respectively (§5.1.1) | MUST | 5.1.1 | **positive:** `unit/verify` [`TestRFC2661InitiatorAnswersChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L263). **negative:** `unit/verify` [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L319) |
| `RFC2661-5.1.1-2` | If the expected response and response received from a peer does not match, establishment of the tunnel MUST be disallowed (§5.1.1) | MUST | 5.1.1 | **positive:** `unit/verify` [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L311). **negative:** `unit/verify` [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L313) |
| `RFC2661-5.1.1-3` | To participate in tunnel authentication, a single shared secret MUST exist between the LAC and LNS (§5.1.1) | MUST | 5.1.1 | **positive:** `unit/verify` [`TestRFC2661InitiatorAnswersChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L265). **negative:** `unit/verify` [`TestRFC2661InitiatorWithoutSecretRefusesChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L282) |
| `RFC2661-5.3-1` | For the cases where a Session ID has not yet been assigned by the peer (i.e., during establishment of a new session or tunnel), the Session ID field MUST be sent as 0, and the Assigned Session ID AVP within the message MUST be used to identify the session (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC2661HeaderSessionIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L360). **negative:** `unit/verify` [`TestRFC2661HeaderSessionIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L393) |
| `RFC2661-5.3-2` | Similarly, for cases where the Tunnel ID has not yet been assigned from the peer, the Tunnel ID MUST be sent as 0 and Assigned Tunnel ID AVP used to identify the tunnel (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC2661HeaderTunnelIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L180). **negative:** `unit/verify` [`TestRFC2661HeaderTunnelIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L209) |
| `RFC2661-5.4-1` | If this AVP is present during session setup, sequence numbers MUST be present at all times (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L101). **negative:** `unit/verify` [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L102) |
| `RFC2661-5.4-2` | Thus, if the LAC receives a data message without sequence numbers present, it MUST stop sending sequence numbers in future data messages (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L138). **negative:** `unit/verify` [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L139) |
| `RFC2661-5.4-3` | If the LAC receives a data message with sequence numbers present, it MUST begin sending sequence numbers in future outgoing data messages (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L140). **negative:** `unit/verify` [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L141) |
| `RFC2661-5.7-1` | The receiver of a StopCCN MUST send a ZLB ACK to acknowledge receipt of the message and maintain enough control connection state to properly accept StopCCN retransmissions over at least a full retransmission cycle (in case the ZLB ACK is lost) (§5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestRFC2661StopCCNAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L515). **negative:** `unit/verify` [`TestRFC2661StopCCNAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L519) |
| `RFC2661-5.8-10` | A peer MUST NOT withhold acknowledgment of messages as a technique for flow controlling control messages (§5.8) | MUST NOT | 5.8 | **positive:** `unit/verify` [`TestRFC2661AckNotWithheldUnderFlowControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L599). **negative:** `unit/verify` [`TestRFC2661AckNotWithheldUnderFlowControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L602) |
| `RFC2661-6.0-1` | Any "reserved" or "empty" fields MUST be sent as 0 values to allow for protocol extensibility (§6.0) | MUST | 6.0 | **positive:** no positive test. **negative:** no negative test. **{rollup}:** RFC2661-x-1, RFC2661-4.1-1, RFC2661-4.4.6-1; the sentence restates the reserved-field sender obligations those rows carry and asserts nothing of its own. **derived:** met |
| `RFC2661-6.3-1` | The following AVP MUST be present in the SCCCN: (§6.3) | MUST | 6.3 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L288). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L379) |
| `RFC2661-6.4-1` | The following AVPs MUST be present in the StopCCN: (§6.4) | MUST | 6.4 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L290). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L382) |
| `RFC2661-6.5-1` | A peer MUST NOT expect HELLO messages at any time or interval (§6.5) | MUST NOT | 6.5 | **positive:** `unit/verify` [`TestDeadPeerZLBAckKeepsTunnelUp`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_test.go#L1296). **negative:** no negative test. **{single-polarity}:** the violation would be a teardown keyed on the absence of a peer HELLO, and reactor.go::handleTick keys teardown on lastLiveness alone, so no timer exists to drive |
| `RFC2661-6.5-2` | The Session ID in a HELLO message MUST be 0 (§6.5) | MUST | 6.5 | **positive:** `unit/verify` [`TestRFC2661HelloShape`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L496). **negative:** no negative test. **{single-polarity}:** a sender obligation on tunnel_fsm.go::handleHelloTimer; the RFC states no receiver refusal of a HELLO whose Session ID is not 0 |
| `RFC2661-6.5-3` | The Following AVP MUST be present in the HELLO message: (§6.5) | MUST | 6.5 | **positive:** `unit/verify` [`TestRFC2661HelloShape`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L498). **negative:** no negative test. **{single-polarity}:** a HELLO without a Message Type AVP is a malformed control message handled generically (tunnel_fsm.go::handleMessage), so no HELLO-specific negative exists |
| `RFC2661-6.6-1` | The following AVPs MUST be present in the ICRQ: (§6.6) | MUST | 6.6 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L292). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L387) |
| `RFC2661-6.7-1` | The following AVPs MUST be present in the ICRP: (§6.7) | MUST | 6.7 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L294). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L391) |
| `RFC2661-6.8-1` | The following AVPs MUST be present in the ICCN: (§6.8) | MUST | 6.8 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L296). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L394) |
| `RFC2661-6.9-1` | An LNS MUST have received a Bearer Capabilities AVP during tunnel establishment from an LAC in order to request an outgoing call to that LAC (§6.9) | MUST | 6.9 | **positive:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L419). **negative:** `unit/verify` [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L421) |
| `RFC2661-6.9-2` | The following AVPs MUST be present in the OCRQ: (§6.9) | MUST | 6.9 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L298). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L398) |
| `RFC2661-6.10-1` | The following AVPs MUST be present in the OCRP: (§6.10) | MUST | 6.10 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L300). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L401) |
| `RFC2661-6.11-1` | The following AVPs MUST be present in the OCCN: (§6.11) | MUST | 6.11 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L407). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L404) |
| `RFC2661-6.12-2` | The following AVPs MUST be present in the CDN: (§6.12) | MUST | 6.12 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L302). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L409) |
| `RFC2661-6.13-1` | The following AVPs MUST be present in the WEN: (§6.13) | MUST | 6.13 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L416). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L414) |
| `RFC2661-6.14-1` | These options can change at any time during the life of the call, thus the LAC MUST be able to update its internal call information and behavior on an active PPP session (§6.14) | MUST | 6.14 | **positive:** `unit/verify` [`TestRFC2661SLIUpdatesACCM`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L766). **negative:** `unit/verify` [`TestRFC2661SLIUpdatesACCM`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L768) |
| `RFC2661-6.14-2` | The following AVPs MUST be present in the SLI: (§6.14) | MUST | 6.14 | **positive:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L420). **negative:** `unit/verify` [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L418) |
| `RFC2661-7.1-1` | Receipt of an invalid or unrecoverable malformed control message should be logged appropriately and the control connection cleared to ensure recovery to a known state. (§7.1) | SHOULD | 7.1 | **positive:** `unit/verify` [`TestRFC2661InvalidOrMalformedMessageClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L470). **positive:** `unit/verify` [`TestRFC2661OutOfOrderSCCCNClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_scccn_wrong_order_test.go#L27). **positive:** `unit/verify` [`TestRFC2661OutOfOrderSCCRQOrSCCRPClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_sccrq_sccrp_wrong_order_test.go#L53). **positive:** `unit/verify` [`TestRFC2661StraySCCRPInIdleSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_sccrq_sccrp_wrong_order_test.go#L137). **negative:** `unit/verify` [`TestRFC2661InSequenceSCCRQAndSCCRPKeepControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_sccrq_sccrp_wrong_order_test.go#L90). **negative:** `unit/verify` [`TestRFC2661InvalidOrMalformedMessageClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L475). **negative:** `unit/verify` [`TestRFC2661OutOfOrderSCCCNClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_scccn_wrong_order_test.go#L31) |
| `RFC2661-7.2.1-1` | If the version is earlier and not supported, a StopCCN MUST be sent to the peer and the originator cleans up and terminates the tunnel (§7.2.1) | MUST | 7.2.1 | **positive:** `unit/verify` [`TestSCCRQAtAnUnsupportedProtocolVersionIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_protocol_version_test.go#L37). **negative:** `unit/verify` [`TestSCCRQAtTheSupportedProtocolVersionEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_protocol_version_test.go#L93) |
| `RFC2661-7.2.1-2` | In the event of a local termination, the originator MUST send a Stop-Control-Connection-Notification and clean up the tunnel (§7.2.1) | MUST | 7.2.1 | **positive:** `unit/verify` [`TestRFC2661LocalTerminationSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L536). **negative:** `unit/verify` [`TestRFC2661LocalTerminationSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L539) |
| `RFC2661-7.2.1-3` | If the originator receives a Stop-Control-Connection-Notification it MUST also clean up the tunnel (§7.2.1) | MUST | 7.2.1 | **positive:** `unit/verify` [`TestRFC2661OriginatorCleansUpOnStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L573). **negative:** `unit/verify` [`TestRFC2661OriginatorCleansUpOnStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L575) |
| `RFC2661-7.5-1` | The LAC MUST respond to the Outgoing-Call-Request message with an Outgoing-Call-Reply message once the LAC determines that the proper facilities exist to place the call and the call is administratively authorized (§7.5) | MUST | 7.5 | **positive:** `unit/verify` [`TestRFC2661OCRQAnsweredWithOCRP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L795). **negative:** `unit/verify` [`TestRFC2661OCRQAnsweredWithOCRP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L798) |
| `RFC2661-7.5.1-1` | established If a Call-Disconnect-Notify is received by the LAC, the telco call MUST be released via appropriate mechanisms and the session cleaned up (§7.5.1) | MUST | 7.5.1 | **positive:** `unit/verify` [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L706). **negative:** `unit/verify` [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L709) |
| `RFC2661-7.5.1-2` | If the call is disconnected by the client or the called interface, a Call-Disconnect-Notify message MUST be sent to the LNS (§7.5.1) | MUST | 7.5.1 | **positive:** `unit/verify` [`TestRFC2661LACSendsCDNOnDisconnect`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L742). **negative:** no negative test. **{single-polarity}:** session_fsm.go::teardownSession takes the session pointer and emits the CDN; there is no violating input to refuse at the tunnel level |
| `RFC2661-8.1-1` | Once the source and destination ports and addresses are established, they MUST remain static for the life of the tunnel (§8.1) | MUST | 8.1 | **positive:** `unit/verify` [`TestRFC2661LocalTerminationSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L541). **negative:** no negative test. **{single-polarity}:** tunnel.go::newTunnel fixes the peer's address, tunnel.go::isPeerAddress drops a control message from any other, and every sendRequest names it; tunnel.go::followPeer tolerates a peer whose UDP port moves (a NAT rebind), on its next message in sequence only, because the RFC states no receiver refusal of a peer that moves |
| `RFC2661-8.1-2` | The default for any L2TP implementation is that UDP checksums MUST be enabled for both control and data messages (§8.1) | MUST | 8.1 | **positive:** `unit/verify` [`TestControlSocketKeepsUDPChecksums`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L167). **negative:** no negative test. **{single-polarity}:** Ze never sets SO_NO_CHECK on the socket listener.go::newUDPListener opens, so the only assertable state is the checksum-enabled default it reads back |
| `RFC2661-8.1-3` | An L2TP implementation running on a system which does not support L2F MUST silently discard all L2F packets (§8.1) | MUST | 8.1 | **positive:** `unit/verify` [`TestRFC2661UnknownVersionRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L100). **negative:** `unit/verify` [`TestRFC2661KnownVersionAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L116) |
| `RFC2661-8.2-1` | When operating in IP environments, L2TP MUST offer the UDP encapsulation described in 8.1 as its default configuration for IP operation (§8.2) | MUST | 8.2 | **positive:** `unit/verify` [`TestRFC2661UDPEncapsulationOffered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L829). **negative:** no negative test. **{single-polarity}:** UDP is the only transport listener.go::newUDPListener offers, so there is nothing to refuse |
| `RFC2661-9.5-2` | If the LNS chooses to implement proxy authentication, it MUST be able to be configured off, requiring a new round a PPP authentication initiated by the LNS (which may or may not include a new round of LCP negotiation) (§9.5) | MUST | 9.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no LNS proxy authentication exists to configure off; plan/spec-l2tp-proxy-authentication.md |
| `RFC2661-5.8-8` | If no peer response is detected after several retransmissions, (a recommended default is 5, but SHOULD be configurable) (§5.8) | SHOULD | 5.8 | **positive:** `unit/verify` [`TestRFC2661ConfiguredMaxRetransmitClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L78). **negative:** `unit/verify` [`TestRFC2661ConfiguredMaxRetransmitClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L81) |
| `RFC2661-x-2` | When retransmitting control messages, a slow start and congestion avoidance window adjustment procedure SHOULD be utilized. The recommended procedure for this is described in Appendix A. (§5.8) | SHOULD | 5.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC2661-15-1` | Keepalives for the tunnel MAY be implemented by sending a HELLO if a period of time (a recommended default is 60 seconds, but SHOULD be configurable) has passed without receiving any message (data or control) from the peer. (§6.5) | SHOULD | 6.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC2661-4.2-1` | L2TP incorporates a simple, optional, CHAP-like [RFC1994] tunnel authentication system during control connection establishment. If an LAC or LNS wishes to authenticate the identity of the peer it is contacting or being contacted by, a Challenge AVP is included in the SCCRQ or SCCRP message. (§5.1.1) | MAY | 5.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2661-4.3-2` | The same random vector may be used for more than one hidden AVP in the same message. (§4.3) | MAY | 4.3 | **positive:** `unit/verify` [`TestHiddenAVPsRevealedOnICRQ`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_hidden_avp_receive_test.go#L107). **negative:** no negative test. **{single-polarity}:** a MAY that permits a sender to hide several AVPs under one Random Vector, so the one observable is that Ze, receiving such a message, reveals every one of them (rfc2661_hidden_avp_receive_test.go TestHiddenAVPsRevealedOnICRQ); a negative would assert that some message does not share a vector, which is the sender's choice and no input Ze refuses |
| `RFC2661-5.8-9` | Messages arriving out of order may be queued for in-order delivery when the missing messages are received, or they may be discarded requiring a retransmission by the peer. (§5.8) | MAY | 5.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC2661-9.5-1` | The Following AVPs MAY be present in the SCCRQ: Bearer Capabilities Receive Window Size Challenge Tie Breaker Firmware Revision Vendor Name (§6.1) | MAY | 6.1 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC2661-4.2-2`](#rfc2661-4.2-2) Use of the M-bit with new AVPs (those not defined in this document) MUST provide the ability to configure the associated feature off, such that the AVP is either not sent, or sent with the M-bit not set (§4.2) | {gap}, no test | Ze defines no AVP outside this document, so no feature exists to configure off; plan/spec-l2tp-new-avp-definitions.md |
| [`RFC2661-6.0-1`](#rfc2661-6.0-1) Any "reserved" or "empty" fields MUST be sent as 0 values to allow for protocol extensibility (§6.0) | no test | no test carries this requirement id; annotated {rollup}: RFC2661-x-1, RFC2661-4.1-1, RFC2661-4.4.6-1; the sentence restates the reserved-field sender obligations those rows carry and asserts nothing of its own |
| [`RFC2661-9.5-2`](#rfc2661-9.5-2) If the LNS chooses to implement proxy authentication, it MUST be able to be configured off, requiring a new round a PPP authentication initiated by the LNS (which may or may not include a new round of LCP negotiation) (§9.5) | {gap}, no test | no LNS proxy authentication exists to configure off; plan/spec-l2tp-proxy-authentication.md |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC2661-x-1`](#rfc2661-x-1)

All reserved bits MUST be set to 0 on outgoing messages and ignored on incoming messages. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged at HEAD after test/l2tp/rfc2661-emitted-control-shape.ci moved expect=stderr:contains=tunnel now established up to the background ze daemon command (fixing command scoping without altering the foreground fixture assertions). Re-read RFC 2661 Section 3.1: 'All reserved bits MUST be set to 0 on outgoing messages and ignored on incoming messages.' Positive TestWriteControlHeader and TestRFC2661ReservedHeaderBitsSentZero verify every reserved bit (mask 0x34F0) is 0 in WriteControlHeader and all 16 flag combinations of WriteDataHeader; the .ci fixture independently verifies bits 8-11 zero on a live UDP SCCRP. Negative TestRFC2661ReservedHeaderBitsIgnoredOnReceive sets all reserved bits on control and data headers and asserts ParseMessageHeader returns the identical struct with no error. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661ReservedHeaderBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L58) | unit/verify | mutant, verified |
| positive | [`TestWriteControlHeader`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_header_test.go#L230) | unit/verify | mutant, verified |
| positive | [`TestRFC2661ReservedHeaderBitsSentZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L26) | unit/verify | mutant, verified |
| positive | [`rfc2661-emitted-control-shape.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-emitted-control-shape.ci#L27) | functional/verify | mutant, verified |

### [`RFC2661-4.1-1`](#rfc2661-4.1-1)

Reserved bits MUST be set to 0. An AVP received with a reserved bit set to 1 MUST be treated as an unrecognized AVP. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged at HEAD after test/l2tp/rfc2661-emitted-control-shape.ci moved expect=stderr:contains=tunnel now established up to the background ze daemon command (foreground fixture assertions unchanged). Re-read RFC 2661 Section 4.1: 'Reserved bits MUST be set to 0. An AVP received with a reserved bit set to 1 MUST be treated as an unrecognized AVP.' Send clause: TestAVPCatalogRoundTrip checks FlagReserved clear across catalog AVP writers (all via WriteAVPHeader, which never sets bits 0x3C00), and the .ci fixture independently asserts bits 2-5 clear on every AVP of a live UDP SCCRP. Receive clause: TestAVPIteratorReservedBits verifies AVPIterator.Next flags FlagReserved|FlagUnrecognized; TestRFC2661ReservedAVPBitTreatedAsUnrecognized (ICRQ: M=0 ignored, M=1 one CDN and no session) and TestUnrecognizedMandatoryAVPInHelloClearsTunnel (HELLO: M=1 StopCCN and tunnel closed, M=0 ignored) prove full M-bit handling. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAVPIteratorReservedBits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_avp_test.go#L107) | unit/verify | mutant, verified |
| negative | [`TestRFC2661ReservedAVPBitTreatedAsUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L100) | unit/verify | mutant, verified |
| positive | [`TestAVPCatalogRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_avp_test.go#L180) | unit/verify | mutant, verified |
| positive | [`TestUnrecognizedMandatoryAVPInHelloClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L114) | unit/verify | mutant, verified |
| positive | [`rfc2661-emitted-control-shape.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-emitted-control-shape.ci#L29) | functional/verify | mutant, verified |

### [`RFC2661-4.1-2`](#rfc2661-4.1-2)

The Message Type AVP MUST be the first AVP in a message, immediately following the control message header (defined in section 3.1). (§4.4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 2661 Section 4.4.1 ("The Message Type AVP MUST be the first AVP in a message, immediately following the control message header (defined in section 3.1)."). Positive TestRFC2661EveryEmittedMessageOpensWithMessageType checks all 11 control body writers (plus HELLO), TestWriteICRPBody checks ICRP, and test/l2tp/rfc2661-emitted-control-shape.ci verifies offset 12 on a live UDP SCCRP via an external parser. Strengthened negative TestReactor_MalformedSCCRQCreatesNoTunnel now includes AVPProtocolVersion and AVPFramingCapabilities alongside HostName, MessageType (second), and AssignedTunnelID, isolating the Message-Type-first check in tunnel_fsm.go::parseSCCRQ from missing-AVP errors and failing when that check is weakened. All four covers carry verified mutant records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReactor_MalformedSCCRQCreatesNoTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_test.go#L256) | unit/verify | mutant, verified |
| positive | [`TestRFC2661EveryEmittedMessageOpensWithMessageType`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L177) | unit/verify | mutant, verified |
| positive | [`TestWriteICRPBody`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L975) | unit/verify | mutant, verified |
| positive | [`rfc2661-emitted-control-shape.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-emitted-control-shape.ci#L24) | functional/verify | mutant, verified |

### [`RFC2661-4.1-3`](#rfc2661-4.1-3)

If the M bit is set on an unrecognized AVP within a message associated with a particular session, the session associated with this message MUST be terminated. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (cont 8, D-8 fix). Scope checked against RFC 2661 section 4.1: a message associated with a particular session ends that session, the tunnel only for tunnel-scoped messages (4.1-4). Producer: parseSingleAVPMessage wraps errUnrecognizedMandatoryAVP for IETF and vendor M=1; handleWEN/handleSLI tear down that session with CDN (quote above each). + TestRFC2661UnrecognizedMandatoryAVPInWENOrSLITerminatesSession (WEN, SLI x IETF 200 / vendor 9999: exactly one CDN, session gone; failing-first observed before the fix), + TestRFC2661UnrecognizedMandatoryAVPInEverySessionParserTerminatesSession (OCRQ, ICRP, OCRP, ICCN, OCCN x IETF/vendor: one CDN, 0 sessions), + TestSession_UnknownMandatoryAVP now asserts MsgCDN and 0 sessions (earlier overstatement fixed), + TestUnrecognizedMandatoryIETFAVPInICRQTerminatesSession. - TestRFC2661UnrecognizedMandatoryAVPInWENOrSLIEndsOnlyThatSession: two sessions, M=1 gives one CDN never StopCCN, tunnel established and the sibling session kept (the over-reaction polarity), M=0 sends nothing. Every tagged unit has an observed-red record. CDN not tabled: a received CDN ends the session whatever it carries. Residual supplementary positive at session_fsm_test.go (well-formed ICRQ accepted) has no record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSession_UnknownMandatoryAVP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L576) | unit/verify | mutant, verified |
| negative | [`TestRFC2661UnrecognizedMandatoryAVPInWENOrSLIEndsOnlyThatSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_session_messages_test.go#L177) | unit/verify | mutant, verified |
| negative | [`TestUnrecognizedMandatoryIETFAVPInICRQTerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L40) | unit/verify | mutant, verified |
| positive | [`TestSession_IncomingLNS_ICRQ`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L126) | unit/verify | mutant, verified |
| positive | [`TestSession_UnknownMandatoryAVP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L578) | unit/verify | mutant, verified |
| positive | [`TestRFC2661UnrecognizedMandatoryAVPInEverySessionParserTerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_session_messages_test.go#L123) | unit/verify | mutant, verified |
| positive | [`TestRFC2661UnrecognizedMandatoryAVPInWENOrSLITerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_session_messages_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestUnrecognizedMandatoryIETFAVPInICRQTerminatesSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L36) | unit/verify | mutant, verified |

### [`RFC2661-4.1-4`](#rfc2661-4.1-4)

If the M bit is set on an unrecognized AVP within a message associated with the overall tunnel, the entire tunnel (and all sessions within) MUST be terminated. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestUnrecognizedMandatoryAVPInHelloClearsTunnel drives handleMessage with a HELLO on an established tunnel holding one session, for a vendor AVP, an undefined IETF type and a reserved-bit AVP: M=1 sends one StopCCN, clears the session and closes the tunnel; M=0 sends nothing and keeps both. This closes the '(and all sessions within)' clause the earlier verdict found missing. TestTunnelSCCCNUnknownMandatoryAVP_StopCCN keeps the SCCCN case; TestTunnelInitiatorHandshake is the clean-exchange positive. Producer checked: parseHello/handleHello (Error Code 8), parseSCCCN/parseStopCCN/parseSCCRP branch on FlagUnrecognized, handleStopCCN now closes on a malformed StopCCN.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTunnelSCCCNUnknownMandatoryAVP_StopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L267) | unit/verify | mutant, verified |
| negative | [`TestUnrecognizedMandatoryAVPInHelloClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L111) | unit/verify | mutant, verified |
| positive | [`TestTunnelInitiatorHandshake`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L146) | unit/verify | mutant, verified |
| positive | [`TestUnrecognizedMandatoryAVPInHelloClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_unrecognized_mandatory_avp_test.go#L106) | unit/verify | mutant, verified |

### [`RFC2661-5.8-1`](#rfc2661-5.8-1)

Each subsequent retransmission of a message MUST employ an exponential backoff interval. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 2661 Section 5.8 ("Each subsequent retransmission of a message MUST employ an exponential backoff interval."). Both positive units (TestRFC2661RetransmitBackoffDoubles and strengthened TestTickBackoffSchedule) now tick 1ns before each doubled deadline as well as at the deadline (1s, 2s, 4s up to cap), so a constant 1s retransmit interval fires early and fails as verified by the updated e.rtimeout *= 1 mutant on reliable.go::Tick. Single-polarity marker remains valid.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661RetransmitBackoffDoubles`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L516) | unit/verify | mutant, verified |
| positive | [`TestTickBackoffSchedule`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L374) | unit/verify | mutant, verified |

### [`RFC2661-5.8-2`](#rfc2661-5.8-2)

This cap MUST be no less than 8 seconds per retransmission. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden = a backoff cap under 8 s. reliable_seq_test.go::TestBackoffCapAtLeast8Seconds asserts DefaultRTimeoutCap>=8s and that newTunnel (the reactor's construction path) yields engine rtimeoutCap>=8s; lowering the constant or the default wiring goes red. Row carries single-polarity.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestBackoffCapAtLeast8Seconds`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_seq_test.go#L94) | unit/verify | mutant, verified |

### [`RFC2661-5.8-3`](#rfc2661-5.8-3)

If no peer response is detected after several retransmissions, (a recommended default is 5, but SHOULD be configurable), the tunnel and all sessions within MUST be cleared. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC2661RetransmitExhaustionClearsTunnel drives reactor.handleTick with dead-peer detection off, an unanswered HELLO and one established session: after each of the DefaultMaxRetransmit retransmissions the tunnel stays established with its session, and the tick past the budget leaves the tunnel closed with zero sessions (StopCCN logged). TestTickMaxAttempts proves the engine signal on both sides. The 5.8-3 tag on TestPeerTeardownWithdrawsSubscriberRoute, whose body asserted only OnSessionDown, is gone. Configurability is judged under RFC2661-5.8-8.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTickMaxAttempts`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L421) | unit/verify | mutant, verified |
| negative | [`TestRFC2661RetransmitExhaustionClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L21) | unit/verify | mutant, verified |
| positive | [`TestTickMaxAttempts`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L418) | unit/verify | mutant, verified |
| positive | [`TestRFC2661RetransmitExhaustionClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L17) | unit/verify | mutant, verified |

### [`RFC2661-5.8-4`](#rfc2661-5.8-4)

The retransmitted message contains the same Ns value, but the Nr value MUST be updated with the sequence number of the next expected message. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden = a retransmit carrying the stale Nr, or a new Ns. reliable_test.go::TestTickRetransmit asserts retransmit Nr==1 (updated) and Ns==0 (unchanged); either violation goes red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTickRetransmit`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L342) | unit/verify | not verified |
| positive | [`TestTickRetransmit`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L339) | unit/verify | mutant, verified |

### [`RFC2661-5.8-5`](#rfc2661-5.8-5)

Such a message would be considered a duplicate of a message already received and ignored from processing. However, in order to ensure that all messages are acknowledged properly (particularly in the case of a lost ZLB ACK message), receipt of duplicate messages MUST be acknowledged by the reliable transport. This acknowledgement may either piggybacked on a message in queue, or explicitly via a ZLB ACK. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden = a duplicate reprocessed, or a duplicate not acknowledged. reliable_test.go::TestOnReceiveDuplicate asserts Class==ClassDuplicate, Delivered empty (ignored from processing) and NeedsZLB true after the piggyback cleared it (MUST be acknowledged). The piggyback/ZLB alternative is permissive.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOnReceiveDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L148) | unit/verify | not verified |
| positive | [`TestOnReceiveDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L146) | unit/verify | mutant, verified |

### [`RFC2661-5.8-6`](#rfc2661-5.8-6)

An implementation may support a receive window of only 1 (i.e., by sending out a Receive Window Size AVP with a value of 1), but MUST accept a window of up to 4 from its peer (e.g. have the ability to send 4 messages before backing off). (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC2661PeerWindowOfFourAccepted goes through newWindow (and so clampPeerRWS) with peer RWS 4: available(0)==4 and available(3)==1 go red on any clamp below 4; available(4)==0 proves the 'before backing off' half of the sentence's parenthetical. The old negative on TestWindowPeerRWSZero proves the neighbouring RWS=0 rule and is not counted.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661PeerWindowOfFourAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L547) | unit/verify | mutant, verified |
| negative | [`TestWindowPeerRWSZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_window_test.go#L112) | unit/verify | mutant, verified |
| positive | [`TestRFC2661PeerWindowOfFourAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L544) | unit/verify | mutant, verified |
| positive | [`TestWindowAvailable`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_window_test.go#L183) | unit/verify | mutant, verified |

### [`RFC2661-5.8-7`](#rfc2661-5.8-7)

When a tunnel is being shut down for reasons other than loss of connectivity, the state and reliable delivery mechanisms MUST be maintained and operated for the full retransmission interval after the final message exchange has occurred. (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC2661ClosedTunnelKeptForRetransmissionInterval drives the reactor's reapExpiredLocked on a StopCCN-closed tunnel built with the reactor's ReliableConfig: kept at 31s-1ns, reaped at 31s. TestPostTeardownAckRetention proves the engine still acknowledges a retransmitted StopCCN during retention, so both 'maintained' and 'operated' are asserted.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661ClosedTunnelKeptForRetransmissionInterval`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L572) | unit/verify | mutant, verified |
| negative | [`TestPostTeardownAckRetention`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_integration_test.go#L195) | unit/verify | mutant, verified |
| negative | [`TestExpired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L567) | unit/verify | mutant, verified |
| positive | [`TestRFC2661ClosedTunnelKeptForRetransmissionInterval`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L568) | unit/verify | mutant, verified |
| positive | [`TestPostTeardownAckRetention`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_integration_test.go#L191) | unit/verify | mutant, verified |
| positive | [`TestExpired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reliable_test.go#L564) | unit/verify | mutant, verified |

### [`RFC2661-4.3-1`](#rfc2661-4.3-1)

If the H bit is set in any AVP(s) in a given control message, a Random Vector AVP must also be present in the message and MUST precede the first AVP having an H bit of 1. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestHiddenAVPNotRevealedRefusesICRQ`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_hidden_avp_receive_test.go#L163) | unit/verify | mutant, verified |
| positive | [`TestWriteICCNBodyHiddenAVP33`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L198) | unit/verify | mutant, verified |

### [`RFC2661-6.1-1`](#rfc2661-6.1-1)

The following AVPs MUST be present in the SCCRQ: Message Type AVP Protocol Version Host Name Framing Capabilities Assigned Tunnel ID (§6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sender: TestRFC2661SCCRQCarriesSection61AVPs asserts all five AVPs in writeSCCRQBody with and without the optional AVPs. Receiver: one case per missing AVP answered with StopCCN and no tunnel (unit and .ci), positive with every AVP. The §7.1 clearing now rows as RFC2661-7.1-1.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSCCRQMissingMandatoryAVPIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_mandatory_avp_test.go#L45) | unit/verify | mutant, verified |
| negative | [`TestSCCRQWithShortFramingCapabilitiesIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_mandatory_avp_test.go#L149) | unit/verify | mutant, verified |
| negative | [`rfc2661-sccrq-mandatory-avp.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-mandatory-avp.ci#L24) | functional/verify | revert, verified |
| positive | [`TestRFC2661SCCRQCarriesSection61AVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L239) | unit/verify | mutant, verified |
| positive | [`TestSCCRQWithEveryMandatoryAVPEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_mandatory_avp_test.go#L108) | unit/verify | mutant, verified |
| positive | [`rfc2661-sccrq-mandatory-avp.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-mandatory-avp.ci#L28) | functional/verify | revert, verified |

### [`RFC2661-6.2-1`](#rfc2661-6.2-1)

The following AVPs MUST be present in the SCCRP: Message Type Protocol Version Framing Capabilities Host Name Assigned Tunnel ID (§6.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Sender: TestRFC2661SCCRPCarriesSection62AVPs asserts all five AVPs in writeSCCRPBody with and without Challenge/Response. Receiver: TestSCCRPMissingMandatoryAVPTearsTheTunnelDown covers four members, TestRFC2661SCCRPWithoutMessageTypeRefused the fifth with a paired accept. Correction accepted: the state-table 'not acceptable' transition has no sentence.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661SCCRPWithoutMessageTypeRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L269) | unit/verify | mutant, verified |
| negative | [`TestSCCRPMissingMandatoryAVPTearsTheTunnelDown`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_sccrp_mandatory_avp_test.go#L58) | unit/verify | mutant, verified |
| positive | [`TestRFC2661SCCRPCarriesSection62AVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L254) | unit/verify | mutant, verified |
| positive | [`TestSCCRPWithEveryMandatoryAVPEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_sccrp_mandatory_avp_test.go#L108) | unit/verify | mutant, verified |

### [`RFC2661-10-1`](#rfc2661-10-1)

The Call-Disconnect-Notify (CDN) message is an L2TP control message sent by either the LAC or LNS to request disconnection of a specific call within the tunnel. Its purpose is to inform the peer of the disconnection and the reason why the disconnection occurred. The peer MUST clean up any resources, and does not send back any indication of success or failure for such cleanup. (§6.12)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Cleanup: TestRFC2661CDNCleansUpAndSendsNothing (session removed, one session-down, one kernel teardown for the established case only) and TestRFC2661CDNCleansUpSilently (tags merged from retired 6.12-1). 'does not send back any indication': the send-queue assertion now closes the cwnd-1 confound the earlier verdict named, and TestRFC2661CDNCleansUpSilently asserts nothing but a ZLB goes back. Negative TestSession_CDN_UnknownSessionDropped accepted as the 'specific call' scope.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSession_CDN_UnknownSessionDropped`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L383) | unit/verify | mutant, verified |
| negative | [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L704) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CDNCleansUpAndSendsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L392) | unit/verify | mutant, verified |
| positive | [`TestSession_CDN_AnyState`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L359) | unit/verify | mutant, verified |
| positive | [`TestSession_CDN_EstablishedSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L330) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L701) | unit/verify | mutant, verified |

### [`RFC2661-9-1`](#rfc2661-9-1)

Stop-Control-Connection-Notification (StopCCN) is a control message sent by either the LAC or LNS to inform its peer that the tunnel is being shutdown and the control connection should be closed. In addition, all active sessions are implicitly cleared (without sending any explicit call control messages). (§6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 2661 Section 6.4 (StopCCN closes the control connection and implicitly clears all active sessions without sending explicit call control messages). Positive TestRFC2661StopCCNClearsSessionsSilently clears an established and a wait-connect session with zero datagrams emitted, nextSendSeq unchanged, and sendQueue unchanged even when cwnd is full; TestSession_StopCCN_CascadeSessions confirms sessions drop to zero and tunnel transitions to Closed. Strengthened negative TestStopCCNQueuesAllTeardowns now verifies a valid non-StopCCN control message (handleHello) triggers zero teardowns and preserves all 3 established sessions before StopCCN queues all 3 teardowns, isolating StopCCN as the cascade trigger.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestStopCCNQueuesAllTeardowns`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L837) | unit/verify | mutant, verified |
| positive | [`TestRFC2661StopCCNClearsSessionsSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L352) | unit/verify | mutant, verified |
| positive | [`TestSession_StopCCN_CascadeSessions`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L420) | unit/verify | mutant, verified |

### [`RFC2661-10-2`](#rfc2661-10-2)

The value of 0 for Session ID and Tunnel ID is special and MUST NOT be used as an Assigned Session ID or Assigned Tunnel ID. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 2661 Section 5.3 ("The value of 0 for Session ID and Tunnel ID is special and MUST NOT be used as an Assigned Session ID or Assigned Tunnel ID."). Local allocation: TestRFC2661LocalIDsNeverZero covers TID across 0xFFFF wrap and SID over 2^20 draws. Peer TID (SCCRQ): TestRFC2661PeerZeroTunnelIDRefused, TestSCCRQWithZeroAssignedTunnelIDIsAnswered vs TestSCCRQWithNonZeroAssignedTunnelIDEstablishes, and test/l2tp/rfc2661-sccrq-tunnel-id-zero.ci. Peer TID (SCCRP): TestTunnelInitiatorHandshake and strengthened TestParseSCCRP_Rejects, which now supplies all other Section 6.2 mandatory AVPs (ProtocolVersion, FramingCapabilities, HostName) in both noTID and zeroTID and requires "non-zero" on zeroTID, curing the earlier missing-AVP confound so tunnel_initiator.go::parseSCCRP's info.AssignedTunnelID == 0 check is directly isolated. Peer SID: TestSession_SIDBoundary_Zero vs TestSession_SIDBoundary_MaxUint16.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661PeerZeroTunnelIDRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L320) | unit/verify | mutant, verified |
| negative | [`TestSCCRQWithZeroAssignedTunnelIDIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_zero_tid_test.go#L70) | unit/verify | mutant, verified |
| negative | [`TestSession_SIDBoundary_Zero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L1091) | unit/verify | mutant, verified |
| negative | [`TestParseSCCRP_Rejects`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L109) | unit/verify | mutant, verified |
| negative | [`rfc2661-sccrq-tunnel-id-zero.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-tunnel-id-zero.ci#L21) | functional/verify | revert, verified |
| positive | [`TestRFC2661LocalIDsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L289) | unit/verify | mutant, verified |
| positive | [`TestSCCRQWithNonZeroAssignedTunnelIDEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_sccrq_zero_tid_test.go#L112) | unit/verify | mutant, verified |
| positive | [`TestSession_SIDBoundary_MaxUint16`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_fsm_test.go#L1077) | unit/verify | mutant, verified |
| positive | [`TestTunnelInitiatorHandshake`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_initiator_test.go#L149) | unit/verify | mutant, verified |
| positive | [`rfc2661-sccrq-tunnel-id-zero.ci`](https://github.com/ze-software/ze/blob/main/test/l2tp/rfc2661-sccrq-tunnel-id-zero.ci#L24) | functional/verify | revert, verified |

### [`RFC2661-3.1-1`](#rfc2661-3.1-1)

This bit MUST be set to 1 for control messages (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L19) | unit/verify | mutant, verified |

### [`RFC2661-3.1-2`](#rfc2661-3.1-2)

The S bit MUST be set to 1 for control messages (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661ControlHeaderWithoutSequenceRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L77) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L21) | unit/verify | mutant, verified |

### [`RFC2661-3.1-3`](#rfc2661-3.1-3)

The O bit MUST be set to 0 (zero) for control messages (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L23) | unit/verify | mutant, verified |

### [`RFC2661-3.1-4`](#rfc2661-3.1-4)

The P bit MUST be set to 0 for all control messages (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L25) | unit/verify | mutant, verified |

### [`RFC2661-3.1-5`](#rfc2661-3.1-5)

Ver MUST be 2, indicating the version of the L2TP data message header described in this document (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661UnknownVersionRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderFlagWord`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L27) | unit/verify | mutant, verified |

### [`RFC2661-3.1-6`](#rfc2661-3.1-6)

Packets received with an unknown Ver field MUST be discarded (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661KnownVersionAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L114) | unit/verify | mutant, verified |
| positive | [`TestRFC2661UnknownVersionRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L97) | unit/verify | mutant, verified |

### [`RFC2661-3.1-7`](#rfc2661-3.1-7)

In data messages, Nr is reserved and, if present (as indicated by the S-bit), MUST be ignored upon receipt (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDataMessageNrIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_data_nr_integration_linux_test.go#L37) | unit/verify | not verified |
| positive | [`TestDataMessageNrIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_data_nr_integration_linux_test.go#L36) | unit/verify | not verified |

### [`RFC2661-4.1-5`](#rfc2661-4.1-5)

If the M bit is not set, an unrecognized AVP MUST be ignored (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661UnrecognizedOptionalAVPIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L641) | unit/verify | mutant, verified |
| positive | [`TestRFC2661UnrecognizedOptionalAVPIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L637) | unit/verify | mutant, verified |

### [`RFC2661-4.2-2`](#rfc2661-4.2-2)

Use of the M-bit with new AVPs (those not defined in this document) MUST provide the ability to configure the associated feature off, such that the AVP is either not sent, or sent with the M-bit not set (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2661-4.2-2, so there is no linked test.

### [`RFC2661-4.3-3`](#rfc2661-4.3-3)

The H bit MUST only be set if a shared secret exists between the LAC and LNS (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L210) | unit/verify | mutant, verified |
| positive | [`TestWriteICCNBodyPAPProxyHiddenOrAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L164) | unit/verify | mutant, verified |

### [`RFC2661-4.4.1-1`](#rfc2661-4.4.1-1)

Thus, if the M-bit is set within the Message Type AVP and the Message Type is unknown to the implementation, the tunnel MUST be cleared (§4.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestUnknownMessageTypeClearsTunnelWhenMandatory`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_type_test.go#L31) | unit/verify | mutant, verified |
| positive | [`TestUnknownMessageTypeClearsTunnelWhenMandatory`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_type_test.go#L30) | unit/verify | mutant, verified |

### [`RFC2661-4.4.1-2`](#rfc2661-4.4.1-2)

The M-bit MUST be set to 1 for all message types defined in this document (§4.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L202) | unit/verify | mutant, verified |

### [`RFC2661-4.4-3`](#rfc2661-4.4-3)

This AVP MUST NOT be hidden (the H-bit MUST be 0). (§4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged (independent auditor). The prior weak finding (the tagged walk never reached the PAP realm ICCN, where Ze writes a Random Vector beside the one AVP it hides) is resolved by the new tag on rfc2661_iccn_proxy_flags_test.go::TestRFC2661ProxyICCNAVPFlags. Section 4.4.1, Random Vector: "This AVP MUST NOT be hidden (the H-bit MUST be 0)." The unit walks every AVP of the PAP-with-secret and CHAP proxy ICCNs built by newICCNProxy and writeICCNBody and fails on any H=1 AVP other than Proxy Authen Response (AVP 33, which Section 4.4.5 lets be hidden: "This AVP may be hidden (the H-bit may be 0 or 1)."), so a hidden Random Vector, Message Type, Tx Connect Speed, Framing Type or AVP 26 to 32 reddens it; it also requires the Random Vector and AVP 33 present, so it cannot pass vacuously. Producer read: writeAVPRandomVector writes FlagMandatory only; writeAVPHidden is called only for AVP 33 in writeICCNProxyPAP. The mutant record adding the H bit on the Random Vector header is observed red. TestRFC2661WrittenAVPFlags still covers every other emitted body. {single-polarity} accepted: avp.go::skipHiddenAVP refuses every hidden AVP on receipt, so no receive-side input distinguishes the MUST-NOT-hide set.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661ProxyICCNAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_iccn_proxy_flags_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L208) | unit/verify | mutant, verified |

### [`RFC2661-4.4-1`](#rfc2661-4.4-1)

The M-bit for this AVP MUST be set to 1. (§4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged (independent auditor). The prior weak finding (no tagged unit reached writeAVPRandomVector, so a Random Vector with M=0 in the PAP realm ICCN stayed green) is resolved by the new tag on rfc2661_iccn_proxy_flags_test.go::TestRFC2661ProxyICCNAVPFlags. Section 4.4.1, Random Vector: "The M-bit for this AVP MUST be set to 1." The unit builds both proxy ICCNs through the real producers (newICCNProxy then writeICCNBody: PAP with a shared secret, and CHAP), walks every AVP and compares its M bit to the Section 4.4 definition (rfc2661MandatoryBit for Message Type, Tx Connect Speed, Framing Type; Random Vector M=1, AVPs 26 to 33 M=0), fails on an AVP absent from both tables, and requires the PAP body to carry the Random Vector and AVP 33, so the walk cannot pass by not reaching the proxy path. Producer read: writeAVPRandomVector writes FlagMandatory; the mutant record replacing FlagMandatory by 0 on that line is observed red. TestRFC2661WrittenAVPFlags (the ten writers) and TestRFC2661HelloAVPMandatoryBits (HELLO) still cover every other emitted body. {single-polarity} accepted: a sender obligation with no receiver refusal in the RFC.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661ProxyICCNAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_iccn_proxy_flags_test.go#L38) | unit/verify | mutant, verified |
| positive | [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L204) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HelloAVPMandatoryBits`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L197) | unit/verify | mutant, verified |

### [`RFC2661-4.4.2-1`](#rfc2661-4.4.2-1)

Human readable text in all error messages MUST be provided in the UTF-8 charset using the Default Language [RFC2277] (§4.4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661ResultCodeMessageUTF8`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L664) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-1`](#rfc2661-4.4.3-1)

A peer MUST NOT request an incoming or outgoing call with a Framing Type AVP specifying a value not advertised in the Framing Capabilities AVP it received during control connection establishment (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L433) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L431) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-2`](#rfc2661-4.4.3-2)

This AVP MUST be present if the sender can place outgoing calls when requested (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661BearerCapabilitiesEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L477) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-3`](#rfc2661-4.4.3-3)

The lower value "wins", and the "loser" MUST silently discard its tunnel (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTieBreakerWinnerKeepsItsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L45) | unit/verify | mutant, verified |
| positive | [`TestTieBreakerLoserDiscardsItsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L32) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-4`](#rfc2661-4.4.3-4)

In the case where a tie breaker is present on both sides, and the value is equal, both sides MUST discard their tunnels (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTieBreakerUnequalKeepsOneTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L72) | unit/verify | mutant, verified |
| positive | [`TestTieBreakerEqualDiscardsBoth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tiebreaker_test.go#L59) | unit/verify | mutant, verified |

### [`RFC2661-4.4-2`](#rfc2661-4.4-2)

The M-bit for this AVP MUST be set to 0. (§4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 79e3205310 (LAC realm relay). writeICCNBody now takes an *iccnProxy, and a realm call's ICCN carries AVPs 26 to 33 and, toward a remote with a shared secret, a Random Vector (AVP 36) ahead of a hidden AVP 33 (iccn_proxy.go writeICCNProxyAVPs, writeAVPRandomVector). TestRFC2661WrittenAVPFlags still walks only writeICCNBody(buf, 64000, 1, nil), and its tag comments were narrowed to 'these writers'. The change does not reach this row: the Tie Breaker, the one M=0 AVP of Section 4.4 proper that Ze emits, is still compared to rfc2661MandatoryBit (false) over the SCCRQ writer, and the record is current. The annotation's split holds: AVPs 26 to 33 are RFC2661-4.4.5-7 (M=0 for AVP 33 is also asserted in TestWriteICCNBodyHiddenAVP33). Prior judgement: Forbidden = an M=0-defined AVP (Tie Breaker, the one Ze emits) sent with M=1. message_rfc2661_test.go::TestRFC2661WrittenAVPFlags compares the emitted M bit to rfc2661MandatoryBit (false for Tie Breaker) over the SCCRQ writer that emits it. Row carries single-polarity.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661WrittenAVPFlags`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L207) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-5`](#rfc2661-4.4.3-5)

The Host Name is of arbitrary length, but MUST be at least 1 octet (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661HostNameAtLeastOneOctet`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L449) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HostNameAtLeastOneOctet`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L447) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-6`](#rfc2661-4.4.3-6)

The L2TP peer MUST place this value in the Tunnel ID header field of all control and data messages that it subsequently transmits over the associated tunnel (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661HeaderTunnelIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L211) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderTunnelIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L183) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-7`](#rfc2661-4.4.3-7)

Before the Assigned Tunnel ID AVP is received from a peer, messages MUST be sent to that peer with a Tunnel ID value of 0 in the header of all control messages (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661HeaderTunnelIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L206) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderTunnelIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L177) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-8`](#rfc2661-4.4.3-8)

In the StopCCN control message, the Assigned Tunnel ID AVP MUST be the same as the Assigned Tunnel ID AVP first sent to the receiving peer, permitting the peer to identify the appropriate tunnel even if a StopCCN is sent before an Assigned Tunnel ID AVP is received (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661StopCCNRepeatsFirstAssignedTunnelID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L243) | unit/verify | mutant, verified |
| positive | [`TestRFC2661StopCCNRepeatsFirstAssignedTunnelID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L241) | unit/verify | mutant, verified |

### [`RFC2661-4.4.3-9`](#rfc2661-4.4.3-9)

This AVP MUST be present in an SCCRP or SCCCN if a challenge was received in the preceding SCCRQ or SCCRP (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L316) | unit/verify | mutant, verified |
| positive | [`TestRFC2661InitiatorAnswersChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L260) | unit/verify | mutant, verified |

### [`RFC2661-4.4.4-1`](#rfc2661-4.4.4-1)

The L2TP peer MUST place this value in the Session ID header field of all control and data messages that it subsequently transmits over the tunnel that belong to this session (§4.4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661HeaderSessionIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L395) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderSessionIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L363) | unit/verify | mutant, verified |

### [`RFC2661-4.4.4-2`](#rfc2661-4.4.4-2)

Before the Assigned Session ID AVP is received from a peer, messages MUST be sent to that peer with a Session ID of 0 in the header of all control messages (§4.4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661HeaderSessionIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L391) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderSessionIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L357) | unit/verify | mutant, verified |

### [`RFC2661-4.4.4-3`](#rfc2661-4.4.4-3)

Bits in the Value field of this AVP MUST only be set by the LNS for an OCRQ if it was set in the Bearer Capabilities AVP received from the LAC during control connection establishment (§4.4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L425) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L423) | unit/verify | mutant, verified |

### [`RFC2661-4.4.4-4`](#rfc2661-4.4.4-4)

Bits in the Value field of this AVP MUST only be set by the LNS for an OCRQ if it was set in the Framing Capabilities AVP received from the LAC during control connection establishment (§4.4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L429) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L427) | unit/verify | mutant, verified |

### [`RFC2661-4.4.4-5`](#rfc2661-4.4.4-5)

The Sequencing Required AVP, Attribute Type 39, indicates to the LNS that Sequence Numbers MUST always be present on the data channel (§4.4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L100) | unit/verify | mutant, verified |
| positive | [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L99) | unit/verify | mutant, verified |

### [`RFC2661-4.4.5-1`](#rfc2661-4.4.5-1)

This AVP MUST be present if proxy authentication is to be utilized (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L118) | unit/verify | mutant, verified |

### [`RFC2661-4.4.5-2`](#rfc2661-4.4.5-2)

This AVP MUST be present in messages containing a Proxy Authen Type AVP with an Authen Type of 1, 2, 3 or 5 (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L119) | unit/verify | mutant, verified |

### [`RFC2661-4.4.5-3`](#rfc2661-4.4.5-3)

This AVP MUST be present for Proxy Authen Types 2 and 5 (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L120) | unit/verify | mutant, verified |

### [`RFC2661-4.4.5-4`](#rfc2661-4.4.5-4)

ID is a 2 octet unsigned integer, the most significant octet MUST be 0 (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L121) | unit/verify | mutant, verified |

### [`RFC2661-4.4.5-5`](#rfc2661-4.4.5-5)

The Proxy Authen ID AVP MUST be present for Proxy authen types 2, 3 and 5 (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L122) | unit/verify | mutant, verified |

### [`RFC2661-4.4.5-6`](#rfc2661-4.4.5-6)

This AVP MUST be present for Proxy authen types 1, 2, 3 and 5 (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L123) | unit/verify | mutant, verified |

### [`RFC2661-4.4.5-7`](#rfc2661-4.4.5-7)

The M-bit for this AVP MUST be set to 0. (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestWriteICCNBodyProxyAVPs`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_session_initiator_test.go#L124) | unit/verify | mutant, verified |

### [`RFC2661-4.4.6-1`](#rfc2661-4.4.6-1)

Reserved - Not used, MUST be 0 CRC Errors - Number of PPP frames received with CRC errors since call was established Framing Errors - Number of improperly framed PPP packets received Hardware Overruns - Number of receive buffer over-runs since call was established Buffer Overruns - Number of buffer over-runs detected since call was established Time-out Errors - Number of time-outs since call was established Alignment Errors - Number of alignment errors since call was established (§4.4.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661CallErrorsReservedZero`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L466) | unit/verify | mutant, verified |

### [`RFC2661-5.0-1`](#rfc2661-5.0-1)

The Tunnel and corresponding Control Connection MUST be established before an incoming or outgoing call is initiated (§5.0)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661CallNeedsEstablishedTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L491) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CallNeedsEstablishedTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L489) | unit/verify | mutant, verified |

### [`RFC2661-5.0-2`](#rfc2661-5.0-2)

An L2TP Session MUST be established before L2TP can begin to tunnel PPP frames (§5.0)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestKernelSessionRequestedOnlyOnceEstablished`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L72) | unit/verify | mutant, verified |
| positive | [`TestKernelSessionRequestedOnlyOnceEstablished`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L71) | unit/verify | mutant, verified |

### [`RFC2661-5.1.1-1`](#rfc2661-5.1.1-1)

If a Challenge AVP is received in an SCCRQ or SCCRP, a Challenge Response AVP MUST be sent in the following SCCRP or SCCCN, respectively (§5.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L319) | unit/verify | mutant, verified |
| positive | [`TestRFC2661InitiatorAnswersChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L263) | unit/verify | mutant, verified |

### [`RFC2661-5.1.1-2`](#rfc2661-5.1.1-2)

If the expected response and response received from a peer does not match, establishment of the tunnel MUST be disallowed (§5.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L313) | unit/verify | mutant, verified |
| positive | [`TestRFC2661AnsweringSideVerifiesChallengeResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L311) | unit/verify | mutant, verified |

### [`RFC2661-5.1.1-3`](#rfc2661-5.1.1-3)

To participate in tunnel authentication, a single shared secret MUST exist between the LAC and LNS (§5.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661InitiatorWithoutSecretRefusesChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L282) | unit/verify | mutant, verified |
| positive | [`TestRFC2661InitiatorAnswersChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L265) | unit/verify | mutant, verified |

### [`RFC2661-5.3-1`](#rfc2661-5.3-1)

For the cases where a Session ID has not yet been assigned by the peer (i.e., during establishment of a new session or tunnel), the Session ID field MUST be sent as 0, and the Assigned Session ID AVP within the message MUST be used to identify the session (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661HeaderSessionIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L393) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderSessionIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L360) | unit/verify | mutant, verified |

### [`RFC2661-5.3-2`](#rfc2661-5.3-2)

Similarly, for cases where the Tunnel ID has not yet been assigned from the peer, the Tunnel ID MUST be sent as 0 and Assigned Tunnel ID AVP used to identify the tunnel (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661HeaderTunnelIDNeverWrong`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L209) | unit/verify | mutant, verified |
| positive | [`TestRFC2661HeaderTunnelIDBeforeAndAfterAssignment`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L180) | unit/verify | mutant, verified |

### [`RFC2661-5.4-1`](#rfc2661-5.4-1)

If this AVP is present during session setup, sequence numbers MUST be present at all times (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestSequencingRequiredReachesKernelSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L101) | unit/verify | mutant, verified |

### [`RFC2661-5.4-2`](#rfc2661-5.4-2)

Thus, if the LAC receives a data message without sequence numbers present, it MUST stop sending sequence numbers in future data messages (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L139) | unit/verify | mutant, verified |
| positive | [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L138) | unit/verify | mutant, verified |

### [`RFC2661-5.4-3`](#rfc2661-5.4-3)

If the LAC receives a data message with sequence numbers present, it MUST begin sending sequence numbers in future outgoing data messages (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L141) | unit/verify | mutant, verified |
| positive | [`TestLACKernelSessionFollowsPeerSequencing`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L140) | unit/verify | mutant, verified |

### [`RFC2661-5.7-1`](#rfc2661-5.7-1)

The receiver of a StopCCN MUST send a ZLB ACK to acknowledge receipt of the message and maintain enough control connection state to properly accept StopCCN retransmissions over at least a full retransmission cycle (in case the ZLB ACK is lost) (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661StopCCNAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L519) | unit/verify | mutant, verified |
| positive | [`TestRFC2661StopCCNAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L515) | unit/verify | mutant, verified |

### [`RFC2661-5.8-10`](#rfc2661-5.8-10)

A peer MUST NOT withhold acknowledgment of messages as a technique for flow controlling control messages (§5.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661AckNotWithheldUnderFlowControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L602) | unit/verify | mutant, verified |
| positive | [`TestRFC2661AckNotWithheldUnderFlowControl`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L599) | unit/verify | mutant, verified |

### [`RFC2661-6.0-1`](#rfc2661-6.0-1)

Any "reserved" or "empty" fields MUST be sent as 0 values to allow for protocol extensibility (§6.0)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2661-6.0-1, so there is no linked test.

### [`RFC2661-6.3-1`](#rfc2661-6.3-1)

The following AVP MUST be present in the SCCCN: (§6.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L379) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L288) | unit/verify | mutant, verified |

### [`RFC2661-6.4-1`](#rfc2661-6.4-1)

The following AVPs MUST be present in the StopCCN: (§6.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L382) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L290) | unit/verify | mutant, verified |

### [`RFC2661-6.5-1`](#rfc2661-6.5-1)

A peer MUST NOT expect HELLO messages at any time or interval (§6.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestDeadPeerZLBAckKeepsTunnelUp`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_reactor_test.go#L1296) | unit/verify | mutant, verified |

### [`RFC2661-6.5-2`](#rfc2661-6.5-2)

The Session ID in a HELLO message MUST be 0 (§6.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661HelloShape`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L496) | unit/verify | mutant, verified |

### [`RFC2661-6.5-3`](#rfc2661-6.5-3)

The Following AVP MUST be present in the HELLO message: (§6.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661HelloShape`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L498) | unit/verify | mutant, verified |

### [`RFC2661-6.6-1`](#rfc2661-6.6-1)

The following AVPs MUST be present in the ICRQ: (§6.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L387) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L292) | unit/verify | mutant, verified |

### [`RFC2661-6.7-1`](#rfc2661-6.7-1)

The following AVPs MUST be present in the ICRP: (§6.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L391) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L294) | unit/verify | mutant, verified |

### [`RFC2661-6.8-1`](#rfc2661-6.8-1)

The following AVPs MUST be present in the ICCN: (§6.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L394) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L296) | unit/verify | mutant, verified |

### [`RFC2661-6.9-1`](#rfc2661-6.9-1)

An LNS MUST have received a Bearer Capabilities AVP during tunnel establishment from an LAC in order to request an outgoing call to that LAC (§6.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L421) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CallCapabilitiesChecked`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L419) | unit/verify | mutant, verified |

### [`RFC2661-6.9-2`](#rfc2661-6.9-2)

The following AVPs MUST be present in the OCRQ: (§6.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L398) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L298) | unit/verify | mutant, verified |

### [`RFC2661-6.10-1`](#rfc2661-6.10-1)

The following AVPs MUST be present in the OCRP: (§6.10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L401) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L300) | unit/verify | mutant, verified |

### [`RFC2661-6.11-1`](#rfc2661-6.11-1)

The following AVPs MUST be present in the OCCN: (§6.11)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L404) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L407) | unit/verify | mutant, verified |

### [`RFC2661-6.12-2`](#rfc2661-6.12-2)

The following AVPs MUST be present in the CDN: (§6.12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L409) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsEmitted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L302) | unit/verify | mutant, verified |

### [`RFC2661-6.13-1`](#rfc2661-6.13-1)

The following AVPs MUST be present in the WEN: (§6.13)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L414) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L416) | unit/verify | mutant, verified |

### [`RFC2661-6.14-1`](#rfc2661-6.14-1)

These options can change at any time during the life of the call, thus the LAC MUST be able to update its internal call information and behavior on an active PPP session (§6.14)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661SLIUpdatesACCM`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L768) | unit/verify | mutant, verified |
| positive | [`TestRFC2661SLIUpdatesACCM`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L766) | unit/verify | mutant, verified |

### [`RFC2661-6.14-2`](#rfc2661-6.14-2)

The following AVPs MUST be present in the SLI: (§6.14)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L418) | unit/verify | mutant, verified |
| positive | [`TestRFC2661MandatoryAVPSetsParsed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L420) | unit/verify | mutant, verified |

### [`RFC2661-7.1-1`](#rfc2661-7.1-1)

Receipt of an invalid or unrecoverable malformed control message should be logged appropriately and the control connection cleared to ensure recovery to a known state. (§7.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (access cont 10, independent). Adds the §7.2.1 idle row 'idle Receive SCCRP Send StopCCN Clean up idle' (D-8 fixed in handleSCCRP, producer read: parse the SCCRP, adopt its Assigned Tunnel ID when it parses, clearImproperSequence). + TestRFC2661StraySCCRPInIdleSendsStopCCN: one StopCCN addressed to TID 5, tunnel closed, WARN logged; failing-first observed. Existing units unchanged: + TestRFC2661OutOfOrderSCCRQOrSCCRPClearsControlConnection, TestRFC2661OutOfOrderSCCCNClearsControlConnection, TestRFC2661InvalidOrMalformedMessageClearsControlConnection; - TestRFC2661InSequenceSCCRQAndSCCRPKeepControlConnection. Every unit carries an observed-red record. By main-thread decision an SCCRP whose header names a tunnel ID Ze never allocated stays dropped at the reactor (no tunnel state; answering would reflect to an unauthenticated source), disclosed in docs/architecture/wire/l2tp.md.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661InvalidOrMalformedMessageClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L475) | unit/verify | mutant, verified |
| negative | [`TestRFC2661OutOfOrderSCCCNClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_scccn_wrong_order_test.go#L31) | unit/verify | mutant, verified |
| negative | [`TestRFC2661InSequenceSCCRQAndSCCRPKeepControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_sccrq_sccrp_wrong_order_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestRFC2661InvalidOrMalformedMessageClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_obligations_test.go#L470) | unit/verify | mutant, verified |
| positive | [`TestRFC2661OutOfOrderSCCCNClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_scccn_wrong_order_test.go#L27) | unit/verify | mutant, verified |
| positive | [`TestRFC2661OutOfOrderSCCRQOrSCCRPClearsControlConnection`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_sccrq_sccrp_wrong_order_test.go#L53) | unit/verify | mutant, verified |
| positive | [`TestRFC2661StraySCCRPInIdleSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_sccrq_sccrp_wrong_order_test.go#L137) | unit/verify | mutant, verified |

### [`RFC2661-7.2.1-1`](#rfc2661-7.2.1-1)

If the version is earlier and not supported, a StopCCN MUST be sent to the peer and the originator cleans up and terminates the tunnel (§7.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSCCRQAtTheSupportedProtocolVersionEstablishes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_protocol_version_test.go#L93) | unit/verify | mutant, verified |
| positive | [`TestSCCRQAtAnUnsupportedProtocolVersionIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_protocol_version_test.go#L37) | unit/verify | mutant, verified |

### [`RFC2661-7.2.1-2`](#rfc2661-7.2.1-2)

In the event of a local termination, the originator MUST send a Stop-Control-Connection-Notification and clean up the tunnel (§7.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661LocalTerminationSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L539) | unit/verify | mutant, verified |
| positive | [`TestRFC2661LocalTerminationSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L536) | unit/verify | mutant, verified |

### [`RFC2661-7.2.1-3`](#rfc2661-7.2.1-3)

If the originator receives a Stop-Control-Connection-Notification it MUST also clean up the tunnel (§7.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661OriginatorCleansUpOnStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L575) | unit/verify | mutant, verified |
| positive | [`TestRFC2661OriginatorCleansUpOnStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L573) | unit/verify | mutant, verified |

### [`RFC2661-7.5-1`](#rfc2661-7.5-1)

The LAC MUST respond to the Outgoing-Call-Request message with an Outgoing-Call-Reply message once the LAC determines that the proper facilities exist to place the call and the call is administratively authorized (§7.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661OCRQAnsweredWithOCRP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L798) | unit/verify | mutant, verified |
| positive | [`TestRFC2661OCRQAnsweredWithOCRP`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L795) | unit/verify | mutant, verified |

### [`RFC2661-7.5.1-1`](#rfc2661-7.5.1-1)

established If a Call-Disconnect-Notify is received by the LAC, the telco call MUST be released via appropriate mechanisms and the session cleaned up (§7.5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L709) | unit/verify | mutant, verified |
| positive | [`TestRFC2661CDNCleansUpSilently`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L706) | unit/verify | mutant, verified |

### [`RFC2661-7.5.1-2`](#rfc2661-7.5.1-2)

If the call is disconnected by the client or the called interface, a Call-Disconnect-Notify message MUST be sent to the LNS (§7.5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661LACSendsCDNOnDisconnect`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L742) | unit/verify | mutant, verified |

### [`RFC2661-8.1-1`](#rfc2661-8.1-1)

Once the source and destination ports and addresses are established, they MUST remain static for the life of the tunnel (§8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661LocalTerminationSendsStopCCN`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L541) | unit/verify | mutant, verified |

### [`RFC2661-8.1-2`](#rfc2661-8.1-2)

The default for any L2TP implementation is that UDP checksums MUST be enabled for both control and data messages (§8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestControlSocketKeepsUDPChecksums`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_lower_layer_linux_test.go#L167) | unit/verify | mutant, verified |

### [`RFC2661-8.1-3`](#rfc2661-8.1-3)

An L2TP implementation running on a system which does not support L2F MUST silently discard all L2F packets (§8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661KnownVersionAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L116) | unit/verify | mutant, verified |
| positive | [`TestRFC2661UnknownVersionRefused`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_message_test.go#L100) | unit/verify | mutant, verified |

### [`RFC2661-8.2-1`](#rfc2661-8.2-1)

When operating in IP environments, L2TP MUST offer the UDP encapsulation described in 8.1 as its default configuration for IP operation (§8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2661UDPEncapsulationOffered`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_tunnel_test.go#L829) | unit/verify | mutant, verified |

### [`RFC2661-9.5-2`](#rfc2661-9.5-2)

If the LNS chooses to implement proxy authentication, it MUST be able to be configured off, requiring a new round a PPP authentication initiated by the LNS (which may or may not include a new round of LCP negotiation) (§9.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2661-9.5-2, so there is no linked test.

### [`RFC2661-5.8-8`](#rfc2661-5.8-8)

If no peer response is detected after several retransmissions, (a recommended default is 5, but SHOULD be configurable) (§5.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2027-01-01 over the final form of the uncommitted setup-limits change (setup_limits.go), which edits three cited producers: locateTunnelLocked, handleDial and Tick. RFC 2661 Section 5.8 says of the retransmission count that it 'SHOULD be configurable', so the proof has to show a count other than 5 deciding when a silent tunnel clears. TestRFC2661ConfiguredMaxRetransmitClearsTunnel sets 2 through setMaxRetransmit, the call a reload makes, before a real SCCRQ creates the tunnel; dead-peer detection is off, so only the budget can clear it. Positive: L2TPTunnelClosed on the deadline after retransmission 2, where a tunnel left on 5 is still established. Negative: L2TPTunnelEstablished after each of the 2 retransmissions, where a smaller budget has already cleared it. Observed on this code: the test passes; with DefaultMaxRetransmit in reliableConfig the positive assertion fails, and with >= for > in Tick the negative one fails. An earlier form of the change cleared every setup after tunnelSetupMax (60 s), which cut counts above 5 short and which this test, with a count of 2 on an established tunnel, did not see. Now setupIsSilent applies that limit only with nothing outstanding. Measured with a silent peer, for a tunnel the peer opened and for a dialed one: counts 2, 5, 6 and 8 each send exactly that many retransmissions and clear after 7, 47, 63 and 95 s. The untagged TestASetupSendsEachConfiguredRetransmission holds that for 8 and fails under both breaks. Tick now clears its deadline when the budget is spent; the comparison that decides it is unchanged. locateTunnelLocked adds admission bounds and still builds the engine from reliableConfig(); handleDial changes only the timer deadline. Still outside the count: dead-peer detection, and a tunnel in setup discarded to make room at max-tunnels or at the per-address bound, can end a tunnel before its budget does. Limit of this proof: it starts at the setter. A break of the max-retransmit leaf or its parser leaves it green; the untagged TestConfig_MaxRetransmit, TestReloadAppliesMaxRetransmit and test/parse/l2tp-max-retransmit-parse.ci cover that part, and handleDial is covered only by sharing reliableConfig.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2661ConfiguredMaxRetransmitClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L81) | unit/verify | mutant, verified |
| positive | [`TestRFC2661ConfiguredMaxRetransmitClearsTunnel`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_retransmit_exhaustion_test.go#L78) | unit/verify | mutant, verified |

### [`RFC2661-4.3-2`](#rfc2661-4.3-2)

The same random vector may be used for more than one hidden AVP in the same message. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestHiddenAVPsRevealedOnICRQ`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/rfc2661_hidden_avp_receive_test.go#L107) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-27 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc2661.txt |
| Source fingerprint | 5e39a4a0368bb9a6 |
| Record | standards/rfc/extraction/rfc2661.json |
| Mapped sentences | 95 |
| Declined as scope | 48 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1.0` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `2.0` | not stated | 0 | reviewed | not stated |
| `3.0` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 8 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `4.0` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 5 | reviewed | not stated |
| `4.2` | not stated | 1 | reviewed | not stated |
| `4.3` | not stated | 2 | reviewed | not stated |
| `4.4` | not stated | 0 | reviewed | not stated |
| `4.4.1` | not stated | 7 | reviewed | not stated |
| `4.4.2` | not stated | 3 | reviewed | not stated |
| `4.4.3` | not stated | 25 | reviewed | not stated |
| `4.4.4` | not stated | 22 | reviewed | not stated |
| `4.4.5` | not stated | 14 | reviewed | not stated |
| `4.4.6` | not stated | 3 | reviewed | not stated |
| `5.0` | not stated | 2 | reviewed | not stated |
| `5.1` | not stated | 0 | reviewed | not stated |
| `5.1.1` | not stated | 3 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `5.2.1` | not stated | 0 | reviewed | not stated |
| `5.2.2` | not stated | 0 | reviewed | not stated |
| `5.3` | not stated | 3 | reviewed | not stated |
| `5.4` | not stated | 3 | reviewed | not stated |
| `5.5` | not stated | 0 | reviewed | not stated |
| `5.6` | not stated | 0 | reviewed | not stated |
| `5.7` | not stated | 1 | reviewed | not stated |
| `5.8` | not stated | 8 | reviewed | not stated |
| `6.0` | not stated | 1 | reviewed | not stated |
| `6.1` | not stated | 1 | reviewed | not stated |
| `6.2` | not stated | 1 | reviewed | not stated |
| `6.3` | not stated | 1 | reviewed | not stated |
| `6.4` | not stated | 1 | reviewed | not stated |
| `6.5` | not stated | 3 | reviewed | not stated |
| `6.6` | not stated | 1 | reviewed | not stated |
| `6.7` | not stated | 1 | reviewed | not stated |
| `6.8` | not stated | 1 | reviewed | not stated |
| `6.9` | not stated | 2 | reviewed | not stated |
| `6.10` | not stated | 1 | reviewed | not stated |
| `6.11` | not stated | 1 | reviewed | not stated |
| `6.12` | not stated | 2 | reviewed | not stated |
| `6.13` | not stated | 1 | reviewed | not stated |
| `6.14` | not stated | 2 | reviewed | not stated |
| `7.0` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 1 | reviewed | not stated |
| `7.2` | not stated | 0 | reviewed | not stated |
| `7.2.1` | not stated | 3 | reviewed | not stated |
| `7.3` | not stated | 0 | reviewed | not stated |
| `7.4` | not stated | 0 | reviewed | not stated |
| `7.4.1` | not stated | 0 | reviewed | not stated |
| `7.4.2` | not stated | 0 | reviewed | not stated |
| `7.5` | not stated | 1 | reviewed | not stated |
| `7.5.1` | not stated | 2 | reviewed | not stated |
| `7.5.2` | not stated | 0 | reviewed | not stated |
| `7.6` | not stated | 0 | reviewed | not stated |
| `8.0` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 3 | reviewed | not stated |
| `8.2` | not stated | 1 | reviewed | not stated |
| `9.0` | not stated | 0 | reviewed | not stated |
| `9.1` | not stated | 1 | reviewed | not stated |
| `9.2` | not stated | 0 | reviewed | not stated |
| `9.3` | not stated | 0 | reviewed | not stated |
| `9.4` | not stated | 0 | reviewed | not stated |
| `9.5` | not stated | 1 | reviewed | not stated |
| `10.0` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |
| `10.3` | not stated | 0 | reviewed | not stated |
| `10.3.1` | not stated | 0 | reviewed | not stated |
| `10.3.2` | not stated | 0 | reviewed | not stated |
| `10.4` | not stated | 0 | reviewed | not stated |
| `10.5` | not stated | 0 | reviewed | not stated |
| `10.6` | not stated | 0 | reviewed | not stated |
| `11.0` | not stated | 0 | reviewed | not stated |
| `12.0` | not stated | 0 | reviewed | not stated |
| `13.0` | not stated | 0 | reviewed | not stated |
| `A` | Appendix A | 0 | reviewed | Appendix A. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of the section before it. It carries no site, so no decision moved. |
| `B` | Appendix B | 0 | reviewed | Appendix B. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of the section before it. It carries no site, so no decision moved. |
| `C` | Appendix C | 0 | reviewed | Appendix C. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of the section before it. It carries no site, so no decision moved. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `4.1:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the reserved-bit handling the same paragraph states, which RFC2661-4.1-1 carries: a reserved bit set to 1 makes the AVP unrecognized. | An AVP received with a reserved bit set to 1 MUST be treated as an unrecognized AVP. |
| `4.4.1:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the Random Vector ordering Section 4.3 states, which RFC2661-4.3-1 carries: the Random Vector AVP precedes the first AVP with the H bit set. | This AVP MUST precede the first AVP with the H bit set. |
| `4.4.1:7` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.3:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:4` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:6` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:9` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.3:11` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 0." once per optional AVP definition; RFC2661-4.4-2 carries that obligation. | The M-bit for this AVP MUST be set to 0. |
| `4.4.3:13` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.3:14` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:15` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the UTF-8 Default Language obligation for human readable text that RFC2661-4.4.2-1 carries. | Human readable text for this AVP MUST be provided in the UTF-8 charset using the Default Language [RFC2277]. |
| `4.4.3:16` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 0." once per optional AVP definition; RFC2661-4.4-2 carries that obligation. | The M-bit for this AVP MUST be set to 0. |
| `4.4.3:20` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:21` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.3:22` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:23` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.3:25` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.4:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:6` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:7` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:8` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:10` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:12` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:13` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:14` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:15` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:16` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.4:17` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 0." once per optional AVP definition; RFC2661-4.4-2 carries that obligation. | The M-bit for this AVP MUST be set to 0. |
| `4.4.4:18` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 0." once per optional AVP definition; RFC2661-4.4-2 carries that obligation. | The M-bit for this AVP MUST be set to 0. |
| `4.4.4:19` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 0." once per optional AVP definition; RFC2661-4.4-2 carries that obligation. | The M-bit for this AVP MUST be set to 0. |
| `4.4.4:21` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "This AVP MUST NOT be hidden (the H-bit MUST be 0)." once per AVP that may not be hidden; RFC2661-4.4-3 carries that obligation. | This AVP MUST NOT be hidden (the H-bit MUST be 0). |
| `4.4.4:22` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.5:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4.5 repeats the sentence "The M-bit for this AVP MUST be set to 0." for each proxy AVP 26 to 33; RFC2661-4.4.5-7 carries that obligation for the proxy AVPs a LAC realm call sends, mapped at site 4.4.5:1. | The M-bit for this AVP MUST be set to 0. |
| `4.4.5:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4.5 repeats the sentence "The M-bit for this AVP MUST be set to 0." for each proxy AVP 26 to 33; RFC2661-4.4.5-7 carries that obligation for the proxy AVPs a LAC realm call sends, mapped at site 4.4.5:1. | The M-bit for this AVP MUST be set to 0. |
| `4.4.5:4` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4.5 repeats the sentence "The M-bit for this AVP MUST be set to 0." for each proxy AVP 26 to 33; RFC2661-4.4.5-7 carries that obligation for the proxy AVPs a LAC realm call sends, mapped at site 4.4.5:1. | The M-bit for this AVP MUST be set to 0. |
| `4.4.5:7` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4.5 repeats the sentence "The M-bit for this AVP MUST be set to 0." for each proxy AVP 26 to 33; RFC2661-4.4.5-7 carries that obligation for the proxy AVPs a LAC realm call sends, mapped at site 4.4.5:1. | The M-bit for this AVP MUST be set to 0. |
| `4.4.5:9` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4.5 repeats the sentence "The M-bit for this AVP MUST be set to 0." for each proxy AVP 26 to 33; RFC2661-4.4.5-7 carries that obligation for the proxy AVPs a LAC realm call sends, mapped at site 4.4.5:1. | The M-bit for this AVP MUST be set to 0. |
| `4.4.5:12` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4.5 repeats the sentence "The M-bit for this AVP MUST be set to 0." for each proxy AVP 26 to 33; RFC2661-4.4.5-7 carries that obligation for the proxy AVPs a LAC realm call sends, mapped at site 4.4.5:1. | The M-bit for this AVP MUST be set to 0. |
| `4.4.5:14` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4.5 repeats the sentence "The M-bit for this AVP MUST be set to 0." for each proxy AVP 26 to 33; RFC2661-4.4.5-7 carries that obligation for the proxy AVPs a LAC realm call sends, mapped at site 4.4.5:1. | The M-bit for this AVP MUST be set to 0. |
| `4.4.6:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `4.4.6:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 4.4 repeats the sentence "The M-bit for this AVP MUST be set to 1." once per mandatory AVP definition; RFC2661-4.4-1 carries that obligation. | The M-bit for this AVP MUST be set to 1. |
| `7.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A reading instruction for Section 7.1, not an obligation on the wire: it tells the reader that the section's tolerant receive handling is not permission to send malformed AVPs. No sender or receiver behavior is constrained by it. | This MUST NOT be considered a license to send malformed AVPs, but simply a guide towards how to handle an improperly formatted message if one is received. |
| `9.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the shared-secret requirement for tunnel authentication that Section 5.1.1 states and RFC2661-5.1.1-3 carries. | For authentication to occur, the LAC and LNS MUST share a single secret. |

## Superseded

No document obsoletes RFC 2661, so its obligations are stated where they were written.
