# RFC 9072 - Extended Optional Parameters Length for BGP OPEN Message

Extended Optional Parameters Length for BGP OPEN. Every requirement listed for RFC 9072, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 7 | of 9 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 9 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 9 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 9 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 9 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 20 | 20 of 22 tests linked to requirements, 2 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 9 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 9 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 9 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 9 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 9 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 9 | of 12 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 9 mandatory requirements: they add up to 9. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | Extended Optional Parameters Length for BGP OPEN |
| Automatic checks | Included |
| Requirements | 12 |
| Mandatory requirements (MUST level) | 9 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 23 |
| Tests linked to requirements | 22 |
| Recorded audit verdicts | 6 |
| Fault test records | 20 |
| Summary | `standards/rfc/short/rfc9072.md` |
| Requirement table | `standards/rfc/requirements/rfc9072.md` |
| RFC text | `standards/rfc/full/rfc9072.txt` |

## Automatic checks

Included in automatic checks: Extended Optional Parameters Length for BGP OPEN: nine MUST-level requirements, all met and tested. 2-1 (extended encoding above 255 octets), 2-2 (accept the extended form at 255 octets or fewer), 2-5 (ignore Non-Ext OP Len once the extended format is detected), 2-6 (use the Non-Ext OP Type octet when Non-Ext OP Len is non-zero), 3-1 (decode as extended when Non-Ext OP Len is not 255 and the first type is 255), 3-2 (type code 255 only as the extended marker) and 3-3 (type code 255 elsewhere is an unsupported Optional Parameter) carry positive and negative tags. 2-3 (Non-Ext OP Len is not 0) and 2-4 (Non-Ext OP Type is 255) are {single-polarity: positive}.

## Published support status

**Area:** Extended Optional Parameters Length for BGP OPEN

**Test verification:** 9 of 9 MUST proven

**Evidence:** unit 9

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 7 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 2 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **9** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (7):** [`RFC9072-2-1`](#rfc9072-2-1), [`RFC9072-2-2`](#rfc9072-2-2), [`RFC9072-2-5`](#rfc9072-2-5), [`RFC9072-2-6`](#rfc9072-2-6), [`RFC9072-3-1`](#rfc9072-3-1), [`RFC9072-3-2`](#rfc9072-3-2), [`RFC9072-3-3`](#rfc9072-3-3)

**Annotated (including scoped evidence) (2):** [`RFC9072-2-3`](#rfc9072-2-3), [`RFC9072-2-4`](#rfc9072-2-4)

## Figures

- **MUST bar**: Ze verified 9
- **Overview bar**: Ze MUST verified 9, SHOULD verified 1, Not assessed 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 9 |
| MUST rows kept (the MUST bar) | 9 |
| Ze verified | 9 |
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
| SHOULD / MAY rows | 3 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 2 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc9072.json](../../../../../data/rfc/rfc9072.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC9072-2-1` | However, if the length of the Optional Parameters in the BGP OPEN message does exceed 255, the OPEN message MUST be encoded according to the procedure below. (S2) | MUST | 2 | **positive:** `unit/verify` [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L428). **positive:** `unit/verify` [`TestRFC9072OptionalParamsBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_optional_params_boundary_test.go#L64). **negative:** `unit/verify` [`TestRFC9072OptionalParamsBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_optional_params_boundary_test.go#L67). **negative:** `unit/verify` [`TestTheExtendedEnvelopeAndItsParametersAgree`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_extended_open_test.go#L40) |
| `RFC9072-2-2` | (In any case, an implementation MUST accept an OPEN message that uses the encoding of this specification even if the length of the Optional Parameters is 255 or less.) (S2) | MUST | 2 | **positive:** `unit/verify` [`TestOpenUnpackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L208). **positive:** `unit/verify` [`TestRFC9072ShortExtendedOpenIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_short_extended_open_test.go#L32). **negative:** `unit/verify` [`TestOpenUnpackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L195). **negative:** `unit/verify` [`TestRFC9072ShortExtendedOpenIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_short_extended_open_test.go#L34) |
| `RFC9072-2-3` | The Non-Extended Optional Parameters Length field (Non-Ext OP Len.) SHOULD be set to 255 on transmission and, in any event, MUST NOT be set to 0 (S2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L429). **negative:** no negative test. **{single-polarity}:** writeToExtended sets the Non-Ext OP Len to the constant 0xFF marker (writeToExtended, internal/component/bgp/message/open.go), so it is structurally never 0 and no code path can produce the negative case |
| `RFC9072-2-4` | The subsequent one-octet field (which would be the first Optional Parameter Type field in the non-extended format and is called "Non- Ext OP Type" in the figure above) MUST be set to 255 on transmission. (S2) | MUST | 2 | **positive:** `unit/verify` [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L431). **negative:** no negative test. **{single-polarity}:** writeToExtended sets the Non-Ext OP Type to the constant 0xFF (writeToExtended, internal/component/bgp/message/open.go), so no code path emits any other value and there is no negative case |
| `RFC9072-2-5` | The Non-Extended Optional Parameters Length field (Non-Ext OP Len.) SHOULD be set to 255 on transmission and, in any event, MUST NOT be set to 0; it MUST be ignored on receipt once the use of the extended format is determined positively by inspection of the Non-Extended Optional Parameters Type (Non-Ext OP Type) field. (S2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L40). **negative:** `unit/verify` [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L44) |
| `RFC9072-2-6` | In parsing an OPEN message, if the one-octet Optional Parameters Length field (labeled "Non-Ext OP Len." in Figure 1) is non-zero, a BGP speaker MUST use the value of the octet following the one-octet Optional Parameters Length field (labeled "Non-Ext OP Type" in Figure 1) to determine both the encoding of the Optional Parameters length and the size of the Parameter Length field of individual Optional Parameters. (S2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L46). **negative:** `unit/verify` [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L49) |
| `RFC9072-3-1` | It is not considered a fatal error to receive an OPEN message whose (non-extended) Optional Parameters Length value is not 255 and whose first Optional Parameter type code is 255 -- in this case, the encoding of this specification MUST be used for decoding the message. (S3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L52). **negative:** `unit/verify` [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L55) |
| `RFC9072-3-2` | Although the Optional Parameter type code 255 is used in this specification as the indication that the extended encoding is in use, it is not a bona fide Optional Parameter type code in the usual sense and MUST NOT be used other than as described above. (S3) | MUST NOT | 3 | **positive:** `unit/verify` [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L432). **positive:** `unit/verify` [`TestRFC9072ParameterType255OnlyAsTheExtendedMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_param_type_test.go#L57). **negative:** `unit/verify` [`TestRFC9072ParameterType255OnlyAsTheExtendedMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_param_type_test.go#L59) |
| `RFC9072-3-3` | Although the Optional Parameter type code 255 is used in this specification as the indication that the extended encoding is in use, it is not a bona fide Optional Parameter type code in the usual sense and MUST NOT be used other than as described above. If encountered other than as the Non-Ext OP Type, it MUST be treated as an unrecognized Optional Parameter and handled according to [RFC4271], Section 6.2. (S3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC9072Type255NonIndicatorRejected`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc9072_type255_test.go#L33). **negative:** `unit/verify` [`TestRFC9072Type255NonIndicatorRejected`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc9072_type255_test.go#L36) |
| `RFC9072-2-7` | In the event that the length of the Optional Parameters in the BGP OPEN message does not exceed 255, the encodings of the base BGP specification [RFC4271] SHOULD be used without alteration. (S2) | SHOULD | 2 | **positive:** `unit/verify` [`TestRFC9072OptionalParamsBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_optional_params_boundary_test.go#L72). **negative:** no negative test |
| `RFC9072-2-8` | The Non-Extended Optional Parameters Length field (Non-Ext OP Len.) SHOULD be set to 255 on transmission (S2) | SHOULD | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9072-2-9` | Configuration MAY override this to force the extended format to be used in all cases (S2) | MAY | 2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 9072 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC9072-2-1`](#rfc9072-2-1)

However, if the length of the Optional Parameters in the BGP OPEN message does exceed 255, the OPEN message MUST be encoded according to the procedure below. (S2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against standards/rfc/full/rfc9072.txt Section 2 after commit 19522b471a reworded a sibling comment in TestOpenPackExtendedParams without changing any assertion. All four tags remain sound and carry mutant discrimination records: TestOpenPackExtendedParams checks the 300-octet 255/255 envelope and 2-octet Extended Opt. Parm. Length; TestTheExtendedEnvelopeAndItsParametersAgree packs via capability.PackOptionalParams and writes via Open.WriteTo across base forms 255, 256, 257, 302 and two-param 257, walking the emitted bytes as an independent receiver with 2-octet Parameter Lengths above 255 and classic framing at 255; TestRFC9072OptionalParamsBoundary drives Session.buildOpen across capability totals 0..300 and checks every wire octet of both classic (<=255) and extended (>255) framing.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTheExtendedEnvelopeAndItsParametersAgree`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_extended_open_test.go#L40) | unit/verify | mutant, verified |
| negative | [`TestRFC9072OptionalParamsBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_optional_params_boundary_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L428) | unit/verify | mutant, verified |
| positive | [`TestRFC9072OptionalParamsBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_optional_params_boundary_test.go#L64) | unit/verify | mutant, verified |

### [`RFC9072-2-2`](#rfc9072-2-2)

(In any case, an implementation MUST accept an OPEN message that uses the encoding of this specification even if the length of the Optional Parameters is 255 or less.) (S2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against standards/rfc/full/rfc9072.txt Section 2 after commit 19522b471a modified TestOpenUnpackExtendedParams to narrow the negative tag comment and add assert.Equal(t, tt.wantExtended, msg.ExtendedParams) on every subtest. TestOpenUnpackExtendedParams now proves extended OPENs with Extended Opt. Parm. Length 0 and 6 (<=255) decode without error with ExtendedParams=true and exact parameter lengths, while the standard 4-octet OPEN decodes with ExtendedParams=false. TestRFC9072ShortExtendedOpenIsAccepted is unchanged (with verified UnpackOpen mutant discrimination records for both polarities) and proves a 9-octet extended OPEN decodes with ExtendedParams=true through capability.ParseFromOptionalParams to ASN4 4200000001 while classic framing cannot recover it and a classic OPEN of the same capability decodes with ExtendedParams=false.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenUnpackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L195) | unit/verify | not verified |
| negative | [`TestRFC9072ShortExtendedOpenIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_short_extended_open_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestOpenUnpackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L208) | unit/verify | not verified |
| positive | [`TestRFC9072ShortExtendedOpenIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_short_extended_open_test.go#L32) | unit/verify | mutant, verified |

### [`RFC9072-2-3`](#rfc9072-2-3)

The Non-Extended Optional Parameters Length field (Non-Ext OP Len.) SHOULD be set to 255 on transmission and, in any event, MUST NOT be set to 0 (S2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against standards/rfc/full/rfc9072.txt Section 2 after commit 19522b471a reworded a sibling comment in TestOpenPackExtendedParams without altering any assertion. TestOpenPackExtendedParams requires body[9]==0xFF and exact extended body length 13+len(largeParams), with a verified mutant discrimination record mutating writeToExtended line 177 to 0. The {single-polarity: positive} annotation remains accurate because internal/component/bgp/message/open.go::writeToExtended writes the constant ExtendedParamMarker (0xFF) and no code path can emit 0.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L429) | unit/verify | mutant, verified |

### [`RFC9072-2-4`](#rfc9072-2-4)

The subsequent one-octet field (which would be the first Optional Parameter Type field in the non-extended format and is called "Non- Ext OP Type" in the figure above) MUST be set to 255 on transmission. (S2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against standards/rfc/full/rfc9072.txt Section 2 after commit 19522b471a reworded a sibling comment in TestOpenPackExtendedParams without altering any assertion. TestOpenPackExtendedParams requires body[10]==0xFF at the Non-Ext OP Type offset on transmission, with a verified mutant discrimination record mutating writeToExtended line 178 to 2. The {single-polarity: positive} annotation remains accurate because internal/component/bgp/message/open.go::writeToExtended writes the constant ExtendedParamMarker (0xFF) and no code path emits any other value.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L431) | unit/verify | mutant, verified |

### [`RFC9072-2-5`](#rfc9072-2-5)

The Non-Extended Optional Parameters Length field (Non-Ext OP Len.) SHOULD be set to 255 on transmission and, in any event, MUST NOT be set to 0; it MUST be ignored on receipt once the use of the extended format is determined positively by inspection of the Non-Extended Optional Parameters Type (Non-Ext OP Type) field. (S2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L44) | unit/verify | mutant, verified |
| positive | [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L40) | unit/verify | mutant, verified |

### [`RFC9072-2-6`](#rfc9072-2-6)

In parsing an OPEN message, if the one-octet Optional Parameters Length field (labeled "Non-Ext OP Len." in Figure 1) is non-zero, a BGP speaker MUST use the value of the octet following the one-octet Optional Parameters Length field (labeled "Non-Ext OP Type" in Figure 1) to determine both the encoding of the Optional Parameters length and the size of the Parameter Length field of individual Optional Parameters. (S2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L49) | unit/verify | mutant, verified |
| positive | [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L46) | unit/verify | mutant, verified |

### [`RFC9072-3-1`](#rfc9072-3-1)

It is not considered a fatal error to receive an OPEN message whose (non-extended) Optional Parameters Length value is not 255 and whose first Optional Parameter type code is 255 -- in this case, the encoding of this specification MUST be used for decoding the message. (S3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 9072 Section 3: 'It is not considered a fatal error to receive an OPEN message whose (non-extended) Optional Parameters Length value is not 255 and whose first Optional Parameter type code is 255 -- in this case, the encoding of this specification MUST be used for decoding the message.' message.UnpackOpen decides this for every OPEN a session, a plugin or BMP reads. Lengths 1, 4, 42 and 254 with first type 255 decode in the extended format with the parameters sent. The negative now isolates the type octet: with length 255 and type 2, octets that the extended format would accept fail as a short classic OPEN, and the same octets with type 255 decode. The records break the length half and the type half of the one condition. KNOWN REST: internal/mrt/context.go::openEvidence, which reads a recorded OPEN, and internal/analyze/bgpconn.go::bgpPeerOptionalParams of the developer command `le mrt`, which TestAnalyzePeerASReadsExtendedOpen reads without a tag. Neither receives an OPEN in the daemon. By reading, both take the extended format on the type alone.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L55) | unit/verify | mutant, verified |
| positive | [`TestRFC9072ExtendedDetectionByNonExtOPType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9072_non255_len_test.go#L52) | unit/verify | mutant, verified |

### [`RFC9072-3-2`](#rfc9072-3-2)

Although the Optional Parameter type code 255 is used in this specification as the indication that the extended encoding is in use, it is not a bona fide Optional Parameter type code in the usual sense and MUST NOT be used other than as described above. (S3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against standards/rfc/full/rfc9072.txt Section 3 after commit 19522b471a tightened the RFC9072-3-2 positive tag comment in TestOpenPackExtendedParams to state accurately that the encoder writes 255 in the Non-Ext OP Type position for 300 octets of Optional Parameters. TestRFC9072ParameterType255OnlyAsTheExtendedMarker is unchanged and fills capability values with 0xFF octets through capability.PackOptionalParams and Open.WriteTo, walking the announced wire framing: below 256 octets no 255/255 envelope is emitted and parameter types are [2]; above 255 octets the 255/255 envelope is emitted and every parameter behind it is type 2, tiling the OPEN exactly. All three tags carry verified mutant discrimination records against writeToExtended and packOptionalParamsWith, and all production OPEN builders construct parameters solely via capability.CapabilitiesParam (type 2).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9072ParameterType255OnlyAsTheExtendedMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_param_type_test.go#L59) | unit/verify | mutant, verified |
| positive | [`TestOpenPackExtendedParams`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/open_test.go#L432) | unit/verify | mutant, verified |
| positive | [`TestRFC9072ParameterType255OnlyAsTheExtendedMarker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_param_type_test.go#L57) | unit/verify | mutant, verified |

### [`RFC9072-3-3`](#rfc9072-3-3)

Although the Optional Parameter type code 255 is used in this specification as the indication that the extended encoding is in use, it is not a bona fide Optional Parameter type code in the usual sense and MUST NOT be used other than as described above. If encountered other than as the Non-Ext OP Type, it MUST be treated as an unrecognized Optional Parameter and handled according to [RFC4271], Section 6.2. (S3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9072Type255NonIndicatorRejected`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc9072_type255_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestRFC9072Type255NonIndicatorRejected`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc9072_type255_test.go#L33) | unit/verify | mutant, verified |

### [`RFC9072-2-7`](#rfc9072-2-7)

In the event that the length of the Optional Parameters in the BGP OPEN message does not exceed 255, the encodings of the base BGP specification [RFC4271] SHOULD be used without alteration. (S2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC9072OptionalParamsBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc9072_optional_params_boundary_test.go#L72) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | prose |
| Source | standards/rfc/full/rfc9072.txt |
| Source fingerprint | c40d3ab7b84b736b |
| Record | standards/rfc/extraction/rfc9072.json |
| Mapped sentences | 8 |
| Declined as scope | 1 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 5 | reviewed | not stated |
| `3` | not stated | 3 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | IETF Trust copyright boilerplate in the Status of This Memo section: it binds the extraction of code components from the document, not any BGP speaker behavior, and the keyword is lowercase 'must'. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |

## Superseded

No document obsoletes RFC 9072, so its obligations are stated where they were written.
