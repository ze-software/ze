# RFC 3101 - The OSPF Not-So-Stubby Area (NSSA) Option

OSPF NSSA. Every requirement listed for RFC 3101, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 27 | of 28 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 28 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 28 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 28 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 76 | 76 of 106 tests linked to requirements, 30 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 1 | of 28 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 31 | of 28 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 28 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 28 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 28 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 28 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 28 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 28 | of 35 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 28 mandatory requirements: they add up to 28. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | OSPF NSSA |
| Automatic checks | Included |
| Requirements | 35 |
| Mandatory requirements (MUST level) | 28 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 1 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 112 |
| Tests linked to requirements | 106 |
| Recorded audit verdicts | 31 |
| Fault test records | 76 |
| Summary | `standards/rfc/short/rfc3101.md` |
| Requirement table | `standards/rfc/requirements/rfc3101.md` |
| RFC text | `standards/rfc/full/rfc3101.txt` |

## Automatic checks

Included in automatic checks: Ze implements NSSA area operation, Type-7 external routing and border-router translation. The checklist includes forwarding-address lifecycle, per-area ASBR and forwarding-address eligibility, and the Appendix D configuration requirements.

## Published support status

**Area:** OSPF NSSA

**Test verification:** 27 of 28 MUST proven

**Evidence:** interop 1, unit 26

**Unmet:** RFC3101-3.2-3


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 27 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **28** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (27):** [`RFC3101-2.1-1`](#rfc3101-2.1-1), [`RFC3101-2.1-2`](#rfc3101-2.1-2), [`RFC3101-x-1`](#rfc3101-x-1), [`RFC3101-2.3-1`](#rfc3101-2.3-1), [`RFC3101-2.3-4`](#rfc3101-2.3-4), [`RFC3101-2.3-2`](#rfc3101-2.3-2), [`RFC3101-2.4-1`](#rfc3101-2.4-1), [`RFC3101-2.4-2`](#rfc3101-2.4-2), [`RFC3101-2.4-3`](#rfc3101-2.4-3), [`RFC3101-2.4-4`](#rfc3101-2.4-4), [`RFC3101-2.4-5`](#rfc3101-2.4-5), [`RFC3101-2.5-1`](#rfc3101-2.5-1), [`RFC3101-2.3-3`](#rfc3101-2.3-3), [`RFC3101-2.5-2`](#rfc3101-2.5-2), [`RFC3101-2.5-3`](#rfc3101-2.5-3), [`RFC3101-2.5-4`](#rfc3101-2.5-4), [`RFC3101-2.5-5`](#rfc3101-2.5-5), [`RFC3101-3.1-1`](#rfc3101-3.1-1), [`RFC3101-2.7-1`](#rfc3101-2.7-1), [`RFC3101-3.1-2`](#rfc3101-3.1-2), [`RFC3101-3.1-5`](#rfc3101-3.1-5), [`RFC3101-3.1-4`](#rfc3101-3.1-4), [`RFC3101-3.2-1`](#rfc3101-3.2-1), [`RFC3101-x-3`](#rfc3101-x-3), [`RFC3101-x-4`](#rfc3101-x-4), [`RFC3101-x-5`](#rfc3101-x-5), [`RFC3101-2.7-3`](#rfc3101-2.7-3)

**Annotated (including scoped evidence) (1):** [`RFC3101-3.2-3`](#rfc3101-3.2-3)

## Figures

- **MUST bar**: Ze verified 27, Not built 1
- **Overview bar**: Ze MUST verified 27, SHOULD verified 2, Tests awaiting verification 1, Not assessed 4, Not built 1

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 28 |
| MUST rows kept (the MUST bar) | 28 |
| Ze verified | 27 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 1 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 7 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 1 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 4 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc3101.json](../../../../../data/rfc/rfc3101.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC3101-2.1-1` | To support the NSSA option an additional check must be made in the function that handles the receiving of the Hello packet to verify that both the N-bit and the E-bit found in the Hello packet's option field match the area type and ExternalRoutingCapability of the area of the receiving interface. (Section 2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L46). **positive:** `unit/verify` [`TestRFC3101HelloOptionsMatchingAreaTypeAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L38). **negative:** `unit/verify` [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L66). **negative:** `unit/verify` [`TestRFC3101HelloOptionsMismatchDroppedOnEveryAreaType`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L56) |
| `RFC3101-2.1-2` | both NSSA neighbors must agree on the setting of the "N" bit or the OSPF neighbor adjacency will not form. (§1.3) | MUST | 1.3 | **positive:** `unit/verify` [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L48). **negative:** `unit/verify` [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L57) |
| `RFC3101-x-1` | Therefore, if the N-bit is set in the options field, the E-bit must be clear. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC3101NSSAHelloSentWithNSetAndEClear`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L77). **negative:** `unit/verify` [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L75). **negative:** `unit/verify` [`TestRFC3101NSSAHelloWithNAndESetRefused`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L99) |
| `RFC3101-2.3-1` | To support NSSAs the link- state database must therefore be expanded to contain Type-7 LSAs. (Section 2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L33). **negative:** `unit/verify` [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L49) |
| `RFC3101-2.3-4` | The Type field in the LSA header is 7. (Section 2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC3101Type7HeaderTypeIs7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_header_type_test.go#L33). **negative:** `unit/verify` [`TestRFC3101Type5HeaderTypeIsNot7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_header_type_test.go#L69) |
| `RFC3101-2.3-2` | Type-7 LSAs are only flooded within the originating NSSA. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestOSPFType7FloodScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L86). **positive:** `unit/verify` [`TestRFC3101Type7FloodedWithinItsNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_flood_scope_test.go#L57). **negative:** `unit/verify` [`TestOSPFType7FloodScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L92). **negative:** `unit/verify` [`TestRFC3101Type7NotFloodedIntoAnotherNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_flood_scope_test.go#L70) |
| `RFC3101-2.4-1` | An NSSA internal AS boundary router must set the P-bit in the LSA header's option field of any Type-7 LSA whose network it wants advertised into the OSPF domain's full transit topology. (Section 2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L35). **negative:** `unit/verify` [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L57) |
| `RFC3101-2.4-2` | If the P-bit is set, the forwarding address must be non-zero; otherwise it may be 0.0.0.0.  If an NSSA requires the P-bit be set and a non-zero forwarding address is unavailable, then the route's Type-7 LSA is not originated into this NSSA. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L32). **negative:** `unit/verify` [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L23). **negative:** `unit/verify` [`TestOSPFv3NSSADefaultPBitFollowsForwardingAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L191). **negative:** `unit/verify` [`TestOSPFv3NSSAInternalRouterDefaultNeedsForwardingAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L171) |
| `RFC3101-2.4-3` | When an NSSA border router originates both a Type-5 LSA and a Type-7 LSA for the same network, then the P-bit must be clear in the Type-7 LSA so that it isn't translated into a Type-5 LSA by another NSSA border router. (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L34). **negative:** `unit/verify` [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L42) |
| `RFC3101-2.4-4` | The Type-7 default LSA originated by an NSSA border router must have the P-bit clear. (Section 2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestOSPFNSSABorderRouterDefaultsEveryArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L38). **positive:** `unit/verify` [`TestOSPFv3NSSABorderRouterOriginatesDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L71). **negative:** `unit/verify` [`TestRFC3101BorderRouterDefaultStaysPClearUnderPropagatingImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_border_default_pbit_test.go#L23) |
| `RFC3101-2.4-5` | NSSA border routers must originate an LSA for the default destination into all their directly attached NSSAs in order to support intra-AS routing and inter-AS routing. (Section 2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestOSPFNSSABorderRouterDefaultsEveryArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L32). **positive:** `unit/verify` [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L128). **positive:** `unit/verify` [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L103). **positive:** `unit/verify` [`TestOSPFv3NSSABorderRouterOriginatesDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L62). **negative:** `unit/verify` [`TestOSPFNSSAInternalRouterOriginatesNoBorderDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L53). **negative:** `unit/verify` [`TestOSPFv3NSSAInternalRouterDefaultNeedsForwardingAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L173). **positive:** `interop/nightly` [`checkNSSADefault`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L1352) |
| `RFC3101-2.4-7` | A Type-7 default LSA may be installed by NSSA border routers if and only if its P-bit is set. (Section 2.4) | MAY | 2.4 | **positive:** `unit/verify` [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L102). **negative:** `unit/verify` [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L143) |
| `RFC3101-2.5-1` | Else if the destination is a Type-7 default route (destination ID = DefaultDestination) and one of the following is true, then do nothing with this LSA and consider the next in the list: o The calculating router is a border router and the LSA has its P-bit clear. Appendix E describes a technique whereby an NSSA border router installs a Type-7 default LSA without propagating it. o The calculating router is a border router and is suppressing the import of summary routes as Type-3 summary-LSAs. (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L118). **positive:** `unit/verify` [`TestOSPFv3NSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_install_gate_v6_test.go#L99). **negative:** `unit/verify` [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L96). **negative:** `unit/verify` [`TestOSPFNSSANonBorderRouterInstallsPClearDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L173). **negative:** `unit/verify` [`TestOSPFv3NSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_install_gate_v6_test.go#L81). **negative:** `unit/verify` [`TestOSPFv3NSSANonBorderRouterInstallsPClearDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_install_gate_v6_test.go#L119) |
| `RFC3101-2.3-3` | When the interface whose IP address is the LSA's forwarding address transitions to a Down state (see [OSPF] Section 9.3), the router must select a new forwarding address for the LSA and then re- originate it. (Section 2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestNSSAImportReoriginatesAfterForwardingInterfaceDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L126). **negative:** `unit/verify` [`TestNSSAImportIgnoresUnrelatedDownAndWithdrawnIntent`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L167) |
| `RFC3101-2.5-2` | Since the flooding scope of a Type-7 LSA is restricted to the originating NSSA, the routing table entry of its ASBR must be found in the originating NSSA. (Section 2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestNSSAASBRUsesOriginatingArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L93). **positive:** `unit/verify` [`TestNSSAExternalCalculationRunsOnType7Change`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L44). **negative:** `unit/verify` [`TestNSSAASBRRejectsOtherArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L112). **negative:** `unit/verify` [`TestNSSAExternalCalculationDropsLostASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L67) |
| `RFC3101-2.5-3` | For a Type-5 LSA the matching routing table entry must specify an intra-area or inter-area path through a Type-5 capable area. (Section 2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestExternalForwardingPreservesInternalPreferenceAndECMP`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L240). **positive:** `unit/verify` [`TestExternalForwardingScopeAcceptsEligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L128). **negative:** `unit/verify` [`TestExternalForwardingScopeRejectsIneligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L148) |
| `RFC3101-2.5-4` | For a Type-7 LSA the matching routing table entry must specify an intra-area path through the LSA's originating NSSA. (Section 2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestExternalForwardingScopeAcceptsEligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L129). **negative:** `unit/verify` [`TestExternalForwardingScopeRejectsIneligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L149) |
| `RFC3101-2.5-5` | This calculation must be run when Type-7 LSAs are processed during the AS external route calculation. (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestNSSAExternalCalculationRunsOnType7Change`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L43). **negative:** `unit/verify` [`TestNSSAExternalCalculationDropsLostASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L66) |
| `RFC3101-3.1-1` | All NSSA border routers must set the E-bit in the Type-1 router-LSAs of their directly attached non-stub areas, even when they are not translating. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC3101NSSABorderEBitInEveryNonStubArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_areas_test.go#L63). **positive:** `unit/verify` [`TestRFC3101NSSABorderRouterSetsEBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_test.go#L36). **positive:** `unit/verify` [`TestRFC3101V6NSSABorderEBitInEveryNonStubArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_v6_nssa_border_ebit_test.go#L75). **negative:** `unit/verify` [`TestRFC3101NSSABorderRouterSetsEBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_test.go#L48). **negative:** `unit/verify` [`TestRFC3101NoNSSAAttachedEBitClearEverywhere`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_areas_test.go#L75). **negative:** `unit/verify` [`TestRFC3101V6NoNSSAAttachedEBitClearEverywhere`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_v6_nssa_border_ebit_test.go#L94) |
| `RFC3101-2.7-1` | In order for OSPF's summary routing to not be obscured by an NSSA's Type-7 AS-external-LSAs, all NSSA border router implementations must support the optional import of summary routes into NSSAs as Type-3 summary-LSAs. (§2.7) | MUST | 2.7 | **positive:** `unit/verify` [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L85). **negative:** `unit/verify` [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L96) |
| `RFC3101-3.1-2` | An NSSA border router whose NSSA's NSSATranslatorRole is set to Candidate must maintain a list of the NSSA's border routers that are reachable both over the NSSA (Section 3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestOSPFNSSATranslatorElection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L80). **positive:** `unit/verify` [`TestRFC3101UnreachableBorderRouterIsNotListed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_list_test.go#L45). **negative:** `unit/verify` [`TestOSPFNSSANoTranslateWhenNotElected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L289). **negative:** `unit/verify` [`TestOSPFNSSATranslatorElection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L83). **negative:** `unit/verify` [`TestRFC3101ReachableBorderRouterIsListed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_list_test.go#L54) |
| `RFC3101-3.1-5` | An NSSA border router whose NSSA's NSSATranslatorRole is set to Candidate must maintain a list of the NSSA's border routers that are reachable both over the NSSA and as ASBRs over the AS's transit topology. (Section 3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC3101TransitASBRReachabilityDecidesListing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L50). **negative:** `unit/verify` [`TestRFC3101TransitASBRReachabilityDecidesListing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L55) |
| `RFC3101-3.1-4` | If there exists another border router in this list whose router-LSA has bit Nt set or who has a higher router ID, then its NSSATranslatorState is disabled. (Section 3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC3101ElectionRuleDisablesCandidate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L73). **negative:** `unit/verify` [`TestRFC3101ElectionRuleDisablesCandidate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L79) |
| `RFC3101-3.2-1` | The newly originated Type-5 LSA will describe the same network and have the same network mask, path type, metric, forwarding address and external route tag as the Type-7 LSA.  The advertising router field will be the router ID of this NSSA border router. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestOSPFNSSATranslation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L145). **negative:** `unit/verify` [`TestRFC3101TranslatedType5FollowsSourceFields`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translation_test.go#L19) |
| `RFC3101-3.2-3` | The network mask and the external route tag are set to the range's configured values.  The forwarding address is set to 0.0.0.0. (§3.2) | MUST | 3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Type-7 address-range aggregation (the §2.2 MAY and §3.2 step (3)) is not implemented and no owner decision declines it, so no aggregate Type-5 LSA with a 0.0.0.0 forwarding address is generated; internal/plugins/ospf/nssa.go::translateNSSA translates each P-bit Type-7 LSA with a non-zero forwarding address into its own Type-5 LSA |
| `RFC3101-3.2-2` | the calculating router has the highest router ID amongst NSSA translators that have originated a functionally equivalent Type-5 LSA (i.e. same destination, cost and non-zero forwarding address) and that are reachable over area 0 and the NSSA, then a Type-5 LSA should be generated (§3.2) | SHOULD | 3.2 | **positive:** `unit/verify` [`TestOSPFHigherRIDType5Exists`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_higher_rid_test.go#L38). **positive:** `unit/verify` [`TestOSPFNSSAHigherRIDType5Suppresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L119). **positive:** `unit/verify` [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L68). **positive:** `unit/verify` [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5V6`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L131). **negative:** `unit/verify` [`TestOSPFHigherRIDType5Exists`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_higher_rid_test.go#L29). **negative:** `unit/verify` [`TestOSPFNSSAHigherRIDType5Suppresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L135). **negative:** `unit/verify` [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L62). **negative:** `unit/verify` [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5V6`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L125) |
| `RFC3101-x-3` | Implementations must provide a vehicle for setting the P-bit when external routes are imported into the NSSA as Type-7 LSAs. (§D) | MUST | D - Appendix D | **positive:** `unit/verify` [`TestNSSAPerSourcePropagationEnabled`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L202). **negative:** `unit/verify` [`TestNSSAPerSourcePropagationCannotOverrideType5`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L249). **negative:** `unit/verify` [`TestNSSAPerSourcePropagationDisabled`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L227) |
| `RFC3101-x-4` | For NSSAs the ExternalRoutingCapability area configuration parameter must be set to accept Type-7 external routes. (§D) | MUST | D - Appendix D | **positive:** `unit/verify` [`TestRFC3101NSSAAreaAcceptsType7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_area_capability_test.go#L45). **negative:** `unit/verify` [`TestRFC3101NormalAreaRejectsType7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_area_capability_test.go#L55) |
| `RFC3101-x-5` | Additionally there must be a way of configuring the metric of the default LSA that a border router advertises into its directly attached NSSAs. (§D) | MUST | D - Appendix D | **positive:** `unit/verify` [`TestOSPFNSSADefaultCarriesConfiguredMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_default_cost_test.go#L44). **positive:** `unit/verify` [`TestRFC3101BorderRouterDefaultCarriesConfiguredMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_border_default_cost_test.go#L60). **positive:** `unit/verify` [`TestRFC3101BorderRouterType3DefaultCarriesConfiguredMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_type3_default_cost_test.go#L71). **negative:** `unit/verify` [`TestOSPFNSSADefaultMetricIsNotFixed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_default_cost_test.go#L55). **negative:** `unit/verify` [`TestRFC3101BorderRouterDefaultMetricIsNotBorrowed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_border_default_cost_test.go#L73). **negative:** `unit/verify` [`TestRFC3101BorderRouterType3DefaultMetricIsNotBorrowed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_type3_default_cost_test.go#L84) |
| `RFC3101-x-2` | If an elected translator determines its services are no longer required, it continues to perform its translation duties for the additional time interval defined by a new area configuration parameter, TranslatorStabilityInterval.  This minimizes excessive flushing of translated Type-7 LSAs and provides for a more stable translator transition.  The default value for the TranslatorStabilityInterval parameter has been defined as 40 seconds. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC3101-3.1-3` | It is not recommended that multiple NSSA border routers perform Type-7 to Type-5 translation unless it is required to route packets efficiently through Area 0 to an NSSA partitioned by Type-7 address ranges. (Section 3.1) | NOT RECOMMENDED | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC3101-2.4-6` | Since Type-5 AS-external-LSAs are not flooded into NSSAs, NSSA border routers should not originate Type-4 summary- LSAs into their NSSAs. (§1.3) | SHOULD NOT | 1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC3101-2.7-2` | When OSPF's summary routes are not imported, the default LSA originated by an NSSA border router into the NSSA should be a Type-3 summary-LSA. (§2.7) | SHOULD | 2.7 | **positive:** `unit/verify` [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L126). **positive:** `unit/verify` [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L101). **positive:** `unit/verify` [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L105). **negative:** `unit/verify` [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L149). **negative:** `unit/verify` [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L90). **negative:** `unit/verify` [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L99) |
| `RFC3101-2.7-3` | When summary routes are imported into the NSSA, the default LSA originated by an NSSA border router must not be a Type-3 summary-LSA (§2.7) | MUST NOT | 2.7 | **positive:** `unit/verify` [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L151). **positive:** `unit/verify` [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L92). **positive:** `unit/verify` [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L117). **negative:** `unit/verify` [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L130). **negative:** `unit/verify` [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L105). **negative:** `unit/verify` [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L108) |
| `RFC3101-2.2-1` | NSSA border routers may aggregate Type-7 routes by advertising a single Type-5 LSA for each Type-7 address range. (§2.2) | MAY | 2.2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC3101-3.2-3`](#rfc3101-3.2-3) The network mask and the external route tag are set to the range's configured values.  The forwarding address is set to 0.0.0.0. (§3.2) | {gap}, no test | Type-7 address-range aggregation (the §2.2 MAY and §3.2 step (3)) is not implemented and no owner decision declines it, so no aggregate Type-5 LSA with a 0.0.0.0 forwarding address is generated; internal/plugins/ospf/nssa.go::translateNSSA translates each P-bit Type-7 LSA with a non-zero forwarding address into its own Type-5 LSA |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC3101-2.1-1`](#rfc3101-2.1-1)

To support the NSSA option an additional check must be made in the function that handles the receiving of the Hello packet to verify that both the N-bit and the E-bit found in the Hello packet's option field match the area type and ExternalRoutingCapability of the area of the receiving interface. (Section 2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. TestOSPFNSSANbitMismatch keeps its positive (N set, E clear accepted) and negative (E set dropped DropReasonOptionsE); the unit changed only by an appended x-1 case. With the option tests' matching-accepted and mismatch-dropped-on-every-area-type pair, the received N/E agreement check is proven for every area type.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L66) | unit/verify | revert, verified |
| negative | [`TestRFC3101HelloOptionsMismatchDroppedOnEveryAreaType`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L56) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L46) | unit/verify | revert, verified |
| positive | [`TestRFC3101HelloOptionsMatchingAreaTypeAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L38) | unit/verify | revert, verified |

### [`RFC3101-2.1-2`](#rfc3101-2.1-2)

both NSSA neighbors must agree on the setting of the "N" bit or the OSPF neighbor adjacency will not form. (§1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. Unchanged assertions in TestOSPFNSSANbitMismatch: N-agreeing Hello accepted, N-clear Hello on an NSSA interface dropped before adjacency, so disagreement on N prevents the adjacency.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L57) | unit/verify | mutant, verified |
| positive | [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L48) | unit/verify | not verified |

### [`RFC3101-x-1`](#rfc3101-x-1)

Therefore, if the N-bit is set in the options field, the E-bit must be clear. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. Negative now isolates the pairing: an NSSA Hello with N set (agreeing with the area) AND E set is refused DropReasonOptionsE, so only the N-implies-E-clear rule can refuse it. TestRFC3101NSSAHelloWithNAndESetRefused pins the same on receive, and the positive reads the sent Options octet with N set and E clear. The old accept-tag that wore the 2.1-1 hat was removed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSANbitMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_nssa_test.go#L75) | unit/verify | revert, verified |
| negative | [`TestRFC3101NSSAHelloWithNAndESetRefused`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L99) | unit/verify | revert, verified |
| positive | [`TestRFC3101NSSAHelloSentWithNSetAndEClear`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/iface/rfc3101_hello_options_test.go#L77) | unit/verify | revert, verified |

### [`RFC3101-2.3-1`](#rfc3101-2.3-1)

To support NSSAs the link- state database must therefore be expanded to contain Type-7 LSAs. (Section 2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: an LSDB that cannot hold Type-7. lsdb/nssa_test.go TestOSPFType7Origination requires the originated route under LSTypeNSSA in the NSSA area store (require.True line 38) and asserts it is absent from the AS-wide Type-5 store (line 52). Received Type-7 storage is covered under RFC3101-x-4.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L49) | unit/verify | not verified |
| positive | [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L33) | unit/verify | mutant, verified |

### [`RFC3101-2.3-4`](#rfc3101-2.3-4)

The Type field in the LSA header is 7. (Section 2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-10-21 over current tags, units and records. Quote is item 1 of RFC 3101 Section 2.3's list ('Type-7 LSAs are identical to Type-5 LSAs except for the following'), the item dropped beside RFC3101-2.3-2. The positive checks h.Type, the stored LSA's wire type octet and the decoded header type are all 7. The negative originates the same route as Type-5: its type octet is 5, and its body is byte-identical to the Type-7 body, so only the type field separates them, as the list says.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101Type5HeaderTypeIsNot7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_header_type_test.go#L69) | unit/verify | revert, verified |
| positive | [`TestRFC3101Type7HeaderTypeIs7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_header_type_test.go#L33) | unit/verify | revert, verified |

### [`RFC3101-2.3-2`](#rfc3101-2.3-2)

Type-7 LSAs are only flooded within the originating NSSA. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-20 after e0de4f1371 renamed the producer floodExcept to floodStored in the claim of TestRFC3101Type7FloodedWithinItsNSSA, the unit's only change (RFC-approved). Re-read RFC 3101 Section 2.3: Type-7 LSAs are only flooded within the originating NSSA. The ReceiveUpdate-driven pair still requires a Type-7 received on eth1 to be flooded out the router's other interface in NSSA 0.0.0.1 and never into NSSA 0.0.0.2 or the backbone; TestOSPFType7FloodScope (unchanged) refuses an interface of another NSSA, where only the area check can refuse it, beside the backbone case.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFType7FloodScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L92) | unit/verify | revert, verified |
| negative | [`TestRFC3101Type7NotFloodedIntoAnotherNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_flood_scope_test.go#L70) | unit/verify | revert, verified |
| positive | [`TestOSPFType7FloodScope`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L86) | unit/verify | revert, verified |
| positive | [`TestRFC3101Type7FloodedWithinItsNSSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_type7_flood_scope_test.go#L57) | unit/verify | revert, verified |

### [`RFC3101-2.4-1`](#rfc3101-2.4-1)

An NSSA internal AS boundary router must set the P-bit in the LSA header's option field of any Type-7 LSA whose network it wants advertised into the OSPF domain's full transit topology. (Section 2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a propagate-wanted Type-7 with P clear. lsdb/nssa_test.go TestOSPFType7Origination asserts OptionNP set when propagate=true (line 39) and clear when propagate=false (line 63).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L57) | unit/verify | not verified |
| positive | [`TestOSPFType7Origination`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_test.go#L35) | unit/verify | mutant, verified |

### [`RFC3101-2.4-2`](#rfc3101-2.4-2)

If the P-bit is set, the forwarding address must be non-zero; otherwise it may be 0.0.0.0.  If an NSSA requires the P-bit be set and a non-zero forwarding address is unavailable, then the route's Type-7 LSA is not originated into this NSSA. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (OSPF judge, continuations 3+4): TestOSPFv3NSSADefaultPBitFollowsForwardingAddress now carries a 2.4-2 negative (was a misplaced 2.4-4 tag): a P-set default keeps its non-zero forwarding address beside P and is flushed, not originated P-set without one, once the address is lost. The lsdb TestOSPFNSSAPBitBoundaryPolicy pair and TestOSPFv3NSSAInternalRouterDefaultNeedsForwardingAddress are unchanged. Prior judgement: Forbidden: a P-set Type-7 with a zero forwarding address. lsdb/nssa_pbit_test.go TestOSPFNSSAPBitBoundaryPolicy asserts the P-set, zero-FA request is not originated (LookupLSA exists -> Fatal, line 27) and a P-set, non-zero-FA request keeps P (line 37); origination_v6_nssa_default_test.go TestOSPFv3NSSAInternalRouterDefaultNeedsForwardingAddress asserts no v3 P-set default without a usable address (line 175). The 'may be 0.0.0.0' clause is a permission and has no forbidden behaviour.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L23) | unit/verify | not verified |
| negative | [`TestOSPFv3NSSADefaultPBitFollowsForwardingAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L191) | unit/verify | revert, verified |
| negative | [`TestOSPFv3NSSAInternalRouterDefaultNeedsForwardingAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L171) | unit/verify | not verified |
| positive | [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L32) | unit/verify | not verified |

### [`RFC3101-2.4-3`](#rfc3101-2.4-3)

When an NSSA border router originates both a Type-5 LSA and a Type-7 LSA for the same network, then the P-bit must be clear in the Type-7 LSA so that it isn't translated into a Type-5 LSA by another NSSA border router. (§2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: P set on a Type-7 whose network this router also originates as Type-5. lsdb/nssa_pbit_test.go TestOSPFNSSAPBitBoundaryPolicy asserts P clear after OriginateExternal for the same network (line 49) and P set with no self Type-5 (line 37).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestOSPFNSSAPBitBoundaryPolicy`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_pbit_test.go#L34) | unit/verify | not verified |

### [`RFC3101-2.4-4`](#rfc3101-2.4-4)

The Type-7 default LSA originated by an NSSA border router must have the P-bit clear. (Section 2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (OSPF judge, continuations 3+4): positives TestOSPFNSSABorderRouterDefaultsEveryArea (v4) and TestOSPFv3NSSABorderRouterOriginatesDefault (v6) assert the border router's Type-7 default is P-clear; negative TestRFC3101BorderRouterDefaultStaysPClearUnderPropagatingImport pushes every P-set trigger (NSSA default-originate plus a retained default import from an nssa-propagate source) and asserts applyNSSADefaults still installs the default P-clear. The misplaced install-rule negatives moved to RFC3101-2.5-1. Judge-run overlay mutants in applyNSSADefaults: ABR taking the internal-router propagate decision (line 152 'if !isABR' -> 'if true') reds the negative; 'propagate := true' reds both positives. Four stale 2.4-4 records remain for units that lost the tag (orphans, not gate-named).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101BorderRouterDefaultStaysPClearUnderPropagatingImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_border_default_pbit_test.go#L23) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSABorderRouterDefaultsEveryArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L38) | unit/verify | revert, verified |
| positive | [`TestOSPFv3NSSABorderRouterOriginatesDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L71) | unit/verify | revert, verified |

### [`RFC3101-2.4-5`](#rfc3101-2.4-5)

NSSA border routers must originate an LSA for the default destination into all their directly attached NSSAs in order to support intra-AS routing and inter-AS routing. (Section 2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against current committed source. RFC 3101 Section 2.4 requires NSSA border routers to originate a default into every directly attached NSSA; Sections 2.4 and 2.7 distinguish regular Type-7 defaults from no-summary Type-3 defaults. TestOSPFNSSABorderRouterDefaultsEveryArea configures backbone plus regular and no-summary NSSAs, calls applyNSSADefaults, and requires the regular area's default LSID. TestOSPFNSSANoSummaryDefaultInjection exercises OriginateSummaries and requires the actual no-summary default LSA and decoded metric. TestOSPFNSSAType3SummaryImport independently distinguishes the regular and no-summary policy results. TestOSPFv3NSSABorderRouterOriginatesDefault requires the 0x2007 NSSA-LSA with a zero-length prefix through the shared reconciler. applyNSSADefaults iterates configured attached NSSAs; wantsType7Default grants the ABR default without an operator gate, while OriginateSummaries supplies the no-summary default. Removing either producer branch fails its positive assertion. TestOSPFNSSAInternalRouterOriginatesNoBorderDefault is the clean non-ABR applicability control. The additional v3 internal-router negative lacks a usable forwarding address, so it is not credited as an independent discriminator for this requirement. checkNSSADefault still waits for Full and requires the exact selected, destination-selected, installed OSPF default and its active FIB next hop in one FRR route entry through requireRouteInstalledVia. Its new removal of Docker's competing default restores that topology without relaxing the assertion. Its new first-epoch capture is additive: finish joins nativeErr with capture errors and cannot turn a failed default assertion into success. The Type-5 exclusion observation concerns a separate requirement and is not substituted for the default assertion. The unchanged unit controls plus preserved installed-route assertion enforce this requirement. This audit is a source rejudgment, not a new runtime or mutation result.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSAInternalRouterOriginatesNoBorderDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L53) | unit/verify | not verified |
| negative | [`TestOSPFv3NSSAInternalRouterDefaultNeedsForwardingAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L173) | unit/verify | not verified |
| positive | [`checkNSSADefault`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L1352) | interop/nightly | not verified |
| positive | [`TestOSPFNSSABorderRouterDefaultsEveryArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestOSPFv3NSSABorderRouterOriginatesDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L62) | unit/verify | not verified |
| positive | [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L128) | unit/verify | not verified |
| positive | [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L103) | unit/verify | not verified |

### [`RFC3101-2.4-7`](#rfc3101-2.4-7)

A Type-7 default LSA may be installed by NSSA border routers if and only if its P-bit is set. (Section 2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-10-21 against RFC 3101 Section 2.4 text. Producer ComputeExternalWith (spf/external.go) skips a Type-7 default on an NSSA border router when rec.Pref == prefType7P0 (P-bit clear), so a P-set default proceeds to externalCandidateFrom. TestOSPFNSSABorderRouterDefaultPBit: positive subtest 'P-bit set' with summaries imported requires exactly one route, 0.0.0.0/0; negative subtest 'P-bit clear', same inputs except the P-bit, asserts no route. Both directions of 'if and only if' are pinned with only the P-bit varied, so dropping the P-clear skip reddens the negative and skipping every default reddens the positive. The Section 2.5 summary-suppression skip is held apart (summaries imported in both subtests). Revert records on ComputeExternalWith are whole-body panics; the clause-level discrimination was judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L143) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L102) | unit/verify | revert, verified |

### [`RFC3101-2.5-1`](#rfc3101-2.5-1)

Else if the destination is a Type-7 default route (destination ID = DefaultDestination) and one of the following is true, then do nothing with this LSA and consider the next in the list: o The calculating router is a border router and the LSA has its P-bit clear. Appendix E describes a technique whereby an NSSA border router installs a Type-7 default LSA without propagating it. o The calculating router is a border router and is suppressing the import of summary routes as Type-3 summary-LSAs. (§2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21 after TestOSPFNSSABorderRouterDefaultPBit gained RFC3101-2.4-7 tags; its assertions are unchanged. ComputeExternalWith performs both step (3) skips for a border router: P-clear default (prefType7P0) and NoSummary policy. v4 and v6: positive 'summary import suppressed' asserts no route for a P-set default; the 'P-bit clear' subtest in the same unit asserts no route for a P-clear default with summaries imported; negative 'P-bit set' requires the one default route; TestOSPF(v3)NSSANonBorderRouterInstallsPClearDefault shows a non-border router installs a P-clear default under suppression, so both conditions bind a border router only. Removing either skip or the border-router guard reddens a distinct assertion. Records are whole-body reverts of ComputeExternalWith.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3NSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_install_gate_v6_test.go#L81) | unit/verify | revert, verified |
| negative | [`TestOSPFv3NSSANonBorderRouterInstallsPClearDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_install_gate_v6_test.go#L119) | unit/verify | revert, verified |
| negative | [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L96) | unit/verify | revert, verified |
| negative | [`TestOSPFNSSANonBorderRouterInstallsPClearDefault`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L173) | unit/verify | revert, verified |
| positive | [`TestOSPFv3NSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_install_gate_v6_test.go#L99) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSABorderRouterDefaultPBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L118) | unit/verify | revert, verified |

### [`RFC3101-2.3-3`](#rfc3101-2.3-3)

When the interface whose IP address is the LSA's forwarding address transitions to a Down state (see [OSPF] Section 9.3), the router must select a new forwarding address for the LSA and then re- originate it. (Section 2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after c356b97d17, which moved metric and tag from the retired redistribute leaves to an External argument (staticExternal: metric 33, type 2, tag). Forbidden: keeping a Type-7 whose forwarding interface went Down. TestNSSAImportReoriginatesAfterForwardingInterfaceDown asserts after onInterfaceDown(a) a live Type-7 at Sequence.Next() with interface b's forwarding address, P still set, and metric 33 and tag 91 carried through the re-origination; when no address remains, MaxAge. TestNSSAImportIgnoresUnrelatedDownAndWithdrawnIntent asserts an unrelated Down leaves sequence and address unchanged and a withdrawn import is not replayed. The External source changes no forwarding-address or re-origination assertion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNSSAImportIgnoresUnrelatedDownAndWithdrawnIntent`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L167) | unit/verify | not verified |
| positive | [`TestNSSAImportReoriginatesAfterForwardingInterfaceDown`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L126) | unit/verify | mutant, verified |

### [`RFC3101-2.5-2`](#rfc3101-2.5-2)

Since the flooding scope of a Type-7 LSA is restricted to the originating NSSA, the routing table entry of its ASBR must be found in the originating NSSA. (Section 2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: taking a Type-7's ASBR entry from another area. nssa_scope_test.go TestNSSAASBRUsesOriginatingArea asserts own-area cost 15 via 192.0.2.9 despite a cheaper backbone entry (line 105); TestNSSAASBRRejectsOtherArea asserts no route when the ASBR is reachable only outside the NSSA, with and without forwarding address (line 120); spf/external_nssa_recalc_test.go repeats both through Computer.Run.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNSSAASBRRejectsOtherArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L112) | unit/verify | not verified |
| negative | [`TestNSSAExternalCalculationDropsLostASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L67) | unit/verify | not verified |
| positive | [`TestNSSAASBRUsesOriginatingArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L93) | unit/verify | mutant, verified |
| positive | [`TestNSSAExternalCalculationRunsOnType7Change`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L44) | unit/verify | not verified |

### [`RFC3101-2.5-3`](#rfc3101-2.5-3)

For a Type-5 LSA the matching routing table entry must specify an intra-area or inter-area path through a Type-5 capable area. (Section 2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Type-5 forwarding address resolved through an NSSA, stub, or external route. nssa_scope_test.go TestExternalForwardingScopeRejectsIneligiblePaths asserts no route for the NSSA-area, external-path-type and stub cases (line 173). Positives: inter-area in the backbone (TestExternalForwardingScopeAcceptsEligiblePaths line 140) and intra-area in two Type-5 capable areas (spf/external_nssa_test.go TestExternalForwardingPreservesInternalPreferenceAndECMP lines 238-239).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestExternalForwardingScopeRejectsIneligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L148) | unit/verify | mutant, verified |
| positive | [`TestExternalForwardingScopeAcceptsEligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L128) | unit/verify | not verified |
| positive | [`TestExternalForwardingPreservesInternalPreferenceAndECMP`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_test.go#L240) | unit/verify | not verified |

### [`RFC3101-2.5-4`](#rfc3101-2.5-4)

For a Type-7 LSA the matching routing table entry must specify an intra-area path through the LSA's originating NSSA. (Section 2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Type-7 forwarding address resolved outside an intra-area path of its own NSSA. nssa_scope_test.go TestExternalForwardingScopeRejectsIneligiblePaths asserts no route for a backbone route, an inter-area route and a stub-area route (line 173); TestExternalForwardingScopeAcceptsEligiblePaths asserts the own-NSSA intra-area route resolves (line 140).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestExternalForwardingScopeRejectsIneligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestExternalForwardingScopeAcceptsEligiblePaths`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_scope_test.go#L129) | unit/verify | not verified |

### [`RFC3101-2.5-5`](#rfc3101-2.5-5)

This calculation must be run when Type-7 LSAs are processed during the AS external route calculation. (§2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: the external calculation skipping Type-7 LSAs. spf/external_nssa_recalc_test.go TestNSSAExternalCalculationRunsOnType7Change asserts Computer.Run adds the Type-7 route at cost 15 and changes it to 19 on a Type-7 metric change (lines 50, 61); TestNSSAExternalCalculationDropsLostASBR asserts removal when the NSSA loses the ASBR (line 84).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNSSAExternalCalculationDropsLostASBR`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L66) | unit/verify | not verified |
| positive | [`TestNSSAExternalCalculationRunsOnType7Change`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_external_nssa_recalc_test.go#L43) | unit/verify | mutant, verified |

### [`RFC3101-3.1-1`](#rfc3101-3.1-1)

All NSSA border routers must set the E-bit in the Type-1 router-LSAs of their directly attached non-stub areas, even when they are not translating. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-06 against RFC 3101 Section 3.1 ("All NSSA border routers must set the E-bit in the Type-1 router-LSAs of their directly attached non-stub areas, even when they are not translating."). Commit 0c593b2a42 added the third boolean parameter (false, graceful shutdown drain) to OriginateFromTopology(router, false, false) and v6OriginateSelf(router, false, false) across the three test files. No assertion or topology changed: TestRFC3101NSSABorderEBitInEveryNonStubArea verifies E-bit set in backbone 0.0.0.0, normal 0.0.0.2 and NSSA 0.0.0.1 with SelfIsASBR false; TestRFC3101NSSABorderRouterSetsEBit pins backbone E-bit set for NSSA ABR and clear without NSSA; TestRFC3101V6NSSABorderEBitInEveryNonStubArea verifies the literal 0x02 E-bit on the OSPFv3 Router-LSA flags octet in every non-stub area and clear in stub area 0.0.0.3; both negative tests verify E-bit clear in all areas when no NSSA is attached.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101NoNSSAAttachedEBitClearEverywhere`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_areas_test.go#L75) | unit/verify | revert, verified |
| negative | [`TestRFC3101NSSABorderRouterSetsEBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_test.go#L48) | unit/verify | revert, verified |
| negative | [`TestRFC3101V6NoNSSAAttachedEBitClearEverywhere`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_v6_nssa_border_ebit_test.go#L94) | unit/verify | revert, verified |
| positive | [`TestRFC3101NSSABorderEBitInEveryNonStubArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_areas_test.go#L63) | unit/verify | revert, verified |
| positive | [`TestRFC3101NSSABorderRouterSetsEBit`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_border_ebit_test.go#L36) | unit/verify | revert, verified |
| positive | [`TestRFC3101V6NSSABorderEBitInEveryNonStubArea`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_v6_nssa_border_ebit_test.go#L75) | unit/verify | revert, verified |

### [`RFC3101-2.7-1`](#rfc3101-2.7-1)

In order for OSPF's summary routing to not be obscured by an NSSA's Type-7 AS-external-LSAs, all NSSA border router implementations must support the optional import of summary routes into NSSAs as Type-3 summary-LSAs. (§2.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a border router unable to import Type-3 summaries into an NSSA. spf/area_type_test.go TestOSPFNSSAType3SummaryImport asserts a regular NSSA keeps the inter-area Type-3 (line 88) and a no-summary NSSA suppresses it (line 99), proving the import is optional and supported.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L96) | unit/verify | not verified |
| positive | [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L85) | unit/verify | mutant, verified |

### [`RFC3101-3.1-2`](#rfc3101-3.1-2)

An NSSA border router whose NSSA's NSSATranslatorRole is set to Candidate must maintain a list of the NSSA's border routers that are reachable both over the NSSA (Section 3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-19 (independent judge, after 12454d4ac5). Section 3.1: "An NSSA border router whose NSSA's NSSATranslatorRole is set to Candidate must maintain a list of the NSSA's border routers that are reachable both over the NSSA and as ASBRs over the AS's transit topology." The row quotes the span through 'reachable both over the NSSA'. electNSSATranslator (nssa.go) still skips a border router for which reach.RouterReachable(list.nssa, r) is false, before any Nt or Router ID test, so an unreached router can disable nothing. The election now takes a translatorList (border = B-bit routers, nt = B|Nt routers, transit areas) and skips self explicitly; the reachability filter is unchanged in substance. TestRFC3101UnreachableBorderRouterIsNotListed / TestRFC3101ReachableBorderRouterIsListed remain an isolated pair: fixedReachability with asbr nil answers ASBRReachableIn true everywhere, so only NSSA reachability differs (1 vs 0 Type-5). Hand mutation: dropping the RouterReachable check turns the positive to 0. Both pass at HEAD. Finding (no verdict change): the tags on TestOSPFNSSATranslatorElection (positive/negative) and TestOSPFNSSANoTranslateWhenNotElected assert the Router-ID/Nt election rule under reachEvery, which is RFC3101-3.1-4's content, not list membership; the unreachable-higher assertion inside TestOSPFNSSATranslatorElection is untagged. The isolating pair carries the row. Records for all five units are panic-route reverts, which red any unit calling the producer; they do not by themselves prove this condition.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFNSSANoTranslateWhenNotElected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L289) | unit/verify | revert, verified |
| negative | [`TestOSPFNSSATranslatorElection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L83) | unit/verify | revert, verified |
| negative | [`TestRFC3101ReachableBorderRouterIsListed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_list_test.go#L54) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSATranslatorElection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L80) | unit/verify | revert, verified |
| positive | [`TestRFC3101UnreachableBorderRouterIsNotListed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_list_test.go#L45) | unit/verify | revert, verified |

### [`RFC3101-3.1-5`](#rfc3101-3.1-5)

An NSSA border router whose NSSA's NSSATranslatorRole is set to Candidate must maintain a list of the NSSA's border routers that are reachable both over the NSSA and as ASBRs over the AS's transit topology. (Section 3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-19 (independent judge, after 12454d4ac5); was unimplemented. Section 3.1: "An NSSA border router whose NSSA's NSSATranslatorRole is set to Candidate must maintain a list of the NSSA's border routers that are reachable both over the NSSA and as ASBRs over the AS's transit topology." Producer: electNSSATranslator requires, after NSSA reachability, asbrReachedOverTransit(reach, list.transit, r), which asks ReachabilitySnapshot.ASBRReachableIn per area; transitAreas(cfg) is the backbone plus every regular (AreaTypeNormal) area, excluding stub and NSSA. ASBRReachableIn answers only for an ASBR routing-table entry of that area with finite metric and a next hop; intraAreaBorderRouters creates one for an intra-area router whose router-LSA sets E, and inter-area entries come from Type-4 summaries in the backbone. RFC3101-3.1-1 (E-bit in every non-stub area, enforced v2 and v3) makes a listed border router appear as an ASBR in the backbone, as the RFC intends ('This allows other NSSA border routers to see their ASBR status across the AS's transit topology'). Both conditions are ANDed, matching 'both over the NSSA and as ASBRs'. TestRFC3101TransitASBRReachabilityDecidesListing (reached over NSSA in all cases): no ASBR entry -> 1, ASBR entry only in the NSSA -> 1, ASBR entry in the backbone -> 0. Hand mutants: removing the transit check reds case 1, counting the NSSA as transit reds case 2, an empty transit set reds case 3 (the fixture's backbone has no area-type, so it also proves the default resolves to normal). TestASBRReachableIn (spf, untagged) covers the per-area, no-next-hop and ABR-kind exclusions. Limits (no verdict change): the tagged unit uses the fixedReachability seam, so the real SPF -> ASBRReachableIn chain is proven only by reading plus the untagged spf test; no OSPFv3 test drives translateNSSAV6 with a transit-unreached border router. Defect in the population: TestRFC3101BorderRouterNotReachedAsASBROverTransitIsNotListed still carries an rfcgap.Demonstrate tag and PASSES as 'gap RFC3101-3.1-5 stands', a false claim: its fixture translatorListCase leaves fixedReachability.asbr nil, which answers ASBRReachableIn true in every area, so 10.0.6.9 IS an ASBR over transit there despite the comment ('sets no E-bit, so no transit area reaches it as an ASBR'), and Ze correctly lists it (0 Type-5). It contradicts the producer and must be deleted or rewritten with an empty asbr map before stamping.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101TransitASBRReachabilityDecidesListing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L55) | unit/verify | revert, verified |
| positive | [`TestRFC3101TransitASBRReachabilityDecidesListing`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L50) | unit/verify | revert, verified |

### [`RFC3101-3.1-4`](#rfc3101-3.1-4)

If there exists another border router in this list whose router-LSA has bit Nt set or who has a higher router ID, then its NSSATranslatorState is disabled. (Section 3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-21 (independent judge) against RFC 3101 Section 3.1 in standards/rfc/full/rfc3101.txt: 'If there exists another border router in this list whose router-LSA has bit Nt set or who has a higher router ID, then its NSSATranslatorState is disabled.  Otherwise its NSSATranslatorState is elected.' internal/plugins/ospf/nssa.go::electNSSATranslator answers disabled for a listed router other than self that is in list.nt or whose Router ID compares higher, and elected otherwise. nssaABRs and nssaABRsV6 read the B and Nt bits from the Router-LSAs in the NSSA. nssaTranslatorEnabled sets Nt for the Always role alone. What changed under this verdict is in internal/plugins/ospf/instance.go::setConfig: the RFC 4552 installer now gets cfg.activeInterfaces() instead of cfg.Interfaces. The lines that build ntAreas from every configured area and hand it to the LSDB are unchanged, and nssa.go is unchanged, so neither the Nt bit nor the election moved. TestRFC3101ElectionRuleDisablesCandidate drives translateNSSA and asserts exact counts: a lower Router ID with Nt set gives 0 (only the Nt test can cause it), a higher Router ID with Nt clear gives 0 (only the Router ID test can), and a lower Router ID with Nt clear gives 1. Each clause is isolated and the last case refuses a rule that always disables. Not covered by a test: an OSPFv3 border router with Nt set and a lower Router ID. OSPFv3 shares electNSSATranslator, and TestOSPFv6NSSAHigherBorderRouterDisablesCandidate (untagged) drives the higher-Router-ID case. The stale rfcgap.Demonstrate test the previous note reported is gone.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101ElectionRuleDisablesCandidate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L79) | unit/verify | revert, verified |
| positive | [`TestRFC3101ElectionRuleDisablesCandidate`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_election_test.go#L73) | unit/verify | revert, verified |

### [`RFC3101-3.2-1`](#rfc3101-3.2-1)

The newly originated Type-5 LSA will describe the same network and have the same network mask, path type, metric, forwarding address and external route tag as the Type-7 LSA.  The advertising router field will be the router ID of this NSSA border router. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-20 after 5bfb85d7da changed TestRFC3101TranslatedType5FollowsSourceFields only by adding t.Cleanup(eng.shutdown) and eng.spf.Stop() before the LSDB writes, to remove the SPF back-off timer's racing read of eng.lsdb; every input and assertion is unchanged and the translator election reads reachEvery, not SPF state (RFC-approved in that commit). Re-read RFC 3101 Section 3.2: the Type-5 has 'the same network mask, path type, metric, forwarding address and external route tag as the Type-7 LSA. The advertising router field will be the router ID of this NSSA border router.' The positive TestOSPFNSSATranslation asserts mask, metric, path type, tag, forwarding address and advertising router; TestRFC3101TranslatedType5FollowsSourceFields changes every field of the Type-7 and requires each to follow, so a translator that kept stale or default values fails it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101TranslatedType5FollowsSourceFields`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translation_test.go#L19) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSATranslation`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_test.go#L145) | unit/verify | revert, verified |

### [`RFC3101-3.2-3`](#rfc3101-3.2-3)

The network mask and the external route tag are set to the range's configured values.  The forwarding address is set to 0.0.0.0. (§3.2)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-10-30 (independent judge) after the row's annotation moved from {feature-declined} to {gap}. RFC 3101 Section 3.2 step (3) reads 'Else the Type-7 LSA must be aggregated by the most specific Type-7 address range that subsumes it', and the range's Type-5 then takes 'The forwarding address is set to 0.0.0.0.' Section 2.2 makes ranges optional ('NSSA border routers may be configured with Type-7 address ranges'), but no owner decision declines them, so the absent feature is a conformance gap, not an exclusion, and the earlier not-applicable verdict no longer stands. Ze configures no Type-7 address range: the only ranges list in internal/plugins/ospf/yang/ze-ospf-conf.yang is the RFC 2328 Appendix C.2 inter-area summary range. internal/plugins/ospf/nssa.go::translateNSSA skips every Type-7 with the P-bit clear or a zero forwarding address and builds one nssaTranslation per remaining network, copying the Type-7's mask, metric, tag and non-zero forwarding address (Section 3.2 step (2)); it performs no range lookup, so no aggregate Type-5 LSA is originated and no code sets the 0.0.0.0 forwarding address step (3) requires.

No test carries RFC3101-3.2-3, so there is no linked test.

### [`RFC3101-3.2-2`](#rfc3101-3.2-2)

the calculating router has the highest router ID amongst NSSA translators that have originated a functionally equivalent Type-5 LSA (i.e. same destination, cost and non-zero forwarding address) and that are reachable over area 0 and the NSSA, then a Type-5 LSA should be generated (§3.2)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Owner decision D-12: translator = router whose Router-LSA in the NSSA carries the B-bit (nssaABRs/nssaABRsV6 with B), equivalent = same destination and mask, same metric, same non-zero forwarding address (equivalentType5, equivalentType5V6 over lsdb.HigherRIDTranslatorExternals). TestRFC3101TranslatorYieldsOnlyToEquivalentType5 and its V6 twin assert the yield for an equivalent Type-5 and translation for a different metric, forwarding address, mask, or a non-translator advertiser; TestOSPFNSSAHigherRIDType5Suppresses and lsdb TestOSPFHigherRIDType5Exists keep the higher-RID ordering. Weak because the clause 'and that are reachable over area 0 and the NSSA' is neither implemented nor tested: the translator set is read from the NSSA LSDB, not from per-area SPF reachability.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFHigherRIDType5Exists`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_higher_rid_test.go#L29) | unit/verify | revert, verified |
| negative | [`TestOSPFNSSAHigherRIDType5Suppresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L135) | unit/verify | revert, verified |
| negative | [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L62) | unit/verify | revert, verified |
| negative | [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5V6`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L125) | unit/verify | revert, verified |
| positive | [`TestOSPFHigherRIDType5Exists`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_nssa_higher_rid_test.go#L38) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSAHigherRIDType5Suppresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_ac14_16_test.go#L119) | unit/verify | revert, verified |
| positive | [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L68) | unit/verify | revert, verified |
| positive | [`TestRFC3101TranslatorYieldsOnlyToEquivalentType5V6`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_translator_equivalence_test.go#L131) | unit/verify | revert, verified |

### [`RFC3101-x-3`](#rfc3101-x-3)

Implementations must provide a vehicle for setting the P-bit when external routes are imported into the NSSA as Type-7 LSAs. (§D)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after c356b97d17. The P-bit vehicle is still config: externalPropagate (redist_wiring.go) reads the per-source nssa-propagate leaf (config.go, default false); External carries only metric, type and tag, never P. TestNSSAPerSourcePropagationEnabled parses nssa-propagate true for static and asserts P set on the imported route and the default, plus metric 33 and tag 77; TestNSSAPerSourcePropagationDisabled asserts P clear for explicit false (connected) and an unconfigured source (bgp), which is the RFC's P-clear default; TestNSSAPerSourcePropagationCannotOverrideType5 asserts P clear with a Type-5 twin.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNSSAPerSourcePropagationCannotOverrideType5`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L249) | unit/verify | not verified |
| negative | [`TestNSSAPerSourcePropagationDisabled`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L227) | unit/verify | not verified |
| positive | [`TestNSSAPerSourcePropagationEnabled`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_import_lifecycle_test.go#L202) | unit/verify | mutant, verified |

### [`RFC3101-x-4`](#rfc3101-x-4)

For NSSAs the ExternalRoutingCapability area configuration parameter must be set to accept Type-7 external routes. (§D)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: an NSSA area that discards Type-7. lsdb/area_capability_rfc3101_test.go TestRFC3101NSSAAreaAcceptsType7 fails if a received Type-7 is not installed in an NSSA area; TestRFC3101NormalAreaRejectsType7 fails if the same LSA is installed in a normal area.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101NormalAreaRejectsType7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_area_capability_test.go#L55) | unit/verify | revert, verified |
| positive | [`TestRFC3101NSSAAreaAcceptsType7`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/lsdb/rfc3101_area_capability_test.go#L45) | unit/verify | revert, verified |

### [`RFC3101-x-5`](#rfc3101-x-5)

Additionally there must be a way of configuring the metric of the default LSA that a border router advertises into its directly attached NSSAs. (§D)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (continuation 6, judge): both halves proven on a border router through config. Type-7 half: TestRFC3101BorderRouterDefaultCarriesConfiguredMetric (continuation 5). Type-3 half (no-summary NSSA, s2.7): TestRFC3101BorderRouterType3DefaultCarriesConfiguredMetric (config JSON default-cost 77 and 5000 on two no-summary NSSAs -> setConfig -> SPF run -> the self-originated Type-3 default, mask 0, carries 77 and 5000) and negative TestRFC3101BorderRouterType3DefaultMetricIsNotBorrowed (unconfigured sibling carries DefaultAreaCost, not 77). Revert records on applyAreaTypePolicy observed red for both polarities.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3101BorderRouterDefaultMetricIsNotBorrowed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_border_default_cost_test.go#L73) | unit/verify | revert, verified |
| negative | [`TestOSPFNSSADefaultMetricIsNotFixed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_default_cost_test.go#L55) | unit/verify | revert, verified |
| negative | [`TestRFC3101BorderRouterType3DefaultMetricIsNotBorrowed`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_type3_default_cost_test.go#L84) | unit/verify | revert, verified |
| positive | [`TestRFC3101BorderRouterDefaultCarriesConfiguredMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_border_default_cost_test.go#L60) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSADefaultCarriesConfiguredMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_default_cost_test.go#L44) | unit/verify | revert, verified |
| positive | [`TestRFC3101BorderRouterType3DefaultCarriesConfiguredMetric`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_nssa_type3_default_cost_test.go#L71) | unit/verify | revert, verified |

### [`RFC3101-2.7-2`](#rfc3101-2.7-2)

When OSPF's summary routes are not imported, the default LSA originated by an NSSA border router into the NSSA should be a Type-3 summary-LSA. (§2.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a no-summary NSSA default that is not a Type-3. spf/area_type_test.go TestOSPFNSSANoSummaryDefaultInjection requires the Type-3 default through OriginateSummaries (line 133); origination_v6_nssa_default_test.go TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA asserts no NSSA-LSA default in the no-summary NSSA (line 101) and the inter-area default (line 112). Negatives: a regular NSSA gets no Type-3 default (area_type_test.go lines 94, 154).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L99) | unit/verify | not verified |
| negative | [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L149) | unit/verify | not verified |
| negative | [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L90) | unit/verify | not verified |
| positive | [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L105) | unit/verify | not verified |
| positive | [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L126) | unit/verify | not verified |
| positive | [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L101) | unit/verify | not verified |

### [`RFC3101-2.7-3`](#rfc3101-2.7-3)

When summary routes are imported into the NSSA, the default LSA originated by an NSSA border router must not be a Type-3 summary-LSA (§2.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Type-3 default into an NSSA that imports summaries. spf/area_type_test.go TestOSPFNSSANoSummaryDefaultInjection/regular asserts no summary default through OriginateSummaries (line 154), TestOSPFNSSAType3SummaryImport asserts it through applyAreaTypePolicy (line 94), and the v3 test asserts no inter-area default (line 121). Negatives show the ban is conditional on import (area_type_test.go lines 107, 133).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L108) | unit/verify | revert, verified |
| negative | [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L130) | unit/verify | revert, verified |
| negative | [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L105) | unit/verify | revert, verified |
| positive | [`TestOSPFv3NSSANoSummaryDefaultUsesSummaryLSA`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc3101_origination_v6_nssa_default_test.go#L117) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSANoSummaryDefaultInjection`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L151) | unit/verify | revert, verified |
| positive | [`TestOSPFNSSAType3SummaryImport`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/spf/rfc3101_area_type_test.go#L92) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-27 |
| Register | prose |
| Source | standards/rfc/full/rfc3101.txt |
| Source fingerprint | 7061642290964ece |
| Record | standards/rfc/extraction/rfc3101.json |
| Mapped sentences | 25 |
| Declined as scope | 15 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1.0` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 1 | reviewed | not stated |
| `1.2` | not stated | 1 | reviewed | not stated |
| `1.3` | not stated | 3 | reviewed | not stated |
| `2.0` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 3 | reviewed | not stated |
| `2.2` | not stated | 0 | reviewed | not stated |
| `2.3` | not stated | 5 | reviewed | not stated |
| `2.4` | not stated | 5 | reviewed | not stated |
| `2.5` | not stated | 5 | reviewed | not stated |
| `2.6` | not stated | 0 | reviewed | not stated |
| `2.7` | not stated | 2 | reviewed | not stated |
| `3.0` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 4 | reviewed | not stated |
| `3.2` | not stated | 1 | reviewed | not stated |
| `3.3` | not stated | 0 | reviewed | not stated |
| `4.0` | not stated | 1 | reviewed | not stated |
| `5.0` | not stated | 0 | reviewed | not stated |
| `6.0` | not stated | 0 | reviewed | not stated |
| `7.0` | not stated | 0 | reviewed | not stated |
| `A` | Appendix A | 1 | reviewed | Appendix A. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of section 7.0, where its 1 site(s) were walked; every decision is carried forward by its verbatim quote. |
| `B` | Appendix B | 1 | reviewed | Appendix B. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of section 7.0, where its 1 site(s) were walked; every decision is carried forward by its verbatim quote. |
| `C` | Appendix C | 2 | reviewed | Appendix C. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of section 7.0, where its 2 site(s) were walked; every decision is carried forward by its verbatim quote. |
| `D` | Appendix D | 3 | reviewed | Appendix D. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of section 7.0, where its 3 site(s) were walked; every decision is carried forward by its verbatim quote. |
| `E` | Appendix E | 0 | reviewed | Appendix E. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of the section before it. It carries no site, so no decision moved. |
| `F` | Appendix F | 0 | reviewed | Appendix F. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of section 7.0. Since the same day its subsections F.1 to F.6, written without a trailing dot, open their own sections, and the sites once walked here sit in them, each decision carried forward by its verbatim quote. |
| `F.1` | Appendix subsection F.1 | 1 | reviewed | Appendix subsection F.1. Until 2026-09-27 the heading reader did not read a column-0 appendix subsection heading written without a trailing dot, so its text was read as part of section F, where its 1 site(s) were walked; every decision is carried forward by its verbatim quote. |
| `F.2` | Appendix subsection F.2 | 0 | reviewed | Appendix subsection F.2. Until 2026-09-27 the heading reader did not read a column-0 appendix subsection heading written without a trailing dot, so its text was read as part of the section before it. It carries no site, so no decision moved. |
| `F.3` | Appendix subsection F.3 | 0 | reviewed | Appendix subsection F.3. Until 2026-09-27 the heading reader did not read a column-0 appendix subsection heading written without a trailing dot, so its text was read as part of the section before it. It carries no site, so no decision moved. |
| `F.4` | Appendix subsection F.4 | 0 | reviewed | Appendix subsection F.4. Until 2026-09-27 the heading reader did not read a column-0 appendix subsection heading written without a trailing dot, so its text was read as part of the section before it. It carries no site, so no decision moved. |
| `F.5` | Appendix subsection F.5 | 0 | reviewed | Appendix subsection F.5. Until 2026-09-27 the heading reader did not read a column-0 appendix subsection heading written without a trailing dot, so its text was read as part of the section before it. It carries no site, so no decision moved. |
| `F.6` | Appendix subsection F.6 | 1 | reviewed | Appendix subsection F.6. Until 2026-09-27 the heading reader did not read a column-0 appendix subsection heading written without a trailing dot, so its text was read as part of section F, where its 1 site(s) were walked; every decision is carried forward by its verbatim quote. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 1.1 is the transit-network motivation: the sentence describes the deployment problem NSSA exists to solve and binds no implementation. | In order to run OSPF out to BR18, BR18 must be a member of a non-stub area or the OSPF backbone before it can import routes other than its directly connected network(s). |
| `1.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 1.2 is the corporate-network motivation: the sentence states what any solution has to achieve, as a design goal, not an obligation on an implementation. | Any solution to this dilemma must also honor Area 1's path of choice to 192.168.192/20 through A0 with redundancy through B0 while at the same time honoring Area 2's path of choice to 192.168.208/20 through B0 with redundancy through A0. |
| `1.3:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 1.3 is the overview; it restates the border-router default-origination obligation Section 2.4 states. | Default routes are necessary because NSSAs do not receive full routing information and must have a default route in order to route to AS-external destinations. |
| `2.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence quotes [OSPF] Section 10.5 to state the E-bit condition the Section 2.1 Hello check verifies. | As explained in [OSPF] Section 10.5, if Type-5 LSAs are not flooded into/throughout the area, the E-bit must be clear in the option field of the received Hello packets. |
| `2.1:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 2.1 restates the Appendix A rule that the E-bit is clear whenever the N-bit is set. | Therefore, if the N-bit is set in the options field, the E-bit must be clear. |
| `2.3:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence restates the non-zero forwarding address obligation Section 2.4 states for a P-bit Type-7 LSA. | Those Type-7 LSAs that are to be translated into Type-5 LSAs must have their forwarding address set. |
| `2.3:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Explanatory aside: it says non-zero forwarding addresses ease translation because border routers are not required to compute them, and states no obligation. | Also the non-zero forwarding addresses of Type-7 LSAs ease the process of their translation into Type-5 LSAs, as NSSA border routers are not required to compute them. |
| `2.4:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | "The LSAs of these networks must have a valid non-zero forwarding address" restates the same obligation in the same section. | The LSAs of these networks must have a valid non-zero forwarding address. |
| `2.5:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The zero-forwarding-address case restates the rule that the ASBR entry is chosen from the originating NSSA. | Since a Type-7 LSA only has area-wide flooding scope, when its forwarding address is set to 0.0.0.0, its ASBR's routing table entry must be chosen from the originating NSSA. |
| `4.0:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 4.0 describes what the [DIGI] document contains; it is a pointer, not an obligation of this document. | [DIGI] describes the extensions to OSPF required to add digital signature authentication to Link State data and to provide a certification mechanism for router data. |
| `B:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | Appendix B describes the Type-1 router-LSA and defers outright: "For details concerning the construction of router-LSAs, see [OSPF] Section 12.4.1." The single-router-LSA rule is RFC 2328's. | All of the router's links to the area must be described in a single router-LSA. |
| `C:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Appendix C's Type-7 packet format restates the Section 2.4 P-bit origination rule. | The Options field must have the N/P bit set as described in Appendix A when the originating router desires that the external route be propagated throughout the OSPF domain. |
| `C:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Appendix C restates the Section 2.4 forwarding address rule word for word. | If the P-bit is set, the forwarding address must be non-zero, otherwise it may be 0.0.0.0. |
| `F.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Appendix F's differences list restates the Section 2.7 no-summary default rule. | When summary routes are not imported into an NSSA, the default LSA originated by its border routers must be a Type-3 summary-LSA. |
| `F.6:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Internet Society copyright boilerplate. | However, this document itself may not be modified in any way, such as by removing the copyright notice or references to the Internet Society or other Internet organizations, except as needed for the purpose of developing Internet standards in which case the procedures for copyrights defined in the Internet Standards process must be followed, or as required to translate it into languages other than English. |

## Superseded

No document obsoletes RFC 3101, so its obligations are stated where they were written.
