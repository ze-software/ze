# RFC 5250 - The OSPF Opaque LSA Option

OSPFv2 opaque LSAs. Every requirement listed for RFC 5250, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 14 | of 15 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 15 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 15 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 15 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 15 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 39 | 39 of 44 tests linked to requirements, 5 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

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
| Mandatory requirements (MUST level) | 15 | of 17 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 15 mandatory requirements: they add up to 15. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | OSPFv2 opaque LSAs |
| Automatic checks | Included |
| Requirements | 17 |
| Mandatory requirements (MUST level) | 15 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 44 |
| Tests linked to requirements | 44 |
| Recorded audit verdicts | 12 |
| Fault test records | 39 |
| Summary | `standards/rfc/short/rfc5250.md` |
| Requirement table | `standards/rfc/requirements/rfc5250.md` |
| RFC text | `standards/rfc/full/rfc5250.txt` |

## Automatic checks

Included in automatic checks: OSPFv2 opaque LSAs: scope-specific storage/flooding, O-bit negotiation, opaque identity, originator reachability and Database Exchange filtering, including virtual neighbours.

## Published support status

**Area:** OSPFv2 opaque LSAs

**Test verification:** 15 of 15 MUST proven

**Evidence:** unit 15

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 14 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **15** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (14):** [`RFC5250-3-1`](#rfc5250-3-1), [`RFC5250-3.1-1`](#rfc5250-3.1-1), [`RFC5250-3.1-2`](#rfc5250-3.1-2), [`RFC5250-3.1-3`](#rfc5250-3.1-3), [`RFC5250-3.1-4`](#rfc5250-3.1-4), [`RFC5250-3.1-5`](#rfc5250-3.1-5), [`RFC5250-5-1`](#rfc5250-5-1), [`RFC5250-5-4`](#rfc5250-5-4), [`RFC5250-5-2`](#rfc5250-5-2), [`RFC5250-5-3`](#rfc5250-5-3), [`RFC5250-3.2-1`](#rfc5250-3.2-1), [`RFC5250-3.2-2`](#rfc5250-3.2-2), [`RFC5250-3.2-3`](#rfc5250-3.2-3), [`RFC5250-3.2-4`](#rfc5250-3.2-4)

**Annotated (including scoped evidence) (1):** [`RFC5250-3-2`](#rfc5250-3-2)

## Figures

- **MUST bar**: Ze verified 15
- **Overview bar**: Ze MUST verified 15, Not assessed 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 15 |
| MUST rows kept (the MUST bar) | 15 |
| Ze verified | 15 |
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

Source: [data/rfc/rfc5250.json](../../../../../data/rfc/rfc5250.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5250-3-1` | Opaque LSAs are types 9, 10, and 11 link state advertisements. Opaque LSAs consist of a standard LSA header followed by a 32-bit aligned application-specific information field. Standard link-state database flooding mechanisms are used for distribution of Opaque LSAs. The range of topological distribution (i.e., the flooding scope) of an Opaque LSA is identified by its link-state type. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestLSTypeKnownValues`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/types/rfc5250_lstype_test.go#L38). **positive:** `unit/verify` [`TestOpaqueScopeRouting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L73). **positive:** `unit/verify` [`TestRFC5250AlignedOpaqueStoredAndFlooded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_format_flood_test.go#L68). **negative:** `unit/verify` [`TestLSTypeKnownValues`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/types/rfc5250_lstype_test.go#L25). **negative:** `unit/verify` [`TestOpaqueScopeRouting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L88). **negative:** `unit/verify` [`TestRFC5250DuplicateOpaqueNotReflooded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_format_flood_test.go#L146). **negative:** `unit/verify` [`TestRFC5250UnalignedOpaqueBodyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_format_flood_test.go#L112) |
| `RFC5250-3.1-1` | o If the Opaque LSA is type-9 (the flooding scope is link-local) and the interface that the LSA was received on is not the same as the target interface (e.g., the interface associated with a particular target neighbor), the Opaque LSA MUST be discarded and not acknowledged. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestOpaqueType9WrongInterfaceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L116). **positive:** `unit/verify` [`TestRFC5250Type9AcknowledgedOnArrivalInterface`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_type9_ack_test.go#L57). **negative:** `unit/verify` [`TestOpaqueType9WrongInterfaceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L120). **negative:** `unit/verify` [`TestRFC5250Type9NotAcknowledgedOnOtherInterface`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_type9_ack_test.go#L69) |
| `RFC5250-3.1-2` | If the Opaque LSA is type-10 (the flooding scope is area-local) and the area associated with the Opaque LSA (as identified during origination or from a received LSA's associated OSPF packet header) is not the same as the area associated with the target interface, the Opaque LSA MUST be discarded and not acknowledged. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestOpaqueScopeRouting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L63). **positive:** `unit/verify` [`TestOpaqueType10ConfinedToItsArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L279). **negative:** `unit/verify` [`TestOpaqueType10ConfinedToItsArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L283) |
| `RFC5250-3.1-3` | If the Opaque LSA is type-11 (the LSA is flooded throughout the AS) and the target interface is associated with a stub area or NSSA, the Opaque LSA MUST NOT be flooded out the interface. A type-11 Opaque LSA that is received on an interface associated with a stub area or NSSA MUST be discarded and not acknowledged (the neighboring router has flooded the LSA in error). (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestOpaqueType11NSSADiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L208). **positive:** `unit/verify` [`TestOpaqueType11StubDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L161). **negative:** `unit/verify` [`TestOpaqueType11NSSADiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L207). **negative:** `unit/verify` [`TestOpaqueType11StubDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L152) |
| `RFC5250-3.1-4` | Opaque LSAs are only flooded to opaque-capable neighbors. To be more precise, in Section 13.3 of [OSPF], Opaque LSAs MUST be placed on the link-state retransmission lists of opaque-capable neighbors and MUST NOT be placed on the link-state retransmission lists of non-opaque-capable neighbors. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestOpaqueFloodOnlyToOpaqueNeighbor`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_flood_test.go#L38). **positive:** `unit/verify` [`TestRFC5250VirtualLinkFloodsOpaqueToACapableNeighbor`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_link_flood_test.go#L85). **negative:** `unit/verify` [`TestOpaqueFloodOnlyToOpaqueNeighbor`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_flood_test.go#L42). **negative:** `unit/verify` [`TestRFC5250VirtualLinkKeepsOpaqueFromOtherNeighbors`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_link_flood_test.go#L99) |
| `RFC5250-3-2` | The link-state ID of the Opaque LSA is divided into an Opaque type field (the first 8 bits) and a type-specific ID (the remaining 24 bits). (§3) | MUST | 3 | **positive:** `unit/verify` [`TestOpaqueLinkStateIDSplit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5250_lsa_opaque_test.go#L19). **negative:** no negative test. **{single-polarity}:** the Link State ID split is a pure bit operation (high octet is the Opaque Type, low 24 bits the Opaque ID) with no validation or reject path, so there is no negative behavior to drive |
| `RFC5250-3.1-5` | the O-bit SHOULD NOT be set and MUST be ignored when received in packets other than Database Description packets. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC5250HelloSentWithoutOBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_obit_hello_test.go#L77). **negative:** `unit/verify` [`TestRFC5250HelloOBitIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_obit_hello_test.go#L94) |
| `RFC5250-5-1` | (2) When processing a received type-11 Opaque LSA, the router MUST look up the routing table entries (potentially one per attached area) for the ASBR that originated the LSA. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L67). **negative:** `unit/verify` [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L49) |
| `RFC5250-5-4` | If no entries exist for the ASBR (i.e., the ASBR is unreachable), the router MUST do nothing with this LSA. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L54). **negative:** `unit/verify` [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L70) |
| `RFC5250-5-2` | It also MUST discontinue using all Opaque LSAs injected into the network by the same originator whenever it is detected that the originator is unreachable. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC5250DiscontinueOpaqueFromUnreachableOriginator`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_discontinue_test.go#L51). **negative:** `unit/verify` [`TestRFC5250DiscontinueOpaqueFromUnreachableOriginator`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_discontinue_test.go#L64) |
| `RFC5250-5-3` | (1) An OSPF router that is configured to originate AS-scope opaque LSAs will advertise itself as an ASBR and MUST follow the requirements related to setting of the Options field E-bit in OSPF LSA headers as specified in [OSPF]. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC5250TwoRoutersType11OriginatorReachable`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_originator_test.go#L115). **positive:** `unit/verify` [`TestRFC5250Type11OriginatorAdvertisesASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_asbr_ebit_test.go#L59). **negative:** `unit/verify` [`TestRFC5250Type11OriginatorAdvertisesASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_asbr_ebit_test.go#L45) |
| `RFC5250-3.2-1` | The router MUST list the contents of its entire area link-state database in the neighbor Database summary list. The area link-state database consists of the Router LSAs, Network LSAs, Summary LSAs, type-9 Opaque LSAs, and type-10 Opaque LSAs contained in the area structure, along with AS External and type-11 Opaque LSAs contained in the global structure. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC5250SummaryListsEntireAreaDatabase`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_summary_entire_area_test.go#L111). **positive:** `unit/verify` [`TestRFC5250SummaryListsOpaqueAndGlobalLSAs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L24). **negative:** `unit/verify` [`TestRFC5250SummaryOmitsGlobalLSAsInStubAndNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L58). **negative:** `unit/verify` [`TestRFC5250SummaryOmitsOtherAreaAndLinkLSAs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_summary_entire_area_test.go#L124) |
| `RFC5250-3.2-2` | AS External and type-11 Opaque LSAs MUST be omitted from a virtual neighbor's Database summary list (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC5250VirtualDatabaseExchangeOmitsASScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_exchange_test.go#L68). **negative:** `unit/verify` [`TestRFC5250PhysicalDatabaseExchangeRetainsASScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_exchange_test.go#L85) |
| `RFC5250-3.2-3` | AS External LSAs and type-11 Opaque LSAs MUST be omitted from the Database summary list if the area has been configured as a stub area or NSSA (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC5250SummaryOmitsGlobalLSAsInStubAndNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L54). **negative:** `unit/verify` [`TestRFC5250SummaryListsOpaqueAndGlobalLSAs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L27) |
| `RFC5250-3.2-4` | Type-9 Opaque LSAs MUST be omitted from the Database summary list if the interface associated with the neighbor is not the interface associated with the Opaque LSA (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC5250SummaryListsOwnInterfaceType9`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_dd_summary_test.go#L33). **negative:** `unit/verify` [`TestRFC5250SummaryOmitsOtherInterfaceType9`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_dd_summary_test.go#L61) |
| `RFC5250-3.1-6` | A neighbor is opaque-capable if and only if it sets the O-bit in the Options field of its Database Description packets; the O-bit SHOULD NOT be set and MUST be ignored when received in packets other than Database Description packets. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC5250-8-1` | The frequency at which new LSA instances may be originated is set equal to once every MinLSInterval seconds, whose value is 5 seconds (see Section 12.4 of [OSPF]). The frequency at which new LSA instances are accepted during flooding is once every MinLSArrival seconds, whose value is set to 1 (see Section 13, Appendix B, and G.5 of [OSPF]). (§8) | SHOULD | 8 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 5250 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5250-3-1`](#rfc5250-3-1)

Opaque LSAs are types 9, 10, and 11 link state advertisements. Opaque LSAs consist of a standard LSA header followed by a 32-bit aligned application-specific information field. Standard link-state database flooding mechanisms are used for distribution of Opaque LSAs. The range of topological distribution (i.e., the flooding scope) of an Opaque LSA is identified by its link-state type. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Every clause both polarities. LS types 9/10/11 as Opaque: lstype_test.go TestLSTypeKnownValues (+ opaque types IsOpaque, - standard types not), revert records on IsOpaque. Scope by LS type: TestOpaqueScopeRouting (+ Type 11 AS-wide, - Type 9 refused an area store), revert records on Install. 32-bit aligned body: TestRFC5250AlignedOpaqueStoredAndFlooded (+ 8-octet body stored, flooded out eth1 at length 28 with body intact, on the retransmission list) and TestRFC5250UnalignedOpaqueBodyDiscarded (- 5-octet body with a valid checksum not stored, acked or flooded; aligned companion in the same update stored), red on the pre-fix ReceiveUpdate (D-8 fixed at lsdb/flooding.go ReceiveUpdate). Standard flooding: the aligned unit plus TestRFC5250DuplicateOpaqueNotReflooded (- the same instance after MinLSArrival is acked, not reflooded), red under an equal-copies-reflooded overlay. Revert records on ReceiveUpdate for all three new units.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250DuplicateOpaqueNotReflooded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_format_flood_test.go#L146) | unit/verify | revert, verified |
| negative | [`TestRFC5250UnalignedOpaqueBodyDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_format_flood_test.go#L112) | unit/verify | revert, verified |
| negative | [`TestOpaqueScopeRouting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L88) | unit/verify | revert, verified |
| negative | [`TestLSTypeKnownValues`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/types/rfc5250_lstype_test.go#L25) | unit/verify | revert, verified |
| positive | [`TestRFC5250AlignedOpaqueStoredAndFlooded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_format_flood_test.go#L68) | unit/verify | revert, verified |
| positive | [`TestOpaqueScopeRouting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L73) | unit/verify | revert, verified |
| positive | [`TestLSTypeKnownValues`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/types/rfc5250_lstype_test.go#L38) | unit/verify | revert, verified |

### [`RFC5250-3.1-1`](#rfc5250-3.1-1)

o If the Opaque LSA is type-9 (the flooding scope is link-local) and the interface that the LSA was received on is not the same as the target interface (e.g., the interface associated with a particular target neighbor), the Opaque LSA MUST be discarded and not acknowledged. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-02 (independent judge, ospf c27). The 'not acknowledged' clause is now asserted: lsdb/rfc5250_type9_ack_test.go receives a Type 9 from 2.2.2.2 on eth0 through ReceiveUpdate (eth0, eth1 in area 0, Full neighbors), flushes both interfaces' delayed acks and decodes the sent packets. + TestRFC5250Type9AcknowledgedOnArrivalInterface: an LSAck carrying the header leaves eth0 (same-interface case); - TestRFC5250Type9NotAcknowledgedOnOtherInterface: no LSAck and no LS Update carrying it leaves eth1. Judge replayed overlays on flooding.go ackForReceive: ack queued on eth1 -> + and - red ('acknowledged out eth1'); ack dropped -> only + red. Discard clause: TestOpaqueType9WrongInterfaceDiscarded (not in the eth1 store, not flooded, not retransmit-queued), now with + and - revert records on link_scope.go installLinkLocked. All four records observed red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpaqueType9WrongInterfaceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L120) | unit/verify | revert, verified |
| negative | [`TestRFC5250Type9NotAcknowledgedOnOtherInterface`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_type9_ack_test.go#L69) | unit/verify | revert, verified |
| positive | [`TestOpaqueType9WrongInterfaceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L116) | unit/verify | revert, verified |
| positive | [`TestRFC5250Type9AcknowledgedOnArrivalInterface`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_type9_ack_test.go#L57) | unit/verify | revert, verified |

### [`RFC5250-3.1-2`](#rfc5250-3.1-2)

If the Opaque LSA is type-10 (the flooding scope is area-local) and the area associated with the Opaque LSA (as identified during origination or from a received LSA's associated OSPF packet header) is not the same as the area associated with the target interface, the Opaque LSA MUST be discarded and not acknowledged. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-20 after e0de4f1371 (OSPF received-LSA steps shared across scopes) replaced db.floodExcept(empty interface, zero RouterID, area, key) with db.floodStored(area, key) in the tagged unit and renamed that producer in its claim; floodStored (flooding.go) reads the stored entry and calls floodEntry(empty interface, zero RouterID, area, entry), exactly the constants every caller of floodExcept passed, so the same flood is driven and every input and assertion is unchanged (RFC-approved in that commit, records re-taken). Re-read RFC 5250 Section 3.1: a type-10 Opaque LSA whose area is not the target interface's area 'MUST be discarded and not acknowledged'. TestOpaqueType10ConfinedToItsArea fatals if the LSA is readable (LookupLSA or Lookup) from area 0.0.0.2, if the flood emits anything but exactly one send on eth0 (which also refuses an acknowledgement out the other area's interface), or if the eth1 neighbor is queued to retransmit it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpaqueType10ConfinedToItsArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L283) | unit/verify | mutant, verified |
| positive | [`TestOpaqueScopeRouting`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L63) | unit/verify | not verified |
| positive | [`TestOpaqueType10ConfinedToItsArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L279) | unit/verify | not verified |

### [`RFC5250-3.1-3`](#rfc5250-3.1-3)

If the Opaque LSA is type-11 (the LSA is flooded throughout the AS) and the target interface is associated with a stub area or NSSA, the Opaque LSA MUST NOT be flooded out the interface. A type-11 Opaque LSA that is received on an interface associated with a stub area or NSSA MUST be discarded and not acknowledged (the neighboring router has flooded the LSA in error). (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Raised from weak on 2026-12-20 after TestOpaqueType11NSSADiscarded (rfc5250_opaque_scope_test.go) was added with both polarities tagged. Re-read RFC 5250 Section 3.1: a type-11 Opaque LSA 'MUST NOT be flooded out' an interface 'associated with a stub area or NSSA', and one 'received on an interface associated with a stub area or NSSA MUST be discarded and not acknowledged'. Stub half (unchanged): TestOpaqueType11StubDiscarded fatals if a Type 11 received on the stub eth0 is stored or any packet, an LSAck included, is sent, and if the stored LSA is flooded out eth0. NSSA half (new): with eth2 in NSSA 0.0.0.8 (AreaTypeNSSA) and eth3 in the backbone, a Type 11 received on eth2 must not be installed and must produce no packet; the same LSA received on eth3 must be installed, which isolates the discard to the area rule; floodStored must send nothing on eth2 and must send a Link State Update on eth3, so the flood check cannot pass vacuously. Its two tags carry revert-route records observed red: the negative on flooding.go::shouldDropByArea, the positive on flooding.go::eligibleInterface.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpaqueType11NSSADiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L207) | unit/verify | revert, verified |
| negative | [`TestOpaqueType11StubDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L152) | unit/verify | mutant, verified |
| positive | [`TestOpaqueType11NSSADiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L208) | unit/verify | revert, verified |
| positive | [`TestOpaqueType11StubDiscarded`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_scope_test.go#L161) | unit/verify | not verified |

### [`RFC5250-3.1-4`](#rfc5250-3.1-4)

Opaque LSAs are only flooded to opaque-capable neighbors. To be more precise, in Section 13.3 of [OSPF], Opaque LSAs MUST be placed on the link-state retransmission lists of opaque-capable neighbors and MUST NOT be placed on the link-state retransmission lists of non-opaque-capable neighbors. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-20 after cdb28d8949 added two tagged units for OSPFv2 virtual links (rfc5250_virtual_link_flood_test.go). Re-read RFC 5250 Section 3.1: opaque LSAs 'MUST be placed on the link-state retransmission lists of opaque-capable neighbors and MUST NOT be placed on the link-state retransmission lists of non-opaque-capable neighbors.' The far end of the virtual link reaches Full through real Hello and Database Description exchanges whose Options carry or omit the O-bit, and each case asserts both the LSU sent on the virtual link and RetransmitPending for that neighbor. Positive (O-bit set): a backbone Type-10 and the virtual link's Type-9 are sent and pending; a transit-area Type-10 and a Type-11 are not (RFC 2328 Section 13.3 scope). Negative (O-bit clear): neither the backbone Type-10 nor the Type-9 is sent or pending. The original lsdb unit (rfc5250_opaque_flood_test.go) is unchanged: it fatals if db.retransmit lacks the Type 11 for opaque-capable 2.2.2.2 or holds it for non-capable 3.3.3.3, and shows a Router LSA still reaches both. Each polarity would fail if the O-bit gate were removed or inverted.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpaqueFloodOnlyToOpaqueNeighbor`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_flood_test.go#L42) | unit/verify | not verified |
| negative | [`TestRFC5250VirtualLinkKeepsOpaqueFromOtherNeighbors`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_link_flood_test.go#L99) | unit/verify | mutant, verified |
| positive | [`TestOpaqueFloodOnlyToOpaqueNeighbor`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_opaque_flood_test.go#L38) | unit/verify | mutant, verified |
| positive | [`TestRFC5250VirtualLinkFloodsOpaqueToACapableNeighbor`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_link_flood_test.go#L85) | unit/verify | mutant, verified |

### [`RFC5250-3-2`](#rfc5250-3-2)

The link-state ID of the Opaque LSA is divided into an Opaque type field (the first 8 bits) and a type-specific ID (the remaining 24 bits). (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Link State ID split other than 8-bit type and 24-bit ID. TestOpaqueLinkStateIDSplit fatals if OpaqueTypeOf(AA BB CC DD) != 0xAA or OpaqueIDOf != 0x00BBCCDD, on a failed round trip, on a high id byte leaking into the type, and at the 0xFF/0xFFFFFF boundary. Row carries {single-polarity: positive}.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestOpaqueLinkStateIDSplit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5250_lsa_opaque_test.go#L19) | unit/verify | mutant, verified |

### [`RFC5250-3.1-5`](#rfc5250-3.1-5)

the O-bit SHOULD NOT be set and MUST be ignored when received in packets other than Database Description packets. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21. The neighbor-table tags that could not carry an O-bit Hello are gone. A real engine: TestRFC5250HelloSentWithoutOBit, every Hello sent has 0x40 clear while the DD to the same neighbor has it set (record buildHelloPacketLocked); TestRFC5250HelloOBitIgnoredOnReceipt, an O-bit Hello from 10.0.0.2 with no DD is processed (one neighbor row) and leaves it not opaque-capable (record NeighborHello).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250HelloOBitIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_obit_hello_test.go#L94) | unit/verify | revert, verified |
| positive | [`TestRFC5250HelloSentWithoutOBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_obit_hello_test.go#L77) | unit/verify | revert, verified |

### [`RFC5250-5-1`](#rfc5250-5-1)

(2) When processing a received type-11 Opaque LSA, the router MUST look up the routing table entries (potentially one per attached area) for the ASBR that originated the LSA. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21 (round 4 judge). Unit changed only by added 5-4 tag lines. Real SPF: not usable while SPF is pending, not usable for a reached router without the E-bit (no ASBR entry), not usable for an unknown originator, usable once the E-bit Router-LSA yields an ASBR entry; the verdict therefore comes from the ASBR routing table entry. Records on spf/reachability.go::ASBRReachable.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L49) | unit/verify | revert, verified |
| positive | [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L67) | unit/verify | revert, verified |

### [`RFC5250-5-4`](#rfc5250-5-4)

If no entries exist for the ASBR (i.e., the ASBR is unreachable), the router MUST do nothing with this LSA. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. First verdict 2026-10-21 (round 4 judge). Row is a verbatim span of RFC 5250 Section 5 (2). Positive: a Type-11 LSA whose originator has no ASBR entry (SPF pending, reached without E-bit, unknown originator) is delivered not usable; negative: an originator with an ASBR entry is delivered usable, so the do-nothing rule is bound to the missing entry. Consumers honouring the not-usable flag (TED) are proven by the RFC5250-5-2 tests. Records on ASBRReachable.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L70) | unit/verify | revert, verified |
| positive | [`TestRFC5250Type11LooksUpOriginatorRoutingEntry`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_lookup_test.go#L54) | unit/verify | revert, verified |

### [`RFC5250-5-2`](#rfc5250-5-2)

It also MUST discontinue using all Opaque LSAs injected into the network by the same originator whenever it is detected that the originator is unreachable. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21. TestRFC5250DiscontinueOpaqueFromUnreachableOriginator: two Type-11 extended-prefix LSAs from 2.2.2.2 are usable, then with no new LSA the originator becomes unreachable and both rows turn unusable (record extPrefixUsable). Detection is stubbed here and proven in 5-1. The TED consumer has its own live gate (te_ted.go usableLocked), tested by TestInterAsTEType11UnreachableUnusable, which carries no tag.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250DiscontinueOpaqueFromUnreachableOriginator`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_discontinue_test.go#L64) | unit/verify | revert, verified |
| positive | [`TestRFC5250DiscontinueOpaqueFromUnreachableOriginator`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_discontinue_test.go#L51) | unit/verify | revert, verified |

### [`RFC5250-5-3`](#rfc5250-5-3)

(1) An OSPF router that is configured to originate AS-scope opaque LSAs will advertise itself as an ASBR and MUST follow the requirements related to setting of the Options field E-bit in OSPF LSA headers as specified in [OSPF]. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-06 against RFC 5250 Section 5 ("(1) An OSPF router that is configured to originate AS-scope opaque LSAs will advertise itself as an ASBR and MUST follow the requirements related to setting of the Options field E-bit in OSPF LSA headers as specified in [OSPF]."). Commit 0c593b2a42 added the third boolean parameter (false, graceful shutdown drain) to OriginateFromTopology(router, false, false) in TestRFC5250Type11OriginatorAdvertisesASBR and TestRFC5250TwoRoutersType11OriginatorReachable. No assertion changed: TestRFC5250Type11OriginatorAdvertisesASBR still proves Router-LSA E-bit clear with nothing originated, with Type-10 only, and after Type-11 withdrawal, and proves Type-11 header Options E-bit and Router-LSA E-bit set while originating Type-11; TestRFC5250TwoRoutersType11OriginatorReachable still proves two-router SPF ASBR reachability turns from false before Type-11 origination to true after.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250Type11OriginatorAdvertisesASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_asbr_ebit_test.go#L45) | unit/verify | revert, verified |
| positive | [`TestRFC5250Type11OriginatorAdvertisesASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_asbr_ebit_test.go#L59) | unit/verify | revert, verified |
| positive | [`TestRFC5250TwoRoutersType11OriginatorReachable`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_asbr_originator_test.go#L115) | unit/verify | revert, verified |

### [`RFC5250-3.2-1`](#rfc5250-3.2-1)

The router MUST list the contents of its entire area link-state database in the neighbor Database summary list. The area link-state database consists of the Router LSAs, Network LSAs, Summary LSAs, type-9 Opaque LSAs, and type-10 Opaque LSAs contained in the area structure, along with AS External and type-11 Opaque LSAs contained in the global structure. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Production path databaseSummaryLocked over a real lsdb.LSDB at ExStart: positive lists all eight named types (Router, Network, Summary 3 and 4, type-9 on its interface, type-10, AS External, type-11); negative shows area 0.0.0.4's Router and type-10 and eth9's type-9 absent and the list exactly 8. Judge overlays: dropping link LSAs, Router or Network LSAs turns the positive red; appending another area's Router LSA turns only the negative red. Records observed red on databaseSummaryLocked; the lsdb units stay as supplementary.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250SummaryOmitsGlobalLSAsInStubAndNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L58) | unit/verify | revert, verified |
| negative | [`TestRFC5250SummaryOmitsOtherAreaAndLinkLSAs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_summary_entire_area_test.go#L124) | unit/verify | revert, verified |
| positive | [`TestRFC5250SummaryListsOpaqueAndGlobalLSAs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L24) | unit/verify | revert, verified |
| positive | [`TestRFC5250SummaryListsEntireAreaDatabase`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_summary_entire_area_test.go#L111) | unit/verify | revert, verified |

### [`RFC5250-3.2-2`](#rfc5250-3.2-2)

AS External and type-11 Opaque LSAs MUST be omitted from a virtual neighbor's Database summary list (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250PhysicalDatabaseExchangeRetainsASScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_exchange_test.go#L85) | unit/verify | not verified |
| positive | [`TestRFC5250VirtualDatabaseExchangeOmitsASScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc5250_virtual_exchange_test.go#L68) | unit/verify | mutant, verified |

### [`RFC5250-3.2-3`](#rfc5250-3.2-3)

AS External LSAs and type-11 Opaque LSAs MUST be omitted from the Database summary list if the area has been configured as a stub area or NSSA (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250SummaryListsOpaqueAndGlobalLSAs`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L27) | unit/verify | revert, verified |
| positive | [`TestRFC5250SummaryOmitsGlobalLSAsInStubAndNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc5250_dd_summary_test.go#L54) | unit/verify | revert, verified |

### [`RFC5250-3.2-4`](#rfc5250-3.2-4)

Type-9 Opaque LSAs MUST be omitted from the Database summary list if the interface associated with the neighbor is not the interface associated with the Opaque LSA (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5250SummaryOmitsOtherInterfaceType9`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_dd_summary_test.go#L61) | unit/verify | revert, verified |
| positive | [`TestRFC5250SummaryListsOwnInterfaceType9`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/neighbor/rfc5250_dd_summary_test.go#L33) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc5250.txt |
| Source fingerprint | e2fca6f42f48f835 |
| Record | standards/rfc/extraction/rfc5250.json |
| Mapped sentences | 14 |
| Declined as scope | 8 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 9 | reviewed | not stated |
| `3.2` | not stated | 6 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 4 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |
| `A` | not stated | 0 | reviewed | not stated |
| `A.1` | not stated | 0 | reviewed | not stated |
| `A.2` | not stated | 3 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `3.1:2` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The sentence cites Section 13 of [OSPF] (RFC 2328) and binds this document's reader to that RFC's flooding procedure; the opaque-specific modifications follow it and are mapped separately. | Those procedures MUST be followed as defined except where modified in this section. |
| `3.1:6` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Second half of the same type-11 bullet: RFC5250-3.1-3 states both the flood-out ban and the discard of a type-11 LSA received on a stub/NSSA interface. | A type-11 Opaque LSA that is received on an interface associated with a stub area or NSSA MUST be discarded and not acknowledged (the neighboring router has flooded the LSA in error). |
| `3.1:8` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Editorial note explaining why the preceding sentence chose SHOULD NOT over MUST NOT ('to remain compatible with earlier specifications'); it states no obligation of its own. | The setting of the O-bit is a "SHOULD NOT" rather than a "MUST NOT" to remain compatible with earlier specifications. |
| `3.2:5` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | Section 3.2 reproduces the ExStart/NegotiationDone action of Section 10.3 of [OSPF]; the MaxAge omission sentence is unmodified RFC 2328 text carrying no opaque-specific content. | Any advertisement whose age is equal to MaxAge MUST be omitted from the Database summary list. |
| `3.2:6` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | Same reproduced RFC 2328 Section 10.3 paragraph: the MaxAge advertisement goes on the neighbor's retransmission list, unmodified base text with no opaque content. | It MUST instead be added to the neighbor's link-state retransmission list. |
| `A.2:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Appendix A.2 restates the link-local flooding scope that Section 3/3.1 defines and RFC5250-3-1 carries. | Opaque LSAs with a link-local scope MUST NOT be flooded beyond the local (sub)network. |
| `A.2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Appendix A.2 restates the area-local flooding scope that Section 3/3.1 defines and RFC5250-3-1 carries. | Opaque LSAs with an area-local scope MUST NOT be flooded beyond their area of origin. |
| `A.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Appendix A.2 restates the type-11 stub/NSSA flooding ban that Section 3.1 states and RFC5250-3.1-3 carries. | Opaque LSAs with AS-wide scope MUST NOT be flooded into stub areas or NSSAs. |

## Superseded

No document obsoletes RFC 5250, so its obligations are stated where they were written.
