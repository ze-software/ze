# RFC 8666 - OSPFv3 Extensions for Segment Routing

OSPFv3 Segment Routing. Every requirement listed for RFC 8666, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 23 | of 32 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 3 | of 32 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 32 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 32 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 43 | 43 of 63 tests linked to requirements, 20 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 6 | of 32 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 24 | of 32 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 32 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 32 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 32 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 32 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 32 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 32 | of 58 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 32 mandatory requirements: they add up to 32. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | OSPFv3 Segment Routing |
| Automatic checks | Included |
| Requirements | 58 |
| Mandatory requirements (MUST level) | 32 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 6 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 63 |
| Tests linked to requirements | 63 |
| Recorded audit verdicts | 24 |
| Fault test records | 43 |
| Summary | `standards/rfc/short/rfc8666.md` |
| Requirement table | `standards/rfc/requirements/rfc8666.md` |
| RFC text | `standards/rfc/full/rfc8666.txt` |

## Automatic checks

Included in automatic checks: OSPFv3 Extensions for Segment Routing

## Published support status

**Area:** OSPFv3 Segment Routing

**Test verification:** 26 of 32 MUST proven

**Evidence:** unit 26

**Unmet:** RFC8666-5-3, RFC8666-5-4, RFC8666-6-10, RFC8666-8.1-1, RFC8666-8.1-2, RFC8666-8.1-3


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 23 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 9 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **32** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (23):** [`RFC8666-5-2`](#rfc8666-5-2), [`RFC8666-5-7`](#rfc8666-5-7), [`RFC8666-6-1`](#rfc8666-6-1), [`RFC8666-6-2`](#rfc8666-6-2), [`RFC8666-6-3`](#rfc8666-6-3), [`RFC8666-6-4`](#rfc8666-6-4), [`RFC8666-6-5`](#rfc8666-6-5), [`RFC8666-6-6`](#rfc8666-6-6), [`RFC8666-6-7`](#rfc8666-6-7), [`RFC8666-6-8`](#rfc8666-6-8), [`RFC8666-6-18`](#rfc8666-6-18), [`RFC8666-6-9`](#rfc8666-6-9), [`RFC8666-6-11`](#rfc8666-6-11), [`RFC8666-6-12`](#rfc8666-6-12), [`RFC8666-6-13`](#rfc8666-6-13), [`RFC8666-6-14`](#rfc8666-6-14), [`RFC8666-7.1-1`](#rfc8666-7.1-1), [`RFC8666-7.1-2`](#rfc8666-7.1-2), [`RFC8666-7.2-1`](#rfc8666-7.2-1), [`RFC8666-8.2-1`](#rfc8666-8.2-1), [`RFC8666-8.4.1-1`](#rfc8666-8.4.1-1), [`RFC8666-10-1`](#rfc8666-10-1), [`RFC8666-11-1`](#rfc8666-11-1)

**Annotated (including scoped evidence) (9):** [`RFC8666-5-1`](#rfc8666-5-1), [`RFC8666-5-3`](#rfc8666-5-3), [`RFC8666-5-4`](#rfc8666-5-4), [`RFC8666-6-10`](#rfc8666-6-10), [`RFC8666-7.1-3`](#rfc8666-7.1-3), [`RFC8666-7.2-2`](#rfc8666-7.2-2), [`RFC8666-8.1-1`](#rfc8666-8.1-1), [`RFC8666-8.1-2`](#rfc8666-8.1-2), [`RFC8666-8.1-3`](#rfc8666-8.1-3)

## Figures

- **MUST bar**: Ze verified 26, Not built 6
- **Overview bar**: Ze MUST verified 26, Not assessed 26, Not built 6

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 32 |
| MUST rows kept (the MUST bar) | 32 |
| Ze verified | 26 |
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
| SHOULD / MAY rows | 26 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 26 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8666.json](../../../../../data/rfc/rfc8666.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8666-5-1` | The Range Size MUST NOT exceed the number of prefixes that could be satisfied by the Prefix Length without including: Addresses from the IPv4 multicast address range (224.0.0.0/3), if the AF is IPv4 unicast. Addresses other than the IPv6 unicast addresses, if the AF is IPv6 unicast. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8666ExtPrefixRangeSizeWithinPrefixLength`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L450). **negative:** no negative test. **{single-polarity}:** the only producer of an IPv6 Extended Prefix Range TLV is the ABR inter-area propagation, which advertises one prefix per TLV with a hardcoded Range Size of 1 (v6EInterAreaPrefixBody, sr_interarea_v6.go:50), so the advertised size is always within what the Prefix Length can satisfy. A negative is not meaningful: ze has no code path that can compute an oversize Range Size to be rejected, and the RFC constrains the sender only |
| `RFC8666-5-2` | Flags: Reserved. MUST be zero when sent and are ignored when received. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8666ExtPrefixRangeFlagsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L15). **negative:** `unit/verify` [`TestRFC8666ExtPrefixRangeFlagsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L25) |
| `RFC8666-5-7` | Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC8666V6ExtPrefixRangeReservedIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L189). **negative:** `unit/verify` [`TestRFC8666V6ExtPrefixRangeAFOctetNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L221) |
| `RFC8666-5-3` | If the OSPFv3 Extended Prefix Range TLVs advertising the exact same range appears in multiple LSAs of the same type, originated by the same OSPFv3 router, the LSA with the numerically smallest Instance ID MUST be used (§5) | MUST | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** reception aggregates every Extended Prefix Range TLV found in the LSDB and judges the starting Prefix-SIDs per prefix, topology, algorithm and advertising router in each area (v6ReceivedPrefixSIDs, internal/plugins/ospf/sr_reception_v6.go; srPrefixSIDScope.resolve, internal/plugins/ospf/sr_malformed.go). Neither reader consults the Link State ID / Instance ID of the carrying LSA, so two LSAs of the same type from one originator carrying the same range give that router two Prefix-SIDs for the prefix, and both are ignored under RFC 8666 Section 6, rather than the smallest-Instance-ID one being used. Disclosed in docs/features/rfc-status.md RFC 8666 row |
| `RFC8666-5-4` | If the OSPFv3 Extended Prefix Range TLVs advertising the exact same range appears in multiple LSAs of the same type, originated by the same OSPFv3 router, the LSA with the numerically smallest Instance ID MUST be used, and subsequent instances of the OSPFv3 Extended Prefix Range TLVs MUST be ignored. (§5) | MUST | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** same producer as RFC8666-5-3. A subsequent instance from the same router, carrying the same SID or a different one, makes ze ignore every instance by marking the prefix Duplicate (srPrefixSIDScope.resolve, internal/plugins/ospf/sr_malformed.go) instead of keeping the smallest-Instance-ID one. Disclosed in docs/features/rfc-status.md RFC 8666 row |
| `RFC8666-6-1` | If set, then the penultimate hop MUST NOT pop the Prefix-SID before delivering packets to the node that advertised the Prefix- SID. (§6) | MUST NOT | 6 | **positive:** `unit/verify` [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L101). **negative:** `unit/verify` [`TestRFC8666PHPPopsPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L137) |
| `RFC8666-6-2` | If set, any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with the Explicit NULL label (0 for IPv4, 2 for IPv6) before forwarding the packet. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L161). **negative:** `unit/verify` [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L108) |
| `RFC8666-6-3` | Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666PrefixSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L52). **negative:** `unit/verify` [`TestRFC8666PrefixSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L66) |
| `RFC8666-6-4` | Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666PrefixSIDReservedFieldIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L86). **negative:** `unit/verify` [`TestRFC8666PrefixSIDAlgorithmOctetNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L109) |
| `RFC8666-6-5` | A router receiving a Prefix-SID from a remote node and with an algorithm value that the remote node has not advertised in the SR-Algorithm TLV [RFC8665] MUST ignore the Prefix-SID sub-TLV. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666PrefixSIDAdvertisedAlgorithmInstalls`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L228). **negative:** `unit/verify` [`TestRFC8666PrefixSIDUnadvertisedAlgorithmIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L245) |
| `RFC8666-6-6` | All other combinations of V-Flag and L-Flag are invalid and any SID Advertisement received with an invalid setting for V- and L-Flags MUST be ignored. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestOSPFv3SIDWidthFromVL`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L59). **negative:** `unit/verify` [`TestOSPFv3PrefixSIDCodec`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L32) |
| `RFC8666-6-7` | If an OSPFv3 router advertises multiple Prefix-SIDs for the same prefix, topology, and algorithm, all of them MUST be ignored. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L107). **positive:** `unit/verify` [`TestRFC8666OneRouterRepeatedPrefixSIDInstallsNothing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_duplicate_install_test.go#L51). **positive:** `unit/verify` [`TestRFC8666PrefixSIDsKeyedByAlgorithm`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L99). **negative:** `unit/verify` [`TestRFC8666OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L123). **negative:** `unit/verify` [`TestRFC8666OneRouterRepeatedPrefixSIDInstallsNothing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_duplicate_install_test.go#L42). **negative:** `unit/verify` [`TestRFC8666PrefixSIDsKeyedByAlgorithm`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L109) |
| `RFC8666-6-8` | When calculating the outgoing label for the prefix, the router MUST take into account, as described below, the E-, NP-, and M-Flags advertised by the next-hop router if that router advertised the SID for the prefix. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666NextHopAdvertisedFlagsShapeOutgoingLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L409). **positive:** `unit/verify` [`TestRFC8666OutgoingLabelUsesNextHopRouter`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L356). **negative:** `unit/verify` [`TestRFC8666TransitHopIgnoresOriginatorPHPFlags`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L380) |
| `RFC8666-6-18` | This MUST be done regardless of whether the next-hop router contributes to the best path to the prefix. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666NextHopFlagsAppliedOffBestPath`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_nexthop_off_best_path_test.go#L24). **negative:** `unit/verify` [`TestRFC8666OffPathAdvertiserFlagsNotAppliedToNextHop`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_nexthop_off_best_path_test.go#L75) |
| `RFC8666-6-9` | The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to prefixes that are propagated between areas by an ABR based on intra-area or inter-area reachability, unless the advertised prefix is directly attached to such ABR. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestOSPFv3InterAreaPrefixSIDRule`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L19). **negative:** `unit/verify` [`TestOSPFv3InterAreaPrefixSIDRule`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L21) |
| `RFC8666-6-10` | The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to redistributed prefixes, unless the redistributed prefix is directly attached to the advertising ASBR. (§6) | MUST | 6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: ze meets it by allocating no Prefix-SID to a redistributed prefix: internal/plugins/ospf/sr_origination_v6.go::v6OriginateSR builds only the E-Router-LSA, the E-Intra-Area-Prefix-LSA for configured node prefixes and the ABR inter-area propagation, and no producer builds an External-Prefix TLV (extTLVExternalPrefix is read only on reception, internal/plugins/ospf/sr_reception_v6.go); no test asserts it |
| `RFC8666-6-11` | If the NP-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST pop the Prefix-SID. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666PHPPopsPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L134). **negative:** `unit/verify` [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L106) |
| `RFC8666-6-12` | If the NP-Flag is set and the E-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST keep the Prefix-SID on top of the stack. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L104). **negative:** `unit/verify` [`TestRFC8666PHPPopsPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L140) |
| `RFC8666-6-13` | If both the NP-Flag and E-Flag are set, then: Any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with an Explicit NULL label. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L163). **negative:** `unit/verify` [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L110). **negative:** `unit/verify` [`TestRFC8666WithoutMappingServerFlagNPAndEApply`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L211) |
| `RFC8666-6-14` | When the M-Flag is set, the NP-Flag and the E-Flag MUST be ignored on reception. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC8666MappingServerFlagIgnoresNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L184). **negative:** `unit/verify` [`TestRFC8666WithoutMappingServerFlagNPAndEApply`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L209) |
| `RFC8666-7.1-1` | Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§7.1) | MUST | 7.1 | **positive:** `unit/verify` [`TestRFC8666AdjSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L125). **negative:** `unit/verify` [`TestRFC8666AdjSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L138) |
| `RFC8666-7.1-2` | Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§7.1) | MUST | 7.1 | **positive:** `unit/verify` [`TestRFC8666AdjSIDReservedFieldIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L158). **negative:** `unit/verify` [`TestRFC8666AdjSIDWeightOctetNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L181) |
| `RFC8666-7.1-3` | When the P-Flag is set, the Adj-SID MUST be persistent (§7.1) | MUST | 7.1 | **positive:** `unit/verify` [`TestRFC8666AdjSIDPersistentFlagClearForNonPersistentAllocation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L474). **negative:** no negative test. **{single-polarity}:** ze's Adj-SID allocation is deliberately non-persistent -- the SRLB label is taken when the neighbor reaches Full and returned to the allocator when it leaves (srAdjManager.neighborFull, sr_adjsid.go:50-74; neighborLost, sr_adjsid.go:92-104) -- and the advertised flags are correspondingly V/L only, never P (sr_adjsid.go:63). A negative is not meaningful: no code path can advertise P, so there is no P-set advertisement whose persistence could be violated |
| `RFC8666-7.2-1` | Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§7.2) | MUST | 7.2 | **positive:** `unit/verify` [`TestRFC8666LANAdjSIDReservedFieldIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L197). **negative:** `unit/verify` [`TestRFC8666LANAdjSIDNeighborIDNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L221) |
| `RFC8666-7.2-2` | When the P-Flag is set, the LAN Adjacency SID MUST be persistent (§7.2) | MUST | 7.2 | **positive:** `unit/verify` [`TestRFC8666AdjSIDPersistentFlagClearForNonPersistentAllocation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L478). **negative:** no negative test. **{single-polarity}:** the LAN form shares the allocation path and the flags octet with the Adj-SID (srAdjManager.neighborFull sets IsLAN on the same sr.AdjSID, sr_adjsid.go:62-69, and v6AdjSubTLV picks the LAN sub-TLV from it, sr_origination_v6.go:177-182), so it is equally non-persistent and equally never sets P. A negative is not meaningful for the same reason as RFC8666-7.1-3 |
| `RFC8666-8.1-1` | Multiple Mapping Servers can advertise Prefix-SIDs for the same prefix, in which case the same Prefix-SID MUST be advertised by all of them. (§8.1) | MUST | 8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze is no SR Mapping Server: every Prefix-SID it originates is for a prefix it advertises reachability to (internal/plugins/ospf/sr_origination_v6.go::v6OriginateSR), so it makes no Mapping Server advertisement to keep consistent with others; owed with Mapping Server support |
| `RFC8666-8.1-2` | An SR Mapping Server MUST use the OSPFv3 Extended Prefix Range TLVs when advertising SIDs for prefixes (§8.1) | MUST | 8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze is no SR Mapping Server, so it advertises no SID for a remote prefix in an Extended Prefix Range TLV; it emits that TLV only from the ABR inter-area propagation (internal/plugins/ospf/sr_interarea_v6.go::v6EInterAreaPrefixBody), which is Section 8.2 carriage; owed with Mapping Server support |
| `RFC8666-8.1-3` | The NU-bit [RFC5340] MUST be set in the PrefixOptions field of the LSA, which is used by the Mapping Server to advertise SID or SID Range, which prevents the advertisement from contributing to prefix reachability. (§8.1) | MUST | 8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze is no SR Mapping Server, so no LSA it originates is a Mapping Server advertisement owing the NU-bit; OptPrefixNU (internal/plugins/ospf/v3/types/prefix.go) has no producer; owed with Mapping Server support |
| `RFC8666-8.2-1` | In order to support SR in a multiarea environment, OSPFv3 MUST propagate Prefix-SID information between areas. (§8.2) | MUST | 8.2 | **positive:** `unit/verify` [`TestOSPFv3OriginateInterAreaPropagation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L38). **negative:** `unit/verify` [`TestOSPFv3OriginateInterAreaPropagation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L41) |
| `RFC8666-8.4.1-1` | If the adjacency transitions to a state lower than 2-Way, then the Adj-SID Advertisement MUST be withdrawn from the area. (§8.4.1) | MUST | 8.4.1 | **positive:** `unit/verify` [`TestRFC8666AdjSIDWithdrawnWhenAdjacencyDrops`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L519). **positive:** `unit/verify` [`TestRFC8666AdjSIDWithdrawnWhenFSMFallsBelowTwoWay`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_adjsid_fsm_test.go#L78). **negative:** `unit/verify` [`TestOSPFv3ERouterBodyCarriesAdjSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_origination_v6_test.go#L21) |
| `RFC8666-10-1` | For any new TLVs/sub-TLVs defined in this document, if the length is invalid, the LSA in which it is advertised is considered malformed and MUST be ignored. (§10) | MUST | 10 | **positive:** `unit/verify` [`TestRFC8666AdjSIDLengthInvalidIgnoredByReader`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L82). **positive:** `unit/verify` [`TestRFC8666LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L148). **positive:** `unit/verify` [`TestRFC8666LengthInvalidSubTLVIgnoresExtendedLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L71). **positive:** `unit/verify` [`TestRFC8666SIDLabelLengthInvalidIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L127). **negative:** `unit/verify` [`TestRFC8666AdjSIDLengthInvalidIgnoredByReader`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L98). **negative:** `unit/verify` [`TestRFC8666LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L163). **negative:** `unit/verify` [`TestRFC8666LengthInvalidSubTLVIgnoresExtendedLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L81). **negative:** `unit/verify` [`TestRFC8666SIDLabelLengthInvalidIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L137) |
| `RFC8666-11-1` | Implementations MUST ensure that malformed TLVs and sub-TLVs defined in this document are detected and that they do not provide a vulnerability for attackers to crash the OSPFv3 router or routing process. (§11) | MUST | 11 | **positive:** `unit/verify` [`TestOSPFv3ReceptionMalformedNoPanic`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_reception_v6_test.go#L203). **positive:** `unit/verify` [`TestOSPFv3SRTLVMalformed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L127). **negative:** `unit/verify` [`TestOSPFv3ExtPrefixRangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L96) |
| `RFC8666-5-5` | Reserved: SHOULD be set to 0 on transmission (§5) | SHOULD | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-6-15` | Reserved: SHOULD be set to 0 on transmission (§6) | SHOULD | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-6-16` | As the Mapping Server does not specify the originator of a prefix advertisement, it is not possible to determine PHP behavior solely based on the Mapping Server Advertisement. However, PHP behavior SHOULD be done in the following cases: The Prefix is intra-area type and the downstream neighbor is the originator of the prefix. The Prefix is inter-area type and the downstream neighbor is an ABR, which is advertising prefix reachability and is setting the LA-bit in the Prefix Options as described in [RFC8362]. The Prefix is external type and the downstream neighbor is an ASBR, which is advertising prefix reachability and is setting the LA-bit in the Prefix Options as described in [RFC8362]. (§6) | SHOULD | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.1-4` | Reserved: SHOULD be set to 0 on transmission (§7.1) | SHOULD | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.2-3` | Reserved: SHOULD be set to 0 on transmission (§7.2) | SHOULD | 7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-8.3-1` | When an ASBR, which supports SR, originates an E-AS-External-LSA, it SHOULD also include a Prefix-SID sub-TLV as described in Section 6. (§8.3) | SHOULD | 8.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-8.3-2` | When a Not-So-Stubby Area (NSSA) [RFC3101] ABR translates an E-NSSA- LSA into an E-AS-External-LSA, it SHOULD also advertise the Prefix- SID for the prefix. (§8.3) | SHOULD | 8.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-10-2` | Errors SHOULD be logged subject to rate limiting. (§10) | SHOULD | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-11-2` | Reception of a malformed TLV or sub-TLV SHOULD be counted and/or logged for further analysis (§11) | SHOULD | 11 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-11-3` | Logging of malformed TLVs and sub-TLVs SHOULD be rate limited to prevent a Denial-of-Service (DoS) attack (distributed or otherwise) from overloading the OSPFv3 control plane. (§11) | SHOULD | 11 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-11-4` | While OSPFv3 is under a single administrative domain, there can be deployments where potential attackers have access to one or more networks in the OSPFv3 routing domain. In these deployments, stronger authentication mechanisms, such as those specified in [RFC4552] or [RFC7166], SHOULD be used. (§11) | SHOULD | 11 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-5-6` | Multiple OSPFv3 Extended Prefix Range TLVs MAY be advertised in each LSA mentioned above. (§5) | MAY | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-6-17` | It MAY appear more than once in the parent TLV (§6) | MAY | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.1-5` | An SR-capable router MAY allocate an Adj-SID for each of its adjacencies and set the B-Flag when the adjacency is eligible for protection by an FRR mechanism (IP or MPLS) as described in [RFC8402]. (§7.1) | MAY | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.1-6` | When set, the G-Flag indicates that the Adj-SID refers to a group of adjacencies (and therefore MAY be assigned to other adjacencies as well). (§7.1) | MAY | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.1-7` | An SR-capable router MAY allocate more than one Adj-SID to an adjacency (§7.1) | MAY | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.1-8` | An SR-capable router MAY allocate the same Adj-SID to different adjacencies (§7.1) | MAY | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.1-9` | The Adj-SID sub-TLV is an optional sub-TLV of the Router-Link TLV as defined in [RFC8362]. It MAY appear multiple times in the Router- Link TLV. (§7.1) | MAY | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.1-10` | When the P-Flag is not set, the Adj-SID MAY be persistent (§7.1) | MAY | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.2-4` | The LAN Adjacency SID is an optional sub-TLV of the Router-Link TLV. It MAY appear multiple times in the Router-Link TLV. (§7.2) | MAY | 7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-7.2-5` | When the P-Flag is not set, the LAN Adjacency SID MAY be persistent (§7.2) | MAY | 7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-8.1-4` | An OSPFv3 router that supports Segment Routing MAY advertise Prefix- SIDs for any prefix to which it is advertising reachability (e.g., a loopback IP address as described in Section 6). (§8.1) | MAY | 8.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-8.4.1-2` | An Adj-SID MAY be advertised for any adjacency on a point-to-point (P2P) link that is in neighbor state 2-Way or higher. (§8.4.1) | MAY | 8.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-8.4.1-3` | If the adjacency on a P2P link transitions from the FULL state, then the Adj-SID for that adjacency MAY be removed from the area. (§8.4.1) | MAY | 8.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-8.4.2-1` | When Segment Routing is used, each router on the broadcast, NBMA, or hybrid network MAY advertise the Adj-SID for its adjacency to the DR using the Adj-SID sub-TLV as described in Section 7.1. (§8.4.2) | MAY | 8.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8666-8.4.2-2` | SR-capable routers MAY also advertise a LAN Adjacency SID for other neighbors (e.g., Backup Designated Router (BDR), DR-OTHER, etc.) on the broadcast, NBMA, or hybrid network using the LAN Adj-SID sub-TLV as described in Section 7.2. (§8.4.2) | MAY | 8.4.2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8666-5-3`](#rfc8666-5-3) If the OSPFv3 Extended Prefix Range TLVs advertising the exact same range appears in multiple LSAs of the same type, originated by the same OSPFv3 router, the LSA with the numerically smallest Instance ID MUST be used (§5) | {gap}, no test | reception aggregates every Extended Prefix Range TLV found in the LSDB and judges the starting Prefix-SIDs per prefix, topology, algorithm and advertising router in each area (v6ReceivedPrefixSIDs, internal/plugins/ospf/sr_reception_v6.go; srPrefixSIDScope.resolve, internal/plugins/ospf/sr_malformed.go). Neither reader consults the Link State ID / Instance ID of the carrying LSA, so two LSAs of the same type from one originator carrying the same range give that router two Prefix-SIDs for the prefix, and both are ignored under RFC 8666 Section 6, rather than the smallest-Instance-ID one being used. Disclosed in docs/features/rfc-status.md RFC 8666 row |
| [`RFC8666-5-4`](#rfc8666-5-4) If the OSPFv3 Extended Prefix Range TLVs advertising the exact same range appears in multiple LSAs of the same type, originated by the same OSPFv3 router, the LSA with the numerically smallest Instance ID MUST be used, and subsequent instances of the OSPFv3 Extended Prefix Range TLVs MUST be ignored. (§5) | {gap}, no test | same producer as RFC8666-5-3. A subsequent instance from the same router, carrying the same SID or a different one, makes ze ignore every instance by marking the prefix Duplicate (srPrefixSIDScope.resolve, internal/plugins/ospf/sr_malformed.go) instead of keeping the smallest-Instance-ID one. Disclosed in docs/features/rfc-status.md RFC 8666 row |
| [`RFC8666-6-10`](#rfc8666-6-10) The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to redistributed prefixes, unless the redistributed prefix is directly attached to the advertising ASBR. (§6) | {gap}, no test | gap in proof: ze meets it by allocating no Prefix-SID to a redistributed prefix: internal/plugins/ospf/sr_origination_v6.go::v6OriginateSR builds only the E-Router-LSA, the E-Intra-Area-Prefix-LSA for configured node prefixes and the ABR inter-area propagation, and no producer builds an External-Prefix TLV (extTLVExternalPrefix is read only on reception, internal/plugins/ospf/sr_reception_v6.go); no test asserts it |
| [`RFC8666-8.1-1`](#rfc8666-8.1-1) Multiple Mapping Servers can advertise Prefix-SIDs for the same prefix, in which case the same Prefix-SID MUST be advertised by all of them. (§8.1) | {gap}, no test | ze is no SR Mapping Server: every Prefix-SID it originates is for a prefix it advertises reachability to (internal/plugins/ospf/sr_origination_v6.go::v6OriginateSR), so it makes no Mapping Server advertisement to keep consistent with others; owed with Mapping Server support |
| [`RFC8666-8.1-2`](#rfc8666-8.1-2) An SR Mapping Server MUST use the OSPFv3 Extended Prefix Range TLVs when advertising SIDs for prefixes (§8.1) | {gap}, no test | ze is no SR Mapping Server, so it advertises no SID for a remote prefix in an Extended Prefix Range TLV; it emits that TLV only from the ABR inter-area propagation (internal/plugins/ospf/sr_interarea_v6.go::v6EInterAreaPrefixBody), which is Section 8.2 carriage; owed with Mapping Server support |
| [`RFC8666-8.1-3`](#rfc8666-8.1-3) The NU-bit [RFC5340] MUST be set in the PrefixOptions field of the LSA, which is used by the Mapping Server to advertise SID or SID Range, which prevents the advertisement from contributing to prefix reachability. (§8.1) | {gap}, no test | ze is no SR Mapping Server, so no LSA it originates is a Mapping Server advertisement owing the NU-bit; OptPrefixNU (internal/plugins/ospf/v3/types/prefix.go) has no producer; owed with Mapping Server support |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8666-5-1`](#rfc8666-5-1)

The Range Size MUST NOT exceed the number of prefixes that could be satisfied by the Prefix Length without including: Addresses from the IPv4 multicast address range (224.0.0.0/3), if the AF is IPv4 unicast. Addresses other than the IPv6 unicast addresses, if the AF is IPv6 unicast. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. single-polarity positive: v6EInterAreaPrefixBody (the only range producer) decodes to Range Size 1 for a /128; 1 never exceeds what any Prefix Length satisfies

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8666ExtPrefixRangeSizeWithinPrefixLength`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L450) | unit/verify | mutant, verified |

### [`RFC8666-5-2`](#rfc8666-5-2)

Flags: Reserved. MUST be zero when sent and are ignored when received. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. positive asserts the encoded Flags octet is zero; the other tag sets Flags=0xFF and asserts header, address and Prefix-SID decode unchanged

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666ExtPrefixRangeFlagsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L25) | unit/verify | not verified |
| positive | [`TestRFC8666ExtPrefixRangeFlagsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L15) | unit/verify | mutant, verified |

### [`RFC8666-5-7`](#rfc8666-5-7)

Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. 0xFFFFFF in Reserved decodes identically to zero (and encoder sends zero); negative bounds the ignore by showing the adjacent AF octet is honoured

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666V6ExtPrefixRangeAFOctetNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L221) | unit/verify | not verified |
| positive | [`TestRFC8666V6ExtPrefixRangeReservedIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L189) | unit/verify | mutant, verified |

### [`RFC8666-5-3`](#rfc8666-5-3)

If the OSPFv3 Extended Prefix Range TLVs advertising the exact same range appears in multiple LSAs of the same type, originated by the same OSPFv3 router, the LSA with the numerically smallest Instance ID MUST be used (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8666-5-3, so there is no linked test.

### [`RFC8666-5-4`](#rfc8666-5-4)

If the OSPFv3 Extended Prefix Range TLVs advertising the exact same range appears in multiple LSAs of the same type, originated by the same OSPFv3 router, the LSA with the numerically smallest Instance ID MUST be used, and subsequent instances of the OSPFv3 Extended Prefix Range TLVs MUST be ignored. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8666-5-4, so there is no linked test.

### [`RFC8666-6-1`](#rfc8666-6-1)

If set, then the penultimate hop MUST NOT pop the Prefix-SID before delivering packets to the node that advertised the Prefix- SID. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels via srInstaller.attachPrimaryLabels, against standards/rfc/full/rfc8666.txt Section 6 ("If set, then the penultimate hop MUST NOT pop the Prefix-SID before delivering packets to the node that advertised the Prefix-SID."). Both tests round-trip through the real OSPFv3 E-Intra-Area-Prefix wire codec and run installV6WithPrimary (both attachPrimaryLabels and installRoutes with local SRGB 18000..18099): positive TestRFC8666NoPHPKeepsPrefixSIDOnStack asserts primaryLabels==[16009], transit OpSwap 18009->16009, zero OpPop, and zero OpPush; negative TestRFC8666PHPPopsPrefixSID asserts NP clear yields primaryLabels==nil, transit OpPop 18009, zero OpSwap, and zero OpPush.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666PHPPopsPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L137) | unit/verify | not verified |
| positive | [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L101) | unit/verify | mutant, verified |

### [`RFC8666-6-2`](#rfc8666-6-2)

If set, any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with the Explicit NULL label (0 for IPv4, 2 for IPv6) before forwarding the packet. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8666.txt Section 6 ("If set, any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with the Explicit NULL label (0 for IPv4, 2 for IPv6) before forwarding the packet."). Positive TestRFC8666ExplicitNullReplacesPrefixSID asserts sr.ExplicitNullV6==2, primaryLabels==[2], transit OpSwap 18009->2, and zero OpPush; negative TestRFC8666NoPHPKeepsPrefixSIDOnStack asserts E clear yields primaryLabels==[16009] (!= 2) and transit OpSwap 18009->16009. The IPv4 clause (label 0) does not arise because OSPFv3 SR reception handles IPv6 AF only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L108) | unit/verify | not verified |
| positive | [`TestRFC8666ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L161) | unit/verify | mutant, verified |

### [`RFC8666-6-3`](#rfc8666-6-3)

Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. all defined flags set encode as 0x7C with bits 0/6/7 clear; reserved bits 0x83 set on receive decode identically

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666PrefixSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L66) | unit/verify | mutant, verified |
| positive | [`TestRFC8666PrefixSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L52) | unit/verify | not verified |

### [`RFC8666-6-4`](#rfc8666-6-4)

Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Reserved=0xFFFF decodes identically; negative bounds the ignore to Reserved by showing the Algorithm octet is honoured

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666PrefixSIDAlgorithmOctetNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L109) | unit/verify | not verified |
| positive | [`TestRFC8666PrefixSIDReservedFieldIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L86) | unit/verify | mutant, verified |

### [`RFC8666-6-5`](#rfc8666-6-5)

A router receiving a Prefix-SID from a remote node and with an algorithm value that the remote node has not advertised in the SR-Algorithm TLV [RFC8665] MUST ignore the Prefix-SID sub-TLV. (§6)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Rejudged 2026-12-06 against standards/rfc/full/rfc8666.txt Section 6 ("A router receiving a Prefix-SID from a remote node and with an algorithm value that the remote node has not advertised in the SR-Algorithm TLV [RFC8665] MUST ignore the Prefix-SID sub-TLV."). Positive TestRFC8666PrefixSIDAdvertisedAlgorithmInstalls (rfc8666_test.go:230-243) and strengthened negative TestRFC8666PrefixSIDUnadvertisedAlgorithmIgnored (rfc8666_test.go:247-257) now both drive installV6WithPrimary (real OSPFv3 wire codec into both srInstaller.attachPrimaryLabels and srInstaller.installRoutes with local SRGB 18000..18099), differing only in f.algos ({0,1} vs {1}), and assert both primaryLabels and transit entries. However, a second wired OSPFv3 Prefix-SID consumer -- ABR inter-area propagation v6InterAreaPropagationSet (sr_interarea_v6.go:89-103, called by v6OriginateInterAreaSR from v6OriginateSR at sr_origination_v6.go:96-98) -- reads e.v6ReceivedPrefixSIDs directly without checking e.srRemoteCapabilities() algos, so an OSPFv3 ABR propagates a remote intra-area Prefix-SID whose algorithm the remote node never advertised in its SR-Algorithm TLV while both tagged tests stay green.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666PrefixSIDUnadvertisedAlgorithmIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L245) | unit/verify | revert, verified |
| positive | [`TestRFC8666PrefixSIDAdvertisedAlgorithmInstalls`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L228) | unit/verify | not verified |

### [`RFC8666-6-6`](#rfc8666-6-6)

All other combinations of V-Flag and L-Flag are invalid and any SID Advertisement received with an invalid setting for V- and L-Flags MUST be ignored. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. V=1/L=0 and V=0/L=1 are rejected by DecodePrefixSIDValueV6, whose error drops the TLV in v6PrefixSIDFromTLV; valid V/L pairs decode

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3PrefixSIDCodec`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L32) | unit/verify | not verified |
| positive | [`TestOSPFv3SIDWidthFromVL`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L59) | unit/verify | mutant, verified |

### [`RFC8666-6-7`](#rfc8666-6-7)

If an OSPFv3 router advertises multiple Prefix-SIDs for the same prefix, topology, and algorithm, all of them MUST be ignored. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (independent judge, c12). Section 6: 'If an OSPFv3 router advertises multiple Prefix-SIDs for the same prefix, topology, and algorithm, all of them MUST be ignored.' The consequence gap (every unit asserted rs.Duplicate at the detector, none that nothing is installed) is closed: TestRFC8666OneRouterRepeatedPrefixSIDInstallsNothing feeds real LSAs through srRemotePrefixSIDsV6 into installRoutes: - one Prefix-SID from 5.5.5.5 installs a forwarding entry (scope limit, same fixture); + the same Prefix-SID repeated in two LSAs installs none. Author overlay removing '|| rs.Duplicate' from sr_install.go reds it ('installed 1 forwarding entries, want none'); judge read the diff and the log. Records +/- revert on installRoutes observed. Detector-level units (TestRFC8666OneRouterMultiplePrefixSIDsAllIgnored, TestRFC8666PrefixSIDsKeyedByAlgorithm) keep their tags.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666OneRouterRepeatedPrefixSIDInstallsNothing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_duplicate_install_test.go#L42) | unit/verify | revert, verified |
| negative | [`TestRFC8666PrefixSIDsKeyedByAlgorithm`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L109) | unit/verify | revert, verified |
| negative | [`TestRFC8666OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L123) | unit/verify | revert, verified |
| positive | [`TestRFC8666OneRouterRepeatedPrefixSIDInstallsNothing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_duplicate_install_test.go#L51) | unit/verify | revert, verified |
| positive | [`TestRFC8666PrefixSIDsKeyedByAlgorithm`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L99) | unit/verify | revert, verified |
| positive | [`TestRFC8666OneRouterMultiplePrefixSIDsAllIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_prefix_sid_per_router_test.go#L107) | unit/verify | revert, verified |

### [`RFC8666-6-8`](#rfc8666-6-8)

When calculating the outgoing label for the prefix, the router MUST take into account, as described below, the E-, NP-, and M-Flags advertised by the next-hop router if that router advertised the SID for the prefix. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8666.txt Section 6 ("When calculating the outgoing label for the prefix, the router MUST take into account, as described below, the E-, NP-, and M-Flags advertised by the next-hop router if that router advertised the SID for the prefix."). All three tagged tests drive installV6WithPrimary (both attachPrimaryLabels and installRoutes) and assert zero OpPush: positive TestRFC8666NextHopAdvertisedFlagsShapeOutgoingLabel verifies all four next-hop flag combinations (NP=0 -> nil + OpPop 18009; NP=1 -> [16009] + OpSwap 18009->16009; NP+E -> [2] + OpSwap 18009->2; M+E with NP=0 -> [16009] + OpSwap 18009->16009); supplementary positive TestRFC8666OutgoingLabelUsesNextHopRouter verifies transit next-hop SRGB label 20009 on both primaryLabels and transit OpSwap; negative TestRFC8666TransitHopIgnoresOriginatorPHPFlags verifies a non-advertising transit next hop gets primaryLabels==[20009], transit OpSwap 18009->20009, and zero OpPop despite originator NP=0.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666TransitHopIgnoresOriginatorPHPFlags`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L380) | unit/verify | revert, verified |
| positive | [`TestRFC8666NextHopAdvertisedFlagsShapeOutgoingLabel`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L409) | unit/verify | revert, verified |
| positive | [`TestRFC8666OutgoingLabelUsesNextHopRouter`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L356) | unit/verify | revert, verified |

### [`RFC8666-6-18`](#rfc8666-6-18)

This MUST be done regardless of whether the next-hop router contributes to the best path to the prefix. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8666.txt Section 6 ("This MUST be done regardless of whether the next-hop router contributes to the best path to the prefix."). Through installOffBestPath with newTestInstallerV6 (both attachPrimaryLabels and installRoutes), positive TestRFC8666NextHopFlagsAppliedOffBestPath verifies an advertising off-best-path next hop gets primaryLabels==nil + transit OpPop 18009 for NP clear and primaryLabels==[2] + transit OpSwap 18009->2 for NP+E (with zero OpPush), and negative TestRFC8666OffPathAdvertiserFlagsNotAppliedToNextHop verifies a non-advertising next hop gets primaryLabels==[17009], transit OpSwap 18009->17009, zero OpPop, and zero OpPush.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666OffPathAdvertiserFlagsNotAppliedToNextHop`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_nexthop_off_best_path_test.go#L75) | unit/verify | revert, verified |
| positive | [`TestRFC8666NextHopFlagsAppliedOffBestPath`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_nexthop_off_best_path_test.go#L24) | unit/verify | revert, verified |

### [`RFC8666-6-9`](#rfc8666-6-9)

The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to prefixes that are propagated between areas by an ABR based on intra-area or inter-area reachability, unless the advertised prefix is directly attached to such ABR. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. v6InterAreaPrefixSIDRule sets NP and clears E for a propagated prefix and keeps flags when directly attached; TestOSPFv3OriginateInterAreaPropagation asserts NP set/E clear on the real propagated LSA

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3InterAreaPrefixSIDRule`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L21) | unit/verify | not verified |
| positive | [`TestOSPFv3InterAreaPrefixSIDRule`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L19) | unit/verify | mutant, verified |

### [`RFC8666-6-10`](#rfc8666-6-10)

The NP-Flag (No-PHP) MUST be set and the E-Flag MUST be clear for Prefix-SIDs allocated to redistributed prefixes, unless the redistributed prefix is directly attached to the advertising ASBR. (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8666-6-10, so there is no linked test.

### [`RFC8666-6-11`](#rfc8666-6-11)

If the NP-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST pop the Prefix-SID. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8666.txt Section 6 ("If the NP-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST pop the Prefix-SID."). Through installV6WithPrimary, positive TestRFC8666PHPPopsPrefixSID asserts NP clear produces primaryLabels==nil, transit OpPop 18009, zero OpSwap, and zero OpPush; negative TestRFC8666NoPHPKeepsPrefixSIDOnStack asserts NP set produces primaryLabels==[16009], transit OpSwap 18009->16009, zero OpPop, and zero OpPush.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L106) | unit/verify | not verified |
| positive | [`TestRFC8666PHPPopsPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L134) | unit/verify | mutant, verified |

### [`RFC8666-6-12`](#rfc8666-6-12)

If the NP-Flag is set and the E-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST keep the Prefix-SID on top of the stack. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8666.txt Section 6 ("If the NP-Flag is set and the E-Flag is not set, then: Any upstream neighbor of the Prefix-SID originator MUST keep the Prefix-SID on top of the stack."). Through installV6WithPrimary, positive TestRFC8666NoPHPKeepsPrefixSIDOnStack asserts NP=1/E=0 produces primaryLabels==[16009], transit OpSwap 18009->16009, zero OpPop, and zero OpPush; negative TestRFC8666PHPPopsPrefixSID asserts NP=0/E=0 pops instead (primaryLabels==nil, OpPop 18009, zero OpSwap).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666PHPPopsPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L140) | unit/verify | not verified |
| positive | [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L104) | unit/verify | mutant, verified |

### [`RFC8666-6-13`](#rfc8666-6-13)

If both the NP-Flag and E-Flag are set, then: Any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with an Explicit NULL label. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8666.txt Section 6 ("If both the NP-Flag and E-Flag are set, then: Any upstream neighbor of the Prefix-SID originator MUST replace the Prefix-SID with an Explicit NULL label."). Through installV6WithPrimary, positive TestRFC8666ExplicitNullReplacesPrefixSID asserts NP=1/E=1 imposes IPv6 Explicit NULL label 2 on both primaryLabels and transit OpSwap 18009->2 with zero OpPush; negative TestRFC8666NoPHPKeepsPrefixSIDOnStack (NP=1/E=0) imposes 16009 (!= 2) on both; negative TestRFC8666WithoutMappingServerFlagNPAndEApply (NP=0/E=1) yields primaryLabels==nil, transit OpPop 18009, and zero OpPush, isolating both halves of the conjunction.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666NoPHPKeepsPrefixSIDOnStack`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L110) | unit/verify | not verified |
| negative | [`TestRFC8666WithoutMappingServerFlagNPAndEApply`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L211) | unit/verify | revert, verified |
| positive | [`TestRFC8666ExplicitNullReplacesPrefixSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L163) | unit/verify | not verified |

### [`RFC8666-6-14`](#rfc8666-6-14)

When the M-Flag is set, the NP-Flag and the E-Flag MUST be ignored on reception. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-06 after commit 38666fea01 moved OSPFv3 SR primary pushes onto RouteEntry.Labels, against standards/rfc/full/rfc8666.txt Section 6 ("When the M-Flag is set, the NP-Flag and the E-Flag MUST be ignored on reception."). Through installV6WithPrimary, positive TestRFC8666MappingServerFlagIgnoresNPAndE (M=1, NP=0, E=1) asserts primaryLabels==[16009] (!= 2), transit OpSwap 18009->16009, zero OpPop, and zero OpPush, proving both NP and E are ignored; negative TestRFC8666WithoutMappingServerFlagNPAndEApply (M=0, NP=0, E=1) asserts primaryLabels==nil, transit OpPop 18009, and zero OpPush, proving the ignore is conditional on M.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666WithoutMappingServerFlagNPAndEApply`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L209) | unit/verify | not verified |
| positive | [`TestRFC8666MappingServerFlagIgnoresNPAndE`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L184) | unit/verify | mutant, verified |

### [`RFC8666-7.1-1`](#rfc8666-7.1-1)

Other bits: Reserved. These MUST be zero when sent and are ignored when received. (§7.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. all defined Adj-SID flags encode 0xF8 with bits 5-7 clear; 0x07 set on receive decodes identically

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666AdjSIDReservedFlagBitsIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L138) | unit/verify | mutant, verified |
| positive | [`TestRFC8666AdjSIDReservedFlagBitsZeroOnSend`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L125) | unit/verify | not verified |

### [`RFC8666-7.1-2`](#rfc8666-7.1-2)

Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§7.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Reserved=0xFFFF decodes identically and encoder sends zero; negative bounds the ignore by showing Weight is honoured

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666AdjSIDWeightOctetNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L181) | unit/verify | not verified |
| positive | [`TestRFC8666AdjSIDReservedFieldIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L158) | unit/verify | mutant, verified |

### [`RFC8666-7.1-3`](#rfc8666-7.1-3)

When the P-Flag is set, the Adj-SID MUST be persistent (§7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8666AdjSIDPersistentFlagClearForNonPersistentAllocation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L474) | unit/verify | mutant, verified |

### [`RFC8666-7.2-1`](#rfc8666-7.2-1)

Reserved: SHOULD be set to 0 on transmission and MUST be ignored on reception. (§7.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. LAN Adj-SID Reserved=0xFFFF decodes identically and encoder sends zero; negative shows Neighbor ID is honoured

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666LANAdjSIDNeighborIDNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L221) | unit/verify | not verified |
| positive | [`TestRFC8666LANAdjSIDReservedFieldIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_test.go#L197) | unit/verify | mutant, verified |

### [`RFC8666-7.2-2`](#rfc8666-7.2-2)

When the P-Flag is set, the LAN Adjacency SID MUST be persistent (§7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8666AdjSIDPersistentFlagClearForNonPersistentAllocation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L478) | unit/verify | mutant, verified |

### [`RFC8666-8.1-1`](#rfc8666-8.1-1)

Multiple Mapping Servers can advertise Prefix-SIDs for the same prefix, in which case the same Prefix-SID MUST be advertised by all of them. (§8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8666-8.1-1, so there is no linked test.

### [`RFC8666-8.1-2`](#rfc8666-8.1-2)

An SR Mapping Server MUST use the OSPFv3 Extended Prefix Range TLVs when advertising SIDs for prefixes (§8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8666-8.1-2, so there is no linked test.

### [`RFC8666-8.1-3`](#rfc8666-8.1-3)

The NU-bit [RFC5340] MUST be set in the PrefixOptions field of the LSA, which is used by the Mapping Server to advertise SID or SID Range, which prevents the advertisement from contributing to prefix reachability. (§8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8666-8.1-3, so there is no linked test.

### [`RFC8666-8.2-1`](#rfc8666-8.2-1)

In order to support SR in a multiarea environment, OSPFv3 MUST propagate Prefix-SID information between areas. (§8.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. intra-area Prefix-SID learned in area 1 is re-originated by v6OriginateInterAreaSR into the backbone E-Inter-Area-Prefix-LSA and not back into area 1

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3OriginateInterAreaPropagation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L41) | unit/verify | not verified |
| positive | [`TestOSPFv3OriginateInterAreaPropagation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_interarea_v6_test.go#L38) | unit/verify | mutant, verified |

### [`RFC8666-8.4.1-1`](#rfc8666-8.4.1-1)

If the adjacency transitions to a state lower than 2-Way, then the Adj-SID Advertisement MUST be withdrawn from the area. (§8.4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (continuation 6, judge): the weak finding (no FSM-driven withdrawal) is closed. TestRFC8666AdjSIDWithdrawnWhenFSMFallsBelowTwoWay drives an OSPFv3 neighbor to Full through the real table (Hello + DD), then a Hello not listing this router moves it to Init; the Adj-SID leaves the manager and the origination store, the E-Router-LSA body no longer carries it, and the mpls-fib pop entry is removed. Revert record on srAdjNeighborLost observed red. Negative: sr_origination_v6_test.go keeps the Adj-SID while the neighbor is up (pre-existing, unproven record). Setup nit: the test allocates the Adj-SID itself if Full did not, which weakens nothing about the withdrawal assertion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3ERouterBodyCarriesAdjSID`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_origination_v6_test.go#L21) | unit/verify | revert, verified |
| positive | [`TestRFC8666AdjSIDWithdrawnWhenFSMFallsBelowTwoWay`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_adjsid_fsm_test.go#L78) | unit/verify | revert, verified |
| positive | [`TestRFC8666AdjSIDWithdrawnWhenAdjacencyDrops`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_test.go#L519) | unit/verify | revert, verified |

### [`RFC8666-10-1`](#rfc8666-10-1)

For any new TLVs/sub-TLVs defined in this document, if the length is invalid, the LSA in which it is advertised is considered malformed and MUST be ignored. (§10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30. RFC 8666 s10 read: 'if the length is invalid, the LSA in which it is advertised is considered malformed and MUST be ignored.' The three gaps of the 2026-09-27 audit are closed. Adj-SID and LAN Adj-SID at a reader: TestRFC8666AdjSIDLengthInvalidIgnoredByReader installs real E-Router-LSAs and reads the BGP-LS export (sentinel LSA proves the snapshot is current): + well-formed Adj-SID/LAN Adj-SID exported with attr 1099/1100; - each one octet long or two short exports no link from the router (records on srV3ExtendedLengthInvalid). SID/Label (s3.1 'Length: 3 or 4 octets'): D-8 defect fixed in sr_malformed.go srV3SubTLVLengthInvalid (type 7 had no case); TestRFC8666SIDLabelLengthInvalidIgnoresLSA + length 3/4 keeps the Prefix-SID, - length 2/5 yields none (red before the fix; records on srV3SubTLVLengthInvalid). Prefix-SID and Extended Prefix Range stay on rfc8666_malformed_test and sr_length_before_flags_test with records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8666LengthInvalidSubTLVIgnoresExtendedLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L81) | unit/verify | revert, verified |
| negative | [`TestRFC8666AdjSIDLengthInvalidIgnoredByReader`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L98) | unit/verify | revert, verified |
| negative | [`TestRFC8666SIDLabelLengthInvalidIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L137) | unit/verify | revert, verified |
| negative | [`TestRFC8666LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L163) | unit/verify | revert, verified |
| positive | [`TestRFC8666LengthInvalidSubTLVIgnoresExtendedLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_malformed_test.go#L71) | unit/verify | revert, verified |
| positive | [`TestRFC8666AdjSIDLengthInvalidIgnoredByReader`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L82) | unit/verify | revert, verified |
| positive | [`TestRFC8666SIDLabelLengthInvalidIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_reader_ignore_test.go#L127) | unit/verify | revert, verified |
| positive | [`TestRFC8666LengthBeforeFlagsIgnoresLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr_length_before_flags_test.go#L148) | unit/verify | revert, verified |

### [`RFC8666-11-1`](#rfc8666-11-1)

Implementations MUST ensure that malformed TLVs and sub-TLVs defined in this document are detected and that they do not provide a vulnerability for attackers to crash the OSPFv3 router or routing process. (§11)

Audit verdict: enforced (the tests do what the requirement demands), fresh. malformed values are rejected with an error (not only no panic) by every v3 SR decoder and by v6PrefixSIDFromPrefixTLV; well-formed range TLVs still decode

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3ExtPrefixRangeTLVRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L96) | unit/verify | not verified |
| positive | [`TestOSPFv3ReceptionMalformedNoPanic`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc8666_sr_reception_v6_test.go#L203) | unit/verify | not verified |
| positive | [`TestOSPFv3SRTLVMalformed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/sr/rfc8666_codec_v6_test.go#L127) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc8666.txt |
| Source fingerprint | 4b07a65a8931185d |
| Record | standards/rfc/extraction/rfc8666.json |
| Mapped sentences | 31 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 4 | reviewed | not stated |
| `6` | not stated | 15 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 3 | reviewed | not stated |
| `7.2` | not stated | 2 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 3 | reviewed | not stated |
| `8.2` | not stated | 1 | reviewed | not stated |
| `8.3` | not stated | 0 | reviewed | not stated |
| `8.4` | not stated | 0 | reviewed | not stated |
| `8.4.1` | not stated | 1 | reviewed | not stated |
| `8.4.2` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `9.1` | not stated | 0 | reviewed | not stated |
| `9.2` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 1 | reviewed | not stated |
| `11` | not stated | 1 | reviewed | not stated |
| `12` | not stated | 0 | reviewed | not stated |
| `12.1` | not stated | 0 | reviewed | not stated |
| `12.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

The review of RFC 8666 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 8666, so its obligations are stated where they were written.
