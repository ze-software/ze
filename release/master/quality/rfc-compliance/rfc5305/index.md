# RFC 5305 - IS-IS Extensions for Traffic Engineering

IS-IS wide metrics and TE TLVs. Every requirement listed for RFC 5305, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 9 | of 14 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 14 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 14 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 14 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 21 | 21 of 24 tests linked to requirements, 3 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 5 | of 14 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 9 | of 14 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 14 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 14 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 14 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 14 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 14 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 14 | of 22 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 14 mandatory requirements: they add up to 14. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | IS-IS wide metrics and TE TLVs |
| Automatic checks | Included |
| Requirements | 22 |
| Mandatory requirements (MUST level) | 14 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 5 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 24 |
| Tests linked to requirements | 24 |
| Recorded audit verdicts | 9 |
| Fault test records | 21 |
| Summary | `standards/rfc/short/rfc5305.md` |
| Requirement table | `standards/rfc/requirements/rfc5305.md` |
| RFC text | `standards/rfc/full/rfc5305.txt` |

## Automatic checks

Included in automatic checks: IS-IS Extensions for Traffic Engineering (TLV 22 extended IS reachability, TLV 135 extended IP reachability): 14 gated requirements, eleven MUST or MUST NOT rows and three SHALL rows (4.1-2, 4.1-3, 4.2-1). Nine are met with positive and negative tags in internal/plugins/isis: 2-1 (retain unknown sub-TLVs without rejecting), 3-1 (a maximum-metric link is not considered in normal SPF), 4-1 (do not install a route at or above MaxPathMetric), 4.1-1 (set the up/down bit correctly on a down-leak), 4.1-2 (the first injection clears the up/down bit), 4.2-1 (no sub-TLVs clears the presence bit), and 3.2-1, 3.3-1 and 4.3-4. Five are gaps. 3.2-2, 3.3-2 and 4.3-1: ze's RSVP-TE plugin implements traffic engineering, so their condition holds, yet its IS-IS originates no TE sub-TLVs (6/8) or TLV 134. 3.7-1: no TE SPF exists, and no owner decision declines it. 4.1-3 holds by construction, with no test. On 2026-09-30 the {not-applicable} markers came off 3.2-1, 3.3-1 and 4.3-4: those rows ban injecting a /32 for an address received in sub-TLV 6, sub-TLV 8 or TLV 134, Ze fills that receiving role (the BGP-LS export decodes all three), and TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes and TestRFC5305TEAddressesInjectNoHostRoute prove from a received LSP that only the reachability prefix is installed and no /32 for any of the three addresses reaches the Loc-RIB or a BGP-LS Prefix NLRI.

## Published support status

**Area:** IS-IS wide metrics and TE TLVs

**Test verification:** 9 of 14 MUST proven

**Evidence:** unit 9

**Unmet:** RFC5305-3.2-2, RFC5305-3.3-2, RFC5305-3.7-1, RFC5305-4.1-3, RFC5305-4.3-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 9 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 5 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **14** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (9):** [`RFC5305-3-1`](#rfc5305-3-1), [`RFC5305-4-1`](#rfc5305-4-1), [`RFC5305-4.1-1`](#rfc5305-4.1-1), [`RFC5305-4.1-2`](#rfc5305-4.1-2), [`RFC5305-4.2-1`](#rfc5305-4.2-1), [`RFC5305-3.2-1`](#rfc5305-3.2-1), [`RFC5305-3.3-1`](#rfc5305-3.3-1), [`RFC5305-4.3-4`](#rfc5305-4.3-4), [`RFC5305-2-1`](#rfc5305-2-1)

**Annotated (including scoped evidence) (5):** [`RFC5305-4.1-3`](#rfc5305-4.1-3), [`RFC5305-3.7-1`](#rfc5305-3.7-1), [`RFC5305-3.2-2`](#rfc5305-3.2-2), [`RFC5305-3.3-2`](#rfc5305-3.3-2), [`RFC5305-4.3-1`](#rfc5305-4.3-1)

## Figures

- **MUST bar**: Ze verified 9, Not built 5
- **Overview bar**: Ze MUST verified 9, Not assessed 8, Not built 5

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 14 |
| MUST rows kept (the MUST bar) | 14 |
| Ze verified | 9 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 5 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 8 |
| SHOULD verified | 0 |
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

Source: [data/rfc/rfc5305.json](../../../../../data/rfc/rfc5305.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5305-3-1` | If a link is advertised with the maximum link metric (2^24 - 1), this link MUST NOT be considered during the normal SPF computation. (§3) | MUST NOT | 3 | **positive:** `unit/verify` [`TestISISSPFMaxLinkMetricExcluded`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L315). **negative:** `unit/verify` [`TestISISSPFMaxLinkMetricExcluded`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L316) |
| `RFC5305-4-1` | If a prefix is advertised with a metric larger then MAX_PATH_METRIC (0xFE000000, see paragraph 3.0), this prefix MUST NOT be considered during the normal SPF computation. (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestISISMetricWidth`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L293). **positive:** `unit/verify` [`TestRFC5305PrefixAboveMaxPathMetricNotConsidered`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/rfc5305_max_metric_order_test.go#L78). **negative:** `unit/verify` [`TestISISMetricWidth`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L298). **negative:** `unit/verify` [`TestRFC5305PrefixAboveMaxPathMetricNotConsidered`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/rfc5305_max_metric_order_test.go#L80) |
| `RFC5305-4.1-1` | If a prefix is advertised from a higher level to a lower level (e.g., level 2 to level 1), the bit MUST be set to 1, indicating that the prefix has traveled down the hierarchy. Prefixes that have the up/down bit set to 1 may only be advertised down the hierarchy, i.e., to lower levels. These semantics apply even if IS-IS is extended in the future to have additional levels. By ensuring that prefixes follow only the IS-IS hierarchy, we have ensured that the information does not loop, thereby ensuring that there are no persistent forwarding loops. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestISISEngineLeakOrigination`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/lsdb_wiring_test.go#L258). **positive:** `unit/verify` [`TestISISLeakOriginationL1L2`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/leak_test.go#L69). **negative:** `unit/verify` [`TestISISEngineLeakOrigination`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/lsdb_wiring_test.go#L270). **negative:** `unit/verify` [`TestISISLeakOriginationL1L2`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/leak_test.go#L72). **negative:** `unit/verify` [`TestISISRedistConsumerConnected`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/redistribute/rfc5305_consumer_test.go#L169) |
| `RFC5305-4.1-3` | If a prefix is advertised from one area to another at the same level, then the up/down bit SHALL be set to 1. (§4.1) | SHALL | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a ze IS-IS instance belongs to one level 1 area, and LeakPrefixes (internal/plugins/isis/spf/leak.go) moves prefixes only between levels, so ze advertises no prefix from one area to another at the same level and the rule holds by construction, but no test is tagged to this row |
| `RFC5305-3.7-1` | If a link is advertised without this sub-TLV, traffic engineering SPF calculations MUST use the normal default metric of this link, which is advertised in the fixed part of the extended IS reachability TLV. (§3.7) | MUST | 3.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements no traffic engineering SPF: the RSVP-TE plugin follows configured explicit routes (parseERO in internal/plugins/rsvpte/register.go, resolveExplicitPath in routing.go, selectBypass in frr.go) and IS-IS computes normal SPF only (internal/plugins/isis/spf/spf.go), so no TE SPF uses this fallback metric; TE path computation is not implemented and no owner decision declines it (the earlier “owner decision” text had no primary source), so the row is a gap |
| `RFC5305-4.1-2` | The up/down bit SHALL be set to 0 when a prefix is first injected into IS-IS (Section 4.1) | SHALL | 4.1 | **positive:** `unit/verify` [`TestRFC5305FirstInjectionClearsUpDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/redistribute/rfc5305_inject_test.go#L15). **negative:** `unit/verify` [`TestRFC5305ConnectedInjectionClearsUpDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/redistribute/rfc5305_inject_test.go#L37) |
| `RFC5305-4.2-1` | If there are no sub-TLVs associated with a prefix, the bit indicating the presence of sub-TLVs SHALL be set to 0 (Section 4.2) | SHALL | 4.2 | **positive:** `unit/verify` [`TestRFC5305NoSubTLVsClearsPresenceBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_ipv4_presence_test.go#L24). **negative:** `unit/verify` [`TestRFC5305SubTLVsSetPresenceBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_ipv4_presence_test.go#L39) |
| `RFC5305-3.2-1` | Implementations MUST NOT inject a /32 prefix for the interface address into their routing or forwarding table because this can lead to forwarding loops when interacting with systems that do not support this sub-TLV. (§3.2) | MUST NOT | 3.2 | **positive:** `unit/verify` [`TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L83). **negative:** `unit/verify` [`TestRFC5305TEAddressesInjectNoHostRoute`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L105) |
| `RFC5305-3.2-2` | If a router implements traffic engineering, it MUST include this sub- TLV. (§3.2) | MUST | 3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements traffic engineering: its RSVP-TE plugin (internal/plugins/rsvpte) signals TE LSPs, yet its IS-IS originates TLV 22 with no TE sub-TLV (the encoder in internal/plugins/isis/lsdb/encode.go writes a zero sub-TLV length), so the condition holds for ze and the sub-TLV is not sent |
| `RFC5305-3.3-1` | Implementations MUST NOT inject a /32 prefix for the neighbor address into their routing or forwarding table because this can lead to forwarding loops when interacting with systems that do not support this sub-TLV. (§3.3) | MUST NOT | 3.3 | **positive:** `unit/verify` [`TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L84). **negative:** `unit/verify` [`TestRFC5305TEAddressesInjectNoHostRoute`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L106) |
| `RFC5305-3.3-2` | If a router implements traffic engineering, it MUST include this sub- TLV on point-to-point adjacencies. (§3.3) | MUST | 3.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements traffic engineering: its RSVP-TE plugin (internal/plugins/rsvpte) signals TE LSPs, yet its IS-IS originates TLV 22 with no TE sub-TLV (the encoder in internal/plugins/isis/lsdb/encode.go writes a zero sub-TLV length), so the condition holds for ze and the sub-TLV is not sent on point-to-point adjacencies |
| `RFC5305-4.3-4` | Implementations MUST NOT inject a /32 prefix for the router ID into their forwarding table because this can lead to forwarding loops when interacting with systems that do not support this TLV. (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L85). **negative:** `unit/verify` [`TestRFC5305TEAddressesInjectNoHostRoute`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L107) |
| `RFC5305-3.4-1` | This sub-TLV is optional. This sub-TLV SHOULD appear once at most in each extended IS reachability TLV. (§3.4) | SHOULD | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5305-3.5-1` | This sub-TLV is optional. This sub-TLV SHOULD appear once at most in each extended IS reachability TLV. (§3.5) | SHOULD | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC5305-3.6-2` | This sub-TLV is optional. This sub-TLV SHOULD appear once at most in each extended IS reachability TLV. (§3.6) | SHOULD | 3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC5305-3.7-2` | This sub-TLV is optional. This sub-TLV SHOULD appear once at most in each extended IS reachability TLV. (§3.7) | SHOULD | 3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC5305-4.3-1` | If a router implements traffic engineering, it MUST include this TLV in its LSP. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements traffic engineering: its RSVP-TE plugin (internal/plugins/rsvpte) signals TE LSPs, yet its IS-IS LSP carries no TLV 134, which is absent from the TLV type set in internal/plugins/isis/packet/tlv.go, so the condition holds for ze and the TLV is not sent |
| `RFC5305-2-1` | Unknown sub-TLVs are to be ignored and skipped upon receipt. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestISISTLV22RoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_core_test.go#L185). **positive:** `unit/verify` [`TestISISTLVIPv4RoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_ipv4_test.go#L81). **negative:** `unit/verify` [`TestISISTLV22Truncated`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_core_test.go#L230) |
| `RFC5305-3.1-1` | This sub-TLV is OPTIONAL. This sub-TLV SHOULD appear once at most in each extended IS reachability TLV. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC5305-4.3-2` | This TLV SHOULD not be included more than once in an LSP. (§4.3) | SHOULD NOT | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC5305-3.6-1` | For stability reasons, rapid changes in the values in this sub-TLV SHOULD NOT cause rapid generation of LSPs. (§3.6) | SHOULD NOT | 3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC5305-4.3-3` | If a router advertises the Traffic Engineering router ID TLV in its LSP, and if it advertises prefixes via the Border Gateway Protocol (BGP) with the BGP next hop attribute set to the BGP router ID, the Traffic Engineering router ID SHOULD be the same as the BGP router ID. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC5305-4.1-3`](#rfc5305-4.1-3) If a prefix is advertised from one area to another at the same level, then the up/down bit SHALL be set to 1. (§4.1) | {gap}, no test | a ze IS-IS instance belongs to one level 1 area, and LeakPrefixes (internal/plugins/isis/spf/leak.go) moves prefixes only between levels, so ze advertises no prefix from one area to another at the same level and the rule holds by construction, but no test is tagged to this row |
| [`RFC5305-3.7-1`](#rfc5305-3.7-1) If a link is advertised without this sub-TLV, traffic engineering SPF calculations MUST use the normal default metric of this link, which is advertised in the fixed part of the extended IS reachability TLV. (§3.7) | {gap}, no test | ze implements no traffic engineering SPF: the RSVP-TE plugin follows configured explicit routes (parseERO in internal/plugins/rsvpte/register.go, resolveExplicitPath in routing.go, selectBypass in frr.go) and IS-IS computes normal SPF only (internal/plugins/isis/spf/spf.go), so no TE SPF uses this fallback metric; TE path computation is not implemented and no owner decision declines it (the earlier “owner decision” text had no primary source), so the row is a gap |
| [`RFC5305-3.2-2`](#rfc5305-3.2-2) If a router implements traffic engineering, it MUST include this sub- TLV. (§3.2) | {gap}, no test | ze implements traffic engineering: its RSVP-TE plugin (internal/plugins/rsvpte) signals TE LSPs, yet its IS-IS originates TLV 22 with no TE sub-TLV (the encoder in internal/plugins/isis/lsdb/encode.go writes a zero sub-TLV length), so the condition holds for ze and the sub-TLV is not sent |
| [`RFC5305-3.3-2`](#rfc5305-3.3-2) If a router implements traffic engineering, it MUST include this sub- TLV on point-to-point adjacencies. (§3.3) | {gap}, no test | ze implements traffic engineering: its RSVP-TE plugin (internal/plugins/rsvpte) signals TE LSPs, yet its IS-IS originates TLV 22 with no TE sub-TLV (the encoder in internal/plugins/isis/lsdb/encode.go writes a zero sub-TLV length), so the condition holds for ze and the sub-TLV is not sent on point-to-point adjacencies |
| [`RFC5305-4.3-1`](#rfc5305-4.3-1) If a router implements traffic engineering, it MUST include this TLV in its LSP. (§4.3) | {gap}, no test | ze implements traffic engineering: its RSVP-TE plugin (internal/plugins/rsvpte) signals TE LSPs, yet its IS-IS LSP carries no TLV 134, which is absent from the TLV type set in internal/plugins/isis/packet/tlv.go, so the condition holds for ze and the TLV is not sent |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5305-3-1`](#rfc5305-3-1)

If a link is advertised with the maximum link metric (2^24 - 1), this link MUST NOT be considered during the normal SPF computation. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden behaviour: a link advertised at 2^24-1 being walked by normal SPF. TestISISSPFMaxLinkMetricExcluded builds A-B at 16777215 and t.Errorf fires if B or C appears in the SPF result; the positive half proves 16777214 is still relaxed (B at 16777214, C at 16777224).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestISISSPFMaxLinkMetricExcluded`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L316) | unit/verify | mutant, verified |
| positive | [`TestISISSPFMaxLinkMetricExcluded`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L315) | unit/verify | not verified |

### [`RFC5305-4-1`](#rfc5305-4-1)

If a prefix is advertised with a metric larger then MAX_PATH_METRIC (0xFE000000, see paragraph 3.0), this prefix MUST NOT be considered during the normal SPF computation. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. §4 excludes a prefix 'advertised with a metric larger then MAX_PATH_METRIC'. spf TestRFC5305PrefixAboveMaxPathMetricNotConsidered drives BuildRoutes: node 3 (distance 10) advertises 10.9.0.0/24 at 50 (positive, installed at 60 via node 3 alone); node 2 (distance 10) advertises the same prefix at 0xFE000001 and 10.8.0.0/24 only at 0xFFFFFFFF (negative, strictly larger than MAX_PATH_METRIC): one next hop at 60 and the lone prefix absent. The path ceiling in route.go (total >= MaxPathMetric after clampMetric) is the guard; recorded +/- on BuildRoutes. Closure rejudge 2026-10-02: TestISISMetricWidth's positive claim was narrowed to what its body asserts (node B at edge 10 stays in the Compute result while its over-ceiling prefix drops; 'installable' dropped) and re-recorded on spf.go::Compute; its negative (prefix at exactly MAX_PATH_METRIC absent from BuildRoutes) keeps its record on BuildRoutes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5305PrefixAboveMaxPathMetricNotConsidered`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/rfc5305_max_metric_order_test.go#L80) | unit/verify | revert, verified |
| negative | [`TestISISMetricWidth`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L298) | unit/verify | revert, verified |
| positive | [`TestRFC5305PrefixAboveMaxPathMetricNotConsidered`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/rfc5305_max_metric_order_test.go#L78) | unit/verify | revert, verified |
| positive | [`TestISISMetricWidth`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/spf_test.go#L293) | unit/verify | revert, verified |

### [`RFC5305-4.1-1`](#rfc5305-4.1-1)

If a prefix is advertised from a higher level to a lower level (e.g., level 2 to level 1), the bit MUST be set to 1, indicating that the prefix has traveled down the hierarchy. Prefixes that have the up/down bit set to 1 may only be advertised down the hierarchy, i.e., to lower levels. These semantics apply even if IS-IS is extended in the future to have additional levels. By ensuring that prefixes follow only the IS-IS hierarchy, we have ensured that the information does not loop, thereby ensuring that there are no persistent forwarding loops. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30: TestISISEngineLeakOrigination and spf TestISISLeakOriginationL1L2 gained only RFC2966-2-4 tag comments; bodies byte-identical. Clause 1: l2Derived enters L2 with UpDown false and hasLeak(IntoL1, l2Derived, true) is required; the engine L1 LSP decodes it with the bit set. Clause 2: alreadyDown (UpDown true in L1) must be absent from IntoL2, isolated by l1Only from the same node leaking up. Recorded red on spf/leak.go leakInto.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestISISEngineLeakOrigination`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/lsdb_wiring_test.go#L270) | unit/verify | revert, verified |
| negative | [`TestISISRedistConsumerConnected`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/redistribute/rfc5305_consumer_test.go#L169) | unit/verify | revert, verified |
| negative | [`TestISISLeakOriginationL1L2`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/leak_test.go#L72) | unit/verify | revert, verified |
| positive | [`TestISISEngineLeakOrigination`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/lsdb_wiring_test.go#L258) | unit/verify | revert, verified |
| positive | [`TestISISLeakOriginationL1L2`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/spf/leak_test.go#L69) | unit/verify | revert, verified |

### [`RFC5305-4.1-3`](#rfc5305-4.1-3)

If a prefix is advertised from one area to another at the same level, then the up/down bit SHALL be set to 1. (§4.1)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-10-30 (independent judge) after the row's annotation moved from {not-applicable} to {gap}. RFC 5305 Section 4.1 reads 'If a prefix is advertised from one area to another at the same level, then the up/down bit SHALL be set to 1.' The condition is an advertisement path Ze does not build, which is an absence in Ze rather than a role Ze never fills, so it is no not-applicable exclusion, and no test shows the path cannot arise. internal/plugins/isis/spf/leak.go::LeakPrefixes leaks only between levels, building the Level 1 set from the Level 2 result and the Level 2 set from the Level 1 result, and a Ze IS-IS instance belongs to one Level 1 area, so no same-level inter-area advertisement reaches TLV 135 and the bit is never owed today. The rule holds by construction, but no code path sets the bit for that case and no test is tagged to the row, so the requirement stays unmet.

No test carries RFC5305-4.1-3, so there is no linked test.

### [`RFC5305-3.7-1`](#rfc5305-3.7-1)

If a link is advertised without this sub-TLV, traffic engineering SPF calculations MUST use the normal default metric of this link, which is advertised in the fixed part of the extended IS reachability TLV. (§3.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5305-3.7-1, so there is no linked test.

### [`RFC5305-4.1-2`](#rfc5305-4.1-2)

The up/down bit SHALL be set to 0 when a prefix is first injected into IS-IS (Section 4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5305ConnectedInjectionClearsUpDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/redistribute/rfc5305_inject_test.go#L37) | unit/verify | revert, verified |
| positive | [`TestRFC5305FirstInjectionClearsUpDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/redistribute/rfc5305_inject_test.go#L15) | unit/verify | revert, verified |

### [`RFC5305-4.2-1`](#rfc5305-4.2-1)

If there are no sub-TLVs associated with a prefix, the bit indicating the presence of sub-TLVs SHALL be set to 0 (Section 4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5305SubTLVsSetPresenceBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_ipv4_presence_test.go#L39) | unit/verify | revert, verified |
| positive | [`TestRFC5305NoSubTLVsClearsPresenceBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_ipv4_presence_test.go#L24) | unit/verify | revert, verified |

### [`RFC5305-3.2-1`](#rfc5305-3.2-1)

Implementations MUST NOT inject a /32 prefix for the interface address into their routing or forwarding table because this can lead to forwarding loops when interacting with systems that do not support this sub-TLV. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-09-30 under OWNER RULING 2 (a receive-side ban: the positive is Ze processing the LSP that carries the address, the negative is Ze's handling of the address it knows: no /32). Setup: a peer L1 LSP with TLV 22 to the root carrying sub-TLV 6 (203.0.113.1), sub-TLV 8, TLV 134 and a TLV 128 prefix goes through packet.DecodePDU and lsdb.Receive, SPF runs into a real Loc-RIB. Positive TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes: 198.51.100.0/24 installed via the neighbor and Loc-RIB Len == 1 (a /32 for the interface address would make it 2). Negative TestRFC5305TEAddressesInjectNoHostRoute: the BGP-LS builder decodes 203.0.113.1 as a link local address (so Ze holds the address the ban names), yet no 203.0.113.1/32 is in the Loc-RIB and no BGP-LS Prefix NLRI contains it. LIMIT, stated honestly: no Ze code path injects a /32 from sub-TLV 6 (spf/graph.go drops sub-TLVs), so no break of existing code can make the ban assertions red; the negative's observed red (linkAttribute disabled) comes from its decode precondition, and the positive's (BuildRoutes disabled) from the missing reachability route. The ban assertions are load-bearing only against future code that adds an injection. Accepted as enforced under R1(b): the input is forced to the exact trigger of the ban and the output complies.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5305TEAddressesInjectNoHostRoute`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L105) | unit/verify | revert, verified |
| positive | [`TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L83) | unit/verify | revert, verified |

### [`RFC5305-3.2-2`](#rfc5305-3.2-2)

If a router implements traffic engineering, it MUST include this sub- TLV. (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5305-3.2-2, so there is no linked test.

### [`RFC5305-3.3-1`](#rfc5305-3.3-1)

Implementations MUST NOT inject a /32 prefix for the neighbor address into their routing or forwarding table because this can lead to forwarding loops when interacting with systems that do not support this sub-TLV. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-09-30 under OWNER RULING 2, same setup as RFC5305-3.2-1. Positive TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes: with sub-TLV 8 (IPv4 neighbor address 203.0.113.2) on the received adjacency the Loc-RIB holds exactly 198.51.100.0/24 via the neighbor (Len == 1). Negative TestRFC5305TEAddressesInjectNoHostRoute: the BGP-LS builder decodes 203.0.113.2 as a link remote address, yet no 203.0.113.2/32 is in the Loc-RIB and no BGP-LS Prefix NLRI contains it. LIMIT: no Ze code path injects a /32 from sub-TLV 8, so no break of existing code reddens the ban assertions; the negative's observed red (linkAttribute disabled) comes from the decode precondition. Enforced under R1(b): input forced to the ban's trigger, output complies.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5305TEAddressesInjectNoHostRoute`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L106) | unit/verify | revert, verified |
| positive | [`TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L84) | unit/verify | revert, verified |

### [`RFC5305-3.3-2`](#rfc5305-3.3-2)

If a router implements traffic engineering, it MUST include this sub- TLV on point-to-point adjacencies. (§3.3)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-10-30 (independent judge) after the row's annotation moved from {not-applicable} to {gap}. RFC 5305 Section 3.3 reads 'If a router implements traffic engineering, it MUST include this sub-TLV on point-to-point adjacencies.' The earlier verdict read the condition as 'implements IS-IS TE', but the sentence's condition is traffic engineering, and Ze implements it: the RSVP-TE plugin (internal/plugins/rsvpte) signals TE LSPs with per-interface bandwidth admission (admissionController in internal/plugins/rsvpte/admission.go). The condition therefore holds for Ze and the obligation binds. Ze's IS-IS sends no sub-TLV 8: internal/plugins/isis/lsdb/encode.go::extISReachEntryBytes writes a zero sub-TLV length on every TLV 22 entry, point-to-point adjacencies included, so no neighbor IP address sub-TLV is ever originated. The old note's appeal to a later extraction exclusion and to an unsourced 'owner decision' is withdrawn; no owner decision declines IS-IS TE advertisement. No test is tagged to the row.

No test carries RFC5305-3.3-2, so there is no linked test.

### [`RFC5305-4.3-4`](#rfc5305-4.3-4)

Implementations MUST NOT inject a /32 prefix for the router ID into their forwarding table because this can lead to forwarding loops when interacting with systems that do not support this TLV. (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-09-30 under OWNER RULING 2, same setup as RFC5305-3.2-1. Positive TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes: with a TLV 134 router ID (203.0.113.9) in the received LSP the Loc-RIB holds exactly 198.51.100.0/24 (Len == 1). Negative TestRFC5305TEAddressesInjectNoHostRoute: bgplsBuilder.lsp exports 203.0.113.9 as node attribute 1028, yet no 203.0.113.9/32 is in the Loc-RIB (Ze's forwarding feed) and no BGP-LS Prefix NLRI contains it. LIMIT: no Ze code path injects a /32 from TLV 134, so no break of existing code reddens the ban assertions; the negative's observed red (bgplsBuilder.lsp disabled) comes from the export precondition. Enforced under R1(b): input forced to the ban's trigger, output complies.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5305TEAddressesInjectNoHostRoute`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L107) | unit/verify | revert, verified |
| positive | [`TestRFC5305TEAddressesLeaveOnlyReachabilityRoutes`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/rfc5305_no_host_route_test.go#L85) | unit/verify | revert, verified |

### [`RFC5305-4.3-1`](#rfc5305-4.3-1)

If a router implements traffic engineering, it MUST include this TLV in its LSP. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5305-4.3-1, so there is no linked test.

### [`RFC5305-2-1`](#rfc5305-2-1)

Unknown sub-TLVs are to be ignored and skipped upon receipt. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The extended IS reachability wire fixture now substitutes unknown type 250 for the first sub-TLV, keeping its length and the next entry intact. Parsing must still yield the following neighbor and metric. The original round trip, malformed-length rejection and IPv4 reachability cases remain. Rejecting the enclosing TLV or losing synchronization on the unknown field contradicts RFC 5305 section 2.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestISISTLV22Truncated`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_core_test.go#L230) | unit/verify | not verified |
| positive | [`TestISISTLV22RoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_core_test.go#L185) | unit/verify | mutant, verified |
| positive | [`TestISISTLVIPv4RoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/isis/packet/rfc5305_tlv_ipv4_test.go#L81) | unit/verify | not verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-30 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc5305.txt |
| Source fingerprint | 1bb1a875678e75b2 |
| Record | standards/rfc/extraction/rfc5305.json |
| Mapped sentences | 13 |
| Declined as scope | 2 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 2 | reviewed | not stated |
| `3.1` | not stated | 0 | reviewed | not stated |
| `3.2` | not stated | 2 | reviewed | not stated |
| `3.3` | not stated | 2 | reviewed | not stated |
| `3.4` | not stated | 0 | reviewed | not stated |
| `3.5` | not stated | 0 | reviewed | not stated |
| `3.6` | not stated | 0 | reviewed | not stated |
| `3.7` | not stated | 2 | reviewed | not stated |
| `4` | not stated | 1 | reviewed | not stated |
| `4.1` | not stated | 3 | reviewed | not stated |
| `4.2` | not stated | 1 | reviewed | not stated |
| `4.3` | not stated | 2 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 0 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `5.2.1` | not stated | 0 | reviewed | not stated |
| `5.2.2` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 0 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `3:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on a traffic engineering SPF implementation, a feature Ze does not provide. RFC 5305 Section 3: 'To preclude overflow within a traffic engineering Shortest Path First (SPF) implementation, all metrics greater than or equal to MAX_PATH_METRIC SHALL be considered to have a metric of MAX_PATH_METRIC.' Section 3.7 repeats it for the TE Default metric sub-TLV. Ze runs no TE SPF: owner decision 2026-09-21 'Keep configured routes' for TE path computation (the same scope decision RFC5305-3.7-1 records), so RSVP-TE paths come from configured EROs, native next-hop lookups and configured bypasses (internal/plugins/rsvpte parseERO, resolveExplicitPath, selectBypass), and Ze decodes no TE metric sub-TLV. Ze's normal SPF saturates path sums at MAX_PATH_METRIC anyway (spf.go clampMetric), which RFC 5308 Section 5 obliges and RFC5308-5-2 carries. This is a SCOPE DECISION: TE SPF is an implementation gap, not a conformance gap. | To preclude overflow within a traffic engineering Shortest Path First (SPF) implementation, all metrics greater than or equal to MAX_PATH_METRIC SHALL be considered to have a metric of MAX_PATH_METRIC. |
| `3.7:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Conditional on a traffic engineering SPF implementation, a feature Ze does not provide. RFC 5305 Section 3: 'To preclude overflow within a traffic engineering Shortest Path First (SPF) implementation, all metrics greater than or equal to MAX_PATH_METRIC SHALL be considered to have a metric of MAX_PATH_METRIC.' Section 3.7 repeats it for the TE Default metric sub-TLV. Ze runs no TE SPF: owner decision 2026-09-21 'Keep configured routes' for TE path computation (the same scope decision RFC5305-3.7-1 records), so RSVP-TE paths come from configured EROs, native next-hop lookups and configured bypasses (internal/plugins/rsvpte parseERO, resolveExplicitPath, selectBypass), and Ze decodes no TE metric sub-TLV. Ze's normal SPF saturates path sums at MAX_PATH_METRIC anyway (spf.go clampMetric), which RFC 5308 Section 5 obliges and RFC5308-5-2 carries. This is a SCOPE DECISION: TE SPF is an implementation gap, not a conformance gap. | To preclude overflow within a traffic engineering SPF implementation, all metrics greater than or equal to MAX_PATH_METRIC SHALL be considered to have a metric of MAX_PATH_METRIC. |

## Superseded

No document obsoletes RFC 5305, so its obligations are stated where they were written.
