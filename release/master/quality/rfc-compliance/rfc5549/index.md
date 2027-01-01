# RFC 5549 - Advertising IPv4 Network Layer Reachability Information with an IPv6 Next Hop

Extended next hop for IPv4 SAFI 1, 2 and 4 (VPN-IPv4 uses the RFC 8950 encoding). Every requirement listed for RFC 5549, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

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
| Tests shown to detect a fault | 18 | 18 of 30 tests linked to requirements, 12 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Audit verdicts | 5 | of 8 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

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
| Mandatory requirements (MUST level) | 8 | of 11 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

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
| Audit verdicts | bad | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | Extended next hop for IPv4 SAFI 1, 2 and 4 (VPN-IPv4 uses the RFC 8950 encoding) |
| Automatic checks | Included |
| Requirements | 11 |
| Mandatory requirements (MUST level) | 8 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 30 |
| Tests linked to requirements | 30 |
| Recorded audit verdicts | 5 |
| Fault test records | 18 |
| Summary | `standards/rfc/short/rfc5549.md` |
| Requirement table | `standards/rfc/requirements/rfc5549.md` |
| RFC text | `standards/rfc/full/rfc5549.txt` |

## Automatic checks

Included in automatic checks: Advertising IPv4 NLRI with an IPv6 Next Hop (obsoleted by RFC 8950, which ze implements): eight MUST-level rows for seven obligations, because 4-4 repeats 4-1. RFC 8950 restates every one of them. Ze does not use this document's VPN-IPv4 next-hop form (16 or 32 octets), which RFC 8950 changed to 24 or 48. 4-1 and 4-4 (an IPv6 next hop for IPv4 or VPN-IPv4 NLRI is sent only to a peer that negotiated the pair) and 3-1 (the next-hop length selects the protocol) are tested both ways. 4-2 (use the RFC 5492 capability mechanism), 4-3 (capability code 5) and 5-1 (keep the encoding of a next hop passed along unchanged) are {single-polarity: positive}. 4-6 (the Capability Length) and 4-7 (the Capability Value format) bind through the Section 4 lead-in "MUST be set as follows:". The tests are in internal/core/bgp/capability, internal/core/bgp/attribute and internal/component/bgp/reactor.

## Published support status

**Area:** Extended next hop for IPv4 SAFI 1, 2 and 4 (VPN-IPv4 uses the RFC 8950 encoding)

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

**Positive and negative tests (5):** [`RFC5549-4-1`](#rfc5549-4-1), [`RFC5549-4-6`](#rfc5549-4-6), [`RFC5549-4-7`](#rfc5549-4-7), [`RFC5549-3-1`](#rfc5549-3-1), [`RFC5549-4-4`](#rfc5549-4-4)

**Annotated (including scoped evidence) (3):** [`RFC5549-4-2`](#rfc5549-4-2), [`RFC5549-4-3`](#rfc5549-4-3), [`RFC5549-5-1`](#rfc5549-5-1)

## Figures

- **MUST bar**: Ze verified 8
- **Overview bar**: Ze MUST verified 8, SHOULD verified 1, Not assessed 2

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

Source: [data/rfc/rfc5549.json](../../../../../data/rfc/rfc5549.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5549-4-1` | A BGP speaker MUST only advertise to a BGP peer the IPv4 or VPN-IPv4 NLRI with an IPv6 Next Hop if the BGP speaker has first ascertained via BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestCanUseNextHopFor_ExtendedNH`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1283). **positive:** `unit/verify` [`TestNegotiateExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L328). **positive:** `unit/verify` [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L44). **positive:** `unit/verify` [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L38). **negative:** `unit/verify` [`TestCanUseNextHopFor_CrossFamilyNoCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1314). **negative:** `unit/verify` [`TestNegotiateExtendedNextHopMismatch`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L367). **negative:** `unit/verify` [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L45). **negative:** `unit/verify` [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L39) |
| `RFC5549-4-2` | A BGP speaker that wishes to advertise to a BGP peer an IPv6 Next Hop for IPv4 NLRI or for VPN-IPv4 NLRI as per this specification MUST use the Capability Advertisement procedures defined in [RFC5492] with the Extended Next Hop Encoding Capability to establish whether its peer supports this for the NLRI AFI/SAFI pair(s) of interest. (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestExtendedNextHopCapability`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L558). **positive:** `unit/verify` [`TestExtendedNextHopRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L592). **positive:** `unit/verify` [`TestRFC8950PeerSupportDecidedPerPair`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_extnh_negotiation_test.go#L62). **negative:** no negative test. **{single-polarity}:** ze advertises and parses the Extended Next Hop Encoding capability exclusively through the RFC 5492 capability TLV framework (ExtendedNextHop.WriteTo and parseExtendedNextHop, internal/core/bgp/capability/capability.go). There is no non-RFC-5492 signalling path in ze, so no wrong-procedure case exists to assert as a negative; the peer-support-not-ascertained negative is covered by RFC5549-4-1 |
| `RFC5549-4-3` | o The Capability Code field MUST be set to 5 (which indicates the Extended Next Hop Encoding capability). (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestExtendedNextHopCapability`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L561). **positive:** `unit/verify` [`TestExtendedNextHopRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L596). **positive:** `unit/verify` [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L25). **negative:** no negative test. **{single-polarity}:** the Extended Next Hop Encoding capability code is the constant CodeExtendedNextHop = 5 (internal/core/bgp/capability/capability.go); ExtendedNextHop.Code returns it and ExtendedNextHop.WriteTo emits it. The code has no alternate-value code path, so there is no wrong-code case to reject as a negative |
| `RFC5549-4-6` | The Capability Length field is set to a variable value that is the length of the Capability Value field (which follows). (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L28). **negative:** `unit/verify` [`TestRFC8950CapabilityLengthPastTheValue`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L58) |
| `RFC5549-4-7` | The Capability Value field has the following format: (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L29). **negative:** `unit/verify` [`TestRFC8950CapabilityValueNotWholeTriples`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L75) |
| `RFC5549-3-1` | The BGP speaker receiving the advertisement MUST use the Length of Next Hop Address field to determine which network-layer protocol the next hop address belongs to (§3) | MUST | 3 | **positive:** `unit/verify` [`TestParseMPReachNLRI_ExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L366). **positive:** `unit/verify` [`TestParseMPReachNLRI_ExtendedNextHop_DualStack`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L471). **positive:** `unit/verify` [`TestParseMPReachNLRI_ExtendedNextHop_VPN`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L424). **negative:** `unit/verify` [`TestParseMPReachNLRI_InvalidNextHopLength`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L518) |
| `RFC5549-5-1` | When a next hop address needs to be passed along unchanged (e.g., as a Route Reflector (RR) would do), its encoding MUST NOT be changed. (§5) | MUST NOT | 5 - Operations | **positive:** `unit/verify` [`TestReactorForwardRRPreservesExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/forward_rr_test.go#L261). **negative:** no negative test. **{single-polarity}:** ze never changes an unchanged next hop from one address form to another, so no input gives a negative case. fwdReencodeMPAttributes (internal/component/bgp/reactor/forward_body.go) rewrites MP_REACH_NLRI only when the NLRI framing differs, and then writes the same addresses in the same form, with a zero RD before each for SAFI 128. The link-local address is decided apart: applyEgressNextHopScope (forward_next_hop.go) adds or removes it by the common-subnet condition of RFC 2545 Section 3, so the length of the field can change. That is ze's reading of this sentence, which RFC 5549 does not settle: it binds the form of the address, not whether a link-local address follows. TestReactorForwardRRPreservesExtendedNextHop proves a 16-octet next hop reflected byte-identical |
| `RFC5549-4-4` | A BGP speaker MUST only advertise to a BGP peer the IPv4 or VPN-IPv4 NLRI with an IPv6 Next Hop if the BGP speaker has first ascertained via BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4) | MUST | 4 - Use of BGP Capability Advertisement | **positive:** `unit/verify` [`TestCanUseNextHopFor_ExtendedNH`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1286). **positive:** `unit/verify` [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L46). **positive:** `unit/verify` [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L40). **negative:** `unit/verify` [`TestCanUseNextHopFor_CrossFamilyNoCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1317). **negative:** `unit/verify` [`TestCanUseNextHopFor_NilSendCtx`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1338). **negative:** `unit/verify` [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L47). **negative:** `unit/verify` [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L41) |
| `RFC5549-5-2` | By default, if a particular BGP session is running over IPvx (where IPvx is IPv4 or IPv6), and if the BGP speaker sending an update is putting its own address in as the next hop, then the next hop address SHOULD be specified as an IPvx address, using the encoding rules specified in the AFI/SAFI definition of the NLRI being updated. (§5) | SHOULD | 5 - Operations | **positive:** no positive test. **negative:** no negative test |
| `RFC5549-4-5` | The Extended Next Hop Encoding capability MAY be dynamically updated through the use of the Dynamic Capability capability and associated mechanisms defined in [DYN-CAP]. (§4) | MAY | 4 - Use of BGP Capability Advertisement | **positive:** no positive test. **negative:** no negative test |
| `RFC5549-5-3` | This default behavior may be overridden by policy. (§5) | MAY | 5 - Operations | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 5549 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5549-4-1`](#rfc5549-4-1)

A BGP speaker MUST only advertise to a BGP peer the IPv4 or VPN-IPv4 NLRI with an IPv6 Next Hop if the BGP speaker has first ascertained via BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 5549 Section 4 (obsoleted and restated by RFC8950-4-1) after doc-comment period cleanup in TestNegotiateExtendedNextHop and TestNegotiateExtendedNextHopMismatch. TestNegotiateExtendedNextHop and TestNegotiateExtendedNextHopMismatch verify capability intersection and remote-absence refusal in capability.Negotiate; TestCanUseNextHopFor_ExtendedNH and TestCanUseNextHopFor_CrossFamilyNoCap pin Peer.canUseNextHopFor; TestRFC8950IPv6NextHopFollowsTheNegotiatedPair and TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair isolate per-pair licensing across <1,1,2> and <1,128,2> for both next-hop self and explicit IPv6 next hops (refusing the unnegotiated pair or absent capability with ErrNextHopIncompatible and asserting zero wire UPDATEs on live AnnounceNLRIBatch for IPv4 unicast), backed by verified mutant discrimination records on internal/component/bgp/reactor/peer.go::canUseNextHopFor. VPN-IPv4 assertions stay at Peer.resolveNextHop, and forwarding-rail withholding is verified under the superseding RFC8950-4-1.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCanUseNextHopFor_CrossFamilyNoCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1314) | unit/verify | not verified |
| negative | [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L45) | unit/verify | mutant, verified |
| negative | [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L39) | unit/verify | mutant, verified |
| negative | [`TestNegotiateExtendedNextHopMismatch`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L367) | unit/verify | not verified |
| positive | [`TestCanUseNextHopFor_ExtendedNH`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1283) | unit/verify | not verified |
| positive | [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L44) | unit/verify | mutant, verified |
| positive | [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L38) | unit/verify | mutant, verified |
| positive | [`TestNegotiateExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/negotiated_test.go#L328) | unit/verify | not verified |

### [`RFC5549-4-2`](#rfc5549-4-2)

A BGP speaker that wishes to advertise to a BGP peer an IPv6 Next Hop for IPv4 NLRI or for VPN-IPv4 NLRI as per this specification MUST use the Capability Advertisement procedures defined in [RFC5492] with the Extended Next Hop Encoding Capability to establish whether its peer supports this for the NLRI AFI/SAFI pair(s) of interest. (§4)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Independent re-audit against RFC 5549 Section 4 (obsoleted and restated by RFC8950-4-2) after doc-comment period cleanup in TestExtendedNextHopRoundTrip: remains weak. None of the three tagged positive tests (TestExtendedNextHopCapability, TestExtendedNextHopRoundTrip, TestRFC8950PeerSupportDecidedPerPair) varies the peer's advertised capability: the first two exercise standalone TLV Parse/WriteTo without calling Negotiate or RFC 5492 Optional Parameter Type 2 framing (and TestExtendedNextHopRoundTrip omits checking two of the six tuple fields), while TestRFC8950PeerSupportDecidedPerPair supplies identical <1,1,2> and <1,128,2> lists for both local and remote. If internal/core/bgp/capability/negotiated.go::negotiateExtendedNextHop ignored remote and copied local tuples unconditionally, all three tagged tests would still pass (the lone mutant record only mutates SAFI to SAFIUnicast). The row's {single-polarity: positive} annotation improperly waives the peer-absence/mismatch negative that RFC8950-4-2 tests via TestRFC8950PeerWithoutThePairGetsNoIPv6NextHop and TestNegotiateExtendedNextHopMismatch.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestExtendedNextHopCapability`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L558) | unit/verify | not verified |
| positive | [`TestExtendedNextHopRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L592) | unit/verify | not verified |
| positive | [`TestRFC8950PeerSupportDecidedPerPair`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_extnh_negotiation_test.go#L62) | unit/verify | mutant, verified |

### [`RFC5549-4-3`](#rfc5549-4-3)

o The Capability Code field MUST be set to 5 (which indicates the Extended Next Hop Encoding capability). (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 5549 Section 4 (obsoleted and restated by RFC8950-4-3) after doc-comment period cleanup in TestExtendedNextHopRoundTrip. TestRFC8950CapabilityEncodingOctets compares ExtendedNextHop.WriteTo output byte-for-byte against literal Capability Code 0x05 (plus length 0x0c and two 6-octet triples), TestExtendedNextHopCapability parses a raw 0x05 TLV through capability.Parse into *ExtendedNextHop, and TestExtendedNextHopRoundTrip verifies encoder/parser agreement, backed by verified mutant discrimination records on internal/core/bgp/capability/capability.go::ExtendedNextHop.WriteTo (CodeExtendedNextHop -> Code(4)). The {single-polarity: positive} annotation holds because CodeExtendedNextHop = 5 is a fixed constant with no alternate-code branch.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestExtendedNextHopCapability`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L561) | unit/verify | not verified |
| positive | [`TestExtendedNextHopRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L596) | unit/verify | mutant, verified |
| positive | [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L25) | unit/verify | mutant, verified |

### [`RFC5549-4-6`](#rfc5549-4-6)

The Capability Length field is set to a variable value that is the length of the Capability Value field (which follows). (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8950CapabilityLengthPastTheValue`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L58) | unit/verify | mutant, verified |
| positive | [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L28) | unit/verify | mutant, verified |

### [`RFC5549-4-7`](#rfc5549-4-7)

The Capability Value field has the following format: (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8950CapabilityValueNotWholeTriples`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L75) | unit/verify | mutant, verified |
| positive | [`TestRFC8950CapabilityEncodingOctets`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/rfc8950_capability_encoding_test.go#L29) | unit/verify | mutant, verified |

### [`RFC5549-3-1`](#rfc5549-3-1)

The BGP speaker receiving the advertisement MUST use the Length of Next Hop Address field to determine which network-layer protocol the next hop address belongs to (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestParseMPReachNLRI_InvalidNextHopLength`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L518) | unit/verify | mutant, verified |
| positive | [`TestParseMPReachNLRI_ExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L366) | unit/verify | mutant, verified |
| positive | [`TestParseMPReachNLRI_ExtendedNextHop_DualStack`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L471) | unit/verify | not verified |
| positive | [`TestParseMPReachNLRI_ExtendedNextHop_VPN`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/attribute/mpnlri_test.go#L424) | unit/verify | not verified |

### [`RFC5549-5-1`](#rfc5549-5-1)

When a next hop address needs to be passed along unchanged (e.g., as a Route Reflector (RR) would do), its encoding MUST NOT be changed. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment for RFC 5549 Section 5 (superseded by RFC8950-5-1). Comment-only cleanup in TestReactorForwardRRPreservesExtendedNextHop left every assertion intact: reflecting an IPv4 unicast route carrying a 16-octet IPv6 next hop in MP_REACH_NLRI from an iBGP RR client to a non-client through reactorForwardRS confirms reflection via ORIGINATOR_ID and CLUSTER_LIST injection and asserts byte-identical MP_REACH_NLRI (attrs[14]) and next-hop octets (4:20), backed by a verified mutant record on internal/component/bgp/reactor/forward_next_hop.go applyEgressNextHopScope. The {single-polarity: positive} annotation matches the producers (applyNextHopWireForBase returns on nhModeNone, fwdReencodeMPAttributes keeps next-hop address form when NLRI framing differs, applyEgressNextHopScope handles RFC 2545 Section 3 link-local scope separately, and egressNextHopLacksExtendedNextHop withholds from incapable peers instead of altering encoding); note that rrForward shares one EncodingContext so fwdReencodeMPAttributes is not exercised by this unit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestReactorForwardRRPreservesExtendedNextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/forward_rr_test.go#L261) | unit/verify | mutant, verified |

### [`RFC5549-4-4`](#rfc5549-4-4)

A BGP speaker MUST only advertise to a BGP peer the IPv4 or VPN-IPv4 NLRI with an IPv6 Next Hop if the BGP speaker has first ascertained via BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-24 (independent auditor, authored none of the change). RFC 5549 Section 4: "A BGP speaker MUST only advertise to a BGP peer the IPv4 or VPN-IPv4 NLRI with an IPv6 Next Hop if the BGP speaker has first ascertained via BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair." 238bdb62e9 (spec-refuse-instead-of-defaulting) changed nlri.NewINET to take an explicit has-path-id flag; the unit passes false where it passed path id 0, which already meant no ADD-PATH identifier, so the input, the route and every assertion are byte-for-byte the same (TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair, both tags). The refusal without the negotiated pair is unchanged. Verdict unchanged: enforced. Earlier judgement follows. Independently rejudged the same Section 4 MUST-only-advertise sentence, not an invented separate MUST NOT clause. Tagged explicit/self matrices distinguish 1/1, 1/128 and neither; canUseNextHopFor tests reject absent and nil capability state and permit the licensed tuple. The explicit API test aligns actual Session and Peer negotiated state and observes ErrNextHopIncompatible with no UPDATE for unlicensed unicast. Shared RFC8950 successor evidence covers forwarding and post-policy writer admission. The positive ExtNH tag now accurately names the MUST-only-advertise condition. Retain the duplicate/superseded disposition and renew the changed claim’s native record; the former panic binding is not selective semantic proof.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCanUseNextHopFor_CrossFamilyNoCap`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1317) | unit/verify | not verified |
| negative | [`TestCanUseNextHopFor_NilSendCtx`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1338) | unit/verify | not verified |
| negative | [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L47) | unit/verify | mutant, verified |
| negative | [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L41) | unit/verify | mutant, verified |
| positive | [`TestCanUseNextHopFor_ExtendedNH`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/peer_test.go#L1286) | unit/verify | not verified |
| positive | [`TestRFC8950ExplicitIPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_a_rfc8950_explicit_nexthop_test.go#L46) | unit/verify | mutant, verified |
| positive | [`TestRFC8950IPv6NextHopFollowsTheNegotiatedPair`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8950_nexthop_pair_test.go#L40) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-rfcgate-6 phase 5, rfc5549 |
| Signed off | 2026-08-31 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc5549.txt |
| Source fingerprint | a4896c55c7192c94 |
| Record | standards/rfc/extraction/rfc5549.json |
| Mapped sentences | 6 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of This Memo, Copyright Notice, Abstract and Table of Contents. The Abstract restates the Introduction: MP-BGP lets the AFI/SAFI decide the network-layer protocol of the Next Hop, the IPv4 AFI/SAFI definitions provide only for an IPv4 Next Hop, and this document adds the IPv6 case. It states no obligation. |
| `1` | Introduction | 0 | reviewed | Introduction. Indicative prose: which AFI/SAFI pairs already let the Next Hop belong to another address family (<25/65> of L2VPN-SIG, <1/132> of RFC 4684), that RFC 4684 already decides the family from the Length of Next Hop Address field, that RFC 4798 and RFC 4659 solve IPv6 NLRI with an IPv4 Next Hop, and that no solution existed for IPv4 NLRI with an IPv6 Next Hop. The last paragraph states what this document adds. No sentence directs a speaker. |
| `2` | Requirements Language | 0 | reviewed | Requirements Language. The RFC 2119 key-words paragraph. It tells a reader how to read the other sections and binds no speaker, which is why the derivation excludes it from the site inventory. |
| `3` | not stated | 1 | reviewed | Extension of AFI/SAFI Definitions for the IPv4 Address Family. One capitalised MUST-level site, mapped below to RFC5549-3-1. The rest is value assignment written as a bullet list: AFI 1, SAFI 1, 2, 4 or 128, a Length of Next Hop Address of 16 or 32, and a Next Hop Address that is an IPv6 address optionally followed by the link-local IPv6 address. Those bullets carry no RFC 2119 level, and the Wire Formats and Decoding Rules tables of rfc/short/rfc5549.md hold the values. One bullet delegates rather than obliges: 'This field is to be constructed as per Section 3 of [RFC2545]', which is RFC 2545's obligation and carries its own summary. The closing note that RFC 4684 and L2VPN-SIG use the same length method is a comparison. RFC 8950 Section 3 replaces the 16-or-32 length for SAFI 128 with 24 or 48 and a zero Route Distinguisher; that successor obligation belongs to RFC8950-3-2 and is not stated here, so nothing of it is unsourced against this document. |
| `4` | Use of BGP Capability Advertisement | 4 | reviewed | Use of BGP Capability Advertisement. Four capitalised MUST-level sites: the RFC 5492 procedures (RFC5549-4-2), the lead-in to the field list (mapped below to RFC5549-4-6), Capability Code 5 (RFC5549-4-3), and the precondition that a speaker advertises an IPv6 Next Hop for IPv4 or VPN-IPv4 NLRI only after the Capability Advertisement has shown peer support (RFC5549-4-1). The lead-in's MUST binds all three bullets it introduces. A site maps one id, so the third bullet, 'The Capability Value field has the following format:', is the unsourced id RFC5549-4-7. The values this document allows in the triples (NLRI AFI 1, NLRI SAFI 1, 2, 4 or 128, Nexthop AFI 2) are value assignment, held by the Wire Formats and Constants tables of standards/rfc/short/rfc5549.md. Three sentences the site scan cannot see are scoping rather than obligations: that this document does not propose the capability for any other combination, that new AFI/SAFIs are not expected to use it, and that the capability says how a Next Hop is encoded while the Multiprotocol Extensions capability of RFC 4760 decides whether the AFI/SAFI is allowed at all. Each is indicative, so section 2 gives it no normative level. The other two ids listed below are RFC5549-4-4, which repeats the sentence of RFC5549-4-1, and RFC5549-4-5, the MAY that ends the section. |
| `5` | Operations | 1 | reviewed | Operations. One capitalised MUST-level site, mapped below to RFC5549-5-1. The two remaining directives are the SHOULD to give the next hop as an IPvx address when the session runs over IPvx and the speaker puts its own address in, and the MAY that policy overrides that default. Both are the unsourced ids below. The closing sentences state a consequence rather than an obligation: an RR client that cannot handle an encoding, as determined by the BGP Capability Advertisement, does not get the NLRI, and sound routing in some designs needs every RR client to handle whatever encodings any of them generate. |
| `6` | Usage Examples | 0 | reviewed | Usage Examples. A heading with no text of its own. Sections 6.1 and 6.2 carry the two examples. |
| `6.1` | IPv4 over IPv6 Core | 0 | reviewed | IPv4 over IPv6 Core. An illustrative encoding for the interconnection of IPv4 islands over an IPv6 backbone as described in MESH-FMWK: AFI 1, SAFI 1, Length of Next Hop Network Address 16 or 32, an IPv6 Next Hop, IPv4 routes as NLRI, and the capability triple <NLRI AFI 1, NLRI SAFI 1, Nexthop AFI 2>. Written as 'may be used' and 'would include', so it directs no speaker; the values repeat sections 3 and 4. |
| `6.2` | IPv4 VPN over IPv6 Core | 0 | reviewed | IPv4 VPN over IPv6 Core. The same illustrative shape for SAFI 128: Length of Next Hop Network Address 16 or 32, an IPv6 Next Hop, IPv4-VPN routes as NLRI, and the capability triple <NLRI AFI 1, NLRI SAFI 128, Nexthop AFI 2>. No directive. This is the section Erratum ID 5253 reports, because a VPN-IPv4 Next Hop carries an 8-octet Route Distinguisher and the lengths given here leave no room for one; RFC 8950 Section 2 answers the erratum with 24 or 48. The Errata section of standards/rfc/short/rfc5549.md records the erratum and how RFC 8950 settles it. NextHopProfile.DecodeNextHops (internal/core/bgp/attribute/mpnexthop.go) still decodes 16 and 32 beside the 24 and 48 of RFC 8950, but a session refuses them: validateMPReachNextHop (internal/component/bgp/message/rfc7606.go) answers a session reset. |
| `7` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records the allocation of Capability Code 5 for the Extended Next Hop Encoding capability from the IETF Review range of RFC 5226. Binds IANA, not a speaker. The value itself is an obligation on a speaker only through RFC5549-4-3, which site 4:3 maps. |
| `8` | Security Considerations | 0 | reviewed | Security Considerations. States that the document raises no security issue beyond BGP-4 and the Multiprotocol Extensions, and that the IPv6 Next Hop Address can be an IPv4-mapped IPv6 address of RFC 4291. The last sentence addresses the network operator who configures next-hop security checks, states no capitalised keyword, and directs no speaker. |
| `9` | Acknowledgments | 0 | skipped (acknowledgements) | Acknowledgments. Thanks Yakov Rekhter, Pranav Mehta and John Scudder. No obligation. |
| `10` | References | 0 | skipped (references) | References. A heading whose two lists are sections 10.1 and 10.2. |
| `10.1` | not stated | 0 | skipped (references) | Normative References: RFC 2119, RFC 2545, RFC 3107, RFC 4291, RFC 4364, RFC 4760 and RFC 5492. |
| `10.2` | not stated | 0 | skipped (references) | Informative References: DYN-CAP, L2VPN-SIG, MESH-FMWK, RFC 4659, RFC 4684, RFC 4798, RFC 4925 and RFC 5226. The unnumbered Authors' Addresses that closes the document falls into this section, because the derivation opens a section only on a numbered heading at column 0. Neither states an obligation. |

### Excluded sentences

The review of RFC 5549 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

RFC 5549 is obsoleted by RFC 8950.

| Requirement | Disposition | Now stated at | Reason |
|---|---|---|---|
| [`RFC5549-4-1`](#rfc5549-4-1) A BGP speaker MUST only advertise to a BGP peer the IPv4 or VPN-IPv4 NLRI with an IPv6 Next Hop if the BGP speaker has first ascertained via BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4) | restated | RFC8950-4-1 | RFC 8950 Section 4 states the same obligation in nearly the same words, that a speaker MUST only advertise IPv4 or VPN-IPv4 NLRI with an IPv6 next hop to a peer that has advertised the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair |
| [`RFC5549-4-2`](#rfc5549-4-2) A BGP speaker that wishes to advertise to a BGP peer an IPv6 Next Hop for IPv4 NLRI or for VPN-IPv4 NLRI as per this specification MUST use the Capability Advertisement procedures defined in [RFC5492] with the Extended Next Hop Encoding Capability to establish whether its peer supports this for the NLRI AFI/SAFI pair(s) of interest. (§4) | restated | RFC8950-4-2 | RFC 8950 Section 4 keeps the RFC 5492 Capability Advertisement procedures unchanged as the way to determine peer support |
| [`RFC5549-4-3`](#rfc5549-4-3) o The Capability Code field MUST be set to 5 (which indicates the Extended Next Hop Encoding capability). (§4) | restated | RFC8950-4-3 | RFC 8950 Section 4 keeps Capability Code 5, and its Section 7 records that IANA moved the registration of that code point to RFC 8950 |
| [`RFC5549-4-6`](#rfc5549-4-6) The Capability Length field is set to a variable value that is the length of the Capability Value field (which follows). (§4) | restated | RFC8950-4-4 | RFC 8950 Section 4 keeps the sentence and the lead-in that binds it |
| [`RFC5549-4-7`](#rfc5549-4-7) The Capability Value field has the following format: (§4) | restated | RFC8950-4-5 | RFC 8950 Section 4 keeps the list of triples and the lead-in that binds it |
| [`RFC5549-3-1`](#rfc5549-3-1) The BGP speaker receiving the advertisement MUST use the Length of Next Hop Address field to determine which network-layer protocol the next hop address belongs to (§3) | restated | RFC8950-3-1 | RFC 8950 Section 3 keeps the Length of Next Hop Address field as the field that tells a receiver which network-layer protocol the next-hop address belongs to. The lengths differ for SAFI 128: RFC 5549 uses 16 or 32, RFC 8950 uses 24 or 48 |
| [`RFC5549-5-1`](#rfc5549-5-1) When a next hop address needs to be passed along unchanged (e.g., as a Route Reflector (RR) would do), its encoding MUST NOT be changed. (§5) | restated | RFC8950-5-1 | RFC 8950 Section 5 keeps the sentence with only a hyphen added |
| [`RFC5549-4-4`](#rfc5549-4-4) A BGP speaker MUST only advertise to a BGP peer the IPv4 or VPN-IPv4 NLRI with an IPv6 Next Hop if the BGP speaker has first ascertained via BGP Capability Advertisement that the BGP peer supports the Extended Next Hop Encoding capability for the relevant AFI/SAFI pair. (§4) | restated | RFC8950-4-1 | this row repeats the Section 4 sentence of RFC5549-4-1, which RFC 8950 states once, as RFC8950-4-1 |
| [`RFC5549-5-2`](#rfc5549-5-2) By default, if a particular BGP session is running over IPvx (where IPvx is IPv4 or IPv6), and if the BGP speaker sending an update is putting its own address in as the next hop, then the next hop address SHOULD be specified as an IPvx address, using the encoding rules specified in the AFI/SAFI definition of the NLRI being updated. (§5) | restated | RFC8950-5-2 | RFC 8950 Section 5 keeps the default that a speaker putting its own address in as the next hop over an IPvx session SHOULD use an IPvx address |
| [`RFC5549-4-5`](#rfc5549-4-5) The Extended Next Hop Encoding capability MAY be dynamically updated through the use of the Dynamic Capability capability and associated mechanisms defined in [DYN-CAP]. (§4) | dropped | not stated | RFC 8950 states no dynamic-capability permission. RFC 5549 Section 4 ends with a MAY to update the Extended Next Hop Encoding capability through the Dynamic Capability capability of the expired draft-ietf-idr-dynamic-cap, and RFC 8950 Section 4 ends instead with the paragraph that the capability does not influence whether an AFI/SAFI is allowed. The permission is gone, so no successor obligation exists to point at |
| [`RFC5549-5-3`](#rfc5549-5-3) This default behavior may be overridden by policy. (§5) | restated | RFC8950-5-3 | RFC 8950 Section 5 keeps the sentence that the default next-hop address family behavior may be overridden by policy |
