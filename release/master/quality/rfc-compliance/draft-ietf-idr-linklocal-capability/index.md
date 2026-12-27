# DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY - Link-Local Next Hop Capability for BGP

Link-local next-hop capability code 77. Every requirement listed for DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 13 | of 15 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 15 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 15 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 15 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 59 | 59 of 59 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 2 | of 15 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 15 | of 15 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 15 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 15 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 15 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 15 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 15 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 15 | of 27 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 15 mandatory requirements: they add up to 15. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | Link-local next-hop capability code 77 |
| Automatic checks | Included |
| Requirements | 27 |
| Mandatory requirements (MUST level) | 15 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 2 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 59 |
| Tests linked to requirements | 59 |
| Recorded audit verdicts | 15 |
| Fault test records | 59 |
| Summary | `standards/rfc/short/draft-ietf-idr-linklocal-capability.md` |
| Requirement table | `standards/rfc/requirements/draft-ietf-idr-linklocal-capability.md` |
| RFC text | `standards/rfc/drafts/draft-ietf-idr-linklocal-capability.txt` |

## Automatic checks

Included in automatic checks: Link-Local Next Hop capability for BGP (code 77): fifteen MUST-level requirements; those of Sections 3 to 6 are conditioned by Section 2 on the capability being negotiated. Ze advertises the capability (extractLLNHCapabilities, internal/component/bgp/plugins/llnh/llnh.go), parses it back as a typed capability (parseCapability, internal/core/bgp/capability/capability.go) and records what it negotiated to (Negotiate, internal/core/bgp/capability/negotiated.go), which is the Section 2 condition every other procedure reads. 3-1 and 5-1 are met on the send side: Peer.linkLocalOnlyNextHopPermitted (internal/component/bgp/reactor/peer.go) admits a link-local next hop only where the session may carry the 16-octet form, and buildMPReach (internal/component/bgp/message/update_build.go) writes that address alone in 16 octets, or the global-then-link-local pair in 32. 4-5 and 4-6 are met on the reflection path: egressNextHopIsLinkLocalOnly (internal/component/bgp/reactor/forward_next_hop.go) classifies the field about to be written and sameLinkLayerSegment (internal/component/bgp/reactor/link_scope.go) answers the segment half, so forwardUpdateCore either sends the rewrite applyFactsNextHop recorded or withholds the announcement. 3-2 is met by the RFC 2545 32-octet path; 4-2 and 4-8 are met because a link-local is appended only when the peer shares a connected subnet. 4-1, 4-4, 4-7 and 4-9 are met because a route whose next hop has no wire form is refused rather than encoded, and 4-3 because a route reachable through the speaker carries the speaker's own link-local toward a one-hop peer. 6-1 is met on the receive side: on a session that negotiated the capability, validateLinkLocalNextHopPair (internal/component/bgp/message/rfc7606_linklocal.go), called from the RFC 7606 attribute walk, makes a 32-octet Next Hop field that is not a Global (or ::) followed by a Link-Local, nor two Link-Locals, treat-as-withdraw. One MUST-level requirement stays outstanding and carries a `{gap}` on its checklist line: 1-2, the Section 1 interface association (row added 2026-10-01, standards/rfc/corrections/draft-ietf-idr-linklocal-capability.md). 4-15, the second condition of the 4-3 sentence (split 2026-10-01, standards/rfc/corrections/draft-ietf-idr-linklocal-capability.md), is a gap in proof: RFC 4271 Section 5.1.3 forbids the route it would apply to, ze withholds it on every rail, and no test carries the requirement.

## Published support status

**Area:** Link-local next-hop capability code 77

**Test verification:** 13 of 15 MUST proven

**Evidence:** unit 13

**Unmet:** DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-2, DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 13 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 2 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **15** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (13):** [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-3-1`](#draft-ietf-idr-linklocal-capability-3-1), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-3-2`](#draft-ietf-idr-linklocal-capability-3-2), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-1`](#draft-ietf-idr-linklocal-capability-4-1), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-2`](#draft-ietf-idr-linklocal-capability-4-2), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-3`](#draft-ietf-idr-linklocal-capability-4-3), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-4`](#draft-ietf-idr-linklocal-capability-4-4), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-5`](#draft-ietf-idr-linklocal-capability-4-5), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-6`](#draft-ietf-idr-linklocal-capability-4-6), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-7`](#draft-ietf-idr-linklocal-capability-4-7), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-8`](#draft-ietf-idr-linklocal-capability-4-8), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-9`](#draft-ietf-idr-linklocal-capability-4-9), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-5-1`](#draft-ietf-idr-linklocal-capability-5-1), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-6-1`](#draft-ietf-idr-linklocal-capability-6-1)

**Annotated (including scoped evidence) (2):** [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-2`](#draft-ietf-idr-linklocal-capability-1-2), [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15`](#draft-ietf-idr-linklocal-capability-4-15)

## Figures

- **MUST bar**: Ze verified 13, Not built 2
- **Overview bar**: Ze MUST verified 13, SHOULD verified 1, Not assessed 11, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 15 |
| MUST rows kept (the MUST bar) | 15 |
| Ze verified | 13 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 2 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 12 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 11 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/draft-ietf-idr-linklocal-capability.json](../../../../../data/rfc/draft-ietf-idr-linklocal-capability.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-1` | BGP speakers SHOULD NOT advertise a route whose Next Hop is a Link-Local address that is in the tentative state (Section 5.4 of [RFC4862]); this applies both to a first-party Next Hop (the speaker's own Link-Local address) and to a third-party Next Hop re-advertised from another peer. (§1) | SHOULD NOT | 1 - Walked 2026-10-01 (R58(c)) | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-2` | Since IPv6 Link-Local addresses are not required to be globally unique, implementations must ensure that they are strictly associated with a specific interface. (§1) | MUST | 1 - Walked 2026-10-01 (R58(c)) | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze keeps no interface with a Link-Local next hop. A received next hop becomes a bare address (mpNextHopAddr, internal/component/bgp/plugins/rib/rib_bestchange.go, parses the 16 octets and attaches no zone from the session's interface, so an fe80::/10 next hop names no link), and the best path the RIB publishes carries no interface for sysrib to hand the FIB (sysrib's nextHopInterface is filled only from a producer that names one, internal/component/sysrib/sysrib.go; the BGP best-change event names none). On the send side the address Ze writes is the configured `session link-local` leaf, which nothing ties to the interface the session runs over. The strict association the sentence asks for is not implemented on either side |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-2-1` | A BGP speaker that is willing to use (send and receive) IPv6 Link- Local-only next hops SHOULD advertise the Link-Local Next Hop Capability to its peers only when: 1. It is capable of sending IPv6 Link-Local-only next hops for a route. 2. IPv6 Link-Local neighbors are associated with interfaces as part of their configuration to assist in determining the interface scope of received IPv6 Link-Local-only next hops. (§2) | SHOULD | 2 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-3-1` | If an implementation intends to send a single IPv6 Link-Local forwarding address in the Next Hop field of the MP_REACH_NLRI, it MUST set the length of the Next Hop field to 16 and include only the IPv6 Link-Local address in the Next Hop field. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestLinkLocalOnlyNextHopFieldIsSixteenOctets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L87). **negative:** `unit/verify` [`TestLinkLocalNextHopWithAGlobalIsNotSentAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L118) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-3-2` | If an implementation intends to send both a IPv6 Global and Link- Local forwarding address in the Next Hop field of the MP_REACH_NLRI, it MUST set the length of the Next Hop field to 32 and include both the IPv6 Global and Link-Local addresses in the Next Hop field. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestLinkLocalBothAddressesSetTheWireLengthOctetToThirtyTwo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L157). **positive:** `unit/verify` [`TestLinkLocalBothAddressesUseThirtyTwoOctets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L50). **negative:** `unit/verify` [`TestLinkLocalSingleAddressKeepsSixteenOctets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L63). **negative:** `unit/verify` [`TestLinkLocalSingleAddressSetsTheWireLengthOctetToSixteen`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L181) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-1` | If, after completing these procedures, there are no IPv6 next hop addresses included in the next hop, the BGP route MUST not be advertised to its peer. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L81). **positive:** `unit/verify` [`TestLinkLocalRouteWithNoNextHopIsNotAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L70). **negative:** `unit/verify` [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L85). **negative:** `unit/verify` [`TestLinkLocalRouteWithANextHopIsAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L83) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-2` | If the internal peer is more than one IP hop away, the BGP speaker MUST NOT include a Link-Local IPv6 next hop. (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestLinkLocalNotIncludedForPeerMoreThanOneHopAway`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L75). **positive:** `unit/verify` [`TestLinkLocalReceivedPairStrippedForMultihopInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L156). **negative:** `unit/verify` [`TestLinkLocalIncludedForPeerOneHopAway`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L86). **negative:** `unit/verify` [`TestLinkLocalReceivedPairStrippedForMultihopInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L159) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-3` | If the route is directly connected to the speaker, or if the interface address of the router through which the announced network is reachable for the speaker is the internal peer's address, the next hop MUST include its own Link- Local IPv6 address. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestLinkLocalCapabilityAcceptedWithLinkLocalAddress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/llnh/draft_ietf_idr_linklocal_capability_llnh_refusal_test.go#L104). **positive:** `unit/verify` [`TestLinkLocalOwnAddressIncludedForDirectlyConnectedOriginatedRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L85). **positive:** `unit/verify` [`TestLinkLocalOwnAddressIncludedForRouteReachableThroughTheSpeaker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L137). **positive:** `unit/verify` [`TestLinkLocalOwnAddressIncludedUnderAutoLocalAddress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L168). **negative:** `unit/verify` [`TestLinkLocalCapabilityRefusedWithoutLinkLocalAddress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/llnh/draft_ietf_idr_linklocal_capability_llnh_refusal_test.go#L75). **negative:** `unit/verify` [`TestLinkLocalOwnAddressNotIncludedForRouteThroughAnotherRouter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L107). **negative:** `unit/verify` [`TestLinkLocalOwnAddressNotInsertedWhenAnotherRouterIsTheNextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L195) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-4` | If, after evaluating the above procedures, there are no IPv6 next hops included with the route, the route MUST NOT be announced to the remote BGP speaker. (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L87). **positive:** `unit/verify` [`TestLinkLocalRouteWithNoNextHopIsNotAnnouncedToAnInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L96). **negative:** `unit/verify` [`TestLinkLocalRouteWithANextHopIsAnnouncedToAnInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L105) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-5` | A Route Reflector (RR) reflecting a route with a link-local-only next hop MUST NOT advertise that route to a client unless the client shares the same link-layer segment as the original advertiser. (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestReflectedLinkLocalOnlyRouteIsWithheldFromAClientOffTheSegment`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L224). **negative:** `unit/verify` [`TestReflectedLinkLocalOnlyRouteIsWithheldFromAClientOffTheSegment`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L233) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-6` | For all other clients, the RR MUST either rewrite the next hop to its own address (next-hop-self) or consider the route ineligible for advertisement to that specific peer. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestReflectedLinkLocalOnlyRouteIsRewrittenOrIneligibleForOtherClients`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L317). **negative:** `unit/verify` [`TestReflectedGlobalNextHopRouteIsNeitherRewrittenNorWithheld`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L347) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-7` | If no next hops are included, the route MUST NOT be announced (treat-as- withdraw). (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestLinkLocalRouteWithNoNextHopIsNotAnnouncedToAnExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L117). **positive:** `unit/verify` [`TestNextHopSelfWithheldRouteServerWithdraws`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L194). **negative:** `unit/verify` [`TestLinkLocalRouteWithANextHopIsAnnouncedToAnExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L126) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-8` | When sending a message to an external peer X, and the peer is multiple IP hops away from the speaker (aka "multihop EBGP"): * Link-Local IPv6 next hops MUST NOT be included. (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestDraftBareLinkLocalPolicyMultihopCached`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L32). **positive:** `unit/verify` [`TestDraftBareLinkLocalPolicyMultihopNative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L39). **positive:** `unit/verify` [`TestDraftBareLinkLocalReceivedMultihopCached`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L18). **positive:** `unit/verify` [`TestDraftBareLinkLocalReceivedMultihopNative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L25). **positive:** `unit/verify` [`TestLinkLocalNotIncludedForMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L97). **positive:** `unit/verify` [`TestLinkLocalReceivedPairStrippedForMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L110). **positive:** `unit/verify` [`TestLinkLocalRouteServerStripsReceivedPairForMultihopClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L232). **negative:** `unit/verify` [`TestDraftBareLinkLocalAttachedCached`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L46). **negative:** `unit/verify` [`TestDraftBareLinkLocalAttachedNative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L53). **negative:** `unit/verify` [`TestLinkLocalIncludedForDirectlyAttachedExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L110). **negative:** `unit/verify` [`TestLinkLocalReceivedPairKeptForDirectlyAttachedExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L142). **negative:** `unit/verify` [`TestLinkLocalRouteServerKeepsReceivedPairForAttachedClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L263) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-9` | If a Global IPv6 next hop is not included, the route MUST NOT be advertised to the external peer (treat-as-withdraw). (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestLinkLocalOnlyRouteServerWithdrawnFromMultihopClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L125). **positive:** `unit/verify` [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L89). **positive:** `unit/verify` [`TestLinkLocalRouteWithNoGlobalNextHopIsNotAdvertisedToAMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L137). **negative:** `unit/verify` [`TestLinkLocalOnlyRouteServerWithdrawnFromMultihopClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L128). **negative:** `unit/verify` [`TestLinkLocalRouteWithAGlobalNextHopIsAdvertisedToAMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L151) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-10` | When sending a message to an internal peer, if the route is not locally-originated, the BGP speaker SHOULD NOT modify the Global IPv6 next hop, if one is present, unless it has been explicitly configured to announce its own IP address as the next hop. (§4) | SHOULD NOT | 4 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-11` | To aid troubleshooting in such deployments, implementations SHOULD log this suppression, or otherwise expose it through operator notification (e.g., via BMP or YANG telemetry), so that unexpected reachability gaps can be detected. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-12` | If the external peer is one IP hop away, the announcing BGP speaker SHOULD include a Link-Local IPv6 next hop. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-13` | If a BGP speaker receives a route with a link-local-only next hop, the route SHOULD be considered unusable for forwarding, consistent with the next-hop resolvability requirements described in [RFC4271]. (§4) | SHOULD | 4 | **positive:** `unit/verify` [`TestLinkLocalOnlyNextHopFromMultihopPeerIsUnusable`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_receive_offlink_test.go#L360). **negative:** `unit/verify` [`TestLinkLocalOnlyNextHopFromMultihopPeerIsUnusable`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_receive_offlink_test.go#L361) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-14` | By default, the BGP speaker SHOULD use the Global IPv6 address of the interface that the speaker uses in the next hop to establish the BGP connection to peer X. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15` | if the interface address of the router through which the announced network is reachable for the speaker is the internal peer's address, the next hop MUST include its own Link- Local IPv6 address. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: internal/component/bgp/reactor/forward_next_hop.go::originatedNextHopIsPeerOwn and egressNextHopIsPeerOwn meet it, since ze withholds on every rail a route whose next hop is the internal peer's own address (RFC 4271 Section 5.1.3 forbids sending it), so the antecedent never reaches the wire; no test asserts it under this requirement (the untagged TestLinkLocalSecondConditionNeverReachesTheWire, internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go, shows the route withheld), and the directly-connected condition of the same sentence stays under DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-3 |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-5-1` | When this combination has not been negotiated, a sender MUST follow the rules in Section 3 of [RFC8950] and encode the Next Hop as 32 octets. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestIPv4NLRINextHopIsThirtyTwoOctetsWithoutTheCombination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L141). **negative:** `unit/verify` [`TestIPv4NLRILinkLocalOnlyNextHopNeedsTheCombination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L173) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-6-1` | If the Next Hop field is malformed, the implementation MUST handle the malformed UPDATE message using the approach of "treat-as- withdraw", as described in section 7.3 of [RFC7606]. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestLinkLocalCapabilityWellFormedThirtyTwoOctet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/draft_ietf_idr_linklocal_capability_malformed_test.go#L89). **positive:** `unit/verify` [`TestRFC2545ReceivedPairFirstAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L658). **positive:** `unit/verify` [`TestRFC2545ReceivedPairSecondAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L233). **negative:** `unit/verify` [`TestLinkLocalCapabilityMalformedThirtyTwoOctet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/draft_ietf_idr_linklocal_capability_malformed_test.go#L47). **negative:** `unit/verify` [`TestRFC2545EffectivePairPolicyAndMixedSibling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L731). **negative:** `unit/verify` [`TestRFC2545ReceivedPairFirstAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L657). **negative:** `unit/verify` [`TestRFC2545ReceivedPairSecondAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L232) |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-6-2` | Receivers SHOULD use the second Link-Local IPv6 address for forwarding, because the second slot is the position that carries the Link-Local address in the conforming Global-then-Link-Local layout defined by [RFC2545], and thus is the value the sender most likely intended as the Link-Local next hop. (§6) | SHOULD | 6 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-6-3` | If the Next Hop field is properly formed, but the IPv6 Link-Local next hop is not reachable (as determined by an examination of the IPv6 neighbor table), the route SHOULD be considered unusable for forwarding purposes, in accordance with the next hop resolvability conditions described in [RFC4271]. (§6) | SHOULD | 6 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-7-1` | Implementations SHOULD support BGP Add- Path [RFC7911] and Extended Next-Hop Encoding [RFC8950] to ensure full path utilization in IPv4-over-IPv6 underlays. (§7) | SHOULD | 7 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-7-2` | Implementations SHOULD provide specific telemetry via the BGP Monitoring Protocol (BMP) [RFC7854] or a BGP YANG model (e.g., [I-D.ietf-idr-bgp-model]) to expose the state of link-local capability negotiation. (§7) | SHOULD | 7 | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-7-3` | implementations SHOULD treat a change in the local Link-Local address as a session reset rather than as a graceful restart event. (§7) | SHOULD | 7 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-2`](#draft-ietf-idr-linklocal-capability-1-2) Since IPv6 Link-Local addresses are not required to be globally unique, implementations must ensure that they are strictly associated with a specific interface. (§1) | {gap}, no test | Ze keeps no interface with a Link-Local next hop. A received next hop becomes a bare address (mpNextHopAddr, internal/component/bgp/plugins/rib/rib_bestchange.go, parses the 16 octets and attaches no zone from the session's interface, so an fe80::/10 next hop names no link), and the best path the RIB publishes carries no interface for sysrib to hand the FIB (sysrib's nextHopInterface is filled only from a producer that names one, internal/component/sysrib/sysrib.go; the BGP best-change event names none). On the send side the address Ze writes is the configured `session link-local` leaf, which nothing ties to the interface the session runs over. The strict association the sentence asks for is not implemented on either side |
| [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15`](#draft-ietf-idr-linklocal-capability-4-15) if the interface address of the router through which the announced network is reachable for the speaker is the internal peer's address, the next hop MUST include its own Link- Local IPv6 address. (§4) | {gap}, no test | gap in proof: internal/component/bgp/reactor/forward_next_hop.go::originatedNextHopIsPeerOwn and egressNextHopIsPeerOwn meet it, since ze withholds on every rail a route whose next hop is the internal peer's own address (RFC 4271 Section 5.1.3 forbids sending it), so the antecedent never reaches the wire; no test asserts it under this requirement (the untagged TestLinkLocalSecondConditionNeverReachesTheWire, internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go, shows the route withheld), and the directly-connected condition of the same sentence stays under DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-3 |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-2`](#draft-ietf-idr-linklocal-capability-1-2)

Since IPv6 Link-Local addresses are not required to be globally unique, implementations must ensure that they are strictly associated with a specific interface. (§1)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Independent re-audit at HEAD against draft-ietf-idr-linklocal-capability-06 Section 1: "Since IPv6 Link-Local addresses are not required to be globally unique, implementations must ensure that they are strictly associated with a specific interface." Verified both cited producers at HEAD: applyLinkLocal (updated in 7753acee57 only to wrap parse errors with peerRefusalf) still parses session link-local with netip.ParseAddr and binds it to no interface; mpNextHopAddr in rib_bestchange.go still returns a bare netip.Addr via parseNextHopAddr with no interface zone. The {gap} annotation remains accurate and no tests tag this row. Verdict remains unimplemented.

No test carries DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-2, so there is no linked test.

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-3-1`](#draft-ietf-idr-linklocal-capability-3-1)

If an implementation intends to send a single IPv6 Link-Local forwarding address in the Next Hop field of the MP_REACH_NLRI, it MUST set the length of the Next Hop field to 16 and include only the IPv6 Link-Local address in the Next Hop field. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a sender meaning to send one Link-Local address writes a field other than 16 octets, or adds another address. TestLinkLocalOnlyNextHopFieldIsSixteenOctets builds the UPDATE through resolveNextHop and BuildUnicast and asserts assert.Len(field, 16) and that the field equals fe80::1 alone; either defect turns it red. The negative TestLinkLocalNextHopWithAGlobalIsNotSentAlone shows the 16-octet form is keyed on one address (32 octets when a Global is also sent).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalNextHopWithAGlobalIsNotSentAlone`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L118) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOnlyNextHopFieldIsSixteenOctets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L87) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-3-2`](#draft-ietf-idr-linklocal-capability-3-2)

If an implementation intends to send both a IPv6 Global and Link- Local forwarding address in the Next Hop field of the MP_REACH_NLRI, it MUST set the length of the Next Hop field to 32 and include both the IPv6 Global and Link-Local addresses in the Next Hop field. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit at HEAD against draft-ietf-idr-linklocal-capability-06 Section 3: "If an implementation intends to send both a IPv6 Global and Link-Local forwarding address in the Next Hop field of the MP_REACH_NLRI, it MUST set the length of the Next Hop field to 32 and include both the IPv6 Global and Link-Local addresses in the Next Hop field." Commit 5ce0e3f767 only dropped the removed always-false prefixSIDAllowed parameter from peer.sendStaticRoutes calls in TestLinkLocalBothAddressesSetTheWireLengthOctetToThirtyTwo and TestLinkLocalSingleAddressSetsTheWireLengthOctetToSixteen. Both wire-level tests still assert exact MP_REACH_NLRI Next Hop length 32 (0x20) with global 2001:db8:1::1 + link-local fe80::1 vs length 16 (0x10) with lone third-party global 2001:db8:dead::9. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalSingleAddressSetsTheWireLengthOctetToSixteen`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L181) | unit/verify | revert, verified |
| negative | [`TestLinkLocalSingleAddressKeepsSixteenOctets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L63) | unit/verify | revert, verified |
| positive | [`TestLinkLocalBothAddressesSetTheWireLengthOctetToThirtyTwo`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L157) | unit/verify | revert, verified |
| positive | [`TestLinkLocalBothAddressesUseThirtyTwoOctets`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L50) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-1`](#draft-ietf-idr-linklocal-capability-4-1)

If, after completing these procedures, there are no IPv6 next hop addresses included in the next hop, the BGP route MUST not be advertised to its peer. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Sections 2 and 4: 'If, after completing these procedures, there are no IPv6 next hop addresses included in the next hop, the BGP route MUST not be advertised to its peer. Instead, treat-as-withdraw (Section 2 of [RFC7606]) is used.' Re-read all four tagged tests and shared helper llnhExternalPeer. The only code change in TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer and llnhExternalPeer replaced deleted PeerSettings.NextHopMode=NextHopUnchanged with ExportPolicyWithNextHop(..., policychain.BuiltinNextHopUnchanged), which precomputeNextHop folds statically to nhModeNone/nhSelfWithheld=false. Both internal and external multihop destinations still negotiate capability 77 (isolating the off-link gate from capability refusal) and are asserted to receive no MP_REACH next hop and the exact MP_UNREACH_NLRI for 2001:db8:7::/64 via egressNextHopWithheldWithSelf -> egressNextHopLinkLocalOnlyOffLink -> SetWithdraw, while the attached control in the same fan-out receives exact fe80::1. The two unchanged buildRIBRouteUpdate tests remain supplementary nil-vs-16-octet Global checks. Q1-Q4 satisfied; polarity pair intact. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalRouteWithANextHopIsAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L83) | unit/verify | revert, verified |
| negative | [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L85) | unit/verify | revert, verified |
| positive | [`TestLinkLocalRouteWithNoNextHopIsNotAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L70) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L81) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-2`](#draft-ietf-idr-linklocal-capability-4-2)

If the internal peer is more than one IP hop away, the BGP speaker MUST NOT include a Link-Local IPv6 next hop. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Section 4 item 1: 'If the internal peer is more than one IP hop away, the BGP speaker MUST NOT include a Link-Local IPv6 next hop.' Re-read all four tagged tests and helpers llnhFacts and llnhExternalPeer. TestLinkLocalReceivedPairStrippedForMultihopInternalPeer moved from []uint8{NextHopUnchanged, NextHopAuto} to []string{policychain.BuiltinNextHopUnchanged, policychain.BuiltinNextHopAuto}; for internal peers (PeerAS 65000, isEBGP=false), intentUsesSelf returns false for both modes, so applyEgressNextHopScope strips received fe80::9 for the multihop internal peer (asserting exact 16-octet Global alone) while preserving the exact 32-octet pair for the attached internal peer in the same fan-out. llnhFacts migrated NextHopSelf to setExportNextHopSelf(filterapi.Policy{}) with exportPolicy set on peerForwardFacts; precomputeNextHop + applyLinkLocalNextHop still keep nhModeSelfV6 with zero nhGlobalLL for off-link and upgrade to nhModeSelfV6LL with llnhLinkLocal for one-hop peers. Q1-Q4 satisfied; polarity pair intact. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalIncludedForPeerOneHopAway`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L86) | unit/verify | revert, verified |
| negative | [`TestLinkLocalReceivedPairStrippedForMultihopInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L159) | unit/verify | revert, verified |
| positive | [`TestLinkLocalNotIncludedForPeerMoreThanOneHopAway`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L75) | unit/verify | revert, verified |
| positive | [`TestLinkLocalReceivedPairStrippedForMultihopInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L156) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-3`](#draft-ietf-idr-linklocal-capability-4-3)

If the route is directly connected to the speaker, or if the interface address of the router through which the announced network is reachable for the speaker is the internal peer's address, the next hop MUST include its own Link- Local IPv6 address. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit at HEAD against draft-ietf-idr-linklocal-capability-06 Section 4 item 1: "If the route is directly connected to the speaker, or if the interface address of the router through which the announced network is reachable for the speaker is the internal peer's address, the next hop MUST include its own Link-Local IPv6 address." (Second disjunct remains separately tracked under 4-15 because RFC 4271 Section 5.1.3 withholds peer's own address.) Commit 5ce0e3f767 only dropped the removed always-false prefixSIDAllowed parameter from peer.sendStaticRoutes calls in TestLinkLocalOwnAddressIncludedForDirectlyConnectedOriginatedRoute and TestLinkLocalOwnAddressNotIncludedForRouteThroughAnotherRouter. All seven tagged tests across llnh and reactor keep their exact assertions and polarity pairs intact. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalCapabilityRefusedWithoutLinkLocalAddress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/llnh/draft_ietf_idr_linklocal_capability_llnh_refusal_test.go#L75) | unit/verify | revert, verified |
| negative | [`TestLinkLocalOwnAddressNotIncludedForRouteThroughAnotherRouter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L107) | unit/verify | revert, verified |
| negative | [`TestLinkLocalOwnAddressNotInsertedWhenAnotherRouterIsTheNextHop`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L195) | unit/verify | revert, verified |
| positive | [`TestLinkLocalCapabilityAcceptedWithLinkLocalAddress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/llnh/draft_ietf_idr_linklocal_capability_llnh_refusal_test.go#L104) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOwnAddressIncludedForDirectlyConnectedOriginatedRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_announce_test.go#L85) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOwnAddressIncludedForRouteReachableThroughTheSpeaker`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L137) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOwnAddressIncludedUnderAutoLocalAddress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L168) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-4`](#draft-ietf-idr-linklocal-capability-4-4)

If, after evaluating the above procedures, there are no IPv6 next hops included with the route, the route MUST NOT be announced to the remote BGP speaker. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Section 4 item 1: 'If, after evaluating the above procedures, there are no IPv6 next hops included with the route, the route MUST NOT be announced to the remote BGP speaker. (Treat-as-withdraw.)' Re-read all three tagged tests. TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer migrated NextHopUnchanged to policychain.BuiltinNextHopUnchanged; its internal=true branch sets PeerAS=65000, refreshes forward facts, restores the fixture's connected subnet scope, relays received fe80::1 with capability 77 negotiated, and asserts no MP_REACH next hop and exact MP_UNREACH_NLRI for 2001:db8:7::/64 while the attached control receives fe80::1. The two unchanged buildRIBRouteUpdate internal-peer tests retain the nil vs Global+LOCAL_PREF control pair. Q1-Q4 satisfied; polarity pair intact. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalRouteWithANextHopIsAnnouncedToAnInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L105) | unit/verify | revert, verified |
| positive | [`TestLinkLocalRouteWithNoNextHopIsNotAnnouncedToAnInternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L96) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L87) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-5`](#draft-ietf-idr-linklocal-capability-4-5)

A Route Reflector (RR) reflecting a route with a link-local-only next hop MUST NOT advertise that route to a client unless the client shares the same link-layer segment as the original advertiser. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Section 4 item 1: 'A Route Reflector (RR) reflecting a route with a link-local-only next hop MUST NOT advertise that route to a client unless the client shares the same link-layer segment as the original advertiser.' Re-read TestReflectedLinkLocalOnlyRouteIsWithheldFromAClientOffTheSegment and helper llnhClient. The only edits replaced NextHopMode=NextHopSelf/NextHopUnchanged with setExportNextHopSelf/setExportNextHopUnchanged. In the directly-attached-other-segment subtest, both RR clients negotiate capability 77, carry BuiltinNextHopUnchanged, and sit on distinct connected /64s (so neither multihop nor capability refusal can mask withholdReflectedLinkLocalOnly); the off-segment client is asserted to receive exact MP_UNREACH_NLRI for 2001:db8:7::/64 with no MP_REACH_NLRI and nil next hop, while the same-segment client receives exact fe80::1 with MP_REACH_NLRI and no withdrawal. Q1-Q4 satisfied; distinct positive/negative outcomes preserved. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReflectedLinkLocalOnlyRouteIsWithheldFromAClientOffTheSegment`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L233) | unit/verify | revert, verified |
| positive | [`TestReflectedLinkLocalOnlyRouteIsWithheldFromAClientOffTheSegment`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L224) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-6`](#draft-ietf-idr-linklocal-capability-4-6)

For all other clients, the RR MUST either rewrite the next hop to its own address (next-hop-self) or consider the route ineligible for advertisement to that specific peer. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-04 after f93a30fbfc. Forbidden: for an off-segment client, sending the Link-Local-only route neither rewritten nor ineligible. TestReflectedLinkLocalOnlyRouteIsRewrittenOrIneligibleForOtherClients asserts the next-hop-self client receives exactly 2001:db8:1::254 and not a Link-Local-only field, and the client without rewrite is written no MP_REACH next hop (now the withdrawal under the owner's decision; assert.Empty does not distinguish withdrawal from nothing, which the sentence does not require). Negative TestReflectedGlobalNextHopRouteIsNeitherRewrittenNorWithheld: a Global next hop reaches the same off-segment client unchanged. No assertion delivers a Link-Local-only next hop, so the capability-77 fixture gap does not touch this pair.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReflectedGlobalNextHopRouteIsNeitherRewrittenNorWithheld`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L347) | unit/verify | revert, verified |
| positive | [`TestReflectedLinkLocalOnlyRouteIsRewrittenOrIneligibleForOtherClients`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_reflect_test.go#L317) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-7`](#draft-ietf-idr-linklocal-capability-4-7)

If no next hops are included, the route MUST NOT be announced (treat-as- withdraw). (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Section 4 item 2 (one-hop external default procedure): 'If no next hops are included, the route MUST NOT be announced (treat-as-withdraw).' Re-read all three tagged tests. TestNextHopSelfWithheldRouteServerWithdraws migrated NextHopSelf to policychain.BuiltinNextHopSelf; precomputeNextHop still sets nhSelfWithheld=true when next-hop:self has no local address (explicitly guarded by require.True on client.forwardFacts().nhSelfWithheld), the client is on-link with capability 77 so no other gate fires, and reactorForwardRS emits nil next hop and exact MP_UNREACH_NLRI for 2001:db8:7::/64. The two unchanged external-peer buildRIBRouteUpdate tests keep the nil vs Global (no LOCAL_PREF) control pair. Q1-Q4 satisfied; polarity pair intact. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalRouteWithANextHopIsAnnouncedToAnExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L126) | unit/verify | revert, verified |
| positive | [`TestLinkLocalRouteWithNoNextHopIsNotAnnouncedToAnExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L117) | unit/verify | revert, verified |
| positive | [`TestNextHopSelfWithheldRouteServerWithdraws`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L194) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-8`](#draft-ietf-idr-linklocal-capability-4-8)

When sending a message to an external peer X, and the peer is multiple IP hops away from the speaker (aka "multihop EBGP"): * Link-Local IPv6 next hops MUST NOT be included. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Section 4 item 3: 'When sending a message to an external peer X, and the peer is multiple IP hops away from the speaker (aka "multihop EBGP"): * Link-Local IPv6 next hops MUST NOT be included.' Re-read all twelve tagged units and helpers llnhFacts, llnhExternalPeer, singleNextHopRawPolicy, and exportLibraryInputAnswer. In draft_ietf_idr_linklocal_capability_test.go, llnhFacts migrated NextHopSelf to setExportNextHopSelf; off-link self stays nhModeSelfV6 with zero nhGlobalLL while directly attached upgrades to nhModeSelfV6LL. In draft_ietf_idr_linklocal_capability_multihop_test.go, all four general and RS-rail pair tests migrated NextHopUnchanged/NextHopAuto to BuiltinNextHopUnchanged/BuiltinNextHopAuto while keeping RSClient=false checks, exact 16-octet received Global (Unchanged) and own Global (Auto) assertions for multihop, and exact 32-octet pair controls for attached peers. In draft_ietf_idr_linklocal_capability_single_next_hop_test.go, all six cached and native bare Link-Local tests migrated NextHopUnchanged/NextHopSelf to setExportNextHopUnchanged/setExportNextHopSelf; verified singleNextHopRawPolicy's answerPolicy leaves hasAutoDefault=false so applyRawOverrideNextHopIntent preserves the raw policy's fe80::254 for egressNextHopLinkLocalOnlyOffLink to withdraw on multihop and preserve on attached controls, with capability 77 negotiated to prevent masking. Q1-Q4 satisfied across all twelve units. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalReceivedPairKeptForDirectlyAttachedExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L142) | unit/verify | revert, verified |
| negative | [`TestLinkLocalRouteServerKeepsReceivedPairForAttachedClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L263) | unit/verify | revert, verified |
| negative | [`TestDraftBareLinkLocalAttachedCached`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L46) | unit/verify | mutant, verified |
| negative | [`TestDraftBareLinkLocalAttachedNative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L53) | unit/verify | mutant, verified |
| negative | [`TestLinkLocalIncludedForDirectlyAttachedExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L110) | unit/verify | revert, verified |
| positive | [`TestLinkLocalReceivedPairStrippedForMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L110) | unit/verify | mutant, verified |
| positive | [`TestLinkLocalRouteServerStripsReceivedPairForMultihopClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_multihop_test.go#L232) | unit/verify | mutant, verified |
| positive | [`TestDraftBareLinkLocalPolicyMultihopCached`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestDraftBareLinkLocalPolicyMultihopNative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L39) | unit/verify | mutant, verified |
| positive | [`TestDraftBareLinkLocalReceivedMultihopCached`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L18) | unit/verify | mutant, verified |
| positive | [`TestDraftBareLinkLocalReceivedMultihopNative`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_single_next_hop_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestLinkLocalNotIncludedForMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_test.go#L97) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-9`](#draft-ietf-idr-linklocal-capability-4-9)

If a Global IPv6 next hop is not included, the route MUST NOT be advertised to the external peer (treat-as-withdraw). (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Section 4 item 3: 'If a Global IPv6 next hop is not included, the route MUST NOT be advertised to the external peer (treat-as-withdraw).' Re-read all five tagged tests. TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer (external branch, general rail) and TestLinkLocalOnlyRouteServerWithdrawnFromMultihopClient (RS rail, both polarities) migrated NextHopUnchanged to policychain.BuiltinNextHopUnchanged via llnhExternalPeer (capability 77 negotiated); both assert nil announced next hop and exact MP_UNREACH_NLRI for 2001:db8:7::/64 toward the multihop external peer and exact fe80::1 toward the directly attached external control in the same fan-out. The two advertise_test.go units remain unchanged apart from llnhFacts migrating to setExportNextHopSelf and continue to distinguish absent Global (nil UPDATE) from exact 16-octet Global. Q1-Q4 satisfied; polarity pair intact. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalRouteWithAGlobalNextHopIsAdvertisedToAMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L151) | unit/verify | revert, verified |
| negative | [`TestLinkLocalOnlyRouteServerWithdrawnFromMultihopClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L128) | unit/verify | revert, verified |
| positive | [`TestLinkLocalRouteWithNoGlobalNextHopIsNotAdvertisedToAMultihopExternalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_advertise_test.go#L137) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOnlyRouteServerWithdrawnFromMultihopClient`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L125) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOnlyRouteWithdrawnFromMultihopPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_withhold_withdraw_test.go#L89) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-13`](#draft-ietf-idr-linklocal-capability-4-13)

If a BGP speaker receives a route with a link-local-only next hop, the route SHOULD be considered unusable for forwarding, consistent with the next-hop resolvability requirements described in [RFC4271]. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalOnlyNextHopFromMultihopPeerIsUnusable`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_receive_offlink_test.go#L361) | unit/verify | revert, verified |
| positive | [`TestLinkLocalOnlyNextHopFromMultihopPeerIsUnusable`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_receive_offlink_test.go#L360) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15`](#draft-ietf-idr-linklocal-capability-4-15)

if the interface address of the router through which the announced network is reachable for the speaker is the internal peer's address, the next hop MUST include its own Link- Local IPv6 address. (§4)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Independent re-judgment at HEAD against draft-ietf-idr-linklocal-capability-06 Section 4 ('if the interface address of the router through which the announced network is reachable for the speaker is the internal peer's address, the next hop MUST include its own Link-Local IPv6 address.'). Verified both cited producers at HEAD: internal/component/bgp/reactor/forward_next_hop.go::egressNextHopIsPeerOwn and originatedNextHopIsPeerOwn compare the egress/originated next hop to the peer's own address and withhold the route per RFC 4271 Section 5.1.3 SHALL NOT, so the antecedent never reaches the wire. Row still carries {gap: gap in proof: ...} and zero tagged tests; remains unimplemented.

No test carries DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15, so there is no linked test.

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-5-1`](#draft-ietf-idr-linklocal-capability-5-1)

When this combination has not been negotiated, a sender MUST follow the rules in Section 3 of [RFC8950] and encode the Next Hop as 32 octets. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: sending the 16-octet Link-Local-only field for IPv4 NLRI when capability 77 plus RFC 8950 were not both negotiated. TestIPv4NLRINextHopIsThirtyTwoOctetsWithoutTheCombination asserts require.ErrorIs(err, ErrNextHopLinkLocalOnly) from resolveNextHop and assert.Len(field, 32) with Global then Link-Local; admitting the 16-octet form turns it red. The negative TestIPv4NLRILinkLocalOnlyNextHopNeedsTheCombination shows the 16-octet form is sent once both are negotiated.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIPv4NLRILinkLocalOnlyNextHopNeedsTheCombination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L173) | unit/verify | revert, verified |
| positive | [`TestIPv4NLRINextHopIsThirtyTwoOctetsWithoutTheCombination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_send_test.go#L141) | unit/verify | revert, verified |

### [`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-6-1`](#draft-ietf-idr-linklocal-capability-6-1)

If the Next Hop field is malformed, the implementation MUST handle the malformed UPDATE message using the approach of "treat-as- withdraw", as described in section 7.3 of [RFC7606]. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after export-chain next-hop unification (cabc8c511e / c2d7117d05) against draft-ietf-idr-linklocal-capability-06 Section 6: 'If the Next Hop field is malformed, the implementation MUST handle the malformed UPDATE message using the approach of "treat-as-withdraw", as described in section 7.3 of [RFC7606].' Re-read all seven tagged tests across draft_ietf_idr_linklocal_capability_malformed_test.go and rfc2545_forward_subnet_test.go. The two message-layer malformed/well-formed 32-octet validator units are unchanged. In rfc2545_forward_subnet_test.go, TestRFC2545ReceivedPairFirstAddressValidated, TestRFC2545ReceivedPairSecondAddressValidated, and rfc2545ReceiveFixtureCaps only replaced NextHopMode=NextHopUnchanged with setExportNextHopUnchanged, and TestRFC2545EffectivePairPolicyAndMixedSibling migrated its repair helper to exportNextHopPolicy([raw-next-hop, next-hop:unchanged|next-hop:self]) while leaving the tagged cap77-source-invalid-second-withdrawn row (tc.replacement==nil) untouched. Every receive-side treat-as-withdraw assertion (rfc2545AssertWithdrawnAtReceipt, Session publishing withdrawal of all routes including legacy sibling, zero announcement to destination) and every well-formed positive control remain intact. Q1-Q4 satisfied. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLinkLocalCapabilityMalformedThirtyTwoOctet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/draft_ietf_idr_linklocal_capability_malformed_test.go#L47) | unit/verify | revert, verified |
| negative | [`TestRFC2545EffectivePairPolicyAndMixedSibling`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L731) | unit/verify | revert, verified |
| negative | [`TestRFC2545ReceivedPairFirstAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L657) | unit/verify | revert, verified |
| negative | [`TestRFC2545ReceivedPairSecondAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L232) | unit/verify | revert, verified |
| positive | [`TestLinkLocalCapabilityWellFormedThirtyTwoOctet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/draft_ietf_idr_linklocal_capability_malformed_test.go#L89) | unit/verify | revert, verified |
| positive | [`TestRFC2545ReceivedPairFirstAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L658) | unit/verify | revert, verified |
| positive | [`TestRFC2545ReceivedPairSecondAddressValidated`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2545_forward_subnet_test.go#L233) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude, BGP c20 independent judge (spec-rfc-verdict-test-fix-pass) |
| Signed off | 2026-10-01 |
| Register | prose |
| Source | standards/rfc/drafts/draft-ietf-idr-linklocal-capability.txt |
| Source fingerprint | f6a372b9b6ab4db5 |
| Record | standards/rfc/extraction/draft-ietf-idr-linklocal-capability.json |
| Mapped sentences | 14 |
| Declined as scope | 3 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | Walked 2026-10-01 (R58(c)): the -06 text yields one derived site here, the Copyright Notice sentence front:1, excluded below as IETF Trust boilerplate. The section holds the Title block, Abstract, Status of This Memo, Copyright Notice and Table of Contents. The Abstract says the document updates RFC 2545 to clarify the next-hop encoding when only an IPv6 Link-Local address is available, and defines a capability signalling support for it. It directs no speaker. Its one site is the Copyright Notice, excluded below. |
| `1` | Walked 2026-10-01 (R58(c)) | 3 | reviewed | Walked 2026-10-01 (R58(c)). Three derived sites: 1:2 binds Ze and maps to DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-2 (a recorded gap); 1:1 and 1:3 state what a deployment or an address does not need and direct no implementation, so both are excluded. DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-1 quotes an uppercase SHOULD NOT sentence the lowercase site scan does not split out, so it stays unsourced. |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 2 | reviewed | not stated |
| `4` | not stated | 9 | reviewed | DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15 (2026-10-01, rfc/corrections/draft-ietf-idr-linklocal-capability.md) is split from DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-3 and quotes the second condition of site 4:3's sentence: it is annotated not-applicable, so it is listed here as unsourced rather than given a second site. |
| `5` | not stated | 1 | reviewed | not stated |
| `6` | not stated | 1 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | Acknowledgements | 0 | skipped (acknowledgements) | Acknowledgements. Thanks, plus the note that the work builds on draft-kumar-idr-link-local-nexthop and draft-kato-bgp-ipv6-link-local. |
| `9` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records that IANA has assigned capability number 77 in the BGP Capability Codes registry, with the one-row table naming it. Binds IANA, not a speaker. |
| `10` | not stated | 0 | reviewed | not stated |
| `11` | References | 0 | skipped (references) | References. The heading over sections 11.1 and 11.2. |
| `11.1` | Normative References | 0 | skipped (references) | Normative References. |
| `11.2` | Informative References | 0 | skipped (references) | Informative References. |
| `A` | Appendix A | 0 | skipped (appendix-non-normative) | Appendix A. Motivations for a Capability. Two sentences saying Link-Local-only next hops have been inconsistently supported and that the capability lets two conforming implementations interoperate without extra configuration. |
| `B` | Appendix B | 0 | skipped (appendix-non-normative) | Appendix B. Inconsistency Reports. The RFC 7942 running-code notes for FRRouting and Bird. |
| `C` | Appendix C | 0 | skipped (appendix-non-normative) | Appendix C. Implementation Report. The RFC 7942 running-code note for FRRouting. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | IETF Trust boilerplate in the Copyright Notice. It binds a person who copies Code Components out of the document, not a BGP speaker, and no behavior of Ze's can meet or break it. | Code Components extracted from this document must include Revised BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Revised BSD License. |
| `1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Indicative statement about data-center deployments on point-to-point links: a Global address is not needed there. It removes a need rather than imposing one, and directs no implementation behavior; the procedures that make a Link-Local-only next hop valid are Sections 2 to 5, gated separately. | In these situations, a Global IPv6 address is not required for the advertisement of reachability information. |
| `1:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A property of IPv6 addressing restated as context (RFC 4291, RFC 4862), not an obligation on a BGP speaker. The consequence the next sentences draw (a changed Link-Local resets the TCP session, and a tentative address is not advertised) is carried by DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-1-1 and by the transport, not by this site. | IPv6 Link-Local addresses are not required to be stable across interface startup or reconfiguration. |

## Superseded

No document obsoletes DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY, so its obligations are stated where they were written.
