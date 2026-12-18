# RFC 7999 - BLACKHOLE Community

BLACKHOLE community. Every requirement listed for RFC 7999, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 4 | of 4 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 4 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 4 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 4 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 4 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 20 | 20 of 39 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 4 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 4 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 4 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified: it is OS verified once a tagged test checks that layer's behavior on the state Ze installs, with a recorded break, and an OS testing gap until then |
| Optional feature declined | 0 | of 4 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 4 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 4 | of 16 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 4 mandatory requirements: they add up to 4. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | BLACKHOLE community |
| Automatic checks | Included |
| Requirements | 16 |
| Mandatory requirements (MUST level) | 4 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 39 |
| Tests linked to requirements | 39 |
| Recorded audit verdicts | 7 |
| Fault test records | 20 |
| Summary | `standards/rfc/short/rfc7999.md` |
| Requirement table | `standards/rfc/requirements/rfc7999.md` |
| RFC text | `standards/rfc/full/rfc7999.txt` |

## Automatic checks

Included in automatic checks: BLACKHOLE Community (65535:666, 0xFFFF029A): four MUST-level requirements, every one of them proven in both polarities. RFC7999-3.3-1 and RFC7999-3.3-2 are the two bullet conditions of the single MUST sentence of section 3.3. Each carries unit evidence over the RIB honoring path (internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go) and interop evidence at nightly tier. That interop scenario, test/interop/scenarios/bgp-rfc7999-blackhole-frr, reads `ip route show` inside the ze container, so its assertion is a Linux FIB discard route rather than a Ze table. Its three outcomes differ in configuration alone. FRR announces a covered prefix on an agreed session and the kernel holds `blackhole 10.100.0.1`. FRR announces an uncovered prefix on the same session and the kernel forwards it, which is the 3.3-1 negative. BIRD announces a covered prefix on a session that agreed NO community and the kernel forwards it, which is the 3.3-2 negative: the authorization IS present on that peer, so the negative isolates the session agreement instead of an absent config block. RFC7999-3.3-4 is the operator obligation that origin validation must not block a legitimate blackhole, proven over the RPKI decision path (internal/component/bgp/plugins/rpki/rfc7999_blackhole_decision_test.go). RFC7999-3.1-2 binds the SEND side and carried a {not-applicable} annotation until 2026-08-13, on the reading that the obligation binds "the two networks" and no daemon can verify an out-of-band agreement. The owner replaced that reading the same day: configuring the community on a peer IS Ze's half of the agreement, so the obligation has a machine-checkable predicate after all and the annotation is withdrawn. Ze originates BLACKHOLE-tagged announcements through send bgp <selector> blackhole and through send bgp <selector> unicast community 65535:666, and both now narrow the fan-out to the sessions that named the community (agreedSelector, internal/component/bgp/plugins/cmd/announce/blackhole_agreement.go). A peer that agreed is announced to; a peer that did not is left out entirely rather than being sent the prefix untagged, because an ordinary announcement of a host route under attack attracts the traffic the operator asked to have discarded. Both polarities are proven at unit tier over the command handler. The other 12 rows are 6 SHOULD, 1 SHOULD NOT, 1 RECOMMENDED and 4 MAY. The section-by-section walk is recorded in standards/rfc/extraction/rfc7999.json at register prose, with 1 of 4 sites excluded. Enrolled 2026-08-13.

## Published support status

**Area:** BLACKHOLE community

**Test verification:** 4 of 4 MUST proven

**Evidence:** interop 2, unit 2

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 4 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 0 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **4** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (4):** [`RFC7999-3.1-2`](#rfc7999-3.1-2), [`RFC7999-3.3-1`](#rfc7999-3.3-1), [`RFC7999-3.3-2`](#rfc7999-3.3-2), [`RFC7999-3.3-4`](#rfc7999-3.3-4)

## Figures

- **MUST bar**: Ze verified 4
- **Overview bar**: Ze MUST verified 4, SHOULD verified 3, Not assessed 9

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 4 |
| MUST rows kept (the MUST bar) | 4 |
| Ze verified | 4 |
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
| SHOULD / MAY rows | 12 |
| SHOULD verified | 3 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 9 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. Behavior provided by the operating system or a library is OS verified when a test checks it using the settings Ze installs and has also been shown to detect a deliberate fault; until then, it is an OS testing gap. Tests awaiting verification counts requirements a tagged test covers that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7999.json](../../../data/rfc/rfc7999.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7999-3.1-2` | In a bilateral peering relationship, use of the BLACKHOLE community MUST be agreed upon by the two networks before advertising it. (§3.1) | MUST | 3.1 - IP Prefix Announcements with BLACKHOLE Community Attached | **positive:** `unit/verify` [`TestAnnounceBlackholeReachesAMemberOfADynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L302). **positive:** `unit/verify` [`TestAnnounceBlackholeReachesAnAgreedPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L102). **positive:** `unit/verify` [`TestAnnounceUnicastWithBlackholeCommunityMeetsTheSameGate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L159). **positive:** `unit/verify` [`TestAnnounceUnicastWithBlackholeCommunityNarrowsToAgreedPeers`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L174). **positive:** `unit/verify` [`TestRFC7999ReadvertiseWithheldWithoutAgreement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_readvertise_test.go#L59). **negative:** `unit/verify` [`TestAnnounceBlackholeIsWithheldFromAPeerThatDidNotAgree`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L116). **negative:** `unit/verify` [`TestAnnounceBlackholeIsWithheldFromASessionOutsideTheGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L330). **negative:** `unit/verify` [`TestRFC7999ReadvertiseReachesAgreedAndExemptDestinations`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_readvertise_test.go#L78) |
| `RFC7999-3.3-1` | BGP speakers in a bilateral peering relationship using the BLACKHOLE community MUST only accept and honor BGP announcements carrying the BLACKHOLE community under the two following conditions: o The announced prefix is covered by an equal or shorter prefix that the neighboring network is authorized to advertise. (§3.3) | MUST | 3.3 - Accepting Blackholed IP Prefixes | **positive:** `unit/verify` [`TestBlackholeGroupIdentityArrivesOnAStructuredEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_dynamic_test.go#L30). **positive:** `unit/verify` [`TestBlackholeRouteTypeStampedOnBestPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L105). **positive:** `unit/verify` [`TestBlackholeRuleForDynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L327). **positive:** `unit/verify` [`TestRFC7999BlackholeHonoredOnAnEqualAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_equal_cover_test.go#L23). **negative:** `unit/verify` [`TestBlackholeNotStampedOutsideAuthorization`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L187). **negative:** `unit/verify` [`TestRFC7999BlackholeRefusedUnderALongerAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_equal_cover_test.go#L50). **positive:** `interop/nightly` [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L845). **negative:** `interop/nightly` [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L846) |
| `RFC7999-3.3-2` | BGP speakers in a bilateral peering relationship using the BLACKHOLE community MUST only accept and honor BGP announcements carrying the BLACKHOLE community under the two following conditions: o The announced prefix is covered by an equal or shorter prefix that the neighboring network is authorized to advertise. o The receiving party agreed to honor the BLACKHOLE community on the particular BGP session. (§3.3) | MUST | 3.3 - Accepting Blackholed IP Prefixes | **positive:** `unit/verify` [`TestBlackholeGroupIdentityArrivesOnAStructuredEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_dynamic_test.go#L33). **positive:** `unit/verify` [`TestBlackholeRouteTypeStampedOnBestPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L108). **positive:** `unit/verify` [`TestBlackholeRuleForDynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L330). **positive:** `unit/verify` [`TestRFC7999BlackholeHonoredForTheEqualAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_cover_test.go#L13). **negative:** `unit/verify` [`TestBlackholeNotStampedWhenNoCommunityAgreedButAuthorizationExists`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L159). **negative:** `unit/verify` [`TestBlackholeRuleForDynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L360). **negative:** `unit/verify` [`TestRFC7999BlackholeNotHonoredOutsideTheAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_cover_test.go#L37). **positive:** `interop/nightly` [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L847). **negative:** `interop/nightly` [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L848) |
| `RFC7999-3.3-4` | An operator MUST ensure that origin validation techniques (such as the one described in [RFC6811]) do not inadvertently block legitimate announcements carrying the BLACKHOLE community. (§3.3) | MUST | 3.3 - Accepting Blackholed IP Prefixes | **positive:** `unit/verify` [`TestBlackholeSurvivesLengthOnlyInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc7999_blackhole_decision_test.go#L60). **negative:** `unit/verify` [`TestBlackholeDoesNotSurviveAWrongOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc7999_blackhole_decision_test.go#L80) |
| `RFC7999-3.1-3` | The community SHOULD be ignored, if it is received by a network that it not using it. (§3.1) | SHOULD | 3.1 - IP Prefix Announcements with BLACKHOLE Community Attached | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-3.1-5` | When a network is under DDoS duress, it MAY announce an IP prefix covering the victim's IP address(es) for the purpose of signaling to neighboring networks that any traffic destined for these IP address(es) should be discarded. In such a scenario, the network operator SHOULD attach the BLACKHOLE community. (§3.1) | SHOULD | 3.1 - IP Prefix Announcements with BLACKHOLE Community Attached | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-3.2-1` | A BGP speaker receiving an announcement tagged with the BLACKHOLE community SHOULD add the NO_ADVERTISE or NO_EXPORT community as defined in [RFC1997], or a similar community, to prevent propagation of the prefix outside the local AS. (§3.2) | SHOULD | 3.2 - Local Scope of Blackholes | **positive:** `unit/verify` [`TestRFC7999BlackholeFieldHasReader`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_guard_test.go#L42). **positive:** `unit/verify` [`TestRFC7999ReceivedBlackholeRouteGainsThePropagationCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L25). **negative:** `unit/verify` [`TestRFC7999RouteWithoutBlackholeGainsNoPropagationCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L46). **positive:** `functional/verify` [`community-blackhole-noexport-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/community-blackhole-noexport-forked.ci#L10). **positive:** `functional/verify` [`community-blackhole-noexport.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/community-blackhole-noexport.ci#L6) |
| `RFC7999-3.2-2` | The community to prevent propagation SHOULD be chosen according to the operator's routing policy. (§3.2) | SHOULD | 3.2 - Local Scope of Blackholes | **positive:** `unit/verify` [`TestBlackholeGuardNoAdvertise`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_guard_test.go#L63). **positive:** `unit/verify` [`TestRFC7999PropagationCommunityFollowsTheOperatorLeaf`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L64). **negative:** `unit/verify` [`TestRFC7999PropagationCommunityIsNeverForced`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L84) |
| `RFC7999-3.3-3` | In topologies with a route server or other multilateral peering relationships, BGP speakers SHOULD accept and honor BGP announcements under the same conditions. (§3.3) | SHOULD | 3.3 - Accepting Blackholed IP Prefixes | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-4-1` | Without an explicit configuration directive set by the operator, network elements SHOULD NOT discard traffic destined towards IP prefixes that are tagged with the BLACKHOLE community. (§4) | SHOULD NOT | 4 - Vendor Implementation Recommendations | **positive:** `unit/verify` [`TestBlackholeCommunityLeavesNextHopAloneWithoutAgreement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/policychain/rfc7999_statement_match_test.go#L82). **positive:** `unit/verify` [`TestBlackholeNotStampedWhenNoCommunityAgreedButAuthorizationExists`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L162). **positive:** `unit/verify` [`TestBlackholeNotStampedWithoutAgreement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L136). **negative:** `unit/verify` [`TestBlackholeCommunityRewritesNextHopWhenAgreed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/policychain/rfc7999_statement_match_test.go#L20) |
| `RFC7999-6-1` | In order to further limit the impact of unauthorized BGP announcements carrying the BLACKHOLE community, the receiving BGP speaker SHOULD verify by applying strict filtering (see Section 6.2.1.1.2 of [RFC7454]) that the peer announcing the prefix is authorized to do so. (§6) | SHOULD | 6 - Security Considerations | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-6-2` | It is RECOMMENDED that operators use best common practices to protect their BGP sessions, such as the ones in [RFC7454]. (§6) | RECOMMENDED | 6 - Security Considerations | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-3.1-1` | This community MAY be used in all bilateral and multilateral BGP deployment scenarios. (§3.1) | MAY | 3.1 - IP Prefix Announcements with BLACKHOLE Community Attached | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-3.1-4` | When a network is under DDoS duress, it MAY announce an IP prefix covering the victim's IP address(es) for the purpose of signaling to neighboring networks that any traffic destined for these IP address(es) should be discarded. (§3.1) | MAY | 3.1 - IP Prefix Announcements with BLACKHOLE Community Attached | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-3.1-6` | The BLACKHOLE community MAY also be used as one of the trigger communities in a destination-based Remote Triggered Blackhole (RTBH) [RFC5635] configuration. (§3.1) | MAY | 3.1 - IP Prefix Announcements with BLACKHOLE Community Attached | **positive:** no positive test. **negative:** no negative test |
| `RFC7999-4-2` | Vendors MAY provide a shorthand keyword in their configuration language to reference the well-known BLACKHOLE community attribute value. The suggested string to be used is "blackhole". (§4) | MAY | 4 - Vendor Implementation Recommendations | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 7999 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior.

### [`RFC7999-3.1-2`](#rfc7999-3.1-2)

In a bilateral peering relationship, use of the BLACKHOLE community MUST be agreed upon by the two networks before advertising it. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go::TestAnnounceBlackholeIsWithheldFromAPeerThatDidNotAgree, internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go::TestAnnounceBlackholeIsWithheldFromASessionOutsideTheGroup, internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go::TestAnnounceBlackholeReachesAMemberOfADynamicGroup, internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go::TestAnnounceBlackholeReachesAnAgreedPeer, internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go::TestAnnounceUnicastWithBlackholeCommunityMeetsTheSameGate, internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go::TestAnnounceUnicastWithBlackholeCommunityNarrowsToAgreedPeers, internal/component/bgp/plugins/filter_community/rfc7999_blackhole_readvertise_test.go::TestRFC7999ReadvertiseReachesAgreedAndExemptDestinations, internal/component/bgp/plugins/filter_community/rfc7999_blackhole_readvertise_test.go::TestRFC7999ReadvertiseWithheldWithoutAgreement moved. Re-judged against RFC 7999 Section 3.1 ('In a bilateral peering relationship, use of the BLACKHOLE community MUST be agreed upon by the two networks before advertising it.') after commit e861e1c4a9 changed carriesBlackhole to take *bgptypes.NLRIBatch and updated the three call sites in TestAnnounceBlackholeReachesAnAgreedPeer, TestAnnounceUnicastWithBlackholeCommunityNarrowsToAgreedPeers, and TestAnnounceBlackholeReachesAMemberOfADynamicGroup from rctr.batches[0] to &rctr.batches[0] (pure hugeParam lint fix). Read standards/rfc/full/rfc7999.txt Section 3.1, standards/rfc/short/rfc7999.md, and rfc7999_blackhole_agreement_test.go in full. All assertions, inputs, and both origination and re-advertisement polarities are unchanged and continue to prove bilateral BLACKHOLE agreement gating on send bgp blackhole, send bgp unicast ... community 65535:666, dynamic group members, and filter_community egress re-advertisement.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAnnounceBlackholeIsWithheldFromAPeerThatDidNotAgree`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L116) | unit/verify | not verified |
| negative | [`TestAnnounceBlackholeIsWithheldFromASessionOutsideTheGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L330) | unit/verify | not verified |
| negative | [`TestRFC7999ReadvertiseReachesAgreedAndExemptDestinations`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_readvertise_test.go#L78) | unit/verify | revert, verified |
| positive | [`TestAnnounceBlackholeReachesAMemberOfADynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L302) | unit/verify | not verified |
| positive | [`TestAnnounceBlackholeReachesAnAgreedPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L102) | unit/verify | not verified |
| positive | [`TestAnnounceUnicastWithBlackholeCommunityMeetsTheSameGate`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L159) | unit/verify | revert, verified |
| positive | [`TestAnnounceUnicastWithBlackholeCommunityNarrowsToAgreedPeers`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/cmd/announce/rfc7999_blackhole_agreement_test.go#L174) | unit/verify | revert, verified |
| positive | [`TestRFC7999ReadvertiseWithheldWithoutAgreement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_readvertise_test.go#L59) | unit/verify | revert, verified |

### [`RFC7999-3.3-1`](#rfc7999-3.3-1)

BGP speakers in a bilateral peering relationship using the BLACKHOLE community MUST only accept and honor BGP announcements carrying the BLACKHOLE community under the two following conditions: o The announced prefix is covered by an equal or shorter prefix that the neighboring network is authorized to advertise. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/rib/rfc7999_equal_cover_test.go::TestRFC7999BlackholeHonoredOnAnEqualAuthorizedPrefix, internal/component/bgp/plugins/rib/rfc7999_equal_cover_test.go::TestRFC7999BlackholeRefusedUnderALongerAuthorizedPrefix, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeNotStampedOutsideAuthorization, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeRouteTypeStampedOnBestPath, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeRuleForDynamicGroup moved. Independent re-judgment at HEAD against RFC 7999 Section 3.3 ('The announced prefix is covered by an equal or shorter prefix that the neighboring network is authorized to advertise.'). Verified coveredByAuthorized, blackholeRouteType, and blackholeRouteTypeForBest (rib_blackhole.go) enforce a.Bits() <= route.Bits() && a.Contains(route.Addr()) alongside session agreement and community presence. Positives assert exact routetype.Blackhole on best-path change and Loc-RIB for equal (/24), more-specific (/32), and dynamic-group sessions (TestRFC7999BlackholeHonoredOnAnEqualAuthorizedPrefix, TestBlackholeRouteTypeStampedOnBestPath, TestBlackholeRuleForDynamicGroup, TestBlackholeGroupIdentityArrivesOnAStructuredEvent) and kernel discard in checkRFC7999Blackhole. Negatives hold agreement true and assert exact routetype.Type(0) for a longer /25 authorization over a /24 announcement (TestRFC7999BlackholeRefusedUnderALongerAuthorizedPrefix), an outside prefix (TestBlackholeNotStampedOutsideAuthorization), and positive kernel forwarding in checkRFC7999Blackhole. Q1-Q4 pass.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7999BlackholeRefusedUnderALongerAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_equal_cover_test.go#L50) | unit/verify | mutant, verified |
| negative | [`TestBlackholeNotStampedOutsideAuthorization`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L187) | unit/verify | not verified |
| negative | [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L846) | interop/nightly | not verified |
| positive | [`TestRFC7999BlackholeHonoredOnAnEqualAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_equal_cover_test.go#L23) | unit/verify | mutant, verified |
| positive | [`TestBlackholeGroupIdentityArrivesOnAStructuredEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_dynamic_test.go#L30) | unit/verify | mutant, verified |
| positive | [`TestBlackholeRouteTypeStampedOnBestPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L105) | unit/verify | not verified |
| positive | [`TestBlackholeRuleForDynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L327) | unit/verify | not verified |
| positive | [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L845) | interop/nightly | not verified |

### [`RFC7999-3.3-2`](#rfc7999-3.3-2)

BGP speakers in a bilateral peering relationship using the BLACKHOLE community MUST only accept and honor BGP announcements carrying the BLACKHOLE community under the two following conditions: o The announced prefix is covered by an equal or shorter prefix that the neighboring network is authorized to advertise. o The receiving party agreed to honor the BLACKHOLE community on the particular BGP session. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_cover_test.go::TestRFC7999BlackholeHonoredForTheEqualAuthorizedPrefix, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_cover_test.go::TestRFC7999BlackholeNotHonoredOutsideTheAuthorizedPrefix, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeNotStampedWhenNoCommunityAgreedButAuthorizationExists, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeRouteTypeStampedOnBestPath, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeRuleForDynamicGroup, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeRuleForDynamicGroup#2 moved. Independent re-judgment at HEAD against RFC 7999 Section 3.3 ('The receiving party agreed to honor the BLACKHOLE community on the particular BGP session.' paired with the prefix-coverage condition of the same MUST sentence). Verified blackholeRouteType (rib_blackhole.go) returns 0 unless len(cfg.communities) > 0, coveredByAuthorized holds, and entryCarriesBlackhole matches. Positives assert exact routetype.Blackhole on both rails when agreed and covered (TestRFC7999BlackholeHonoredForTheEqualAuthorizedPrefix, TestBlackholeRouteTypeStampedOnBestPath, TestBlackholeRuleForDynamicGroup, TestBlackholeGroupIdentityArrivesOnAStructuredEvent) and kernel discard in checkRFC7999Blackhole. Negatives isolate absent agreement with covering authorization present (TestBlackholeNotStampedWhenNoCommunityAgreedButAuthorizationExists), a session outside the agreed dynamic group (TestBlackholeRuleForDynamicGroup#2), uncovered/shorter prefixes (TestRFC7999BlackholeNotHonoredOutsideTheAuthorizedPrefix), and BIRD announcing 65535:666 on a session agreed only for 65001:666 asserting kernel forwarding (checkRFC7999Blackhole). Q1-Q4 pass.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7999BlackholeNotHonoredOutsideTheAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_cover_test.go#L37) | unit/verify | mutant, verified |
| negative | [`TestBlackholeNotStampedWhenNoCommunityAgreedButAuthorizationExists`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L159) | unit/verify | mutant, verified |
| negative | [`TestBlackholeRuleForDynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L360) | unit/verify | not verified |
| negative | [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L848) | interop/nightly | not verified |
| positive | [`TestRFC7999BlackholeHonoredForTheEqualAuthorizedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_cover_test.go#L13) | unit/verify | mutant, verified |
| positive | [`TestBlackholeGroupIdentityArrivesOnAStructuredEvent`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_dynamic_test.go#L33) | unit/verify | mutant, verified |
| positive | [`TestBlackholeRouteTypeStampedOnBestPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L108) | unit/verify | mutant, verified |
| positive | [`TestBlackholeRuleForDynamicGroup`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L330) | unit/verify | not verified |
| positive | [`checkRFC7999Blackhole`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L847) | interop/nightly | not verified |

### [`RFC7999-3.3-4`](#rfc7999-3.3-4)

An operator MUST ensure that origin validation techniques (such as the one described in [RFC6811]) do not inadvertently block legitimate announcements carrying the BLACKHOLE community. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: origin validation rejecting a legitimate BLACKHOLE announcement. internal/component/bgp/plugins/rpki/blackhole_decision_test.go::TestBlackholeSurvivesLengthOnlyInvalid: a /32 Invalid only by maxLength with BLACKHOLE must be Accept (Error if not). Negative ::TestBlackholeDoesNotSurviveAWrongOrigin keeps a wrong-origin BLACKHOLE rejected, delimiting 'legitimate'. The exemption is operator opt-in (blackholeDecisionPlugin(t, true)), matching the sentence binding the operator.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBlackholeDoesNotSurviveAWrongOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc7999_blackhole_decision_test.go#L80) | unit/verify | revert, verified |
| positive | [`TestBlackholeSurvivesLengthOnlyInvalid`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc7999_blackhole_decision_test.go#L60) | unit/verify | revert, verified |

### [`RFC7999-3.2-1`](#rfc7999-3.2-1)

A BGP speaker receiving an announcement tagged with the BLACKHOLE community SHOULD add the NO_ADVERTISE or NO_EXPORT community as defined in [RFC1997], or a similar community, to prevent propagation of the prefix outside the local AS. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 7999 Section 3.2 ("A BGP speaker receiving an announcement tagged with the BLACKHOLE community SHOULD add the NO_ADVERTISE or NO_EXPORT community as defined in [RFC1997], or a similar community, to prevent propagation of the prefix outside the local AS."). Re-read standards/rfc/full/rfc7999.txt Section 3.2 and diffs since the prior verdict. test/plugin/community-blackhole-noexport.ci and community-blackhole-noexport-forked.ci changed only by migrating legacy plugin/attach config to bus { endpoint ... } (keeping process separate in the forked twin); all peer wire inputs, expect/reject assertions, and all three tagged Go unit tests in internal/component/bgp/plugins/filter_community/ are unchanged. Verdict unchanged: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7999RouteWithoutBlackholeGainsNoPropagationCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L46) | unit/verify | revert, verified |
| positive | [`TestRFC7999BlackholeFieldHasReader`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_guard_test.go#L42) | unit/verify | not verified |
| positive | [`TestRFC7999ReceivedBlackholeRouteGainsThePropagationCommunity`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L25) | unit/verify | revert, verified |
| positive | [`community-blackhole-noexport-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/community-blackhole-noexport-forked.ci#L10) | functional/verify | not verified |
| positive | [`community-blackhole-noexport.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/community-blackhole-noexport.ci#L6) | functional/verify | not verified |

### [`RFC7999-3.2-2`](#rfc7999-3.2-2)

The community to prevent propagation SHOULD be chosen according to the operator's routing policy. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive TestRFC7999PropagationCommunityFollowsTheOperatorLeaf: each leaf value puts exactly its community on a received BLACKHOLE route. Negative TestRFC7999PropagationCommunityIsNeverForced: the unchosen community is absent under each value, and leaf none or unset leaves the route unchanged, so no fixed default is forced. Revert records on blackholeGuardCommunity for both.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7999PropagationCommunityIsNeverForced`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L84) | unit/verify | revert, verified |
| positive | [`TestBlackholeGuardNoAdvertise`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_guard_test.go#L63) | unit/verify | not verified |
| positive | [`TestRFC7999PropagationCommunityFollowsTheOperatorLeaf`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc7999_blackhole_propagation_test.go#L64) | unit/verify | revert, verified |

### [`RFC7999-4-1`](#rfc7999-4-1)

Without an explicit configuration directive set by the operator, network elements SHOULD NOT discard traffic destined towards IP prefixes that are tagged with the BLACKHOLE community. (§4)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeNotStampedWhenNoCommunityAgreedButAuthorizationExists, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go::TestBlackholeNotStampedWithoutAgreement moved. Independent re-judgment against RFC 7999 Section 4 ("Without an explicit configuration directive set by the operator, network elements SHOULD NOT discard traffic destined towards IP prefixes that are tagged with the BLACKHOLE community."). Re-read standards/rfc/full/rfc7999.txt Section 4, internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go, and the migrated policy-statement tests in internal/component/bgp/policychain/rfc7999_statement_match_test.go (replacing retired filter_modify). Positives assert exact routetype.Type(0) on both RIB rails for an unconfigured peer and an authorized peer with no agreed community, plus OutcomeAccept and zero ModAccumulator ops in policychain when a statement matches only 65001:100 while the UPDATE carries 65535:666. Negative asserts the counter-case: explicit `when { community [ blackhole ] }` or `65535:666` with `set { next-hop 192.0.2.1 }` rewrites AttrNextHop to 192.0.2.1. Q1-Q4 and polarity isolation pass. Verdict unchanged: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBlackholeCommunityRewritesNextHopWhenAgreed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/policychain/rfc7999_statement_match_test.go#L20) | unit/verify | revert, verified |
| positive | [`TestBlackholeNotStampedWhenNoCommunityAgreedButAuthorizationExists`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L162) | unit/verify | not verified |
| positive | [`TestBlackholeNotStampedWithoutAgreement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7999_rib_blackhole_wiring_test.go#L136) | unit/verify | not verified |
| positive | [`TestBlackholeCommunityLeavesNextHopAloneWithoutAgreement`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/policychain/rfc7999_statement_match_test.go#L82) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-implement agent, spec-bcp194-6-blackhole enrolment step |
| Signed off | 2026-08-13 |
| Register | prose |
| Source | standards/rfc/full/rfc7999.txt |
| Source fingerprint | f9768bb1d175830a |
| Record | standards/rfc/extraction/rfc7999.json |
| Mapped sentences | 3 |
| Declined as scope | 1 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | Title block, Abstract, Status of This Memo, Copyright Notice and Table of Contents. Walked because the site scan attributes one site here. That site is the IETF Trust Legal Provisions boilerplate and is excluded below. |
| `1` | Introduction | 0 | reviewed | Introduction. States the operational problem: each network triggers blackholing by a different mechanism, so an operator must learn the mechanism of every neighbor. Gives the reason for one well-known community. No sentence directs a speaker. |
| `1.1` | Requirements Language | 0 | reviewed | Requirements Language. Restricts the RFC 2119 key words to their upper-case form and states that the lower-case forms are English words without normative meaning. It binds how the document is read and states no obligation of its own. The summary records the restriction, because sections 3.2, 3.3 and 6 each carry a lower-case 'should' that must not be read as a requirement. |
| `2` | BLACKHOLE Community | 0 | reviewed | BLACKHOLE Community. Defines the community as well-known, transitive and advisory, and states its semantics: the presence of the community asks the receiver to drop traffic sent toward the prefix. Every sentence is declarative. The registered value is stated in section 5. |
| `3` | Operational Recommendations | 0 | reviewed | Operational Recommendations. Section heading only. The three subsections carry all of the text. |
| `3.1` | IP Prefix Announcements with BLACKHOLE Community Attached | 1 | reviewed | IP Prefix Announcements with BLACKHOLE Community Attached. One MUST-level site, mapped below. The section also states that accepting and honoring the community or ignoring it is each operator's choice, and carries one MAY on deployment scenarios, one SHOULD on ignoring the community, one MAY and one SHOULD on announcing under DDoS duress, and one MAY on RTBH trigger communities. Captured as RFC7999-3.1-1 through RFC7999-3.1-6. The multilateral sentence states that the decision follows the operator's routing policy and is recorded as guidance without a keyword. |
| `3.2` | Local Scope of Blackholes | 0 | reviewed | Local Scope of Blackholes. No MUST-level site: both obligations are SHOULD. The receiver adds NO_ADVERTISE, NO_EXPORT or a similar community to prevent propagation outside the local AS, and chooses which one by routing policy. Captured as RFC7999-3.2-1 and RFC7999-3.2-2. The closing caution about propagating a tagged prefix outside the local routing domain uses a lower-case 'should' and is recorded as guidance without a keyword. |
| `3.3` | Accepting Blackholed IP Prefixes | 2 | reviewed | Accepting Blackholed IP Prefixes. Two MUST-level sites, both mapped below. The first states one obligation with two bullet conditions, and the summary captures each bullet as its own requirement because each is independently violable: a speaker can honor an uncovered prefix while the session agreement holds, and can honor a covered prefix on a session that agreed to nothing. The site scan sees the lead-in sentence alone, so the second bullet has no site of its own and RFC7999-3.3-2 is recorded as unsourced here. The section also carries one SHOULD extending both conditions to multilateral topologies (RFC7999-3.3-3), the RFC 7606 pointer that makes a malformed community treat-as-withdraw, and four lower-case statements recorded as guidance without a keyword. |
| `4` | Vendor Implementation Recommendations | 0 | reviewed | Vendor Implementation Recommendations. No MUST-level site. One SHOULD NOT states that a network element does not discard traffic toward a tagged prefix without an explicit configuration directive, and one MAY offers a configuration shorthand whose suggested string is 'blackhole'. Captured as RFC7999-4-1 and RFC7999-4-2. |
| `5` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records that IANA has registered BLACKHOLE as 0xFFFF029A in the 'BGP Well-known Communities' registry, and that the low-order two octets are 666 in decimal. The sentence reports a completed registry action and binds IANA. The value it records is carried in the summary's Constants and Encoding tables, which state a codepoint rather than an obligation. |
| `6` | Security Considerations | 0 | reviewed | Security Considerations. No MUST-level site. One SHOULD asks the receiving speaker to verify by strict filtering that the announcing peer is authorized for the prefix, and one RECOMMENDED asks operators to protect their BGP sessions. Captured as RFC7999-6-1 and RFC7999-6-2. The rest is threat analysis: a forwarding agent can alter, add or remove communities, recipients cannot detect the change, and BGPsec does not resolve it. Two lower-case sentences, on filtering an unauthorized announcement and on the validation method following routing policy, are recorded as guidance without a keyword. |
| `7` | References heading | 0 | skipped (references) | References heading. |
| `7.1` | not stated | 0 | skipped (references) | Normative References: RFC 1997, RFC 2119, RFC 4271 and RFC 7606. |
| `7.2` | not stated | 0 | skipped (references) | Informative References: the BGPsec protocol draft, RFC 3882, RFC 5575, RFC 5635, RFC 6811 and RFC 7454. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The IETF Trust Legal Provisions boilerplate of the Copyright Notice. Its 'must' is lower case, which section 1.1 puts outside the normative set, and it binds a party that extracts Code Components from the document rather than a BGP speaker. RFC 7999 contains no code component: it defines one codepoint and no syntax. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |

## Superseded

No document obsoletes RFC 7999, so its obligations are stated where they were written.
