# RFC 8950 - Advertising IPv4 Network Layer Reachability Information (NLRI) with an IPv6 Next Hop

Extended Next Hop (SAFI 1, 2, 4, 128). Every requirement listed for RFC 8950, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 5 | of 8 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 3 | of 8 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 8 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 8 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 8 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 25 | 25 of 32 tests linked to requirements, 7 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 8 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 8 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 8 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 8 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 8 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 8 | of 10 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 8 mandatory requirements: they add up to 8. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | Extended Next Hop (SAFI 1, 2, 4, 128) |
| Automatic checks | Included |
| Requirements | 10 |
| Mandatory requirements (MUST level) | 8 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 32 |
| Tests linked to requirements | 32 |
| Recorded audit verdicts | 4 |
| Fault test records | 25 |
| Summary | `standards/rfc/short/rfc8950.md` |
| Requirement table | `standards/rfc/requirements/rfc8950.md` |
| RFC text | `standards/rfc/full/rfc8950.txt` |

## Automatic checks

Included in automatic checks: Advertising IPv4 NLRI with an IPv6 Next Hop (extended next-hop encoding, capability code 5): eight MUST-level requirements, implemented for SAFI 1, 2, 4 and 128. Ze implements no family with SAFI 129, so it sends no SAFI 129 route. 4-1 (an IPv6 next hop for IPv4 or VPN-IPv4 NLRI is sent only to a peer that negotiated the pair), 4-2 (a pair is negotiated only when both peers list the same NLRI AFI, SAFI and next-hop AFI) and 3-1 (the next-hop length selects IPv4 or IPv6) are tested both ways. 4-3 (capability code 5), 3-2 (each VPN-IPv6 next-hop address follows an all-zero 8-octet RD) and 5-1 (the encoding of a next hop passed along unchanged is kept) are {single-polarity: positive}. 4-4 (the Capability Length) and 4-5 (the Capability Value format) bind through the Section 4 lead-in "MUST be set as follows:". The tests are in internal/core/bgp/capability, internal/core/bgp/attribute and internal/component/bgp/reactor.

## Published support status

**Area:** Extended Next Hop (SAFI 1, 2, 4, 128)

**Test verification:** 8 of 8 MUST proven

**Evidence:** unit 8

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 5 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 3 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **8** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (5):** [`RFC8950-4-1`](#rfc8950-4-1), [`RFC8950-4-2`](#rfc8950-4-2), [`RFC8950-4-4`](#rfc8950-4-4), [`RFC8950-4-5`](#rfc8950-4-5), [`RFC8950-3-1`](#rfc8950-3-1)

**Annotated (including scoped evidence) (3):** [`RFC8950-4-3`](#rfc8950-4-3), [`RFC8950-5-1`](#rfc8950-5-1), [`RFC8950-3-2`](#rfc8950-3-2)

## Figures

- **MUST bar**: Ze verified 8
- **Overview bar**: Ze MUST verified 8, Not assessed 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 8 |
| MUST rows kept (the MUST bar) | 8 |
| Ze verified | 8 |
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
| SHOULD / MAY rows | 2 |
| SHOULD verified | 0 |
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

Source: [data/rfc/rfc8950.json](../../../../../data/rfc/rfc8950.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8950-4-1` | A BGP speaker MUST only advertise the IPv4 or VPN-IPv4 NLRI with an IPv6 next hop to a BGP peer if the BGP speaker has first ascertained via the BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestCanUseNextHopFor_ExtendedNH`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1279). **positive:** `unit/verify` [`TestDefaultNextHopIPv6RequiresExactExtendedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/default_next_hop_controls_test.go#L124). **positive:** `unit/verify` [`TestFamilyNextHopOriginationAdmission`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/next_hop_family_admission_test.go#L37). **positive:** `unit/verify` [`TestRFC8950BatchRailIPv4UnicastIPv6NextHopUsesMPReach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L137). **positive:** `unit/verify` [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L42). **positive:** `unit/verify` [`TestRFC8950ForwardWithholdsIPv6NextHopFromPeerLackingThePair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_reactor_a2_forward_test.go#L228). **positive:** `unit/verify` [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L36). **positive:** `unit/verify` [`TestStaticGroupedResolvedNextHopWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_static_group_next_hop_test.go#L30). **negative:** `unit/verify` [`TestCanUseNextHopFor_CrossFamilyNoCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1310). **negative:** `unit/verify` [`TestCanUseNextHopFor_NilSendCtx`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1334). **negative:** `unit/verify` [`TestDefaultNextHopIPv6RequiresExactExtendedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/default_next_hop_controls_test.go#L127). **negative:** `unit/verify` [`TestDefaultNextHopLinkLocalCandidateUsesSessionPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_default_link_local_test.go#L21). **negative:** `unit/verify` [`TestFamilyNextHopOriginationAdmission`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/next_hop_family_admission_test.go#L39). **negative:** `unit/verify` [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L43). **negative:** `unit/verify` [`TestRFC8950ForwardWithholdsIPv6NextHopFromPeerLackingThePair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_reactor_a2_forward_test.go#L229). **negative:** `unit/verify` [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L37) |
| `RFC8950-4-2` | A BGP speaker that wishes to advertise an IPv6 next hop for IPv4 NLRI or for VPN-IPv4 NLRI to a BGP peer as per this specification MUST use the Capability Advertisement procedures defined in [RFC5492] with the Extended Next Hop Encoding capability to determine whether its peer supports this for the NLRI AFI/SAFI pair(s) of interest. (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestNegotiateExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L324). **positive:** `unit/verify` [`TestRFC8950PeerSupportDecidedPerPair`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_extnh_negotiation_test.go#L61). **negative:** `unit/verify` [`TestNegotiateExtendedNextHopMismatch`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L363). **negative:** `unit/verify` [`TestRFC8950PeerWithoutThePairGetsNoIPv6NextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_extnh_negotiation_test.go#L75) |
| `RFC8950-4-3` | The Capability Code field MUST be set to 5 (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestExtendedNextHopCapability`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L554). **positive:** `unit/verify` [`TestExtendedNextHopRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L587). **positive:** `unit/verify` [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L24). **negative:** no negative test. **{single-polarity}:** ze binds the capability to the constant CodeExtendedNextHop = 5 (internal/core/bgp/capability/capability.go); ExtendedNextHop.Code returns it and ExtendedNextHop.WriteTo emits it. The code is a fixed constant with no alternate-value code path, so there is no wrong-code case to reject as a negative |
| `RFC8950-4-4` | The Capability Length field is set to a variable value that is the length of the Capability Value field (which follows). (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L26). **negative:** `unit/verify` [`TestRFC8950CapabilityLengthPastTheValue`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L57) |
| `RFC8950-4-5` | The Capability Value field has the following format: (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L27). **negative:** `unit/verify` [`TestRFC8950CapabilityValueNotWholeTriples`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L74) |
| `RFC8950-3-1` | The BGP speaker receiving the advertisement MUST use the Length of Next Hop Address field to determine which network-layer protocol the next-hop address belongs to (§3) | MUST | 3 | **positive:** `unit/verify` [`TestParseMPReachNLRI_ExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L362). **positive:** `unit/verify` [`TestParseMPReachNLRI_ExtendedNextHop_DualStack`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L466). **negative:** `unit/verify` [`TestParseMPReachNLRI_InvalidNextHopLength`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L514) |
| `RFC8950-5-1` | When a next-hop address needs to be passed along unchanged (e.g., as a Route Reflector (RR) would do), its encoding MUST NOT be changed. (§5) | MUST NOT | 5 - Operations | **positive:** `unit/verify` [`TestReactorForwardRRPreservesExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/forward_rr_test.go#L265). **negative:** no negative test. **{single-polarity}:** ze never changes an unchanged next hop from one address form to another, so no input gives a negative case. fwdReencodeMPAttributes (internal/component/bgp/reactor/forward_body.go) rewrites MP_REACH_NLRI only when the NLRI framing differs, and then writes the same addresses in the same form, with a zero RD before each for SAFI 128. The link-local address is decided apart: applyEgressNextHopScope (forward_next_hop.go) adds or removes it by the common-subnet condition of RFC 2545 Section 3, so the length of the field can change. That is ze's reading of this sentence, which RFC 8950 does not settle: it binds the form of the address, not whether a link-local address follows. TestReactorForwardRRPreservesExtendedNextHop proves a 16-octet next hop reflected byte-identical |
| `RFC8950-3-2` | Next Hop Address = VPN-IPv6 address of a next hop with an 8-octet RD set to zero (potentially followed by the link-local VPN-IPv6 address of the next hop with an 8-octet RD set to zero). (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC8950VPNIPv6NextHopCarriesZeroRD`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc8950_vpn_nexthop_test.go#L27). **negative:** no negative test. **{single-polarity}:** for SAFI 128 NextHopProfile.WriteNextHops (internal/core/bgp/attribute/mpnexthop.go) clears 8 octets before each next-hop address, the link-local one included, and takes no RD as input. decodeMPNextHopRD skips the RD octets without checking them, which this sender-side sentence does not ask for. So ze never builds a nonzero RD and never rejects a received one, and a next hop it copies unchanged keeps the RD it arrived with. Ze implements no SAFI 129 family and sends no SAFI 129 next hop |
| `RFC8950-5-2` | By default, if a particular BGP session is running over IPvx (where IPvx is IPv4 or IPv6) and if the BGP speaker sending an update is putting its own address in as the next hop, then the next-hop address SHOULD be specified as an IPvx address, using the encoding rules specified in the AFI/SAFI definition of the NLRI being updated. (§5) | SHOULD | 5 - Operations | **positive:** no positive test. **negative:** no negative test |
| `RFC8950-5-3` | This default behavior may be overridden by policy. (§5) | MAY | 5 - Operations | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 8950 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8950-4-1`](#rfc8950-4-1)

A BGP speaker MUST only advertise the IPv4 or VPN-IPv4 NLRI with an IPv6 next hop to a BGP peer if the BGP speaker has first ascertained via the BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 8950 Section 4 after export-chain next-hop unification (cabc8c511e / c2d7117d05): "A BGP speaker MUST only advertise the IPv4 or VPN-IPv4 NLRI with an IPv6 next hop to a BGP peer if the BGP speaker has first ascertained via the BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair." Verified all 11 tagged test functions (16 tags) and producers (Peer.canUseNextHopFor, Peer.resolveNextHop, egressNextHopLacksExtendedNextHop via egressNextHopWithheldWithSelf): migrated fixtures in TestDefaultNextHopIPv6RequiresExactExtendedPair (setExportNextHopSelf), TestDefaultNextHopLinkLocalCandidateUsesSessionPolicy (export-chain policychain.NextHopMode* and answerTransport), and TestRFC8950ForwardWithholdsIPv6NextHopFromPeerLackingThePair (setExportNextHopUnchanged and attachExplicitNextHop, plus RS handback) preserve exact ErrNextHopIncompatible refusals, exact MP_REACH_NLRI IPv6 wire checks, withdrawal-only withholding on unpaired destinations, and IPv4 canary survivors across direct batch, queued drains, static grouped, commit, export filter, and general/route-server forwarding for IPv4 (1/1, 1/2, 1/4) and VPN-IPv4 (1/128). Sibling-only edits in next_hop_family_admission_test.go left TestFamilyNextHopOriginationAdmission intact.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDefaultNextHopIPv6RequiresExactExtendedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/default_next_hop_controls_test.go#L127) | unit/verify | mutant, verified |
| negative | [`TestFamilyNextHopOriginationAdmission`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/next_hop_family_admission_test.go#L39) | unit/verify | mutant, verified |
| negative | [`TestCanUseNextHopFor_CrossFamilyNoCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1310) | unit/verify | not verified |
| negative | [`TestCanUseNextHopFor_NilSendCtx`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1334) | unit/verify | not verified |
| negative | [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L43) | unit/verify | mutant, verified |
| negative | [`TestDefaultNextHopLinkLocalCandidateUsesSessionPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_default_link_local_test.go#L21) | unit/verify | mutant, verified |
| negative | [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L37) | unit/verify | mutant, verified |
| negative | [`TestRFC8950ForwardWithholdsIPv6NextHopFromPeerLackingThePair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_reactor_a2_forward_test.go#L229) | unit/verify | mutant, verified |
| positive | [`TestDefaultNextHopIPv6RequiresExactExtendedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/default_next_hop_controls_test.go#L124) | unit/verify | mutant, verified |
| positive | [`TestFamilyNextHopOriginationAdmission`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/next_hop_family_admission_test.go#L37) | unit/verify | mutant, verified |
| positive | [`TestStaticGroupedResolvedNextHopWire`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_static_group_next_hop_test.go#L30) | unit/verify | mutant, verified |
| positive | [`TestCanUseNextHopFor_ExtendedNH`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1279) | unit/verify | not verified |
| positive | [`TestRFC8950BatchRailIPv4UnicastIPv6NextHopUsesMPReach`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L137) | unit/verify | mutant, verified |
| positive | [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestRFC8950ForwardWithholdsIPv6NextHopFromPeerLackingThePair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_reactor_a2_forward_test.go#L228) | unit/verify | mutant, verified |

### [`RFC8950-4-2`](#rfc8950-4-2)

A BGP speaker that wishes to advertise an IPv6 next hop for IPv4 NLRI or for VPN-IPv4 NLRI to a BGP peer as per this specification MUST use the Capability Advertisement procedures defined in [RFC5492] with the Extended Next Hop Encoding capability to determine whether its peer supports this for the NLRI AFI/SAFI pair(s) of interest. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 8950 Section 4: a speaker 'MUST use the Capability Advertisement procedures defined in [RFC5492] with the Extended Next Hop Encoding capability to determine whether its peer supports this for the NLRI AFI/SAFI pair(s) of interest.' Only the comment of TestRFC8950PeerWithoutThePairGetsNoIPv6NextHop changed, by a tag for RFC5549-4-2; its assertions and the producer are the same. The four tagged tests give the IPv6 next hop for a pair that both sides list, through Negotiated and EncodingCaps, and refuse it for a peer with no capability, with the other pair alone or with another next-hop AFI. The records break Negotiate and negotiateExtendedNextHop.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNegotiateExtendedNextHopMismatch`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L363) | unit/verify | not verified |
| negative | [`TestRFC8950PeerWithoutThePairGetsNoIPv6NextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_extnh_negotiation_test.go#L75) | unit/verify | mutant, verified |
| positive | [`TestNegotiateExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L324) | unit/verify | not verified |
| positive | [`TestRFC8950PeerSupportDecidedPerPair`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_extnh_negotiation_test.go#L61) | unit/verify | mutant, verified |

### [`RFC8950-4-3`](#rfc8950-4-3)

The Capability Code field MUST be set to 5 (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestExtendedNextHopCapability`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L554) | unit/verify | not verified |
| positive | [`TestExtendedNextHopRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L587) | unit/verify | mutant, verified |
| positive | [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L24) | unit/verify | mutant, verified |

### [`RFC8950-4-4`](#rfc8950-4-4)

The Capability Length field is set to a variable value that is the length of the Capability Value field (which follows). (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8950CapabilityLengthPastTheValue`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L57) | unit/verify | mutant, verified |
| positive | [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L26) | unit/verify | mutant, verified |

### [`RFC8950-4-5`](#rfc8950-4-5)

The Capability Value field has the following format: (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8950CapabilityValueNotWholeTriples`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L74) | unit/verify | mutant, verified |
| positive | [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L27) | unit/verify | mutant, verified |

### [`RFC8950-3-1`](#rfc8950-3-1)

The BGP speaker receiving the advertisement MUST use the Length of Next Hop Address field to determine which network-layer protocol the next-hop address belongs to (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestParseMPReachNLRI_InvalidNextHopLength`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L514) | unit/verify | mutant, verified |
| positive | [`TestParseMPReachNLRI_ExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L362) | unit/verify | mutant, verified |
| positive | [`TestParseMPReachNLRI_ExtendedNextHop_DualStack`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L466) | unit/verify | not verified |

### [`RFC8950-5-1`](#rfc8950-5-1)

When a next-hop address needs to be passed along unchanged (e.g., as a Route Reflector (RR) would do), its encoding MUST NOT be changed. (§5)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/reactor/forward_rr_test.go::TestReactorForwardRRPreservesExtendedNextHop moved. Re-judged against committed HEAD for RFC 8950 Section 5 ("When a next-hop address needs to be passed along unchanged (e.g., as a Route Reflector (RR) would do), its encoding MUST NOT be changed."). TestReactorForwardRRPreservesExtendedNextHop migrated rrForward to Bus and updated tag comments without weakening its check: reflecting an IPv4-unicast route with a 16-octet IPv6 next hop from an iBGP RR client to a non-client injects ORIGINATOR_ID and CLUSTER_LIST while asserting MP_REACH_NLRI (attrs[14] and next-hop bytes 4:20) is byte-identical, backed by a verified discrimination record on reactorForwardRSSectionResult. Single-polarity positive stands under the row's {single-polarity} annotation because Ze never converts an unchanged next hop from one address form to another (RFC 2545 Section 3 link-local inclusion is handled separately in applyEgressNextHopScope).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestReactorForwardRRPreservesExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/forward_rr_test.go#L265) | unit/verify | mutant, verified |

### [`RFC8950-3-2`](#rfc8950-3-2)

Next Hop Address = VPN-IPv6 address of a next hop with an 8-octet RD set to zero (potentially followed by the link-local VPN-IPv6 address of the next hop with an 8-octet RD set to zero). (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against committed HEAD for RFC 8950 Section 3 ("Next Hop Address = VPN-IPv6 address of a next hop with an 8-octet RD set to zero (potentially followed by the link-local VPN-IPv6 address of the next hop with an 8-octet RD set to zero)."). The RFC8950-3-2 tag on decode test TestParseMPReachNLRI_VPNWithIPv6NextHop was removed in HEAD because that test did not verify RD == 0; TestRFC8950VPNIPv6NextHopCarriesZeroRD remains as the sole tagged unit and writes AFI 1 SAFI 128 into a 0xFF-pre-filled buffer for both 24-octet (global only) and 48-octet (global plus link-local) forms, asserting exact Length octets, all-zero 8-octet RDs, and round-trip parsing, backed by a verified mutant discrimination record on WriteNextHops. Single-polarity positive stands under {single-polarity} because WriteNextHops takes no RD parameter and Ze implements no SAFI 129 family.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8950VPNIPv6NextHopCarriesZeroRD`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/rfc8950_vpn_nexthop_test.go#L27) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-rfcgate-6 phase 5, rfc8950 |
| Signed off | 2026-08-31 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc8950.txt |
| Source fingerprint | b1b27252ca8688aa |
| Record | standards/rfc/extraction/rfc8950.json |
| Mapped sentences | 6 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Abstract, Status of This Memo, Copyright Notice and Table of Contents. The Abstract restates the Introduction and states no obligation. |
| `1` | Introduction | 0 | reviewed | Introduction. Indicative prose: which AFI/SAFI pairs already let the next hop belong to another address family, that RFC 4798 and RFC 4659 solve the IPv6 NLRI with an IPv4 next hop direction, that no solution existed for the reverse direction, and what this document adds. The last sentence records that the document obsoletes RFC 5549. No sentence directs a speaker. |
| `1.1` | Requirements Language | 0 | reviewed | Requirements Language. The BCP 14 key-words paragraph of RFC 2119 and RFC 8174, which binds the key words only when they appear in all capitals. It tells a reader how to read the other sections and binds no speaker, which is why the derivation excludes it from the site inventory. |
| `2` | Changes Compared to RFC 5549 | 0 | reviewed | Changes Compared to RFC 5549. Two changes, both stated indicatively. The next hop for AFI/SAFI <1/128> is now encoded as a VPN-IPv6 address of 24 or 48 octets, in place of the 16 or 32 octets of RFC 5549, which answers Erratum ID 5253. AFI/SAFI <1/129> can now use an IPv6 underlay with the same encoding and procedures as <1/128>. Both sentences describe what sections 3, 6.2 and 6.3 define and direct no speaker. The lengths are carried by the MP_REACH_NLRI Next Hop Encoding tables of rfc/short/rfc8950.md. |
| `3` | not stated | 1 | reviewed | Extension of AFI/SAFI Definitions for the IPv4 Address Family. One capitalised MUST-level site, mapped below to RFC8950-3-1. The rest of the section is value assignment written as bullet lists: AFI 1 with SAFI 1, 2 or 4 takes a Length of Next Hop Address of 16 or 32 and the address is then of type IPv6, AFI 1 with SAFI 128 or 129 takes 24 or 48 and the address is then of type VPN-IPv6. Those bullets carry no RFC 2119 level, and the Wire Formats and Decoding Rules tables of rfc/short/rfc8950.md hold the values. One obligation inside them the site scan cannot see is the unsourced id below: the 8-octet Route Distinguisher of a VPN-IPv6 next hop is set to zero. A second bullet, "This field is to be constructed as per Section 3 of [RFC2545]", delegates the global and link-local construction to RFC 2545, which carries its own summary and its own sign-off. The closing note that RFC 4684 and RFC 6074 use the same length method is a comparison, not a directive. |
| `4` | Use of BGP Capability Advertisement | 4 | reviewed | Use of BGP Capability Advertisement. Four capitalised MUST-level sites: the RFC 5492 procedures (RFC8950-4-2), the lead-in to the field list (mapped below to RFC8950-4-4), Capability Code 5 (RFC8950-4-3), and the precondition that a speaker advertises an IPv6 next hop for IPv4 or VPN-IPv4 NLRI only after it has ascertained peer support for the relevant AFI/SAFI pair (RFC8950-4-1). The lead-in's MUST binds all three bullets it introduces. A site maps one id, so the third bullet, "The Capability Value field has the following format:", is the unsourced id below. The values this document allows in the triples (NLRI AFI 1, NLRI SAFI 1, 2, 4, 128 or 129, Nexthop AFI 2) are value assignment, held by the Wire Formats and Constants tables of standards/rfc/short/rfc8950.md. Three sentences the site scan cannot see are scoping rather than obligations: that this document does not specify the capability for any other combination, that new AFIs/SAFIs are not expected to use it, and that the capability says how a next hop is encoded while the Multiprotocol Extensions capability of RFC 4760 decides whether the AFI/SAFI is allowed at all. Each is indicative, so section 1.1 gives it no normative level. |
| `5` | Operations | 1 | reviewed | Operations. One capitalised MUST-level site, mapped below to RFC8950-5-1. The two remaining directives are the SHOULD to give the next hop as an IPvx address when the session runs over IPvx and the speaker puts its own address in, and the MAY that policy overrides that default. Both are the unsourced ids below. The closing sentences state a consequence rather than an obligation: an RR client that cannot handle an encoding, as determined by the BGP Capability Advertisement, does not get the NLRI, which is what RFC8950-4-1 already requires of the sender, and sound routing in some designs needs every RR client to handle whatever encodings any of them generate. |
| `6` | Usage Examples | 0 | reviewed | Usage Examples. A heading with no text of its own. Sections 6.1, 6.2 and 6.3 carry the three examples. |
| `6.1` | IPv4 over IPv6 Core | 0 | reviewed | IPv4 over IPv6 Core. An illustrative encoding for the interconnection of IPv4 islands over an IPv6 backbone as described in RFC 5565: AFI 1, SAFI 1, Length of Next Hop Address field 16 or 32, an IPv6 next hop, and the capability triple <NLRI AFI 1, NLRI SAFI 1, Nexthop AFI 2>. Written as "may be used" and "would include", so it directs no speaker; the values repeat sections 3 and 4. |
| `6.2` | IPv4 VPN Unicast over IPv6 Core | 0 | reviewed | IPv4 VPN Unicast over IPv6 Core. The same illustrative shape for SAFI 128: Length of Next Hop Address field 24 or 48, a VPN-IPv6 next hop whose Route Distinguisher is zero, and the capability triple <NLRI AFI 1, NLRI SAFI 128, Nexthop AFI 2>. This is the example section 2 points at for the encoding change against RFC 5549. No directive. |
| `6.3` | IPv4 VPN Multicast over IPv6 Core | 0 | reviewed | IPv4 VPN Multicast over IPv6 Core. The same illustrative shape for SAFI 129, which this document adds: Length of Next Hop Address field 24 or 48, a VPN-IPv6 next hop whose Route Distinguisher is zero, and the capability triple <NLRI AFI 1, NLRI SAFI 129, Nexthop AFI 2>. No directive. |
| `7` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records that this document defines no new code point, and that IANA updated the "Extended Next Hop Encoding" entry of the Capability Codes registry, value 5, to refer to this document in place of RFC 5549. Binds IANA, not a speaker. |
| `8` | Security Considerations | 0 | reviewed | Security Considerations. States that the document raises no security issue beyond BGP-4 and the Multiprotocol Extensions, that the ability to advertise an IPv6 next hop widens the reach of the traffic diversion attacks RFC 4272 describes, and that the IPv6 next hop can be an IPv4-mapped IPv6 address of RFC 4291. The last point addresses the network operator who configures next-hop security checks, states no capitalised keyword, and directs no speaker. |
| `9` | References | 0 | skipped (references) | References. A heading whose two lists are sections 9.1 and 9.2. |
| `9.1` | not stated | 0 | skipped (references) | Normative References: RFC 2119, RFC 2545, RFC 4291, RFC 4364, RFC 4760, RFC 5492, RFC 8174 and RFC 8277. |
| `9.2` | not stated | 0 | skipped (references) | Informative References: Erratum ID 5253, the IANA Address Family Numbers, Capability Codes and SAFI Parameters registries, RFC 4272, RFC 4659, RFC 4684, RFC 4798, RFC 4925, RFC 5549, RFC 5565, RFC 6074, RFC 6513 and RFC 6514. The unnumbered Acknowledgments and Authors' Addresses that close the document fall into this section, because the derivation opens a section only on a numbered heading at column 0. Neither states an obligation. |

### Excluded sentences

The review of RFC 8950 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 8950, so its obligations are stated where they were written.
