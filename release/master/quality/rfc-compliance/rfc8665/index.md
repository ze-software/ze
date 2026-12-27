# RFC 8665 - OSPF Extensions for Segment Routing

OSPF Segment Routing extensions. Every requirement listed for RFC 8665, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 32 | of 51 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 5 | of 51 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 51 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 51 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 83 | 83 of 106 tests linked to requirements, 23 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 14 | of 51 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 33 | of 51 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 51 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 51 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 51 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 51 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 51 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 51 | of 86 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 51 mandatory requirements: they add up to 51. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | OSPF Segment Routing extensions |
| Automatic checks | Included |
| Requirements | 86 |
| Mandatory requirements (MUST level) | 51 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 14 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 106 |
| Tests linked to requirements | 106 |
| Recorded audit verdicts | 33 |
| Fault test records | 83 |
| Summary | `standards/rfc/short/rfc8665.md` |
| Requirement table | `standards/rfc/requirements/rfc8665.md` |
| RFC text | `standards/rfc/full/rfc8665.txt` |

## Automatic checks

Included in automatic checks: OSPF Extensions for Segment Routing

## Published support status

**Area:** OSPF Segment Routing extensions

**Test verification:** 37 of 51 MUST proven

**Evidence:** unit 37

**Unmet:** RFC8665-3.1-4, RFC8665-3.1-5, RFC8665-3.2-8, RFC8665-3.4-2, RFC8665-3.4-3, RFC8665-4-1, RFC8665-4-2, RFC8665-4-3, RFC8665-5-8, RFC8665-5-9, RFC8665-7.1-1, RFC8665-7.1-2, RFC8665-7.1-3, RFC8665-7.2-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 32 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 19 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **51** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (32):** [`RFC8665-3.1-1`](#rfc8665-3.1-1), [`RFC8665-3.1-3`](#rfc8665-3.1-3), [`RFC8665-3.2-1`](#rfc8665-3.2-1), [`RFC8665-3.2-2`](#rfc8665-3.2-2), [`RFC8665-3.2-3`](#rfc8665-3.2-3), [`RFC8665-3.2-6`](#rfc8665-3.2-6), [`RFC8665-3.2-7`](#rfc8665-3.2-7), [`RFC8665-3.2-14`](#rfc8665-3.2-14), [`RFC8665-3.3-1`](#rfc8665-3.3-1), [`RFC8665-3.3-2`](#rfc8665-3.3-2), [`RFC8665-3.3-3`](#rfc8665-3.3-3), [`RFC8665-3.3-4`](#rfc8665-3.3-4), [`RFC8665-3.4-1`](#rfc8665-3.4-1), [`RFC8665-5-1`](#rfc8665-5-1), [`RFC8665-5-2`](#rfc8665-5-2), [`RFC8665-5-3`](#rfc8665-5-3), [`RFC8665-5-4`](#rfc8665-5-4), [`RFC8665-5-5`](#rfc8665-5-5), [`RFC8665-5-6`](#rfc8665-5-6), [`RFC8665-5-7`](#rfc8665-5-7), [`RFC8665-5-16`](#rfc8665-5-16), [`RFC8665-5-10`](#rfc8665-5-10), [`RFC8665-5-11`](#rfc8665-5-11), [`RFC8665-5-12`](#rfc8665-5-12), [`RFC8665-5-13`](#rfc8665-5-13), [`RFC8665-6.1-1`](#rfc8665-6.1-1), [`RFC8665-7.4.1-1`](#rfc8665-7.4.1-1), [`RFC8665-10-1`](#rfc8665-10-1), [`RFC8665-9-1`](#rfc8665-9-1), [`RFC8665-3.1-7`](#rfc8665-3.1-7), [`RFC8665-3.2-15`](#rfc8665-3.2-15), [`RFC8665-3.3-10`](#rfc8665-3.3-10)

**Annotated (including scoped evidence) (19):** [`RFC8665-3.1-2`](#rfc8665-3.1-2), [`RFC8665-3.1-4`](#rfc8665-3.1-4), [`RFC8665-3.1-5`](#rfc8665-3.1-5), [`RFC8665-3.2-4`](#rfc8665-3.2-4), [`RFC8665-3.2-5`](#rfc8665-3.2-5), [`RFC8665-3.2-8`](#rfc8665-3.2-8), [`RFC8665-3.4-2`](#rfc8665-3.4-2), [`RFC8665-3.4-3`](#rfc8665-3.4-3), [`RFC8665-4-1`](#rfc8665-4-1), [`RFC8665-4-2`](#rfc8665-4-2), [`RFC8665-4-3`](#rfc8665-4-3), [`RFC8665-5-8`](#rfc8665-5-8), [`RFC8665-5-9`](#rfc8665-5-9), [`RFC8665-6.1-2`](#rfc8665-6.1-2), [`RFC8665-6.2-1`](#rfc8665-6.2-1), [`RFC8665-7.1-1`](#rfc8665-7.1-1), [`RFC8665-7.1-2`](#rfc8665-7.1-2), [`RFC8665-7.1-3`](#rfc8665-7.1-3), [`RFC8665-7.2-1`](#rfc8665-7.2-1)

## Figures

- **MUST bar**: Ze verified 37, Not built 14
- **Overview bar**: Ze MUST verified 37, SHOULD verified 1, Not assessed 34, Not built 14

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 51 |
| MUST rows kept (the MUST bar) | 51 |
| Ze verified | 37 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 14 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 35 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 34 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8665.json](../../../../../data/rfc/rfc8665.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8665-3.1-1` | If the SR-Algorithm TLV is advertised, Algorithm 0 MUST be included (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC8665SRAlgorithmTLVAdvertisesAlgorithmZeroOnly`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L47). **negative:** `unit/verify` [`TestRFC8665NoSRAlgorithmTLVWhenSRUnconfigured`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L76) |
| `RFC8665-3.1-2` | Local policy at the node claiming support for Algorithm 1 MUST NOT alter the SPF paths computed by Algorithm 1. (§3.1, §8.5) | MUST NOT | 3.1 | **positive:** `unit/verify` [`TestRFC8665SRAlgorithmTLVAdvertisesAlgorithmZeroOnly`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L50). **negative:** no negative test. **{single-polarity}:** ze advertises the single-entry algorithm list 0 and never claims Algorithm 1 -- srBuildAlgorithm encodes that literal list, internal/plugins/ospf/sr.go:154-160 -- and the installer refuses any Prefix-SID whose algorithm is not 0, internal/plugins/ospf/sr_install.go:89-92. There is no Algorithm 1 SPF computation to alter and no violating input to reject, so only the positive direction is meaningful |
| `RFC8665-3.1-3` | When multiple SR-Algorithm TLVs are received from a given router, the receiver MUST use the first occurrence of the TLV in the Router Information Opaque LSA. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC8665SingleAlgorithmAndSRMSInstanceUsed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L130). **negative:** `unit/verify` [`TestRFC8665RepeatedAlgorithmAndSRMSInstancesIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L149) |
| `RFC8665-3.1-4` | If the SR-Algorithm TLV appears in multiple Router Information Opaque LSAs that have different flooding scopes, the SR-Algorithm TLV in the Router Information Opaque LSA with the area-scoped flooding scope MUST be used. (§3.1) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the SR capability read walks every RI Opaque LSA in the LSDB and assigns the per-router entry from whichever view it reaches last, with no flooding-scope comparison -- srRemoteCapabilities iterates e.lsdb.OpaqueLSAsByType at internal/plugins/ospf/sr_install.go:238-241 and its record closure assigns caps[router] and algos[router] at internal/plugins/ospf/sr_install.go:222-229 -- so an AS-scoped RI LSA can override the area-scoped one. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-3.1-5` | If the SR-Algorithm TLV appears in multiple Router Information Opaque LSAs that have the same flooding scope, the SR-Algorithm TLV in the Router Information (RI) Opaque LSA with the numerically smallest Instance ID MUST be used and subsequent instances of the SR-Algorithm TLV MUST be ignored. (§3.1) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the SR capability read compares no Instance ID. The opaque view carries OpaqueID, the RFC 7770 Instance ID, but srRemoteCapabilities ignores it and the last view processed wins, internal/plugins/ospf/sr_install.go:238-241 with the assignment at internal/plugins/ospf/sr_install.go:222-229. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-3.2-1` | Range Size: 3-octet SID/label range size (i.e., the number of SIDs or labels in the range including the first SID/label). It MUST be greater than 0. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L22). **negative:** `unit/verify` [`TestRFC8665RangeSizeZeroRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L54) |
| `RFC8665-3.2-2` | The SID/Label Sub-TLV MUST be included in the SID/Label Range TLV (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L27). **negative:** `unit/verify` [`TestRFC8665RangeWithoutSIDLabelSubTLVRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L81) |
| `RFC8665-3.2-3` | If more than one SID/Label Sub-TLV is present, the SID/ Label Range TLV MUST be ignored. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8665RangeWithSingleSIDLabelAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L96). **negative:** `unit/verify` [`TestRFC8665RangeWithTwoSIDLabelSubTLVsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L107) |
| `RFC8665-3.2-4` | * The originating router MUST encode each range into a different SID/Label Range TLV. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8665EachRangeInItsOwnTLV`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L172). **negative:** no negative test. **{single-polarity}:** srBuildSRGB emits one packet.RITLV per configured range, internal/plugins/ospf/sr.go:167-172, so the encoder cannot express two ranges in one TLV and has no violating output to produce. The receive-side rejection of a range TLV carrying two SID/Label sub-TLVs is the RFC8665-3.2-3 negative test |
| `RFC8665-3.2-5` | The originating router MUST ensure the order is the same after a graceful restart (using checkpointing, nonvolatile storage, or any other mechanism) in order to ensure the SID/Label range and SID index correspondence is preserved across graceful restarts. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8665RangeOrderStableAcrossRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L242). **positive:** `unit/verify` [`TestRFC8665RangeOrderStableThroughConfigRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_range_order_test.go#L34). **negative:** no negative test. **{single-polarity}:** the advertised order is a pure function of the configured SRGB slice -- srBuildSRGB walks it in slice order with no sort and no map iteration, and parseSegmentRouting resolves the one YANG srgb container into a one-element slice on every start (applySRConfig, internal/plugins/ospf/sr_config.go) -- so a restart reproduces the same order by construction and there is no reordered input to reject |
| `RFC8665-3.2-6` | * The receiving router MUST adhere to the order in which the ranges are advertised when calculating a SID/Label from a SID index. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8665ReceivedRangesMappedInAdvertisedOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_srgb_advertised_order_test.go#L16). **positive:** `unit/verify` [`TestRFC8665SRGBIndexUsesAdvertisedOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L124). **negative:** `unit/verify` [`TestRFC8665SRGBIndexOutOfRangeAndOrderSensitivity`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L142) |
| `RFC8665-3.2-7` | * The originating router MUST NOT advertise overlapping ranges. (§3.2) | MUST NOT | 3.2 | **positive:** `unit/verify` [`TestRFC8665NonOverlappingRangesAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L159). **negative:** `unit/verify` [`TestRFC8665OverlappingRangesRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L175) |
| `RFC8665-3.2-8` | * When a router receives multiple overlapping ranges, it MUST conform to the procedures defined in [RFC8660]. (§3.2) | MUST | 3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the receive path appends every decoded SID/Label Range to the originator SRGB with no overlap detection, srDecodeRemoteCapabilities internal/plugins/ospf/sr.go:337-342, and SRGB.Label maps an index by plain concatenation in advertised order, internal/plugins/ospf/sr/srgb.go:93-105, so overlapping received ranges are concatenated rather than resolved per RFC 8660. The non-overlap check covers only this router's own configured ranges, internal/plugins/ospf/sr/config.go:116-121. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-3.2-14` | Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception (§3.2, §3.3, §3.4, §4, §5, §6.1, §6.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8665ReservedFieldIgnoredOnReception`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_reserved_test.go#L51). **negative:** `unit/verify` [`TestRFC8665NonReservedOctetIsRead`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_reserved_test.go#L75) |
| `RFC8665-3.3-1` | Range Size: 3-octet SID/Label range size (i.e., the number of SIDs or labels in the range including the first SID/Label). It MUST be greater than 0. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestRFC8665LocalBlockAdvertisesRangeAndSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L200). **positive:** `unit/verify` [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L24). **negative:** `unit/verify` [`TestRFC8665RangeSizeZeroRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L58) |
| `RFC8665-3.3-2` | The SID/Label Sub-TLV MUST be included in the SRLB TLV (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestRFC8665LocalBlockAdvertisesRangeAndSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L202). **positive:** `unit/verify` [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L30). **negative:** `unit/verify` [`TestRFC8665RangeWithoutSIDLabelSubTLVRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L84) |
| `RFC8665-3.3-3` | If more than one SID/Label Sub-TLV is present, the SRLB TLV MUST be ignored. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestRFC8665RangeWithSingleSIDLabelAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L98). **negative:** `unit/verify` [`TestRFC8665LocalBlockWithTwoSIDLabelsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L225). **negative:** `unit/verify` [`TestRFC8665RangeWithTwoSIDLabelSubTLVsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L110) |
| `RFC8665-3.3-4` | The originating router MUST NOT advertise overlapping ranges. (§3.3) | MUST NOT | 3.3 | **positive:** `unit/verify` [`TestRFC8665NonOverlappingRangesAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L162). **negative:** `unit/verify` [`TestRFC8665OverlappingRangesRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L178) |
| `RFC8665-3.4-1` | When multiple SRMS Preference TLVs are received from a given router, the receiver MUST use the first occurrence of the TLV in the Router Information Opaque LSA. (§3.4) | MUST | 3.4 | **positive:** `unit/verify` [`TestRFC8665SingleAlgorithmAndSRMSInstanceUsed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L132). **negative:** `unit/verify` [`TestRFC8665RepeatedAlgorithmAndSRMSInstancesIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L152) |
| `RFC8665-3.4-2` | If the SRMS Preference TLV appears in multiple Router Information Opaque LSAs that have different flooding scopes, the SRMS Preference TLV in the Router Information Opaque LSA with the narrowest flooding scope MUST be used. (§3.4) | MUST | 3.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the received SRMS preference is decoded into srRemoteCapabilities.SRMSPref, internal/plugins/ospf/sr.go:349-358, and nothing consumes it: srRemoteCapabilities keeps only the SRGB and the algorithm list, internal/plugins/ospf/sr_install.go:222-229, so no narrowest-flooding-scope selection exists. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-3.4-3` | If the SRMS Preference TLV appears in multiple Router Information Opaque LSAs that have the same flooding scope, the SRMS Preference TLV in the Router Information Opaque LSA with the numerically smallest Instance ID MUST be used and subsequent instances of the SRMS Preference TLV MUST be ignored. (§3.4) | MUST | 3.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the decode keeps the first SRMS Preference TLV within one LSA body, internal/plugins/ospf/sr.go:349-358, but nothing compares instances across LSAs and the preference is never consumed, internal/plugins/ospf/sr_install.go:222-229, so there is no smallest-Instance-ID tie-break. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-4-1` | all prefix ranges included in a single OSPF Extended Prefix Opaque LSA MUST have the same flooding scope. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze originates no OSPF Extended Prefix Range TLV for IPv4. extPrefixOnOriginate builds one Extended Prefix Opaque LSA per advertised prefix carrying a single Extended Prefix TLV, internal/plugins/ospf/ext_prefix.go:61-80, and never populates ExtPrefixLSA.Ranges; the range value encoder exists at internal/plugins/ospf/sr/codec.go:482-494 with no caller outside tests, so no code assigns a flooding scope to a prefix range or keeps the ranges in one LSA scope-uniform. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-4-2` | An Area Border Router (ABR) that is advertising the OSPF Extended Prefix Range TLV between areas MUST set this bit. (§4, §7.1) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** EncodeExtPrefixRangeValueV4 takes an iaFlag argument and writes the IA-Flag bit, internal/plugins/ospf/sr/codec.go:482-494, but no ABR path calls it: the IPv4 Extended Prefix originator emits only Extended Prefix TLVs, internal/plugins/ospf/ext_prefix.go:61-80, and the only inter-area Prefix-SID propagation is the IPv6 one, internal/plugins/ospf/sr_interarea_v6.go:60-83, so no OSPFv2 ABR sets the IA-Flag. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-4-3` | The Range Size MUST NOT exceed the number of prefixes that could be satisfied by the Prefix Length without including the IPv4 multicast address range (224.0.0.0/3). (§4) | MUST NOT | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the Extended Prefix Range encoder writes the caller's Range Size verbatim with no capacity check against the Prefix Length and no 224.0.0.0/3 exclusion, EncodeExtPrefixRangeValueV4 internal/plugins/ospf/sr/codec.go:482-494, and the decoder reads it back unchecked, internal/plugins/ospf/sr/codec.go:497-523. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-5-1` | Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665PrefixSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L209). **negative:** `unit/verify` [`TestRFC8665PrefixSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L224) |
| `RFC8665-5-2` | NP-Flag: No-PHP (Penultimate Hop Popping) Flag. If set, then the penultimate hop MUST NOT pop the Prefix-SID before delivering packets to the node that advertised the Prefix-SID. (§5) | MUST NOT | 5 | **positive:** `unit/verify` [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L306). **negative:** `unit/verify` [`TestRFC8665PHPPopsWhenNoPHPFlagClear`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L331) |
| `RFC8665-5-3` | E-Flag: Explicit Null Flag. If set, any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with the Explicit NULL label (0 for IPv4) before forwarding the packet. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665ExplicitNullPushedAsLabelZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L16). **positive:** `unit/verify` [`TestRFC8665ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L344). **negative:** `unit/verify` [`TestRFC8665NoExplicitNullWithoutEFlag`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L31). **negative:** `unit/verify` [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L311) |
| `RFC8665-5-4` | A router receiving a Prefix-SID from a remote node and with an algorithm value that the remote node has not advertised in the SR-Algorithm TLV (Section 3.1) MUST ignore the Prefix-SID Sub- TLV. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665PrefixSIDInstalledWhenAlgorithmAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L311). **negative:** `unit/verify` [`TestRFC8665PrefixSIDIgnoredWhenAlgorithmNotAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L351) |
| `RFC8665-5-5` | All other combinations of V-Flag and L-Flag are invalid and any SID Advertisement received with an invalid setting for V- and L-Flags MUST be ignored. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665ValidVLCombinationsDecode`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L247). **negative:** `unit/verify` [`TestRFC8665InvalidVLCombinationIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L279) |
| `RFC8665-5-6` | If an OSPF router advertises multiple Prefix-SIDs for the same prefix, topology, and algorithm, all of them MUST be ignored (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L67). **positive:** `unit/verify` [`TestRFC8665PrefixSIDInstalledWhenAlgorithmAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L314). **positive:** `unit/verify` [`TestRFC8665PrefixSIDsOfDifferentAlgorithmsNotDuplicate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L218). **positive:** `unit/verify` [`TestRFC8665TILFAIgnoresDuplicatePrefixSIDs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_tilfa_duplicate_test.go#L17). **negative:** `unit/verify` [`TestRFC8665DuplicatePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L422). **negative:** `unit/verify` [`TestRFC8665OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L50). **negative:** `unit/verify` [`TestRFC8665PrefixSIDsOfDifferentAlgorithmsNotDuplicate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L229). **negative:** `unit/verify` [`TestRFC8665TILFAIgnoresDuplicatePrefixSIDs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_tilfa_duplicate_test.go#L19) |
| `RFC8665-5-7` | When calculating the outgoing label for the prefix, the router MUST take into account, as described below, the E-, NP-, and M-Flags advertised by the next-hop router if that router advertised the SID for the prefix. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665NextHopEAndMFlagsApplied`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_nexthop_flags_test.go#L81). **positive:** `unit/verify` [`TestRFC8665NextHopFlagsAppliedWhereSIDAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L473). **negative:** `unit/verify` [`TestRFC8665OriginatorFlagsNotAppliedAtTransitHop`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L522) |
| `RFC8665-5-16` | This MUST be done regardless of whether the next-hop router contributes to the best path to the prefix. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665NextHopFlagsAppliedOffBestPath`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_nexthop_off_best_path_test.go#L73). **negative:** `unit/verify` [`TestRFC8665OffPathAdvertiserFlagsNotAppliedToNextHop`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_nexthop_off_best_path_test.go#L124) |
| `RFC8665-5-8` | The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to inter-area prefixes that are originated by the ABR based on intra-area or inter-area reachability between areas unless the advertised prefix is directly attached to the ABR. (§5) | MUST | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the IPv4 Prefix-SID builder copies the NP and E flags straight from configuration and never forces NP set with E clear for an inter-area prefix originated by an ABR, srBuildPrefixSID internal/plugins/ospf/sr.go:197-213, which matches only on the configured prefix and ignores the ctx.RouteType it is handed. The equivalent rule exists only for IPv6, v6InterAreaPrefixSIDRule internal/plugins/ospf/sr_interarea_v6.go:35-43. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-5-9` | The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to redistributed prefixes, unless the redistributed prefix is directly attached to the Autonomous System Boundary Router (ASBR). (§5) | MUST | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the same builder applies no NP-set / E-clear rule to a redistributed prefix, srBuildPrefixSID internal/plugins/ospf/sr.go:197-213; the AS-external Extended Prefix advertisement carries whatever flags the prefix-sid configuration sets, internal/plugins/ospf/ext_prefix.go:162-176. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-5-10` | If the NP-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST pop the Prefix-SID. This is equivalent to the penultimate hop-popping mechanism used in the MPLS data plane. The received E-Flag is ignored. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665PHPPopsWhenNoPHPFlagClear`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L328). **negative:** `unit/verify` [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L315) |
| `RFC8665-5-11` | If the NP-Flag is set and the E-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST keep the Prefix-SID on top of the stack. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L309). **negative:** `unit/verify` [`TestRFC8665ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L349) |
| `RFC8665-5-12` | If both the NP-Flag and E-Flag are set, then: Any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with an Explicit NULL label. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665ExplicitNullPushedAsLabelZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L19). **positive:** `unit/verify` [`TestRFC8665ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L347). **negative:** `unit/verify` [`TestRFC8665MappingServerFlagClearHonorsNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L380). **negative:** `unit/verify` [`TestRFC8665NoExplicitNullWithoutEFlag`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L33). **negative:** `unit/verify` [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L313) |
| `RFC8665-5-13` | When the M-Flag is set, the NP-Flag and the E-Flag MUST be ignored on reception (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8665MappingServerFlagIgnoresNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L364). **negative:** `unit/verify` [`TestRFC8665MappingServerFlagClearHonorsNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L378) |
| `RFC8665-6.1-1` | Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§6.1) | MUST | 6.1 | **positive:** `unit/verify` [`TestRFC8665AdjSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L393). **negative:** `unit/verify` [`TestRFC8665AdjSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L412) |
| `RFC8665-6.1-2` | When the P-Flag is set, the Adj-SID MUST be persistent (§6.1) | MUST | 6.1 | **positive:** `unit/verify` [`TestRFC8665AdjSIDNeverClaimsPersistence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L268). **negative:** no negative test. **{single-polarity}:** every Adj-SID is allocated from the SRLB when the adjacency reaches Full and freed when it drops, and it is advertised with only the V and L flags set, srAdjManager.neighborFull internal/plugins/ospf/sr_adjsid.go:62-69 with the flag encoder at internal/plugins/ospf/sr/codec.go:115-133, so ze never sets the P-Flag and the persistence obligation never binds. A negative case needs ze to advertise P without persistence, which the encoder cannot produce |
| `RFC8665-6.2-1` | When the P-Flag is set, the LAN Adjacency SID MUST be persistent (§6.2) | MUST | 6.2 | **positive:** `unit/verify` [`TestRFC8665AdjSIDNeverClaimsPersistence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L274). **negative:** no negative test. **{single-polarity}:** the LAN Adjacency SID is allocated by the same code path with lan set, srAdjManager.neighborFull internal/plugins/ospf/sr_adjsid.go:62-69, so it too carries the P-Flag clear and the persistence obligation never binds |
| `RFC8665-7.1-1` | An SR Mapping Server MUST use the OSPF Extended Prefix Range TLV when advertising SIDs for prefixes (§7.1) | MUST | 7.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze runs no SR Mapping Server for IPv4. Nothing originates an Extended Prefix Range TLV into an Extended Prefix Opaque LSA -- ExtPrefixLSA.Ranges is populated only by the decoder, internal/plugins/ospf/packet/ext_prefix.go:165-168, and read only by the show path, internal/plugins/ospf/ext_render.go:106 -- and the M-Flag is never set on an originated Prefix-SID, internal/plugins/ospf/sr.go:204-208. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-7.1-2` | When propagating an OSPF Extended Prefix Range TLV between areas, ABRs MUST set the IA-Flag (§7.1) | MUST | 7.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the IA-Flag argument of EncodeExtPrefixRangeValueV4, internal/plugins/ospf/sr/codec.go:482-494, has no ABR caller: the IPv4 Extended Prefix originator emits only Extended Prefix TLVs and propagates no prefix range between areas, internal/plugins/ospf/ext_prefix.go:61-80 and internal/plugins/ospf/ext_prefix.go:136-160. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-7.1-3` | Multiple Mapping Servers can advertise Prefix-SIDs for the same prefix; in which case, the same Prefix-SID MUST be advertised by all of them. (§7.1) | MUST | 7.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze advertises no mapping-server Prefix-SIDs, so it enforces no consistency between mapping servers: the Prefix-SID builder emits only this router's own configured node SIDs with the M-Flag clear, internal/plugins/ospf/sr.go:197-213, and the receive path keeps one Prefix-SID per prefix and marks a second one duplicate whatever its source, internal/plugins/ospf/sr_install.go:274-278. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-7.2-1` | In order to support SR in a multiarea environment, OSPFv2 MUST propagate Prefix-SID information between areas. (§7.2) | MUST | 7.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** OSPFv2 does not propagate a learned Prefix-SID between areas. srBuildPrefixSID attaches a Prefix-SID only when the prefix matches an entry in this router's own segment-routing configuration, internal/plugins/ospf/sr.go:202-212, so the inter-area Extended Prefix TLV an ABR originates from its self Type-3 summaries, internal/plugins/ospf/ext_prefix.go:136-160, carries no Prefix-SID for a remote prefix. Inter-area propagation exists only for IPv6, v6OriginateInterAreaSR internal/plugins/ospf/sr_interarea_v6.go:60-83. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| `RFC8665-7.4.1-1` | If the adjacency transitions to a state lower than 2-Way, then the Adj-SID Advertisement MUST be withdrawn from the area. (§7.4.1) | MUST | 7.4.1 | **positive:** `unit/verify` [`TestRFC8665AdjSIDWithdrawnThroughNeighborSink`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_adjsid_withdraw_test.go#L20). **positive:** `unit/verify` [`TestRFC8665AdjSIDWithdrawnWhenAdjacencyDrops`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L566). **negative:** `unit/verify` [`TestRFC8665AdjSIDWithdrawKeyedByAdjacency`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L601) |
| `RFC8665-10-1` | Implementations MUST assure that malformed TLVs and sub-TLVs defined in this document are detected and do not provide a vulnerability for attackers to crash the OSPFv2 router or routing process. (§10) | MUST | 10 | **positive:** `unit/verify` [`TestRFC8665WellFormedTLVsDecode`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L469). **negative:** `unit/verify` [`TestRFC8665TruncatedTLVsRejectedWithoutPanic`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L484). **negative:** `unit/verify` [`TestRFC8665ZeroLengthSRAlgorithmIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_sr_algorithm_length_test.go#L16) |
| `RFC8665-9-1` | For any new TLVs/sub-TLVs defined in this document, if the length is invalid, the LSA in which it is advertised is considered malformed and MUST be ignored. (§9) | MUST | 9 | **positive:** `unit/verify` [`TestRFC8665LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L56). **positive:** `unit/verify` [`TestRFC8665LengthInvalidAdjSIDIgnoresExtendedLinkLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L121). **positive:** `unit/verify` [`TestRFC8665LengthInvalidSubTLVIgnoredByBGPLSExport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L146). **positive:** `unit/verify` [`TestRFC8665LengthInvalidSubTLVIgnoresExtendedPrefixLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L72). **positive:** `unit/verify` [`TestRFC8665LengthInvalidTLVIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_malformed_lsa_test.go#L47). **positive:** `unit/verify` [`TestRFC8665WellFormedTLVsDecode`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L467). **negative:** `unit/verify` [`TestRFC8665LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L68). **negative:** `unit/verify` [`TestRFC8665LengthInvalidAdjSIDIgnoresExtendedLinkLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L129). **negative:** `unit/verify` [`TestRFC8665LengthInvalidSRGBIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_malformed_lsa_test.go#L20). **negative:** `unit/verify` [`TestRFC8665LengthInvalidSubTLVIgnoredByBGPLSExport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L148). **negative:** `unit/verify` [`TestRFC8665LengthInvalidSubTLVIgnoresExtendedPrefixLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L84). **negative:** `unit/verify` [`TestRFC8665LengthInvalidTLVIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_malformed_lsa_test.go#L56). **negative:** `unit/verify` [`TestRFC8665TruncatedTLVsRejectedWithoutPanic`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L479) |
| `RFC8665-3.1-6` | The SR-Algorithm TLV is optional. It SHOULD only be advertised once in the Router Information Opaque LSA. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.2-9` | Reserved: SHOULD be set to 0 on transmission (§3.2, §3.3, §3.4, §4, §5, §6.1, §6.2) | SHOULD | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.3-5` | Each time a SID from the SRLB is allocated, it SHOULD also be reported to all components (e.g., controller or applications) in order for these components to have an up-to-date view of the current SRLB allocation. (§3.3) | SHOULD | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.4-4` | For the purpose of the SRMS Preference TLV advertisement, AS-scoped flooding SHOULD be used. (§3.4) | SHOULD | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-5-14` | However, PHP behavior SHOULD be done in the following cases: The Prefix is intra-area type and the downstream neighbor is the originator of the prefix. The Prefix is inter-area type and the downstream neighbor is an ABR, which is advertising prefix reachability and is also generating the Extended Prefix TLV with the A-Flag set for this prefix as described in Section 2.1 of [RFC7684]. The Prefix is external type and the downstream neighbor is an ASBR, which is advertising prefix reachability and is also generating the Extended Prefix TLV with the A-Flag set for this prefix as described in Section 2.1 of [RFC7684]. (§5) | SHOULD | 5 | **positive:** `unit/verify` [`TestRFC8665AttachedAdvertisersFromAFlag`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_php_test.go#L183). **positive:** `unit/verify` [`TestRFC8665MappedSIDIntraAreaPHPThroughSPFRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_intra_spf_test.go#L128). **positive:** `unit/verify` [`TestRFC8665MappedSIDPHPInListedCases`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_php_test.go#L92). **positive:** `unit/verify` [`TestRFC8665MappedSIDPHPThroughSPFRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_spf_test.go#L175). **negative:** `unit/verify` [`TestRFC8665MappedSIDIntraAreaKeepsLabelTowardTransitRouter`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_intra_spf_test.go#L147). **negative:** `unit/verify` [`TestRFC8665MappedSIDKeepsLabelOutsideListedCases`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_php_test.go#L123). **negative:** `unit/verify` [`TestRFC8665MappedSIDKeepsLabelThroughSPFRoutesOutsideListedCases`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_spf_test.go#L201) |
| `RFC8665-7.3-1` | When an ASBR, which supports SR, generates Type-5 LSAs, it SHOULD also originate OSPF Extended Prefix Opaque LSAs as described in [RFC7684]. (§7.3) | SHOULD | 7.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-7.3-2` | When a Not-So-Stubby Area (NSSA) [RFC3101] ABR translates Type-7 LSAs into Type-5 LSAs, it SHOULD also advertise the Prefix-SID for the prefix. (§7.3) | SHOULD | 7.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-10-2` | While OSPF is under a single administrative domain, there can be deployments where potential attackers have access to one or more networks in the OSPF routing domain. In these deployments, stronger authentication mechanisms such as those specified in [RFC7474] SHOULD be used. (§10) | SHOULD | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-9-2` | Reception of malformed TLVs or sub-TLVs SHOULD be counted and/or logged for further analysis. (§10) | SHOULD | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-9-3` | Logging of malformed TLVs and sub-TLVs SHOULD be rate limited to prevent a Denial of Service (DoS) attack (distributed or otherwise) from overloading the OSPF control plane. (§10) | SHOULD | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.2-10` | Prefix-SIDs MAY be advertised in the form of an index (§3.2) | MAY | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.2-11` | The SID/Label Range TLV MAY appear multiple times (§3.2) | MAY | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.2-12` | Only a single SID/Label Sub-TLV MAY be advertised in the SID/Label Range TLV (§3.2) | MAY | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.2-13` | Multiple occurrences of the SID/Label Range TLV MAY be advertised in order to advertise multiple ranges. (§3.2) | MAY | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.3-6` | SIDs from the SRLB MAY be used for Adjacency SIDs but also by components other than the OSPF protocol. (§3.3) | MAY | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.3-7` | The SRLB TLV MAY appear multiple times in the Router Information Opaque LSA (§3.3) | MAY | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.3-8` | Only a single SID/Label Sub-TLV MAY be advertised in the SRLB TLV (§3.3) | MAY | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.3-9` | A router advertising the SRLB TLV MAY also have other label ranges, outside of the SRLB, used for its local allocation purposes and not advertised in the SRLB TLV. (§3.3) | MAY | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.4-5` | The SRMS Preference TLV MAY only be advertised once in the Router Information Opaque LSA (§3.4) | MAY | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.4-6` | If the SRMS advertisements from the SRMS server are only used inside the SRMS server's area, area-scoped flooding MAY be used. (§3.4) | MAY | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-4-4` | Multiple OSPF Extended Prefix Range TLVs MAY be advertised in each OSPF Extended Prefix Opaque LSA (§4) | MAY | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-5-15` | The Prefix-SID Sub-TLV is a sub-TLV of the OSPF Extended Prefix TLV described in [RFC7684] and the OSPF Extended Prefix Range TLV described in Section 4. It MAY appear more than once in the parent TLV (§5) | MAY | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.1-3` | Adj-SID is an optional sub-TLV of the Extended Link TLV defined in [RFC7684]. It MAY appear multiple times in the Extended Link TLV. (§6.1) | MAY | 6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.1-4` | An SR-capable router MAY allocate an Adj-SID for each of its adjacencies and set the B-Flag when the adjacency is eligible for protection by an FRR mechanism (IP or MPLS) as described in Section 3.5 of [RFC8402]. (§6.1) | MAY | 6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.1-5` | An SR-capable router MAY allocate more than one Adj-SID to an adjacency (§6.1) | MAY | 6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.1-6` | An SR-capable router MAY allocate the same Adj-SID to different adjacencies (§6.1) | MAY | 6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.1-7` | When set, the G-Flag indicates that the Adj-SID refers to a group of adjacencies (and therefore MAY be assigned to other adjacencies as well). (§6.1) | MAY | 6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.1-8` | When the P-Flag is not set, the Adj-SID MAY be persistent (§6.1) | MAY | 6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.2-2` | The LAN Adjacency SID is an optional sub-TLV of the Extended Link TLV defined in [RFC7684]. It MAY appear multiple times in the Extended Link TLV. (§6.2) | MAY | 6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-6.2-3` | When the P-Flag is not set, the LAN Adjacency SID MAY be persistent (§6.2) | MAY | 6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-7.1-4` | An OSPFv2 router that supports Segment Routing MAY advertise Prefix- SIDs for any prefix to which it is advertising reachability (e.g., a loopback IP address as described in Section 5). (§7.1) | MAY | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-7.4.1-2` | An Adj-SID MAY be advertised for any adjacency on a point-to-point (P2P) link that is in neighbor state 2-Way or higher. (§7.4.1) | MAY | 7.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-7.4.1-3` | If the adjacency on a P2P link transitions from the FULL state, then the Adj-SID for that adjacency MAY be removed from the area. (§7.4.1) | MAY | 7.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-7.4.2-1` | When Segment Routing is used, each router on the broadcast, NBMA, or hybrid network MAY advertise the Adj-SID for its adjacency to the DR using the Adj-SID Sub-TLV as described in Section 6.1. (§7.4.2) | MAY | 7.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-7.4.2-2` | SR-capable routers MAY also advertise a LAN Adjacency SID for other neighbors (e.g., Backup Designated Router, DR-OTHER, etc.) on the broadcast, NBMA, or hybrid network using the LAN Adj-SID Sub-TLV as described in Section 6.2. (§7.4.2) | MAY | 7.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8665-3.1-7` | For the purpose of SR-Algorithm TLV advertisement, area-scoped flooding is REQUIRED. (§3.1) | REQUIRED | 3.1 | **positive:** `unit/verify` [`TestRFC8665SRCapabilityTLVsAreAreaScoped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L88). **negative:** `unit/verify` [`TestRFC8665SRCapabilityTLVsAbsentFromOtherScopes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L112) |
| `RFC8665-3.2-15` | For the purpose of SID/ Label Range TLV advertisement, area-scoped flooding is REQUIRED. (§3.2) | REQUIRED | 3.2 | **positive:** `unit/verify` [`TestRFC8665SRCapabilityTLVsAreAreaScoped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L92). **negative:** `unit/verify` [`TestRFC8665SRCapabilityTLVsAbsentFromOtherScopes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L115) |
| `RFC8665-3.3-10` | For the purpose of SRLB TLV advertisement, area-scoped flooding is REQUIRED. (§3.3) | REQUIRED | 3.3 | **positive:** `unit/verify` [`TestRFC8665SRCapabilityTLVsAreAreaScoped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L94). **negative:** `unit/verify` [`TestRFC8665SRCapabilityTLVsAbsentFromOtherScopes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L117) |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8665-3.1-4`](#rfc8665-3.1-4) If the SR-Algorithm TLV appears in multiple Router Information Opaque LSAs that have different flooding scopes, the SR-Algorithm TLV in the Router Information Opaque LSA with the area-scoped flooding scope MUST be used. (§3.1) | {gap}, no test | the SR capability read walks every RI Opaque LSA in the LSDB and assigns the per-router entry from whichever view it reaches last, with no flooding-scope comparison -- srRemoteCapabilities iterates e.lsdb.OpaqueLSAsByType at internal/plugins/ospf/sr_install.go:238-241 and its record closure assigns caps[router] and algos[router] at internal/plugins/ospf/sr_install.go:222-229 -- so an AS-scoped RI LSA can override the area-scoped one. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-3.1-5`](#rfc8665-3.1-5) If the SR-Algorithm TLV appears in multiple Router Information Opaque LSAs that have the same flooding scope, the SR-Algorithm TLV in the Router Information (RI) Opaque LSA with the numerically smallest Instance ID MUST be used and subsequent instances of the SR-Algorithm TLV MUST be ignored. (§3.1) | {gap}, no test | the SR capability read compares no Instance ID. The opaque view carries OpaqueID, the RFC 7770 Instance ID, but srRemoteCapabilities ignores it and the last view processed wins, internal/plugins/ospf/sr_install.go:238-241 with the assignment at internal/plugins/ospf/sr_install.go:222-229. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-3.2-8`](#rfc8665-3.2-8) * When a router receives multiple overlapping ranges, it MUST conform to the procedures defined in [RFC8660]. (§3.2) | {gap}, no test | the receive path appends every decoded SID/Label Range to the originator SRGB with no overlap detection, srDecodeRemoteCapabilities internal/plugins/ospf/sr.go:337-342, and SRGB.Label maps an index by plain concatenation in advertised order, internal/plugins/ospf/sr/srgb.go:93-105, so overlapping received ranges are concatenated rather than resolved per RFC 8660. The non-overlap check covers only this router's own configured ranges, internal/plugins/ospf/sr/config.go:116-121. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-3.4-2`](#rfc8665-3.4-2) If the SRMS Preference TLV appears in multiple Router Information Opaque LSAs that have different flooding scopes, the SRMS Preference TLV in the Router Information Opaque LSA with the narrowest flooding scope MUST be used. (§3.4) | {gap}, no test | the received SRMS preference is decoded into srRemoteCapabilities.SRMSPref, internal/plugins/ospf/sr.go:349-358, and nothing consumes it: srRemoteCapabilities keeps only the SRGB and the algorithm list, internal/plugins/ospf/sr_install.go:222-229, so no narrowest-flooding-scope selection exists. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-3.4-3`](#rfc8665-3.4-3) If the SRMS Preference TLV appears in multiple Router Information Opaque LSAs that have the same flooding scope, the SRMS Preference TLV in the Router Information Opaque LSA with the numerically smallest Instance ID MUST be used and subsequent instances of the SRMS Preference TLV MUST be ignored. (§3.4) | {gap}, no test | the decode keeps the first SRMS Preference TLV within one LSA body, internal/plugins/ospf/sr.go:349-358, but nothing compares instances across LSAs and the preference is never consumed, internal/plugins/ospf/sr_install.go:222-229, so there is no smallest-Instance-ID tie-break. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-4-1`](#rfc8665-4-1) all prefix ranges included in a single OSPF Extended Prefix Opaque LSA MUST have the same flooding scope. (§4) | {gap}, no test | ze originates no OSPF Extended Prefix Range TLV for IPv4. extPrefixOnOriginate builds one Extended Prefix Opaque LSA per advertised prefix carrying a single Extended Prefix TLV, internal/plugins/ospf/ext_prefix.go:61-80, and never populates ExtPrefixLSA.Ranges; the range value encoder exists at internal/plugins/ospf/sr/codec.go:482-494 with no caller outside tests, so no code assigns a flooding scope to a prefix range or keeps the ranges in one LSA scope-uniform. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-4-2`](#rfc8665-4-2) An Area Border Router (ABR) that is advertising the OSPF Extended Prefix Range TLV between areas MUST set this bit. (§4, §7.1) | {gap}, no test | EncodeExtPrefixRangeValueV4 takes an iaFlag argument and writes the IA-Flag bit, internal/plugins/ospf/sr/codec.go:482-494, but no ABR path calls it: the IPv4 Extended Prefix originator emits only Extended Prefix TLVs, internal/plugins/ospf/ext_prefix.go:61-80, and the only inter-area Prefix-SID propagation is the IPv6 one, internal/plugins/ospf/sr_interarea_v6.go:60-83, so no OSPFv2 ABR sets the IA-Flag. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-4-3`](#rfc8665-4-3) The Range Size MUST NOT exceed the number of prefixes that could be satisfied by the Prefix Length without including the IPv4 multicast address range (224.0.0.0/3). (§4) | {gap}, no test | the Extended Prefix Range encoder writes the caller's Range Size verbatim with no capacity check against the Prefix Length and no 224.0.0.0/3 exclusion, EncodeExtPrefixRangeValueV4 internal/plugins/ospf/sr/codec.go:482-494, and the decoder reads it back unchecked, internal/plugins/ospf/sr/codec.go:497-523. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-5-8`](#rfc8665-5-8) The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to inter-area prefixes that are originated by the ABR based on intra-area or inter-area reachability between areas unless the advertised prefix is directly attached to the ABR. (§5) | {gap}, no test | the IPv4 Prefix-SID builder copies the NP and E flags straight from configuration and never forces NP set with E clear for an inter-area prefix originated by an ABR, srBuildPrefixSID internal/plugins/ospf/sr.go:197-213, which matches only on the configured prefix and ignores the ctx.RouteType it is handed. The equivalent rule exists only for IPv6, v6InterAreaPrefixSIDRule internal/plugins/ospf/sr_interarea_v6.go:35-43. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-5-9`](#rfc8665-5-9) The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to redistributed prefixes, unless the redistributed prefix is directly attached to the Autonomous System Boundary Router (ASBR). (§5) | {gap}, no test | the same builder applies no NP-set / E-clear rule to a redistributed prefix, srBuildPrefixSID internal/plugins/ospf/sr.go:197-213; the AS-external Extended Prefix advertisement carries whatever flags the prefix-sid configuration sets, internal/plugins/ospf/ext_prefix.go:162-176. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-7.1-1`](#rfc8665-7.1-1) An SR Mapping Server MUST use the OSPF Extended Prefix Range TLV when advertising SIDs for prefixes (§7.1) | {gap}, no test | ze runs no SR Mapping Server for IPv4. Nothing originates an Extended Prefix Range TLV into an Extended Prefix Opaque LSA -- ExtPrefixLSA.Ranges is populated only by the decoder, internal/plugins/ospf/packet/ext_prefix.go:165-168, and read only by the show path, internal/plugins/ospf/ext_render.go:106 -- and the M-Flag is never set on an originated Prefix-SID, internal/plugins/ospf/sr.go:204-208. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-7.1-2`](#rfc8665-7.1-2) When propagating an OSPF Extended Prefix Range TLV between areas, ABRs MUST set the IA-Flag (§7.1) | {gap}, no test | the IA-Flag argument of EncodeExtPrefixRangeValueV4, internal/plugins/ospf/sr/codec.go:482-494, has no ABR caller: the IPv4 Extended Prefix originator emits only Extended Prefix TLVs and propagates no prefix range between areas, internal/plugins/ospf/ext_prefix.go:61-80 and internal/plugins/ospf/ext_prefix.go:136-160. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-7.1-3`](#rfc8665-7.1-3) Multiple Mapping Servers can advertise Prefix-SIDs for the same prefix; in which case, the same Prefix-SID MUST be advertised by all of them. (§7.1) | {gap}, no test | ze advertises no mapping-server Prefix-SIDs, so it enforces no consistency between mapping servers: the Prefix-SID builder emits only this router's own configured node SIDs with the M-Flag clear, internal/plugins/ospf/sr.go:197-213, and the receive path keeps one Prefix-SID per prefix and marks a second one duplicate whatever its source, internal/plugins/ospf/sr_install.go:274-278. Disclosed in docs/features/rfc-status.md RFC 8665 row |
| [`RFC8665-7.2-1`](#rfc8665-7.2-1) In order to support SR in a multiarea environment, OSPFv2 MUST propagate Prefix-SID information between areas. (§7.2) | {gap}, no test | OSPFv2 does not propagate a learned Prefix-SID between areas. srBuildPrefixSID attaches a Prefix-SID only when the prefix matches an entry in this router's own segment-routing configuration, internal/plugins/ospf/sr.go:202-212, so the inter-area Extended Prefix TLV an ABR originates from its self Type-3 summaries, internal/plugins/ospf/ext_prefix.go:136-160, carries no Prefix-SID for a remote prefix. Inter-area propagation exists only for IPv6, v6OriginateInterAreaSR internal/plugins/ospf/sr_interarea_v6.go:60-83. Disclosed in docs/features/rfc-status.md RFC 8665 row |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8665-3.1-1`](#rfc8665-3.1-1)

If the SR-Algorithm TLV is advertised, Algorithm 0 MUST be included (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665NoSRAlgorithmTLVWhenSRUnconfigured`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L76) | unit/verify | not verified |
| positive | [`TestRFC8665SRAlgorithmTLVAdvertisesAlgorithmZeroOnly`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L47) | unit/verify | mutant, verified |

### [`RFC8665-3.1-2`](#rfc8665-3.1-2)

Local policy at the node claiming support for Algorithm 1 MUST NOT alter the SPF paths computed by Algorithm 1. (§3.1, §8.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. single polarity (annotated, argument holds): the obligation binds only a node claiming Algorithm 1, and the only producer of that claim is srBuildAlgorithm. Forbidden precondition: advertising Algorithm 1; TestRFC8665SRAlgorithmTLVAdvertisesAlgorithmZeroOnly decodes the emitted TLV and fails unless it is exactly {0}, so any Algorithm 1 claim goes red. With no claim there is no Algorithm 1 SPF for local policy to alter and no violating input exists

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8665SRAlgorithmTLVAdvertisesAlgorithmZeroOnly`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L50) | unit/verify | mutant, verified |

### [`RFC8665-3.1-3`](#rfc8665-3.1-3)

When multiple SR-Algorithm TLVs are received from a given router, the receiver MUST use the first occurrence of the TLV in the Router Information Opaque LSA. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: using a later SR-Algorithm TLV of the same RI LSA. TestRFC8665RepeatedAlgorithmAndSRMSInstancesIgnored feeds srDecodeRemoteCapabilities (the receive decode) one body with {0} then {1} and fails unless the result is exactly {0}, red on last-wins and on union; positive TestRFC8665SingleAlgorithmAndSRMSInstanceUsed pins the single-TLV case

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665RepeatedAlgorithmAndSRMSInstancesIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestRFC8665SingleAlgorithmAndSRMSInstanceUsed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L130) | unit/verify | not verified |

### [`RFC8665-3.1-4`](#rfc8665-3.1-4)

If the SR-Algorithm TLV appears in multiple Router Information Opaque LSAs that have different flooding scopes, the SR-Algorithm TLV in the Router Information Opaque LSA with the area-scoped flooding scope MUST be used. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-3.1-4, so there is no linked test.

### [`RFC8665-3.1-5`](#rfc8665-3.1-5)

If the SR-Algorithm TLV appears in multiple Router Information Opaque LSAs that have the same flooding scope, the SR-Algorithm TLV in the Router Information (RI) Opaque LSA with the numerically smallest Instance ID MUST be used and subsequent instances of the SR-Algorithm TLV MUST be ignored. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-3.1-5, so there is no linked test.

### [`RFC8665-3.2-1`](#rfc8665-3.2-1)

Range Size: 3-octet SID/label range size (i.e., the number of SIDs or labels in the range including the first SID/label). It MUST be greater than 0. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: a Range Size of 0 sent or accepted. Receive: TestRFC8665RangeSizeZeroRejected zeroes only the size of a valid value and requires DecodeRangeValue to error, and srDecodeRemoteCapabilities appends a range only on rerr == nil. Send: the same test requires SRConfig.Validate to reject a configured SRGB of size 0, and Validate gates the config verify (validateSRConfig, register.go) before any SRGB reaches srWire. Positive TestRFC8665RangeTLVRoundTrip decodes size 100

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665RangeSizeZeroRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L54) | unit/verify | not verified |
| positive | [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L22) | unit/verify | mutant, verified |

### [`RFC8665-3.2-2`](#rfc8665-3.2-2)

The SID/Label Sub-TLV MUST be included in the SID/Label Range TLV (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665RangeWithoutSIDLabelSubTLVRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L81) | unit/verify | not verified |
| positive | [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L27) | unit/verify | mutant, verified |

### [`RFC8665-3.2-3`](#rfc8665-3.2-3)

If more than one SID/Label Sub-TLV is present, the SID/ Label Range TLV MUST be ignored. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: using a range TLV that carries two SID/Label sub-TLVs. TestRFC8665RangeWithTwoSIDLabelSubTLVsIgnored builds two valid sub-TLVs and requires DecodeRangeValue to error, red on a decoder that picks one; the SRGB case of srDecodeRemoteCapabilities appends only on rerr == nil, so the error is the ignore. Positive TestRFC8665RangeWithSingleSIDLabelAccepted accepts exactly one

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665RangeWithTwoSIDLabelSubTLVsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L107) | unit/verify | mutant, verified |
| positive | [`TestRFC8665RangeWithSingleSIDLabelAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L96) | unit/verify | not verified |

### [`RFC8665-3.2-4`](#rfc8665-3.2-4)

* The originating router MUST encode each range into a different SID/Label Range TLV. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. single polarity (annotated, argument holds: srBuildSRGB emits one RITLV per configured range and cannot pack two). TestRFC8665EachRangeInItsOwnTLV requires two type-9 TLVs from two ranges, each decoding as a single-sub-TLV range with the expected base in order, red on packing

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8665EachRangeInItsOwnTLV`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L172) | unit/verify | mutant, verified |

### [`RFC8665-3.2-5`](#rfc8665-3.2-5)

The originating router MUST ensure the order is the same after a graceful restart (using checkpointing, nonvolatile storage, or any other mechanism) in order to ensure the SID/Label range and SID index correspondence is preserved across graceful restarts. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-21. The config test changed only its leaf (segment-routing enable became enabled). RFC 8665 Section 3.2: "The originating router MUST ensure the order is the same after a graceful restart (using checkpointing, nonvolatile storage, or any other mechanism) in order to ensure the SID/Label range and SID index correspondence is preserved across graceful restarts." TestRFC8665RangeOrderStableThroughConfigRestart resolves config text, clears the SR store, resolves it again and gets byte-identical SID/Label Range TLVs, also with the keys in another order; it then pins one SRGB range 16000/8000, so two empty results cannot pass. TestRFC8665RangeOrderStableAcrossRestart gives srBuildSRGB three ranges, the case where order matters, and compares the bytes across a store rebuild and ten repeated builds. The single-polarity argument holds: parseSegmentRouting resolves one srgb container, so config offers no reordered input. Limit: the restart is a cleared store, not a process restart.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8665RangeOrderStableThroughConfigRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_range_order_test.go#L34) | unit/verify | revert, verified |
| positive | [`TestRFC8665RangeOrderStableAcrossRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L242) | unit/verify | revert, verified |

### [`RFC8665-3.2-6`](#rfc8665-3.2-6)

* The receiving router MUST adhere to the order in which the ranges are advertised when calculating a SID/Label from a SID index. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Reception path now driven end to end: TestRFC8665ReceivedRangesMappedInAdvertisedOrder installs two RI Opaque LSAs advertising 20000/5,16000/5 and the reverse, reads engine.srRemoteCapabilities (srDecodeRemoteCapabilities) and pins index 0/4/5/9 to literal labels per advertised order; judge overlay sorting decoded ranges by base before sr.NewSRGB turns it red (2.2.2.2 index 0 = 16000). SRGB.Label units keep advertised-order positive and the order-sensitivity/out-of-range negative; all three have observed-red records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665SRGBIndexOutOfRangeAndOrderSensitivity`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L142) | unit/verify | revert, verified |
| positive | [`TestRFC8665ReceivedRangesMappedInAdvertisedOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_srgb_advertised_order_test.go#L16) | unit/verify | revert, verified |
| positive | [`TestRFC8665SRGBIndexUsesAdvertisedOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L124) | unit/verify | revert, verified |

### [`RFC8665-3.2-7`](#rfc8665-3.2-7)

* The originating router MUST NOT advertise overlapping ranges. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: advertising overlapping SRGB ranges. TestRFC8665OverlappingRangesRejected requires SRConfig.Validate to reject 16000+100 with 16050+100, red on a missing overlap check; Validate gates the config verify (validateSRConfig, register.go) so the advertised SRGB is only a validated one. Positive TestRFC8665NonOverlappingRangesAccepted accepts disjoint ranges

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665OverlappingRangesRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L175) | unit/verify | mutant, verified |
| positive | [`TestRFC8665NonOverlappingRangesAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L159) | unit/verify | not verified |

### [`RFC8665-3.2-8`](#rfc8665-3.2-8)

* When a router receives multiple overlapping ranges, it MUST conform to the procedures defined in [RFC8660]. (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-3.2-8, so there is no linked test.

### [`RFC8665-3.2-14`](#rfc8665-3.2-14)

Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception (§3.2, §3.3, §3.4, §4, §5, §6.1, §6.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. the MUST clause is reception: TestRFC8665ReservedFieldIgnoredOnReception sets the Reserved octets of all seven SR TLV/sub-TLV decoders to 0xff and fails unless the decode is DeepEqual to the zero case and error-free, red on a decoder that reads or rejects Reserved; TestRFC8665NonReservedOctetIsRead flips a read octet and requires a changed decode, so the equality is not vacuous. The transmission clause is a SHOULD, carried by row RFC8665-3.2-9, not by this MUST row Re-stamped 2026-09-27 by DF-OSPF-C after a rename only: the tag's prose names the range decoder DecodeExtPrefixRangeValueV4 (was decodeExtPrefixRangeValueV4, now exported for the RFC 8665 Section 9 LSA-level check); no assertion changed. REV-OSPF independent re-audit 2026-09-27: kept enforced. Forbidden: a decoder that rejects or reads a Reserved octet; TestRFC8665ReservedFieldIgnoredOnReception sets every Reserved octet of all seven SR decoders to 0xff and fails unless the decode is error-free and DeepEqual to the clean one; TestRFC8665NonReservedOctetIsRead proves the equality is not vacuous. The transmission SHOULD is row RFC8665-3.2-9. The body change since the earlier stamp is the decodeExtPrefixRangeValueV4 to DecodeExtPrefixRangeValueV4 rename only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665NonReservedOctetIsRead`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_reserved_test.go#L75) | unit/verify | revert, verified |
| positive | [`TestRFC8665ReservedFieldIgnoredOnReception`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_reserved_test.go#L51) | unit/verify | revert, verified |

### [`RFC8665-3.3-1`](#rfc8665-3.3-1)

Range Size: 3-octet SID/Label range size (i.e., the number of SIDs or labels in the range including the first SID/Label). It MUST be greater than 0. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The local type-14 SRLB now has a direct wire assertion for its configured nonzero three-octet size of 100. Existing decoder cases continue to reject zero and accept a valid range. These assertions cover both transmitting and receiving the positive range size required by RFC 8665 section 3.3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665RangeSizeZeroRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L58) | unit/verify | not verified |
| positive | [`TestRFC8665LocalBlockAdvertisesRangeAndSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L200) | unit/verify | mutant, verified |
| positive | [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L24) | unit/verify | not verified |

### [`RFC8665-3.3-2`](#rfc8665-3.3-2)

The SID/Label Sub-TLV MUST be included in the SRLB TLV (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665RangeWithoutSIDLabelSubTLVRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L84) | unit/verify | not verified |
| positive | [`TestRFC8665LocalBlockAdvertisesRangeAndSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L202) | unit/verify | mutant, verified |
| positive | [`TestRFC8665RangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L30) | unit/verify | not verified |

### [`RFC8665-3.3-3`](#rfc8665-3.3-3)

If more than one SID/Label Sub-TLV is present, the SRLB TLV MUST be ignored. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The new receive test gives the SRLB decoder a local block containing two SID/Label sub-TLVs and a valid neighboring block in the same LSA. Only the valid block may survive. This exercises the RFC 8665 section 3.3 requirement to ignore the offending TLV, alongside the original single-sub-TLV acceptance and malformed-range cases.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665LocalBlockWithTwoSIDLabelsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L225) | unit/verify | mutant, verified |
| negative | [`TestRFC8665RangeWithTwoSIDLabelSubTLVsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L110) | unit/verify | not verified |
| positive | [`TestRFC8665RangeWithSingleSIDLabelAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L98) | unit/verify | not verified |

### [`RFC8665-3.3-4`](#rfc8665-3.3-4)

The originating router MUST NOT advertise overlapping ranges. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: advertising overlapping SRLB ranges. TestRFC8665OverlappingRangesRejected requires Validate to reject two overlapping SRLB ranges (and an SRLB overlapping the SRGB), red on a missing check; Validate gates config verify. Positive TestRFC8665NonOverlappingRangesAccepted accepts disjoint SRLB ranges

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665OverlappingRangesRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L178) | unit/verify | mutant, verified |
| positive | [`TestRFC8665NonOverlappingRangesAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L162) | unit/verify | not verified |

### [`RFC8665-3.4-1`](#rfc8665-3.4-1)

When multiple SRMS Preference TLVs are received from a given router, the receiver MUST use the first occurrence of the TLV in the Router Information Opaque LSA. (§3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: using a later SRMS Preference TLV of the same RI LSA. TestRFC8665RepeatedAlgorithmAndSRMSInstancesIgnored decodes an RI body with Preference 100 then 250 via srDecodeRemoteCapabilities and fails unless SRMSPref is 100, red on last-wins; positive pins the single-TLV case. The preference has no consumer (RFC8665-3.4-2 gap), so the decode is the only use

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665RepeatedAlgorithmAndSRMSInstancesIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L152) | unit/verify | mutant, verified |
| positive | [`TestRFC8665SingleAlgorithmAndSRMSInstanceUsed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L132) | unit/verify | not verified |

### [`RFC8665-3.4-2`](#rfc8665-3.4-2)

If the SRMS Preference TLV appears in multiple Router Information Opaque LSAs that have different flooding scopes, the SRMS Preference TLV in the Router Information Opaque LSA with the narrowest flooding scope MUST be used. (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-3.4-2, so there is no linked test.

### [`RFC8665-3.4-3`](#rfc8665-3.4-3)

If the SRMS Preference TLV appears in multiple Router Information Opaque LSAs that have the same flooding scope, the SRMS Preference TLV in the Router Information Opaque LSA with the numerically smallest Instance ID MUST be used and subsequent instances of the SRMS Preference TLV MUST be ignored. (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-3.4-3, so there is no linked test.

### [`RFC8665-4-1`](#rfc8665-4-1)

all prefix ranges included in a single OSPF Extended Prefix Opaque LSA MUST have the same flooding scope. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-4-1, so there is no linked test.

### [`RFC8665-4-2`](#rfc8665-4-2)

An Area Border Router (ABR) that is advertising the OSPF Extended Prefix Range TLV between areas MUST set this bit. (§4, §7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-4-2, so there is no linked test.

### [`RFC8665-4-3`](#rfc8665-4-3)

The Range Size MUST NOT exceed the number of prefixes that could be satisfied by the Prefix Length without including the IPv4 multicast address range (224.0.0.0/3). (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-4-3, so there is no linked test.

### [`RFC8665-5-1`](#rfc8665-5-1)

Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. two clauses. Sent: TestRFC8665PrefixSIDReservedFlagBitsZeroOnSend encodes every defined flag and fails if mask 0x83 is set, red on an encoder leaking a reserved bit. Received: TestRFC8665PrefixSIDReservedFlagBitsIgnoredOnReceive sets 0x83 and requires no error and a decode equal to the clean one, red on a decoder that rejects or interprets them

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665PrefixSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L224) | unit/verify | mutant, verified |
| positive | [`TestRFC8665PrefixSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L209) | unit/verify | not verified |

### [`RFC8665-5-2`](#rfc8665-5-2)

NP-Flag: No-PHP (Penultimate Hop Popping) Flag. If set, then the penultimate hop MUST NOT pop the Prefix-SID before delivering packets to the node that advertised the Prefix-SID. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: popping when NP is set. TestRFC8665NoPHPKeepsPrefixSIDLabel requires OutgoingActionFor(NP=1) to be ActionKeep with the label imposed; negative TestRFC8665PHPPopsWhenNoPHPFlagClear requires NP=0 to pop, so the no-pop rule is tied to the flag. Sole producer of the penultimate-hop action; wiring is row RFC8665-5-7

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665PHPPopsWhenNoPHPFlagClear`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L331) | unit/verify | not verified |
| positive | [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L306) | unit/verify | mutant, verified |

### [`RFC8665-5-3`](#rfc8665-5-3)

E-Flag: Explicit Null Flag. If set, any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with the Explicit NULL label (0 for IPv4) before forwarding the packet. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. Strengthened: both positives now assert the literal label 0 (the '(0 for IPv4)' clause) rather than ExplicitNullV4 against itself, at the sr codec and through the installer push toward the originator. The negatives push 16009, never 0, with E clear.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665NoExplicitNullWithoutEFlag`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L31) | unit/verify | revert, verified |
| negative | [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L311) | unit/verify | revert, verified |
| positive | [`TestRFC8665ExplicitNullPushedAsLabelZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L16) | unit/verify | revert, verified |
| positive | [`TestRFC8665ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L344) | unit/verify | revert, verified |

### [`RFC8665-5-4`](#rfc8665-5-4)

A router receiving a Prefix-SID from a remote node and with an algorithm value that the remote node has not advertised in the SR-Algorithm TLV (Section 3.1) MUST ignore the Prefix-SID Sub- TLV. (§5)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Rejudged 2026-12-06 against standards/rfc/full/rfc8665.txt Section 5 ("A router receiving a Prefix-SID from a remote node and with an algorithm value that the remote node has not advertised in the SR-Algorithm TLV (Section 3.1) MUST ignore the Prefix-SID Sub-TLV."). The strengthened negative TestRFC8665PrefixSIDIgnoredWhenAlgorithmNotAdvertised (rfc8665_test.go:354-395) and positive TestRFC8665PrefixSIDInstalledWhenAlgorithmAdvertised (rfc8665_test.go:316-349) now strictly enforce both srInstaller.attachPrimaryLabels (sr_install.go:148-153) and srInstaller.installRoutes (sr_install.go:217-223) with a non-empty local SRGB and inline positive controls. However, a second wired OSPFv2 Prefix-SID consumer -- srTILFAResolver.PrefixSIDLabel (sr_tilfa.go:28-53, wired at spf_wiring.go:104) -- discards algos (`caps, _ := r.e.srRemoteCapabilities()` at sr_tilfa.go:32) and never checks rs.SID.Algorithm or sr.HasAlgorithm(algos[router], rs.SID.Algorithm), while srRemotePrefixSIDs (sr_install.go:563-601) does not filter by algos either. A remote Prefix-SID with an unadvertised algorithm (or from a node advertising no SR-Algorithm TLV) therefore still resolves to a TI-LFA repair label while both tagged tests stay green.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665PrefixSIDIgnoredWhenAlgorithmNotAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L351) | unit/verify | revert, verified |
| positive | [`TestRFC8665PrefixSIDInstalledWhenAlgorithmAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L311) | unit/verify | not verified |

### [`RFC8665-5-5`](#rfc8665-5-5)

All other combinations of V-Flag and L-Flag are invalid and any SID Advertisement received with an invalid setting for V- and L-Flags MUST be ignored. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. forbidden: accepting a SID with V set and L clear or the reverse. TestRFC8665InvalidVLCombinationIgnored requires Prefix-SID, Adj-SID and LAN Adj-SID decoders to error on both invalid pairs; the receive callers (srRemotePrefixSIDs sr_install.go, sr_tilfa.go) use a SID only on derr == nil, so the error is the ignore. Positive TestRFC8665ValidVLCombinationsDecode decodes V=0/L=0 index and V=1/L=1 label forms

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665InvalidVLCombinationIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L279) | unit/verify | mutant, verified |
| positive | [`TestRFC8665ValidVLCombinationsDecode`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L247) | unit/verify | not verified |

### [`RFC8665-5-6`](#rfc8665-5-6)

If an OSPF router advertises multiple Prefix-SIDs for the same prefix, topology, and algorithm, all of them MUST be ignored (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 against standards/rfc/full/rfc8665.txt Section 5 ("If an OSPF router advertises multiple Prefix-SIDs for the same prefix, topology, and algorithm, all of them MUST be ignored."). Negative TestRFC8665DuplicatePrefixSIDsAllIgnored (rfc8665_test.go:426-471) now drives real Extended Prefix Opaque LSAs through srRemotePrefixSIDs into both srInstaller.attachPrimaryLabels (asserting RouteEntry.Labels == nil) and srInstaller.installRoutes with a non-empty local SRGB 18000..18099 (asserting zero mpls-fib entries), followed by inline positive controls on the single-LSA map asserting primary label [[16009]] and transit OpSwap 18009->16009. Positive TestRFC8665PrefixSIDInstalledWhenAlgorithmAdvertised verifies both attachPrimaryLabels and installRoutes (zero OpPush). Detector scoping tests (TestRFC8665PrefixSIDsOfDifferentAlgorithmsNotDuplicate, TestRFC8665OneRouterMultiplePrefixSIDsAllIgnored covering equal/differing SIDs across two LSAs or two sub-TLVs plus MT-ID/algorithm/router/area/prefix boundaries) and the second reader proof (TestRFC8665TILFAIgnoresDuplicatePrefixSIDs on srTILFAResolver.PrefixSIDLabel) all stand.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665PrefixSIDsOfDifferentAlgorithmsNotDuplicate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L229) | unit/verify | revert, verified |
| negative | [`TestRFC8665DuplicatePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L422) | unit/verify | revert, verified |
| negative | [`TestRFC8665TILFAIgnoresDuplicatePrefixSIDs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_tilfa_duplicate_test.go#L19) | unit/verify | revert, verified |
| negative | [`TestRFC8665OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L50) | unit/verify | revert, verified |
| positive | [`TestRFC8665PrefixSIDsOfDifferentAlgorithmsNotDuplicate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L218) | unit/verify | revert, verified |
| positive | [`TestRFC8665PrefixSIDInstalledWhenAlgorithmAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L314) | unit/verify | revert, verified |
| positive | [`TestRFC8665TILFAIgnoresDuplicatePrefixSIDs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_tilfa_duplicate_test.go#L17) | unit/verify | revert, verified |
| positive | [`TestRFC8665OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L67) | unit/verify | revert, verified |

### [`RFC8665-5-7`](#rfc8665-5-7)

When calculating the outgoing label for the prefix, the router MUST take into account, as described below, the E-, NP-, and M-Flags advertised by the next-hop router if that router advertised the SID for the prefix. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPF SR primary pushes onto RouteEntry.Labels via srInstaller.attachPrimaryLabels, against standards/rfc/full/rfc8665.txt Section 5 ("When calculating the outgoing label for the prefix, the router MUST take into account, as described below, the E-, NP-, and M-Flags advertised by the next-hop router if that router advertised the SID for the prefix."). All three tagged tests drive both attachPrimaryLabels and installRoutes (with non-empty local SRGB 18000..18099) and assert zero OpPush on mpls-fib: positive TestRFC8665NextHopFlagsAppliedWhereSIDAdvertised verifies ECMP RouteEntry.Labels [[17009], nil] and transit OpPop 18009 toward the advertising originator next hop; positive TestRFC8665NextHopEAndMFlagsApplied verifies NP=1 (16009), NP=1+E=1 (Explicit NULL 0), and M=1 ignoring NP/E (PHP pop for intra-area originator) across both primary Labels and matching transit OpSwap/OpPop; negative TestRFC8665OriginatorFlagsNotAppliedAtTransitHop verifies a non-advertising transit next hop gets primary label 17009 and transit OpSwap 18009->17009 with zero OpPop.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665OriginatorFlagsNotAppliedAtTransitHop`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L522) | unit/verify | revert, verified |
| positive | [`TestRFC8665NextHopEAndMFlagsApplied`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_nexthop_flags_test.go#L81) | unit/verify | revert, verified |
| positive | [`TestRFC8665NextHopFlagsAppliedWhereSIDAdvertised`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L473) | unit/verify | revert, verified |

### [`RFC8665-5-16`](#rfc8665-5-16)

This MUST be done regardless of whether the next-hop router contributes to the best path to the prefix. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPF SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8665.txt Section 5 ("This MUST be done regardless of whether the next-hop router contributes to the best path to the prefix."). Shared helper installOffBestPath runs through the real srPrefixSIDTable, attachPrimaryLabels, and installRoutes (with local SRGB 18000..18099). Positive TestRFC8665NextHopFlagsAppliedOffBestPath keeps the best path ending at 10.0.0.9 (NP=1) while next hop 10.0.0.2 also advertises index 9 and asserts zero OpPush, primaryLabels==nil + transit OpPop 18009 for NP clear, and primaryLabels==[0] + transit OpSwap 18009->0 for NP+E. Negative TestRFC8665OffPathAdvertiserFlagsNotAppliedToNextHop checks a non-advertising next hop gets primaryLabels==[17009] and transit OpSwap 18009->17009 with zero OpPop and zero OpPush despite NP clear on both best-path and off-path advertisers.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665OffPathAdvertiserFlagsNotAppliedToNextHop`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_nexthop_off_best_path_test.go#L124) | unit/verify | revert, verified |
| positive | [`TestRFC8665NextHopFlagsAppliedOffBestPath`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_nexthop_off_best_path_test.go#L73) | unit/verify | revert, verified |

### [`RFC8665-5-8`](#rfc8665-5-8)

The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to inter-area prefixes that are originated by the ABR based on intra-area or inter-area reachability between areas unless the advertised prefix is directly attached to the ABR. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-5-8, so there is no linked test.

### [`RFC8665-5-9`](#rfc8665-5-9)

The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to redistributed prefixes, unless the redistributed prefix is directly attached to the Autonomous System Boundary Router (ASBR). (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-5-9, so there is no linked test.

### [`RFC8665-5-10`](#rfc8665-5-10)

If the NP-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST pop the Prefix-SID. This is equivalent to the penultimate hop-popping mechanism used in the MPLS data plane. The received E-Flag is ignored. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. two clauses. Pop: TestRFC8665PHPPopsWhenNoPHPFlagClear requires OutgoingActionFor(NP=0) to be ActionPHP and OutgoingLabel to impose nothing; E ignored: the same case sets E=1, so honoring E goes red. Negative TestRFC8665NoPHPKeepsPrefixSIDLabel: NP=1 must not pop. OutgoingActionFor is the sole producer of the penultimate-hop action (sr_install.go, sr_fib.go); the wiring to the next-hop case is row RFC8665-5-7

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L315) | unit/verify | not verified |
| positive | [`TestRFC8665PHPPopsWhenNoPHPFlagClear`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L328) | unit/verify | mutant, verified |

### [`RFC8665-5-11`](#rfc8665-5-11)

If the NP-Flag is set and the E-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST keep the Prefix-SID on top of the stack. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. NP=1/E=0 gives ActionKeep with 16009 imposed, and NP=1/E=1 does not keep the Prefix-SID.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L349) | unit/verify | not verified |
| positive | [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L309) | unit/verify | mutant, verified |

### [`RFC8665-5-12`](#rfc8665-5-12)

If both the NP-Flag and E-Flag are set, then: Any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with an Explicit NULL label. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21 against Section 5: "If both the NP-Flag and E-Flag are set, then: Any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with an Explicit NULL label." Action: positives TestRFC8665ExplicitNullPushedAsLabelZero (installer pushes literal label 0) and TestRFC8665ExplicitNullReplacesPrefixSID. Condition, both halves: NP set E clear gives 16009 / ActionKeep (TestRFC8665NoExplicitNullWithoutEFlag, TestRFC8665NoPHPKeepsPrefixSIDLabel); E set NP clear gives ActionPHP, not ActionExplicitNull (TestRFC8665MappingServerFlagClearHonorsNPAndE, newly tagged, revert record on OutgoingActionFor). An E-only Explicit NULL rule now reddens a tagged negative; the earlier half-condition gap is closed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665NoExplicitNullWithoutEFlag`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L33) | unit/verify | revert, verified |
| negative | [`TestRFC8665MappingServerFlagClearHonorsNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L380) | unit/verify | revert, verified |
| negative | [`TestRFC8665NoPHPKeepsPrefixSIDLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L313) | unit/verify | revert, verified |
| positive | [`TestRFC8665ExplicitNullPushedAsLabelZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_explicit_null_label_test.go#L19) | unit/verify | revert, verified |
| positive | [`TestRFC8665ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L347) | unit/verify | revert, verified |

### [`RFC8665-5-13`](#rfc8665-5-13)

When the M-Flag is set, the NP-Flag and the E-Flag MUST be ignored on reception (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-10-21 against Section 5: "When the M-Flag is set, the NP-Flag and the E-Flag MUST be ignored on reception." OutgoingActionFor (sr/install.go) returns ActionKeep on M before reading NP or E. Positive: M=1, NP=0, E=1 gives ActionKeep and label 16009 imposed; honoring NP would give PHP, honoring E with NP ignored would give Explicit NULL, so either reddens. Negative TestRFC8665MappingServerFlagClearHonorsNPAndE: without M the same NP=0/E=1 gives PHP and NP=1/E=1 gives ActionExplicitNull, so the ignore is conditional on M. Proven at the action function the installer calls, not through the installer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665MappingServerFlagClearHonorsNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L378) | unit/verify | not verified |
| positive | [`TestRFC8665MappingServerFlagIgnoresNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L364) | unit/verify | mutant, verified |

### [`RFC8665-6.1-1`](#rfc8665-6.1-1)

Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. two clauses. Sent: TestRFC8665AdjSIDReservedFlagBitsZeroOnSend encodes all five flags for Adj-SID and LAN Adj-SID and fails if bits 5-7 (0x07) are set. Received: TestRFC8665AdjSIDReservedFlagBitsIgnoredOnReceive sets 0x07 and requires no error and a decode equal to the clean one

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665AdjSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L412) | unit/verify | mutant, verified |
| positive | [`TestRFC8665AdjSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L393) | unit/verify | not verified |

### [`RFC8665-6.1-2`](#rfc8665-6.1-2)

When the P-Flag is set, the Adj-SID MUST be persistent (§6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8665AdjSIDNeverClaimsPersistence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L268) | unit/verify | mutant, verified |

### [`RFC8665-6.2-1`](#rfc8665-6.2-1)

When the P-Flag is set, the LAN Adjacency SID MUST be persistent (§6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8665AdjSIDNeverClaimsPersistence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L274) | unit/verify | mutant, verified |

### [`RFC8665-7.1-1`](#rfc8665-7.1-1)

An SR Mapping Server MUST use the OSPF Extended Prefix Range TLV when advertising SIDs for prefixes (§7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-7.1-1, so there is no linked test.

### [`RFC8665-7.1-2`](#rfc8665-7.1-2)

When propagating an OSPF Extended Prefix Range TLV between areas, ABRs MUST set the IA-Flag (§7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-7.1-2, so there is no linked test.

### [`RFC8665-7.1-3`](#rfc8665-7.1-3)

Multiple Mapping Servers can advertise Prefix-SIDs for the same prefix; in which case, the same Prefix-SID MUST be advertised by all of them. (§7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-7.1-3, so there is no linked test.

### [`RFC8665-7.2-1`](#rfc8665-7.2-1)

In order to support SR in a multiarea environment, OSPFv2 MUST propagate Prefix-SID information between areas. (§7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8665-7.2-1, so there is no linked test.

### [`RFC8665-7.4.1-1`](#rfc8665-7.4.1-1)

If the adjacency transitions to a state lower than 2-Way, then the Adj-SID Advertisement MUST be withdrawn from the area. (§7.4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-29 (independent judge). TestRFC8665AdjSIDWithdrawnThroughNeighborSink reports the neighbor down through the production sink (neighborEventSinkValue().NeighborDown -> bfdNeighborLost -> srAdjNeighborLost), then asserts the Adj-SID is gone from the store the Extended Link LSA reads, its pop entry removed, its SRLB label freed and one self-LSA re-origination queued (revert record on srAdjNeighborLost). The queue is also fed by the sink's own onChange, so the unit proves the withdrawal is in the store before a re-origination that is certainly queued, which is what carries it to the area. The wrong-adjacency negative stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665AdjSIDWithdrawKeyedByAdjacency`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L601) | unit/verify | revert, verified |
| positive | [`TestRFC8665AdjSIDWithdrawnThroughNeighborSink`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_adjsid_withdraw_test.go#L20) | unit/verify | revert, verified |
| positive | [`TestRFC8665AdjSIDWithdrawnWhenAdjacencyDrops`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L566) | unit/verify | revert, verified |

### [`RFC8665-10-1`](#rfc8665-10-1)

Implementations MUST assure that malformed TLVs and sub-TLVs defined in this document are detected and do not provide a vulnerability for attackers to crash the OSPFv2 router or routing process. (§10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. Shift only. Every truncation is rejected without panic, a zero-length SR-Algorithm TLV is ignored, and well-formed values decode.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665ZeroLengthSRAlgorithmIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_sr_algorithm_length_test.go#L16) | unit/verify | revert, verified |
| negative | [`TestRFC8665TruncatedTLVsRejectedWithoutPanic`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L484) | unit/verify | revert, verified |
| positive | [`TestRFC8665WellFormedTLVsDecode`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L469) | unit/verify | revert, verified |

### [`RFC8665-9-1`](#rfc8665-9-1)

For any new TLVs/sub-TLVs defined in this document, if the length is invalid, the LSA in which it is advertised is considered malformed and MUST be ignored. (§9)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. Comment-only edit (ErrLength wraps ErrMalformed). Length-invalid SR TLVs and sub-TLVs cause the carrying RI, Extended Prefix and Extended Link LSAs to be ignored by SR install and BGP-LS export, and well-formed ones are applied.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665LengthInvalidAdjSIDIgnoresExtendedLinkLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L129) | unit/verify | revert, verified |
| negative | [`TestRFC8665LengthInvalidSubTLVIgnoredByBGPLSExport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L148) | unit/verify | revert, verified |
| negative | [`TestRFC8665LengthInvalidSubTLVIgnoresExtendedPrefixLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L84) | unit/verify | revert, verified |
| negative | [`TestRFC8665LengthInvalidSRGBIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_malformed_lsa_test.go#L20) | unit/verify | revert, verified |
| negative | [`TestRFC8665LengthInvalidTLVIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_malformed_lsa_test.go#L56) | unit/verify | revert, verified |
| negative | [`TestRFC8665TruncatedTLVsRejectedWithoutPanic`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L479) | unit/verify | revert, verified |
| negative | [`TestRFC8665LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L68) | unit/verify | revert, verified |
| positive | [`TestRFC8665LengthInvalidAdjSIDIgnoresExtendedLinkLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L121) | unit/verify | revert, verified |
| positive | [`TestRFC8665LengthInvalidSubTLVIgnoredByBGPLSExport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L146) | unit/verify | revert, verified |
| positive | [`TestRFC8665LengthInvalidSubTLVIgnoresExtendedPrefixLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_ext_malformed_test.go#L72) | unit/verify | revert, verified |
| positive | [`TestRFC8665LengthInvalidTLVIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_malformed_lsa_test.go#L47) | unit/verify | revert, verified |
| positive | [`TestRFC8665WellFormedTLVsDecode`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8665_test.go#L467) | unit/verify | revert, verified |
| positive | [`TestRFC8665LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L56) | unit/verify | revert, verified |

### [`RFC8665-5-14`](#rfc8665-5-14)

However, PHP behavior SHOULD be done in the following cases: The Prefix is intra-area type and the downstream neighbor is the originator of the prefix. The Prefix is inter-area type and the downstream neighbor is an ABR, which is advertising prefix reachability and is also generating the Extended Prefix TLV with the A-Flag set for this prefix as described in Section 2.1 of [RFC7684]. The Prefix is external type and the downstream neighbor is an ASBR, which is advertising prefix reachability and is also generating the Extended Prefix TLV with the A-Flag set for this prefix as described in Section 2.1 of [RFC7684]. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-02 (independent judge, ospf c28). All three listed cases now go through a real LSDB, eng.spf.Run and srInstallFromRoutes. Intra-area (new rfc8665_mapped_sid_intra_spf_test.go): 10.0.0.1 p2p 10.0.0.2 (stub 10.3.0.0/24) p2p 10.0.0.3 (stub 10.4.0.0/24), Mapping Server M-Flag SIDs 11/12; + TestRFC8665MappedSIDIntraAreaPHPThroughSPFRoutes: next hop is the prefix originator -> no push, 18011 pops; - TestRFC8665MappedSIDIntraAreaKeepsLabelTowardTransitRouter: originator 10.0.0.3 behind next hop 10.0.0.2 -> push 16012, 18012 swaps. Judge overlays: the c27 gap overlay (Origin dropped from the srRoute srRoutes builds) now turns the intra + red ('pushed label 16011 toward its originator'); srMappedSIDAction intra case PHP for any originated route -> intra - red and the hand-built - red, + green. Inter-area/external as judged in c27 (A-Flag TLVs from the next hop, both polarities, srRoutes overlays red). Revert records observed on srRoutes and srMappedSIDAction. OSPFv3 LA-bit cases are RFC 8666's, disclosed in docs/guide/ospf.md and journaled.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665MappedSIDIntraAreaKeepsLabelTowardTransitRouter`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_intra_spf_test.go#L147) | unit/verify | revert, verified |
| negative | [`TestRFC8665MappedSIDKeepsLabelOutsideListedCases`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_php_test.go#L123) | unit/verify | revert, verified |
| negative | [`TestRFC8665MappedSIDKeepsLabelThroughSPFRoutesOutsideListedCases`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_spf_test.go#L201) | unit/verify | revert, verified |
| positive | [`TestRFC8665MappedSIDIntraAreaPHPThroughSPFRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_intra_spf_test.go#L128) | unit/verify | revert, verified |
| positive | [`TestRFC8665AttachedAdvertisersFromAFlag`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_php_test.go#L183) | unit/verify | revert, verified |
| positive | [`TestRFC8665MappedSIDPHPInListedCases`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_php_test.go#L92) | unit/verify | revert, verified |
| positive | [`TestRFC8665MappedSIDPHPThroughSPFRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_mapped_sid_spf_test.go#L175) | unit/verify | revert, verified |

### [`RFC8665-3.1-7`](#rfc8665-3.1-7)

For the purpose of SR-Algorithm TLV advertisement, area-scoped flooding is REQUIRED. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-10-21 over current tags, units and records. Stale only from the added 3.2-15/3.3-10 tags; type 8 is registered at area scope and absent from AS and link scope.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665SRCapabilityTLVsAbsentFromOtherScopes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L112) | unit/verify | not verified |
| positive | [`TestRFC8665SRCapabilityTLVsAreAreaScoped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L88) | unit/verify | mutant, verified |

### [`RFC8665-3.2-15`](#rfc8665-3.2-15)

For the purpose of SID/ Label Range TLV advertisement, area-scoped flooding is REQUIRED. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-10-21 over current tags, units and records. Quote verified in RFC 8665 Section 3.2 ('For the purpose of SID/ Label Range TLV advertisement, area-scoped flooding is REQUIRED'), split from the 3.1-7 sentence that covered only SR-Algorithm. Type 9 is registered at area scope and absent at AS and link scope, and the negative record is on riTLVBuildersForScope.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665SRCapabilityTLVsAbsentFromOtherScopes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L115) | unit/verify | revert, verified |
| positive | [`TestRFC8665SRCapabilityTLVsAreAreaScoped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L92) | unit/verify | revert, verified |

### [`RFC8665-3.3-10`](#rfc8665-3.3-10)

For the purpose of SRLB TLV advertisement, area-scoped flooding is REQUIRED. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-10-21 over current tags, units and records. Quote verified in RFC 8665 Section 3.3 ('For the purpose of SRLB TLV advertisement, area-scoped flooding is REQUIRED'). Type 14 is registered at area scope and absent at AS and link scope.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8665SRCapabilityTLVsAbsentFromOtherScopes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L117) | unit/verify | revert, verified |
| positive | [`TestRFC8665SRCapabilityTLVsAreAreaScoped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8665_test.go#L94) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc8665.txt |
| Source fingerprint | 3023d4a3ef8b8441 |
| Record | standards/rfc/extraction/rfc8665.json |
| Mapped sentences | 57 |
| Declined as scope | 1 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 6 | reviewed | not stated |
| `3.2` | not stated | 10 | reviewed | not stated |
| `3.3` | not stated | 6 | reviewed | not stated |
| `3.4` | not stated | 4 | reviewed | not stated |
| `4` | not stated | 4 | reviewed | not stated |
| `5` | not stated | 15 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 3 | reviewed | not stated |
| `6.2` | not stated | 2 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 3 | reviewed | not stated |
| `7.2` | not stated | 1 | reviewed | not stated |
| `7.3` | not stated | 0 | reviewed | not stated |
| `7.4` | not stated | 0 | reviewed | not stated |
| `7.4.1` | not stated | 1 | reviewed | not stated |
| `7.4.2` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 0 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | not stated |
| `8.3` | not stated | 0 | reviewed | not stated |
| `8.4` | not stated | 0 | reviewed | not stated |
| `8.5` | not stated | 1 | reviewed | not stated |
| `9` | not stated | 1 | reviewed | not stated |
| `10` | not stated | 1 | reviewed | not stated |
| `11` | not stated | 0 | reviewed | not stated |
| `11.1` | not stated | 0 | reviewed | not stated |
| `11.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `8.5:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The IANA "OSPF Segment Routing Algorithms" registry table in Section 8.5, whose Description column reproduces the Section 3.1 sentence about Algorithm 1 word for word; row RFC8665-3.1-2 cites both sections. | The algorithm is \| document \| \| \| identical to Algorithm 0, but Algorithm 1 \| \| \| \| requires that all nodes along the path \| \| \| \| will honor the SPF routing decision. \| \| \| \| Local policy at the node claiming support \| \| \| \| for Algorithm 1 MUST NOT alter the SPF \| \| \| \| paths computed by Algorithm 1. \| \| +-------+--------------------------------------------+-----------+ |

## Superseded

No document obsoletes RFC 8665, so its obligations are stated where they were written.
