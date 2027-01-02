# RFC 4760 - Multiprotocol Extensions for BGP-4

Multiprotocol BGP. Every requirement listed for RFC 4760, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 6 | of 6 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 6 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 6 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 6 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 6 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 40 | 40 of 55 tests linked to requirements, 15 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |
| Audit verdicts | 7 | of 6 mandatory requirements reviewed | 0 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 6 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 6 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 6 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 6 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 6 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 6 | of 17 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 6 mandatory requirements: they add up to 6. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Audit verdicts | ok | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | Multiprotocol BGP |
| Automatic checks | Included |
| Requirements | 17 |
| Mandatory requirements (MUST level) | 6 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 55 |
| Tests linked to requirements | 55 |
| Recorded audit verdicts | 7 |
| Fault test records | 40 |
| Summary | `standards/rfc/short/rfc4760.md` |
| Requirement table | `standards/rfc/requirements/rfc4760.md` |
| RFC text | `standards/rfc/full/rfc4760.txt` |

## Automatic checks

Included in automatic checks: Multiprotocol Extensions for BGP-4: six MUST-level requirements, all six met: 3-2 (the next-hop length determines the next-hop protocol) carries positive+negative tags; 3-3 (an UPDATE with MP_REACH_NLRI also carries ORIGIN and AS_PATH) and 3-4 (an iBGP UPDATE carrying MP_REACH includes LOCAL_PREF) carry positive+negative tags on new internal/component/bgp/message tests; 3-1 (the MP_REACH Reserved octet is 0, cleared by the session writer on a relayed attribute) and 8-1 (advertise the Multiprotocol capability) carry positive+negative tags. 7-1 (Section 7 bulk per-AFI/SAFI route deletion) carries positive+negative tags on internal/component/bgp/reactor/rfc4760_section7_test.go. The non-applicability annotation that stood here, claiming RFC 7606 superseded the behavior, was voided by the owner on 2026-08-31: RFC 7606 Section 3 clause (j) keeps the obligation, and Ze meets it by session reset, which drops every route from that neighbor and so a superset of that AFI/SAFI's routes.

## Published support status

**Area:** Multiprotocol BGP

**Test verification:** 6 of 6 MUST proven

**Evidence:** unit 6

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 6 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 0 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **6** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (6):** [`RFC4760-3-1`](#rfc4760-3-1), [`RFC4760-3-2`](#rfc4760-3-2), [`RFC4760-3-3`](#rfc4760-3-3), [`RFC4760-3-4`](#rfc4760-3-4), [`RFC4760-7-1`](#rfc4760-7-1), [`RFC4760-8-1`](#rfc4760-8-1)

## Figures

- **MUST bar**: Ze verified 6
- **Overview bar**: Ze MUST verified 6, SHOULD verified 2, Tests awaiting verification 1, Not assessed 8

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 6 |
| MUST rows kept (the MUST bar) | 6 |
| Ze verified | 6 |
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
| SHOULD / MAY rows | 11 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 1 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 8 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc4760.json](../../../../../data/rfc/rfc4760.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC4760-3-1` | A 1 octet field that MUST be set to 0 (Section 3) | MUST | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** `unit/verify` [`TestMPReachNLRI_WriteTo`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L12). **positive:** `unit/verify` [`TestRFC4760RelayClearsReservedAfterNextHopRewrite`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_reserved_relay_test.go#L88). **positive:** `unit/verify` [`TestRFC4760ReservedIsWrittenNotInherited`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_reserved_test.go#L37). **positive:** `unit/verify` [`TestRFC4760ReservedSurvivesBufferReuse`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_reserved_test.go#L122). **negative:** `unit/verify` [`TestRFC4760RelayClearsReserved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_reserved_relay_test.go#L66) |
| `RFC4760-3-2` | If the Next Hop is allowed to be from more than one Network Layer protocol, the encoding of the Next Hop MUST provide a way to determine its Network Layer protocol. (Section 3) | MUST | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** `unit/verify` [`TestCommitVPNAnnounceCarriesTheRFC4364NextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_nexthop_test.go#L155). **positive:** `unit/verify` [`TestMPReachNLRI_WriteTo`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L16). **positive:** `unit/verify` [`TestMPReachNextHopLengthCountsTheOctetsWritten`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_mpnlri_nexthop_wire_test.go#L39). **positive:** `unit/verify` [`TestParseMPReachNLRI`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L128). **negative:** `unit/verify` [`TestBuildRIBRouteUpdate_RefusesANextHopWithNoWireForm`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_peer_rib_routes_nexthop_test.go#L50). **negative:** `unit/verify` [`TestCommitRefusesAnAnnounceWhoseNextHopHasNoWireForm`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_nexthop_test.go#L69). **negative:** `unit/verify` [`TestMPReachValidateNextHopsRefusesAnAddressWithNoWireForm`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_mpnlri_nexthop_wire_test.go#L124). **negative:** `unit/verify` [`TestParseMPReachNLRI_InvalidNextHopLength`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L522) |
| `RFC4760-3-3` | An UPDATE message that carries the MP_REACH_NLRI MUST also carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP exchanges). (Section 3) | MUST | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** `unit/verify` [`TestRFC4760CommunityFilterKeepsOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc4760_rewrite_mandatory_send_test.go#L29). **positive:** `unit/verify` [`TestRFC4760FamilyBuildersCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_family_builders_mandatory_send_test.go#L178). **positive:** `unit/verify` [`TestRFC4760MPReachRequiresOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L86). **positive:** `unit/verify` [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L25). **positive:** `unit/verify` [`TestRFC4760RelayCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L222). **positive:** `unit/verify` [`TestRFC4760RelaySplitPiecesCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc4760_split_mandatory_send_test.go#L110). **positive:** `unit/verify` [`TestRFC4760RewrittenUpdateKeepsOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_rewrite_mandatory_send_test.go#L232). **positive:** `unit/verify` [`TestRFC4760SplitPiecesCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_split_mandatory_send_test.go#L86). **positive:** `unit/verify` [`TestRFC4760StaleCopyKeepsOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4760_stored_route_mandatory_send_test.go#L168). **positive:** `unit/verify` [`TestRFC4760StoredReplayCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L291). **positive:** `unit/verify` [`TestRFC4760StoredRouteCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4760_stored_route_mandatory_send_test.go#L137). **negative:** `unit/verify` [`TestRFC4760AnnounceRailsCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L122). **negative:** `unit/verify` [`TestRFC4760CommitCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_mandatory_send_test.go#L121). **negative:** `unit/verify` [`TestRFC4760MPReachRequiresOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L89). **negative:** `unit/verify` [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L28) |
| `RFC4760-3-4` | Moreover, in IBGP exchanges such a message MUST also carry the LOCAL_PREF attribute. (Section 3) | MUST | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** `unit/verify` [`TestRFC4760FamilyBuildersCarryLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_family_builders_mandatory_send_test.go#L216). **positive:** `unit/verify` [`TestRFC4760IBGPMPReachCarriesLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L150). **positive:** `unit/verify` [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L31). **positive:** `unit/verify` [`TestRFC4760RelayCarriesLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L324). **positive:** `unit/verify` [`TestRFC4760RelaySplitPiecesCarryLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc4760_split_mandatory_send_test.go#L132). **positive:** `unit/verify` [`TestRFC4760SplitPiecesCarryLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_split_mandatory_send_test.go#L107). **negative:** `unit/verify` [`TestRFC4760AnnounceRailsCarryLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L155). **negative:** `unit/verify` [`TestRFC4760CommitCarriesLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_mandatory_send_test.go#L159). **negative:** `unit/verify` [`TestRFC4760IBGPMPReachCarriesLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L154). **negative:** `unit/verify` [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L33) |
| `RFC4760-7-1` | If a BGP speaker receives from a neighbor an UPDATE message that contains the MP_REACH_NLRI or MP_UNREACH_NLRI attribute, and if the speaker determines that the attribute is incorrect, the speaker MUST delete all the BGP routes received from that neighbor whose AFI/SAFI is the same as the one carried in the incorrect MP_REACH_NLRI or MP_UNREACH_NLRI attribute. (Section 7) | MUST | 7 - Error Handling | **positive:** `unit/verify` [`TestHandleState_PeerDown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rib_test.go#L317). **positive:** `unit/verify` [`TestRFC4760IncorrectMPAttributeResetsTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L241). **positive:** `unit/verify` [`TestRFC4760IncorrectMPReachDeletesTheNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_section7_test.go#L102). **positive:** `unit/verify` [`TestRFC4760IncorrectMPReachRaisesThePeerDownThatClearsTheRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_peer_down_link_test.go#L232). **positive:** `unit/verify` [`TestRFC4760IncorrectMPUnreachDeletesTheNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_section7_test.go#L139). **positive:** `unit/verify` [`TestRFC4760PeerDownDeletesOnlyThatNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4760_peer_down_test.go#L49). **negative:** `unit/verify` [`TestRFC4760CorrectMPReachKeepsTheNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_section7_test.go#L171). **negative:** `unit/verify` [`TestRFC4760CorrectMPReachRaisesNoPeerDown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_peer_down_link_test.go#L274). **negative:** `unit/verify` [`TestRFC4760IncorrectMPAttributeResetsTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L246) |
| `RFC4760-8-1` | To have a bi-directional exchange of routing information for a particular <AFI, SAFI> between a pair of BGP speakers, each such speaker MUST advertise to the other (via the Capability Advertisement mechanism) the capability to support that particular <AFI, SAFI> route. (Section 8) | MUST | 8 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestParseCapabilities`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L63). **positive:** `unit/verify` [`TestRFC4760OpenAdvertisesEveryConfiguredFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_open_family_capability_test.go#L88). **negative:** `unit/verify` [`TestRFC4760FamilyNotAdvertisedIsNotExchanged`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_open_family_capability_test.go#L111) |
| `RFC4760-3-5` | A 1 octet field that MUST be set to 0, and SHOULD be ignored upon receipt. (Section 3) | SHOULD | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** no positive test. **negative:** no negative test |
| `RFC4760-3-6` | The next hop information carried in the MP_REACH_NLRI path attribute defines the Network Layer address of the router that SHOULD be used as the next hop to the destinations listed in the MP_NLRI attribute in the UPDATE message. (Section 3) | SHOULD | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** no positive test. **negative:** no negative test |
| `RFC4760-3-7` | An UPDATE message that carries no NLRI, other than the one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the NEXT_HOP attribute. (Section 3) | SHOULD NOT | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** no positive test. **negative:** no negative test |
| `RFC4760-3-8` | An UPDATE message that carries no NLRI, other than the one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the NEXT_HOP attribute. If such a message contains the NEXT_HOP attribute, the BGP speaker that receives the message SHOULD ignore this attribute. (Section 3) | SHOULD | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** `unit/verify` [`TestRFC4760NextHopIgnoredWithoutLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_next_hop_ignored_test.go#L29). **negative:** `unit/verify` [`TestRFC4760NextHopJudgedWithLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_next_hop_ignored_test.go#L45) |
| `RFC4760-3-9` | An UPDATE message SHOULD NOT include the same address prefix (of the same <AFI, SAFI>) in more than one of the following fields: WITHDRAWN ROUTES field, Network Reachability Information fields, MP_REACH_NLRI field, and MP_UNREACH_NLRI field. (Section 3) | SHOULD NOT | 3 - Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | **positive:** no positive test. **negative:** no negative test |
| `RFC4760-7-2` | For the duration of the BGP session over which the UPDATE message was received, the speaker then SHOULD ignore all the subsequent routes with that AFI/SAFI received over that session. (Section 7) | SHOULD | 7 - Error Handling | **positive:** no positive test. **negative:** no negative test |
| `RFC4760-7-3` | The session SHOULD be terminated with the Notification message code/subcode indicating "UPDATE Message Error"/"Optional Attribute Error". (Section 7) | SHOULD | 7 - Error Handling | **positive:** `unit/verify` [`TestRFC4760FlagConflictNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_mp_flags_notification_test.go#L77). **negative:** no negative test |
| `RFC4760-8-2` | A BGP speaker that uses Multiprotocol Extensions SHOULD use the Capability Advertisement procedures [BGP-CAP] to determine whether the speaker could use Multiprotocol Extensions with a particular peer. (Section 8) | SHOULD | 8 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestMUPSessionNegotiatesBothAFIs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mup/rfc4760_mup_session_test.go#L38). **negative:** `unit/verify` [`TestMUPSessionMissingAFIIsNotNegotiated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mup/rfc4760_mup_session_test.go#L69) |
| `RFC4760-8-3` | Reserved (8 bit) field. SHOULD be set to 0 by the sender and ignored by the receiver. (Section 8) | SHOULD | 8 - Use of BGP Capability Advertisement | **positive:** no positive test. **negative:** no negative test |
| `RFC4760-7-4` | In addition, the speaker MAY terminate the BGP session over which the UPDATE message was received. (Section 7) | MAY | 7 - Error Handling | **positive:** no positive test. **negative:** no negative test |
| `RFC4760-6-1` | An implementation MAY support all, some, or none of the Subsequent Address Family Identifier values defined in this document. (Section 6) | MAY | 6 - Subsequent Address Family Identifier | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 4760 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC4760-3-1`](#rfc4760-3-1)

A 1 octet field that MUST be set to 0 (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after adding relay tests and removing single-polarity. RFC 4760 Section 3 requires the MP_REACH_NLRI Reserved octet to be set to 0 on send. Positive: internal/core/bgp/attribute/rfc4760_reserved_test.go TestRFC4760ReservedIsWrittenNotInherited and TestRFC4760ReservedSurvivesBufferReuse assert 0 at offset 4+NH_len over 0xAA-poisoned and reused buffers across six next-hop forms in MPReachNLRI.WriteTo (verified mutant breaks), supplemented by TestMPReachNLRI_WriteTo; internal/component/bgp/reactor/rfc4760_reserved_relay_test.go TestRFC4760RelayClearsReservedAfterNextHopRewrite asserts a relayed next-hop rewrite leaves with Reserved 0 from received Reserved 1. Negative: TestRFC4760RelayClearsReserved sends received Reserved 1 through all four session egress rails (raw, parsed, override, relay) and asserts exact wire output has Reserved 0 via clearMPReachReserved while keeping shared source bytes untouched.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4760RelayClearsReserved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_reserved_relay_test.go#L66) | unit/verify | not verified |
| positive | [`TestRFC4760RelayClearsReservedAfterNextHopRewrite`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_reserved_relay_test.go#L88) | unit/verify | not verified |
| positive | [`TestMPReachNLRI_WriteTo`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L12) | unit/verify | not verified |
| positive | [`TestRFC4760ReservedIsWrittenNotInherited`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_reserved_test.go#L37) | unit/verify | mutant, verified |
| positive | [`TestRFC4760ReservedSurvivesBufferReuse`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_reserved_test.go#L122) | unit/verify | mutant, verified |

### [`RFC4760-3-2`](#rfc4760-3-2)

If the Next Hop is allowed to be from more than one Network Layer protocol, the encoding of the Next Hop MUST provide a way to determine its Network Layer protocol. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after TestParseMPReachNLRI was strengthened. RFC 4760 Section 3 requires next-hop encoding to identify its Network Layer protocol whenever multiple protocols are allowed. Positive: internal/core/bgp/attribute/mpnlri_test.go TestParseMPReachNLRI now decodes AFI 1 SAFI 1 with 4-octet next hop to IPv4 192.0.2.1 and 16-octet next hop to IPv6 2001:db8::1 via NextHopProfile.DecodeNextHops; TestMPReachNextHopLengthCountsTheOctetsWritten and TestMPReachNLRI_WriteTo pin wire NH_Len across IPv4, IPv6, IPv4-over-IPv6, and VPN RD+IPv4/IPv6 forms; TestCommitVPNAnnounceCarriesTheRFC4364NextHop pins 12-octet RD+IPv4 through CommitService.Commit (verified mutant break). Negative: TestParseMPReachNLRI_InvalidNextHopLength refuses 5-octet length under AFI 1 with ErrInvalidNextHopLen; TestMPReachValidateNextHopsRefusesAnAddressWithNoWireForm, TestCommitRefusesAnAnnounceWhoseNextHopHasNoWireForm, and TestBuildRIBRouteUpdate_RefusesANextHopWithNoWireForm refuse zero netip.Addr across codec, commit, and RIB-replay rails (verified mutant breaks).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBuildRIBRouteUpdate_RefusesANextHopWithNoWireForm`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_peer_rib_routes_nexthop_test.go#L50) | unit/verify | mutant, verified |
| negative | [`TestCommitRefusesAnAnnounceWhoseNextHopHasNoWireForm`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_nexthop_test.go#L69) | unit/verify | mutant, verified |
| negative | [`TestParseMPReachNLRI_InvalidNextHopLength`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L522) | unit/verify | not verified |
| negative | [`TestMPReachValidateNextHopsRefusesAnAddressWithNoWireForm`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_mpnlri_nexthop_wire_test.go#L124) | unit/verify | not verified |
| positive | [`TestCommitVPNAnnounceCarriesTheRFC4364NextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_nexthop_test.go#L155) | unit/verify | mutant, verified |
| positive | [`TestMPReachNLRI_WriteTo`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L16) | unit/verify | not verified |
| positive | [`TestParseMPReachNLRI`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L128) | unit/verify | not verified |
| positive | [`TestMPReachNextHopLengthCountsTheOctetsWritten`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc4760_mpnlri_nexthop_wire_test.go#L39) | unit/verify | not verified |

### [`RFC4760-3-3`](#rfc4760-3-3)

An UPDATE message that carries the MP_REACH_NLRI MUST also carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP exchanges). (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 4760 Section 3: 'An UPDATE message that carries the MP_REACH_NLRI MUST also carry the ORIGIN and the AS_PATH attributes (both in EBGP and in IBGP exchanges).' No defect found. Rule used: a path counts when its own code decides whether ORIGIN or AS_PATH is written. A function that copies every attribute and edits, removes or adds another one carries the two through, and is named here, not counted. Each place that decides is reached by a tagged test that reads the values. Builders: BuildUnicast, BuildVPN, BuildLabeledUnicast, BuildEVPN, BuildPlugin. Originated routes: planBatchAttrs, which adds whichever is absent, and buildQueuedRoutesUpdate. The store of bgp-rib, the gap of the last verdict: RouteEntry.EachAttribute, read for a selected IPv6 route, for the replacement of a withdrawn one and for a stored FlowSpec rule; its record removes the ORIGIN visit. The AS_PATH of a relayed route: the relay and replay tests toward internal and external neighbors. The code of recordComposed, which applies an AS_PATH policy, was read: it writes the attribute whenever a path is present, an emptied one included, and drops it only after a Suppress, which nothing in the tree records for AS_PATH. Copies with a tagged test beyond that: bgp-adj-rib-in, both splitters, the stale rail, the LLGR_STALE rewrite, the community import filter, and twelve rewrites in one table. One of the twelve has the record. For each of the other eleven a run log shows that a break turned exactly that case red on ORIGIN; those breaks are not records. Reception of an UPDATE that lacks either attribute is treat-as-withdraw. KNOWN REST, copies with no tagged test for this row, read and found to carry the two through: applyTunnelEncap, removeRedundantLargeCommunities, discardRepeatedPrefixSIDTLVs, sanitizeOriginValidationState, discardNonVPNAcceptOwn and splitOffLinkRoutes on reception, and appendOTCToAttrs in bgp-role; and the branches that section F of the author's list names. The new rewrite tests call the function with a body and send nothing on a session. CommitService, BuildFlowSpec and Peer.SendAnnounce have no production caller. An external export filter that returns a whole UPDATE is outside this row.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L28) | unit/verify | mutant, verified |
| negative | [`TestRFC4760MPReachRequiresOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L89) | unit/verify | not verified |
| negative | [`TestRFC4760AnnounceRailsCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L122) | unit/verify | mutant, verified |
| negative | [`TestRFC4760CommitCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_mandatory_send_test.go#L121) | unit/verify | mutant, verified |
| positive | [`TestRFC4760FamilyBuildersCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_family_builders_mandatory_send_test.go#L178) | unit/verify | mutant, verified |
| positive | [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestRFC4760MPReachRequiresOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L86) | unit/verify | not verified |
| positive | [`TestRFC4760SplitPiecesCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_split_mandatory_send_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestRFC4760CommunityFilterKeepsOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_community/rfc4760_rewrite_mandatory_send_test.go#L29) | unit/verify | mutant, verified |
| positive | [`TestRFC4760StaleCopyKeepsOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4760_stored_route_mandatory_send_test.go#L168) | unit/verify | mutant, verified |
| positive | [`TestRFC4760StoredRouteCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4760_stored_route_mandatory_send_test.go#L137) | unit/verify | mutant, verified |
| positive | [`TestRFC4760RewrittenUpdateKeepsOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_rewrite_mandatory_send_test.go#L232) | unit/verify | mutant, verified |
| positive | [`TestRFC4760RelayCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L222) | unit/verify | mutant, verified |
| positive | [`TestRFC4760StoredReplayCarriesOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L291) | unit/verify | mutant, verified |
| positive | [`TestRFC4760RelaySplitPiecesCarryOriginAndASPath`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc4760_split_mandatory_send_test.go#L110) | unit/verify | mutant, verified |

### [`RFC4760-3-4`](#rfc4760-3-4)

Moreover, in IBGP exchanges such a message MUST also carry the LOCAL_PREF attribute. (Section 3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 4760 Section 3: 'Moreover, in IBGP exchanges such a message MUST also carry the LOCAL_PREF attribute.' Every production site that decides the attribute is reached by a tagged test that compares its value toward an internal peer and requires its absence toward an external one: appendLocalPref through BuildUnicast, BuildVPN, BuildLabeledUnicast, BuildEVPN and BuildPlugin (stated 250 or 210 to 240, default 100); planBatchAttrs on the batch rail, which selected, direct, aggregate and replayed originated routes share; the separate LOCAL_PREF code of buildQueuedRoutesUpdate on the queued rail; and applyFactsLocalPref on the general, route-server and stale readvertise relay rails, for a route learned without LOCAL_PREF. Both splitters keep it in every piece. The replay of stored routes (RelayStoredRoute) has no tagged test of its own and needs none for this row: it enters forwardUpdateCore, where the same applyFactsLocalPref line adds 100 whenever the rebuilt UPDATE holds no LOCAL_PREF, so a stored copy that lost the attribute still leaves with one. No in-tree policy operation suppresses LOCAL_PREF. The commit tests count for nothing, because CommitService has no production caller. Not covered here: a whole UPDATE returned by an external export filter for a route Ze originates, which is that filter's own choice.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L33) | unit/verify | mutant, verified |
| negative | [`TestRFC4760IBGPMPReachCarriesLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L154) | unit/verify | mutant, verified |
| negative | [`TestRFC4760AnnounceRailsCarryLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L155) | unit/verify | mutant, verified |
| negative | [`TestRFC4760CommitCarriesLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/rib/rfc4760_commit_mandatory_send_test.go#L159) | unit/verify | mutant, verified |
| positive | [`TestRFC4760FamilyBuildersCarryLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_family_builders_mandatory_send_test.go#L216) | unit/verify | mutant, verified |
| positive | [`TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_mandatory_send_test.go#L31) | unit/verify | mutant, verified |
| positive | [`TestRFC4760IBGPMPReachCarriesLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L150) | unit/verify | mutant, verified |
| positive | [`TestRFC4760SplitPiecesCarryLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_split_mandatory_send_test.go#L107) | unit/verify | mutant, verified |
| positive | [`TestRFC4760RelayCarriesLocalPrefTowardInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_session_rails_test.go#L324) | unit/verify | mutant, verified |
| positive | [`TestRFC4760RelaySplitPiecesCarryLocalPref`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/wireu/rfc4760_split_mandatory_send_test.go#L132) | unit/verify | mutant, verified |

### [`RFC4760-7-1`](#rfc4760-7-1)

If a BGP speaker receives from a neighbor an UPDATE message that contains the MP_REACH_NLRI or MP_UNREACH_NLRI attribute, and if the speaker determines that the attribute is incorrect, the speaker MUST delete all the BGP routes received from that neighbor whose AFI/SAFI is the same as the one carried in the incorrect MP_REACH_NLRI or MP_UNREACH_NLRI attribute. (Section 7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-06 against RFC 4760 Section 7 ("If a BGP speaker receives from a neighbor an UPDATE message that contains the MP_REACH_NLRI or MP_UNREACH_NLRI attribute, and if the speaker determines that the attribute is incorrect, the speaker MUST delete all the BGP routes received from that neighbor whose AFI/SAFI is the same as the one carried in the incorrect MP_REACH_NLRI or MP_UNREACH_NLRI attribute."). Commit e170753982 migrated TestHandleState_PeerDown in internal/component/bgp/plugins/rib/rib_test.go from map-indexed r.ribOut[1] to setTestRibOutFamilyMap / r.ribOut.FamilyLen on the compacted ribOutStore; its Adj-RIB-In deletion assertion (PeerRIB deleted from r.bgpPeers on peer down) and ribOut preservation check are unchanged in semantics. Commit 77c8838f90 only repointed header comments to standards/rfc/short/. All other 8 tagged units (message, rib, reactor) are unchanged and prove both session-reset trigger and neighbor route deletion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4760IncorrectMPAttributeResetsTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L246) | unit/verify | mutant, verified |
| negative | [`TestRFC4760CorrectMPReachRaisesNoPeerDown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_peer_down_link_test.go#L274) | unit/verify | mutant, verified |
| negative | [`TestRFC4760CorrectMPReachKeepsTheNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_section7_test.go#L171) | unit/verify | not verified |
| positive | [`TestRFC4760IncorrectMPAttributeResetsTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_mp_reach_test.go#L241) | unit/verify | mutant, verified |
| positive | [`TestRFC4760PeerDownDeletesOnlyThatNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4760_peer_down_test.go#L49) | unit/verify | mutant, verified |
| positive | [`TestHandleState_PeerDown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rib_test.go#L317) | unit/verify | not verified |
| positive | [`TestRFC4760IncorrectMPReachRaisesThePeerDownThatClearsTheRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_peer_down_link_test.go#L232) | unit/verify | mutant, verified |
| positive | [`TestRFC4760IncorrectMPReachDeletesTheNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_section7_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestRFC4760IncorrectMPUnreachDeletesTheNeighborsRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_section7_test.go#L139) | unit/verify | not verified |

### [`RFC4760-8-1`](#rfc4760-8-1)

To have a bi-directional exchange of routing information for a particular <AFI, SAFI> between a pair of BGP speakers, each such speaker MUST advertise to the other (via the Capability Advertisement mechanism) the capability to support that particular <AFI, SAFI> route. (Section 8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after comment-only updates in internal/core/bgp/capability/capability_test.go and header path repointing in internal/component/bgp/reactor/rfc_open_family_capability_test.go (assertions unchanged). RFC 4760 Section 8 requires both speakers to advertise the Multiprotocol capability for bi-directional exchange of an <AFI, SAFI>. Positive: TestRFC4760OpenAdvertisesEveryConfiguredFamily builds Ze's real OPEN via parsePeerFromTree and Session.buildOpen for ipv4/unicast, ipv6/unicast, and l2vpn/evpn, parses wire optional parameters, verifies one Multiprotocol capability per family, and confirms capability.Negotiate marks all three supported against a matching peer (verified mutant break in parseFamiliesFromTree); TestParseCapabilities supplements wire parsing of Code 1 Length 4. Negative: TestRFC4760FamilyNotAdvertisedIsNotExchanged disables ipv6/unicast, verifies Ze's OPEN omits it, and confirms Negotiate leaves ipv6/unicast unsupported even when the peer advertises it (verified mutant break in parseFamiliesFromTree).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4760FamilyNotAdvertisedIsNotExchanged`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_open_family_capability_test.go#L111) | unit/verify | mutant, verified |
| positive | [`TestRFC4760OpenAdvertisesEveryConfiguredFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc_open_family_capability_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestParseCapabilities`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L63) | unit/verify | not verified |

### [`RFC4760-3-8`](#rfc4760-3-8)

An UPDATE message that carries no NLRI, other than the one encoded in the MP_REACH_NLRI attribute, SHOULD NOT carry the NEXT_HOP attribute. If such a message contains the NEXT_HOP attribute, the BGP speaker that receives the message SHOULD ignore this attribute. (Section 3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4760NextHopJudgedWithLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_next_hop_ignored_test.go#L45) | unit/verify | mutant, verified |
| positive | [`TestRFC4760NextHopIgnoredWithoutLegacyNLRI`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc4760_next_hop_ignored_test.go#L29) | unit/verify | mutant, verified |

### [`RFC4760-7-3`](#rfc4760-7-3)

The session SHOULD be terminated with the Notification message code/subcode indicating "UPDATE Message Error"/"Optional Attribute Error". (Section 7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC4760FlagConflictNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc4760_mp_flags_notification_test.go#L77) | unit/verify | not verified |

### [`RFC4760-8-2`](#rfc4760-8-2)

A BGP speaker that uses Multiprotocol Extensions SHOULD use the Capability Advertisement procedures [BGP-CAP] to determine whether the speaker could use Multiprotocol Extensions with a particular peer. (Section 8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. capability.Negotiate is the determination the sentence names: TestMUPSessionNegotiatesBothAFIs shows both families usable when both speakers advertise MP(1,85) and MP(2,85); TestMUPSessionMissingAFIIsNotNegotiated shows a family the peer did not advertise is not usable (v4-only peer drops ipv6/mup, no-MUP peer drops both). Exercised for SAFI 85 only; the gating of sends and receives on SupportsFamily is outside these units. Both records red on Negotiate

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMUPSessionMissingAFIIsNotNegotiated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mup/rfc4760_mup_session_test.go#L69) | unit/verify | mutant, verified |
| positive | [`TestMUPSessionNegotiatesBothAFIs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/nlri/mup/rfc4760_mup_session_test.go#L38) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-fixit-rfc-drain-quota-never-armed WP-1 |
| Signed off | 2026-08-31 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc4760.txt |
| Source fingerprint | 7b28975d269770a5 |
| Record | standards/rfc/extraction/rfc4760.json |
| Mapped sentences | 6 |
| Declined as scope | 3 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of This Memo, Copyright Notice and Abstract. The Abstract states that the document extends BGP-4 to carry routing information for multiple Network Layer protocols and that the extensions are backward compatible. It binds no speaker. |
| `1` | Introduction | 0 | reviewed | Introduction. Indicative prose naming the three IPv4-specific pieces of BGP-4 (NEXT_HOP, AGGREGATOR and NLRI) and the two attributes this document adds, both optional and non-transitive so a speaker without the extension ignores them. Its only modal is the lowercase 'should' of 'the advertisement of reachable destinations should be grouped with ... the next hop', which describes the design rationale for MP_REACH_NLRI rather than directing a speaker. Every obligation it foreshadows is stated normatively in sections 3, 7 and 8. |
| `2` | not stated | 0 | reviewed | Specification of Requirements: the RFC 2119 key-words paragraph. It tells a reader how to read the other sections and binds no speaker, which is why the derivation excludes it from the site inventory. |
| `3` | Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14) | 5 | reviewed | Multiprotocol Reachable NLRI - MP_REACH_NLRI (Type Code 14). The wire format, the per-field semantics, and the attribute-companion rules. Five derived sites: 3:1 and 3:2 are the same Next Hop encoding sentence repeated under the AFI and SAFI field headings, 3:3 is the Reserved octet, and 3:4 and 3:5 are the ORIGIN/AS_PATH and LOCAL_PREF companions. The section's five advisory rows are listed below: each is a SHOULD or SHOULD NOT sentence the MUST-level site inventory cannot see, and RFC4760-3-5 shares its sentence with site 3:3. The sentence "The rules for the next hop information are the same as the rules for the information carried in the NEXT_HOP BGP attribute" has no keyword, so it is no row; the summary quotes it under Encoding Rules. |
| `4` | not stated | 2 | reviewed | Multiprotocol Unreachable NLRI - MP_UNREACH_NLRI (Type Code 15). The attribute carries AFI, SAFI and Withdrawn Routes only. Both derived sites are the AFI and SAFI field paragraphs copied from section 3, Next Hop sentence included, which is the copy verified errata 1573 reports: MP_UNREACH_NLRI has no Next Hop field. The section adds one sentence of its own, 'An UPDATE message that contains the MP_UNREACH_NLRI is not required to carry any other path attributes', which relaxes section 3 rather than obliging anyone. The summary declares no id from this section. |
| `5` | NLRI Encoding | 0 | reviewed | NLRI Encoding. Defines the <length, prefix> 2-tuple, that a zero length matches all addresses of the family, and that the value of the trailing bits is irrelevant. Descriptive throughout, with no modal of any case, so the summary reads no requirement from it. |
| `6` | Subsequent Address Family Identifier | 0 | reviewed | Subsequent Address Family Identifier. Assigns SAFI 1 to unicast forwarding and SAFI 2 to multicast forwarding, then states one MAY. A value assignment carries no obligation, and the MAY is advisory so the MUST-level inventory cannot see it. |
| `7` | Error Handling | 1 | reviewed | Error Handling. Its one MUST is site 7:1. The other three sentences are the SHOULD to ignore subsequent routes of that AFI/SAFI, the MAY to terminate the session, and the SHOULD that fixes the Notification code/subcode when it is terminated. All three are advisory and are listed below. |
| `8` | Use of BGP Capability Advertisement | 1 | reviewed | Use of BGP Capability Advertisement. Its one MUST is site 8:1. The opening SHOULD to use Capability Advertisement and the Res. field's SHOULD are advisory and are listed below. The Capability Code 1 and Capability Length 4 sentences are value assignments, and 'A speaker that supports multiple <AFI, SAFI> tuples includes them as multiple Capabilities' is indicative prose the summary captures as wire format rather than as a requirement row. |
| `9` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Defines the SAFI name space: 1 and 2 assigned, 3 deprecated, the allocation policy for 5-63 and 67-127, and the reserved and private-use ranges. Binds IANA, not a speaker. |
| `10` | Comparison with RFC 2858 | 0 | reviewed | Comparison with RFC 2858. A change log against the obsoleted document: next hop use made consistent with NEXT_HOP, SAFI 3 deprecated, the SAFI partitioning changed, and Number of SNPAs renamed to Reserved. Its one lowercase 'should be considered reserved' restates the IANA action of section 9 and binds IANA. |
| `11` | Comparison with RFC 2283 | 0 | reviewed | Comparison with RFC 2283. A change log: one instance per attribute, the no-NLRI clarification, the error-handling clarification, and the addition of Capability Advertisement. Every item it names is stated normatively in sections 3, 7 or 8 and is captured there. |
| `12` | Security Considerations | 0 | reviewed | Security Considerations. One sentence: the extension does not change the security issues inherent in existing BGP. No countermeasure is directed at a speaker. |
| `13` | Acknowledgements: the IDR Working Group | 0 | skipped (acknowledgements) | Acknowledgements: the IDR Working Group. |
| `14` | not stated | 0 | skipped (references) | Normative References: RFC 3392, RFC 4271, IANA Address Family Numbers, RFC 2119, RFC 2434, RFC 4020. The section also absorbs the Authors' Addresses block, the Full Copyright Statement and the Intellectual Property notice, none of which binds a speaker. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `3:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The identical sentence, repeated word for word under the Subsequent Address Family Identifier field heading because AFI and SAFI are described as a pair. Site 3:1 maps RFC4760-3-2; this is the same obligation stated once more, not a second one. | If the Next Hop is allowed to be from more than one Network Layer protocol, the encoding of the Next Hop MUST provide a way to determine its Network Layer protocol. |
| `4:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The section 3 AFI paragraph copied into MP_UNREACH_NLRI, Next Hop sentence included. Verified errata 1573 records that this text was copied from MP_REACH_NLRI without adjustment and that MP_UNREACH_NLRI carries no Next Hop field, so the sentence states no obligation here beyond the one site 3:1 maps as RFC4760-3-2. | If the Next Hop is allowed to be from more than one Network Layer protocol, the encoding of the Next Hop MUST provide a way to determine its Network Layer protocol. |
| `4:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The same copy again, under the SAFI field heading of MP_UNREACH_NLRI. Fourth occurrence of one sentence; site 3:1 maps it as RFC4760-3-2. | If the Next Hop is allowed to be from more than one Network Layer protocol, the encoding of the Next Hop MUST provide a way to determine its Network Layer protocol. |

## Superseded

No document obsoletes RFC 4760, so its obligations are stated where they were written.
