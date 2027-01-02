# RFC 5036 - LDP Specification

LDP. Every requirement listed for RFC 5036, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 29 | of 91 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 3 | of 91 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 91 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 91 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 61 | 61 of 65 tests linked to requirements, 4 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 59 | of 91 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 26 | of 91 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 91 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 91 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 91 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 91 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 91 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 91 | of 95 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 91 mandatory requirements: they add up to 91. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | LDP |
| Automatic checks | Included |
| Requirements | 95 |
| Mandatory requirements (MUST level) | 91 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 60 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 65 |
| Tests linked to requirements | 65 |
| Recorded audit verdicts | 26 |
| Fault test records | 61 |
| Summary | `standards/rfc/short/rfc5036.md` |
| Requirement table | `standards/rfc/requirements/rfc5036.md` |
| RFC text | `standards/rfc/full/rfc5036.txt` |

## Automatic checks

Included in automatic checks: LDP Specification

## Published support status

**Area:** LDP

**Test verification:** 32 of 91 MUST proven

**Evidence:** unit 32

**Unmet:** RFC5036-2.5.1-3, RFC5036-2.5.1-4, RFC5036-2.5.3-2, RFC5036-2.5.3-7, RFC5036-2.6.1.2-1, RFC5036-2.6.1.3-1, RFC5036-2.7-1, RFC5036-2.8.1-1, RFC5036-2.8.1-2, RFC5036-2.8.1-3, RFC5036-2.8.1-4, RFC5036-2.8.1-5, RFC5036-2.8.1-6, RFC5036-2.8.1-7, RFC5036-2.8.2-1, RFC5036-2.8.2-10, RFC5036-2.8.2-11, RFC5036-2.8.2-12, RFC5036-2.8.2-13, RFC5036-2.8.2-2, RFC5036-2.8.2-3, RFC5036-2.8.2-4, RFC5036-2.8.2-5, RFC5036-2.8.2-6, RFC5036-2.8.2-7, RFC5036-2.8.2-8, RFC5036-2.8.2-9, RFC5036-2.9-1, RFC5036-3.4.2.2-1, RFC5036-3.4.2.2-2, RFC5036-3.4.2.2-3, RFC5036-3.4.2.3-1, RFC5036-3.4.4.1-3, RFC5036-3.4.5.1.1-1, RFC5036-3.4.5.1.1-2, RFC5036-3.4.5.1.1-3, RFC5036-3.4.5.1.2-1, RFC5036-3.4.5.1.2-2, RFC5036-3.4.5.1.2-3, RFC5036-3.5.1-1, RFC5036-3.5.11.1-1, RFC5036-3.5.3-10, RFC5036-3.5.3-11, RFC5036-3.5.3-12, RFC5036-3.5.3-13, RFC5036-3.5.3-14, RFC5036-3.5.3-2, RFC5036-3.5.7-1, RFC5036-3.5.8.1-1, RFC5036-3.5.8.1-2, RFC5036-3.5.8.1-3, RFC5036-3.5.8.1-4, RFC5036-3.5.9.1-1, RFC5036-3.5.9.1-2, RFC5036-3.5.9.1-3, RFC5036-3.6.1.1-1, RFC5036-3.6.1.2-1, RFC5036-A.1-1, RFC5036-A.1.2-1, RFC5036-A.1.7-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 29 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 62 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **91** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (29):** [`RFC5036-x-1`](#rfc5036-x-1), [`RFC5036-x-2`](#rfc5036-x-2), [`RFC5036-x-3`](#rfc5036-x-3), [`RFC5036-2.5.1-1`](#rfc5036-2.5.1-1), [`RFC5036-2.5.3-1`](#rfc5036-2.5.3-1), [`RFC5036-2.5.1-2`](#rfc5036-2.5.1-2), [`RFC5036-3.5.3-1`](#rfc5036-3.5.3-1), [`RFC5036-2.5.3-5`](#rfc5036-2.5.3-5), [`RFC5036-2.5.3-6`](#rfc5036-2.5.3-6), [`RFC5036-2.5.3-8`](#rfc5036-2.5.3-8), [`RFC5036-2.5.3-9`](#rfc5036-2.5.3-9), [`RFC5036-2.5.4-1`](#rfc5036-2.5.4-1), [`RFC5036-2.5.4-2`](#rfc5036-2.5.4-2), [`RFC5036-2.5.4-3`](#rfc5036-2.5.4-3), [`RFC5036-3.5.2-1`](#rfc5036-3.5.2-1), [`RFC5036-2.5.3-3`](#rfc5036-2.5.3-3), [`RFC5036-2.5.3-4`](#rfc5036-2.5.3-4), [`RFC5036-2.5.2-1`](#rfc5036-2.5.2-1), [`RFC5036-2.6.1.2-2`](#rfc5036-2.6.1.2-2), [`RFC5036-3.1-1`](#rfc5036-3.1-1), [`RFC5036-3.3-1`](#rfc5036-3.3-1), [`RFC5036-3.4.4.1-1`](#rfc5036-3.4.4.1-1), [`RFC5036-3.4.4.1-2`](#rfc5036-3.4.4.1-2), [`RFC5036-3.5.3-3`](#rfc5036-3.5.3-3), [`RFC5036-3.5.3-5`](#rfc5036-3.5.3-5), [`RFC5036-3.5.3-6`](#rfc5036-3.5.3-6), [`RFC5036-3.5.3-7`](#rfc5036-3.5.3-7), [`RFC5036-3.5.3-9`](#rfc5036-3.5.3-9), [`RFC5036-3.5.4.1-1`](#rfc5036-3.5.4.1-1)

**Annotated (including scoped evidence) (62):** [`RFC5036-2.6.1.2-1`](#rfc5036-2.6.1.2-1), [`RFC5036-2.6.1.3-1`](#rfc5036-2.6.1.3-1), [`RFC5036-2.5.1-3`](#rfc5036-2.5.1-3), [`RFC5036-2.5.3-7`](#rfc5036-2.5.3-7), [`RFC5036-2.5.1-4`](#rfc5036-2.5.1-4), [`RFC5036-2.5.3-2`](#rfc5036-2.5.3-2), [`RFC5036-2.7-1`](#rfc5036-2.7-1), [`RFC5036-2.9-1`](#rfc5036-2.9-1), [`RFC5036-2.8.1-1`](#rfc5036-2.8.1-1), [`RFC5036-2.8.1-2`](#rfc5036-2.8.1-2), [`RFC5036-2.8.1-3`](#rfc5036-2.8.1-3), [`RFC5036-2.8.1-4`](#rfc5036-2.8.1-4), [`RFC5036-2.8.1-5`](#rfc5036-2.8.1-5), [`RFC5036-2.8.1-6`](#rfc5036-2.8.1-6), [`RFC5036-2.8.1-7`](#rfc5036-2.8.1-7), [`RFC5036-2.8.2-1`](#rfc5036-2.8.2-1), [`RFC5036-2.8.2-2`](#rfc5036-2.8.2-2), [`RFC5036-2.8.2-3`](#rfc5036-2.8.2-3), [`RFC5036-2.8.2-4`](#rfc5036-2.8.2-4), [`RFC5036-2.8.2-5`](#rfc5036-2.8.2-5), [`RFC5036-2.8.2-6`](#rfc5036-2.8.2-6), [`RFC5036-2.8.2-7`](#rfc5036-2.8.2-7), [`RFC5036-2.8.2-8`](#rfc5036-2.8.2-8), [`RFC5036-2.8.2-9`](#rfc5036-2.8.2-9), [`RFC5036-2.8.2-10`](#rfc5036-2.8.2-10), [`RFC5036-2.8.2-11`](#rfc5036-2.8.2-11), [`RFC5036-2.8.2-12`](#rfc5036-2.8.2-12), [`RFC5036-2.8.2-13`](#rfc5036-2.8.2-13), [`RFC5036-3.4.2.2-1`](#rfc5036-3.4.2.2-1), [`RFC5036-3.4.2.2-2`](#rfc5036-3.4.2.2-2), [`RFC5036-3.4.2.2-3`](#rfc5036-3.4.2.2-3), [`RFC5036-3.4.2.3-1`](#rfc5036-3.4.2.3-1), [`RFC5036-3.4.4.1-3`](#rfc5036-3.4.4.1-3), [`RFC5036-3.4.5.1.1-1`](#rfc5036-3.4.5.1.1-1), [`RFC5036-3.4.5.1.1-2`](#rfc5036-3.4.5.1.1-2), [`RFC5036-3.4.5.1.1-3`](#rfc5036-3.4.5.1.1-3), [`RFC5036-3.4.5.1.2-1`](#rfc5036-3.4.5.1.2-1), [`RFC5036-3.4.5.1.2-2`](#rfc5036-3.4.5.1.2-2), [`RFC5036-3.4.5.1.2-3`](#rfc5036-3.4.5.1.2-3), [`RFC5036-3.5-1`](#rfc5036-3.5-1), [`RFC5036-3.5.3-2`](#rfc5036-3.5.3-2), [`RFC5036-3.5.3-4`](#rfc5036-3.5.3-4), [`RFC5036-3.5.3-8`](#rfc5036-3.5.3-8), [`RFC5036-3.5.3-10`](#rfc5036-3.5.3-10), [`RFC5036-3.5.3-11`](#rfc5036-3.5.3-11), [`RFC5036-3.5.3-12`](#rfc5036-3.5.3-12), [`RFC5036-3.5.3-13`](#rfc5036-3.5.3-13), [`RFC5036-3.5.3-14`](#rfc5036-3.5.3-14), [`RFC5036-3.5.7-1`](#rfc5036-3.5.7-1), [`RFC5036-3.5.8.1-1`](#rfc5036-3.5.8.1-1), [`RFC5036-3.5.8.1-2`](#rfc5036-3.5.8.1-2), [`RFC5036-3.5.8.1-3`](#rfc5036-3.5.8.1-3), [`RFC5036-3.5.8.1-4`](#rfc5036-3.5.8.1-4), [`RFC5036-3.5.9.1-1`](#rfc5036-3.5.9.1-1), [`RFC5036-3.5.9.1-2`](#rfc5036-3.5.9.1-2), [`RFC5036-3.5.9.1-3`](#rfc5036-3.5.9.1-3), [`RFC5036-3.5.11.1-1`](#rfc5036-3.5.11.1-1), [`RFC5036-3.6.1.1-1`](#rfc5036-3.6.1.1-1), [`RFC5036-3.6.1.2-1`](#rfc5036-3.6.1.2-1), [`RFC5036-A.1.2-1`](#rfc5036-a.1.2-1), [`RFC5036-A.1.7-1`](#rfc5036-a.1.7-1), [`RFC5036-A.1-1`](#rfc5036-a.1-1)

## Figures

- **MUST bar**: Ze verified 32, Not built 59
- **Overview bar**: Ze MUST verified 32, Not assessed 3, Not built 60

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 91 |
| MUST rows kept (the MUST bar) | 91 |
| Ze verified | 32 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 59 |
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
| SHOULD not assessed | 3 |
| SHOULD not built | 1 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc5036.json](../../../../../data/rfc/rfc5036.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5036-x-1` | Two octet unsigned integer containing the version number of the protocol. This version of the specification specifies LDP protocol version 1. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC5036PDUVersionOneAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L135). **negative:** `unit/verify` [`TestRFC5036PDUVersionOtherRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L162) |
| `RFC5036-x-2` | This field is reserved. It MUST be set to zero on transmission and ignored on receipt. (§3.5.2) | MUST | 3.5.2 | **positive:** `unit/verify` [`TestRFC5036HelloReservedBitsZeroOnTransmit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L187). **negative:** `unit/verify` [`TestRFC5036HelloReservedBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L209) |
| `RFC5036-x-3` | Two octet unsigned integer containing the version number of the protocol. This version of the specification specifies LDP protocol version 1. (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036InitProtocolVersionOne`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L232). **negative:** `unit/verify` [`TestRFC5036InitProtocolVersionOtherRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L266) |
| `RFC5036-2.5.1-1` | After the connection is established, if LSR1 is playing the active role, it initiates negotiation of session parameters by sending an Initialization message to LSR2. (§2.5.3) | MUST | 2.5.3 | **positive:** `unit/verify` [`TestRFC5036ActiveRoleInitiatesNegotiation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L98). **negative:** `unit/verify` [`TestRFC5036SessionNotOperationalWithoutOwnInit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L437) |
| `RFC5036-2.5.3-1` | An LSR MUST arrange that its peer receive an LDP message from it at least every KeepAlive Time period. Any LDP protocol message will do but, in circumstances where no other LDP protocol messages have been sent within the period, a KeepAlive message MUST be sent. (§3.5.4.1) | MUST | 3.5.4.1 | **positive:** `unit/verify` [`TestRFC5036KeepalivesSentPeriodically`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L533). **negative:** `unit/verify` [`TestRFC5036KeepalivePacingFollowsNegotiatedTime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L406) |
| `RFC5036-2.6.1.2-1` | Whenever an LSR breaks the binding between a label and a FEC, it MUST withdraw the FEC label mapping from all LDP peers to which it has previously sent the mapping. (§A) | MUST | A | **positive:** no positive test. **negative:** no negative test. **{gap}:** the encoder and sender exist (internal/plugins/ldp/session.go:326 SendLabelWithdraw, internal/plugins/ldp/wire.go:499 EncodeLabelWithdraw) but nothing invokes them -- a local binding is created once in OnStarted (internal/plugins/ldp/register.go:312) and released only by RemovePop at engine exit (internal/plugins/ldp/register.go:380), so no Label Withdraw ever reaches the wire |
| `RFC5036-2.6.1.3-1` | An LSR that receives a Label Withdraw message MUST respond with a Label Release message. (§3.5.10.1) | MUST | 3.5.10.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the withdraw handler drops the binding and reconciles forwarding without replying (internal/plugins/ldp/register.go:821 the onWithdraw callback, internal/plugins/ldp/fib.go:48 withdrawRemoteBinding); MsgTypeLabelRelease has no encoder and an inbound one is discarded at internal/plugins/ldp/session.go:463 |
| `RFC5036-2.5.1-2` | The receiving LSR MUST calculate the value of the KeepAlive Timer by using the smaller of its proposed KeepAlive Time and the KeepAlive Time received in the PDU. (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036KeepaliveNegotiationAdoptsLower`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L470). **negative:** `unit/verify` [`TestRFC5036KeepaliveNegotiationRefusesHigher`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L490) |
| `RFC5036-3.5.3-1` | Two octet unsigned non zero integer that indicates the number of seconds that the sending LSR proposes for the value of the KeepAlive Time. (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036InitNonZeroKeepaliveTimeAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L327). **positive:** `unit/verify` [`TestSessionKeepaliveBoundaries`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_proposal_test.go#L27). **negative:** `unit/verify` [`TestRFC5036InitZeroKeepaliveTimeRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L365) |
| `RFC5036-2.5.1-3` | Next LSR1 checks whether the session parameters proposed in the message are acceptable. If they are, LSR1 replies with an Initialization message of its own to propose the parameters it wishes to use and a KeepAlive message to signal acceptance of LSR2's parameters. (§2.5.3) | MUST | 2.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze has no passive role. startSessionForAdj (internal/plugins/ldp/register.go) dials every session and nothing listens on TCP port 646, so ze never receives an Initialization before it has sent its own and never replies with one. The active role's reply, a KeepAlive to an acceptable Initialization, is RFC5036-2.5.3-5 |
| `RFC5036-2.5.3-5` | If LSR1 receives an Initialization message, it checks whether the session parameters are acceptable. If so, it replies with a KeepAlive message. (§2.5.3) | MUST | 2.5.3 | **positive:** `unit/verify` [`TestRFC5036ActiveRoleAcceptableInitAnsweredWithKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L129). **negative:** `unit/verify` [`TestRFC5036ActiveRoleNoKeepAliveWithoutAcceptableInit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L159) |
| `RFC5036-2.5.3-6` | If the session parameters are unacceptable, LSR1 sends a Session Rejected/Parameters Error Notification message and closes the connection. (§2.5.3) | MUST | 2.5.3 | **positive:** `unit/verify` [`TestRFC5036ActiveRoleUnacceptableInitRejectedAndClosed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L192). **negative:** `unit/verify` [`TestRFC5036ActiveRoleAcceptableInitKeepsConnection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L242) |
| `RFC5036-2.5.3-7` | If the parameters are not acceptable, LSR1 responds by sending a Session Rejected/Parameters Error Notification message and closing the TCP connection. (§2.5.3) | MUST | 2.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** this is the passive role's step, and ze has no passive role: startSessionForAdj (internal/plugins/ldp/register.go) dials every session and nothing listens on TCP port 646, so no Initialization reaches ze on a connection the peer opened. The active role's refusal is RFC5036-2.5.3-6 |
| `RFC5036-2.5.3-8` | If LSR1 receives a KeepAlive message, LSR2 has accepted its proposed session parameters. (§2.5.3) | MUST | 2.5.3 | **positive:** `unit/verify` [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L13). **negative:** `unit/verify` [`TestRFC5036OpenReceivedWaitsForPeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L39) |
| `RFC5036-2.5.3-9` | When LSR1 has received both an acceptable Initialization message and a KeepAlive message, the session is operational from LSR1's point of view. (§2.5.3) | MUST | 2.5.3 | **positive:** `unit/verify` [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L15). **negative:** `unit/verify` [`TestRFC5036KeepAliveWithoutPeerInitializationNeverEstablishes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L56). **negative:** `unit/verify` [`TestRFC5036OpenReceivedWaitsForPeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L41) |
| `RFC5036-2.5.4-1` | OPENREC Receive KeepAlive msg OPERATIONAL Receive Any other LDP msg NON EXISTENT Action: Transmit Error Notification msg (NAK) and close transport connection (§2.5.4) | MUST | 2.5.4 | **positive:** `unit/verify` [`TestRFC5036OpenReceivedOtherMessageRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L89). **negative:** `unit/verify` [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L17) |
| `RFC5036-2.5.4-2` | OPENSENT Receive acceptable OPENREC Initialization msg Action: Transmit KeepAlive msg Receive Any other LDP msg NON EXISTENT Action: Transmit Error Notification msg (NAK) and close transport connection (§2.5.4) | MUST | 2.5.4 | **positive:** `unit/verify` [`TestRFC5036OpenSentOtherMessageRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L101). **negative:** `unit/verify` [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L19) |
| `RFC5036-2.5.4-3` | Timeout NON EXISTENT Action: Transmit Shutdown msg and close transport connection (§2.5.4) | MUST | 2.5.4 | **positive:** `unit/verify` [`TestReadLoopKeepaliveExpirySendsFatalNotification`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_expiry_test.go#L260). **positive:** `unit/verify` [`TestRunSessionKeepaliveExpiryNotifiesThenCloses`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_expiry_test.go#L457). **negative:** `unit/verify` [`TestReadLoopKeepaliveTrafficRestartsTimer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_expiry_test.go#L286) |
| `RFC5036-3.5.2-1` | A value of 0 means use the default, which is 15 seconds for Link Hellos and 45 seconds for Targeted Hellos. (§3.5.2) | MUST | 3.5.2 | **positive:** `unit/verify` [`TestRFC5036HelloHoldTimeZeroUsesDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L596). **negative:** `unit/verify` [`TestRFC5036HelloHoldTimeNonZeroNotDefaulted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L636) |
| `RFC5036-2.5.1-4` | If LSR1 receives an Initialization message, it attempts to match the LDP Identifier carried by the message PDU with a Hello adjacency. (§2.5.3) | MUST | 2.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** handleInit overwrites the expected peer LSR ID with whatever the PDU header carried (internal/plugins/ldp/session.go:508 `s.peerLSRID = peerLSRID`) instead of comparing it to the value learned from the Hello, and the Receiver LSR ID decoded from the Common Session Parameters TLV (internal/plugins/ldp/wire.go:338) is never compared to the local LSR ID |
| `RFC5036-2.5.3-2` | If an LSR encounters a condition requiring it to notify its peer with advisory or error information, it sends the peer a Notification message containing a Status TLV that encodes the information and optionally additional TLVs that provide more information about the condition. If the condition is one that is a fatal error, the Status Code carried in the Notification will indicate that. (§3.5.1.1) | MUST | 3.5.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** partly met. An unacceptable Initialization is NAK'd by rejectInit, and processMessages sends fatal Shutdown for every unexpected complete message type in OPENSENT/OPENREC. KeepAlive Timer expiry now sends the fatal KeepAlive Timer Expired Notification (keepaliveTimerExpired, internal/plugins/ldp/session.go; the OPERATIONAL Timeout transition is gated as RFC5036-2.5.4-3). A Generic Label TLV that holds no 20-bit label sends the fatal Malformed TLV Value Notification (refuseMalformedTLV, internal/plugins/ldp/session.go). Every other decoding error outside those state checks still returns an error and closes with no Notification in ReadLoop and processMessages |
| `RFC5036-2.7-1` | To retrieve the label, the LSR must be able to map the next hop address for the prefix to an LDP Identifier. Similarly, when the LSR learns a label for a prefix from an LDP peer, it must be able to determine whether that peer is currently a next hop for the prefix to determine whether it needs to start using the newly learned label when forwarding packets that match the prefix. To make that decision, the LSR must be able to map an LDP Identifier to the peer's addresses to check whether any are a next hop for the prefix. To enable LSRs to map between a peer LDP Identifier and the peer's addresses, LSRs advertise their addresses using LDP Address and Withdraw Address messages. (§2.7) | MUST | 2.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze decodes Address messages but never sends one; plan/post-release/features/spec-ldp-address-advertisement.md |
| `RFC5036-3.5.1-1` | If the condition is one that is a fatal error, the Status Code carried in the Notification will indicate that. In this case, after sending the Notification message the LSR SHOULD terminate the LDP session by closing the session TCP connection and discard all state associated with the session, including all label-FEC bindings learned via the session. (§3.5.1.1) | SHOULD | 3.5.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** partly met. An unacceptable Initialization and an unexpected complete message type in OPENSENT/OPENREC receive fatal Notifications; processMessages then returns an error, ReadLoop ends and runSession closes. KeepAlive Timer expiry sends the fatal KeepAlive Timer Expired Notification and then closes. A Generic Label TLV that holds no 20-bit label sends the fatal Malformed TLV Value Notification and then closes. Every other decoding error outside the initialization type checks still sends no Notification, leaving the same remaining cause as RFC5036-2.5.3-2 |
| `RFC5036-2.9-1` | This section specifies a mechanism to protect against the introduction of spoofed TCP segments into LDP session connection streams. The use of this mechanism MUST be supported as a configurable option. (§2.9) | MUST | 2.9 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze reads no LDP password and sets no TCP_MD5SIG; plan/pre-release/spec-ldp-md5-authentication.md |
| `RFC5036-2.6.1.1-1` | When using independent LSP control, each LSR may advertise label mappings to its neighbors at any time it desires. For example, when operating in independent Downstream on Demand mode, an LSR may answer requests for label mappings immediately, without waiting for a label mapping from the next hop. When operating in independent Downstream Unsolicited mode, an LSR may advertise a label mapping for a FEC to its neighbors whenever it is prepared to label-switch that FEC. (§2.6.1.1) | MAY | 2.6.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC5036-2.8-1` | Loop Detection is a configurable option that provides a mechanism for finding looping LSPs and for preventing Label Request messages from looping in the presence of non-merge capable LSRs. The mechanism makes use of Path Vector and Hop Count TLVs carried by Label Request and Label Mapping messages. (§2.8) | MAY | 2.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC5036-2.4.1-1` | LDP sessions between non-directly connected LSRs are supported by LDP Extended Discovery. (§2.4.2) | MAY | 2.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC5036-2.5.3-3` | An LSR MUST throttle its session setup retry attempts with an exponential backoff in situations where Initialization messages are being NAK'd (§2.5.3) | MUST | 2.5.3 | **positive:** `unit/verify` [`TestRFC5036SetupRetryBackoffGrows`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L322). **negative:** `unit/verify` [`TestRFC5036SetupRetryRefusedInsideDelay`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L346) |
| `RFC5036-2.5.3-4` | The session establishment setup attempt following a NAK'd Initialization message MUST be delayed no less than 15 seconds, and subsequent delays MUST grow to a maximum delay of no less than 2 minutes (§2.5.3) | MUST | 2.5.3 | **positive:** `unit/verify` [`TestRFC5036SetupRetryBackoffGrows`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L324). **negative:** `unit/verify` [`TestRFC5036SetupRetryRefusedInsideDelay`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L348) |
| `RFC5036-2.5.2-1` | An LSR MUST advertise the same transport address in all Hellos that advertise the same label space (§2.5.2) | MUST | 2.5.2 | **positive:** `unit/verify` [`TestRFC5036HellosCarryOneTransportAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L491). **negative:** `unit/verify` [`TestRFC5036HelloTransportAddressNeverFollowsTheSocket`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L509) |
| `RFC5036-2.6.1.2-2` | For each FEC for which the LSR is not the egress and no mapping exists, the LSR MUST wait until a label from a downstream LSR is received before mapping the FEC and passing corresponding labels to upstream LSRs. (§2.6.1.2) | MUST | 2.6.1.2 | **positive:** `unit/verify` [`TestRFC5036EgressFECMappedWithoutWaiting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L471). **negative:** `unit/verify` [`TestRFC5036NonEgressFECNotMappedBeforeDownstreamLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L500) |
| `RFC5036-2.8.1-1` | - The Label Request message MUST include a Hop Count TLV. (§2.8.1) | MUST | 2.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.1-2` | - If R is sending the Label Request because it is a FEC ingress, it MUST include a Hop Count TLV with hop count value 1. (§2.8.1) | MUST | 2.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.1-3` | - If R is sending the Label Request as a result of having received a Label Request from an upstream LSR, and if the received Label Request contains a Hop Count TLV, R MUST increment the received hop count value by 1 and MUST pass the resulting value in a Hop Count TLV to its next hop along with the Label Request message. (§2.8.1) | MUST | 2.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.1-4` | - If R is sending the Label Request because it is a FEC ingress, then if R is non-merge capable, it MUST include a Path Vector TLV of length 1 containing its own LSR Id. (§2.8.1) | MUST | 2.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.1-5` | R MUST add its own LSR Id to the Path Vector, and MUST pass the resulting Path Vector to its next hop along with the Label Request message. (§2.8.1) | MUST | 2.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.1-6` | If the Label Request contains no Path Vector TLV, R MUST include a Path Vector TLV of length 1 containing its own LSR Id. (§2.8.1) | MUST | 2.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.1-7` | When R detects a loop, it MUST send a Loop Detected Notification message to the source of the Label Request message and drop the Label Request message. (§2.8.1) | MUST | 2.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-1` | The rules that govern the use of the Hop Count TLV in Label Mapping messages sent by an LSR R when Loop Detection is enabled are the following: - R MUST include a Hop Count TLV. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-2` | - If R is the egress, the hop count value MUST be 1. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-3` | If the Label Mapping message is being sent to propagate a Label Mapping message received from the next hop to an upstream peer, the hop count value MUST be determined as follows: (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-4` | o If R is a member of the edge set of an LSR domain whose LSRs do not perform 'TTL-decrement' (e.g., an ATM LSR domain or a Frame Relay LSR domain) and the upstream peer is within that domain, R MUST reset the hop count to 1 before propagating the message. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-5` | Otherwise, R MUST increment the hop count received from the next hop before propagating the message. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-6` | - If the Label Mapping message is not being sent to propagate a Label Mapping message, the hop count value MUST be the result of incrementing R's current knowledge of the hop count learned from previous Label Mapping messages. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-7` | - If R is sending the Label Mapping message to propagate a Label Mapping message received from the next hop to an upstream peer, then: o If R is merge capable and if R has not previously sent a Label Mapping message to the upstream peer, then it MUST include a Path Vector TLV. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-8` | o If the received message contains an unknown hop count, then R MUST include a Path Vector TLV. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-9` | o If R has previously sent a Label Mapping message to the upstream peer, then it MUST include a Path Vector TLV if the received message reports an LSP hop count increase, a change in hop count from unknown to known, or a change from known to unknown. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-10` | o If the received Label Mapping message included a Path Vector, the Path Vector sent upstream MUST be the result of adding R's LSR Id to the received Path Vector. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-11` | o If the received message had no Path Vector, the Path Vector sent upstream MUST be a Path Vector of length 1 containing R's LSR Id. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-12` | - If the Label Mapping message is not being sent to propagate a received message upstream, the Label Mapping message MUST include a Path Vector of length 1 containing R's LSR Id. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-2.8.2-13` | When R detects a loop, it MUST stop using the label for forwarding, drop the Label Mapping message, and signal Loop Detected status to the source of the Label Mapping message. (§2.8.2) | MUST | 2.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.1-1` | The first four octets identify the LSR and MUST be a globally unique value. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC5036DistinctLSRIDFormsAdjacency`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L373). **negative:** `unit/verify` [`TestRFC5036OwnLSRIDFormsNoAdjacency`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L441) |
| `RFC5036-3.3-1` | Upon receipt of an unknown TLV, if U is clear (=0), a notification MUST be returned to the message originator and the entire message MUST be ignored; if U is set (=1), the unknown TLV MUST be silently ignored and the rest of the message processed as if the unknown TLV did not exist. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestRFC5036UnknownTLVWithUBitSetIsSkipped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L99). **negative:** `unit/verify` [`TestLDPInitUnknownTLVUClearNotifies`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_init_unknown_tlv_test.go#L26). **negative:** `unit/verify` [`TestRFC5036UnknownTLVWithUBitClearIsRefused`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L128) |
| `RFC5036-3.4.2.2-1` | It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.4.2.2) | MUST | 3.4.2.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.4.2.2-2` | If the VCI is less than 16-bits, it SHOULD be right justified in the field and the preceding bits MUST be set to 0. (§3.4.2.2) | MUST | 3.4.2.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.4.2.2-3` | If Virtual Path switching is indicated in the V-bits field, then this field MUST be ignored by the receiver and set to 0 by the sender. (§3.4.2.2) | MUST | 3.4.2.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.4.2.3-1` | This field is reserved. It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.4.2.3) | MUST | 3.4.2.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.4.4.1-1` | If an LSR receives a message containing a Hop Count TLV, it MUST check the hop count value to determine whether the hop count has exceeded its configured maximum allowable value (§3.4.4.1) | MUST | 3.4.4.1 | **positive:** `unit/verify` [`TestRFC5036HopCountWithinMaximumIsApplied`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L174). **negative:** `unit/verify` [`TestRFC5036HopCountAboveMaximumDrawsLoopDetected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L203) |
| `RFC5036-3.4.4.1-2` | If so, it MUST behave as if the containing message has traversed a loop by sending a Notification message signaling Loop Detected in reply to the sender of the message. (§3.4.4.1) | MUST | 3.4.4.1 | **positive:** `unit/verify` [`TestRFC5036HopCountAboveMaximumDrawsLoopDetected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L206). **negative:** `unit/verify` [`TestRFC5036HopCountWithinMaximumIsApplied`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L177) |
| `RFC5036-3.4.4.1-3` | If Loop Detection is configured, the LSR MUST follow the procedures specified in Section "Loop Detection". (§3.4.4.1) | MUST | 3.4.4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.4.5.1.1-1` | An LSR that receives a Path Vector in a Label Request message MUST perform the procedures described in Section "Loop Detection". (§3.4.5.1.1) | MUST | 3.4.5.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.4.5.1.1-2` | If the LSR detects a loop, it MUST reject the Label Request message. (§3.4.5.1.1) | MUST | 3.4.5.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.4.5.1.1-3` | If the LSR detects a loop, it MUST reject the Label Request message. The LSR MUST: 1. Transmit a Notification message to the sending LSR signaling "Loop Detected". 2. Not propagate the Label Request message further. (§3.4.5.1.1) | MUST | 3.4.5.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.4.5.1.2-1` | An LSR that receives a Path Vector in a Label Mapping message MUST perform the procedures described in Section "Loop Detection". (§3.4.5.1.2) | MUST | 3.4.5.1.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.4.5.1.2-2` | If the LSR detects a loop, it MUST reject the Label Mapping message in order to prevent a forwarding loop. (§3.4.5.1.2) | MUST | 3.4.5.1.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.4.5.1.2-3` | If the LSR detects a loop, it MUST reject the Label Mapping message in order to prevent a forwarding loop. The LSR MUST: 1. Transmit a Label Release message carrying a Status TLV to the sending LSR to signal "Loop Detected". 2. Not propagate the message further. 3. Check whether the Label Mapping message is for an existing LSP. If so, the LSR must unsplice any upstream labels that are spliced to the downstream label for the FEC. (§3.4.5.1.2) | MUST | 3.4.5.1.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| `RFC5036-3.5-1` | For messages that have required parameters, the required parameters MUST appear in the order specified by the individual message specifications (§3.5) | MUST | 3.5 | **positive:** `unit/verify` [`TestRFC5036RequiredParametersInSpecifiedOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L334). **negative:** no negative test. **{single-polarity}:** the obligation binds the sender and ze's encoders take no input that could reorder the mandatory parameters, so no violating input exists to refuse |
| `RFC5036-3.5.3-2` | If the session is for a label-controlled ATM link or a label-controlled Frame Relay link, then Downstream on Demand MUST be used (§3.5.3) | MUST | 3.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.5.3-3` | Otherwise, Downstream Unsolicited MUST be used (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036InitProposesDownstreamUnsolicited`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L83). **negative:** `unit/verify` [`TestRFC5036InitOnDemandProposalKeepsDownstreamUnsolicited`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L103) |
| `RFC5036-3.5.3-4` | If the label advertisement discipline determined in this way is unacceptable to an LSR, it MUST send a Session Rejected/Parameters Advertisement Mode Notification message in response to the Initialization message and not establish the session (§3.5.3) | MUST | 3.5.3 | **positive:** no positive test. **negative:** `unit/verify` [`TestRFC5036InitOnDemandProposalKeepsDownstreamUnsolicited`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L107). **{single-polarity}:** Downstream Unsolicited is the only discipline ze runs and it is always acceptable, so no unacceptable advertisement mode exists to reject |
| `RFC5036-3.5.3-5` | The configured maximum Path Vector length. MUST be 0 if Loop Detection is disabled (D = 0). (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036InitPathVectorLimitZeroWithoutLoopDetection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L149). **negative:** `unit/verify` [`TestRFC5036EncodeInitDropsPathVectorLimitWithoutLoopDetection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L165) |
| `RFC5036-3.5.3-6` | This field is reserved. It MUST be set to zero on transmission and ignored on receipt. (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036InitReservedBitsZeroOnTransmission`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L201). **negative:** `unit/verify` [`TestRFC5036InitReservedBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L215) |
| `RFC5036-3.5.3-7` | The receiving LSR MUST calculate the maximum PDU length for the session by using the smaller of its and its peer's proposals for Max PDU Length (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036InitMaxPDULengthTakesTheSmallerProposal`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L252). **negative:** `unit/verify` [`TestRFC5036InitMaxPDULengthNeverRaisedAboveOwnProposal`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L309) |
| `RFC5036-3.5.3-8` | If the maximum PDU length determined this way is unacceptable to an LSR, it MUST send a Session Rejected/Parameters Max PDU Length Notification message in response to the Initialization message and not establish the session (§3.5.3) | MUST | 3.5.3 | **positive:** no positive test. **negative:** `unit/verify` [`TestRFC5036InitMaxPDULengthTakesTheSmallerProposal`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L255). **{single-polarity}:** ze accepts every Max PDU Length by taking the smaller of the two proposals, so no unacceptable value exists to reject |
| `RFC5036-3.5.3-9` | If there is no matching Hello adjacency, the LSR MUST send a Session Rejected/No Hello Notification message in response to the Initialization message and not establish the session. (§3.5.3) | MUST | 3.5.3 | **positive:** `unit/verify` [`TestRFC5036InitFromHelloAdjacencyAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L249). **negative:** `unit/verify` [`TestRFC5036InitWithoutHelloAdjacencyRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L270) |
| `RFC5036-3.5.3-10` | A receiving LSR MUST calculate the intersection between the received range and its own supported label range. (§3.5.3) | MUST | 3.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.5.3-11` | LSRs MUST NOT establish a session with neighbors for which the intersection of ranges is NULL. (§3.5.3) | MUST NOT | 3.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.5.3-12` | In this case, the LSR MUST send a Session Rejected/Parameters Label Range Notification message in response to the Initialization message and not establish the session. (§3.5.3) | MUST | 3.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.5.3-13` | This field is reserved. It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.5.3) | MUST | 3.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.5.3-14` | When peer LSRs are connected indirectly by means of an ATM VP, the sending LSR SHOULD set the Minimum and Maximum VPI fields to 0, and the receiving LSR MUST ignore the Minimum and Maximum VPI fields. (§3.5.3) | MUST | 3.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| `RFC5036-3.5.4.1-1` | An LSR MUST arrange that its peer receive an LDP message from it at least every KeepAlive Time period (§3.5.4.1) | MUST | 3.5.4.1 | **positive:** `unit/verify` [`TestRFC5036PeerHearsFromZeWithinKeepaliveTime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L379). **negative:** `unit/verify` [`TestRFC5036KeepalivePacingFollowsNegotiatedTime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L403) |
| `RFC5036-3.5.7-1` | Label Request Message ID If this Label Mapping message is a response to a Label Request message, it MUST include the Label Request Message ID optional parameter. (§3.5.7) | MUST | 3.5.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.8.1-1` | Unless its routing table includes an entry that exactly matches the requested Prefix, the LSR MUST respond with a No Route Notification message. (§3.5.8.1) | MUST | 3.5.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.8.1-2` | When the receiving LSR responds with a Label Mapping message, the mapping message MUST include a Label Request/Returned Message ID TLV optional parameter that includes the message ID of the Label Request message. (§3.5.8.1) | MUST | 3.5.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.8.1-3` | When resources become available, the LSR MUST notify the requesting LSR by sending a Notification message with the Label Resources Available Status Code. (§3.5.8.1) | MUST | 3.5.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.8.1-4` | An LSR that receives a No Label Resources response to a Label Request message MUST NOT issue further Label Request messages until it receives a Notification message with the Label Resources Available Status Code (§3.5.8.1) | MUST NOT | 3.5.8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.9.1-1` | When an LSR receives a Label Abort Request message, if it has not previously responded to the Label Request being aborted with a Label Mapping message or some other Notification message, it MUST acknowledge the abort by responding with a Label Request Aborted Notification message (§3.5.9.1) | MUST | 3.5.9.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.9.1-2` | The Notification MUST include a Label Request Message ID TLV that carries the message ID of the aborted Label Request message. (§3.5.9.1) | MUST | 3.5.9.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.9.1-3` | An LSR receiving a Label Abort Request message MUST process it immediately, regardless of the downstream state of the LSP, responding with a Label Request Aborted Notification or ignoring it, as appropriate (§3.5.9.1) | MUST | 3.5.9.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.5.11.1-1` | An LSR transmits a Label Release message to a peer when it no longer needs a label previously received from or requested of that peer. An LSR MUST transmit a Label Release message under any of the following conditions: 1. The LSR that sent the label mapping is no longer the next hop for the mapped FEC, and the LSR is configured for conservative operation. 2. The LSR receives a label mapping from an LSR that is not the next hop for the FEC, and the LSR is configured for conservative operation. 3. The LSR receives a Label Withdraw message. (§3.5.11.1) | MUST | 3.5.11.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-3.6.1.1-1` | Implementations that support vendor-private TLVs MUST support a user-accessible configuration interface that causes the U-bit to be set on all transmitted vendor-private TLVs; this requirement MAY be satisfied by a user-accessible configuration interface that prevents transmission of all vendor-private TLVs for which the U- bit is clear. (§3.6.1.1) | MUST | 3.6.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze encodes no vendor-private TLV or message, so no U-bit configuration interface exists; plan/spec-ldp-vendor-private-tlvs.md |
| `RFC5036-3.6.1.2-1` | Implementations that support Vendor-Private messages MUST support a user-accessible configuration interface that causes the U-bit to be set on all transmitted Vendor-Private messages; this requirement MAY be satisfied by a user-accessible configuration interface that prevents transmission of all Vendor-Private messages for which the U-bit is clear. (§3.6.1.2) | MUST | 3.6.1.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze encodes no vendor-private TLV or message, so no U-bit configuration interface exists; plan/spec-ldp-vendor-private-tlvs.md |
| `RFC5036-A.1.2-1` | An LSR operating in Downstream Unsolicited mode MUST process any Label Request messages it receives (§A.1.2) | MUST | A.1.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-A.1.7-1` | Regardless of the Label Request procedure in use by the LSR, it MUST send a label request if the conditions in NH.13 hold (§A.1.7) | MUST | A.1.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| `RFC5036-A.1-1` | The requirement on an LDP implementation is that its event handling must have the effect specified by the algorithms. That is, an implementation need not follow exactly the steps specified by the algorithms as long as the effect is identical. (§A.1) | MUST | A.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements the Downstream Unsolicited, liberal-retention, independent-control subset and none of the Label Request, Release or Abort algorithms; plan/post-release/features/spec-ldp-label-request-path.md |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC5036-2.6.1.2-1`](#rfc5036-2.6.1.2-1) Whenever an LSR breaks the binding between a label and a FEC, it MUST withdraw the FEC label mapping from all LDP peers to which it has previously sent the mapping. (§A) | {gap}, no test | the encoder and sender exist (internal/plugins/ldp/session.go:326 SendLabelWithdraw, internal/plugins/ldp/wire.go:499 EncodeLabelWithdraw) but nothing invokes them -- a local binding is created once in OnStarted (internal/plugins/ldp/register.go:312) and released only by RemovePop at engine exit (internal/plugins/ldp/register.go:380), so no Label Withdraw ever reaches the wire |
| [`RFC5036-2.6.1.3-1`](#rfc5036-2.6.1.3-1) An LSR that receives a Label Withdraw message MUST respond with a Label Release message. (§3.5.10.1) | {gap}, no test | the withdraw handler drops the binding and reconciles forwarding without replying (internal/plugins/ldp/register.go:821 the onWithdraw callback, internal/plugins/ldp/fib.go:48 withdrawRemoteBinding); MsgTypeLabelRelease has no encoder and an inbound one is discarded at internal/plugins/ldp/session.go:463 |
| [`RFC5036-2.5.1-3`](#rfc5036-2.5.1-3) Next LSR1 checks whether the session parameters proposed in the message are acceptable. If they are, LSR1 replies with an Initialization message of its own to propose the parameters it wishes to use and a KeepAlive message to signal acceptance of LSR2's parameters. (§2.5.3) | {gap}, no test | ze has no passive role. startSessionForAdj (internal/plugins/ldp/register.go) dials every session and nothing listens on TCP port 646, so ze never receives an Initialization before it has sent its own and never replies with one. The active role's reply, a KeepAlive to an acceptable Initialization, is RFC5036-2.5.3-5 |
| [`RFC5036-2.5.3-7`](#rfc5036-2.5.3-7) If the parameters are not acceptable, LSR1 responds by sending a Session Rejected/Parameters Error Notification message and closing the TCP connection. (§2.5.3) | {gap}, no test | this is the passive role's step, and ze has no passive role: startSessionForAdj (internal/plugins/ldp/register.go) dials every session and nothing listens on TCP port 646, so no Initialization reaches ze on a connection the peer opened. The active role's refusal is RFC5036-2.5.3-6 |
| [`RFC5036-2.5.1-4`](#rfc5036-2.5.1-4) If LSR1 receives an Initialization message, it attempts to match the LDP Identifier carried by the message PDU with a Hello adjacency. (§2.5.3) | {gap}, no test | handleInit overwrites the expected peer LSR ID with whatever the PDU header carried (internal/plugins/ldp/session.go:508 `s.peerLSRID = peerLSRID`) instead of comparing it to the value learned from the Hello, and the Receiver LSR ID decoded from the Common Session Parameters TLV (internal/plugins/ldp/wire.go:338) is never compared to the local LSR ID |
| [`RFC5036-2.5.3-2`](#rfc5036-2.5.3-2) If an LSR encounters a condition requiring it to notify its peer with advisory or error information, it sends the peer a Notification message containing a Status TLV that encodes the information and optionally additional TLVs that provide more information about the condition. If the condition is one that is a fatal error, the Status Code carried in the Notification will indicate that. (§3.5.1.1) | {gap}, no test | partly met. An unacceptable Initialization is NAK'd by rejectInit, and processMessages sends fatal Shutdown for every unexpected complete message type in OPENSENT/OPENREC. KeepAlive Timer expiry now sends the fatal KeepAlive Timer Expired Notification (keepaliveTimerExpired, internal/plugins/ldp/session.go; the OPERATIONAL Timeout transition is gated as RFC5036-2.5.4-3). A Generic Label TLV that holds no 20-bit label sends the fatal Malformed TLV Value Notification (refuseMalformedTLV, internal/plugins/ldp/session.go). Every other decoding error outside those state checks still returns an error and closes with no Notification in ReadLoop and processMessages |
| [`RFC5036-2.7-1`](#rfc5036-2.7-1) To retrieve the label, the LSR must be able to map the next hop address for the prefix to an LDP Identifier. Similarly, when the LSR learns a label for a prefix from an LDP peer, it must be able to determine whether that peer is currently a next hop for the prefix to determine whether it needs to start using the newly learned label when forwarding packets that match the prefix. To make that decision, the LSR must be able to map an LDP Identifier to the peer's addresses to check whether any are a next hop for the prefix. To enable LSRs to map between a peer LDP Identifier and the peer's addresses, LSRs advertise their addresses using LDP Address and Withdraw Address messages. (§2.7) | {gap}, no test | ze decodes Address messages but never sends one; plan/post-release/features/spec-ldp-address-advertisement.md |
| [`RFC5036-3.5.1-1`](#rfc5036-3.5.1-1) If the condition is one that is a fatal error, the Status Code carried in the Notification will indicate that. In this case, after sending the Notification message the LSR SHOULD terminate the LDP session by closing the session TCP connection and discard all state associated with the session, including all label-FEC bindings learned via the session. (§3.5.1.1) | {gap} | partly met. An unacceptable Initialization and an unexpected complete message type in OPENSENT/OPENREC receive fatal Notifications; processMessages then returns an error, ReadLoop ends and runSession closes. KeepAlive Timer expiry sends the fatal KeepAlive Timer Expired Notification and then closes. A Generic Label TLV that holds no 20-bit label sends the fatal Malformed TLV Value Notification and then closes. Every other decoding error outside the initialization type checks still sends no Notification, leaving the same remaining cause as RFC5036-2.5.3-2 |
| [`RFC5036-2.9-1`](#rfc5036-2.9-1) This section specifies a mechanism to protect against the introduction of spoofed TCP segments into LDP session connection streams. The use of this mechanism MUST be supported as a configurable option. (§2.9) | {gap}, no test | ze reads no LDP password and sets no TCP_MD5SIG; plan/pre-release/spec-ldp-md5-authentication.md |
| [`RFC5036-2.8.1-1`](#rfc5036-2.8.1-1) - The Label Request message MUST include a Hop Count TLV. (§2.8.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.1-2`](#rfc5036-2.8.1-2) - If R is sending the Label Request because it is a FEC ingress, it MUST include a Hop Count TLV with hop count value 1. (§2.8.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.1-3`](#rfc5036-2.8.1-3) - If R is sending the Label Request as a result of having received a Label Request from an upstream LSR, and if the received Label Request contains a Hop Count TLV, R MUST increment the received hop count value by 1 and MUST pass the resulting value in a Hop Count TLV to its next hop along with the Label Request message. (§2.8.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.1-4`](#rfc5036-2.8.1-4) - If R is sending the Label Request because it is a FEC ingress, then if R is non-merge capable, it MUST include a Path Vector TLV of length 1 containing its own LSR Id. (§2.8.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.1-5`](#rfc5036-2.8.1-5) R MUST add its own LSR Id to the Path Vector, and MUST pass the resulting Path Vector to its next hop along with the Label Request message. (§2.8.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.1-6`](#rfc5036-2.8.1-6) If the Label Request contains no Path Vector TLV, R MUST include a Path Vector TLV of length 1 containing its own LSR Id. (§2.8.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.1-7`](#rfc5036-2.8.1-7) When R detects a loop, it MUST send a Loop Detected Notification message to the source of the Label Request message and drop the Label Request message. (§2.8.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-1`](#rfc5036-2.8.2-1) The rules that govern the use of the Hop Count TLV in Label Mapping messages sent by an LSR R when Loop Detection is enabled are the following: - R MUST include a Hop Count TLV. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-2`](#rfc5036-2.8.2-2) - If R is the egress, the hop count value MUST be 1. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-3`](#rfc5036-2.8.2-3) If the Label Mapping message is being sent to propagate a Label Mapping message received from the next hop to an upstream peer, the hop count value MUST be determined as follows: (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-4`](#rfc5036-2.8.2-4) o If R is a member of the edge set of an LSR domain whose LSRs do not perform 'TTL-decrement' (e.g., an ATM LSR domain or a Frame Relay LSR domain) and the upstream peer is within that domain, R MUST reset the hop count to 1 before propagating the message. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-5`](#rfc5036-2.8.2-5) Otherwise, R MUST increment the hop count received from the next hop before propagating the message. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-6`](#rfc5036-2.8.2-6) - If the Label Mapping message is not being sent to propagate a Label Mapping message, the hop count value MUST be the result of incrementing R's current knowledge of the hop count learned from previous Label Mapping messages. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-7`](#rfc5036-2.8.2-7) - If R is sending the Label Mapping message to propagate a Label Mapping message received from the next hop to an upstream peer, then: o If R is merge capable and if R has not previously sent a Label Mapping message to the upstream peer, then it MUST include a Path Vector TLV. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-8`](#rfc5036-2.8.2-8) o If the received message contains an unknown hop count, then R MUST include a Path Vector TLV. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-9`](#rfc5036-2.8.2-9) o If R has previously sent a Label Mapping message to the upstream peer, then it MUST include a Path Vector TLV if the received message reports an LSP hop count increase, a change in hop count from unknown to known, or a change from known to unknown. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-10`](#rfc5036-2.8.2-10) o If the received Label Mapping message included a Path Vector, the Path Vector sent upstream MUST be the result of adding R's LSR Id to the received Path Vector. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-11`](#rfc5036-2.8.2-11) o If the received message had no Path Vector, the Path Vector sent upstream MUST be a Path Vector of length 1 containing R's LSR Id. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-12`](#rfc5036-2.8.2-12) - If the Label Mapping message is not being sent to propagate a received message upstream, the Label Mapping message MUST include a Path Vector of length 1 containing R's LSR Id. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-2.8.2-13`](#rfc5036-2.8.2-13) When R detects a loop, it MUST stop using the label for forwarding, drop the Label Mapping message, and signal Loop Detected status to the source of the Label Mapping message. (§2.8.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.4.2.2-1`](#rfc5036-3.4.2.2-1) It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.4.2.2) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.4.2.2-2`](#rfc5036-3.4.2.2-2) If the VCI is less than 16-bits, it SHOULD be right justified in the field and the preceding bits MUST be set to 0. (§3.4.2.2) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.4.2.2-3`](#rfc5036-3.4.2.2-3) If Virtual Path switching is indicated in the V-bits field, then this field MUST be ignored by the receiver and set to 0 by the sender. (§3.4.2.2) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.4.2.3-1`](#rfc5036-3.4.2.3-1) This field is reserved. It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.4.2.3) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.4.4.1-3`](#rfc5036-3.4.4.1-3) If Loop Detection is configured, the LSR MUST follow the procedures specified in Section "Loop Detection". (§3.4.4.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.4.5.1.1-1`](#rfc5036-3.4.5.1.1-1) An LSR that receives a Path Vector in a Label Request message MUST perform the procedures described in Section "Loop Detection". (§3.4.5.1.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.4.5.1.1-2`](#rfc5036-3.4.5.1.1-2) If the LSR detects a loop, it MUST reject the Label Request message. (§3.4.5.1.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.4.5.1.1-3`](#rfc5036-3.4.5.1.1-3) If the LSR detects a loop, it MUST reject the Label Request message. The LSR MUST: 1. Transmit a Notification message to the sending LSR signaling "Loop Detected". 2. Not propagate the Label Request message further. (§3.4.5.1.1) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.4.5.1.2-1`](#rfc5036-3.4.5.1.2-1) An LSR that receives a Path Vector in a Label Mapping message MUST perform the procedures described in Section "Loop Detection". (§3.4.5.1.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.4.5.1.2-2`](#rfc5036-3.4.5.1.2-2) If the LSR detects a loop, it MUST reject the Label Mapping message in order to prevent a forwarding loop. (§3.4.5.1.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.4.5.1.2-3`](#rfc5036-3.4.5.1.2-3) If the LSR detects a loop, it MUST reject the Label Mapping message in order to prevent a forwarding loop. The LSR MUST: 1. Transmit a Label Release message carrying a Status TLV to the sending LSR to signal "Loop Detected". 2. Not propagate the message further. 3. Check whether the Label Mapping message is for an existing LSP. If so, the LSR must unsplice any upstream labels that are spliced to the downstream label for the FEC. (§3.4.5.1.2) | {gap}, no test | loop detection is not configurable and its Path Vector procedures are unimplemented; plan/spec-ldp-loop-detection.md |
| [`RFC5036-3.5.3-2`](#rfc5036-3.5.3-2) If the session is for a label-controlled ATM link or a label-controlled Frame Relay link, then Downstream on Demand MUST be used (§3.5.3) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.5.3-10`](#rfc5036-3.5.3-10) A receiving LSR MUST calculate the intersection between the received range and its own supported label range. (§3.5.3) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.5.3-11`](#rfc5036-3.5.3-11) LSRs MUST NOT establish a session with neighbors for which the intersection of ranges is NULL. (§3.5.3) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.5.3-12`](#rfc5036-3.5.3-12) In this case, the LSR MUST send a Session Rejected/Parameters Label Range Notification message in response to the Initialization message and not establish the session. (§3.5.3) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.5.3-13`](#rfc5036-3.5.3-13) This field is reserved. It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.5.3) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.5.3-14`](#rfc5036-3.5.3-14) When peer LSRs are connected indirectly by means of an ATM VP, the sending LSR SHOULD set the Minimum and Maximum VPI fields to 0, and the receiving LSR MUST ignore the Minimum and Maximum VPI fields. (§3.5.3) | {gap}, no test | ze runs LDP over IP links only, so no ATM or Frame Relay label range or session parameter exists; plan/spec-ldp-atm-frame-relay.md |
| [`RFC5036-3.5.7-1`](#rfc5036-3.5.7-1) Label Request Message ID If this Label Mapping message is a response to a Label Request message, it MUST include the Label Request Message ID optional parameter. (§3.5.7) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.8.1-1`](#rfc5036-3.5.8.1-1) Unless its routing table includes an entry that exactly matches the requested Prefix, the LSR MUST respond with a No Route Notification message. (§3.5.8.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.8.1-2`](#rfc5036-3.5.8.1-2) When the receiving LSR responds with a Label Mapping message, the mapping message MUST include a Label Request/Returned Message ID TLV optional parameter that includes the message ID of the Label Request message. (§3.5.8.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.8.1-3`](#rfc5036-3.5.8.1-3) When resources become available, the LSR MUST notify the requesting LSR by sending a Notification message with the Label Resources Available Status Code. (§3.5.8.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.8.1-4`](#rfc5036-3.5.8.1-4) An LSR that receives a No Label Resources response to a Label Request message MUST NOT issue further Label Request messages until it receives a Notification message with the Label Resources Available Status Code (§3.5.8.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.9.1-1`](#rfc5036-3.5.9.1-1) When an LSR receives a Label Abort Request message, if it has not previously responded to the Label Request being aborted with a Label Mapping message or some other Notification message, it MUST acknowledge the abort by responding with a Label Request Aborted Notification message (§3.5.9.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.9.1-2`](#rfc5036-3.5.9.1-2) The Notification MUST include a Label Request Message ID TLV that carries the message ID of the aborted Label Request message. (§3.5.9.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.9.1-3`](#rfc5036-3.5.9.1-3) An LSR receiving a Label Abort Request message MUST process it immediately, regardless of the downstream state of the LSP, responding with a Label Request Aborted Notification or ignoring it, as appropriate (§3.5.9.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.5.11.1-1`](#rfc5036-3.5.11.1-1) An LSR transmits a Label Release message to a peer when it no longer needs a label previously received from or requested of that peer. An LSR MUST transmit a Label Release message under any of the following conditions: 1. The LSR that sent the label mapping is no longer the next hop for the mapped FEC, and the LSR is configured for conservative operation. 2. The LSR receives a label mapping from an LSR that is not the next hop for the FEC, and the LSR is configured for conservative operation. 3. The LSR receives a Label Withdraw message. (§3.5.11.1) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-3.6.1.1-1`](#rfc5036-3.6.1.1-1) Implementations that support vendor-private TLVs MUST support a user-accessible configuration interface that causes the U-bit to be set on all transmitted vendor-private TLVs; this requirement MAY be satisfied by a user-accessible configuration interface that prevents transmission of all vendor-private TLVs for which the U- bit is clear. (§3.6.1.1) | {gap}, no test | ze encodes no vendor-private TLV or message, so no U-bit configuration interface exists; plan/spec-ldp-vendor-private-tlvs.md |
| [`RFC5036-3.6.1.2-1`](#rfc5036-3.6.1.2-1) Implementations that support Vendor-Private messages MUST support a user-accessible configuration interface that causes the U-bit to be set on all transmitted Vendor-Private messages; this requirement MAY be satisfied by a user-accessible configuration interface that prevents transmission of all Vendor-Private messages for which the U-bit is clear. (§3.6.1.2) | {gap}, no test | ze encodes no vendor-private TLV or message, so no U-bit configuration interface exists; plan/spec-ldp-vendor-private-tlvs.md |
| [`RFC5036-A.1.2-1`](#rfc5036-a.1.2-1) An LSR operating in Downstream Unsolicited mode MUST process any Label Request messages it receives (§A.1.2) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-A.1.7-1`](#rfc5036-a.1.7-1) Regardless of the Label Request procedure in use by the LSR, it MUST send a label request if the conditions in NH.13 hold (§A.1.7) | {gap}, no test | ze runs Downstream Unsolicited only; the Label Request, Release and Abort path is absent; plan/post-release/features/spec-ldp-label-request-path.md |
| [`RFC5036-A.1-1`](#rfc5036-a.1-1) The requirement on an LDP implementation is that its event handling must have the effect specified by the algorithms. That is, an implementation need not follow exactly the steps specified by the algorithms as long as the effect is identical. (§A.1) | {gap}, no test | ze implements the Downstream Unsolicited, liberal-retention, independent-control subset and none of the Label Request, Release or Abort algorithms; plan/post-release/features/spec-ldp-label-request-path.md |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5036-x-1`](#rfc5036-x-1)

Two octet unsigned integer containing the version number of the protocol. This version of the specification specifies LDP protocol version 1. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC5036PDUVersionOneAccepted reads the PDU header SendInit emits and checks Version 1, and decodes a Version 1 header; TestRFC5036PDUVersionOtherRejected checks versions 0, 2 and 65535 are refused by decodePDUHeader and that processDiscoveryPacket forms no adjacency from a version 2 Hello.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036PDUVersionOtherRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L162) | unit/verify | not verified |
| positive | [`TestRFC5036PDUVersionOneAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L135) | unit/verify | mutant, verified |

### [`RFC5036-x-2`](#rfc5036-x-2)

This field is reserved. It MUST be set to zero on transmission and ignored on receipt. (§3.5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC5036HelloReservedBitsZeroOnTransmit checks the 14 reserved bits of the Common Hello Parameters TLV are zero from EncodeHello for all four T/R combinations; TestRFC5036HelloReservedBitsIgnoredOnReceipt sets every reserved bit and checks DecodeHello reads neither T nor R nor a changed hold time.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036HelloReservedBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L209) | unit/verify | not verified |
| positive | [`TestRFC5036HelloReservedBitsZeroOnTransmit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L187) | unit/verify | mutant, verified |

### [`RFC5036-x-3`](#rfc5036-x-3)

Two octet unsigned integer containing the version number of the protocol. This version of the specification specifies LDP protocol version 1. (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC5036InitProtocolVersionOne reads the Initialization SendInit emits and checks Protocol Version 1, and drives processMessages to operational on version 1; TestRFC5036InitProtocolVersionOtherRejected checks versions 0, 2 and 65535 draw the Bad Protocol Version Notification, errBadVersion and no operational state. Re-judged 2026-10-02 (c29 judge): since the RULINGS R4 fix an accepted Initialization takes OPENSENT to OPENREC and only the peer's KeepAlive makes the session operational (RFC 5036 2.5.4), so the unit now appends the peer's KeepAlive to the PDU before asserting operational; the assertion is unchanged, and a rejected or unaccepted Initialization still fails it (processMessages errors before the KeepAlive, and keepaliveReceived refuses without initAccepted).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitProtocolVersionOtherRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L266) | unit/verify | mutant, verified |
| positive | [`TestRFC5036InitProtocolVersionOne`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L232) | unit/verify | not verified |

### [`RFC5036-2.5.1-1`](#rfc5036-2.5.1-1)

After the connection is established, if LSR1 is playing the active role, it initiates negotiation of session parameters by sending an Initialization message to LSR2. (§2.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The positive now drives runSession, the function startSessionForAdj runs on the connection ze dialed (ze is always the active LSR), with a silent peer: the first PDU on the wire must be ze's Initialization, carrying ze's LDP Identifier in the header and the peer's as receiver. It fails if runSession stops sending the Initialization, sends something else first, or waits for the peer (observed red with runSession broken). The negative is a consequence guard rather than a violating input: a session that never sent its own Initialization does not go operational on the peer's. The passive-role clause of the same RFC sentence is outside this row and recorded as a gap on RFC5036-2.5.1-3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036SessionNotOperationalWithoutOwnInit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L437) | unit/verify | mutant, verified |
| positive | [`TestRFC5036ActiveRoleInitiatesNegotiation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L98) | unit/verify | mutant, verified |

### [`RFC5036-2.5.3-1`](#rfc5036-2.5.3-1)

An LSR MUST arrange that its peer receive an LDP message from it at least every KeepAlive Time period. Any LDP protocol message will do but, in circumstances where no other LDP protocol messages have been sent within the period, a KeepAlive message MUST be sent. (§3.5.4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged against the working tree of 2027-01-01, where runSession in internal/plugins/ldp/register.go changed in its label-mapping callback alone: next hops now come from sess.candidateNextHops, and a label past the LIB limit is reported and not stored. RFC 5036 Section 3.5.4.1: 'An LSR MUST arrange that its peer receive an LDP message from it at least every KeepAlive Time period. Any LDP protocol message will do but, in circumstances where no other LDP protocol messages have been sent within the period, a KeepAlive message MUST be sent.' The KeepAlive sender goroutine (waits on accepted, re-reads sess.currentKeepalive()/3 each cycle, calls sess.SendKeepalive()), the accepting KeepAlive and session.go::handleInit are unchanged. candidateNextHops holds the session mutex that currentKeepalive also takes, but only for an in-memory pass over at most 1024 peer addresses, with no I/O, so it cannot hold the sender for a KeepAlive period. Both tests run over net.Pipe() with an empty LIB and no local addresses, so no other message is due. Positive TestRFC5036KeepalivesSentPeriodically requires three consecutive KeepAlives, each within the 1s KeepAlive Time. Negative TestRFC5036KeepalivePacingFollowsNegotiatedTime requires three PDUs, each within 1s, after the peer lowers a 60s proposal to 1s. Breaks run through a go build overlay in this judgement: a sender that sends nothing and a period of 4/3 of the KeepAlive Time each turned both tests red; a period taken from ze's own proposal turned the negative red. Removing only the KeepaliveChanged re-arm leaves both green, because the sender starts after the negotiation and reads the negotiated value first, so that arm is not what this verdict rests on. The negative does not check the type of its three PDUs; the positive does. Earlier history: rejudged after commit 46ad7fc8b1, which added the SendAddress advertisement inside the onOperational callback of runSession and left the sender, the accepting KeepAlive, the defer teardown order and handleInit unchanged; the verdict was enforced then too.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036KeepalivePacingFollowsNegotiatedTime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L406) | unit/verify | mutant, verified |
| positive | [`TestRFC5036KeepalivesSentPeriodically`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L533) | unit/verify | mutant, verified |

### [`RFC5036-2.6.1.2-1`](#rfc5036-2.6.1.2-1)

Whenever an LSR breaks the binding between a label and a FEC, it MUST withdraw the FEC label mapping from all LDP peers to which it has previously sent the mapping. (§A)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.6.1.2-1, so there is no linked test.

### [`RFC5036-2.6.1.3-1`](#rfc5036-2.6.1.3-1)

An LSR that receives a Label Withdraw message MUST respond with a Label Release message. (§3.5.10.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.6.1.3-1, so there is no linked test.

### [`RFC5036-2.5.1-2`](#rfc5036-2.5.1-2)

The receiving LSR MUST calculate the value of the KeepAlive Timer by using the smaller of its proposed KeepAlive Time and the KeepAlive Time received in the PDU. (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-14 after the units changed. TestRFC5036KeepaliveNegotiationAdoptsLower (ours 60s, peer 20s) and TestRFC5036KeepaliveNegotiationRefusesHigher (ours 30s, peer 180s) call the production handleInit and assert, in both directions, the negotiated KeepAlive Time (currentKeepalive) and the armed KeepAlive Timer (currentHoldTime, the holdTime field ReadLoop takes as its read deadline) equal the smaller value: 20s and 30s. A timer armed at a multiple of the negotiated time, or at either proposal regardless of size, fails one of the two. The tests read the field; they do not observe ReadLoop's deadline firing.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036KeepaliveNegotiationRefusesHigher`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L490) | unit/verify | mutant, verified |
| positive | [`TestRFC5036KeepaliveNegotiationAdoptsLower`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L470) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-1`](#rfc5036-3.5.3-1)

Two octet unsigned non zero integer that indicates the number of seconds that the sending LSR proposes for the value of the KeepAlive Time. (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 5036 Section 3.5.3: 'Two octet unsigned non zero integer that indicates the number of seconds that the sending LSR proposes for the value of the KeepAlive Time.' The gap of the last verdict, the sending LSR, is closed. TestSessionKeepaliveBoundaries reads the Initialization that SendInit writes on a connection: 1 for one second, 65535 for the largest, and the default 60 for a session built with 0 or with 65536 seconds, so a zero never leaves. The record writes 0 there. SendInit is the only sender of an Initialization. On receipt a zero draws Session Rejected/Bad KeepAlive Time and the session does not come up, and a nonzero value is accepted. KNOWN REST: the way from the configuration to the session has an untagged test, TestConfiguredKeepaliveReachesInitializationMessage, and decides nothing about zero.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitZeroKeepaliveTimeRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L365) | unit/verify | mutant, verified |
| positive | [`TestSessionKeepaliveBoundaries`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_proposal_test.go#L27) | unit/verify | mutant, verified |
| positive | [`TestRFC5036InitNonZeroKeepaliveTimeAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L327) | unit/verify | mutant, verified |

### [`RFC5036-2.5.1-3`](#rfc5036-2.5.1-3)

Next LSR1 checks whether the session parameters proposed in the message are acceptable. If they are, LSR1 replies with an Initialization message of its own to propose the parameters it wishes to use and a KeepAlive message to signal acceptance of LSR2's parameters. (§2.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.5.1-3, so there is no linked test.

### [`RFC5036-2.5.3-5`](#rfc5036-2.5.3-5)

If LSR1 receives an Initialization message, it checks whether the session parameters are acceptable. If so, it replies with a KeepAlive message. (§2.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: through runSession in the active role, an acceptable peer Initialization (KeepAlive Time 30) is answered by a KeepAlive as the next PDU, and the peer's own KeepAlive then makes the session operational (awaitOperational; RFC 5036 2.5.4 OPENSENT -> OPENREC -> OPERATIONAL since the c29 R4 fix). Negative: nothing follows ze's Initialization for 300ms while the peer has sent none (the pre-fix unconditional establishment KeepAlive fails here, observed red against HEAD register.go), and an unacceptable Initialization (KeepAlive Time 0) draws a Notification, never a KeepAlive, and no operational state. The recorded break for the negative is rejectInit; the silence half was confirmed red by the judge with HEAD runSession overlaid. Re-judged 2026-10-02 (c29 judge): only the positive's tail changed, from an immediate operational check to the peer KeepAlive plus the same operational assertion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036ActiveRoleNoKeepAliveWithoutAcceptableInit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L159) | unit/verify | mutant, verified |
| positive | [`TestRFC5036ActiveRoleAcceptableInitAnsweredWithKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L129) | unit/verify | mutant, verified |

### [`RFC5036-2.5.3-6`](#rfc5036-2.5.3-6)

If the session parameters are unacceptable, LSR1 sends a Session Rejected/Parameters Error Notification message and closes the connection. (§2.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: through runSession, an Initialization with KeepAlive Time 0 draws Session Rejected/Bad KeepAlive Time (0x80000018, a Session Rejected parameters code of RFC 5036 section 3.9) naming the Initialization's id and type, then end of file on the peer end, and no operational state. The second case (Protocol Version 2) draws Bad Protocol Version, which section 3.5.1.2.1 names rather than a Session Rejected code; it proves the close, not this row's status code. Negative: an acceptable Initialization draws a KeepAlive and the connection stays open for a periodic KeepAlive. Only KeepAlive Time and Protocol Version are refusable today; Max PDU Length and advertisement-mode refusals are never owed by ze's acceptance rules.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036ActiveRoleAcceptableInitKeepsConnection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L242) | unit/verify | mutant, verified |
| positive | [`TestRFC5036ActiveRoleUnacceptableInitRejectedAndClosed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_establishment_test.go#L192) | unit/verify | mutant, verified |

### [`RFC5036-2.5.3-7`](#rfc5036-2.5.3-7)

If the parameters are not acceptable, LSR1 responds by sending a Session Rejected/Parameters Error Notification message and closing the TCP connection. (§2.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.5.3-7, so there is no linked test.

### [`RFC5036-2.5.3-8`](#rfc5036-2.5.3-8)

If LSR1 receives a KeepAlive message, LSR2 has accepted its proposed session parameters. (§2.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC5036 section 2.5.3 item 2.c: the live OpenReceivedKeepAliveEstablishesSession test first proves OPENREC after acceptable Initialization, then requires Operational on peer KeepAlive and timeout-only wire silence. OpenReceivedWaitsForPeerKeepAlive instead withholds that message, requires timeout (not EOF), and pins OPENREC. Reviewed processMessages, handleInit, keepaliveReceived, ReadLoop and runSession; acceptance is not inferred from TCP connect.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036OpenReceivedWaitsForPeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L39) | unit/verify | mutant, verified |
| positive | [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L13) | unit/verify | mutant, verified |

### [`RFC5036-2.5.3-9`](#rfc5036-2.5.3-9)

When LSR1 has received both an acceptable Initialization message and a KeepAlive message, the session is operational from LSR1's point of view. (§2.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The live positive requires acceptable Initialization followed by peer KeepAlive before Operational. Independent negative controls withhold KeepAlive or send it before any peer Initialization. The latter now requires fatal Shutdown 0x8000000a referencing KeepAlive 9, EOF and no recorded SessionUp after joining the worker; it no longer blesses premature KeepAlive silence. The former requires OPENREC and timeout-only silence. These distinguish both required peer messages.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036KeepAliveWithoutPeerInitializationNeverEstablishes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L56) | unit/verify | mutant, verified |
| negative | [`TestRFC5036OpenReceivedWaitsForPeerKeepAlive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L41) | unit/verify | mutant, verified |
| positive | [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L15) | unit/verify | mutant, verified |

### [`RFC5036-2.5.4-1`](#rfc5036-2.5.4-1)

OPENREC Receive KeepAlive msg OPERATIONAL Receive Any other LDP msg NON EXISTENT Action: Transmit Error Notification msg (NAK) and close transport connection (§2.5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independently rejudged after the quotation-ending prose period changed TestRFC5036OpenReceivedOtherMessageRejected. RFC 5036 Section 2.5.4 says: "Note that a Shutdown message is implemented as a Notification message with a Status TLV indicating a fatal error." Its OPENREC table requires KeepAlive -> OPERATIONAL and any other LDP message -> NON EXISTENT with Error Notification and transport close (rfc/full/rfc5036.txt:884-927). Section 3.5.1.1 says: "When an LSR receives a Shutdown message during session initialization, it SHOULD transmit a Shutdown message and then close the transport connection." Section 2.5.3 also overrides message U-bit handling before establishment (lines 847-853). Q1 yes: the two tagged carriers assert these two table branches, not merely the implementation's current error return. Q2 yes by source analysis: TestRFC5036OpenReceivedOtherMessageRejected delegates to testInitializationOtherMessageRejected, whose twelve non-KeepAlive cases demand Notification/Status TLV, exact fatal Shutdown 0x8000000a, offending message ID/type, then actual EOF before test cleanup; after the worker exits they demand no SessionUp, no Operational state and no installed Mapping or Address. Removing refusal, sending another status, silently closing, or leaving the transport open fails an assertion. TestRFC5036OpenReceivedKeepAliveEstablishesSession requires OPENREC after the live Initialization exchange, then exact Operational state after a valid peer KeepAlive and timeout-only silence, which rejects data and EOF. Q3 yes: complete version-1 PDUs reach the type guard; Mapping, Address, Address Withdraw, Initialization and Shutdown have structured bodies, while other complete message headers deliberately exercise type rejection before body decoding. The guard in internal/plugins/ldp/session.go::processMessages (lines 457-495) precedes decoding and dispatch; body errors cannot satisfy the required Shutdown/referring-message/EOF combination, and unknown U=0/U=1 cannot bypass it. Q4 yes for this whole checklist row: both KeepAlive acceptance and all non-KeepAlive type classes, including Shutdown and both unknown U bits, are exercised. These are distinct polarity assertions: repository positive labels the refusal obligation's non-KeepAlive trigger, while negative is a genuinely conforming KeepAlive control, not a second malformed input. Producer chain: processMessages calls sendNotification and returns the rejection; ReadLoop propagates it; internal/plugins/ldp/register.go::runSession defers Session.Stop, whose close resets StateNonExistent. keepaliveReceived implements the accepted transition; handleInit establishes OPENREC and initAccepted. internal/plugins/ldp/wire.go::encodeNotification encodes the asserted status and offending reference. Test sources: internal/plugins/ldp/rfc5036_openrec_test.go:13-37,89-97,108-213; helpers readNotificationStatus, expectClosed, expectSilence and runSessionForTest were read. Existing discrimination records name keepaliveReceived for the negative carrier and processMessages for the positive carrier; their whole-producer panic breaks prove sensitivity only to those breaks, not each clause independently. No new execution or fingerprint calculation was performed in this audit; parent owns the already-queued positive-carrier native renewal. No whole-RFC or adjacent gap closure is claimed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L17) | unit/verify | mutant, verified |
| positive | [`TestRFC5036OpenReceivedOtherMessageRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L89) | unit/verify | mutant, verified |

### [`RFC5036-2.5.4-2`](#rfc5036-2.5.4-2)

OPENSENT Receive acceptable OPENREC Initialization msg Action: Transmit KeepAlive msg Receive Any other LDP msg NON EXISTENT Action: Transmit Error Notification msg (NAK) and close transport connection (§2.5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. OPENSENT common guard in Session.processMessages accepts only Initialization. OpenSentOtherMessageRejected uses twelve other types including KeepAlive, valid Shutdown/Mapping/Address and both unknown U bits; requires fatal Shutdown with offending reference, EOF, no SessionUp and no applied mapping/address. The live acceptable Initialization control requires a KeepAlive response and OPENREC, then peer KeepAlive reaches Operational without Notification or close (strict timeout). This judges both complete table branches, not solely non-establishment.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036OpenReceivedKeepAliveEstablishesSession`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L19) | unit/verify | mutant, verified |
| positive | [`TestRFC5036OpenSentOtherMessageRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_openrec_test.go#L101) | unit/verify | mutant, verified |

### [`RFC5036-2.5.4-3`](#rfc5036-2.5.4-3)

Timeout NON EXISTENT Action: Transmit Shutdown msg and close transport connection (§2.5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReadLoopKeepaliveTrafficRestartsTimer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_expiry_test.go#L286) | unit/verify | mutant, verified |
| positive | [`TestReadLoopKeepaliveExpirySendsFatalNotification`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_expiry_test.go#L260) | unit/verify | mutant, verified |
| positive | [`TestRunSessionKeepaliveExpiryNotifiesThenCloses`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_keepalive_expiry_test.go#L457) | unit/verify | mutant, verified |

### [`RFC5036-3.5.2-1`](#rfc5036-3.5.2-1)

A value of 0 means use the default, which is 15 seconds for Link Hellos and 45 seconds for Targeted Hellos. (§3.5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged against the working tree of 2027-01-01, where AdjacencyTable.Update in internal/plugins/ldp/discovery.go also takes the minimum of the two proposals. RFC 5036 Section 3.5.2: 'A value of 0 means use the default, which is 15 seconds for Link Hellos and 45 seconds for Targeted Hellos.' Update replaces a received 0 with that default BEFORE the minimum ('The hold time used is the minimum of the hold times proposed in their Hellos'), so a 0 is the proposal of the default and not the absence of one. Positive TestRFC5036HelloHoldTimeZeroUsesDefault checks that Hold Time 0 keeps the adjacency, unexpired, with exactly 15s for a Link Hello and 45s for a Targeted Hello. Negative TestRFC5036HelloHoldTimeNonZeroNotDefaulted checks that a non-zero value below or above the default is the peer's proposal and is not replaced by the default. Both use a table with no proposal of ze's own, which isolates this clause; they do not show the time a running engine uses. In production discoverOnInterface records ze's Link Hello proposal, so a Link neighbor is held for the minimum of that and its own proposal (90 against ze's 15 is held 15s), and a Targeted one for at most 45s. The untagged TestTheShorterHoldTimeIsUsed covers 0, 5 and 65535 of both kinds against a 60s proposal, and TestDiscoveryUsesItsOwnHoldTime covers the wiring. Breaks run through a go build overlay in this judgement: reading 0 as 65535 turned the positive red, and applying the default to every value turned the negative red. Not covered by this row: 0xffff means infinite, and when ze is also configured with 65535 the adjacency expires after 65535 seconds. Earlier history: enforced, on the same two tests, when Update used the peer's value alone and a non-zero value was therefore used as sent.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036HelloHoldTimeNonZeroNotDefaulted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L636) | unit/verify | not verified |
| positive | [`TestRFC5036HelloHoldTimeZeroUsesDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_test.go#L596) | unit/verify | mutant, verified |

### [`RFC5036-2.5.1-4`](#rfc5036-2.5.1-4)

If LSR1 receives an Initialization message, it attempts to match the LDP Identifier carried by the message PDU with a Hello adjacency. (§2.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.5.1-4, so there is no linked test.

### [`RFC5036-2.5.3-2`](#rfc5036-2.5.3-2)

If an LSR encounters a condition requiring it to notify its peer with advisory or error information, it sends the peer a Notification message containing a Status TLV that encodes the information and optionally additional TLVs that provide more information about the condition. If the condition is one that is a fatal error, the Status Code carried in the Notification will indicate that. (§3.5.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.5.3-2, so there is no linked test.

### [`RFC5036-2.7-1`](#rfc5036-2.7-1)

To retrieve the label, the LSR must be able to map the next hop address for the prefix to an LDP Identifier. Similarly, when the LSR learns a label for a prefix from an LDP peer, it must be able to determine whether that peer is currently a next hop for the prefix to determine whether it needs to start using the newly learned label when forwarding packets that match the prefix. To make that decision, the LSR must be able to map an LDP Identifier to the peer's addresses to check whether any are a next hop for the prefix. To enable LSRs to map between a peer LDP Identifier and the peer's addresses, LSRs advertise their addresses using LDP Address and Withdraw Address messages. (§2.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.7-1, so there is no linked test.

### [`RFC5036-2.9-1`](#rfc5036-2.9-1)

This section specifies a mechanism to protect against the introduction of spoofed TCP segments into LDP session connection streams. The use of this mechanism MUST be supported as a configurable option. (§2.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.9-1, so there is no linked test.

### [`RFC5036-2.5.3-3`](#rfc5036-2.5.3-3)

An LSR MUST throttle its session setup retry attempts with an exponential backoff in situations where Initialization messages are being NAK'd (§2.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036SetupRetryRefusedInsideDelay`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L346) | unit/verify | mutant, verified |
| positive | [`TestRFC5036SetupRetryBackoffGrows`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L322) | unit/verify | mutant, verified |

### [`RFC5036-2.5.3-4`](#rfc5036-2.5.3-4)

The session establishment setup attempt following a NAK'd Initialization message MUST be delayed no less than 15 seconds, and subsequent delays MUST grow to a maximum delay of no less than 2 minutes (§2.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036SetupRetryRefusedInsideDelay`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L348) | unit/verify | mutant, verified |
| positive | [`TestRFC5036SetupRetryBackoffGrows`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L324) | unit/verify | mutant, verified |

### [`RFC5036-2.5.2-1`](#rfc5036-2.5.2-1)

An LSR MUST advertise the same transport address in all Hellos that advertise the same label space (§2.5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036HelloTransportAddressNeverFollowsTheSocket`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L509) | unit/verify | mutant, verified |
| positive | [`TestRFC5036HellosCarryOneTransportAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L491) | unit/verify | mutant, verified |

### [`RFC5036-2.6.1.2-2`](#rfc5036-2.6.1.2-2)

For each FEC for which the LSR is not the egress and no mapping exists, the LSR MUST wait until a label from a downstream LSR is received before mapping the FEC and passing corresponding labels to upstream LSRs. (§2.6.1.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 under ruling R40. Forbidden: mapping a non-egress FEC with no existing mapping, and passing its label upstream, before a label from the downstream LSR arrives. TestRFC5036NonEgressFECNotMappedBeforeDownstreamLabel holds the negative: a non-egress FEC with only a third-party binding is not mapped and no label is sent upstream. TestRFC5036EgressFECMappedWithoutWaiting is the positive: the wait binds only non-egress FECs, so the egress FEC is mapped at once, and an implementation that refused every mapping goes red. The sentence is a prohibition; mapping a transit FEC once the downstream label arrives is not an obligation of this sentence, and transit mapping remains a Support-remaining gap of rfc5036. Re-read 2026-10-23: the positive unit now binds the egress FEC through mustEnsureLocal because LIB.EnsureLocal returns an error on label exhaustion; the assertions are unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036NonEgressFECNotMappedBeforeDownstreamLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L500) | unit/verify | mutant, verified |
| positive | [`TestRFC5036EgressFECMappedWithoutWaiting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L471) | unit/verify | mutant, verified |

### [`RFC5036-2.8.1-1`](#rfc5036-2.8.1-1)

- The Label Request message MUST include a Hop Count TLV. (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.1-1, so there is no linked test.

### [`RFC5036-2.8.1-2`](#rfc5036-2.8.1-2)

- If R is sending the Label Request because it is a FEC ingress, it MUST include a Hop Count TLV with hop count value 1. (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.1-2, so there is no linked test.

### [`RFC5036-2.8.1-3`](#rfc5036-2.8.1-3)

- If R is sending the Label Request as a result of having received a Label Request from an upstream LSR, and if the received Label Request contains a Hop Count TLV, R MUST increment the received hop count value by 1 and MUST pass the resulting value in a Hop Count TLV to its next hop along with the Label Request message. (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.1-3, so there is no linked test.

### [`RFC5036-2.8.1-4`](#rfc5036-2.8.1-4)

- If R is sending the Label Request because it is a FEC ingress, then if R is non-merge capable, it MUST include a Path Vector TLV of length 1 containing its own LSR Id. (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.1-4, so there is no linked test.

### [`RFC5036-2.8.1-5`](#rfc5036-2.8.1-5)

R MUST add its own LSR Id to the Path Vector, and MUST pass the resulting Path Vector to its next hop along with the Label Request message. (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.1-5, so there is no linked test.

### [`RFC5036-2.8.1-6`](#rfc5036-2.8.1-6)

If the Label Request contains no Path Vector TLV, R MUST include a Path Vector TLV of length 1 containing its own LSR Id. (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.1-6, so there is no linked test.

### [`RFC5036-2.8.1-7`](#rfc5036-2.8.1-7)

When R detects a loop, it MUST send a Loop Detected Notification message to the source of the Label Request message and drop the Label Request message. (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.1-7, so there is no linked test.

### [`RFC5036-2.8.2-1`](#rfc5036-2.8.2-1)

The rules that govern the use of the Hop Count TLV in Label Mapping messages sent by an LSR R when Loop Detection is enabled are the following: - R MUST include a Hop Count TLV. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-1, so there is no linked test.

### [`RFC5036-2.8.2-2`](#rfc5036-2.8.2-2)

- If R is the egress, the hop count value MUST be 1. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-2, so there is no linked test.

### [`RFC5036-2.8.2-3`](#rfc5036-2.8.2-3)

If the Label Mapping message is being sent to propagate a Label Mapping message received from the next hop to an upstream peer, the hop count value MUST be determined as follows: (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-3, so there is no linked test.

### [`RFC5036-2.8.2-4`](#rfc5036-2.8.2-4)

o If R is a member of the edge set of an LSR domain whose LSRs do not perform 'TTL-decrement' (e.g., an ATM LSR domain or a Frame Relay LSR domain) and the upstream peer is within that domain, R MUST reset the hop count to 1 before propagating the message. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-4, so there is no linked test.

### [`RFC5036-2.8.2-5`](#rfc5036-2.8.2-5)

Otherwise, R MUST increment the hop count received from the next hop before propagating the message. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-5, so there is no linked test.

### [`RFC5036-2.8.2-6`](#rfc5036-2.8.2-6)

- If the Label Mapping message is not being sent to propagate a Label Mapping message, the hop count value MUST be the result of incrementing R's current knowledge of the hop count learned from previous Label Mapping messages. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-6, so there is no linked test.

### [`RFC5036-2.8.2-7`](#rfc5036-2.8.2-7)

- If R is sending the Label Mapping message to propagate a Label Mapping message received from the next hop to an upstream peer, then: o If R is merge capable and if R has not previously sent a Label Mapping message to the upstream peer, then it MUST include a Path Vector TLV. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-7, so there is no linked test.

### [`RFC5036-2.8.2-8`](#rfc5036-2.8.2-8)

o If the received message contains an unknown hop count, then R MUST include a Path Vector TLV. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-8, so there is no linked test.

### [`RFC5036-2.8.2-9`](#rfc5036-2.8.2-9)

o If R has previously sent a Label Mapping message to the upstream peer, then it MUST include a Path Vector TLV if the received message reports an LSP hop count increase, a change in hop count from unknown to known, or a change from known to unknown. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-9, so there is no linked test.

### [`RFC5036-2.8.2-10`](#rfc5036-2.8.2-10)

o If the received Label Mapping message included a Path Vector, the Path Vector sent upstream MUST be the result of adding R's LSR Id to the received Path Vector. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-10, so there is no linked test.

### [`RFC5036-2.8.2-11`](#rfc5036-2.8.2-11)

o If the received message had no Path Vector, the Path Vector sent upstream MUST be a Path Vector of length 1 containing R's LSR Id. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-11, so there is no linked test.

### [`RFC5036-2.8.2-12`](#rfc5036-2.8.2-12)

- If the Label Mapping message is not being sent to propagate a received message upstream, the Label Mapping message MUST include a Path Vector of length 1 containing R's LSR Id. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-12, so there is no linked test.

### [`RFC5036-2.8.2-13`](#rfc5036-2.8.2-13)

When R detects a loop, it MUST stop using the label for forwarding, drop the Label Mapping message, and signal Loop Detected status to the source of the Label Mapping message. (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-2.8.2-13, so there is no linked test.

### [`RFC5036-3.1-1`](#rfc5036-3.1-1)

The first four octets identify the LSR and MUST be a globally unique value. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-15 after 22be149a08 changed the positive TestRFC5036DistinctLSRIDFormsAdjacency: sendHello lost its logger and now returns the write error, and the test fails at once on it (approved by a ze-test-judge); before, a failed write was only logged at Debug and surfaced later as the read timeout, so no assertion was removed and the failure is now attributed to its cause. RFC 5036 Section 3.1: "The first four octets identify the LSR and MUST be a globally unique value." Global uniqueness is an operator property; what ze owns is that every LDP Identifier it sends carries the configured lsr-id and that it refuses its own identifier from the wire. Positive: a distinct-LSR Hello forms the adjacency, and the headers of the Hello sendHello puts on a real UDP socket and of the Initialization runSession sends on a session built by sessionConfigForAdj both carry the engine's 192.0.2.77. Negative (unit unchanged): a Hello carrying ze's own LSR ID forms no adjacency and fires no callback; processDiscoveryPacket's own-LSR-ID return precedes the new discard counting and is unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036OwnLSRIDFormsNoAdjacency`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L441) | unit/verify | mutant, verified |
| positive | [`TestRFC5036DistinctLSRIDFormsAdjacency`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L373) | unit/verify | mutant, verified |

### [`RFC5036-3.3-1`](#rfc5036-3.3-1)

Upon receipt of an unknown TLV, if U is clear (=0), a notification MUST be returned to the message originator and the entire message MUST be ignored; if U is set (=1), the unknown TLV MUST be silently ignored and the rest of the message processed as if the unknown TLV did not exist. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-31 at HEAD 137c2dcfcf by an auditor who did not author dfe4e3aa8d. RFC 5036 Section 3.3: "Upon receipt of an unknown TLV, if U is clear (=0), a notification MUST be returned to the message originator and the entire message MUST be ignored; if U is set (=1), the unknown TLV MUST be silently ignored and the rest of the message processed as if the unknown TLV did not exist." dfe4e3aa8d replaced errors.As into an otherwise unused *unknownTLVError with errors.AsType[*unknownTLVError], the same assertion over the same DecodeInit input. TestLDPInitUnknownTLVUClearNotifies: an Initialization whose second TLV is an unregistered type with U=0; DecodeInit must refuse with unknownTLVError, processMessages must answer an Unknown TLV Notification referring to message 7 of type Initialization, return nil, and leave the session in OpenSent, which is both clauses of the U=0 half (notification to the originator, whole message ignored). TestRFC5036UnknownTLVWithUBitClearIsRefused: the U=0 half on a Label Mapping, Notification refers to it, mapping not applied, session up. TestRFC5036UnknownTLVWithUBitSetIsSkipped (positive): U=1 unknown TLV skipped, mapping applied, nothing written. Re-probed at HEAD by go -overlay of skipTLV (tree untouched): skipping every unknown TLV whatever its U bit reddens both U=0 tests and leaves the positive green; refusing a U=1 unknown TLV reddens only the positive. That is a semantic break of the U-bit decision, stronger than the panic-body revert records on file. Not tagged here: the U=1 half on an Initialization is left to TestRFC5561UnknownCapabilityWithUBitSetIsIgnored, so the U=1 clause is proven on Label Mapping only through this row's tags.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLDPInitUnknownTLVUClearNotifies`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_init_unknown_tlv_test.go#L26) | unit/verify | mutant, verified |
| negative | [`TestRFC5036UnknownTLVWithUBitClearIsRefused`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L128) | unit/verify | mutant, verified |
| positive | [`TestRFC5036UnknownTLVWithUBitSetIsSkipped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L99) | unit/verify | mutant, verified |

### [`RFC5036-3.4.2.2-1`](#rfc5036-3.4.2.2-1)

It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.4.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.2.2-1, so there is no linked test.

### [`RFC5036-3.4.2.2-2`](#rfc5036-3.4.2.2-2)

If the VCI is less than 16-bits, it SHOULD be right justified in the field and the preceding bits MUST be set to 0. (§3.4.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.2.2-2, so there is no linked test.

### [`RFC5036-3.4.2.2-3`](#rfc5036-3.4.2.2-3)

If Virtual Path switching is indicated in the V-bits field, then this field MUST be ignored by the receiver and set to 0 by the sender. (§3.4.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.2.2-3, so there is no linked test.

### [`RFC5036-3.4.2.3-1`](#rfc5036-3.4.2.3-1)

This field is reserved. It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.4.2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.2.3-1, so there is no linked test.

### [`RFC5036-3.4.4.1-1`](#rfc5036-3.4.4.1-1)

If an LSR receives a message containing a Hop Count TLV, it MUST check the hop count value to determine whether the hop count has exceeded its configured maximum allowable value (§3.4.4.1)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. The tagged HopCountWithinMaximumIsApplied and HopCountAboveMaximumDrawsLoopDetected correctly distinguish Label Mapping hop counts 4 and 5 at configured maximum 4, including callback data/suppression and exact advisory reply. But full RFC5036 section 3.4.4.1 covers received Label Request as well as Label Mapping. Session.processMessages groups MsgTypeLabelRequest among unhandled message types, without parsing/checking Hop Count. Both tagged tests send Mapping only, so they cannot detect this uncovered receive behavior. Renewed producer-halt records prove reachability, not whole-row enforcement.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036HopCountAboveMaximumDrawsLoopDetected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L203) | unit/verify | mutant, verified |
| positive | [`TestRFC5036HopCountWithinMaximumIsApplied`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L174) | unit/verify | mutant, verified |

### [`RFC5036-3.4.4.1-2`](#rfc5036-3.4.4.1-2)

If so, it MUST behave as if the containing message has traversed a loop by sending a Notification message signaling Loop Detected in reply to the sender of the message. (§3.4.4.1)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Prior enforcement overstated full RFC5036 section 3.4.4.1. The two tagged tests correctly prove Label Mapping count 5 above maximum 4 yields advisory Loop Detected with exact offending reference, no callback and Operational state, while count 4 is applied with timeout-only wire silence. But the RFC also covers Label Request containing Hop Count; Session.processMessages treats MsgTypeLabelRequest as unhandled and never checks its hop count or sends Loop Detected. Both tests send Mapping, leaving that receive case untested. Renewed producer-halt records do not close the semantic gap.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036HopCountWithinMaximumIsApplied`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L177) | unit/verify | mutant, verified |
| positive | [`TestRFC5036HopCountAboveMaximumDrawsLoopDetected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L206) | unit/verify | mutant, verified |

### [`RFC5036-3.4.4.1-3`](#rfc5036-3.4.4.1-3)

If Loop Detection is configured, the LSR MUST follow the procedures specified in Section "Loop Detection". (§3.4.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.4.1-3, so there is no linked test.

### [`RFC5036-3.4.5.1.1-1`](#rfc5036-3.4.5.1.1-1)

An LSR that receives a Path Vector in a Label Request message MUST perform the procedures described in Section "Loop Detection". (§3.4.5.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.5.1.1-1, so there is no linked test.

### [`RFC5036-3.4.5.1.1-2`](#rfc5036-3.4.5.1.1-2)

If the LSR detects a loop, it MUST reject the Label Request message. (§3.4.5.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.5.1.1-2, so there is no linked test.

### [`RFC5036-3.4.5.1.1-3`](#rfc5036-3.4.5.1.1-3)

If the LSR detects a loop, it MUST reject the Label Request message. The LSR MUST: 1. Transmit a Notification message to the sending LSR signaling "Loop Detected". 2. Not propagate the Label Request message further. (§3.4.5.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.5.1.1-3, so there is no linked test.

### [`RFC5036-3.4.5.1.2-1`](#rfc5036-3.4.5.1.2-1)

An LSR that receives a Path Vector in a Label Mapping message MUST perform the procedures described in Section "Loop Detection". (§3.4.5.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.5.1.2-1, so there is no linked test.

### [`RFC5036-3.4.5.1.2-2`](#rfc5036-3.4.5.1.2-2)

If the LSR detects a loop, it MUST reject the Label Mapping message in order to prevent a forwarding loop. (§3.4.5.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.5.1.2-2, so there is no linked test.

### [`RFC5036-3.4.5.1.2-3`](#rfc5036-3.4.5.1.2-3)

If the LSR detects a loop, it MUST reject the Label Mapping message in order to prevent a forwarding loop. The LSR MUST: 1. Transmit a Label Release message carrying a Status TLV to the sending LSR to signal "Loop Detected". 2. Not propagate the message further. 3. Check whether the Label Mapping message is for an existing LSP. If so, the LSR must unsplice any upstream labels that are spliced to the downstream label for the FEC. (§3.4.5.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.4.5.1.2-3, so there is no linked test.

### [`RFC5036-3.5-1`](#rfc5036-3.5-1)

For messages that have required parameters, the required parameters MUST appear in the order specified by the individual message specifications (§3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC5036RequiredParametersInSpecifiedOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L334) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-2`](#rfc5036-3.5.3-2)

If the session is for a label-controlled ATM link or a label-controlled Frame Relay link, then Downstream on Demand MUST be used (§3.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.3-2, so there is no linked test.

### [`RFC5036-3.5.3-3`](#rfc5036-3.5.3-3)

Otherwise, Downstream Unsolicited MUST be used (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. On non-ATM/non-Frame-Relay sessions, InitProposesDownstreamUnsolicited pins A=0 in the sent Common Session Parameters. InitOnDemandProposalKeepsDownstreamUnsolicited constructs A=1, confirms decoding, processes Initialization plus peer KeepAlive, requires Operational and strict timeout-only silence, then successfully sends and reads an unsolicited Mapping. handleInit retains Downstream Unsolicited regardless of peer A, and runSession advertises local bindings without a request.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitOnDemandProposalKeepsDownstreamUnsolicited`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L103) | unit/verify | mutant, verified |
| positive | [`TestRFC5036InitProposesDownstreamUnsolicited`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L83) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-4`](#rfc5036-3.5.3-4)

If the label advertisement discipline determined in this way is unacceptable to an LSR, it MUST send a Session Rejected/Parameters Advertisement Mode Notification message in response to the Initialization message and not establish the session (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Reviewed the negative-only annotation: handleInit accepts Downstream Unsolicited for all supported IP sessions and has no unacceptable advertisement-mode policy. The A=1 control requires Operational, timeout-only silence rather than EOF, and a subsequent unsolicited Mapping. Thus the tested supported negotiation cannot spuriously reject an acceptable mode; no absent ATM/Frame Relay capability is claimed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitOnDemandProposalKeepsDownstreamUnsolicited`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L107) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-5`](#rfc5036-3.5.3-5)

The configured maximum Path Vector length. MUST be 0 if Loop Detection is disabled (D = 0). (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC5036InitPathVectorLimitZeroWithoutLoopDetection reads the Initialization ze sends and checks D=0 with PVLim 0; TestRFC5036EncodeInitDropsPathVectorLimitWithoutLoopDetection gives EncodeInit a limit of 7 and checks 0 reaches the wire beside D=0 and 7 beside D=1.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036EncodeInitDropsPathVectorLimitWithoutLoopDetection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L165) | unit/verify | mutant, verified |
| positive | [`TestRFC5036InitPathVectorLimitZeroWithoutLoopDetection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L149) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-6`](#rfc5036-3.5.3-6)

This field is reserved. It MUST be set to zero on transmission and ignored on receipt. (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read both reserved-bit tests and EncodeInit/DecodeInit. Transmission requires all six reserved bits zero. Reception sets all six, requires neither A nor D set, processes Initialization plus peer KeepAlive to Operational, pins negotiated 30s and now requires a deadline timeout for silence (EOF fails). The initialization guard continues to accept the conforming message types; reserved bits do not change negotiation.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitReservedBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L215) | unit/verify | mutant, verified |
| positive | [`TestRFC5036InitReservedBitsZeroOnTransmission`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L201) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-7`](#rfc5036-3.5.3-7)

The receiving LSR MUST calculate the maximum PDU length for the session by using the smaller of its and its peer's proposals for Max PDU Length (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. First judgment. Live InitMaxPDULengthTakesTheSmallerProposal preserves proposals 1000,255,100,0 and pins negotiated values 1000,4096,4096,4096, a KeepAlive response, OPENREC before peer KeepAlive, Operational afterward and timeout-only silence. Independent 8000 proposal control pins the unchanged local maximum 4096. Reviewed handleInit normalization at <=255 and minimum selection. This proves negotiation, not a separate promise about enforcing received PDU size.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitMaxPDULengthNeverRaisedAboveOwnProposal`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L309) | unit/verify | mutant, verified |
| positive | [`TestRFC5036InitMaxPDULengthTakesTheSmallerProposal`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L252) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-8`](#rfc5036-3.5.3-8)

If the maximum PDU length determined this way is unacceptable to an LSR, it MUST send a Session Rejected/Parameters Max PDU Length Notification message in response to the Initialization message and not establish the session (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. First judgment; negative-only annotation is supported by handleInit: no Max PDU proposal is unacceptable to this implementation after <=255 normalization and minimum selection. Four live cases require KeepAlive rather than Notification, exact negotiated maximum, OPENREC then peer-KeepAlive Operational, and a timeout rather than EOF. No fatal rejection branch for an unsupported policy is invented.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitMaxPDULengthTakesTheSmallerProposal`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L255) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-9`](#rfc5036-3.5.3-9)

If there is no matching Hello adjacency, the LSR MUST send a Session Rejected/No Hello Notification message in response to the Initialization message and not establish the session. (§3.5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC5036InitFromHelloAdjacencyAccepted checks an Initialization from the adjacency's LDP Identifier goes operational with no write; TestRFC5036InitWithoutHelloAdjacencyRejected checks another LSR ID and another label space each draw Session Rejected/No Hello referring to the Initialization and no session. Re-judged 2026-10-02 (c29 judge): since the RULINGS R4 fix an accepted Initialization takes OPENSENT to OPENREC and only the peer's KeepAlive makes the session operational (RFC 5036 2.5.4), so the unit now appends the peer's KeepAlive to the PDU before asserting operational; the assertion is unchanged, and a rejected or unaccepted Initialization still fails it (processMessages errors before the KeepAlive, and keepaliveReceived refuses without initAccepted).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036InitWithoutHelloAdjacencyRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L270) | unit/verify | mutant, verified |
| positive | [`TestRFC5036InitFromHelloAdjacencyAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_procedures_test.go#L249) | unit/verify | mutant, verified |

### [`RFC5036-3.5.3-10`](#rfc5036-3.5.3-10)

A receiving LSR MUST calculate the intersection between the received range and its own supported label range. (§3.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.3-10, so there is no linked test.

### [`RFC5036-3.5.3-11`](#rfc5036-3.5.3-11)

LSRs MUST NOT establish a session with neighbors for which the intersection of ranges is NULL. (§3.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.3-11, so there is no linked test.

### [`RFC5036-3.5.3-12`](#rfc5036-3.5.3-12)

In this case, the LSR MUST send a Session Rejected/Parameters Label Range Notification message in response to the Initialization message and not establish the session. (§3.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.3-12, so there is no linked test.

### [`RFC5036-3.5.3-13`](#rfc5036-3.5.3-13)

This field is reserved. It MUST be set to zero on transmission and MUST be ignored on receipt. (§3.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.3-13, so there is no linked test.

### [`RFC5036-3.5.3-14`](#rfc5036-3.5.3-14)

When peer LSRs are connected indirectly by means of an ATM VP, the sending LSR SHOULD set the Minimum and Maximum VPI fields to 0, and the receiving LSR MUST ignore the Minimum and Maximum VPI fields. (§3.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.3-14, so there is no linked test.

### [`RFC5036-3.5.4.1-1`](#rfc5036-3.5.4.1-1)

An LSR MUST arrange that its peer receive an LDP message from it at least every KeepAlive Time period (§3.5.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5036KeepalivePacingFollowsNegotiatedTime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L403) | unit/verify | mutant, verified |
| positive | [`TestRFC5036PeerHearsFromZeWithinKeepaliveTime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ldp/rfc5036_sessionparams_test.go#L379) | unit/verify | mutant, verified |

### [`RFC5036-3.5.7-1`](#rfc5036-3.5.7-1)

Label Request Message ID If this Label Mapping message is a response to a Label Request message, it MUST include the Label Request Message ID optional parameter. (§3.5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.7-1, so there is no linked test.

### [`RFC5036-3.5.8.1-1`](#rfc5036-3.5.8.1-1)

Unless its routing table includes an entry that exactly matches the requested Prefix, the LSR MUST respond with a No Route Notification message. (§3.5.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.8.1-1, so there is no linked test.

### [`RFC5036-3.5.8.1-2`](#rfc5036-3.5.8.1-2)

When the receiving LSR responds with a Label Mapping message, the mapping message MUST include a Label Request/Returned Message ID TLV optional parameter that includes the message ID of the Label Request message. (§3.5.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.8.1-2, so there is no linked test.

### [`RFC5036-3.5.8.1-3`](#rfc5036-3.5.8.1-3)

When resources become available, the LSR MUST notify the requesting LSR by sending a Notification message with the Label Resources Available Status Code. (§3.5.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.8.1-3, so there is no linked test.

### [`RFC5036-3.5.8.1-4`](#rfc5036-3.5.8.1-4)

An LSR that receives a No Label Resources response to a Label Request message MUST NOT issue further Label Request messages until it receives a Notification message with the Label Resources Available Status Code (§3.5.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.8.1-4, so there is no linked test.

### [`RFC5036-3.5.9.1-1`](#rfc5036-3.5.9.1-1)

When an LSR receives a Label Abort Request message, if it has not previously responded to the Label Request being aborted with a Label Mapping message or some other Notification message, it MUST acknowledge the abort by responding with a Label Request Aborted Notification message (§3.5.9.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.9.1-1, so there is no linked test.

### [`RFC5036-3.5.9.1-2`](#rfc5036-3.5.9.1-2)

The Notification MUST include a Label Request Message ID TLV that carries the message ID of the aborted Label Request message. (§3.5.9.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.9.1-2, so there is no linked test.

### [`RFC5036-3.5.9.1-3`](#rfc5036-3.5.9.1-3)

An LSR receiving a Label Abort Request message MUST process it immediately, regardless of the downstream state of the LSP, responding with a Label Request Aborted Notification or ignoring it, as appropriate (§3.5.9.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.9.1-3, so there is no linked test.

### [`RFC5036-3.5.11.1-1`](#rfc5036-3.5.11.1-1)

An LSR transmits a Label Release message to a peer when it no longer needs a label previously received from or requested of that peer. An LSR MUST transmit a Label Release message under any of the following conditions: 1. The LSR that sent the label mapping is no longer the next hop for the mapped FEC, and the LSR is configured for conservative operation. 2. The LSR receives a label mapping from an LSR that is not the next hop for the FEC, and the LSR is configured for conservative operation. 3. The LSR receives a Label Withdraw message. (§3.5.11.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.5.11.1-1, so there is no linked test.

### [`RFC5036-3.6.1.1-1`](#rfc5036-3.6.1.1-1)

Implementations that support vendor-private TLVs MUST support a user-accessible configuration interface that causes the U-bit to be set on all transmitted vendor-private TLVs; this requirement MAY be satisfied by a user-accessible configuration interface that prevents transmission of all vendor-private TLVs for which the U- bit is clear. (§3.6.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.6.1.1-1, so there is no linked test.

### [`RFC5036-3.6.1.2-1`](#rfc5036-3.6.1.2-1)

Implementations that support Vendor-Private messages MUST support a user-accessible configuration interface that causes the U-bit to be set on all transmitted Vendor-Private messages; this requirement MAY be satisfied by a user-accessible configuration interface that prevents transmission of all Vendor-Private messages for which the U-bit is clear. (§3.6.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-3.6.1.2-1, so there is no linked test.

### [`RFC5036-A.1.2-1`](#rfc5036-a.1.2-1)

An LSR operating in Downstream Unsolicited mode MUST process any Label Request messages it receives (§A.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-A.1.2-1, so there is no linked test.

### [`RFC5036-A.1.7-1`](#rfc5036-a.1.7-1)

Regardless of the Label Request procedure in use by the LSR, it MUST send a label request if the conditions in NH.13 hold (§A.1.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-A.1.7-1, so there is no linked test.

### [`RFC5036-A.1-1`](#rfc5036-a.1-1)

The requirement on an LDP implementation is that its event handling must have the effect specified by the algorithms. That is, an implementation need not follow exactly the steps specified by the algorithms as long as the effect is identical. (§A.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5036-A.1-1, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc5036.txt |
| Source fingerprint | 4e8e1f1d87e26ed1 |
| Record | standards/rfc/extraction/rfc5036.json |
| Mapped sentences | 74 |
| Declined as scope | 13 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | the RFC title block, status-of-memo and copyright notice | 0 | skipped (front-matter) | the RFC title block, status-of-memo and copyright notice |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `1.3` | not stated | 0 | reviewed | not stated |
| `1.4` | not stated | 0 | reviewed | not stated |
| `1.5` | not stated | 0 | reviewed | not stated |
| `1.6` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.2` | not stated | 0 | reviewed | not stated |
| `2.2.1` | not stated | 0 | reviewed | not stated |
| `2.2.2` | not stated | 0 | reviewed | not stated |
| `2.2.3` | not stated | 0 | reviewed | not stated |
| `2.2.4` | not stated | 0 | reviewed | not stated |
| `2.3` | not stated | 0 | reviewed | not stated |
| `2.4` | not stated | 0 | reviewed | not stated |
| `2.4.1` | not stated | 0 | reviewed | not stated |
| `2.4.2` | not stated | 0 | reviewed | not stated |
| `2.5` | not stated | 0 | reviewed | not stated |
| `2.5.1` | not stated | 0 | reviewed | not stated |
| `2.5.2` | not stated | 1 | reviewed | not stated |
| `2.5.3` | not stated | 3 | reviewed | not stated |
| `2.5.4` | not stated | 0 | reviewed | not stated |
| `2.5.5` | not stated | 0 | reviewed | not stated |
| `2.5.6` | not stated | 0 | reviewed | not stated |
| `2.6` | not stated | 0 | reviewed | not stated |
| `2.6.1` | not stated | 0 | reviewed | not stated |
| `2.6.1.1` | not stated | 0 | reviewed | not stated |
| `2.6.1.2` | not stated | 1 | reviewed | not stated |
| `2.6.2` | not stated | 0 | reviewed | not stated |
| `2.6.2.1` | not stated | 0 | reviewed | not stated |
| `2.6.2.2` | not stated | 0 | reviewed | not stated |
| `2.6.3` | not stated | 0 | reviewed | not stated |
| `2.7` | not stated | 0 | reviewed | not stated |
| `2.8` | not stated | 2 | reviewed | not stated |
| `2.8.1` | not stated | 7 | reviewed | not stated |
| `2.8.2` | not stated | 13 | reviewed | not stated |
| `2.8.3` | not stated | 0 | reviewed | not stated |
| `2.9` | not stated | 1 | reviewed | not stated |
| `2.9.1` | not stated | 0 | reviewed | not stated |
| `2.9.2` | not stated | 0 | reviewed | not stated |
| `2.10` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 1 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `3.3` | not stated | 1 | reviewed | not stated |
| `3.4` | not stated | 0 | reviewed | not stated |
| `3.4.1` | not stated | 0 | reviewed | not stated |
| `3.4.1.1` | not stated | 0 | reviewed | not stated |
| `3.4.2` | not stated | 0 | reviewed | not stated |
| `3.4.2.1` | not stated | 0 | reviewed | not stated |
| `3.4.2.2` | not stated | 3 | reviewed | not stated |
| `3.4.2.3` | not stated | 1 | reviewed | not stated |
| `3.4.3` | not stated | 0 | reviewed | not stated |
| `3.4.4` | not stated | 0 | reviewed | not stated |
| `3.4.4.1` | not stated | 6 | reviewed | not stated |
| `3.4.5` | not stated | 0 | reviewed | not stated |
| `3.4.5.1` | not stated | 0 | reviewed | not stated |
| `3.4.5.1.1` | not stated | 3 | reviewed | not stated |
| `3.4.5.1.2` | not stated | 3 | reviewed | not stated |
| `3.4.6` | not stated | 0 | reviewed | not stated |
| `3.5` | not stated | 1 | reviewed | not stated |
| `3.5.1` | not stated | 0 | reviewed | not stated |
| `3.5.1.1` | not stated | 0 | reviewed | not stated |
| `3.5.1.2` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.1` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.2` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.3` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.4` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.5` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.6` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.7` | not stated | 0 | reviewed | not stated |
| `3.5.1.2.8` | not stated | 0 | reviewed | not stated |
| `3.5.2` | not stated | 1 | reviewed | not stated |
| `3.5.2.1` | not stated | 0 | reviewed | not stated |
| `3.5.3` | not stated | 20 | reviewed | not stated |
| `3.5.3.1` | not stated | 0 | reviewed | not stated |
| `3.5.4` | not stated | 0 | reviewed | not stated |
| `3.5.4.1` | not stated | 2 | reviewed | not stated |
| `3.5.5` | not stated | 0 | reviewed | not stated |
| `3.5.5.1` | not stated | 0 | reviewed | not stated |
| `3.5.6` | not stated | 0 | reviewed | not stated |
| `3.5.6.1` | not stated | 0 | reviewed | not stated |
| `3.5.7` | not stated | 1 | reviewed | not stated |
| `3.5.7.1` | not stated | 0 | reviewed | not stated |
| `3.5.7.1.1` | not stated | 0 | reviewed | not stated |
| `3.5.7.1.2` | not stated | 0 | reviewed | not stated |
| `3.5.7.1.3` | not stated | 0 | reviewed | not stated |
| `3.5.7.1.4` | not stated | 0 | reviewed | not stated |
| `3.5.8` | not stated | 0 | reviewed | not stated |
| `3.5.8.1` | not stated | 4 | reviewed | not stated |
| `3.5.9` | not stated | 0 | reviewed | not stated |
| `3.5.9.1` | not stated | 3 | reviewed | not stated |
| `3.5.10` | not stated | 0 | reviewed | not stated |
| `3.5.10.1` | not stated | 1 | reviewed | not stated |
| `3.5.11` | not stated | 0 | reviewed | not stated |
| `3.5.11.1` | not stated | 1 | reviewed | not stated |
| `3.6` | not stated | 0 | reviewed | not stated |
| `3.6.1` | not stated | 0 | reviewed | not stated |
| `3.6.1.1` | not stated | 2 | reviewed | not stated |
| `3.6.1.2` | not stated | 1 | reviewed | not stated |
| `3.6.2` | not stated | 0 | reviewed | not stated |
| `3.7` | not stated | 0 | reviewed | not stated |
| `3.8` | not stated | 0 | reviewed | not stated |
| `3.9` | not stated | 0 | reviewed | not stated |
| `3.10` | not stated | 0 | reviewed | not stated |
| `3.10.1` | not stated | 0 | reviewed | not stated |
| `3.10.2` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | skipped (iana) | IANA Considerations: name space management guidelines addressed to IANA |
| `4.1` | message type name space allocation policy | 0 | skipped (iana) | message type name space allocation policy |
| `4.2` | TLV type name space allocation policy | 0 | skipped (iana) | TLV type name space allocation policy |
| `4.3` | FEC type name space allocation policy | 0 | skipped (iana) | FEC type name space allocation policy |
| `4.4` | status code name space allocation policy | 0 | skipped (iana) | status code name space allocation policy |
| `4.5` | experiment ID name space allocation policy | 0 | skipped (iana) | experiment ID name space allocation policy |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 0 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `5.3` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | Acknowledgments | 0 | skipped (acknowledgements) | Acknowledgments |
| `9` | References | 0 | skipped (references) | References |
| `9.1` | Normative References | 0 | skipped (references) | Normative References |
| `9.2` | Informative References | 0 | skipped (references) | Informative References |
| `A` | not stated | 1 | reviewed | not stated |
| `A.1` | not stated | 0 | reviewed | not stated |
| `A.1.1` | not stated | 0 | reviewed | not stated |
| `A.1.2` | not stated | 1 | reviewed | not stated |
| `A.1.3` | not stated | 0 | reviewed | not stated |
| `A.1.4` | not stated | 0 | reviewed | not stated |
| `A.1.5` | not stated | 0 | reviewed | not stated |
| `A.1.6` | not stated | 0 | reviewed | not stated |
| `A.1.7` | not stated | 1 | reviewed | not stated |
| `A.1.8` | not stated | 0 | reviewed | not stated |
| `A.1.9` | not stated | 0 | reviewed | not stated |
| `A.1.10` | not stated | 0 | reviewed | not stated |
| `A.1.11` | not stated | 0 | reviewed | not stated |
| `A.1.12` | not stated | 0 | reviewed | not stated |
| `A.1.13` | not stated | 0 | reviewed | not stated |
| `A.1.14` | not stated | 1 | reviewed | not stated |
| `A.1.15` | not stated | 0 | reviewed | not stated |
| `A.2` | not stated | 0 | reviewed | not stated |
| `A.2.1` | not stated | 0 | reviewed | not stated |
| `A.2.2` | not stated | 0 | reviewed | not stated |
| `A.2.3` | not stated | 0 | reviewed | not stated |
| `A.2.4` | not stated | 0 | reviewed | not stated |
| `A.2.5` | not stated | 0 | reviewed | not stated |
| `A.2.6` | not stated | 0 | reviewed | not stated |
| `A.2.7` | not stated | 0 | reviewed | not stated |
| `A.2.8` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `2.8:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | a definition of the document's own keyword usage: it redefines MUST for the Loop Detection paragraphs and states no behavior of its own | For these paragraphs, and only these paragraphs, "MUST" is redefined to mean "MUST if configured for Loop Detection". |
| `2.8:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | an announcement of what the paragraphs that follow specify, not an obligation; the obligations are the paragraphs themselves | The paragraphs specify messages that MUST carry Path Vector and Hop Count TLVs. |
| `3.4.4.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Hop Count TLV section restates the Loop Detection increment rule for the Label Request message that site 2.8.1:3 maps | - If the message is a Label Request message, R MUST increment the received hop count; - If the message is a Label Mapping message, R determines the hop count as follows: |
| `3.4.4.1:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | restates the edge-set reset-to-1 rule for a propagated Label Mapping that site 2.8.2:4 maps | o If R is a member of the edge set of an LSR domain whose LSRs do not perform 'TTL-decrement' and the upstream peer is within that domain, R MUST reset the hop count to 1 before propagating the message. |
| `3.4.4.1:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | restates the otherwise-increment rule for a propagated Label Mapping that site 2.8.2:5 maps | o Otherwise, R MUST increment the received hop count. |
| `3.5.3:10` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | another Reserved field of the session parameter TLVs carrying the identical zero-on-transmit, ignore-on-receipt obligation | It MUST be set to zero on transmission and ignored on receipt. |
| `3.5.3:16` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | another Reserved field of the session parameter TLVs carrying the identical zero-on-transmit, ignore-on-receipt obligation | It MUST be set to zero on transmission and ignored on receipt. |
| `3.5.3:17` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Frame Relay Session Parameters repeat the ATM label range intersection sentence word for word | A receiving LSR MUST calculate the intersection between the received range and its own supported label range. |
| `3.5.3:18` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Frame Relay Session Parameters repeat the NULL-intersection prohibition word for word | LSRs MUST NOT establish a session with neighbors for which the intersection of ranges is NULL. |
| `3.5.3:19` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Frame Relay Session Parameters repeat the Session Rejected/Parameters Label Range sentence word for word | In this case, the LSR MUST send a Session Rejected/Parameters Label Range Notification message in response to the Initialization message and not establish the session. |
| `3.5.3:20` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | another Reserved field of the session parameter TLVs carrying the identical zero-on-transmit, ignore-on-receipt obligation | It MUST be set to zero on transmission and ignored on receipt. |
| `3.6.1.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the vendor-private TLV section repeats the unknown-TLV U-bit rule of the TLV encoding section word for word | Upon receipt of an unknown TLV, if U is clear (=0), a notification MUST be returned to the message originator and the entire message MUST be ignored; if U is set (=1), the unknown TLV is silently ignored and the rest of the message is processed as if the unknown TLV did not exist. |
| `A.1.14:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the detect-change-in-FEC-next-hop algorithm restates the Appendix A obligation to withdraw a broken FEC label binding from the peers it was sent to | An LSR that does so MUST send a Label Withdraw message for the FEC to the peer. |

## Superseded

No document obsoletes RFC 5036, so its obligations are stated where they were written.
